package main

// 1.64 (step 1): "Stock Item Vouchers" report - sirf ginti ka jawab.
//
// Rajiv ke Tally me ye report khud khulti hai (Date, Particulars, Vch Type,
// Vch No, Inwards, Outwards, Closing, aur sabse pehle ek Opening Balance row).
// Pehle sirf itna dekhte hain: report jawab deti hai ya nahi, kitne byte, kitni
// rows, aur Opening Balance row aayi ya nahi. Isse aage kuch nahi.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type stockVouchersProbe struct {
	OK        bool     `json:"ok"`
	Bytes     int      `json:"bytes"`
	Rows      int      `json:"rows"`
	HasOpen   bool     `json:"has_opening"`
	Opening   string   `json:"opening,omitempty"`
	FirstRows []string `json:"first_rows,omitempty"`
	Note      string   `json:"note,omitempty"`
	Head      string   `json:"head,omitempty"`
	Item      string   `json:"item,omitempty"`
	From      string   `json:"from,omitempty"`
	To        string   `json:"to,omitempty"`
}

func stockVouchersRequest(item, from, to string) string {
	sv := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if CUR_COMPANY != "" {
		sv += "<SVCURRENTCOMPANY>" + xesc(CUR_COMPANY) + "</SVCURRENTCOMPANY>"
	}
	if from != "" {
		sv += `<SVFROMDATE TYPE="Date">` + xesc(tallyDate(ymdOf(from))) + `</SVFROMDATE>`
	}
	if to != "" {
		sv += `<SVTODATE TYPE="Date">` + xesc(tallyDate(ymdOf(to))) + `</SVTODATE>`
	}
	sv += "</STATICVARIABLES>"
	desc := sv
	if strings.TrimSpace(item) != "" {
		desc = `<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>` +
			func() string {
				if CUR_COMPANY != "" {
					return "<SVCURRENTCOMPANY>" + xesc(CUR_COMPANY) + "</SVCURRENTCOMPANY>"
				}
				return ""
			}() +
			func() string {
				if from != "" {
					return `<SVFROMDATE TYPE="Date">` + xesc(tallyDate(ymdOf(from))) + `</SVFROMDATE>`
				}
				return ""
			}() +
			func() string {
				if to != "" {
					return `<SVTODATE TYPE="Date">` + xesc(tallyDate(ymdOf(to))) + `</SVTODATE>`
				}
				return ""
			}() +
			`<SVFILTERS>Stock Item: ` + xesc(item) + `</SVFILTERS></STATICVARIABLES>`
	}
	return `<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Data</TYPE><ID>Stock Item Vouchers</ID></HEADER>
<BODY><DESC>` + desc + `</DESC></BODY>
</ENVELOPE>`
}

func runStockVouchersProbe(item, from, to string) stockVouchersProbe {
	out := stockVouchersProbe{Item: item, From: from, To: to}
	req := stockVouchersRequest(item, from, to)
	resp, err := tallyPostQuiet(req, "text/xml", 20*time.Second)
	if err != nil {
		out.Note = "Tally did not answer: " + firstChars(err.Error(), 120)
		return out
	}
	out.Bytes = len(resp)
	out.Head = firstChars(strings.TrimSpace(resp), 300)
	// Opening Balance row: Tally ise "Opening Balance" naam se bhejta hai.
	if strings.Contains(strings.ToLower(resp), "opening balance") {
		out.HasOpen = true
	}
	rows := tagBlocks(resp, "DSPACCINFO")
	if len(rows) == 0 {
		rows = tagBlocks(resp, "VOUCHER")
	}
	out.Rows = len(rows)
	for i, blk := range rows {
		if i >= 4 {
			break
		}
		txt := strings.Join(strings.Fields(stripTags(blk)), " ")
		out.FirstRows = append(out.FirstRows, firstChars(txt, 160))
		if out.Opening == "" && strings.Contains(strings.ToLower(txt), "opening balance") {
			out.Opening = firstChars(txt, 160)
		}
	}
	out.OK = out.Rows > 0
	if !out.OK {
		out.Note = "Tally answered, but no rows came back"
	}
	return out
}

func stockVouchersHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	item := strings.TrimSpace(r.URL.Query().Get("item"))
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if item == "" {
		json.NewEncoder(w).Encode(stockVouchersProbe{Note: "no item chosen"})
		return
	}
	json.NewEncoder(w).Encode(runStockVouchersProbe(item, from, to))
}

var _ = fmt.Sprintf
