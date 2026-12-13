package main

// dash.go - Rajiv ke paanch dashboard section: Sales, Purchase, Bank Receipt,
// Payment, Party Ledger. Sab kuch usi ek sync se banta hai.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Diagnostics aur sync summary ke liye ek line.
var DASH_LINE = ""

// Voucher type ka naam har company me apna hota hai (GST INVOICE, SH - Local
// Purchase...). Ye do lines box me dikhti hain taaki mapping dekhi ja sake.
var DASH_MAP_LINE = ""

// REG_AUDIT: Tally ke apne register ka jod (Sales/Purchase Register report).
// 1.58: milaan - hamara jod aur Tally ka jod, dono ek jagah.
var REG_AUDIT = map[string]interface{}{}

// SHOW_REGISTER_AUDIT: register ka milaan tab tak band hai jab tak asli Tally
// par ye pakka na ho ki register ki row me voucher ka amount hi aata hai.
// Code ped par rehta hai, build me nahi chalta.
const SHOW_REGISTER_AUDIT = false

var DASH_TYPES_LINE = ""

// voucher-map.json: paanch view kaunse voucher types se bante hain. App khud
// infer karke save karta hai; user ise badal sakta hai.
func voucherMapPath() string {
	return filepath.Join(BASE_DIR, PRIVATE_DIR, "voucher-map.json")
}

var viewLabels = []struct{ key, label string }{
	{"sales", "Sales"}, {"purchase", "Purchase"},
	{"bank_receipt", "Bank receipts"}, {"payment", "Payments"},
}

// 1.57: kaunsa voucher paisa hilata hai. Ye allow-list hai, deny-list nahi -
// jo naam yahan nahi hai wo kisi bhi jod me nahi jaata. Rajiv ne pakda:
// Delivery Note Tally me ledger ko chhoota hi nahi, par app use Dr me jod raha tha.
var moneyTypeWords = []string{
	"sale", "sales", "invoice", "purchase", "receipt", "payment", "journal",
	"contra", "credit note", "debit note", "creditnote", "debitnote",
	"sales order", // nahi - neeche hata diya jaata hai
}
var nonMoneyTypeWords = []string{
	"delivery note", "delivery challan", "receipt note", "sales order", "purchase order",
	"material in", "material out", "rejection in", "rejection out", "stock journal",
	"physical stock", "attendance", "payroll", "manufacturing journal", "job work",
	"goods receipt note", "goods return", "delivery", "challan", "order",
}

// isMoneyVoucher: naam se sirf ek guard. Asli faisla structure se hota hai -
// voucher ledger par post karta hai ya nahi (moneyOf).
func isMoneyVoucher(t string) bool {
	lt := strings.ToLower(strings.TrimSpace(t))
	if lt == "" {
		return false
	}
	return !deniedType(lt)
}

// deniedType: wo naam jo ledger par post hi nahi karte. Ye deny-list sirf
// guard hai - agar aisa naam phir bhi ledger par post kare, to use chhupaya
// nahi jaata, "contradiction" banakar Milaah screen par dikhaya jaata hai.
func deniedType(t string) bool {
	lt := strings.ToLower(strings.TrimSpace(t))
	for _, w := range nonMoneyTypeWords {
		if strings.Contains(lt, w) {
			return true
		}
	}
	return false
}

// moneyOf: paisa hilata hai ya nahi. Structure pehle, naam baad me.
// why: "money", "no-ledger" (koi ledger line nahi), "contradiction" (naam
// deny-list par hai par ledger par post kar raha hai).
func moneyOf(t string, hasLedger bool) (bool, string) {
	if !hasLedger {
		return false, "no-ledger"
	}
	if deniedType(t) {
		return false, "contradiction"
	}
	return true, "money"
}

// inferView: naam se andaza. Ye sirf pehli baar ka default hai.
func inferView(t string) string {
	lt := strings.ToLower(strings.TrimSpace(t))
	switch {
	case lt == "":
		return ""
	case strings.Contains(lt, "purchase"):
		return "purchase"
	case strings.Contains(lt, "sale") || strings.Contains(lt, "invoice"):
		return "sales"
	case strings.Contains(lt, "receipt"):
		return "bank_receipt"
	case strings.Contains(lt, "payment"):
		return "payment"
	}
	return ""
}

func loadVoucherMap(types map[string]int) map[string][]string {
	m := map[string][]string{}
	if b, err := os.ReadFile(voucherMapPath()); err == nil {
		var saved map[string][]string
		if json.Unmarshal(b, &saved) == nil && len(saved) > 0 {
			// Naye voucher type jo map me nahi hain, unhe andaze se jod do.
			changed := false
			for t := range types {
				v := inferView(t)
				if v == "" || inAnyView(saved, t) {
					continue
				}
				saved[v] = append(saved[v], t)
				changed = true
			}
			if changed {
				for _, v := range viewLabels {
					sort.Strings(saved[v.key])
				}
				if b, err := json.MarshalIndent(saved, "", "  "); err == nil {
					os.WriteFile(voucherMapPath(), b, 0644)
				}
			}
			return saved
		}
	}
	for t := range types {
		if v := inferView(t); v != "" {
			m[v] = append(m[v], t)
		}
	}
	for _, v := range viewLabels {
		sort.Strings(m[v.key])
	}
	if b, err := json.MarshalIndent(m, "", "  "); err == nil {
		if os.MkdirAll(filepath.Join(BASE_DIR, PRIVATE_DIR), 0755) == nil {
			os.WriteFile(voucherMapPath(), b, 0644)
		}
	}
	return m
}

func inAnyView(m map[string][]string, t string) bool {
	for _, list := range m {
		for _, name := range list {
			if strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(t)) {
				return true
			}
		}
	}
	return false
}

// viewOfType: pehle map dekho, warna naam se andaza.
func viewOfType(t string, m map[string][]string) string {
	lt := strings.ToLower(strings.TrimSpace(t))
	for _, v := range viewLabels {
		for _, name := range m[v.key] {
			if strings.EqualFold(strings.TrimSpace(name), lt) {
				return v.key
			}
		}
	}
	return inferView(t)
}

func mapLine(m map[string][]string) string {
	var parts []string
	for _, v := range viewLabels {
		if len(m[v.key]) > 0 {
			parts = append(parts, v.label+" <- "+strings.Join(m[v.key], ", "))
		}
	}
	return strings.Join(parts, " | ")
}

func typeLine(counts map[string]int) string {
	type kv struct {
		k string
		n int
	}
	list := make([]kv, 0, len(counts))
	for k, n := range counts {
		list = append(list, kv{k, n})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return list[i].k < list[j].k
	})
	shown := list
	extra := 0
	if len(shown) > 8 {
		extra = len(shown) - 8
		shown = shown[:8]
	}
	parts := make([]string, 0, len(shown))
	for _, it := range shown {
		parts = append(parts, fmt.Sprintf("%s %d", it.k, it.n))
	}
	out := strings.Join(parts, ", ")
	if extra > 0 {
		out += fmt.Sprintf(" (+%d more)", extra)
	}
	return out
}

type dashItem struct {
	Date   string  `json:"date"`
	Number string  `json:"no"`
	Type   string  `json:"type"`
	Party  string  `json:"party"`
	Amount float64 `json:"amount"`
	Note   string  `json:"note,omitempty"`
}

func amtOf(s string) float64 {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, ",", ""), "₹", ""))
	if s == "" {
		return 0
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	// Tally rate aksar "295.00/KG" ya "994.10 KGS" jaisa likhta hai - sirf
	// shuru ka number lo, baaki unit ka naam hai.
	return numPrefix(s)
}

// numPrefix: string ke shuru ka pehla number.
func numPrefix(s string) float64 {
	s = strings.TrimSpace(s)
	start := -1
	for i, r := range s {
		if (r >= '0' && r <= '9') || r == '-' || r == '.' {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			s = s[:i]
			break
		}
	}
	if start < 0 {
		return 0
	}
	if start > 0 {
		s = s[start:]
	}
	f, err := strconv.ParseFloat(strings.TrimRight(s, "."), 64)
	if err != nil {
		return 0
	}
	return f
}

func vchItem(m map[string]string) dashItem {
	return dashItem{
		Date:   pick(m, "date", "voucherdate"),
		Number: pick(m, "vouchernumber", "voucher_number", "vno"),
		Type:   pick(m, "vouchertypename", "vouchertype", "type"),
		Party:  pick(m, "partyledgername", "partyledger", "party"),
		Amount: amtOf(pick(m, "amount", "voucheramount", "value")),
	}
}

// fetchVoucherEntries: kuch Tally collections voucher ke andar ki ledger
// entries dete hain. Kaunsi chalti hai, ye Tally par nirbhar hai; jo pehli
// rows degi wahi use hoti hai. Kuch na mile to "" lautata hai.
// buildDash: paanch section ke liye rows + counts.
func buildDash(vch, ledg, entries []map[string]string, givenNote string) map[string]interface{} {
	banks := map[string]bool{}
	for _, l := range ledg {
		name := pick(l, "name", "ledgername")
		if name == "" {
			continue
		}
		parent := strings.ToLower(pick(l, "parent", "parentgroup", "primarygroup"))
		if strings.Contains(parent, "bank") || strings.Contains(strings.ToLower(name), "bank") {
			banks[strings.ToLower(name)] = true
		}
	}
	vled := map[string][]string{}
	vsum := map[string]float64{}
	for _, e := range entries {
		no := pick(e, "vouchernumber", "voucher_number", "vno", "date")
		ln := pick(e, "ledgername", "ledger")
		if no != "" && ln != "" {
			vled[no] = append(vled[no], strings.ToLower(ln))
			// 1.58: har voucher ke ledger lines ka jod - ye batata hai ki
			// voucher asli accounting entry hai ya sirf naam ke saath darj.
			vsum[no] += pickNum(e, "amount", "amt", "value")
		}
	}
	sales := []dashItem{}
	purchase := []dashItem{}
	recs := []dashItem{}
	pays := []dashItem{}
	party := []dashItem{}
	typeCount := map[string]int{}
	for _, v := range vch {
		if t := strings.TrimSpace(vchItem(v).Type); t != "" {
			typeCount[t]++
		}
	}
	vmap := loadVoucherMap(typeCount)
	DASH_MAP_LINE = mapLine(vmap)
	DASH_TYPES_LINE = typeLine(typeCount)
	for _, v := range vch {
		it := vchItem(v)
		switch viewOfType(it.Type, vmap) {
		case "sales":
			sales = append(sales, it)
		case "purchase":
			purchase = append(purchase, it)
		case "bank_receipt":
			recs = append(recs, it)
		case "payment":
			pays = append(pays, it)
		}
		if it.Party != "" {
			party = append(party, it)
		}
	}
	isBank := func(it dashItem) bool {
		ls := vled[it.Number]
		if len(ls) == 0 {
			return true // ledger entries nahi mile: type se hi ginte hain
		}
		for _, l := range ls {
			if banks[l] {
				return true
			}
		}
		return false
	}
	bankRec := []dashItem{}
	for _, it := range recs {
		if isBank(it) {
			bankRec = append(bankRec, it)
		}
	}
	bankPay := []dashItem{}
	for _, it := range pays {
		if isBank(it) {
			bankPay = append(bankPay, it)
		}
	}
	parties := map[string]bool{}
	for _, it := range party {
		parties[it.Party] = true
	}
	pl := make([]string, 0, len(parties))
	for p := range parties {
		pl = append(pl, p)
	}
	sort.Strings(pl)

	note := givenNote
	if note == "" {
		note = "Counts are by voucher type."
	}
	if len(vch) == 0 {
		note = "No voucher rows came back from Tally, so all five counts are 0."
	}
	DASH_LINE = fmt.Sprintf("Sales %d · Purchase %d · Bank receipts %d · Payments %d · Party ledger %d · parties %d",
		len(sales), len(purchase), len(bankRec), len(bankPay), len(party), len(parties))
	// Voucher dates bhi, taaki period ka sawaal wahin settle ho.
	if lo, hi := dateRange(vch); lo != "" {
		DASH_LINE += fmt.Sprintf(" · dates %s to %s", lo, hi)
	}
	if DASH_TYPES_LINE != "" {
		DASH_LINE += " · voucher types: " + DASH_TYPES_LINE
	}
	if DASH_MAP_LINE != "" {
		DASH_LINE += " · views: " + DASH_MAP_LINE
	}
	if BUSY {
		DASH_LINE += fmt.Sprintf(" · Tally did not answer in %s for the Day Book - it may still be building the report", secsText(REQ_TIMEOUT.Seconds()))
	}

	return map[string]interface{}{
		"counts": map[string]int{
			"sales": len(sales), "purchase": len(purchase),
			"bank_receipt": len(bankRec), "payment": len(bankPay),
			"party_ledger": len(party),
		},
		"sales":        sales,
		"purchase":     purchase,
		"bank_receipt": bankRec,
		"payment":      bankPay,
		"party_ledger": party,
		"parties":      pl,
		"note":         note,
		"books":        booksPayload(vch, ledg, vmap, vled, vsum),
	}
}

// ---------- books: dashboard ke liye poora data ----------
// Rajiv ne kaha: "jo jo data mila hai us ko dashboard me dalo". Isliye har
// voucher ek row banta hai, chahe wo paanch buckets me na aaye. Bucket sirf
// ek label hai; kuch bhi chhupta nahi.

type bookRow struct {
	YMD    string  `json:"ymd"`
	Date   string  `json:"date"`
	Type   string  `json:"type"`
	No     string  `json:"no"`
	Party  string  `json:"party"`
	Amount float64 `json:"amount"`
	Bucket string  `json:"bucket"`
	Money  bool    `json:"money"`
	Cash   string  `json:"cash,omitempty"`
	Bank   string  `json:"bank,omitempty"`
}

type typeRow struct {
	Type   string  `json:"type"`
	Count  int     `json:"count"`
	Amount float64 `json:"amount"`
}

type partyRow struct {
	Name     string  `json:"name"`
	Group    string  `json:"group"`
	Vouchers int     `json:"vouchers"`
	Amount   float64 `json:"amount"`
	Dr       float64 `json:"dr"`
	Cr       float64 `json:"cr"`
	Balance  float64 `json:"balance"`
	HasBal   bool    `json:"has_balance"`
	CmpDr    float64 `json:"computed_dr"`
	CmpCr    float64 `json:"computed_cr"`
	Other    int     `json:"other_vouchers"`
	Computed bool    `json:"computed"`
	Diff     float64 `json:"diff,omitempty"`
	DiffOK   bool    `json:"diff_ok,omitempty"`
}

func ymdOf(s string) string {
	d := make([]byte, 0, 8)
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			d = append(d, s[i])
		}
	}
	if len(d) >= 8 {
		return string(d[:8])
	}
	return ""
}

// balOf: "1,23,456.00 Dr" jaisa closing balance -> number + side.
func balOf(s string) (amt float64, dr bool, ok bool) {
	t := strings.TrimSpace(s)
	if t == "" {
		return 0, false, false
	}
	low := strings.ToLower(t)
	side := ""
	switch {
	case strings.HasSuffix(low, "dr"):
		side = "dr"
		t = strings.TrimSpace(t[:len(t)-2])
	case strings.HasSuffix(low, "cr"):
		side = "cr"
		t = strings.TrimSpace(t[:len(t)-2])
	}
	v := amtOf(t)
	neg := v < 0
	if neg {
		v = -v
	}
	// Tally me debit positive, credit negative. "Dr"/"Cr" likha ho to wahi
	// chalta hai, warna nishaan se.
	switch {
	case side == "dr":
		dr = true
	case side == "cr":
		dr = false
	case !neg:
		dr = true
	default:
		dr = false
	}
	return v, dr, true
}

func booksPayload(vch, ledg []map[string]string, vmap map[string][]string, vled map[string][]string, vsum map[string]float64) map[string]interface{} {
	// Cash aur bank ledger kaun hain: pehle Tally ka group, phir naam.
	cashNames, bankNames := map[string]bool{}, map[string]bool{}
	for _, l := range ledg {
		n := strings.ToLower(strings.TrimSpace(pick(l, "name", "ledgername")))
		if n == "" {
			continue
		}
		g := strings.ToLower(pick(l, "parent", "parentgroup", "primarygroup"))
		switch {
		case strings.Contains(g, "cash") || (g == "" && strings.Contains(n, "cash")):
			cashNames[n] = true
		case strings.Contains(g, "bank") || (g == "" && strings.Contains(n, "bank")):
			bankNames[n] = true
		}
	}
	rows := make([]bookRow, 0, len(vch))
	typeAgg := map[string]*typeRow{}
	partyAgg := map[string]*partyRow{}
	totals := map[string]float64{"sales": 0, "purchase": 0, "bank_receipt": 0, "payment": 0, "other": 0, "nonmoney": 0}
	var allTotal float64
	linesAvailable := 0
	for _, v := range vch {
		if len(vled[vchItem(v).Number]) > 0 {
			linesAvailable++
		}
	}
	var nonMoneyCount int
	var nonMoneyAmount float64
	var leftOutBalanced, leftOutUnbalanced int
	leftOut := map[string]int{}
	leftOutAmt := map[string]float64{}
	anyLines := false
	for _, v := range vch {
		it := vchItem(v)
		ymd := ymdOf(it.Date)
		disp := strings.TrimSpace(it.Date)
		if ymd != "" {
			if f := tallyDate(ymd); f != "" {
				disp = f
			}
		}
		b := viewOfType(it.Type, vmap)
		if b == "" {
			b = "other"
		}
		cashName, bankName := "", ""
		for _, ln := range vled[it.Number] {
			if cashNames[ln] && cashName == "" {
				cashName = ln
			}
			if bankNames[ln] && bankName == "" {
				bankName = ln
			}
		}
		hasLedger := len(vled[it.Number]) > 0
		if hasLedger {
			anyLines = true
		}
		var money bool
		var why string
		if linesAvailable == 0 {
			// Is sync me lines hi nahi aayi: tabhi naam se faisla, aur wo
			// screen par likha jaata hai.
			money, why = !deniedType(it.Type), "type-only"
		} else {
			money, why = moneyOf(it.Type, hasLedger)
		}
		if !money {
			leftOut[why]++
			leftOutAmt[why] += it.Amount
			if hasLedger {
				// Evidence, not a rule: kya is voucher ki ledger lines barabar
				// hain? Delivery Note ki aam taur par nahi hotin.
				sum := vsum[it.Number]
				if sum < 0 {
					sum = -sum
				}
				if sum < 0.01 {
					leftOutBalanced++
				} else {
					leftOutUnbalanced++
				}
			}
		}
		if !money {
			b = "nonmoney"
		}
		rows = append(rows, bookRow{YMD: ymd, Date: disp, Type: it.Type, No: it.Number,
			Party: it.Party, Amount: it.Amount, Bucket: b, Money: money, Cash: cashName, Bank: bankName})
		if money {
			totals[b] += it.Amount
			allTotal += it.Amount
		} else {
			nonMoneyCount++
			nonMoneyAmount += it.Amount
		}
		t := strings.TrimSpace(it.Type)
		if t == "" {
			t = "(no type)"
		}
		if typeAgg[t] == nil {
			typeAgg[t] = &typeRow{Type: t}
		}
		typeAgg[t].Count++
		if money {
			typeAgg[t].Amount += it.Amount
		}
		if p := strings.TrimSpace(it.Party); money && p != "" {
			if partyAgg[p] == nil {
				partyAgg[p] = &partyRow{Name: p}
			}
			partyAgg[p].Vouchers++
			partyAgg[p].Amount += it.Amount
			// Voucher se party ka balance: sale aur payment party ko debit
			// karte hain, purchase aur receipt credit. Jo bucket pata nahi,
			// wo jod me nahi jaata - uski ginti alag rakhi jaati hai.
			switch b {
			case "sales", "payment":
				partyAgg[p].CmpDr += it.Amount
			case "purchase", "bank_receipt":
				partyAgg[p].CmpCr += it.Amount
			default:
				partyAgg[p].Other++
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].YMD != rows[j].YMD {
			return rows[i].YMD > rows[j].YMD
		}
		return rows[i].No > rows[j].No
	})
	types := make([]typeRow, 0, len(typeAgg))
	for _, t := range typeAgg {
		types = append(types, *t)
	}
	sort.Slice(types, func(i, j int) bool {
		if types[i].Count != types[j].Count {
			return types[i].Count > types[j].Count
		}
		return types[i].Type < types[j].Type
	})
	// Har ledger ka group: Cash aur Bank ko alag dikhane ke liye. Ye wahi
	// List of Accounts se aata hai jo sync pehle se padhta hai - Tally se kuch
	// naya nahi maanga jaata.
	lgroups := map[string]string{}
	for _, l := range ledg {
		n := strings.TrimSpace(pick(l, "name", "ledgername"))
		if n == "" {
			continue
		}
		g := strings.TrimSpace(pick(l, "parent", "parentgroup", "primarygroup"))
		if g != "" {
			lgroups[n] = g
		}
	}
	// Ledger se group aur closing balance (naam se match).
	byName := map[string]map[string]string{}
	for _, l := range ledg {
		n := strings.ToLower(strings.TrimSpace(pick(l, "name", "ledgername")))
		if n != "" {
			byName[n] = l
		}
	}
	parties := make([]partyRow, 0, len(partyAgg))
	for _, p := range partyAgg {
		if l, ok := byName[strings.ToLower(p.Name)]; ok {
			p.Group = pick(l, "parent", "parentgroup", "primarygroup")
			if amt, dr, ok := balOf(pick(l, "closingbalance", "closing_balance", "balance")); ok {
				p.HasBal = true
				if dr {
					p.Dr, p.Balance = amt, amt
				} else {
					p.Cr, p.Balance = amt, -amt
				}
			}
		}
		parties = append(parties, *p)
	}
	// Jahan Tally ne closing balance nahi diya, wahan vouchers ka jod hi
	// balance hai - par use "computed" kehkar dikhaya jaata hai, Tally ka
	// figure banakar nahi. Opening balance isme nahi hai.
	for i := range parties {
		p := &parties[i]
		if p.HasBal {
			continue
		}
		if p.CmpDr == 0 && p.CmpCr == 0 {
			continue
		}
		p.Computed = true
		p.Balance = p.CmpDr - p.CmpCr
	}
	// Jin parties ka sirf closing balance hai (is period me koi voucher nahi),
	// wo bhi list me aayein - balance Tally ne hi diya hai.
	have := map[string]bool{}
	for _, p := range parties {
		have[strings.ToLower(p.Name)] = true
	}
	for _, l := range ledg {
		n := strings.TrimSpace(pick(l, "name", "ledgername"))
		if n == "" || have[strings.ToLower(n)] {
			continue
		}
		g := strings.ToLower(strings.TrimSpace(pick(l, "parent", "parentgroup", "primarygroup")))
		if g != "sundry debtors" && g != "sundry creditors" {
			continue
		}
		amt, dr, ok := balOf(pick(l, "closingbalance", "closing_balance", "balance"))
		if !ok {
			continue
		}
		pr := partyRow{Name: n, Group: pick(l, "parent", "parentgroup"), HasBal: true}
		if dr {
			pr.Dr, pr.Balance = amt, amt
		} else {
			pr.Cr, pr.Balance = amt, -amt
		}
		have[strings.ToLower(n)] = true
		parties = append(parties, pr)
	}
	// 1.57: milaan - hamara jod Tally ke apne closing balance se kitna alag hai.
	// Dono figure saath rakhe jaate hain taaki farq chhupe na.
	for i := range parties {
		p := &parties[i]
		if !p.HasBal || (p.CmpDr == 0 && p.CmpCr == 0) {
			continue
		}
		p.DiffOK = true
		p.Diff = (p.CmpDr - p.CmpCr) - (p.Dr - p.Cr)
	}
	sort.Slice(parties, func(i, j int) bool { return parties[i].Name < parties[j].Name })
	var drTotal, crTotal, cmpDr, cmpCr float64
	nTally, nComputed, otherVch := 0, 0, 0
	for _, p := range parties {
		drTotal += p.Dr
		crTotal += p.Cr
		if p.HasBal {
			nTally++
		}
		if p.Computed {
			nComputed++
			cmpDr += p.CmpDr
			cmpCr += p.CmpCr
		}
		otherVch += p.Other
	}
	// Jo Tally ne nahi diya wo vouchers se juda hua hai; dono jod alag rakhe
	// jaate hain taaki screen par pata rahe kaunsa figure kahan se aaya.
	drTotal += cmpDr
	crTotal += cmpCr
	lo, hi := dateRange(vch)
	return map[string]interface{}{
		"vouchers":       rows,
		"audit":          auditOf(parties, nonMoneyCount, nonMoneyAmount, leftOut, leftOutAmt, anyLines, leftOutBalanced, leftOutUnbalanced, totals["sales"], totals["purchase"]),
		"type_counts":    types,
		"party_balances": parties,
		"balance_source": BALANCE_SOURCE,
		"balance_groups": balanceGroups(parties),
		"balance_probe":  BALANCE_PROBE,
		"balance_diag":   BAL_DIAG,
		"ledger_groups":  lgroups,
		"totals": map[string]interface{}{
			"all": allTotal, "sales": totals["sales"], "purchase": totals["purchase"],
			"bank_receipt": totals["bank_receipt"], "payment": totals["payment"],
			"other": totals["other"], "debit": drTotal, "credit": crTotal,
			"from": lo, "to": hi, "count": len(rows),
			"from_tally": nTally, "from_vouchers": nComputed,
			"computed_debit": cmpDr, "computed_credit": cmpCr,
			"other_vouchers": otherVch,
			"nonmoney_count": nonMoneyCount, "nonmoney_amount": nonMoneyAmount,
		},
	}
}

// balanceGroups: balance read me kaunse group ke naam aaye, ginti ke saath.
// Isse ek hi line me pata chalta hai ki creditors ka group "Sundry Creditors"
// ke naam se aaya hi nahi - warna wahan 0 kyun dikhta hai.
func balanceGroups(parties []partyRow) []map[string]interface{} {
	count := map[string]int{}
	order := []string{}
	for _, p := range parties {
		if !p.HasBal {
			continue
		}
		g := strings.TrimSpace(p.Group)
		if g == "" {
			g = "(no group sent)"
		}
		if _, ok := count[g]; !ok {
			order = append(order, g)
		}
		count[g]++
	}
	out := []map[string]interface{}{}
	for _, g := range order {
		out = append(out, map[string]interface{}{"group": g, "parties": count[g]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i]["parties"].(int) > out[j]["parties"].(int) })
	return out
}

// auditOf: har wo jod jo app dikhata hai, aur uska Tally ke apne figure se
// milaan. Sirf wahi cheezein jahan Tally ka apna number mojood hai.
func auditOf(parties []partyRow, nonMoneyCount int, nonMoneyAmount float64, leftOut map[string]int, leftOutAmt map[string]float64, anyLines bool, balOK, balBad int, salesTotal, purchTotal float64) map[string]interface{} {
	type diffRow struct {
		Name  string  `json:"name"`
		Ours  float64 `json:"ours"`
		Tally float64 `json:"tally"`
		Diff  float64 `json:"diff"`
	}
	var mism []diffRow
	var oursSum, tallySum float64
	checked := 0
	for _, p := range parties {
		if !p.DiffOK {
			continue
		}
		checked++
		oursSum += p.CmpDr - p.CmpCr
		tallySum += p.Dr - p.Cr
		if p.Diff > 1 || p.Diff < -1 {
			mism = append(mism, diffRow{Name: p.Name, Ours: p.CmpDr - p.CmpCr, Tally: p.Dr - p.Cr, Diff: p.Diff})
		}
	}
	sort.Slice(mism, func(i, j int) bool {
		ai, aj := mism[i].Diff, mism[j].Diff
		if ai < 0 {
			ai = -ai
		}
		if aj < 0 {
			aj = -aj
		}
		return ai > aj
	})
	if len(mism) > 25 {
		mism = mism[:25]
	}
	type outRow struct {
		Why    string  `json:"why"`
		Count  int     `json:"count"`
		Amount float64 `json:"amount"`
	}
	var outs []outRow
	for k, n := range leftOut {
		outs = append(outs, outRow{Why: k, Count: n, Amount: leftOutAmt[k]})
	}
	sort.Slice(outs, func(i, j int) bool { return outs[i].Count > outs[j].Count })
	var regs []map[string]interface{}
	if SHOW_REGISTER_AUDIT {
		for _, nm := range []string{"Sales Register", "Purchase Register"} {
			v, ok := REG_AUDIT[nm]
			if !ok {
				continue
			}
			m, _ := v.(map[string]interface{})
			ours := salesTotal
			if nm == "Purchase Register" {
				ours = purchTotal
			}
			ts, _ := m["sum"].(float64)
			tr, _ := m["rows"].(int)
			regs = append(regs, map[string]interface{}{
				"name": nm, "tally": ts, "rows": tr, "ours": ours, "diff": ours - ts,
			})
		}
	}
	return map[string]interface{}{
		"registers":           regs,
		"lines_read":          anyLines,
		"left_out":            outs,
		"left_out_balanced":   balOK,
		"left_out_unbalanced": balBad,
		"party_checked":       checked,
		"party_mismatch":      len(mism),
		"party_ours":          oursSum,
		"party_tally":         tallySum,
		"party_diff":          oursSum - tallySum,
		"party_rows":          mism,
		"nonmoney_count":      nonMoneyCount,
		"nonmoney_amount":     nonMoneyAmount,
	}
}
