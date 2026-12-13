//go:build !console

package main

// 1.68: invoice ke apne hisse - details aur teen PNG (logo, QR, signature).
// Ye sab sirf uske PC par rehta hai: privateDir()/spice-invoice/. Update ke
// zip me inme se kuch nahi jaata, isliye ye Settings se hi bharne padte hain.

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

var spiceAssetNames = map[string]string{"logo": "logo.png", "qr": "qr.png", "sign": "sign.png", "for": "for.png", "ribbon": "ribbon.png"}

func spiceProfileHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		pr := loadSpiceProfile()
		writeJSON(w, map[string]interface{}{
			"name": pr.Name, "address": pr.Address, "phone1": pr.Phone1, "phone2": pr.Phone2,
			"fssai": pr.FSSAI, "gstin": pr.GSTIN, "email": pr.Email,
			"bank": pr.Bank, "ac_no": pr.ACNo, "branch": pr.Branch, "ifsc": pr.IFSC,
			"terms": strings.Join(pr.Terms, "\n"), "declaration": strings.Join(pr.Decl, "\n"),
			"jurisdiction":   pr.Juris,
			"invoice_format": pr.InvFormat,
			"has_logo":       pr.Logo != "", "has_qr": pr.QR != "", "has_sign": pr.Sign != "", "has_for": pr.ForLine != "", "has_ribbon": pr.Ribbon != "",
			"folder": spiceDir(),
		})
	case "POST":
		var in map[string]interface{}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
			writeJSON(w, map[string]interface{}{"saved": false, "error": "Could not read that."})
			return
		}
		allowed := map[string]bool{"name": true, "address": true, "phone1": true, "phone2": true,
			"fssai": true, "gstin": true, "email": true, "bank": true, "ac_no": true,
			"branch": true, "ifsc": true, "terms": true, "declaration": true, "jurisdiction": true,
			"invoice_format": true}
		out := map[string]interface{}{}
		if b, err := os.ReadFile(spiceProfilePath()); err == nil {
			json.Unmarshal(b, &out)
		}
		for k, v := range in {
			if !allowed[k] {
				continue
			}
			out[k] = strings.TrimSpace(asStr(v))
		}
		if err := os.MkdirAll(spiceDir(), 0755); err != nil {
			writeJSON(w, map[string]interface{}{"saved": false, "error": "Could not make the folder."})
			return
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		if err := os.WriteFile(spiceProfilePath(), b, 0644); err != nil {
			writeJSON(w, map[string]interface{}{"saved": false, "error": "Could not save: " + err.Error()})
			return
		}
		writeJSON(w, map[string]interface{}{"saved": true, "path": spiceProfilePath()})
	default:
		http.Error(w, "method not allowed", 405)
	}
}

func spiceAssetHandler(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("name"))
	file, ok := spiceAssetNames[key]
	if !ok {
		http.Error(w, "unknown asset", 400)
		return
	}
	path := filepath.Join(spiceDir(), file)
	switch r.Method {
	case "GET":
		b, err := os.ReadFile(path)
		if err != nil || len(b) == 0 {
			http.Error(w, "not set", 404)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	case "POST":
		body, err := io.ReadAll(io.LimitReader(r.Body, 6<<20))
		if err != nil || len(body) == 0 {
			writeJSON(w, map[string]interface{}{"saved": false, "error": "No image came in."})
			return
		}
		if !isPNG(body) {
			writeJSON(w, map[string]interface{}{"saved": false, "error": "That file is not a PNG. Save it as PNG and try again."})
			return
		}
		if err := os.MkdirAll(spiceDir(), 0755); err != nil {
			writeJSON(w, map[string]interface{}{"saved": false, "error": "Could not make the folder."})
			return
		}
		if err := os.WriteFile(path, body, 0644); err != nil {
			writeJSON(w, map[string]interface{}{"saved": false, "error": "Could not save: " + err.Error()})
			return
		}
		writeJSON(w, map[string]interface{}{"saved": true, "name": key, "bytes": len(body)})
	case "DELETE":
		os.Remove(path)
		writeJSON(w, map[string]interface{}{"removed": true, "name": key})
	default:
		http.Error(w, "method not allowed", 405)
	}
}

func isPNG(b []byte) bool {
	return len(b) > 8 && b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G'
}
