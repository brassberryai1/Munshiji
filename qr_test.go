package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// QR ka poora matrix ek hi string me - hash badla to QR badla.
func qrHash(text string) string {
	m := QREncode(text)
	var b strings.Builder
	for _, row := range m {
		for _, c := range row {
			if c {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
		}
		b.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func TestQRMatrix(t *testing.T) {
	cases := map[string]string{
		"upi://pay?pa=shop@example&pn=Sample Shop&am=17355.00&cu=INR": "762f2f0ce36ae368d66ea953a8d60422d4453d3fe4997024441bf49e747465ce",
		"HELLO WORLD": "3b8cac155a16d18735e826f7e760afef4b0228ff9c3d160ffba79502e238aa06",
	}
	for text, want := range cases {
		got := qrHash(text)
		if strings.HasPrefix(want, "PLACEHOLDER") {
			t.Logf("%q -> %s", text, got)
			continue
		}
		if got != want {
			t.Fatalf("QR matrix changed for %q: %s", text, got)
		}
	}
}
