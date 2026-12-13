package main

import "testing"

// UDF tags Tally ke alag-alag roop, aur teen field jo bill par chhapte hain.
func TestStoredVoucherFields(t *testing.T) {
	row := map[string]string{
		"vouchernumber":    "SH/096/26-27",
		"date":             "20261126",
		"vouchertypename":  "GST INVOICE",
		"partyledgername":  "NISARG",
		"vmetertotal.list": "994.10",
		"shgrandtotal":     "1001.00",
		"shweightless":     "7.50",
	}
	if v, tag, ok := vchField(row, "VMETERTOTAL"); !ok || v != "994.10" || tag != "vmetertotal.list" {
		t.Fatalf("VMETERTOTAL read as %q via %q ok=%v", v, tag, ok)
	}
	if v, _, ok := vchField(row, "SHGRANDTOTAL"); !ok || v != "1001.00" {
		t.Fatalf("SHGRANDTOTAL read as %q ok=%v", v, ok)
	}
	// Doosra naam bhi chalta hai: udf: prefix.
	row2 := map[string]string{"udf:shweightless": "7.50"}
	if v, _, ok := vchField(row2, "SHWEIGHTLESS"); !ok || v != "7.50" {
		t.Fatalf("udf: prefixed tag read as %q ok=%v", v, ok)
	}
	// Khaali value "mil gaya" nahi hai.
	row3 := map[string]string{"vmetertotal": "   "}
	if _, _, ok := vchField(row3, "VMETERTOTAL"); ok {
		t.Fatal("a blank value must not count as found")
	}
}

func TestSameVoucherNo(t *testing.T) {
	cases := [][2]string{
		{"SH/096/26-27", "sh/096/26-27"},
		{"SH/096/26-27", "SH-096-26-27"},
		{"SH/096/26-27", "SH 096 26 27"},
	}
	for _, c := range cases {
		if !sameVoucherNo(c[0], c[1]) {
			t.Fatalf("%q and %q should match", c[0], c[1])
		}
	}
	if sameVoucherNo("SH/096/26-27", "SH/097/26-27") {
		t.Fatal("different vouchers must not match")
	}
	if sameVoucherNo("", "SH/096/26-27") {
		t.Fatal("an empty number must not match anything")
	}
}

// Data hi nahi: saaf shabd, khaali number nahi.
func TestStoredVoucherFieldsNoData(t *testing.T) {
	old := BASE_DIR
	BASE_DIR = t.TempDir()
	defer func() { BASE_DIR = old }()
	out := storedVoucherFields("SH/096/26-27")
	if out.Found || out.Note == "" {
		t.Fatalf("expected an honest note, got %+v", out)
	}
	for _, f := range out.Fields {
		if f.Found || f.Value != "" {
			t.Fatalf("field %s should be absent, got %+v", f.Name, f)
		}
	}
}

// Tally ke apne UDF block (_udf) se padhna.
func TestUDFValue(t *testing.T) {
	row := map[string]string{"_udf": "VMETER\t30.10\nSHGRANDTOTAL\t301.00\nSHWEIGHTLESST\t1.00\nVMETERTOTAL\t994.10\n"}
	if v, ok := udfValue(row, "VMETERTOTAL"); !ok || v != "994.10" {
		t.Fatalf("VMETERTOTAL from _udf = %q ok=%v", v, ok)
	}
	if v, ok := udfValue(row, "SHGRANDTOTAL"); !ok || v != "301.00" {
		t.Fatalf("SHGRANDTOTAL from _udf = %q ok=%v", v, ok)
	}
	if _, ok := udfValue(row, "SHWEIGHTLESS"); ok {
		t.Fatal("SHWEIGHTLESS is not in this block; it must not match SHWEIGHTLESST")
	}
	blank := map[string]string{"_udf": "VMETERTOTAL\t\n"}
	if _, ok := udfValue(blank, "VMETERTOTAL"); ok {
		t.Fatal("a blank UDF value must not count as found")
	}
}

// Purane build ka record: bori, GST ka source aur wajan ka block nahi hote.
// Padhte waqt hi ban jaane chahiye - warna naye build par screen khaali aati hai.
func TestHydrateOldRecord(t *testing.T) {
	v := VoucherFull{
		No: "SH/096/26-27",
		Udf: map[string]string{
			"SHGRANDTOTAL": "1001.60", "SHWEIGHTLESS": "0.30",
			"SHWEIGHTLESST": "7.50", "VMETERTOTAL": "994.10",
		},
		Ledgers: []VLine{{Name: "CGST", Amount: 7350.24}, {Name: "SGST", Amount: 7350.24}},
		Items: []VItem{{
			Item: "Black Pepper (PH)", Amount: 294009.50,
			Udf: "VAIBHTOTALTHAN=1;VMETER=40.20;VAIBHTOTALTHAN=2;VMETER=40.30",
		}},
	}
	hydrateVoucher(&v)
	if len(v.Items[0].Bags) != 2 || v.Items[0].Bags[1].No != "2" || v.Items[0].Bags[1].Weight != "40.30" {
		t.Fatalf("bags not rebuilt: %+v", v.Items[0].Bags)
	}
	if v.Items[0].GST != "5" || v.Items[0].GSTFrom == "" {
		t.Fatalf("gst not rebuilt: %q from %q", v.Items[0].GST, v.Items[0].GSTFrom)
	}
	if v.Weight == nil || v.Weight.Gross != "1001.60" || v.Weight.Nett != "994.10" {
		t.Fatalf("weight block not rebuilt: %+v", v.Weight)
	}
	if v.Weight.BagsLine != "40.20, 40.30" {
		t.Fatalf("bag line: %q", v.Weight.BagsLine)
	}
}
