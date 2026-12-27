//go:build windows || darwin

package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/ollamax/ollamax/converter"
	"github.com/ollamax/ollamax/hfhub"
)

func (s *Server) converterManager() *converter.Manager {
	if s.Converter != nil {
		return s.Converter
	}
	return converter.DefaultManager
}

// converterStatus handles GET /api/v1/converter/status.
func (s *Server) converterStatus(w http.ResponseWriter, r *http.Request) error {
	refresh := r.URL.Query().Get("refresh")
	env := converter.Detect(r.Context(), refresh == "1" || refresh == "true")
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(env)
}

// converterInspect handles POST /api/v1/converter/inspect.
func (s *Server) converterInspect(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Input string `json:"input"`
	}
	if err := decodeHFRequest(w, r, &req); err != nil {
		return err
	}
	res, err := converter.Inspect(req.Input)
	if err != nil {
		return writeHFError(w, http.StatusBadRequest, err.Error())
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(res)
}

func (s *Server) converterListJobs(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(map[string]any{"jobs": s.converterManager().List()})
}

// converterStartJob handles POST /api/v1/converter/jobs.
func (s *Server) converterStartJob(w http.ResponseWriter, r *http.Request) error {
	var req converter.StartOptions
	if err := decodeHFRequest(w, r, &req); err != nil {
		return err
	}
	if strings.TrimSpace(req.OutputDir) == "" {
		req.OutputDir = ConverterOutputDir()
	}
	job, err := s.converterManager().Start(req)
	if err != nil {
		return writeHFError(w, http.StatusBadRequest, err.Error())
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(job)
}

func (s *Server) converterGetJob(w http.ResponseWriter, r *http.Request) error {
	job, ok := s.converterManager().Get(r.PathValue("id"))
	if !ok {
		return writeHFError(w, http.StatusNotFound, "conversion job not found")
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(job)
}

func (s *Server) converterCancelJob(w http.ResponseWriter, r *http.Request) error {
	job, ok := s.converterManager().Cancel(r.PathValue("id"))
	if !ok {
		return writeHFError(w, http.StatusNotFound, "conversion job not found")
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(job)
}

// pathWithinRoot reports whether path resolves inside root.
func pathWithinRoot(path, root string) bool {
	if root == "" {
		return false
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	if eval, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = eval
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	if eval, err := filepath.EvalSymlinks(absPath); err == nil {
		absPath = eval
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// importLocalGGUF handles POST /api/v1/models/import-local: import a GGUF file
// produced by the converter or downloaded through the HF mirror page, without
// re-uploading its bytes over HTTP. Only files inside the managed conversion
// output directory or HF downloads directory are accepted.
func (s *Server) importLocalGGUF(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Path    string `json:"path"`
		Author  string `json:"author"`
		Name    string `json:"name"`
		Tag     string `json:"tag"`
		License string `json:"license"`
		Replace bool   `json:"replace"`
	}
	if err := decodeHFRequest(w, r, &req); err != nil {
		return err
	}
	raw := strings.TrimSpace(strings.Trim(req.Path, `"`))
	if raw == "" {
		return writeHFError(w, http.StatusBadRequest, "missing file path")
	}
	if !strings.EqualFold(filepath.Ext(raw), ".gguf") {
		return writeHFError(w, http.StatusBadRequest, "only .gguf files can be imported")
	}
	allowed := pathWithinRoot(raw, ConverterOutputDir()) ||
		pathWithinRoot(raw, HFDownloadsDir()) ||
		pathWithinRoot(raw, converter.ConversionsDir()) ||
		pathWithinRoot(raw, hfhub.DefaultDownloadsDir())
	if !allowed {
		return writeHFError(w, http.StatusForbidden, "只能导入 Ollamax 转换输出或 HF 下载目录中的 GGUF 文件")
	}
	st, err := os.Stat(raw)
	if err != nil || !st.Mode().IsRegular() {
		return writeHFError(w, http.StatusNotFound, "file not found")
	}
	resp, err := s.createGGUFFromFile(r.Context(), raw, req.Author, req.Name, req.Tag, req.License, req.Replace)
	if err != nil {
		if handled, werr := writeImportError(w, err); handled {
			return werr
		}
		return fmt.Errorf("import model: %w", err)
	}
	return writeImportJSON(w, http.StatusOK, map[string]any{
		"model":    resp.Model,
		"digest":   resp.Digest,
		"size":     resp.Size,
		"replaced": resp.Replaced,
	})
}
