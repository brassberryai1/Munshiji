package main

// diagmenu.go - "Test (diagnostics)" wala menu.
// Ye Tally kya bhej raha hai wo saaf-saaf dikhata hai, taake problem
// turant pakdi ja sake. Sab kuch local; koi data kahin nahi jaata.

import (
	"fmt"
	"os"
	"path/filepath"
)

// tryOneShapeMenu: ek shape, ek request, phir wapas. Koi loop nahi.
func tryOneShapeMenu() {
	say("Which shape should I try once?")
	for i, sh := range candidateShapes {
		mark := ""
		if isProven(sh.Name) {
			mark = "  [proven]"
		}
		sayf("  %d. %s (%s)%s\n", i+1, sh.Name, sh.Label, mark)
	}
	ans := readLine(stdinReader, "Type a number (Enter = back): ")
	if ans == "" {
		return
	}
	idx := -1
	fmt.Sscanf(ans, "%d", &idx)
	if idx < 1 || idx > len(candidateShapes) {
		say("Wrong number.")
		return
	}
	sh := candidateShapes[idx-1]
	sayf("Trying %s once...\n", sh.Name)
	rows, bytes, err := tryShapeOnce(sh.Name)
	if err != nil {
		sayf("[STOP] %s: %v\n", sh.Name, err)
		return
	}
	sayf("[OK] %s: %d rows (%d bytes). It will now be used in sync.\n", sh.Name, rows, bytes)
}

func runDiagnostics() {
	say("==================================================")
	say("  HISAB - TEST (what Tally is sending)")
	say("==================================================")
	say("This is only a check. Nothing will be written to Tally.")
	say()

	// 1. Tally se baat ho rahi hai?
	ping := builtinRequest("List of Companies")
	resp, err := tallyPost(ping)
	if err != nil {
		say("[FAIL] Could not connect to Tally:", err)
		say("Check: is Tally open? Is a company open?")
		say("F1 > Settings > Connectivity > Client/Server me Server + Port 9000?")
		return
	}
	p := saveRaw("ping", ping, resp)
	sayf("[OK] Tally answered (%d bytes). File: %s\n", len(resp), filepath.Base(p))
	if root, perr := parseXML([]byte(resp)); perr == nil {
		si := parseStatus(root)
		sayf("     Tally status=%q errors=%q\n", si.Status, si.Errors)
		if si.Message != "" {
			sayf("     Tally ka message: %s\n", si.Message)
		}
		sayf("     tags in the reply: %s\n", tagSummary(root, 12))
	} else {
		say("     [WARN] the reply is not XML:", perr)
		say("     shuru ka hissa:", firstChars(resp, 300))
	}
	say()

	// 2. Company
	company, cerr := detectCompany(true)
	if cerr == nil {
		CUR_COMPANY = company
	}
	TO_DATE = todayTally()
	if FROM_DATE == "" {
		FROM_DATE = "20200401"
	}
	sayf("     Period being sent: %s to %s\n", FROM_DATE, TO_DATE)
	say()

	// 3. Har collection: dono tareeke try karo
	type testCase struct {
		label   string
		coll    string
		typ     string
		fields  []Field
		builtin string
		need    []string
	}
	cases := []testCase{
		{"Ledgers", "HisabLedgerColl", "Ledger",
			[]Field{{"Name", "$Name"}, {"Parent", "$Parent"}, {"Opening", "$OpeningBalance"}, {"Closing", "$ClosingBalance"}},
			"List of Accounts", []string{"name", "ledgername"}},
		{"BillsReceivable", "HisabBillsRec", "Bills Receivable",
			[]Field{{"Party", "$LedgerName"}, {"Bill", "$Name"}, {"BillDate", "$BillDate"}, {"Amount", "$OpeningBalance"}},
			"Bills Receivable", []string{"party", "ledgername", "bill"}},
		{"BillsPayable", "HisabBillsPay", "Bills Payable",
			[]Field{{"Party", "$LedgerName"}, {"Bill", "$Name"}, {"BillDate", "$BillDate"}, {"Amount", "$OpeningBalance"}},
			"Bills Payable", []string{"party", "ledgername", "bill"}},
		{"Stock", "HisabStockColl", "StockItem",
			[]Field{{"Item", "$Name"}, {"Qty", "$ClosingBalance"}, {"Rate", "$ClosingRate"}, {"Value", "$ClosingValue"}},
			"Stock Summary", []string{"item", "stockitemname"}},
		{"Vouchers", "HisabVchColl", "Voucher",
			[]Field{{"Date", "$Date"}, {"Type", "$VoucherTypeName"}, {"No", "$VoucherNumber"}, {"Party", "$PartyLedgerName"}, {"Amount", "$Amount"}},
			"Day Book", []string{"date", "voucherdate"}},
	}

	for _, c := range cases {
		sayf("--- %s ---\n", c.label)
		got := false
		for _, v := range variantsFor(c.label, c.coll, c.typ, c.fields, c.builtin) {
			rows, si, _, err := requestRows(c.label+"-"+v.Name, v.XML, c.need, true)
			if err != nil {
				sayf("  [%s] FAIL: %v\n", v.Name, err)
				continue
			}
			if len(rows) == 0 {
				sayf("  [%s] 0 rows", v.Name)
				if si.Message != "" {
					sayf(" | Tally: %s", si.Message)
				}
				say()
				continue
			}
			sayf("  [%s] %d rows\n", v.Name, len(rows))
			if !got {
				got = true
				printSampleRow(rows[0])
			}
		}
		if !got {
			say("  => none of the shapes worked")
		}
		say()
	}

	say("==================================================")
	say("SABSE ACHHA: is poori screen ka screenshot Instinct ko")
	say("Send it on WhatsApp. It explains everything.")
	say()
	say("Raw replies are saved here (on this PC only):")
	say("  " + rawDir())
	say("If needed, Instinct will say which file to send.")
	say("These files never go to GitHub or anywhere else.")
	say("==================================================")
	_ = os.MkdirAll(rawDir(), 0755)
}

func printSampleRow(r map[string]string) {
	i := 0
	for k, v := range r {
		if i >= 8 {
			break
		}
		sayf("      %s = %s\n", k, firstChars(v, 60))
		i++
	}
}

func firstChars(s string, n int) string {
	s = string([]rune(s))
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "..."
}
