package main

import (
	"strings"
	"testing"
)

// 1.69: bill ke charges aur HSN table ek hi figure se aane chahiye. Ye test
// wahi pakadta hai jo Rajiv ne pakda: block me tax khaali aur table me tax
// bana hua.

func spTestVoucher(bill []map[string]interface{}, items []map[string]interface{}) spVoucher {
	m := map[string]interface{}{
		"no": "SH/097/26-27", "date": "10-Dec-2026", "date_iso": "2026-12-10",
		"type": "GST INVOICE", "party": "Sheela Lamin Carton Co", "amount": 16500.0,
	}
	bi := make([]interface{}, 0, len(bill))
	for _, b := range bill {
		bi = append(bi, b)
	}
	m["bill"] = bi
	ii := make([]interface{}, 0, len(items))
	for _, it := range items {
		ii = append(ii, it)
	}
	m["items"] = ii
	return spiceVoucherFrom(m)
}

func spTestItem(hsn, gst string, amount float64) map[string]interface{} {
	return map[string]interface{}{"item": "Basmati Rice", "hsn": hsn, "gst": gst, "qty": "300.00 KGS", "rate": "55.00", "amount": amount}
}

func TestSpiceNoTaxLineMeansNoTaxShown(t *testing.T) {
	v := spTestVoucher(nil, []map[string]interface{}{spTestItem("09041130", "5", 16500)})
	if v.Tax != 0 {
		t.Fatalf("tax %v, want 0", v.Tax)
	}
	if len(v.HSNRows) != 1 {
		t.Fatalf("hsn rows %d", len(v.HSNRows))
	}
	r := v.HSNRows[0]
	if r.CGAmt != "" || r.SGAmt != "" || r.Total != "" {
		t.Fatalf("banaya hua tax chhapta hai: cg=%q sg=%q tot=%q", r.CGAmt, r.SGAmt, r.Total)
	}
	if v.Total != 16500 {
		t.Fatalf("total %v, want 16500", v.Total)
	}
	html := spiceInvoiceHTML(v)
	if strings.Contains(html, "825.00") || strings.Contains(html, "412.50") {
		t.Fatalf("page par banaya hua tax hai")
	}
}

func TestSpiceHSNTaxMatchesLedgerLines(t *testing.T) {
	bill := []map[string]interface{}{
		{"label": "Packing Charges", "value": 29.0},
		{"label": "CGST", "value": 413.23},
		{"label": "SGST", "value": 413.23},
		{"label": "Round Off", "value": -0.46},
	}
	v := spTestVoucher(bill, []map[string]interface{}{spTestItem("09041130", "5", 16500)})
	var cg, sg, tot float64
	for _, r := range v.HSNRows {
		cg += numAny(r.CGAmt)
		sg += numAny(r.SGAmt)
		tot += numAny(r.Total)
	}
	if round2(cg) != 413.23 || round2(sg) != 413.23 || round2(tot) != 826.46 {
		t.Fatalf("hsn tax %v/%v/%v, ledger 413.23/413.23", cg, sg, tot)
	}
	if round2(v.Total) != 17355.00 {
		t.Fatalf("total %v, want 17355.00", v.Total)
	}
}

func TestSpiceHSNTaxSplitsAcrossTwoHSNs(t *testing.T) {
	bill := []map[string]interface{}{
		{"label": "CGST", "value": 412.5},
		{"label": "SGST", "value": 412.5},
	}
	v := spTestVoucher(bill, []map[string]interface{}{
		spTestItem("09041130", "5", 10000),
		spTestItem("10063020", "5", 6500),
	})
	var cg, sg float64
	for _, r := range v.HSNRows {
		cg += numAny(r.CGAmt)
		sg += numAny(r.SGAmt)
	}
	if round2(cg) != 412.5 || round2(sg) != 412.5 {
		t.Fatalf("split %v/%v, ledger 412.5/412.5", cg, sg)
	}
}

func TestSpiceIGSTTable(t *testing.T) {
	bill := []map[string]interface{}{{"label": "IGST", "value": 825.0}}
	v := spTestVoucher(bill, []map[string]interface{}{spTestItem("09041130", "5", 16500)})
	if round2(v.Tax) != 825 || round2(v.Total) != 17325 {
		t.Fatalf("tax %v total %v", v.Tax, v.Total)
	}
	html := spiceInvoiceHTML(v)
	if !strings.Contains(html, "<th>IGST<br>Rate</th>") {
		t.Fatalf("IGST table nahi bana")
	}
	if !strings.Contains(html, "825.00") {
		t.Fatalf("IGST amount page par nahi")
	}
}
