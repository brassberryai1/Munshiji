package main

import (
	"fmt"
	"strings"
)

// Chhota QR encoder - byte mode, error correction M, version 1..10.
// Sirf UPI QR ke liye: text chhota hota hai (80-100 akshar), isliye itne
// version kaafi hain. Koi bahar ki library nahi - apna hi code.

type qrBlock struct{ count, total, data int }

var qrBlocksM = [11][]qrBlock{
	1:  {{1, 26, 16}},
	2:  {{1, 44, 28}},
	3:  {{1, 70, 44}},
	4:  {{2, 50, 32}},
	5:  {{2, 67, 43}},
	6:  {{4, 43, 27}},
	7:  {{4, 49, 31}},
	8:  {{2, 60, 38}, {2, 61, 39}},
	9:  {{3, 58, 36}, {2, 59, 37}},
	10: {{4, 69, 43}, {1, 70, 44}},
}

var qrAlign = [11][]int{
	1:  {},
	2:  {6, 18},
	3:  {6, 22},
	4:  {6, 26},
	5:  {6, 30},
	6:  {6, 34},
	7:  {6, 22, 38},
	8:  {6, 24, 42},
	9:  {6, 26, 46},
	10: {6, 28, 50},
}

// ---------- GF(256) ----------

var qrExp [512]byte
var qrLog [256]int

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		qrExp[i] = byte(x)
		qrLog[x] = i
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11d
		}
	}
	for i := 255; i < 512; i++ {
		qrExp[i] = qrExp[i-255]
	}
}

func qrMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return qrExp[qrLog[a]+qrLog[b]]
}

func qrGenPoly(deg int) []byte {
	poly := make([]byte, deg)
	poly[deg-1] = 1
	root := byte(1)
	for i := 0; i < deg; i++ {
		for j := 0; j < deg; j++ {
			poly[j] = qrMul(poly[j], root)
			if j+1 < deg {
				poly[j] ^= poly[j+1]
			}
		}
		root = qrMul(root, 2)
	}
	return poly
}

func qrRS(data []byte, deg int) []byte {
	gen := qrGenPoly(deg)
	res := make([]byte, deg)
	for _, b := range data {
		f := b ^ res[0]
		copy(res, res[1:])
		res[deg-1] = 0
		for i := 0; i < deg; i++ {
			res[i] ^= qrMul(gen[i], f)
		}
	}
	return res
}

// ---------- bit buffer ----------

type qrBits struct{ bits []bool }

func (b *qrBits) add(val int, n int) {
	for i := n - 1; i >= 0; i-- {
		b.bits = append(b.bits, (val>>uint(i))&1 == 1)
	}
}

// ---------- encode ----------

func qrCapacityBytes(v int) int {
	total := 0
	for _, blk := range qrBlocksM[v] {
		total += blk.count * blk.data
	}
	return total
}

// QREncode text ko QR modules me badalta hai. Har row me true = kaala.
func QREncode(text string) [][]bool {
	data := []byte(text)
	v := 0
	for ver := 1; ver <= 10; ver++ {
		ccBits := 8
		if ver >= 10 {
			ccBits = 16
		}
		need := 4 + ccBits + len(data)*8
		if need <= qrCapacityBytes(ver)*8 {
			v = ver
			break
		}
	}
	if v == 0 {
		return nil // bahut lamba text
	}
	ccBits := 8
	if v >= 10 {
		ccBits = 16
	}
	var bb qrBits
	bb.add(4, 4) // byte mode
	bb.add(len(data), ccBits)
	for _, b := range data {
		bb.add(int(b), 8)
	}
	capBits := qrCapacityBytes(v) * 8
	term := capBits - len(bb.bits)
	if term > 4 {
		term = 4
	}
	for i := 0; i < term; i++ {
		bb.bits = append(bb.bits, false)
	}
	for len(bb.bits)%8 != 0 {
		bb.bits = append(bb.bits, false)
	}
	pad := []byte{0xEC, 0x11}
	pi := 0
	for len(bb.bits)/8 < qrCapacityBytes(v) {
		bb.add(int(pad[pi%2]), 8)
		pi++
	}
	all := make([]byte, len(bb.bits)/8)
	for i, bit := range bb.bits {
		if bit {
			all[i/8] |= 1 << uint(7-i%8)
		}
	}

	// blocks
	type blk struct{ data, ecc []byte }
	var blocks []blk
	off := 0
	eccLen := 0
	for _, g := range qrBlocksM[v] {
		for i := 0; i < g.count; i++ {
			d := all[off : off+g.data]
			off += g.data
			eccLen = g.total - g.data
			blocks = append(blocks, blk{append([]byte(nil), d...), qrRS(d, eccLen)})
		}
	}
	var out []byte
	maxData := 0
	for _, b := range blocks {
		if len(b.data) > maxData {
			maxData = len(b.data)
		}
	}
	for i := 0; i < maxData; i++ {
		for _, b := range blocks {
			if i < len(b.data) {
				out = append(out, b.data[i])
			}
		}
	}
	for i := 0; i < eccLen; i++ {
		for _, b := range blocks {
			out = append(out, b.ecc[i])
		}
	}

	size := 17 + 4*v
	mod := make([][]bool, size)
	fn := make([][]bool, size)
	for i := range mod {
		mod[i] = make([]bool, size)
		fn[i] = make([]bool, size)
	}
	set := func(x, y int, dark bool) {
		mod[y][x] = dark
		fn[y][x] = true
	}
	// finder + separator
	drawFinder := func(cx, cy int) {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := cx+dx, cy+dy
				if x < 0 || y < 0 || x >= size || y >= size {
					continue
				}
				d := dx
				if d < 0 {
					d = -d
				}
				e := dy
				if e < 0 {
					e = -e
				}
				m := d
				if e > m {
					m = e
				}
				set(x, y, m != 2 && m != 4)
			}
		}
	}
	drawFinder(3, 3)
	drawFinder(size-4, 3)
	drawFinder(3, size-4)
	// timing
	for i := 8; i < size-8; i++ {
		d := i%2 == 0
		set(6, i, d)
		set(i, 6, d)
	}
	// alignment
	al := qrAlign[v]
	for _, ay := range al {
		for _, ax := range al {
			if (ax == 6 && ay == 6) || (ax == 6 && ay == size-7) || (ax == size-7 && ay == 6) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					m := dx
					if m < 0 {
						m = -m
					}
					e := dy
					if e < 0 {
						e = -e
					}
					n := m
					if e > n {
						n = e
					}
					set(ax+dx, ay+dy, n != 1)
				}
			}
		}
	}
	// reserve format areas
	for i := 0; i < 9; i++ {
		if !fn[8][i] {
			set(i, 8, false)
		}
		if !fn[i][8] {
			set(8, i, false)
		}
	}
	for i := 0; i < 8; i++ {
		set(size-1-i, 8, false)
		set(8, size-1-i, false)
	}
	// version info
	if v >= 7 {
		rem := v
		for i := 0; i < 12; i++ {
			rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
		}
		bits := v<<12 | rem
		for i := 0; i < 18; i++ {
			bit := (bits>>uint(i))&1 == 1
			a := size - 11 + i%3
			b := i / 3
			set(a, b, bit)
			set(b, a, bit)
		}
	}
	// data placement
	i := 0
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < size; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				upward := ((right + 1) & 2) == 0
				y := vert
				if upward {
					y = size - 1 - vert
				}
				if !fn[y][x] && i < len(out)*8 {
					mod[y][x] = (out[i>>3]>>uint(7-i%8))&1 == 1
					i++
				}
			}
		}
	}

	// mask choose
	best := -1
	var bestScore int
	var bestMod [][]bool
	for m := 0; m < 8; m++ {
		mm := make([][]bool, size)
		for r := 0; r < size; r++ {
			mm[r] = make([]bool, size)
			copy(mm[r], mod[r])
		}
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				if fn[y][x] {
					continue
				}
				var inv bool
				switch m {
				case 0:
					inv = (x+y)%2 == 0
				case 1:
					inv = y%2 == 0
				case 2:
					inv = x%3 == 0
				case 3:
					inv = (x+y)%3 == 0
				case 4:
					inv = (x/3+y/2)%2 == 0
				case 5:
					inv = x*y%2+x*y%3 == 0
				case 6:
					inv = (x*y%2+x*y%3)%2 == 0
				case 7:
					inv = ((x+y)%2+x*y%3)%2 == 0
				}
				if inv {
					mm[y][x] = !mm[y][x]
				}
			}
		}
		qrDrawFormat(mm, m)
		sc := qrPenalty(mm)
		if best < 0 || sc < bestScore {
			best, bestScore, bestMod = m, sc, mm
		}
	}
	return bestMod
}

func qrDrawFormat(m [][]bool, mask int) {
	size := len(m)
	data := (0 << 3) | mask // ECC M = 00
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	bits := (data<<10 | rem) ^ 0x5412
	get := func(i int) bool { return (bits>>uint(i))&1 == 1 }
	for i := 0; i <= 5; i++ {
		m[i][8] = get(i)
	}
	m[7][8] = get(6)
	m[8][8] = get(7)
	m[8][7] = get(8)
	for i := 9; i < 15; i++ {
		m[8][14-i] = get(i)
	}
	for i := 0; i < 8; i++ {
		m[8][size-1-i] = get(i)
	}
	for i := 8; i < 15; i++ {
		m[size-15+i][8] = get(i)
	}
	m[size-8][8] = true
}

func qrPenalty(m [][]bool) int {
	size := len(m)
	score := 0
	// rule 1: runs
	for _, horiz := range []bool{true, false} {
		for a := 0; a < size; a++ {
			run := 0
			last := false
			for b := 0; b < size; b++ {
				var v bool
				if horiz {
					v = m[a][b]
				} else {
					v = m[b][a]
				}
				if b > 0 && v == last {
					run++
				} else {
					run = 1
				}
				if run == 5 {
					score += 3
				} else if run > 5 {
					score++
				}
				last = v
			}
		}
	}
	// rule 2: 2x2 blocks
	for y := 0; y < size-1; y++ {
		for x := 0; x < size-1; x++ {
			c := m[y][x]
			if c == m[y][x+1] && c == m[y+1][x] && c == m[y+1][x+1] {
				score += 3
			}
		}
	}
	// rule 3: finder-like
	pat1 := []bool{true, false, true, true, true, false, true, false, false, false, false}
	pat2 := []bool{false, false, false, false, true, false, true, true, true, false, true}
	match := func(get func(int) bool, start int) bool {
		ok1, ok2 := true, true
		for i := 0; i < 11; i++ {
			if get(start+i) != pat1[i] {
				ok1 = false
			}
			if get(start+i) != pat2[i] {
				ok2 = false
			}
		}
		return ok1 || ok2
	}
	for y := 0; y < size; y++ {
		for x := 0; x+11 <= size; x++ {
			if match(func(k int) bool { return m[y][k] }, x) {
				score += 40
			}
			if match(func(k int) bool { return m[k][y] }, x) {
				score += 40
			}
		}
	}
	// rule 4: balance
	dark := 0
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if m[y][x] {
				dark++
			}
		}
	}
	total := size * size
	ratio := dark * 100 / total
	low := ratio - ratio%5
	if low < 0 {
		low = 0
	}
	score += (abs(low-50)/5)*10 + (abs(low+5-50)/5)*10
	return score
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// qrSVG QR modules ko seedha SVG path me likhta hai - print me crisp rehta hai.
func qrSVG(text string) string {
	m := QREncode(text)
	if m == nil {
		return ""
	}
	n := len(m)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="24mm" height="24mm" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="100%%" height="100%%" fill="#ffffff"/><path fill="#111111" d="`, n, n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if m[y][x] {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x, y)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}
