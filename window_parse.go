package main

import (
	"strconv"
	"strings"
)

// parseWorkArea: PowerShell ka jawab "1920x1040" -> 1920, 1040.
// Jo bhi galat ho - khali, ulta, chhota, bada - to 0, 0, aur app
// --start-fullscreen par chali jaati hai.
//
// Ye hissa alag file me hai taaki rig par test ho sake. PowerShell ko
// bulaane wala hissa window_windows.go me hai (wo sirf Windows par chalta hai).
func parseWorkArea(out string) (int, int) {
	parts := strings.Split(strings.TrimSpace(out), "x")
	if len(parts) != 2 {
		return 0, 0
	}
	w, e1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, e2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if e1 != nil || e2 != nil || w < 800 || h < 600 || w > 12000 || h > 12000 {
		return 0, 0
	}
	return w, h
}
