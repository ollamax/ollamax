//go:build windows || darwin

package ui

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ollamax/ollamax/converter"
	"github.com/ollamax/ollamax/envconfig"
)

// PathSettings holds user-customised directories for HF downloads and GGUF
// conversion outputs. Empty values mean "use the default".
type PathSettings struct {
	HFDownloadsDir     string `json:"hfDownloadsDir,omitempty"`
	ConverterOutputDir string `json:"converterOutputDir,omitempty"`
}

// PathsView is returned by GET/POST /api/v1/paths.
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

func sameDirPath(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	cleanA, errA := filepath.Abs(filepath.Clean(a))
	cleanB, errB := filepath.Abs(filepath.Clean(b))
	return errA == nil && errB == nil && strings.EqualFold(cleanA, cleanB)
}

func validateUserDir(raw string) (string, error) {
	dir := strings.TrimSpace(strings.Trim(raw, `"'`))
	if dir == "" {
		return "", nil // reset to default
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

func (s *Server) pathsViewLocked(settingsModels string) PathsView {
	p := loadPathSettingsLocked()
	effectiveModels := envconfig.Models()
	return PathsView{
		HFDownloadsDir:            effectivePath(p.HFDownloadsDir, DefaultHFDownloadsDir()),
		DefaultHFDownloadsDir:     DefaultHFDownloadsDir(),
		ConverterOutputDir:        effectivePath(p.ConverterOutputDir, DefaultConverterOutputDir()),
		DefaultConverterOutputDir: DefaultConverterOutputDir(),
		EffectiveModelsDir:        effectiveModels,
		SettingsModelsDir:         settingsModels,
		ModelsDirMismatch:         settingsModels != "" && !sameDirPath(settingsModels, effectiveModels),
	}
}

func (s *Server) getPaths(w http.ResponseWriter, _ *http.Request) error {
	settings, err := s.Store.Settings()
	if err != nil {
		return err
	}
	pathsMu.Lock()
	view := s.pathsViewLocked(settings.Models)
	pathsMu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(view)
}

func (s *Server) setPaths(w http.ResponseWriter, r *http.Request) error {
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&raw); err != nil {
		return writeHFError(w, http.StatusBadRequest, "invalid request body")
	}
	pathsMu.Lock()
	defer pathsMu.Unlock()
	p := loadPathSettingsLocked()
	if v, ok := raw["hfDownloadsDir"]; ok {
		var str string
		if err := json.Unmarshal(v, &str); err != nil {
			return writeHFError(w, http.StatusBadRequest, "invalid hfDownloadsDir")
		}
		dir, err := validateUserDir(str)
		if err != nil {
			return writeHFError(w, http.StatusBadRequest, "HF 下载保存位置："+err.Error())
		}
		p.HFDownloadsDir = dir
	}
	if v, ok := raw["converterOutputDir"]; ok {
		var str string
		if err := json.Unmarshal(v, &str); err != nil {
			return writeHFError(w, http.StatusBadRequest, "invalid converterOutputDir")
		}
		dir, err := validateUserDir(str)
		if err != nil {
			return writeHFError(w, http.StatusBadRequest, "转换输出位置："+err.Error())
		}
		p.ConverterOutputDir = dir
	}
	if err := savePathSettingsLocked(p); err != nil {
		return writeHFError(w, http.StatusInternalServerError, err.Error())
	}
	settings, err := s.Store.Settings()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(s.pathsViewLocked(settings.Models))
}
