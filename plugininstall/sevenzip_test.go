package plugininstall

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ollamax/ollamax/pluginmarket"
)

// buildSevenZip packs entries into a .7z archive using the 7-Zip CLI. Tests
// are skipped when 7-Zip is not installed on the machine.
func buildSevenZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	bin, err := pluginmarket.SevenZipBinary()
	if err != nil {
		t.Skipf("7-Zip not available: %v", err)
	}
	src := t.TempDir()
	for _, e := range entries {
		p := filepath.Join(src, filepath.FromSlash(e.name))
		if e.isDir {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(e.body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "bundle.7z")
	cmd := exec.Command(bin, "a", "-t7z", "-mx=1", "-bd", "-y", out, ".")
	cmd.Dir = src
	if o, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("7z pack: %v: %s", err, o)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestInstallSevenZipBundle(t *testing.T) {
	blob := buildSevenZip(t, []zipEntry{
		{name: "ollamax.plugin.json", body: makeManifestJSON("ollamax/demo7z", "1.2.3")},
		{name: "bin/run", body: "#!/bin/sh\necho ok\n"},
		{name: "docs/", isDir: true},
		{name: "docs/readme.txt", body: "hello from 7z"},
	})
	srv, url := serveBlob(t, blob)
	inst := newTestInstaller(t, srv)

	entry, err := inst.Install(context.Background(), "ollamax/demo7z", pluginmarket.MarketVersion{
		Version: "1.2.3", PublishTimestamp: 1700000000,
		Source: pluginmarket.MarketSource{Type: "https", URL: url, SHA256: sha256Hex(blob)},
	})
	if err != nil {
		t.Fatalf("install 7z bundle: %v", err)
	}
	if entry.Version != "1.2.3" || entry.ID != "ollamax/demo7z" {
		t.Fatalf("unexpected lock entry: %+v", entry)
	}
	got, err := os.ReadFile(filepath.Join(inst.pluginDir("ollamax/demo7z"), "docs", "readme.txt"))
	if err != nil {
		t.Fatalf("read extracted file: %v", err)
	}
	if string(got) != "hello from 7z" {
		t.Fatalf("extracted content = %q", got)
	}
	entryPath := filepath.Join(inst.pluginDir("ollamax/demo7z"), "bin", "run")
	if _, err := os.Stat(entryPath); err != nil {
		t.Fatalf("entry file missing after 7z install: %v", err)
	}

	lf, err := inst.List()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := lf.Plugins["ollamax/demo7z"]; !ok {
		t.Fatalf("plugin missing from lock file: %+v", lf)
	}
}

func TestInstallSevenZipRespectsSizeBudget(t *testing.T) {
	blob := buildSevenZip(t, []zipEntry{
		{name: "ollamax.plugin.json", body: makeManifestJSON("ollamax/big7z", "1.0.0")},
		{name: "bin/run", body: "ok"},
		{name: "data.bin", body: "0123456789abcdef0123456789abcdef"},
	})
	srv, url := serveBlob(t, blob)
	inst := newTestInstaller(t, srv, func(c *Config) {
		c.MaxFileBytes = 64 // smaller than data.bin
	})

	_, err := inst.Install(context.Background(), "ollamax/big7z", pluginmarket.MarketVersion{
		Version: "1.0.0", PublishTimestamp: 1700000000,
		Source: pluginmarket.MarketSource{Type: "https", URL: url, SHA256: sha256Hex(blob)},
	})
	if err == nil {
		t.Fatal("expected size-budget error for 7z bundle")
	}
	if _, statErr := os.Stat(inst.pluginDir("ollamax/big7z")); statErr == nil {
		t.Fatal("failed install must not leave a plugin directory behind")
	}
}

func TestInstallSevenZipWithWrapperDirectory(t *testing.T) {
	// Archives that wrap the plugin in one top-level directory must work too.
	blob := buildSevenZip(t, []zipEntry{
		{name: "demo/ollamax.plugin.json", body: makeManifestJSON("ollamax/wrapped7z", "2.0.0")},
		{name: "demo/bin/run", body: "ok"},
	})
	srv, url := serveBlob(t, blob)
	inst := newTestInstaller(t, srv)
	if _, err := inst.Install(context.Background(), "ollamax/wrapped7z", pluginmarket.MarketVersion{
		Version: "2.0.0", PublishTimestamp: 1700000000,
		Source: pluginmarket.MarketSource{Type: "https", URL: url, SHA256: sha256Hex(blob)},
	}); err != nil {
		t.Fatalf("install wrapped 7z bundle: %v", err)
	}
}
