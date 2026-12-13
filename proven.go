package main

// proven.go - sirf wahi shapes automatic chalte hain jo Rajiv ke Tally par
// asli data de chuke hain. Baaki shapes ek-ek baar, manual "Try a shape" se
// test hote hain: ek request, phir ruk jao.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type shapeDef struct {
	Name  string `json:"name"`  // report / collection naam, Tally me jaisa
	Label string `json:"label"` // screen par
	Kind  string `json:"kind"`  // "report" (safe) ya "collection" (Tally me popup aa sakta hai)
}

// Report names are the safe route: a wrong report name gives a clean error
// inside the reply and never leaves Tally in a modal. Collections are the
// dangerous route: a wrong collection ID can pop a TDL error and block Tally.
var candidateShapes = []shapeDef{
	{"Day Book", "Day Book (vouchers)", "report"},
	{"Sales Register", "Sales Register", "report"},
	{"Purchase Register", "Purchase Register", "report"},
	{"Ledger Vouchers", "Ledger Vouchers (party)", "report"},
	{"List of Accounts", "List of Accounts (ledgers)", "report"},
	{"Trial Balance", "Trial Balance", "report"},
	{"List of Companies", "Company list (proven collection)", "collection"},
}

func shapeByName(name string) (shapeDef, bool) {
	for _, s := range candidateShapes {
		if strings.EqualFold(s.Name, name) {
			return s, true
		}
	}
	return shapeDef{}, false
}

// requestForShape: report ke liye report-name envelope, collection ke liye
// Tally ka collection envelope.
func requestForShape(sh shapeDef) string {
	if sh.Kind == "collection" {
		return builtinColl(sh.Name)
	}
	return reportExport(sh.Name, "")
}

// Har sync ki request ka record: diagnostics box aur log file ke liye.
var SYNC_LOG []string
var SYNC_RAW []string
var SYNC_ANSWERED int
var SYNC_NOROWS int
var SYNC_ERRORS int
var SYNC_UNPARSED int

var (
	provenMu     sync.Mutex
	provenShapes = map[string]bool{}
	provenOnce   sync.Once
)

func shapeKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func provenFile() string {
	return filepath.Join(BASE_DIR, PRIVATE_DIR, "proven-shapes.json")
}

func ensureProven() {
	provenOnce.Do(func() {
		b, err := os.ReadFile(provenFile())
		if err != nil {
			return
		}
		var pf provenFileFormat
		if json.Unmarshal(b, &pf) == nil && (len(pf.Shapes) > 0 || len(pf.Forms) > 0) {
			for _, n := range pf.Shapes {
				provenShapes[shapeKey(n)] = true
			}
			for k, v := range pf.Forms {
				provenForms[shapeKey(k)] = v
			}
			return
		}
		var list []string
		if json.Unmarshal(b, &list) != nil {
			return
		}
		for _, n := range list {
			provenShapes[shapeKey(n)] = true
		}
	})
}

func saveProvenFile() {
	list := provenList()
	provenMu.Lock()
	forms := map[string]string{}
	for k, v := range provenForms {
		forms[k] = v
	}
	provenMu.Unlock()
	b, err := json.MarshalIndent(provenFileFormat{Shapes: list, Forms: forms}, "", "  ")
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Join(BASE_DIR, PRIVATE_DIR), 0755)
	os.WriteFile(provenFile(), b, 0644)
}

func isProven(name string) bool {
	ensureProven()
	provenMu.Lock()
	defer provenMu.Unlock()
	return provenShapes[shapeKey(name)]
}

func provenList() []string {
	ensureProven()
	provenMu.Lock()
	defer provenMu.Unlock()
	out := make([]string, 0, len(provenShapes))
	for k := range provenShapes {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func markProven(name string) { markProvenForm(name, "") }

// markProvenForm: shape proven + kaunsa envelope chala ("desc"/"exportdata").
func markProvenForm(name, form string) {
	ensureProven()
	provenMu.Lock()
	provenShapes[shapeKey(name)] = true
	if form != "" {
		provenForms[shapeKey(name)] = form
	}
	provenMu.Unlock()
	saveProvenFile()
}

func provenForm(name string) string {
	ensureProven()
	provenMu.Lock()
	defer provenMu.Unlock()
	return provenForms[shapeKey(name)]
}

// tryShapeOnce: exactly one request. Timeout ya khaali jawab par bas ruk jata hai.
func tryShapeOnce(name string) (rows int, bytes int, err error) {
	sh, ok := shapeByName(name)
	if !ok {
		return 0, 0, fmt.Errorf("%q is not in the shape list", name)
	}
	if isOffline() {
		return 0, 0, errors.New("Tally is not answering on port 9000")
	}
	resp, err := tallyPostCT(requestForShape(sh), "text/xml")
	if err != nil {
		return 0, 0, err
	}
	root, perr := parseXML([]byte(resp))
	if perr != nil {
		return 0, len(resp), fmt.Errorf("the reply is not XML (%d bytes)", len(resp))
	}
	r := extractTaggedRows(root, "VOUCHER", "LEDGER", "GROUP", "STOCKITEM", "COMPANY", "BILL")
	if len(r) == 0 {
		msg := strings.TrimSpace(nodeText(root, "LINEERROR"))
		if msg == "" {
			msg = strings.TrimSpace(nodeText(root, "STATUS"))
		}
		return 0, len(resp), fmt.Errorf("%s returned nothing (%d bytes)%s", name, len(resp), errSuffix(msg))
	}
	markProven(name)
	return len(r), len(resp), nil
}

func errLine(err error, msg string) string {
	if err != nil && err.Error() != "" {
		return err.Error()
	}
	if msg != "" {
		return msg
	}
	return "no rows"
}

func errSuffix(m string) string {
	if m == "" {
		return ""
	}
	return " - " + m
}

func logSync(line string) { SYNC_LOG = append(SYNC_LOG, line) }

// formLabel: screenshot me shape ka naam insaan ki bhasha me.
func formLabel(form string) string {
	switch form {
	case "data_space_a":
		return "ID=Day Book, TYPE=Date"
	case "data_space_plain":
		return "ID=Day Book, plain dates"
	case "data_vreg_a":
		return "ID=Voucher Register, TYPE=Date"
	case "data_vreg_plain":
		return "ID=Voucher Register, plain dates"
	case "exportdata_daybook_a":
		return "Export Data, Day Book, TYPE=Date"
	case "exportdata_daybook_plain":
		return "Export Data, Day Book, plain dates"
	case "exportdata_vreg_a":
		return "Export Data, Voucher Register, TYPE=Date"
	case "exportdata_vreg_plain":
		return "Export Data, Voucher Register, plain dates"
	case "id_daybook_a":
		return "ID=DayBook, dates 1-Apr-2026 (TYPE=Date)"
	case "id_daybook_b":
		return "ID=DayBook, dates 20260401 (TYPE=Date)"
	case "id_daybook_month":
		return "ID=DayBook, one month (TYPE=Date)"
	case "id_daybook_nodates":
		return "ID=DayBook, dates left out"
	case "id_daybook_plaindates":
		return "ID=DayBook, plain dates"
	case "id_daybooklower_plaindates":
		return "ID=Daybook, plain dates"
	case "id_space_plaindates":
		return "ID=Day Book, plain dates"
	case "data_nodates":
		return "Export+Data+ID, dates left out"
	case "data_plaindates":
		return "Export+Data+ID, plain dates"
	case "data":
		return "Export+Data+ID, dates with type"
	case "dataid":
		return "Export Data + TYPE/ID in header"
	case "exportdata":
		return "Export Data + EXPORTDATA/REQUESTDESC"
	case "desc":
		return "Export + DESC only"
	}
	return form
}

// shortLine: pehli report ke baad har report ka ek chhota line, taaki
// diagnostics box ek screenshot me poora aa jaaye.
func shortLine(name string, bytes, rows int, msg, errStr string) string {
	if rows > 0 {
		return fmt.Sprintf("%s: %d bytes, %d rows - rows came back", name, bytes, rows)
	}
	if strings.Contains(errStr, "empty answer") || errStr == "" || errStr == "no rows" {
		return fmt.Sprintf("%s: no rows back (this Tally sends none for that report)", name)
	}
	return fmt.Sprintf("%s: %d bytes - %s", name, bytes, firstChars(errStr, 70))
}

// currentFY: is waqt ka financial year (1 April - 31 March).
func currentFY() (string, string) {
	now := time.Now()
	y := now.Year()
	if int(now.Month()) < 4 {
		y--
	}
	return fmt.Sprintf("%d0401", y), fmt.Sprintf("%d0331", y+1)
}

// firstRequestLine: raw se pehli request ki ek line (screenshot ke liye).
func firstRequestLine(raw string) string {
	if i := strings.Index(raw, "\n  reply:"); i > 0 {
		raw = raw[:i]
	}
	return firstChars(strings.Join(strings.Fields(raw), " "), 240)
}

// reportTrialForm: ek report name, ek envelope form, ek request.
// formInfo: ek form ke jawab ka saar - box me ek line me dikhane ke liye.
type formInfo struct {
	Form    string
	Bytes   int
	Blocks  int
	Records int
	Lo, Hi  string
	Secs    float64 // is form me kitne second lage
	Shape   string  // "" = vouchers, "report" = Tally's report display shape
	Range   string  // inside / outside / mixed / no dates
	Today   bool    // saari dates aaj ki hi hain = period ignore hua
	Reject  bool    // "Unknown Request, cannot be processed"
	Err     string
}

var FORM_INFO []formInfo

func spanText(fi formInfo) string {
	if fi.Records == 0 {
		return formVerdict(fi)
	}
	s := fmt.Sprintf("%d rows", fi.Records)
	if fi.Shape == "report" {
		s = fmt.Sprintf("report shape, %d rows", fi.Records)
	}
	dates := "no dates"
	if fi.Lo != "" {
		if fi.Lo == fi.Hi {
			dates = fi.Lo + " only"
		} else {
			dates = fi.Lo + ".." + fi.Hi
		}
	}
	return s + ", " + dates + ", " + formVerdict(fi) + ", " + secsText(fi.Secs)
}

// secsText: kitne second lage - dheemi safalta bhi safalta dikhe.
func secsText(s float64) string {
	if s > 0 && s < 1 {
		return "<1s"
	}
	if s >= 10 {
		return fmt.Sprintf("%.0fs", s)
	}
	return fmt.Sprintf("%.1fs", s)
}

// inList: form is list me hai?
func inList(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// WALK_STOPPED_DATE: walk is date par atka (har mahine wahi jawab).
var WALK_STOPPED_DATE string

// rowsInMonth: sirf wahi rows jinki date is mahine ke andar hai.
func rowsInMonth(rows []map[string]string, from, to string) []map[string]string {
	var out []map[string]string
	for _, r := range rows {
		d := strings.TrimSpace(pick(r, "date", "vchdate"))
		if len(d) != 8 {
			continue
		}
		if d >= from && d <= to {
			out = append(out, r)
		}
	}
	return out
}

// singleDate: saari rows ek hi date ki hain to wahi date (d-Mon-yyyy), warna khaali.
func singleDate(rows []map[string]string) string {
	lo, hi := rowsDateSpan(rows)
	if lo == "" || lo != hi {
		return ""
	}
	return tallyDate(lo)
}

// daybookVerdict: poore sync ka ek line wala faisla.
func daybookVerdict(forms []string, bestRows, walkTotal int) string {
	for _, fi := range FORM_INFO {
		if !inList(forms, fi.Form) {
			continue
		}
		if fi.Reject || fi.Records == 0 || fi.Today || fi.Lo == "" || fi.Lo == fi.Hi {
			continue
		}
		if fi.Range == "inside" {
			return "Verdict: dates honoured by [" + formLabel(fi.Form) + "] - reply covers " + fi.Lo + " to " + fi.Hi
		}
	}
	if WALK_STOPPED_DATE != "" {
		return "Verdict: dates ignored - every month came back with the same date (" +
			WALK_STOPPED_DATE + "), so the period is not being applied"
	}
	if walkTotal > bestRows {
		return fmt.Sprintf("Verdict: dates ignored - one request came back with %d vouchers, the monthly walk found %d", bestRows, walkTotal)
	}
	return "Verdict: no form honoured the requested period"
}

// formVerdict: teen me se ek saaf jawab - dates honoured / ignored / rejected.
func formVerdict(fi formInfo) string {
	if fi.Reject {
		return "rejected - Unknown Request"
	}
	if fi.Records == 0 {
		if fi.Err != "" {
			return "no rows - " + firstChars(fi.Err, 44)
		}
		return "no rows"
	}
	if fi.Today {
		return "dates ignored"
	}
	if fi.Lo != "" && fi.Lo == fi.Hi && fi.Range != "outside" {
		return "one date only, cannot tell"
	}
	if fi.Shape == "report" && fi.Range == "inside" {
		return "dates honoured (report dates)"
	}
	switch fi.Range {
	case "outside":
		return "dates ignored"
	case "mixed":
		return "dates ignored (part outside)"
	case "no dates":
		return "dates honoured? (no dates in reply)"
	}
	return "dates honoured"
}

// ymdFromTally: 1-Apr-2026 -> 20260401 (tallyDate ka ulta).
func ymdFromTally(s string) string {
	parts := strings.Split(strings.TrimSpace(s), "-")
	if len(parts) != 3 || len(parts[2]) != 4 {
		return ""
	}
	d := parts[0]
	if len(d) == 1 {
		d = "0" + d
	}
	if len(d) != 2 {
		return ""
	}
	months := []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	mo := 0
	for i, m := range months {
		if parts[1] == m {
			mo = i + 1
		}
	}
	if mo == 0 {
		return ""
	}
	return parts[2] + fmt.Sprintf("%02d", mo) + d
}

// ymdRange: do dates maange gaye period ke andar hain, bahar, ya dono.
func ymdRange(lo, hi string) string {
	if FROM_DATE == "" || TO_DATE == "" || lo == "" {
		return "no dates"
	}
	in := 0
	if lo >= FROM_DATE && lo <= TO_DATE {
		in++
	}
	if hi >= FROM_DATE && hi <= TO_DATE {
		in++
	}
	if in == 2 {
		return "inside"
	}
	if in == 0 {
		return "outside"
	}
	return "mixed"
}

// rowsRange: rows ke apne date se andar/bahar.
func rowsRange(rows []map[string]string) string {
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
		return "no dates"
	}
	return ymdRange(lo, hi)
}

// rowsDateSpan: rows ki dates (yyyymmdd) ka span.
func rowsDateSpan(rows []map[string]string) (string, string) {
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
	return lo, hi
}

// dspDateSpan: report display shape me jo dates dikhti hain, unka span.
func dspDateSpan(clean string) (string, string) {
	lo, hi := "", ""
	for _, m := range reTallyDate.FindAllString(clean, 4000) {
		if d := ymdFromTally(m); d != "" {
			if lo == "" || d < lo {
				lo = d
			}
			if d > hi {
				hi = d
			}
		}
	}
	return lo, hi
}

// BUSY: Tally ne ek request par timeout diya. Is sync me aur request nahi
// bhejte - Tally ek waqt me ek hi request sambhalta hai.
var BUSY bool

func reportTrialForm(name, form string) (rows []map[string]string, bytes int, raw string, silent bool, msg string, err error) {
	if BUSY {
		return nil, 0, "", false, "skipped",
			fmt.Errorf("%s [%s]: skipped - Tally did not answer the earlier request", name, formLabel(form))
	}
	t0 := time.Now()
	blocks := 0
	dspLo, dspHi := "", ""
	defer func() {
		fi := formInfo{Form: form, Bytes: bytes, Blocks: blocks, Records: len(rows), Secs: time.Since(t0).Seconds()}
		if len(rows) > 0 && rows[0]["_shape"] == "dsp" {
			fi.Shape = "report"
			if dspLo != "" {
				fi.Lo, fi.Hi = tallyDate(dspLo), tallyDate(dspHi)
				fi.Range = ymdRange(dspLo, dspHi)
			} else {
				fi.Range = "no dates"
			}
		} else {
			if len(rows) > 0 {
				fi.Lo, fi.Hi = dateRange(rows)
			}
			fi.Range = rowsRange(rows)
		}
		if err != nil {
			fi.Err = err.Error()
			if strings.Contains(err.Error(), "Unknown Request") {
				fi.Reject = true
			}
		}
		lo, hi := dspLo, dspHi
		if lo == "" {
			lo, hi = rowsDateSpan(rows)
		}
		if lo != "" && lo == hi && lo == todayTally() {
			fi.Today = true
		}
		FORM_INFO = append(FORM_INFO, fi)
	}()
	if isOffline() {
		return nil, 0, "", true, "", errors.New("Tally is not answering on port 9000")
	}
	var reqXML string
	switch form {
	case "exportdata":
		reqXML = reportExportClassic(name, "")
	case "data_space_a":
		reqXML = reportDocDates("Day Book", FROM_DATE, TO_DATE, "type-text")
	case "data_space_plain":
		reqXML = reportDocDates("Day Book", FROM_DATE, TO_DATE, "plain-ymd")
	case "data_vreg_a":
		reqXML = reportDocDates("Voucher Register", FROM_DATE, TO_DATE, "type-text")
	case "data_vreg_plain":
		reqXML = reportDocDates("Voucher Register", FROM_DATE, TO_DATE, "plain-ymd")
	case "exportdata_daybook_a":
		reqXML = reportExportClassic("Day Book", "")
	case "exportdata_daybook_plain":
		reqXML = reportExportClassicPlain("Day Book")
	case "exportdata_vreg_a":
		reqXML = reportExportClassic("Voucher Register", "")
	case "exportdata_vreg_plain":
		reqXML = reportExportClassicPlain("Voucher Register")
	case "id_daybook_a":
		reqXML = reportDocDates("DayBook", FROM_DATE, TO_DATE, "type-text")
	case "id_daybook_b":
		reqXML = reportDocDates("DayBook", FROM_DATE, TO_DATE, "type-ymd")
	case "id_daybook_month":
		f, tt := FROM_DATE, TO_DATE
		if WALK_FROM != "" {
			f, tt = WALK_FROM, WALK_TO
		}
		reqXML = reportDocDates("DayBook", f, tt, "type-text")
	case "id_daybook_nodates":
		reqXML = reportDoc("DayBook", false)
	case "id_daybook_plaindates":
		reqXML = reportDoc("DayBook", true)
	case "id_daybooklower_plaindates":
		reqXML = reportDoc("Daybook", true)
	case "id_space_plaindates":
		reqXML = reportDoc("Day Book", true)
	case "data_nodates":
		reqXML = reportExportNoDates(name)
	case "data_plaindates":
		reqXML = reportExportPlainDates(name)
	case "dataid":
		reqXML = reportExportDataID(name, "")
	case "desc":
		reqXML = reportExportDesc(name, "")
	default:
		reqXML = reportExportData(name, "")
	}
	LAST_REQ = reqXML
	resp, err := tallyPostCT(reqXML, "text/xml")
	if err != nil && isTimeout(err) {
		// Poora saal ka Day Book banane me Tally ko waqt lagta hai. Ek baar
		// 15 second ruk kar wahi request dobara.
		logSync(fmt.Sprintf("%s [%s]: no answer in %s - waiting 15s and asking once more",
			name, formLabel(form), secsText(REQ_TIMEOUT.Seconds())))
		time.Sleep(15 * time.Second)
		resp, err = tallyPostCT(reqXML, "text/xml")
		if err != nil && isTimeout(err) {
			BUSY = true
			return nil, 0, "", false, "Tally did not answer", fmt.Errorf(
				"%s [%s]: Tally did not answer in %s - it may still be building the report",
				name, formLabel(form), secsText(REQ_TIMEOUT.Seconds()))
		}
	}
	if err != nil {
		if isRefused(err) {
			return nil, 0, "", true, "", fmt.Errorf("%s [%s]: %v", name, formLabel(form), err)
		}
		return nil, 0, "", false, err.Error(), err
	}
	if strings.TrimSpace(resp) == "" {
		return nil, 0, "", true, "", fmt.Errorf("%s [%s]: Tally sent nothing back", name, form)
	}

	rawBytes := []byte(resp)
	enc, decoded := detectEncoding(rawBytes)
	head := fmt.Sprintf("reply [%s]: %d bytes, encoding %s", formLabel(form), len(rawBytes), enc)
	if dump := dumpReply(form, rawBytes); dump != "" {
		head += ", saved as " + dump
	}

	// Pehle saaf, phir ek hi baar parse. U+0004 jaisa control character
	// document ke beech me aata hai, isliye parse se pehle hataana zaroori hai.
	clean, stats := sanitizeXML(string(decoded))
	if low := strings.ToLower(clean); strings.Contains(low, "unknown request") || strings.Contains(low, "cannot be processed") {
		return nil, len(rawBytes), "request [" + formLabel(form) + "]: rejected by Tally", false, "Unknown Request",
			fmt.Errorf("%s [%s]: rejected - Unknown Request, cannot be processed", name, form)
	}
	// Mahine-dar-mahine walk me har jawab apni file me: bade mahine ka reply
	// disk par rahe, memory me saal bhar ka raw jama na ho.
	if WALK_FROM != "" {
		saveWalkReply(clean)
	}
	blocks = len(reVoucherOpen.FindAllString(clean, -1))
	root, perr := parseXML([]byte(clean))

	bodyPart := reqXML
	if i := strings.Index(bodyPart, "<BODY>"); i > 0 {
		bodyPart = bodyPart[i:]
	}
	// Lamba company naam jagah kha jaata hai; screenshot me asli farq (dates)
	// dikhna chahiye.
	if CUR_COMPANY != "" {
		bodyPart = strings.ReplaceAll(bodyPart, "<SVCURRENTCOMPANY>"+xesc(CUR_COMPANY)+"</SVCURRENTCOMPANY>", "company")
	}
	diag := "request [" + formLabel(form) + "]: " + firstChars(strings.Join(strings.Fields(bodyPart), " "), 62) +
		" | reply: " + firstChars(strings.Join(strings.Fields(resp), " "), 42)
	extra := func(l string) { diag += "\n" + l }
	extra(head)
	if len(rawBytes) > 220 {
		extra("reply head: " + replyHead(clean))
	}
	sizeLine := fmt.Sprintf("size: %d bytes in, %d after cleaning, %d voucher blocks in the reply",
		len(rawBytes), len(clean), blocks)
	if stats.Any() {
		sizeLine += " | cleaner: " + stats.String()
	}
	extra(sizeLine)

	if perr != nil {
		extra("parser error: " + perr.Error())
		lr := looseVouchers(clean)
		extra(fmt.Sprintf("fallback reader: %d voucher blocks seen, %d records made", lr.Blocks, len(lr.Records)))
		if len(lr.Records) > 0 {
			extra("reader: strict parse failed; records came from the fallback reader")
			if d := dateSpan(lr.Records); d != "" {
				extra(d)
			}
			markProvenForm(name, form)
			return lr.Records, len(rawBytes), diag, false, "", nil
		}
		extra("tags in reply: " + tagCensus(clean, 10))
		return nil, len(rawBytes), diag, false, "the reply is not XML",
			fmt.Errorf("%s [%s]: the reply is not XML (%d bytes): %v", name, form, len(rawBytes), perr)
	}

	vrows := extractTaggedRows(root, "VOUCHER")
	lrows := extractTaggedRows(root, "LEDGER")
	orows := extractTaggedRows(root, "GROUP", "STOCKITEM", "COMPANY", "BILL")
	r := append(append(vrows, lrows...), orows...)
	m := strings.TrimSpace(nodeText(root, "LINEERROR"))
	if len(r) > 0 {
		// "357 of 357" jaisa gin: aadha padha gaya data chup na rahe.
		if blocks > 0 {
			extra(fmt.Sprintf("vouchers read: %d of %d", len(vrows), blocks))
		}
		if lb := len(reLedgerOpen.FindAllString(clean, -1)); lb > 0 {
			extra(fmt.Sprintf("ledgers read: %d of %d", len(lrows), lb))
		}
		if blocks == 0 && len(lrows) == 0 {
			extra(fmt.Sprintf("reader: %d records read from the XML", len(r)))
		}
		if d := dateSpan(r); d != "" {
			extra(d)
		}
		// Bade jawab me vouchers ke alawa bahut kuch hota hai; naam batao.
		if len(vrows) > 0 && len(rawBytes) > 20000 && len(rawBytes)/len(vrows) > 5000 {
			extra(fmt.Sprintf("note: %d bytes for %d vouchers - most of the reply is not vouchers", len(rawBytes), len(vrows)))
			extra("tags in reply: " + tagCensus(clean, 10))
		}
		markProvenForm(name, form)
		return r, len(rawBytes), diag, false, m, nil
	}
	if m != "" {
		return nil, len(rawBytes), diag, false, m, fmt.Errorf("%s [%s]: clean error - %s", name, form, m)
	}
	// XML theek hai par koi voucher/ledger row nahi mili: dheela reader ek baar.
	lr := looseVouchers(clean)
	extra(fmt.Sprintf("fallback reader: %d voucher blocks seen, %d records made", lr.Blocks, len(lr.Records)))
	if len(lr.Records) > 0 {
		extra("reader: no tagged rows in the XML; records came from the fallback reader")
		if d := dateSpan(lr.Records); d != "" {
			extra(d)
		}
		markProvenForm(name, form)
		return lr.Records, len(rawBytes), diag, false, "", nil
	}
	// Tally ki report display shape: voucher nahi, naam aur amount.
	if drows := dspRows(clean); len(drows) > 0 {
		dspLo, dspHi = dspDateSpan(clean)
		extra(fmt.Sprintf("reader: %d rows in Tally's report display shape (names and amounts, not vouchers)", len(drows)))
		markProvenForm(name, form)
		return drows, len(rawBytes), diag, false, "", nil
	}
	extra("tags in reply: " + tagCensus(clean, 10))
	if len(rawBytes) < 220 {
		return nil, len(rawBytes), diag, false, "", fmt.Errorf("%s [%s]: Tally sent an empty answer (%d bytes, no rows, no error text)", name, form, len(rawBytes))
	}
	return nil, len(rawBytes), diag, false, "", fmt.Errorf("%s [%s]: no voucher/ledger rows in the reply (%d bytes, encoding %s)", name, form, len(rawBytes), enc)
}

// saveWalkReply: walk ke ek mahine ka saaf reply apni file me likho.
func saveWalkReply(clean string) {
	if err := os.MkdirAll(rawDir(), 0755); err != nil {
		return
	}
	os.WriteFile(filepath.Join(rawDir(), "last-reply-walk-"+WALK_FROM+".xml"), []byte(clean), 0644)
}

// diagLine: diag text se ek line ka value.
func diagLine(diag, prefix string) string {
	for _, l := range strings.Split(diag, "\n") {
		if strings.HasPrefix(l, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(l, prefix))
		}
	}
	return ""
}

// reportTrial: pehle wahi form jo proven hai; warna dono form ek-ek baar.
// Jo pehli form rows degi wahi jeetegi aur proven list me jaayegi.
func reportTrial(name string, forms []string) (rows []map[string]string, bytes int, raw string, silent bool, msg string, err error, tried []string) {
	// raw me pehli form ki request bhi hoti hai (diagnostics ke liye)
	if len(forms) == 0 {
		forms = []string{"exportdata", "dataid", "data"}
	}
	if f := provenForm(name); f != "" {
		forms = []string{f}
	}
	var lastErr error
	var lastMsg string
	var lastBytes int
	var raws []string
	for _, f := range forms {
		r, b, rw, sil, m, e := reportTrialForm(name, f)
		raws = append(raws, rw)
		tried = append(tried, f)
		lastBytes, lastMsg = b, m
		if sil {
			return nil, b, strings.Join(raws, "\n"), true, m, e, tried
		}
		if len(r) > 0 {
			return r, b, strings.Join(raws, "\n"), false, m, nil, tried
		}
		lastErr = e
	}
	return nil, lastBytes, strings.Join(raws, "\n"), false, lastMsg, lastErr, tried
}

// fetchProven: ek hi proven shape, koi fallback nahi. Fail hua to poora run rukta hai.
func fetchProven(label, collName string, need []string) ([]map[string]string, error) {
	if !isProven(collName) {
		return nil, fmt.Errorf("%s: no proven shape yet for this data (use \"Try a shape\" once)", label)
	}
	rows, si, _, err := requestRows(label+"-"+slug(collName), builtinColl(collName), need, false)
	if err != nil {
		return nil, fmt.Errorf("%s: %s failed - %v", label, collName, err)
	}
	if len(rows) == 0 {
		extra := ""
		if si.Message != "" {
			extra = " - " + si.Message
		}
		return nil, fmt.Errorf("%s: %s returned nothing%s", label, collName, extra)
	}
	return rows, nil
}

var provenForms = map[string]string{}

// proven-shapes.json ka naya roop: shapes + kaunsa envelope chala.
type provenFileFormat struct {
	Shapes []string          `json:"shapes"`
	Forms  map[string]string `json:"forms"`
}

// parsePeriod: company collection ke jawab se company ka period.
func parsePeriod(resp string) (string, string) {
	root, err := parseXML([]byte(resp))
	if err != nil {
		return "", ""
	}
	f := strings.TrimSpace(nodeText(root, "STARTINGFROM"))
	t := strings.TrimSpace(nodeText(root, "ENDINGFROM"))
	if t == "" {
		t = strings.TrimSpace(nodeText(root, "ENDINGAT"))
	}
	return f, t
}
