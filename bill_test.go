package main

import (
	"strings"
	"testing"
)

// Bill block: kram wahi jo bill par, aur jo line bill par khali hai wo yahan
// bhi khali rehti hai - gayab nahi hoti.
func TestBillRowsFollowTheBill(t *testing.T) {
	v := &VoucherFull{
		Amount: 308710.00,
		Ledgers: []VLine{
			{Name: "NISARG", Amount: 308710, Dr: true},
			{Name: "Black Pepper (PH)", Amount: 293259.50},
			{Name: "Packing Charges", Amount: 750},
			{Name: "CGST", Amount: 7350.24},
			{Name: "SGST", Amount: 7350.24},
			{Name: "Round Off", Amount: 0.02},
		},
		Items:  []VItem{{Item: "Black Pepper (PH)", HSN: "090411", GST: "5", Rate: 295, Amount: 293259.50}},
		Weight: &WeightBlock{Gross: "1001.60", LessTotal: "7.50", Nett: "994.10", BagCount: 25},
	}
	rows := billOf(v)
	want := [][2]string{
		{"HSN", "090411"},
		{"GST %", "5%"},
		{"Nett weight", "994.10"},
		{"Gross weight", "1001.60"},
		{"Less", "7.50"},
		{"Bags", "25"},
		{"Rate per KGS", "295.00"},
		{"Gross Amount", "2,93,259.50"},
		{"Packing Charges", "750.00"},
		{"CGST", "7,350.24"},
		{"SGST", "7,350.24"},
		{"Round Off", "0.02"},
		{"Invoice Total", "3,08,710.00"},
	}
	if len(rows) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(rows), len(want), rows)
	}
	for i, w := range want {
		if rows[i].Label != w[0] || rows[i].Value != w[1] {
			t.Fatalf("row %d: got %q=%q, want %q=%q", i, rows[i].Label, rows[i].Value, w[0], w[1])
		}
		if w[1] == "" && !rows[i].Blank {
			t.Fatalf("row %d (%s) is empty but not marked blank", i, w[0])
		}
	}
	// Units: wazan KGS, bori BAGS.
	for _, r := range rows {
		switch r.Label {
		case "Nett weight", "Gross weight", "Less":
			if r.Unit != "KGS" {
				t.Fatalf("%s unit %q", r.Label, r.Unit)
			}
		case "Bags":
			if r.Unit != "BAGS" {
				t.Fatalf("%s unit %q", r.Label, r.Unit)
			}
		}
	}
}

func TestBillNumGrouping(t *testing.T) {
	cases := map[float64]string{
		0:        "0.00",
		750:      "750.00",
		14700.48: "14,700.48",
		293259.5: "2,93,259.50",
		308710:   "3,08,710.00",
		10000000: "1,00,00,000.00",
		-1234.5:  "-1,234.50",
	}
	for in, want := range cases {
		if got := billNum(in); got != want {
			t.Fatalf("billNum(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestBillRowsNoData(t *testing.T) {
	rows := billOf(&VoucherFull{})
	// 1.61: jo charge voucher par nahi hai, uski row hi nahi banti. Khaali
	// row "bill nahi jodta" jaisa dikhti thi.
	if len(rows) != 10 {
		t.Fatalf("want 10 rows for an empty voucher, got %d: %+v", len(rows), rows)
	}
	// Invoice Total par 0.00 chhapta hai (rakam 0 hai), baaki lines khali.
	for i, r := range rows {
		if i == len(rows)-1 {
			continue
		}
		if !r.Blank || strings.TrimSpace(r.Value) != "" {
			t.Fatalf("row %d (%s) should be blank: %+v", i, r.Label, r)
		}
	}
	if rows[len(rows)-1].Value != "0.00" {
		t.Fatalf("invoice total of a zero voucher = %q", rows[len(rows)-1].Value)
	}
}
