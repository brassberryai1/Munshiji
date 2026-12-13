// incremental.go - "pehli baar poora, uske baad sirf naya" sync.
//
// Poore saal ko din-dar-din dobara nahi kheenchna: jo vouchers ek baar aa gaye
// wo voucher-cache.json me rehte hain, aur agli baar sirf aakhri date ke baad
// ke din poochhe jaate hain. Sab kuch usi PC par rehta hai.

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Ek run ke liye plan. syncHandler/autoSyncLoop inhe set karte hain.
var (
	INC_FROM    string // Day Book walk yahan se shuru; khaali = FROM_DATE (poora)
	INC_SKIP    bool   // sach = Day Book bilkul mat poochho (kuch naya nahi)
	INC_WALK_OK bool   // day-by-day walk bina ruke poora chala
	SYNC_FULL   bool   // is baar poora sync (user ne khud chaha)
	SYNC_MODE   = "incremental"
	CACHE_USED  int // purane vouchers cache se
)

type vcache struct {
	Company    string              `json:"company"`
	PeriodFrom string              `json:"period_from"`
	PeriodTo   string              `json:"period_to"`
	LastDate   string              `json:"last_date"` // yyyymmdd
	SavedAt    string              `json:"saved_at"`
	Vouchers   []map[string]string `json:"vouchers"`
}

func vcachePath() string { return filepath.Join(BASE_DIR, PRIVATE_DIR, "voucher-cache.json") }

func loadVCache() (vcache, bool) {
	var c vcache
	b, err := os.ReadFile(vcachePath())
	if err != nil {
		return c, false
	}
	if json.Unmarshal(b, &c) != nil {
		return c, false
	}
	if c.Vouchers == nil {
		c.Vouchers = []map[string]string{}
	}
	return c, true
}

func saveVCache(c vcache) error {
	c.SavedAt = time.Now().Format("2006-01-02 15:04")
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	os.MkdirAll(filepath.Dir(vcachePath()), 0755)
	return writeFileAtomic(vcachePath(), b)
}

// planRun: is run me Day Book kis din se poochhna hai.
// Poora sync, ya cache kisi doosri company ka, to shuru se.
func planRun(mode, company string) (walkFrom string, skip bool) {
	c, ok := loadVCache()
	if mode == "full" || !ok || len(c.Vouchers) == 0 || !sameCompany(c.Company, company) {
		return "", false
	}
	last := c.LastDate
	if last == "" {
		last = maxVoucherYMD(c.Vouchers)
	}
	today := todayTally()
	if last == "" || last >= today {
		return "", true
	}
	nx := nextDay(last)
	if nx == "" || nx > today {
		return "", true
	}
	return nx, false
}

func sameCompany(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		// Company ka naam nahi mila: cache ko usi company ka maano.
		return true
	}
	return strings.EqualFold(a, b)
}

// nextDay: "20261205" -> "20261206"
func nextDay(ymd string) string {
	t, ok := tdate(ymd)
	if !ok {
		return ""
	}
	return t.AddDate(0, 0, 1).Format("20060102")
}

// maxVoucherYMD: rows me sabse nayi date.
func maxVoucherYMD(rows []map[string]string) string {
	max := ""
	for _, r := range rows {
		d := ymdOfVoucher(r)
		if d > max {
			max = d
		}
	}
	return max
}

func ymdOfVoucher(r map[string]string) string {
	for _, k := range []string{"date", "voucherdate"} {
		if v, ok := r[k]; ok && v != "" {
			if d := ymdOnly(v); d != "" {
				return d
			}
			if t, ok := tdate(v); ok {
				return t.Format("20060102")
			}
		}
	}
	return ""
}

// changeRecord: is run me kya naya ya badla. "Sirf jo badla" view isi se banta
// hai - screen compare se nahi. File me rehta hai, isliye restart ke baad bhi
// wahi dikhta hai.
type changeRecord struct {
	At       string              `json:"at"`
	Mode     string              `json:"mode"`
	Added    int                 `json:"added"`
	Changed  int                 `json:"changed"`
	Removed  int                 `json:"removed"`
	Total    float64             `json:"total"`
	Vouchers []map[string]string `json:"vouchers"`
	Note     string              `json:"note"`
}

func changePath() string { return filepath.Join(BASE_DIR, PRIVATE_DIR, "last-changes.json") }

func changeKey(r map[string]string) string {
	return strings.Join([]string{pick(r, "date"), pick(r, "vouchernumber"), pick(r, "partyledgername")}, "|")
}

func sameRow(a, b map[string]string) bool {
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	for k, v := range b {
		if a[k] != v {
			return false
		}
	}
	return true
}

// diffVouchers: purane set se naya set. Naya = naya voucher; badla = usi
// voucher me kuch badal gaya (amount, narration, party).
func diffVouchers(prev, now []map[string]string) (added, changed, removed []map[string]string) {
	pm := map[string]map[string]string{}
	for _, r := range prev {
		pm[changeKey(r)] = r
	}
	seen := map[string]bool{}
	for _, r := range now {
		k := changeKey(r)
		seen[k] = true
		if old, ok := pm[k]; !ok {
			added = append(added, r)
		} else if !sameRow(old, r) {
			changed = append(changed, r)
		}
	}
	// Tally se delete hue vouchers: sirf poore sync me pata chalte hain.
	for k, old := range pm {
		if !seen[k] {
			removed = append(removed, old)
		}
	}
	return added, changed, removed
}

// Is run me kitne naye aur kitne badle - history ke liye. Sync ke shuru me
// reset hota hai, isliye pichhle run ke aankde agli baar nahi chipakte.
var LAST_ADDED, LAST_CHANGED int
var LAST_MODE string

func resetChangeCounts() { LAST_ADDED, LAST_CHANGED, LAST_MODE = 0, 0, "" }

func saveChangeRecord(mode string, added, changed, removed []map[string]string) {
	LAST_ADDED, LAST_CHANGED, LAST_MODE = len(added), len(changed), mode
	rec := changeRecord{
		At:       time.Now().Format("2006-01-02 15:04"),
		Mode:     mode,
		Added:    len(added),
		Changed:  len(changed),
		Removed:  len(removed),
		Vouchers: append(append([]map[string]string{}, added...), changed...),
	}
	for _, r := range rec.Vouchers {
		rec.Total += amtOf(pick(r, "amount"))
	}
	if rec.Vouchers == nil {
		rec.Vouchers = []map[string]string{}
	}
	if rec.Added == 0 && rec.Changed == 0 && rec.Removed == 0 {
		rec.Note = "nothing new in this sync"
	}
	if rec.Removed > 0 {
		rec.Note = itoa(rec.Removed) + " vouchers are no longer in Tally and were taken out of the books"
	}
	if b, err := json.Marshal(rec); err == nil {
		saveFileAtomic(changePath(), b)
	}
}

func saveFileAtomic(path string, b []byte) {
	os.MkdirAll(filepath.Dir(path), 0755)
	writeFileAtomic(path, b)
}

// mergeCache: purane vouchers + is run me aaye naye, ek hi list.
// ymdOnly: "2026-04-01" ya "20260401" -> "20260401" (server.go ka ymd
// console build me nahi hota, isliye yahan apna).
func ymdOnly(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 10 && strings.Contains(v, "-") {
		return strings.ReplaceAll(v[:10], "-", "")
	}
	if len(v) == 8 {
		return v
	}
	return ""
}

func mergeCache(c vcache, fresh []map[string]string) []map[string]string {
	all := make([]map[string]string, 0, len(c.Vouchers)+len(fresh))
	all = append(all, c.Vouchers...)
	all = append(all, fresh...)
	return dedupVouchers(all)
}
