//go:build write

package main

// writeauto.go - 1.50 ka aakhri hissa: Rs 1 test ek click me, aur "pata nahi
// chala" ka jawab Tally ke apne Day Book se.
//
// Tally ka jawab do tarah ka ho sakta hai:
//   A. saaf receipt - CREATED 1 aur voucher number. Seedha likh diya.
//   B. koi box khul gaya / jawab khaali / timeout. Tab hum Tally se us din ka
//      Day Book poochte hain: voucher mila to likha hua, nahi mila to kuch
//      nahi bana. Dono raaste bina code badle chalte hain.
//
// Company, party aur Cash - teeno Tally ke apne jawab se tay hote hain. Kis
// cheez ke liye user se poochhna hai, aisa kuch is raaste me nahi hai.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"
)

// normName: ledger/company naam compare karne ka ek hi tareeka. Space, &, .,
// - aur case ka farq nahi ginte; har akshar (Hindi bhi) bacha rehta hai.
func normName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// resolveLedger: Tally ke diye naam me se is entry ka ledger.
// Pehle bilkul wahi naam, phir spacing/& ka farq hata kar, phir shuru se milta
// hua naam - lekin sirf jab ek hi ledger mile. Do mile to kuch nahi chunte.
func resolveLedger(names map[string]string, want string) (string, []string) {
	want = strings.TrimSpace(want)
	if want == "" {
		return "", nil
	}
	if real, ok := names[strings.ToLower(want)]; ok {
		return real, nil
	}
	n := normName(want)
	if n == "" {
		return "", nil
	}
	for _, real := range names {
		if normName(real) == n {
			return real, nil
		}
	}
	var hits []string
	for _, real := range names {
		if strings.HasPrefix(normName(real), n) {
			hits = append(hits, real)
		}
	}
	sort.Strings(hits)
	if len(hits) == 1 {
		return hits[0], nil
	}
	return "", hits
}

// cashLedgerReal: contra side. Tally me jo naam hai wahi lete hain - pehle
// "Cash", phir uske saaf roop. Cash discount / cash sale / cash purchase jaisi
// cheezein kabhi nahi, kyunki wo asli cash nahi hai.
func cashLedgerReal(names map[string]string) (string, bool) {
	byNorm := map[string]string{}
	for _, real := range names {
		if n := normName(real); n != "" {
			if _, dup := byNorm[n]; !dup {
				byNorm[n] = real
			}
		}
	}
	for _, t := range []string{"cash", "cashinhand", "cashinhandac", "cashaccount", "cashac", "cashacc"} {
		if real, ok := byNorm[t]; ok {
			return real, true
		}
	}
	var loose []string
	for _, real := range names {
		n := normName(real)
		if !strings.HasPrefix(n, "cash") {
			continue
		}
		if strings.Contains(n, "discount") || strings.Contains(n, "sale") || strings.Contains(n, "purchase") || strings.Contains(n, "round") {
			continue
		}
		loose = append(loose, real)
	}
	sort.Strings(loose)
	if len(loose) > 0 {
		return loose[0], true
	}
	return "", false
}

// companyForWrite: kaunsi company me likhna hai - Tally ke apne jawab se.
// Saved company Tally ki list me hai to wahi naam (Tally ki spelling me) use
// hota hai aur request me SVCURRENTCOMPANY bankar jaata hai. Nahi hai to saaf
// mana kar dete hain - kabhi kisi doosri company me nahi likhte.
func companyForWrite() (string, error) {
	live, _ := detectCompany(false)
	live = strings.TrimSpace(live)
	saved := strings.TrimSpace(savedCompanyName())

	seen := map[string]bool{}
	var list []string
	for _, n := range COMPANY_LIST {
		n = strings.TrimSpace(n)
		if n == "" || seen[strings.ToLower(n)] {
			continue
		}
		seen[strings.ToLower(n)] = true
		list = append(list, n)
	}
	for _, n := range list {
		if sameName(n, saved) {
			return n, nil
		}
	}
	if live == "" {
		return "", fmt.Errorf("Tally is not answering, so nothing was written. Open Tally and try again")
	}
	if len(list) == 0 {
		if saved != "" && live == saved {
			return live, nil
		}
		return "", errors.New("Tally has a different company open: " + live + ". Munshiji's data is for " + saved + ". Nothing was written")
	}
	if saved == "" {
		// 1.52: naam pata nahi (ya purana placeholder tha) aur Tally me ek hi
		// company khuli hai - wahi use karo. Naam Tally se hi aa raha hai.
		if len(list) == 1 {
			return list[0], nil
		}
		return "", errors.New("Tally has these companies open: " + strings.Join(list, ", ") + ", and Munshiji's synced company is not known yet. Nothing was written")
	}
	return "", errors.New("Tally has no company called " + saved + " open right now (it has: " + strings.Join(list, ", ") + "). Nothing was written")
}

// daybookOnDayXMLFor: ek din ka Day Book, company naam ke saath. Wahi proven
// shape jo sync me chalta hai (SVCURRENTDATE + From + To sab ek hi din).
func daybookOnDayXMLFor(company, day string) string {
	sv := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if company != "" {
		sv += "<SVCURRENTCOMPANY>" + xesc(company) + "</SVCURRENTCOMPANY>"
	}
	d := xesc(tallyDate(day))
	sv += `<SVCURRENTDATE TYPE="Date">` + d + `</SVCURRENTDATE>`
	sv += `<SVFROMDATE TYPE="Date">` + d + `</SVFROMDATE>`
	sv += `<SVTODATE TYPE="Date">` + d + `</SVTODATE>`
	sv += "</STATICVARIABLES>"
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Data</TYPE><ID>DayBook</ID></HEADER>
<BODY><DESC>%s</DESC></BODY>
</ENVELOPE>`, sv)
}

// dayBookFind: is din ke Day Book me ye voucher hai? Pehle narration ke phone
// reference se, phir party + amount se. Voucher number mila to wahi lautate
// hain, warna khaali.
func dayBookFind(company, day, party string, amount float64, vchType, ref string) (string, bool, error) {
	day = ymd(day)
	if len(day) != 8 {
		return "", false, fmt.Errorf("the date on this entry could not be read")
	}
	rows, _, _, err := askTally(daybookOnDayXMLFor(company, day), 25*time.Second)
	if err != nil {
		return "", false, err
	}
	wantType := strings.ToLower(strings.TrimSpace(vchType))
	refTag := strings.ToLower(strings.TrimSpace(ref))
	partyN := normName(party)
	for _, r := range rows {
		typ := strings.ToLower(pick(r, "type", "vouchertypename", "vchtype"))
		if wantType != "" && !strings.Contains(typ, wantType) {
			continue
		}
		no := pick(r, "no", "vouchernumber")
		nar := strings.ToLower(pick(r, "narration"))
		if refTag != "" && strings.Contains(nar, refTag) {
			return no, true, nil
		}
		if partyN == "" {
			continue
		}
		if normName(pick(r, "party", "partyledgername", "ledgername")) != partyN {
			continue
		}
		amt := pickNum(r, "amount")
		if amt < 0 {
			amt = -amt
		}
		if amt-amount < 0.005 && amount-amt < 0.005 {
			return no, true, nil
		}
	}
	return "", false, nil
}

// settleFromDayBook: journal ke ek record ko Day Book se settle karo.
// "written" (mila), "absent" (Tally ne jawab diya, voucher nahi hai) ya
// "unknown" (Tally ne Day Book ka bhi jawab nahi diya - shayad box khula hai).
func settleFromDayBook(rec writtenVoucher) (state, no, msg string) {
	find := func() (string, bool, error) {
		return dayBookFind(rec.Company, rec.Date, rec.Party, rec.Amount, rec.Type, shortEntryID(rec.EntryID))
	}
	vno, found, err := find()
	if err == nil && !found {
		// Import ke turant baad ek baar aur - Tally kabhi-kabhi ek pal late
		// dikhata hai.
		time.Sleep(2 * time.Second)
		vno, found, err = find()
	}
	if err != nil {
		why := "Tally did not answer the Day Book question"
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "deadline exceeded") || strings.Contains(msg, "timeout") {
			why = "Tally did not answer the Day Book question in time"
		} else if strings.Contains(msg, "refused") || strings.Contains(msg, "connect") {
			why = "Tally is not answering on port 9000"
		}
		return "unknown", "", why + " - it may be showing a box on the PC. Answer that box and press Check Day Book"
	}
	if !found {
		return "absent", "", "Tally answered, and the Day Book for " + niceDate(rec.Date) + " has no " +
			strings.ToLower(rec.Type) + " of " + inrText(rec.Amount) + " for " + rec.Party + ". Nothing was created"
	}
	return "written", vno, "Found in the Day Book" + atVoucher(vno)
}

// applySettle: settle ka natija journal me likh do. Test wala record ho to
// usi se auto ka taala khulta hai.
func applySettle(entryID string) (writtenVoucher, string, bool) {
	led, err := loadWriteLedger()
	if err != nil {
		return writtenVoucher{}, "The write journal could not be read", false
	}
	i, rec := led.find(entryID)
	if i < 0 {
		return writtenVoucher{}, "No matching attempt for this company", false
	}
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
		return rec, "The Day Book check was not saved", false
	}
	return rec, msg, true
}

// testDay: Rs 1 test kis tareekh ka. Aaj, lekin synced period ke andar hi.
func testDay() string {
	c, _ := loadVCache()
	d := ymd(time.Now().Format("2006-01-02"))
	from, to := ymd(c.PeriodFrom), ymd(c.PeriodTo)
	if len(d) != 8 {
		return ""
	}
	if len(from) == 8 && d < from {
		d = from
	}
	if len(to) == 8 && d > to {
		d = to
	}
	return d[0:4] + "-" + d[4:6] + "-" + d[6:8]
}

// buildTestEntries: Rs 1 receipt ke candidates. Party saved debtors me se,
// jo Tally ke ledger list me asli naam se milti ho. Cash bhi Tally se.
func buildTestEntries() ([]phoneEntry, error) {
	if _, err := companyForWrite(); err != nil {
		return nil, err
	}
	names, err := tallyLedgerNames()
	if err != nil {
		return nil, fmt.Errorf("%s. Nothing was sent", firstChars(err.Error(), 90))
	}
	cash, ok := cashLedgerReal(names)
	if !ok {
		return nil, fmt.Errorf("There is no Cash ledger in Tally, so a receipt has no other side. Nothing was sent")
	}
	day := testDay()
	if day == "" {
		return nil, fmt.Errorf("Today's date could not be read on this PC. Nothing was sent")
	}
	var out []phoneEntry
	seen := map[string]bool{}
	for _, p := range loadSavedBooks().Debtors.Parties {
		real, _ := resolveLedger(names, p.Name)
		if real == "" || normName(real) == normName(cash) {
			continue
		}
		n := normName(real)
		if seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, phoneEntry{
			ID:        fmt.Sprintf("test-%d-%d", time.Now().Unix(), len(out)+1),
			From:      "pc",
			TypedBy:   "PC",
			TypedAt:   nowStamp(),
			Type:      "Receipt",
			Date:      day,
			Party:     real,
			Amount:    1,
			Narration: "Munshiji Rs 1 test",
		})
		if len(out) >= 25 {
			break
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("No party ledger in Tally matches the debtors in the synced books, so the Rs 1 test cannot be built. Nothing was sent")
	}
	return out, nil
}

// writeTestHandler: Rs 1 test - ek click. Koi prompt nahi, koi company ya
// ledger chunne ko nahi.
func writeTestHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	// Test apne aap chalta hai: button switch isse nahi rokta, kyunki isi test
	// ke baad button on hota hai.
	cands, err := buildTestEntries()
	if err != nil {
		writeJSON(w, map[string]interface{}{"ok": false, "refused": true, "message": err.Error() + "."})
		return
	}
	var last writeOutcome
	for _, e := range cands {
		out := writePhoneEntry(e, "test")
		last = out
		if out.Refused && (strings.Contains(out.Message, "already in Tally") || strings.Contains(out.Message, "write journal already contains")) {
			continue
		}
		if out.Refused {
			writeJSON(w, map[string]interface{}{"ok": false, "refused": true, "message": out.Message})
			return
		}
		// Yahan tak aaye matlab request gayi. Ab Day Book se pakka karo -
		// yahi auto ka taala kholta hai.
		writeMu.Lock()
		rec, msg, saved := applySettle(e.ID)
		writeMu.Unlock()
		if !saved {
			writeJSON(w, map[string]interface{}{"ok": false, "unknown": true, "message": msg + ". No voucher will be sent again by itself"})
			return
		}
		switch rec.state() {
		case "written":
			buttonSwitchOn()
			writeJSON(w, map[string]interface{}{
				"ok":      true,
				"voucher": rec.VoucherNo,
				"message": "Rs 1 receipt into " + rec.Party + " dated " + niceDate(rec.Date) + " is in Tally" + atVoucher(rec.VoucherNo) +
					", checked in the Day Book. Writing from the button is on. Automatic writing can be switched on now",
			})
		case "absent":
			writeJSON(w, map[string]interface{}{"ok": false, "refused": false, "message": msg +
				". Tally did not make the voucher, so nothing is left behind"})
		default:
			writeJSON(w, map[string]interface{}{"ok": false, "unknown": true, "message": msg + "."})
		}
		return
	}
	writeJSON(w, map[string]interface{}{"ok": false, "refused": true, "message": last.Message})
}

// buttonSwitchOn: Rs 1 test pass hone ke baad button raasta khud on ho jaata
// hai, taaki PC par doosra kaam na bache. Automatic switch ko haath nahi
// lagate - wo alag faisla hai.
func buttonSwitchOn() {
	writeMu.Lock()
	defer writeMu.Unlock()
	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.settings
	next.WriteButton = true
	contents, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return
	}
	if err := writeFileAtomic(settingsPath(), contents); err == nil {
		st.settings = next
	}
}
