package pluginhost

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const demoManifest = `{
  "id": "ollamax/demo",
  "name": "Demo UI",
  "version": "1.0.0",
  "description": "Demo plugin with UI contributions",
  "capabilities": ["tool", "ui"],
  "entry": "bin/run",
  "engines": {"ollamax": "*"},
  "contributes": {
    "ui": {
      "pages": [{"id": "demo", "title": {"en": "Demo", "zh": "演示"}, "icon": "P", "entry": "ui/page.html"}],
      "styles": [{"id": "theme", "path": "styles/theme.css"}]
    },
    "settings": [{"id": "general", "title": {"en": "Demo Settings"}, "entry": "ui/settings.html"}]
  }
}`

func buildZipBytes(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type fakeMarket struct {
	srv     *httptest.Server
	hits    atomic.Int32
	bundle  []byte
	sha     string
	engines atomic.Value // string
	broken  atomic.Bool
}

func newFakeMarket(t *testing.T) *fakeMarket {
	t.Helper()
	fm := &fakeMarket{}
	fm.engines.Store("")
	blob := buildZipBytes(t, map[string]string{
		"ollamax.plugin.json": demoManifest,
		"bin/run":             "#!/bin/sh\necho ok\n",
		"ui/page.html":        "<!doctype html><html><body><h1>Demo</h1></body></html>",
		"ui/settings.html":    "<!doctype html><html><body><p>settings</p></body></html>",
		"styles/theme.css":    ":root { --accent: #e8a654; }",
	})
	sum := sha256.Sum256(blob)
	fm.bundle = blob
	fm.sha = hex.EncodeToString(sum[:])

	mux := http.NewServeMux()
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
		fm.hits.Add(1)
		if fm.broken.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		engines := ""
		if v, _ := fm.engines.Load().(string); v != "" {
			engines = fmt.Sprintf(`,"engines":{"ollamax":%q}`, v)
		}
		fmt.Fprintf(w, `{"format":1,"title":{"en":"Test Market"},"plugins":[{"name":"ollamax/demo","title":"Demo UI","description":"demo","versions":[{"version":"1.0.0","publishTimestamp":1700000000,"source":{"type":"https","url":"%s/packages/demo-1.0.0.zip","sha256":"%s"}%s}]}]}`,
			fm.srv.URL, fm.sha, engines)
	})
	mux.HandleFunc("/packages/demo-1.0.0.zip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(fm.bundle)
	})
	fm.srv = httptest.NewTLSServer(mux)
	t.Cleanup(fm.srv.Close)
	return fm
}

func newTestHost(t *testing.T, fm *fakeMarket) (*Host, string) {
	t.Helper()
	root := t.TempDir()
	h, err := New(Config{
		Root:           root,
		OllamaxVersion: "0.0.0.1-beta3",
		MarketURL:      fm.srv.URL + "/index.json",
		Client:         fm.srv.Client(),
		CatalogTTL:     time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	return h, root
}

func TestCatalogCachesAndFallsBackToStale(t *testing.T) {
	fm := newFakeMarket(t)
	h, _ := newTestHost(t, fm)
	ctx := context.Background()

	cat, err := h.Catalog(ctx, false)
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	if len(cat.Index.Plugins) != 1 || cat.Stale {
		t.Fatalf("unexpected catalog: %+v", cat)
	}
	if _, err := h.Catalog(ctx, false); err != nil {
		t.Fatal(err)
	}
	if got := fm.hits.Load(); got != 1 {
		t.Fatalf("marketplace fetched %d times, want 1 (cached)", got)
	}
	if _, err := h.Catalog(ctx, true); err != nil {
		t.Fatal(err)
	}
	if got := fm.hits.Load(); got != 2 {
		t.Fatalf("refresh did not refetch: hits=%d", got)
	}

	fm.broken.Store(true)
	stale, err := h.Catalog(ctx, true)
	if err != nil {
		t.Fatalf("stale fallback should not error: %v", err)
	}
	if !stale.Stale || len(stale.Index.Plugins) != 1 {
		t.Fatalf("expected stale catalog, got %+v", stale)
	}
}

func TestInstallRuntimeSettingsUninstall(t *testing.T) {
	fm := newFakeMarket(t)
	h, root := newTestHost(t, fm)
	ctx := context.Background()

	p, err := h.Install(ctx, "ollamax/demo", "")
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if !p.Enabled || p.Version != "1.0.0" || p.Manifest == nil || p.Manifest.Contributes == nil {
		t.Fatalf("unexpected installed plugin: %+v", p)
	}

	list, err := h.Installed()
	if err != nil || len(list) != 1 {
		t.Fatalf("Installed = %v, %v", list, err)
	}
	rt, err := h.Runtime()
	if err != nil || len(rt) != 1 || rt[0].AssetBase != AssetPrefix+"ollamax/demo/" {
		t.Fatalf("Runtime = %+v, %v", rt, err)
	}

	settings, err := h.GetSettings("ollamax/demo")
	if err != nil || len(settings) != 0 {
		t.Fatalf("default settings = %v, %v", settings, err)
	}
	if _, err := h.SetSettings("ollamax/demo", map[string]any{"theme": "dark", "compact": true}); err != nil {
		t.Fatalf("SetSettings: %v", err)
	}
	// A new Host on the same root must see the persisted settings.
	h2, err := New(Config{Root: root, Client: fm.srv.Client(), MarketURL: fm.srv.URL + "/index.json"})
	if err != nil {
		t.Fatal(err)
	}
	list2, err := h2.Installed()
	if err != nil || len(list2) != 1 || list2[0].Settings["theme"] != "dark" {
		t.Fatalf("persisted settings missing: %+v, %v", list2, err)
	}

	data, ctype, err := h.Asset("ollamax/demo", "ui/page.html")
	if err != nil || !strings.HasPrefix(ctype, "text/html") || !strings.Contains(string(data), "<h1>Demo</h1>") {
		t.Fatalf("Asset = %q, %q, %v", data, ctype, err)
	}
	for _, bad := range []string{"../plugins.state.json", "ui/../../escape", "/etc/passwd", `ui\page.html`, ""} {
		if _, _, err := h.Asset("ollamax/demo", bad); err == nil {
			t.Fatalf("asset path %q should be rejected", bad)
		}
	}

	if err := h.SetEnabled("ollamax/demo", false); err != nil {
		t.Fatal(err)
	}
	if rt, _ := h.Runtime(); len(rt) != 0 {
		t.Fatalf("disabled plugin still in runtime: %+v", rt)
	}
	if _, _, err := h.Asset("ollamax/demo", "ui/page.html"); err == nil {
		t.Fatal("disabled plugin assets must not be served")
	}
	if err := h.SetEnabled("ollamax/demo", true); err != nil {
		t.Fatal(err)
	}
	if rt, _ := h.Runtime(); len(rt) != 1 {
		t.Fatalf("re-enabled plugin missing from runtime: %+v", rt)
	}

	if _, err := h.SetSettings("ollamax/demo", map[string]any{"blob": strings.Repeat("x", MaxSettingsBytes+1)}); err == nil {
		t.Fatal("oversize settings should fail")
	}

	if err := h.Uninstall("ollamax/demo"); err != nil {
		t.Fatal(err)
	}
	if list, _ := h.Installed(); len(list) != 0 {
		t.Fatalf("plugin still installed: %+v", list)
	}
	if err := h.SetEnabled("ollamax/demo", true); err == nil {
		t.Fatal("enabling an uninstalled plugin should fail")
	}
	if st, err := h.GetSettings("ollamax/demo"); err != nil || len(st) != 0 {
		t.Fatalf("settings after uninstall = %v, %v", st, err)
	}
}

func TestInstallErrors(t *testing.T) {
	fm := newFakeMarket(t)
	h, _ := newTestHost(t, fm)
	ctx := context.Background()
	if _, err := h.Install(ctx, "ollamax/unknown", ""); err == nil {
		t.Fatal("unknown plugin should fail")
	}
	if _, err := h.Install(ctx, "ollamax/demo", "9.9.9"); err == nil {
		t.Fatal("unknown version should fail")
	}
	if _, err := h.Install(ctx, "../evil", ""); err == nil {
		t.Fatal("invalid id should fail")
	}
}

func TestInstallRejectsIncompatibleEngine(t *testing.T) {
	fm := newFakeMarket(t)
	fm.engines.Store(">=99.0.0")
	h, _ := newTestHost(t, fm)
	if _, err := h.Install(context.Background(), "ollamax/demo", ""); err == nil {
		t.Fatal("expected engine compatibility error")
	}
}

func TestResolveAssetPath(t *testing.T) {
	fm := newFakeMarket(t)
	h, _ := newTestHost(t, fm)
	if _, err := h.Install(context.Background(), "ollamax/demo", ""); err != nil {
		t.Fatal(err)
	}
	id, rel, ok := h.ResolveAssetPath("ollamax/demo/ui/page.html")
	if !ok || id != "ollamax/demo" || rel != "ui/page.html" {
		t.Fatalf("resolved id=%q rel=%q ok=%v", id, rel, ok)
	}
	if _, _, ok := h.ResolveAssetPath("other/thing/x.js"); ok {
		t.Fatal("unknown plugin prefix must not resolve")
	}
}
