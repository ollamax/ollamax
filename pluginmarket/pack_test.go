package pluginmarket

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPackSevenZip(t *testing.T) {
	if _, err := SevenZipBinary(); err != nil {
		t.Skipf("7-Zip not available: %v", err)
	}
	dir := t.TempDir()
	manifest := `{"id":"ollamax/pack-demo","name":"Pack Demo","version":"1.0.0","capabilities":["tool"],"entry":"bin/run","engines":{"ollamax":"*"}}`
	if err := os.WriteFile(filepath.Join(dir, ManifestFileName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "run"), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "pack-demo-1.0.0.7z")
	sha, err := PackSevenZip(dir, out)
	if err != nil {
		t.Fatalf("PackSevenZip: %v", err)
	}
	if !validHexDigest(sha, 64) {
		t.Fatalf("unexpected sha: %q", sha)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < len(archiveMagic7zBytes) || string(data[:len(archiveMagic7zBytes)]) != archiveMagic7zBytes {
		t.Fatalf("packed file does not start with 7z magic: % x", data[:min(len(data), 8)])
	}
}

var archiveMagic7zBytes = "7z\xBC\xAF\x27\x1C"
