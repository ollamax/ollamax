package pluginmarket

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestPlugin(t *testing.T, dir, id, version string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"` + id + `","name":"` + id + `","version":"` + version + `","capabilities":["tool"],"entry":"bin/run","engines":{"ollamax":"*"},"license":"MIT"}`
	if err := os.WriteFile(filepath.Join(dir, ManifestFileName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "run"), []byte("echo hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Hidden files and node_modules must not affect the package fingerprint.
	if err := os.WriteFile(filepath.Join(dir, ".local-cache"), []byte("noise"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuildIndexAndDeterministicHash(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	writeTestPlugin(t, dir, "ollamax/demo", "0.1.0")

	h1, err := ComputeDirSHA256(dir)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := ComputeDirSHA256(dir)
	if err != nil || h1 != h2 {
		t.Fatalf("hash not deterministic: %s vs %s (%v)", h1, h2, err)
	}

	spec := BuildSpec{
		Title:    LocalizedText{"en": "Ollamax Market", "zh": "Ollamax 插件商城"},
		IndexURL: "https://example.com/index.json",
		Plugins: []BuildInput{{
			Dir: dir, URL: "https://example.com/dl/demo-0.1.0.zip", PublishAt: 1700000000,
		}},
	}
	idx, err := BuildIndex(spec, 1799999999)
	if err != nil {
		t.Fatalf("BuildIndex failed: %v", err)
	}
	if err := ValidateIndex(idx, spec.IndexURL); err != nil {
		t.Fatalf("generated index failed validation: %v", err)
	}
	if idx.Plugins[0].Versions[0].Source.SHA256 != h1 {
		t.Errorf("index sha256 %s != dir hash %s", idx.Plugins[0].Versions[0].Source.SHA256, h1)
	}
	data, err := WriteIndex(idx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseIndex(data, spec.IndexURL); err != nil {
		t.Fatalf("serialized index does not round-trip: %v", err)
	}

	// Tampering with a shipped file must change the fingerprint.
	if err := os.WriteFile(filepath.Join(dir, "bin", "run"), []byte("echo hacked"), 0o644); err != nil {
		t.Fatal(err)
	}
	h3, err := ComputeDirSHA256(dir)
	if err != nil {
		t.Fatal(err)
	}
	if h3 == h1 {
		t.Error("content tampering did not change dir sha256")
	}

	// Reject http URLs in spec.
	spec.Plugins[0].URL = "http://example.com/x.zip"
	if _, err := BuildIndex(spec, 1); err == nil || !strings.Contains(err.Error(), "https://") {
		t.Errorf("expected https URL error, got %v", err)
	}
}
