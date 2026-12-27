package modelstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestDownloadFileMirrorsSpreadsRangesAcrossSources(t *testing.T) {
	payload := bytes.Repeat([]byte("multi-mirror-"), 1<<20) // ~13.6 MiB -> 4 pieces at 4 MiB
	sum := sha256.Sum256(payload)
	var hitsA, hitsB atomic.Int64
	makeSrv := func(hits *atomic.Int64) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.Header.Get("Range") != "" {
				hits.Add(1)
			}
			http.ServeContent(w, r, "payload.bin", time.Unix(1700000000, 0), bytes.NewReader(payload))
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	a := makeSrv(&hitsA)
	b := makeSrv(&hitsB)

	target := t.TempDir() + "/file.bin"
	opts := DownloadOptions{Connections: 4, PieceSize: 4 << 20}
	if err := DownloadFileMirrors(context.Background(), []string{a.URL, b.URL}, target, fmt.Sprintf("%x", sum), opts, nil); err != nil {
		t.Fatalf("download: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("downloaded content mismatch")
	}
	if hitsA.Load() == 0 || hitsB.Load() == 0 {
		t.Errorf("expected ranges to spread across both mirrors: A=%d B=%d", hitsA.Load(), hitsB.Load())
	}
}

func TestDownloadFileMirrorsFailsOverWhenPrimaryDown(t *testing.T) {
	payload := bytes.Repeat([]byte("failover-"), 1<<20)
	sum := sha256.Sum256(payload)
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	t.Cleanup(dead.Close)
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "p.bin", time.Unix(1700000000, 0), bytes.NewReader(payload))
	}))
	t.Cleanup(good.Close)

	target := t.TempDir() + "/file.bin"
	if err := DownloadFileMirrors(context.Background(), []string{dead.URL, good.URL}, target, fmt.Sprintf("%x", sum), DownloadOptions{Connections: 4}, nil); err != nil {
		t.Fatalf("mirror failover download: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("downloaded content mismatch")
	}
}
