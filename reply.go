package main

// reply.go - Tally ka jawab padhna. Pehle wahi bytes disk par, phir encoding
// theek karna, phir strict parse, aur phir ek dheela fallback - taaki asli
// data chhoot na jaye.

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// detectEncoding: BOM dekho, aur agar UTF-16 lage to UTF-8 bana do.
func detectEncoding(b []byte) (string, []byte) {
	switch {
	case len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF:
		return "utf-8 with BOM", b[3:]
	case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE:
		return "utf-16le", utf16ToUTF8(b[2:], binary.LittleEndian)
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		return "utf-16be", utf16ToUTF8(b[2:], binary.BigEndian)
	}
	nul := 0
	n := len(b)
	if n > 4000 {
		n = 4000
	}
	for i := 0; i < n; i++ {
		if b[i] == 0 {
			nul++
		}
	}
	if n > 0 && nul*5 > n {
		return "utf-16le (no BOM)", utf16ToUTF8(b, binary.LittleEndian)
	}
	return "utf-8", b
}

func utf16ToUTF8(b []byte, order binary.ByteOrder) []byte {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, order.Uint16(b[i:]))
	}
	return []byte(string(utf16.Decode(u)))
}

// sanitizeXML: Tally ke jawab ko strict parser ke laayak banao. Tally kabhi
// bina escape wale &, C0 control characters (jaise U+0004) ya galat UTF-8
// bytes bhej deta hai; sab yahin theek hote hain. Gin bhi rakhte hain ki
// kitna saaf karna pada.
type cleanStats struct {
	Controls int
	Amps     int
	BadBytes int
	Refs     int
}

func (c cleanStats) Any() bool {
	return c.Controls+c.Amps+c.BadBytes+c.Refs > 0
}

func (c cleanStats) String() string {
	var p []string
	if c.Controls > 0 {
		p = append(p, fmt.Sprintf("%d control characters removed", c.Controls))
	}
	if c.Refs > 0 {
		p = append(p, fmt.Sprintf("%d bad character codes replaced", c.Refs))
	}
	if c.Amps > 0 {
		p = append(p, fmt.Sprintf("%d bare & escaped", c.Amps))
	}
	if c.BadBytes > 0 {
		p = append(p, "invalid UTF-8 bytes replaced")
	}
	return strings.Join(p, ", ")
}

var reCharRef = regexp.MustCompile(`&#[0-9]+;`)

func sanitizeXML(s string) (string, cleanStats) {
	var st cleanStats
	// Har reply yahan se guzarta hai. Jisme hamara test voucher hai, uski ek
	// copy rakh lo - usi par "Tally ne kya bheja" wala card chalta hai.
	if PROBE_VOUCHER_NO != "" && strings.Contains(s, PROBE_VOUCHER_NO) {
		_ = os.WriteFile(filepath.Join(rawDir(), "last-reply-probe-voucher.xml"), []byte(s), 0644)
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, " ")
		st.BadBytes = 1
	}
	// &#4; jaisa numeric reference bhi illegal character banta hai.
	if strings.Contains(s, "&#") {
		s = reCharRef.ReplaceAllStringFunc(s, func(m string) string {
			n, err := strconv.Atoi(m[2 : len(m)-1])
			if err != nil {
				return m
			}
			if (n < 0x20 && n != 9 && n != 10 && n != 13) || n == 0x7f {
				st.Refs++
				return " "
			}
			return m
		})
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '&' {
			rest := s[i:]
			ok := strings.HasPrefix(rest, "&amp;") || strings.HasPrefix(rest, "&lt;") ||
				strings.HasPrefix(rest, "&gt;") || strings.HasPrefix(rest, "&quot;") ||
				strings.HasPrefix(rest, "&apos;") || strings.HasPrefix(rest, "&#")
			if !ok {
				b.WriteString("&amp;")
				st.Amps++
				continue
			}
		}
		if (c < 0x20 && c != '\n' && c != '\r' && c != '\t') || c == 0x7f {
			st.Controls++
			continue
		}
		b.WriteByte(c)
	}
	return b.String(), st
}

// dumpReply: jo bytes Tally ne bheje, wahi data file ke paas rakh do.
func dumpReply(form string, b []byte) string {
	dir := filepath.Join(BASE_DIR, PRIVATE_DIR)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return ""
	}
	p := filepath.Join(dir, "last-reply-"+form+".xml")
	if err := os.WriteFile(p, b, 0644); err != nil {
		return ""
	}
	// Jis reply me hamara test voucher hai, uski ek copy alag rakho - usi par
	// "Tally ne kya bheja" wala card chalta hai. Sirf file likhna hai.
	if PROBE_VOUCHER_NO != "" && strings.Contains(string(b), PROBE_VOUCHER_NO) {
		os.WriteFile(filepath.Join(dir, "last-reply-probe-voucher.xml"), b, 0644)
	}
	return filepath.Base(p)
}

var reVoucherBlock = regexp.MustCompile(`(?is)<VOUCHER\b[^>]*>(.*?)</VOUCHER>`)
var reTag = regexp.MustCompile(`(?is)<%s\b[^>]*>([^<]*)</%s>`)
var reAmount = regexp.MustCompile(`(?is)<AMOUNT\b[^>]*>([^<]*)</AMOUNT>`)
var reLedgerName = regexp.MustCompile(`(?is)<LEDGERNAME\b[^>]*>([^<]*)</LEDGERNAME>`)

func tagVal(block, tag string) string {
	re := regexp.MustCompile(fmt.Sprintf(`(?is)<%s\b[^>]*>([^<]*)</%s>`, tag, tag))
	m := re.FindStringSubmatch(block)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(unescapeXML(m[1]))
}

func unescapeXML(s string) string {
	r := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'")
	return r.Replace(s)
}

// looseResult: dheela reader kya dekha aur kya banaya - dono ginte hain,
// taaki chhoota hua data chup na rahe.
type looseResult struct {
	Records []map[string]string
	Blocks  int // reply me kitne <VOUCHER ...> blocks hain
	Matched int // kitne poore (band ho chuke) block mile
}

// reDSPAccInfo / reDSPAccName: report display shape ke ek row ke tukde.
var reDSPAccInfo = regexp.MustCompile(`(?is)<DSPACCINFO\b`)
var reDSPAccName = regexp.MustCompile(`(?is)<DSPACCNAME>\s*<DSPDISPNAME>(.*?)</DSPDISPNAME>`)

// reDSPDispName: har DSPDISPNAME - pehla account/particulars, doosra column.
var reDSPDispName = regexp.MustCompile(`(?is)<DSPDISPNAME>(.*?)</DSPDISPNAME>`)

// reTallyDate: reply me dikhne wali Tally date, jaise 1-Apr-2026 ya 01-Apr-2026.
var reTallyDate = regexp.MustCompile(`\b\d{1,2}-(?:Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)-\d{4}\b`)
var reVoucherOpen = regexp.MustCompile(`(?is)<VOUCHER\b`)

// Voucher ke andar ki lines. Ye pehle chhod di jaati thin, isliye voucher
// kholne par sirf total dikhta tha. Ab har line bhi padhi jaati hai.
var reLedgerEntry = regexp.MustCompile(`(?is)<(?:ALL)?LEDGERENTRIES\.LIST\b[^>]*>(.*?)</(?:ALL)?LEDGERENTRIES\.LIST>`)
var reInvEntry = regexp.MustCompile(`(?is)<(?:ALL)?INVENTORYENTRIES\.LIST\b[^>]*>(.*?)</(?:ALL)?INVENTORYENTRIES\.LIST>`)

// kuch Tally builds "ALL" prefix ke bina bhejte hain - dono chalti hain
var reInvEntryOpen = regexp.MustCompile(`(?is)<(?:ALL)?INVENTORYENTRIES\.LIST\b[^>]*>`)
var reLedgerEntryOpen = regexp.MustCompile(`(?is)<(?:ALL)?LEDGERENTRIES\.LIST\b[^>]*>`)

// UDF: Tally ke user-defined field, jaise <UDF:BROKERNAME> ya <UDF:BAGWEIGHT>
var reUDFTag = regexp.MustCompile(`(?is)<UDF:([A-Za-z0-9_. ]+)\b[^>]*>([^<]*)</UDF:[A-Za-z0-9_. ]+>`)
var reLedgerOpen = regexp.MustCompile(`(?is)<LEDGER\b`)

// looseVouchers: strict parse fail ho jaye to bhi voucher records nikaalo.
func looseVouchers(s string) looseResult {
	var res looseResult
	res.Blocks = len(reVoucherOpen.FindAllString(s, -1))
	for _, m := range reVoucherBlock.FindAllStringSubmatch(s, -1) {
		res.Matched++
		block := m[1]
		row := map[string]string{}
		for _, t := range []string{"DATE", "VOUCHERTYPENAME", "VOUCHERNUMBER", "PARTYLEDGERNAME", "NARRATION"} {
			if v := tagVal(block, t); v != "" {
				row[strings.ToLower(t)] = v
			}
		}
		party := row["partyledgername"]
		var best float64
		for _, a := range reAmount.FindAllStringSubmatch(block, -1) {
			if v := amtOf(unescapeXML(strings.TrimSpace(a[1]))); v < 0 {
				if -v > best {
					best = -v
				}
			} else if v > best {
				best = v
			}
		}
		if best == 0 {
			for _, a := range reAmount.FindAllStringSubmatch(block, -1) {
				if v := amtOf(unescapeXML(strings.TrimSpace(a[1]))); v != 0 {
					best = v
					break
				}
			}
		}
		if best != 0 {
			row["amount"] = fmt.Sprintf("%.2f", best)
		}
		if party == "" {
			if l := reLedgerName.FindStringSubmatch(block); len(l) == 2 {
				row["partyledgername"] = strings.TrimSpace(unescapeXML(l[1]))
			}
		}
		if led := ledgerLinesOf(block); led != "" {
			row["_ledgers"] = led
		}
		if it := itemLinesOf(block); it != "" {
			row["_items"] = it
		}
		if ud := udfLinesOf(block); ud != "" {
			row["_udf"] = ud
		}
		if fl := voucherFieldsOf(block); fl != "" {
			row["_fields"] = fl
		}
		censusBlock(row["vouchertypename"], block)
		if len(row) > 0 {
			res.Records = append(res.Records, row)
		}
	}
	return res
}

var reTagOpen = regexp.MustCompile(`<([A-Za-z0-9_.:]+)`)

// tagCensus: reply me kaun-kaun se tags hain aur kitne - isse pata chalta hai
// Tally ne report bheji hai ya kuch aur.
func tagCensus(s string, n int) string {
	counts := map[string]int{}
	for _, m := range reTagOpen.FindAllStringSubmatch(s, -1) {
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
	parts := make([]string, 0, len(list))
	for _, it := range list {
		parts = append(parts, fmt.Sprintf("%s %d", it.k, it.v))
	}
	return strings.Join(parts, ", ")
}

var reEnvelopePrefix = regexp.MustCompile(`(?is)^\s*<ENVELOPE>.*?<BODY>`)

// stripEnvelope: jawab ke shuru ka envelope hata do, taaki asli content dikhe.
func stripEnvelope(s string) string {
	return reEnvelopePrefix.ReplaceAllString(s, "<BODY>")
}

// monthsBetween: FROM_DATE se TO_DATE tak har mahine ka (pehla din, aakhri din).
func monthsBetween(from, to string) [][2]string {
	if len(from) != 8 || len(to) != 8 {
		return nil
	}
	y, mth := 0, 0
	fmt.Sscanf(from[0:4], "%d", &y)
	fmt.Sscanf(from[4:6], "%d", &mth)
	if y == 0 || mth == 0 {
		return nil
	}
	var out [][2]string
	for i := 0; i < 36; i++ {
		if mth < 1 || mth > 12 {
			break
		}
		start := fmt.Sprintf("%04d%02d01", y, mth)
		last := time.Date(y, time.Month(mth)+1, 0, 0, 0, 0, 0, time.UTC).Day()
		end := fmt.Sprintf("%04d%02d%02d", y, mth, last)
		if end < from || start > to {
			mth++
			if mth > 12 {
				mth = 1
				y++
			}
			continue
		}
		if start < from {
			start = from
		}
		if end > to {
			end = to
		}
		out = append(out, [2]string{start, end})
		if end >= to {
			break
		}
		mth++
		if mth > 12 {
			mth = 1
			y++
		}
	}
	return out
}

// dateSpanMonths: reply me jo dates hain wo kitne mahine chhoote hain.
func dateSpanMonths(rows []map[string]string) int {
	lo, hi := "", ""
	for _, r := range rows {
		d := strings.TrimSpace(pick(r, "date", "vchdate"))
		if len(d) != 8 {
			continue
		}
		if lo == "" || d < lo {
			lo = d
		}
		if d > hi {
			hi = d
		}
	}
	if lo == "" {
		return 0
	}
	return len(monthsBetween(lo, hi))
}

// distinctDates: kitne alag-alag voucher dates hain.
func distinctDates(rows []map[string]string) int {
	seen := map[string]bool{}
	for _, r := range rows {
		if d := strings.TrimSpace(pick(r, "date", "vchdate")); d != "" {
			seen[d] = true
		}
	}
	return len(seen)
}

// dedupVouchers: walk me ek voucher do baar na aaye.
func dedupVouchers(rows []map[string]string) []map[string]string {
	idx := map[string]int{}
	out := make([]map[string]string, 0, len(rows))
	for _, r := range rows {
		k := strings.Join([]string{pick(r, "date"), pick(r, "vouchernumber"), pick(r, "partyledgername"), pick(r, "amount")}, "|")
		// 1.59: khaali key par dedupe khatarnak hai. Agar number aur amount
		// dono khaali hain to key ka matlab hi nahi - aise row ko alag rakho.
		// (Isi se ek voucher doosre ka number le leta tha.)
		if pick(r, "vouchernumber") == "" && pick(r, "amount") == "" {
			out = append(out, r)
			continue
		}
		if i, ok := idx[k]; ok {
			// Ek hi voucher do baar: jis copy me zyada lines hain wahi rakho.
			// Pehle cache wali copy jeet jaati thi, isliye incremental sync ke
			// baad voucher bina lines ka reh jaata tha.
			if rowLineCount(r) > rowLineCount(out[i]) {
				out[i] = r
			} else {
				// Sirf line data copy karo - number, date, party, amount kabhi
				// nahi. Warna ek voucher doosre ki pehchaan le leta hai.
				for _, kk := range []string{"_ledgers", "_items", "_shape"} {
					if vv, ok := r[kk]; ok && vv != "" {
						if _, has := out[i][kk]; !has {
							out[i][kk] = vv
						}
					}
				}
				// _fields/_udf naam->value hain, isliye key ke hisaab se jodo:
				// purane record me jo field nahi thi wo naye se aa jaye, par
				// kisi doosre voucher ki cheez nahi ghusni chahiye.
				out[i]["_fields"] = unionLines(out[i]["_fields"], r["_fields"])
				out[i]["_udf"] = unionLines(out[i]["_udf"], r["_udf"])
			}
			continue
		}
		idx[k] = len(out)
		out = append(out, r)
	}
	return out
}

// unionLines: "naam\tvalue" lines ka union, pehla (purana) jeetta hai.
func unionLines(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	seen := map[string]bool{}
	var out []string
	for _, l := range strings.Split(a, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		seen[strings.SplitN(l, "\t", 2)[0]] = true
		out = append(out, l)
	}
	for _, l := range strings.Split(b, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		k := strings.SplitN(l, "\t", 2)[0]
		if !seen[k] {
			seen[k] = true
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// rowLineCount: is row me kitni line entries hain (ledger + item).
func rowLineCount(r map[string]string) int {
	n := 0
	for _, k := range []string{"_ledgers", "_items"} {
		if v := strings.TrimSpace(r[k]); v != "" {
			n += len(strings.Split(v, "\n"))
		}
	}
	return n
}

var reDSPInfo = regexp.MustCompile(`(?is)<DSPACCINFO\b`)

// dspRows: Tally ki report display shape (DSPACCINFO/DSPDISPNAME/DSPCLAMT).
// Isme voucher nahi hote, sirf naam aur amount - Trial Balance ke liye kaam ka.
func dspRows(s string) []map[string]string {
	parts := reDSPInfo.Split(s, -1)
	var out []map[string]string
	for i, p := range parts {
		if i == 0 {
			continue
		}
		name := tagVal(p, "DSPDISPNAME")
		if name == "" {
			continue
		}
		row := map[string]string{"name": name, "_shape": "dsp"}
		if v := tagVal(p, "DSPCLAMT"); v != "" {
			row["closingbalance"] = v
		} else if v := tagVal(p, "DSPDRAMT"); v != "" {
			row["closingbalance"] = v
		}
		// 1.58: Stock Summary report quantity bhi bhejti hai to use bhi lo.
		for _, t := range []string{"DSPCLQTY", "DSPCLOSINGQTY", "DSPCLOSINGBALANCE"} {
			if v := tagVal(p, t); v != "" {
				row["closingqty"] = v
				break
			}
		}
		for _, t := range []string{"DSPOPQTY", "DSPOPENINGQTY", "DSPOPENINGBALANCE"} {
			if v := tagVal(p, t); v != "" {
				row["openingqty"] = v
				break
			}
		}
		out = append(out, row)
	}
	return out
}

var reCompanyName = regexp.MustCompile(`(?is)<COMPANY\s+NAME="([^"]+)"`)

// companyNames: Tally ne jo companies report ki hain, sab ke naam.
func companyNames(resp string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range reCompanyName.FindAllStringSubmatch(resp, -1) {
		n := strings.TrimSpace(unescapeXML(m[1]))
		if n == "" || seen[strings.ToLower(n)] {
			continue
		}
		seen[strings.ToLower(n)] = true
		out = append(out, n)
	}
	return out
}

// dateSpan: records me sabse pehli aur sabse aakhri voucher date.
func dateSpan(rows []map[string]string) string {
	lo, hi := "", ""
	for _, r := range rows {
		d := strings.TrimSpace(pick(r, "date", "vchdate"))
		if d == "" {
			continue
		}
		if lo == "" || d < lo {
			lo = d
		}
		if d > hi {
			hi = d
		}
	}
	if lo == "" {
		return ""
	}
	return fmt.Sprintf("voucher dates: %s to %s (%d records)", lo, hi, len(rows))
}

// replyHead: pehle 300 characters, ek line me, log ke liye.
func replyHead(s string) string {
	return firstChars(strings.Join(strings.Fields(s), " "), 300)
}

// ledgerLinesOf: voucher ki ledger entries -> "naam\tamount\tD|C" lines.
func ledgerLinesOf(block string) string {
	var out []string
	for _, m := range reLedgerEntry.FindAllStringSubmatch(block, -1) {
		seg := m[1]
		name := strings.TrimSpace(unescapeXML(tagVal(seg, "LEDGERNAME")))
		if name == "" {
			continue
		}
		amt := amtOf(unescapeXML(strings.TrimSpace(tagVal(seg, "AMOUNT"))))
		dr := "C"
		if amt < 0 {
			dr = "D"
		}
		if v := strings.ToLower(strings.TrimSpace(tagVal(seg, "ISDEEMEDPOSITIVE"))); v == "yes" {
			dr = "D"
		}
		// Raqam hamesha absolute; Dr/Cr alag column me. Screen par bhi wahi.
		if amt < 0 {
			amt = -amt
		}
		out = append(out, fmt.Sprintf("%s\t%.2f\t%s", name, amt, dr))
	}
	return strings.Join(out, "\n")
}

// itemLinesOf: voucher ki inventory entries -> "item\tqty\trate\tamount\tgodown".
func itemLinesOf(block string) string {
	var out []string
	for _, m := range reInvEntry.FindAllStringSubmatch(block, -1) {
		seg := m[1]
		item := strings.TrimSpace(unescapeXML(tagVal(seg, "STOCKITEMNAME")))
		if item == "" {
			continue
		}
		qty := strings.TrimSpace(unescapeXML(tagVal(seg, "BILLEDQTY")))
		if qty == "" {
			qty = strings.TrimSpace(unescapeXML(tagVal(seg, "ACTUALQTY")))
		}
		rate := amtOf(unescapeXML(strings.TrimSpace(tagVal(seg, "RATE"))))
		amt := amtOf(unescapeXML(strings.TrimSpace(tagVal(seg, "AMOUNT"))))
		godown := strings.TrimSpace(unescapeXML(tagVal(seg, "GODOWNNAME")))
		// line par lage UDF (jaise gross/less/nett ya bori ka vajan)
		ud := []string{}
		for _, u := range reUDFTag.FindAllStringSubmatch(seg, -1) {
			nm := strings.TrimSpace(u[1])
			vv := strings.TrimSpace(unescapeXML(u[2]))
			if nm != "" && vv != "" {
				ud = append(ud, nm+"="+vv)
			}
		}
		// Invoice par jo dikhta hai wahi: HSN, GST%, aur item ki description
		// (usme hi bori ka vajan likha hota hai - jaisa likha hai waisa).
		ex := []string{}
		// Har field ke liye Tally ke kai possible tag naam. Jo mila wahi; na
		// mila to field khaali rehta hai (0 nahi).
		wants := [][2]interface{}{
			{"HSN", []string{"HSNCODE", "HSN", "GSTHSNNAME", "HSNNAME"}},
			{"GST", []string{"GSTTAXRATE", "GSTRATE", "GST RATE", "TAXRATE", "GSTRATEDETAILS"}},
			{"RATE2", []string{"RATE", "ACTUALRATE", "BILLEDRATE"}},
			{"DESC", []string{"DESCRIPTION", "BASICUSERDESCRIPTION", "NARRATION"}},
		}
		for _, w := range wants {
			key := w[0].(string)
			for _, tg := range w[1].([]string) {
				if vv := strings.TrimSpace(unescapeXML(tagVal(seg, tg))); vv != "" {
					if key == "RATE2" {
						if rate == 0 {
							if rv := amtOf(vv); rv != 0 {
								rate = rv
							}
						}
						continue
					}
					ex = append(ex, key+"="+vv)
					break
				}
			}
		}
		out = append(out, fmt.Sprintf("%s\t%s\t%.2f\t%.2f\t%s\t%s\t%s", item, qty, rate, amt, godown, strings.Join(ud, ";"), strings.Join(ex, ";")))
	}
	return strings.Join(out, "\n")
}

// udfLinesOf: user-defined fields jo Tally ne bheje -> "NAAM\tvalue".
func udfLinesOf(block string) string {
	var out []string
	seen := map[string]bool{}
	for _, m := range reUDFTag.FindAllStringSubmatch(block, -1) {
		name := strings.TrimSpace(m[1])
		val := strings.TrimSpace(unescapeXML(m[2]))
		if name == "" || val == "" {
			continue
		}
		seen[strings.ToUpper(name)] = true
		out = append(out, name+"\t"+val)
	}
	// 1.57: broker/salesman Tally me UDF nahi, apna field hota hai - wo
	// <SALESMANNAME> jaisa tag bankar aata hai, UDF: ke bina. Use bhi lo.
	// 1.64: Rajiv ke apne TDL ke field naam - SVCHSalesmanName salesman hai,
	// $$DLFREIGHT freight ki rakam. Naam wahin se, andaza nahi.
	for _, f := range [][2]string{
		{"SALESMANNAME", "SALESMANNAME"},
		{"SVCHSALESMANNAME", "SALESMANNAME"},
		{"SVCHSalesmanName", "SALESMANNAME"},
		{"BROKER", "BROKER"},
		{"BROKERNAME", "BROKERNAME"},
		{"BASICBROKERNAME", "BROKERNAME"},
		{"DLFREIGHT", "DLFREIGHT"},
		{"SVCHPARTYLEDGERNAME", "PARTYLEDGERNAME"},
	} {
		if seen[f[1]] {
			continue
		}
		if v := strings.TrimSpace(unescapeXML(tagVal(block, f[0]))); v != "" {
			seen[f[1]] = true
			out = append(out, f[1]+"\t"+v)
		}
	}
	return strings.Join(out, "\n")
}

// voucherFieldsOf: bill par chhapte wahi field - reference, transport,
// destination, e-way bill, L.R no, party GSTIN. Jo Tally ne bheja wahi.
func voucherFieldsOf(block string) string {
	want := [][2]string{
		{"REFERENCE", "Reference"},
		// 1.57: invoice par "Challan No." - DN select karne par Tally yahi
		// bharta hai. Ye tags sirf padhe jaate hain, maange nahi jaate.
		{"CHALLANNUMBER", "Challan no"},
		{"CHALLANNO", "Challan no"},
		{"CHALLAN", "Challan no"},
		{"VOUCHERREFERENCENO", "Reference no"},
		{"DISPATCHTHROUGH", "Transport"},
		// 1.63: dispatch block ke apne tag - transport, LR, gaadi ka number
		{"TRANSPORTERNAME", "Transport"},
		// 1.64: TDL ke apne naam jo Rajiv ne bheje
		{"DLFREIGHT", "Freight"},
		{"SVCHPARTYLEDGERNAME", "Party ledger"},
		{"TRANSPORTERID", "Transporter ID"},
		{"LRNO", "L.R no"},
		{"RRNONO", "L.R no"},
		{"VEHICLENUMBER", "Vehicle no"},
		{"DESTINATION", "Destination"},
		{"BILLTOPLACE", "Destination"},
		{"BASICBUYERNAME", "Buyer"},
		{"PARTYGSTIN", "Party GSTIN"},
		{"CONSIGNEEGSTIN", "Consignee GSTIN"},
		{"BILLOFSUPPLYSTATE", "State"},
		{"EWAYBILLNO", "E-way bill"},
		{"LRNO", "L.R no"},
		{"DUE_DATE", "Due date"},
	}
	// 1.61: Delivery Note number Tally me Dispatch Details ke tracking numbers
	// me hota hai - na Challan No., na Reference, na UDF.
	var tn []string
	for _, tag := range []string{"TRACKINGNUMBER", "DELIVERYNOTENO", "DELIVERYNOTE"} {
		for _, m := range regexp.MustCompile(`(?is)<`+tag+`(?:\s[^>]*)?>([^<]*)</`+tag+`>`).FindAllStringSubmatch(block, -1) {
			v := strings.TrimSpace(unescapeXML(m[1]))
			if v != "" && !strings.EqualFold(v, "Not Applicable") {
				tn = append(tn, v)
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	if len(tn) > 0 {
		out = append(out, "Delivery note no(s)\t"+strings.Join(tn, ", "))
		seen["Delivery note no(s)"] = true
	}
	for _, w := range want {
		v := strings.TrimSpace(unescapeXML(tagVal(block, w[0])))
		if v == "" || seen[w[1]] {
			continue
		}
		seen[w[1]] = true
		out = append(out, w[1]+"\t"+v)
	}
	return strings.Join(out, "\n")
}
