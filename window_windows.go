//go:build windows

package main

// window_windows.go - Windows par screen ka kaam ka area (taskbar ke bina),
// taaki app ki window poore desktop par khule - frame aur buttons ke saath.

import (
	"os/exec"
	"syscall"
	"time"
)

// screenWorkArea: desktop ka kaam ka area pixels me. Na mile to 0, 0.
// PowerShell se poochte hain - koi naya program install nahi karna padta.
func screenWorkArea() (int, int) {
	ps := `Add-Type -AssemblyName System.Windows.Forms; ` +
		`$w=[System.Windows.Forms.Screen]::PrimaryScreen.WorkingArea; ` +
		`Write-Output ($w.Width.ToString() + "x" + $w.Height.ToString())`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	// Console window na dikhe.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	type res struct {
		out string
		err error
	}
	ch := make(chan res, 1)
	go func() {
		b, err := cmd.Output()
		ch <- res{string(b), err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			return 0, 0
		}
		return parseWorkArea(r.out)
	case <-time.After(4 * time.Second):
		return 0, 0
	}
}
