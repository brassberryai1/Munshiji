package main

// 1.66: Tally ka apna Broker Report - brokerage wahin se, apne hisaab se nahi.
//
// Rajiv ke Tally me ye report "Broker Report (In Developer Mode)" ke naam se
// khulti hai, columns: S.No, Date, Party Name, Vch No., Broker, Brokerage,
// Outstanding, Vch Type, Amount. Isliye ab sirf ek check bhejte hain jo sach
// batata hai: report aayi ya nahi, kitne byte, kitni rows, aur pehli rows.
// Kuch jod kar nahi dikhaya jaata.

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type brokerReportProbe struct {
	OK     bool     `json:"ok"`
	Bytes  int      `json:"bytes"`
	Rows   int      `json:"rows"`
	Note   string   `json:"note,omitempty"`
	Head   string   `json:"head,omitempty"`
	First  []string `json:"first_rows,omitempty"`
	From   string   `json:"from,omitempty"`
	To     string   `json:"to,omitempty"`
	Report string   `json:"report,omitempty"`
}

func brokerReportRequest(from, to string) string {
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
	return `<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Data</TYPE><ID>SmReport</ID></HEADER>
<BODY><DESC>` + sv + `</DESC></BODY>
</ENVELOPE>`
}

func runBrokerReportProbe(from, to string) brokerReportProbe {
	out := brokerReportProbe{From: from, To: to, Report: "SmReport (Broker Report)"}
	resp, err := tallyPostQuiet(brokerReportRequest(from, to), "text/xml", 20*time.Second)
	if err != nil {
		out.Note = "Tally did not answer: " + firstChars(err.Error(), 120)
		return out
	}
	out.Bytes = len(resp)
	out.Head = firstChars(strings.TrimSpace(resp), 300)
	rows := tagBlocks(resp, "DSPACCINFO")
	if len(rows) == 0 {
		rows = tagBlocks(resp, "VOUCHER")
	}
	out.Rows = len(rows)
	for i, blk := range rows {
		if i >= 5 {
			break
		}
		out.First = append(out.First, firstChars(strings.Join(strings.Fields(stripTags(blk)), " "), 200))
	}
	out.OK = out.Rows > 0
	if !out.OK {
		out.Note = "Tally answered, but the report came back with no rows"
	}
	return out
}

func brokerReportHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if from == "" {
		from = ymdOf(FROM_DATE)
	}
	if to == "" {
		to = ymdOf(TO_DATE)
	}
	json.NewEncoder(w).Encode(runBrokerReportProbe(from, to))
}
