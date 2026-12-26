//go:build windows || darwin

package ui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ollamax/ollamax/hfhub"
)

func ggufBytes(extra string) []byte {
	return append([]byte("GGUF"), []byte(extra)...)
}

func newFakeHFMirror(t *testing.T) (*httptest.Server, map[string][]byte) {
	t.Helper()
	payloads := map[string][]byte{
		"model.gguf": ggufBytes("fake-model-weights"),
		"README.md":  []byte("# demo model"),
	}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/api/models/tester/repo", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"tester/repo"}`))
	})
	mux.HandleFunc("/api/models/tester/repo/tree/main", func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.Header.Get("User-Agent"), "") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		sum := sha256.Sum256(payloads["model.gguf"])
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"type": "file", "path": "README.md", "size": len(payloads["README.md"]), "oid": "abc"},
			{"type": "file", "path": "model.gguf", "size": len(payloads["model.gguf"]), "oid": "def",
				"lfs": map[string]any{"oid": hex.EncodeToString(sum[:]), "size": len(payloads["model.gguf"]), "pointerSize": 135}},
		})
	})
	mux.HandleFunc("/tester/repo/resolve/main/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/tester/repo/resolve/main/")
		data, ok := payloads[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, name, time.Unix(1700000000, 0), bytes.NewReader(data))
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, payloads
}

func hfRequest(t *testing.T, s *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "token", Value: "test-token"})
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	return rr
}

func TestHFRoutesResolveFilesDownloadAndImport(t *testing.T) {
	mirror, payloads := newFakeHFMirror(t)
	fake := newFakeOllama(t)
	t.Setenv("OLLAMAX_HOST", fake.srv.URL)
	t.Setenv("OLLAMAX_HF_MIRRORS", "test="+mirror.URL)
	downloads := t.TempDir()
	t.Setenv("OLLAMAX_HF_DOWNLOADS", downloads)

	s := &Server{Token: "test-token", HFDownloads: hfhub.NewManager()}
	link := "https://huggingface.co/tester/repo"

	// 1. Resolve suggests the only working mirror with a usable link.
	rr := hfRequest(t, s, http.MethodPost, "/api/v1/hf/resolve", map[string]string{"url": link})
	if rr.Code != http.StatusOK {
		t.Fatalf("resolve status = %d body=%s", rr.Code, rr.Body.String())
	}
	var res hfhub.Resolution
	if err := json.Unmarshal(rr.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Suggested == nil || res.Suggested.Mirror.ID != "test" || res.Suggested.RepoURL != mirror.URL+"/tester/repo" {
		t.Fatalf("unexpected resolution: %+v", res)
	}
	if res.Suggested.FileCount != 2 || res.Suggested.TotalSize != int64(len(payloads["model.gguf"])+len(payloads["README.md"])) {
		t.Errorf("file metadata = %+v", res.Suggested)
	}

	// 2. List files.
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/hf/files", map[string]string{"url": link})
	if rr.Code != http.StatusOK {
		t.Fatalf("files status = %d body=%s", rr.Code, rr.Body.String())
	}
	var filesResp struct {
		Files     []hfhub.File `json:"files"`
		GGUFFiles []string     `json:"ggufFiles"`
		Mirror    hfhub.Mirror `json:"mirror"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &filesResp); err != nil {
		t.Fatal(err)
	}
	if len(filesResp.Files) != 2 || filesResp.Mirror.ID != "test" {
		t.Fatalf("files response = %+v", filesResp)
	}
	if len(filesResp.GGUFFiles) != 1 || filesResp.GGUFFiles[0] != "model.gguf" {
		t.Errorf("ggufFiles = %v", filesResp.GGUFFiles)
	}

	// 3. Start a download and wait for completion.
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/hf/downloads", map[string]any{
		"url": link, "mirror": "test", "files": []string{"model.gguf"},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("start download status = %d body=%s", rr.Code, rr.Body.String())
	}
	var job hfhub.Job
	if err := json.Unmarshal(rr.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for job.Status != hfhub.StatusDone && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		rr = hfRequest(t, s, http.MethodGet, "/api/v1/hf/downloads/"+job.ID, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("get job status = %d", rr.Code)
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &job); err != nil {
			t.Fatal(err)
		}
	}
	if job.Status != hfhub.StatusDone {
		t.Fatalf("job did not finish: %+v", job)
	}
	expectedPath := filepath.Join(downloads, "tester__repo", "model.gguf")
	if job.DestDir != filepath.Join(downloads, "tester__repo") {
		t.Errorf("destDir = %q", job.DestDir)
	}
	if _, err := os.Stat(expectedPath); err != nil {
		t.Fatalf("downloaded file missing: %v", err)
	}

	// 4. Import the downloaded GGUF as a model.
	importBody := map[string]any{"path": "model.gguf", "author": "tester", "name": "model", "tag": "q4_k_m"}
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/hf/downloads/"+job.ID+"/import", importBody)
	if rr.Code != http.StatusOK {
		t.Fatalf("import status = %d body=%s", rr.Code, rr.Body.String())
	}
	var imp ImportGGUFResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &imp); err != nil {
		t.Fatal(err)
	}
	if imp.Model != "tester/model:q4_k_m" {
		t.Errorf("imported model = %q", imp.Model)
	}
	sum := sha256.Sum256(payloads["model.gguf"])
	if imp.Digest != "sha256:"+hex.EncodeToString(sum[:]) {
		t.Errorf("digest = %q", imp.Digest)
	}

	// 5. Same name again → 409 model_exists; replace=true succeeds.
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/hf/downloads/"+job.ID+"/import", importBody)
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), `"model_exists"`) {
		t.Fatalf("expected 409 model_exists, got %d %s", rr.Code, rr.Body.String())
	}
	importBody["replace"] = true
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/hf/downloads/"+job.ID+"/import", importBody)
	if rr.Code != http.StatusOK {
		t.Fatalf("replace import status = %d body=%s", rr.Code, rr.Body.String())
	}
	var replaced ImportGGUFResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &replaced)
	if len(replaced.Replaced) == 0 {
		t.Errorf("expected replaced model list, got %+v", replaced)
	}
	fake.mu.Lock()
	creates := len(fake.creates)
	fake.mu.Unlock()
	if creates != 2 {
		t.Errorf("expected 2 create calls, got %d", creates)
	}
}

func TestHFRoutesValidationErrors(t *testing.T) {
	fake := newFakeOllama(t)
	t.Setenv("OLLAMAX_HOST", fake.srv.URL)
	t.Setenv("OLLAMAX_HF_DOWNLOADS", t.TempDir())
	s := &Server{Token: "test-token", HFDownloads: hfhub.NewManager()}

	// Bad URL.
	rr := hfRequest(t, s, http.MethodPost, "/api/v1/hf/resolve", map[string]string{"url": "https://example.com/a/b"})
	if rr.Code != http.StatusBadRequest {
		t.Errorf("bad URL status = %d, want 400", rr.Code)
	}
	// Dataset link.
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/hf/resolve", map[string]string{"url": "https://huggingface.co/datasets/a/b"})
	if rr.Code != http.StatusBadRequest {
		t.Errorf("dataset link status = %d, want 400", rr.Code)
	}
	// Missing files.
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/hf/downloads", map[string]any{"url": "https://huggingface.co/tester/repo"})
	if rr.Code != http.StatusBadRequest {
		t.Errorf("empty files status = %d, want 400", rr.Code)
	}
	// Unknown job.
	rr = hfRequest(t, s, http.MethodGet, "/api/v1/hf/downloads/nope", nil)
	if rr.Code != http.StatusNotFound {
		t.Errorf("unknown job status = %d, want 404", rr.Code)
	}
	// No token → forbidden.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/hf/downloads", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("unauthenticated status = %d, want 403", rec.Code)
	}
	_ = fmt.Sprint()
}
