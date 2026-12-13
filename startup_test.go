package main

import (
	"errors"
	"strings"
	"testing"
)

// fakeReg: nakli HKCU\...\Run. Bilkul wahi argv jo app reg.exe ko deta hai.
type fakeReg struct {
	vals   map[string]string
	failOn map[string]string // value -> error text
	calls  []string
}

func (f *fakeReg) run(args ...string) (string, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	if len(args) < 4 || args[1] != runKey || args[2] != "/v" {
		return "ERROR: Invalid syntax.", errors.New("exit status 1")
	}
	name := args[3]
	switch args[0] {
	case "delete":
		if msg, bad := f.failOn[name]; bad {
			return "ERROR: " + msg, errors.New("exit status 1")
		}
		if _, ok := f.vals[name]; !ok {
			return "ERROR: The system was unable to find the specified registry key or value.", errors.New("exit status 1")
		}
		delete(f.vals, name)
		return "The operation completed successfully.", nil
	case "add":
		f.vals[name] = args[7]
		return "The operation completed successfully.", nil
	case "query":
		v, ok := f.vals[name]
		if !ok {
			return "ERROR: The system was unable to find the specified registry key or value.", errors.New("exit status 1")
		}
		return "    " + name + "    REG_SZ    " + v, nil
	}
	return "ERROR: Invalid syntax.", errors.New("exit status 1")
}

func rig(f *fakeReg) {
	startupSupported = true
	regRun = f.run
	exePath = func() (string, error) { return `C:\Users\Rajiv\AppData\Local\Hisab-Sync\Munshiji\Munshi.exe`, nil }
}

// 1.50 tak ka bug: toggle off karne par "Munshiji" entry Run me padi rehti thi.
// 1.51: off karne par entry sach me hatni chahiye.
func TestStartupOffRemovesEntry(t *testing.T) {
	f := &fakeReg{vals: map[string]string{
		"Munshiji": `"C:\old\Munshi.exe"`,
		"Hisab Sync":     `"C:\old\Hisab-Sync.exe"`,
		"Hisab-Sync":     `"C:\old\Hisab-Sync.exe"`,
		"Munshi":         `"C:\old\Munshi.exe"`,
		"SomethingElse":  "keep me",
	}}
	rig(f)
	ensureStartup(false)
	t.Logf("after toggle off, HKCU Run = %v", f.vals)
	if _, ok := f.vals["Munshiji"]; ok {
		t.Fatalf("Munshiji is still in the startup list: %v", f.vals)
	}
	for _, n := range startupOldValues {
		if _, ok := f.vals[n]; ok {
			t.Fatalf("%s is still in the startup list", n)
		}
	}
	if _, ok := f.vals["SomethingElse"]; !ok {
		t.Fatal("another program's startup entry was removed")
	}
	if STARTUP_FAILED || STARTUP_STATE != "off" || STARTUP_NOTE != "" {
		t.Fatalf("state=%q failed=%v note=%q", STARTUP_STATE, STARTUP_FAILED, STARTUP_NOTE)
	}
	// delete argv wahi hona chahiye jo Windows samajhta hai
	want := `delete HKCU\Software\Microsoft\Windows\CurrentVersion\Run /v Munshiji /f`
	found := false
	for _, c := range f.calls {
		if c == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("the app never asked Windows to delete the entry; calls: %v", f.calls)
	}
}

// off ke baad on: entry wapas aani chahiye, apne exe ke path ke saath.
func TestStartupOnWritesOwnExe(t *testing.T) {
	f := &fakeReg{vals: map[string]string{"Munshiji": `"C:\old\Munshi.exe"`}}
	rig(f)
	ensureStartup(true)
	if STARTUP_FAILED || STARTUP_STATE != "on" {
		t.Fatalf("state=%q failed=%v note=%q", STARTUP_STATE, STARTUP_FAILED, STARTUP_NOTE)
	}
	v, ok := f.vals["Munshiji"]
	if !ok {
		t.Fatal("entry was not written")
	}
	if v != `"C:\Users\Rajiv\AppData\Local\Hisab-Sync\Munshiji\Munshi.exe"` {
		t.Fatalf("wrong path in the entry: %s", v)
	}
}

// Windows ne delete mana kar diya: chup nahi rehna, Settings me dikhna chahiye.
func TestStartupOffReportsRefusal(t *testing.T) {
	f := &fakeReg{
		vals:   map[string]string{"Munshiji": `"C:\old\Munshi.exe"`},
		failOn: map[string]string{"Munshiji": "Access is denied."},
	}
	rig(f)
	ensureStartup(false)
	if !STARTUP_FAILED || STARTUP_STATE != "failed" {
		t.Fatalf("a refused delete was not reported: state=%q failed=%v", STARTUP_STATE, STARTUP_FAILED)
	}
	if !strings.Contains(STARTUP_NOTE, "Access is denied") {
		t.Fatalf("the reason was lost: %q", STARTUP_NOTE)
	}
}

// Entry delete ke baad bhi list me dikhe (kisi aur ne wapas likh di): batao.
func TestStartupOffVerifies(t *testing.T) {
	f := &fakeReg{vals: map[string]string{"Munshiji": `"C:\old\Munshi.exe"`}}
	rig(f)
	inner := f.run
	regRun = func(args ...string) (string, error) {
		if args[0] == "delete" && args[3] == startupValue {
			return "The operation completed successfully.", nil // jhoot: kuch delete nahi hua
		}
		return inner(args...)
	}
	ensureStartup(false)
	if !STARTUP_FAILED || STARTUP_STATE != "failed" {
		t.Fatalf("the app did not check that the entry is really gone: state=%q failed=%v", STARTUP_STATE, STARTUP_FAILED)
	}
}
