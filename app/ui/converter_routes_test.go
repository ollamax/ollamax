//go:build windows || darwin

package ui

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ollamax/ollamax/converter"
)

func TestConverterRoutesStatusInspectAndErrors(t *testing.T) {
	t.Setenv("OLLAMAX_TOOLS_DIR", t.TempDir())
	s := &Server{Token: "test-token", Converter: converter.NewManager()}

	// Status endpoint returns both engines and the quantization list.
	rr := hfRequest(t, s, http.MethodGet, "/api/v1/converter/status?refresh=1", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status code = %d body=%s", rr.Code, rr.Body.String())
	}
	var env converter.Environment
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Engines) != 2 || len(env.Quantizations) == 0 {
		t.Errorf("unexpected environment: %+v", env)
	}

	// Inspect a HuggingFace-style directory.
	modelDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(modelDir, "config.json"), []byte(`{"architectures":["Qwen3ForCausalLM"],"torch_dtype":"bfloat16"}`), 0o644)
	_ = os.WriteFile(filepath.Join(modelDir, "model.safetensors"), make([]byte, 4096), 0o644)
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/converter/inspect", map[string]string{"input": modelDir})
	if rr.Code != http.StatusOK {
		t.Fatalf("inspect code = %d body=%s", rr.Code, rr.Body.String())
	}
	var insp converter.InspectResult
	if err := json.Unmarshal(rr.Body.Bytes(), &insp); err != nil {
		t.Fatal(err)
	}
	if !insp.LooksLikeHF || insp.Architecture != "Qwen3ForCausalLM" || insp.TotalBytes != 4096 {
		t.Errorf("inspect result = %+v", insp)
	}

	// Inspect errors surface as 400 with an error message.
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/converter/inspect", map[string]string{"input": filepath.Join(t.TempDir(), "nope")})
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"error"`) {
		t.Errorf("inspect missing path = %d %s", rr.Code, rr.Body.String())
	}

	// Starting a job with an invalid input fails with 400.
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/converter/jobs", map[string]string{
		"engine": "llamacpp", "input": filepath.Join(t.TempDir(), "missing"), "quant": "q4_k_m",
	})
	if rr.Code != http.StatusBadRequest {
		t.Errorf("start invalid job code = %d body=%s", rr.Code, rr.Body.String())
	}

	// Unknown job → 404.
	rr = hfRequest(t, s, http.MethodGet, "/api/v1/converter/jobs/nope", nil)
	if rr.Code != http.StatusNotFound {
		t.Errorf("unknown job code = %d", rr.Code)
	}
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/converter/jobs/nope/cancel", nil)
	if rr.Code != http.StatusNotFound {
		t.Errorf("cancel unknown job code = %d", rr.Code)
	}
}

func TestImportLocalGGUFRequiresAllowedRoot(t *testing.T) {
	fake := newFakeOllama(t)
	t.Setenv("OLLAMAX_HOST", fake.srv.URL)
	t.Setenv("OLLAMAX_TOOLS_DIR", t.TempDir())
	convDir := t.TempDir()
	t.Setenv("OLLAMAX_CONVERSIONS_DIR", convDir)
	t.Setenv("OLLAMAX_HF_DOWNLOADS", t.TempDir())
	s := &Server{Token: "test-token", Converter: converter.NewManager()}

	ggufData := append([]byte("GGUF"), []byte("converted-weights")...)
	outside := filepath.Join(t.TempDir(), "outside.gguf")
	_ = os.WriteFile(outside, ggufData, 0o644)
	rr := hfRequest(t, s, http.MethodPost, "/api/v1/models/import-local", map[string]any{
		"path": outside, "author": "tester", "name": "conv", "tag": "q4_k_m",
	})
	if rr.Code != http.StatusForbidden {
		t.Fatalf("outside path status = %d body=%s, want 403", rr.Code, rr.Body.String())
	}

	jobDir := filepath.Join(convDir, "cv1-demo")
	_ = os.MkdirAll(jobDir, 0o755)
	inside := filepath.Join(jobDir, "demo.Q4_K_M.gguf")
	_ = os.WriteFile(inside, ggufData, 0o644)
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/models/import-local", map[string]any{
		"path": inside, "author": "tester", "name": "conv", "tag": "q4_k_m",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("inside path status = %d body=%s", rr.Code, rr.Body.String())
	}
	var resp ImportGGUFResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if resp.Model != "tester/conv:q4_k_m" {
		t.Errorf("imported model = %q", resp.Model)
	}

	// Path traversal out of the conversions dir is rejected.
	rr = hfRequest(t, s, http.MethodPost, "/api/v1/models/import-local", map[string]any{
		"path": filepath.Join(convDir, "..", filepath.Base(outside)), "author": "tester", "name": "conv2", "tag": "latest",
	})
	if rr.Code != http.StatusForbidden {
		t.Errorf("traversal status = %d, want 403", rr.Code)
	}
}
