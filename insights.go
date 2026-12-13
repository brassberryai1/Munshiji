package main

// 1.72: jo report lines sirf PC par pade vouchers se ban sakti hain - koi
// naya Tally read nahi. Har figure inhi vouchers se joda gaya hai, aur screen
// par likha rehta hai ki kis din tak ka data hai.

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type insItem struct {
	Item     string  `json:"item"`
	Last     string  `json:"last"`
	Days     int     `json:"days"`
	Bucket   string  `json:"bucket"`
	Sale     float64 `json:"sale"`
	Purch    float64 `json:"purch"`
	Diff     float64 `json:"diff"`
	SaleQty  float64 `json:"sale_qty"`
	PurchQty float64 `json:"purch_qty"`
}
type insParty struct {
	Party string  `json:"party"`
	Last  string  `json:"last"`
	Days  int     `json:"days"`
	Sale  float64 `json:"sale"`
	Bills int     `json:"bills"`
}

type insOut struct {
	Anchor  string     `json:"anchor"`
	Items   []insItem  `json:"items"`
	Parties []insParty `json:"parties"`
	Note    string     `json:"note,omitempty"`
}

func insDays(a, b string) int {
	da, e1 := time.Parse("2006-01-02", a)
	db, e2 := time.Parse("2006-01-02", b)
	if e1 != nil || e2 != nil {
		return 0
	}
	d := int(db.Sub(da).Hours() / 24)
	if d < 0 {
		return 0
	}
	return d
}

func bucketOf(d int) string {
	switch {
	case d >= 90:
		return "90+"
	case d >= 60:
		return "60-90"
	case d >= 30:
		return "30-60"
	}
	return "under 30"
}

func buildInsights(payload map[string]interface{}) insOut {
	out := insOut{}
	vs := spiceVoucherMaps(payload)
	anchor := ""
	for _, v := range vs {
		if d := asStr(v["date_iso"]); d > anchor {
			anchor = d
		}
	}
	out.Anchor = anchor
	if anchor == "" {
		out.Note = "No voucher in this sync carries a date, so nothing can be aged."
		return out
	}
	items := map[string]*insItem{}
	parties := map[string]*insParty{}
	qty := func(s string) float64 {
		f, _ := strconv.ParseFloat(strings.TrimSpace(strings.Fields(s + " ")[0]), 64)
		return f
	}
	for _, v := range vs {
		d := asStr(v["date_iso"])
		typ := strings.ToLower(asStr(v["type"]))
		isSale := strings.Contains(typ, "sale") || strings.Contains(typ, "invoice")
		isPurch := strings.Contains(typ, "purchase")
		if p := strings.TrimSpace(asStr(v["party"])); p != "" {
			pp := parties[p]
			if pp == nil {
				pp = &insParty{Party: p}
				parties[p] = pp
			}
			pp.Bills++
			if d > pp.Last {
				pp.Last = d
			}
			if isSale {
				pp.Sale += numAny(v["amount"])
			}
		}
		if !isSale && !isPurch {
			continue
		}
		its, _ := v["items"].([]interface{})
		for _, x := range its {
			m, ok := x.(map[string]interface{})
			if !ok {
				continue
			}
			name := strings.TrimSpace(asStr(m["item"]))
			if name == "" {
				continue
			}
			it := items[name]
			if it == nil {
				it = &insItem{Item: name}
				items[name] = it
			}
			amt := numAny(m["amount"])
			if isSale {
				it.Sale += amt
				it.SaleQty += qty(asStr(m["qty"]))
				if d > it.Last {
					it.Last = d
				}
			} else {
				it.Purch += amt
				it.PurchQty += qty(asStr(m["qty"]))
			}
		}
	}
	for _, it := range items {
		if it.Last == "" {
			it.Bucket = "never sold"
			it.Days = -1
		} else {
			it.Days = insDays(it.Last, anchor)
			it.Bucket = bucketOf(it.Days)
		}
		it.Diff = round2(it.Sale - it.Purch)
		out.Items = append(out.Items, *it)
	}
	sort.Slice(out.Items, func(i, j int) bool { return out.Items[i].Days > out.Items[j].Days })
	for _, p := range parties {
		p.Days = insDays(p.Last, anchor)
		out.Parties = append(out.Parties, *p)
	}
	sort.Slice(out.Parties, func(i, j int) bool { return out.Parties[i].Days > out.Parties[j].Days })
	out.Note = "Aged from " + anchor + ", the last voucher date in this sync, not from today. Every figure is added up from the vouchers saved on this PC."
	return out
}

func insightsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	payload, _ := currentPayload()
	if payload == nil {
		json.NewEncoder(w).Encode(insOut{Note: "No saved data yet. Run a sync first."})
		return
	}
	json.NewEncoder(w).Encode(buildInsights(payload))
}
