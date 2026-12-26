package pluginmarket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testIndexJSON() string {
	return `{
		"format": 1,
		"title": {"en": "Ollamax Marketplace", "zh": "Ollamax 插件商城"},
		"plugins": [
			{
				"name": "ollamax/demo",
				"title": "Demo",
				"versions": [
					{
						"version": "1.0.0",
						"publishTimestamp": 1700000000,
						"source": {
							"type": "https",
							"url": "https://example.test/packages/demo-1.0.0.7z",
							"sha256": "` + strings.Repeat("a", 64) + `"
						}
					}
				]
			}
		]
	}`
}

func TestFetchIndexValid(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(testIndexJSON()))
	}))
	defer srv.Close()

	idx, err := FetchIndex(context.Background(), srv.Client(), srv.URL+"/index.json")
	if err != nil {
		t.Fatalf("FetchIndex: %v", err)
	}
	if len(idx.Plugins) != 1 || idx.Plugins[0].Name != "ollamax/demo" {
		t.Fatalf("unexpected index: %+v", idx)
	}
}

func TestFetchIndexRejectsNonHTTPS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(testIndexJSON()))
	}))
	defer srv.Close()

	if _, err := FetchIndex(context.Background(), srv.Client(), srv.URL+"/index.json"); err == nil {
		t.Fatal("expected error for http:// index URL")
	}
}

func TestFetchIndexHTTPError(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	if _, err := FetchIndex(context.Background(), srv.Client(), srv.URL+"/index.json"); err == nil {
		t.Fatal("expected error for 404 index")
	}
}

func TestFetchIndexRejectsInvalidIndex(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"format": 2}`))
	}))
	defer srv.Close()

	if _, err := FetchIndex(context.Background(), srv.Client(), srv.URL+"/index.json"); err == nil {
		t.Fatal("expected validation error for invalid index")
	}
}
