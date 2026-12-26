package pluginmarket

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// SevenZipBinary locates the 7-Zip command line binary used to create plugin
// packs. Go has no mature 7z writer, so packing shells out to 7z; unpacking is
// pure Go (see plugininstall).
func SevenZipBinary() (string, error) {
	for _, name := range []string{"7z", "7zz", "7z.exe"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	for _, p := range []string{
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("7-Zip binary not found (install 7-Zip or add 7z to PATH)")
}

// PackSevenZip compresses the contents of dir into outPath as a .7z archive
// with entries rooted at dir, and returns the lowercase hex SHA-256 of the
// resulting file (the value to put in index.json's source.sha256).
func PackSevenZip(dir, outPath string) (string, error) {
	bin, err := SevenZipBinary()
	if err != nil {
		return "", err
	}
	st, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("pack: %w", err)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("pack: %q is not a directory", dir)
	}
	if abs, err := filepath.Abs(outPath); err == nil {
		outPath = abs
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return "", err
	}
	if err := os.Remove(outPath); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	cmd := exec.Command(bin, "a", "-t7z", "-mx=7", "-mmt=on", "-bd", "-y", outPath, ".")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("7z pack failed: %v: %s", err, strings.TrimSpace(string(out)))
	}
	f, err := os.Open(outPath)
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
