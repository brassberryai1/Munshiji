//go:build !console

package main

// cloud.go - encrypted snapshot route.
//
// Rajiv ka data phone tak cloud se pahunchta hai: PC par payload pehle se hi
// banti hai, use usi format me lock kiya jaata hai jo app pehle se encrypted
// file ke liye use karta hai (PBKDF2-SHA256 200k, AES-256-CBC, HMAC-SHA256),
// aur wahi ek file uske apne GitHub Pages repo me data.enc ke naam se chali
// jaati hai. Page public hota hai aur usme koi figure nahi hota; books sirf
// lock karke jaate hain.
//
// Yeh route balance probe, Day Book envelope ya sync ke kisi hisse ko nahi
// chhoota. Publish sync ke baad alag se chalta hai aur fail ho jaye to sync
// par koi asar nahi padta.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// GitHubAPI: asli GitHub. Test rig ise HISAB_GITHUB_API se badalta hai.
var GitHubAPI = "https://api.github.com"

func init() {
	if v := os.Getenv("HISAB_GITHUB_API"); v != "" {
		GitHubAPI = v
	}
}

// CLOUD_PLAIN main.go me declare hai (console build me bhi chahiye). Isi ko
// lock karke bhejte hain, taaki jo file PC par hai wahi cloud par jaaye.

type cloudSecrets struct {
	Token    string `json:"token"`
	Password string `json:"password"`
	// "dpapi" = Windows ke per-user protected store me, "plain" = file 0600.
	// Test rig Linux par chalta hai, isliye wahan plain.
	Protected string `json:"protected"`
}

func cloudSecretsPath() string { return filepath.Join(privateDir(), "cloud-secrets.json") }

func loadCloudSecrets() (cloudSecrets, bool) {
	var c cloudSecrets
	b, err := os.ReadFile(cloudSecretsPath())
	if err != nil || len(b) == 0 {
		return c, false
	}
	var wrap struct {
		Protected string `json:"protected"`
		Blob      string `json:"blob"`
	}
	if err := json.Unmarshal(b, &wrap); err != nil {
		return c, false
	}
	raw, err := cloudUnprotect(wrap.Blob, wrap.Protected)
	if err != nil {
		return c, false
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return c, false
	}
	return c, true
}

func saveCloudSecrets(c cloudSecrets) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	blob, how, err := cloudProtect(raw)
	if err != nil {
		return err
	}
	wrap := map[string]string{"protected": how, "blob": blob}
	b, _ := json.MarshalIndent(wrap, "", "  ")
	os.MkdirAll(privateDir(), 0755)
	return os.WriteFile(cloudSecretsPath(), b, 0600)
}

// cloudSetSecrets: token aur password dono ek saath.
func cloudSetSecrets(token, password string) error {
	old, _ := loadCloudSecrets()
	c := cloudSecrets{Token: strings.TrimSpace(token), Password: password}
	if c.Token == "" {
		c.Token = old.Token
	}
	if c.Password == "" {
		c.Password = old.Password
	}
	return saveCloudSecrets(c)
}

// ---------- GitHub ----------

type ghContent struct {
	SHA     string `json:"sha"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Content string `json:"content"`
}

func ghHeaders(req *http.Request, token string) {
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Hisab-Sync")
}

func ghClient() *http.Client { return &http.Client{Timeout: 45 * time.Second} }

// ghPlain: GitHub ki error line ko aam aadmi ke shabdon me.
func ghPlain(code int, body string) string {
	low := strings.ToLower(body)
	switch {
	case code == 401:
		return "GitHub did not accept the token. It may be expired, or it was made for a different repo."
	case code == 403 && strings.Contains(low, "rate limit"):
		return "GitHub asked us to slow down. Try again in a few minutes."
	case code == 403:
		return "GitHub refused: the token does not have permission to write to this repo."
	case code == 404:
		return "GitHub could not find that repo. Check the user name and the repo name, and that the token is for that repo."
	case code == 409:
		return "GitHub had a newer copy of the file. Publish again."
	case code == 422:
		return "GitHub did not accept the file (it may be too big for the API)."
	case code >= 500:
		return "GitHub had a problem on its side. Try again in a few minutes."
	}
	return fmt.Sprintf("GitHub said no (%d).", code)
}

// ghGetSHA: us path par pehle se file hai to uski sha (update ke liye zaroori).
func ghGetSHA(c cloudSecrets, s settings) (string, error) {
	u := fmt.Sprintf("%s/repos/%s/%s/contents/%s?ref=%s", GitHubAPI, s.CloudOwner, s.CloudRepo, s.CloudPath, s.CloudBranch)
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return "", err
	}
	ghHeaders(req, c.Token)
	resp, err := ghClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("could not reach GitHub. Check the internet connection on this PC.")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == 404 {
		return "", nil // pehli baar
	}
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("%s", ghPlain(resp.StatusCode, string(b)))
	}
	var gc ghContent
	if err := json.Unmarshal(b, &gc); err != nil {
		return "", fmt.Errorf("GitHub sent something unexpected.")
	}
	return gc.SHA, nil
}

// cloudPublish: payload lock karke GitHub par ek hi file likhta hai.
func cloudPublish() (string, error) {
	st.mu.Lock()
	s := st.settings
	st.mu.Unlock()
	if !s.CloudOn {
		return "", fmt.Errorf("Cloud sync is off.")
	}
	if strings.TrimSpace(s.CloudOwner) == "" || strings.TrimSpace(s.CloudRepo) == "" {
		return "", fmt.Errorf("The GitHub user name and repo name are not filled in yet.")
	}
	sec, ok := loadCloudSecrets()
	if !ok || sec.Token == "" || sec.Password == "" {
		return "", fmt.Errorf("Cloud sync is not set up yet: the token or the password is missing.")
	}
	plain := CLOUD_PLAIN
	if len(plain) == 0 {
		return "", fmt.Errorf("No data to publish yet. Run a sync first.")
	}
	locked, err := encryptJSON(plain, sec.Password)
	if err != nil {
		return "", fmt.Errorf("Could not lock the data: %v", err)
	}
	sha, err := ghGetSHA(sec, s)
	if err != nil {
		return "", err
	}
	branch := strings.TrimSpace(s.CloudBranch)
	if branch == "" {
		branch = "main"
	}
	path := strings.TrimSpace(s.CloudPath)
	if path == "" {
		path = "data.enc"
	}
	msg := "Munshiji data " + time.Now().Format("02 Jan 15:04")
	body := map[string]interface{}{
		"message": msg,
		"content": base64.StdEncoding.EncodeToString(locked),
		"branch":  branch,
	}
	if sha != "" {
		body["sha"] = sha
	}
	jb, _ := json.Marshal(body)
	u := fmt.Sprintf("%s/repos/%s/%s/contents/%s", GitHubAPI, s.CloudOwner, s.CloudRepo, path)
	req, err := http.NewRequest("PUT", u, bytes.NewReader(jb))
	if err != nil {
		return "", err
	}
	ghHeaders(req, sec.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := ghClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("could not reach GitHub. Check the internet connection on this PC.")
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 && resp.StatusCode != 201 {
		return "", fmt.Errorf("%s", ghPlain(resp.StatusCode, string(rb)))
	}
	now := time.Now().Format("02 Jan, 15:04")
	asOf := ""
	if v, ok := RESULT_DATA["generated_at"].(string); ok {
		asOf = v
	}
	st.mu.Lock()
	st.settings.CloudLastAt = now
	st.settings.CloudLastOK = true
	st.settings.CloudLastSync = asOf
	st.settings.CloudPending = false
	st.settings.CloudLastMsg = fmt.Sprintf("Published %s (%d KB, locked). The phone shows it in about a minute.", now, len(locked)/1024)
	saved := st.settings
	st.mu.Unlock()
	saveSettingsFile(saved)
	logSync("Cloud: " + st.settings.CloudLastMsg)
	return st.settings.CloudLastMsg, nil
}

// cloudRecordFail: fail hone par status wahi sach kehta hai.
func cloudRecordFail(why string) {
	st.mu.Lock()
	st.settings.CloudLastAt = time.Now().Format("02 Jan, 15:04")
	st.settings.CloudLastOK = false
	st.settings.CloudLastMsg = why
	st.settings.CloudPending = true
	saved := st.settings
	st.mu.Unlock()
	saveSettingsFile(saved)
	logSync("Cloud: not published - " + why)
}

// cloudTest: token aur repo sahi hain ya nahi, bina kuch bheje.
func cloudTest() (string, error) {
	st.mu.Lock()
	s := st.settings
	st.mu.Unlock()
	sec, ok := loadCloudSecrets()
	if !ok || sec.Token == "" {
		return "", fmt.Errorf("No token saved yet.")
	}
	if strings.TrimSpace(s.CloudOwner) == "" || strings.TrimSpace(s.CloudRepo) == "" {
		return "", fmt.Errorf("Fill in the GitHub user name and the repo name first.")
	}
	u := fmt.Sprintf("%s/repos/%s/%s", GitHubAPI, s.CloudOwner, s.CloudRepo)
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return "", err
	}
	ghHeaders(req, sec.Token)
	resp, err := ghClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("could not reach GitHub. Check the internet connection on this PC.")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("%s", ghPlain(resp.StatusCode, string(b)))
	}
	var repo struct {
		FullName string `json:"full_name"`
		Private  bool   `json:"private"`
		HasPages bool   `json:"has_pages"`
	}
	json.Unmarshal(b, &repo)
	note := "Repo found: " + repo.FullName + ". "
	if repo.Private {
		note += "It is a private repo, so the phone cannot open it. Make it public; the data inside is locked anyway."
	} else if !repo.HasPages {
		note += "Pages is not switched on for this repo yet. Settings > Pages > Branch: main > Save."
	} else {
		note += "Pages is on. The phone can read the published file."
	}
	return note, nil
}

// cloudPasswordProblem: password ki shart ek hi jagah. Khaali jawab = theek.
func cloudPasswordProblem(pw string) string {
	if len(pw) < 12 {
		return "The password must be at least 12 characters. Four random words work well and are easy to remember."
	}
	low := strings.ToLower(strings.TrimSpace(pw))
	for _, bad := range []string{"password", "hisab1234", "123456789012", "tallytally12"} {
		if low == bad {
			return "That password is too easy to guess. Use four random words."
		}
	}
	return ""
}

// cloudAfterSync: sync ke baad apne aap publish, par sync ko rok ke nahi.
func cloudAfterSync() {
	st.mu.Lock()
	s := st.settings
	st.mu.Unlock()
	if !s.CloudOn || !s.CloudAuto {
		return
	}
	go func() {
		if msg, err := cloudPublish(); err != nil {
			cloudRecordFail(err.Error())
		} else {
			_ = msg
		}
	}()
}

// cloudRetryLoop: publish reh gaya ho (internet gaya tha) to thodi der me
// phir koshish. Har koshish log me ek line, spam nahi.
func cloudRetryLoop() {
	for {
		time.Sleep(5 * time.Minute)
		st.mu.Lock()
		s := st.settings
		st.mu.Unlock()
		if !s.CloudOn || !s.CloudPending {
			continue
		}
		if msg, err := cloudPublish(); err != nil {
			cloudRecordFail(err.Error())
		} else {
			_ = msg
		}
	}
}
