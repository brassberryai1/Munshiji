// datadir.go - data kahan rahega.
//
// Pehle sab kuch exe ke saath (Hisab-Private-Data) tha. Install hone par exe
// Program folder me chala jaata hai, isliye data ab user ke apne folder me:
//   %LOCALAPPDATA%\Hisab Sync\Data
// Purana folder mile to ek hi baar usme se sab yahan copy ho jaata hai, taaki
// koi data ya pairing code na chhoote.

package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func dataRoot(exeDir string) string {
	if v := strings.TrimSpace(os.Getenv("HISAB_DATA_DIR")); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		if la := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); la != "" {
			return filepath.Join(la, "Hisab Sync", "Data")
		}
	}
	// Windows ke bahar (ya LOCALAPPDATA na ho): exe ke saath hi, jaisa pehle tha.
	return exeDir
}

// migrateOldData: purane exe-folder wale Hisab-Private-Data ko naye data folder
// me ek baar copy karta hai. Naye folder me settings pehle se hon to kuch nahi
// chhedta.
func migrateOldData(exeDir, root string) {
	if exeDir == "" || root == "" || filepath.Clean(exeDir) == filepath.Clean(root) {
		return
	}
	old := filepath.Join(exeDir, PRIVATE_DIR)
	if st, err := os.Stat(old); err != nil || !st.IsDir() {
		return
	}
	newDir := filepath.Join(root, PRIVATE_DIR)
	if _, err := os.Stat(filepath.Join(newDir, "settings.json")); err == nil {
		return // pehle hi shift ho chuka
	}
	os.MkdirAll(newDir, 0755)
	n := copyTree(old, newDir)
	if n > 0 {
		logSync("Data folder moved to " + newDir + " (" + itoa(n) + " files)")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}

// copyTree: folder ke andar ki files copy karta hai. Galti par chup-chaap aage
// badhta hai - ek file na copy ho to baaki sab ho jaayein.
func copyTree(src, dst string) int {
	n := 0
	filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		rel, rerr := filepath.Rel(src, p)
		if rerr != nil {
			return nil
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			os.MkdirAll(target, 0755)
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		in, oerr := os.Open(p)
		if oerr != nil {
			return nil
		}
		defer in.Close()
		os.MkdirAll(filepath.Dir(target), 0755)
		out, cerr := os.Create(target)
		if cerr != nil {
			return nil
		}
		if _, werr := io.Copy(out, in); werr == nil {
			n++
		}
		out.Close()
		return nil
	})
	return n
}
