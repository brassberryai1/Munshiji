//go:build !console

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- search: sync ke baad jo rows PC ke paas hain, unhi par ----------
//
// Koi naya Tally request nahi. Search usi data par chalta hai jo sync laaya,
// isliye jawab turant aata hai aur Tally par koi bojh nahi padta.

type searchRow struct {
	Date    string  `json:"date"`
	YMD     string  `json:"ymd"`
	Type    string  `json:"type"`
	No      string  `json:"no"`
	Party   string  `json:"party"`
	Amount  float64 `json:"amount"`
	Bucket  string  `json:"bucket"`
	Hay     string  `json:"-"`
	AmtText string  `json:"-"`
}

type searchIndex struct {
	mu      sync.Mutex
	rows    []searchRow
	builtAt string
	source  string // "memory" ya file ka naam
	gen     int64  // kis sync ke baad bana
}

var searchIdx = &searchIndex{}

// currentPayload: jo data abhi PC ke paas hai - memory me, warna file se.
func currentPayload() (map[string]interface{}, string) {
	if RESULT_DATA != nil {
		return RESULT_DATA, "memory"
	}
	b, err := os.ReadFile(filepath.Join(privateDir(), OUT_FILE))
	if err != nil {
		return nil, ""
	}
	var m map[string]interface{}
	if json.Unmarshal(b, &m) != nil {
		return nil, ""
	}
	return m, OUT_FILE
}

func asNum(v interface{}) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case json.Number:
		f, _ := t.Float64()
		return f
	}
	return 0
}

func asStr(v interface{}) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// inrPlain: 42945.5 -> "42945.50" (bina comma), search ke liye.
func inrPlain(f float64) string {
	return strconv.FormatFloat(f, 'f', 2, 64)
}

func buildSearchIndex() []searchRow {
	searchIdx.mu.Lock()
	defer searchIdx.mu.Unlock()
	payload, src := currentPayload()
	gen := dataGen.Load()
	if payload == nil {
		searchIdx.rows = nil
		return nil
	}
	var rows []searchRow
	// books.vouchers kabhi typed slice hota hai, kabhi file se aaya
	// []interface{} - dono ke liye ek hi raasta: JSON se guzaar do.
	books, hasBooks := payload["books"]
	if !hasBooks {
		// Asli file me books dash ke andar rehti hai: dash.books
		if dash, ok := payload["dash"].(map[string]interface{}); ok {
			books, hasBooks = dash["books"]
		}
	}
	if hasBooks {
		if raw, err := json.Marshal(books); err == nil {
			var parsed struct {
				Vouchers []searchRow `json:"vouchers"`
			}
			if json.Unmarshal(raw, &parsed) == nil {
				rows = parsed.Vouchers
			}
		}
	}
	// Voucher ke andar ki cheezein - item, narration, ledger - bhi khoj me
	// aati hain. Ye sab pehle se saved data me hai, koi naya Tally request nahi.
	deep := map[string]string{}
	for _, v := range loadVouchers() {
		var b strings.Builder
		b.WriteString(v.Narration)
		for _, it := range v.Items {
			b.WriteString(" \x00 ")
			b.WriteString(it.Item)
			if it.Desc != "" {
				b.WriteString(" ")
				b.WriteString(it.Desc)
			}
		}
		for _, l := range v.Ledgers {
			b.WriteString(" \x00 ")
			b.WriteString(l.Name)
		}
		deep[v.No+"|"+v.DateISO] = strings.ToLower(b.String())
		deep[v.No+"|"] = strings.ToLower(b.String())
	}
	for i := range rows {
		rows[i].AmtText = inrPlain(rows[i].Amount)
		commas := addCommas(rows[i].Amount)
		// Bucket ke saadhe shabd bhi jodte hain, taaki "sales" ya "purchase"
		// likhne par us taraf ke voucher mil jaayen, chahe Tally me type ka
		// naam "GST INVOICE" ho.
		rows[i].Hay = strings.ToLower(strings.Join([]string{
			rows[i].Date, rows[i].YMD, rows[i].Type, rows[i].No, rows[i].Party,
			rows[i].AmtText, commas, bucketWords(rows[i].Bucket),
			deep[rows[i].No+"|"+rows[i].YMD], deep[rows[i].No+"|"],
		}, "\x00"))
	}
	searchIdx.rows = rows
	searchIdx.source = src
	searchIdx.builtAt = nowText()
	searchIdx.gen = gen
	return rows
}

func addCommas(f float64) string {
	s := strconv.FormatFloat(f, 'f', 2, 64)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	dot := strings.Index(s, ".")
	intPart := s
	if dot >= 0 {
		intPart = s[:dot]
	}
	// Indian style: last 3, then groups of 2.
	var out []string
	n := len(intPart)
	i := n
	first := true
	for i > 0 {
		step := 3
		if !first {
			step = 2
		}
		start := i - step
		if start < 0 {
			start = 0
		}
		out = append([]string{intPart[start:i]}, out...)
		i = start
		first = false
	}
	res := strings.Join(out, ",")
	if dot >= 0 {
		res += s[dot:]
	}
	if neg {
		res = "-" + res
	}
	return res
}

func searchRows(q string, limit int) ([]searchRow, int, float64) {
	searchIdx.mu.Lock()
	rows := searchIdx.rows
	stale := rows == nil || searchIdx.gen != dataGen.Load()
	searchIdx.mu.Unlock()
	if stale {
		rows = buildSearchIndex()
	}
	needle := strings.ToLower(strings.TrimSpace(q))
	if needle == "" {
		// Khaali khoj ka matlab: poora period (Excel aur PDF export isi ko lete hain).
		var total float64
		for _, r := range rows {
			total += r.Amount
		}
		out := rows
		if limit > 0 && len(out) > limit {
			out = out[:limit]
		}
		return out, len(rows), total
	}
	// Number wali khoj: "42945" ya "42,945" - amount ke shuru ke hisse se.
	numNeedle := strings.NewReplacer(",", "", " ", "").Replace(needle)
	digitsOnly := numNeedle
	for _, c := range numNeedle {
		if (c < '0' || c > '9') && c != '.' && c != '-' {
			digitsOnly = ""
			break
		}
	}
	var hits []searchRow
	var total float64
	for _, r := range rows {
		match := strings.Contains(r.Hay, needle)
		if !match && digitsOnly != "" && digitsOnly != "." {
			if strings.Contains(strings.Replace(r.AmtText, ".", "", 1), strings.Replace(digitsOnly, ".", "", 1)) {
				match = true
			}
		}
		if match {
			hits = append(hits, r)
			total += r.Amount
		}
	}
	// Nayi tareekh pehle.
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].YMD != hits[j].YMD {
			return hits[i].YMD > hits[j].YMD
		}
		return hits[i].No > hits[j].No
	})
	n := len(hits)
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, n, total
}

func searchHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if strings.TrimSpace(q) == "" {
		// UI khud khaali box par kuch nahi maangta; yahan saaf jawab dete hain.
		writeJSON(w, map[string]interface{}{"q": q, "count": 0, "total": 0, "shown": 0, "rows": []searchRow{}})
		return
	}
	limit := 300
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 2000 {
			limit = n
		}
	}
	rows, count, total := searchRows(q, limit)
	if rows == nil {
		rows = []searchRow{}
	}
	writeJSON(w, map[string]interface{}{
		"q": q, "count": count, "total": total, "shown": len(rows), "rows": rows,
	})
}

func nowText() string { return time.Now().Format("2006-01-02 15:04") }

// xlsxHandler: jo rows search se aayi (ya poora period), Excel file me.
func xlsxHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	rows, count, total := searchRows(q, 0)
	if rows == nil {
		rows = []searchRow{}
	}
	payload, _ := currentPayload()
	company, period := "", ""
	if payload != nil {
		company = asStr(payload["company"])
		period = periodText(payload)
	}
	title := "All vouchers in the period"
	if strings.TrimSpace(q) != "" {
		title = "Search: " + q
	}
	b, err := buildXLSX(xlsxBook{
		Company: company, Period: period, Title: title, Rows: rows,
		Count: count, Total: total, Generated: nowText(),
	})
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		writeJSON(w, map[string]interface{}{"error": err.Error()})
		return
	}
	name := "MunshijiPro-vouchers-" + dateStampForFile() + ".xlsx"
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Write(b)
}

func dateStampForFile() string {
	t := nowText() // "2026-12-09 18:22"
	t = strings.ReplaceAll(t, "-", "")
	t = strings.ReplaceAll(t, ":", "")
	t = strings.ReplaceAll(t, " ", "-")
	if len(t) > 15 {
		t = t[:15]
	}
	return t
}

// periodText: "01-Apr-2026 to 26-Sep-2026"
func periodText(payload map[string]interface{}) string {
	var books map[string]interface{}
	if dash, ok := payload["dash"].(map[string]interface{}); ok {
		books, _ = dash["books"].(map[string]interface{})
	}
	if books == nil {
		books, _ = payload["books"].(map[string]interface{})
	}
	if books == nil {
		return ""
	}
	t, ok := books["totals"].(map[string]interface{})
	if !ok {
		return ""
	}
	from, to := asStr(t["from"]), asStr(t["to"])
	if from == "" && to == "" {
		return ""
	}
	return from + " to " + to
}

// bucketWords: search me kaam aane wale saadhe shabd.
func bucketWords(bucket string) string {
	switch bucket {
	case "sales":
		return "sales money in"
	case "bank_receipt":
		return "receipt bank receipt money in"
	case "purchase":
		return "purchase money out"
	case "payment":
		return "payment money out"
	}
	return "other neither in nor out"
}
