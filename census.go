package main

import (
	"regexp"
	"sort"
	"strings"
	"sync"
)

// linesCensus: pichhle sync me Tally ne jo bheja, uska sirf naap.
// Naam aur ginti - koi rakam nahi, kuch bahar nahi jaata.

type typeCensus struct {
	Type     string `json:"type"`
	Vouchers int    `json:"vouchers"`
	WithLed  int    `json:"with_ledger_entries"`
	WithInv  int    `json:"with_item_entries"`
	Neither  int    `json:"with_neither"`
}

type tagSeen struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

var censusMu sync.Mutex
var censusByType = map[string]*typeCensus{}
var censusTagCount = map[string]int{}
var censusUDF = map[string]int{} // UDF naam -> kitne vouchers par mila
var censusVMeterVouchers int     // jitne vouchers par koi VMeter entry mili
var censusVMeterEntries int      // kul VMeter entries
var censusTotal int

func resetLinesCensus() {
	censusMu.Lock()
	censusByType = map[string]*typeCensus{}
	censusTagCount = map[string]int{}
	censusUDF = map[string]int{}
	censusVMeterVouchers = 0
	censusVMeterEntries = 0
	censusTotal = 0
	censusMu.Unlock()
}

// censusTagRe: poora opening tag, attribute ke saath, jaisa likha gaya hai.
var censusTagRe = regexp.MustCompile(`<([A-Za-z][A-Za-z0-9_.:]*)((?:\s[^<>]*)?)>`)

var censusFamily = map[string]bool{
	"AMOUNT": true, "RATE": true, "BILLEDQTY": true, "ACTUALQTY": true,
	"STOCKITEMNAME": true, "GODOWNNAME": true, "HSNCODE": true, "GSTTAXRATE": true,
	"DESCRIPTION": true, "LEDGERNAME": true, "ISDEEMEDPOSITIVE": true,
	"ALTRATE": true, "BILLEDRATE": true, "BASICRATEOFEXCISE": true, "BATCHNAME": true,
}

// censusBlock: ek voucher block ka naap.
func censusBlock(vtype, block string) {
	if vtype == "" {
		vtype = "(no type)"
	}
	hasLed := reLedgerEntryOpen.MatchString(block)
	hasInv := reInvEntryOpen.MatchString(block)
	censusMu.Lock()
	defer censusMu.Unlock()
	c := censusByType[vtype]
	if c == nil {
		c = &typeCensus{Type: vtype}
		censusByType[vtype] = c
	}
	c.Vouchers++
	censusTotal++
	if hasLed {
		c.WithLed++
	}
	if hasInv {
		c.WithInv++
	}
	if !hasLed && !hasInv {
		c.Neither++
	}
	// UDF ke naam, aur VMeter (bori ka vajan) ka alag hisaab.
	udfNames := map[string]bool{}
	vmEntries := 0
	for _, m := range reUDFTag.FindAllStringSubmatch(block, -1) {
		name := strings.ToUpper(strings.TrimSpace(m[1]))
		if name == "" {
			continue
		}
		udfNames[name] = true
		if name == "VMETER" && strings.TrimSpace(m[2]) != "" {
			vmEntries++
		}
	}
	for n := range udfNames {
		censusUDF[n]++
	}
	if vmEntries > 0 {
		censusVMeterVouchers++
		censusVMeterEntries += vmEntries
	}
	for _, m := range censusTagRe.FindAllStringSubmatch(block, -1) {
		name := strings.ToUpper(m[1])
		if !censusFamily[name] && !strings.HasPrefix(name, "UDF:") {
			continue
		}
		if len(censusTagCount) > 60 {
			if _, ok := censusTagCount[m[0]]; !ok {
				continue
			}
		}
		censusTagCount[m[0]]++
	}
}

type censusReport struct {
	Total          int          `json:"vouchers_seen"`
	VMeterVouchers int          `json:"vmeter_vouchers"`
	VMeterEntries  int          `json:"vmeter_entries"`
	UDF            []tagSeen    `json:"udf_names"`
	Types          []typeCensus `json:"by_type"`
	Tags           []tagSeen    `json:"tags"`
	Note           string       `json:"note"`
	Synced         string       `json:"synced_at,omitempty"`
}

func linesCensusReport() censusReport {
	censusMu.Lock()
	defer censusMu.Unlock()
	rep := censusReport{Total: censusTotal, VMeterVouchers: censusVMeterVouchers, VMeterEntries: censusVMeterEntries}
	for n, c := range censusUDF {
		rep.UDF = append(rep.UDF, tagSeen{n, c})
	}
	sort.Slice(rep.UDF, func(i, j int) bool { return rep.UDF[i].Count > rep.UDF[j].Count })
	for _, c := range censusByType {
		rep.Types = append(rep.Types, *c)
	}
	sort.Slice(rep.Types, func(i, j int) bool { return rep.Types[i].Vouchers > rep.Types[j].Vouchers })
	for t, n := range censusTagCount {
		rep.Tags = append(rep.Tags, tagSeen{t, n})
	}
	sort.Slice(rep.Tags, func(i, j int) bool { return rep.Tags[i].Count > rep.Tags[j].Count })
	rep.Note = "Tag names and counts only. No amounts, and nothing leaves this PC."
	return rep
}

// ---- company reply ka naap, aur GSTIN padhna ----

var companyTagsMu sync.Mutex
var companyTagCount = map[string]int{}

func censusCompanyReply(reply string) {
	companyTagsMu.Lock()
	defer companyTagsMu.Unlock()
	for _, m := range censusTagRe.FindAllStringSubmatch(reply, -1) {
		companyTagCount[strings.ToUpper(m[1])]++
	}
}

func companyTagList() []tagSeen {
	companyTagsMu.Lock()
	defer companyTagsMu.Unlock()
	var out []tagSeen
	for t, n := range companyTagCount {
		out = append(out, tagSeen{t, n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

// GSTIN ka shape: 2 digit, 5 letters, 4 digit, 1 letter, 1 alnum, 1 digit, 1 letter.
var reGSTIN = regexp.MustCompile(`\b[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][0-9A-Z][0-9][A-Z]\b`)

// companyGSTINFrom: Tally ke company reply me GSTIN kis tag me aaya, ye dekhta hai.
// Sirf padhta hai; kuch banata nahi.
func companyGSTINFrom(reply string) string {
	cands := []string{"GSTIN", "COMPANYGSTIN", "PARTYGSTIN", "GSTREGISTRATIONNUMBER",
		"GSTINUIN", "TIN", "SALESTAXNUMBER", "REGISTRATIONNUMBER"}
	for _, t := range cands {
		if v := tagVal(reply, t); v != "" {
			if m := reGSTIN.FindString(strings.ToUpper(strings.ReplaceAll(v, " ", ""))); m != "" {
				return m
			}
		}
	}
	// Aakhri rasta: poore reply me GSTIN jaisa koi number hai kya.
	if m := reGSTIN.FindString(strings.ToUpper(reply)); m != "" {
		return m
	}
	return ""
}
