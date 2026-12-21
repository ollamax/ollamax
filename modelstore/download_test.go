package modelstore

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPlanChunks(t *testing.T) {
	// Small file -> single chunk
	c := planChunks(1<<20, 8)
	if len(c) != 1 || c[0].start != 0 || c[0].end != (1<<20)-1 {
		t.Fatalf("small file chunks: %+v", c)
	}
	// Unknown size -> single streaming chunk
	c = planChunks(-1, 8)
	if len(c) != 1 || c[0].end != -1 {
		t.Fatalf("unknown size chunks: %+v", c)
	}
	// 100 MiB, 8 conns -> 8 contiguous chunks covering every byte exactly once
	size := int64(100 << 20)
	c = planChunks(size, 8)
	if len(c) != 8 {
		t.Fatalf("expected 8 chunks, got %d", len(c))
	}
	var next int64
	for i, ch := range c {
		if ch.index != i || ch.start != next {
			t.Fatalf("chunk %d gap/overlap: %+v, next=%d", i, ch, next)
		}
		next = ch.end + 1
	}
	if next != size {
		t.Fatalf("chunks end at %d, want %d", next, size)
	}
	// conn clamped to max
	if got := len(planChunks(1<<30, 999)); got != maxConnections {
		t.Fatalf("conn not clamped: %d", got)
	}
}

func TestParseTotal(t *testing.T) {
	if v, ok := parseTotal("bytes 0-0/12345"); !ok || v != 12345 {
		t.Fatalf("parseTotal = %d, %v", v, ok)
	}
	if _, ok := parseTotal("bytes 0-0/*"); ok {
		t.Fatal("accepted unknown total")
	}
}

// rangeServer serves a fixed payload with byte-range support and tracks requests.
func rangeServer(payload []byte, rangeEnabled bool, hits *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !rangeEnabled || r.Header.Get("Range") == "" {
			w.Header().Set("Accept-Ranges", "bytes")
			w.WriteHeader(http.StatusOK)
			w.Write(payload)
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
		w.WriteHeader(http.StatusPartialContent)
		w.Write(payload[start : end+1])
	}))
}

func TestDownloadFileParallel(t *testing.T) {
	payload := make([]byte, 25<<20) // 25 MiB -> multiple chunks
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	var hits atomic.Int32
	srv := rangeServer(payload, true, &hits)
	defer srv.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "model.gguf")
	var progress atomic.Int64
	if err := downloadFile(srv.URL, target, "", &progress); err != nil {
		t.Fatalf("download: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(payload) {
		t.Fatalf("size = %d, want %d", len(got), len(payload))
	}
	for i := range payload {
		if got[i] != payload[i] {
			t.Fatalf("byte %d mismatch", i)
		}
	}
	if progress.Load() != int64(len(payload)) {
		t.Fatalf("progress = %d, want %d", progress.Load(), len(payload))
	}
	if hits.Load() < 2 {
		t.Fatalf("expected parallel range requests, got %d", hits.Load())
	}
	if _, err := os.Stat(target + ".parts"); !os.IsNotExist(err) {
		t.Fatal("parts directory not cleaned up")
	}
}

func TestDownloadFileResume(t *testing.T) {
	payload := []byte("abcdefghijklmnopqrstuvwxyz0123456789")
	var hits atomic.Int32
	srv := rangeServer(payload, true, &hits)
	defer srv.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "small.gguf")
	partsDir := target + ".parts"
	if err := os.MkdirAll(partsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Pre-seed first half of the single part; download must resume from byte 18.
	if err := os.WriteFile(filepath.Join(partsDir, "part.0"), payload[:18], 0o644); err != nil {
		t.Fatal(err)
	}
	var progress atomic.Int64
	if err := downloadFile(srv.URL, target, "", &progress); err != nil {
		t.Fatalf("resume download: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("resumed content = %q, want %q", got, payload)
	}
	if progress.Load() != int64(len(payload)-18) {
		t.Fatalf("progress = %d, want %d", progress.Load(), len(payload)-18)
	}
}

func TestDownloadFileNoRangeFallback(t *testing.T) {
	payload := []byte("server-ignores-range-but-still-serves-the-file")
	var hits atomic.Int32
	srv := rangeServer(payload, false, &hits)
	defer srv.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "norange.gguf")
	var progress atomic.Int64
	if err := downloadFile(srv.URL, target, "", &progress); err != nil {
		t.Fatalf("fallback download: %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != string(payload) {
		t.Fatalf("content = %q, want %q", got, payload)
	}
}

func TestDownloadFileSHA256(t *testing.T) {
	payload := []byte("checked payload")
	sum := sha256.Sum256(payload)
	srv := rangeServer(payload, true, &atomic.Int32{})
	defer srv.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "sha.gguf")
	var progress atomic.Int64
	if err := downloadFile(srv.URL, target, fmt.Sprintf("%x", sum), &progress); err != nil {
		t.Fatalf("download with sha: %v", err)
	}
	if err := downloadFile(srv.URL, target, strings.Repeat("0", 64), &progress); err == nil {
		t.Fatal("expected sha256 mismatch error")
	}
}

func TestAssembleOrder(t *testing.T) {
	dir := t.TempDir()
	for i, s := range []string{"AAA", "BBBB", "CC"} {
		if err := os.WriteFile(filepath.Join(dir, "part."+strconv.Itoa(i)), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(dir, "out")
	chunks := []chunk{{index: 0}, {index: 1}, {index: 2}}
	if err := assemble(dir, target, chunks); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "AAABBBBCC" {
		t.Fatalf("assembled = %q", got)
	}
	_ = io.Discard
}
