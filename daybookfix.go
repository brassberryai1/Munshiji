package main

// daybookfix.go - Day Book ka proven raasta (v21b se, 9 Dec 2026).
//
// Rajiv ke TallyPrime par Day Book report SVFROMDATE/SVTODATE ignore karti hai
// aur hamesha Tally ki current date deti hai. Lekin SVCURRENTDATE dekar ek din
// maangne par wahi din milta hai. Isliye:
//   1. ek din ka probe - Tally ne date maani ya nahi, ek line me.
//   2. maani ho to din-dar-din: har din ki chhoti request, 15 second ka waqt,
//      lagataar teen timeout par ruk kar jo mila wahi rakho.

import (
	"fmt"
	"strings"
	"time"
)

const (
	dayCapDays = 400              // ek sync me itne din se zyada nahi
	dayTimeout = 15 * time.Second // ek din ki request
	dayStopAt  = 3                // lagataar itne timeout = ruk jao
)

// daybookOnDayXML: Day Book, sirf ek din - SVCURRENTDATE + From + To sab wahi.
// DayCount: ek din me kitne voucher aaye. 1.62: Sync screen par list.
type DayCount struct {
	Day      string `json:"day"`
	Vouchers int    `json:"vouchers"`
}

var DAY_COUNTS []DayCount

func daybookOnDayXML(day string) string {
	sv := "<STATICVARIABLES><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>"
	if CUR_COMPANY != "" {
		sv += "<SVCURRENTCOMPANY>" + xesc(CUR_COMPANY) + "</SVCURRENTCOMPANY>"
	}
	d := xesc(tallyDate(day))
	sv += `<SVCURRENTDATE TYPE="Date">` + d + `</SVCURRENTDATE>`
	sv += `<SVFROMDATE TYPE="Date">` + d + `</SVFROMDATE>`
	sv += `<SVTODATE TYPE="Date">` + d + `</SVTODATE>`
	// 1.60: voucher ki ledger lines maango. Tally Day Book ka summary bhejta
	// hai jab tak ye na ho - isliye 319 me se sirf 81 voucher ki lines aati thi.
	sv += "<EXPLODEFLAG>Yes</EXPLODEFLAG>"
	sv += "</STATICVARIABLES>"
	return fmt.Sprintf(`<ENVELOPE>
<HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Data</TYPE><ID>DayBook</ID></HEADER>
<BODY><DESC>%s</DESC></BODY>
</ENVELOPE>`, sv)
}

// verdict: box me dikhne wali ek line (poora detail file me jaata hai).
func verdict(line string) {
	logSync(line)
	sayf("[--] %s\n", line)
}

// askTally: ek request, apne timeout ke saath. Rows, bytes, kitna waqt laga.
func askTally(reqXML string, timeout time.Duration) (rows []map[string]string, bytes int, took time.Duration, err error) {
	if isOffline() {
		return nil, 0, 0, fmt.Errorf("Tally is not answering on port 9000")
	}
	t0 := time.Now()
	resp, err := tallyPostTimeout(reqXML, "text/xml", timeout)
	took = time.Since(t0)
	if err != nil {
		return nil, 0, took, err
	}
	if strings.TrimSpace(resp) == "" {
		return nil, 0, took, fmt.Errorf("Tally sent nothing back")
	}
	_, decoded := detectEncoding([]byte(resp))
	clean, _ := sanitizeXML(string(decoded))
	if m := strings.TrimSpace(tagVal(clean, "LINEERROR")); m != "" {
		return nil, len(resp), took, fmt.Errorf("Tally said: %s", firstChars(m, 90))
	}
	lr := looseVouchers(clean)
	return lr.Records, len(resp), took, nil
}

// inRange: sirf wahi rows jinki date [from, to] ke andar hai.
func inRange(rows []map[string]string, from, to string) (in []map[string]string, out int) {
	for _, r := range rows {
		d := strings.TrimSpace(pick(r, "date", "vchdate"))
		if len(d) > 8 {
			d = d[:8]
		}
		if len(d) == 8 && d >= from && d <= to {
			in = append(in, r)
		} else {
			out++
		}
	}
	return in, out
}

// daysBetween: do tareekhon ke beech ke saare din (yyyymmdd).
func daysBetween(from, to string) []string {
	f, ok1 := tdate(from)
	t, ok2 := tdate(to)
	if !ok1 || !ok2 || t.Before(f) {
		return nil
	}
	var out []string
	for d := f; !d.After(t); d = d.AddDate(0, 0, 1) {
		out = append(out, d.Format("20060102"))
		if len(out) > dayCapDays {
			break
		}
	}
	return out
}

// dayBookRoute: Day Book ke saare voucher isi se aate hain.
func dayBookRoute() []map[string]string {
	if INC_SKIP {
		verdict("Day Book: nothing new to ask - the saved vouchers are already up to date")
		return nil
	}
	from := INC_FROM
	if from == "" {
		from = FROM_DATE
	}
	if from == "" {
		from = todayTally()
	}
	probe, pb, el, perr := askTally(daybookOnDayXML(from), dayTimeout)
	if perr != nil {
		verdict(fmt.Sprintf("Day Book, one day (%s): %s after %s", tallyDate(from), firstChars(perr.Error(), 70), secsText(el.Seconds())))
		return nil
	}
	pin, pout := inRange(probe, from, from)
	if pout > 0 {
		lo, hi := dateRange(probe)
		span := "no dates"
		if lo != "" {
			span = lo + " to " + hi
		}
		verdict(fmt.Sprintf("Day Book, one day (%s): %dB, %d vouchers (%s) - Tally ignored the date, %s",
			tallyDate(from), pb, len(probe), span, secsText(el.Seconds())))
		return nil
	}
	note := ""
	if len(probe) == 0 {
		note = ", empty day counted as honoured"
	}
	verdict(fmt.Sprintf("Day Book, one day (%s): %dB, %d vouchers - date honoured%s, %s",
		tallyDate(from), pb, len(probe), note, secsText(el.Seconds())))

	to := TO_DATE
	if td := todayTally(); td < to {
		to = td
	}
	days := daysBetween(from, to)
	if len(days) == 0 {
		INC_WALK_OK = true
		return pin
	}
	all := append([]map[string]string{}, pin...)
	DAY_COUNTS = nil // 1.62: is walk ke per-day ank, screen par dikhane ke liye
	withData := 0
	if len(pin) > 0 {
		withData = 1
	}
	hits, stopDay := 0, ""
	start := time.Now()
	for i, d := range days {
		if i == 0 {
			continue // pehla din probe se hi aa gaya
		}
		if i%15 == 0 {
			prog(fmt.Sprintf("Day Book: %s (%d/%d)", tallyDate(d), i+1, len(days)), 15+i*65/len(days))
		}
		r, _, dtook, err := askTally(daybookOnDayXML(d), dayTimeout)
		if err != nil {
			if isOffline() {
				// Tally hi nahi jawab de raha: din ginne ka koi matlab nahi.
				stopDay = tallyDate(d) + " (Tally stopped answering)"
				break
			}
			if isTimeout(err) {
				hits++
				logSync(fmt.Sprintf("Day Book day %s: no answer in %s (%d in a row)",
					tallyDate(d), secsText(dayTimeout.Seconds()), hits))
				if hits >= dayStopAt {
					stopDay = tallyDate(d)
					break
				}
				continue
			}
			hits = 0
			logSync("Day Book day " + tallyDate(d) + ": " + firstChars(err.Error(), 80))
			continue
		}
		hits = 0
		din, _ := inRange(r, d, d)
		if len(din) > 0 {
			withData++
			all = append(all, din...)
			if len(DAY_COUNTS) < 400 {
				DAY_COUNTS = append(DAY_COUNTS, DayCount{Day: tallyDate(d), Vouchers: len(din)})
			}
		}
		_ = dtook
		time.Sleep(25 * time.Millisecond)
	}
	all = dedupVouchers(all)
	if stopDay == "" {
		INC_WALK_OK = true
	}
	line := fmt.Sprintf("Day Book day by day: %d days asked, %d with vouchers, %d vouchers, %s",
		len(days), withData, len(all), secsText(time.Since(start).Seconds()))
	if stopDay != "" {
		line += fmt.Sprintf(" | stopped at %s: Tally did not answer %d days in a row", stopDay, dayStopAt)
	}
	verdict(line)
	return all
}
