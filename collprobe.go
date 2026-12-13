package main

// collprobe.go - 1.62: Day Book report ke bajaye Voucher collection.
//
// Report route har baar summary deta hai (359 me se 86 voucher hi lines ke
// saath aaye). Standard raasta Collection hai: TYPE=Voucher, saaf FETCH ke
// saath. Ye sirf padhta hai - koi TDL file nahi, koi write nahi.
//
// Risk: collection naam uski Tally me na ho to popup khul sakta hai. Isliye
// ye apne aap sync me nahi chalta - sirf probe se, ek din ke liye, aur jawab
// screen par gina kar dikhta hai.

import (
	"fmt"
	"strings"
)

func voucherCollectionXML(fromDay, toDay string) string {
	sv := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if CUR_COMPANY != "" {
		sv += "<SVCURRENTCOMPANY>" + xesc(CUR_COMPANY) + "</SVCURRENTCOMPANY>"
	}
	if fromDay != "" {
		sv += `<SVFROMDATE TYPE="Date">` + xesc(tallyDate(fromDay)) + `</SVFROMDATE>`
	}
	if toDay != "" {
		sv += `<SVTODATE TYPE="Date">` + xesc(tallyDate(toDay)) + `</SVTODATE>`
	}
	sv += "</STATICVARIABLES>"
	return `<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Collection</TYPE><ID>MunshiVouchers</ID></HEADER>
<BODY><DESC>` + sv + `
<TDL><TDLMESSAGE>
<COLLECTION NAME="MunshiVouchers" ISMODIFY="No">
<TYPE>Voucher</TYPE>
<FETCH>Date,VoucherTypeName,VoucherNumber,PartyLedgerName,Amount,Narration,Reference,ReferenceDate,PartyGSTIN,DispatchThrough,Destination,EwayBillNo,LRNo,DueDate</FETCH>
<FETCH>AllLedgerEntries.LedgerName,AllLedgerEntries.Amount,AllLedgerEntries.IsDeemedPositive</FETCH>
<FETCH>AllInventoryEntries.StockItemName,AllInventoryEntries.BilledQty,AllInventoryEntries.Rate,AllInventoryEntries.Amount,AllInventoryEntries.HSNCode</FETCH>
</COLLECTION>
</TDLMESSAGE></TDL></DESC></BODY></ENVELOPE>`
}

// collectionProbe: ek din ke liye collection maango aur gino ki kitne voucher
// apni ledger entries ke saath aaye. Kuch save nahi hota.
func collectionProbe(day string) map[string]interface{} {
	out := map[string]interface{}{"day": tallyDate(day)}
	if isOffline() {
		out["error"] = "Tally is not answering on port 9000"
		return out
	}
	raw, err := tallyPost(voucherCollectionXML(day, day))
	if err != nil {
		out["error"] = firstChars(err.Error(), 160)
		return out
	}
	out["bytes"] = len(raw)
	clean, _ := sanitizeXML(raw)
	if m := strings.TrimSpace(tagVal(clean, "LINEERROR")); m != "" {
		out["tally_said"] = firstChars(m, 160)
	}
	lr := looseVouchers(clean)
	out["vouchers"] = len(lr.Records)
	withLed, withItems, withUdf := 0, 0, 0
	for _, r := range lr.Records {
		if strings.TrimSpace(r["_ledgers"]) != "" {
			withLed++
		}
		if strings.TrimSpace(r["_items"]) != "" {
			withItems++
		}
		if strings.TrimSpace(r["_udf"]) != "" {
			withUdf++
		}
	}
	out["with_ledger_lines"] = withLed
	out["with_items"] = withItems
	out["with_udf"] = withUdf
	if len(lr.Records) == 0 {
		out["note"] = fmt.Sprintf("Tally answered with %d bytes but no voucher blocks.", len(raw))
	}
	return out
}
