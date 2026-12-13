//go:build !console

package main

// 1.68: invoice ka jo hissa Rajiv ka apna hai - naam, pata, phone, FSSAI,
// GSTIN, bank, terms, declaration, logo, QR, signature - wo kabhi build ke
// andar nahi jaata. Zip me sirf layout ka code hota hai. Ye saari cheezein
// uske PC par privateDir()/spice-invoice/ se padhi jaati hain: details
// settings.json ke "spice_invoice" hisse me, aur teen PNG usi folder me.
// Jo set nahi hai wo khaali chhapta hai - koi banaya hua figure nahi.

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

type spiceProfile struct {
	Name    string
	Address string
	Phone1  string
	Phone2  string
	FSSAI   string
	GSTIN   string
	Email   string
	Bank    string
	ACNo    string
	Branch  string
	IFSC    string
	UPI     string
	Terms   []string
	Decl    []string
	Juris   string
	// 1.95: invoice ka format - "full" (letterhead page) ya "pre" (pre-printed
	// paper, upar ki jagah khaali). Dono ek hi voucher se bante hain.
	InvFormat string
	Logo      string
	QR        string
	Sign      string
	ForLine   string
	Ribbon    string
}

func spiceDir() string { return filepath.Join(privateDir(), "spice-invoice") }

func spiceProfilePath() string { return filepath.Join(spiceDir(), "profile.json") }

func readImageURI(path string) string {
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
}

// lines: ek string ko line-break par todkar khaali lines hata deta hai.
func lines(s string) []string {
	var out []string
	for _, ln := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func loadSpiceProfile() spiceProfile {
	var p spiceProfile
	if raw, err := os.ReadFile(spiceProfilePath()); err == nil {
		var all map[string]interface{}
		if json.Unmarshal(raw, &all) == nil {
			{
				sub := all
				g := func(k string) string { return strings.TrimSpace(asStr(sub[k])) }
				p.Name = g("name")
				p.Address = g("address")
				p.Phone1 = g("phone1")
				p.Phone2 = g("phone2")
				p.FSSAI = g("fssai")
				p.GSTIN = g("gstin")
				p.Email = g("email")
				p.Bank = g("bank")
				p.ACNo = g("ac_no")
				p.Branch = g("branch")
				p.IFSC = g("ifsc")
				p.UPI = g("upi")
				p.Terms = lines(g("terms"))
				p.Decl = lines(g("declaration"))
				p.Juris = g("jurisdiction")
				p.InvFormat = strings.ToLower(g("invoice_format"))
			}
		}
	}
	d := spiceDir()
	p.Logo = readImageURI(filepath.Join(d, "logo.png"))
	p.QR = readImageURI(filepath.Join(d, "qr.png"))
	p.Sign = readImageURI(filepath.Join(d, "sign.png"))
	p.ForLine = readImageURI(filepath.Join(d, "for.png"))
	p.Ribbon = readImageURI(filepath.Join(d, "ribbon.png"))
	return p
}
