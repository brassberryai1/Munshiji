package main

// Snapshot folder: ek locked file jo PC apne aap us folder me rakhta hai jo
// Google Drive for Desktop upload karta hai. Phone us file ko Drive app se
// download kar ke import karta hai. Koi token nahi, koi API nahi - upload
// Drive ka apna client karta hai.
//
// Rule wahi hai jo cloud par tha: file pehle .part me likhi jaati hai, aur
// sirf poore likhne ke baad purani file par rename hoti hai. Fail hone par
// purana snapshot jaisa tha waisa hi rehta hai.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const snapDefaultName = "hisab-phone.enc.json"

// snapDriveLikely: folder Google Drive ke andar lagta hai ya nahi.
// Drive for Desktop Windows par "G:\My Drive\..." hota hai, purana Backup &
// Tools "C:\Users\...\Google Drive\..." - dono me ye shabd aate hain.
// Ye sirf pehchaan hai, pakka pramaan nahi: isliye jab ye false ho to app
// saaf shabdon me kehta hai ki file upload nahi ho rahi.
func snapDriveLikely(folder string) bool {
	low := strings.ToLower(filepath.ToSlash(folder))
	for _, m := range []string{"my drive", "google drive", "googledrive", "drivefs", "cloudstorage"} {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

func snapName() string {
	st.mu.Lock()
	n := strings.TrimSpace(st.settings.SnapName)
	st.mu.Unlock()
	if n == "" {
		return snapDefaultName
	}
	return n
}

// snapFile: wahi file jise phone par dhoondhna hai.
func snapFile() string {
	st.mu.Lock()
	f := strings.TrimSpace(st.settings.SnapFolder)
	st.mu.Unlock()
	if f == "" {
		return ""
	}
	return filepath.Join(f, snapName())
}

// snapMeta: plain data me se sirf wo do baatein jo status line me jaati hain.
func snapMeta(plain []byte) (company, asof string) {
	var m struct {
		Company     string `json:"company"`
		GeneratedAt string `json:"generated_at"`
	}
	json.Unmarshal(plain, &m)
	return m.Company, m.GeneratedAt
}

// snapPublish: locked snapshot folder me likho. Fail par purani file chhooti
// nahi, aur settings sach kehti hain ki publish fail hua.
func snapPublish() (string, error) {
	st.mu.Lock()
	s := st.settings
	st.mu.Unlock()
	folder := strings.TrimSpace(s.SnapFolder)
	if folder == "" {
		return "", fmt.Errorf("No folder is chosen yet. Choose the folder inside your Google Drive.")
	}
	if fi, err := os.Stat(folder); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("That folder is not there any more: %s", folder)
	}
	sec, ok := loadCloudSecrets()
	if !ok || sec.Password == "" {
		return "", fmt.Errorf("The phone password is not set yet. Set it in the cloud card above: the snapshot is locked with that same password.")
	}
	plain := CLOUD_PLAIN
	if len(plain) == 0 {
		return "", fmt.Errorf("No data to publish yet. Run a sync first.")
	}
	locked, err := encryptJSON(plain, sec.Password)
	if err != nil {
		return "", fmt.Errorf("Could not lock the data: %v", err)
	}
	name := snapName()
	final := filepath.Join(folder, name)
	tmp := filepath.Join(folder, "."+name+".part")
	if err := os.WriteFile(tmp, locked, 0600); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("Could not write in that folder. Is it read only, or is the drive disconnected?")
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("The file could not be put in place. The earlier snapshot was left as it was.")
	}
	company, asof := snapMeta(plain)
	synced := snapDriveLikely(folder)
	now := time.Now().Format("02 Jan, 15:04")
	kb := len(locked) / 1024
	if kb < 1 {
		kb = 1
	}
	msg := fmt.Sprintf("Published %s at %s: %s, %d KB, locked, books as of %s.", name, now, orDash(company), kb, orDash(asof))
	if synced {
		msg += " Drive uploads it by itself."
	} else {
		msg += " This folder is not inside a Google Drive folder, so the file is on this PC only and the phone will not get it by itself."
	}
	st.mu.Lock()
	st.settings.SnapLastAt = now
	st.settings.SnapLastOK = true
	st.settings.SnapLastMsg = msg
	st.settings.SnapLastSize = int64(len(locked))
	st.settings.SnapLastASOF = asof
	st.settings.SnapSynced = synced
	saved := st.settings
	st.mu.Unlock()
	saveSettingsFile(saved)
	logSync("Snapshot: " + msg)
	return msg, nil
}

func orDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "(not named)"
	}
	return v
}

// snapFail: publish fail hua to status wahi sach kehta hai. Purani file par
// ungli nahi lagti, isliye phone par wahi purana snapshot rehta hai.
func snapFail(why string) {
	st.mu.Lock()
	st.settings.SnapLastAt = time.Now().Format("02 Jan, 15:04")
	st.settings.SnapLastOK = false
	st.settings.SnapLastMsg = why
	saved := st.settings
	st.mu.Unlock()
	saveSettingsFile(saved)
	logSync("Snapshot: not published - " + why)
}

// snapAfterSync: sync ke baad apne aap publish, par sync ko rok ke nahi.
func snapAfterSync() {
	st.mu.Lock()
	on := st.settings.SnapAuto
	folder := strings.TrimSpace(st.settings.SnapFolder)
	st.mu.Unlock()
	if !on || folder == "" {
		return
	}
	if _, err := snapPublish(); err != nil {
		snapFail(err.Error())
	}
}

func snapStatus() map[string]interface{} {
	st.mu.Lock()
	s := st.settings
	st.mu.Unlock()
	sec, has := loadCloudSecrets()
	file := snapFile()
	exists := false
	var size int64
	if file != "" {
		if fi, err := os.Stat(file); err == nil {
			exists = true
			size = fi.Size()
		}
	}
	return map[string]interface{}{
		"folder": s.SnapFolder, "name": snapName(), "auto": s.SnapAuto,
		"file": file, "exists": exists, "size": size,
		"last_at": s.SnapLastAt, "last_ok": s.SnapLastOK, "last_msg": s.SnapLastMsg,
		"last_size": s.SnapLastSize, "last_asof": s.SnapLastASOF,
		"drive": snapDriveLikely(s.SnapFolder), "has_password": has && sec.Password != "",
	}
}

// snapPickFolder: Windows ka apna folder chooser. PowerShell .NET ka dialog
// use hota hai taaki app me ek aur UI na jude; jo folder chuna, wahi wapas.
func snapPickFolder() (string, error) {
	if runtime.GOOS != "windows" {
		return "", fmt.Errorf("The folder chooser opens on Windows. On this machine, type the folder path instead.")
	}
	script := "Add-Type -AssemblyName System.Windows.Forms | Out-Null;" +
		"$d = New-Object System.Windows.Forms.FolderBrowserDialog;" +
		"$d.Description = 'Choose the folder inside your Google Drive where the phone file should be kept';" +
		"$d.ShowNewFolderButton = $true;" +
		"if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Out.Write($d.SelectedPath) }"
	cmd := exec.Command("powershell", "-NoProfile", "-STA", "-Command", script)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("The folder chooser did not open. Type the folder path instead.")
	}
	p := strings.TrimSpace(string(out))
	if p == "" {
		return "", fmt.Errorf("No folder was chosen.")
	}
	return p, nil
}
