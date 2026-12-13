//go:build !write

package main

// Read-only build (1.49 aur uske jaisa). Yahan Tally me likhne ka koi raasta
// nahi hai: handlers saaf mana kar dete hain, aur automatic raasta kuch
// karta hi nahi. Write wala asli code `-tags write` (1.50) me hai.

import "net/http"

func writeEntryHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]interface{}{"ok": false, "refused": true,
		"message": "This build does not write to Tally. Munshiji has no path that creates a voucher in Tally."})
}

func writeSettingsHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]interface{}{"saved": false, "button": false, "auto": false,
		"message": "This build does not write to Tally."})
}

func writeStateHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]interface{}{"enabled": false, "button": false, "auto": false, "written_count": 0, "last": map[string]interface{}{}})
}

func autoWriteEntry(e phoneEntry) {}

func phoneWriteStatus(_ []phoneEntry)                               {}
func writeResolutionHandler(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }

func writeTestHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]interface{}{"ok": false, "refused": true,
		"message": "This build does not write to Tally."})
}
