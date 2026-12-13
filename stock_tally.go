package main

// 1.57: stock ka opening aur closing Tally se, apne hisaab se nahi.
//
// Vouchers se sirf "kitna aaya, kitna gaya" nikalta hai. Opening stock us
// pehle ka hai jo humne kabhi padha hi nahi, isliye vouchers se closing
// nikaalna galat number deta hai (aur negative dikhata hai). Tally hi apna
// Stock Summary jaanta hai - wahi poochte hain.
//
// Sirf wahi collection jo pehle se proven hai ("List of Stock Items"). Koi
// naya collection naam nahi, koi TDL nahi - warna Tally me popup khulta hai.

import (
	"strings"
)

type stockTallyItem struct {
	OpenQty  string `json:"open_qty,omitempty"`
	OpenVal  string `json:"open_val,omitempty"`
	CloseQty string `json:"close_qty,omitempty"`
	CloseVal string `json:"close_val,omitempty"`
}

type stockTally struct {
	OK    bool                      `json:"ok"`
	Note  string                    `json:"note,omitempty"`
	Items map[string]stockTallyItem `json:"items,omitempty"`
}

// stockField: Tally ke jawab me field ka naam kai tarah se aa sakta hai.
func stockField(r map[string]string, names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(r[n]); v != "" {
			return v
		}
	}
	return ""
}

// stockBalancesFromRows: Tally ke rows se opening/closing, naam ke hisaab se.
func stockBalancesFromRows(rows []map[string]string) stockTally {
	out := stockTally{Items: map[string]stockTallyItem{}}
	for _, r := range rows {
		name := strings.TrimSpace(r["name"])
		if name == "" {
			name = strings.TrimSpace(r["stockitemname"])
		}
		if name == "" {
			continue
		}
		it := stockTallyItem{
			OpenQty:  stockField(r, "openingbalance", "openingqty", "openingquantity", "opbal"),
			OpenVal:  stockField(r, "openingvalue", "openingamount", "opval"),
			CloseQty: stockField(r, "closingbalance", "closingqty", "closingquantity", "clbal"),
			CloseVal: stockField(r, "closingvalue", "closingamount", "clval"),
		}
		if it.OpenQty == "" && it.OpenVal == "" && it.CloseQty == "" && it.CloseVal == "" {
			continue
		}
		out.Items[name] = it
	}
	out.OK = len(out.Items) > 0
	if !out.OK {
		out.Note = "Tally sent the stock list but no opening or closing figures in it."
	}
	return out
}

// readStockBalances: Tally se stock ka opening/closing padho. Jo aaya wahi
// lautata hai; jo nahi aaya uske liye saaf note.
// stockFromSummary: Stock Summary report ke rows se opening/closing.
//
// Sakht niyam - kuch bhi andaza nahi:
//   - naam bilkul wahi hona chahiye, aur wahi naam ek hi row me aaya ho
//     (do row ek naam par = ambiguous, chhod do)
//   - sirf tab lo jab row me quantity saaf likhi ho
//   - "0" ko figure nahi maana jaata (jahan 0 ka matlab hi nahi banta)
//   - jo nahi mila, uske liye screen par "Tally ne nahi diya" hi rehta hai
func stockFromSummary(rows []map[string]string) stockTally {
	count := map[string]int{}
	for _, r := range rows {
		n := strings.ToLower(strings.TrimSpace(r["name"]))
		if n != "" {
			count[n]++
		}
	}
	out := stockTally{Items: map[string]stockTallyItem{}}
	for _, r := range rows {
		name := strings.TrimSpace(r["name"])
		if name == "" || count[strings.ToLower(name)] > 1 {
			continue
		}
		it := stockTallyItem{
			OpenQty:  usableQty(r["openingqty"]),
			CloseQty: usableQty(r["closingqty"]),
		}
		if it.CloseQty != "" {
			it.CloseVal = strings.TrimSpace(r["closingbalance"])
		}
		if it.OpenQty == "" && it.CloseQty == "" {
			continue
		}
		out.Items[name] = it
	}
	out.OK = len(out.Items) > 0
	if !out.OK {
		out.Note = "Tally sent its Stock Summary but no clear opening or closing quantity for any item in it."
	}
	return out
}

// usableQty: sirf saaf quantity. Khaali, zero, ya sirf bina matlab ka dash
// nahi chalta - aise case me figure "nahi aaya" hi hai.
func usableQty(v string) string {
	t := strings.TrimSpace(v)
	if t == "" || t == "-" || t == "\u2014" {
		return ""
	}
	num := amtOf(t)
	letters := strings.IndexFunc(t, func(r rune) bool {
		return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
	}) >= 0
	if !letters && num == 0 {
		return ""
	}
	if letters && num == 0 {
		return "" // "0 KGS" bhi koi figure nahi
	}
	return t
}

// stockBalancesFromSync: pehle Stock Summary report se (wo hamesha jawab
// deti hai), warna item collection se. Hisaab kabhi nahi.
func stockBalancesFromSync(summary []map[string]string) stockTally {
	if st := stockFromSummary(summary); st.OK {
		return st
	}
	return readStockBalances()
}

func readStockBalances() stockTally {
	rows, si, raw, err := requestRows("stock-balances", builtinColl("List of Stock Items"), []string{"name", "closingbalance", "openingbalance"}, false)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "9000") || isRefused(err) {
			msg = "Tally is not answering on port 9000"
		}
		return stockTally{Note: "Tally se stock balances nahi aaye: " + msg}
	}
	_ = raw
	st := stockBalancesFromRows(rows)
	if !st.OK && si.Message != "" {
		st.Note = "Tally ne stock list di par figure nahi: " + si.Message
	}
	return st
}
