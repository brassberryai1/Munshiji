//go:build write

package main

// TestAutoWrite: automatic raasta - switch on, entry aayi, khud likhi gayi.
// Ye test rig (mock Tally) par chalta hai, port 9000 par.

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAutoWrite(t *testing.T) {
	dir := t.TempDir()
	old := BASE_DIR
	BASE_DIR = dir
	defer func() { BASE_DIR = old }()
	os.MkdirAll(filepath.Join(dir, PRIVATE_DIR), 0755)
	// data copy from the rig run
	src := "/tmp/w150-data/Hisab-Private-Data"
	for _, f := range []string{"hisab-data.json", "voucher-cache.json", "phone-inbox.json"} {
		b, err := os.ReadFile(filepath.Join(src, f))
		if err != nil {
			t.Skipf("no rig data (%v)", err)
		}
		os.WriteFile(filepath.Join(dir, PRIVATE_DIR, f), b, 0644)
	}
	st.mu.Lock()
	st.settings.WriteButton = true
	st.settings.WriteAuto = true
	st.mu.Unlock()

	e := phoneEntry{ID: "auto-test-01", Type: "receipt", Date: "2026-12-10", Party: "Agarwal & Sons", Amount: 777, Narration: "auto test"}
	autoWriteEntry(e)

	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if w, ok := alreadyWritten("auto-test-01"); ok {
			if w.How != "auto" {
				t.Fatalf("written but how=%q", w.How)
			}
			t.Logf("auto write ok: voucher %s confirmed by %s", w.VoucherNo, w.Confirmed)
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatal("the automatic path did not write the entry")
}
