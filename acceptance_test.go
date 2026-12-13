package main

import (
	"strings"
	"testing"
)

// Ye uske asli GST INVOICE SH/096/26-27 ka shape hai: Tally print preview se
// liya gaya (5-Dec-2026, NISARG). Har number neeche wahi hai jo bill par hai.
const realVoucherXML = `<ENVELOPE><BODY><DATA><TALLYMESSAGE>
<VOUCHER VCHTYPE="GST INVOICE" ACTION="Create">
<DATE>20261205</DATE><VOUCHERTYPENAME>GST INVOICE</VOUCHERTYPENAME>
<VOUCHERNUMBER>SH/096/26-27</VOUCHERNUMBER>
<PARTYLEDGERNAME>NISARG</PARTYLEDGERNAME>
<REFERENCE>DN/096/26-27</REFERENCE>
<NARRATION>Three Lakh Eight Thousand Seven Hundred Ten Only</NARRATION>
<LEDGERENTRIES.LIST TYPE="Ledger"><LEDGERNAME TYPE="String">NISARG</LEDGERNAME><ISDEEMEDPOSITIVE>Yes</ISDEEMEDPOSITIVE><AMOUNT TYPE="Amount">-308710.00</AMOUNT></LEDGERENTRIES.LIST>
<LEDGERENTRIES.LIST><LEDGERNAME>Black Pepper (PH)</LEDGERNAME><AMOUNT>293259.50</AMOUNT></LEDGERENTRIES.LIST>
<LEDGERENTRIES.LIST><LEDGERNAME>Packing Charges</LEDGERNAME><AMOUNT>750.00</AMOUNT></LEDGERENTRIES.LIST>
<LEDGERENTRIES.LIST><LEDGERNAME>CGST</LEDGERNAME><AMOUNT>7350.24</AMOUNT></LEDGERENTRIES.LIST>
<LEDGERENTRIES.LIST><LEDGERNAME>SGST</LEDGERNAME><AMOUNT>7350.24</AMOUNT></LEDGERENTRIES.LIST>
<LEDGERENTRIES.LIST><LEDGERNAME>Round Off</LEDGERNAME><AMOUNT>0.02</AMOUNT></LEDGERENTRIES.LIST>
<INVENTORYENTRIES.LIST><STOCKITEMNAME>Black Pepper (PH)</STOCKITEMNAME>
<BILLEDQTY>994.10 KGS</BILLEDQTY><RATE>295.00/KG</RATE><AMOUNT>293259.50</AMOUNT>
<GODOWNNAME>Main Location</GODOWNNAME><HSNCODE>090411</HSNCODE>
<UDF:VAIBHTOTALTHAN>1</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.20</UDF:VMETER><UDF:VAIBHTOTALTHAN>2</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.30</UDF:VMETER><UDF:VAIBHTOTALTHAN>3</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.30</UDF:VMETER><UDF:VAIBHTOTALTHAN>4</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.30</UDF:VMETER><UDF:VAIBHTOTALTHAN>5</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.20</UDF:VMETER><UDF:VAIBHTOTALTHAN>6</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.20</UDF:VMETER><UDF:VAIBHTOTALTHAN>7</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.30</UDF:VMETER><UDF:VAIBHTOTALTHAN>8</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.30</UDF:VMETER><UDF:VAIBHTOTALTHAN>9</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.30</UDF:VMETER><UDF:VAIBHTOTALTHAN>10</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.10</UDF:VMETER><UDF:VAIBHTOTALTHAN>11</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.00</UDF:VMETER><UDF:VAIBHTOTALTHAN>12</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.30</UDF:VMETER><UDF:VAIBHTOTALTHAN>13</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.30</UDF:VMETER><UDF:VAIBHTOTALTHAN>14</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.20</UDF:VMETER><UDF:VAIBHTOTALTHAN>15</UDF:VAIBHTOTALTHAN><UDF:VMETER>39.70</UDF:VMETER><UDF:VAIBHTOTALTHAN>16</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.20</UDF:VMETER><UDF:VAIBHTOTALTHAN>17</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.30</UDF:VMETER><UDF:VAIBHTOTALTHAN>18</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.20</UDF:VMETER><UDF:VAIBHTOTALTHAN>19</UDF:VAIBHTOTALTHAN><UDF:VMETER>36.60</UDF:VMETER><UDF:VAIBHTOTALTHAN>20</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.20</UDF:VMETER><UDF:VAIBHTOTALTHAN>21</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.00</UDF:VMETER><UDF:VAIBHTOTALTHAN>22</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.30</UDF:VMETER><UDF:VAIBHTOTALTHAN>23</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.30</UDF:VMETER><UDF:VAIBHTOTALTHAN>24</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.20</UDF:VMETER><UDF:VAIBHTOTALTHAN>25</UDF:VAIBHTOTALTHAN><UDF:VMETER>40.30</UDF:VMETER>
</INVENTORYENTRIES.LIST>
<UDF:SHGRANDTOTAL>1001.60</UDF:SHGRANDTOTAL><UDF:SHWEIGHTLESS>0.30</UDF:SHWEIGHTLESS>
<UDF:SHWEIGHTLESST>7.50</UDF:SHWEIGHTLESST><UDF:VMETERTOTAL>994.10</UDF:VMETERTOTAL>
<DESTINATION>Ahmedabad</DESTINATION><PARTYGSTIN>24ACPPJ0301LZM</PARTYGSTIN>
</VOUCHER></TALLYMESSAGE></DATA></BODY></ENVELOPE>`

func TestRealInvoiceRendersEveryNumber(t *testing.T) {
	lo := looseVouchers(realVoucherXML)
	if len(lo.Records) != 1 {
		t.Fatalf("expected 1 voucher, got %d", len(lo.Records))
	}
	vs, withLines, _ := buildVouchers(lo.Records)
	if len(vs) != 1 {
		t.Fatalf("expected 1 built voucher, got %d", len(vs))
	}
	if withLines != 1 {
		t.Fatalf("voucher counted as lineless")
	}
	v := vs[0]
	if v.No != "SH/096/26-27" || v.Party != "NISARG" || v.Amount != 308710 {
		t.Fatalf("header wrong: %+v", v)
	}
	// 6 ledger lines, Tally ke kram me
	if len(v.Ledgers) != 6 {
		t.Fatalf("want 6 ledger lines, got %d: %+v", len(v.Ledgers), v.Ledgers)
	}
	want := map[string]float64{"NISARG": 308710, "Black Pepper (PH)": 293259.50, "Packing Charges": 750, "CGST": 7350.24, "SGST": 7350.24}
	for _, l := range v.Ledgers {
		if w, ok := want[l.Name]; ok && l.Amount != w {
			t.Fatalf("ledger %s amount %.2f, want %.2f", l.Name, l.Amount, w)
		}
	}
	foundRoundOff := false
	for _, l := range v.Ledgers {
		if l.Name == "Round Off" && l.Amount == 0.02 {
			foundRoundOff = true
		}
	}
	if !foundRoundOff {
		t.Fatalf("Round Off 0.02 was lost: %+v", v.Ledgers)
	}
	// item line: HSN, GST 5, rate 295, qty, 25 bag weights
	if len(v.Items) != 1 {
		t.Fatalf("want 1 item, got %d", len(v.Items))
	}
	it := v.Items[0]
	if it.HSN != "090411" {
		t.Fatalf("HSN %q", it.HSN)
	}
	// Tally ne rate nahi bheja: CGST/SGST lines se 5%, aur screen par bataye
	// ki kahan se aaya. 0 kabhi nahi.
	if it.GST != "5" || it.GSTFrom == "" {
		t.Fatalf("GST %q from %q - want 5 with its source", it.GST, it.GSTFrom)
	}
	if it.Rate != 295 {
		t.Fatalf("rate %.2f", it.Rate)
	}
	if it.Amount != 293259.50 {
		t.Fatalf("amount %.2f", it.Amount)
	}
	// 25 bori: number aur vajan saath, Tally ke kram me.
	if len(it.Bags) != 25 {
		t.Fatalf("want 25 bags, got %d", len(it.Bags))
	}
	if it.Bags[0].No != "1" || it.Bags[0].Weight != "40.20" {
		t.Fatalf("bag 1 wrong: %+v", it.Bags[0])
	}
	if it.Bags[24].No != "25" || it.Bags[24].Weight != "40.30" {
		t.Fatalf("bag 25 wrong: %+v", it.Bags[24])
	}
	// weight block: gross, less, nett jaise Tally ne bheje - koi hisaab nahi
	if v.Udf["SHGRANDTOTAL"] != "1001.60" || v.Udf["SHWEIGHTLESST"] != "7.50" || v.Udf["VMETERTOTAL"] != "994.10" {
		t.Fatalf("weight fields wrong: %v", v.Udf)
	}
	w := v.Weight
	if w == nil || w.Gross != "1001.60" || w.LessTotal != "7.50" || w.Nett != "994.10" {
		t.Fatalf("weight block wrong: %+v", w)
	}
	// Nett Tally ka diya hua hai, aur gross - less bhi wahi nikalta hai.
	if !w.CheckKnown || !w.Agrees || w.GrossMinusLess != "994.10" {
		t.Fatalf("cross-check wrong: %+v", w)
	}
	// 25 boriyon ka jod gross ke barabar hai.
	if w.BagCount != 25 || !w.BagsSumChecked || !w.BagsSumAgrees || w.BagsSum != "1001.60" {
		t.Fatalf("bag sum check wrong: %+v", w)
	}
	// Ek line, bill ke kram me, do dashamlav, koi bori number nahi.
	if w.BagsNote != "" {
		t.Fatalf("bag line should be printable: %q", w.BagsNote)
	}
	parts := strings.Split(w.BagsLine, ", ")
	if len(parts) != 25 || parts[0] != "40.20" || parts[24] != "40.30" {
		t.Fatalf("bag line wrong: %q", w.BagsLine)
	}
	if c := computedFields(&v); c["Net weight"] != "" {
		t.Fatalf("net weight was derived: %v", c)
	}
	if v.Fields["Destination"] != "Ahmedabad" || v.Fields["Party GSTIN"] != "24ACPPJ0301LZM" {
		t.Fatalf("fields wrong: %v", v.Fields)
	}
	if !strings.Contains(v.Narration, "Three Lakh") {
		t.Fatalf("narration %q", v.Narration)
	}
}
