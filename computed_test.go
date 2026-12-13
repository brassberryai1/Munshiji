package main

import "testing"

func TestComputedFields(t *testing.T) {
	v := &VoucherFull{
		Udf:     map[string]string{"SHGRANDTOTAL": "301.00", "SHWEIGHTLESST": "1.00", "SALESMANNAME": "Sharma Broker"},
		Ledgers: []VLine{{Name: "Packing Charges", Amount: 29}, {Name: "Dalali (Brokerage)", Amount: 450}, {Name: "Dalali Mandi", Amount: 50}},
		Items:   []VItem{{Item: "Basmati", Udf: "VMETER=30.10;VMETER=30.10;VMETER=30.10"}},
	}
	c := computedFields(v)
	if _, has := c["Net weight"]; has {
		t.Fatalf("net weight must never be derived, got %q", c["Net weight"])
	}
	if c["Dalali (Brokerage)"] != "500.00, added up from ledger Dalali (Brokerage), Dalali Mandi" {
		t.Fatalf("dalali: %q", c["Dalali (Brokerage)"])
	}
	// uske apne books ka sabak: gross 1001.00 - less 7.50 = 993.50, par bill
	// par Net Wt 994.10 chhapta hai. Isliye koi bhi weight hisaab se nahi.
	v2 := &VoucherFull{Udf: map[string]string{"SHGRANDTOTAL": "1001.00", "SHWEIGHTLESST": "7.50", "NETTWEIGHT": "994.10"}}
	if c2 := computedFields(v2); c2["Net weight"] != "" {
		t.Fatalf("must not touch net weight: %q", c2["Net weight"])
	}
}
