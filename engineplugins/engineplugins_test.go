package engineplugins

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// testExeName mirrors exeName() so fixtures work on every platform.
func testExeName() string {
	if runtime.GOOS == "windows" {
		return "llama-server.exe"
	}
	return "llama-server"
}

func makeZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInstallListEnableRemove(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)

	data := makeZip(t, map[string]string{
		"build/bin/" + testExeName(): "fake binary",
		"build/bin/ggml-cpu.dll":     "fake dll",
	})

	engine, err := InstallZip(bytes.NewReader(data), "llama-b9999-bin-win-cpu-x64.zip")
	if err != nil {
		t.Fatalf("InstallZip: %v", err)
	}
	if engine.ID != "llama-b9999-bin-win-cpu-x64" {
		t.Fatalf("unexpected id %q", engine.ID)
	}
	if engine.Version != "b9999" || engine.Backend != "cpu" {
		t.Fatalf("unexpected manifest %+v", engine.Manifest)
	}
	if _, err := os.Stat(engine.Exe); err != nil {
		t.Fatalf("binary missing: %v", err)
	}

	engines := List()
	if len(engines) != 1 {
		t.Fatalf("expected 1 engine, got %d", len(engines))
	}
	if path, ok := Binary(engine.ID); !ok || path != engine.Exe {
		t.Fatalf("Binary() = %q, %v", path, ok)
	}

	if err := SetEnabled(engine.ID, false); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if _, ok := Binary(engine.ID); ok {
		t.Fatal("disabled engine should not resolve")
	}
	if err := SetEnabled(engine.ID, true); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}

	if err := Remove(engine.ID); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(filepath.Join(UserRoot(), engine.ID)); !os.IsNotExist(err) {
		t.Fatalf("engine dir still exists: %v", err)
	}
	if len(List()) != 0 {
		t.Fatalf("expected no engines after remove")
	}
}

func TestPluginFailureIsolation(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("OLLAMAX_ENGINE_NO_PROBE", "1")

	data := makeZip(t, map[string]string{
		"build/bin/" + testExeName(): "fake binary",
	})
	engine, err := InstallZip(bytes.NewReader(data), "llama-b7777-bin-win-vulkan-x64.zip")
	if err != nil {
		t.Fatalf("InstallZip: %v", err)
	}
	if engine.Status != StatusOK {
		t.Fatalf("fresh plugin status = %q, want ok", engine.Status)
	}

	// Three consecutive failures auto-disable the plugin. Every lookup after
	// that falls back to the bundled engine; the host keeps running.
	cause := errors.New("llama-server crashed")
	for i := 0; i < maxFailures; i++ {
		ReportFailure(engine.ID, cause)
	}
	got, ok := Get(engine.ID)
	if !ok {
		t.Fatal("plugin disappeared after failures")
	}
	if !got.AutoOff || got.Status != StatusDisabled {
		t.Fatalf("plugin should be auto-disabled, got %+v", got)
	}
	if _, ok := Binary(engine.ID); ok {
		t.Fatal("auto-disabled plugin must not resolve")
	}
	if _, ok := Resolve(engine.ID); ok {
		t.Fatal("auto-disabled plugin must not resolve via Resolve")
	}

	// Reset brings it back without reinstalling.
	if err := Reset(engine.ID); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if _, ok := Binary(engine.ID); !ok {
		t.Fatal("plugin should resolve again after reset")
	}

	// A success clears any accumulated failure count.
	ReportFailure(engine.ID, cause)
	ReportSuccess(engine.ID)
	got, _ = Get(engine.ID)
	if got.Failures != 0 || got.LastError != "" {
		t.Fatalf("success did not clear failures: %+v", got)
	}
}

func TestInvalidPluginIsListedButNeverResolves(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	dir := filepath.Join(UserRoot(), "no-binary")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(dir, Manifest{ID: "no-binary"}); err != nil {
		t.Fatal(err)
	}
	e, ok := Get("no-binary")
	if !ok {
		t.Fatal("broken plugin should still be listed")
	}
	if e.Status != StatusInvalid {
		t.Fatalf("status = %q, want invalid", e.Status)
	}
	if _, ok := Binary("no-binary"); ok {
		t.Fatal("broken plugin must not resolve")
	}
	// Removing a broken plugin is still possible.
	if err := Remove("no-binary"); err != nil {
		t.Fatalf("Remove broken plugin: %v", err)
	}
}

func TestValidateID(t *testing.T) {
	for _, id := range []string{"ok", "llama-b1234-bin-win-cpu-x64", "a.b_c-d"} {
		if err := validateID(id); err != nil {
			t.Errorf("validateID(%q) = %v", id, err)
		}
	}
	for _, id := range []string{"", "..", "../escape", "a/b", `a\b`, "-lead"} {
		if err := validateID(id); err == nil {
			t.Errorf("validateID(%q) should fail", id)
		}
	}
}

func TestEngineIDForModel(t *testing.T) {
	t.Setenv("OLLAMAX_MODEL_ENGINES", `{"qwen5.5:2b":"llama-b9999","other":"fallback"}`)
	t.Setenv("OLLAMAX_DEFAULT_ENGINE", "default-engine")
	if got := EngineIDForModel("qwen5.5:2b"); got != "llama-b9999" {
		t.Fatalf("binding = %q", got)
	}
	if got := EngineIDForModel("unknown"); got != "default-engine" {
		t.Fatalf("default = %q", got)
	}
}
