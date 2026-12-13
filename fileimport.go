package main

// fileimport.go - plan B: Tally ka apna export file padhna.
// User Gateway of Tally > Export > Data > XML se ek file banata hai; wahi
// file yahan padhi jaati hai. Isse live request ke bina bhi data banta hai,
// aur humein Tally ke asli tag naam dikh jaate hain.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// IMPORT_FILE set ho to exportData live request nahi bhejta, ye file padhta hai.
var IMPORT_FILE string

func findFirstNode(n *Node, name string) *Node {
	if n == nil {
		return nil
	}
	if strings.EqualFold(n.Name, name) {
		return n
	}
	for _, k := range n.Kids {
		if f := findFirstNode(k, name); f != nil {
			return f
		}
	}
	return nil
}

// leafNames: node ke andar ke leaf tags ke naam (value nahi), document order.
func leafNames(n *Node, prefix string, out *[]string, seen map[string]bool) {
	for _, k := range n.Kids {
		p := k.Name
		if prefix != "" {
			p = prefix + "/" + k.Name
		}
		if len(k.Kids) == 0 {
			if !seen[p] {
				seen[p] = true
				*out = append(*out, p)
			}
			continue
		}
		leafNames(k, p, out, seen)
	}
}

func distinctValues(rows []map[string]string, keys ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range rows {
		v := strings.TrimSpace(pick(r, keys...))
		if v == "" || seen[strings.ToLower(v)] {
			continue
		}
		seen[strings.ToLower(v)] = true
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func dateRange(rows []map[string]string) (string, string) {
	var ft, lt time.Time
	first, last := "", ""
	for _, r := range rows {
		d, ok := tdate(pick(r, "date", "voucherdate"))
		if !ok {
			continue
		}
		if first == "" || d.Before(ft) {
			ft, first = d, d.Format("02-Jan-2006")
		}
		if last == "" || d.After(lt) {
			lt, last = d, d.Format("02-Jan-2006")
		}
	}
	return first, last
}

// importTallyFile: file ko padh kar wahi rows banata hai jo live request deti,
// aur diagnostics ke liye ek structure note deta hai.
// dspVoucherRows: report display shape (Day Book ka report export) se ek-ek
// voucher line: naam, date (report ki date column se) aur amount.
func dspVoucherRows(clean string) []map[string]string {
	parts := reDSPAccInfo.Split(clean, -1)
	var out []map[string]string
	for i := 1; i < len(parts); i++ {
		p := parts[i]
		if j := strings.Index(p, "</DSPACCINFO>"); j > 0 {
			p = p[:j]
		}
		name, vtype := "", ""
		disp := reDSPDispName.FindAllStringSubmatch(p, -1)
		if len(disp) > 0 {
			name = strings.TrimSpace(disp[0][1])
		}
		if len(disp) > 1 {
			vtype = strings.TrimSpace(disp[1][1])
		}
		if name == "" {
			name = tagVal(p, "DSPDISPNAME")
		}
		date := ""
		for _, m := range reTallyDate.FindAllString(p, 6) {
			if d := ymdFromTally(m); d != "" {
				date = d
				break
			}
		}
		amt := tagVal(p, "DSPCLAMT")
		if amt == "" {
			amt = tagVal(p, "DSPDRAMT")
		}
		if name == "" && date == "" && amt == "" {
			continue
		}
		row := map[string]string{"name": name, "partyledgername": name, "_shape": "daybook-report"}
		if vtype != "" {
			row["vouchertypename"] = vtype
			row["vchtype"] = vtype
		}
		if date != "" {
			row["date"] = date
		}
		if amt != "" {
			row["amount"] = amt
			row["closingbalance"] = amt
		}
		out = append(out, row)
	}
	return out
}

func importTallyFile(got map[string][]map[string]string, answered *[]string) string {
	b, err := os.ReadFile(IMPORT_FILE)
	if err != nil {
		logSync("Tally export file could not be read: " + err.Error())
		return "The Tally export file could not be read."
	}
	// Tally ke apne export me bhi bare & aata hai (jaise "Agarwal & Sons"),
	// isliye file ko parse se pehle saaf karte hain - wahi cleaner jo replies
	// par chalta hai.
	clean, cstats := sanitizeXML(string(b))
	root, perr := parseXML([]byte(clean))
	if perr != nil {
		logSync("Tally export file is not readable XML: " + perr.Error())
		return "The Tally export file is not readable XML."
	}
	if cstats.Any() {
		logSync("Tally export file: cleaner " + cstats.String())
	}
	vch := tallyVoucherRows(root)
	fileShape := "voucher export"
	if len(vch) == 0 {
		vch = extractTaggedRows(root, "VOUCHER", "TRANSACTION")
	}
	if len(vch) == 0 {
		// Report screen se export kiya hua Day Book: voucher blocks nahi,
		// Tally ke report display columns (DSPACCINFO) hote hain.
		if d := dspVoucherRows(clean); len(d) > 0 {
			vch = d
			fileShape = "report export (Day Book report shape)"
		}
	}
	ledg := extractTaggedRows(root, "LEDGER")
	ent := tallyEntryRows(root)
	if len(ent) == 0 {
		ent = extractTaggedRows(root, "ALLLEDGERENTRIES.LIST", "LEDGERENTRIES.LIST")
	}
	if len(vch) > 0 {
		got["Day Book"] = vch
	}
	if len(ledg) > 0 {
		got["List of Accounts"] = ledg
	}
	if len(ent) > 0 {
		got["Ledger Vouchers"] = ent
	}
	if CUR_COMPANY == "" {
		for _, tag := range []string{"COMPANYNAME", "SVCURRENTCOMPANY"} {
			if c := strings.TrimSpace(nodeText(root, tag)); c != "" {
				CUR_COMPANY = c
				break
			}
		}
	}

	// Structure report: sirf tag naam, ginti aur type naam. Koi rakam nahi.
	lines := []string{fmt.Sprintf("Tally export file (%s): %d voucher lines, %d ledgers, %d ledger entries", fileShape, len(vch), len(ledg), len(ent))}
	if a, z := dateRange(vch); a != "" {
		total := 0.0
		for _, r := range vch {
			total += pickNum(r, "amount", "closingbalance")
		}
		lines = append(lines, fmt.Sprintf("Dates in the file: %s to %s | total amount %.2f", a, z, total))
	}
	if types := distinctValues(vch, "vouchertypename", "vchtype", "type"); len(types) > 0 {
		lines = append(lines, "Voucher types in the file: "+strings.Join(types, ", "))
	}

	if fn := findFirstNode(root, "VOUCHER"); fn != nil {
		var names []string
		leafNames(fn, "", &names, map[string]bool{})
		if len(names) > 22 {
			names = names[:22]
		}
		lines = append(lines, "First voucher tags: "+strings.Join(names, ", "))
	}
	if ln := findFirstNode(root, "LEDGER"); ln != nil {
		var names []string
		leafNames(ln, "", &names, map[string]bool{})
		if len(names) > 14 {
			names = names[:14]
		}
		lines = append(lines, "Ledger tags: "+strings.Join(names, ", "))
	}
	for _, l := range lines {
		logSync(l)
	}
	if dir := filepath.Dir(IMPORT_FILE); dir != "" && dir != "." {
		os.WriteFile(filepath.Join(dir, "tally-export-structure.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0644)
	}
	if answered != nil && len(vch) > 0 {
		*answered = append(*answered, fmt.Sprintf("file: %d vouchers, %d ledgers", len(vch), len(ledg)))
	}
	return fmt.Sprintf("Data came from a Tally export file (%d vouchers, %d ledgers), not from a live request.", len(vch), len(ledg))
}

// tallyVoucherRows: Tally ke asli export me har voucher ke andar ledger entries
// hoti hain. Rakam wahan se sabse badi entry ki, party PARTYLEDGERNAME se (na
// ho to pehli entry ke ledger se).
func tallyVoucherRows(root *Node) []map[string]string {
	var out []map[string]string
	var walk func(n *Node)
	walk = func(n *Node) {
		if strings.EqualFold(n.Name, "VOUCHER") {
			row := map[string]string{}
			for ak, av := range n.Attrs {
				if av != "" {
					row[strings.ToLower(ak)] = av
				}
			}
			row["date"] = strings.TrimSpace(nodeText(n, "DATE"))
			row["vouchernumber"] = strings.TrimSpace(nodeText(n, "VOUCHERNUMBER"))
			row["vouchertypename"] = strings.TrimSpace(nodeText(n, "VOUCHERTYPENAME"))
			row["partyledgername"] = strings.TrimSpace(nodeText(n, "PARTYLEDGERNAME"))
			var best float64
			firstLedger := ""
			for _, e := range n.Kids {
				nm := strings.ToUpper(e.Name)
				if nm != "ALLLEDGERENTRIES.LIST" && nm != "LEDGERENTRIES.LIST" {
					continue
				}
				if ln := strings.TrimSpace(nodeText(e, "LEDGERNAME")); firstLedger == "" {
					firstLedger = ln
				}
				a := amtOf(nodeText(e, "AMOUNT"))
				if a < 0 {
					a = -a
				}
				if a > best {
					best = a
				}
			}
			if row["partyledgername"] == "" {
				row["partyledgername"] = firstLedger
			}
			if best > 0 {
				row["amount"] = strconv.FormatFloat(best, 'f', 2, 64)
			}
			out = append(out, row)
			return
		}
		for _, k := range n.Kids {
			walk(k)
		}
	}
	walk(root)
	return out
}

// tallyEntryRows: har voucher ki ledger entries, voucher number ke saath -
// isi se bank receipts/payments ka bank ledger pata chalta hai.
func tallyEntryRows(root *Node) []map[string]string {
	var out []map[string]string
	var walk func(n *Node)
	walk = func(n *Node) {
		if strings.EqualFold(n.Name, "VOUCHER") {
			no := strings.TrimSpace(nodeText(n, "VOUCHERNUMBER"))
			d := strings.TrimSpace(nodeText(n, "DATE"))
			for _, e := range n.Kids {
				nm := strings.ToUpper(e.Name)
				if nm != "ALLLEDGERENTRIES.LIST" && nm != "LEDGERENTRIES.LIST" {
					continue
				}
				ln := strings.TrimSpace(nodeText(e, "LEDGERNAME"))
				if ln == "" {
					continue
				}
				out = append(out, map[string]string{
					"vouchernumber": no,
					"date":          d,
					"ledgername":    ln,
					"amount":        strings.TrimSpace(nodeText(e, "AMOUNT")),
				})
			}
			return
		}
		for _, k := range n.Kids {
			walk(k)
		}
	}
	walk(root)
	return out
}
