package main

// scan_pdf.go - 1.59: purchase invoice PDF se text nikaalna.
//
// Sirf born-digital PDF. Jo PDF scanner se bani hai usme text layer hi nahi
// hoti - wahan ye saaf "text nahi mila" kehta hai, andaza nahi lagata.
//
// Koi nayi dependency nahi: zlib Go ke standard library me hai, aur PDF ke
// content stream me text Tj/TJ operators me hi hota hai.

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type pdfRun struct {
	X, Y float64
	Text string
}

// pdfText: PDF file se text lines (upar se neeche, baayein se daayein).
func pdfText(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	fonts := pdfFonts(raw)
	runs := []pdfRun{}
	for _, st := range pdfStreams(raw) {
		runs = append(runs, textRunsOf(st, fonts)...)
	}
	if len(runs) == 0 {
		return nil, fmt.Errorf("this PDF has no text layer")
	}
	return groupRuns(runs), nil
}

// pdfStreams: har stream ka data (zlib ho to khol kar, warna jaisa hai).
func pdfStreams(b []byte) [][]byte {
	var out [][]byte
	for {
		i := bytes.Index(b, []byte("stream"))
		if i < 0 {
			break
		}
		j := i + len("stream")
		if j < len(b) && b[j] == '\r' {
			j++
		}
		if j < len(b) && b[j] == '\n' {
			j++
		}
		k := bytes.Index(b[j:], []byte("endstream"))
		if k < 0 {
			break
		}
		data := b[j : j+k]
		if d, err := inflate(data); err == nil {
			out = append(out, d)
		} else if bytes.Contains(data, []byte("BT")) {
			out = append(out, data)
		}
		b = b[j+k+len("endstream"):]
	}
	return out
}

func inflate(b []byte) ([]byte, error) {
	// stream ke aage-peeche CR/LF ho sakta hai
	b = bytes.TrimLeft(b, "\r\n")
	zr, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(io.LimitReader(zr, 32<<20))
}

// textRunsOf: ek content stream ke andar BT..ET blocks se (x, y, text).
func textRunsOf(s []byte, fonts map[string]*pdfFont) []pdfRun {
	var runs []pdfRun
	var lineX, lineY float64
	var cur *pdfFont
	text := strings.Builder{}
	flush := func() {
		if t := strings.TrimSpace(text.String()); t != "" {
			runs = append(runs, pdfRun{X: lineX, Y: lineY, Text: t})
		}
		text.Reset()
	}
	decode := func(raw string) string {
		if cur == nil || len(cur.cmap) == 0 {
			return raw
		}
		b := []byte(raw)
		var out strings.Builder
		if cur.two {
			for i := 0; i+1 < len(b); i += 2 {
				code := uint16(b[i])<<8 | uint16(b[i+1])
				if r, ok := cur.cmap[code]; ok {
					out.WriteRune(r)
				}
			}
			return out.String()
		}
		for _, c := range b {
			if r, ok := cur.cmap[uint16(c)]; ok {
				out.WriteRune(r)
			} else {
				out.WriteByte(c)
			}
		}
		return out.String()
	}
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == '(':
			// (literal string) - escapes ke saath
			var sb strings.Builder
			depth := 1
			i++
			for i < len(s) && depth > 0 {
				ch := s[i]
				if ch == '\\' && i+1 < len(s) {
					i++
					switch s[i] {
					case 'n':
						sb.WriteByte('\n')
					case 'r':
						sb.WriteByte('\r')
					case 't':
						sb.WriteByte('\t')
					case '(', ')', '\\':
						sb.WriteByte(s[i])
					default:
						sb.WriteByte(s[i])
					}
					i++
					continue
				}
				if ch == '(' {
					depth++
				} else if ch == ')' {
					depth--
					if depth == 0 {
						i++
						break
					}
				}
				sb.WriteByte(ch)
				i++
			}
			text.WriteString(decode(sb.String()))
			continue
		case c == '<' && i+1 < len(s) && s[i+1] != '<':
			// <hex string>
			j := bytes.IndexByte(s[i:], '>')
			if j < 0 {
				i++
				continue
			}
			hx := strings.ReplaceAll(string(s[i+1:i+j]), " ", "")
			if b, err := hexToString(hx); err == nil {
				text.WriteString(decode(b))
			}
			i += j + 1
			continue
		case c == 'f' && i > 0:
			// "/R8 9.76 Tf" - font chunna
			if m := reTf.FindSubmatch(s[maxInt(0, i-40) : i+2]); m != nil {
				if f, ok := fonts[string(m[1])]; ok {
					cur = f
				}
			}
			i++
			continue
		case c == 'T' && i+1 < len(s):
			switch s[i+1] {
			case 'd', 'D':
				// Td/TD: agli line ka offset
				if nums := lastNums(s, i); len(nums) >= 2 {
					lineX += nums[len(nums)-2]
					lineY += nums[len(nums)-1]
				}
			case 'm':
				// Tm: poora matrix - e, f hi position hain
				if nums := lastNums(s, i); len(nums) >= 6 {
					lineX, lineY = nums[len(nums)-2], nums[len(nums)-1]
				}
			case '*':
				lineY -= 12
				lineX = 0
			case 'j', 'J':
				flush()
			}
			i += 2
			continue
		case c == 'E' && i+1 < len(s) && s[i+1] == 'T':
			flush()
			i += 2
			continue
		case c == 'T' && i+1 < len(s) && s[i+1] == 'J':
			flush()
			i += 2
			continue
		}
		i++
	}
	flush()
	return runs
}

func hexToString(h string) (string, error) {
	if len(h)%2 == 1 {
		h += "0"
	}
	out := make([]byte, 0, len(h)/2)
	for i := 0; i < len(h); i += 2 {
		v, err := strconv.ParseUint(h[i:i+2], 16, 8)
		if err != nil {
			return "", err
		}
		out = append(out, byte(v))
	}
	return string(out), nil
}

// lastNums: operator se pehle likhe aakhri numbers.
func lastNums(s []byte, upto int) []float64 {
	start := upto - 120
	if start < 0 {
		start = 0
	}
	seg := string(s[start:upto])
	fields := strings.FieldsFunc(seg, func(r rune) bool {
		return r == ' ' || r == '\n' || r == '\r' || r == '\t'
	})
	var nums []float64
	for _, f := range fields {
		if v, err := strconv.ParseFloat(strings.TrimSpace(f), 64); err == nil {
			nums = append(nums, v)
		} else {
			nums = nums[:0]
		}
	}
	return nums
}

// groupRuns: ek hi y par likhe tukde ek line; upar se neeche.
func groupRuns(runs []pdfRun) []string {
	sort.SliceStable(runs, func(i, j int) bool {
		if runs[i].Y == runs[j].Y {
			return runs[i].X < runs[j].X
		}
		return runs[i].Y > runs[j].Y
	})
	var lines []string
	var cur []pdfRun
	flushLine := func() {
		if len(cur) == 0 {
			return
		}
		var sb strings.Builder
		prevEnd := 0.0
		for i, r := range cur {
			if i > 0 && r.X-prevEnd > 3 {
				sb.WriteString("  ")
			}
			sb.WriteString(r.Text)
			prevEnd = r.X + float64(len([]rune(r.Text)))*4.5
		}
		t := strings.TrimSpace(sb.String())
		if t != "" {
			lines = append(lines, t)
		}
		cur = cur[:0]
	}
	for _, r := range runs {
		if len(cur) > 0 && absF(cur[0].Y-r.Y) > 2.5 {
			flushLine()
		}
		cur = append(cur, r)
	}
	flushLine()
	// Image stream se aaya kachra hatao: asli text me zyadatar chhape jaane
	// wale akshar hote hain.
	out := lines[:0]
	for _, l := range lines {
		if printableRatio(l) > 0.75 {
			out = append(out, l)
		}
	}
	return out
}

func printableRatio(s string) float64 {
	if s == "" {
		return 0
	}
	ok := 0
	n := 0
	for _, r := range s {
		n++
		if r >= 32 && r != 127 {
			ok++
		}
	}
	if n == 0 {
		return 0
	}
	return float64(ok) / float64(n)
}

func absF(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// ---------- font CMap: PDF me text glyph codes me hota hai ----------
//
// Zyadatar invoice PDF me font subset hota hai: byte "5" ka matlab glyph 5
// hota hai, ashar "K" nahi. Isliye har font ki apni ToUnicode CMap padhni
// padti hai. Wahi neeche hota hai - koi andaza nahi.

type pdfFont struct {
	cmap map[uint16]rune
	two  bool // Type0/Identity-H: 2-byte codes
}

// pdfObjects: "N 0 obj ... endobj" blocks, object number ke saath.
func pdfObjects(b []byte) map[int][]byte {
	out := map[int][]byte{}
	i := 0
	for {
		j := bytes.Index(b[i:], []byte(" obj"))
		if j < 0 {
			break
		}
		j += i
		// "1 0 obj": pehle generation, phir object number
		k := j - 1
		readNum := func() int {
			for k >= 0 && (b[k] == ' ' || b[k] == '\n' || b[k] == '\r') {
				k--
			}
			e := k
			for k >= 0 && b[k] >= '0' && b[k] <= '9' {
				k--
			}
			if e > k {
				v, _ := strconv.Atoi(string(b[k+1 : e+1]))
				return v
			}
			return 0
		}
		readNum() // generation
		num := readNum()
		end := bytes.Index(b[j:], []byte("endobj"))
		if end < 0 {
			break
		}
		if num > 0 {
			out[num] = b[j : j+end]
		}
		i = j + end + len("endobj")
	}
	return out
}

func objStreamData(block []byte) []byte {
	i := bytes.Index(block, []byte("stream"))
	if i < 0 {
		return nil
	}
	j := i + len("stream")
	for j < len(block) && (block[j] == '\r' || block[j] == '\n') {
		j++
	}
	k := bytes.Index(block[j:], []byte("endstream"))
	if k < 0 {
		return nil
	}
	data := block[j : j+k]
	if d, err := inflate(data); err == nil {
		return d
	}
	return data
}

// parseCMap: beginbfchar/beginbfrange se code -> rune.
func parseCMap(b []byte) map[uint16]rune {
	out := map[uint16]rune{}
	s := string(b)
	for {
		i := strings.Index(s, "beginbfchar")
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], "endbfchar")
		if j < 0 {
			break
		}
		body := s[i+len("beginbfchar") : i+j]
		for _, m := range reBfChar.FindAllStringSubmatch(body, -1) {
			src, _ := strconv.ParseUint(m[1], 16, 32)
			dst := decodeUTF16BE(m[2])
			if dst != 0 {
				out[uint16(src)] = dst
			}
		}
		s = s[i+j+len("endbfchar"):]
	}
	s = string(b)
	for {
		i := strings.Index(s, "beginbfrange")
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], "endbfrange")
		if j < 0 {
			break
		}
		body := s[i+len("beginbfrange") : i+j]
		for _, m := range reBfRange.FindAllStringSubmatch(body, -1) {
			lo, _ := strconv.ParseUint(m[1], 16, 32)
			hi, _ := strconv.ParseUint(m[2], 16, 32)
			base := decodeUTF16BE(m[3])
			for c := lo; c <= hi && c-lo < 512; c++ {
				out[uint16(c)] = base + rune(c-lo)
			}
		}
		s = s[i+j+len("endbfrange"):]
	}
	return out
}

func decodeUTF16BE(h string) rune {
	h = strings.TrimSpace(strings.Trim(h, "<>"))
	if len(h) < 4 {
		if len(h) == 2 {
			v, _ := strconv.ParseUint(h, 16, 32)
			return rune(v)
		}
		return 0
	}
	v, err := strconv.ParseUint(h[:4], 16, 32)
	if err != nil {
		return 0
	}
	return rune(v)
}

var reTf = regexp.MustCompile(`/([A-Za-z0-9]+)\s+[0-9.]+\s+Tf`)

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

var (
	reBfChar  = regexp.MustCompile(`<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>`)
	reBfRange = regexp.MustCompile(`<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>`)
	reFontRes = regexp.MustCompile(`/([A-Za-z0-9]+)\s+(\d+)\s+0\s+R`)
	reToUni   = regexp.MustCompile(`/ToUnicode\s+(\d+)\s+0\s+R`)
)

// pdfFonts: resource name (/R8) -> font ki cmap.
func pdfFonts(b []byte) map[string]*pdfFont {
	objs := pdfObjects(b)
	// font object -> cmap object
	fontCMap := map[int]map[uint16]rune{}
	twoByte := map[int]bool{}
	for num, blk := range objs {
		if m := reToUni.FindSubmatch(blk); m != nil {
			cm, _ := strconv.Atoi(string(m[1]))
			if cb, ok := objs[cm]; ok {
				data := objStreamData(cb)
				if data == nil {
					data = cb
				}
				fontCMap[num] = parseCMap(data)
			}
		}
		if bytes.Contains(blk, []byte("/Type0")) || bytes.Contains(blk, []byte("Identity-H")) {
			twoByte[num] = true
		}
	}
	out := map[string]*pdfFont{}
	for _, blk := range objs {
		fi := bytes.Index(blk, []byte("/Font"))
		if fi < 0 {
			continue
		}
		seg := blk[fi:]
		if e := bytes.Index(seg, []byte(">>")); e > 0 {
			seg = seg[:e]
		}
		for _, m := range reFontRes.FindAllSubmatch(seg, -1) {
			name := string(m[1])
			num, _ := strconv.Atoi(string(m[2]))
			if cm, ok := fontCMap[num]; ok {
				out[name] = &pdfFont{cmap: cm, two: twoByte[num]}
			}
		}
	}
	return out
}
