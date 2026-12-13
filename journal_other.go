//go:build !windows && write

package main

import (
	"os"
	"path/filepath"
)

func commitWriteJournal(src, dst string) error {
	if err := os.Rename(src, dst); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(dst))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
