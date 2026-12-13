//go:build write

package main

// Munshiji ka Tally-write raasta (1.50).
//
// Do darwaze hain, dono ek hi rails se hokar jaate hain:
//   - Button: PC par card dekhta hai, phir "Write this into Tally" dabata hai.
//   - Automatic: phone se entry aayi, PC ne khud likh di (Settings me band/on,
//     default band).
//
// Rails (har write par, dono raaste me):
//   - sirf Receipt aur Payment; sales/purchase/stock kabhi nahi
//   - company jo Tally me khuli hai wahi honi chahiye jo sync hui thi
//   - party ledger aur contra ledger Tally me pehle se hone chahiye; master nahi banta
//   - voucher type company ke data me pehle se dikha hona chahiye
//   - tareekh company ke period ke andar
//   - ek entry ek hi baar: entry id ki ledger, aur date+party+amount ka check
//   - timeout par Day Book padho, phir socho - andha retry kabhi nahi
//
// Jo cheez yahan verify nahi ho sakti (Rajiv ki machine ke bina): Tally write
// request sweekar karta hai ya nahi, aur write par koi dialog aata hai ya nahi.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const writeLedgerFile = "written-vouchers.json"

type writtenVoucher struct {
	EntryID   string  `json:"entry_id"`
	VoucherNo string  `json:"voucher_no"`
	Type      string  `json:"type"`
	Date      string  `json:"date"`
	Party     string  `json:"party"`
	Amount    float64 `json:"amount"`
	At        string  `json:"at"`
	Company   string  `json:"company"`
	How       string  `json:"how"`       // button | auto
	Confirmed string  `json:"confirmed"` // tally | daybook
	State     string  `json:"state"`     // unknown (includes in flight), written, absent
	Debit     string  `json:"debit"`
	Credit    string  `json:"credit"`
}

type writeLedgerFileT struct {
	Entries     []writtenVoucher `json:"entries"`
	TestCompany string           `json:"test_company"`
	TestEntry   string           `json:"test_entry"`
}

var writeMu sync.Mutex // ek samay par ek hi write

func writeLedgerPath() string { return filepath.Join(privateDir(), writeLedgerFile) }

func loadWriteLedger() (writeLedgerFileT, error) {
	var w writeLedgerFileT
	raw, err := os.ReadFile(writeLedgerPath())
	if errors.Is(err, os.ErrNotExist) {
		return w, nil
	}
	if err != nil {
		return w, err
	}
	if err = json.Unmarshal(raw, &w); err != nil {
		return w, err
	}
	if w.Entries == nil {
		return w, fmt.Errorf("writing journal has no entry list")
	}
	return w, nil
}

func saveWriteLedger(w writeLedgerFileT) error {
	if err := os.MkdirAll(privateDir(), 0700); err != nil {
		return err
	}
	if w.Entries == nil {
		w.Entries = []writtenVoucher{}
	}
	raw, err := json.MarshalIndent(w, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(privateDir(), ".write-journal-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	cerr := f.Close()
	if err != nil {
		return err
	}
	if cerr != nil {
		return cerr
	}
	return commitWriteJournal(f.Name(), writeLedgerPath())
}

func (w writeLedgerFileT) find(id string) (int, writtenVoucher) {
	for i := len(w.Entries) - 1; i >= 0; i-- {
		if w.Entries[i].EntryID == id {
			return i, w.Entries[i]
		}
	}
	return -1, writtenVoucher{}
}
func (v writtenVoucher) state() string {
	if v.State == "" {
		return "written"
	}
	return v.State
}
func (w writeLedgerFileT) tested() bool {
	_, v := w.find(w.TestEntry)
	// Auto ka taala sirf Day Book se khulta hai: Rs 1 ka button wala voucher
	// Tally ke apne Day Book me dikha ho.
	return w.TestEntry != "" && v.state() == "written" && v.Confirmed == "daybook" && v.Amount == 1 && v.How == "test" && v.Company == w.TestCompany && savedCompanyName() == w.TestCompany
}
func alreadyWritten(entryID string) (writtenVoucher, bool) {
	w, err := loadWriteLedger()
	if err != nil {
		return writtenVoucher{}, false
	}
	i, v := w.find(entryID)
	return v, i >= 0 && v.state() == "written"
}

// ---------- switches ----------

func writeSwitches() (button, auto bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.settings.WriteButton, st.settings.WriteAuto
}

type writeSettingsBody struct {
	Button bool `json:"button"`
	Auto   bool `json:"auto"`
}

func writeSettingsHandler(w http.ResponseWriter, r *http.Request) {
	var b writeSettingsBody
	if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&b) != nil {
		http.Error(w, "Expected write settings", 400)
		return
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	led, err := loadWriteLedger()
	if b.Auto && (err != nil || !led.tested()) {
		writeJSON(w, map[string]interface{}{"saved": false, "message": "Run the Rs 1 test first. Tally's own Day Book has to show that voucher before automatic writing can be switched on."})
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.settings
	next.WriteButton = b.Button
	next.WriteAuto = b.Auto
	contents, err := json.MarshalIndent(next, "", "  ")
	if err == nil {
		err = writeFileAtomic(settingsPath(), contents)
	}
	if err != nil {
		writeJSON(w, map[string]interface{}{"saved": false, "message": "Could not save the switches."})
		return
	}
	st.settings = next
	writeJSON(w, map[string]interface{}{"saved": true, "button": b.Button, "auto": b.Auto})
}

func writeStateHandler(w http.ResponseWriter, r *http.Request) {
	button, auto := writeSwitches()
	led, err := loadWriteLedger()
	tested := err == nil && led.tested()
	writeJSON(w, map[string]interface{}{"enabled": true, "button": button && err == nil, "auto": auto && tested, "tested": tested, "journal_ok": err == nil})
}

func writeResolutionHandler(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID      string `json:"id"`
		Action  string `json:"action"`
		Voucher string `json:"voucher"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&b) != nil {
		http.Error(w, "Expected resolution", 400)
		return
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	result := func(ok bool, msg string) { writeJSON(w, map[string]interface{}{"ok": ok, "message": msg}) }
	led, err := loadWriteLedger()
	if err != nil {
		result(false, "The write journal cannot be read.")
		return
	}
	i, rec := led.find(b.ID)
	if i < 0 || rec.Company != savedCompanyName() {
		result(false, "No matching attempt for this company.")
		return
	}
	switch b.Action {
	case "found":
		if rec.state() != "unknown" || strings.TrimSpace(b.Voucher) == "" {
			result(false, "Enter the voucher number you found in Day Book.")
			return
		}
		rec.State = "written"
		rec.Confirmed = "daybook"
		rec.VoucherNo = strings.TrimSpace(b.Voucher)
		led.Entries[i] = rec
	case "absent":
		if rec.state() != "unknown" {
			result(false, "This entry is not awaiting a check.")
			return
		}
		rec.State = "absent"
		rec.Confirmed = "daybook"
		led.Entries[i] = rec
	case "check":
		// Day Book khud dekho. Koi voucher number type nahi karna.
		state, no, msg := settleFromDayBook(rec)
		switch state {
		case "written":
			rec.State = "written"
			rec.Confirmed = "daybook"
			if no != "" {
				rec.VoucherNo = no
			}
		case "absent":
			rec.State = "absent"
			rec.Confirmed = "daybook"
		}
		led.Entries[i] = rec
		if rec.state() == "written" && rec.Amount == 1 && rec.How == "test" {
			led.TestCompany = rec.Company
			led.TestEntry = rec.EntryID
		}
		if err := saveWriteLedger(led); err != nil {
			result(false, "The check was not saved. No voucher was sent.")
			return
		}
		result(state != "unknown", msg+".")
		return
	case "test":
		// Purana action: ab bhi Day Book hi dekhta hai, voucher number nahi maangta.
		state, no, msg := settleFromDayBook(rec)
		if state == "written" {
			rec.State = "written"
			rec.Confirmed = "daybook"
			if no != "" {
				rec.VoucherNo = no
			}
			led.Entries[i] = rec
			if rec.Amount == 1 && rec.How == "test" {
				led.TestCompany = rec.Company
				led.TestEntry = rec.EntryID
			}
		}
		if err := saveWriteLedger(led); err != nil {
			result(false, "The check was not saved. No voucher was sent.")
			return
		}
		result(state != "unknown", msg+".")
		return
	default:
		result(false, "Unknown action.")
		return
	}
	if err := saveWriteLedger(led); err != nil {
		result(false, "The check was not saved. No voucher was sent.")
		return
	}
	result(true, "Day Book check saved. No voucher was sent.")
}

func phoneWriteStatus(entries []phoneEntry) {
	led, err := loadWriteLedger()
	for i := range entries {
		e := &entries[i]
		if err != nil {
			e.WriteStatus = "blocked"
			continue
		}
		j, v := led.find(e.ID)
		if j < 0 {
			continue
		}
		e.WriteStatus = v.state()
		e.WrittenVoucher = v.VoucherNo
		e.WrittenAt = v.At
		e.WriteDebit = v.Debit
		e.WriteCredit = v.Credit
		e.WriteRef = shortEntryID(v.EntryID)
		e.WriteCompany = v.Company
		e.WriteTestCandidate = v.How == "button" && v.Amount == 1 && v.state() == "written" && !led.tested()
	}
}

// ---------- checks that ask Tally or the saved data ----------

var ledgerCacheMu sync.Mutex
var ledgerCacheAt time.Time
var ledgerCacheNames map[string]string // lower name -> real name

// tallyLedgerNames: Tally se ledger ke naam. Ek hi proven collection
// ("List of Ledgers") - koi naya shape nahi. 2 minute tak cache.
func tallyLedgerNames() (map[string]string, error) {
	ledgerCacheMu.Lock()
	if ledgerCacheNames != nil && time.Since(ledgerCacheAt) < 2*time.Minute {
		m := ledgerCacheNames
		ledgerCacheMu.Unlock()
		return m, nil
	}
	ledgerCacheMu.Unlock()

	resp, err := tallyPostTimeout(builtinColl("List of Ledgers"), "text/xml", 25*time.Second)
	if err != nil {
		return nil, fmt.Errorf("Tally did not answer when asked for the ledger list: %v", err)
	}
	names := map[string]string{}
	addName := func(t string) {
		t = strings.TrimSpace(t)
		if t != "" {
			names[strings.ToLower(t)] = t
		}
	}
	var walk func(n *Node)
	walk = func(n *Node) {
		if strings.EqualFold(n.Name, "LEDGER") {
			// Tally LEDGER NAME="..." attribute me naam bhejta hai.
			addName(attrOf(n, "NAME"))
			for _, k := range n.Kids {
				if strings.EqualFold(k.Name, "NAME") || strings.EqualFold(k.Name, "LEDGERNAME") {
					addName(k.Text)
				}
			}
		}
		if strings.EqualFold(n.Name, "LEDGERNAME") {
			addName(n.Text)
		}
		for _, k := range n.Kids {
			walk(k)
		}
	}
	if root, perr := parseXML([]byte(resp)); perr == nil {
		walk(root)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("Tally answered but no ledger names came back")
	}
	ledgerCacheMu.Lock()
	ledgerCacheNames, ledgerCacheAt = names, time.Now()
	ledgerCacheMu.Unlock()
	return names, nil
}

// savedV: hisab-data.json ka ek voucher (jo app ne pichhle sync me rakha).
type savedV struct {
	Type    string  `json:"type"`
	No      string  `json:"no"`
	Date    string  `json:"date"`
	DateISO string  `json:"date_iso"`
	Party   string  `json:"party"`
	Amount  float64 `json:"amount"`
	Ledgers []struct {
		Name string `json:"name"`
	} `json:"ledgers"`
}

type savedBooks struct {
	Company  string   `json:"company"`
	Vouchers []savedV `json:"vouchers"`
	Debtors  struct {
		Parties []struct {
			Name string `json:"name"`
		} `json:"parties"`
	} `json:"debtors"`
	Creditors struct {
		Parties []struct {
			Name string `json:"name"`
		} `json:"parties"`
	} `json:"creditors"`
}

func loadSavedBooks() savedBooks {
	var d savedBooks
	if raw, err := os.ReadFile(filepath.Join(BASE_DIR, PRIVATE_DIR, "hisab-data.json")); err == nil {
		json.Unmarshal(raw, &d)
	}
	return d
}

// savedLedgerNames: jo ledger naam pichhle sync ke data se pata chale -
// voucher ki ledger lines aur party lists. Live list ke saath mila kar use
// hote hain, taaki Tally ka jawab khaali ho to bhi rail kaam kare.
func savedLedgerNames() map[string]string {
	out := map[string]string{}
	add := func(t string) {
		t = strings.TrimSpace(t)
		if t != "" {
			out[strings.ToLower(t)] = t
		}
	}
	d := loadSavedBooks()
	for _, v := range d.Vouchers {
		for _, l := range v.Ledgers {
			add(l.Name)
		}
	}
	for _, p := range d.Debtors.Parties {
		add(p.Name)
	}
	for _, p := range d.Creditors.Parties {
		add(p.Name)
	}
	return out
}

// knownLedgers: live list + saved list. Live jawab khaali ho to saved hi chalega.
func knownLedgers() (map[string]string, error) {
	live, err := tallyLedgerNames()
	if err == nil && len(live) > 0 {
		for k, v := range savedLedgerNames() {
			if _, ok := live[k]; !ok {
				live[k] = v
			}
		}
		return live, nil
	}
	saved := savedLedgerNames()
	if len(saved) > 0 {
		return saved, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("Tally sent no ledger names and the saved books have none either")
}

// knownVoucherTypes: company ke saved vouchers aur type settings se.
func knownVoucherTypes() map[string]string {
	out := map[string]string{}
	for _, v := range loadSavedBooks().Vouchers {
		if t := strings.TrimSpace(v.Type); t != "" {
			out[strings.ToLower(t)] = t
		}
	}
	st.mu.Lock()
	for t := range st.settings.TypeDirection {
		if strings.TrimSpace(t) != "" {
			out[strings.ToLower(t)] = t
		}
	}
	st.mu.Unlock()
	return out
}

func savedCompanyName() string { return lastKnownCompany() }

// sameName company.go me hai (read-only build me bhi chahiye).

// dupInSaved: date + party + amount + type ka voucher pehle se data me hai?
func dupInSaved(dateISO, party string, amount float64, vchType string) (string, bool) {
	for _, v := range loadSavedBooks().Vouchers {
		if !sameName(v.Type, vchType) || !sameName(v.Party, party) {
			continue
		}
		d := v.DateISO
		if d == "" {
			d = v.Date
		}
		if ymd(d) != ymd(dateISO) {
			continue
		}
		amt := v.Amount
		if amt < 0 {
			amt = -amt
		}
		if amount-amt < 0.005 && amt-amount < 0.005 {
			return v.No, true
		}
	}
	return "", false
}

// ---------- the write itself ----------

type writeOutcome struct {
	OK        bool   `json:"ok"`
	Refused   bool   `json:"refused"`
	Message   string `json:"message"`
	VoucherNo string `json:"voucher_no"`
	Unknown   bool   `json:"unknown"`
}

func writeVoucherXML(company string, e phoneEntry, vchType, contra, party string) string {
	d := ymd(e.Date)
	nar := strings.TrimSpace(e.Narration)
	tag := shortEntryID(e.ID)
	if nar == "" {
		nar = "Phone entry " + tag
	} else {
		nar = nar + " (phone " + tag + ")"
	}
	// Receipt: Cash Dr / Party Cr. Payment: Party Dr / Cash Cr.
	var d1, d2 string
	var a1, a2 float64
	if strings.EqualFold(vchType, "Receipt") {
		d1, d2 = contra, party
	} else {
		d1, d2 = party, contra
	}
	a1, a2 = -e.Amount, e.Amount
	msg := fmt.Sprintf(`<TALLYMESSAGE xmlns:UDF="TallyUDF"><VOUCHER VCHTYPE="%s" ACTION="Create">`+
		`<DATE>%s</DATE><NARRATION>%s</NARRATION><VOUCHERTYPENAME>%s</VOUCHERTYPENAME>`+
		`<PARTYLEDGERNAME>%s</PARTYLEDGERNAME>`+
		`<ALLLEDGERENTRIES.LIST><LEDGERNAME>%s</LEDGERNAME><ISDEEMEDPOSITIVE>Yes</ISDEEMEDPOSITIVE><AMOUNT>%.2f</AMOUNT></ALLLEDGERENTRIES.LIST>`+
		`<ALLLEDGERENTRIES.LIST><LEDGERNAME>%s</LEDGERNAME><ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE><AMOUNT>%.2f</AMOUNT></ALLLEDGERENTRIES.LIST>`+
		`</VOUCHER></TALLYMESSAGE>`,
		xesc(vchType), d, xesc(nar), xesc(vchType), xesc(party), xesc(d1), a1, xesc(d2), a2)
	sv := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if company != "" {
		sv += "<SVCURRENTCOMPANY>" + xesc(company) + "</SVCURRENTCOMPANY>"
	}
	sv += "</STATICVARIABLES>"
	return `<ENVELOPE><HEADER><VERSION>1</VERSION><TALLYREQUEST>Import Data</TALLYREQUEST></HEADER>` +
		`<BODY><DESC>` + sv + `</DESC><IMPORTDATA><REQUESTDESC><REPORTNAME>Vouchers</REPORTNAME>` + sv +
		`</REQUESTDESC><REQUESTDATA>` + msg + `</REQUESTDATA></IMPORTDATA></BODY></ENVELOPE>`
}

func shortEntryID(id string) string {
	id = strings.TrimSpace(id)
	if len(id) > 8 {
		return id[len(id)-8:]
	}
	if id == "" {
		return "?"
	}
	return id
}

// parseWriteResult: Tally ka jawab - kitne bane, voucher number, aur galtiyan.
func parseWriteResult(resp string) (created int, vchNo string, msgs []string) {
	root, err := parseXML([]byte(resp))
	if err != nil {
		return 0, "", []string{"Tally's reply could not be read"}
	}
	var walk func(n *Node)
	walk = func(n *Node) {
		switch strings.ToUpper(n.Name) {
		case "CREATED":
			created += int(num(n.Text))
		case "VOUCHERNUMBER":
			if t := strings.TrimSpace(n.Text); t != "" && vchNo == "" {
				vchNo = t
			}
		case "LINEERROR":
			if t := strings.TrimSpace(n.Text); t != "" {
				msgs = append(msgs, t)
			}
		case "EXCEPTIONS", "ERRORS", "ALTERED", "DELETED", "CANCELLED", "IGNORED":
			if t := strings.TrimSpace(n.Text); t != "" && t != "0" {
				msgs = append(msgs, t)
			}
		}
		for _, k := range n.Kids {
			walk(k)
		}
	}
	walk(root)
	return
}

// findInDayBook: is tareekh ke Day Book me party+amount ka voucher hai?
// A single attempt, with no retry or redirects. Do not use the read request helper here.
var sendWriteOnce = func(body string) (string, error) {
	tallyMu.Lock()
	defer tallyMu.Unlock()
	cli := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cli.Post("http://127.0.0.1:9000", "text/xml", strings.NewReader(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("Tally returned HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return "", err
	}
	return decodeTallyBody(raw), nil
}

// writePhoneEntry: ek phone entry Tally me. Caller switch pehle check karta hai.
func writePhoneEntry(e phoneEntry, how string) writeOutcome {
	writeMu.Lock()
	defer writeMu.Unlock()

	refuse := func(msg string) writeOutcome {
		return writeOutcome{OK: false, Refused: true, Message: msg}
	}

	led, err := loadWriteLedger()
	if err != nil {
		return refuse("The write journal could not be read. No voucher was sent.")
	}
	i, prior := led.find(e.ID)
	if i >= 0 {
		switch prior.state() {
		case "written":
			return refuse("This entry is already in Tally" + atVoucher(prior.VoucherNo) + ". Nothing was sent again.")
		case "absent":
			if how == "auto" {
				return refuse("Only the button can retry an entry after a Day Book check.")
			}
			if how == "test" {
				return refuse("This Rs 1 test was already checked in the Day Book. Nothing was sent again.")
			}
		default:
			return writeOutcome{Unknown: true, Message: "Outcome unknown. Check this entry in Tally's Day Book before trying again."}
		}
	}
	button, auto := writeSwitches()
	// "test" raasta (Rs 1) apne aap chalta hai: isi test ke baad button on hota
	// hai, to usko button switch se pehle rokna galat hoga.
	if how != "test" && ((how == "button" && !button) || (how == "auto" && (!auto || !led.tested()))) {
		return refuse("This write route is switched off or not ready.")
	}
	if e.ID == "" || e.Done {
		return refuse("This entry is no longer available for writing.")
	}
	// 2. sirf receipt aur payment
	var vchType string
	switch strings.ToLower(strings.TrimSpace(e.Type)) {
	case "receipt":
		vchType = "Receipt"
	case "payment":
		vchType = "Payment"
	case "sales":
		return refuse("Sales vouchers are not written by Munshiji. Only receipts and payments.")
	default:
		return refuse("This entry is a " + e.Type + ". Munshiji writes only receipts and payments.")
	}
	if e.Amount <= 0 || math.IsNaN(e.Amount) || math.IsInf(e.Amount, 0) || math.Abs(e.Amount*100-math.Round(e.Amount*100)) > 1e-6 {
		return refuse("Enter a positive amount with at most two decimal places.")
	}

	// 3. tareekh
	day := ymd(e.Date)
	if d, err := time.Parse("20060102", day); err != nil || d.Format("20060102") != day {
		return refuse("The date on this entry could not be read, so nothing was written.")
	}
	c, _ := loadVCache()
	if c.PeriodFrom != "" && day < ymd(c.PeriodFrom) {
		return refuse("This date is before the period Munshiji has synced (" + niceDate(c.PeriodFrom) + "). Nothing was written.")
	}
	if c.PeriodTo != "" && day > ymd(c.PeriodTo) {
		return refuse("This date is after the period Munshiji has synced (" + niceDate(c.PeriodTo) + "). Nothing was written.")
	}

	// 4. company - Tally ke apne jawab se (companyForWrite), prompt se nahi.
	company, cerr := companyForWrite()
	if cerr != nil {
		return refuse(cerr.Error() + ".")
	}

	// 5. ledgers - party aur contra dono Tally me hone chahiye
	names, err := tallyLedgerNames()
	if err != nil {
		return refuse(err.Error() + ". Nothing was written.")
	}
	partyReal, near := resolveLedger(names, e.Party)
	if partyReal == "" {
		if len(near) > 0 {
			if len(near) > 3 {
				near = near[:3]
			}
			return refuse("There is no single ledger in Tally for " + e.Party + ". It could be: " + strings.Join(near, ", ") + ". Nothing was written.")
		}
		return refuse("There is no ledger called " + e.Party + " in Tally. Munshiji does not create ledgers. Nothing was written.")
	}
	contraReal, ok := cashLedgerReal(names)
	if !ok {
		return refuse("There is no Cash ledger in Tally, so this " + strings.ToLower(vchType) + " has no other side. Nothing was written.")
	}

	if partyReal == contraReal {
		return refuse("The debit and credit cannot be to the same ledger.")
	}
	// 6. voucher type company ke data me hai?
	types := knownVoucherTypes()
	realType, ok := types[strings.ToLower(vchType)]
	if !ok {
		return refuse("This company's Tally has no voucher type called " + vchType + ". Nothing was written.")
	}

	// 7. pehle se aisa voucher data me?
	if no, dup := dupInSaved(day, partyReal, e.Amount, realType); dup {
		return refuse("A " + strings.ToLower(realType) + " of " + inrText(e.Amount) + " for " + partyReal + " on " + niceDate(day) + " is already in Tally" + atVoucher(no) + ". Nothing was written again.")
	}

	for _, row := range led.Entries {
		_, v := led.find(row.EntryID)
		if v.EntryID != e.ID && v.Company == company && v.Date == day && sameName(v.Party, partyReal) && sameName(v.Type, realType) && v.Amount == e.Amount && (v.state() == "written" || v.state() == "unknown") {
			return refuse("The write journal already contains a matching voucher or unresolved attempt. Check the Day Book before entering anything.")
		}
	}
	req := writeVoucherXML(company, e, realType, contraReal, partyReal)
	if err := validateTallyRequest(req); err != nil {
		return refuse("The voucher failed its checks. Nothing was sent.")
	}
	dr, cr := contraReal, partyReal
	if vchType == "Payment" {
		dr, cr = cr, dr
	}
	rec := writtenVoucher{EntryID: e.ID, Type: realType, Date: day, Party: partyReal, Amount: e.Amount, At: nowStamp(), Company: company, How: how, Debit: dr, Credit: cr, State: "unknown"}
	led.Entries = append(led.Entries, rec)
	if err := saveWriteLedger(led); err != nil {
		return refuse("The write journal could not be saved. No voucher was sent.")
	}
	resp, perr := sendWriteOnce(req)
	// Raasta A: saaf receipt. Raasta B: box/khali jawab/timeout - tab Day Book
	// khud dekhte hain. Dono me code ek hi hai.
	created, no, msgs := 0, "", []string(nil)
	if perr == nil {
		created, no, msgs = parseWriteResult(resp)
	}
	if perr == nil && created == 1 && len(msgs) == 0 {
		rec.State = "written"
		rec.Confirmed = "tally"
		rec.VoucherNo = no
		rec.At = nowStamp()
		led.Entries[len(led.Entries)-1] = rec
		if err := saveWriteLedger(led); err != nil {
			return writeOutcome{Unknown: true, Message: "Outcome unknown. Check this entry in Tally's Day Book before trying again."}
		}
		return writeOutcome{OK: true, VoucherNo: no, Message: "Written into Tally" + atVoucher(no) + "."}
	}
	// Raasta B: Tally se us din ka Day Book poochho aur khud settle karo.
	state, dno, dmsg := settleFromDayBook(rec)
	why := ""
	if perr != nil {
		why = firstChars(perr.Error(), 80)
	} else if len(msgs) > 0 {
		why = firstChars(msgs[0], 90)
	}
	switch state {
	case "written":
		rec.State = "written"
		rec.Confirmed = "daybook"
		if dno != "" {
			rec.VoucherNo = dno
		}
		rec.At = nowStamp()
		led.Entries[len(led.Entries)-1] = rec
		if err := saveWriteLedger(led); err != nil {
			return writeOutcome{Unknown: true, Message: "Outcome unknown. Check this entry in Tally's Day Book before trying again."}
		}
		return writeOutcome{OK: true, VoucherNo: dno, Message: "Written into Tally" + atVoucher(dno) + ", checked in the Day Book."}
	case "absent":
		rec.State = "absent"
		rec.Confirmed = "daybook"
		led.Entries[len(led.Entries)-1] = rec
		if err := saveWriteLedger(led); err != nil {
			return writeOutcome{Unknown: true, Message: "Outcome unknown. Check this entry in Tally's Day Book before trying again."}
		}
		m := dmsg + ". You can send it again."
		if why != "" {
			m = dmsg + ". Tally said: " + why + ". You can send it again."
		}
		return writeOutcome{OK: false, Message: m}
	}
	m := dmsg + ". Check the Tally screen on the PC before trying again."
	if why != "" {
		m = dmsg + " (Tally said: " + why + "). Check the Tally screen on the PC before trying again."
	}
	return writeOutcome{Unknown: true, Message: m}
}

func atVoucher(no string) string {
	if strings.TrimSpace(no) == "" {
		return ""
	}
	return ", voucher " + strings.TrimSpace(no)
}

func niceDate(d string) string {
	d = ymd(d)
	if len(d) != 8 {
		return d
	}
	return d[6:8] + "-" + d[4:6] + "-" + d[0:4]
}

// ---------- handlers ----------

func writeEntryHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	button, _ := writeSwitches()
	if !button {
		writeJSON(w, map[string]interface{}{"ok": false, "refused": true, "message": "Writing into Tally is switched off in Settings."})
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	var found *phoneEntry
	in := loadPhoneInbox()
	for i := range in.Entries {
		if in.Entries[i].ID == body.ID {
			e := in.Entries[i]
			found = &e
		}
	}
	if found == nil {
		writeJSON(w, map[string]interface{}{"ok": false, "refused": true, "message": "That entry is not in the list any more."})
		return
	}
	out := writePhoneEntry(*found, "button")
	writeJSON(w, out)
}

// autoWriteEntry: phone se aayi entry, automatic switch on hai to likho.
func autoWriteEntry(e phoneEntry) {
	_, auto := writeSwitches()
	if !auto {
		return
	}
	if strings.ToLower(e.Type) == "sales" {
		return
	}
	go func() {
		defer func() { recover() }()
		out := writePhoneEntry(e, "auto")
		if out.OK {
			logSync("Tally write (automatic): " + e.Party + " " + inrText(e.Amount) + " - " + out.Message)
		} else {
			logSync("Tally write (automatic): " + out.Message)
		}
	}()
}
