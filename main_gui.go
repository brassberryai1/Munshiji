//go:build !console

package main

// main_gui.go - "Hisab Sync" Windows app.
// Andar chhota local server chalta hai (sirf 127.0.0.1), aur UI
// Edge/Chrome ke app-window me khulti hai - koi tab/address bar nahi.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// alreadyRunning: is PC par pehle se Munshiji chal raha hai? App apne
// liye 8090 se shuru hoke das port use karta hai; unhi par uska apna jawab
// dhoondhte hain. Mil jaye to nayi copy nahi khulti - wahi window khul jaati
// hai. (1.51: pehle do copy chal jaati thi, dono apna window khol leti thi.)
func alreadyRunning() (string, string) {
	for p := appPortBase; p < appPortBase+10; p++ {
		base := fmt.Sprintf("http://127.0.0.1:%d", p)
		cli := &http.Client{Timeout: 900 * time.Millisecond}
		resp, err := cli.Get(base + "/api/phone/info")
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		t := string(b)
		if resp.StatusCode == 200 && strings.Contains(t, "\"code\"") && strings.Contains(t, "\"port\"") {
			var info struct {
				Version string `json:"version"`
			}
			json.Unmarshal(b, &info)
			return base, strings.TrimSpace(info.Version)
		}
	}
	return "", ""
}

// windowArgs: browser ko dene wale arguments. Screen ka kaam ka area mila to
// wahi size (frame aur buttons bane rehte hain), warna poora full screen.
// 1.51: pehle --start-maximized diya jaata tha, jise Chromium app-window
// ignore kar deta hai - isliye window chhoti khulti thi.
func windowArgsFor(url string, w, h int) []string {
	// 1.74: window poore screen par. --start-maximized akela app-window me
	// kabhi ignore ho jaata hai, isliye size bhi saath diya jaata hai; screen
	// ka naap na mile to poora HD maan liya jaata hai, chhoti window nahi.
	if w > 0 && h > 0 {
		return []string{"--app=" + url, fmt.Sprintf("--window-size=%d,%d", w, h), "--window-position=0,0", "--start-maximized"}
	}
	return []string{"--app=" + url, "--start-maximized", "--window-size=1920,1080", "--window-position=0,0"}
}

func windowArgs(url string) []string {
	w, h := screenWorkArea()
	return windowArgsFor(url, w, h)
}

// askOldCopyToQuit: purani copy se kehte hain ki wo band ho jaye. Wo apni
// marzi se mana kar sakti hai (agar uske paas likhne ki entry padi hai) - us
// jawab ko yahan ignore nahi karte, use bulaane wala padhta hai.
func askOldCopyToQuit(base string) bool {
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(base, "/")+"/api/quit", nil)
	if err != nil {
		return false
	}
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var out struct {
		OK   bool   `json:"ok"`
		Busy bool   `json:"busy"`
		Msg  string `json:"message"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if out.Busy {
		say("The copy that is already open has an entry waiting to be written to Tally:", out.Msg)
	}
	return out.OK
}

func openWindow(url string) {
	if runtime.GOOS == "windows" {
		// 1.86: Chrome bahut PCs par user ke folder me hota hai, Program Files
		// me nahi. Wo na mile to fallback default browser kholta tha - aur wahi
		// "naya window aadha khulta hai" ki wajah thi: default browser apne
		// naap par khulta hai, app ke poore screen par nahi.
		candidates := []string{
			`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		}
		for _, env := range []string{"LOCALAPPDATA", "PROGRAMFILES", "PROGRAMFILES(X86)"} {
			if d := os.Getenv(env); d != "" {
				candidates = append(candidates,
					filepath.Join(d, `Google\Chrome\Application\chrome.exe`),
					filepath.Join(d, `Microsoft\Edge\Application\msedge.exe`))
			}
		}
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				cmd := exec.Command(c, windowArgs(url)...)
				if cmd.Start() == nil {
					return
				}
			}
		}
		// fallback: default browser
		exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
		return
	}
	if runtime.GOOS == "darwin" {
		exec.Command("open", url).Start()
		return
	}
	exec.Command("xdg-open", url).Start()
}

func main() {
	// data folder wahi rahe: exe ke saath Hisab-Private-Data
	os.MkdirAll(filepath.Join(BASE_DIR, PRIVATE_DIR), 0755)
	st.settings = loadSettings()

	// 1.58: data folder par OS lock. Do copy ek saath data par kabhi nahi -
	// warna dono Tally se baat karti hain aur aakhri sync doosri ki state
	// mita deta hai. Port se andaza nahi, kyunki port kisi aur ka bhi ho sakta hai.
	dataDir := filepath.Join(BASE_DIR, PRIVATE_DIR)
	relLock, lerr := lockData(dataDir)
	if lerr != nil {
		// 1.74: purani copy se kehte hain ki wo band ho jaye, taaki do window
		// na rahein. Jo copy apni entry Tally me likhne ke liye bacha rahi hai
		// wo mana kar deti hai - tab uska hi window khulta hai, kuch nahi jaata.
		if live, _ := alreadyRunning(); live != "" {
			askOldCopyToQuit(live)
		}
		// Update ke waqt purani copy band ho rahi hoti hai - thoda intezaar.
		for i := 0; i < 20 && lerr != nil; i++ {
			time.Sleep(300 * time.Millisecond)
			relLock, lerr = lockData(dataDir)
		}
	}
	if lerr != nil {
		live, _ := alreadyRunning()
		if live != "" {
			if os.Getenv("HISAB_NO_WINDOW") != "1" {
				openWindow(live)
			}
			say("Munshiji is already running:", live)
			return
		}
		say("Another copy of Munshiji is holding the data folder but is not answering. Close that window, then start this one again.")
		return
	}
	defer relLock()

	// Ek hi copy chale: pehle se chal rahi ho to bas wahi window khol do.
	live, liveVer := alreadyRunning()
	if live != "" {
		// 1.53: update ke turant baad nayi copy purani ke band hone ka intezaar
		// karti hai. Warna nayi copy "already running" keh kar band ho jaati
		// aur update ke baad app bilkul hi band reh jaati.
		// Purani copy apna version batati hai (1.53 se). Jo copy version nahi
		// batati wo 1.52 ya usse purani hai - update ke waqt wahi band ho rahi
		// hoti hai, isliye uska bhi intezaar karte hain.
		if liveVer != AppVersion {
			// 1.74: purani copy ko khud band hone ke liye kehte hain, taaki
			// do window na rahein - jaisa Android me hota hai. Jis purani copy
			// ke paas Tally me likhne ki entry padi hai wo mana kar deti hai,
			// aur tab uska hi window khulta hai - kuch chupchaap nahi jaata.
			askOldCopyToQuit(live)
			// 1.86: update ke baad purani copy ko band hone ka poora waqt -
			// 15 second. Pehle 6 second the, aur tab bhi purani window khuli
			// reh jaati thi.
			for i := 0; i < 50; i++ {
				time.Sleep(300 * time.Millisecond)
				if l, _ := alreadyRunning(); l == "" {
					live = ""
					break
				}
			}
		}
	}
	if live != "" {
		// 1.86: update ke baad purani copy band hi nahi hui to uske upar
		// doosra window nahi kholte - seedha saaf-saaf batate hain. Do aadhe
		// khule window se bura kuch nahi hota.
		if liveVer != "" && liveVer != AppVersion {
			say("The older Munshiji did not close by itself, so this new copy is not opening a second window on top of it.")
			say("Close the old Munshiji window, then open Munshiji again.")
			if os.Getenv("HISAB_NO_WINDOW") != "1" {
				time.Sleep(1500 * time.Millisecond)
			}
			return
		}
		if os.Getenv("HISAB_NO_WINDOW") != "1" {
			openWindow(live)
		}
		say("Munshiji is already running:", live)
		return
	}

	url, err := startServer()
	if err != nil {
		say("Server did not start:", err)
		say("Press Enter to close...")
		fmt.Scanln()
		return
	}
	go autoSyncLoop()
	// Naya version hai kya - chupchap pooch lo. Kuch install nahi hota.
	go func() { time.Sleep(10 * time.Second); updCheck() }()
	// 1.56: har 30 minute par phir se dekho - pehle sirf ek baar hota tha.
	go func() {
		for {
			time.Sleep(30 * time.Minute)
			updCheck()
		}
	}()
	removeOldExes()
	ensureStartup(st.settings.AutoStart)

	if os.Getenv("HISAB_NO_WINDOW") != "1" {
		openWindow(url)
	}
	say("Munshiji is running:", url)
	say("Close this window to stop it.")

	// window band hone tak chalta rahe
	select {}
}
