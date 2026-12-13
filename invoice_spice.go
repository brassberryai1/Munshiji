//go:build !console

package main

// 1.68: Rajiv ka apna GST invoice format - A4, ek page.
//
// Ye page browser ke apne "Save as PDF" se PDF banta hai (@page A4 portrait),
// wahi tarika jo app ke baaki PDF ke liye chalta hai. Har figure voucher se
// aata hai; header, bank details, terms, declaration aur signature template
// ke hain. Charge line sirf tab chhapti hai jab wo us voucher par ho - khaali
// jagah khaali rehti hai, zero ya dash kabhi nahi.

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Header ke do chhote nishaan - font me glyph nahi, seedhe shape.
const icPin = `<svg class="ic" viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><path fill="#364D85" d="M12 2c-3.9 0-7 3.1-7 7 0 5.2 7 13 7 13s7-7.8 7-13c0-3.9-3.1-7-7-7zm0 9.4a2.4 2.4 0 1 1 0-4.8 2.4 2.4 0 0 1 0 4.8z"/></svg>`
const icPhone = `<svg class="ic" viewBox="0 0 24 24" xmlns="http://www.w3.org/2000/svg"><circle cx="12" cy="12" r="10.4" fill="none" stroke="#364D85" stroke-width="1.3"/><g transform="translate(12 12) scale(0.74) translate(-12 -12)"><path fill="#364D85" d="M6.62 10.79c1.44 2.83 3.76 5.14 6.59 6.59l2.2-2.2c.27-.27.67-.36 1.02-.24 1.12.37 2.33.57 3.57.57.55 0 1 .45 1 1V20c0 .55-.45 1-1 1-9.39 0-17-7.61-17-17 0-.55.45-1 1-1h3.5c.55 0 1 .45 1 1 0 1.25.2 2.45.57 3.57.11.35.03.74-.25 1.02l-2.2 2.2z"/></g></svg>`

func h(s interface{}) string { return html.EscapeString(strings.TrimSpace(asStr(s))) }

// numAny: Tally se aayi rakam string bhi ho sakti hai, number bhi.
func numAny(x interface{}) float64 {
	switch t := x.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case string:
		return num(t)
	}
	return 0
}

func inr(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	whole := int64(v*100 + 0.5)
	rupees := whole / 100
	paise := whole % 100
	s := strconv.FormatInt(rupees, 10)
	out := s
	if len(s) > 3 {
		head, tail := s[:len(s)-3], s[len(s)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		parts = append([]string{head}, parts...)
		out = strings.Join(parts, ",") + "," + tail
	}
	res := out + "." + fmt.Sprintf("%02d", paise)
	if neg {
		res = "(-)" + res
	}
	return res
}

var onesWords = []string{"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten",
	"Eleven", "Twelve", "Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen"}
var tensWords = []string{"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety"}

func twoDigits(n int) string {
	if n < 20 {
		return onesWords[n]
	}
	return tensWords[n/10] + map[bool]string{true: " " + onesWords[n%10], false: ""}[n%10 != 0]
}

func wordsIndian(n int64) string {
	if n == 0 {
		return "Zero"
	}
	parts := []string{}
	crore := n / 10000000
	n %= 10000000
	lakh := n / 100000
	n %= 100000
	thou := n / 1000
	n %= 1000
	hund := n / 100
	n %= 100
	if crore > 0 {
		parts = append(parts, wordsIndian(crore)+" Crore")
	}
	if lakh > 0 {
		parts = append(parts, twoDigits(int(lakh))+" Lakh")
	}
	if thou > 0 {
		parts = append(parts, twoDigits(int(thou))+" Thousand")
	}
	if hund > 0 {
		parts = append(parts, onesWords[hund]+" Hundred")
	}
	if n > 0 {
		parts = append(parts, twoDigits(int(n)))
	}
	return strings.Join(parts, " ")
}

func amountInWords(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	whole := int64(v)
	paise := int64((v-float64(whole))*100 + 0.5)
	s := wordsIndian(whole) + " Only"
	if paise > 0 {
		s = wordsIndian(whole) + " and " + twoDigits(int(paise)) + " Paise Only"
	}
	if neg {
		s = "Minus " + s
	}
	return s
}

type spItem struct {
	Bags    string
	Name    string
	HSN     string
	GST     string
	Nett    string
	Rate    string
	Gross   float64
	Weights []string
	Unit    string
}

type spVoucher struct {
	No, Date, Type, Party                          string
	Address, City, State, PGSTIN                   string
	Ref, Challan, EWay, LR, Transport, Dest, Due   string
	Broker                                         string
	Items                                          []spItem
	Charges                                        map[string]float64
	ChargeOrder                                    []string
	Gross, SubTotal, Taxable, Tax, RoundOff, Total float64
	// 1.69: tax ke teen head alag rakhe jaate hain, taaki HSN table wahi
	// figure dikhaye jo voucher ki ledger lines me hai.
	CGST, SGST, IGST        float64
	GrossWt, LessWt, NettWt string
	HSNRows                 []spHSN
}

type spHSN struct {
	HSN, Taxable, CGRate, CGAmt, SGRate, SGAmt, Total string
}

func spiceVoucherFrom(m map[string]interface{}) spVoucher {
	v := spVoucher{Charges: map[string]float64{}}
	v.No = asStr(m["no"])
	v.Date = asStr(m["date"])
	v.Type = asStr(m["type"])
	v.Party = asStr(m["party"])
	f := map[string]string{}
	if fm, ok := m["fields"].(map[string]interface{}); ok {
		for k, val := range fm {
			f[strings.ToLower(strings.TrimSpace(k))] = asStr(val)
		}
	}
	v.Address = f["address"]
	v.City = f["city"]
	v.State = f["state"]
	v.PGSTIN = f["party gstin"]
	v.Ref = f["reference"]
	v.Challan = f["challan no"]
	if v.Challan == "" {
		v.Challan = f["delivery note no(s)"]
	}
	v.EWay = f["e-way bill"]
	v.LR = f["l.r no"]
	v.Transport = f["transport"]
	v.Dest = f["destination"]
	v.Due = f["due date"]
	// 1.94: broker ka naam sirf naam wale UDF se. Pehle har "broker" wala UDF
	// chal jaata tha, isliye "DDINV_BROKERRATE" ka rate naam ki jagah chhap
	// raha tha - invoice par "Broker Name: 497.05". Ab rate/amount/commission
	// wale UDF chhod diye jaate hain, aur jo value sirf ank hai wo bhi.
	if u, ok := m["udf"].(map[string]interface{}); ok {
		keys := make([]string, 0, len(u))
		for k := range u {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			kl := strings.ToLower(k)
			if !strings.Contains(kl, "salesman") && !strings.Contains(kl, "broker") {
				continue
			}
			if brokerWordNotName(kl) {
				continue
			}
			val := strings.TrimSpace(asStr(u[k]))
			if val == "" || onlyDigits(val) {
				continue
			}
			v.Broker = val
			break
		}
	}
	// Broker Tally me aksar ek ledger hota hai, UDF nahi. Us voucher par jo
	// ledger aisa dikhta hai, uska naam hi broker ka naam hai - rakam nahi.
	if v.Broker == "" {
		if ls, ok := m["ledgers"].([]interface{}); ok {
			for _, l := range ls {
				lm, ok := l.(map[string]interface{})
				if !ok {
					continue
				}
				ln := strings.ToLower(strings.TrimSpace(asStr(lm["name"])))
				if !strings.Contains(ln, "broker") && !strings.Contains(ln, "arhatiya") && !strings.Contains(ln, "dalal") {
					continue
				}
				if brokerWordNotName(ln) {
					continue
				}
				v.Broker = strings.TrimSpace(asStr(lm["name"]))
				break
			}
		}
	}
	if items, ok := m["items"].([]interface{}); ok {
		for _, it := range items {
			im, ok := it.(map[string]interface{})
			if !ok {
				continue
			}
			si := spItem{
				Bags:  asStr(im["bags_count"]),
				Name:  asStr(im["item"]),
				HSN:   asStr(im["hsn"]),
				GST:   asStr(im["gst"]),
				Nett:  asStr(im["qty"]),
				Rate:  numText(im["rate"]),
				Gross: numAny(im["amount"]),
				Unit:  asStr(im["unit"]),
			}
			if bs, ok := im["bags"].([]interface{}); ok {
				for _, b := range bs {
					if bm, ok := b.(map[string]interface{}); ok {
						if w := asStr(bm["weight"]); w != "" {
							si.Weights = append(si.Weights, w)
						}
					}
				}
			}
			if si.Bags == "" && len(si.Weights) > 0 {
				si.Bags = strconv.Itoa(len(si.Weights))
			}
			v.Items = append(v.Items, si)
			v.Gross += si.Gross
		}
	}
	if w, ok := m["weight"].(map[string]interface{}); ok {
		v.GrossWt = asStr(w["gross"])
		v.LessWt = asStr(w["less_total"])
		v.NettWt = asStr(w["nett"])
	}
	// charges: v.bill se, kram wahi jo bill par hai
	if bl, ok := m["bill"].([]interface{}); ok {
		for _, r := range bl {
			rm, ok := r.(map[string]interface{})
			if !ok {
				continue
			}
			label := asStr(rm["label"])
			val := numAny(rm["value"])
			low := strings.ToLower(label)
			switch {
			case strings.Contains(low, "packing"), strings.Contains(low, "labour"),
				strings.Contains(low, "dalali"), strings.Contains(low, "brokerage"),
				strings.Contains(low, "cgst"), strings.Contains(low, "sgst"),
				strings.Contains(low, "igst"), strings.Contains(low, "round off"):
				if _, seen := v.Charges[label]; !seen {
					v.ChargeOrder = append(v.ChargeOrder, label)
				}
				v.Charges[label] = val
				switch {
				case strings.Contains(low, "cgst"):
					v.CGST += val
					v.Tax += val
				case strings.Contains(low, "sgst"):
					v.SGST += val
					v.Tax += val
				case strings.Contains(low, "igst"):
					v.IGST += val
					v.Tax += val
				}
				if strings.Contains(low, "round off") {
					v.RoundOff = val
				}
			case strings.Contains(low, "invoice total"):
				v.Total = val
			case strings.Contains(low, "gross amount"):
				// item lines se hi jodte hain
			}
		}
	}
	v.SubTotal = v.Gross
	v.Taxable = v.Gross
	for _, lbl := range v.ChargeOrder {
		low := strings.ToLower(lbl)
		if strings.Contains(low, "packing") || strings.Contains(low, "labour") {
			v.Taxable += v.Charges[lbl]
		}
	}
	if v.Total == 0 {
		v.Total = v.Taxable + v.Tax + v.RoundOff
	}
	// HSN summary: ek row per HSN
	byHSN := map[string]*spHSN{}
	order := []string{}
	for _, it := range v.Items {
		key := it.HSN
		if _, ok := byHSN[key]; !ok {
			byHSN[key] = &spHSN{HSN: key}
			order = append(order, key)
		}
		byHSN[key].Taxable = inr(it.Gross)
	}
	// 1.68: taxable = item lines + wo charges jo taxable hain (Packing,
	// Labour, Dalali). Tally bhi inhe taxable me jodta hai; tax inhi par
	// lagta hai. Charges na hon to taxable sirf item lines.
	taxableExtra := 0.0
	for lbl, val := range v.Charges {
		low := strings.ToLower(lbl)
		if strings.Contains(low, "packing") || strings.Contains(low, "labour") ||
			strings.Contains(low, "dalali") || strings.Contains(low, "brokerage") {
			taxableExtra += val
		}
	}
	if taxableExtra != 0 && len(order) > 0 {
		share := taxableExtra / float64(len(order))
		for _, k := range order {
			byHSN[k].Taxable = inr(num(byHSN[k].Taxable) + share)
		}
	}
	sort.Strings(order)
	for _, k := range order {
		row := byHSN[k]
		var rate float64
		for _, it := range v.Items {
			if it.HSN == k {
				rate, _ = strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(it.GST, "%")), 64)
				break
			}
		}
		half := rate / 2
		row.CGRate = fmt.Sprintf("%.2f%%", half)
		row.SGRate = row.CGRate
		// 1.69: HSN table ka tax voucher ki apni CGST/SGST lines se aata hai,
		// rate se dobara nahi gina jaata. Jis voucher me tax line hi nahi,
		// wahan amount khaali chhapta hai - banaya hua tax kabhi nahi.
		v.HSNRows = append(v.HSNRows, *row)
	}
	// 1.69: HSN rows ka tax voucher ki asli CGST/SGST lines se bhara jaata
	// hai, taxable value ke hisse se. Aakhri row par farak adjust hota hai
	// taaki jod bilkul Tally ke figure ke barabar rahe.
	if v.CGST != 0 || v.SGST != 0 {
		taxableAll := 0.0
		for _, r := range v.HSNRows {
			taxableAll += numAny(r.Taxable)
		}
		if taxableAll > 0 {
			var cgDone, sgDone float64
			for i := range v.HSNRows {
				row := &v.HSNRows[i]
				var cg, sg float64
				if i == len(v.HSNRows)-1 {
					cg = round2(v.CGST - cgDone)
					sg = round2(v.SGST - sgDone)
				} else {
					share := numAny(row.Taxable) / taxableAll
					cg = round2(v.CGST * share)
					sg = round2(v.SGST * share)
				}
				cgDone += cg
				sgDone += sg
				row.CGAmt = inr(cg)
				row.SGAmt = inr(sg)
				row.Total = inr(cg + sg)
			}
		}
	}
	return v
}

func round2(f float64) float64 {
	if f >= 0 {
		return float64(int64(f*100+0.5)) / 100
	}
	return float64(int64(f*100-0.5)) / 100
}

// spiceVoucherMaps: payload do jagah se aata hai - sync ke turant baad memory
// se, jahan "vouchers" []VoucherFull hota hai, aur app dobara khulne par file
// se, jahan wo []interface{} hota hai. Pehle sirf doosri shakal padhi jaati
// thi, isliye sync ke baad har invoice page "not in the saved data" deta tha.
// Ab dono ek hi shakal me aate hain.
// 1.95: pre-printed page ke do naap, uske apne letterhead invoice se naape hue.
// Top 36.5mm: uske PDF me title 36.6mm par chhapta hai aur letterhead ki aakhri
// syaahi 35.6mm par khatam hoti hai - isliye title wahin se shuru hota hai.
// Neeche 15mm: uska ribbon paper par pehle se chhapa hai aur 12mm tak leta hai.
func pageStyle(pre bool) string {
	if !pre {
		return `"`
	}
	return `" style="padding-top:36.5mm;padding-bottom:15mm`
}

func titleStyle(pre bool) string {
	if !pre {
		return `"`
	}
	return `" style="margin-top:0`
}

// invoiceFormatFrom: "pre" = pre-printed paper, baaki sab "full". URL ka f=
// pehle, warna Settings me chuna hua format (profile.json), warna full.
func invoiceFormatFrom(f string) (pre bool) {
	pr := loadSpiceProfile()
	f = strings.ToLower(strings.TrimSpace(f))
	if f == "" {
		f = pr.InvFormat
	}
	return f == "pre"
}

// brokerWordNotName: ye lafz naam ka hissa hote hain par khud naam nahi -
// rate, amount, commission, aur Dalali/Brokerage jaisi charge ledger.
func brokerWordNotName(kl string) bool {
	for _, bad := range []string{"rate", "amt", "amount", "comm", "dalali", "brokerage", "%", "total", "value"} {
		if strings.Contains(kl, bad) {
			return true
		}
	}
	return false
}

// onlyDigits: "497.05", "1,250.00" - aisa value naam nahi ho sakta.
func onlyDigits(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	for _, r := range s {
		if (r >= '0' && r <= '9') || r == '.' || r == ',' || r == ' ' || r == '\u00a0' {
			continue
		}
		return false
	}
	return true
}

func spiceVoucherMaps(payload map[string]interface{}) []map[string]interface{} {
	switch vs := payload["vouchers"].(type) {
	case []interface{}:
		out := make([]map[string]interface{}, 0, len(vs))
		for _, x := range vs {
			if m, ok := x.(map[string]interface{}); ok {
				out = append(out, m)
			}
		}
		return out
	case []VoucherFull:
		out := make([]map[string]interface{}, 0, len(vs))
		for _, v := range vs {
			b, err := json.Marshal(v)
			if err != nil {
				continue
			}
			var m map[string]interface{}
			if json.Unmarshal(b, &m) == nil {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

// spiceSameNo: voucher number ki tulna - case, aage-peeche ki jagah aur beech
// ki extra jagah sab ignore. "SH/097/26-27 " aur "sh/097/26-27" ek hi hain.
func spiceSameNo(a, b string) bool {
	norm := func(s string) string {
		s = strings.ReplaceAll(strings.TrimSpace(s), "\u00a0", " ")
		return strings.Join(strings.Fields(s), "")
	}
	na, nb := norm(a), norm(b)
	if na == "" || nb == "" {
		return false
	}
	return strings.EqualFold(na, nb)
}

func spiceInvoiceHandler(w http.ResponseWriter, r *http.Request) {
	payload, _ := currentPayload()
	if payload == nil {
		http.Error(w, "No saved data yet. Run a sync first.", http.StatusNotFound)
		return
	}
	key := strings.TrimSpace(r.URL.Query().Get("v"))
	day := strings.TrimSpace(r.URL.Query().Get("d"))
	var chosen map[string]interface{}
	for _, m := range spiceVoucherMaps(payload) {
		d := asStr(m["date_iso"])
		no := asStr(m["no"])
		// 1.68: pehle poora key (date|no|amount), phir sirf number,
		// phir sirf date - jo mile wahi. Number ki tulna se pehle dono
		// taraf ki khaali jagah hataai jaati hai: Tally ke XML me number
		// ke aage-peeche space aa jaata hai aur URL me wo dikhta nahi.
		full := d + "|" + strings.TrimSpace(no) + "|" + fmt.Sprintf("%.0f", num(asStr(m["amount"])))
		switch {
		case key == "":
			chosen = m
		case key == full:
			chosen = m
		case spiceSameNo(key, no) && (day == "" || day == d):
			chosen = m
		case day != "" && spiceSameNo(key, no):
			chosen = m
		}
		if chosen != nil {
			break
		}
	}
	if chosen == nil {
		http.Error(w, "That voucher is not in the saved data.", http.StatusNotFound)
		return
	}
	v := spiceVoucherFrom(chosen)
	pre := invoiceFormatFrom(r.URL.Query().Get("f"))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, spiceInvoiceHTMLFor(v, pre))
}

func spiceInvoiceHTML(v spVoucher) string { return spiceInvoiceHTMLFor(v, false) }

// 1.95: do format. "full" = poora letterhead wala page (jaisa 1.68 se tha).
// "pre" = pre-printed paper ke liye: company ka block chhapta hi nahi, upar
// utni jagah khaali rehti hai jitni uske apne letterhead ne li hai, aur neeche
// ka ribbon bhi nahi - wo bhi uske paper par pehle se chhapa hai.
func spiceInvoiceHTMLFor(v spVoucher, pre bool) string {
	var b strings.Builder
	pr := loadSpiceProfile()
	logo, sign := pr.Logo, pr.Sign

	b.WriteString(`<!doctype html><html><head><meta charset="utf-8">
<title>GST INVOICE ` + h(v.No) + `</title>
<style>
@page { size: A4 portrait; margin: 0 }
* { box-sizing: border-box }
body { margin:0; background:#eef1f5; font-family: "DejaVu Sans", Arial, sans-serif; color:#111 }
.page { width:210mm; height:297mm; background:#fff; margin:0 auto; padding:7mm 8mm 13mm 8mm; position:relative; overflow:hidden }
.wm { position:absolute; inset:0; display:flex; align-items:center; justify-content:center; opacity:.05; pointer-events:none; z-index:0 }
.page > *:not(.wm) { position:relative }
.wm img { width:100%; height:100%; object-fit:cover; opacity:1 }
.hdr { display:flex; align-items:flex-start; gap:5mm; position:relative; justify-content:space-between }
.logo { width:43% }
.logo img { width:100% }
.mid { flex:1 }
.titlebar { text-align:center; font-weight:700; font-size:12.5pt; letter-spacing:.4mm; margin:5.5mm 0 1.2mm }
.title { font-size:15pt; font-weight:800; letter-spacing:3px; margin-top:6mm }
.rule { height:1.2px; background:#111; margin:2mm 0 0 0 }
.rightcol { display:flex; align-items:stretch; margin-left:auto }
.contact { width:66mm; font-size:7.6pt; line-height:1.5; border-left:1px solid #111; padding-left:3mm }
.contact .ic { width:3.4mm; height:3.4mm; flex:none; margin-top:.15mm }
.contact div { display:flex; gap:1.6mm }
.contact b { font-weight:700 }
.bar { width:4mm; margin-left:2mm; background:linear-gradient(#c0392b,#2f6fd0) }
.gstinrow { display:flex; justify-content:space-between; font-size:8.4pt; font-weight:700; margin-top:2mm }
.boxes { display:flex; border:1px solid #111; margin-top:1.5mm }
.boxL { width:58%; border-right:1px solid #111 }
.boxR { width:42% }
.cap { background:#e6e6e6; font-weight:700; font-size:8pt; padding:1mm 1.6mm; border-bottom:1px solid #111 }
.row2 { display:flex; border-bottom:1px solid #cfcfcf; font-size:7.8pt; min-height:5.2mm }
.row2:last-child { border-bottom:none }
.lab { width:24mm; padding:.9mm 1.6mm; color:#222; white-space:nowrap; flex:none }
.boxR .lab { width:auto; flex:none; padding-right:1mm }
/* 1.69: value apne cell se bahar nahi jaata - na padosi label par, na
   agli line par. Jagah kam ho to type chhota hota hai, wrap nahi. */
.val { flex:1 1 auto; min-width:0; padding:.9mm 1.6mm; font-weight:600; font-size:7.6pt; white-space:nowrap; overflow:hidden }
.row2 .half { display:flex; width:50%; min-width:0; border-right:1px solid #cfcfcf }
.row2 .half:last-child { border-right:none }
.items { width:100%; border-collapse:collapse; margin-top:0; table-layout:fixed }
.items th { background:#e6e6e6; border:1px solid #111; font-size:7.4pt; padding:1mm .8mm; text-align:center; font-weight:700 }
.items td { border-left:1px solid #111; border-right:1px solid #111; font-size:7.8pt; padding:1mm 1.2mm; vertical-align:top }
.items td.num { text-align:right }
.items tr.fill td { height:26mm; border-bottom:none }
.items tr.subtotal td { border-top:1px solid #111; border-bottom:1px solid #111; font-size:8.4pt; font-weight:700 }
.wt { background:#eaf3fb; font-size:7pt; color:#222; padding:.8mm 1.2mm; margin-top:.8mm }
.wtblock { text-align:right; font-size:7.6pt; margin-top:1mm; line-height:1.5 }
.filler { height:46mm }
.subtotal td { border-top:1px solid #111; border-bottom:1px solid #111; font-size:8.4pt; font-weight:700 }
.two { display:flex; border:1px solid #111; border-top:none }
.terms { width:66%; border-right:1px solid #111; padding:1.4mm 2mm; font-size:7.4pt; line-height:1.5 }
.terms b { font-size:7.8pt }
.charges { width:34%; padding:1.2mm 2mm; font-size:7.8pt }
.charges div { display:flex; justify-content:flex-end; align-items:baseline; line-height:1.75 }
.charges div > span:first-child { text-align:right }
.charges .amt { font-weight:700; min-width:22mm; text-align:right; margin-left:2mm }
.words { display:flex; border:1px solid #111; border-top:none; align-items:center }
.wordsL { width:66%; padding:1.6mm 2mm; font-size:8.6pt; font-weight:700; border-right:1px solid #111 }
.wordsR { width:34%; padding:1.4mm 2mm; display:flex; justify-content:space-between; align-items:center; font-weight:800 }
.wordsR .big { font-size:11pt }
.hsn { width:100%; border-collapse:collapse; margin-top:0; table-layout:fixed }
.hsn th, .hsn td { border:1px solid #111; font-size:7.2pt; padding:.8mm 1mm }
.hsn th { background:#e6e6e6; text-align:center; font-weight:700 }
.hsn td.num { text-align:right }
.foot { display:flex; margin-top:1.5mm; font-size:7.2pt; gap:3mm; position:relative; z-index:2; align-items:flex-start }
.leftcol { width:101mm }
.bankpanel { border:1px solid #c9b98a; background:#fbf8ee }
.bankpanel .bh { background:#b3922e; color:#fff; font-weight:700; font-size:8pt; letter-spacing:.6px; padding:1.5mm 2.4mm }
.bankpanel .bb { padding:1.6mm 2.4mm 1.8mm }
.bankpanel .r { display:flex; justify-content:space-between; gap:4mm; padding:.55mm 0 }
.bankpanel .r .l { color:#7a7365 }
.bankpanel .r .v { font-weight:700; color:#111; text-align:right }
.bankpanel .cheque { border-top:1px solid #c9b98a; margin-top:1.4mm; padding-top:1.2mm; font-style:italic; color:#5f5a4e }
.qrblock { width:32mm; flex:none; text-align:center }
.qrblock .amt { font-weight:700; font-size:9pt; margin-bottom:1.2mm }
.qrblock .qbox { width:27.2mm; box-sizing:border-box; border:1px solid #b3922e; border-radius:2mm; padding:1.6mm; background:#fff; margin:0 auto }
.qrblock .qbox svg { display:block; width:24mm; height:24mm }
.qrblock .cap { width:27.2mm; box-sizing:border-box; padding:1mm .6mm; font-size:6pt; font-weight:700; letter-spacing:0; white-space:nowrap; margin:1.2mm auto 0; color:#3a3a3a; text-align:center }
.foot .decl { margin-top:1.6mm }
.bank { width:47%; padding-left:11.5mm }
.bank .bname { background:#e6e6e6; display:inline-block; padding:.6mm 1.8mm; font-weight:700; font-size:8pt }
.bank .cap2 { background:#e6e6e6; font-weight:700; padding:.8mm 1.6mm; display:inline-block; font-size:7.4pt }
.bank b { font-size:8pt }
.bank div { line-height:1.6 }
.bank .nowrap { white-space:nowrap }
.qr { width:13%; text-align:center }
.qr img { width:24mm; border:1px solid #111; padding:1mm }
.sign { width:26%; text-align:center; margin-left:auto }
.sign .for { font-weight:700; font-size:8pt }
.sign .forimg { width:40mm; display:block; margin:2.6mm auto 1mm }
.coname { font-weight:700; font-size:12pt; line-height:1.15 }
.sign img.sig { width:40mm; margin:-1.5mm auto 0; display:block }
.sign .auth { font-weight:700; font-size:8pt }
.decl { margin-top:1mm; font-size:6.7pt; line-height:1.35 }
/* 1.68: neeche ka navy ribbon - beech me utha hua tab, dono taraf grey wedge,
   aur page ke kinaron se thoda andar. */
.page > .ribbon { position:absolute !important; left:-8mm !important; right:-8mm !important; bottom:0 !important; z-index:3; pointer-events:none }
.ribbon img { width:100%; display:block }
.rtext { position:absolute; left:0; right:0; bottom:5mm; text-align:center; color:#fff; font-size:9.6pt; letter-spacing:.3px }
.rbar { position:absolute; left:0; right:0; bottom:0; height:5mm; background:#1b2a5b }
.rtab { position:absolute; left:50%; transform:translateX(-50%); bottom:0; width:47%; height:11.5mm; background:#1b2a5b;
  clip-path:polygon(9% 0, 91% 0, 100% 100%, 0 100%); display:flex; align-items:flex-end; justify-content:center;
  padding-bottom:1.1mm; color:#fff; font-size:8.6pt; letter-spacing:.2px }
.rwedge { position:absolute; bottom:0; height:5mm; width:9%; background:#b9b9b9 }
.rwedge.l { left:22.5% }
.rwedge.r { right:22.5% }
.small { font-size:6.6pt; color:#333; line-height:1.5 }
/* 1.94: letterhead is PC par nahi bhara - page chup-chaap khaali chhapta tha. */
.nodet { border:1px solid #b23b2e; background:#fdf3f1; color:#8c2318; font-size:8pt; font-weight:600;
  padding:1.8mm 2.2mm; margin:0 0 2.4mm; line-height:1.4 }
.nodet b { font-weight:800 }
/* 1.95: pre-printed page par FSSAI title ki hi line par, daayen. */
.titlebar{position:relative}
.prefssai{position:absolute;right:0;bottom:2px;font-size:8.4pt;font-weight:700;letter-spacing:0}
</style></head><body><div class="page` + pageStyle(pre) + `">`)

	if logo != "" && !pre {
		b.WriteString(`<div class="wm"><img src="` + logo + `"></div>`)
	}

	// 1.94: agar letterhead is PC par nahi bhara, to page bina letterhead ke
	// chhapta tha aur kuch batata nahi tha. Ab upar ek saaf line - jahan se
	// details bhar sakta hai, wo bhi likha hua. Pre-printed page par ye line
	// nahi aati: wahan letterhead jaan-boojh kar nahi chhapta.
	if !pre && pr.Name == "" && pr.Logo == "" {
		b.WriteString(`<div class="nodet"><b>Spice House details are not filled in on this PC</b>, so this page prints without the letterhead, bank details and signature. Fill them in Settings &gt; Spice House invoice, or copy the spice-invoice folder into: ` + h(spiceDir()) + `</div>`)
	}

	// header - pre-printed paper par company ka block chhapta hi nahi
	if !pre {
		b.WriteString(`<div class="hdr">
  <div class="logo">`)
		if logo != "" {
			b.WriteString(`<img src="` + logo + `">`)
		} else {
			b.WriteString(`<div class="coname">` + h(pr.Name) + `</div>`)
		}
		b.WriteString(`</div>
  <div class="rightcol"><div class="contact">`)
		if pr.Address != "" {
			b.WriteString(`<div>` + icPin + `<span>` + h(pr.Address) + `</span></div>`)
		}
		if pr.Phone1 != "" || pr.Phone2 != "" {
			ph := h(pr.Phone1)
			if pr.Phone2 != "" {
				if ph != "" {
					ph += "<br>"
				}
				ph += h(pr.Phone2)
			}
			b.WriteString(`<div>` + icPhone + `<span>` + ph + `</span></div>`)
		}
		if pr.FSSAI != "" {
			b.WriteString(`<div><b>FSSAI : ` + h(pr.FSSAI) + `</b></div>`)
		}
		b.WriteString(`</div><div class="bar"></div></div>
</div>`)
	}
	// 1.95: pre-printed page par title page ke top se 36.5mm neeche shuru hota
	// hai (uske apne letterhead invoice me title 36.6mm par chhapta hai). FSSAI
	// usi line par daayen - jaisa uske bill par hai. GSTIN agli line par.
	b.WriteString(`<div class="titlebar` + titleStyle(pre) + `">GST INVOICE`)
	if pre && pr.FSSAI != "" {
		b.WriteString(`<span class="prefssai">FSSAI : ` + h(pr.FSSAI) + `</span>`)
	}
	b.WriteString(`</div>
<div class="rule"></div>
<div class="gstinrow"><div>`)
	if pr.GSTIN != "" {
		b.WriteString(`GSTIN/UIN : ` + h(pr.GSTIN))
	}
	b.WriteString(`</div><div>ORIGINAL FOR RECIPIENT</div></div>`)

	// boxes
	b.WriteString(`<div class="boxes"><div class="boxL">
  <div class="cap">Billed To :</div>
  <div class="row2"><div class="lab">Buyer :</div><div class="val">` + h(v.Party) + `</div></div>
  <div class="row2"><div class="lab">Address :</div><div class="val">` + h(v.Address) + `</div></div>
  <div class="row2"><div class="half"><div class="lab">City :</div><div class="val">` + h(v.City) + `</div></div>
    <div class="half"><div class="lab">State :</div><div class="val">` + h(v.State) + `</div></div></div>
  <div class="row2"><div class="half"><div class="lab">GSTIN No :</div><div class="val">` + h(v.PGSTIN) + `</div></div>
    <div class="half"><div class="lab">State Code :</div><div class="val">` + h(stateCode(v.PGSTIN)) + `</div></div></div>
  <div class="row2"><div class="lab">Broker Name:</div><div class="val">` + h(v.Broker) + `</div></div>
</div><div class="boxR">
  <div class="cap">Reference :</div>
  <!-- 1.69: challan, e-way bill, transport aur destination ko poori chaudai
       milti hai. Aadhi jagah par lamba number padosi label par chadh jaata tha. -->
  <div class="row2"><div class="half"><div class="lab">Invoice No :</div><div class="val">` + h(v.No) + `</div></div>
    <div class="half"><div class="lab">Date :</div><div class="val">` + h(v.Date) + `</div></div></div>
  <div class="row2"><div class="lab">Challan No :</div><div class="val">` + h(v.Challan) + `</div></div>
  <div class="row2"><div class="half"><div class="lab">Due Date :</div><div class="val">` + h(v.Due) + `</div></div>
    <div class="half"><div class="lab">L.R No :</div><div class="val">` + h(v.LR) + `</div></div></div>
  <div class="row2"><div class="lab">E-Way Bill No. :</div><div class="val">` + h(v.EWay) + `</div></div>
  <div class="row2"><div class="lab">Transport :</div><div class="val">` + h(v.Transport) + `</div></div>
  <div class="row2"><div class="lab">Destination :</div><div class="val">` + h(v.Dest) + `</div></div>
</div></div>`)

	// items
	b.WriteString(`<table class="items"><colgroup><col style="width:9%"><col style="width:35%"><col style="width:11%"><col style="width:7%"><col style="width:11%"><col style="width:12%"><col style="width:15%"></colgroup>
<thead><tr><th>No. Of<br>Bags</th><th>Item<br>Description</th><th>HSN<br>Code</th><th>GST<br>%</th><th>Nett<br>Kgs.</th><th>Rate</th><th>Gross<br>Amount</th></tr></thead><tbody>`)
	for _, it := range v.Items {
		b.WriteString(`<tr><td class="num">` + h(it.Bags) + `</td><td>`)
		b.WriteString(`<div style="display:flex;justify-content:space-between"><span>` + h(it.Name) + `</span></div>`)
		if len(it.Weights) > 0 {
			b.WriteString(`<div class="wt">` + h(strings.Join(it.Weights, ", ")) + `</div>`)
		}
		wt := ""
		if v.GrossWt != "" {
			wt += "Gross Wt : " + v.GrossWt + " Kgs.<br>"
		}
		if v.LessWt != "" {
			wt += "less : " + v.LessWt + " Kgs.<br>"
		}
		if v.NettWt != "" {
			wt += "Net Wt : " + v.NettWt + " Kgs."
		}
		if wt != "" {
			b.WriteString(`<div class="wtblock">` + wt + `</div>`)
		}
		b.WriteString(`</td><td class="num">` + h(it.HSN) + `</td><td class="num">` + h(gstText(it.GST)) + `</td><td class="num">` + h(nettCell(v, it)) + `</td><td class="num">` + h(rateCell(it)) + `</td><td class="num">` + inr(it.Gross) + `</td></tr>`)
	}
	// 1.68: khaali body bhi usi table ke andar rehti hai, isliye column ki
	// lakeerein neeche Sub Total tak chalti hain aur bahar ka border band
	// rehta hai - jaisa bill par hota hai.
	b.WriteString(`<tr class="fill"><td></td><td></td><td></td><td></td><td></td><td></td><td></td></tr>`)
	b.WriteString(`<tr class="subtotal"><td colspan="6" style="text-align:right;border-left:1px solid #111;border-right:1px solid #111">Sub Total</td><td class="num">` + inr(v.SubTotal) + `</td></tr>`)
	b.WriteString(`</tbody></table>`)

	// terms + charges
	b.WriteString(`<div class="two"><div class="terms"><b>Terms &amp; Conditions :</b><br>
1. Payment to be made by A/c Payee's Cheque / DD only, Payable at Ahmedabad<br>
2. Payment should be made within 7 days from the date of invoice<br>
3. Interest @24 % per annum will be charged after due date</div><div class="charges">`)
	// 1.68: charges ka kram wahi jo bill par hai. Packing, CGST aur SGST har
	// invoice par chhapte hain; Labour aur Brokerage sirf tab jab us voucher
	// par hon; Round Off sirf tab jab sach me farq ho. Jahan figure nahi,
	// wahan khaali - zero ya dash kabhi nahi.
	charge := func(want ...string) (float64, bool) {
		for _, lbl := range v.ChargeOrder {
			low := strings.ToLower(lbl)
			for _, w := range want {
				if strings.Contains(low, w) {
					return v.Charges[lbl], true
				}
			}
		}
		return 0, false
	}
	row := func(label string, val float64, ok bool) {
		b.WriteString(`<div><span>` + h(label) + `</span><span class="amt">`)
		if ok {
			if val < 0 {
				b.WriteString("(-)" + inr(-val))
			} else {
				b.WriteString(inr(val))
			}
		}
		b.WriteString(`</span></div>`)
	}
	// 1.69: jo charge voucher par hai wahi chhapta hai. Khaali label ke saath
	// koi row nahi - warna bill par aisi line dikhti hai jiska koi figure nahi.
	if val, ok := charge("packing"); ok {
		row("Packing Charges", val, true)
	}
	if val, ok := charge("labour"); ok {
		row("Labour Charges", val, true)
	}
	if val, ok := charge("dalali", "brokerage"); ok {
		row("Dalali (Brokerage)", val, true)
	}
	if val, ok := charge("cgst"); ok {
		row("CGST", val, true)
	}
	if val, ok := charge("sgst"); ok {
		row("SGST", val, true)
	}
	if val, ok := charge("igst"); ok {
		row("IGST", val, true)
	}
	if val, ok := charge("round off"); ok && val != 0 {
		row("Round Off", val, true)
	}
	b.WriteString(`</div></div>`)

	// words + total
	b.WriteString(`<div class="words"><div class="wordsL">&#96; ` + h(amountInWords(v.Total)) + `</div>
<div class="wordsR"><span>INVOICE TOTAL</span><span class="big">` + inr(v.Total) + `</span></div></div>`)

	// HSN summary
	if v.IGST > 0 {
		// 1.69: interstate voucher par IGST ek hi line hoti hai, isliye table
		// bhi ek hi tax group dikhata hai. Rate aur amount dono Tally ki
		// apni IGST line se aate hain.
		b.WriteString(`<table class="hsn"><colgroup><col style="width:26%"><col style="width:20%"><col style="width:14%"><col style="width:20%"><col style="width:20%"></colgroup>
<thead><tr><th>HSN/SAC</th><th>Taxable<br>Value</th><th>IGST<br>Rate</th><th>IGST<br>Amount</th><th>Total<br>Tax Amount</th></tr></thead><tbody>`)
		taxableAll := 0.0
		for _, r := range v.HSNRows {
			taxableAll += numAny(r.Taxable)
		}
		rate := ""
		if taxableAll > 0 {
			rate = fmt.Sprintf("%.2f%%", round2(v.IGST*100/taxableAll))
		}
		var done float64
		for i, r := range v.HSNRows {
			var amt float64
			if i == len(v.HSNRows)-1 || taxableAll <= 0 {
				amt = round2(v.IGST - done)
			} else {
				amt = round2(v.IGST * numAny(r.Taxable) / taxableAll)
			}
			done += amt
			b.WriteString(`<tr><td>` + h(r.HSN) + `</td><td class="num">` + h(r.Taxable) + `</td><td class="num">` + h(rate) + `</td><td class="num">` + inr(amt) + `</td><td class="num">` + inr(amt) + `</td></tr>`)
		}
		b.WriteString(`<tr class="hnstot"><td style="font-weight:700">Total</td><td class="num" style="font-weight:700">` + inr(v.Taxable) + `</td><td></td><td class="num" style="font-weight:700">` + inr(v.IGST) + `</td><td class="num" style="font-weight:700">` + inr(v.IGST) + `</td></tr></tbody></table>`)
	} else {
		b.WriteString(`<table class="hsn"><colgroup><col style="width:22%"><col style="width:16%"><col style="width:12%"><col style="width:16%"><col style="width:12%"><col style="width:12%"><col style="width:10%"></colgroup>
<thead><tr><th>HSN/SAC</th><th>Taxable<br>Value</th><th colspan="2">CGST</th><th colspan="2">SGST/UTGST</th><th>Total<br>Tax Amount</th></tr>
<tr><th></th><th></th><th>Rate</th><th>Amount</th><th>Rate</th><th>Amount</th><th></th></tr></thead><tbody>`)
		for _, r := range v.HSNRows {
			b.WriteString(`<tr><td>` + h(r.HSN) + `</td><td class="num">` + h(r.Taxable) + `</td><td class="num">` + h(r.CGRate) + `</td><td class="num">` + h(r.CGAmt) + `</td><td class="num">` + h(r.SGRate) + `</td><td class="num">` + h(r.SGAmt) + `</td><td class="num">` + h(r.Total) + `</td></tr>`)
		}
		// Total tax = CGST + SGST ka jod. Tally bhi dono halves ko alag gol karta
		// hai, isliye jod unhi ka hota hai - rate se dobara ginne par ek paisa
		// idhar-udhar aa jaata hai.
		taxTotal := 0.0
		for _, r := range v.HSNRows {
			taxTotal += num(r.CGAmt) + num(r.SGAmt)
		}
		if v.Tax > 0 {
			taxTotal = v.Tax
		}
		// 1.68: Total row me taxable ka jod bhi - jaisa bill par hota hai.
		taxableTotal := 0.0
		cgTotal, sgTotal := 0.0, 0.0
		for _, r := range v.HSNRows {
			taxableTotal += numAny(r.Taxable)
			cgTotal += numAny(r.CGAmt)
			sgTotal += numAny(r.SGAmt)
		}
		if taxableTotal == 0 {
			taxableTotal = v.Taxable
		}
		// 1.69: jis voucher par tax line hi nahi, wahan total row me 0.00 nahi -
		// khaali. Zero bhi ek figure hai, aur ye Tally ka figure nahi hai.
		cell := func(f float64) string {
			if v.Tax == 0 && f == 0 {
				return ""
			}
			return inr(f)
		}
		tot := `<tr class="hnstot"><td style="font-weight:700">Total</td>`
		tot += `<td class="num" style="font-weight:700">` + inr(taxableTotal) + `</td>`
		tot += `<td></td><td class="num" style="font-weight:700">` + cell(cgTotal) + `</td>`
		tot += `<td></td><td class="num" style="font-weight:700">` + cell(sgTotal) + `</td>`
		tot += `<td class="num" style="font-weight:700">` + cell(taxTotal) + `</td></tr></tbody></table>`
		b.WriteString(tot)
	}

	// footer: bank panel (jaise rent bill par), UPI QR, signature
	b.WriteString(`<div class="foot"><div class="leftcol">`)
	if pr.Bank != "" || pr.ACNo != "" || pr.Branch != "" || pr.IFSC != "" || pr.UPI != "" {
		b.WriteString(`<div class="bankpanel"><div class="bh">BANK DETAILS</div><div class="bb">`)
		prow := func(lab, val string) {
			if strings.TrimSpace(val) == "" {
				return
			}
			b.WriteString(`<div class="r"><span class="l">` + h(lab) + `</span><span class="v">` + h(val) + `</span></div>`)
		}
		prow("Bank", pr.Bank)
		prow("A/c No.", pr.ACNo)
		prow("Branch", pr.Branch)
		prow("IFSC", pr.IFSC)
		prow("UPI ID", pr.UPI)
		if pr.Name != "" {
			b.WriteString(`<div class="cheque">Cheques in favour of ` + h(pr.Name) + `, A/c Payee only.</div>`)
		}
		b.WriteString(`</div></div>`)
	}
	if len(pr.Decl) > 0 || pr.Juris != "" {
		b.WriteString(`<div class="decl">`)
		if len(pr.Decl) > 0 {
			b.WriteString(`<b>Declaration</b><br>`)
			for _, ln := range pr.Decl {
				b.WriteString(`* ` + h(ln) + `<br>`)
			}
		}
		if pr.Juris != "" {
			b.WriteString(`* Subject to ` + h(pr.Juris) + ` Jurisdiction<br>E. &amp; O.E.`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div>`)
	// UPI QR: sirf jab UPI ID aur total dono hon. Warna koi khaali box nahi.
	if pr.UPI != "" && v.Total > 0 {
		upi := "upi://pay?pa=" + url.QueryEscape(pr.UPI) + "&pn=" + url.QueryEscape(pr.Name) + "&am=" + fmt.Sprintf("%.2f", v.Total) + "&cu=INR"
		if svg := qrSVG(upi); svg != "" {
			b.WriteString(`<div class="qrblock"><div class="amt">&#8377; ` + inr(v.Total) + `</div><div class="qbox">` + svg + `</div><div class="cap">SCAN TO PAY (UPI)</div></div>`)
		}
	}
	b.WriteString(`<div class="sign">`)
	if pr.ForLine != "" {
		b.WriteString(`<img class="forimg" src="` + pr.ForLine + `">`)
	} else if !pre {
		b.WriteString(`<div class="for">`)
		if pr.Name != "" {
			b.WriteString(`For ` + h(pr.Name))
		}
		b.WriteString(`</div>`)
	}
	if sign != "" {
		b.WriteString(`<img class="sig" src="` + sign + `">`)
	}
	b.WriteString(`<div class="auth">Authorised Signatory</div></div></div>`)
	// ribbon: bill ka apna shape (asli PDF se uthaya hua), upar email.
	// Pre-printed paper par ribbon uske paper par pehle se hai - nahi chhapte.
	if !pre {
		b.WriteString(`<div class="ribbon">`)
		if pr.Ribbon != "" {
			b.WriteString(`<img src="` + pr.Ribbon + `">`)
		} else {
			b.WriteString(`<div class="rwedge l"></div><div class="rwedge r"></div><div class="rbar"></div><div class="rtab"></div>`)
		}
		if pr.Email != "" {
			b.WriteString(`<div class="rtext">&#9993;&nbsp; ` + h(pr.Email) + `</div>`)
		}
		b.WriteString(`</div>`)
	}

	b.WriteString(`</div><script>
/* 1.68: bill ka footer hamesha page ke neeche, ribbon ke thik upar.
   Item table ki khaali body row bachi hui jagah leti hai. */
(function(){
  function fit(){
    var page=document.querySelector('.page'); if(!page) return;
    var td=document.querySelector('.items tr.fill td'); if(!td) return;
    var foot=document.querySelector('.foot');
    td.style.height='0px';
    var cs=getComputedStyle(page);
    var padB=parseFloat(cs.paddingBottom)||0;
    var pr=page.getBoundingClientRect();
    var limit=pr.bottom-padB;
    var last=(foot||td).getBoundingClientRect().bottom;
    var free=limit-last;
    if(free>0){ td.style.height=Math.round(td.getBoundingClientRect().height+free)+'px'; }
  }
  document.addEventListener('DOMContentLoaded',fit);
  window.addEventListener('load',function(){ fit(); requestAnimationFrame(fit); });
  // parse ke turant baad bhi, aur har tasveer load hone par - warna pehla
  // layout tasveer se pehle ka ho sakta hai.
  fit();
  try{
    var imgs=document.querySelectorAll('.page img');
    for(var i=0;i<imgs.length;i++){ imgs[i].addEventListener('load',fit); }
  }catch(e){}
  setTimeout(fit,120); setTimeout(fit,400);
  /* 1.69: har value apne cell me - lamba naam, lamba challan number, lambi
     destination. Jo fit nahi hota uska type chhota hota hai, text doosri
     line par nahi jaata aur padosi par nahi chadhta. */
  function fitVals(){
    var vals=document.querySelectorAll('.row2 .val');
    for(var i=0;i<vals.length;i++){
      var el=vals[i];
      el.style.fontSize='';
      var size=parseFloat(getComputedStyle(el).fontSize)||10;
      var guard=0;
      while(el.scrollWidth>el.clientWidth+1 && size>5.4 && guard<60){
        size-=0.15; el.style.fontSize=size+'px'; guard++;
      }
    }
  }
  document.addEventListener('DOMContentLoaded',fitVals);
  window.addEventListener('load',function(){ fitVals(); });
  window.addEventListener('resize',fitVals);
  fitVals();
  setTimeout(fitVals,150); setTimeout(fitVals,450);
})();
</script>
</body></html>`)
	return b.String()
}

// numText: Tally rate ko number bhi bhejta hai aur string bhi. Jo aaya, wahi
// do dasamalav ke saath - kuch jodte nahi.
func numText(x interface{}) string {
	if s := asStr(x); s != "" {
		return s
	}
	if f := numAny(x); f != 0 {
		return inrPlain(f)
	}
	return ""
}

// nettCell: nett wazan KGS me, voucher ke apne weight block se.
func nettCell(v spVoucher, it spItem) string {
	if v.NettWt != "" {
		return v.NettWt + " KGS"
	}
	return ""
}

// rateCell: rate "/KGS" ke saath.
func rateCell(it spItem) string {
	// Rate wahi jo Tally ne us line par bheja. Unit apne aap se nahi jodte -
	// rig me rate per BAG hota hai aur bill par per KGS; jo Tally ne diya
	// wahi chhapta hai.
	if it.Rate == "" {
		return ""
	}
	if it.Unit != "" {
		return it.Rate + "/" + it.Unit
	}
	return it.Rate
}

func stateCode(gstin string) string {
	g := strings.TrimSpace(gstin)
	if len(g) >= 2 {
		return g[:2]
	}
	return ""
}

func gstText(g string) string {
	g = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(g), "%"))
	if g == "" {
		return ""
	}
	return g + " %"
}
