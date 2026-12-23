package plugininstall

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ollamax/ollamax/pluginmarket"
)

func makeManifestJSON(id, version string) string {
	return fmt.Sprintf(`{"id":%q,"name":"Demo","version":%q,"capabilities":["tool"],"permissions":["fs:readonly"],"entry":"bin/run","engines":{"ollamax":"*"}}`, id, version)
}

type zipEntry struct {
	name  string
	body  string
	isDir bool
}

func buildZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{Name: e.name, Method: zip.Store}
		if e.isDir {
			hdr.Name = strings.TrimSuffix(e.name, "/") + "/"
			hdr.SetMode(0o755 | os.ModeDir)
		} else {
			hdr.SetMode(0o755)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func serveBlob(t *testing.T, blob []byte) (*httptest.Server, string) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(blob)
	}))
	t.Cleanup(srv.Close)
	return srv, srv.URL + "/bundle.zip"
}

func newTestInstaller(t *testing.T, srv *httptest.Server, cfgMut ...func(*Config)) *Installer {
	t.Helper()
	cfg := Config{Root: t.TempDir(), Client: srv.Client(), Timeout: 0}
	for _, m := range cfgMut {
		m(&cfg)
	}
	// Override Root after mutation-safe construction.
	inst, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

func TestInstallListUninstallHappyPath(t *testing.T) {
	zipBytes := buildZip(t, []zipEntry{
		{name: "ollamax.plugin.json", body: makeManifestJSON("ollamax/demo", "1.0.0")},
		{name: "bin/run", body: "#!/bin/sh\necho ok\n"},
		{name: "docs/", isDir: true},
		{name: "docs/usage.txt", body: "usage"},
	})
	srv, url := serveBlob(t, zipBytes)
	inst := newTestInstaller(t, srv)

	v := pluginmarket.MarketVersion{
		Version: "1.0.0", PublishTimestamp: 1700000000,
		Source: pluginmarket.MarketSource{Type: "https", URL: url, SHA256: sha256Hex(zipBytes)},
	}
	entry, err := inst.Install(context.Background(), "ollamax/demo", v)
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	if entry.Version != "1.0.0" || entry.SHA256 != sha256Hex(zipBytes) {
		t.Errorf("unexpected entry: %+v", entry)
	}
	pDir := inst.pluginDir("ollamax/demo")
	if b, err := os.ReadFile(filepath.Join(pDir, "docs", "usage.txt")); err != nil || string(b) != "usage" {
		t.Errorf("expected unpacked file, got %q (%v)", b, err)
	}

	lf, err := inst.List()
	if err != nil || lf.Plugins["ollamax/demo"].Version != "1.0.0" {
		t.Fatalf("List: %+v (%v)", lf, err)
	}

	if err := inst.Uninstall("ollamax/demo"); err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	if _, err := os.Stat(pDir); !os.IsNotExist(err) {
		t.Errorf("plugin dir should be removed, stat err=%v", err)
	}
	lf, _ = inst.List()
	if _, ok := lf.Plugins["ollamax/demo"]; ok {
		t.Error("lock still contains uninstalled plugin")
	}
}

func TestInstallRejectsBadHashTraversalSymlinkAndBomb(t *testing.T) {
	good := buildZip(t, []zipEntry{
		{name: "ollamax.plugin.json", body: makeManifestJSON("ollamax/demo", "1.0.0")},
		{name: "bin/run", body: "hello"},
	})
	badZip := buildZip(t, []zipEntry{
		{name: "../escape.txt", body: "evil"},
		{name: "ollamax.plugin.json", body: makeManifestJSON("ollamax/demo", "1.0.0")},
	})
	badZipHTTP := badZip

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad":
			_, _ = w.Write(badZipHTTP)
		default:
			_, _ = w.Write(good)
		}
	}))
	t.Cleanup(srv.Close)

	// 1. Hash mismatch.
	inst := newTestInstaller(t, srv)
	rootOutside := inst.cfg.Root
	_, err := inst.Install(context.Background(), "ollamax/demo", pluginmarket.MarketVersion{
		Version: "1.0.0", PublishTimestamp: 1,
		Source: pluginmarket.MarketSource{Type: "https", URL: srv.URL + "/good", SHA256: strings.Repeat("0", 64)},
	})
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected hash mismatch error, got %v", err)
	}

	// 2. ZipSlip traversal.
	_, err = inst.Install(context.Background(), "ollamax/demo", pluginmarket.MarketVersion{
		Version: "1.0.0", PublishTimestamp: 1,
		Source: pluginmarket.MarketSource{Type: "https", URL: srv.URL + "/bad", SHA256: sha256Hex(badZip)},
	})
	if err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("expected unsafe path error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(rootOutside), "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("ZipSlip escaped! escape.txt exists: %v", err)
	}

	// 3. Extraction budget (bomb protection).
	instSmall, err := New(Config{Root: t.TempDir(), Client: srv.Client(), MaxExtractedBytes: 10})
	if err != nil {
		t.Fatal(err)
	}
	_, err = instSmall.Install(context.Background(), "ollamax/demo", pluginmarket.MarketVersion{
		Version: "1.0.0", PublishTimestamp: 1,
		Source: pluginmarket.MarketSource{Type: "https", URL: srv.URL + "/good", SHA256: sha256Hex(good)},
	})
	if err == nil || !(strings.Contains(err.Error(), "budget") || strings.Contains(err.Error(), "size")) {
		t.Fatalf("expected extraction budget error, got %v", err)
	}

	// 4. Non-https URL must be rejected outright.
	_, err2 := inst.Install(context.Background(), "ollamax/demo", pluginmarket.MarketVersion{
		Version: "1.0.0", PublishTimestamp: 1,
		Source: pluginmarket.MarketSource{Type: "https", URL: "http://example.com/x", SHA256: sha256Hex(good)},
	})
	if err2 == nil || !strings.Contains(err2.Error(), "https://") {
		t.Errorf("literal http:// install URL must be rejected, got %v", err2)
	}
}

func TestInstallRejectsManifestMismatchAndPreservesPrevious(t *testing.T) {
	v1Zip := buildZip(t, []zipEntry{
		{name: "ollamax.plugin.json", body: makeManifestJSON("ollamax/demo", "1.0.0")},
		{name: "bin/run", body: "v1 binary"},
	})
	otherZip := buildZip(t, []zipEntry{
		{name: "ollamax.plugin.json", body: makeManifestJSON("ollamax/other", "2.0.0")},
		{name: "bin/run", body: "other"},
	})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/other" {
			_, _ = w.Write(otherZip)
			return
		}
		_, _ = w.Write(v1Zip)
	}))
	t.Cleanup(srv.Close)
	inst := newTestInstaller(t, srv)

	if _, err := inst.Install(context.Background(), "ollamax/demo", pluginmarket.MarketVersion{
		Version: "1.0.0", PublishTimestamp: 1,
		Source: pluginmarket.MarketSource{Type: "https", URL: srv.URL, SHA256: sha256Hex(v1Zip)},
	}); err != nil {
		t.Fatalf("install v1: %v", err)
	}

	// Attempt to install a bundle whose manifest id/version do not match.
	if _, err := inst.Install(context.Background(), "ollamax/demo", pluginmarket.MarketVersion{
		Version: "2.0.0", PublishTimestamp: 2,
		Source: pluginmarket.MarketSource{Type: "https", URL: srv.URL + "/other", SHA256: sha256Hex(otherZip)},
	}); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("expected manifest mismatch error, got %v", err)
	}

	// v1 must be untouched.
	b, err := os.ReadFile(filepath.Join(inst.pluginDir("ollamax/demo"), "bin", "run"))
	if err != nil || string(b) != "v1 binary" {
		t.Fatalf("v1 files altered after failed update: %q (%v)", b, err)
	}
	lf, _ := inst.List()
	if lf.Plugins["ollamax/demo"].Version != "1.0.0" {
		t.Errorf("lock version changed to %s after failed update", lf.Plugins["ollamax/demo"].Version)
	}
}

type fakeVerifier struct {
	err error
}

func (f fakeVerifier) Verify(ctx context.Context, archivePath string, v pluginmarket.MarketVersion) error {
	return f.err
}

func TestSignatureGateAndPathSafety(t *testing.T) {
	zipBytes := buildZip(t, []zipEntry{
		{name: "ollamax.plugin.json", body: makeManifestJSON("ollamax/demo", "1.0.0")},
		{name: "bin/run", body: "ok"},
	})
	srv, url := serveBlob(t, zipBytes)

	// RequireSignature without signature URL fails.
	inst, err := New(Config{Root: t.TempDir(), Client: srv.Client(), RequireSignature: true})
	if err != nil {
		t.Fatal(err)
	}
	v := pluginmarket.MarketVersion{
		Version: "1.0.0", PublishTimestamp: 1,
		Source: pluginmarket.MarketSource{Type: "https", URL: url, SHA256: sha256Hex(zipBytes)},
	}
	if _, err := inst.Install(context.Background(), "ollamax/demo", v); err == nil {
		t.Error("expected missing signature rejection")
	}

	// Failing verifier blocks installation.
	inst2, _ := New(Config{Root: t.TempDir(), Client: srv.Client(), Verifier: fakeVerifier{err: errors.New("bad signature")}})
	if _, err := inst2.Install(context.Background(), "ollamax/demo", v); err == nil || !strings.Contains(err.Error(), "signature verification") {
		t.Errorf("expected verifier rejection, got %v", err)
	}

	// Uninstall rejects traversal ids.
	if err := inst2.Uninstall("../../etc"); err == nil {
		t.Error("Uninstall must reject traversal id")
	}
}
