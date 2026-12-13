package main

// 1.66: stock screen ka diagnostic. Do cheezein alag karke batata hai:
//   - saved file me item lines hain ya nahi (file ke apne ank)
//   - item-lines ki request chali ya fail hui (browser jo kehta hai)
// Warna "request fail hui" aur "file me item lines nahi" ek jaise dikhte hain.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
)

type stockDiag struct {
	File        string   `json:"file"`
	FileBytes   int64    `json:"file_bytes"`
	Exists      bool     `json:"exists"`
	Vouchers    int      `json:"vouchers"`
	WithItems   int      `json:"with_items"`
	WithLines   int      `json:"with_lines"`
	ItemLines   int      `json:"item_lines"`
	SampleItems []string `json:"sample_items,omitempty"`
	Error       string   `json:"error,omitempty"`
}

func stockDiagHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	out := stockDiag{}
	p := filepath.Join(BASE_DIR, PRIVATE_DIR, OUT_FILE)
	out.File = p
	if st, err := os.Stat(p); err == nil {
		out.Exists = true
		out.FileBytes = st.Size()
	} else {
		out.Error = "saved file not found: " + err.Error()
		json.NewEncoder(w).Encode(out)
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		out.Error = "saved file could not be read: " + err.Error()
		json.NewEncoder(w).Encode(out)
		return
	}
	var doc struct {
		Vouchers []struct {
			Items   []map[string]interface{} `json:"items"`
			Ledgers []map[string]interface{} `json:"ledgers"`
		} `json:"vouchers"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		out.Error = "saved file is not readable JSON: " + err.Error()
		json.NewEncoder(w).Encode(out)
		return
	}
	out.Vouchers = len(doc.Vouchers)
	for _, v := range doc.Vouchers {
		if len(v.Ledgers) > 0 {
			out.WithLines++
		}
		if len(v.Items) > 0 {
			out.WithItems++
			out.ItemLines += len(v.Items)
			if len(out.SampleItems) < 5 {
				if nm, ok := v.Items[0]["item"].(string); ok && nm != "" {
					out.SampleItems = append(out.SampleItems, nm)
				}
			}
		}
	}
	json.NewEncoder(w).Encode(out)
}
