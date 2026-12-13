//go:build windows && write

package main

import (
	"syscall"
	"unsafe"
)

func commitWriteJournal(src, dst string) error {
	from, e := syscall.UTF16PtrFromString(src)
	if e != nil {
		return e
	}
	to, e := syscall.UTF16PtrFromString(dst)
	if e != nil {
		return e
	}
	move := syscall.NewLazyDLL("kernel32.dll").NewProc("MoveFileExW")
	ok, _, callErr := move.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0x9) // REPLACE_EXISTING | WRITE_THROUGH
	if ok == 0 {
		return callErr
	}
	return nil
}
