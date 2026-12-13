//go:build console && windows

package main

// Windows ke purane console (cmd.exe) me Devanagari dikhane ke liye
// output code page UTF-8 (65001) karni padti hai.

import "syscall"

func init() {
	k := syscall.NewLazyDLL("kernel32.dll")
	setCP := k.NewProc("SetConsoleOutputCP")
	setCP.Call(65001)
	_ = k.NewProc("SetConsoleCP").Find()
}
