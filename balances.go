package main

// balances.go - ledger closing balances ka raasta.
//
// Jo baat Day Book par saabit hui thi: Rajiv ke TallyPrime par report-name wali
// request ("Could not find Report") nahi chalti, par TYPE=Data + ID=<Tally ka
// apna report id> + SVCURRENTDATE/SVTODATE chalti hai. To balances bhi usi
// shape me maange jaate hain, report ke naam se nahi.
//
// Ek waqt me ek hi request jaati hai (Tally ek saath ek hi sambhalta hai),
// aur jo pehli shape asli closing balance de de, wahi use hoti hai. Kuch bhi
// answer na kare to kuch bhi nahi dikhaya jaata - vouchers ka jod balance
// banakar nahi dikhaya jaata.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// BALANCE_SOURCE: kis Tally request se balances aaye (khaali = kuch nahi aaya).
// BALANCE_PROBE: is sync me balances ka kya hua - "answered", "none",
// "skipped" (quick sync), ya "offline" (Tally jawab nahi de raha).
var BALANCE_SOURCE, BALANCE_PROBE string

// BAL_DIAG: is sync me balance ke liye kya bheja gaya aur Tally ne kya
// lautaya - poora request aur jawab ka shuru, taaki Rajiv ko kuch batane ki
// zaroorat na pade. Data file me save hota hai.
var BAL_DIAG []map[string]interface{}

// LAST_REQ: sabse aakhir me Tally ko bheja gaya request, jaisa bheja gaya.
var LAST_REQ string

func balDiagReset() { BAL_DIAG = nil }

func balDiagAdd(name, req, resp, errStr string, rows int, took string) {
	head := resp
	if len(head) > 6000 {
		head = head[:6000] + "\n... (response was " + fmt.Sprintf("%d", len(resp)) + " bytes, showing the first 6000)"
	}
	BAL_DIAG = append(BAL_DIAG, map[string]interface{}{
		"request_name": name,
		"request":      req,
		"response":     head,
		"bytes":        len(resp),
		"error":        errStr,
		"ledgers":      rows,
		"took":         took,
		"at":           time.Now().Format("2006-01-02 15:04:05"),
	})
	if len(BAL_DIAG) > 6 {
		BAL_DIAG = BAL_DIAG[len(BAL_DIAG)-6:]
	}
}

// balPlain: screen par Tally ke apne naam.
func balPlain(id string) string {
	switch id {
	case "TrialBalance":
		return "Trial Balance"
	case "GroupSummary":
		return "Group Summary"
	case "BalanceSheet":
		return "Balance Sheet"
	}
	return id
}

func balTriedWords() string {
	return "Trial Balance, Group Summary, Balance Sheet and List of Ledgers"
}

type ledgerBal struct {
	Name    string
	Group   string
	Balance float64
	Dr      bool
}

// dataIDRequest: Day Book wala hi shape, sirf ID badla hua.
func dataIDRequest(id string) string {
	sv := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if CUR_COMPANY != "" {
		sv += "<SVCURRENTCOMPANY>" + xesc(CUR_COMPANY) + "</SVCURRENTCOMPANY>"
	}
	to := TO_DATE
	if to == "" {
		to = FROM_DATE
	}
	if to != "" {
		d := xesc(tallyDate(to))
		sv += `<SVCURRENTDATE TYPE="Date">` + d + `</SVCURRENTDATE>`
		sv += `<SVFROMDATE TYPE="Date">` + xesc(tallyDate(FROM_DATE)) + `</SVFROMDATE>`
		sv += `<SVTODATE TYPE="Date">` + d + `</SVTODATE>`
	}
	sv += "</STATICVARIABLES>"
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Data</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s</DESC></BODY>
</ENVELOPE>`, xesc(id), sv)
}

// balanceShapes: kram me - jo Day Book ke sabse kareeb hai pehle.
func balanceShapes() []struct {
	Name string
	XML  string
} {
	return []struct {
		Name string
		XML  string
	}{
		{"TrialBalance", dataIDRequest("TrialBalance")},
		{"GroupSummary", dataIDRequest("GroupSummary")},
		{"BalanceSheet", dataIDRequest("BalanceSheet")},
		{"List of Ledgers", builtinColl("List of Ledgers")},
	}
}

func numOf(s string) (float64, bool) {
	t := strings.TrimSpace(s)
	if t == "" {
		return 0, false
	}
	v := num(t)
	if v == 0 && !strings.ContainsAny(t, "0123456789") {
		return 0, false
	}
	return v, true
}

// parseLedgerBalances: do tarah ke jawab sambhalta hai -
//  1. <LEDGER NAME=".."><PARENT>..</PARENT><CLOSINGBALANCE>..</CLOSINGBALANCE></LEDGER>
//  2. report ki DSP lines: <DSPACCNAME><DSPDISPNAME>..</DSPDISPNAME></DSPACCNAME>
//     aur <DSPCLAMTA><DSPCLAMT>..</DSPCLAMT></DSPCLAMTA> (Dr/Cr saath me)
func parseLedgerBalances(xml string) []ledgerBal {
	var out []ledgerBal
	seen := map[string]bool{}
	add := func(name, group string, amount float64, dr bool) {
		name = strings.TrimSpace(unescapeXML(name))
		group = strings.TrimSpace(unescapeXML(group))
		if name == "" || seen[strings.ToLower(name)] {
			return
		}
		seen[strings.ToLower(name)] = true
		out = append(out, ledgerBal{Name: name, Group: strings.TrimSpace(group), Balance: amount, Dr: dr})
	}

	// (1) LEDGER blocks
	for _, blk := range tagBlocks(xml, "LEDGER") {
		name := attrVal(blk, "NAME")
		if name == "" {
			name = tagVal(blk, "NAME")
		}
		if name == "" {
			continue
		}
		group := tagVal(blk, "PARENT")
		cb := tagVal(blk, "CLOSINGBALANCE")
		if amt, ok := numOf(cb); ok {
			dr := !strings.Contains(strings.ToLower(cb), "cr")
			add(name, group, amt, dr)
		}
	}
	if len(out) > 0 {
		return out
	}

	// (2) DSP report lines. Do shakl aati hain: naam aur amount ek hi
	// DSPACCINFO block me, ya alag DSPACCNAME / DSPCLAMTA blocks me.
	amts := dspAmounts(xml)
	if infos := tagBlocks(xml, "DSPACCINFO"); len(infos) > 0 {
		for i, blk := range infos {
			n := tagVal(blk, "DSPDISPNAME")
			if n == "" {
				continue
			}
			if a := tagVal(blk, "DSPCLAMT"); a != "" {
				if v, ok := numOf(a); ok {
					low := strings.ToLower(a)
					add(n, "", v, !strings.Contains(low, "cr"))
					continue
				}
			}
			if i < len(amts) && amts[i].ok {
				add(n, "", amts[i].v, amts[i].dr)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	names := dspNames(xml)
	for i := 0; i < len(names) && i < len(amts); i++ {
		if amts[i].ok {
			add(names[i], "", amts[i].v, amts[i].dr)
		}
	}
	return out
}

type dspAmt struct {
	v  float64
	dr bool
	ok bool
}

func dspNames(xml string) []string {
	var out []string
	for _, blk := range tagBlocks(xml, "DSPACCNAME") {
		n := tagVal(blk, "DSPDISPNAME")
		if n == "" {
			n = tagVal(blk, "DSPACCNAME")
		}
		out = append(out, unescapeXML(n))
	}
	return out
}

func dspAmounts(xml string) []dspAmt {
	var out []dspAmt
	for _, blk := range tagBlocks(xml, "DSPCLAMTA") {
		raw := tagVal(blk, "DSPCLAMT")
		if raw == "" {
			raw = strings.TrimSpace(stripTags(blk))
		}
		low := strings.ToLower(raw)
		v, ok := numOf(raw)
		dr := !strings.Contains(low, "cr")
		if strings.Contains(low, "dr") {
			dr = true
		}
		out = append(out, dspAmt{v: v, dr: dr, ok: ok})
	}
	return out
}

// tagBlocks: <TAG ...> ... </TAG> ke andar ka hissa, sabhi blocks.
func tagBlocks(xml, tag string) []string {
	var out []string
	open := "<" + tag
	closeTag := "</" + tag + ">"
	i := 0
	for {
		a := strings.Index(xml[i:], open)
		if a < 0 {
			break
		}
		a += i
		// tag ke naam ka aage ka hissa letter na ho (LEDGER vs LEDGERS)
		after := a + len(open)
		if after < len(xml) {
			c := xml[after]
			if c != '>' && c != ' ' && c != '\n' && c != '\r' && c != '\t' && c != '/' {
				i = after
				continue
			}
		}
		gt := strings.Index(xml[a:], ">")
		if gt < 0 {
			break
		}
		start := a + gt + 1
		if strings.HasSuffix(xml[a:a+gt], "/") { // self closing
			i = start
			continue
		}
		e := strings.Index(xml[start:], closeTag)
		if e < 0 {
			break
		}
		out = append(out, xml[a:start+e+len(closeTag)])
		i = start + e + len(closeTag)
	}
	return out
}

func attrVal(blk, name string) string {
	low := strings.ToLower(blk)
	key := strings.ToLower(name) + "=\""
	i := strings.Index(low, key)
	if i < 0 {
		return ""
	}
	rest := blk[i+len(key):]
	j := strings.Index(rest, "\"")
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func stripTags(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// probeBalances: ek-ek karke shapes, pehli jo asli balance de wahi.
// Har koshish log me ek line ke saath jaati hai, taaki Rajiv ki machine par
// kaunsi shape chali, wahi dikhe.
// tallyPostQuiet: balance ke liye ek request, jo fail hone par app ko
// "Tally band hai" nahi maanti. Balance ek extra sawaal hai - uske jawab na
// aane se sync ya check strip kharab nahi honi chahiye.
func tallyPostQuiet(body, ct string, wait time.Duration) (string, error) {
	tallyMu.Lock()
	defer tallyMu.Unlock()
	if err := validateTallyRequest(body); err != nil {
		return "", err
	}
	cli := &http.Client{Timeout: wait}
	resp, err := cli.Post(fmt.Sprintf("http://%s:%d", HOST, PORT), ct, strings.NewReader(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return decodeTallyBody(b), nil
}

type balState struct {
	Working string `json:"working"` // jo shape chali (khaali = abhi tak koi nahi)
	Probed  string `json:"probed"`  // kis sync me poora try hua (full/incremental)
}

func balStatePath() string {
	return filepath.Join(BASE_DIR, PRIVATE_DIR, "balance-shape.json")
}

func loadBalState() balState {
	var st balState
	if b, err := os.ReadFile(balStatePath()); err == nil {
		json.Unmarshal(b, &st)
	}
	return st
}

func saveBalState(st balState) {
	os.MkdirAll(filepath.Join(BASE_DIR, PRIVATE_DIR), 0755)
	if b, err := json.MarshalIndent(st, "", "  "); err == nil {
		os.WriteFile(balStatePath(), b, 0600)
	}
}

func probeBalances() ([]ledgerBal, string) {
	if isOffline() {
		return nil, ""
	}
	// Jo shape ek baar chal gayi, aage sirf wahi maangi jaati hai. Jo kabhi
	// nahi chali, use har chhote sync me dobara nahi poochte - poore sync par
	// ek baar phir try hoti hai. Isse roz ka sync dheema nahi hota.
	st := loadBalState()
	balDiagReset()
	shapes := balanceShapes()
	if st.Working != "" {
		only := shapes[:0]
		for _, sh := range shapes {
			if sh.Name == st.Working {
				only = append(only, sh)
			}
		}
		if len(only) > 0 {
			shapes = only
		}
	} else if st.Probed != "" && SYNC_MODE != "full" {
		BALANCE_PROBE = "skipped"
		logSync("Balances: quick sync, so Tally was not asked for balances again (a full sync asks once more)")
		return nil, ""
	}
	for _, sh := range shapes {
		t0 := time.Now()
		resp, err := tallyPostQuiet(sh.XML, "text/xml", 8*time.Second)
		took := time.Since(t0).Round(100 * time.Millisecond)
		if err != nil {
			why := err.Error()
			if strings.Contains(why, "EOF") || strings.Contains(strings.ToLower(why), "connection") || strings.Contains(why, "reset") {
				why = "Tally closed the connection"
			}
			logSync(fmt.Sprintf("Balances: the %s request got no answer (%s) %s", balPlain(sh.Name), why, took))
			balDiagAdd(sh.Name, sh.XML, "", why, 0, took.String())
			if isOffline() {
				BALANCE_PROBE = "offline"
				logSync("Balances: Tally stopped answering during the balance requests. The vouchers above are saved; balances were not read this time.")
				return nil, ""
			}
			continue
		}
		_, decoded := detectEncoding([]byte(resp))
		clean, _ := sanitizeXML(string(decoded))
		if m := strings.TrimSpace(tagVal(clean, "LINEERROR")); m != "" {
			logSync(fmt.Sprintf("Balances: the %s request came back with: %s %s", balPlain(sh.Name), firstChars(m, 60), took))
			balDiagAdd(sh.Name, sh.XML, clean, "LINEERROR: "+firstChars(m, 300), 0, took.String())
			continue
		}
		rows := parseLedgerBalances(clean)
		if len(rows) == 0 {
			logSync(fmt.Sprintf("Balances: the %s request came back with no closing balance (%d bytes) %s", balPlain(sh.Name), len(resp), took))
			balDiagAdd(sh.Name, sh.XML, clean, "no closing balance in the response", 0, took.String())
			continue
		}
		BALANCE_PROBE = "answered"
		logSync(fmt.Sprintf("Balances: Tally answered the %s request - %d ledgers with a closing balance %s", balPlain(sh.Name), len(rows), took))
		balDiagAdd(sh.Name, sh.XML, clean, "", len(rows), took.String())
		markProven(sh.Name)
		saveBalState(balState{Working: sh.Name, Probed: "full"})
		return rows, sh.Name
	}
	BALANCE_PROBE = "none"
	logSync("Balances: tried " + balTriedWords() + " - Tally sent no closing balance for any of them, so nothing is shown here and no balance is added up from vouchers.")
	saveBalState(balState{Working: "", Probed: "full"})
	return nil, ""
}

// balancesAsLedgerRows: probe ke rows ko usi shakl me jodta hai jo
// "List of Accounts" deta hai, taaki aage ka poora hisaab waisa hi chale.
func balancesAsLedgerRows(rows []ledgerBal) []map[string]string {
	out := make([]map[string]string, 0, len(rows))
	for _, r := range rows {
		side := "Dr"
		amt := r.Balance
		if !r.Dr {
			side = "Cr"
		}
		// Balance ka sign Tally ke convention me Cr ke liye negative hota hai.
		// Yahan Dr/Cr shabd se bataya jaata hai, isliye number bina sign ka:
		// warna aage num() "Cr" dekh kar dobara ulta kar deta hai aur creditor
		// debtor ban jaata hai.
		if amt < 0 {
			amt = -amt
		}
		out = append(out, map[string]string{
			"name":           r.Name,
			"parent":         r.Group,
			"closingbalance": fmt.Sprintf("%.2f %s", amt, side),
			"_shape":         "balance",
		})
	}
	return out
}

// ledgerCollRequest: TDL se bana collection, jisme har ledger ke saath
// CLOSINGBALANCE maanga jaata hai. Ye CredFlow jaise integrations ka shape hai.
//
// DHYAN: ye request abhi kahin bheji nahi jaati. Rajiv ki machine par
// TDL wali request ne ek baar Tally me error popup khola tha aur port 9000
// jawab dena band kar diya tha, isliye ise bhejne se pehle unki haan chahiye.
func ledgerCollRequest() string {
	return collExport("HisabLedgerBalances", "Ledger", "NAME,PARENT,CLOSINGBALANCE")
}

// countGroups: kitne ledgers ke saath group bhi aaya (party list ke liye zaroori).
func countGroups(rows []ledgerBal) int {
	n := 0
	for _, r := range rows {
		if strings.TrimSpace(r.Group) != "" {
			n++
		}
	}
	return n
}

// tdlCollectionProbe: TDL wali collection ek hi baar bhejta hai, aur sirf
// tab jab koi insaan Settings me button dabaye. Ye function sync, retry,
// cloud ya kisi bhi apne-aap chalne wale raaste se nahi bulaya jaata.
//
// Wajah: 9 Dec 2026 ko isi shape ne Rajiv ke Tally me error popup khola tha
// aur port 9000 jawab dena band kar diya tha. Isliye pehle confirm, phir bhejo.
func tdlCollectionProbe() (rows []ledgerBal, raw string, msg string) {
	// 1.52: ye button sirf insaan dabata hai. Isliye 60-second offline gate ise
	// nahi rokta - ek baar koshish hoti hai, aur jo sach hua wahi batate hain.
	// (Gate auto-sync jaise apne-aap chalne wale raaston ke liye hai.)
	resp, err := tallyPostQuiet(ledgerCollRequest(), "text/xml", 20*time.Second)
	if err != nil {
		why := err.Error()
		low := strings.ToLower(why)
		if strings.Contains(why, "EOF") || strings.Contains(low, "connection") || strings.Contains(why, "reset") {
			why = "Tally closed the connection"
		}
		if n := offlineSecondsAgo(); n >= 0 {
			why = why + ". Tally stopped answering " + strconv.Itoa(n) + " seconds ago"
		}
		return nil, "", "No answer from Tally (" + why + "). Nothing was written. If Tally is showing an error box, click OK in Tally, then close Tally and open it again."
	}
	_, decoded := detectEncoding([]byte(resp))
	clean, _ := sanitizeXML(string(decoded))
	if m := strings.TrimSpace(tagVal(clean, "LINEERROR")); m != "" {
		return nil, clean, "Tally refused this request: " + firstChars(m, 140)
	}
	rows = parseLedgerBalances(clean)
	if len(rows) == 0 {
		return nil, clean, "Tally answered (" + itoa(len(resp)) + " bytes) but no ledger carried a closing balance."
	}
	return rows, clean, "Tally answered: " + itoa(len(rows)) + " ledgers with a closing balance, " + itoa(countGroups(rows)) + " of them with a group."
}
