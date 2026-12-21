//go:build windows || darwin

package ui

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// These tests exercise the real Handler() router (not a copy of the auth
// logic) to verify proxy endpoints are protected — audit 13 P1.

func newTestServer() *Server {
	return &Server{Token: "test-secret-token"}
}

func TestProxyRoutesRequireToken(t *testing.T) {
	s := newTestServer()
	h := s.Handler()

	routes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/tags"},
		{http.MethodPost, "/api/show"},
		{http.MethodPost, "/api/me"},
		{http.MethodPost, "/api/signout"},
		{http.MethodGet, "/api/experimental/model-recommendations"},
	}
	for _, rt := range routes {
		req := httptest.NewRequest(rt.method, rt.path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s without token = %d, want 403", rt.method, rt.path, rec.Code)
		}
	}
}

func TestHealthRoutesAreOpen(t *testing.T) {
	s := newTestServer()
	h := s.Handler()
	for _, path := range []string{"/api/version", "/api/status"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusForbidden {
			t.Errorf("%s should be open for health checks, got 403", path)
		}
	}
}

func TestCrossSiteOriginRejected(t *testing.T) {
	s := newTestServer()
	h := s.Handler()
	req := httptest.NewRequest(http.MethodGet, "/api/tags", nil)
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site origin = %d, want 403", rec.Code)
	}
}

func TestAllowedOriginAccepted(t *testing.T) {
	s := newTestServer()
	if !s.isAllowedOrigin("http://localhost:5173") {
		t.Error("localhost origin should be allowed")
	}
	if !s.isAllowedOrigin("http://127.0.0.1:8080") {
		t.Error("loopback IP origin should be allowed")
	}
	if s.isAllowedOrigin("https://localhost:5173") {
		t.Error("https origin should be rejected (UI serves plain http)")
	}
	if s.isAllowedOrigin("https://evil.example") {
		t.Error("foreign origin should be rejected")
	}
}
