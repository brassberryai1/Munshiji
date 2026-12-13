// fullcheck.go - poore data par ek saath jaanch. Har voucher, har wahi cheez
// jo bill par dikhti hai. Kuch Tally se nahi maanga jaata: sirf wahi file
// padhi jaati hai jo pichhle sync me is PC par aa chuki hai.

package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

type CheckRow struct {
	Voucher string `json:"voucher"`
	A       string `json:"a"` // pehla number ya shabd
	B       string `json:"b"` // doosra number ya shabd
	Note    string `json:"note,omitempty"`
}

type CheckKind struct {
	Key       string     `json:"key"`
	Title     string     `json:"title"` // kya jaancha, saaf shabdon me
	Count     int        `json:"count"`
	Rows      []CheckRow `json:"rows"`
	Truncated bool       `json:"truncated,omitempty"`
	Note      string     `json:"note,omitempty"` // jab ye cheez data me hi nahi hai
}

type CheckField struct {
	Field string `json:"field"` // jo field
	App   string `json:"app"`   // Tally se jo aaya
	Check string `json:"check"` // yahan jod kar dekha - kitna baithta hai
	OK    bool   `json:"ok"`    // jaanch baithi
	Known bool   `json:"known"` // Tally ne ye field bheji hi hai
}

type FullCheck struct {
	Ran        bool         `json:"ran"`
	Vouchers   int          `json:"vouchers"`
	From       string       `json:"from"`
	To         string       `json:"to"`
	SyncedAt   string       `json:"synced_at"`
	Kinds      []CheckKind  `json:"kinds"`
	Total      int          `json:"total"`       // saari findings
	VouchersIn int          `json:"vouchers_in"` // kitne voucher me kuch mila
	Clean      bool         `json:"clean"`
	Checklist  []CheckField `json:"checklist"`
	ChkNumber  string       `json:"chk_number"`
	ChkNote    string       `json:"chk_note,omitempty"`
	Note       string       `json:"note,omitempty"`
}

const checkRowCap = 12

// fmtAmt: do paise ka number, bina hazaar ke comma ke - jaisa file me hai.
func fmtAmt(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

func near(a, b, tol float64) bool { return math.Abs(a-b) < tol }

// runFullCheck: pichhle sync ki file par poori jaanch.
func runFullCheck() FullCheck {
	c, ok := loadVCache()
	if !ok || len(c.Vouchers) == 0 {
		return FullCheck{Kinds: []CheckKind{}, Checklist: []CheckField{},
			Note: "There is no synced data on this PC yet. Run a sync once, then press this again."}
	}
	vs, _, _ := buildVouchers(c.Vouchers)
	for i := range vs {
		hydrateVoucher(&vs[i])
	}
	out := checkVouchers(vs, len(c.Vouchers))
	out.Ran = true
	out.SyncedAt = c.SavedAt
	return out
}

// checkVouchers: jaanch khud - file se nahi, voucher se. Isliye ise seedha
// bhi test kiya ja sakta hai.
func checkVouchers(vs []VoucherFull, fileRows int) FullCheck {
	out := FullCheck{Kinds: []CheckKind{}, Checklist: []CheckField{}}
	out.Vouchers = len(vs)
	if len(vs) > 0 {
		out.From, out.To = vs[len(vs)-1].Date, vs[0].Date // buildVouchers newest pehle
	}

	add := map[string]*CheckKind{}
	order := []string{}
	push := func(key, title string, r CheckRow) {
		k, ok := add[key]
		if !ok {
			k = &CheckKind{Key: key, Title: title, Rows: []CheckRow{}}
			add[key] = k
			order = append(order, key)
		}
		k.Count++
		if len(k.Rows) < checkRowCap {
			k.Rows = append(k.Rows, r)
		} else {
			k.Truncated = true
		}
	}
	note := func(key, title, msg string) {
		k, ok := add[key]
		if !ok {
			k = &CheckKind{Key: key, Title: title, Rows: []CheckRow{}}
			add[key] = k
			order = append(order, key)
		}
		if k.Note == "" {
			k.Note = msg
		}
	}

	// GSTIN wahi jagah se jo voucher screen padhti hai: voucher ke apne
	// field. Ek baar dekh lete hain ki data me ye field aata hai ya nahi.
	gstinOf := func(v *VoucherFull) string {
		for k, val := range v.Fields {
			if strings.Contains(strings.ToUpper(k), "GSTIN") && strings.TrimSpace(val) != "" {
				return strings.TrimSpace(val)
			}
		}
		return ""
	}
	gstinInData := false
	for i := range vs {
		if gstinOf(&vs[i]) != "" {
			gstinInData = true
			break
		}
	}

	dups := map[string]int{}
	for _, v := range vs {
		dups[dupKey(&v)]++
	}
	seenDup := map[string]bool{}

	noGstin := 0
	multiNote := 0
	vouchersWithSomething := map[string]bool{}
	mark := func(v *VoucherFull) { vouchersWithSomething[v.No] = true }

	for i := range vs {
		v := &vs[i]
		no := v.No
		if no == "" {
			no = "(no number)"
		} else if !strings.Contains(no, "/") && strings.TrimSpace(v.Type) != "" {
			// Bina series wala number akele "21" jaisa dikhta hai - uske saath
			// voucher ka type likhte hain, warna do series ke 21 ek lagte hain.
			no = no + " (" + v.Type + ")"
		}

		// 1. Bori ki ginti: number kitne, wajan kitne.
		nums, weights := 0, 0
		bagSum := 0.0
		bagSumOK := true
		// Bori ke number aur wajan sirf item line ke apne field text se.
		// Voucher-level field map yahan nahi - wahan se wahi values dobara
		// aati hain aur ginti do guni ho jaati hai. Ginti key se hoti hai,
		// value ke andar ke ankon se nahi: "40.20" ek wajan hai, do nahi.
		for _, it := range v.Items {
			for _, pr := range udfPairs(it.Udf) {
				if strings.TrimSpace(pr[1]) == "" {
					continue
				}
				switch pr[0] {
				case "vaibhtotalthan", "vaibhtotal", "bag", "bagno", "bagnumber":
					nums++
				case "vmeter", "vmeterweight":
					weights++
				}
			}
			for _, b := range it.Bags {
				f, err := strconv.ParseFloat(strings.TrimSpace(b.Weight), 64)
				if err != nil {
					bagSumOK = false
					continue
				}
				bagSum += f
			}
		}
		if weights > 0 && nums > 0 && nums != weights {
			push("bag_count", "Bag numbers against bag weight values on the same voucher", CheckRow{Voucher: no, A: fmt.Sprintf("%d bag numbers", nums), B: fmt.Sprintf("%d bag weights", weights)})
			mark(v)
		}
		// 2. Bori ke wajan ka jod aur gross weight.
		if w := v.Weight; w != nil && weights > 0 && bagSumOK {
			if g, err := strconv.ParseFloat(strings.TrimSpace(w.Gross), 64); err == nil && g > 0 {
				if !near(g, bagSum, 0.005) {
					push("bags_vs_gross", "Sum of the bag weights against gross weight", CheckRow{Voucher: no, A: fmtAmt(bagSum), B: fmtAmt(g)})
					mark(v)
				}
			}
		}
		// 3. Gross - less aur nett.
		if w := v.Weight; w != nil && w.CheckKnown && !w.Agrees {
			push("gross_less_vs_nett", "Gross weight less the less-weight against nett weight", CheckRow{Voucher: no, A: w.GrossMinusLess, B: w.Nett})
			mark(v)
		}
		// 4. Wajan x rate aur item ki rakam.
		// Har item ka apna wajan usi item ki bori ke wajan se. Voucher ka
		// nett sirf tab use hota hai jab voucher me ek hi item ho - warna
		// ek hi nett har item ke saamne repeat ho kar jhoota finding banta hai.
		nettV := 0.0
		if w := v.Weight; w != nil && strings.TrimSpace(w.Nett) != "" {
			if f, err := strconv.ParseFloat(strings.TrimSpace(w.Nett), 64); err == nil && f > 0 {
				nettV = f
			}
		}
		// Ek se zyada item wale voucher par ye jaanch nahi chalti: us voucher
		// ka ek hi nett hota hai aur har item ke saamne wahi repeat ho kar
		// jhoota finding banta hai.
		multiItem := len(v.Items) > 1
		if multiItem {
			multiNote++
		}
		itemWeight := func(it VItem) (float64, bool) {
			return 0, false
		}
		for _, it := range v.Items {
			if it.Rate <= 0 || it.Amount == 0 {
				continue
			}
			wt, ok := itemWeight(it)
			if !ok {
				if len(v.Items) != 1 || nettV <= 0 {
					continue // kis item ka kitna wajan - pata nahi, isliye chhod diya
				}
				wt = nettV
			}
			got := wt * it.Rate
			if !near(got, math.Abs(it.Amount), 1.0) {
				push("nett_rate_vs_amount", "Item weight times rate against the item amount", CheckRow{Voucher: no, A: fmtAmt(got), B: fmtAmt(math.Abs(it.Amount)), Note: it.Item})
				mark(v)
			}
		}
		// 5. Quantity aur us item ka wajan (KGS wale item).
		for _, it := range v.Items {
			q := parseF(it.Qty)
			if q <= 0 {
				continue
			}
			wt, ok := itemWeight(it)
			if !ok {
				if len(v.Items) != 1 || nettV <= 0 {
					continue
				}
				wt = nettV
			}
			// Wajan se bill hone wala item: unit KG likha ho, ya qty wajan
			// ke aas-paas hi ho.
			if !strings.Contains(strings.ToUpper(it.Qty), "KG") && math.Abs(q-wt) > 5 {
				continue
			}
			if !near(q, wt, 0.01) {
				push("qty_vs_nett", "Quantity against the item's own weight, for items billed by weight", CheckRow{Voucher: no, A: fmt.Sprintf("%.2f", q), B: fmtAmt(wt), Note: it.Item})
				mark(v)
			}
		}
		// 6. GST ka rate slab par baithta hai ya nahi.
		taxSum := 0.0
		hasTax := false
		for _, l := range v.Ledgers {
			if isTaxLedger(l.Name) {
				hasTax = true
				taxSum += math.Abs(l.Amount)
			}
		}
		if hasTax {
			for _, it := range v.Items {
				if strings.TrimSpace(it.GST) != "" {
					continue // rate Tally ne khud bheja hai
				}
				rate, from := gstForVoucher(v, it)
				if rate == "" {
					base, _ := taxableBase(v)
					push("gst_unsettled", "Vouchers where the GST rate does not settle to a slab from the tax lines and the taxable value", CheckRow{Voucher: no, A: fmtAmt(taxSum), B: fmtAmt(base), Note: from})
					mark(v)
					break
				}
			}
		}
		// 7. Paise jo gayab ho gaye.
		party := 0.0
		for _, l := range v.Ledgers {
			if !l.Dr {
				party += math.Abs(l.Amount)
			}
		}
		if party > 0 && v.Amount > 0 {
			if d := party - v.Amount; d > 0.004 && d < 1.0 {
				push("paise_dropped", "Amounts whose paise are dropped or rounded away", CheckRow{Voucher: no, A: fmtAmt(party), B: fmtAmt(v.Amount)})
				mark(v)
			}
		}
		// 8. Ledger lines ka jod aur voucher ka total.
		dr, cr := 0.0, 0.0
		for _, l := range v.Ledgers {
			if l.Dr {
				dr += math.Abs(l.Amount)
			} else {
				cr += math.Abs(l.Amount)
			}
		}
		// Item wale voucher me Tally ki ledger list stock item ki apni ledger
		// line nahi bhejti. Us rakam ko credit side me jod kar dekhte hain -
		// warna har inventory voucher "unbalanced" dikhta hai.
		itemsTotal := 0.0
		for _, it := range v.Items {
			itemsTotal += math.Abs(it.Amount)
		}
		if itemsTotal > 0 && !near(dr, cr, 0.005) && near(dr, cr+itemsTotal, 0.05) {
			cr += itemsTotal
		}
		if len(v.Ledgers) > 0 && !near(dr, cr, 0.005) {
			push("ledger_not_balanced", "Ledger amounts that do not add up on the two sides", CheckRow{Voucher: no, A: fmtAmt(dr), B: fmtAmt(cr)})
			mark(v)
		}
		if len(v.Ledgers) > 0 && v.Amount > 0 && near(dr, cr, 0.005) && !near(dr, v.Amount, 1.0) {
			push("ledger_vs_total", "Ledger amounts against the voucher total", CheckRow{Voucher: no, A: fmtAmt(dr), B: fmtAmt(float64(v.Amount))})
			mark(v)
		}
		// 9. Party, GSTIN, HSN. (Date wale voucher yahan tak aate hi nahi - unhe
		// neeche file ke jod se pakda jaata hai.)
		if strings.TrimSpace(v.Party) == "" {
			push("missing_party", "Vouchers with no party", CheckRow{Voucher: no, A: "party", B: "blank"})
			mark(v)
		}
		if gstinInData && gstinOf(v) == "" {
			// Bina GSTIN wala party aam baat hai - unregistered ya cash party.
			// Isliye ye finding nahi, sirf ginti hai.
			noGstin++
		}
		for _, it := range v.Items {
			if strings.TrimSpace(it.HSN) == "" {
				push("missing_hsn", "Item lines with no HSN", CheckRow{Voucher: no, A: it.Item, B: "no HSN"})
				mark(v)
			}
		}
		// 10. Ek hi voucher number do baar.
		key := dupKey(v)
		if strings.TrimSpace(v.No) != "" && dups[key] > 1 && !seenDup[key] {
			seenDup[key] = true
			push("duplicate_voucher", "The same voucher number appearing more than once", CheckRow{Voucher: no, A: fmt.Sprintf("%d times", dups[key]), B: v.Date})
			mark(v)
		}
		// 11. Lines gayab ya chhoti.
		if len(v.Ledgers) == 0 && !strings.Contains(strings.ToUpper(v.Type), "DELIVERY") && !strings.Contains(strings.ToUpper(v.Type), "CHALLAN") {
			push("no_ledger_lines", "Vouchers whose ledger lines are missing", CheckRow{Voucher: no, A: "0 ledger lines", B: fmt.Sprintf("%d items", len(v.Items))})
			mark(v)
		}
		up := strings.ToUpper(v.Type)
		itemsExpected := strings.Contains(up, "INVOICE") || strings.Contains(up, "DELIVERY") || strings.Contains(up, "SALES") || strings.Contains(up, "PURCHASE") || strings.Contains(up, "RETURN") || strings.Contains(up, "CHALLAN")
		if itemsExpected && len(v.Items) == 0 {
			push("no_item_lines", "Vouchers whose item lines are missing, in a voucher type that carries items", CheckRow{Voucher: no, A: v.Type, B: "0 item lines"})
			mark(v)
		}
	}
	// Jo rows file me hain par kisi date par baith hi nahi rahin.
	if skipped := fileRows - len(vs); skipped > 0 {
		add["missing_date"] = &CheckKind{Key: "missing_date",
			Title: "Vouchers whose date is blank or unreadable", Count: skipped, Rows: []CheckRow{},
			Note: "These rows are in the file but could not be placed on a date, so nothing else about them can be checked."}
		order = append(order, "missing_date")
	}

	if !gstinInData {
		note("missing_gstin", "Vouchers with no party GSTIN", "The last sync did not bring a GSTIN field for any voucher, so this check has nothing to read on this PC yet.")
	} else if noGstin > 0 {
		note("missing_gstin", "Vouchers with no party GSTIN", fmt.Sprintf("%d of %d vouchers carry no party GSTIN. An unregistered or cash party has none, so this is a count, not a fault.", noGstin, len(vs)))
	}

	out.VouchersIn = len(vouchersWithSomething)
	for _, k := range order {
		k := add[k]
		out.Kinds = append(out.Kinds, *k)
		out.Total += k.Count
	}
	sort.SliceStable(out.Kinds, func(i, j int) bool { return out.Kinds[i].Count > out.Kinds[j].Count })
	out.Clean = out.Total == 0

	out.Checklist, out.ChkNumber, out.ChkNote = billChecklist(&vs)
	return out
}

// billChecklist: ek voucher ke wahi field jo bill par chhapte hain, aur jahan
// hamare paas data hai wahan unka apna jod. Bill par kya chhapa tha wo haath se
// likha hua number tha - wo hata diya, kyunki jaanch ke card par haath se likha
// ank bhi naapaa hua lagta hai.
func billChecklist(vs *[]VoucherFull) ([]CheckField, string, string) {
	out := []CheckField{}
	var v *VoucherFull
	// 1.59: koi fixed number nahi. Pehle sabse naya voucher jisme item lines
	// hain, warna sabse naya voucher. Jo books me hai wahi dikhta hai.
	pick := func(needItems bool) *VoucherFull {
		var best *VoucherFull
		for i := range *vs {
			c := &(*vs)[i]
			if needItems && len(c.Items) == 0 {
				continue
			}
			if best == nil {
				best = c
				continue
			}
			if c.DateISO > best.DateISO || (c.DateISO == best.DateISO && c.No > best.No) {
				best = c
			}
		}
		return best
	}
	v = pick(true)
	if v == nil {
		v = pick(false)
	}
	if v == nil {
		return out, "", "No voucher has been saved on this PC yet, so there is nothing to show. It comes in with the next sync."
	}
	add := func(field, app, check string, ok, known bool) {
		out = append(out, CheckField{Field: field, App: app, Check: check, OK: ok, Known: known})
	}
	it := VItem{}
	if len(v.Items) > 0 {
		it = v.Items[0]
	}
	add("HSN", it.HSN, "", false, strings.TrimSpace(it.HSN) != "")
	add("GST %", it.GST, "", false, strings.TrimSpace(it.GST) != "")
	if w := v.Weight; w != nil {
		add("Nett weight (KGS)", w.Nett, "", false, true)
		add("Gross weight", w.Gross, "", false, true)
		add("Less per bag / less total", w.LessTotal, "", false, true)
		// Bori ke wajan ka jod gross ke saamne.
		sum, n := 0.0, 0
		for _, b := range v.Items {
			for _, bg := range b.Bags {
				if f, err := strconv.ParseFloat(strings.TrimSpace(bg.Weight), 64); err == nil {
					sum += f
					n++
				}
			}
		}
		if n > 0 {
			g, err := strconv.ParseFloat(strings.TrimSpace(w.Gross), 64)
			if err == nil && g > 0 {
				d := math.Abs(sum - g)
				if d < 0.005 {
					add("Bags", fmt.Sprintf("%d", n), fmt.Sprintf("weights add up to %.2f, same as gross", sum), true, true)
				} else {
					add("Bags", fmt.Sprintf("%d", n), fmt.Sprintf("weights add up to %.2f, gross is %.2f (off by %.2f)", sum, g, d), false, true)
				}
			} else {
				add("Bags", fmt.Sprintf("%d", n), fmt.Sprintf("weights add up to %.2f", sum), false, true)
			}
		} else {
			add("Bags", "", "no bag weights on this voucher", false, false)
		}
	}
	add("Rate per KGS", fmt.Sprintf("%.2f", it.Rate), "", false, it.Rate > 0)
	add("Gross amount", fmtAmt(math.Abs(it.Amount)), "", false, it.Amount != 0)
	// Nett x rate item ki rakam ke saamne.
	if w := v.Weight; w != nil && len(v.Items) == 1 && it.Rate > 0 && it.Amount != 0 {
		if nett, err := strconv.ParseFloat(strings.TrimSpace(w.Nett), 64); err == nil && nett > 0 {
			got := nett * it.Rate
			if near(got, math.Abs(it.Amount), 0.05) {
				add("Nett weight x rate", fmtAmt(got), "same as the item amount", true, true)
			} else {
				add("Nett weight x rate", fmtAmt(got), "item amount is "+fmtAmt(math.Abs(it.Amount))+" (off by "+fmtAmt(math.Abs(got-math.Abs(it.Amount)))+")", false, true)
			}
		}
	}
	led := func(word string) (float64, bool) {
		for _, l := range v.Ledgers {
			if strings.Contains(strings.ToLower(l.Name), word) {
				return math.Abs(l.Amount), true
			}
		}
		return 0, false
	}
	charges := 0.0
	if f, ok := led("packing"); ok {
		add("Packing charges", fmtAmt(f), "", false, true)
		charges += f
	} else {
		add("Packing charges", "", "Tally sent no packing line", false, false)
	}
	if f, ok := led("labour"); ok {
		add("Labour charges", fmtAmt(f), "", false, true)
		charges += f
	} else {
		add("Labour charges", "", "Tally sent no labour line", false, false)
	}
	if f, ok := led("brokerage"); ok {
		add("Dalali (Brokerage)", fmtAmt(f), "", false, true)
		charges += f
	} else {
		add("Dalali (Brokerage)", "", "Tally sent no brokerage line", false, false)
	}
	tax := 0.0
	if f, ok := led("cgst"); ok {
		add("CGST", fmtAmt(f), "", false, true)
		tax += f
	} else {
		add("CGST", "", "Tally sent no CGST line", false, false)
	}
	if f, ok := led("sgst"); ok {
		add("SGST", fmtAmt(f), "", false, true)
		tax += f
	} else {
		add("SGST", "", "Tally sent no SGST line", false, false)
	}
	round := 0.0
	if f, ok := led("round"); ok {
		add("Round off", fmtAmt(f), "read from Tally's own round off line", true, true)
		round = f
	} else {
		add("Round off", "", "Tally sent no round off line", false, false)
	}
	// Sab jod kar voucher ke total ke saamne.
	items := 0.0
	for _, x := range v.Items {
		items += math.Abs(x.Amount)
	}
	sum := items + charges + tax + round
	if v.Amount > 0 && items > 0 {
		d := math.Abs(sum - v.Amount)
		if d < 0.05 {
			add("Invoice total", fmtAmt(v.Amount), fmt.Sprintf("item, charges, tax and round off add up to %.2f", sum), true, true)
		} else {
			add("Invoice total", fmtAmt(v.Amount), fmt.Sprintf("the same lines add up to %.2f (off by %.2f)", sum, d), false, true)
		}
	} else {
		add("Invoice total", fmtAmt(v.Amount), "", false, v.Amount > 0)
	}
	return out, v.No, ""
}

// isBagNumber: bori ka number - poora ank, dashamlav nahi.
func isBagNumber(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// isBagWeight: bori ka wajan - dashamlav allowed, sirf ank aur ek bindu.
func isBagWeight(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	dots := 0
	for _, r := range s {
		if r == '.' {
			dots++
			if dots > 1 {
				return false
			}
			continue
		}
		if r < '0' || r > '9' {
			return false
		}
	}
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

// dupKey: voucher type + number. Ek hi ank (28) alag series me - jaise SH/28
// aur DN/28 - do alag voucher hote hain, duplicate nahi.
func dupKey(v *VoucherFull) string {
	no := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(v.No), " ", ""))
	return strings.ToUpper(strings.TrimSpace(v.Type)) + "|" + no
}
