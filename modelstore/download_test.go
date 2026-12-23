package modelstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPlanChunks(t *testing.T) {
	c := planChunks(1<<20, 8)
	if len(c) != 1 || c[0].start != 0 || c[0].end != (1<<20)-1 {
		t.Fatalf("small file chunks: %+v", c)
	}
	c = planChunks(-1, 8)
	if len(c) != 1 || c[0].end != -1 {
		t.Fatalf("unknown size chunks: %+v", c)
	}
	size := int64(100 << 20)
	c = planChunks(size, 8)
	if len(c) != 8 {
		t.Fatalf("expected 8 chunks, got %d", len(c))
	}
	var next int64
	for i, ch := range c {
		if ch.index != i || ch.start != next {
			t.Fatalf("chunk %d gap/overlap: %+v", i, ch)
		}
		next = ch.end + 1
	}
	if next != size {
		t.Fatalf("chunks end at %d, want %d", next, size)
	}
}

func TestMergeAndMissingRanges(t *testing.T) {
	merged := mergeRanges([]byteRange{{10, 20}, {0, 5}, {6, 9}, {30, 40}})
	want := []byteRange{{0, 20}, {30, 40}}
	if fmt.Sprint(merged) != fmt.Sprint(want) {
		t.Fatalf("merge = %v, want %v", merged, want)
	}
	missing := missingRanges(50, merged)
	wantMissing := []byteRange{{21, 29}, {41, 49}}
	if fmt.Sprint(missing) != fmt.Sprint(wantMissing) {
		t.Fatalf("missing = %v, want %v", missing, wantMissing)
	}
}

func makePayload(n int) []byte {
	p := make([]byte, n)
	for i := range p {
		p[i] = byte((i*31 + i/4099) % 251)
	}
	return p
}

func rangeServer(payload []byte, rangeEnabled bool, hits *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		if !rangeEnabled || r.Header.Get("Range") == "" {
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
			return
		}
		spec := strings.TrimPrefix(r.Header.Get("Range"), "bytes=")
		parts := strings.SplitN(spec, "-", 2)
		start, _ := strconv.ParseInt(parts[0], 10, 64)
		end := int64(len(payload)) - 1
		if len(parts) > 1 && parts[1] != "" {
			if v, err := strconv.ParseInt(parts[1], 10, 64); err == nil && v < end {
				end = v
			}
		}
		if start >= int64(len(payload)) {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[start : end+1])
	}))
}

func TestDownloadFileDirectOffsetParallel(t *testing.T) {
	payload := makePayload(24 << 20) // 24 MiB
	sum := sha256.Sum256(payload)
	srv := rangeServer(payload, true, nil)
	defer srv.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "model.gguf")
	var last atomic.Int64
	err := DownloadFile(context.Background(), srv.URL, target, fmt.Sprintf("%x", sum),
		DownloadOptions{Connections: 6, PieceSize: 4 << 20},
		func(n int64) { last.Store(n) })
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("content mismatch (len=%d want=%d)", len(got), len(payload))
	}
	if last.Load() != int64(len(payload)) {
		t.Errorf("final progress = %d, want %d", last.Load(), len(payload))
	}
	if _, err := os.Stat(target + ".parts"); !os.IsNotExist(err) {
		t.Error("legacy .parts directory should not exist")
	}
	if _, err := os.Stat(statePath(target)); !os.IsNotExist(err) {
		t.Error("state file should be cleaned up after success")
	}
}

func TestDownloadFallbackWhenWorkerGets200(t *testing.T) {
	// Regression: previously a worker getting HTTP 200 wrote a whole file into
	// one part and assemble produced duplicated data. Now it must reset and
	// download a clean single stream.
	payload := makePayload(20 << 20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			return
		}
		rangeHdr := r.Header.Get("Range")
		if rangeHdr == "" || rangeHdr == "bytes=0-0" {
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
			return
		}
		// Ignore Range on parallel worker requests -> return HTTP 200.
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	target := filepath.Join(t.TempDir(), "fallback.gguf")
	if err := DownloadFile(context.Background(), srv.URL, target, "", DownloadOptions{Connections: 4, PieceSize: 4 << 20}, nil); err != nil {
		t.Fatalf("download fallback failed: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("fallback content wrong: got %d bytes, want %d", len(got), len(payload))
	}
}

func TestDownloadResumesFromStateWithoutRedownloading(t *testing.T) {
	payload := makePayload(20 << 20) // 20 MiB
	sum := sha256.Sum256(payload)
	half := int64(len(payload) / 2)
	// Align half to a piece boundary (4 MiB): first 8 MiB completed.
	completedEnd := int64(8 << 20)

	var requestedRanges []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			return
		}
		rh := r.Header.Get("Range")
		if rh != "" && rh != "bytes=0-0" {
			mu.Lock()
			requestedRanges = append(requestedRanges, rh)
			mu.Unlock()
		}
		spec := strings.TrimPrefix(rh, "bytes=")
		parts := strings.SplitN(spec, "-", 2)
		start, _ := strconv.ParseInt(parts[0], 10, 64)
		end := int64(len(payload)) - 1
		if len(parts) > 1 {
			if v, err := strconv.ParseInt(parts[1], 10, 64); err == nil {
				end = v
			}
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[start : end+1])
	}))
	defer srv.Close()

	target := filepath.Join(t.TempDir(), "resume.gguf")
	// Pre-seed target with correct first 8 MiB and matching state file.
	f, err := os.OpenFile(target, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(int64(len(payload))); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt(payload[:completedEnd], 0); err != nil {
		t.Fatal(err)
	}
	f.Close()
	writeState(target, int64(len(payload)), fmt.Sprintf("%x", sum), []byteRange{{Start: 0, End: completedEnd - 1}})
	_ = half

	var finalProgress atomic.Int64
	if err := DownloadFile(context.Background(), srv.URL, target, fmt.Sprintf("%x", sum),
		DownloadOptions{Connections: 4, PieceSize: 4 << 20},
		func(n int64) { finalProgress.Store(n) }); err != nil {
		t.Fatalf("resume download failed: %v", err)
	}
	got, _ := os.ReadFile(target)
	if !bytes.Equal(got, payload) {
		t.Fatal("resumed file content mismatch")
	}
	if finalProgress.Load() != int64(len(payload)) {
		t.Errorf("final progress = %d, want %d", finalProgress.Load(), len(payload))
	}
	// Every range requested must start at or after the completed prefix.
	mu.Lock()
	defer mu.Unlock()
	if len(requestedRanges) == 0 {
		t.Fatal("no range requests issued for missing half")
	}
	for _, rh := range requestedRanges {
		spec := strings.TrimPrefix(rh, "bytes=")
		start, _ := strconv.ParseInt(strings.SplitN(spec, "-", 2)[0], 10, 64)
		if start < completedEnd {
			t.Errorf("re-downloaded already completed range %q", rh)
		}
	}
}

func TestSHA256MismatchDeletesCorruptFile(t *testing.T) {
	payload := makePayload(256 << 10)
	srv := rangeServer(payload, true, nil)
	defer srv.Close()
	target := filepath.Join(t.TempDir(), "bad.gguf")
	err := DownloadFile(context.Background(), srv.URL, target, strings.Repeat("0", 64), DownloadOptions{Connections: 1}, nil)
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("expected sha256 mismatch, got %v", err)
	}
	if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
		t.Errorf("corrupt file must be removed on hash mismatch, statErr=%v", statErr)
	}
}

func TestNoRangeSingleStream(t *testing.T) {
	payload := []byte("server-ignores-range")
	srv := rangeServer(payload, false, nil)
	defer srv.Close()
	target := filepath.Join(t.TempDir(), "norange.gguf")
	if err := DownloadFile(context.Background(), srv.URL, target, "", DownloadOptions{}, nil); err != nil {
		t.Fatalf("no-range download failed: %v", err)
	}
	got, _ := os.ReadFile(target)
	if !bytes.Equal(got, payload) {
		t.Fatalf("got %q, want %q", got, payload)
	}
}

// TestManagerPauseResumeAndVerify runs a real Manager job against a local fake
// ModelScope server: starts download, pauses mid-flight, then restarts the job
// and verifies resume + SHA-256 verification + registration.
func TestManagerPauseResumeAndVerify(t *testing.T) {
	payload := makePayload(12 << 20)
	sum := sha256.Sum256(payload)
	sumHex := fmt.Sprintf("%x", sum)

	var slow atomic.Bool
	slow.Store(true)

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/models/", func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"Code": 200,
			"Data": map[string]any{
				"Files": []map[string]any{
					{"Path": "model-Q4_K_M.gguf", "Name": "model-Q4_K_M.gguf", "Size": len(payload), "Sha256": sumHex},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
	mux.HandleFunc("/models/owner/model/resolve/master/model-Q4_K_M.gguf", func(w http.ResponseWriter, r *http.Request) {
		rh := r.Header.Get("Range")
		start := int64(0)
		end := int64(len(payload) - 1)
		if rh != "" {
			spec := strings.TrimPrefix(rh, "bytes=")
			parts := strings.SplitN(spec, "-", 2)
			start, _ = strconv.ParseInt(parts[0], 10, 64)
			if len(parts) > 1 {
				if v, err := strconv.ParseInt(parts[1], 10, 64); err == nil {
					end = v
				}
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
			w.WriteHeader(http.StatusPartialContent)
		} else {
			w.WriteHeader(http.StatusOK)
		}
		chunkBytes := payload[start : end+1]
		for off := 0; off < len(chunkBytes); off += 65536 {
			n := off + 65536
			if n > len(chunkBytes) {
				n = len(chunkBytes)
			}
			_, err := w.Write(chunkBytes[off:n])
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			if err != nil {
				return
			}
			if slow.Load() {
				time.Sleep(2 * time.Millisecond)
			}
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	origEndpoint := endpoint
	endpoint = srv.URL
	t.Cleanup(func() { endpoint = origEndpoint })

	// Fake ollamax executable that exits 0 so `ollamax create` succeeds quickly.
	var fakeExe string
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		fakeExe = filepath.Join(dir, "fake-ollamax.bat")
		os.WriteFile(fakeExe, []byte("@echo off\r\nexit /b 0\r\n"), 0o755)
	} else {
		fakeExe = filepath.Join(dir, "fake-ollamax.sh")
		os.WriteFile(fakeExe, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	}

	variantsCache = sync.Map{}
	specs, total, err := ResolveVariantFiles("owner/model", "Q4_K_M")
	if err != nil || total != int64(len(payload)) || len(specs) != 1 || specs[0].Sha256 != sumHex {
		t.Fatalf("ResolveVariantFiles: specs=%+v total=%d err=%v", specs, total, err)
	}

	modelsRoot := t.TempDir()
	m := NewManager()
	job, err := m.StartFileList("owner/model", specs, "Q4_K_M", modelsRoot, fakeExe)
	if err != nil {
		t.Fatal(err)
	}
	// Wait until some data has landed.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		j, _ := m.Get(job.ID)
		if j.Downloaded > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if ok := m.Pause(job.ID); !ok {
		t.Fatal("Pause should succeed while downloading")
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		j, _ := m.Get(job.ID)
		if j.Status == "paused" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	pj, _ := m.Get(job.ID)
	if pj.Status != "paused" {
		t.Fatalf("status = %q, want paused", pj.Status)
	}
	// Ensure the background goroutine has fully exited before restarting.
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		_, running := m.cancels[job.ID]
		m.mu.Unlock()
		if !running {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Resume at full speed using the same modelsRoot so ranges are reused.
	slow.Store(false)
	job2, err := m.StartFileList("owner/model", specs, "Q4_K_M", modelsRoot, fakeExe)
	if err != nil {
		t.Fatalf("resume StartFileList: %v", err)
	}
	deadline = time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		j, _ := m.Get(job2.ID)
		if j.Status == "done" || j.Status == "error" {
			if j.Status == "error" {
				t.Fatalf("resumed job failed: %s", j.Error)
			}
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	doneJob, _ := m.Get(job2.ID)
	if doneJob.Status != "done" {
		t.Fatalf("resumed job status = %q, want done", doneJob.Status)
	}
	if !doneJob.SHA256Verified {
		t.Error("SHA256Verified should be true")
	}
	got, err := os.ReadFile(filepath.Join(doneJob.Path, "model-Q4_K_M.gguf"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("final GGUF bytes mismatch: got %d want %d", len(got), len(payload))
	}
}
