//go:build windows || darwin

package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/ollamax/ollamax/app/version"
	"github.com/ollamax/ollamax/pluginhost"
)

// pluginHost returns the plugin host, creating a default one on first use when
// none was injected (tests inject a Host pointing at a temp directory).
func (s *Server) pluginHost() (*pluginhost.Host, error) {
	s.pluginOnce.Do(func() {
		if s.PluginHost != nil {
			s.pluginHostVal = s.PluginHost
			return
		}
		h, err := pluginhost.New(pluginhost.Config{OllamaxVersion: version.Version})
		if err != nil {
			s.pluginHostErr = err
			return
		}
		s.pluginHostVal = h
	})
	if s.pluginHostVal == nil {
		if s.pluginHostErr != nil {
			return nil, s.pluginHostErr
		}
		return nil, fmt.Errorf("plugin host is not configured")
	}
	return s.pluginHostVal, nil
}

func writePluginJSON(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(v)
}

func decodePluginRequest(w http.ResponseWriter, r *http.Request, dst any) error {
	body := http.MaxBytesReader(w, r.Body, 1<<16)
	if err := json.NewDecoder(body).Decode(dst); err != nil {
		return fmt.Errorf("invalid request body: %w", err)
	}
	return nil
}

func (s *Server) pluginCatalog(w http.ResponseWriter, r *http.Request) error {
	h, err := s.pluginHost()
	if err != nil {
		return err
	}
	refresh := r.URL.Query().Get("refresh")
	cat, err := h.Catalog(r.Context(), refresh == "1" || refresh == "true")
	if err != nil {
		return fmt.Errorf("load plugin marketplace: %w", err)
	}
	return writePluginJSON(w, cat)
}

func (s *Server) pluginInstalled(w http.ResponseWriter, r *http.Request) error {
	h, err := s.pluginHost()
	if err != nil {
		return err
	}
	list, err := h.Installed()
	if err != nil {
		return err
	}
	return writePluginJSON(w, map[string]any{"plugins": list})
}

func (s *Server) pluginInstall(w http.ResponseWriter, r *http.Request) error {
	h, err := s.pluginHost()
	if err != nil {
		return err
	}
	var req struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	if err := decodePluginRequest(w, r, &req); err != nil {
		return err
	}
	p, err := h.Install(r.Context(), req.ID, req.Version)
	if err != nil {
		return err
	}
	return writePluginJSON(w, p)
}

func (s *Server) pluginUninstall(w http.ResponseWriter, r *http.Request) error {
	h, err := s.pluginHost()
	if err != nil {
		return err
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := decodePluginRequest(w, r, &req); err != nil {
		return err
	}
	if err := h.Uninstall(req.ID); err != nil {
		return err
	}
	return writePluginJSON(w, map[string]any{"ok": true})
}

func (s *Server) pluginEnable(w http.ResponseWriter, r *http.Request) error {
	h, err := s.pluginHost()
	if err != nil {
		return err
	}
	var req struct {
		ID      string `json:"id"`
		Enabled *bool  `json:"enabled"`
	}
	if err := decodePluginRequest(w, r, &req); err != nil {
		return err
	}
	if req.Enabled == nil {
		return fmt.Errorf("enabled is required")
	}
	if err := h.SetEnabled(req.ID, *req.Enabled); err != nil {
		return err
	}
	return writePluginJSON(w, map[string]any{"id": req.ID, "enabled": *req.Enabled})
}

func (s *Server) pluginGetSettings(w http.ResponseWriter, r *http.Request) error {
	h, err := s.pluginHost()
	if err != nil {
		return err
	}
	id := r.URL.Query().Get("id")
	settings, err := h.GetSettings(id)
	if err != nil {
		return err
	}
	return writePluginJSON(w, map[string]any{"id": id, "settings": settings})
}

func (s *Server) pluginSetSettings(w http.ResponseWriter, r *http.Request) error {
	h, err := s.pluginHost()
	if err != nil {
		return err
	}
	var req struct {
		ID     string         `json:"id"`
		Values map[string]any `json:"values"`
	}
	if err := decodePluginRequest(w, r, &req); err != nil {
		return err
	}
	saved, err := h.SetSettings(req.ID, req.Values)
	if err != nil {
		return err
	}
	return writePluginJSON(w, map[string]any{"id": req.ID, "settings": saved})
}

func (s *Server) pluginRuntime(w http.ResponseWriter, r *http.Request) error {
	h, err := s.pluginHost()
	if err != nil {
		return err
	}
	plugins, err := h.Runtime()
	if err != nil {
		return err
	}
	return writePluginJSON(w, map[string]any{"plugins": plugins})
}

// servePluginAsset serves static files from installed, enabled plugins for the
// sandboxed plugin frames. It is intentionally outside the token gate: these
// files are already public (they ship inside publicly downloadable plugin
// packs) and opaque-origin sandboxed frames cannot carry the UI cookie. Only
// installed + enabled plugins can be read and paths stay inside the plugin
// directory (pluginhost.Asset enforces both).
func (s *Server) servePluginAsset(w http.ResponseWriter, r *http.Request) {
	h, err := s.pluginHost()
	if err != nil {
		http.Error(w, "plugin host unavailable", http.StatusServiceUnavailable)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, pluginhost.AssetPrefix)
	id, rel, ok := h.ResolveAssetPath(rest)
	if !ok {
		http.NotFound(w, r)
		return
	}
	data, ctype, err := h.Asset(id, rel)
	if err != nil {
		http.Error(w, "plugin asset not available", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	// Plugin surfaces are untrusted same-host documents: scripts/styles may be
	// inline (they ship inside the pack), but no network access and no
	// top-level navigation from inside the frame.
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; media-src 'self'; connect-src 'none'; object-src 'none'; base-uri 'self'; frame-ancestors 'self'")
	_, _ = w.Write(data)
}
