package main

// update.go - Munshi apne aap ko update karta hai.
//
// Rajiv ko zip dobara download karne ki zaroorat nahi. App chalu hone par
// chupchap ek manifest dekhta hai (Google Drive par ek chhoti json file).
// Naya version ho to header par "Update" dikhta hai; woh dabane par app
// zip utaarta hai, sha256 milata hai, phir apni exe badalta hai. Purani exe
// Munshi.old.exe ban jaati hai, to wapas jaane ka raasta bacha rehta hai.
//
// Kuch bhi update nahi hota: jab tak Rajiv khud Update na dabaye, jab sync
// chal raha ho, ya jab sha256 na mile.

import (
	"strconv"
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// UPDATE_MANIFEST_URL: Drive par rakhi manifest file. Jab tak file nahi
// banti, ye khaali rehta hai aur app kuch nahi poochta.
var UPDATE_MANIFEST_URL = "https://drive.google.com/uc?export=download&id=1ql0jRvczHj_DwJuI8HW5t7-jrHGORAgi"

func init() {
	// Test ke liye: manifest kahin aur se bhi padha ja sakta hai.
	if v := os.Getenv("MUNSHI_UPDATE_URL"); v != "" {
		UPDATE_MANIFEST_URL = v
	}
}

const updateRestoreFile = "update-restore.txt"

type updManifest struct {
	Version string `json:"version"`
	ZipURL  string `json:"zip_url"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Notes   string `json:"notes"`
}

type updState struct {
	Available  bool   `json:"available"`
	Checking   bool   `json:"checking"`
	Stale      bool   `json:"stale"`
	Version    string `json:"version"`
	Notes      string `json:"notes"`
	Size       int64  `json:"size"`
	Checked    string `json:"checked"`
	Error      string `json:"error"`
	Busy       bool   `json:"busy"`
	Message    string `json:"message"`
	HasOld     bool   `json:"has_old"`
	OldVer     string `json:"old_version"`
	Configured bool   `json:"configured"`
}

var (
	updMu        sync.Mutex
	updNow       = updState{}
	updMan       updManifest
	updRun       bool
	updChecking  bool
	updCheckedAt time.Time
)

// updInterval: itne der baad purana jawab "purana" maana jaata hai.
const updInterval = 30 * time.Minute

func appFolder() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return filepath.Dir(exe)
}

func exeName() string {
	if runtime.GOOS == "windows" {
		return "Munshi.exe"
	}
	return "Munshi"
}

// verNum: "1.47" -> 147, "1.48" -> 148. Do hi hisse hote hain.
func verNum(s string) int {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, " +-"); i > 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) == 0 {
		return 0
	}
	maj, _ := strconv.Atoi(parts[0])
	min := 0
	if len(parts) > 1 {
		min, _ = strconv.Atoi(parts[1])
	}
	return maj*1000 + min
}

func updGet(url string, wait time.Duration) ([]byte, error) {
	cli := &http.Client{Timeout: wait}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Munshi/"+AppVersion)
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("the update file answered %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

// updCheck: manifest padho aur batао ki naya version hai ya nahi. Chup rehta
// hai: fail hone par sirf state me error likhta hai, user ko tang nahi karta.
func updCheck() {
	updMu.Lock()
	if updChecking {
		updMu.Unlock()
		return
	}
	updChecking = true
	updNow.Checking = true
	updMu.Unlock()
	defer func() {
		updMu.Lock()
		updChecking = false
		updNow.Checking = false
		updCheckedAt = time.Now()
		updNow.Stale = false
		updMu.Unlock()
	}()

	updMu.Lock()
	if UPDATE_MANIFEST_URL == "" {
		updNow.Configured = false
		updNow.Checked = time.Now().Format("2006-01-02 15:04")
		updMu.Unlock()
		return
	}
	updNow.Configured = true
	updMu.Unlock()

	// Google Drive ka download address apna jawab cache karta hai, isliye har
	// check par ek badalta hua jod lagaate hain. Warna naya manifest likhne ke
	// baad bhi purana jawab milta rehta hai.
	manURL := UPDATE_MANIFEST_URL
	if strings.Contains(manURL, "?") {
		manURL += "&_=" + strconv.FormatInt(time.Now().UnixNano(), 10)
	} else {
		manURL += "?_=" + strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	body, err := updGet(manURL, 20*time.Second)
	updMu.Lock()
	defer updMu.Unlock()
	updNow.Checked = time.Now().Format("2006-01-02 15:04")
	updNow.HasOld = updOldExists()
	if err != nil {
		updNow.Error = err.Error()
		updNow.Available = false
		return
	}
	var m updManifest
	if err := json.Unmarshal(body, &m); err != nil {
		updNow.Error = "the update file could not be read"
		updNow.Available = false
		return
	}
	updNow.Error = ""
	updMan = m
	updNow.Version = m.Version
	updNow.Notes = m.Notes
	updNow.Size = m.Size
	updNow.Available = verNum(m.Version) > verNum(AppVersion)
}

func updOldPath() string { return filepath.Join(appFolder(), "Munshi.old.exe") }

func updOldExists() bool {
	st, err := os.Stat(updOldPath())
	return err == nil && st.Size() > 0
}

// updApply: zip utaaro, sha256 milao, exe badlo. Kuch bhi galat ho to purani
// exe waisi hi rehti hai.
func updApply() (string, error) {
	updMu.Lock()
	if updRun {
		updMu.Unlock()
		return "", fmt.Errorf("an update is already running")
	}
	if !updNow.Available {
		updMu.Unlock()
		return "", fmt.Errorf("no newer version is waiting")
	}
	m := updMan
	updRun = true
	updNow.Busy = true
	updNow.Message = "Downloading version " + m.Version + "..."
	updMu.Unlock()
	defer func() {
		updMu.Lock()
		updRun = false
		updNow.Busy = false
		updMu.Unlock()
	}()

	if BUSY {
		return "", fmt.Errorf("a sync is running; the update waits until it finishes")
	}
	if m.ZipURL == "" || m.SHA256 == "" {
		return "", fmt.Errorf("the update file has no download address or no checksum")
	}

	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("munshi-update-%d.zip", time.Now().Unix()))
	if err := updDownload(m.ZipURL, tmp); err != nil {
		return "", err
	}
	defer os.Remove(tmp)

	sum, err := fileSHA256(tmp)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(sum, m.SHA256) {
		return "", fmt.Errorf("the download did not match its checksum, so nothing was changed")
	}

	dir := filepath.Join(os.TempDir(), fmt.Sprintf("munshi-update-%d", time.Now().Unix()))
	defer os.RemoveAll(dir)
	if err := unzipTo(tmp, dir); err != nil {
		return "", err
	}
	// 1.53: exe zip ke root me ho ya ek folder ke andar - dono chalta hai.
	// Hamare apne packages "Munshi/Munshi.exe" hote hain; pehle updater sirf
	// root me dhoondta tha, isliye wo apni hi zip nahi padh paata tha.
	newExe, strip := updFindExe(dir, exeName())
	if newExe == "" {
		return "", fmt.Errorf("the download did not contain %s, so nothing was changed", exeName())
	}

	updMu.Lock()
	updNow.Message = "Installing version " + m.Version + "..."
	updMu.Unlock()

	cur := filepath.Join(appFolder(), exeName())
	old := updOldPath()
	// Purani exe ko hata kar naya naam rakho. Windows par chal rahi exe ka
	// naam badal sakte hain, uske upar likh nahi sakte.
	if _, err := os.Stat(old); err == nil {
		os.Remove(old)
	}
	if err := os.Rename(cur, old); err != nil {
		return "", fmt.Errorf("the old program could not be set aside: %v", err)
	}
	if err := copyFile(newExe, cur); err != nil {
		// Wapas purani jagah rakho, taaki app band na ho.
		os.Rename(old, cur)
		return "", fmt.Errorf("the new program could not be put in place: %v", err)
	}
	if runtime.GOOS != "windows" {
		os.Chmod(cur, 0755)
	}
	// Baaki files (phone folder, READMEs) bhi naye zip se. Agar exe ek folder
	// ke andar tha, to usi folder ko root maan kar copy karo - warna program
	// folder me ek extra Munshi\Munshi folder ban jaata.
	srcRoot := dir
	if strip != "" {
		srcRoot = filepath.Join(dir, strip)
	}
	copyTreeOther(srcRoot, appFolder(), exeName())

	os.WriteFile(filepath.Join(appFolder(), updateRestoreFile),
		[]byte("Updated from "+AppVersion+" to "+m.Version+" on "+time.Now().Format("2006-01-02 15:04")+"\n"+
			"If the new version does not start, rename Munshi.old.exe back to Munshi.exe.\n"), 0644)

	updMu.Lock()
	updNow.Available = false
	updNow.Message = "Version " + m.Version + " is installed. Starting it now."
	updMu.Unlock()

	// 1.86: nayi copy ko batate hain ki kis process ka intezaar karna hai, aur
	// khud turant band ho jaate hain. Pehle nayi copy chalti thi aur purani
	// dedh second baad band hoti thi - usi race me purani window khuli reh
	// jaati thi aur nayi aadhi khulti thi.
	cmd := exec.Command(cur)
	cmd.Dir = appFolder()
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("the new version could not be started: %v", err)
	}
	go func() {
		time.Sleep(400 * time.Millisecond)
		os.Exit(0)
	}()
	return m.Version, nil
}

func updDownload(url, path string) error {
	cli := &http.Client{Timeout: 10 * time.Minute}
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "Munshi/"+AppVersion)
	resp, err := cli.Do(req)
	if err != nil {
		return fmt.Errorf("the download did not start: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("the download answered %s", resp.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	if err != nil {
		return fmt.Errorf("the download stopped halfway: %v", err)
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func unzipTo(zipPath, dir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("the download is not a zip file: %v", err)
	}
	defer r.Close()
	os.MkdirAll(dir, 0755)
	for _, f := range r.File {
		name := filepath.Clean(f.Name)
		if strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			continue
		}
		out := filepath.Join(dir, name)
		if f.FileInfo().IsDir() {
			os.MkdirAll(out, 0755)
			continue
		}
		os.MkdirAll(filepath.Dir(out), 0755)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		w, err := os.Create(out)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(w, rc)
		w.Close()
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// updFindExe: zip kholne ke baad exe kahan hai. Pehle root me dekho, phir
// ek level neeche. Doosra return: wo folder jisme exe mila (root ho to "").
func updFindExe(dir, name string) (string, string) {
	if st, err := os.Stat(filepath.Join(dir, name)); err == nil && st.Mode().IsRegular() && st.Size() > 0 {
		return filepath.Join(dir, name), ""
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "", ""
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name(), name)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Size() > 0 {
			return p, e.Name()
		}
	}
	return "", ""
}

// copyTreeOther: zip ki baaki files program folder me utaar do. Chal rahi exe
// ko chhod diya jaata hai - woh alag se badli jaati hai.
func copyTreeOther(src, dst, skipExe string) {
	filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return nil
		}
		if filepath.Base(rel) == skipExe {
			return nil
		}
		target := filepath.Join(dst, rel)
		os.MkdirAll(filepath.Dir(target), 0755)
		copyFile(p, target)
		return nil
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// updRestore: purani exe wapas laao.
func updRestore() (string, error) {
	old := updOldPath()
	if _, err := os.Stat(old); err != nil {
		return "", fmt.Errorf("there is no previous version saved on this PC")
	}
	cur := filepath.Join(appFolder(), exeName())
	aside := cur + ".aside"
	os.Remove(aside)
	if err := os.Rename(cur, aside); err != nil {
		return "", fmt.Errorf("the current program could not be set aside: %v", err)
	}
	if err := copyFile(old, cur); err != nil {
		os.Rename(aside, cur)
		return "", err
	}
	if runtime.GOOS != "windows" {
		os.Chmod(cur, 0755)
	}
	cmd := exec.Command(cur)
	cmd.Dir = appFolder()
	if err := cmd.Start(); err == nil {
		go func() {
			time.Sleep(1500 * time.Millisecond)
			os.Exit(0)
		}()
	}
	return "the previous version", nil
}

func updHandler(w http.ResponseWriter, r *http.Request) {
	updMu.Lock()
	st := updNow
	at := updCheckedAt
	checking := updChecking
	updMu.Unlock()
	st.HasOld = updOldExists()
	st.Busy = updRun
	st.Checking = checking
	// 1.56: purana jawab "sabse naya" nahi keh sakta.
	st.Stale = !checking && (at.IsZero() || time.Since(at) > updInterval)
	writeJSON(w, st)
}

// updCheckHandler: "Check now" ka asli kaam. 1.55 tak ye button sirf wahi
// purana jawab dobara padhta tha, isliye naya version kabhi nahi dikhta tha.
func updCheckHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeJSON(w, map[string]interface{}{"ok": false, "error": "POST only"})
		return
	}
	updMu.Lock()
	checking := updChecking
	updMu.Unlock()
	if !checking {
		go updCheck()
	}
	writeJSON(w, map[string]interface{}{"ok": true, "checking": true})
}

func updRunHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeJSON(w, map[string]interface{}{"ok": false, "error": "POST only"})
		return
	}
	v, err := updApply()
	if err != nil {
		updMu.Lock()
		updNow.Message = err.Error()
		updMu.Unlock()
		writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true, "version": v})
}

func updRestoreHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeJSON(w, map[string]interface{}{"ok": false, "error": "POST only"})
		return
	}
	if BUSY {
		writeJSON(w, map[string]interface{}{"ok": false, "error": "a sync is running; wait for it to finish"})
		return
	}
	v, err := updRestore()
	if err != nil {
		writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true, "version": v})
}
