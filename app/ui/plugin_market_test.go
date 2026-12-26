//go:build windows || darwin

package ui

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ollamax/ollamax/pluginhost"
)

const uiTestManifest = `{
  "id": "ollamax/ui-demo",
  "name": "UI Demo",
  "version": "1.0.0",
  "capabilities": ["ui"],
  "entry": "bin/run",
  "engines": {"ollamax": "*"},
  "contributes": {
    "settings": [{"id": "panel", "title": {"en": "UI Demo Panel"}, "entry": "ui/panel.html"}],
    "ui": {"pages": [{"id": "home", "title": {"en": "Home"}, "entry": "ui/home.html"}]}
  }
}`

func buildUIPluginZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"ollamax.plugin.json": uiTestManifest,
		"bin/run":             "ok",
		"ui/panel.html":       "<html><body><p>panel-body</p></body></html>",
		"ui/home.html":        "<html><body><p>home-body</p></body></html>",
	} {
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

func newPluginMarketServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	blob := buildUIPluginZip(t)
	sum := sha256.Sum256(blob)
	sha := hex.EncodeToString(sum[:])

	var market *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"format":1,"title":{"en":"UI Test Market"},"plugins":[{"name":"ollamax/ui-demo","title":"UI Demo","versions":[{"version":"1.0.0","publishTimestamp":1700000000,"source":{"type":"https","url":"%s/packages/ui-demo.zip","sha256":"%s"}}]}]}`,
			market.URL, sha)
	})
	mux.HandleFunc("/packages/ui-demo.zip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(blob)
	})
	market = httptest.NewTLSServer(mux)
	t.Cleanup(market.Close)

	h, err := pluginhost.New(pluginhost.Config{
		Root:           t.TempDir(),
		OllamaxVersion: "0.0.0.1-beta3",
		MarketURL:      market.URL + "/index.json",
		Client:         market.Client(),
		CatalogTTL:     time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &Server{Token: "test-token", PluginHost: h}, market
}

func doUIRequest(t *testing.T, s *Server, method, path, body string, withToken bool) *httptest.ResponseRecorder {
	t.Helper()
	var rdr *strings.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	} else {
		rdr = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, rdr)
	if withToken {
		req.AddCookie(&http.Cookie{Name: "token", Value: "test-token"})
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	return rr
}

func TestPluginMarketRoutesEndToEnd(t *testing.T) {
	s, _ := newPluginMarketServer(t)

	// Token gate still applies to the JSON API.
	if rr := doUIRequest(t, s, http.MethodGet, "/api/v1/plugin-market/catalog", "", false); rr.Code != http.StatusForbidden {
		t.Fatalf("catalog without token = %d, want 403", rr.Code)
	}

	rr := doUIRequest(t, s, http.MethodGet, "/api/v1/plugin-market/catalog", "", true)
	if rr.Code != http.StatusOK {
		t.Fatalf("catalog = %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "ollamax/ui-demo") {
		t.Fatalf("catalog body missing plugin: %s", rr.Body.String())
	}

	rr = doUIRequest(t, s, http.MethodPost, "/api/v1/plugin-market/install", `{"id":"ollamax/ui-demo"}`, true)
	if rr.Code != http.StatusOK {
		t.Fatalf("install = %d: %s", rr.Code, rr.Body.String())
	}
	var installed pluginhost.InstalledPlugin
	if err := json.Unmarshal(rr.Body.Bytes(), &installed); err != nil {
		t.Fatalf("decode install response: %v", err)
	}
	if !installed.Enabled || installed.ID != "ollamax/ui-demo" {
		t.Fatalf("unexpected install response: %+v", installed)
	}

	// Runtime lists enabled plugins with contributes + asset base.
	rr = doUIRequest(t, s, http.MethodGet, "/api/v1/plugin-market/runtime", "", true)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "/api/v1/plugin-market/asset/ollamax/ui-demo/") {
		t.Fatalf("runtime = %d: %s", rr.Code, rr.Body.String())
	}

	// Settings round-trip.
	rr = doUIRequest(t, s, http.MethodPut, "/api/v1/plugin-market/settings", `{"id":"ollamax/ui-demo","values":{"accent":"amber"}}`, true)
	if rr.Code != http.StatusOK {
		t.Fatalf("put settings = %d: %s", rr.Code, rr.Body.String())
	}
	rr = doUIRequest(t, s, http.MethodGet, "/api/v1/plugin-market/settings?id=ollamax/ui-demo", "", true)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "amber") {
		t.Fatalf("get settings = %d: %s", rr.Code, rr.Body.String())
	}

	// Assets are served without a token (sandboxed frames cannot carry it),
	// with a plugin-safe CSP that allows being framed by the app itself.
	rr = doUIRequest(t, s, http.MethodGet, "/api/v1/plugin-market/asset/ollamax/ui-demo/ui/panel.html", "", false)
	if rr.Code != http.StatusOK {
		t.Fatalf("asset = %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "panel-body") {
		t.Fatalf("asset body = %q", rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("asset content-type = %q", ct)
	}
	if csp := rr.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'self'") {
		t.Fatalf("asset CSP = %q", csp)
	}

	// Traversal attempts must not yield the state file.
	rr = doUIRequest(t, s, http.MethodGet, "/api/v1/plugin-market/asset/ollamax/ui-demo/%2e%2e/%2e%2e/plugins.state.json", "", false)
	if rr.Code == http.StatusOK {
		t.Fatalf("traversal asset must not be served: %s", rr.Body.String())
	}

	// Disable hides runtime entries and assets.
	rr = doUIRequest(t, s, http.MethodPost, "/api/v1/plugin-market/enable", `{"id":"ollamax/ui-demo","enabled":false}`, true)
	if rr.Code != http.StatusOK {
		t.Fatalf("disable = %d: %s", rr.Code, rr.Body.String())
	}
	rr = doUIRequest(t, s, http.MethodGet, "/api/v1/plugin-market/asset/ollamax/ui-demo/ui/panel.html", "", false)
	if rr.Code == http.StatusOK {
		t.Fatal("disabled plugin asset should not be served")
	}
	rr = doUIRequest(t, s, http.MethodGet, "/api/v1/plugin-market/runtime", "", true)
	if strings.Contains(rr.Body.String(), "ollamax/ui-demo") {
		t.Fatalf("disabled plugin still in runtime: %s", rr.Body.String())
	}

	// Uninstall removes it from the installed list.
	rr = doUIRequest(t, s, http.MethodPost, "/api/v1/plugin-market/uninstall", `{"id":"ollamax/ui-demo"}`, true)
	if rr.Code != http.StatusOK {
		t.Fatalf("uninstall = %d: %s", rr.Code, rr.Body.String())
	}
	rr = doUIRequest(t, s, http.MethodGet, "/api/v1/plugin-market/installed", "", true)
	var listing struct {
		Plugins []pluginhost.InstalledPlugin `json:"plugins"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listing); err != nil {
		t.Fatalf("decode installed: %v", err)
	}
	if len(listing.Plugins) != 0 {
		t.Fatalf("installed after uninstall = %+v", listing.Plugins)
	}
	_ = context.Background()
}
