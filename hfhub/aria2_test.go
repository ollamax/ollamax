package hfhub

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestAria2DownloadRunsEndToEnd exercises the bundled aria2c accelerator when
// available (set OLLAMAX_ARIA2 to its path, or run from an installed payload).
func TestAria2DownloadRunsEndToEnd(t *testing.T) {
	bin := Aria2Path()
	if bin == "" {
		t.Skip("aria2c not available")
	}
	payload := []byte(strings.Repeat("aria2-mirror-payload-0123456789", 40000)) // ~1.2 MiB
	sum := sha256.Sum256(payload)
	want := hex.EncodeToString(sum[:])

	hits := map[string]int{}
	handler := func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		if strings.HasSuffix(r.URL.Path, "/resolve/main/model.gguf") {
			http.ServeContent(w, r, "model.gguf", time.Unix(1700000000, 0), strings.NewReader(string(payload)))
			return
		}
		http.NotFound(w, r)
	}
	srvA := httptest.NewServer(http.HandlerFunc(handler))
	defer srvA.Close()
	srvB := httptest.NewServer(http.HandlerFunc(handler))
	defer srvB.Close()
	_ = fmt.Sprintf

	root := t.TempDir()
	repo := Repo{Owner: "tester", Name: "aria2"}
	mgr := NewManager()
	job, err := mgr.Start(StartRequest{
		Repo:     repo,
		Mirror:   Mirror{ID: "a", Name: "Mirror A", BaseURL: srvA.URL},
		Mirrors:  []Mirror{{ID: "a", Name: "Mirror A", BaseURL: srvA.URL}, {ID: "b", Name: "Mirror B", BaseURL: srvB.URL}},
		Revision: "main",
		Files:    []File{{Path: "model.gguf", Size: int64(len(payload)), SHA256: want}},
		DestRoot: root,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		cur, ok := mgr.Get(job.ID)
		if !ok {
			t.Fatal("job vanished")
		}
		if cur.Status == StatusDone {
			break
		}
		if cur.Status == StatusError {
			t.Fatalf("aria2 job failed: %s", cur.Error)
		}
		time.Sleep(100 * time.Millisecond)
	}
	cur, _ := mgr.Get(job.ID)
	if cur.Status != StatusDone {
		t.Fatalf("status = %s, want done (error=%q)", cur.Status, cur.Error)
	}
	got, err := os.ReadFile(filepath.Join(root, "tester__aria2", "model.gguf"))
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("downloaded content mismatch (%d vs %d bytes)", len(got), len(payload))
	}
	if hits["/tester/aria2/resolve/main/model.gguf"] < 2 {
		t.Errorf("expected multiple range requests, got %d", hits["/tester/aria2/resolve/main/model.gguf"])
	}
}
