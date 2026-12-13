// fullcheck_test.go - poore check ki jaanch. Har jaanch ko jaan-boojh kar
// todi hui voucher par chalaya jaata hai: agar wo cheez nahi pakdi gayi to
// check chalti hi nahi hai. Yahi jawab hai "aapko kaise pata check chal rahi hai".

package main

import (
	"strings"
	"testing"
)

// brokenVoucher: ek hi voucher, saari jaanch todi hui. Numbers jaan-boojh kar
// aise chune hain ki ek doosre ko na dhakein.
func brokenVoucher() VoucherFull {
	v := VoucherFull{
		Type: "GST INVOICE", No: "TEST/1", Date: "02-May-2026", DateISO: "2026-05-02",
		Party: "NISARG", Amount: 1000, // party line 1000.50 - paise gayab
		Udf:    map[string]string{"SHGRANDTOTAL": "1001.60", "SHWEIGHTLESST": "7.50", "VMETERTOTAL": "994.20"},
		Fields: map[string]string{},
		Ledgers: []VLine{
			{Name: "NISARG", Amount: 1000.50, Dr: false},
			{Name: "Black Pepper", Amount: 300, Dr: true},
			{Name: "Packing Charges", Amount: 750, Dr: true}, // 300+750 != 1000.50
			{Name: "CGST", Amount: 20, Dr: true},
			{Name: "SGST", Amount: 20, Dr: true},
		},
		Items: []VItem{{
			Item: "Black Pepper", Qty: "980.00 KGS", Rate: 1.0, Amount: 300, HSN: "",
			// 25 bori ke number, 24 wajan - ek bori ka wajan gayab
			Udf:  manyBagsUdf(25, 24),
			Bags: manyBags(25, 24),
		}},
	}
	return v
}

// manyBagsUdf: 25 number, 24 wajan - jaisa file me likha hota hai.
func manyBagsUdf(nums, weights int) string {
	var parts []string
	for i := 0; i < nums; i++ {
		parts = append(parts, "VAIBHTOTALTHAN=bag")
		if i < weights {
			parts = append(parts, "VMETER=40.00")
		}
	}
	return strings.Join(parts, ";")
}

func manyBags(nums, weights int) []Bag {
	out := []Bag{}
	for i := 0; i < weights; i++ {
		no := ""
		if i < nums {
			no = "bag"
		}
		out = append(out, Bag{No: no, Weight: "40.00"})
	}
	return out
}

func kindsOf(fc FullCheck) map[string]int {
	m := map[string]int{}
	for _, k := range fc.Kinds {
		m[k.Key] = k.Count
	}
	return m
}

func TestFullCheckFindsEachKind(t *testing.T) {
	v := brokenVoucher()
	v.Weight = weightOf(&v) // 25 numbers, 24 wajan
	v2 := VoucherFull{Type: "GST INVOICE", No: "TEST/2", Date: "02-May-2026", DateISO: "2026-05-02",
		Party: "NISARG", Amount: 700, Fields: map[string]string{"Party GSTIN": "24ACPPJ0301LZM"},
		Ledgers: []VLine{{Name: "NISARG", Amount: 500, Dr: false}, {Name: "X", Amount: 500, Dr: true}},
		Items:   []VItem{{Item: "Wheat", Qty: "5 BAG", Rate: 100, Amount: 500, HSN: "1001"}}}
	fc := checkVouchers([]VoucherFull{v, v2}, 2)
	got := kindsOf(fc)
	for _, want := range []string{
		"bag_count",          // 25 number, 24 wajan
		"bags_vs_gross",      // 24 x 40.00 = 960, gross 1001.60
		"gross_less_vs_nett", // 1001.60 - 7.50 != 994.20
		"nett_rate_vs_amount",
		"qty_vs_nett",
		"gst_unsettled", // 40 / 1050 = 3.8% - kisi slab par nahi
		"paise_dropped", // 1000.50 vs 1000
		"ledger_not_balanced",
		"ledger_vs_total",
		"missing_hsn",
	} {
		if got[want] == 0 {
			t.Fatalf("check %q ne kuch nahi pakda - jaanch chal hi nahi rahi. mila: %v", want, got)
		}
	}
	if fc.Clean || fc.Total == 0 {
		t.Fatalf("clean=%v total=%d - tode hue voucher par kuch milna chahiye", fc.Clean, fc.Total)
	}
}

func TestFullCheckFindsMissingDatePartyGSTINAndDuplicates(t *testing.T) {
	a := VoucherFull{Type: "GST INVOICE", No: "DUP/1", Date: "02-May-2026", DateISO: "2026-05-02",
		Party: "", Amount: 100, Fields: map[string]string{},
		Ledgers: []VLine{{Name: "X", Amount: 100, Dr: true}}}
	b := a
	c := a
	c.Party = "NISARG"
	c.Fields = map[string]string{"Party GSTIN": "24ACPPJ0301LZM"}
	// 3 row file, 2 voucher bane - ek row ki date padhi hi nahi ja saki
	fc := checkVouchers([]VoucherFull{a, b, c}, 4)
	got := kindsOf(fc)
	if got["duplicate_voucher"] != 1 {
		t.Fatalf("duplicate voucher nahi pakda: %v", got)
	}
	if got["missing_party"] == 0 {
		t.Fatalf("khaali party nahi pakdi: %v", got)
	}
	// Bina GSTIN wala party finding nahi - sirf ginti. Note me aana chahiye.
	if got["missing_gstin"] != 0 {
		t.Fatalf("bina GSTIN ko finding gin liya, ye sirf ginti honi chahiye: %v", got)
	}
	noteFound := false
	for _, k := range fc.Kinds {
		if k.Key == "missing_gstin" && strings.Contains(k.Note, "not a fault") {
			noteFound = true
		}
	}
	if !noteFound {
		t.Fatalf("bina GSTIN ki ginti note me nahi aayi")
	}
	if got["missing_date"] != 1 {
		t.Fatalf("date wali row nahi pakdi: %v", got)
	}
	if got["no_item_lines"] == 0 {
		t.Fatalf("item lines gayab nahi pakdi: %v", got)
	}
}

// Jab sab theek ho to check ko chup rehna chahiye - warna "sab theek hai" ka
// koi matlab nahi.
func TestFullCheckQuietWhenEverythingAgrees(t *testing.T) {
	v := VoucherFull{
		Type: "GST INVOICE", No: "OK/1", Date: "02-May-2026", DateISO: "2026-05-02",
		Party: "NISARG", Amount: 1001,
		Udf:    map[string]string{"SHGRANDTOTAL": "1001.60", "SHWEIGHTLESST": "7.50", "VMETERTOTAL": "994.10"},
		Fields: map[string]string{"Party GSTIN": "24ACPPJ0301LZM"},
		Ledgers: []VLine{
			{Name: "NISARG", Amount: 1000.50, Dr: false},
			{Name: "Black Pepper", Amount: 1000.50, Dr: true},
		},
		Items: []VItem{{Item: "Black Pepper", Qty: "994.10", Rate: 1.0060, Amount: 1000.50, HSN: "090411",
			Bags: []Bag{{No: "1", Weight: "1001.60"}}}},
	}
	v.Weight = weightOf(&v)
	fc := checkVouchers([]VoucherFull{v}, 1)
	if !fc.Clean || fc.Total != 0 {
		var keys []string
		for _, k := range fc.Kinds {
			keys = append(keys, k.Key)
		}
		t.Fatalf("theek voucher par bhi shor: %s", strings.Join(keys, ", "))
	}
}

// Checklist: jo bill par chhapta hai wahi app me ho to sab "agrees".
func TestChecklistMatchesBill(t *testing.T) {
	rows := []map[string]string{{
		"date": "20261205", "vouchernumber": "SH/096/26-27", "vouchertypename": "GST INVOICE",
		"partyledgername": "NISARG", "amount": "308710",
		"party_gstin": "24ACPPJ0301LZM",
		"_udf":        "SHGRANDTOTAL\t1001.60\nSHWEIGHTLESS\t0.30\nSHWEIGHTLESST\t7.50\nVMETERTOTAL\t994.10",
		"_fields":     "Party GSTIN\t24ACPPJ0301LZM",
		"_ledgers":    "NISARG\t308710.00\tC\nBlack Pepper (PH)\t293259.50\tD\nPacking Charges\t750.00\tD\nCGST\t7350.24\tD\nSGST\t7350.24\tD\nRound Off\t0.02\tD",
		"_items":      "Black Pepper (PH)\t994.10 KGS\t295.00\t293259.50\tMain Location\t" + bagUdf() + "\tHSN=090411;GST=5",
	}}
	vs, _, _ := buildVouchers(rows)
	if len(vs) != 1 {
		t.Fatalf("voucher nahi bana")
	}
	hydrateVoucher(&vs[0])
	fc := checkVouchers(vs, 1)
	if len(fc.Checklist) == 0 {
		t.Fatalf("checklist khaali")
	}
	for _, f := range fc.Checklist {
		if f.Known && f.Check != "" && !f.OK {
			t.Fatalf("%s: Tally %q, check %q", f.Field, f.App, f.Check)
		}
	}
}

func bagUdf() string {
	var b strings.Builder
	for i, w := range []string{"40.20", "40.30", "40.30", "40.30", "40.20", "40.20", "40.30", "40.30", "40.30", "40.10", "40.00", "40.30", "40.30", "40.20", "39.70", "40.20", "40.30", "40.20", "36.60", "40.20", "40.00", "40.30", "40.30", "40.20", "40.30"} {
		if i > 0 {
			b.WriteString(";")
		}
		b.WriteString("VAIBHTOTALTHAN=")
		b.WriteString(string(rune('1' + i/10)))
		b.WriteString(";VMETER=")
		b.WriteString(w)
	}
	return b.String()
}
