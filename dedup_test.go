package main

import "testing"

func TestDedupKeepsRicherVoucher(t *testing.T) {
	old := map[string]string{"date": "20261205", "vouchernumber": "SH/096", "partyledgername": "NISARG", "amount": "308710"}
	old["vouchertypename"] = "GST INVOICE"
	fresh := map[string]string{"date": "20261205", "vouchernumber": "SH/096", "partyledgername": "NISARG", "amount": "308710"}
	fresh["_ledgers"] = "NISARG\t308710.00\tD"
	fresh["_items"] = "Black Pepper\t994.10 KGS\t295.02\t293260.00\tMain Location"
	got := dedupVouchers([]map[string]string{old, fresh})
	if len(got) != 1 {
		t.Fatalf("want 1 row, got %d", len(got))
	}
	if got[0]["_ledgers"] == "" || got[0]["_items"] == "" {
		t.Fatalf("lines were dropped in favour of the older copy: %v", got[0])
	}
	// aur ulta: fresh khaali ho to purani lines bachi rehni chahiye
	got2 := dedupVouchers([]map[string]string{fresh, old})
	if got2[0]["_ledgers"] == "" {
		t.Fatal("lines lost when the lineless copy came second")
	}
}
