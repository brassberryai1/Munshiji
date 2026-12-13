//go:build windows

package main

// Windows par token aur password DPAPI se bandhe rehte hain: sirf usi Windows
// user se khulte hain, file copy karke doosre PC par kaam nahi karte.

import (
	"encoding/base64"
	"errors"
	"syscall"
	"unsafe"
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

var (
	crypt32       = syscall.NewLazyDLL("crypt32.dll")
	kernel32      = syscall.NewLazyDLL("kernel32.dll")
	procProtect   = crypt32.NewProc("CryptProtectData")
	procUnprotect = crypt32.NewProc("CryptUnprotectData")
	procLocalFree = kernel32.NewProc("LocalFree")
)

const cryptProtectUIForbidden = 0x1

func cloudProtect(raw []byte) (string, string, error) {
	if len(raw) == 0 {
		return "", "dpapi", errors.New("nothing to protect")
	}
	in := dataBlob{cbData: uint32(len(raw)), pbData: &raw[0]}
	var out dataBlob
	r, _, err := procProtect.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0,
		uintptr(cryptProtectUIForbidden), uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return "", "dpapi", err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	b := unsafe.Slice(out.pbData, out.cbData)
	return base64.StdEncoding.EncodeToString(b), "dpapi", nil
}

func cloudUnprotect(blob, how string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(blob)
	if err != nil || len(b) == 0 {
		return nil, errors.New("secret is damaged")
	}
	if how != "dpapi" {
		return b, nil
	}
	in := dataBlob{cbData: uint32(len(b)), pbData: &b[0]}
	var out dataBlob
	r, _, e := procUnprotect.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0,
		uintptr(cryptProtectUIForbidden), uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, e
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))
	return unsafe.Slice(out.pbData, out.cbData), nil
}
