//go:build windows

package main

import (
	"path/filepath"
	"syscall"
)

// lockData: data folder par OS-level lock. Do copy ek hi waqt me data ko
// likh sakti hain - port se andaza nahi, kyunki port kisi aur ka bhi ho sakta
// hai. Windows par file share mode 0: doosri copy ko handle hi nahi milta.
func lockData(dir string) (func(), error) {
	p, err := syscall.UTF16PtrFromString(filepath.Join(dir, "munshi.lock"))
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0, // koi sharing nahi
		nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return func() { syscall.CloseHandle(h) }, nil
}
