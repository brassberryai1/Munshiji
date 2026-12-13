// bags.go - bori ki list aur wajan ka block, uske Tally ke apne field se.
//
// Uske bill par: har bori ka vajan alag type hota hai, aur uske Tally me do
// field saath chalti hain - VAIBHTOTALTHAN (bori ka number) aur VMETER (us
// bori ka vajan). Dono ek hi kram me aati hain, isliye jodi wahin banti hai
// jahan Tally ne likhi thi: number ke baad uski vajan.
//
// Yahan kuch bhi joda nahi jaata. Sirf gross - less total ka cross-check hota
// hai, aur wo bhi screen par "worked out here" likh kar.

package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// udfPairs: "NAME=value;NAME=value" ko kram se todo. Naam normalize hote hain
// taaki VAIBHTOTALTHAN, udf:VAIBHTOTALTHAN, VAIBHTOTALTHAN.LIST sab ek mane.
func udfPairs(udf string) [][2]string {
	var out [][2]string
	for _, kv := range strings.Split(udf, ";") {
		kv = strings.TrimSpace(kv)
		if kv == "" {
			continue
		}
		p := strings.SplitN(kv, "=", 2)
		if len(p) != 2 {
			continue
		}
		out = append(out, [2]string{fieldNorm(p[0]), strings.TrimSpace(p[1])})
	}
	return out
}

// bagsOf: ek item line ki bori list. Har bori apne number ke saath, agar
// number Tally ne bheja hai. Number na ho to bori phir bhi dikhti hai, bina
// banaye number ke.
func bagsOf(udf string) []Bag {
	return bagsFromPairs(udfPairs(udf))
}

// bagsFromPairs: bori ke number aur wajan alag-alag runs me aate hain - pehle
// 25 number, phir 25 wajan. Isliye kram se jodi banti hai: pehla number pehle
// wajan ke saath, doosra doosre ke saath. Bagal-bagal wali jodi galat hoti.
func bagsFromPairs(pairs [][2]string) []Bag {
	var nums, weights []string
	for _, p := range pairs {
		switch p[0] {
		case "vaibhtotalthan", "vaibhtotal", "bag", "bagno", "bagnumber":
			if p[1] != "" {
				nums = append(nums, p[1])
			}
		case "vmeter", "vmeterweight":
			if p[1] != "" {
				weights = append(weights, p[1])
			}
		}
	}
	out := make([]Bag, 0, len(weights))
	for i, w := range weights {
		no := ""
		if i < len(nums) {
			no = nums[i]
		}
		out = append(out, Bag{No: no, Weight: w})
	}
	return out
}

// bagsFromRaw: voucher ke apne field block se bori ki list, kram me.
// Ek hi naam (VMETER) 25 baar aata hai - map me wo 24 kho jaate hain, isliye
// yahan lines ko kram se padha jaata hai.
func bagsFromRaw(raw string) []Bag {
	pairs := [][2]string{}
	for _, ln := range splitLines(raw) {
		f := strings.SplitN(ln, "\t", 2)
		if len(f) != 2 {
			continue
		}
		pairs = append(pairs, [2]string{fieldNorm(f[0]), strings.TrimSpace(f[1])})
	}
	return bagsFromPairs(pairs)
}

// BAGS_FROM_VOUCHER_BLOCK: voucher ke apne field block se bori ki values lena.
// Is build me band hai: pehle ye dekhna hai ki Tally ne bheja kya tha.
const BAGS_FROM_VOUCHER_BLOCK = true

// voucherBags: bori ki values. Pehle item line par, na mile to voucher ke
// apne field block se - jo bhi Tally ne bheja ho.
func voucherBags(v *VoucherFull) []Bag {
	out := []Bag{}
	for _, it := range v.Items {
		out = append(out, it.Bags...)
	}
	if len(out) > 0 || !BAGS_FROM_VOUCHER_BLOCK {
		return out
	}
	return bagsFromRaw(v.UdfRaw)
}

// weightOf: chaar field + do cross-check. Values Tally ki, shabd-ba-shabd.
func weightOf(v *VoucherFull) *WeightBlock {
	w := &WeightBlock{Sources: map[string]string{}}
	// Voucher ke apne field pehle, phir item lines ke.
	look := func(names ...string) (val, src string) {
		for _, n := range names {
			for _, u := range v.udfSources() {
				for _, p := range udfPairs(u.text) {
					if p[0] == fieldNorm(n) && p[1] != "" {
						return p[1], u.where
					}
				}
			}
		}
		return "", ""
	}
	w.Gross, w.Sources["gross"] = look("SHGRANDTOTAL")
	w.LessPerBag, w.Sources["less_per_bag"] = look("SHWEIGHTLESS")
	w.LessTotal, w.Sources["less_total"] = look("SHWEIGHTLESST")
	w.Nett, w.Sources["nett"] = look("VMETERTOTAL")

	allBags := voucherBags(v)
	bags := 0
	sum := 0.0
	all := true
	for _, b := range allBags {
		bags++
		f, err := strconv.ParseFloat(strings.TrimSpace(b.Weight), 64)
		if err != nil {
			all = false
			continue
		}
		sum += f
	}
	w.BagCount = bags
	if bags > 0 && all {
		w.BagsSum = fmt.Sprintf("%.2f", sum)
		if g, err := strconv.ParseFloat(w.Gross, 64); err == nil {
			w.BagsSumChecked = true
			w.BagsSumAgrees = math.Abs(g-sum) < 0.005
		}
	}
	// Ek line, bill ke kram me: "40.20, 40.30, ..." - bori number nahi, KGS
	// har value par nahi, koi jod nahi. Number aur value me farak ho to line
	// ki jagah ek chhota vaakya.
	nums := []string{}
	badValue := false
	numsSent, weightsSent := 0, 0
	for _, b := range allBags {
		weightsSent++
		if b.No != "" {
			numsSent++
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(b.Weight), 64)
		if err != nil {
			badValue = true
			continue
		}
		nums = append(nums, fmt.Sprintf("%.2f", f))
	}
	switch {
	case weightsSent == 0:
		// kuch nahi
	case badValue:
		w.BagsNote = "Some bag weights on this voucher do not read as numbers, so the list is not shown here."
	case numsSent > 0 && numsSent != weightsSent:
		w.BagsNote = fmt.Sprintf("Tally sent %d bag numbers and %d bag weights on this voucher, so the list is not shown here.", numsSent, weightsSent)
	default:
		w.BagsLine = strings.Join(nums, ", ")
	}
	// Cross-check: gross - less total, khud ka hisaab, sirf dikhane ke liye.
	if g, e1 := strconv.ParseFloat(w.Gross, 64); e1 == nil {
		if l, e2 := strconv.ParseFloat(w.LessTotal, 64); e2 == nil {
			diff := g - l
			w.GrossMinusLess = fmt.Sprintf("%.2f", diff)
			if n, e3 := strconv.ParseFloat(w.Nett, 64); e3 == nil {
				w.CheckKnown = true
				w.Agrees = math.Abs(n-diff) < 0.005
			}
		}
	}
	if w.Gross == "" && w.Nett == "" && w.LessTotal == "" && bags == 0 {
		return nil
	}
	return w
}

// udfSource: ek jagah se mila udf block, aur woh jagah (screen par batane ke liye).
type udfSource struct {
	text  string
	where string
}

// udfSources: voucher ke field pehle, phir har item line ke.
func (v *VoucherFull) udfSources() []udfSource {
	out := []udfSource{}
	if len(v.Udf) > 0 {
		var b strings.Builder
		for k, val := range v.Udf {
			b.WriteString(k)
			b.WriteString("=")
			b.WriteString(val)
			b.WriteString(";")
		}
		out = append(out, udfSource{text: b.String(), where: "this voucher"})
	}
	for _, it := range v.Items {
		if strings.TrimSpace(it.Udf) != "" {
			out = append(out, udfSource{text: it.Udf, where: "item line " + it.Item})
		}
	}
	return out
}

// standardGSTRates: India ke GST slab. Jab Tally rate na bheje aur CGST/SGST
// ki rakam se rate nikalna pade, to jawab inhi me se ek hota hai - beech ka
// koi anokha number nahi.
var standardGSTRates = []float64{0.25, 3, 5, 12, 18, 28}

// gstForVoucher: item line ka GST%. Pehle Tally ka bheja hua rate. Na ho to
// CGST/SGST ledger lines se - pehle unke naam me likha %, warna unki rakam se.
//
// Rakam se nikalte waqt base wahi hota hai jo Tally khud tax par lagata hai:
// item ki rakam + packing/freight jaise charge, yaani taxable value. Sirf item
// ki rakam par hisaab karne se charge wale voucher par rate slab se phisal
// jaata hai (uske bill par 14,700.48 / 2,93,259.50 = 5.0127%, jo galat base hai).
func gstForVoucher(v *VoucherFull, it VItem) (rate, from string) {
	if f, err := strconv.ParseFloat(strings.TrimSpace(it.GST), 64); err == nil && f > 0 {
		return strings.TrimSpace(it.GST), ""
	}
	return gstDerived(v, it)
}

// gstDerived: CGST/SGST lines se rate, item ke apne rate ko chhod kar.
func gstDerived(v *VoucherFull, it VItem) (rate, from string) {
	hasTax := false
	namesRate := 0.0
	namesFound := 0
	taxAmt := 0.0
	for _, l := range v.Ledgers {
		if !isTaxLedger(l.Name) {
			continue
		}
		hasTax = true
		taxAmt += math.Abs(l.Amount)
		if p := percentInName(l.Name); p > 0 {
			namesRate += p
			namesFound++
		}
	}
	if !hasTax {
		return "", ""
	}
	if namesFound > 0 {
		return rateText(namesRate), "from the CGST and SGST ledger names"
	}
	base, baseOK := taxableBase(v)
	if !baseOK || base <= 0 {
		// Base pehchan me na aaye to item ki rakam par hisaab, par jawab phir
		// bhi slab hi hoga - koi beech ka number nahi.
		base = it.Amount
		baseOK = false
	}
	if base <= 0 || taxAmt <= 0 {
		return "", ""
	}
	ratio := taxAmt / base * 100
	slab, diff, tie := nearestSlab(ratio)
	if tie || diff > 0.5 {
		return "", "The GST rate could not be settled from this voucher's tax lines, so no rate is shown."
	}
	// 1.63: base ka number tabhi likho jab wo unhi tax lines se nikle jo
	// screen par hain. Agar hamara base Tally ke tax se mel nahi khaata, to
	// number chhapta hi nahi - warna bill par ek aisa ank aata hai jo uske
	// apne tax se ulta padta hai (SH/086 par 55,010 aisa hi tha).
	note := "worked out here from the CGST and SGST amounts"
	if baseOK {
		implied := taxAmt / (slab / 100)
		if math.Abs(implied-base) <= 1 {
			note = "worked out here from the CGST and SGST amounts on the taxable value " + fmt.Sprintf("%.2f", base)
		} else {
			note = "worked out here from the CGST and SGST amounts; the taxable value on this voucher does not tie to those amounts, so no base is named"
		}
	}
	return rateText(slab), note
}

// isTaxLedger: CGST/SGST/IGST/GST wali ledger line.
func isTaxLedger(name string) bool {
	up := strings.ToUpper(name)
	return strings.Contains(up, "CGST") || strings.Contains(up, "SGST") || strings.Contains(up, "IGST")
}

// isRoundOff: Round Off / rounding wali line - ye tax ka hissa nahi hoti.
func isRoundOff(name string) bool {
	up := strings.ToUpper(name)
	return strings.Contains(up, "ROUND OFF") || strings.Contains(up, "ROUNDOFF") || strings.Contains(up, "ROUNDING")
}

// taxableBase: jis rakam par Tally tax lagata hai.
//
// Uske GST invoice par item ki rakam kisi ledger line me nahi hoti - wo items
// table se aati hai (Black Pepper 2,93,259.50), aur ledger me sirf charges
// (Packing 750) dikhte hain. Isliye base = item lines ki rakam + charge lines,
// tax lines / Round Off / party line chhod kar. Agar item ki rakam pehle se hi
// kisi ledger line me hai (kuch voucher aise bhi hote hain), to use do baar
// nahi jodte.
func taxableBase(v *VoucherFull) (float64, bool) {
	total := math.Abs(float64(v.Amount))
	base := 0.0
	seen := false
	ledgerHasItem := false
	itemSum := 0.0
	for _, it := range v.Items {
		itemSum += math.Abs(it.Amount)
	}
	for _, l := range v.Ledgers {
		amt := math.Abs(l.Amount)
		if amt == 0 || isTaxLedger(l.Name) || isRoundOff(l.Name) {
			continue
		}
		// Party line: jitna poore voucher ka total hai, wahi rakam.
		if total > 0 && math.Abs(amt-total) < 0.005 {
			continue
		}
		if itemSum > 0 && math.Abs(amt-itemSum) < 0.005 {
			ledgerHasItem = true // item ki rakam ledger me hi hai
		}
		if l.Dr {
			base -= amt // discount jaisi line base ghatati hai
		} else {
			base += amt
		}
		seen = true
	}
	if itemSum > 0 && !ledgerHasItem {
		base += itemSum
		seen = true
	}
	if !seen {
		return 0, false
	}
	return base, true
}

// nearestSlab: ratio ke sabse kareeb ka GST slab, uska faasla, aur barabari.
func nearestSlab(ratio float64) (slab, diff float64, tie bool) {
	bestDiff := math.MaxFloat64
	secondDiff := math.MaxFloat64
	for _, std := range standardGSTRates {
		d := math.Abs(ratio - std)
		if d < bestDiff {
			secondDiff = bestDiff
			bestDiff, slab = d, std
		} else if d < secondDiff {
			secondDiff = d
		}
	}
	return slab, bestDiff, math.Abs(bestDiff-secondDiff) < 0.005
}

// percentInName: "CGST @ 2.5%" ya "SGST 2.5%" jaisa naam -> 2.5.
func percentInName(s string) float64 {
	i := strings.Index(s, "%")
	if i < 0 {
		return 0
	}
	j := i
	for j > 0 {
		c := s[j-1]
		if (c >= '0' && c <= '9') || c == '.' {
			j--
			continue
		}
		break
	}
	if j == i {
		return 0
	}
	f, err := strconv.ParseFloat(s[j:i], 64)
	if err != nil {
		return 0
	}
	return f
}

// rateText: 5 -> "5", 2.5 -> "2.5", 12.25 -> "12.25". Rate par fizool zero nahi.
func rateText(f float64) string {
	s := strconv.FormatFloat(f, 'f', 2, 64)
	s = strings.TrimSuffix(s, ".00")
	if strings.HasSuffix(s, "0") && strings.Contains(s, ".") {
		s = strings.TrimSuffix(s, "0")
	}
	return s
}

// hydrateVoucher: jo record pehle ke kisi build ne data file me likha tha, usme
// bori ki list, GST ka source aur wajan ka block nahi hote. Unhe padhte waqt
// hi bana lo - isliye naya build purane data par bhi poora dikhta hai, aur
// dobara sync ki zaroorat nahi padti.
//
// Jo pehle se hai use chheda nahi jaata: sirf khaali jagah bhar ti hai.
func hydrateVoucher(v *VoucherFull) {
	// Data file me field strings na hon (purane build ne likha ho) to wahi
	// cache row dekho jise Settings card padhta hai.
	if len(v.Udf) == 0 || len(v.Items) > 0 {
		if row, ok := cacheRowFor(v); ok {
			fillFromCacheRow(v, row)
		}
	}
	anyBags := false
	for i := range v.Items {
		if len(v.Items[i].Bags) == 0 {
			v.Items[i].Bags = bagsOf(v.Items[i].Udf)
		}
		if len(v.Items[i].Bags) > 0 {
			anyBags = true
		}
		// GST % aur uski wajah har baar ek hi jagah se - purani file me bhi,
		// taaki rate aur neeche wali line kabhi alag na hon.
		rate, from := gstForVoucher(v, v.Items[i])
		if from == "" && strings.TrimSpace(v.Items[i].GSTFrom) == "" && strings.TrimSpace(v.Items[i].GST) != "" {
			// Rate file me hai par uska source nahi likha: hisaab se dekho ki
			// wahi rate nikalta hai, to wajah wapas likh do.
			if r2, f2 := gstDerived(v, v.Items[i]); f2 != "" && r2 == v.Items[i].GST {
				from = f2
			}
		}
		if rate != "" {
			v.Items[i].GST, v.Items[i].GSTFrom = rate, from
		}
	}
	// Bori ki values voucher ke apne block me hon (item line par nahi), to
	// wahi pehli item line par lagti hain - BAGS column aur wajan ka block
	// dono wahin se bante hain.
	if !anyBags && BAGS_FROM_VOUCHER_BLOCK {
		if rb := bagsFromRaw(v.UdfRaw); len(rb) > 0 && len(v.Items) > 0 {
			v.Items[0].Bags = rb
		}
	}
	v.Weight = weightOf(v)
}

// cacheRowFor: voucher-cache.json me wahi voucher. Yahi file hai jise 1.39 ka
// Settings card padh raha tha - isliye screen bhi yahi jagah dekhti hai.
func cacheRowFor(v *VoucherFull) (map[string]string, bool) {
	c, ok := loadVCache()
	if !ok {
		return nil, false
	}
	want := strings.ReplaceAll(v.DateISO, "-", "")
	for _, row := range c.Vouchers {
		if !sameVoucherNo(pick(row, "vouchernumber", "voucher_number", "vno"), v.No) {
			continue
		}
		if want != "" {
			if d := strings.TrimSpace(pick(row, "date", "voucherdate")); d != "" && ymdOf(d) != want {
				continue
			}
		}
		return row, true
	}
	return nil, false
}

// fillFromCacheRow: jo cheez data file me nahi hai, cache row se bhar do.
// Kuch bhi overwrite nahi hota - sirf khaali jagah bharti hai.
func fillFromCacheRow(v *VoucherFull, row map[string]string) {
	if strings.TrimSpace(v.UdfRaw) == "" {
		v.UdfRaw = row["_udf"]
	}
	if len(v.Udf) == 0 {
		m := map[string]string{}
		for _, ln := range splitLines(row["_udf"]) {
			f := strings.SplitN(ln, "\t", 2)
			if len(f) == 2 && strings.TrimSpace(f[0]) != "" {
				m[strings.TrimSpace(f[0])] = strings.TrimSpace(f[1])
			}
		}
		if len(m) > 0 {
			v.Udf = m
		}
	}
	// Item line ki udf (VMETER wagairah) cache row ke _items me hoti hai.
	byItem := map[string]string{}
	for _, ln := range splitLines(row["_items"]) {
		f := strings.Split(ln, "\t")
		if len(f) > 5 {
			byItem[strings.TrimSpace(f[0])] = f[5]
		}
	}
	for i := range v.Items {
		if strings.TrimSpace(v.Items[i].Udf) == "" {
			if u, ok := byItem[strings.TrimSpace(v.Items[i].Item)]; ok {
				v.Items[i].Udf = u
			}
		}
	}
}
