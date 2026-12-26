//go:build windows || darwin

package ui

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ollamax/ollamax/engineplugins"
)

func buildEnginePackZip(t *testing.T) ([]byte, string, int64) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"llama-server.exe": "fake-server",
		"llama-server":     "fake-server",
		"ggml-vulkan.dll":  "fake-backend",
	} {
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

func TestEnginePacksRoutesInstallFlow(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("HOME", root)
	zipData, sum, size := buildEnginePackZip(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "pack.zip", time.Unix(1700000000, 0), bytes.NewReader(zipData))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("OLLAMAX_ENGINE_PACK_BASE_URL", srv.URL)

	asset := "llama-b13494-bin-win-test-vulkan-x64.zip"
	engineID := strings.TrimSuffix(asset, ".zip")
	spec := engineplugins.PackSpec{
		ID:          "vulkan",
		Name:        "Vulkan Test",
		Backend:     "vulkan",
		Description: "test pack",
		Asset:       asset,
		Size:        size,
		SHA256:      sum,
		EngineID:    engineID,
	}
	pm := engineplugins.NewPackManager()
	pm.Catalog = []engineplugins.PackSpec{spec}
	pm.CacheDir = t.TempDir()
	s := &Server{Token: "test-token", EnginePacks: pm}

	// 1. Catalog lists the pack as not installed.
	rr := hfRequest(t, s, http.MethodGet, "/api/v1/plugins/engine-packs", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("list packs status = %d body=%s", rr.Code, rr.Body.String())
	}
	var list struct {
		Release string `json:"release"`
		Packs   []struct {
			ID        string `json:"id"`
			Installed bool   `json:"installed"`
			EngineID  string `json:"engineId"`
		} `json:"packs"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Release != engineplugins.PackRelease || len(list.Packs) != 1 || list.Packs[0].Installed {
		t.Fatalf("unexpected pack list: %+v", list)
	}

	// 2. Start install and poll the job until done.
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/plugins/engine-packs/vulkan/install", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("install status = %d body=%s", rr.Code, rr.Body.String())
	}
	var job engineplugins.PackJob
	if err := json.Unmarshal(rr.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for job.Status != engineplugins.PackStatusDone && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		rr = hfRequest(t, s, http.MethodGet, "/api/v1/plugins/engine-packs/jobs/"+job.ID, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("get job status = %d body=%s", rr.Code, rr.Body.String())
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &job); err != nil {
			t.Fatal(err)
		}
	}
	if job.Status != engineplugins.PackStatusDone {
		t.Fatalf("job did not finish: %+v", job)
	}
	if job.Engine == nil || job.Engine.ID != engineID {
		t.Fatalf("job engine = %+v", job.Engine)
	}

	// 3. Catalog now reports the pack as installed.
	rr = hfRequest(t, s, http.MethodGet, "/api/v1/plugins/engine-packs", nil)
	_ = json.Unmarshal(rr.Body.Bytes(), &list)
	if len(list.Packs) != 1 || !list.Packs[0].Installed {
		t.Fatalf("pack should be installed now: %+v", list)
	}

	// 4. Installing again is rejected with 400; unknown job is 404.
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/plugins/engine-packs/vulkan/install", nil)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("duplicate install status = %d, want 400", rr.Code)
	}
	rr = hfRequest(t, s, http.MethodGet, "/api/v1/plugins/engine-packs/jobs/nope", nil)
	if rr.Code != http.StatusNotFound {
		t.Errorf("unknown job status = %d, want 404", rr.Code)
	}
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/plugins/engine-packs/does-not-exist/install", nil)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("unknown pack status = %d, want 400", rr.Code)
	}
}
