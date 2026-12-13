//go:build !console

package main

// phonedrive.go - phone ne entry Drive me rakhi, PC use wahan se utha leta hai.
//
// Jab phone ghar ke WiFi par nahi hai, wo entry ko usi envelope me lock
// karke apni Google Drive me rakhta hai. Drive for Desktop us file ko is PC
// ke folder me utaar deta hai, aur yahan se entry apne aap inbox me aa
// jaati hai - wahi inbox jahan WiFi wali entries aati hain.
//
// Koi token, koi API, koi server beech me nahi: Drive ka apna client file
// utaarta hai. File lock hai, isliye Drive par bhi kuch padha nahi jaata.
//
// Folder: phone "Munshi inbox" naam ka folder banata hai. PC use teen jagah
// dhoondhta hai - settings me diya hua, snapshot folder ke bagal me, aur
// Windows ke default Google Drive folder me.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const driveInboxName = "Munshiji inbox"
// Purana naam: Rajiv ke Drive me pehle se "Munshi inbox" ho sakta hai.
// PC use bhi padhta hai, warna purani pending entries wahin phansi reh jaati.
const driveInboxOld = "Munshi inbox"
const driveDoneName = "done"

// driveInboxCandidates: jahan folder ho sakta hai, pehle se baad tak.
func driveInboxCandidates() []string {
	st.mu.Lock()
	explicit := strings.TrimSpace(st.settings.InboxFolder)
	snap := strings.TrimSpace(st.settings.SnapFolder)
	st.mu.Unlock()

	var out []string
	if explicit != "" {
		out = append(out, explicit)
	}
	if snap != "" {
		out = append(out, filepath.Join(filepath.Dir(snap), driveInboxName))
	}
	home, herr := os.UserHomeDir()
	if herr == nil {
		out = append(out, filepath.Join(home, "Google Drive", "My Drive", driveInboxName))
	}
	// Purane naam wala folder bhi - jo entries wahan padi hain, wo bhi inbox me aayein.
	if snap != "" {
		out = append(out, filepath.Join(filepath.Dir(snap), driveInboxOld))
	}
	if herr == nil {
		out = append(out, filepath.Join(home, "Google Drive", "My Drive", driveInboxOld))
	}
	return out
}

// driveInboxDirs: sab folders jo abhi maujood hain (naya pehle, purana baad me).
func driveInboxDirs() []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range driveInboxCandidates() {
		if seen[d] {
			continue
		}
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

func driveInboxDir() string {
	for _, d := range driveInboxCandidates() {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d
		}
	}
	return ""
}

// scanDriveInbox: folder me padi har locked entry inbox me daalo, phir
// done/ me sarak do - taaki ek hi entry do baar na aaye.
// Lautata hai: kitni nayi mili. Galti par (file kharab) file wahin rehti hai.
func scanDriveInbox() int {
	dirs := driveInboxDirs()
	if len(dirs) == 0 {
		return 0
	}
	key := syncKeyBytes()
	if len(key) != 32 {
		return 0
	}
	total := 0
	for _, dir := range dirs {
		total += scanDriveInboxDir(dir, key)
	}
	return total
}

func scanDriveInboxDir(dir string, key []byte) int {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return 0
	}
	doneDir := filepath.Join(dir, driveDoneName)
	added := 0
	for _, p := range files {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var env syncEnvelope
		if json.Unmarshal(raw, &env) != nil || env.ID == "" {
			continue // is folder me koi aur file padi hai; use chhedo mat
		}
		plain, err := openSyncEnvelope(key, env)
		if err != nil {
			continue // doosre PC ka file, ya chabi badal gayi: wahin rehne do
		}
		var p2 struct {
			Kind      string      `json:"kind"`
			ID        string      `json:"id"`
			TypedBy   string      `json:"typed_by"`
			TypedAt   string      `json:"typed_at"`
			Type      string      `json:"type"`
			TypeKey   string      `json:"type_key"`
			Date      string      `json:"date"`
			Party     string      `json:"party"`
			Amount    float64     `json:"amount"`
			Narration string      `json:"narration"`
			Lines     []phoneLine `json:"lines"`
		}
		if json.Unmarshal(plain, &p2) != nil || p2.Kind != "entry" {
			continue
		}
		e := phoneEntry{
			ID: env.ID, From: "phone", TypedBy: p2.TypedBy, TypedAt: p2.TypedAt,
			ReceivedAt: nowStamp(), How: "drive", Type: p2.Type, TypeKey: p2.TypeKey,
			Date: p2.Date, Party: p2.Party, Amount: p2.Amount,
			Narration: p2.Narration, Lines: p2.Lines,
		}
		if e.TypedAt == "" {
			e.TypedAt = env.CreatedAt
		}
		fresh, err := addPhoneEntry(e)
		if err != nil {
			continue
		}
		if fresh {
			added++
			say("Phone entry from Drive:", e.Type, e.Party)
			// Automatic raasta: switch on hai to Drive se aayi entry bhi
			// seedha Tally me chali jaayegi.
			autoWriteEntry(e)
		}
		// Chahe nayi thi ya pehle se thi: file ko done/ me saraka do, warna
		// wo har baar phir padhi jaayegi.
		os.MkdirAll(doneDir, 0755)
		os.Rename(p, filepath.Join(doneDir, filepath.Base(p)))
	}
	return added
}
