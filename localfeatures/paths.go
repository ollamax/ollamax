// Package localfeatures provides the shared, cross-platform implementation of
// features that are also surfaced by the Ollamax desktop GUI (HF mirror
// downloads, GGUF conversion outputs, model-store downloads, GGUF import,
// directory settings and model-store migration).
//
// Both the GUI HTTP handlers (app/ui) and the CLI commands (cmd) call this
// package so that CLI and GUI behaviour cannot drift apart.
package localfeatures

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ollamax/ollamax/converter"
	"github.com/ollamax/ollamax/envconfig"
)

func envModels() string { return envconfig.Models() }

// PathSettings holds user-customised directories for HF downloads and GGUF
// conversion outputs. Empty values mean "use the default".
type PathSettings struct {
	HFDownloadsDir     string `json:"hfDownloadsDir,omitempty"`
	ConverterOutputDir string `json:"converterOutputDir,omitempty"`
}

// PathsView describes effective and default directories (persisted file).
type PathsView struct {
	HFDownloadsDir            string `json:"hfDownloadsDir"`
	DefaultHFDownloadsDir     string `json:"defaultHFDownloadsDir"`
	ConverterOutputDir        string `json:"converterOutputDir"`
	DefaultConverterOutputDir string `json:"defaultConverterOutputDir"`
	EffectiveModelsDir        string `json:"effectiveModelsDir"`
	SettingsModelsDir         string `json:"settingsModelsDir"`
	ModelsDirMismatch         bool   `json:"modelsDirMismatch"`
}

var pathsMu sync.Mutex

func pathsFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "ollamax-paths.json")
	}
	return filepath.Join(home, ".ollamax", "paths.json")
}

// DefaultHFDownloadsDir returns the default folder for HF mirror downloads:
// OLLAMAX_HF_DOWNLOADS, then <user>/Downloads/Ollamax.
func DefaultHFDownloadsDir() string {
	if dir := strings.TrimSpace(os.Getenv("OLLAMAX_HF_DOWNLOADS")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "ollamax-downloads")
	}
	return filepath.Join(home, "Downloads", "Ollamax")
}

// DefaultConverterOutputDir returns the default GGUF conversion output folder.
func DefaultConverterOutputDir() string {
	return converter.ConversionsDir()
}

func loadPathSettingsLocked() PathSettings {
	var p PathSettings
	data, err := os.ReadFile(pathsFile())
	if err == nil {
		_ = json.Unmarshal(data, &p)
	}
	p.HFDownloadsDir = strings.TrimSpace(strings.Trim(p.HFDownloadsDir, `"'`))
	p.ConverterOutputDir = strings.TrimSpace(strings.Trim(p.ConverterOutputDir, `"'`))
	return p
}

func savePathSettingsLocked(p PathSettings) error {
	path := pathsFile()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func effectivePath(custom, fallback string) string {
	if custom != "" {
		return custom
	}
	return fallback
}

// HFDownloadsDir is the effective root for HF mirror downloads.
func HFDownloadsDir() string {
	pathsMu.Lock()
	defer pathsMu.Unlock()
	return effectivePath(loadPathSettingsLocked().HFDownloadsDir, DefaultHFDownloadsDir())
}

// ConverterOutputDir is the effective root for GGUF conversion outputs.
func ConverterOutputDir() string {
	pathsMu.Lock()
	defer pathsMu.Unlock()
	return effectivePath(loadPathSettingsLocked().ConverterOutputDir, DefaultConverterOutputDir())
}

// SameDirPath reports whether two directory paths resolve to the same folder.
func SameDirPath(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	cleanA, errA := filepath.Abs(filepath.Clean(a))
	cleanB, errB := filepath.Abs(filepath.Clean(b))
	return errA == nil && errB == nil && strings.EqualFold(cleanA, cleanB)
}

// ValidateUserDir validates (or creates) an absolute directory; empty resets
// to the default directory.
func ValidateUserDir(raw string) (string, error) {
	dir := strings.TrimSpace(strings.Trim(raw, `"'`))
	if dir == "" {
		return "", nil
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("请输入绝对路径")
	}
	clean := filepath.Clean(dir)
	if err := os.MkdirAll(clean, 0o755); err != nil {
		return "", errors.New("无法创建该目录，请检查磁盘权限或路径")
	}
	return clean, nil
}

// BuildPathsView computes the paths view from the persisted settings and the
// currently configured models directory. Settings.Models is authoritative
// (consistent with GUI Settings and app/server); legacy OLLAMA_MODELS is only
// compared for mismatch reporting.
func BuildPathsView(settingsModels string) PathsView {
	pathsMu.Lock()
	defer pathsMu.Unlock()
	p := loadPathSettingsLocked()
	effectiveModels := settingsModels
	if effectiveModels == "" {
		effectiveModels = envModels()
	}
	legacy := strings.TrimSpace(os.Getenv("OLLAMA_MODELS"))
	mismatch := legacy != "" && settingsModels != "" && !SameDirPath(legacy, settingsModels)
	return PathsView{
		HFDownloadsDir:            effectivePath(p.HFDownloadsDir, DefaultHFDownloadsDir()),
		DefaultHFDownloadsDir:     DefaultHFDownloadsDir(),
		ConverterOutputDir:        effectivePath(p.ConverterOutputDir, DefaultConverterOutputDir()),
		DefaultConverterOutputDir: DefaultConverterOutputDir(),
		EffectiveModelsDir:        effectiveModels,
		SettingsModelsDir:         settingsModels,
		ModelsDirMismatch:         mismatch,
	}
}

// UpdatePathSettings updates only the non-nil fields (empty string resets to
// default) and persists them atomically.
func UpdatePathSettings(hfDir, convertDir *string) (PathSettings, error) {
	pathsMu.Lock()
	defer pathsMu.Unlock()
	p := loadPathSettingsLocked()
	if hfDir != nil {
		dir, err := ValidateUserDir(*hfDir)
		if err != nil {
			return PathSettings{}, errors.New("HF 下载保存位置：" + err.Error())
		}
		p.HFDownloadsDir = dir
	}
	if convertDir != nil {
		dir, err := ValidateUserDir(*convertDir)
		if err != nil {
			return PathSettings{}, errors.New("转换输出位置：" + err.Error())
		}
		p.ConverterOutputDir = dir
	}
	if err := savePathSettingsLocked(p); err != nil {
		return PathSettings{}, err
	}
	return p, nil
}
