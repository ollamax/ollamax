package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAPIKeyAuthMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name       string
		envKey     string
		remoteAddr string
		method     string
		headers    map[string]string
		wantStatus int
	}{
		{"no key configured, public allowed", "", "192.168.1.50:5000", http.MethodPost, nil, http.StatusOK},
		{"loopback direct exempt", "sk-" + "secret123", "127.0.0.1:4000", http.MethodPost, nil, http.StatusOK},
		{"loopback with X-Forwarded-For not exempt", "sk-" + "secret123", "127.0.0.1:4000", http.MethodPost, map[string]string{"X-Forwarded-For": "203.0.113.5"}, http.StatusUnauthorized},
		{"loopback with X-Forwarded-For and key accepted", "sk-" + "secret123", "127.0.0.1:4000", http.MethodPost, map[string]string{"X-Forwarded-For": "203.0.113.5", "Authorization": "Bearer sk-secret123"}, http.StatusOK},
		{"loopback IPv6 exempt", "sk-" + "secret123", "[::1]:4000", http.MethodPost, nil, http.StatusOK},
		{"LAN missing key rejected", "sk-" + "secret123", "192.168.1.50:5000", http.MethodPost, nil, http.StatusUnauthorized},
		{"LAN wrong key rejected", "sk-" + "secret123", "192.168.1.50:5000", http.MethodPost, map[string]string{"Authorization": "Bearer wrong-key"}, http.StatusUnauthorized},
		{"LAN bearer accepted", "sk-" + "secret123", "192.168.1.50:5000", http.MethodPost, map[string]string{"Authorization": "Bearer sk-secret123"}, http.StatusOK},
		{"LAN x-api-key accepted", "sk-" + "secret123", "192.168.1.50:5000", http.MethodPost, map[string]string{"x-api-key": "sk-" + "secret123"}, http.StatusOK},
		{"OPTIONS preflight exempt", "sk-" + "secret123", "192.168.1.50:5000", http.MethodOptions, nil, http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OLLAMAX_API_KEY", tc.envKey)
			r := gin.New()
			r.Use(apiKeyAuthMiddleware())
			r.Any("/api/test", func(c *gin.Context) { c.Status(http.StatusOK) })

			req := httptest.NewRequest(tc.method, "/api/test", nil)
			req.RemoteAddr = tc.remoteAddr
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", w.Code, tc.wantStatus)
			}
		})
	}

	t.Run("strict mode requires key on loopback", func(t *testing.T) {
		t.Setenv("OLLAMAX_API_KEY", "sk-secret123")
		t.Setenv("OLLAMAX_API_KEY_STRICT", "1")
		r := gin.New()
		r.Use(apiKeyAuthMiddleware())
		r.Any("/api/test", func(c *gin.Context) { c.Status(http.StatusOK) })
		req := httptest.NewRequest(http.MethodPost, "/api/test", nil)
		req.RemoteAddr = "127.0.0.1:4000"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want %d", w.Code, http.StatusUnauthorized)
		}
	})
}
