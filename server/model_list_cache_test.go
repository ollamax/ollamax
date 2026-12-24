package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ollamax/ollamax/types/model"
)

func writeListTestModel(t testing.TB, root, name, family, quant string) {
	t.Helper()
	cfg := map[string]any{
		"model_format":   "gguf",
		"model_family":   family,
		"model_type":     "8B",
		"file_type":      quant,
		"context_length": 4096,
	}
	cfgJSON, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(cfgJSON)
	digest := fmt.Sprintf("sha256:%x", sum)
	blobPath := filepath.Join(root, "blobs", "sha256-"+fmt.Sprintf("%x", sum))
	if err := os.MkdirAll(filepath.Dir(blobPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blobPath, cfgJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	mf := map[string]any{
		"schemaVersion": 2,
		"mediaType":     "application/vnd.docker.distribution.manifest.v2+json",
		"config": map[string]any{
			"mediaType": "application/vnd.ollama.image.config",
			"digest":    digest,
			"size":      len(cfgJSON),
		},
		"layers": []any{},
	}
	mfJSON, _ := json.Marshal(mf)
	n := model.ParseName(name)
	mPath := filepath.Join(root, "manifests", filepath.FromSlash(n.Filepath()))
	if err := os.MkdirAll(filepath.Dir(mPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mPath, mfJSON, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListModelsSnapshotCacheInvalidation(t *testing.T) {
	root := t.TempDir()
	t.Setenv("OLLAMAX_MODELS", root)
	ctx := context.Background()

	// Test fingerprint invalidation with TTL=0 so each call re-checks Lstat.
	oldTTL := listModelsCacheTTL
	t.Cleanup(func() { listModelsCacheTTL = oldTTL })

	// Phase A: TTL window returns snapshot without re-checking disk.
	writeListTestModel(t, root, "alpha:latest", "llama", "Q4_K_M")
	listModelsCacheTTL = 30 * time.Second
	first, err := listModels(ctx)
	if err != nil || len(first) != 1 {
		t.Fatalf("initial list: %v (%d models)", err, len(first))
	}
	writeListTestModel(t, root, "ttl-test:latest", "phi", "Q4_K_M")
	cachedDuringTTL, err := listModels(ctx)
	if err != nil || len(cachedDuringTTL) != 1 {
		t.Fatalf("expected snapshot reuse within TTL, got %d models (err=%v)", len(cachedDuringTTL), err)
	}
	_ = os.Remove(filepath.Join(root, "manifests", filepath.FromSlash(model.ParseName("ttl-test:latest").Filepath())))

	// Phase B: TTL=0 -> fingerprint changes invalidate immediately.
	listModelsCacheTTL = 0

	first, err = listModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || first[0].Details.Family != "llama" {
		t.Fatalf("unexpected first list: %+v", first)
	}

	// Ensure filesystem mtime advances beyond granularity.
	time.Sleep(30 * time.Millisecond)

	// Rewrite with a different family; fingerprint must change and bust cache.
	writeListTestModel(t, root, "alpha:latest", "mistral", "Q8_0")
	second, err := listModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 || second[0].Details.Family != "mistral" {
		t.Fatalf("stale cache returned after manifest rewrite: %+v", second)
	}

	// Add a second model -> fingerprint changes again.
	writeListTestModel(t, root, "beta:latest", "gemma", "Q4_K_M")
	third, err := listModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(third) != 2 {
		t.Fatalf("expected 2 models after addition, got %d", len(third))
	}

	// Remove one -> cache must invalidate on deletion too.
	n := model.ParseName("beta:latest")
	_ = os.Remove(filepath.Join(root, "manifests", filepath.FromSlash(n.Filepath())))
	fourth, err := listModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(fourth) != 1 {
		t.Fatalf("expected 1 model after deletion, got %d", len(fourth))
	}
}

func BenchmarkListModelsSnapshot(b *testing.B) {
	// Benchmarks cannot use t.TempDir in parallel with t.Setenv restrictions? Use b.TempDir.
	root := b.TempDir()
	b.Setenv("OLLAMAX_MODELS", root)
	for i := 0; i < 20; i++ {
		writeListTestModel(b, root, fmt.Sprintf("m%d:latest", i), "llama", "Q4_K_M")
	}
	ctx := context.Background()

	// Warm cache.
	if _, err := listModels(ctx); err != nil {
		b.Fatal(err)
	}

	b.Run("uncached_compute", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := computeListModels(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("cached_listModels", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, err := listModels(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
}
