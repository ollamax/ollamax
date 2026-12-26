//go:build windows || darwin

package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/ollamax/ollamax/hfhub"
)

func (s *Server) hfManager() *hfhub.Manager {
	if s.HFDownloads != nil {
		return s.HFDownloads
	}
	return hfhub.DefaultManager
}

func writeHFError(w http.ResponseWriter, status int, msg string) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(map[string]any{"error": msg})
}

func decodeHFRequest(w http.ResponseWriter, r *http.Request, dst any) error {
	body := http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(body).Decode(dst); err != nil {
		return fmt.Errorf("invalid request body: %w", err)
	}
	return nil
}

// resolveHFMirror picks the requested mirror or probes all mirrors and returns
// the best working one.
func resolveHFMirror(ctx context.Context, mirrorID string, repo hfhub.Repo) (hfhub.Mirror, error) {
	if strings.TrimSpace(mirrorID) != "" {
		if m, ok := hfhub.MirrorByID(mirrorID); ok {
			return m, nil
		}
		return hfhub.Mirror{}, fmt.Errorf("unknown mirror %q", mirrorID)
	}
	checks := hfhub.ProbeAll(ctx, repo)
	for i := range checks {
		if checks[i].OK {
			best := checks[i]
			for _, c := range checks {
				if !c.OK {
					continue
				}
				if (c.SpeedBps > 0) != (best.SpeedBps > 0) {
					if c.SpeedBps > 0 {
						best = c
					}
					continue
				}
				if c.SpeedBps > best.SpeedBps || (c.SpeedBps == best.SpeedBps && c.LatencyMS < best.LatencyMS) {
					best = c
				}
			}
			return best.Mirror, nil
		}
	}
	return hfhub.Mirror{}, errors.New("所有镜像均无法访问该仓库，请检查链接或网络")
}

// hfResolve handles POST /api/v1/hf/resolve: parse a HF link, probe mirrors
// and suggest the best working mirror link.
func (s *Server) hfResolve(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		URL string `json:"url"`
	}
	if err := decodeHFRequest(w, r, &req); err != nil {
		return err
	}
	res, err := hfhub.Resolve(r.Context(), req.URL)
	if err != nil {
		return writeHFError(w, http.StatusBadRequest, err.Error())
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(res)
}

// hfFiles handles POST /api/v1/hf/files: list repository files through the
// chosen (or best) mirror.
func (s *Server) hfFiles(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		URL    string `json:"url"`
		Mirror string `json:"mirror"`
	}
	if err := decodeHFRequest(w, r, &req); err != nil {
		return err
	}
	repo, err := hfhub.ParseURL(req.URL)
	if err != nil {
		return writeHFError(w, http.StatusBadRequest, err.Error())
	}
	mirror, err := resolveHFMirror(r.Context(), req.Mirror, repo)
	if err != nil {
		return writeHFError(w, http.StatusBadGateway, err.Error())
	}
	files, err := hfhub.ListFiles(r.Context(), mirror.BaseURL, repo, repo.RevisionOrMain())
	if err != nil {
		return writeHFError(w, http.StatusBadGateway, err.Error())
	}
	var total int64
	for _, f := range files {
		total += f.Size
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(map[string]any{
		"repo":       repo.FullName(),
		"revision":   repo.RevisionOrMain(),
		"repoUrl":    hfhub.RepoPageURL(mirror.BaseURL, repo),
		"mirror":     mirror,
		"files":      files,
		"totalSize":  total,
		"ggufFiles":  hfhub.GGUFPaths(files),
		"sourceLink": "https://huggingface.co/" + repo.FullName(),
	})
}

// hfStartDownload handles POST /api/v1/hf/downloads.
func (s *Server) hfStartDownload(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		URL         string   `json:"url"`
		Mirror      string   `json:"mirror"`
		Files       []string `json:"files"`
		Connections int      `json:"connections"`
	}
	if err := decodeHFRequest(w, r, &req); err != nil {
		return err
	}
	repo, err := hfhub.ParseURL(req.URL)
	if err != nil {
		return writeHFError(w, http.StatusBadRequest, err.Error())
	}
	if len(req.Files) == 0 {
		return writeHFError(w, http.StatusBadRequest, "请选择要下载的文件")
	}
	mirror, err := resolveHFMirror(r.Context(), req.Mirror, repo)
	if err != nil {
		return writeHFError(w, http.StatusBadGateway, err.Error())
	}
	all, err := hfhub.ListFiles(r.Context(), mirror.BaseURL, repo, repo.RevisionOrMain())
	if err != nil {
		return writeHFError(w, http.StatusBadGateway, err.Error())
	}
	selected, err := hfhub.SelectFiles(all, req.Files)
	if err != nil {
		return writeHFError(w, http.StatusBadRequest, err.Error())
	}
	job, err := s.hfManager().Start(hfhub.StartRequest{
		Repo:        repo,
		Mirror:      mirror,
		Revision:    repo.RevisionOrMain(),
		Files:       selected,
		DestRoot:    hfhub.DefaultDownloadsDir(),
		Connections: req.Connections,
	})
	if err != nil {
		return writeHFError(w, http.StatusBadRequest, err.Error())
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(job)
}

func (s *Server) hfListDownloads(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(map[string]any{"jobs": s.hfManager().List()})
}

func (s *Server) hfGetDownload(w http.ResponseWriter, r *http.Request) error {
	job, ok := s.hfManager().Get(r.PathValue("id"))
	if !ok {
		return writeHFError(w, http.StatusNotFound, "download job not found")
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(job)
}

func (s *Server) hfPauseDownload(w http.ResponseWriter, r *http.Request) error {
	job, ok := s.hfManager().Pause(r.PathValue("id"))
	if !ok {
		return writeHFError(w, http.StatusNotFound, "download job not found")
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(job)
}

func (s *Server) hfResumeDownload(w http.ResponseWriter, r *http.Request) error {
	job, ok := s.hfManager().Resume(r.PathValue("id"))
	if !ok {
		return writeHFError(w, http.StatusNotFound, "download job not found")
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(job)
}

// hfImportDownload handles POST /api/v1/hf/downloads/{id}/import: register a
// downloaded GGUF file as a local model.
func (s *Server) hfImportDownload(w http.ResponseWriter, r *http.Request) error {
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
	mgr := s.hfManager()
	job, ok := mgr.Get(r.PathValue("id"))
	if !ok {
		return writeHFError(w, http.StatusNotFound, "download job not found")
	}
	if job.Status != hfhub.StatusDone {
		return writeHFError(w, http.StatusConflict, "download job is not finished")
	}
	if !strings.EqualFold(filepath.Ext(req.Path), ".gguf") {
		return writeHFError(w, http.StatusBadRequest, "only .gguf files can be imported")
	}
	clean := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(req.Path, `\`, "/")))
	if filepath.IsAbs(clean) || clean == "." || strings.HasPrefix(clean, "..") {
		return writeHFError(w, http.StatusBadRequest, "invalid file path")
	}
	target := filepath.Join(job.DestDir, clean)
	rel, err := filepath.Rel(job.DestDir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return writeHFError(w, http.StatusBadRequest, "invalid file path")
	}
	st, err := os.Stat(target)
	if err != nil || !st.Mode().IsRegular() {
		return writeHFError(w, http.StatusNotFound, "downloaded file not found")
	}
	resp, err := s.createGGUFFromFile(r.Context(), target, req.Author, req.Name, req.Tag, req.License, req.Replace)
	if err != nil {
		if handled, werr := writeImportError(w, err); handled {
			return werr
		}
		return err
	}
	return writeImportJSON(w, http.StatusOK, map[string]any{
		"model":    resp.Model,
		"digest":   resp.Digest,
		"size":     resp.Size,
		"replaced": resp.Replaced,
	})
}
