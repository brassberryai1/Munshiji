//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// hideWindow: PowerShell chalaate waqt kaali console window na dikhe.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
