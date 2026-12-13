package main

import (
	"strings"
	"testing"
)

// 1.63: dispatch block se aane wale field sync ke apne raaste se guzar kar
// saved data tak pahunchte hain - sirf voucherFieldsOf par nahi.
func TestDispatchReachesSavedFields(t *testing.T) {
	xml := `<ENVELOPE><BODY><DATA><TALLYMESSAGE>
<VOUCHER VCHTYPE="GST INVOICE" ACTION="Create">
<DATE>20261205</DATE><VOUCHERTYPENAME>GST INVOICE</VOUCHERTYPENAME>
<VOUCHERNUMBER>SH/097/26-27</VOUCHERNUMBER><PARTYLEDGERNAME>NISARG</PARTYLEDGERNAME>
<DISPATCHDETAILS.LIST><TRACKINGNUMBER.LIST><TRACKINGNUMBER>DN/097/26-27</TRACKINGNUMBER></TRACKINGNUMBER.LIST>
<TRANSPORTERNAME>Singh Transport</TRANSPORTERNAME><TRANSPORTERID>07AABCS1234A1Z2</TRANSPORTERID>
<LRNO>LR/4471</LRNO><VEHICLENUMBER>DL 1L AB 4471</VEHICLENUMBER><DESTINATION>Delhi</DESTINATION>
<EWAYBILLNO>781234567890</EWAYBILLNO></DISPATCHDETAILS.LIST>
<ALLLEDGERENTRIES.LIST><LEDGERNAME>NISARG</LEDGERNAME><ISDEEMEDPOSITIVE>Yes</ISDEEMEDPOSITIVE><AMOUNT>-16500.00</AMOUNT></ALLLEDGERENTRIES.LIST>
</VOUCHER></TALLYMESSAGE></DATA></BODY></ENVELOPE>`
	res := looseVouchers(xml)
	if len(res.Records) == 0 {
		t.Fatal("no voucher record parsed")
	}
	fl := res.Records[0]["_fields"]
	t.Logf("_fields:\n%s", fl)
	for _, want := range []string{"Transport\tSingh Transport", "Transporter ID\t07AABCS1234A1Z2",
		"L.R no\tLR/4471", "Vehicle no\tDL 1L AB 4471", "Destination\tDelhi", "E-way bill\t781234567890"} {
		if !strings.Contains(fl, want) {
			t.Fatalf("saved fields missing %q", want)
		}
	}
}
