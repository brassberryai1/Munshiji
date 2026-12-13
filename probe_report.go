//go:build !console

package main

// probe_report.go - "Tally se kya mil sakta hai" ki ek hi button wali jaanch.
// Sirf built-in collection naam, ek ke baad ek, koi TDL nahi. Har jawab ka
// rows/bytes/status aur tag ke NAAM gine jaate hain - value kabhi nahi.
// Ye kabhi apne aap nahi chalta: sirf Settings ke button se.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type probeCollection struct {
	Name  string   `json:"name"`
	Kind  string   `json:"kind"` // collection | report
	Risk  string   `json:"risk,omitempty"`
	OK    bool     `json:"ok"`
	Rows  int      `json:"rows"`
	Bytes int      `json:"bytes"`
	Secs  float64  `json:"secs"`
	Error string   `json:"error,omitempty"`
	Tags  []string `json:"tags,omitempty"`
}

type fieldHit struct {
	Field   string `json:"field"`
	Found   bool   `json:"found"`
	Route   string `json:"route"`
	Count   int    `json:"count"`
	Example string `json:"example,omitempty"` // sirf naam, value nahi
}

type probeReport struct {
	RanAt         string            `json:"ran_at"`
	Company       string            `json:"company"`
	Collections   []probeCollection `json:"collections"`
	VoucherTypes  []NameCount       `json:"voucher_types"`
	UdfVoucher    []NameCount       `json:"udf_voucher"`
	UdfItem       []NameCount       `json:"udf_item"`
	Units         []string          `json:"units"`
	StockGroups   []string          `json:"stock_groups"`
	Groups        []string          `json:"ledger_groups"`
	BrokerLedgers []string          `json:"broker_ledgers"`
	ProbeLedgers  []string          `json:"-"`
	Narration     map[string]int    `json:"narration_hits"`
	Fields        []fieldHit        `json:"fields"`
	Note          string            `json:"note"`
	VouchersSeen  int               `json:"vouchers_seen"`
}

type NameCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Field dhoondhne ke shabd. Naam par match, value par nahi.
var fieldWords = []struct {
	Field string
	Words []string
}{
	{"gross weight", []string{"gross", "grwt", "grosswt", "gross weight", "grossweight", "shgrandtotal", "eigrossqty"}},
	{"less (deduction)", []string{"less", "deduction", "kami", "ghata", "shweightlesst", "shweightless", "lessqty"}},
	{"nett weight", []string{"nett", "netwt", "net wt", "net weight", "netweight", "shnettweight", "vmetertotal"}},
	{"weight of each bag", []string{"bag", "bori", "bora", "bagweight", "perbag", "wtperbag", "bagwt", "vmeter"}},
	{"broker name", []string{"broker", "dalal", "arhatiya", "arhatdar", "adhatiya", "salesmanname", "vchsalesman"}},
	{"brokerage", []string{"brokerage", "dalali", "commission", "arhat", "dami", "brokgeratest", "brokerageratest", "tdlfreight"}},
	{"transport", []string{"transport", "transporter", "truck", "gaadi", "gadi", "vehicle", "lrno", "lr no", "freight", "bhada", "despatchthrough", "basicfinaldestination", "basicshippedby"}},
}

func hasWord(hay string, words []string) bool {
	h := fieldNorm(hay) // "VMETERTOTAL DESC" -> "vmetertotal"
	for _, w := range words {
		if strings.Contains(h, w) {
			return true
		}
	}
	return false
}

// isTimeoutErr: kya ye "Tally chup raha" wali galti hai (connection refused nahi).
func isTimeoutErr(err error) bool {
	if err == nil {
		return false
	}
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "deadline exceeded") || strings.Contains(m, "timeout") ||
		strings.Contains(m, "client.timeout") || strings.Contains(m, "awaiting headers")
}

// probeErrorText: user ko wahi dikhta hai jo hua, bina technical shabd.
func probeErrorText(err error) string {
	if isTimeoutErr(err) {
		return "Tally did not answer. If Tally is showing a box asking about an error, press OK and press again. Nothing was changed in Tally."
	}
	return firstChars(err.Error(), 160)
}

// runProbe: sirf built-in collection naam, ek-ek karke. Pehli refusal par ruk
// jaata hai (Tally ek waqt me ek request sunta hai).
func runProbe() probeReport {
	rep := probeReport{RanAt: time.Now().Format("02 Jan 2006, 15:04"), Company: CUR_COMPANY,
		Narration: map[string]int{}, Fields: []fieldHit{}}

	type want struct {
		name string
		kind string
		risk string
	}
	// Sirf wahi paanch list jo uske Tally par asli me jawab de chuki hain.
	// Baaki koi bhi collection naam Tally me modal "Error in TDL" popup kholta
	// hai (10 Dec 2026 ko List of Units par proof hua), aur wo popup aadmi ke
	// OK dabane tak sab kuch rok deta hai. Isliye unhe bhejte hi nahi.
	list := []want{
		{"List of Ledgers", "collection", ""},
		{"List of Groups", "collection", ""},
		{"List of Stock Items", "collection", ""},
		{"List of Stock Groups", "collection", ""},
		{"List of Voucher Types", "collection", ""},
	}

	ledgerNames := []string{}
	PROBE_MODE = true
	defer func() { PROBE_MODE = false }()
	timeouts := 0 // lagataar kitni baar Tally chup raha
	probeStart := time.Now()
	for _, w := range list {
		if time.Since(probeStart) > 60*time.Second {
			rep.Collections = append(rep.Collections, probeCollection{
				Name: "stopped", Kind: "note",
				Error: "This check has been running for a minute, so the rest were not sent. Nothing was changed in Tally.",
			})
			break
		}
		pc := probeCollection{Name: w.name, Kind: w.kind, Risk: w.risk}
		var rows []map[string]string
		t0 := time.Now()
		var req string
		if w.kind == "report" {
			req = reportExport(w.name, "")
		} else {
			req = builtinColl(w.name)
		}
		wait := 12 * time.Second
		if w.risk != "" {
			wait = 6 * time.Second // jisne pehle jawab nahi diya, use chhoti rassi
		}
		resp, err := tallyPostTimeout(req, "text/xml", wait)
		pc.Secs = float64(int(time.Since(t0).Seconds()*10)) / 10
		pc.Bytes = len(resp)
		clean := resp
		if err == nil {
			if _, dec := detectEncoding([]byte(resp)); len(dec) > 0 {
				clean, _ = sanitizeXML(string(dec))
			}
		}
		if err == nil {
			// master collections me <VOUCHER> block nahi hote: naam se gino.
			rows = rowsForCollection(clean, w.name)
			pc.Rows = len(rows)
			pc.Tags = censusTags(clean, 12)
		}
		if err != nil {
			// Ek check fail ho to baaki band nahi hote. Sirf tab rukte hain
			// jab Tally lagataar do baar chup rahe.
			pc.Error = probeErrorText(err)
			rep.Collections = append(rep.Collections, pc)
			if isRefused(err) || isOffline() {
				rep.Collections = append(rep.Collections, probeCollection{
					Name: "stopped", Kind: "note",
					Error: "Tally is not answering on port 9000. Nothing was changed in Tally. Open TallyPrime, press OK on any box, and press again.",
				})
				break
			}
			if isTimeoutErr(err) {
				timeouts++
				if timeouts >= 2 {
					rep.Collections = append(rep.Collections, probeCollection{
						Name: "stopped", Kind: "note",
						Error: "Tally did not answer twice in a row, so the rest were not sent. If Tally is showing a box asking about an error, press OK and press again. Nothing was changed in Tally.",
					})
					break
				}
				time.Sleep(2 * time.Second)
				continue
			}
			timeouts = 0
			continue
		}
		timeouts = 0
		pc.OK = len(rows) > 0
		if len(rows) > 0 {
			if strings.Contains(strings.ToLower(w.name), "ledger") {
				for _, r := range rows {
					if n := pick(r, "name", "ledgername"); n != "" {
						ledgerNames = append(ledgerNames, n)
					}
				}
			}
			if strings.Contains(strings.ToLower(w.name), "group") {
				for _, r := range rows {
					if n := pick(r, "name", "groupname"); n != "" {
						rep.Groups = append(rep.Groups, n)
					}
				}
			}
			if strings.Contains(strings.ToLower(w.name), "unit") {
				for _, r := range rows {
					if n := pick(r, "name", "unitname", "symbol"); n != "" {
						rep.Units = append(rep.Units, n)
					}
				}
			}
			if strings.Contains(strings.ToLower(w.name), "stock group") {
				for _, r := range rows {
					if n := pick(r, "name", "stockgroupname"); n != "" {
						rep.StockGroups = append(rep.StockGroups, n)
					}
				}
			}
		}
		rep.Collections = append(rep.Collections, pc)
	}
	rep.ProbeLedgers = ledgerNames
	if rep.Groups == nil {
		rep.Groups = []string{}
	}
	if rep.Units == nil {
		rep.Units = []string{}
	}
	if rep.StockGroups == nil {
		rep.StockGroups = []string{}
	}
	return rep
}

// censusFromData: jo voucher pehle se data file me hain, unse customisation
// ki ginti - naam aur count, value kabhi nahi.
func censusFromData(rep *probeReport) {
	var vouchers []VoucherFull
	if RESULT_DATA != nil {
		if v, ok := RESULT_DATA["vouchers"].([]VoucherFull); ok {
			vouchers = v
		}
	}
	if len(vouchers) == 0 {
		vouchers = loadVouchers()
	}
	rep.VouchersSeen = len(vouchers)
	typeCount := map[string]int{}
	udfV := map[string]int{}
	udfI := map[string]int{}
	brokerLed := map[string]bool{}
	nar := map[string]int{}
	// per-field counters
	type hit struct {
		udfV, udfI, ledger, narr int
		example                  string
	}
	hits := map[string]*hit{}
	for _, f := range fieldWords {
		hits[f.Field] = &hit{}
	}
	for _, v := range vouchers {
		typeCount[v.Type]++
		for k := range v.Udf {
			udfV[k]++
			for _, f := range fieldWords {
				if hasWord(k, f.Words) {
					h := hits[f.Field]
					h.udfV++
					if h.example == "" {
						h.example = k
					}
				}
			}
		}
		for _, it := range v.Items {
			if it.Udf != "" {
				for _, kv := range strings.Split(it.Udf, ";") {
					name := strings.SplitN(kv, "=", 2)[0]
					if name != "" {
						udfI[name]++
						for _, f := range fieldWords {
							if hasWord(name, f.Words) {
								h := hits[f.Field]
								h.udfI++
								if h.example == "" {
									h.example = name
								}
							}
						}
					}
				}
			}
		}
		for _, l := range v.Ledgers {
			if hasWord(l.Name, []string{"broker", "brokerage", "dalali", "commission", "arhat"}) {
				brokerLed[l.Name] = true
				for _, f := range fieldWords {
					if f.Field == "brokerage" && hasWord(l.Name, f.Words) {
						hits[f.Field].ledger++
					}
				}
			}
		}
		if v.Narration != "" {
			for _, f := range fieldWords {
				if hasWord(v.Narration, f.Words) {
					hits[f.Field].narr++
					nar[f.Field]++
				}
			}
		}
	}
	for name, n := range typeCount {
		rep.VoucherTypes = append(rep.VoucherTypes, NameCount{name, n})
	}
	sort.Slice(rep.VoucherTypes, func(i, j int) bool { return rep.VoucherTypes[i].Count > rep.VoucherTypes[j].Count })
	for name, n := range udfV {
		rep.UdfVoucher = append(rep.UdfVoucher, NameCount{name, n})
	}
	sort.Slice(rep.UdfVoucher, func(i, j int) bool { return rep.UdfVoucher[i].Count > rep.UdfVoucher[j].Count })
	for name, n := range udfI {
		rep.UdfItem = append(rep.UdfItem, NameCount{name, n})
	}
	sort.Slice(rep.UdfItem, func(i, j int) bool { return rep.UdfItem[i].Count > rep.UdfItem[j].Count })
	for _, n := range rep.ProbeLedgers {
		if hasWord(n, []string{"broker", "brokerage", "dalali", "commission", "arhat"}) {
			brokerLed[n] = true
		}
	}
	for n := range brokerLed {
		rep.BrokerLedgers = append(rep.BrokerLedgers, n)
	}
	sort.Strings(rep.BrokerLedgers)
	if rep.UdfVoucher == nil {
		rep.UdfVoucher = []NameCount{}
	}
	if rep.UdfItem == nil {
		rep.UdfItem = []NameCount{}
	}
	if rep.BrokerLedgers == nil {
		rep.BrokerLedgers = []string{}
	}
	rep.Narration = nar
	for _, f := range fieldWords {
		h := hits[f.Field]
		fh := fieldHit{Field: f.Field}
		switch {
		case h.udfV > 0:
			fh.Found, fh.Route, fh.Count, fh.Example = true, "voucher field (UDF)", h.udfV, h.example
		case h.udfI > 0:
			fh.Found, fh.Route, fh.Count, fh.Example = true, "line item field (UDF)", h.udfI, h.example
		case h.ledger > 0 || (f.Field == "brokerage" && len(rep.BrokerLedgers) > 0):
			n := h.ledger
			if n == 0 {
				n = len(rep.BrokerLedgers)
			}
			fh.Found, fh.Route, fh.Count = true, "a ledger, not a field", n
		case h.narr > 0:
			fh.Found, fh.Route, fh.Count = true, "only in the narration", h.narr
		default:
			fh.Route = "not found"
		}
		rep.Fields = append(rep.Fields, fh)
	}
	rep.Note = "Tag and field names with counts only. No value from your books is shown here or sent anywhere."
}

// loadVouchers: memory se, warna data file se.
func loadVouchers() []VoucherFull {
	if RESULT_DATA != nil {
		if v, ok := RESULT_DATA["vouchers"].([]VoucherFull); ok && len(v) > 0 {
			for i := range v {
				hydrateVoucher(&v[i])
			}
			return v
		}
	}
	b, err := os.ReadFile(filepath.Join(privateDir(), OUT_FILE))
	if err != nil {
		return nil
	}
	var d struct {
		Vouchers []VoucherFull `json:"vouchers"`
	}
	if json.Unmarshal(b, &d) != nil {
		return nil
	}
	// Purane build ne likha data bhi poora dikhe: bori, GST ka source aur
	// wajan ka block padhte waqt bante hain.
	for i := range d.Vouchers {
		hydrateVoucher(&d.Vouchers[i])
	}
	return d.Vouchers
}

// rowsForCollection: master collection ka jawab <LEDGER NAME=".."> jaisa hota
// hai, <VOUCHER> block nahi. Isliye naam se gino.
func rowsForCollection(reply, collName string) []map[string]string {
	low := strings.ToLower(collName)
	elem := ""
	switch {
	case strings.Contains(low, "ledger"):
		elem = "LEDGER"
	case strings.Contains(low, "stock group"):
		elem = "STOCKGROUP"
	case strings.Contains(low, "stock item"):
		elem = "STOCKITEM"
	case strings.Contains(low, "voucher type"):
		elem = "VOUCHERTYPE"
	case strings.Contains(low, "godown"):
		elem = "GODOWN"
	case strings.Contains(low, "unit"):
		elem = "UNIT"
	case strings.Contains(low, "group"):
		elem = "GROUP"
	case strings.Contains(low, "bill"):
		return looseVouchers(reply).Records
	}
	if elem == "" {
		return looseVouchers(reply).Records
	}
	re := regexp.MustCompile(`(?is)<` + elem + `\b([^>]*)>`)
	var out []map[string]string
	for _, m := range re.FindAllStringSubmatch(reply, -1) {
		attrs := m[1]
		name := ""
		if n := regexp.MustCompile(`(?i)\bNAME="([^"]*)"`).FindStringSubmatch(attrs); len(n) == 2 {
			name = strings.TrimSpace(unescapeXML(n[1]))
		}
		row := map[string]string{}
		if name != "" {
			row["name"] = name
		}
		// andar ke simple tags bhi le lo (PARENT, BASEUNITS, PARTYGSTIN...)
		out = append(out, row)
	}
	return out
}

// censusTags: reply me kaun-kaun se tag hain, sirf naam aur ginti.
func censusTags(reply string, n int) []string {
	counts := map[string]int{}
	for _, m := range reTagOpen.FindAllStringSubmatch(reply, -1) {
		counts[strings.ToUpper(m[1])]++
	}
	type kv struct {
		k string
		v int
	}
	list := make([]kv, 0, len(counts))
	for k, v := range counts {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].v != list[j].v {
			return list[i].v > list[j].v
		}
		return list[i].k < list[j].k
	})
	if len(list) > n {
		list = list[:n]
	}
	out := make([]string, 0, len(list))
	for _, it := range list {
		out = append(out, fmt.Sprintf("%s %d", it.k, it.v))
	}
	return out
}
