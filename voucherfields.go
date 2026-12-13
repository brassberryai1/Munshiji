// voucherfields.go - ek voucher ke apne field, jo pichhle sync me usi PC par
// aa chuke hain. Yahan koi request nahi jaati: sirf voucher-cache.json padha
// jata hai. Jo value Tally ne bheji thi wahi shabd-ba-shabd dikhti hai - koi
// jod-ghata nahi, koi "0" nahi.

package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// fieldNorm: Tally ek hi field ko kai shakal me likhta hai - VMETERTOTAL,
// VMETERTOTAL.LIST, UDF:VMETERTOTAL, VOUCHER.VMETERTOTAL. Sab ko ek naam par
// le aata hai, taaki naam badalne se value na chhoote.
func fieldNorm(k string) string {
	k = strings.ToLower(strings.TrimSpace(k))
	// Tally naam ke aage/peeche kuch jod deta hai - "VMETERTOTAL DESC",
	// "VMETERTOTAL.LIST", "UDF:VMETERTOTAL". Sab ek hi naam par aate hain.
	k = strings.Join(strings.Fields(k), " ")
	for _, p := range []string{"udf:", "voucher.", "vch."} {
		if strings.HasPrefix(k, p) {
			k = strings.TrimPrefix(k, p)
		}
	}
	for {
		changed := false
		for _, suf := range []string{" desc", ".list", ".value"} {
			if strings.HasSuffix(k, suf) {
				k = strings.TrimSuffix(k, suf)
				k = strings.TrimSpace(k)
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return k
}

// vchField: row me us naam ka field dhoondho. Doosra jawab: kis tag se mila,
// taaki screen par asli tag bhi dikh sake.
func vchField(row map[string]string, name string) (value, tag string, ok bool) {
	want := fieldNorm(name)
	for k, v := range row {
		if fieldNorm(k) != want {
			continue
		}
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		return v, k, true
	}
	return "", "", false
}

// udfValue: _udf me "SHGRANDTOTAL\t301.00" jaisi lines. Naam pehli line se
// milta hai; khaali value nahi ginti.
func udfValue(row map[string]string, name string) (string, bool) {
	raw := row["_udf"]
	if strings.TrimSpace(raw) == "" {
		return "", false
	}
	want := fieldNorm(name)
	for _, line := range strings.Split(raw, "\n") {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		if fieldNorm(parts[0]) != want {
			continue
		}
		if v := strings.TrimSpace(parts[1]); v != "" {
			return v, true
		}
	}
	return "", false
}

// sameVoucherNo: "SH/096/26-27", "sh/096/26-27", "SH-096-26-27" - ek hi.
func sameVoucherNo(a, b string) bool {
	norm := func(s string) string {
		s = strings.ToUpper(strings.TrimSpace(s))
		r := strings.NewReplacer("/", "", "-", "", " ", "", ".", "")
		return r.Replace(s)
	}
	if a == "" || b == "" {
		return false
	}
	return norm(a) == norm(b)
}

type voucherField struct {
	Name  string `json:"name"`  // jaisa maanga gaya
	Value string `json:"value"` // Tally ne jo bheja, wahi shabd
	Tag   string `json:"tag"`   // row me asli tag naam
	Found bool   `json:"found"`
}

type voucherFieldsOut struct {
	Number   string         `json:"number"` // jo dhoondha gaya
	Found    bool           `json:"found"`  // ye voucher data me hai
	SyncedAt string         `json:"synced_at"`
	Date     string         `json:"date"`
	Type     string         `json:"type"`
	Party    string         `json:"party"`
	Fields   []voucherField `json:"fields"`
	Note     string         `json:"note"`

	Source    string   `json:"source"`     // kahan se padha
	BagCount  int      `json:"bag_count"`  // kitni bori ki values mili
	BagsLine  string   `json:"bags_line"`  // wahi line jo screen banayegi
	TaxBase   string   `json:"tax_base"`   // GST ka base jo screen ne liya
	TaxSum    string   `json:"tax_sum"`    // CGST+SGST ki rakam
	GSTRate   string   `json:"gst_rate"`   // rate jo screen dikhayegi
	RawLines  []string `json:"raw_lines"`  // jaisa file me likha hai, waisa
	ExtractOK bool     `json:"extract_ok"` // poora nikal paya

	CachePath  string   `json:"cache_path"`  // sync ki file, poora path
	CacheOK    bool     `json:"cache_ok"`    // wo file mili
	DataPath   string   `json:"data_path"`   // data file jo screen padhti hai
	DataOK     bool     `json:"data_ok"`     // usme ye voucher hai
	UdfBlock   []string `json:"udf_block"`   // voucher ka apna field block, jaisa pada
	ItemUdf    string   `json:"item_udf"`    // item line par jo field text tha
	ItemUdfOK  bool     `json:"item_udf_ok"` // item line par field text tha ya nahi
	DataUdfOK  bool     `json:"data_udf_ok"` // data file wali item line par tha ya nahi
	BagsSource string   `json:"bags_source"` // bori values kahan se aayin
	Empty      []string `json:"empty"`       // kaun sa kadam khaali lauta
}

// fieldsWanted: wahi teen, jo Rajiv ke apne bill par chhapte hain.
var fieldsWanted = []string{"VMETERTOTAL", "SHGRANDTOTAL", "SHWEIGHTLESS", "SHWEIGHTLESST"}

// storedVoucherFields: pichhle sync ke data se ek voucher ke field.
// Kuch bhi na mile to Note me saaf shabdon me likha jaata hai - khaali ya 0 nahi.
func storedVoucherFields(number string) voucherFieldsOut {
	out := voucherFieldsOut{Number: number, Fields: []voucherField{}}
	for _, n := range fieldsWanted {
		out.Fields = append(out.Fields, voucherField{Name: n})
	}
	out.CachePath = vcachePath()
	out.DataPath = filepath.Join(privateDir(), OUT_FILE)
	c, ok := loadVCache()
	out.CacheOK = ok
	if !ok {
		out.Note = "No sync data on this PC yet. Run a sync once; this fills in by itself."
		out.Empty = append(out.Empty, "the sync file itself was not there")
		return out
	}
	out.SyncedAt = c.SavedAt
	var hit map[string]string
	for _, v := range c.Vouchers {
		if sameVoucherNo(pick(v, "vouchernumber", "voucher_number", "vno"), number) {
			hit = v
			break
		}
	}
	if hit == nil {
		out.Note = "That voucher is not in the data on this PC. It comes in with the next sync that covers its date."
		return out
	}
	out.Found = true
	out.Date = strings.TrimSpace(pick(hit, "date", "voucherdate"))
	if d := ymdOf(out.Date); d != "" {
		if f := tallyDate(d); f != "" {
			out.Date = f // 20260502 -> 02-May-2026, jaisa Tally me dikhta hai
		}
	}
	out.Type = strings.TrimSpace(pick(hit, "vouchertypename", "vouchertype", "type"))
	out.Party = strings.TrimSpace(pick(hit, "partyledgername", "partyledger", "party"))
	out.Source = "voucher-cache.json - the file the last sync wrote"
	for _, ln := range splitLines(hit["_udf"]) {
		if len(out.UdfBlock) >= 60 {
			out.UdfBlock = append(out.UdfBlock, "...")
			break
		}
		out.UdfBlock = append(out.UdfBlock, ln)
	}
	for _, ln := range splitLines(hit["_items"]) {
		f := strings.Split(ln, "\t")
		if len(f) > 5 && strings.TrimSpace(f[5]) != "" {
			out.ItemUdfOK = true
			if out.ItemUdf == "" {
				out.ItemUdf = strings.TrimSpace(f[5])
			}
		}
	}
	// Data file - wahi raasta jo voucher screen padhti hai, taaki comparison
	// sach ho. (File encrypted ho to seedha padha hi nahi ja sakta.)
	if plain, err := os.ReadFile(out.DataPath); err == nil {
		var d struct {
			Vouchers []VoucherFull `json:"vouchers"`
		}
		if json.Unmarshal(plain, &d) == nil {
			for _, dv := range d.Vouchers {
				if sameVoucherNo(dv.No, number) {
					out.DataOK = true
					for _, it := range dv.Items {
						if strings.TrimSpace(it.Udf) != "" {
							out.DataUdfOK = true
						}
					}
					break
				}
			}
		}
	}
	// Screen ka apna read: yahi batata hai ki wo voucher dikha payegi ya nahi.
	if !out.DataOK {
		for _, dv := range loadVouchers() {
			if sameVoucherNo(dv.No, number) {
				out.DataOK = true
				for _, it := range dv.Items {
					if strings.TrimSpace(it.Udf) != "" {
						out.DataUdfOK = true
					}
				}
				out.DataPath += " (or the read the voucher screen itself uses)"
				break
			}
		}
	}
	// Wajan ke chaar field, jaisa file me likha hai waisa hi.
	for _, ln := range splitLines(hit["_udf"]) {
		f := strings.SplitN(ln, "\t", 2)
		if len(f) != 2 {
			continue
		}
		for _, want := range fieldsWanted {
			if fieldNorm(f[0]) == fieldNorm(want) {
				out.RawLines = append(out.RawLines, strings.TrimSpace(f[0])+"\t"+strings.TrimSpace(f[1]))
			}
		}
	}
	any := false
	for i := range out.Fields {
		if v, tag, ok := vchField(hit, out.Fields[i].Name); ok {
			out.Fields[i].Value = v
			out.Fields[i].Tag = tag
			out.Fields[i].Found = true
			any = true
			continue
		}
		// Tally ke apne UDF voucher ke _udf me "NAAM<TAB>value" lines me rakhe
		// jaate hain. Wahan se bhi padho.
		if v, ok := udfValue(hit, out.Fields[i].Name); ok {
			out.Fields[i].Value = v
			out.Fields[i].Tag = "voucher field (_udf)"
			out.Fields[i].Found = true
			any = true
		}
	}
	if !any {
		out.Note = "This voucher came in the last sync, but Tally did not send these fields with it. Nothing is shown rather than a guess."
	}

	// Ab bilkul wahi raasta jo voucher screen chalti hai: isi cache row se
	// voucher banao, phir wahi hydrate + wahi GST nikaalo. Do raaste nahi.
	if vs, _, _ := buildVouchers([]map[string]string{hit}); len(vs) > 0 {
		v := vs[0]
		hydrateVoucher(&v)
		if v.Weight != nil {
			out.BagCount = v.Weight.BagCount
			out.BagsLine = v.Weight.BagsLine
		}
		if len(v.Items) > 0 {
			out.GSTRate = v.Items[0].GST
		}
		if base, ok := taxableBase(&v); ok {
			out.TaxBase = fmt.Sprintf("%.2f", base)
		}
		taxSum := 0.0
		for _, l := range v.Ledgers {
			if isTaxLedger(l.Name) {
				taxSum += math.Abs(l.Amount)
			}
		}
		if taxSum > 0 {
			out.TaxSum = fmt.Sprintf("%.2f", taxSum)
		}
		out.ExtractOK = out.BagCount > 0 && out.TaxBase != "" && out.TaxSum != ""
		switch {
		case out.BagCount > 0 && !out.ItemUdfOK:
			out.BagsSource = "this voucher's own field block (the saved item line carried no field text)"
		case out.BagCount > 0:
			out.BagsSource = "the saved item line"
		}
		if out.BagCount == 0 {
			out.Note = "The bag values could not be read from this voucher's stored lines. The voucher screen leaves the bag line out rather than showing a guess."
		}
	}
	if len(out.RawLines) == 0 {
		out.Empty = append(out.Empty, "no weight field lines in the voucher's field block")
	}
	if !out.ItemUdfOK {
		out.Empty = append(out.Empty, "no field text on the saved item line")
	}
	if out.BagCount == 0 {
		out.Empty = append(out.Empty, "no bag values found in either place")
	}
	if out.TaxBase == "" {
		out.Empty = append(out.Empty, "the taxable value could not be built")
	}
	if out.TaxSum == "" {
		out.Empty = append(out.Empty, "no CGST/SGST lines on the voucher")
	}
	if out.GSTRate == "" {
		out.Empty = append(out.Empty, "the GST rate did not settle")
	}
	return out
}
