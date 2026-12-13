package main

// quit.go - 1.51: app ko band karne ka asli raasta.
//
// Pehle window ka X band karne se sirf browser window band hoti thi; program
// parde ke peeche chalta rehta tha aur agle login par khud khul jaata tha.
// Ab Settings me ek Quit hai jo poora program band karta hai.

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// quitHandler: app band karo. Sirf is PC se (lanGuard), aur sirf POST.
// pendingEntryFiles: kitni entry files Tally me likhne ke liye padi hain.
func pendingEntryFiles() int {
	dir := privateDir()
	n := 0
	for _, d := range []string{dir, BASE_DIR} {
		ms, _ := filepath.Glob(filepath.Join(d, "hisab-entries-*.json*"))
		n += len(ms)
	}
	return n
}

func plural(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

func quitHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	// 1.74: jo entry Tally me likhne ke liye padi hai, use chupchaap nahi
	// phenkte. Aisi haalat me app band nahi hota - window khud batati hai.
	if n := pendingEntryFiles(); n > 0 {
		writeJSON(w, map[string]interface{}{"ok": false, "busy": true,
			"message": "There " + plural(n) + " " + strconv.Itoa(n) + " entry waiting to be written to Tally. Close the window yourself once you have dealt with it."})
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true, "message": "Munshiji is closing"})
	go func() {
		// Jawab browser tak pahunch jaye, phir band.
		time.Sleep(400 * time.Millisecond)
		os.Exit(0)
	}()
}
