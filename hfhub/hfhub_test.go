package hfhub

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseURL(t *testing.T) {
	cases := []struct {
		raw       string
		wantOwner string
		wantName  string
		wantRev   string
		wantSub   string
		wantErr   bool
	}{
		{"https://huggingface.co/Anindya121/Llama-Nova-1B-Chat", "Anindya121", "Llama-Nova-1B-Chat", "", "", false},
		{"https://huggingface.co/Anindya121/Llama-Nova-1B-Chat/", "Anindya121", "Llama-Nova-1B-Chat", "", "", false},
		{"https://huggingface.co/owner/repo/tree/main", "owner", "repo", "main", "", false},
		{"https://huggingface.co/owner/repo/tree/v2/sub/dir", "owner", "repo", "v2", "sub/dir", false},
		{"https://huggingface.co/owner/repo/blob/main/file.gguf", "owner", "repo", "main", "file.gguf", false},
		{"https://hf-mirror.com/owner/repo/resolve/main/sub/model.safetensors?download=true", "owner", "repo", "main", "sub/model.safetensors", false},
		{"https://hf-mirror.net/owner/repo", "owner", "repo", "", "", false},
		{"hf.co/owner/repo", "owner", "repo", "", "", false},
		{"owner/repo", "owner", "repo", "", "", false},
		{"owner/repo/tree/main", "owner", "repo", "main", "", false},
		{"https://huggingface.co/datasets/foo/bar", "", "", "", "", true},
		{"https://huggingface.co/spaces/foo/bar", "", "", "", "", true},
		{"https://example.com/owner/repo", "", "", "", "", true},
		{"https://huggingface.co/onlyowner", "", "", "", "", true},
		{"", "", "", "", "", true},
		{"   ", "", "", "", "", true},
		{"https://huggingface.co/own er/repo", "", "", "", "", true},
	}
	for _, tc := range cases {
		repo, err := ParseURL(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseURL(%q): expected error, got %+v", tc.raw, repo)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseURL(%q): unexpected error: %v", tc.raw, err)
			continue
		}
		if repo.Owner != tc.wantOwner || repo.Name != tc.wantName || repo.Revision != tc.wantRev || repo.Subpath != tc.wantSub {
			t.Errorf("ParseURL(%q) = %+v, want owner=%s name=%s rev=%s sub=%s", tc.raw, repo, tc.wantOwner, tc.wantName, tc.wantRev, tc.wantSub)
		}
	}
}

func writeMirrorRepo(w http.ResponseWriter, files []File, linkNext string) {
	w.Header().Set("Content-Type", "application/json")
	if linkNext != "" {
		w.Header().Set("Link", fmt.Sprintf(`<%s>; rel="next"`, linkNext))
	}
	entries := make([]map[string]any, 0, len(files))
	for _, f := range files {
		entry := map[string]any{"type": "file", "path": f.Path, "size": f.Size, "oid": "deadbeef"}
		if f.LFS {
			entry["lfs"] = map[string]any{"oid": f.SHA256, "size": f.Size, "pointerSize": 135}
		}
		entries = append(entries, entry)
	}
	_ = json.NewEncoder(w).Encode(entries)
}

func TestProbeAllPicksFastestMirror(t *testing.T) {
	files := []File{{Path: "model.safetensors", Size: 64 << 10, LFS: true, SHA256: strings.Repeat("a", 64)}}
	makeMirror := func(id string, delay time.Duration, status int) *httptest.Server {
		mux := http.NewServeMux()
		mux.HandleFunc("/api/models/owner/repo", func(w http.ResponseWriter, r *http.Request) {
			if status != http.StatusOK {
				w.WriteHeader(status)
				return
			}
			_, _ = w.Write([]byte(`{"id":"owner/repo"}`))
		})
		mux.HandleFunc("/api/models/owner/repo/tree/main", func(w http.ResponseWriter, r *http.Request) {
			writeMirrorRepo(w, files, "")
		})
		mux.HandleFunc("/owner/repo/resolve/main/model.safetensors", func(w http.ResponseWriter, r *http.Request) {
			data := make([]byte, 64<<10)
			if delay > 0 {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", len(data)-1, len(data)))
				w.Header().Set("Accept-Ranges", "bytes")
				w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
				w.WriteHeader(http.StatusPartialContent)
				flusher, _ := w.(http.Flusher)
				for off := 0; off < len(data); off += 4 << 10 {
					_, _ = w.Write(data[off : off+4<<10])
					if flusher != nil {
						flusher.Flush()
					}
					time.Sleep(delay)
				}
				return
			}
			_, _ = w.Write(data)
		})
		return httptest.NewServer(mux)
	}
	fast := makeMirror("fast", 0, http.StatusOK)
	defer fast.Close()
	slow := makeMirror("slow", 25*time.Millisecond, http.StatusOK)
	defer slow.Close()
	dead := makeMirror("dead", 0, http.StatusBadGateway)
	defer dead.Close()

	t.Setenv("OLLAMAX_HF_MIRRORS", "slow="+slow.URL+",dead="+dead.URL+",fast="+fast.URL)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	res, err := Resolve(ctx, "https://huggingface.co/owner/repo")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(res.Mirrors) != 3 {
		t.Fatalf("got %d mirror checks, want 3", len(res.Mirrors))
	}
	// Mirror order follows OLLAMAX_HF_MIRRORS.
	if res.Mirrors[0].Mirror.ID != "slow" || res.Mirrors[2].Mirror.ID != "fast" {
		t.Fatalf("unexpected mirror order: %+v", res.Mirrors)
	}
	if res.Mirrors[1].OK || res.Mirrors[1].StatusCode != http.StatusBadGateway {
		t.Errorf("dead mirror should fail: %+v", res.Mirrors[1])
	}
	if !res.Mirrors[0].OK || !res.Mirrors[2].OK {
		t.Fatalf("expected slow and fast mirrors to be OK: %+v", res.Mirrors)
	}
	if res.Mirrors[2].FileCount != 1 || res.Mirrors[2].TotalSize != 64<<10 {
		t.Errorf("tree metadata missing: %+v", res.Mirrors[2])
	}
	if res.Mirrors[2].SpeedBps <= 0 || res.Mirrors[0].SpeedBps <= 0 {
		t.Errorf("expected speed samples: slow=%d fast=%d", res.Mirrors[0].SpeedBps, res.Mirrors[2].SpeedBps)
	}
	if res.Suggested == nil || res.Suggested.Mirror.ID != "fast" {
		t.Fatalf("suggested = %+v, want fast mirror", res.Suggested)
	}
	if res.Suggested.RepoURL != fast.URL+"/owner/repo" {
		t.Errorf("repo URL = %q", res.Suggested.RepoURL)
	}
	if !strings.Contains(res.Suggested.ResolvedURL, "/owner/repo/resolve/main/model.safetensors") {
		t.Errorf("resolved URL = %q", res.Suggested.ResolvedURL)
	}
}

func TestListFilesPaginationAndLFS(t *testing.T) {
	sha := strings.Repeat("b", 64)
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/api/models/owner/repo/tree/main", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("cursor") == "" {
			writeMirrorRepo(w, []File{
				{Path: "a.txt", Size: 10},
				{Path: "model.safetensors", Size: 4096, LFS: true, SHA256: sha},
			}, "/api/models/owner/repo/tree/main?recursive=true&cursor=page2")
			return
		}
		writeMirrorRepo(w, []File{{Path: "b.gguf", Size: 100}}, "")
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	files, err := ListFiles(context.Background(), srv.URL, Repo{Owner: "owner", Name: "repo"}, "main")
	if err != nil {
		t.Fatalf("ListFiles: %v", err)
	}
	if len(files) != 3 {
		t.Fatalf("got %d files, want 3: %+v", len(files), files)
	}
	if files[1].SHA256 != sha || !files[1].LFS || files[1].Size != 4096 {
		t.Errorf("LFS metadata not parsed: %+v", files[1])
	}
	if files[0].SHA256 != "" {
		t.Errorf("non-LFS file should not carry sha256: %+v", files[0])
	}
	selected, err := SelectFiles(files, []string{"b.gguf", "a.txt", "b.gguf"})
	if err != nil {
		t.Fatalf("SelectFiles: %v", err)
	}
	if len(selected) != 2 || selected[0].Path != "b.gguf" || selected[1].Path != "a.txt" {
		t.Errorf("SelectFiles = %+v", selected)
	}
	if _, err := SelectFiles(files, []string{"missing.bin"}); err == nil {
		t.Error("expected error for missing file selection")
	}
	if got := GGUFPaths(files); len(got) != 1 || got[0] != "b.gguf" {
		t.Errorf("GGUFPaths = %v", got)
	}
}

func waitJob(t *testing.T, m *Manager, id string, want string, timeout time.Duration) Job {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		job, ok := m.Get(id)
		if !ok {
			t.Fatalf("job %s vanished", id)
		}
		if job.Status == want {
			return job
		}
		if job.Status == StatusError && want != StatusError {
			t.Fatalf("job %s failed: %s", id, job.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
	job, _ := m.Get(id)
	t.Fatalf("job %s status = %s, want %s (error=%q)", id, job.Status, want, job.Error)
	return Job{}
}

func TestDownloadManagerDownloadsAndVerifiesFiles(t *testing.T) {
	payloads := map[string][]byte{
		"small.txt":       []byte("hello hf mirror"),
		"sub/model.bin":   []byte(strings.Repeat("0123456789abcdef", 2048)),
		"nested/a/b.json": []byte(`{"ok":true}`),
	}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// URL shape: /owner/repo/resolve/main/<path>
		prefix := "/owner/repo/resolve/main/"
		idx := strings.Index(r.URL.Path, prefix)
		if idx < 0 {
			http.NotFound(w, r)
			return
		}
		name := r.URL.Path[idx+len(prefix):]
		data, ok := payloads[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, name, time.Unix(1700000000, 0), bytes.NewReader(data))
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	var files []File
	var wantTotal int64
	for path, data := range payloads {
		sum := sha256.Sum256(data)
		files = append(files, File{Path: path, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:]), LFS: true})
		wantTotal += int64(len(data))
	}

	m := NewManager()
	destRoot := t.TempDir()
	job, err := m.Start(StartRequest{
		Repo:     Repo{Owner: "owner", Name: "repo"},
		Mirror:   Mirror{ID: "test", Name: "Test", BaseURL: srv.URL},
		Files:    files,
		DestRoot: destRoot,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	done := waitJob(t, m, job.ID, StatusDone, 10*time.Second)
	if done.Downloaded != wantTotal || done.Total != wantTotal {
		t.Errorf("downloaded=%d total=%d want=%d", done.Downloaded, done.Total, wantTotal)
	}
	if done.DestDir != filepath.Join(destRoot, "owner__repo") {
		t.Errorf("destDir = %q", done.DestDir)
	}
	for path, data := range payloads {
		got, err := os.ReadFile(filepath.Join(done.DestDir, filepath.FromSlash(path)))
		if err != nil {
			t.Fatalf("read downloaded %s: %v", path, err)
		}
		if string(got) != string(data) {
			t.Errorf("content mismatch for %s", path)
		}
	}
	if list := m.List(); len(list) != 1 || list[0].ID != job.ID {
		t.Errorf("List = %+v", list)
	}
}

func TestDownloadManagerSHA256MismatchFails(t *testing.T) {
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		_, _ = w.Write([]byte("corrupted payload"))
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	m := NewManager()
	job, err := m.Start(StartRequest{
		Repo:     Repo{Owner: "owner", Name: "repo"},
		Mirror:   Mirror{ID: "test", BaseURL: srv.URL},
		Files:    []File{{Path: "model.bin", Size: 17, SHA256: strings.Repeat("c", 64), LFS: true}},
		DestRoot: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	job = waitJob(t, m, job.ID, StatusError, 10*time.Second)
	if job.Error == "" {
		t.Error("expected error message for checksum mismatch")
	}
	if _, err := os.Stat(filepath.Join(job.DestDir, "model.bin")); !os.IsNotExist(err) {
		t.Errorf("corrupt file should be removed, stat err = %v", err)
	}
}

func TestDownloadManagerPauseResume(t *testing.T) {
	payload := []byte(strings.Repeat("resume-me-", 64<<10)) // ~640 KiB
	var mu sync.Mutex
	served := false
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		throttle := r.Method == http.MethodGet && r.Header.Get("Range") != "bytes=0-0" && !served
		if throttle {
			served = true
		}
		mu.Unlock()
		if throttle {
			// Throttle the first real transfer so Pause lands mid-download.
			w.Header().Set("Accept-Ranges", "bytes")
			start, end := int64(0), int64(len(payload)-1)
			if rng := r.Header.Get("Range"); strings.HasPrefix(rng, "bytes=") {
				parts := strings.Split(strings.TrimPrefix(rng, "bytes="), "-")
				fmt.Sscanf(parts[0], "%d", &start)
				if len(parts) > 1 && parts[1] != "" {
					fmt.Sscanf(parts[1], "%d", &end)
				}
			}
			if end >= int64(len(payload)) {
				end = int64(len(payload)) - 1
			}
			body := payload[start : end+1]
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
			w.WriteHeader(http.StatusPartialContent)
			flusher, _ := w.(http.Flusher)
			for off := 0; off < len(body); off += 16 << 10 {
				select {
				case <-r.Context().Done():
					return
				default:
				}
				_, _ = w.Write(body[off : off+min(16<<10, len(body)-off)])
				if flusher != nil {
					flusher.Flush()
				}
				time.Sleep(30 * time.Millisecond)
			}
			return
		}
		http.ServeContent(w, r, "big.bin", time.Unix(1700000000, 0), bytes.NewReader(payload))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	m := NewManager()
	job, err := m.Start(StartRequest{
		Repo:        Repo{Owner: "owner", Name: "repo"},
		Mirror:      Mirror{ID: "test", BaseURL: srv.URL},
		Files:       []File{{Path: "big.bin", Size: int64(len(payload))}},
		DestRoot:    t.TempDir(),
		Connections: 1,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	time.Sleep(120 * time.Millisecond)
	paused, _ := m.Pause(job.ID)
	if paused.Status != StatusPaused {
		t.Fatalf("status after pause = %s, want paused", paused.Status)
	}
	resumed, ok := m.Resume(job.ID)
	if !ok || resumed.Status != StatusDownloading {
		t.Fatalf("Resume = %+v ok=%v", resumed, ok)
	}
	done := waitJob(t, m, job.ID, StatusDone, 15*time.Second)
	got, err := os.ReadFile(filepath.Join(done.DestDir, "big.bin"))
	if err != nil {
		t.Fatalf("read resumed file: %v", err)
	}
	if string(got) != string(payload) {
		diffAt := -1
		for i := range got {
			if i < len(payload) && got[i] != payload[i] {
				diffAt = i
				break
			}
		}
		t.Errorf("resumed file content mismatch: got %d bytes, want %d, first diff at %d (got=%q want=%q)", len(got), len(payload), diffAt, string(got[diffAt:min(diffAt+20, len(got))]), string(payload[diffAt:min(diffAt+20, len(payload))]))
		if entries, derr := os.ReadDir(done.DestDir); derr == nil {
			for _, e := range entries {
				t.Logf("dest entry: %s", e.Name())
			}
		}
	}
}

func TestDownloadManagerRejectsUnsafePaths(t *testing.T) {
	m := NewManager()
	for _, bad := range []string{"../evil.bin", "/abs.bin", "a/../../evil.bin", `a\..\evil.bin`, "c:evil.bin"} {
		if _, err := m.Start(StartRequest{
			Repo:     Repo{Owner: "owner", Name: "repo"},
			Mirror:   Mirror{ID: "test", BaseURL: "https://example.invalid"},
			Files:    []File{{Path: bad, Size: 1}},
			DestRoot: t.TempDir(),
		}); err == nil {
			t.Errorf("Start accepted unsafe path %q", bad)
		}
	}
}
