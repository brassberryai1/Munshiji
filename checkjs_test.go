package main

// 1.65: ui.html ka JavaScript har build se pehle parse hona chahiye.
//
// 1.64 me ek bholi si quote (ek line ke aakhir me bacha hua ') poore script ko
// tod gayi. App khulti thi, sab khaali dikhta tha, aur koi error nahi dikhta
// tha - kyunki browser ne script parse hi nahi ki. Isliye yahan node se
// --check chalate hain; node na ho to test skip hota hai, fail nahi.

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

func TestUIScriptsParse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not on PATH, so the JavaScript check could not run")
	}
	html, err := os.ReadFile("ui.html")
	if err != nil {
		t.Fatalf("ui.html: %v", err)
	}
	re := regexp.MustCompile(`(?is)<script[^>]*>(.*?)</script>`)
	all := re.FindAllStringSubmatch(string(html), -1)
	if len(all) == 0 {
		t.Fatal("no <script> block found in ui.html")
	}
	dir := t.TempDir()
	for i, m := range all {
		p := filepath.Join(dir, "s"+string(rune('0'+i))+".js")
		if err := os.WriteFile(p, []byte(m[1]), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(node, "--check", p).CombinedOutput()
		if err != nil {
			t.Fatalf("script block %d does not parse:\n%s", i, string(out))
		}
	}
}
