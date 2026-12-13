//go:build windows

package main

import (
	"os"
	"path/filepath"
)

// OLD_EXE_LEFT: rename ke baad purana exe abhi bhi folder me hai.
var OLD_EXE_LEFT bool

// removeOldExes: rename ke baad purane exe program folder me pade reh jaate hain
// aur Windows unhi ko chalu karta rehta hai. Naye exe ke pehle chalne par purane
// hata diye jaate hain. Data folder ko haath nahi lagta.
func removeOldExes() {
	// Fail open: kuch bhi fail ho - file locked, permission, registry - app
	// phir bhi khulti hai. Purana exe pada reh jaye to Settings me likha
	// jaata hai; app rukti nahi.
	defer func() { recover() }()
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return
	}
	dir := filepath.Dir(exe)
	for _, n := range []string{"Hisab-Sync.exe"} {
		old := filepath.Join(dir, n)
		if filepath.Clean(old) == filepath.Clean(exe) {
			continue
		}
		if _, err := os.Stat(old); err == nil {
			if os.Remove(old) != nil {
				OLD_EXE_LEFT = true
			}
		}
	}
}
