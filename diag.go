package main

// diag.go - Tally ke jawab ko samajhne/padekshan karne ke helpers.
// Yahan sab kuch local rehta hai; koi network call nahi.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// Tally kabhi UTF-16 bhejta hai; usko UTF-8 me badlo.
func decodeTallyBody(b []byte) string {
	if len(b) >= 2 {
		if b[0] == 0xFF && b[1] == 0xFE {
			u := make([]uint16, 0, len(b)/2)
			for i := 2; i+1 < len(b); i += 2 {
				u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
			}
			return string(utf16.Decode(u))
		}
		if b[0] == 0xFE && b[1] == 0xFF {
			u := make([]uint16, 0, len(b)/2)
			for i := 2; i+1 < len(b); i += 2 {
				u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
			}
			return string(utf16.Decode(u))
		}
	}
	if utf8.Valid(b) {
		return string(b)
	}
	// UTF-16 without BOM: zyada zero bytes hone par
	zeros := 0
	for _, c := range b {
		if c == 0 {
			zeros++
		}
	}
	if len(b) > 0 && zeros*3 > len(b) {
		u := make([]uint16, 0, len(b)/2)
		for i := 0; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		}
		return string(utf16.Decode(u))
	}
	return string(b)
}

func rawDir() string {
	d := filepath.Join(BASE_DIR, PRIVATE_DIR, "debug")
	os.MkdirAll(d, 0755)
	return d
}

func saveRaw(label, req, resp string) string {
	name := fmt.Sprintf("%s-%s.xml", timeStampForFile(), sanitizeName(label))
	p := filepath.Join(rawDir(), name)
	var sb strings.Builder
	sb.WriteString("<!-- HISAB DEBUG: this file stays on this PC; it is never uploaded -->\n")
	sb.WriteString("<!-- REQUEST -->\n")
	sb.WriteString(req)
	sb.WriteString("\n<!-- RESPONSE -->\n")
	sb.WriteString(resp)
	os.WriteFile(p, []byte(sb.String()), 0644)
	return p
}

func timeStampForFile() string {
	return time.Now().Format("20060102-150405")
}

func sanitizeName(s string) string {
	out := []rune{}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			out = append(out, r)
		} else {
			out = append(out, '_')
		}
	}
	if len(out) == 0 {
		return "resp"
	}
	return string(out)
}

// Tally ke header ka status aur koi error text nikaalo.
type statusInfo struct {
	Status  string
	Errors  string
	Message string
}

func parseStatus(root *Node) statusInfo {
	si := statusInfo{}
	var walk func(n *Node, depth int)
	walk = func(n *Node, depth int) {
		if depth > 6 {
			return
		}
		up := strings.ToUpper(n.Name)
		switch up {
		case "STATUS":
			if si.Status == "" {
				si.Status = strings.TrimSpace(n.Text)
			}
		case "ERRORS":
			if si.Errors == "" {
				si.Errors = strings.TrimSpace(n.Text)
			}
		case "LINEERROR", "ERRMSG", "ERRORMESSAGE", "DESC", "EXCEPTION":
			t := strings.TrimSpace(n.Text)
			if t != "" && len(t) < 400 && si.Message == "" {
				si.Message = t
			}
		}
		for _, k := range n.Kids {
			walk(k, depth+1)
		}
	}
	walk(root, 0)
	return si
}

// Jawab me kaun kaun se tag name aaye (chhota summary - screenshot ke liye kaafi).
func tagSummary(root *Node, limit int) string {
	seen := map[string]bool{}
	var order []string
	var walk func(n *Node)
	walk = func(n *Node) {
		if len(n.Kids) > 0 {
			allLeaf := true
			for _, k := range n.Kids {
				if len(k.Kids) > 0 {
					allLeaf = false
					break
				}
			}
			if allLeaf {
				key := strings.ToLower(n.Name) + "("
				for i, k := range n.Kids {
					if i > 0 {
						key += ","
					}
					key += strings.ToLower(k.Name)
				}
				key += ")"
				if !seen[key] {
					seen[key] = true
					order = append(order, key)
				}
				return
			}
		}
		for _, k := range n.Kids {
			walk(k)
		}
	}
	walk(root)
	sort.Strings(order)
	if len(order) > limit {
		order = order[:limit]
	}
	if len(order) == 0 {
		return "(nothing)"
	}
	return strings.Join(order, " | ")
}

// Ek row me se pehla mila hua field lo (Tally ke tareeke alag-alag tag dete hain).
func pick(r map[string]string, keys ...string) string {
	for _, k := range keys {
		if v, ok := r[k]; ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func pickNum(r map[string]string, keys ...string) float64 {
	return num(pick(r, keys...))
}

// Sirf wo rows lo jinme expected field ho. Isse jhoothe "1" nahi aate.
func extractRowsNeed(root *Node, need []string) []map[string]string {
	var rows []map[string]string
	var walk func(n *Node)
	walk = func(n *Node) {
		if len(n.Kids) > 0 {
			allLeaf := true
			for _, k := range n.Kids {
				if len(k.Kids) > 0 {
					allLeaf = false
					break
				}
			}
			if allLeaf {
				row := map[string]string{}
				for _, k := range n.Kids {
					row[strings.ToLower(k.Name)] = strings.TrimSpace(k.Text)
				}
				for ak, av := range n.Attrs {
					if av == "" {
						continue
					}
					if _, exists := row[ak]; !exists {
						row[ak] = av
					}
				}
				if len(need) == 0 {
					rows = append(rows, row)
					return
				}
				for _, f := range need {
					if v, ok := row[f]; ok && strings.TrimSpace(v) != "" {
						rows = append(rows, row)
						return
					}
				}
				return
			}
		}
		for _, k := range n.Kids {
			walk(k)
		}
	}
	walk(root)
	return rows
}

// Ek request bhejo, jawab save karo, status padho, aur filter karke rows do.
func requestRows(label, reqXML string, need []string, verbose bool) ([]map[string]string, statusInfo, string, error) {
	setLastReq(label)
	resp, err := tallyPost(reqXML)
	if err != nil {
		return nil, statusInfo{}, "", err
	}
	p := saveRaw(label, reqXML, resp)
	root, perr := parseXML([]byte(resp))
	if perr != nil {
		return nil, statusInfo{Message: "the reply is not XML"}, p, fmt.Errorf("Tally's reply is not XML (%d bytes): %v", len(resp), perr)
	}
	si := parseStatus(root)
	rows := extractRowsNeed(root, need)
	if len(rows) == 0 {
		// Collection ka jawab ho to uske andar ke har item ko row maano,
		// chahe field ke naam hamare "need" se alag hon.
		rows = extractCollectionRows(root)
	}
	if verbose {
		sayf("    [%s] bytes=%d status=%q errors=%q rows=%d\n", label, len(resp), si.Status, si.Errors, len(rows))
		if si.Message != "" {
			sayf("    Tally ka message: %s\n", si.Message)
		}
		if len(rows) == 0 {
			sayf("    tags found in the reply: %s\n", tagSummary(root, 14))
		}
		sayf("    (raw reply saved: %s)\n", filepath.Base(p))
	}
	return rows, si, p, nil
}

// extractCollectionRows: <COLLECTION> ke andar ka har child ek row.
// Isse field ke naam badal jane par bhi data chhootta nahi.
func extractCollectionRows(root *Node) []map[string]string {
	var rows []map[string]string
	var walk func(n *Node)
	walk = func(n *Node) {
		if strings.EqualFold(n.Name, "COLLECTION") {
			for _, c := range n.Kids {
				row := map[string]string{}
				for ak, av := range c.Attrs {
					if av != "" {
						row[strings.ToLower(ak)] = av
					}
				}
				for _, k := range c.Kids {
					if len(k.Kids) == 0 {
						if t := strings.TrimSpace(k.Text); t != "" {
							row[strings.ToLower(k.Name)] = t
						}
					}
				}
				if len(row) > 0 {
					rows = append(rows, row)
				}
			}
			return
		}
		for _, k := range n.Kids {
			walk(k)
		}
	}
	walk(root)
	return rows
}

// extractTaggedRows: Tally ke report export se seedha <VOUCHER>, <LEDGER>
// jaisa node = ek row. Field ke naam Tally ke apne hi rehte hain.
func extractTaggedRows(root *Node, tags ...string) []map[string]string {
	want := map[string]bool{}
	for _, t := range tags {
		want[strings.ToUpper(t)] = true
	}
	var rows []map[string]string
	var walk func(n *Node)
	walk = func(n *Node) {
		if want[strings.ToUpper(n.Name)] {
			row := map[string]string{}
			for ak, av := range n.Attrs {
				if av != "" {
					row[strings.ToLower(ak)] = av
				}
			}
			var leaf func(x *Node)
			leaf = func(x *Node) {
				for _, k := range x.Kids {
					if len(k.Kids) == 0 {
						if t := strings.TrimSpace(k.Text); t != "" {
							row[strings.ToLower(k.Name)] = t
						}
					} else {
						leaf(k)
					}
				}
			}
			leaf(n)
			if len(row) > 0 {
				rows = append(rows, row)
			}
		}
		for _, k := range n.Kids {
			walk(k)
		}
	}
	walk(root)
	return rows
}
