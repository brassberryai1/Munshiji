// Hisab Connector - Windows exe (Go se bana)
// Tally PC pe chalta hai. SIRF localhost:9000 se baat karta hai.
// Internet se koi connection nahi karta. Koi data kisi ko nahi bhejta.
//
// Build: GOOS=windows GOARCH=amd64 go build -o Hisab-Connector.exe main.go
package main

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	HOST          = "127.0.0.1"
	PORT          = 9000
	APP_NAME      = "Munshiji"
	PRIVATE_DIR   = "Hisab-Private-Data"
	OUT_FILE      = "hisab-data.json"
	BATCHES_FILE  = "imported-batches.json"
	PBKDF2_ROUNDS = 200000
)

var BASE_DIR string

// GUI ke liye: progress aur nateeja (console me khaali rehta hai)
var PROGRESS func(step string, pct int)
var RESULT_DATA map[string]interface{}

func prog(step string, pct int) {
	if PROGRESS != nil {
		PROGRESS(step, pct)
	}
}

func init() {
	exe, err := os.Executable()
	exeDir := ""
	if err == nil {
		exeDir = filepath.Dir(exe)
	} else {
		exeDir, _ = os.Getwd()
	}
	BASE_DIR = dataRoot(exeDir)
	migrateOldData(exeDir, BASE_DIR)
}

// ---------- generic XML ----------
type Node struct {
	Name  string
	Text  string
	Kids  []*Node
	Attrs map[string]string
}

func parseXML(data []byte) (*Node, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var root *Node
	var stack []*Node
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &Node{Name: t.Name.Local, Attrs: map[string]string{}}
			for _, a := range t.Attr {
				n.Attrs[strings.ToLower(a.Name.Local)] = strings.TrimSpace(a.Value)
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.Kids = append(p.Kids, n)
			} else {
				root = n
			}
			stack = append(stack, n)
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].Text += string(t)
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if root == nil {
		return nil, fmt.Errorf("khaali XML")
	}
	return root, nil
}

// har wo node jiske saare bachhe leaf hain = ek row
func extractRows(root *Node) []map[string]string {
	var rows []map[string]string
	var walk func(n *Node)
	walk = func(n *Node) {
		if len(n.Kids) > 0 {
			allLeaf := true
			for _, k := range n.Kids {
				if len(k.Kids) > 0 {
					allLeaf = false
					break
				}
			}
			if allLeaf {
				row := map[string]string{}
				for _, k := range n.Kids {
					row[strings.ToLower(k.Name)] = strings.TrimSpace(k.Text)
				}
				if len(row) > 0 {
					rows = append(rows, row)
				}
				return
			}
		}
		for _, k := range n.Kids {
			walk(k)
		}
	}
	walk(root)
	return rows
}

func xesc(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// ---------- Tally HTTP (SIRF localhost) ----------
func tallyPost(body string) (string, error) {
	return tallyPostCT(body, "text/xml")
}

type Field struct {
	Tag string
	Set string
}

func buildReportXML(report, coll, typ string, fields []Field) string {
	return customTDLRequest(report, coll, typ, fields)
}

func fetchRows(report, coll, typ string, fields []Field) ([]map[string]string, error) {
	return fetchWithFallback(report, coll, typ, fields, "", nil, false)
}

// Tally me pehle se maujood default collection ka naam
func defaultCollFor(typ string) string {
	switch typ {
	case "Company":
		return "List of Companies"
	case "Ledger":
		return "List of Ledgers"
	case "Voucher":
		return "List of Vouchers"
	case "StockItem":
		return "List of Stock Items"
	}
	return ""
}

// Tally ke classic collection ID (Header me TYPE+ID wala tareeka)
func idsFor(typ string) []string {
	switch typ {
	case "Company":
		return []string{"List of Companies", "Company Collection"}
	case "Ledger":
		return []string{"List of Ledgers", "Ledger Collection"}
	case "Voucher":
		return []string{"List of Vouchers", "Voucher Collection"}
	case "StockItem":
		return []string{"List of Stock Items", "StockItem Collection"}
	case "Bills Receivable":
		return []string{"List of Bills Receivable", "Bills Receivable Collection"}
	case "Bills Payable":
		return []string{"List of Bills Payable", "Bills Payable Collection"}
	}
	return []string{typ + " Collection"}
}

// Ek label ko chhote naam me badalna (request ke naam ke liye)
func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "(", "")
	s = strings.ReplaceAll(s, ")", "")
	return s
}

// Saare tareeke, achhe se kharab ke kram me:
//  1. inline-TDL collection export (asli TallyPrime pe yahi chalta hai)
//  2. Tally ki asli reports ("List of Accounts" + ACCOUNTTYPE, "Day Book")
//  3. purane collection/report shapes
//  4. Data + ID wale export (kuch Tally versions me ID report banta hai)
func variantsFor(report, coll, typ string, fields []Field, builtin string) []reqVariant {
	// Rajiv ke TallyPrime par sirf collection shape kaam karta hai
	// (TYPE=Collection + ID=<builtin collection>). Report-name wali requests
	// "Could not find Report" deti hain, isliye collection pehle aur report
	// kabhi nahi. Data-export sirf aakhri fallback hai.
	var v []reqVariant
	add := func(name, xml string) { v = append(v, reqVariant{name, xml}) }
	switch typ {
	case "Ledger":
		add("coll-ListOfLedgers", builtinColl("List of Ledgers"))
		add("coll-ListOfAccounts", builtinColl("List of Accounts"))
	case "Voucher":
		add("coll-ListOfVouchers", builtinColl("List of Vouchers"))
		add("coll-DayBook", builtinColl("Day Book"))
	case "StockItem":
		add("coll-ListOfStockItems", builtinColl("List of Stock Items"))
	case "Bills Receivable":
		add("coll-ListOfBillsReceivable", builtinColl("List of Bills Receivable"))
	case "Bills Payable":
		add("coll-ListOfBillsPayable", builtinColl("List of Bills Payable"))
	}
	if builtin != "" && builtin != "List of Accounts" {
		add("coll-"+slug(builtin), builtinColl(builtin))
	}
	add("data-"+slug(report), dataExport(report, "Data"))
	_ = fields
	_ = coll
	return v
}

func methodsToFetch(methods []string) string { return strings.Join(methods, ",") }

// Pehla tareeka jo asli rows de, wahi lete hain.
func fetchWithFallback(report, coll, typ string, fields []Field, builtin string, need []string, verbose bool) ([]map[string]string, error) {
	return fetchData(report, need, variantsFor(report, coll, typ, fields, builtin), verbose)
}

// ---------- helpers ----------
func num(s string) float64 {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0
	}
	low := strings.ToLower(raw)
	// "38250.00 Dr" / "38250.00 Cr" jaisa text bhi chalta hai
	var b strings.Builder
	for _, c := range raw {
		if (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '+' {
			b.WriteRune(c)
		}
	}
	clean := b.String()
	if clean == "" || clean == "-" || clean == "+" {
		return 0
	}
	f, err := strconv.ParseFloat(clean, 64)
	if err != nil {
		return 0
	}
	if strings.Contains(low, "cr") && !strings.Contains(low, "dr") {
		f = -f
	}
	return f
}

func tdate(s string) (time.Time, bool) {
	if len(s) >= 8 {
		y, e1 := strconv.Atoi(s[0:4])
		m, e2 := strconv.Atoi(s[4:6])
		d, e3 := strconv.Atoi(s[6:8])
		if e1 == nil && e2 == nil && e3 == nil && m >= 1 && m <= 12 && d >= 1 && d <= 31 {
			return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}

func ir(x float64) int {
	if x < 0 {
		return int(x - 0.5)
	}
	return int(x + 0.5)
}

var MONTHS = []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

// ---------- encryption (PBKDF2-HMAC-SHA256 + AES-256-CBC + HMAC) ----------
// format: JSON {hisab_enc:1, salt, iv, hmac, data} (sab base64)
// hmac = HMAC-SHA256(key2, salt||iv||ciphertext); key = PBKDF2(password), key2 = sha256("hmac"||key)

func pbkdf2SHA256(password, salt []byte, rounds, keyLen int) []byte {
	hLen := 32
	numBlocks := (keyLen + hLen - 1) / hLen
	var dk []byte
	for block := 1; block <= numBlocks; block++ {
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		var blk [4]byte
		binary.BigEndian.PutUint32(blk[:], uint32(block))
		mac.Write(blk[:])
		u := mac.Sum(nil)
		t := make([]byte, len(u))
		copy(t, u)
		for i := 1; i < rounds; i++ {
			mac = hmac.New(sha256.New, password)
			mac.Write(u)
			u = mac.Sum(nil)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

func hmacKey(key []byte) []byte {
	h := sha256.New()
	h.Write([]byte("hmac"))
	h.Write(key)
	return h.Sum(nil)
}

type EncFile struct {
	HisabEnc int    `json:"hisab_enc"`
	Salt     string `json:"salt"`
	IV       string `json:"iv"`
	HMAC     string `json:"hmac"`
	Data     string `json:"data"`
}

func encryptJSON(plain []byte, password string) ([]byte, error) {
	salt := make([]byte, 16)
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	key := pbkdf2SHA256([]byte(password), salt, PBKDF2_ROUNDS, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	// PKCS7 pad
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	buf := make([]byte, len(plain)+pad)
	copy(buf, plain)
	for i := len(plain); i < len(buf); i++ {
		buf[i] = byte(pad)
	}
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(buf, buf)
	mac := hmac.New(sha256.New, hmacKey(key))
	mac.Write(salt)
	mac.Write(iv)
	mac.Write(buf)
	ef := EncFile{
		HisabEnc: 1,
		Salt:     base64.StdEncoding.EncodeToString(salt),
		IV:       base64.StdEncoding.EncodeToString(iv),
		HMAC:     base64.StdEncoding.EncodeToString(mac.Sum(nil)),
		Data:     base64.StdEncoding.EncodeToString(buf),
	}
	return json.MarshalIndent(ef, "", "  ")
}

func decryptJSON(blob []byte, password string) ([]byte, error) {
	var ef EncFile
	if err := json.Unmarshal(blob, &ef); err != nil {
		return nil, fmt.Errorf("does not look like an encrypted file")
	}
	if ef.HisabEnc != 1 {
		return nil, fmt.Errorf("does not look like an encrypted file")
	}
	salt, err := base64.StdEncoding.DecodeString(ef.Salt)
	if err != nil {
		return nil, err
	}
	iv, err := base64.StdEncoding.DecodeString(ef.IV)
	if err != nil {
		return nil, err
	}
	ct, err := base64.StdEncoding.DecodeString(ef.Data)
	if err != nil {
		return nil, err
	}
	wantMAC, err := base64.StdEncoding.DecodeString(ef.HMAC)
	if err != nil {
		return nil, err
	}
	key := pbkdf2SHA256([]byte(password), salt, PBKDF2_ROUNDS, 32)
	mac := hmac.New(sha256.New, hmacKey(key))
	mac.Write(salt)
	mac.Write(iv)
	mac.Write(ct)
	if !hmac.Equal(mac.Sum(nil), wantMAC) {
		return nil, fmt.Errorf("wrong password, or the file was changed")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(ct)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("the file is broken")
	}
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(ct, ct)
	pad := int(ct[len(ct)-1])
	if pad < 1 || pad > aes.BlockSize || pad > len(ct) {
		return nil, fmt.Errorf("the file is broken")
	}
	return ct[:len(ct)-pad], nil
}

// ---------- data build (tally_connector.py jaisa) ----------
// CLOUD_PLAIN: last sync ka plain payload (jo file PC par likhi gayi). GUI
// build ka cloud publish isi ko lock karke bhejta hai.
var CLOUD_PLAIN []byte

type Party struct {
	Name  string      `json:"name"`
	Dr    bool        `json:"dr"` // true = ye party hume deti hai (debtor)
	Total int         `json:"total"`
	B030  int         `json:"b0_30"`
	B3160 int         `json:"b31_60"`
	B6190 int         `json:"b61_90"`
	B90p  int         `json:"b90p"`
	Bills []BillEntry `json:"bills"`
}
type BillEntry struct {
	Bill   string `json:"bill"`
	Date   string `json:"date"`
	Amount int    `json:"amount"`
	Due    int    `json:"due"`
}
type Outstanding struct {
	Total   int            `json:"total"`
	Ageing  map[string]int `json:"ageing"`
	Parties []Party        `json:"parties"`
}

func ageBucket(days int) string {
	switch {
	case days <= 30:
		return "b0_30"
	case days <= 60:
		return "b31_60"
	case days <= 90:
		return "b61_90"
	default:
		return "b90p"
	}
}

func buildOutstanding(rows []map[string]string, today time.Time) Outstanding {
	pm := map[string]*Party{}
	for _, r := range rows {
		party := pick(r, "party", "ledgername")
		if party == "" {
			party = "Unknown"
		}
		amt := pickNum(r, "amount", "openingbalance", "billamount")
		if amt < 0 {
			amt = -amt
		}
		if amt == 0 {
			continue
		}
		due := 0
		dstr := ""
		if bd, ok := tdate(pick(r, "billdate", "date", "billdatevalue", "billdate")); ok {
			due = int(today.Sub(bd).Hours() / 24)
			if due < 0 {
				due = 0
			}
			dstr = bd.Format("02-Jan-2006")
		}
		p, ok := pm[party]
		if !ok {
			p = &Party{Name: party}
			pm[party] = p
		}
		switch ageBucket(due) {
		case "b0_30":
			p.B030 += ir(amt)
		case "b31_60":
			p.B3160 += ir(amt)
		case "b61_90":
			p.B6190 += ir(amt)
		case "b90p":
			p.B90p += ir(amt)
		}
		p.Total += ir(amt)
		p.Bills = append(p.Bills, BillEntry{Bill: pick(r, "bill", "billname", "name"), Date: dstr, Amount: ir(amt), Due: due})
	}
	out := Outstanding{Ageing: map[string]int{"b0_30": 0, "b31_60": 0, "b61_90": 0, "b90p": 0}}
	for _, p := range pm {
		out.Ageing["b0_30"] += p.B030
		out.Ageing["b31_60"] += p.B3160
		out.Ageing["b61_90"] += p.B6190
		out.Ageing["b90p"] += p.B90p
		out.Total += p.Total
		if p.Bills == nil {
			p.Bills = []BillEntry{}
		}
		out.Parties = append(out.Parties, *p)
	}
	sort.Slice(out.Parties, func(i, j int) bool { return out.Parties[i].Total > out.Parties[j].Total })
	if out.Parties == nil {
		out.Parties = []Party{}
	}
	return out
}

type NameAmt struct {
	Name   string `json:"name"`
	Amount int    `json:"amount"`
}
type MonthAmt struct {
	Month  string `json:"month"`
	Amount int    `json:"amount"`
}
type StockRow struct {
	Item  string `json:"item"`
	Qty   string `json:"qty"`
	Rate  int    `json:"rate"`
	Value int    `json:"value"`
}
type TBRow struct {
	Name  string `json:"name"`
	Group string `json:"group"`
	Dr    int    `json:"dr"`
	Cr    int    `json:"cr"`
}
type ExpGroup struct {
	Group   string    `json:"group"`
	Ledgers []NameAmt `json:"ledgers"`
}
type VchRow struct {
	Type   string `json:"type"`
	No     string `json:"no"`
	Date   string `json:"date"`
	Party  string `json:"party"`
	Amount int    `json:"amount"`
}

func exportData(encrypted bool, password string) error {
	today := time.Now()
	var errs []string
	if IMPORT_FILE != "" {
		say("[OK] Reading a Tally export file, no live request.")
	} else {
		say("Trying to reach Tally (localhost:9000)...")

		_, pingErr := tallyPost(builtinColl("List of Companies"))
		if pingErr != nil {
			say()
			say("[ERROR] Could not connect to Tally.")
			say("Reason:", pingErr)
			say()
			say("Check:")
			say("  1. Is TallyPrime open with a company loaded?")
			say("  2. F1 > Settings > Connectivity > Client/Server me")
			say("     is 'TallyPrime acts as' = Server and Port = 9000?")
			say("Ye screenshot Instinct ko WhatsApp pe bhej do.")
			return pingErr
		}
		say("[OK] Connected to Tally.")
		prog("Connected to Tally", 5)
	}
	company := CUR_COMPANY
	if IMPORT_FILE == "" {
		if c, _ := detectCompany(true); c != "" {
			company = c
			CUR_COMPANY = c
		}
	}
	SYNC_LOG = nil
	SYNC_RAW = nil
	FORM_INFO = nil
	BUSY = false
	WALK_STOPPED_DATE = ""
	INC_WALK_OK = false
	CACHE_USED = 0
	SYNC_ANSWERED, SYNC_NOROWS, SYNC_ERRORS, SYNC_UNPARSED = 0, 0, 0, 0
	// Period: pehle jo app me chuna gaya, warna company ka apna period.
	// Company ka apna period hi asli hai; koi period hard-code nahi hota.
	// From = jo baad me aata hai: STARTINGFROM ya is financial year ka 1 April.
	// To = ENDINGAT. Isse purane saal ka data apne aap bahar reh jaata hai.
	if PERIOD_FROM != "" && PERIOD_TO != "" {
		pf := PERIOD_FROM
		fyStart, _ := currentFY()
		if fyStart > pf {
			pf = fyStart
		}
		if FROM_DATE == "" {
			FROM_DATE = pf
		}
		if TO_DATE == "" {
			TO_DATE = PERIOD_TO
		}
		if FROM_DATE == pf && TO_DATE == PERIOD_TO {
			PERIOD_SOURCE = "from the Tally company"
		}
	}
	if TO_DATE == "" || FROM_DATE == "" {
		// Company period nahi mila: tab hi current financial year, aur box me
		// saaf likha jaata hai ki ye guess hai.
		fy, ft := currentFY()
		if FROM_DATE == "" {
			FROM_DATE = fy
		}
		if TO_DATE == "" {
			TO_DATE = ft
		}
		PERIOD_SOURCE = "current financial year (Tally did not give the company period)"
	}
	if PERIOD_SOURCE == "" {
		PERIOD_SOURCE = "chosen in the app"
	}
	booksFrom := FROM_DATE
	if company == "" {
		// 1.52: naam na mile to banate nahi. Jo asli naam pichhle sync se pata
		// hai wahi rakhte hain, warna khaali - taaki write ka raasta saaf
		// keh sake ki company pata nahi.
		company = lastKnownCompany()
		if company != "" {
			sayf("[OK] Company: %s (from the last sync; Tally did not give the name this time) | Period: %s to %s (%s)\n", company, FROM_DATE, TO_DATE, PERIOD_SOURCE)
		} else {
			sayf("[OK] Period: %s to %s (%s) | company name not known yet\n", FROM_DATE, TO_DATE, PERIOD_SOURCE)
		}
	} else {
		sayf("[OK] Company: %s | Period: %s to %s (%s)\n", company, FROM_DATE, TO_DATE, PERIOD_SOURCE)
		prog("Company: "+company, 10)
	}

	if IMPORT_FILE == "" && isOffline() {
		return errors.New(T(msgClosed))
	}
	// Sirf report names. Galat report name ka jawab saaf error hota hai aur
	// Tally me koi popup nahi aata; collection ID popup laa sakta hai.
	var stopMsg string
	reports := []string{"Day Book", "Sales Register", "Purchase Register", "Ledger Vouchers", "List of Accounts", "Trial Balance", "Stock Summary"}
	got := map[string][]map[string]string{}
	var answered []string
	importNote := ""
	// Plan C pehle: TallyPrime ka ODBC server, koi envelope nahi.
	if IMPORT_FILE == "" && (runtime.GOOS == "windows" || os.Getenv("HISAB_ODBC_FAKE") != "") {
		for _, l := range odbcProbe() {
			logSync(l)
		}
	}
	if IMPORT_FILE != "" {
		importNote = importTallyFile(got, &answered)
		if CUR_COMPANY != "" {
			company = CUR_COMPANY
		}
	}
	busyNote := false
	for _, rn := range reports {
		if IMPORT_FILE != "" || stopMsg != "" {
			break
		}
		if BUSY {
			busyNote = true
			break
		}
		// Day Book: pehle ek din ka probe (SVCURRENTDATE), phir din-dar-din.
		// Yahi raasta 9 Dec 2026 ko Rajiv ke TallyPrime par chala (357 voucher).
		var rows []map[string]string
		var bytes int
		var raw string
		var silent bool
		var msg string
		var err error
		if rn == "Day Book" {
			rows = dayBookRoute()
			if len(rows) > 0 {
				SYNC_ANSWERED++
				got[rn] = rows
				answered = append(answered, fmt.Sprintf("%s %d rows", rn, len(rows)))
				prog(fmt.Sprintf("%s: %d rows", rn, len(rows)), 45)
			} else {
				prog("Day Book: nothing", 25)
			}
			continue
		}
		t0 := time.Now()
		rows, bytes, raw, silent, msg, err, _ = reportTrial(rn, []string{"data"})
		elapsed := " " + secsText(time.Since(t0).Seconds())
		if raw != "" {
			SYNC_RAW = append(SYNC_RAW, rn+":\n"+raw)
		}
		// Balances ka saboot: jo request gayi aur jo jawab aaya, jaisa tha.
		if rn == "List of Accounts" || rn == "Trial Balance" {
			balDiagAdd(rn, LAST_REQ, raw, msg, len(rows), elapsed)
		}
		if silent {
			stopMsg = rn + ": " + errLine(err, msg)
			logSync(rn + ": " + fmt.Sprint(bytes) + " bytes, stopped - " + errLine(err, msg))
			say("[STOP] " + stopMsg)
			break
		}
		if len(rows) > 0 {
			SYNC_ANSWERED++
			logSync(shortLine(rn, bytes, len(rows), msg, errLine(err, msg)) + elapsed)
			got[rn] = rows
			answered = append(answered, fmt.Sprintf("%s %d rows", rn, len(rows)))
			sayf("[OK] %s: %d rows\n", rn, len(rows))
			prog(fmt.Sprintf("%s: %d rows", rn, len(rows)), 25)
		} else {
			SYNC_NOROWS++
			if msg != "" {
				SYNC_ERRORS++
			} else {
				SYNC_UNPARSED++
			}
			logSync(shortLine(rn, bytes, 0, msg, errLine(err, msg)) + elapsed)
			sayf("[--] %s: %s\n", rn, errLine(err, msg))
			prog(rn+": nothing", 20)
		}
	}
	if busyNote {
		logSync("Other reports skipped this sync: Tally did not answer the Day Book request, so it was left alone.")
	}
	ledgers := got["List of Accounts"]
	balFrom := "List of Accounts"
	if len(ledgers) == 0 {
		ledgers = got["Trial Balance"]
		balFrom = "Trial Balance"
	}
	// Closing balance: sirf wahi raasta jo Day Book par saabit hua - Tally ke
	// apne report id ke saath, date static variable ke saath. Kuch bhi answer
	// na kare to ledgers khaali rehte hain aur screen par balance nahi aata.
	BALANCE_SOURCE, BALANCE_PROBE = "", ""
	if len(ledgers) > 0 {
		BALANCE_SOURCE, BALANCE_PROBE = balFrom, "answered"
		logSync(fmt.Sprintf("Balances: Tally sent closing balances from its %s report (%d ledgers)", balFrom, len(ledgers)))
	} else if SYNC_ANSWERED > 0 && !isOffline() {
		if brows, bsrc := probeBalances(); len(brows) > 0 {
			ledgers = balancesAsLedgerRows(brows)
			BALANCE_SOURCE = bsrc
		}
	} else if isOffline() {
		BALANCE_PROBE = "offline"
	}
	vchRows := got["Day Book"]
	// Incremental: pehle se saved vouchers + is run me aaye naye. Poora saal
	// dobara nahi kheenchna padta, aur purana data kabhi nahi khota.
	if SYNC_MODE == "incremental" {
		if c, ok := loadVCache(); ok && len(c.Vouchers) > 0 && sameCompany(c.Company, company) {
			vchRows = mergeCache(c, vchRows)
			CACHE_USED = len(c.Vouchers)
			if !INC_WALK_OK && !INC_SKIP {
				logSync("Day Book did not answer this run - kept the " + itoa(len(c.Vouchers)) + " vouchers already saved")
			}
		}
	}
	if len(vchRows) == 0 {
		vchRows = append(append([]map[string]string{}, got["Sales Register"]...), got["Purchase Register"]...)
	}
	// 1.58: register ka apna jod - milaan ke liye, vouchers ke jod se alag.
	REG_AUDIT = map[string]interface{}{}
	for _, nm := range []string{"Sales Register", "Purchase Register"} {
		sum, n := 0.0, 0
		for _, r := range got[nm] {
			if r["_shape"] == "dsp" {
				sum += amtOf(pick(r, "closingbalance", "closingbalanceamount", "amount"))
				n++
			}
		}
		if n > 0 {
			REG_AUDIT[nm] = map[string]interface{}{"sum": sum, "rows": n}
		}
	}
	// Report display rows voucher nahi hote; unhe voucher list me na lo.
	kept := vchRows[:0]
	for _, r := range vchRows {
		if r["_shape"] != "dsp" {
			kept = append(kept, r)
		}
	}
	vchRows = kept
	var recRows, payRows, stockRows []map[string]string
	entryRows := got["Ledger Vouchers"]
	dashNote := ""
	if importNote != "" {
		dashNote = importNote
	} else if len(answered) > 0 {
		dashNote = "Reports that answered: " + strings.Join(answered, ", ") + "."
	} else {
		dashNote = "No report name returned rows on this Tally."
	}
	if len(entryRows) == 0 {
		dashNote += " Bank receipts and payments are counted by voucher type; no report gave voucher ledger entries, so the bank ledger is not confirmed."
	}
	dash := buildDash(vchRows, ledgers, entryRows, dashNote)
	// 1.62: is run ke ank - Sync screen inhi ko dikhata hai.
	SYNC_VOUCHERS = len(vchRows)
	SYNC_WITH_LINES = 0
	for _, r := range vchRows {
		if pick(r, "_ledgers") != "" {
			SYNC_WITH_LINES++
		}
	}

	// ---- ledgers ----
	var tb []TBRow
	var cashBank, salesLed, purchLed, incomeLines []NameAmt
	var debtorsFB, creditorsFB []Party
	expMap := map[string][]NameAmt{}
	plLedgers := 0
	for _, r := range ledgers {
		name := pick(r, "name", "ledgername")
		parent := pick(r, "parent", "parentgroup", "primarygroup")
		if name == "" {
			continue
		}
		closing := pickNum(r, "closing", "closingbalance", "closingbalanceamount")
		dr, cr := 0, 0
		if closing > 0 {
			dr = ir(closing)
		} else if closing < 0 {
			cr = ir(-closing)
		}
		tb = append(tb, TBRow{Name: name, Group: parent, Dr: dr, Cr: cr})
		pl := strings.ToLower(parent)
		abs := ir(closing)
		if abs < 0 {
			abs = -abs
		}
		switch {
		case pl == "cash-in-hand" || pl == "bank accounts" || pl == "bank od a/c" || pl == "bank o/d a/c":
			cashBank = append(cashBank, NameAmt{name, ir(closing)})
		case pl == "sundry debtors" && len(recRows) == 0:
			debtorsFB = append(debtorsFB, Party{Name: name, Dr: true, Total: abs, B030: abs, Bills: []BillEntry{}})
		case pl == "sundry creditors" && len(payRows) == 0:
			creditorsFB = append(creditorsFB, Party{Name: name, Dr: false, Total: abs, B030: abs, Bills: []BillEntry{}})
		case pl == "sales accounts":
			salesLed = append(salesLed, NameAmt{name, abs})
			plLedgers++
		case pl == "purchase accounts":
			purchLed = append(purchLed, NameAmt{name, abs})
			plLedgers++
		case pl == "direct expenses" || pl == "indirect expenses":
			expMap[parent] = append(expMap[parent], NameAmt{name, abs})
			plLedgers++
		case strings.Contains(pl, "income"):
			incomeLines = append(incomeLines, NameAmt{name, abs})
			plLedgers++
		}
	}
	sort.Slice(cashBank, func(i, j int) bool { return cashBank[i].Amount > cashBank[j].Amount })

	// ---- outstanding ----
	var debtors, creditors Outstanding
	if len(recRows) > 0 {
		debtors = buildOutstanding(recRows, today)
	} else {
		debtors = Outstanding{Ageing: map[string]int{"b0_30": 0, "b31_60": 0, "b61_90": 0, "b90p": 0}, Parties: debtorsFB}
		for _, p := range debtorsFB {
			debtors.Total += p.Total
			debtors.Ageing["b0_30"] += p.Total
		}
	}
	if len(payRows) > 0 {
		creditors = buildOutstanding(payRows, today)
	} else {
		creditors = Outstanding{Ageing: map[string]int{"b0_30": 0, "b31_60": 0, "b61_90": 0, "b90p": 0}, Parties: creditorsFB}
		for _, p := range creditorsFB {
			creditors.Total += p.Total
			creditors.Ageing["b0_30"] += p.Total
		}
	}

	// ---- vouchers: monthly + recent ----
	type ym struct{ y, m int }
	salesM := map[ym]float64{}
	purchM := map[ym]float64{}
	type rv struct {
		VchRow
		d time.Time
	}
	var recent []rv
	for _, r := range vchRows {
		d, ok := tdate(pick(r, "date", "voucherdate"))
		if !ok {
			continue
		}
		amt := pickNum(r, "amount", "voucheramount")
		if amt < 0 {
			amt = -amt
		}
		if amt == 0 {
			continue
		}
		typ := strings.ToLower(pick(r, "type", "vouchertypename", "vchtype"))
		k := ym{d.Year(), int(d.Month())}
		switch typ {
		case "sales":
			salesM[k] += amt
		case "purchase":
			purchM[k] += amt
		}
		if typ == "sales" || typ == "purchase" || typ == "receipt" || typ == "payment" || typ == "journal" {
			recent = append(recent, rv{VchRow{Type: pick(r, "type", "vouchertypename", "vchtype"), No: pick(r, "no", "vouchernumber"), Date: d.Format("02-Jan-2006"), Party: pick(r, "party", "partyledgername", "ledgername"), Amount: ir(amt)}, d})
		}
	}
	mkMonthly := func(m map[ym]float64) []MonthAmt {
		var keys []ym
		for k := range m {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].y != keys[j].y {
				return keys[i].y < keys[j].y
			}
			return keys[i].m < keys[j].m
		})
		out := []MonthAmt{}
		for _, k := range keys {
			out = append(out, MonthAmt{Month: fmt.Sprintf("%s %d", MONTHS[k.m-1], k.y), Amount: ir(m[k])})
		}
		return out
	}
	salesMonthly := mkMonthly(salesM)
	purchMonthly := mkMonthly(purchM)
	sort.Slice(recent, func(i, j int) bool { return recent[i].d.After(recent[j].d) })
	var recentOut []VchRow
	for i, r := range recent {
		if i >= 25 {
			break
		}
		recentOut = append(recentOut, r.VchRow)
	}
	if recentOut == nil {
		recentOut = []VchRow{}
	}

	// ---- stock ----
	var stock []StockRow
	for _, r := range stockRows {
		v := pickNum(r, "value", "closingvalue", "amount")
		if v < 0 {
			v = -v
		}
		if v == 0 {
			continue
		}
		stock = append(stock, StockRow{Item: pick(r, "item", "stockitemname", "name"), Qty: pick(r, "qty", "closingbalance", "closingqty"), Rate: ir(pickNum(r, "rate", "closingrate")), Value: ir(v)})
	}
	sort.Slice(stock, func(i, j int) bool { return stock[i].Value > stock[j].Value })
	if len(stock) > 50 {
		stock = stock[:50]
	}
	if stock == nil {
		stock = []StockRow{}
	}

	// ---- pnl ----
	sumNA := func(a []NameAmt) int {
		s := 0
		for _, x := range a {
			s += x.Amount
		}
		return s
	}
	totalSales := sumNA(salesLed)
	totalPurch := sumNA(purchLed)
	totalDirect := sumNA(expMap["Direct Expenses"])
	totalIndirect := sumNA(expMap["Indirect Expenses"])
	otherIncome := sumNA(incomeLines)
	gross := totalSales + otherIncome - totalPurch - totalDirect
	net := gross - totalIndirect
	pnlIncome := []NameAmt{}
	if totalSales > 0 {
		pnlIncome = append(pnlIncome, NameAmt{"Sales Accounts", totalSales})
	}
	pnlIncome = append(pnlIncome, incomeLines...)
	pnlExpense := []NameAmt{}
	if totalPurch > 0 {
		pnlExpense = append(pnlExpense, NameAmt{"Purchase Accounts", totalPurch})
	}
	pnlExpense = append(pnlExpense, NameAmt{"Direct Expenses", totalDirect}, NameAmt{"Indirect Expenses", totalIndirect})

	// ---- expenses ----
	var expGroups []ExpGroup
	var gnames []string
	for g := range expMap {
		gnames = append(gnames, g)
	}
	sort.Strings(gnames)
	for _, g := range gnames {
		expGroups = append(expGroups, ExpGroup{Group: g, Ledgers: expMap[g]})
	}
	if expGroups == nil {
		expGroups = []ExpGroup{}
	}

	// ---- balance sheet (approx) ----
	liabGroups := map[string]bool{"capital account": true, "reserves & surplus": true, "secured loans": true,
		"unsecured loans": true, "current liabilities": true, "sundry creditors": true, "duties & taxes": true, "provisions": true}
	assetGroups := map[string]bool{"fixed assets": true, "investments": true, "current assets": true,
		"stock-in-hand": true, "sundry debtors": true, "cash-in-hand": true, "bank accounts": true,
		"deposits (asset)": true, "loans & advances (asset)": true}
	liabMap := map[string]int{}
	assetMap := map[string]int{}
	for _, r := range ledgers {
		name := pick(r, "name", "ledgername")
		if name == "" {
			continue
		}
		pl := strings.ToLower(pick(r, "parent", "parentgroup", "primarygroup"))
		closing := pickNum(r, "closing", "closingbalance", "closingbalanceamount")
		abs := ir(closing)
		if abs < 0 {
			abs = -abs
		}
		if liabGroups[pl] {
			liabMap[name] += abs
		} else if assetGroups[pl] {
			assetMap[name] += abs
		}
	}
	bsLedgers := len(liabMap) + len(assetMap)
	collapse := func(m map[string]int) []NameAmt {
		var out []NameAmt
		for k, v := range m {
			out = append(out, NameAmt{k, v})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Amount > out[j].Amount })
		if len(out) > 15 {
			out = out[:15]
		}
		if out == nil {
			out = []NameAmt{}
		}
		return out
	}

	if tb == nil {
		tb = []TBRow{}
	}
	if salesLed == nil {
		salesLed = []NameAmt{}
	}
	if cashBank == nil {
		cashBank = []NameAmt{}
	}

	anyBills := func(o Outstanding) bool {
		for _, p := range o.Parties {
			if len(p.Bills) > 0 {
				return true
			}
		}
		return false
	}
	billwise := anyBills(debtors) || anyBills(creditors)

	debtorsFrom := "from Tally's closing balances"
	if len(recRows) > 0 {
		debtorsFrom = "from Tally's receivables report"
	}
	creditorsFrom := "from Tally's closing balances"
	if len(payRows) > 0 {
		creditorsFrom = "from Tally's payables report"
	}

	vouchersFull, withLines, withUdf := buildVouchers(vchRows)
	now := time.Now().Format("2006-01-02 15:04")
	finYear := ""
	if booksFrom != "" {
		finYear = "Books from " + booksFrom
	}

	data := map[string]interface{}{
		"app_name":           APP_NAME,
		"company":            company,
		"is_sample":          false,
		"generated_at":       now,
		"fin_year":           finYear,
		"snapshot_id":        fmt.Sprintf("SNAP-%s", time.Now().Format("20060102-150405")),
		"sales_monthly":      salesMonthly,
		"sales_by_ledger":    salesLed,
		"purchases_monthly":  purchMonthly,
		"debtors":            debtors,
		"creditors":          creditors,
		"cash_bank":          cashBank,
		"balance_source":     BALANCE_SOURCE,
		"balance_probe":      BALANCE_PROBE,
		"balance_diag":       BAL_DIAG,
		"expenses":           expGroups,
		"stock":              stock,
		"pnl":                map[string]interface{}{"income": pnlIncome, "expense": pnlExpense, "gross_profit": gross, "net_profit": net},
		"pnl_read":           plLedgers > 0,
		"balance_sheet_read": bsLedgers > 0,
		"bs_assets_read":     len(assetMap) > 0,
		"bs_liab_read":       len(liabMap) > 0,
		"ledgers_read":       len(ledgers),
		"debtors_from":       debtorsFrom,
		"billwise":           billwise,
		"creditors_from":     creditorsFrom,
		"balance_sheet":      map[string]interface{}{"liabilities": collapse(liabMap), "assets": collapse(assetMap)},
		// 1.57: stock ka opening/closing Tally se - vouchers se jod kar nahi.
		"stock_tally":         stockBalancesFromSync(got["Stock Summary"]),
		"trial_balance":       tb,
		"recent_vouchers":     recentOut,
		"vouchers":            vouchersFull,
		"vouchers_count":      len(vouchersFull),
		"vouchers_with_lines": withLines,
		"vouchers_with_udf":   withUdf,
		"dash":                dash,
	}

	RESULT_DATA = data
	dataGen.Add(1)
	prog("Data ready, writing the file", 90)
	blob, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	// Cloud publish isi plain payload ko lock karke bhejta hai, taaki jo file
	// PC par likhi gayi wahi cloud par jaaye. (Ye variable console build me bhi
	// chahiye, isliye yahan declare hai.)
	CLOUD_PLAIN = blob

	dir := filepath.Join(BASE_DIR, PRIVATE_DIR)
	os.MkdirAll(dir, 0755)

	var outPath string
	if encrypted {
		enc, err := encryptJSON(blob, password)
		if err != nil {
			return err
		}
		outPath = filepath.Join(dir, "hisab-data.enc.json")
		if err := writeFileAtomic(outPath, enc); err != nil {
			return err
		}
	} else {
		outPath = filepath.Join(dir, OUT_FILE)
		if err := writeFileAtomic(outPath, blob); err != nil {
			return err
		}
	}

	// Cache: agli baar sirf aakhri date ke baad ke din poochhne ke liye.
	// Walk beech me ruka ho to LastDate aage nahi badhta, taaki chhoote din
	// agle run me phir maange jaayein.
	if INC_WALK_OK || INC_SKIP {
		old, hadOld := loadVCache()
		last := ""
		if hadOld && sameCompany(old.Company, company) {
			last = old.LastDate
		}
		if INC_WALK_OK {
			// Poora sync: LastDate naye set se hi bane, purane se nahi. Warna
			// clean-up ke baad chhoote din dobara kabhi nahi maange jaate.
			m := maxVoucherYMD(vchRows)
			if SYNC_MODE == "full" || m > last {
				last = m
			}
		}
		// "Sirf jo badla" view ke liye is run ka farak. Pehli baar sab kuch naya
		// hai, isliye purana set khaali maana jaata hai.
		prev := old.Vouchers
		if !hadOld {
			prev = nil
		}
		added, changed, removed := diffVouchers(prev, vchRows)
		saveChangeRecord(SYNC_MODE, added, changed, removed)
		if cerr := saveVCache(vcache{Company: company, PeriodFrom: booksFrom, PeriodTo: TO_DATE,
			LastDate: last, Vouchers: vchRows}); cerr != nil {
			logSync("Voucher cache could not be saved: " + cerr.Error())
		}
	}

	if stopMsg != "" {
		say()
		say("Stopped: " + stopMsg)
		return errors.New(stopMsg)
	}
	// Har request ka record: data file ke paas, aur diagnostics box me bhi.
	logPath := filepath.Join(dir, "sync-requests.log")
	var lb strings.Builder
	fmt.Fprintf(&lb, "Munshiji - sync at %s\nCompany: %s\nPeriod: %s to %s\n\n",
		time.Now().Format("2006-01-02 15:04:05"), CUR_COMPANY, FROM_DATE, TO_DATE)
	for _, l := range SYNC_LOG {
		lb.WriteString(l + "\n")
	}
	lb.WriteString("\n--- raw answers ---\n")
	for _, l := range SYNC_RAW {
		lb.WriteString(l + "\n")
	}
	os.WriteFile(logPath, []byte(lb.String()), 0644)

	cloudAfterSync()
	snapAfterSync()
	say()
	say("[DONE] Private data file written:")
	say("  " + outPath)
	if encrypted {
		say("  (ENCRYPTED: nobody can open it without the password)")
	}
	say()
	say("Ab:")
	say("  1. Ye file phone me laao (cable / khud ko WhatsApp / private Drive).")
	say("  2. Phone me Munshiji app kholo > 'Import data file' > ye file chuno.")
	say("  3. Data is saved only on the phone; it is never uploaded.")
	say()
	say("IMPORTANT: never upload this file to GitHub.")
	say("Port 9000 ko internet pe KABHI mat kholo (na forward, na tunnel).")
	prog("Done", 100)
	if len(errs) > 0 {
		say()
		say("Kuch parts fail hue (data ka wo hissa khaali dikhega):")
		for _, e := range errs {
			say("  -", e)
		}
		say("Send this message to Instinct; it will be fixed.")
	}
	return nil
}

// ---------- entries import (phone se PC) ----------
type Entry struct {
	ID        string  `json:"id"`
	Type      string  `json:"type"` // receipt | payment | sales
	Date      string  `json:"date"` // yyyy-mm-dd
	Party     string  `json:"party"`
	Amount    float64 `json:"amount"`
	Narration string  `json:"narration"`
	ToLedger  string  `json:"to_ledger"` // cash/bank ledger, optional
}
type Batch struct {
	BatchID   string  `json:"batch_id"`
	CreatedAt string  `json:"created_at"`
	Entries   []Entry `json:"entries"`
}

func voucherXML(e Entry, defCash, defSales string) string {
	d := strings.ReplaceAll(e.Date, "-", "")
	nar := xesc(e.Narration)
	if nar == "" {
		nar = "Munshiji se"
	}
	party := xesc(e.Party)
	var vchType, l1, l2 string
	var amt1, amt2 float64
	switch strings.ToLower(e.Type) {
	case "receipt":
		vchType = "Receipt"
		l1 = defCash
		if e.ToLedger != "" {
			l1 = xesc(e.ToLedger)
		}
		l2 = party
		amt1 = -e.Amount // l1 debit
		amt2 = e.Amount
	case "payment":
		vchType = "Payment"
		l1 = party
		l2 = defCash
		if e.ToLedger != "" {
			l2 = xesc(e.ToLedger)
		}
		amt1 = -e.Amount // party debit
		amt2 = e.Amount
	case "sales":
		vchType = "Sales"
		l1 = party
		l2 = defSales
		amt1 = -e.Amount // party debit
		amt2 = e.Amount
	default:
		return ""
	}
	return fmt.Sprintf(`<VOUCHER VCHTYPE="%s" ACTION="Create"><DATE>%s</DATE><NARRATION>%s</NARRATION><VOUCHERTYPENAME>%s</VOUCHERTYPENAME><PARTYLEDGERNAME>%s</PARTYLEDGERNAME><ALLLEDGERENTRIES.LIST><LEDGERNAME>%s</LEDGERNAME><ISDEEMEDPOSITIVE>Yes</ISDEEMEDPOSITIVE><AMOUNT>%.2f</AMOUNT></ALLLEDGERENTRIES.LIST><ALLLEDGERENTRIES.LIST><LEDGERNAME>%s</LEDGERNAME><ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE><AMOUNT>%.2f</AMOUNT></ALLLEDGERENTRIES.LIST></VOUCHER>`,
		vchType, d, nar, vchType, party, l1, amt1, l2, amt2)
}

func importRequestXML(entries []Entry, defCash, defSales string) string {
	var msgs string
	for _, e := range entries {
		v := voucherXML(e, defCash, defSales)
		if v == "" {
			continue
		}
		msgs += "<TALLYMESSAGE xmlns:UDF=\"TallyUDF\">" + v + "</TALLYMESSAGE>"
	}
	return `<ENVELOPE><HEADER><TALLYREQUEST>Import Data</TALLYREQUEST></HEADER><BODY><IMPORTDATA><REQUESTDESC><REPORTNAME>Vouchers</REPORTNAME><STATICVARIABLES><SVCURRENTCOMPANY></SVCURRENTCOMPANY></STATICVARIABLES></REQUESTDESC><REQUESTDATA>` + msgs + `</REQUESTDATA></IMPORTDATA></BODY></ENVELOPE>`
}

func parseImportResult(resp string) (created, errors int, errMsgs []string) {
	root, err := parseXML([]byte(resp))
	if err != nil {
		return 0, 0, []string{"the reply could not be parsed"}
	}
	var walk func(n *Node)
	walk = func(n *Node) {
		switch strings.ToUpper(n.Name) {
		case "CREATED":
			created += int(num(n.Text))
		case "ERRORS":
			errors += int(num(n.Text))
		case "LINEERROR":
			if t := strings.TrimSpace(n.Text); t != "" {
				errMsgs = append(errMsgs, t)
			}
		}
		for _, k := range n.Kids {
			walk(k)
		}
	}
	walk(root)
	return
}

var stdinReader = bufio.NewReader(os.Stdin)

func readLine(r *bufio.Reader, prompt string) string {
	fmt.Print(prompt)
	s, _ := r.ReadString('\n')
	return strings.TrimSpace(s)
}

func importEntries() {
	r := stdinReader
	dir := filepath.Join(BASE_DIR, PRIVATE_DIR)

	// entries file dhundo
	var candidates []string
	for _, d := range []string{dir, BASE_DIR} {
		matches, _ := filepath.Glob(filepath.Join(d, "hisab-entries-*.json*"))
		candidates = append(candidates, matches...)
	}
	if len(candidates) == 0 {
		say("No entries file found.")
		say("Phone app se 'Export for Tally' karke bani file (hisab-entries-...json)")
		say("is folder me rakho:")
		say("  " + dir)
		return
	}
	say("Entries file(s) found:")
	for i, c := range candidates {
		sayf("  %d. %s\n", i+1, filepath.Base(c))
	}
	pick := 0
	if len(candidates) > 1 {
		ans := readLine(r, "Which file should I open? Type the number: ")
		n, err := strconv.Atoi(ans)
		if err != nil || n < 1 || n > len(candidates) {
			say("Wrong number.")
			return
		}
		pick = n - 1
	}
	path := candidates[pick]
	raw, err := os.ReadFile(path)
	if err != nil {
		say("Could not open the file:", err)
		return
	}

	var batch Batch
	if err := json.Unmarshal(raw, &batch); err != nil || batch.BatchID == "" {
		// shayad encrypted hai
		say("This file looks ENCRYPTED.")
		pass := readLine(r, "Type the password (the one set on the phone): ")
		plain, derr := decryptJSON(raw, pass)
		if derr != nil {
			say("[ERROR]", derr)
			return
		}
		if err := json.Unmarshal(plain, &batch); err != nil || batch.BatchID == "" {
			say("[ERROR] decrypted, but it does not look like an entries file.")
			return
		}
	}

	say()
	sayf("Batch: %s (%s)\n", batch.BatchID, batch.CreatedAt)
	sayf("Entries: %d\n", len(batch.Entries))
	say(strings.Repeat("-", 56))
	amt := func(f float64) string { return fmt.Sprintf("%.2f", f) }
	for i, e := range batch.Entries {
		sayf("%2d. %-8s | %s | %-25s | Rs %s\n    %s\n", i+1, strings.ToUpper(e.Type), e.Date, e.Party, amt(e.Amount), e.Narration)
	}
	say(strings.Repeat("-", 56))

	// pehle se imported?
	batchesPath := filepath.Join(dir, BATCHES_FILE)
	imported := map[string]interface{}{}
	if b, err := os.ReadFile(batchesPath); err == nil {
		json.Unmarshal(b, &imported)
	}
	if _, dup := imported[batch.BatchID]; dup {
		say("IMPORTANT: this batch was ALREADY sent to Tally before.")
		ans := readLine(r, "Send it again? Duplicate entries will be created. (FORCE / Enter=skip): ")
		if ans != "FORCE" {
			say("Skipped. Nothing was done.")
			return
		}
	}

	defCash := readLine(r, "Cash/Bank ledger name exactly as in Tally [Cash]: ")
	if defCash == "" {
		defCash = "Cash"
	}
	defSales := readLine(r, "Sales ledger ka naam [Sales]: ")
	if defSales == "" {
		defSales = "Sales"
	}

	say()
	say("ZAROORI: aage badhne se pehle Tally me is company ka BACKUP lo.")
	say("(Gateway of Tally > Company Info > Backup)")
	say("First time? Try it in a TEST company.")
	ans := readLine(r, "Backup done and the entries above are correct? Type YES to write them into Tally: ")
	if ans != "YES" {
		say("Stopped. Nothing was written to Tally.")
		return
	}

	// Tally ko bhejo (batch-wise, taake error mile to pata chale)
	say("Sending to Tally...")
	totalCreated := 0
	var failed []string
	for i, e := range batch.Entries {
		req := importRequestXML([]Entry{e}, defCash, defSales)
		resp, err := tallyPost(req)
		if err != nil {
			say("[ERROR] Could not connect to Tally:", err)
			say("Is Tally open? Is a company open? Is server mode on?")
			return
		}
		created, errsN, msgs := parseImportResult(resp)
		if created == 1 {
			totalCreated++
			sayf("  [OK] %d/%d %s Rs %.2f\n", i+1, len(batch.Entries), e.Type, e.Amount)
		} else {
			failed = append(failed, fmt.Sprintf("%d. %s %s Rs %.2f", i+1, e.Type, e.Date, e.Amount))
			sayf("  [FAIL] %d/%d %s\n", i+1, len(batch.Entries), e.Type)
			for _, m := range msgs {
				say("         Tally:", m)
			}
			if len(msgs) == 0 {
				say("         Tally reply:", firstChars(resp, 300))
			}
			_ = errsN
		}
	}

	say()
	sayf("Result: %d entries created in Tally, %d failed.\n", totalCreated, len(failed))
	if totalCreated > 0 && len(failed) == 0 {
		imported[batch.BatchID] = map[string]string{"imported_at": time.Now().Format("2006-01-02 15:04"), "count": fmt.Sprintf("%d", totalCreated)}
		b, _ := json.MarshalIndent(imported, "", "  ")
		os.WriteFile(batchesPath, b, 0644)
		say("The batch is recorded as imported (it will not be sent again).")
	}
	if len(failed) > 0 {
		say("Fail hui entries:")
		for _, f := range failed {
			say("  " + f)
		}
		say("Ye message Instinct ko bhej do.")
	}
	say("Now open Day Book in Tally and check the entries.")
}

// writeFileAtomic: pehle .tmp me likho, phir rename. Bijli jaaye ya app band
// ho jaye to purani poori file bachi rehti hai, aadhi-adhoori nahi.
func writeFileAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---- voucher detail: poori voucher, lines aur UDF ke saath ----
// Ye wahi data hai jo Tally ne bheja; kuch bhi anumaan se nahi bharti.
type VLine struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
	Dr     bool    `json:"dr"`
}
type VItem struct {
	Item    string  `json:"item"`
	Qty     string  `json:"qty"`
	Rate    float64 `json:"rate"`
	Amount  float64 `json:"amount"`
	Godown  string  `json:"godown,omitempty"`
	Udf     string  `json:"udf,omitempty"`
	HSN     string  `json:"hsn,omitempty"`
	GST     string  `json:"gst,omitempty"`
	GSTFrom string  `json:"gst_from,omitempty"` // rate kahan se aaya
	Desc    string  `json:"desc,omitempty"`
	Bags    []Bag   `json:"bags,omitempty"` // bori number + uska vajan, jaisa type kiya
}

// Bag: ek bori. Number Tally ke apne field se, vajan uske apne field se.
// Kabhi joda nahi jaata, kabhi number khud nahi banaya jaata.
type Bag struct {
	No     string `json:"no,omitempty"`
	Weight string `json:"weight"`
}

// WeightBlock: bill par chhapte chaar wajan field, aur ek cross-check jo
// hum khud karte hain (gross - less total) taaki dono me farak chhup na jaye.
type WeightBlock struct {
	Gross          string            `json:"gross,omitempty"`            // SHGRANDTOTAL
	LessPerBag     string            `json:"less_per_bag,omitempty"`     // SHWEIGHTLESS
	LessTotal      string            `json:"less_total,omitempty"`       // SHWEIGHTLESST
	Nett           string            `json:"nett,omitempty"`             // VMETERTOTAL
	GrossMinusLess string            `json:"gross_minus_less,omitempty"` // humara hisaab
	Agrees         bool              `json:"agrees"`                     // dono barabar
	CheckKnown     bool              `json:"check_known"`                // dono the to compare hua
	BagCount       int               `json:"bag_count,omitempty"`
	BagsLine       string            `json:"bags_line,omitempty"` // ek line, bill ke kram me
	BagsNote       string            `json:"bags_note,omitempty"` // jab line na ban sake
	BagsSum        string            `json:"bags_sum,omitempty"`  // humara jod
	BagsSumAgrees  bool              `json:"bags_sum_agrees"`     // jod = gross
	BagsSumChecked bool              `json:"bags_sum_checked"`    //
	Sources        map[string]string `json:"sources,omitempty"`
}
type VoucherFull struct {
	Type      string            `json:"type"`
	No        string            `json:"no"`
	Date      string            `json:"date"`
	DateISO   string            `json:"date_iso"`
	Party     string            `json:"party"`
	Narration string            `json:"narration,omitempty"`
	Amount    float64           `json:"amount"`
	Ledgers   []VLine           `json:"ledgers,omitempty"`
	Items     []VItem           `json:"items,omitempty"`
	Udf       map[string]string `json:"udf,omitempty"`
	UdfRaw    string            `json:"udf_raw,omitempty"` // jaisa file me likha hai, kram me
	Fields    map[string]string `json:"fields,omitempty"`
	Computed  map[string]string `json:"computed,omitempty"`
	Weight    *WeightBlock      `json:"weight,omitempty"`
	Bill      []BillRow         `json:"bill,omitempty"`
	Money     *bool             `json:"money,omitempty"` // 1.57: paisa hilata hai ya nahi
}

func splitLines(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func buildVouchers(rows []map[string]string) (out []VoucherFull, withLines, withUdf int) {
	for _, r := range rows {
		ds := pick(r, "date", "voucherdate")
		d, ok := tdate(ds)
		if !ok {
			continue
		}
		amt := pickNum(r, "amount", "voucheramount")
		if amt < 0 {
			amt = -amt
		}
		v := VoucherFull{
			Type:      pick(r, "type", "vouchertypename", "vchtype"),
			No:        pick(r, "no", "vouchernumber"),
			Date:      d.Format("02-Jan-2006"),
			DateISO:   d.Format("2006-01-02"),
			Party:     pick(r, "party", "partyledgername", "ledgername"),
			Narration: strings.TrimSpace(pick(r, "narration")),
			Amount:    math.Round(amt*100) / 100,
		}
		for _, ln := range splitLines(r["_ledgers"]) {
			f := strings.Split(ln, "\t")
			if len(f) < 3 {
				continue
			}
			v.Ledgers = append(v.Ledgers, VLine{Name: f[0], Amount: parseF(f[1]), Dr: f[2] == "D"})
		}
		for _, ln := range splitLines(r["_items"]) {
			f := strings.Split(ln, "\t")
			if len(f) < 4 {
				continue
			}
			it := VItem{Item: f[0], Qty: f[1], Rate: parseF(f[2]), Amount: parseF(f[3])}
			if len(f) > 4 {
				it.Godown = f[4]
			}
			if len(f) > 5 {
				it.Udf = f[5]
			}
			if len(f) > 6 {
				for _, kv := range strings.Split(f[6], ";") {
					kvp := strings.SplitN(kv, "=", 2)
					if len(kvp) != 2 {
						continue
					}
					switch kvp[0] {
					case "HSN":
						it.HSN = kvp[1]
					case "GST":
						it.GST = kvp[1]
					case "DESC":
						it.Desc = kvp[1]
					}
				}
			}
			it.Bags = bagsOf(it.Udf)
			v.Items = append(v.Items, it)
		}
		v.UdfRaw = r["_udf"]
		for _, ln := range splitLines(r["_udf"]) {
			f := strings.SplitN(ln, "\t", 2)
			if len(f) == 2 && f[0] != "" {
				if v.Udf == nil {
					v.Udf = map[string]string{}
				}
				v.Udf[f[0]] = f[1]
			}
		}
		if len(v.Ledgers) > 0 || len(v.Items) > 0 {
			withLines++
		}
		for _, ln := range splitLines(r["_fields"]) {
			f := strings.SplitN(ln, "\t", 2)
			if len(f) == 2 && f[0] != "" {
				if v.Fields == nil {
					v.Fields = map[string]string{}
				}
				v.Fields[f[0]] = f[1]
			}
		}
		// GST%: jo Tally ne bheja wahi; na bheja ho to CGST/SGST lines se,
		// aur screen par likha jaata hai ki kahan se aaya.
		for i := range v.Items {
			v.Items[i].GST, v.Items[i].GSTFrom = gstForVoucher(&v, v.Items[i])
		}
		v.Weight = weightOf(&v)
		v.Computed = computedFields(&v)
		v.Bill = billOf(&v)
		if len(v.Udf) > 0 {
			withUdf++
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DateISO > out[j].DateISO })
	if len(out) > 20000 {
		out = out[:20000]
	}
	return
}

// computedFields: wahi cheezein jo Tally ne bheji hi nahi, aur hum khud
// nikaal rahe hain. Screen par saaf likha jaata hai ki ye hisaab yahan hua.
func computedFields(v *VoucherFull) map[string]string {
	out := map[string]string{}
	// Dalali: uske TDL ka apna niyam - jis ledger ke naam me "Dalali" ho.
	var dalNames []string
	tot := 0.0
	for _, l := range v.Ledgers {
		if strings.Contains(strings.ToLower(l.Name), "dalali") {
			dalNames = append(dalNames, l.Name)
			tot += math.Abs(l.Amount)
		}
	}
	if len(dalNames) > 0 && tot > 0 {
		out["Dalali (Brokerage)"] = fmt.Sprintf("%s, added up from ledger %s", trimNum(tot), strings.Join(dalNames, ", "))
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func trimNum(f float64) string {
	s := strconv.FormatFloat(f, 'f', 2, 64)
	return s
}

func parseF(s string) float64 {
	var f float64
	fmt.Sscanf(strings.TrimSpace(s), "%f", &f)
	return f
}
