package engineplugins

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestPackReleaseMatchesPinnedLlamaVersion(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "LLAMA_CPP_VERSION"))
	if err != nil {
		t.Fatalf("read LLAMA_CPP_VERSION: %v", err)
	}
	if got := strings.TrimSpace(string(data)); got != PackRelease {
		t.Errorf("PackRelease = %q, LLAMA_CPP_VERSION = %q; keep them in sync", PackRelease, got)
	}
}

func TestCatalogWellFormed(t *testing.T) {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		t.Skip("catalog is only populated for windows/amd64")
	}
	specs := Catalog()
	if len(specs) == 0 {
		t.Fatal("expected acceleration packs on windows/amd64")
	}
	seen := map[string]bool{}
	for _, spec := range specs {
		if spec.ID == "" || spec.Name == "" || spec.Backend == "" || spec.Asset == "" {
			t.Errorf("incomplete pack spec: %+v", spec)
		}
		if seen[spec.ID] {
			t.Errorf("duplicate pack id %q", spec.ID)
		}
		seen[spec.ID] = true
		if len(spec.SHA256) != 64 || spec.SHA256 != strings.ToLower(spec.SHA256) || strings.Trim(spec.SHA256, "0123456789abcdef") != "" {
			t.Errorf("pack %s has invalid sha256 %q", spec.ID, spec.SHA256)
		}
		if spec.Size <= 0 {
			t.Errorf("pack %s has non-positive size", spec.ID)
		}
		if (spec.RuntimeAsset == "") != (spec.RuntimeSHA256 == "") {
			t.Errorf("pack %s runtime asset/sha inconsistent", spec.ID)
		}
		if spec.EngineID == "" || spec.EngineID != deriveID(spec.Asset) {
			t.Errorf("pack %s engine id = %q", spec.ID, spec.EngineID)
		}
	}
	for _, id := range []string{"vulkan", "cuda12", "cuda13", "cpu"} {
		if seen[id] {
			continue
		}
		t.Errorf("catalog missing pack %q", id)
	}
	for _, id := range []string{"rocm", "sycl"} {
		if seen[id] {
			t.Errorf("catalog should not include non-bundled pack %q", id)
		}
	}
	// CUDA packs must ship their cudart runtime.
	for _, spec := range specs {
		if strings.HasPrefix(spec.ID, "cuda") && spec.RuntimeAsset == "" {
			t.Errorf("cuda pack %s has no runtime asset", spec.ID)
		}
	}
}

func buildTestZip(t *testing.T, files map[string]string) ([]byte, string, int64) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:]), int64(buf.Len())
}

func serveZip(t *testing.T, payload []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		http.ServeContent(w, r, "pack.zip", time.Unix(1700000000, 0), bytes.NewReader(payload))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func waitPackJob(t *testing.T, pm *PackManager, id, want string, timeout time.Duration) PackJob {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		job, ok := pm.Get(id)
		if !ok {
			t.Fatalf("pack job %s vanished", id)
		}
		if job.Status == want {
			return job
		}
		if job.Status == PackStatusError && want != PackStatusError {
			t.Fatalf("pack job failed: %s", job.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
	job, _ := pm.Get(id)
	t.Fatalf("pack job status = %s, want %s (error=%q)", job.Status, want, job.Error)
	return PackJob{}
}

func TestPackManagerDownloadsInstallsWithRuntime(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("HOME", root)

	mainZip, mainSum, mainSize := buildTestZip(t, map[string]string{
		"llama-server.exe": "fake-server",
		"llama-server":     "fake-server",
		"ggml-vulkan.dll":  "fake-backend",
	})
	runtimeZip, rtSum, rtSize := buildTestZip(t, map[string]string{
		"cublas64_12.dll": "fake-cuda-runtime",
	})
	rtSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "cudart-test-win-cuda-12.4-x64.zip") {
			http.ServeContent(w, r, "cudart.zip", time.Unix(1700000000, 0), bytes.NewReader(runtimeZip))
			return
		}
		http.ServeContent(w, r, "main.zip", time.Unix(1700000000, 0), bytes.NewReader(mainZip))
	}))
	t.Cleanup(rtSrv.Close)
	t.Setenv("OLLAMAX_ENGINE_PACK_BASE_URL", rtSrv.URL)

	asset := "llama-b13494-bin-win-test-vulkan-x64.zip"
	spec := PackSpec{
		ID:            "test-vulkan",
		Name:          "Test Vulkan Pack",
		Backend:       "vulkan",
		Asset:         asset,
		Size:          mainSize,
		SHA256:        mainSum,
		RuntimeAsset:  "cudart-test-win-cuda-12.4-x64.zip",
		RuntimeSize:   rtSize,
		RuntimeSHA256: rtSum,
		EngineID:      deriveID(asset),
	}
	pm := NewPackManager()
	pm.Catalog = []PackSpec{spec}
	pm.CacheDir = t.TempDir()

	job, err := pm.Start("test-vulkan")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	done := waitPackJob(t, pm, job.ID, PackStatusDone, 15*time.Second)
	if done.Engine == nil {
		t.Fatal("done job has no engine")
	}
	if done.Engine.ID != spec.EngineID {
		t.Errorf("engine id = %q, want %q", done.Engine.ID, spec.EngineID)
	}
	if done.Engine.Name != "Test Vulkan Pack" || done.Engine.Backend != "vulkan" || done.Engine.Release != PackRelease {
		t.Errorf("engine manifest = %+v", done.Engine.Manifest)
	}
	if done.Engine.Status != StatusOK {
		t.Errorf("engine status = %q error=%q", done.Engine.Status, done.Engine.Error)
	}
	// UserRoot prefers LOCALAPPDATA (set to root above) on every platform.
	engineDir := filepath.Join(root, "Ollamax", "plugins", "engines", spec.EngineID)
	for _, name := range []string{exeName(), "ggml-vulkan.dll", "cublas64_12.dll"} {
		if _, err := os.Stat(filepath.Join(engineDir, name)); err != nil {
			t.Errorf("installed pack missing %s: %v", name, err)
		}
	}
	if got, ok := Get(spec.EngineID); !ok || got.Name != "Test Vulkan Pack" {
		t.Errorf("Get(%s) = %+v ok=%v", spec.EngineID, got, ok)
	}

	// Second install of the same pack is rejected.
	if _, err := pm.Start("test-vulkan"); err == nil || !strings.Contains(err.Error(), "already installed") {
		t.Errorf("expected already-installed error, got %v", err)
	}
}

func TestPackManagerChecksumMismatchFails(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("HOME", root)
	zipData, _, _ := buildTestZip(t, map[string]string{"llama-server.exe": "x", "llama-server": "x"})
	srv := serveZip(t, zipData)
	t.Setenv("OLLAMAX_ENGINE_PACK_BASE_URL", srv.URL)

	pm := NewPackManager()
	pm.CacheDir = t.TempDir()
	pm.Catalog = []PackSpec{{
		ID:       "bad",
		Name:     "Bad",
		Backend:  "cpu",
		Asset:    "bad.zip",
		Size:     int64(len(zipData)),
		SHA256:   strings.Repeat("0", 64),
		EngineID: deriveID("bad.zip"),
	}}
	job, err := pm.Start("bad")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	failed := waitPackJob(t, pm, job.ID, PackStatusError, 10*time.Second)
	if failed.Error == "" {
		t.Error("expected error message for checksum mismatch")
	}
	if _, ok := Get(deriveID("bad.zip")); ok {
		t.Error("engine must not be installed on checksum mismatch")
	}
}

func TestInstallPackRejectsZipSlip(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("HOME", root)
	zipData, sum, size := buildTestZip(t, map[string]string{
		"llama-server.exe":      "x",
		"llama-server":          "x",
		"../escaped-marker.txt": "evil",
	})
	path := filepath.Join(t.TempDir(), "evil.zip")
	if err := os.WriteFile(path, zipData, 0o644); err != nil {
		t.Fatal(err)
	}
	spec := PackSpec{ID: "evil", Name: "Evil", Backend: "cpu", Asset: "evil.zip", Size: size, SHA256: sum, EngineID: deriveID("evil.zip")}
	if _, err := InstallPack(spec, spec.EngineID, path, ""); err == nil {
		t.Fatal("expected zip slip entry to be rejected")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escaped-marker.txt")); err == nil {
		t.Error("zip slip wrote a file outside the engine directory")
	}
}

func TestPackSourcesOfficialFirstAndSafeOverrides(t *testing.T) {
	t.Setenv("OLLAMAX_ENGINE_PACK_BASE_URL", "")
	sources := PackSources("pack.zip")
	if len(sources) == 0 || !strings.HasPrefix(sources[0], "https://github.com/ggml-org/llama.cpp/") {
		t.Fatalf("official GitHub source must come first, got %v", sources)
	}
	for _, s := range sources {
		if strings.Contains(s, "modelscope.cn") {
			t.Fatalf("personal dataset must not be a default source: %s", s)
		}
	}

	t.Setenv("OLLAMAX_ENGINE_PACK_BASE_URL", "http://evil.example.com/packs")
	if got := PackSources("pack.zip"); got != nil {
		t.Fatalf("non-loopback http override must be rejected, got %v", got)
	}
	t.Setenv("OLLAMAX_ENGINE_PACK_BASE_URL", "https://mirror.example.com/packs")
	if got := PackSources("pack.zip"); len(got) != 1 || got[0] != "https://mirror.example.com/packs/pack.zip" {
		t.Fatalf("https override = %v", got)
	}
}
