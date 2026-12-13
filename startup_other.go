//go:build !windows

package main

import (
	"encoding/json"
	"errors"
	"os"
)

// Windows ke bahar registry nahi hoti. App waisi hi chalti hai.
//
// HISAB_FAKE_REG=<file> set ho to ek nakli HKCU\...\Run us file par chalti
// hai - sirf rig proof ke liye. Ye file Windows build me kabhi nahi jaati
// (build tag !windows), isliye his PC par iska koi asar nahi.
func init() {
	path := os.Getenv("HISAB_FAKE_REG")
	if path == "" {
		startupSupported = false
		return
	}
	startupSupported = true
	regRun = fakeRegRunner(path)
}

func fakeRegRunner(path string) func(args ...string) (string, error) {
	load := func() map[string]string {
		m := map[string]string{}
		if b, err := os.ReadFile(path); err == nil {
			json.Unmarshal(b, &m)
		}
		return m
	}
	save := func(m map[string]string) {
		b, _ := json.MarshalIndent(m, "", "  ")
		os.WriteFile(path, b, 0644)
	}
	missing := func() (string, error) {
		return "ERROR: The system was unable to find the specified registry key or value.", errors.New("exit status 1")
	}
	return func(args ...string) (string, error) {
		if len(args) < 4 {
			return "ERROR: Invalid syntax.", errors.New("exit status 1")
		}
		name := args[3]
		m := load()
		switch args[0] {
		case "delete":
			if _, ok := m[name]; !ok {
				return missing()
			}
			delete(m, name)
			save(m)
			return "The operation completed successfully.", nil
		case "add":
			if len(args) < 8 {
				return "ERROR: Invalid syntax.", errors.New("exit status 1")
			}
			m[name] = args[7]
			save(m)
			return "The operation completed successfully.", nil
		case "query":
			v, ok := m[name]
			if !ok {
				return missing()
			}
			return "    " + name + "    REG_SZ    " + v, nil
		}
		return "ERROR: Invalid syntax.", errors.New("exit status 1")
	}
}
