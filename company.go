package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// companyPlaceholder: 1.51 tak sync company ka naam na milne par ye likh deta
// tha. Ye kisi asli company ka naam kabhi nahi ho sakta - isliye ise "pata
// nahi" maana jaata hai, naam nahi.
const companyPlaceholder = "Tally Company"

// sameName: "Spice House (New)" aur "spicehouse(new)" ek hi maane jaate hain.
func sameName(a, b string) bool {
	n := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		s = strings.ReplaceAll(s, " ", "")
		s = strings.ReplaceAll(s, "-", "")
		s = strings.ReplaceAll(s, "_", "")
		return s
	}
	return n(a) != "" && n(a) == n(b)
}

func isPlaceholderCompany(n string) bool { return sameName(n, companyPlaceholder) }

// lastKnownCompany: pichhle sync se jo asli naam pata hai (placeholder nahi).
// Read-only build me bhi chalta hai, kyunki yahi naam data file me jaata hai.
func lastKnownCompany() string {
	if c := savedDataCompany(); c != "" && !isPlaceholderCompany(c) {
		return c
	}
	if cv, ok := loadVCache(); ok {
		if c := strings.TrimSpace(cv.Company); c != "" && !isPlaceholderCompany(c) {
			return c
		}
	}
	return ""
}

// savedDataCompany: data file ka company field. Encrypted file ko yahan
// kholte nahi (uske liye password chahiye) - us haal me vcache se naam aata hai.
func savedDataCompany() string {
	p := filepath.Join(BASE_DIR, PRIVATE_DIR, OUT_FILE)
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	var d struct {
		Company string `json:"company"`
	}
	if json.Unmarshal(b, &d) != nil {
		return ""
	}
	return strings.TrimSpace(d.Company)
}
