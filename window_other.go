//go:build !windows

package main

// window_other.go - Windows ke baahar screen ka area poochne ka koi seedha
// raasta nahi. 0, 0 ka matlab: window apne aap poori screen par khulegi.
func screenWorkArea() (int, int) { return 0, 0 }
