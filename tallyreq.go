package main

// tallyreq.go - Tally ko bhejne wale request banane ke helpers.
// Har request me company ka naam aur period saaf-saaf bhejte hain,
// taake Tally ko andaza na lagana pade.

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

var (
	CUR_COMPANY = "" // Tally me khuli company ka naam
	// Company GSTIN: Tally se aaya to yahan, warna khaali. Jo user haath se
	// daalta hai wo settings me rehta hai, isme nahi.
	CUR_GSTIN            = ""
	CUR_GSTIN_FROM_TALLY = false
	PERIOD_FROM          = "" // company ka period (company collection ke jawab se)
	PERIOD_TO            = ""
	PERIOD_SOURCE        = ""         // period kahan se aaya: company / FY guess / app me chuna
	COMPANY_LIST         = []string{} // Tally ne jo companies batayi hain
	FROM_DATE            = ""         // yyyymmdd
	TO_DATE              = ""         // yyyymmdd
)

func todayTally() string {
	return time.Now().Format("20060102")
}

// STATICVARIABLES block: format + company + period
func svBlock() string {
	s := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if CUR_COMPANY != "" {
		s += "<SVCURRENTCOMPANY>" + xesc(CUR_COMPANY) + "</SVCURRENTCOMPANY>"
	}
	f, tt := FROM_DATE, TO_DATE
	if WALK_FROM != "" {
		f, tt = WALK_FROM, WALK_TO
	}
	if f != "" {
		s += "<SVFROMDATE TYPE=\"Date\">" + f + "</SVFROMDATE>"
	}
	if tt != "" {
		s += "<SVTODATE TYPE=\"Date\">" + tt + "</SVTODATE>"
	}
	s += "</STATICVARIABLES>"
	return s
}

// Custom TDL report (collection ke saath) - detail wala export
func customTDLRequest(report, coll, typ string, fields []Field) string {
	var defs, names string
	for i, f := range fields {
		fn := fmt.Sprintf("F%d", i)
		if i > 0 {
			names += ","
		}
		names += fn
		defs += fmt.Sprintf(`<FIELD NAME="%s"><SET>%s</SET><XMLTAG>%s</XMLTAG></FIELD>`, fn, xesc(f.Set), f.Tag)
	}
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export Data</TALLYREQUEST></HEADER>
<BODY><EXPORTDATA><REQUESTDESC>
<REPORTNAME>%s</REPORTNAME>
%s
<TDL><TDLMESSAGE>
<REPORT NAME="%s"><FORMS>MyForm</FORMS></REPORT>
<FORM NAME="MyForm"><PARTS>MyPart</PARTS></FORM>
<PART NAME="MyPart"><LINES>MyLine</LINES><REPEAT>MyLine : %s</REPEAT><SCROLLED>Vertical</SCROLLED></PART>
<LINE NAME="MyLine"><FIELDS>%s</FIELDS></LINE>
%s
<COLLECTION NAME="%s"><TYPE>%s</TYPE></COLLECTION>
</TDLMESSAGE></TDL>
</REQUESTDESC></EXPORTDATA></BODY>
</ENVELOPE>`, report, svBlock(), report, coll, names, defs, coll, typ)
}

// Tally ki apni built-in report (TDL likhne ki zaroorat nahi) - fallback
func builtinRequest(report string) string {
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export Data</TALLYREQUEST></HEADER>
<BODY><EXPORTDATA><REQUESTDESC>
<REPORTNAME>%s</REPORTNAME>
%s
</REQUESTDESC></EXPORTDATA></BODY>
</ENVELOPE>`, report, svBlock())
}

// Tally ka documented "collection export": REPORTNAME = collection ka naam,
// COLLECTION me TYPE + NATIVEMETHOD. Ye TallyPrime pe sabse seedha tareeka hai.
func collectionRequest(name, typ string, methods []string) string {
	var nm string
	for _, m := range methods {
		nm += "<NATIVEMETHOD>" + m + "</NATIVEMETHOD>"
	}
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export Data</TALLYREQUEST></HEADER>
<BODY><EXPORTDATA><REQUESTDESC>
<REPORTNAME>%s</REPORTNAME>
%s
<TDL><TDLMESSAGE>
<COLLECTION NAME="%s"><TYPE>%s</TYPE>%s</COLLECTION>
</TDLMESSAGE></TDL>
</REQUESTDESC></EXPORTDATA></BODY>
</ENVELOPE>`, name, svBlock(), name, typ, nm)
}

// Tally ka "Data export": Header me TYPE + ID (jaise "Company Collection").
// Ye sabse purana aur sabse zyada chalta-firta tareeka hai, kyunki
// isme REPORTNAME dhundhna nahi padta.
func dataExport(id, typ string) string {
	if typ == "" {
		typ = "Data"
	}
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>%s</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s</DESC></BODY>
</ENVELOPE>`, typ, xesc(id), svBlock())
}

// STATICVARIABLES + extra tags (jaise ACCOUNTTYPE)
func svBlockExtra(extra string) string {
	s := svBlock()
	if extra == "" {
		return s
	}
	return strings.Replace(s, "</STATICVARIABLES>", extra+"</STATICVARIABLES>", 1)
}

// TallyPrime ka standard collection export:
//
//	TALLYREQUEST=Export + TYPE=Collection + ID=<collection ka naam>,
//	aur COLLECTION usi request ke TDL me define hota hai (DESC ke andar).
//
// Asli Tally "Company Collection" jaisa Data ID report samajh kar
// "Could not find Report" deta hai - isliye yahi shape pehle bhejte hain.
func collExport(name, typ, fetch string) string {
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Collection</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s
<TDL><TDLMESSAGE>
<COLLECTION NAME="%s" ISMODIFY="No"><TYPE>%s</TYPE><FETCH>%s</FETCH></COLLECTION>
</TDLMESSAGE></TDL>
</DESC></BODY>
</ENVELOPE>`, xesc(name), svBlock(), xesc(name), typ, xesc(fetch))
}

// Wahi cheez, par TDL BODY ke andar (DESC ke bahar). Kuch versions
// sirf isi jagah se TDL padhte hain.
func collExportBody(name, typ, fetch string) string {
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Collection</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s</DESC>
<TDL><TDLMESSAGE>
<COLLECTION NAME="%s" ISMODIFY="No"><TYPE>%s</TYPE><FETCH>%s</FETCH></COLLECTION>
</TDLMESSAGE></TDL>
</BODY>
</ENVELOPE>`, xesc(name), svBlock(), xesc(name), typ, xesc(fetch))
}

// Tally me PEHLE SE maujood collection (koi custom TDL nahi):
// TYPE=Collection + ID=List of Companies / List of Ledgers ...
// Tally ise apne aap pehchanta hai, isliye "could not find description"
// wala popup nahi aata.
func builtinColl(id string) string {
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Collection</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s</DESC></BODY>
</ENVELOPE>`, xesc(id), svBlock())
}

// Ye collection naam Tally me built-in hain (validation ke liye)
var builtinCollections = map[string]bool{
	"list of companies":        true,
	"list of ledgers":          true,
	"list of vouchers":         true,
	"list of stock items":      true,
	"list of accounts":         true,
	"list of groups":           true,
	"list of bills receivable": true,
	"list of bills payable":    true,
	"ledger vouchers":          true,
	"voucher register":         true,
	"day book":                 true,
	"list of ledger entries":   true,
}

// TDL Reference Manual ka official "remote compliant" shape:
// TALLYREQUEST=EXPORT, TYPE=COLLECTION, ID=<collection>, aur COLLECTION ke
// andar NATIVEMETHOD list (FETCH ki jagah).
func collExportNative(name, typ string, methods []string) string {
	var nm string
	for _, m := range methods {
		nm += "<NATIVEMETHOD>" + xesc(m) + "</NATIVEMETHOD>"
	}
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>EXPORT</TALLYREQUEST><TYPE>COLLECTION</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s
<TDL><TDLMESSAGE>
<COLLECTION NAME="%s" ISMODIFY="No"><TYPE>%s</TYPE>%s</COLLECTION>
</TDLMESSAGE></TDL>
</DESC></BODY>
</ENVELOPE>`, xesc(name), svBlock(), xesc(name), typ, nm)
}

// Tally ki DEFAULT collection ko alter karna (jaise "List of Ledgers").
// Official docs isi tarah dikhate hain: COLLECTION NAME = default naam,
// ISMODIFY="Yes", phir FETCH.
func collExportModify(name, typ, fetch string) string {
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Collection</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s
<TDL><TDLMESSAGE>
<COLLECTION NAME="%s" ISMODIFY="Yes"><TYPE>%s</TYPE><FETCH>%s</FETCH></COLLECTION>
</TDLMESSAGE></TDL>
</DESC></BODY>
</ENVELOPE>`, xesc(name), svBlock(), xesc(name), typ, xesc(fetch))
}

// Wahi collection, par TALLYREQUEST "Export Data" ke saath. Kuch Tally
// versions sirf isi ko collection samajhte hain.
func collExportExportData(name, typ, fetch string) string {
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export Data</TALLYREQUEST><TYPE>Collection</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s
<TDL><TDLMESSAGE>
<COLLECTION NAME="%s" ISMODIFY="No"><TYPE>%s</TYPE><FETCH>%s</FETCH></COLLECTION>
</TDLMESSAGE></TDL>
</DESC></BODY>
</ENVELOPE>`, xesc(name), svBlock(), xesc(name), typ, xesc(fetch))
}

// Tally ki ASLI report (jo Tally me maujood hai) - "Export Data" + REPORTNAME.
// reportExport: Tally ke jo envelope uski machine par chalta hai (company
// collection) usi ka dhaancha - HEADER me TALLYREQUEST=Export, aur BODY/DESC
// me sirf description block badalta hai (REPORTNAME + static variables).
// "Export Data" wala do-shabd type uski TallyPrime "Unknown Request" deta hai.
// reportExportData: bilkul wahi header jo company collection me chalta hai
// (TALLYREQUEST=Export + TYPE + ID), bas TYPE=Data aur ID=report ka naam.
// TallyPrime ne isi header par pehle "Could not find Report" jaisa asli
// jawab diya tha, "Unknown Request" nahi.
func reportExportData(report, extraSV string) string {
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Data</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s</DESC></BODY>
</ENVELOPE>`, xesc(report), svBlockExtra(extraSV))
}

// reportExportDataID: TallyPrime ka documented report export - TALLYREQUEST
// "Export Data" (do shabd) ke saath header me TYPE=Data aur ID=<report ka naam>,
// BODY/DESC me static variables. Yeh combination ab tak wire par nahi gayi thi.
func reportExportDataID(report, extraSV string) string {
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export Data</TALLYREQUEST><TYPE>Data</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s</DESC></BODY>
</ENVELOPE>`, xesc(report), svBlockExtra(extraSV))
}

// reportDoc: Tally ke apne Sample XML wala documented shape. Report ka ID
// alag diya jaata hai, kyunki sample me "DayBook" (ek shabd) hai.
func reportDoc(id string, withDates bool) string {
	sv := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if CUR_COMPANY != "" {
		sv += "<SVCURRENTCOMPANY>" + xesc(CUR_COMPANY) + "</SVCURRENTCOMPANY>"
	}
	if withDates {
		if FROM_DATE != "" {
			sv += "<SVFROMDATE>" + FROM_DATE + "</SVFROMDATE>"
		}
		if TO_DATE != "" {
			sv += "<SVTODATE>" + TO_DATE + "</SVTODATE>"
		}
	}
	sv += "</STATICVARIABLES>"
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Data</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s</DESC></BODY>
</ENVELOPE>`, xesc(id), sv)
}

// WALK_FROM/WALK_TO: mahine-dar-mahine walk ke liye (khaali = FROM_DATE/TO_DATE).
var WALK_FROM, WALK_TO string

// tallyDate: 20260401 -> 1-Apr-2026 (Tally ka Date type isi ko padhta hai).
func tallyDate(ymd string) string {
	if len(ymd) != 8 {
		return ymd
	}
	months := []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	mo := 0
	fmt.Sscanf(ymd[4:6], "%d", &mo)
	if mo < 1 || mo > 12 {
		return ymd
	}
	day := 0
	fmt.Sscanf(ymd[6:8], "%d", &day)
	return fmt.Sprintf("%d-%s-%s", day, months[mo-1], ymd[0:4])
}

// reportDocDates: ID + dates, teen tarah se. mode:
//
//	"type-text" -> TYPE="Date", 1-Apr-2026
//	"type-ymd"  -> TYPE="Date", 20260401
//	"plain-ymd" -> koi TYPE nahi, 20260401
func reportDocDates(id, from, to, mode string) string {
	if WALK_FROM != "" {
		from, to = WALK_FROM, WALK_TO
	}
	sv := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if CUR_COMPANY != "" {
		sv += "<SVCURRENTCOMPANY>" + xesc(CUR_COMPANY) + "</SVCURRENTCOMPANY>"
	}
	switch mode {
	case "type-text":
		sv += `<SVFROMDATE TYPE="Date">` + xesc(tallyDate(from)) + `</SVFROMDATE>`
		sv += `<SVTODATE TYPE="Date">` + xesc(tallyDate(to)) + `</SVTODATE>`
	case "type-ymd":
		sv += `<SVFROMDATE TYPE="Date">` + xesc(from) + `</SVFROMDATE>`
		sv += `<SVTODATE TYPE="Date">` + xesc(to) + `</SVTODATE>`
	default:
		sv += "<SVFROMDATE>" + xesc(from) + "</SVFROMDATE>"
		sv += "<SVTODATE>" + xesc(to) + "</SVTODATE>"
	}
	sv += "</STATICVARIABLES>"
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Data</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s</DESC></BODY>
</ENVELOPE>`, xesc(id), sv)
}

// reportExportNoDates: documented shape, lekin date variables bina bheje -
// report apne default period par chalti hai.
func reportExportNoDates(report string) string {
	sv := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if CUR_COMPANY != "" {
		sv += "<SVCURRENTCOMPANY>" + xesc(CUR_COMPANY) + "</SVCURRENTCOMPANY>"
	}
	sv += "</STATICVARIABLES>"
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Data</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s</DESC></BODY>
</ENVELOPE>`, xesc(report), sv)
}

// reportExportPlainDates: wahi shape, dates bina TYPE attribute ke (plain).
func reportExportPlainDates(report string) string {
	sv := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if CUR_COMPANY != "" {
		sv += "<SVCURRENTCOMPANY>" + xesc(CUR_COMPANY) + "</SVCURRENTCOMPANY>"
	}
	if FROM_DATE != "" {
		sv += "<SVFROMDATE>" + FROM_DATE + "</SVFROMDATE>"
	}
	if TO_DATE != "" {
		sv += "<SVTODATE>" + TO_DATE + "</SVTODATE>"
	}
	sv += "</STATICVARIABLES>"
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Data</TYPE><ID>%s</ID></HEADER>
<BODY><DESC>%s</DESC></BODY>
</ENVELOPE>`, xesc(report), sv)
}

// reportExportClassic: TDL reference wala classic form - do-shabd request type
// aur EXPORTDATA/REQUESTDESC blocks.
// reportExportClassicPlain: wahi documented report shape, lekin dates bina
// TYPE="Date" ke - kuch builds plain value hi maante hain.
func reportExportClassicPlain(report string) string {
	f, tt := FROM_DATE, TO_DATE
	if WALK_FROM != "" {
		f, tt = WALK_FROM, WALK_TO
	}
	sv := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if CUR_COMPANY != "" {
		sv += "<SVCURRENTCOMPANY>" + xesc(CUR_COMPANY) + "</SVCURRENTCOMPANY>"
	}
	if f != "" {
		sv += "<SVFROMDATE>" + f + "</SVFROMDATE>"
	}
	if tt != "" {
		sv += "<SVTODATE>" + tt + "</SVTODATE>"
	}
	sv += "</STATICVARIABLES>"
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export Data</TALLYREQUEST></HEADER>
<BODY><EXPORTDATA><REQUESTDESC>
<REPORTNAME>%s</REPORTNAME>
%s
</REQUESTDESC></EXPORTDATA></BODY>
</ENVELOPE>`, xesc(report), sv)
}

func reportExportClassic(report, extraSV string) string {
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export Data</TALLYREQUEST></HEADER>
<BODY><EXPORTDATA><REQUESTDESC>
<REPORTNAME>%s</REPORTNAME>
%s
</REQUESTDESC></EXPORTDATA></BODY>
</ENVELOPE>`, xesc(report), svBlockExtra(extraSV))
}

// reportExportDesc: company collection jaisa envelope, sirf DESC block.
func reportExportDesc(report, extraSV string) string {
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST></HEADER>
<BODY><DESC><REPORTNAME>%s</REPORTNAME>%s</DESC></BODY>
</ENVELOPE>`, xesc(report), svBlockExtra(extraSV))
}

func reportExport(report, extraSV string) string {
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST></HEADER>
<BODY><DESC><REPORTNAME>%s</REPORTNAME>%s</DESC></BODY>
</ENVELOPE>`, xesc(report), svBlockExtra(extraSV))
}

type reqVariant struct {
	Name string
	XML  string
}

// Kai tareeke try karo; jo pehla asli rows de, wahi use karo.
func fetchData(label string, need []string, variants []reqVariant, verbose bool) ([]map[string]string, error) {
	var lastErr error
	for i, v := range shapeOrder(label, variants) {
		if isOffline() {
			return nil, errors.New(T(msgClosed))
		}
		if i > 0 {
			time.Sleep(150 * time.Millisecond)
		}
		rows, si, _, err := requestRows(label+"-"+v.Name, v.XML, need, false)
		if err != nil {
			lastErr = err
			if verbose {
				sayf("  [%s/%s] FAIL: %v\n", label, v.Name, err)
			}
			continue
		}
		if len(rows) > 0 {
			noteShape(label, v.Name)
			if i > 0 && verbose {
				sayf("  [%s] shape %q returned %d rows\n", label, v.Name, len(rows))
			}
			return rows, nil
		}
		if verbose {
			sayf("  [%s/%s] 0 rows (status=%q errors=%q)\n", label, v.Name, si.Status, si.Errors)
			if si.Message != "" {
				sayf("      Tally ne kaha: %s\n", si.Message)
			}
		}
	}
	return nil, lastErr
}

// Company dhundhna: kai shapes try karte hain. Jo pehla kaam kare wahi.
// Na mile to error nahi dete - aage ka kaam chalta rehta hai (Tally khud
// khuli hui company ka data deta hai).
func detectCompany(verbose bool) (string, error) {
	// Sirf Tally ke apne (built-in) report/collection naam. Koi inline TDL nahi,
	// warna Tally me "Error in TDL" popup aa jata hai aur port band ho jata hai.
	probes := companyShapes()
	var lastMsg string
	budgetStart := time.Now()
	for _, pr := range probes {
		if time.Since(budgetStart) > 15*time.Second {
			break
		}
		rows, si, raw, err := requestRows("companies-"+pr.Name, pr.XML, []string{"name", "companyname"}, false)
		if err != nil {
			lastMsg = err.Error()
			if verbose {
				sayf("    [%s] fail: %v\n", pr.Name, err)
			}
			continue
		}
		if len(rows) == 0 {
			if si.Message != "" {
				lastMsg = si.Message
			}
			if verbose {
				sayf("    [%s] 0 rows (status=%q errors=%q)\n", pr.Name, si.Status, si.Errors)
			}
			// Rows khaali hone ka matlab ye nahi ki Tally ne naam nahi bheja:
			// usi jawab me <COMPANY NAME="..."> ho sakta hai. 1.52 se usi ko use karte hain.
			if n := firstCompanyInRaw(raw); n != "" {
				if f, tt := parsePeriod(raw); f != "" {
					PERIOD_FROM, PERIOD_TO = f, tt
				}
				censusCompanyReply(raw)
				if g := companyGSTINFrom(raw); g != "" {
					CUR_GSTIN = g
					CUR_GSTIN_FROM_TALLY = true
				}
				CUR_COMPANY = n
				return n, nil
			}
			continue
		}
		// Company ka period aur saari company ke naam isi jawab me aate hain.
		if f, tt := parsePeriod(raw); f != "" {
			PERIOD_FROM, PERIOD_TO = f, tt
		}
		// raw ek file ka path hai (saveRaw), XML nahi - isliye file padh kar
		// naam nikalte hain, warna COMPANY_LIST khaali reh jaati hai.
		if b, rerr := os.ReadFile(raw); rerr == nil {
			if names := companyNames(string(b)); len(names) > 0 {
				COMPANY_LIST = names
			}
		}
		// Company ka GSTIN: Tally ke apne reply me ho to lo, warna khaali chhodo.
		// Kabhi bana kar nahi rakhte.
		censusCompanyReply(raw)
		if g := companyGSTINFrom(raw); g != "" {
			CUR_GSTIN = g
			CUR_GSTIN_FROM_TALLY = true
		}
		for _, r := range rows {
			for _, k := range []string{"name", "companyname"} {
				if v := strings.TrimSpace(r[k]); v != "" {
					CUR_COMPANY = v
					return v, nil
				}
			}
		}
		// Rows me naam ka field nahi tha, par isi jawab se company ke naam
		// nikal chuke hain (COMPANY_LIST). Use phenko mat - wahi asli naam hai.
		if len(COMPANY_LIST) > 0 {
			CUR_COMPANY = COMPANY_LIST[0]
			return COMPANY_LIST[0], nil
		}
	}
	return "", fmt.Errorf("%s", lastMsg)
}

// firstCompanyInRaw: Tally ke saved jawab (file ka path) me pehla company naam.
// 1.52: rows khaali hon tab bhi naam milta rahe.
func firstCompanyInRaw(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	b, err := os.ReadFile(raw)
	if err != nil {
		return ""
	}
	names := companyNames(string(b))
	if len(names) == 0 {
		return ""
	}
	if len(COMPANY_LIST) == 0 {
		COMPANY_LIST = names
	}
	return names[0]
}
