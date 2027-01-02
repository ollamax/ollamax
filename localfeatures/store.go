package localfeatures

import (
	"os"
	"os/exec"
	"path/filepath"

	"github.com/ollamax/ollamax/modelstore"
)

// StartStoreDownload starts a ModelScope store download using authoritative
// (hash-verified) file metadata resolved on the backend. Shared by GUI and CLI.
func StartStoreDownload(mgr *modelstore.Manager, repo string, files []string, quant string, total int64, modelsRoot, ollamaxExe string) (modelstore.Job, error) {
	if specs, _, err := modelstore.ResolveVariantFiles(repo, quant); err == nil && len(specs) > 0 {
		return mgr.StartFileList(repo, specs, quant, modelsRoot, ollamaxExe)
	}
	return mgr.Start(repo, files, quant, total, modelsRoot, ollamaxExe)
}

// DefaultStoreOllamaxExe locates the ollamax CLI binary next to the current
// executable or on PATH, used by modelstore to run `ollamax create`.
func DefaultStoreOllamaxExe() string {
	if exe, err := os.Executable(); err == nil && exe != "" {
		dir := filepath.Dir(exe)
		for _, name := range []string{"ollamax.exe", "ollamax"} {
			candidate := filepath.Join(dir, name)
			if st, err := os.Stat(candidate); err == nil && st.Mode().IsRegular() {
				return candidate
			}
		}
	}
	for _, name := range []string{"ollamax.exe", "ollamax"} {
		if p, err := exec.LookPath(name); err == nil && p != "" {
			return p
		}
	}
	return ""
}
