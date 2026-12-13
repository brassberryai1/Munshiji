package main

// validate.go - Tally ko bhejne se PEHLE request jaanch lete hain.
// Asli Tally (Rajiv ki machine) par ek galat request "Error in TDL"
// popup laati hai aur Tally band ho jata hai. Isliye galat request
// network par jaati hi nahi.

import (
	"fmt"
	"strings"
)

func nodeText(n *Node, name string) string {
	if n == nil {
		return ""
	}
	if strings.EqualFold(n.Name, name) {
		return strings.TrimSpace(n.Text)
	}
	for _, k := range n.Kids {
		if v := nodeText(k, name); v != "" {
			return v
		}
	}
	return ""
}

func findNode(n *Node, name string) *Node {
	if n == nil {
		return nil
	}
	if strings.EqualFold(n.Name, name) {
		return n
	}
	for _, k := range n.Kids {
		if f := findNode(k, name); f != nil {
			return f
		}
	}
	return nil
}

func findCollectionByName(n *Node, name string) *Node {
	if n == nil {
		return nil
	}
	if strings.EqualFold(n.Name, "COLLECTION") {
		cn := n.Attrs["name"]
		if cn == "" {
			cn = n.Attrs["NAME"]
		}
		if strings.EqualFold(strings.TrimSpace(cn), name) {
			return n
		}
	}
	for _, k := range n.Kids {
		if f := findCollectionByName(k, name); f != nil {
			return f
		}
	}
	return nil
}

// Kuch bhi bhejne se pehle: kya ye request Tally ko safe hai?
func validateTallyRequest(x string) error {
	root, err := parseXML([]byte(x))
	if err != nil {
		return fmt.Errorf("request XML is broken: %v", err)
	}
	req := strings.ToUpper(nodeText(root, "TALLYREQUEST"))
	typ := strings.ToUpper(nodeText(root, "TYPE"))
	id := nodeText(root, "ID")
	report := nodeText(root, "REPORTNAME")

	if req == "" {
		return fmt.Errorf("request has no TALLYREQUEST")
	}
	if req == "IMPORT" || req == "EXECUTE" {
		return nil
	}
	// Voucher likhne wali request: iske apne rail (write.go me).
	if req == "IMPORT DATA" || req == "IMPORTDATA" {
		return validateVoucherImport(root)
	}

	// Collection maangna hai to usi request me uska poora TDL hona chahiye,
	// warna Tally "Error in TDL / Could not find description" deta hai.
	if typ == "COLLECTION" {
		if id == "" {
			return fmt.Errorf("collection request has no ID")
		}
		c := findCollectionByName(root, id)
		key := strings.ToLower(strings.TrimSpace(id))
		if c == nil && builtinCollections[key] {
			return nil
		}
		// Probe (sirf haath se dabane wala button) apne naam aazma sakta hai.
		// Ye list chhoti aur band hai, aur sirf PROBE_MODE me chalti hai.
		if c == nil && PROBE_MODE && probeCollections[key] {
			return nil
		}
		if c == nil {
			return fmt.Errorf("collection %q is not defined in this request (Tally will show a popup error)", id)
		}
		if nodeText(c, "TYPE") == "" {
			return fmt.Errorf("collection %q has no TYPE", id)
		}
		if findNode(c, "FETCH") == nil && findNode(c, "NATIVEMETHOD") == nil {
			return fmt.Errorf("collection %q has no FETCH/NATIVEMETHOD", id)
		}
		return nil
	}

	if req == "EXPORT DATA" || req == "EXPORTDATA" {
		// Report naam do jagah se aa sakta hai: BODY/DESC me REPORTNAME, ya
		// header me TYPE=Data + ID=<report ka naam>.
		if report == "" && findNode(root, "TDL") == nil && !(typ == "DATA" && id != "") {
			return fmt.Errorf("Export Data request has no REPORTNAME, TDL or ID")
		}
		return nil
	}

	// Export + DESC me REPORTNAME: report wali request (company collection
	// jaisa hi envelope, sirf description block alag).
	if req == "EXPORT" && report != "" && typ == "" && id == "" {
		return nil
	}

	// Export / Data / Object
	if typ == "" || id == "" {
		return fmt.Errorf("export request has no TYPE or ID")
	}
	return nil
}

// Saare shapes ki jaanch (network par kuch nahi jaata).
func auditShapes() (int, []string) {
	var problems []string
	all := append([]reqVariant{}, companyShapes()...)
	lists := []struct{ report, coll, typ, builtin string }{
		{"Ledgers", "HisabLedgerColl", "Ledger", "List of Accounts"},
		{"Bills Receivable", "HisabBillsRec", "Bills Receivable", "Bills Receivable"},
		{"Bills Payable", "HisabBillsPay", "Bills Payable", "Bills Payable"},
		{"Stock", "HisabStockColl", "StockItem", "Stock Summary"},
		{"Vouchers", "HisabVchColl", "Voucher", "Day Book"},
	}
	fields := []Field{{"Name", "$Name"}, {"Parent", "$Parent"}, {"Closing", "$ClosingBalance"}}
	for _, l := range lists {
		all = append(all, variantsFor(l.report, l.coll, l.typ, fields, l.builtin)...)
	}
	for _, v := range all {
		if err := validateTallyRequest(v.XML); err != nil {
			problems = append(problems, v.Name+": "+err.Error())
		}
	}
	return len(all), problems
}

// PROBE_MODE: sirf /api/probe ke dauraan on hota hai. Iske bina koi naya
// collection naam kabhi Tally tak nahi jaata.
var PROBE_MODE = false

// Sirf wahi naam jo uske Tally par jawab de chuke hain. Koi naya naam yahan
// add karne se pehle us machine par proof chahiye: anjaan collection naam
// Tally me modal error popup kholta hai, jo sab kuch rok deta hai.
var probeCollections = map[string]bool{
	"list of stock groups":  true,
	"list of voucher types": true,
}

// validateVoucherImport: Tally ko bhejne se pehle write request ki jaanch.
// Jo yahan pass nahi hota, wo network par jaata hi nahi.
func validateVoucherImport(root *Node) error {
	vch := findNode(root, "VOUCHER")
	if vch == nil {
		return fmt.Errorf("write request has no VOUCHER")
	}
	action := strings.ToUpper(strings.TrimSpace(attrOf(vch, "ACTION")))
	if action != "CREATE" {
		return fmt.Errorf("write request is not a create (ACTION=%q)", action)
	}
	vt := strings.TrimSpace(nodeText(vch, "VOUCHERTYPENAME"))
	if !strings.EqualFold(vt, "Receipt") && !strings.EqualFold(vt, "Payment") {
		return fmt.Errorf("voucher type %q is not written by Munshiji (only Receipt and Payment)", vt)
	}
	if findNode(vch, "INVENTORYENTRIES.LIST") != nil || findNode(vch, "ALLINVENTORYENTRIES.LIST") != nil || findNode(vch, "STOCKITEMNAME") != nil {
		return fmt.Errorf("write request carries stock lines; Munshiji never writes stock")
	}
	var entries []*Node
	var collect func(n *Node)
	collect = func(n *Node) {
		if strings.EqualFold(n.Name, "ALLLEDGERENTRIES.LIST") || strings.EqualFold(n.Name, "LEDGERENTRIES.LIST") {
			entries = append(entries, n)
			return
		}
		for _, k := range n.Kids {
			collect(k)
		}
	}
	collect(vch)
	if len(entries) != 2 {
		return fmt.Errorf("write request has %d ledger lines, not 2", len(entries))
	}
	sum := 0.0
	for _, e := range entries {
		if strings.TrimSpace(nodeText(e, "LEDGERNAME")) == "" {
			return fmt.Errorf("a ledger line has no ledger name")
		}
		sum += num(nodeText(e, "AMOUNT"))
	}
	if sum > 0.01 || sum < -0.01 {
		return fmt.Errorf("the two ledger lines do not add up to zero (%.2f)", sum)
	}
	return nil
}

// attrOf: parseXML attrs ko lowercase me rakhta hai; naam se dhoondo.
func attrOf(n *Node, name string) string {
	if n == nil || n.Attrs == nil {
		return ""
	}
	return n.Attrs[strings.ToLower(name)]
}
