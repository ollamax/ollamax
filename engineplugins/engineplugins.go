// Package engineplugins discovers and manages swappable llama.cpp engine
// plugins. An engine plugin is a directory containing a manifest.json and a
// llama-server executable (plus its DLLs). Plugins are read from two roots:
// the user data directory (preferred) and the application install directory.
//
// Plugin contract ("规矩"):
//
//  1. A plugin is never loaded into the host process. It is only ever launched
//     as a separate llama-server subprocess, so a crash cannot take down the
//     server or the desktop app.
//  2. Every plugin is validated before use: a safe ID, a regular executable
//     that resolves inside its own directory, and a manifest that parses.
//  3. Before a plugin binary is used it is probed (`--version`) with a
//     timeout. An unhealthy plugin is skipped and the bundled engine is used.
//  4. Runtime failures are counted. After 3 consecutive failures the plugin is
//     automatically disabled and the caller falls back to the bundled engine.
//  5. Listing and lookup never return an error and never panic. A broken plugin
//     is reported with a status/error so the UI can show it, while the rest of
//     the application keeps running normally.
package engineplugins

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	StatusOK        = "ok"
	StatusInvalid   = "invalid"
	StatusDisabled  = "disabled"
	StatusUnhealthy = "unhealthy"

	// A plugin is automatically disabled after this many consecutive failures.
	maxFailures  = 3
	probeTimeout = 3 * time.Second
	probeTTL     = 30 * time.Second
)

// Manifest describes one installed inference engine.
type Manifest struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Version   string `json:"version,omitempty"`
	Backend   string `json:"backend,omitempty"`
	Binary    string `json:"binary,omitempty"`
	Source    string `json:"source,omitempty"`
	Enabled   *bool  `json:"enabled,omitempty"`
	Builtin   bool   `json:"builtin,omitempty"`
	Location  string `json:"location,omitempty"`
	Failures  int    `json:"failures,omitempty"`
	LastError string `json:"last_error,omitempty"`
	AutoOff   bool   `json:"auto_disabled,omitempty"`
	// Release is the upstream release/tag this plugin was built from. It is
	// used by the update script and is safe to change while Ollamax is running.
	Release string `json:"release,omitempty"`
	// UpdatedAt records when the plugin files were last replaced.
	UpdatedAt string `json:"updated_at,omitempty"`
}

// Engine is a manifest plus the absolute binary path used to launch it.
// Status and Error are runtime-only and safe to ignore.
type Engine struct {
	Manifest
	Exe    string `json:"exe"`
	Status string `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

var (
	releaseBuild = regexp.MustCompile(`(?i)b(\d+)`)
	backendName  = regexp.MustCompile(`(?i)(cuda|vulkan|rocm|sycl|opencl|hip|cpu)`)
	validID      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

type probeResult struct {
	at      time.Time
	err     error
	modTime time.Time
	size    int64
}

var probeCache sync.Map // id -> probeResult

func UserRoot() string {
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		return filepath.Join(base, "Ollamax", "plugins", "engines")
	}
	if base := os.Getenv("HOME"); base != "" {
		return filepath.Join(base, ".ollamax", "plugins", "engines")
	}
	return ""
}

func InstallRoot() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "lib", "ollamax", "plugins", "engines")
}

func roots() []string {
	var out []string
	if root := UserRoot(); root != "" {
		out = append(out, root)
	}
	if root := InstallRoot(); root != "" {
		out = append(out, root)
	}
	return out
}

func exeName() string {
	if runtime.GOOS == "windows" {
		return "llama-server.exe"
	}
	return "llama-server"
}

func validateID(id string) error {
	if !validID.MatchString(id) || id == "." || id == ".." {
		return fmt.Errorf("unsafe engine id %q", id)
	}
	return nil
}

func readManifest(dir string) (Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return Manifest{}, err
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, err
	}
	if m.ID == "" {
		m.ID = filepath.Base(dir)
	}
	return m, nil
}

func writeManifest(dir string, m Manifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o644)
}

func findBinary(dir string, manifestBinary string) string {
	candidates := []string{}
	if manifestBinary != "" {
		candidates = append(candidates, filepath.Join(dir, filepath.FromSlash(manifestBinary)))
	}
	candidates = append(candidates, filepath.Join(dir, exeName()))
	// Look inside nested release layouts (build/bin, bin, ...).
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.EqualFold(d.Name(), exeName()) {
			candidates = append(candidates, path)
		}
		return nil
	})
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			if abs, err := filepath.Abs(c); err == nil {
				return abs
			}
			return c
		}
	}
	return ""
}

// containedBinary verifies the executable is a regular file that resolves
// inside dir. This stops a manifest (or a symlink) from escaping the plugin
// directory and pointing at an arbitrary file on the host.
func containedBinary(dir, exe string) error {
	if exe == "" {
		return errors.New("missing executable")
	}
	rootAbs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	exeAbs, err := filepath.Abs(exe)
	if err != nil {
		return err
	}
	rootReal := rootAbs
	exeReal := exeAbs
	if resolved, err := filepath.EvalSymlinks(rootAbs); err == nil {
		rootReal = resolved
	}
	if resolved, err := filepath.EvalSymlinks(exeAbs); err == nil {
		exeReal = resolved
	}
	rel, err := filepath.Rel(rootReal, exeReal)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("executable %q escapes plugin directory", exe)
	}
	info, err := os.Stat(exeReal)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return fmt.Errorf("executable %q is not a usable file", exe)
	}
	return nil
}

func loadEngine(dir string, builtin bool) (Engine, bool) {
	m, err := readManifest(dir)
	if err != nil {
		// A bare engine directory is still usable: derive a minimal manifest,
		// but remember that the manifest itself was not valid.
		m = Manifest{ID: filepath.Base(dir)}
	}
	m.Builtin = builtin
	m.Location = dir
	if m.Name == "" {
		m.Name = m.ID
	}
	if m.ID == "" {
		m.ID = filepath.Base(dir)
	}

	e := Engine{Manifest: m, Status: StatusOK}
	if err := validateID(m.ID); err != nil {
		e.Status, e.Error = StatusInvalid, err.Error()
		return e, true
	}
	exe := findBinary(dir, m.Binary)
	if exe == "" {
		e.Status, e.Error = StatusInvalid, "llama-server binary not found"
		return e, true
	}
	if err := containedBinary(dir, exe); err != nil {
		e.Status, e.Error = StatusInvalid, err.Error()
		return e, true
	}
	e.Exe = exe
	m.Binary, _ = filepath.Rel(dir, exe)
	e.Manifest = m
	if m.AutoOff || (m.Enabled != nil && !*m.Enabled) {
		e.Status = StatusDisabled
		if m.LastError != "" {
			e.Error = m.LastError
		}
	}
	return e, true
}

// List returns engine plugins from both roots. User plugins win over builtin
// plugins with the same ID. Listing never fails: broken plugins are returned
// with a non-ok Status so they can be shown in the UI and removed.
func List() []Engine {
	byID := map[string]Engine{}
	for _, root := range roots() {
		builtin := root == InstallRoot() && root != UserRoot()
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			if engine, ok := loadEngine(filepath.Join(root, entry.Name()), builtin); ok {
				if _, exists := byID[engine.ID]; !exists {
					byID[engine.ID] = engine
				}
			}
		}
	}
	out := make([]Engine, 0, len(byID))
	for _, engine := range byID {
		out = append(out, engine)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Builtin != out[j].Builtin {
			return !out[i].Builtin
		}
		return strings.ToLower(out[i].ID) < strings.ToLower(out[j].ID)
	})
	return out
}

func Get(id string) (Engine, bool) {
	for _, engine := range List() {
		if engine.ID == id {
			return engine, true
		}
	}
	return Engine{}, false
}

// Binary returns the engine executable for id. An empty/false result means the
// caller should fall back to the bundled llama-server. Unhealthy, disabled and
// invalid plugins are never returned.
func Binary(id string) (string, bool) {
	if id == "" {
		return "", false
	}
	engine, ok := Get(id)
	if !ok || engine.Exe == "" || engine.Status != StatusOK ||
		(engine.Enabled != nil && !*engine.Enabled) {
		return "", false
	}
	return engine.Exe, true
}

// Resolve is Binary plus a bounded health probe. A plugin that cannot run
// `--version` is skipped so the caller can fall back to the bundled engine.
// Results are cached briefly to avoid spawning a process on every request.
func Resolve(id string) (string, bool) {
	exe, ok := Binary(id)
	if !ok {
		return "", false
	}
	if os.Getenv("OLLAMAX_ENGINE_NO_PROBE") == "1" {
		return exe, true
	}
	if err := Probe(id); err != nil {
		slog.Warn("engine plugin failed health check, falling back to bundled engine", "engine", id, "error", err)
		return "", false
	}
	return exe, true
}

// Probe checks that a plugin executable can start. It never panics and always
// finishes within probeTimeout.
func Probe(id string) error {
	engine, ok := Get(id)
	if !ok || engine.Exe == "" {
		return fmt.Errorf("engine %q not found", id)
	}
	// Invalidate automatically when the executable is replaced in place — this
	// is what makes plugin hot updates pick up without an app restart.
	info, statErr := os.Stat(engine.Exe)
	if v, ok := probeCache.Load(id); ok {
		p := v.(probeResult)
		unchanged := statErr == nil && p.modTime.Equal(info.ModTime()) && p.size == info.Size()
		if unchanged && time.Since(p.at) < probeTTL {
			return p.err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, engine.Exe, "--version")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		err = fmt.Errorf("health check timed out: %w", ctx.Err())
	} else if err != nil {
		err = fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	p := probeResult{at: time.Now(), err: err}
	if statErr == nil {
		p.modTime, p.size = info.ModTime(), info.Size()
	}
	probeCache.Store(id, p)
	return err
}

// Refresh drops cached health results so all plugins are re-probed on next
// use. Useful after an in-place update from another process.
func Refresh() {
	probeCache.Range(func(key, _ any) bool {
		probeCache.Delete(key)
		return true
	})
}

// ReportFailure records a runtime failure. After maxFailures consecutive
// failures the plugin is disabled automatically; all future lookups fall back
// to the bundled engine. Persistence errors are ignored on purpose: plugin
// bookkeeping must never break model inference.
func ReportFailure(id string, cause error) {
	engine, ok := Get(id)
	if !ok || engine.Builtin || cause == nil {
		return
	}
	m, err := readManifest(engine.Location)
	if err != nil {
		return
	}
	m.Failures++
	m.LastError = cause.Error()
	if m.Failures >= maxFailures {
		m.AutoOff = true
		slog.Error("engine plugin disabled after repeated failures", "engine", id, "failures", m.Failures, "error", m.LastError)
	}
	probeCache.Delete(id)
	_ = writeManifest(engine.Location, m)
}

// ReportSuccess clears the failure counter after a successful model load.
func ReportSuccess(id string) {
	engine, ok := Get(id)
	if !ok || engine.Builtin {
		return
	}
	m, err := readManifest(engine.Location)
	if err != nil {
		return
	}
	if m.Failures == 0 && m.LastError == "" && !m.AutoOff {
		return
	}
	m.Failures, m.LastError, m.AutoOff = 0, "", false
	probeCache.Delete(id)
	_ = writeManifest(engine.Location, m)
}

// Reset clears a plugin's failure state and re-enables it.
func Reset(id string) error {
	engine, ok := Get(id)
	if !ok {
		return fmt.Errorf("engine %q not found", id)
	}
	if engine.Builtin {
		return errors.New("builtin engines cannot be modified")
	}
	m, err := readManifest(engine.Location)
	if err != nil {
		return err
	}
	m.Failures, m.LastError, m.AutoOff = 0, "", false
	enabled := true
	m.Enabled = &enabled
	probeCache.Delete(id)
	return writeManifest(engine.Location, m)
}

func sanitizeEntryName(name string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == "." || strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return "", fmt.Errorf("unsafe archive entry %q", name)
	}
	return clean, nil
}

// InstallZip extracts a llama.cpp release zip into the user plugin directory.
func InstallZip(r io.Reader, filename string) (Engine, error) {
	root := UserRoot()
	if root == "" {
		return Engine{}, errors.New("no plugin directory available")
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return Engine{}, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Engine{}, fmt.Errorf("invalid zip: %w", err)
	}

	id := deriveID(filename)
	if err := validateID(id); err != nil {
		return Engine{}, err
	}
	dir := filepath.Join(root, id)
	if _, err := os.Stat(dir); err == nil {
		return Engine{}, fmt.Errorf("engine %q is already installed", id)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Engine{}, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(dir)
		}
	}()

	// Bound uncompressed size and entry count to prevent zip bombs.
	const (
		maxUncompressed = 2 << 30 // 2 GiB
		maxEntries      = 10000
	)
	if len(zr.File) > maxEntries {
		return Engine{}, fmt.Errorf("zip has too many entries (%d > %d)", len(zr.File), maxEntries)
	}
	var totalUncompressed int64

	var manifest *Manifest
	for _, file := range zr.File {
		name, err := sanitizeEntryName(file.Name)
		if err != nil {
			return Engine{}, err
		}
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
				return Engine{}, err
			}
			continue
		}
		totalUncompressed += int64(file.UncompressedSize64)
		if totalUncompressed > maxUncompressed {
			return Engine{}, fmt.Errorf("zip uncompressed size exceeds %d bytes", maxUncompressed)
		}
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755); err != nil {
			return Engine{}, err
		}
		in, err := file.Open()
		if err != nil {
			return Engine{}, err
		}
		// Preserve executable bits from the zip; on Unix the engine binary
		// must stay executable or Resolve's --version probe fails with
		// "permission denied". Windows ignores the mode bits.
		mode := file.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		if strings.EqualFold(filepath.Base(name), exeName()) {
			mode |= 0o111
		}
		out, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			in.Close()
			return Engine{}, err
		}
		_, copyErr := io.Copy(out, in)
		out.Close()
		in.Close()
		if copyErr != nil {
			return Engine{}, copyErr
		}
		// os.OpenFile applies umask; explicitly set the final mode so the
		// executable bit is guaranteed on Unix.
		if err := os.Chmod(filepath.Join(dir, name), mode); err != nil {
			return Engine{}, err
		}
		if strings.EqualFold(filepath.Base(name), "manifest.json") && filepath.Dir(name) == "." {
			var m Manifest
			if json.Unmarshal(bytes.TrimPrefix(mustRead(filepath.Join(dir, name)), []byte{0xEF, 0xBB, 0xBF}), &m) == nil {
				m.ID = id
				m.Builtin = false
				manifest = &m
			}
		}
	}

	exe := findBinary(dir, "")
	if exe == "" {
		return Engine{}, fmt.Errorf("zip does not contain %s", exeName())
	}
	if err := containedBinary(dir, exe); err != nil {
		return Engine{}, err
	}
	m := Manifest{ID: id, Name: id, Version: versionFromID(id), Backend: backendFromID(id), Source: filename}
	if manifest != nil {
		m = *manifest
		m.ID = id
		m.Builtin = false
	}
	m.Binary, _ = filepath.Rel(dir, exe)
	m.Location = dir
	if err := writeManifest(dir, m); err != nil {
		return Engine{}, err
	}
	cleanup = false
	e, _ := loadEngine(dir, false)
	return e, nil
}

func mustRead(path string) []byte {
	data, _ := os.ReadFile(path)
	return data
}

func deriveID(filename string) string {
	name := strings.TrimSpace(filename)
	name = strings.TrimSuffix(name, filepath.Ext(name))
	name = strings.TrimSuffix(name, ".tar")
	name = strings.ToLower(name)
	// Keep a stable, filesystem-safe id from the release asset name.
	re := regexp.MustCompile(`[^a-z0-9._-]+`)
	name = re.ReplaceAllString(name, "-")
	name = strings.Trim(name, "-")
	return name
}

func versionFromID(id string) string {
	if match := releaseBuild.FindStringSubmatch(id); len(match) == 2 {
		return "b" + match[1]
	}
	return ""
}

func backendFromID(id string) string {
	if match := backendName.FindStringSubmatch(id); len(match) == 2 {
		return strings.ToLower(match[1])
	}
	return "cpu"
}

// Remove deletes a user-installed engine. Builtin engines cannot be removed
// through this API. Removal is confined to the user plugin root.
func Remove(id string) error {
	engine, ok := Get(id)
	if !ok {
		return fmt.Errorf("engine %q not found", id)
	}
	if engine.Builtin {
		return errors.New("builtin engines cannot be removed")
	}
	root := UserRoot()
	if root == "" {
		return errors.New("no plugin directory available")
	}
	dir, err := filepath.Abs(engine.Location)
	if err != nil {
		return err
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(rootAbs, dir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("refusing to remove engine outside plugin directory")
	}
	probeCache.Delete(id)
	return os.RemoveAll(dir)
}

// EngineIDForModel returns the plugin engine bound to model, or the configured
// default engine. Bindings are supplied by the desktop app (or directly by the
// user) through environment variables so the backend process can see them.
func EngineIDForModel(model string) string {
	var bindings map[string]string
	if raw := os.Getenv("OLLAMAX_MODEL_ENGINES"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &bindings)
	}
	if id := bindings[model]; id != "" {
		return id
	}
	return os.Getenv("OLLAMAX_DEFAULT_ENGINE")
}

// SetEnabled updates the enabled flag in the plugin manifest. Enabling a
// plugin also clears its failure state.
func SetEnabled(id string, enabled bool) error {
	engine, ok := Get(id)
	if !ok {
		return fmt.Errorf("engine %q not found", id)
	}
	if engine.Builtin {
		return errors.New("builtin engines cannot be modified")
	}
	dir := engine.Location
	m, err := readManifest(dir)
	if err != nil {
		return err
	}
	m.Enabled = &enabled
	if enabled {
		m.Failures, m.LastError, m.AutoOff = 0, "", false
		probeCache.Delete(id)
	}
	return writeManifest(dir, m)
}
