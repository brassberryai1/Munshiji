//go:build !console

package main

import (
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
)

// printHandler: PDF ke liye saaf-suthra page. Browser ka apna
// "Save as PDF" isi ko PDF banata hai, isliye Devanagari naam bhi theek aate hain
// (jo PDF me font ke bina nahi aate).
func printHandler(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	rows, count, total := searchRows(q, 0)
	payload, _ := currentPayload()
	company, period, dataNote := "", "", ""
	if payload != nil {
		company = asStr(payload["company"])
		period = periodText(payload)
		if g := asStr(payload["generated_at"]); g != "" {
			dataNote = "Data from the last sync: " + g
		}
	}
	what := "All vouchers in the period"
	if q != "" {
		what = "Search: " + q
	}
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8">
<title>Munshiji - vouchers</title>
<style>
@page { size: A4; margin: 14mm 12mm; }
body { font-family: -apple-system, "Segoe UI", Roboto, "Noto Sans Devanagari", sans-serif; color:#111; margin:0; padding:18px 22px; }
h1 { font-size: 19px; margin:0 0 2px; letter-spacing:-.2px }
.sub { color:#555; font-size:12.5px; line-height:1.6 }
.bar { display:flex; justify-content:space-between; align-items:flex-end; gap:16px; border-bottom:1.5px solid #111; padding-bottom:8px; margin-bottom:14px }
.meta { font-size:12.5px; color:#333 }
table { width:100%; border-collapse:collapse; font-size:12px }
th { text-align:left; font-weight:600; border-bottom:1px solid #999; padding:6px 6px; }
td { padding:5px 6px; border-bottom:1px solid #e6e6e6; vertical-align:top }
td.num, th.num { text-align:right; white-space:nowrap }
tfoot td { border-top:1.5px solid #111; border-bottom:none; font-weight:600; padding-top:8px }
.noprint { margin:0 0 14px; }
.noprint button { font:inherit; font-size:13px; padding:7px 14px; border-radius:8px; border:1px solid #bbb; background:#fff; cursor:pointer }
.foot { margin-top:14px; font-size:11px; color:#666 }
@media print { .noprint { display:none } body { padding:0 } thead { display:table-header-group } tr { page-break-inside:avoid } }
</style></head><body>
<div class="noprint"><button onclick="window.print()">Print / Save as PDF</button></div>
<div class="bar"><div><h1>Vouchers</h1><div class="sub">`)
	b.WriteString(html.EscapeString(what))
	b.WriteString(`</div></div><div class="meta">`)
	if company != "" {
		b.WriteString(html.EscapeString(company) + "<br>")
	}
	if period != "" {
		b.WriteString(html.EscapeString(period) + "<br>")
	}
	b.WriteString(html.EscapeString(dataNote))
	b.WriteString(`</div></div>
<table><thead><tr><th style="width:88px">Date</th><th>Voucher type</th><th style="width:74px">Number</th><th>Party</th><th class="num" style="width:104px">Amount</th></tr></thead><tbody>`)
	for _, row := range rows {
		b.WriteString("<tr><td>" + html.EscapeString(row.Date) + "</td><td>" + html.EscapeString(row.Type) +
			"</td><td>" + html.EscapeString(row.No) + "</td><td>" + html.EscapeString(row.Party) +
			`</td><td class="num">` + html.EscapeString(inrText(row.Amount)) + "</td></tr>")
	}
	b.WriteString(`</tbody><tfoot><tr><td colspan="4">`)
	b.WriteString(strconv.Itoa(count) + (map[bool]string{true: " voucher", false: " vouchers"})[count == 1])
	b.WriteString(`</td><td class="num">` + html.EscapeString(inrText(total)) + `</td></tr></tfoot></table>`)
	b.WriteString(`<div class="foot">Made by Munshiji from the data the last sync read out of Tally. Only vouchers are listed here, not closing balances.</div>
</body></html>`)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(b.String()))
}

// inrText: 1234567.5 -> "12,34,567.50"
func inrText(f float64) string {
	s := fmt.Sprintf("%.2f", f)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	parts := strings.SplitN(s, ".", 2)
	ip := parts[0]
	out := ""
	if len(ip) > 3 {
		out = "," + ip[len(ip)-3:]
		ip = ip[:len(ip)-3]
		for len(ip) > 2 {
			out = "," + ip[len(ip)-2:] + out
			ip = ip[:len(ip)-2]
		}
		out = ip + out
	} else {
		out = ip
	}
	res := out + "." + parts[1]
	if neg {
		res = "-" + res
	}
	return res
}
