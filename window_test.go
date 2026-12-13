package main

import "testing"

// TestWindowArgs: window kis size par khulegi. Screen ka area mila to wahi
// (frame aur buttons ke saath), warna poora full screen - aur dono me app
// window hi rehni chahiye, browser tab nahi.
func TestWindowArgs(t *testing.T) {
	got := windowArgsFor("http://127.0.0.1:8090", 1920, 1040)
	// 1.74: window poore screen par - size ke saath maximised bhi.
	want := []string{"--app=http://127.0.0.1:8090", "--window-size=1920,1040", "--window-position=0,0", "--start-maximized"}
	if len(got) != len(want) {
		t.Fatalf("measured: got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("measured: got %v want %v", got, want)
		}
	}
	got = windowArgsFor("http://127.0.0.1:8090", 0, 0)
	want = []string{"--app=http://127.0.0.1:8090", "--start-maximized", "--window-size=1920,1080", "--window-position=0,0"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("fallback: got %v want %v", got, want)
	}
}

// screenWorkArea PowerShell se "1920x1040" jaisa jawab maangta hai. Us jawab
// ko padhne wala hissa yahan test hota hai - rig par PowerShell nahi hota.
func TestParseWorkArea(t *testing.T) {
	ok := map[string][2]int{
		"1920x1040":         {1920, 1040},
		"1366x768":          {1366, 768},
		" 2560 x 1400 \r\n": {2560, 1400},
		"3840x2160":         {3840, 2160},
	}
	for in, want := range ok {
		w, h := parseWorkArea(in)
		if w != want[0] || h != want[1] {
			t.Fatalf("%q -> %d,%d, want %d,%d", in, w, h, want[0], want[1])
		}
	}
	bad := []string{"", "abc", "1920", "1920x", "x1040", "0x0", "799x1040", "1920x599", "12001x1040", "1920x12001", "-1920x1040", "1920x1040x2"}
	for _, in := range bad {
		w, h := parseWorkArea(in)
		if w != 0 || h != 0 {
			t.Fatalf("%q should have fallen back to full screen, got %d,%d", in, w, h)
		}
	}
}
