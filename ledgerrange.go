package main

// 1.63: ek bank ledger ka opening aur closing, chuni hui tareekhon ke liye,
// Tally se. Jo Tally nahi deta, wo khaali rehta hai - apne jod se bhara nahi
// jaata, kyunki zero se shuru hone wala running balance galat number hota hai.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type rangeBal struct {
	OK      bool    `json:"ok"`
	Opening float64 `json:"opening,omitempty"`
	Closing float64 `json:"closing,omitempty"`
	Name    string  `json:"name,omitempty"`
	Note    string  `json:"note,omitempty"`
	Source  string  `json:"source,omitempty"`
}

var (
	RANGE_BAL_CACHE = map[string]rangeBal{}
	RANGE_BAL_MU    sync.Mutex
)

// ledgerRangeRequest: proven collection "List of Ledgers", sirf tareekhein
// saath me - koi naya collection naam nahi, koi TDL nahi.
func ledgerRangeRequest(from, to string) string {
	sv := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if CUR_COMPANY != "" {
		sv += "<SVCURRENTCOMPANY>" + xesc(CUR_COMPANY) + "</SVCURRENTCOMPANY>"
	}
	if to != "" {
		sv += `<SVCURRENTDATE TYPE="Date">` + xesc(tallyDate(to)) + `</SVCURRENTDATE>`
	}
	if from != "" {
		sv += `<SVFROMDATE TYPE="Date">` + xesc(tallyDate(from)) + `</SVFROMDATE>`
	}
	if to != "" {
		sv += `<SVTODATE TYPE="Date">` + xesc(tallyDate(to)) + `</SVTODATE>`
	}
	sv += "</STATICVARIABLES>"
	return `<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Collection</TYPE><ID>List of Ledgers</ID></HEADER>
<BODY><DESC>` + sv + `</DESC></BODY>
</ENVELOPE>`
}

// ledgerBlockOf: jawab me is ledger ka block. Naam exact match pehle, phir
// bina case ka.
func ledgerBlockOf(xml, name string) string {
	want := strings.ToLower(strings.TrimSpace(name))
	if want == "" {
		return ""
	}
	for _, blk := range tagBlocks(xml, "LEDGER") {
		n := strings.ToLower(strings.TrimSpace(attrVal(blk, "NAME")))
		if n == "" {
			n = strings.ToLower(strings.TrimSpace(stripTags(tagVal(blk, "NAME"))))
		}
		if n == want {
			return blk
		}
	}
	return ""
}

func ledgerRangeLookup(name, from, to string) rangeBal {
	key := strings.ToLower(strings.TrimSpace(name)) + "|" + from + "|" + to
	RANGE_BAL_MU.Lock()
	if v, ok := RANGE_BAL_CACHE[key]; ok {
		RANGE_BAL_MU.Unlock()
		return v
	}
	RANGE_BAL_MU.Unlock()

	out := rangeBal{Name: name, Source: "Tally, List of Ledgers"}
	resp, err := tallyPostQuiet(ledgerRangeRequest(from, to), "text/xml", 15*time.Second)
	if err != nil {
		out.Note = "Tally did not answer the balance request: " + firstChars(err.Error(), 80)
		return out
	}
	blk := ledgerBlockOf(resp, name)
	if blk == "" {
		out.Note = "Tally sent no ledger block for " + name
		return out
	}
	op, okOp := numOf(tagVal(blk, "OPENINGBALANCE"))
	cl, okCl := numOf(tagVal(blk, "CLOSINGBALANCE"))
	if !okOp && !okCl {
		out.Note = "Tally sent this ledger without an opening or closing balance"
		return out
	}
	if okOp {
		out.OK = true
		out.Opening = op
	}
	if okCl {
		out.Closing = cl
	}
	if out.OK {
		RANGE_BAL_MU.Lock()
		RANGE_BAL_CACHE[key] = out
		RANGE_BAL_MU.Unlock()
	}
	return out
}

func ledgerRangeHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))
	if name == "" {
		json.NewEncoder(w).Encode(rangeBal{Note: "no account chosen"})
		return
	}
	if to == "" {
		to = ymdOf(TO_DATE)
	}
	if from == "" {
		from = ymdOf(FROM_DATE)
	}
	from, to = ymdOf(from), ymdOf(to)
	out := ledgerRangeLookup(name, from, to)
	if out.Note == "" && !out.OK {
		out.Note = fmt.Sprintf("Tally sent no opening balance for %s", name)
	}
	json.NewEncoder(w).Encode(out)
}
