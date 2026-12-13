package main

// 1.90: Trial Balance ke liye ek chhota endpoint. Jo data sync ne Tally se
// padha (RESULT_DATA) wahi lautaata hai - koi naya Tally read nahi, koi
// hisaab yahan nahi.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
)

func tbPayload() map[string]interface{} {
	out := map[string]interface{}{"ok": true}
	if RESULT_DATA != nil {
		out["trial_balance"] = RESULT_DATA["trial_balance"]
		out["pnl"] = RESULT_DATA["pnl"]
		out["pnl_read"] = RESULT_DATA["pnl_read"]
		out["balance_sheet"] = RESULT_DATA["balance_sheet"]
		return out
	}
	b, err := os.ReadFile(filepath.Join(privateDir(), OUT_FILE))
	if err != nil {
		return map[string]interface{}{"ok": false, "note": "No data yet. Run a sync on the PC first."}
	}
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		return map[string]interface{}{"ok": false, "note": "The saved file could not be read."}
	}
	out["trial_balance"] = m["trial_balance"]
	out["pnl"] = m["pnl"]
	out["pnl_read"] = m["pnl_read"]
	out["balance_sheet"] = m["balance_sheet"]
	return out
}

func tbHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	writeJSON(w, tbPayload())
}
