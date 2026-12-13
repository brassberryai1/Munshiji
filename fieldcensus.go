// fieldcensus.go - "Tally ne is voucher par asal me kya bheja, aur cache me
// kya pahuncha". Kuch filter nahi, kuch naam badalna nahi, kuch jodna nahi:
// jo file me hai wahi, kram se, ginti ke saath. Sirf padhta hai.

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type CensusField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Count int    `json:"count"`
}

type FieldCensus struct {
	Number      string        `json:"number"`
	ReplyFile   string        `json:"reply_file"`  // jis file me voucher mila
	ReplyNote   string        `json:"reply_note"`  // na mile to saaf shabd
	Searched    []string      `json:"searched"`    // kaun kaun si file dekhi
	Reply       []CensusField `json:"reply"`       // reply ke tag, kram se
	ReplyOther  []CensusField `json:"reply_other"` // voucher ke bahar ke tag
	CacheKeys   []CensusField `json:"cache_keys"`
	UdfLines    []CensusField `json:"udf_lines"`
	Request     []string      `json:"request"` // jo request jaati hai, poori
	RequestNote string        `json:"request_note"`
}

var reAnyTag = regexp.MustCompile(`(?is)<([A-Za-z0-9_.:]+)(?:\s[^>]*)?>([^<]*)</[A-Za-z0-9_.:]+>`)

// tagCensus: text ke saare tag, kram se, naam ke hisaab se ginti.
func censusOfTags(text string) []CensusField {
	out := []CensusField{}
	idx := map[string]int{}
	for _, m := range reAnyTag.FindAllStringSubmatch(text, -1) {
		name := m[1]
		val := strings.TrimSpace(unescapeXML(m[2]))
		key := name + "\x00" + val
		if i, ok := idx[key]; ok {
			out[i].Count++
			continue
		}
		idx[key] = len(out)
		out = append(out, CensusField{Name: name, Value: val, Count: 1})
	}
	return out
}

// replyFilesUnder: PC par jo raw replies pade hain, sabse naya pehle.
func replyFilesUnder(dir string) []string {
	var out []string
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		n := strings.ToLower(info.Name())
		if strings.HasSuffix(n, ".xml") {
			out = append(out, p)
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		si, _ := os.Stat(out[i])
		sj, _ := os.Stat(out[j])
		if si == nil || sj == nil {
			return out[i] < out[j]
		}
		return si.ModTime().After(sj.ModTime())
	})
	return out
}

// fieldCensus: ek voucher ke liye poora sach.
func fieldCensus(number string) FieldCensus {
	out := FieldCensus{Number: number}
	root := filepath.Join(BASE_DIR, PRIVATE_DIR)
	files := replyFilesUnder(root)
	for _, p := range files {
		if len(out.Searched) < 40 {
			out.Searched = append(out.Searched, strings.TrimPrefix(p, root+string(os.PathSeparator)))
		}
	}
	// Sabse naya reply jisme koi voucher block ho.
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil || !strings.Contains(strings.ToUpper(string(b)), "<VOUCHER") {
			continue
		}
		txt := string(b)
		blocks := reVoucherBlock.FindAllStringSubmatch(txt, -1)
		pick := ""
		for _, m := range blocks {
			if sameVoucherNo(tagOf(m[1], "VOUCHERNUMBER"), number) {
				pick = m[1]
				break
			}
		}
		if pick == "" {
			continue
		}
		out.ReplyFile = strings.TrimPrefix(p, root+string(os.PathSeparator))
		out.Reply = censusOfTags(pick)
		out.ReplyOther = censusOfTags(strings.Replace(txt, pick, "", 1))
		break
	}
	if out.ReplyFile == "" {
		out.ReplyNote = "No stored reply on this PC contains this voucher's block. The files listed below were searched, newest first. Nothing new was asked of Tally to fill this in."
	}

	// Cache: is voucher ki row.
	if c, ok := loadVCache(); ok {
		for _, row := range c.Vouchers {
			if !sameVoucherNo(pick(row, "vouchernumber", "voucher_number", "vno"), number) {
				continue
			}
			keys := make([]string, 0, len(row))
			for k := range row {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				v := row[k]
				if strings.HasPrefix(k, "_") {
					out.CacheKeys = append(out.CacheKeys, CensusField{Name: k, Value: strconv.Itoa(strings.Count(strings.TrimSpace(v), "\n")+1) + " lines", Count: len(v)})
					continue
				}
				out.CacheKeys = append(out.CacheKeys, CensusField{Name: k, Value: strings.TrimSpace(v)})
			}
			// _udf ki lines, jaisi rakhi hain, kram se.
			seen := map[string]int{}
			for _, ln := range splitLines(row["_udf"]) {
				f := strings.SplitN(ln, "\t", 2)
				if len(f) != 2 {
					continue
				}
				key := f[0] + "\x00" + f[1]
				if i, ok := seen[key]; ok {
					out.UdfLines[i].Count++
					continue
				}
				seen[key] = len(out.UdfLines)
				out.UdfLines = append(out.UdfLines, CensusField{Name: f[0], Value: strings.TrimSpace(f[1]), Count: 1})
			}
			break
		}
	}

	// Jo request asal me jaati hai - wahi text, jaisa banta hai.
	out.Request = strings.Split(builtinColl("List of Vouchers"), "\n")
	out.RequestNote = "This is the whole request for the voucher collection, built by the same code the sync uses. It carries a collection name and the static variables only: it names no fields, so Tally decides what comes back in the reply."
	return out
}

// tagOf: block ke andar ek tag ki value.
func tagOf(block, tag string) string {
	re := regexp.MustCompile(`(?is)<` + tag + `\b[^>]*>([^<]*)</` + tag + `>`)
	if m := re.FindStringSubmatch(block); len(m) == 2 {
		return strings.TrimSpace(unescapeXML(m[1]))
	}
	return ""
}

// fieldCensusJSON: endpoint ke liye.
func fieldCensusJSON() json.RawMessage {
	b, _ := json.Marshal(fieldCensus(PROBE_VOUCHER_NO))
	return b
}
