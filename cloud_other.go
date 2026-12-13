//go:build !windows

package main

// Windows ke bahar (test rig) DPAPI nahi hai: file 0600 par rakhi jaati hai.
// Asli user Windows par hai, jahan cloud_win.go chalta hai.

import "encoding/base64"

func cloudProtect(raw []byte) (string, string, error) {
	return base64.StdEncoding.EncodeToString(raw), "plain", nil
}

func cloudUnprotect(blob, how string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(blob)
}
