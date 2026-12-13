package main

import (
	"os"
	"os/exec"
	"strings"
)

// Start with Windows: HKCU me ek entry, admin ki zaroorat nahi.
//
// 1.51 se ye do baatein badli hain:
//   - toggle OFF karne par entry sach me HKCU se hatti hai. Pehle sirf likhna
//     band hota tha, isliye entry pada rehta tha aur Windows app ko har login
//     par chalu karta rehta tha - toggle kuch nahi karta tha.
//   - reg ka error chupaya nahi jaata. Jo hua wo STARTUP_NOTE me aata hai aur
//     Settings me dikhta hai.
var STARTUP_FAILED bool

// STARTUP_STATE: aakhri koshish ka nateeja - "on", "off" ya "failed".
var STARTUP_STATE = ""

// STARTUP_NOTE: jo hua, seedhe shabdon me (Settings ise dikhata hai).
var STARTUP_NOTE = ""

const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

// app ki apni entry ka naam
const startupValue = "Munshiji"

// purane build ke naam. Jo bhi pada ho, hatao - warna do entry chalti rahengi.
var startupOldValues = []string{"Hisab Sync", "Hisab-Sync", "Munshi"}

// startupSupported: Linux/rig par registry nahi hoti. startup_other.go ise
// false kar deta hai. Test ise true karke nakli registry chalata hai.
var startupSupported = true

// regRun: reg.exe. Test ise badal deta hai.
var regRun = func(args ...string) (string, error) {
	out, err := exec.Command("reg", args...).CombinedOutput()
	return string(out), err
}

// exePath: test badal sakta hai.
var exePath = os.Executable

// regMissing: value pehle se nahi hai to reg delete/query exit 1 deta hai.
// Wo galti nahi hai.
func regMissing(out string) bool {
	return strings.Contains(strings.ToLower(out), "unable to find")
}

func regDelete(name string) (string, error) {
	return regRun("delete", runKey, "/v", name, "/f")
}

// startupPresent: entry abhi bhi Windows ki list me hai kya?
func startupPresent() bool {
	out, err := regRun("query", runKey, "/v", startupValue)
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(out), strings.ToLower(startupValue))
}

// ensureStartup: on=true par entry likho, on=false par entry hatao.
// Dono haal me purane naam saaf hote hain.
func ensureStartup(on bool) {
	if !startupSupported {
		return
	}
	exe, err := exePath()
	if err != nil || exe == "" {
		return
	}
	STARTUP_FAILED = false
	STARTUP_NOTE = ""

	// purane naam hamesha hatao
	for _, n := range startupOldValues {
		if out, e := regDelete(n); e != nil && !regMissing(out) {
			STARTUP_FAILED = true
			STARTUP_STATE = "failed"
			STARTUP_NOTE = "The old startup entry " + n + " could not be removed: " + strings.TrimSpace(out)
		}
	}

	if on {
		out, e := regRun("add", runKey, "/v", startupValue, "/t", "REG_SZ", "/d", `"`+exe+`"`, "/f")
		if e != nil {
			STARTUP_FAILED = true
			STARTUP_STATE = "failed"
			STARTUP_NOTE = "Windows would not add the startup entry: " + strings.TrimSpace(out)
			logSync("Start with Windows: could not add (" + strings.TrimSpace(out) + ")")
			return
		}
		STARTUP_STATE = "on"
		logSync("Start with Windows: on (" + exe + ")")
		return
	}

	// off: entry sach me hatao, phir check karo ki hati ya nahi
	out, e := regDelete(startupValue)
	if e != nil && !regMissing(out) {
		STARTUP_FAILED = true
		STARTUP_STATE = "failed"
		STARTUP_NOTE = "Windows would not remove the startup entry: " + strings.TrimSpace(out)
		logSync("Start with Windows: could not remove (" + strings.TrimSpace(out) + ")")
		return
	}
	if startupPresent() {
		STARTUP_FAILED = true
		STARTUP_STATE = "failed"
		STARTUP_NOTE = "The startup entry is still in the Windows startup list."
		logSync("Start with Windows: off, but the entry is still there")
		return
	}
	STARTUP_STATE = "off"
	logSync("Start with Windows: off (entry removed)")
}
