package main

import (
	"fmt"
	"math"
	"strings"
)

// BillRow: bill ki ek line. Value khali ho to bill par bhi wahi line khali
// chhapti hai - line gayab nahi hoti, kyunki bill par bhi wahi line chhapti hai.
type BillRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Unit  string `json:"unit,omitempty"`
	Blank bool   `json:"blank,omitempty"`
	// 1.59: jo ledger Tally me hai, uska poora naam. Label hamara category
	// naam hai; Source Tally ka apna. Dono dikhte hain - hamara label Tally
	// ke naam ki jagah nahi leta.
	Source string `json:"source,omitempty"`
}

// billNum: 293259.5 -> 2,93,259.50. Bill par jaisa chhapta hai, bina rupaye
// ke nishan ke.
func billNum(f float64) string {
	neg := f < 0
	a := math.Abs(f)
	whole := int64(math.Floor(a + 1e-9))
	paise := int64(math.Round((a - float64(whole)) * 100))
	if paise == 100 {
		whole++
		paise = 0
	}
	s := fmt.Sprintf("%d", whole)
	if len(s) > 3 {
		head, tail := s[:len(s)-3], s[len(s)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		s = strings.Join(parts, ",") + "," + tail
	}
	out := fmt.Sprintf("%s.%02d", s, paise)
	if neg {
		out = "-" + out
	}
	return out
}

// ledgerAmount: jis ledger ke naam me ye shabd aaye, uski rakam. Ek se zyada
// mile to jod - bill par bhi wahi ek line chhapti hai.
func ledgerAmount(v *VoucherFull, words ...string) (float64, bool) {
	tot := 0.0
	found := false
	for _, l := range v.Ledgers {
		n := strings.ToLower(strings.TrimSpace(l.Name))
		for _, w := range words {
			if strings.Contains(n, w) {
				tot += math.Abs(l.Amount)
				found = true
				break
			}
		}
	}
	return tot, found
}

// billOf: voucher panel bill ke kram me - jo bill par pehle, wahi screen par
// pehle. Har line Tally ke data se padhi jaati hai; kuch bhi andaaza nahi.
// ledgerNameFor: is category ka ledger Tally me kis naam se hai.
func ledgerNameFor(v *VoucherFull, words ...string) (string, bool) {
	for _, l := range v.Ledgers {
		nm := strings.ToLower(strings.TrimSpace(l.Name))
		if nm == "" {
			continue
		}
		for _, w := range words {
			if strings.Contains(nm, w) {
				return strings.TrimSpace(l.Name), true
			}
		}
	}
	return "", false
}

func billOf(v *VoucherFull) []BillRow {
	rows := []BillRow{}
	add := func(label, value, unit string) {
		rows = append(rows, BillRow{Label: label, Value: value, Unit: unit, Blank: value == ""})
	}

	// HSN aur GST%: item lines se, jo Tally ne bheja wahi.
	var hsn, gst []string
	seenH, seenG := map[string]bool{}, map[string]bool{}
	for _, it := range v.Items {
		if h := strings.TrimSpace(it.HSN); h != "" && !seenH[h] {
			seenH[h] = true
			hsn = append(hsn, h)
		}
		if g := strings.TrimSpace(it.GST); g != "" {
			if !strings.HasSuffix(g, "%") {
				g += "%"
			}
			if !seenG[g] {
				seenG[g] = true
				gst = append(gst, g)
			}
		}
	}
	add("HSN", strings.Join(hsn, ", "), "")
	add("GST %", strings.Join(gst, ", "), "")

	// Wazan: wahi jo Tally ne bheja (SHGRANDTOTAL, SHWEIGHTLESST, VMETERTOTAL).
	w := v.Weight
	gross, less, nett := "", "", ""
	bags := ""
	if w != nil {
		gross, less, nett = w.Gross, w.LessTotal, w.Nett
		if w.BagCount > 0 {
			bags = fmt.Sprintf("%d", w.BagCount)
		}
	}
	add("Nett weight", nett, "KGS")
	add("Gross weight", gross, "KGS")
	add("Less", less, "KGS")
	add("Bags", bags, "BAGS")

	// Rate aur Gross Amount: item line se. Ek hi item ho to uska rate; kai ho
	// to rate ek line par nahi chhapta, isliye khali.
	rate, grossAmt := "", ""
	if len(v.Items) == 1 {
		rate = billNum(v.Items[0].Rate)
	}
	if len(v.Items) > 0 {
		sum := 0.0
		for _, it := range v.Items {
			sum += math.Abs(it.Amount)
		}
		grossAmt = billNum(sum)
	}
	add("Rate per KGS", rate, "")
	add("Gross Amount", grossAmt, "")

	// Charges aur tax: ledger lines se, naam se pehchaan kar.
	ledgerRow := func(label string, words ...string) {
		if f, ok := ledgerAmount(v, words...); ok {
			add(label, billNum(f), "")
			// jis ledger se ye figure aaya, uska naam saath rakho
			if name, ok2 := ledgerNameFor(v, words...); ok2 {
				rows[len(rows)-1].Source = name
			}
		} else {
			add(label, "", "")
			// figure nahi mila, par is category ka ledger hai to naam phir bhi
			if name, ok2 := ledgerNameFor(v, words...); ok2 {
				rows[len(rows)-1].Source = name
			}
		}
	}
	// ledgerRowIf: row sirf tab jab voucher par wo ledger ho.
	ledgerRowIf := func(label string, words ...string) {
		if f, ok := ledgerAmount(v, words...); ok && f != 0 {
			add(label, billNum(f), "")
			if name, ok2 := ledgerNameFor(v, words...); ok2 {
				rows[len(rows)-1].Source = name
			}
		}
	}
	// 1.61: charge ki row sirf tab jab wo ledger voucher par hai. Khaali row
	// "bill nahi jodta" jaisa dikhta hai, aur wo galti hamari thi.
	ledgerRowIf("Packing Charges", "packing")
	ledgerRowIf("Labour Charges", "labour", "labor", "majdoori", "mazdoori")
	ledgerRowIf("Dalali (Brokerage)", "dalali", "dallali", "brokerage")
	// 1.59/1.61: tax ki row sirf tab jab wo tax voucher par hai. Interstate
	// purchase me IGST hota hai, CGST/SGST nahi - pehle dono khaali row banti
	// thin aur bill "nahi jodta" dikhta tha.
	taxRow := func(label string, words ...string) {
		if f, ok := ledgerAmount(v, words...); ok && f != 0 {
			add(label, billNum(f), "")
			if name, ok2 := ledgerNameFor(v, words...); ok2 {
				rows[len(rows)-1].Source = name
			}
		}
	}
	taxRow("IGST", "igst")
	taxRow("CGST", "cgst")
	taxRow("SGST", "sgst")
	ledgerRow("Round Off", "round")
	add("Invoice Total", billNum(v.Amount), "")
	return rows
}
