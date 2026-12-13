package main

import (
	"os"
	"strings"
	"testing"
)

// Ye test sirf do cheezein dikhata hai: (1) exact request jo jaayegi,
// (2) ki agar Tally collection ke jawab me per-ledger CLOSINGBALANCE bheje
// to app use padh leti hai.
func TestLedgerCollectionRequestAndParse(t *testing.T) {
	CUR_COMPANY = "Spice House (New) 2023-2026"
	FROM_DATE, TO_DATE = "2026-04-01", "2026-09-30"

	out := "=== (1) TDL collection (CredFlow shape) ===\n" + ledgerCollRequest() +
		"\n\n=== (2) Tally ka apna built-in collection, koi TDL nahi ===\n" + builtinColl("List of Ledgers") + "\n"
	os.WriteFile("/tmp/tally-collection-requests.txt", []byte(out), 0644)

	reply := `<ENVELOPE><BODY><DATA><TALLYMESSAGE>
<LEDGER NAME="Agarwal &amp; Sons"><PARENT>Sundry Debtors</PARENT><CLOSINGBALANCE>184250.00 Dr</CLOSINGBALANCE></LEDGER>
<LEDGER NAME="Gupta &amp; Co"><PARENT>Sundry Creditors</PARENT><CLOSINGBALANCE>42150.00 Cr</CLOSINGBALANCE></LEDGER>
<LEDGER NAME="Sales Accounts"><PARENT>Sales Accounts</PARENT><CLOSINGBALANCE>1850000.00 Cr</CLOSINGBALANCE></LEDGER>
<LEDGER NAME="Cash-in-Hand"><PARENT>Cash-in-Hand</PARENT><CLOSINGBALANCE>12480.00 Dr</CLOSINGBALANCE></LEDGER>
</TALLYMESSAGE></DATA></BODY></ENVELOPE>`
	rows := parseLedgerBalances(reply)
	if len(rows) != 4 {
		t.Fatalf("parsed %d rows, want 4: %+v", len(rows), rows)
	}
	want := map[string]struct {
		amt float64
		dr  bool
		g   string
	}{
		"Agarwal & Sons": {184250, true, "Sundry Debtors"},
		"Gupta & Co":     {42150, false, "Sundry Creditors"},
		"Sales Accounts": {1850000, false, "Sales Accounts"},
		"Cash-in-Hand":   {12480, true, "Cash-in-Hand"},
	}
	for _, r := range rows {
		w, ok := want[r.Name]
		if !ok {
			t.Fatalf("unexpected ledger %q", r.Name)
		}
		// Balance sign Tally ke convention me hai: Cr = negative.
		signed := w.amt
		if !w.dr {
			signed = -w.amt
		}
		if r.Balance != signed || r.Dr != w.dr || r.Group != w.g {
			t.Fatalf("%s: got %.2f dr=%v group=%q, want %.2f dr=%v group=%q",
				r.Name, r.Balance, r.Dr, r.Group, signed, w.dr, w.g)
		}
	}
	// aur wahi rows usi shakl me badalni chahiye jo "List of Accounts" deta hai
	asRows := balancesAsLedgerRows(rows)
	if len(asRows) != 4 {
		t.Fatalf("balancesAsLedgerRows wrong: %+v", asRows)
	}
	// Wapas usi shakl me padho jo aage chalti hai: har ledger ka Dr/Cr
	// wahi rehna chahiye, warna creditor debtor ban jaata hai.
	for _, row := range asRows {
		cb := row["closingbalance"]
		v := num(cb)
		if strings.Contains(cb, "Cr") && v >= 0 {
			t.Fatalf("credit balance %q reads back as a debit (%v)", cb, v)
		}
		if strings.Contains(cb, "Dr") && v <= 0 {
			t.Fatalf("debit balance %q reads back as a credit (%v)", cb, v)
		}
	}
	t.Logf("ok: %d ledgers parsed, first row %v", len(rows), asRows[0])
}

// TDL wali request kisi apne-aap chalne wale raaste me nahi honi chahiye:
// na balance probe ki shape list me, na sync ke reports me.
func TestTDLRequestIsNotAutomatic(t *testing.T) {
	for _, sh := range balanceShapes() {
		if strings.Contains(sh.XML, "TDL") || strings.Contains(sh.XML, "HisabLedgerBalances") {
			t.Fatalf("balance probe still sends a TDL request: %s", sh.Name)
		}
	}
	tdl := ledgerCollRequest()
	if !strings.Contains(tdl, "<TDL>") || !strings.Contains(tdl, "CLOSINGBALANCE") {
		t.Fatalf("tdl request is not the expected shape: %s", tdl)
	}
}
