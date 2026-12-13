//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"syscall"
)

// lockData: wahi baat, POSIX par flock se.
func lockData(dir string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(dir, "munshi.lock"), os.O_CREATE|os.O_RDWR, 0644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}
