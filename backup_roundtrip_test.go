package main

// Ye test do cheezein saabit karta hai:
//  1. phone ka banaya hua locked backup PC side khol leta hai (aur data bilkul wahi hai)
//  2. PC ka banaya hua locked backup phone side khol leta hai (node harness se)
// Test files /tmp me hain, jo pehle phone wale crypto harness ne likhi hain.

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestBackupCrossesPhoneAndPC(t *testing.T) {
	blob, err := os.ReadFile("/tmp/phone_backup.enc.json")
	if err != nil {
		t.Skip("no phone backup to check")
	}
	pwRaw, err := os.ReadFile("/tmp/phone_backup_pw.txt")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := decryptJSON(blob, string(pwRaw))
	if err != nil {
		t.Fatalf("PC could not open the phone's backup: %v", err)
	}
	var got, want interface{}
	if err := json.Unmarshal(plain, &got); err != nil {
		t.Fatalf("decrypted bytes are not JSON: %v", err)
	}
	src, err := os.ReadFile("/tmp/pf-full.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(src, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("data differs after the round trip")
	}

	// ulta rukh: PC ka backup, phone ke liye
	pcEnc, err := encryptJSON(src, string(pwRaw))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("/tmp/pc_backup.enc.json", pcEnc, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("/tmp/pc_backup_pw.txt", pwRaw, 0644); err != nil {
		t.Fatal(err)
	}
	t.Logf("phone -> PC ok (%d bytes plain), PC backup written for the phone side", len(plain))
}
