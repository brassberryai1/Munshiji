//go:build !console

package main

// server.go - "Hisab Sync" GUI ka backend. Sirf localhost pe sunta hai.

import (
	"bytes"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed ui.html
var uiHTML []byte

type appState struct {
	mu       sync.Mutex
	running  bool
	step     string
	pct      int
	errMsg   string
	summary  string
	settings settings
}

type settings struct {
	Encrypt    bool   `json:"encrypt"`
	AutoOn     bool   `json:"auto_on"`
	AutoChosen bool   `json:"auto_chosen"` // user ne switch khud chhua hai
	AutoStart  bool   `json:"auto_start"`
	PairCode   string `json:"pair_code"`
	// 1.75: andar ki jaanch (checks, probes, sync ke andar ka hisaab) sirf
	// tab dikhti hai jab ye on ho. Default off - jo app client ke haath me
	// jaata hai, usme machinery nahi dikhni chahiye.
	Advanced bool `json:"advanced"`
	// Phone ki chabi: pairing par banti hai, phone ke paas jaati hai.
	// Phone ki entries isi se lock hoti hain aur upload sign hota hai.
	SyncKey     string `json:"sync_key"`
	AutoMinutes int    `json:"auto_minutes"`
	Days        int    `json:"days"`
	FromDate    string `json:"from_date"`
	ToDate      string `json:"to_date"`
	// Sync ka record: agli baar sirf naye din poochhne ke liye.
	LastSyncAt   string `json:"last_sync_at"`
	LastFullAt   string `json:"last_full_at"`
	LastMode     string `json:"last_mode"`
	LastSyncDate string `json:"last_sync_date"`
	// 1.60: pichhle sync ke teen ank - screen par dikhte hain, poochhna na pade.
	LastSyncVouchers  int     `json:"last_sync_vouchers"`
	LastSyncWithLines int     `json:"last_sync_with_lines"`
	LastSyncSeconds   float64 `json:"last_sync_seconds"`
	// Voucher type -> "in" / "out" / "neither". User Settings me set karta hai;
	// jo set nahi, uska andaza data se lagta hai.
	TypeDirection map[string]string `json:"type_direction"`
	// Company GSTIN jo user ne khud type kiya (jab Tally ne na bheja ho).
	// Ye hamesha "haath se daala" ke roop me dikhta hai, Tally ka nahi.
	ManualGSTIN string `json:"manual_gstin"`
	// Tally me likhne ke do switch (1.50). Button = PC par card dekh kar
	// dabana; Auto = phone se aayi entry khud chali jaati hai. Auto default
	// band rehta hai, aur band hi rahe jab tak Rajiv ki machine par test na ho.
	WriteButton bool `json:"write_button"`
	WriteAuto   bool `json:"write_auto"`
	// Colourway: A, B ya C. App ke rang, hisaab wahi.
	Theme string `json:"theme"`
	// Mode: "light" ya "dark". Dark me bill ka block phir bhi safed kaagaz par.
	Mode string `json:"mode"`
	// Cloud snapshot: locked data ek repo me. Token aur password alag
	// protected file me rehte hain (cloud-secrets.json), settings me nahi.
	CloudOn       bool   `json:"cloud_on"`
	CloudOwner    string `json:"cloud_owner"`
	CloudRepo     string `json:"cloud_repo"`
	CloudBranch   string `json:"cloud_branch"`
	CloudPath     string `json:"cloud_path"`
	CloudAuto     bool   `json:"cloud_auto"`
	CloudPublic   bool   `json:"cloud_public"` // true = public repo (phone ko token nahi chahiye)
	CloudLastAt   string `json:"cloud_last_at"`
	CloudLastOK   bool   `json:"cloud_last_ok"`
	CloudLastMsg  string `json:"cloud_last_msg"`
	CloudLastSync string `json:"cloud_last_sync"`
	CloudPending  bool   `json:"cloud_pending"` // publish reh gaya, agli baar phir koshish

	// Snapshot folder: locked file jo Drive for Desktop khud upload karta hai.
	// Token nahi, API nahi - sirf ek file apne chune hue folder me.
	SnapFolder string `json:"snap_folder"`
	// Phone inbox folder: jahan phone ki Drive wali entries aati hain.
	// Khaali ho to app khud dhoondhta hai (snapshot folder ke bagal me,
	// ya Windows ke Google Drive folder me).
	InboxFolder  string `json:"inbox_folder"`
	SnapName     string `json:"snap_name"`
	SnapAuto     bool   `json:"snap_auto"`
	SnapLastAt   string `json:"snap_last_at"`
	SnapLastOK   bool   `json:"snap_last_ok"`
	SnapLastMsg  string `json:"snap_last_msg"`
	SnapLastSize int64  `json:"snap_last_size"`
	SnapLastASOF string `json:"snap_last_asof"`
	SnapSynced   bool   `json:"snap_synced"`
}

type historyEntry struct {
	Started  string `json:"started"`
	Company  string `json:"company"`
	Vouchers int    `json:"vouchers"`
	Duration string `json:"duration"`
	Status   string `json:"status"`
	File     string `json:"file"`
	Note     string `json:"note"`
	Mode     string `json:"mode"`
	New      int    `json:"new"`
	Changed  int    `json:"changed"`
}

var st = &appState{settings: settings{AutoMinutes: 30, Days: 365, AutoStart: true, AutoOn: true}}

// ymd: "2023-04-01" ya "20230401" -> "20230401"
func ymd(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 10 && strings.Contains(v, "-") {
		return strings.ReplaceAll(v[:10], "-", "")
	}
	if len(v) == 8 {
		return v
	}
	return ""
}

func privateDir() string {
	return filepath.Join(BASE_DIR, PRIVATE_DIR)
}

// JSON ke andar jo bhi string hiT/enT me hai, use chuni hui bhasha me
// badal dete hain. Isse koi bhi Hinglish string user tak nahi jaati.
func translateJSON(v interface{}) interface{} {
	switch t := v.(type) {
	case string:
		if _, ok := enT[t]; ok {
			return T(t)
		}
		return t
	case []interface{}:
		for i := range t {
			t[i] = translateJSON(t[i])
		}
		return t
	case map[string]interface{}:
		for k, vv := range t {
			t[k] = translateJSON(vv)
		}
		return t
	}
	return v
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	b, err := json.Marshal(v)
	if err != nil {
		json.NewEncoder(w).Encode(v)
		return
	}
	var x interface{}
	if json.Unmarshal(b, &x) == nil {
		b, _ = json.Marshal(translateJSON(x))
	}
	w.Write(b)
}

// ---------- settings ----------
func settingsPath() string { return filepath.Join(privateDir(), "settings.json") }

func loadSettings() settings {
	s := settings{AutoMinutes: 30, Days: 365, AutoStart: true, AutoOn: true}
	if b, err := os.ReadFile(settingsPath()); err == nil {
		json.Unmarshal(b, &s)
	}
	// Purani file me auto_on:false pada ho par user ne switch kabhi chhua hi
	// nahi, to usse on maano: auto-sync hi default hai.
	if !s.AutoChosen {
		s.AutoOn = true
	}
	if s.AutoMinutes <= 0 {
		s.AutoMinutes = 30
	}
	if s.Days <= 0 {
		s.Days = 365
	}
	return s
}

func saveSettingsFile(s settings) {
	os.MkdirAll(privateDir(), 0755)
	b, _ := json.MarshalIndent(s, "", "  ")
	os.WriteFile(settingsPath(), b, 0644)
}

// ---------- history ----------
func historyPath() string { return filepath.Join(privateDir(), "sync-history.json") }

func loadHistory() []historyEntry {
	var out []historyEntry
	if b, err := os.ReadFile(historyPath()); err == nil {
		json.Unmarshal(b, &out)
	}
	return out
}

func appendHistory(e historyEntry) {
	h := loadHistory()
	h = append(h, e)
	if len(h) > 200 {
		h = h[len(h)-200:]
	}
	os.MkdirAll(privateDir(), 0755)
	b, _ := json.MarshalIndent(h, "", "  ")
	os.WriteFile(historyPath(), b, 0644)
}

// ---------- checks ----------
func tallyRunning() bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", PORT), 900*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

type checkState struct {
	mu       sync.Mutex
	running  bool
	started  string
	finished string
	results  []probeResult
	company  string
	note     string
}

var chk = &checkState{}

// Jab tak jaanch chal rahi hai, itna hi samay lagega (har request 5s).
const CHECK_BUDGET = 20 * time.Second

func diagFromResults(results []probeResult, started, finished string, running bool) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Munshiji - diagnostics (started %s", started)
	if finished != "" {
		fmt.Fprintf(&sb, ", finished %s", finished)
	} else if running {
		sb.WriteString(" | still running")
	}
	sb.WriteString(")\n")
	fmt.Fprintf(&sb, "Tally: %s:%d | per-request timeout %s\n", HOST, PORT, REQ_TIMEOUT)
	if FROM_DATE != "" || TO_DATE != "" {
		fmt.Fprintf(&sb, "Period: %s to %s (%s)\n", FROM_DATE, TO_DATE, PERIOD_SOURCE)
	}
	if len(COMPANY_LIST) > 0 {
		loaded := CUR_COMPANY
		if loaded == "" {
			loaded = "(not known yet)"
		}
		fmt.Fprintf(&sb, "Companies Tally reports: %s | loaded: %s\n", strings.Join(COMPANY_LIST, ", "), loaded)
	}
	if DASH_TYPES_LINE != "" {
		fmt.Fprintf(&sb, "Voucher types found: %s\n", DASH_TYPES_LINE)
	}
	if DASH_MAP_LINE != "" {
		fmt.Fprintf(&sb, "Five views: %s (edit voucher-map.json to change)\n", DASH_MAP_LINE)
	}
	if len(SYNC_LOG) > 0 {
		sb.WriteString("\nSync requests (this run):\n")
		for _, l := range SYNC_LOG {
			fmt.Fprintf(&sb, "  %s\n", l)
		}
	}
	sb.WriteString("\n")
	if len(results) == 0 {
		sb.WriteString("No reply yet.\n")
	}
	for i, p := range results {
		mark := "✗"
		if p.OK {
			mark = "✓"
		}
		fmt.Fprintf(&sb, "%s %d. %s: bytes=%d company=%q\n", mark, i+1, p.Name, p.Bytes, p.Company)
		if p.Err != "" {
			fmt.Fprintf(&sb, "   error: %s\n", p.Err)
		}
		// Company mil gayi to poora jawab dikhane ki zaroorat nahi - box ek
		// screenshot me poora aana chahiye. Fail par detail rehti hai.
		if p.Raw != "" && !(p.OK && p.Company != "") {
			fmt.Fprintf(&sb, "   reply: %s\n", strings.ReplaceAll(p.Raw, "\n", " "))
		}
	}
	if running {
		if lbl, secs := currentReq(); lbl != "" {
			fmt.Fprintf(&sb, "\n...still running: %s (%d sec)\n", lbl, secs)
		}
	}
	if DASH_LINE != "" {
		fmt.Fprintf(&sb, "\nLast sync: %s\n", DASH_LINE)
	}
	return sb.String()
}

func (c *checkState) snapshot() map[string]interface{} {
	c.mu.Lock()
	results := append([]probeResult(nil), c.results...)
	running := c.running
	started := c.started
	finished := c.finished
	company := c.company
	note := c.note
	c.mu.Unlock()
	// File import me company file se aati hai, live check se nahi - header
	// me wahi dikhni chahiye.
	if company == "" {
		company = CUR_COMPANY
	}

	if results == nil {
		results = []probeResult{}
	}
	res := map[string]interface{}{
		"running":       running,
		"started":       started,
		"finished":      finished,
		"checked_at":    finished,
		"company":       company,
		"note":          note,
		"results":       results,
		"companies":     COMPANY_LIST,
		"period_source": PERIOD_SOURCE,
		"voucher_types": DASH_TYPES_LINE,
		"voucher_map":   DASH_MAP_LINE,
	}
	if finished == "" && started != "" {
		res["checked_at"] = started
	}
	run := tallyRunning()
	res["tally_running"] = run
	if !run {
		res["tally_detail"] = T("Tally is closed or server mode is off")
		res["port_ok"] = false
		res["data_sharing"] = false
		res["company_loaded"] = false
		res["sync_log"] = SYNC_LOG
		pf, pt, pk := booksPeriod()
		res["period_from"] = pf
		res["period_to"] = pt
		res["period_kind"] = pk
		res["period_source"] = PERIOD_SOURCE
		res["used_from"] = FROM_DATE
		res["used_to"] = TO_DATE
		res["companies"] = COMPANY_LIST
		res["voucher_types"] = DASH_TYPES_LINE
		res["voucher_map"] = DASH_MAP_LINE
		res["diag"] = diagFromResults(results, started, finished, running)
		if note == "" {
			res["note"] = T("Tally is closed (port 9000)")
		}
		return res
	}
	res["tally_detail"] = T("localhost:9000 is open")

	answered, bestBytes, sample := false, 0, ""
	for _, p := range results {
		if p.Err == "" && p.Bytes > 0 {
			answered = true
			if p.Bytes > bestBytes {
				bestBytes = p.Bytes
				sample = p.Raw
			}
		}
	}
	res["port_ok"] = answered
	res["data_sharing"] = company != ""
	res["company_loaded"] = company != ""
	res["tally_raw"] = sample
	if answered {
		res["port_detail"] = fmt.Sprintf(T("reply received (%d bytes)"), bestBytes)
	} else if running {
		res["port_detail"] = T("waiting for the reply...")
	} else {
		res["port_detail"] = T("no reply")
	}
	if company != "" {
		res["sharing_detail"] = fmt.Sprintf(T("reply received (%d bytes)"), bestBytes)
	} else if running {
		res["sharing_detail"] = T("check running...")
	} else if answered {
		res["sharing_detail"] = T("reply received but no company list")
	} else {
		res["sharing_detail"] = T("no reply")
	}
	busyHit := isBusy()
	for _, p := range results {
		if strings.Contains(p.Err, "deadline") || strings.Contains(p.Err, "Timeout") {
			busyHit = true
		}
	}
	if busyHit {
		res["busy"] = true
		res["busy_wait"] = busyWait()
		res["busy_text"] = fmt.Sprintf(T("Tally is busy. Close Arya or the other sync, wait %d seconds, then check again."), busyWait())
	}
	noComp := false
	for _, p := range results {
		if !p.OK && looksLikeNoCompany(p.Raw) {
			noComp = true
		}
	}
	if company == "" && noComp && !running && CUR_COMPANY == "" {
		res["no_company"] = true
		res["sharing_detail"] = "Tally is answering, but no company is open. Open a company in Tally (Company > Select), then check again."
	}
	res["sync_log"] = SYNC_LOG
	pf, pt, pk := booksPeriod()
	res["period_from"] = pf
	res["period_to"] = pt
	res["period_kind"] = pk
	res["period_source"] = PERIOD_SOURCE
	res["used_from"] = FROM_DATE
	res["used_to"] = TO_DATE
	res["companies"] = COMPANY_LIST
	res["voucher_types"] = DASH_TYPES_LINE
	res["voucher_map"] = DASH_MAP_LINE
	res["diag"] = diagFromResults(results, started, finished, running)
	return res
}

// /api/checks - turant jawab deta hai, jaanch background me chalti hai

// booksPeriod: company ka period, teen jagah se, isi tarteeb me:
//  1. Tally ne khud company collection me diya (asli)
//  2. jis period ka sync hua (voucher cache me likha hai)
//  3. app me chuni hui tareekhein
//
// Data aa raha ho to ye check kabhi khaali nahi dikhna chahiye.
func booksPeriod() (from, to, kind string) {
	if PERIOD_FROM != "" && PERIOD_TO != "" {
		return isoDate(PERIOD_FROM), isoDate(PERIOD_TO), "tally"
	}
	if c, ok := loadVCache(); ok && c.PeriodFrom != "" && c.PeriodTo != "" {
		return isoDate(c.PeriodFrom), isoDate(c.PeriodTo), "sync"
	}
	if FROM_DATE != "" && TO_DATE != "" {
		return isoDate(FROM_DATE), isoDate(TO_DATE), "dates"
	}
	return "", "", ""
}

// isoDate: 20260401 -> 2026-04-01. Jo pehle se ISO ho use waise hi.
func isoDate(v string) string {
	v = strings.TrimSpace(v)
	if len(v) == 8 {
		all := true
		for i := 0; i < 8; i++ {
			if v[i] < '0' || v[i] > '9' {
				all = false
				break
			}
		}
		if all {
			return v[0:4] + "-" + v[4:6] + "-" + v[6:8]
		}
	}
	return v
}

func checkHandler(w http.ResponseWriter, r *http.Request) {
	chk.mu.Lock()
	if chk.running {
		chk.mu.Unlock()
		writeJSON(w, chk.snapshot())
		return
	}
	chk.running = true
	chk.started = time.Now().Format("15:04:05")
	chk.finished = ""
	chk.results = nil
	chk.company = ""
	chk.note = T("check starting")
	chk.mu.Unlock()

	go func() {
		if !tallyRunning() {
			chk.mu.Lock()
			chk.running = false
			chk.finished = time.Now().Format("15:04:05")
			chk.note = T("Tally is closed (port 9000)")
			chk.mu.Unlock()
			return
		}
		company, results := runCompanyProbesProgress(func(pr probeResult) {
			chk.mu.Lock()
			chk.results = append(chk.results, pr)
			if pr.OK {
				chk.company = pr.Company
			}
			chk.note = T("check running: ") + pr.Name
			chk.mu.Unlock()
		}, CHECK_BUDGET)

		chk.mu.Lock()
		chk.running = false
		chk.finished = time.Now().Format("15:04:05")
		chk.company = company
		chk.results = results
		chk.note = ""
		chk.mu.Unlock()
	}()
	writeJSON(w, chk.snapshot())
}

// /api/checks/state - chalti hui jaanch ka live nateeja
func checkStateHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, chk.snapshot())
}

// companyTags: jawab me kaunse tag aaye - sirf naam, kram me.
func companyTags(raw string) []string {
	seen := map[string]bool{}
	var out []string
	for i := 0; i < len(raw); i++ {
		if raw[i] != '<' {
			continue
		}
		j := i + 1
		for j < len(raw) && (raw[j] == '/' || raw[j] == '?' || raw[j] == '!') {
			j++
		}
		k := j
		for k < len(raw) && (raw[k] >= 'A' && raw[k] <= 'Z' || raw[k] >= 'a' && raw[k] <= 'z' || raw[k] >= '0' && raw[k] <= '9' || raw[k] == '.' || raw[k] == ':' || raw[k] == '_') {
			k++
		}
		if k > j {
			t := strings.ToUpper(raw[j:k])
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
		i = k
	}
	sort.Strings(out)
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}

func companiesHandler(w http.ResponseWriter, r *http.Request) {
	type comp struct {
		Name         string `json:"name"`
		StartingFrom string `json:"starting_from"`
	}
	out := []comp{}
	seen := map[string]bool{}
	fields := []Field{{"Name", "$Name"}, {"StartingFrom", "$StartingFrom"}}
	// Tally band ho to har shape par timeout ka intezaar karke chup rehna galat hai:
	// pehli connection-refused par ruk kar seedha vaakya bhejo.
	lastErr := ""
	for _, v := range variantsFor("Companies", "HisabCompanyList", "Company", fields, "List of Companies") {
		rows, _, _, err := requestRows("gui-companies-"+v.Name, v.XML, []string{"name", "companyname"}, false)
		if err != nil {
			lastErr = err.Error()
			if isRefused(err) {
				break
			}
			continue
		}
		for _, rr := range rows {
			n := pick(rr, "name", "companyname")
			if n == "" || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, comp{Name: n, StartingFrom: pick(rr, "startingfrom", "booksfrom")})
		}
		if len(out) > 0 {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	// 1.76: probe - wahi request jo pehle se chalti hai, par jawab jaisa aaya
	// waisa dikhaya jaata hai: kaunse tag aaye, aur pehli row. Isse pata
	// chalega ki Tally "kaunsi company khuli hai" bhejta hai ya nahi.
	if r.URL.Query().Get("probe") == "1" {
		probe := map[string]interface{}{}
		for _, v := range variantsFor("Companies", "HisabCompanyList", "Company", fields, "List of Companies") {
			raw, err := tallyPostQuiet(v.XML, "text/xml", 20*time.Second)
			if err != nil {
				probe["error"] = firstChars(err.Error(), 200)
				continue
			}
			probe["shape"] = v.Name
			probe["bytes"] = len(raw)
			probe["tags"] = companyTags(raw)
			if rows := tagBlocks(raw, "COMPANY"); len(rows) > 0 {
				probe["first_row"] = firstChars(strings.Join(strings.Fields(stripTags(rows[0])), " "), 300)
				// 1.82: row jaisi Tally ne likhi waisi, aur uske field naam
				// saaf-saaf - screenshot se hi jawab mil jaye.
				probe["first_row_xml"] = firstChars(strings.Join(strings.Fields(rows[0]), " "), 600)
				fields := map[string]string{}
				for _, t := range []string{"NAME", "STARTINGFROM", "ENDINGAT", "GUID", "COMPANYNUMBER", "GSTIN", "STATENAME", "COUNTRYNAME", "BOOKSFROM", "LOADED", "ISLOADED", "ACTIVE"} {
					if v := strings.TrimSpace(tagVal(rows[0], t)); v != "" {
						fields[t] = v
					}
				}
				probe["row_fields"] = fields
			} else {
				probe["first_row"] = firstChars(strings.Join(strings.Fields(stripTags(raw)), " "), 300)
			}
			break
		}
		probe["note"] = "One request, the same shape the app already uses. Nothing added to it."
		writeJSON(w, map[string]interface{}{"probe": probe})
		return
	}
	res := map[string]interface{}{"companies": out, "diag": diagText()}
	if len(out) == 0 {
		switch {
		case isRefused(errors.New(lastErr)) || strings.Contains(lastErr, "9000"):
			res["error"] = "Tally is not answering on port 9000. Open TallyPrime on this PC and keep it running, then press this again. In Tally, Exchange > Data Synchronization should be: 'TallyPrime act as' = Both or Server, Port = 9000, Enable ODBC = Yes."
		case strings.Contains(lastErr, "Timeout") || strings.Contains(lastErr, "deadline") || strings.Contains(lastErr, "context"):
			res["error"] = "Tally did not reply in time. If another Tally app is open on this PC, close it and press this again."
		default:
			res["error"] = "Tally is running, but it sent no company list. Open your company in TallyPrime and press this again."
		}
	}
	writeJSON(w, res)
}

func diagHandler(w http.ResponseWriter, r *http.Request) {
	n, problems := auditShapes()
	probes, at := cachedProbes()
	_ = n
	writeJSON(w, map[string]interface{}{"text": diagText(), "at": at, "probes": probes,
		"private_dir": privateDir(), "shapes_total": n, "shapes_problems": problems})
}

// ---------- sync ----------
func syncHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Company  string `json:"company"`
		Password string `json:"password"`
		Encrypt  bool   `json:"encrypt"`
		From     string `json:"from"`
		To       string `json:"to"`
		Mode     string `json:"mode"`
	}
	json.NewDecoder(r.Body).Decode(&body)

	st.mu.Lock()
	if st.running {
		st.mu.Unlock()
		writeJSON(w, map[string]interface{}{"started": false, "error": T("A sync is already running")})
		return
	}
	st.running = true
	SYNC_STARTED = time.Now()
	st.pct = 1
	st.step = "Starting..."
	resetLinesCensus()
	st.errMsg = ""
	st.summary = ""
	st.mu.Unlock()

	go func() {
		started := time.Now()
		CUR_COMPANY = body.Company
		// Khaali dates ka matlab: period Tally ki company se nikaalo. Purane
		// run ki value yahan nahi chipakni chahiye.
		FROM_DATE = ""
		TO_DATE = ""
		if d := ymd(body.From); d != "" {
			FROM_DATE = d
		}
		if d := ymd(body.To); d != "" {
			TO_DATE = d
		}
		PROGRESS = func(step string, pct int) {
			st.mu.Lock()
			st.step = T(step)
			if pct > st.pct {
				st.pct = pct
			}
			st.mu.Unlock()
		}
		// Incremental ya poora: cache dekh kar tay hota hai.
		mode := body.Mode
		if mode != "full" {
			mode = "incremental"
		}
		SYNC_FULL = mode == "full"
		SYNC_MODE = mode
		if _, ok := loadVCache(); !ok {
			SYNC_FULL = true
			SYNC_MODE = "full" // pehli baar: poora period
		}
		INC_FROM, INC_SKIP = planRun(SYNC_MODE, body.Company)
		resetChangeCounts()
		err := exportData(body.Encrypt, body.Password)
		PROGRESS = nil
		if err == nil {
			saveSyncStamp(SYNC_MODE)
		}

		st.mu.Lock()
		st.running = false
		if err != nil {
			st.errMsg = err.Error()
		}
		company := CUR_COMPANY
		vouchers := 0
		if RESULT_DATA != nil {
			// Kul vouchers dash ke party-ledger list se, warna recent list se.
			if d, ok := RESULT_DATA["dash"].(map[string]interface{}); ok {
				if c, ok := d["counts"].(map[string]int); ok {
					vouchers = c["party_ledger"]
				}
			}
			if vouchers == 0 {
				if v, ok := RESULT_DATA["recent_vouchers"].([]VchRow); ok {
					vouchers = len(v)
				}
			}
			if c, ok := RESULT_DATA["company"].(string); ok && c != "" {
				company = c
			}
			st.summary = fmt.Sprintf("%d vouchers, file written | period %s to %s", vouchers, isoDate(FROM_DATE), isoDate(TO_DATE))
			if DASH_LINE != "" {
				st.summary += " | " + DASH_LINE
			}
			st.summary += fmt.Sprintf(" | reports: %d with rows, %d clean error, %d no rows read", SYNC_ANSWERED, SYNC_ERRORS, SYNC_UNPARSED)
			switch {
			case BALANCE_SOURCE != "":
				st.summary += " | balances: from Tally (" + balPlain(BALANCE_SOURCE) + ")"
			case BALANCE_PROBE == "none":
				st.summary += " | balances: Tally returned none of the four requests"
			case BALANCE_PROBE == "offline":
				st.summary += " | balances: Tally stopped answering"
			case BALANCE_PROBE == "skipped":
				st.summary += " | balances: not asked in this quick sync"
			}
		}
		st.mu.Unlock()

		if err == nil {
			// 1.56: sync ke baad chupchap update dekho - card yahi kehta hai.
			go updCheck()
		}

		e := historyEntry{
			Started:  started.Format("02 Jan, 15:04"),
			Company:  company,
			Vouchers: vouchers,
			Duration: time.Since(started).Round(time.Second).String(),
			Status:   "OK",
			Note:     SYNC_MODE,
			Mode:     SYNC_MODE,
			New:      LAST_ADDED,
			Changed:  LAST_CHANGED,
		}
		if err != nil {
			e.Status = "FAIL"
			e.Note = err.Error()
		}
		appendHistory(e)
		// Sync ke baad apne aap dekho: Drive folder me koi locked phone entry
		// padi hai kya. User ko tab kholne ka intezaar nahi.
		if n := scanDriveInbox(); n > 0 {
			say("Phone entries from Drive:", n)
		}
	}()
	writeJSON(w, map[string]interface{}{"started": true})
}

// SYNC_STARTED: is sync ka shuru - kitna waqt laga, wo isi se nikalta hai.
var SYNC_STARTED time.Time

// 1.62: is run ke asli ank - cache par bharosa nahi, jo sync ne kiya wahi.
var SYNC_VOUCHERS, SYNC_WITH_LINES int

// saveSyncStamp: sync ke baad settings me record - agla run isi se tay hota hai.
func saveSyncStamp(mode string) {
	now := time.Now().Format("02 Jan, 15:04")
	st.mu.Lock()
	s := st.settings
	s.LastSyncAt = now
	s.LastMode = mode
	if mode == "full" {
		s.LastFullAt = now
	}
	st.settings = s
	st.mu.Unlock()
	if c, ok := loadVCache(); ok {
		s.LastSyncDate = c.LastDate
	}
	// 1.62: ginti is run ki hai, cache ki nahi - warna poora sync bhi 0 dikhta tha.
	s.LastSyncVouchers = SYNC_VOUCHERS
	s.LastSyncWithLines = SYNC_WITH_LINES
	if !SYNC_STARTED.IsZero() {
		s.LastSyncSeconds = time.Since(SYNC_STARTED).Seconds()
	}
	saveSettingsFile(s)
}

// syncInfoHandler: "is company ka kya haal hai" - screen par dikhane ke liye.
func syncInfoHandler(w http.ResponseWriter, r *http.Request) {
	c, ok := loadVCache()
	st.mu.Lock()
	s := st.settings
	st.mu.Unlock()
	last := c.LastDate
	if last == "" {
		last = maxVoucherYMD(c.Vouchers)
	}
	writeJSON(w, map[string]interface{}{
		"has_cache":       ok,
		"company":         c.Company,
		"vouchers":        len(c.Vouchers),
		"last_date":       last,
		"period_from":     c.PeriodFrom,
		"period_to":       c.PeriodTo,
		"cache_at":        c.SavedAt,
		"last_sync":       s.LastSyncAt,
		"last_vouchers":   s.LastSyncVouchers,
		"last_run_mode":   s.LastMode,
		"day_counts":      DAY_COUNTS,
		"last_with_lines": s.LastSyncWithLines,
		"last_seconds":    s.LastSyncSeconds,
		"last_full":       s.LastFullAt,
		"last_mode":       s.LastMode,
		"today":           todayTally(),
		"build":           BuildTag,
		"version":         AppVersion,
		"gstin":           companyGSTINForDisplay(),
		"gstin_from":      gstinSource(),
	})
}

// companyGSTINForDisplay: Tally ne bheja to wahi, warna jo user ne haath se
// daala. Dono na hon to khaali - kabhi andaza nahi.
func companyGSTINForDisplay() string {
	if CUR_GSTIN != "" {
		return CUR_GSTIN
	}
	st.mu.Lock()
	m := st.settings.ManualGSTIN
	st.mu.Unlock()
	return strings.TrimSpace(m)
}

func gstinSource() string {
	if CUR_GSTIN != "" && CUR_GSTIN_FROM_TALLY {
		return "tally"
	}
	st.mu.Lock()
	m := st.settings.ManualGSTIN
	st.mu.Unlock()
	if strings.TrimSpace(m) != "" {
		return "manual"
	}
	return ""
}

func syncStateHandler(w http.ResponseWriter, r *http.Request) {
	st.mu.Lock()
	defer st.mu.Unlock()
	lbl, secs := currentReq()
	last := ""
	if lbl != "" {
		last = fmt.Sprintf("%s (%ds)", lbl, secs)
	}
	writeJSON(w, map[string]interface{}{
		"running": st.running, "step": st.step, "pct": st.pct,
		"error": st.errMsg, "summary": st.summary, "last": last,
	})
}

// ---------- file info ----------
func fileHandler(w http.ResponseWriter, r *http.Request) {
	dir := privateDir()
	cands := []string{
		filepath.Join(dir, "hisab-data.enc.json"),
		filepath.Join(dir, "hisab-data.json"),
	}
	for _, p := range cands {
		if fi, err := os.Stat(p); err == nil {
			writeJSON(w, map[string]interface{}{
				"exists": true, "name": filepath.Base(p),
				"size_h": humanSize(fi.Size()), "modified": fi.ModTime().Format("02 Jan, 15:04"),
				"encrypted": strings.Contains(p, ".enc."),
			})
			return
		}
	}
	writeJSON(w, map[string]interface{}{"exists": false})
}

func humanSize(n int64) string {
	switch {
	case n > 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n > 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// ---------- pending vouchers ----------
func pendingHandler(w http.ResponseWriter, r *http.Request) {
	dir := privateDir()
	var files []map[string]interface{}
	for _, d := range []string{dir, BASE_DIR} {
		ms, _ := filepath.Glob(filepath.Join(d, "hisab-entries-*.json*"))
		for _, p := range ms {
			info := map[string]interface{}{"name": filepath.Base(p), "path": p}
			raw, err := os.ReadFile(p)
			if err == nil {
				var b Batch
				if json.Unmarshal(raw, &b) == nil && b.BatchID != "" {
					info["count"] = len(b.Entries)
					info["encrypted"] = false
				} else {
					info["encrypted"] = true
					info["count"] = 0
				}
			}
			files = append(files, info)
		}
	}
	if files == nil {
		files = []map[string]interface{}{}
	}
	writeJSON(w, map[string]interface{}{"files": files})
}

func loadBatchFile(name, password string) (Batch, error) {
	var b Batch
	var raw []byte
	var err error
	for _, d := range []string{privateDir(), BASE_DIR} {
		p := filepath.Join(d, name)
		if raw, err = os.ReadFile(p); err == nil {
			break
		}
	}
	if err != nil {
		return b, fmt.Errorf("file not found: %s", name)
	}
	if json.Unmarshal(raw, &b) == nil && b.BatchID != "" {
		return b, nil
	}
	plain, derr := decryptJSON(raw, password)
	if derr != nil {
		return b, derr
	}
	if json.Unmarshal(plain, &b) != nil || b.BatchID == "" {
		return b, fmt.Errorf("decrypted, but it does not look like an entries file")
	}
	return b, nil
}

func pendingLoadHandler(w http.ResponseWriter, r *http.Request) {
	var body struct {
		File     string `json:"file"`
		Password string `json:"password"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	b, err := loadBatchFile(body.File, body.Password)
	if err != nil {
		writeJSON(w, map[string]interface{}{"error": err.Error()})
		return
	}
	writeJSON(w, map[string]interface{}{"batch": b.BatchID, "entries": b.Entries})
}

// Ek voucher Tally me daalo. Pehle normal import request, phir chhoti
// (bina REQUESTDESC) - kuch Tally versions me wahi chalti hai.
func importOne(e Entry, cash, sales string) (bool, []string) {
	resp, err := tallyPost(importRequestXML([]Entry{e}, cash, sales))
	if err != nil {
		return false, []string{"connection: " + err.Error()}
	}
	c, _, m := parseImportResult(resp)
	if c == 1 {
		return true, nil
	}
	// fallback: chhoti request
	minimal := "<ENVELOPE><HEADER><TALLYREQUEST>Import Data</TALLYREQUEST></HEADER><BODY><IMPORTDATA>" +
		"<REQUESTDATA><TALLYMESSAGE xmlns:UDF=\"TallyUDF\">" + voucherXML(e, cash, sales) +
		"</TALLYMESSAGE></REQUESTDATA></IMPORTDATA></BODY></ENVELOPE>"
	if resp2, err2 := tallyPost(minimal); err2 == nil {
		if c2, _, m2 := parseImportResult(resp2); c2 == 1 {
			return true, nil
		} else if len(m2) > 0 {
			m = m2
		}
	}
	if len(m) == 0 {
		m = []string{firstChars(resp, 200)}
	}
	return false, m
}

// pendingImportHandler: is build me band. Pehle ye phone se aayi entries ko
// Tally me voucher bana kar likhta tha. Munshi ab Tally me kuch nahi likhta -
// ek bhi raasta aisa nahi bacha. Purana code neeche pada hai, par ye handler
// seedha mana kar deta hai.
func pendingImportHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]interface{}{"error": "This build does not write to Tally. Munshiji has no path that creates a voucher in Tally."})
	return
}

func pendingImportHandlerOld(w http.ResponseWriter, r *http.Request) {
	var body struct {
		File     string `json:"file"`
		Password string `json:"password"`
		Cash     string `json:"cash"`
		Sales    string `json:"sales"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	b, err := loadBatchFile(body.File, body.Password)
	if err != nil {
		writeJSON(w, map[string]interface{}{"error": err.Error()})
		return
	}
	cash := body.Cash
	if cash == "" {
		cash = "Cash"
	}
	sales := body.Sales
	if sales == "" {
		sales = "Sales"
	}

	// pehle imported?
	bfile := filepath.Join(privateDir(), "imported-batches.json")
	imported := map[string]interface{}{}
	if raw, err := os.ReadFile(bfile); err == nil {
		json.Unmarshal(raw, &imported)
	}
	if _, dup := imported[b.BatchID]; dup {
		writeJSON(w, map[string]interface{}{"error": T("This batch was already sent to Tally before. Not sending it again.")})
		return
	}

	created, failed := 0, 0
	var msgs []string
	for _, e := range b.Entries {
		ok, m := importOne(e, cash, sales)
		if ok {
			created++
		} else {
			failed++
			msgs = append(msgs, m...)
		}
	}
	if created > 0 && failed == 0 {
		imported[b.BatchID] = map[string]string{"imported_at": time.Now().Format("2006-01-02 15:04"), "count": fmt.Sprintf("%d", created)}
		os.MkdirAll(privateDir(), 0755)
		raw, _ := json.MarshalIndent(imported, "", "  ")
		os.WriteFile(bfile, raw, 0644)
	}
	writeJSON(w, map[string]interface{}{
		"created": created, "failed": failed, "messages": strings.Join(msgs, " | "),
	})
}

// ---------- settings / folder ----------
// advancedHandler: andar ki jaanch dikhe ya nahi - ek switch.
func advancedHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	st.mu.Lock()
	if r.Method == "POST" {
		on := r.URL.Query().Get("on") == "1"
		st.settings.Advanced = on
		saveSettingsFile(st.settings)
	}
	on := st.settings.Advanced
	st.mu.Unlock()
	writeJSON(w, map[string]interface{}{"advanced": on})
}

func settingsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		var s settings
		json.NewDecoder(r.Body).Decode(&s)
		if s.AutoMinutes <= 0 {
			s.AutoMinutes = 30
		}
		if s.Days <= 0 {
			s.Days = 365
		}
		s.AutoChosen = true
		st.mu.Lock()
		// jo field bheji hi nahi, wo purani hi rahe (Save button theme/mode nahi bhejta)
		if s.Theme == "" {
			s.Theme = st.settings.Theme
		}
		if s.Mode == "" {
			s.Mode = st.settings.Mode
		}
		s.WriteButton = st.settings.WriteButton
		s.WriteAuto = st.settings.WriteAuto
		st.settings = s
		st.mu.Unlock()
		saveSettingsFile(s)
		ensureStartup(s.AutoStart)
		// Startup ka sach wapas bhejo: toggle ne sach me entry hatayi ya nahi.
		writeJSON(w, map[string]interface{}{
			"saved":          true,
			"startup_state":  STARTUP_STATE,
			"startup_note":   STARTUP_NOTE,
			"startup_failed": STARTUP_FAILED,
		})
		return
	}
	st.mu.Lock()
	s := st.settings
	st.mu.Unlock()
	writeJSON(w, map[string]interface{}{
		"encrypt": s.Encrypt, "auto_on": s.AutoOn, "auto_start": s.AutoStart, "auto_minutes": s.AutoMinutes,
		"days": s.Days, "from_date": s.FromDate, "to_date": s.ToDate, "private_dir": privateDir(),
		"proven_shapes": provenList(), "candidates": candidateShapes,
		"type_direction": s.TypeDirection,
		"manual_gstin":   s.ManualGSTIN,
		"theme":          s.Theme,
		"mode":           s.Mode,
		"old_exe_left":   OLD_EXE_LEFT,
		"startup_failed": STARTUP_FAILED,
		"startup_state":  STARTUP_STATE,
		"startup_note":   STARTUP_NOTE,
		// Pichhle sync ke data se, bina Tally se kuch poochhe.
		"voucher_fields": storedVoucherFields(PROBE_VOUCHER_NO),
	})
}

func tryShapeHandler(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	if strings.TrimSpace(in.Name) == "" {
		writeJSON(w, map[string]interface{}{"ok": false, "error": "no shape name given"})
		return
	}
	rows, bytes, err := tryShapeOnce(in.Name)
	res := map[string]interface{}{"ok": err == nil, "rows": rows, "bytes": bytes,
		"shape": in.Name, "proven": provenList()}
	if err != nil {
		res["error"] = err.Error()
	}
	writeJSON(w, res)
}

func openFolderHandler(w http.ResponseWriter, r *http.Request) {
	// ?which=program -> jahan program file hai (update ke liye).
	// warna data folder.
	dir := privateDir()
	if r.URL.Query().Get("which") == "program" {
		if exe, err := os.Executable(); err == nil {
			dir = filepath.Dir(exe)
		}
	} else {
		os.MkdirAll(dir, 0755)
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		// poora path pehle, phir naam: PATH me explorer na ho to bhi chale
		ex := filepath.Join(os.Getenv("WINDIR"), "explorer.exe")
		if _, err := os.Stat(ex); err != nil {
			ex = "explorer"
		}
		cmd = exec.Command(ex, dir)
	} else {
		cmd = exec.Command("xdg-open", dir)
	}
	// opened=false par bhi dir lautao: UI khud path dikha kar copy karne deta hai.
	// Yahan "error" mat bhejo, warna UI ka apna vaakya chhoot jata hai.
	err := cmd.Start()
	writeJSON(w, map[string]interface{}{"opened": err == nil, "dir": dir})
}

// ---------- auto sync ----------
func autoSyncLoop() {
	for {
		time.Sleep(20 * time.Second)
		st.mu.Lock()
		on := st.settings.AutoOn
		mins := st.settings.AutoMinutes
		running := st.running
		st.mu.Unlock()
		if !on || running || mins <= 0 {
			continue
		}
		// har interval pe ek baar (aakhri sync ka time history se)
		h := loadHistory()
		if len(h) > 0 {
			if t, err := time.Parse("02 Jan, 15:04", h[len(h)-1].Started); err == nil {
				now := time.Now()
				last := time.Date(now.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
				if now.Sub(last) < time.Duration(mins)*time.Minute {
					continue
				}
			}
		}
		if !tallyRunning() {
			continue
		}
		st.mu.Lock()
		st.running = true
		SYNC_STARTED = time.Now()
		st.pct = 1
		st.step = "Auto sync..."
		st.mu.Unlock()
		go func() {
			started := time.Now()
			PROGRESS = func(step string, pct int) {
				st.mu.Lock()
				st.step = step
				if pct > st.pct {
					st.pct = pct
				}
				st.mu.Unlock()
			}
			SYNC_FULL = false
			SYNC_MODE = "incremental"
			if _, ok := loadVCache(); !ok {
				SYNC_FULL = true
				SYNC_MODE = "full"
			}
			INC_FROM, INC_SKIP = planRun(SYNC_MODE, CUR_COMPANY)
			resetChangeCounts()
			err := exportData(false, "")
			PROGRESS = nil
			if err == nil {
				saveSyncStamp(SYNC_MODE)
			}
			st.mu.Lock()
			st.running = false
			st.mu.Unlock()
			e := historyEntry{Started: started.Format("02 Jan, 15:04"), Company: CUR_COMPANY,
				Duration: time.Since(started).Round(time.Second).String(), Status: "OK", Note: "auto, " + SYNC_MODE,
				Mode: SYNC_MODE, New: LAST_ADDED, Changed: LAST_CHANGED}
			if err != nil {
				e.Status = "FAIL"
				e.Note = err.Error()
			}
			appendHistory(e)
			// Sync ke baad apne aap dekho: Drive folder me koi locked phone entry
			// padi hai kya. User ko tab kholne ka intezaar nahi.
			if n := scanDriveInbox(); n > 0 {
				say("Phone entries from Drive:", n)
			}
		}()
	}
}

func startServer() (string, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(uiHTML)
	})
	mux.HandleFunc("/api/checks", checkHandler)
	mux.HandleFunc("/api/checks/state", checkStateHandler)
	mux.HandleFunc("/api/companies", companiesHandler)
	mux.HandleFunc("/api/diag", diagHandler)
	mux.HandleFunc("/api/sync", syncHandler)
	mux.HandleFunc("/api/import-tally-file", importFileHandler)
	mux.HandleFunc("/api/sync/state", syncStateHandler)
	mux.HandleFunc("/api/sync/info", syncInfoHandler)
	// 1.62: ek din ke voucher collection ka check - sirf padhta hai.
	mux.HandleFunc("/api/probe/collection", func(w http.ResponseWriter, r *http.Request) {
		day := strings.TrimSpace(r.URL.Query().Get("day"))
		if day == "" {
			day = todayTally()
		}
		writeJSON(w, collectionProbe(day))
	})
	mux.HandleFunc("/api/types", func(w http.ResponseWriter, r *http.Request) {
		// Data file se voucher types, aur har type ka data se nikla andaza.
		b, err := os.ReadFile(filepath.Join(privateDir(), OUT_FILE))
		if err != nil {
			writeJSON(w, map[string]interface{}{"types": []interface{}{}, "note": "no data yet"})
			return
		}
		var v struct {
			Dash struct {
				Books struct {
					Vouchers   []map[string]interface{} `json:"vouchers"`
					TypeCounts []map[string]interface{} `json:"type_counts"`
				} `json:"books"`
			} `json:"dash"`
		}
		if json.Unmarshal(b, &v) != nil {
			writeJSON(w, map[string]interface{}{"types": []interface{}{}, "note": "the data file could not be read"})
			return
		}
		inAmt := map[string]float64{}
		outAmt := map[string]float64{}
		for _, r := range v.Dash.Books.Vouchers {
			t, _ := r["type"].(string)
			if t == "" {
				continue
			}
			bk, _ := r["bucket"].(string)
			amt, _ := r["amount"].(float64)
			switch bk {
			case "sales", "bank_receipt":
				inAmt[t] += amt
			case "purchase", "payment":
				outAmt[t] += amt
			}
		}
		type row struct {
			Type    string  `json:"type"`
			Amount  float64 `json:"amount"`
			Implied string  `json:"implied"`
			InAmt   float64 `json:"in_amt"`
			OutAmt  float64 `json:"out_amt"`
		}
		var out []row
		for _, tc := range v.Dash.Books.TypeCounts {
			t, _ := tc["type"].(string)
			if t == "" {
				continue
			}
			amt, _ := tc["amount"].(float64)
			imp := "unknown"
			if inAmt[t] == 0 && outAmt[t] == 0 {
				imp = "neither"
			} else if inAmt[t] > outAmt[t] {
				imp = "in"
			} else if outAmt[t] > inAmt[t] {
				imp = "out"
			}
			out = append(out, row{Type: t, Amount: amt, Implied: imp, InAmt: inAmt[t], OutAmt: outAmt[t]})
		}
		st.mu.Lock()
		saved := st.settings.TypeDirection
		st.mu.Unlock()
		writeJSON(w, map[string]interface{}{"types": out, "saved": saved})
	})
	mux.HandleFunc("/api/changes", func(w http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(changePath())
		if err != nil {
			writeJSON(w, map[string]interface{}{"has": false, "note": "no sync has run yet"})
			return
		}
		var rec changeRecord
		if json.Unmarshal(b, &rec) != nil {
			writeJSON(w, map[string]interface{}{"has": false, "note": "the change record could not be read"})
			return
		}
		writeJSON(w, map[string]interface{}{"has": true, "record": rec})
	})
	mux.HandleFunc("/api/build", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]interface{}{"build": BuildTag, "version": AppVersion})
	})
	mux.HandleFunc("/api/history", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]interface{}{"entries": loadHistory()})
	})
	mux.HandleFunc("/api/file", fileHandler)
	mux.HandleFunc("/api/backup.enc", backupEncHandler)
	mux.HandleFunc("/api/backup/import", backupImportHandler)
	mux.HandleFunc("/api/pending", pendingHandler)
	mux.HandleFunc("/api/pending/load", pendingLoadHandler)
	mux.HandleFunc("/api/pending/import", pendingImportHandler)
	mux.HandleFunc("/api/write/entry", writeEntryHandler)
	mux.HandleFunc("/api/write/settings", writeSettingsHandler)
	mux.HandleFunc("/api/write/state", writeStateHandler)
	mux.HandleFunc("/api/write/resolve", writeResolutionHandler)
	mux.HandleFunc("/api/write/test", writeTestHandler)
	mux.HandleFunc("/api/quit", quitHandler)
	mux.HandleFunc("/api/settings", settingsHandler)
	// 1.75: advanced switch - apne aap se ek chhota endpoint, taaki settings
	// ka poora form bhejne ki zaroorat na pade.
	mux.HandleFunc("/api/advanced", advancedHandler)
	mux.HandleFunc("/api/try-shape", tryShapeHandler)
	mux.HandleFunc("/api/open-folder", openFolderHandler)
	mux.HandleFunc("/api/snapshot", snapHandler)
	mux.HandleFunc("/api/snapshot/pick", snapPickHandler)
	mux.HandleFunc("/api/update", updHandler)
	mux.HandleFunc("/api/update/check", updCheckHandler)
	mux.HandleFunc("/api/update/run", updRunHandler)
	mux.HandleFunc("/api/update/restore", updRestoreHandler)
	mux.HandleFunc("/api/vouchers", vouchersHandler)
	mux.HandleFunc("/api/ledger-range", ledgerRangeHandler)
	mux.HandleFunc("/api/tb", tbHandler)
	mux.HandleFunc("/api/stock-vouchers", stockVouchersHandler)
	mux.HandleFunc("/api/broker-report", brokerReportHandler)
	// 1.72: sirf PC par pade vouchers se bane reports - koi naya Tally read nahi.
	mux.HandleFunc("/api/insights", insightsHandler)
	mux.HandleFunc("/api/stock-diag", stockDiagHandler)
	mux.HandleFunc("/api/probe", probeHandler)
	mux.HandleFunc("/api/gstin", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "POST only"})
			return
		}
		var in struct {
			GSTIN string `json:"gstin"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		v := strings.ToUpper(strings.TrimSpace(in.GSTIN))
		if v != "" && !reGSTIN.MatchString(v) {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "That does not look like a GSTIN. A GSTIN is 15 characters, like 27AAAPL1234C1ZV."})
			return
		}
		st.mu.Lock()
		st.settings.ManualGSTIN = v
		s := st.settings
		st.mu.Unlock()
		saveSettingsFile(s)
		writeJSON(w, map[string]interface{}{"ok": true, "gstin": v, "from": "manual"})
	})
	mux.HandleFunc("/api/lines-census", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, linesCensusReport())
	})
	mux.HandleFunc("/api/field-census", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, fieldCensus(PROBE_VOUCHER_NO))
	})
	mux.HandleFunc("/api/full-check", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, runFullCheck())
	})
	mux.HandleFunc("/api/dashboard", dashboardHandler)

	mux.HandleFunc("/phone", phoneWebHandler)
	mux.HandleFunc("/phone/", phoneWebHandler)

	mux.HandleFunc("/api/search", searchHandler)
	mux.HandleFunc("/api/export.xlsx", xlsxHandler)
	mux.HandleFunc("/print", printHandler)
	mux.HandleFunc("/print/spice", spiceInvoiceHandler)
	mux.HandleFunc("/api/spice/profile", spiceProfileHandler)
	mux.HandleFunc("/api/spice/asset", spiceAssetHandler)

	mux.HandleFunc("/api/phone/info", phoneInfoHandler)
	mux.HandleFunc("/api/phone/ping", phonePingHandler)
	mux.HandleFunc("/api/phone/data", phoneDataHandler)
	// Phone -> PC entries (wahi WiFi). Inbox sirf is PC se padhi jaati hai.
	mux.HandleFunc("/api/phone/key", phoneKeyHandler)
	mux.HandleFunc("/api/phone/entry", phoneEntryHandler)
	mux.HandleFunc("/api/phone/inbox", phoneInboxHandler)
	mux.HandleFunc("/api/phone/inbox/done", phoneInboxDoneHandler)
	mux.HandleFunc("/api/cloud", cloudHandler)
	mux.HandleFunc("/api/cloud/test", cloudTestHandler)
	mux.HandleFunc("/api/cloud/publish", cloudPublishHandler)
	// TDL collection: sirf haath se, Settings ke button se. Koi sync, retry,
	// cloud ya test raasta ise nahi bulata.
	mux.HandleFunc("/api/balance/tdl", balanceTDLHandler)

	// Phone ke liye ek theek port: har baar wahi, taaki phone ka pata na
	// badle. 8090 se shuru, aage ke das.
	var ln net.Listener
	var err error
	for p := appPortBase; p < appPortBase+10; p++ {
		ln, err = net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", p))
		if err == nil {
			APPPORT = p
			break
		}
	}
	if ln == nil {
		return "", fmt.Errorf("no free port between %d and %d: %v", appPortBase, appPortBase+9, err)
	}
	go http.Serve(ln, lanGuard(mux))
	go cloudRetryLoop()
	return fmt.Sprintf("http://127.0.0.1:%d", APPPORT), nil
}

// lanGuard: is PC se sab kuch; WiFi par se sirf phone ke do read-only
// endpoint. Dashboard, sync, settings - sab sirf is PC par.
func lanGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if ip != nil && ip.IsLoopback() {
			next.ServeHTTP(w, r)
			return
		}
		// Phone ka app khud PC se aata hai, aur data bhi.
		if strings.HasPrefix(r.URL.Path, "/phone") {
			next.ServeHTTP(w, r)
			return
		}
		switch r.URL.Path {
		case "/api/phone/ping", "/api/phone/data", "/api/phone/key", "/api/phone/entry":
			next.ServeHTTP(w, r)
		default:
			http.Error(w, "This address only answers the Munshiji phone page.", http.StatusForbidden)
		}
	})
}

// ---------- cloud snapshot ----------

type cloudReq struct {
	On       *bool  `json:"on"`
	Owner    string `json:"owner"`
	Repo     string `json:"repo"`
	Branch   string `json:"branch"`
	Path     string `json:"path"`
	Public   *bool  `json:"public"`
	Auto     *bool  `json:"auto"`
	Token    string `json:"token"`
	Password string `json:"password"`
}

func cloudStatus() map[string]interface{} {
	st.mu.Lock()
	s := st.settings
	st.mu.Unlock()
	sec, has := loadCloudSecrets()
	owner := strings.TrimSpace(s.CloudOwner)
	repo := strings.TrimSpace(s.CloudRepo)
	pages := ""
	if owner != "" && repo != "" {
		pages = fmt.Sprintf("https://%s.github.io/%s/", strings.ToLower(owner), strings.ToLower(repo))
	}
	return map[string]interface{}{
		"on": s.CloudOn, "owner": s.CloudOwner, "repo": s.CloudRepo,
		"branch": s.CloudBranch, "path": s.CloudPath, "public": s.CloudPublic, "auto": s.CloudAuto,
		"has_token": has && sec.Token != "", "has_password": has && sec.Password != "",
		"last_at": s.CloudLastAt, "last_ok": s.CloudLastOK, "last_msg": s.CloudLastMsg,
		"last_sync": s.CloudLastSync, "pending": s.CloudPending,
		"pages_url": pages, "min_password": 12,
	}
}

func cloudHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		var q cloudReq
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			writeJSON(w, map[string]interface{}{"saved": false, "error": "The form could not be read."})
			return
		}
		if q.Password != "" {
			if prob := cloudPasswordProblem(q.Password); prob != "" {
				writeJSON(w, map[string]interface{}{"saved": false, "error": prob})
				return
			}
		}
		st.mu.Lock()
		if q.On != nil {
			st.settings.CloudOn = *q.On
		}
		if q.Public != nil {
			st.settings.CloudPublic = *q.Public
		}
		if q.Auto != nil {
			st.settings.CloudAuto = *q.Auto
		}
		if strings.TrimSpace(q.Owner) != "" {
			st.settings.CloudOwner = strings.TrimSpace(q.Owner)
		}
		if strings.TrimSpace(q.Repo) != "" {
			st.settings.CloudRepo = strings.TrimSpace(q.Repo)
		}
		st.settings.CloudBranch = strings.TrimSpace(q.Branch)
		st.settings.CloudPath = strings.TrimSpace(q.Path)
		saved := st.settings
		st.mu.Unlock()
		saveSettingsFile(saved)
		if q.Token != "" || q.Password != "" {
			if err := cloudSetSecrets(q.Token, q.Password); err != nil {
				writeJSON(w, map[string]interface{}{"saved": false, "error": "The token or password could not be saved: " + err.Error()})
				return
			}
		}
		writeJSON(w, map[string]interface{}{"saved": true, "status": cloudStatus()})
		return
	}
	writeJSON(w, cloudStatus())
}

// backupEncHandler: data file ki ek locked copy, WhatsApp se phone par bhejne ke liye.
// File hamesha locked hoti hai; passcode file me kabhi nahi jaata.
func backupEncHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(strings.TrimSpace(body.Password)) < 8 {
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]interface{}{"error": "A passcode of at least 8 characters is needed."})
		return
	}
	src, err := os.ReadFile(filepath.Join(privateDir(), OUT_FILE))
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		writeJSON(w, map[string]interface{}{"error": "No data file yet. Run a sync first."})
		return
	}
	enc, err := encryptJSON(src, body.Password)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		writeJSON(w, map[string]interface{}{"error": "The file could not be locked."})
		return
	}
	name := "hisab-backup-" + time.Now().Format("2006-01-02") + ".enc.json"
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Write(enc)
}

// backupImportHandler: phone se aayi locked backup ko PC par kholna.
// Purani file kabhi chupchap nahi mit-ti: pehle hisab-data.previous.json ban jaati hai.
func backupImportHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Text     string `json:"text"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 40<<20)).Decode(&body); err != nil || strings.TrimSpace(body.Text) == "" {
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]interface{}{"error": "No file was sent."})
		return
	}
	plain, err := decryptJSON([]byte(body.Text), body.Password)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]interface{}{"error": "This file did not open. Either the passcode is not the one it was made with, or the file was changed in between. If the passcode is forgotten, this file cannot be opened by anyone, including us."})
		return
	}
	var probe map[string]interface{}
	if err := json.Unmarshal(plain, &probe); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]interface{}{"error": "The file opened, but what is inside is not a Munshiji data file."})
		return
	}
	if _, ok := probe["company"]; !ok {
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]interface{}{"error": "This is not a Munshiji data file."})
		return
	}
	dir := privateDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		writeJSON(w, map[string]interface{}{"error": "The data folder could not be made."})
		return
	}
	cur := filepath.Join(dir, OUT_FILE)
	if _, err := os.Stat(cur); err == nil {
		prev := filepath.Join(dir, "hisab-data.previous.json")
		if b, err := os.ReadFile(cur); err == nil {
			_ = os.WriteFile(prev, b, 0600)
		}
	}
	if err := os.WriteFile(cur, plain, 0600); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		writeJSON(w, map[string]interface{}{"error": "The file could not be written. Nothing was replaced."})
		return
	}
	RESULT_DATA = nil // agla fetch file se padhe
	company, _ := probe["company"].(string)
	writeJSON(w, map[string]interface{}{"ok": true, "company": company,
		"message": "Opened. The books on this PC are now the ones from that backup. The earlier file was kept as hisab-data.previous.json."})
}

// balanceTDLHandler: TDL wali collection, sirf jab koi insaan button dabaye.
func balanceTDLHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	st.mu.Lock()
	running := st.running
	st.mu.Unlock()
	if running {
		writeJSON(w, map[string]interface{}{"ok": false, "error": "A sync is running. Let it finish first."})
		return
	}
	rows, raw, msg := tdlCollectionProbe()
	logSync("Balances (TDL collection, sent by hand): " + msg)
	out := map[string]interface{}{"ok": len(rows) > 0, "message": msg, "ledgers": len(rows)}
	if len(rows) > 0 {
		out["with_group"] = countGroups(rows)
	}
	if h := strings.TrimSpace(raw); h != "" {
		out["reply_head"] = firstChars(h, 400)
	}
	writeJSON(w, out)
}

func cloudTestHandler(w http.ResponseWriter, r *http.Request) {
	msg, err := cloudTest()
	if err != nil {
		writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true, "message": msg})
}

func cloudPublishHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	msg, err := cloudPublish()
	if err != nil {
		cloudRecordFail(err.Error())
		writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error(), "status": cloudStatus()})
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true, "message": msg, "status": cloudStatus()})
}

func corsOpen(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
}

func phoneCode() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.settings.PairCode == "" {
		st.settings.PairCode = fmt.Sprintf("%04d", 1000+int(time.Now().UnixNano()%9000))
		saveSettingsFile(st.settings)
	}
	return st.settings.PairCode
}

func phoneInfoHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]interface{}{
		"code": phoneCode(), "ip": lanIP(), "port": APPPORT, "serve_url": phoneServeURL(),
		// 1.53: update ke baad nayi copy ko pata chale ki purani kaunsi hai.
		"version":    AppVersion,
		"last_fetch": phoneLastText(), "fetches": PHONE_FETCHES,
		// Phone ki key: website wale app (Pages) me ek baar paste karne ke liye.
		"sync_key": phoneSyncKey(),
	})
}

func phonePingHandler(w http.ResponseWriter, r *http.Request) {
	corsOpen(w)
	if r.Method == "OPTIONS" {
		return
	}
	writeJSON(w, map[string]interface{}{"app": "hisab", "ok": true, "port": APPPORT})
}

func phoneDataHandler(w http.ResponseWriter, r *http.Request) {
	corsOpen(w)
	if r.Method == "OPTIONS" {
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	st.mu.Lock()
	want := st.settings.PairCode
	st.mu.Unlock()
	if want == "" || subtle.ConstantTimeCompare([]byte(code), []byte(want)) != 1 {
		w.WriteHeader(http.StatusForbidden)
		writeJSON(w, map[string]interface{}{"error": "wrong code"})
		return
	}
	if RESULT_DATA != nil {
		notePhoneFetch()
		writeJSON(w, RESULT_DATA)
		return
	}
	b, err := os.ReadFile(filepath.Join(privateDir(), OUT_FILE))
	if err != nil {
		writeJSON(w, map[string]interface{}{"error": "No data yet. Run a sync on the PC first."})
		return
	}
	notePhoneFetch()
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}

func notePhoneFetch() {
	phoneMu.Lock()
	PHONE_FETCHES++
	PHONE_LAST = time.Now()
	phoneMu.Unlock()
}

func phoneLastText() string {
	phoneMu.Lock()
	defer phoneMu.Unlock()
	if PHONE_LAST.IsZero() {
		return ""
	}
	return PHONE_LAST.Format("02 Jan, 15:04")
}

// importFileHandler: Tally ke apne export file se data banata hai. Koi live
// request nahi jaati; file private folder me rakhi jaati hai.
func importFileHandler(w http.ResponseWriter, r *http.Request) {
	b, rerr := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if rerr != nil || len(bytes.TrimSpace(b)) == 0 {
		writeJSON(w, map[string]interface{}{"started": false, "error": "The file was empty or could not be read."})
		return
	}
	st.mu.Lock()
	if st.running {
		st.mu.Unlock()
		writeJSON(w, map[string]interface{}{"started": false, "error": T("A sync is already running")})
		return
	}
	st.running = true
	st.pct = 1
	st.step = "Reading the Tally export file..."
	st.errMsg = ""
	st.summary = ""
	st.mu.Unlock()

	dir := filepath.Join(BASE_DIR, PRIVATE_DIR)
	os.MkdirAll(dir, 0755)
	p := filepath.Join(dir, "tally-export.xml")
	if werr := os.WriteFile(p, b, 0644); werr != nil {
		st.mu.Lock()
		st.running = false
		st.errMsg = werr.Error()
		st.mu.Unlock()
		writeJSON(w, map[string]interface{}{"started": false, "error": werr.Error()})
		return
	}

	go func() {
		started := time.Now()
		IMPORT_FILE = p
		PROGRESS = func(step string, pct int) {
			st.mu.Lock()
			st.step = T(step)
			if pct > st.pct {
				st.pct = pct
			}
			st.mu.Unlock()
		}
		err := exportData(false, "")
		IMPORT_FILE = ""
		PROGRESS = nil

		st.mu.Lock()
		st.running = false
		if err != nil {
			st.errMsg = err.Error()
		}
		company := CUR_COMPANY
		vouchers := 0
		if RESULT_DATA != nil {
			// Kul vouchers dash ke party-ledger list se, warna recent list se.
			if d, ok := RESULT_DATA["dash"].(map[string]interface{}); ok {
				if c, ok := d["counts"].(map[string]int); ok {
					vouchers = c["party_ledger"]
				}
			}
			if vouchers == 0 {
				if v, ok := RESULT_DATA["recent_vouchers"].([]VchRow); ok {
					vouchers = len(v)
				}
			}
			if c, ok := RESULT_DATA["company"].(string); ok && c != "" {
				company = c
			}
			st.summary = fmt.Sprintf("%d vouchers, file written | from Tally export file", vouchers)
			if DASH_LINE != "" {
				st.summary += " | " + DASH_LINE
			}
		}
		st.mu.Unlock()

		e := historyEntry{
			Started:  started.Format("02 Jan, 15:04"),
			Company:  company,
			Vouchers: vouchers,
			Duration: time.Since(started).Round(time.Second).String(),
			Status:   "OK",
			Note:     "from Tally export file",
		}
		if err != nil {
			e.Status = "FAIL"
			e.Note = err.Error()
		}
		appendHistory(e)
		// Sync ke baad apne aap dekho: Drive folder me koi locked phone entry
		// padi hai kya. User ko tab kholne ka intezaar nahi.
		if n := scanDriveInbox(); n > 0 {
			say("Phone entries from Drive:", n)
		}
	}()
	writeJSON(w, map[string]interface{}{"started": true})
}

// ---------- dashboard ----------
// PC par wahi data dikhta hai jo phone padhta hai: jo file sync likhti hai,
// wahi yahan seedhi jaati hai. Do jagah data rakhne ka sawaal hi nahi.
func dashboardHandler(w http.ResponseWriter, r *http.Request) {
	if RESULT_DATA != nil {
		writeJSON(w, RESULT_DATA)
		return
	}
	p := filepath.Join(privateDir(), OUT_FILE)
	b, err := os.ReadFile(p)
	if err != nil {
		if _, e2 := os.Stat(filepath.Join(privateDir(), "hisab-data.enc.json")); e2 == nil {
			writeJSON(w, map[string]interface{}{"error": "The data file is encrypted. Turn encryption off in Settings to see the dashboard here."})
			return
		}
		writeJSON(w, map[string]interface{}{"error": "No data yet. Run a sync first."})
		return
	}
	var v interface{}
	if json.Unmarshal(b, &v) != nil {
		writeJSON(w, map[string]interface{}{"error": "The data file could not be read."})
		return
	}
	writeJSON(w, v)
}

// /api/vouchers - sales/purchase detail ke liye. Filter: from, to, type, party, q.
func vouchersHandler(w http.ResponseWriter, r *http.Request) {
	all := loadVouchers()
	if all == nil {
		writeJSON(w, map[string]interface{}{"vouchers": []VoucherFull{}, "count": 0,
			"error": "No data yet. Run a sync first."})
		return
	}
	q := r.URL.Query()
	from, to := strings.ReplaceAll(q.Get("from"), "-", ""), strings.ReplaceAll(q.Get("to"), "-", "")
	typ := strings.ToLower(strings.TrimSpace(q.Get("type")))
	party := strings.ToLower(strings.TrimSpace(q.Get("party")))
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	withLines := q.Get("lines") == "1"
	out := []VoucherFull{}
	total := 0.0
	for _, v := range all {
		vd := strings.ReplaceAll(v.DateISO, "-", "")
		if from != "" && vd < from {
			continue
		}
		if to != "" && vd > to {
			continue
		}
		if typ != "" && !strings.Contains(strings.ToLower(v.Type), typ) {
			continue
		}
		if party != "" && !strings.Contains(strings.ToLower(v.Party), party) {
			continue
		}
		if search != "" {
			hay := strings.ToLower(v.Party + " " + v.No + " " + v.Type + " " + v.Narration)
			for _, it := range v.Items {
				hay += " " + strings.ToLower(it.Item)
			}
			for _, l := range v.Ledgers {
				hay += " " + strings.ToLower(l.Name)
			}
			if !strings.Contains(hay, search) {
				continue
			}
		}
		total += v.Amount
		// 1.57: Delivery Note jaisa voucher ledger ko chhoota hi nahi - har
		// jagah isi flag se bahar rakha jaata hai.
		{
			mv := isMoneyVoucher(v.Type)
			v.Money = &mv
		}
		if !withLines {
			v.Ledgers, v.Items = nil, nil
		}
		out = append(out, v)
	}
	writeJSON(w, map[string]interface{}{"vouchers": out, "count": len(out), "total": total,
		"lines_read": RESULT_DATA != nil && RESULT_DATA["vouchers_with_lines"] != nil})
}

// /api/probe - "Tally se kya mil sakta hai". Sirf haath se, sirf POST,
// aur sync chalte waqt nahi. Koi TDL nahi, koi write nahi.
func probeHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	st.mu.Lock()
	running := st.running
	st.mu.Unlock()
	if running {
		w.WriteHeader(http.StatusConflict)
		writeJSON(w, map[string]interface{}{"error": "A sync is running. Let it finish, then press again."})
		return
	}
	rep := runProbe()
	censusFromData(&rep)
	writeJSON(w, rep)
}

// ---------- snapshot folder ----------

func snapHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		var q struct {
			Folder  *string `json:"folder"`
			Name    *string `json:"name"`
			Auto    *bool   `json:"auto"`
			Publish bool    `json:"publish"`
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": "The form could not be read."})
			return
		}
		st.mu.Lock()
		if q.Folder != nil {
			st.settings.SnapFolder = strings.TrimSpace(*q.Folder)
		}
		if q.Name != nil {
			n := strings.TrimSpace(*q.Name)
			if n == "" {
				n = snapDefaultName
			}
			st.settings.SnapName = n
		}
		if q.Auto != nil {
			st.settings.SnapAuto = *q.Auto
		}
		saved := st.settings
		st.mu.Unlock()
		saveSettingsFile(saved)
		if q.Publish {
			msg, err := snapPublish()
			if err != nil {
				snapFail(err.Error())
				writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error(), "status": snapStatus()})
				return
			}
			writeJSON(w, map[string]interface{}{"ok": true, "msg": msg, "status": snapStatus()})
			return
		}
		writeJSON(w, map[string]interface{}{"ok": true, "status": snapStatus()})
		return
	}
	writeJSON(w, snapStatus())
}

func snapPickHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeJSON(w, map[string]interface{}{"ok": false, "error": "POST only"})
		return
	}
	dir, err := snapPickFolder()
	if err != nil {
		writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	st.mu.Lock()
	st.settings.SnapFolder = dir
	st.settings.SnapSynced = snapDriveLikely(dir)
	saved := st.settings
	st.mu.Unlock()
	saveSettingsFile(saved)
	writeJSON(w, map[string]interface{}{"ok": true, "folder": dir, "status": snapStatus()})
}
