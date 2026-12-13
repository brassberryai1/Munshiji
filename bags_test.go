package main

import (
	"strings"
	"testing"
)

// Bori ki jodi: number aur vajan, jahan Tally ne likha wahan hi.
func TestBagsPairNumberWithWeight(t *testing.T) {
	udf := "VAIBHTOTALTHAN=1;VMETER=40.20;VAIBHTOTALTHAN=2;VMETER=40.30;VAIBHTOTALTHAN=3;VMETER=40.10"
	bags := bagsOf(udf)
	if len(bags) != 3 {
		t.Fatalf("want 3 bags, got %d: %+v", len(bags), bags)
	}
	if bags[0].No != "1" || bags[0].Weight != "40.20" {
		t.Fatalf("bag 1 wrong: %+v", bags[0])
	}
	if bags[2].No != "3" || bags[2].Weight != "40.10" {
		t.Fatalf("bag 3 wrong: %+v", bags[2])
	}
	// Number na ho to bori phir bhi dikhe, banaya hua number nahi.
	if b := bagsOf("VMETER=40.20;VMETER=40.30"); len(b) != 2 || b[0].No != "" {
		t.Fatalf("numberless bags wrong: %+v", b)
	}
}

// Wajan ka block: chaar field Tally ke, ek cross-check humara.
func TestWeightOfRealInvoice(t *testing.T) {
	v := &VoucherFull{
		Udf: map[string]string{
			"SHGRANDTOTAL": "1001.60", "SHWEIGHTLESS": "0.30",
			"SHWEIGHTLESST": "7.50", "VMETERTOTAL": "994.10",
		},
	}
	w := weightOf(v)
	if w == nil {
		t.Fatal("no weight block")
	}
	if w.Gross != "1001.60" || w.LessPerBag != "0.30" || w.LessTotal != "7.50" || w.Nett != "994.10" {
		t.Fatalf("fields wrong: %+v", w)
	}
	if !w.CheckKnown || !w.Agrees || w.GrossMinusLess != "994.10" {
		t.Fatalf("cross-check wrong: %+v", w)
	}
}

// Jab dono mel na khayein: dono dikhte hain, koi chhupaya nahi jaata.
func TestWeightOfDisagreeing(t *testing.T) {
	v := &VoucherFull{Udf: map[string]string{"SHGRANDTOTAL": "1001.00", "SHWEIGHTLESST": "7.50", "VMETERTOTAL": "994.10"}}
	w := weightOf(v)
	if !w.CheckKnown || w.Agrees {
		t.Fatalf("should be flagged as disagreeing: %+v", w)
	}
	if w.GrossMinusLess != "993.50" || w.Nett != "994.10" {
		t.Fatalf("both numbers must survive: %+v", w)
	}
}

// GST: Tally ne rate bheja to wahi. Na bheje to CGST/SGST se, aur bataya jaye.
func TestGSTFromTaxLines(t *testing.T) {
	v := &VoucherFull{Ledgers: []VLine{{Name: "CGST", Amount: 7358.24}, {Name: "SGST", Amount: 7358.24}}}
	rate, from := gstForVoucher(v, VItem{Item: "Black Pepper (PH)", Amount: 293259.50})
	if rate != "5" {
		t.Fatalf("rate %q, want 5", rate)
	}
	if from == "" {
		t.Fatal("the screen must say where the rate came from")
	}
	// Rate naam me likha ho to wahi, hisaab nahi.
	v2 := &VoucherFull{Ledgers: []VLine{{Name: "CGST @ 2.5%", Amount: 100}, {Name: "SGST @ 2.5%", Amount: 100}}}
	if r, f := gstForVoucher(v2, VItem{Item: "x", Amount: 4000}); r != "5" || f == "" {
		t.Fatalf("rate from names = %q (%s)", r, f)
	}
	// Tally ka bheja hua rate sabse pehle.
	v3 := &VoucherFull{Ledgers: []VLine{{Name: "CGST", Amount: 10}}}
	if r, f := gstForVoucher(v3, VItem{Item: "x", Amount: 1000, GST: "12"}); r != "12" || f != "" {
		t.Fatalf("Tally rate = %q (%s)", r, f)
	}
	// Koi tax line hi nahi: khaali, zero nahi.
	v4 := &VoucherFull{}
	if r, _ := gstForVoucher(v4, VItem{Item: "x", Amount: 1000}); r != "" {
		t.Fatalf("no tax lines must give no rate, got %q", r)
	}
}

// Taxable value hi base hai: item ki rakam + packing. Sirf item ki rakam par
// hisaab karne se charge wale voucher par rate slab se phisalta hai.
func TestGSTUsesTaxableValueBase(t *testing.T) {
	v := &VoucherFull{
		Amount: 308710,
		Ledgers: []VLine{
			{Name: "NISARG", Amount: 308710, Dr: true},
			{Name: "Black Pepper (PH)", Amount: 293259.50},
			{Name: "Packing Charges", Amount: 750},
			{Name: "CGST", Amount: 7350.24},
			{Name: "SGST", Amount: 7350.24},
			{Name: "Round Off", Amount: 0.02},
		},
	}
	base, ok := taxableBase(v)
	if !ok || base != 294009.50 {
		t.Fatalf("taxable base %.2f ok=%v, want 294009.50", base, ok)
	}
	rate, from := gstForVoucher(v, VItem{Item: "Black Pepper (PH)", Amount: 293259.50})
	if rate != "5" || from == "" {
		t.Fatalf("rate %q from %q", rate, from)
	}
	if !strings.Contains(from, "294009.50") {
		t.Fatalf("the note should name the base it used: %q", from)
	}
}

// Beech me aane wala rate: koi slab nahi chunte, aur koi beech ka number nahi
// dikhate. Saaf likha jaata hai ki rate tay nahi hua.
func TestGSTBetweenSlabsIsNotGuessed(t *testing.T) {
	v := &VoucherFull{
		Amount:  1085,
		Ledgers: []VLine{{Name: "Party", Amount: 1085, Dr: true}, {Name: "Item", Amount: 1000}, {Name: "CGST", Amount: 42.50}, {Name: "SGST", Amount: 42.50}},
	}
	rate, from := gstForVoucher(v, VItem{Item: "Item", Amount: 1000})
	if rate != "" {
		t.Fatalf("8.5%% is between slabs; got rate %q", rate)
	}
	if from == "" {
		t.Fatal("must say why no rate is shown")
	}
}

// Discount base ghatata hai, aur charge badhata hai.
func TestTaxableBaseWithChargeAndDiscount(t *testing.T) {
	v := &VoucherFull{
		Amount: 1050,
		Ledgers: []VLine{
			{Name: "Party", Amount: 1050, Dr: true},
			{Name: "Item", Amount: 1100},
			{Name: "Discount", Amount: 50, Dr: true},
			{Name: "CGST", Amount: 26.25},
			{Name: "SGST", Amount: 26.25},
		},
	}
	base, ok := taxableBase(v)
	if !ok || base != 1050 {
		t.Fatalf("base %.2f ok=%v, want 1050", base, ok)
	}
	if r, _ := gstForVoucher(v, VItem{Item: "Item", Amount: 1100}); r != "5" {
		t.Fatalf("rate %q, want 5", r)
	}
}

// Tally naam ke aage " DESC" jod deta hai (uske PC par har field aisa hi
// aata hai). Naam normalize hone chahiye, warna value chhoot jaati hai.
func TestFieldNormStripsDesc(t *testing.T) {
	cases := map[string]string{
		"VMETERTOTAL DESC":      "vmetertotal",
		"  VMETER   DESC ":      "vmeter",
		"UDF:SHGRANDTOTAL DESC": "shgrandtotal",
		"SHWEIGHTLESS":          "shweightless",
		"VCH.VMETERTOTAL.LIST":  "vmetertotal",
	}
	for in, want := range cases {
		if got := fieldNorm(in); got != want {
			t.Fatalf("fieldNorm(%q) = %q, want %q", in, got, want)
		}
	}
}

// Bori ki values item line par " DESC" naam ke saath aayen to bhi milein,
// aur wajan ka block poora bane.
func TestBagsAndWeightWithDescNames(t *testing.T) {
	udf := ""
	for i, w := range []string{"40.20", "40.30", "40.40"} {
		udf += "VAIBHTOTALTHAN DESC=" + string(rune('1'+i)) + ";VMETER DESC=" + w + ";"
	}
	v := &VoucherFull{
		Items:  []VItem{{Item: "Black Pepper (PH)", Qty: "120.90 KGS", Amount: 100, Udf: udf}},
		Udf:    map[string]string{"SHGRANDTOTAL DESC": "120.90", "SHWEIGHTLESST DESC": "7.50", "VMETERTOTAL DESC": "113.40"},
		UdfRaw: "SHGRANDTOTAL DESC\t120.90\nSHWEIGHTLESST DESC\t7.50\nVMETERTOTAL DESC\t113.40",
	}
	hydrateVoucher(v)
	if v.Weight == nil || v.Weight.BagCount != 3 {
		t.Fatalf("bags not read through DESC names: %+v", v.Weight)
	}
	if v.Weight.Gross != "120.90" || v.Weight.LessTotal != "7.50" || v.Weight.Nett != "113.40" {
		t.Fatalf("weight block wrong: %+v", v.Weight)
	}
	if v.Weight.BagsSum != "120.90" {
		t.Fatalf("bag sum %q, want 120.90", v.Weight.BagsSum)
	}
}

// Uske PC par item line par ek hi string hai: pehle 25 number, phir 25 wajan.
// Jodi kram se banni chahiye - bagal-bagal wali jodi galat hoti hai.
func TestBagsPairByIndexWithinRuns(t *testing.T) {
	udf := ""
	for i := 1; i <= 3; i++ {
		udf += "VAIBHTOTALTHAN DESC=" + string(rune('0'+i)) + ";"
	}
	for _, w := range []string{"40.20", "40.30", "40.40"} {
		udf += "VMETER DESC=" + w + ";"
	}
	bags := bagsOf(udf)
	if len(bags) != 3 {
		t.Fatalf("got %d bags, want 3", len(bags))
	}
	want := []Bag{{No: "1", Weight: "40.20"}, {No: "2", Weight: "40.30"}, {No: "3", Weight: "40.40"}}
	for i, b := range bags {
		if b != want[i] {
			t.Fatalf("bag %d = %+v, want %+v", i, b, want[i])
		}
	}
}
