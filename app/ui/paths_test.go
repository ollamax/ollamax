//go:build windows || darwin

package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ollamax/ollamax/app/store"
	"github.com/ollamax/ollamax/hfhub"
)

func TestPathsGetAndUpdate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := t.TempDir()
	st := &store.Store{DBPath: filepath.Join(root, "db.sqlite")}
	t.Cleanup(func() { _ = st.Close() })
	s := &Server{Store: st}

	rec := httptest.NewRecorder()
	if err := s.getPaths(rec, httptest.NewRequest(http.MethodGet, "/api/v1/paths", nil)); err != nil {
		t.Fatalf("getPaths: %v", err)
	}
	var initial PathsView
	if err := json.Unmarshal(rec.Body.Bytes(), &initial); err != nil {
		t.Fatal(err)
	}
	if initial.HFDownloadsDir != initial.DefaultHFDownloadsDir {
		t.Fatalf("initial hf dir = %q, want %q", initial.HFDownloadsDir, initial.DefaultHFDownloadsDir)
	}

	customHF := filepath.Join(root, "my-hf")
	customConv := filepath.Join(root, "my-conversions")
	body := `{"hfDownloadsDir":` + mustJSON(t, customHF) + `,"converterOutputDir":` + mustJSON(t, customConv) + `}`
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/paths", strings.NewReader(body))
	if err := s.setPaths(rec, req); err != nil {
		t.Fatalf("setPaths: %v", err)
	}
	var updated PathsView
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.HFDownloadsDir != customHF || updated.ConverterOutputDir != customConv {
		t.Fatalf("updated paths = %+v", updated)
	}
	if HFDownloadsDir() != customHF || ConverterOutputDir() != customConv {
		t.Fatalf("effective paths disagree: %q / %q", HFDownloadsDir(), ConverterOutputDir())
	}

	// Relative paths are rejected.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/paths", strings.NewReader(`{"hfDownloadsDir":"relative/path"}`))
	if err := s.setPaths(rec, req); err != nil {
		t.Fatalf("setPaths relative: %v", err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("relative path status = %d, want 400", rec.Code)
	}
}

func mustJSON(t *testing.T, v string) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestHFStartDownloadRespectsCustomDestDir(t *testing.T) {
	srv, payloads := newFakeHFMirror(t)
	t.Setenv("OLLAMAX_HF_MIRRORS", "local=http://"+strings.TrimPrefix(srv.URL, "http://"))
	root := t.TempDir()
	st := &store.Store{DBPath: filepath.Join(root, "db.sqlite")}
	t.Cleanup(func() { _ = st.Close() })
	custom := filepath.Join(root, "chosen-downloads")
	s := &Server{Store: st, HFDownloads: hfhub.NewManager()}

	body := `{"url":"https://huggingface.co/tester/repo","mirror":"local","files":["model.gguf"],"connections":2,"destDir":` + mustJSON(t, custom) + `}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/hf/downloads", strings.NewReader(body))
	if err := s.hfStartDownload(rec, req); err != nil {
		t.Fatalf("hfStartDownload: %v", err)
	}
	var job hfhub.Job
	if err := json.Unmarshal(rec.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.DestDir != filepath.Join(custom, "tester__repo") {
		t.Fatalf("destDir = %q, want %q", job.DestDir, filepath.Join(custom, "tester__repo"))
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := s.hfManager().Get(job.ID)
		if cur.Status == hfhub.StatusDone {
			break
		}
		if cur.Status == hfhub.StatusError {
			t.Fatalf("download failed: %s", cur.Error)
		}
		time.Sleep(50 * time.Millisecond)
	}
	got, err := os.ReadFile(filepath.Join(job.DestDir, "model.gguf"))
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if string(got) != string(payloads["model.gguf"]) {
		t.Fatalf("downloaded content mismatch")
	}
}
