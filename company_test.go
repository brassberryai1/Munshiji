package main

import (
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// stubTally: port 9000 par ek nakli Tally. Jawab body me jo maanga gaya hai
// uske hisaab se badalta hai - isliye har shape ka apna jawab diya ja sakta hai.
func stubTally(t *testing.T, reply func(body string) string) func() {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:9000")
	if err != nil {
		t.Skipf("port 9000 is busy (%v) - mock Tally band karke chalao", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/xml")
		io.WriteString(w, reply(string(b)))
	})}
	go srv.Serve(ln)
	time.Sleep(60 * time.Millisecond)
	return func() { srv.Close() }
}

func saveCompanyGlobals() (string, []string) { return CUR_COMPANY, COMPANY_LIST }
func restoreCompanyGlobals(c string, l []string) {
	CUR_COMPANY = c
	COMPANY_LIST = l
}

// 1.52: collection shape khaali aaye par bhi naam mile - doosre shape se.
func TestDetectCompanyUsesSecondShape(t *testing.T) {
	cur, list := saveCompanyGlobals()
	defer restoreCompanyGlobals(cur, list)
	stop := stubTally(t, func(body string) string {
		if strings.Contains(body, "List of Companies") {
			return `<ENVELOPE><BODY><DATA><COLLECTION></COLLECTION></DATA></BODY></ENVELOPE>`
		}
		return `<ENVELOPE><BODY><DATA><COMPANY NAME="Spice House (New)"><NAME>Spice House (New)</NAME></COMPANY></DATA></BODY></ENVELOPE>`
	})
	defer stop()
	CUR_COMPANY, COMPANY_LIST = "", nil
	name, err := detectCompany(false)
	if err != nil || name != "Spice House (New)" {
		t.Fatalf("detectCompany = %q, %v; want Spice House (New)", name, err)
	}
}

// 1.52: rows khaali hon par bhi usi jawab me jo <COMPANY NAME="..."> hai, wahi naam.
func TestDetectCompanyReadsNameFromReply(t *testing.T) {
	cur, list := saveCompanyGlobals()
	defer restoreCompanyGlobals(cur, list)
	stop := stubTally(t, func(body string) string {
		return `<ENVELOPE><BODY><DATA><COMPANY NAME="Spice House (New)"/></DATA></BODY></ENVELOPE>`
	})
	defer stop()
	CUR_COMPANY, COMPANY_LIST = "", nil
	name, err := detectCompany(false)
	if err != nil || name != "Spice House (New)" {
		t.Fatalf("detectCompany = %q, %v; want the name out of the reply", name, err)
	}
}

// placeholder ko naam nahi maana jaata
func TestPlaceholderCompanyIsUnknown(t *testing.T) {
	if !isPlaceholderCompany("Tally Company") || !isPlaceholderCompany("tallycompany") {
		t.Fatal("the old placeholder is still treated as a real company name")
	}
	if isPlaceholderCompany("Spice House (New)") {
		t.Fatal("a real company name was treated as the placeholder")
	}
}
