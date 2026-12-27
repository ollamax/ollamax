package converter

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureConverterUnpacksEmbeddedScripts(t *testing.T) {
	toolsDir := t.TempDir()
	t.Setenv("OLLAMAX_TOOLS_DIR", toolsDir)

	dir, err := EnsureConverter()
	if err != nil {
		t.Fatalf("EnsureConverter: %v", err)
	}
	if !strings.HasPrefix(dir, toolsDir) {
		t.Errorf("converter dir %q not under tools dir %q", dir, toolsDir)
	}
	for _, rel := range []string{
		"convert_hf_to_gguf.py",
		filepath.Join("conversion", "__init__.py"),
		filepath.Join("conversion", "base.py"),
		filepath.Join("gguf-py", "gguf", "__init__.py"),
	} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Errorf("missing unpacked file %s: %v", rel, err)
		}
	}
	// Second call is idempotent and returns the same directory.
	dir2, err := EnsureConverter()
	if err != nil || dir2 != dir {
		t.Fatalf("second EnsureConverter = %q, %v", dir2, err)
	}
}

func TestDriverPathWritesScript(t *testing.T) {
	toolsDir := t.TempDir()
	t.Setenv("OLLAMAX_TOOLS_DIR", toolsDir)
	path, err := DriverPath()
	if err != nil {
		t.Fatalf("DriverPath: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read driver: %v", err)
	}
	for _, marker := range []string{"OLLAMAX_STAGE:", "OLLAMAX_OUTPUT:", "unsloth_zoo.llama_cpp"} {
		if !strings.Contains(string(data), marker) {
			t.Errorf("driver script missing marker %q", marker)
		}
	}
}

func writeTestHFModel(t *testing.T, withShards int) string {
	t.Helper()
	dir := t.TempDir()
	cfg := `{"architectures":["Qwen3ForCausalLM"],"model_type":"qwen3","torch_dtype":"bfloat16"}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if withShards > 0 {
		for i := 1; i <= withShards; i++ {
			name := filepath.Join(dir, "model-0000"+string(rune('0'+i))+"-of-0000"+string(rune('0'+withShards))+".safetensors")
			if err := os.WriteFile(name, make([]byte, 1024), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	if err := os.WriteFile(filepath.Join(dir, "model.safetensors"), make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestInspectHFDirectoryAndGGUF(t *testing.T) {
	dir := writeTestHFModel(t, 0)
	res, err := Inspect(dir)
	if err != nil {
		t.Fatalf("Inspect dir: %v", err)
	}
	if !res.IsDir || !res.LooksLikeHF || res.IsGGUF {
		t.Errorf("unexpected flags: %+v", res)
	}
	if res.Architecture != "Qwen3ForCausalLM" || res.Dtype != "bfloat16" || res.Format != "safetensors" {
		t.Errorf("metadata = %+v", res)
	}
	if res.TotalBytes != 2048 || res.FileCount != 1 {
		t.Errorf("size/count = %d/%d", res.TotalBytes, res.FileCount)
	}

	sharded := writeTestHFModel(t, 3)
	res, err = Inspect(sharded)
	if err != nil {
		t.Fatalf("Inspect sharded: %v", err)
	}
	if res.ShardCount != 3 || res.TotalBytes != 3*1024 || res.FileCount != 3 {
		t.Errorf("sharded inspect = %+v", res)
	}

	ggufPath := filepath.Join(t.TempDir(), "My-Model.Q4_K_M.gguf")
	if err := os.WriteFile(ggufPath, append([]byte("GGUF"), make([]byte, 64)...), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = Inspect(ggufPath)
	if err != nil {
		t.Fatalf("Inspect gguf: %v", err)
	}
	if !res.IsGGUF || res.Format != "gguf" || res.ModelName != "My-Model.Q4_K_M" || res.TotalBytes != 68 {
		t.Errorf("gguf inspect = %+v", res)
	}
}

func TestInspectErrors(t *testing.T) {
	if _, err := Inspect(""); err == nil {
		t.Error("expected error for empty path")
	}
	if _, err := Inspect(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("expected error for missing path")
	}
	emptyDir := t.TempDir()
	if _, err := Inspect(emptyDir); err == nil || !strings.Contains(err.Error(), "config.json") {
		t.Errorf("expected config.json error, got %v", err)
	}
	badFile := filepath.Join(t.TempDir(), "model.txt")
	_ = os.WriteFile(badFile, []byte("GGUF"), 0o644)
	if _, err := Inspect(badFile); err == nil {
		t.Error("expected error for non-gguf file")
	}
	fakeGGUF := filepath.Join(t.TempDir(), "fake.gguf")
	_ = os.WriteFile(fakeGGUF, []byte("NOPE"), 0o644)
	if _, err := Inspect(fakeGGUF); err == nil || !strings.Contains(err.Error(), "GGUF") {
		t.Errorf("expected GGUF magic error, got %v", err)
	}
	noWeights := t.TempDir()
	_ = os.WriteFile(filepath.Join(noWeights, "config.json"), []byte(`{"architectures":["X"]}`), 0o644)
	if _, err := Inspect(noWeights); err == nil || !strings.Contains(err.Error(), "权重") {
		t.Errorf("expected missing weights error, got %v", err)
	}
}

func TestDetectReportsUnavailableEnginesWithoutPython(t *testing.T) {
	toolsDir := t.TempDir()
	emptyPath := t.TempDir()
	fakeQuantizer := filepath.Join(t.TempDir(), "llama-quantize")
	if err := os.WriteFile(fakeQuantizer, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OLLAMAX_TOOLS_DIR", toolsDir)
	t.Setenv("PATH", emptyPath)
	t.Setenv("OLLAMAX_PYTHON", "")
	t.Setenv("OLLAMAX_LLAMA_QUANTIZE", fakeQuantizer)

	env := Detect(context.Background(), true)
	if len(env.Engines) != 2 {
		t.Fatalf("expected 2 engines, got %+v", env.Engines)
	}
	for _, e := range env.Engines {
		if e.Available {
			t.Errorf("engine %s should be unavailable without python: %+v", e.ID, e)
		}
		if e.Detail == "" {
			t.Errorf("engine %s has empty detail", e.ID)
		}
	}
	if len(env.Pythons) != 0 {
		t.Errorf("expected no pythons, got %+v", env.Pythons)
	}
	if !env.ConverterReady || !env.QuantizerReady {
		t.Errorf("converter/quantizer should be ready: %+v", env)
	}
	if env.Recommended != EngineLlamaCpp {
		t.Errorf("recommended = %q", env.Recommended)
	}
	if len(env.Quantizations) != len(Quantizations) {
		t.Errorf("quantizations = %v", env.Quantizations)
	}
}

func TestStartRejectsInvalidRequests(t *testing.T) {
	t.Setenv("OLLAMAX_TOOLS_DIR", t.TempDir())
	m := NewManager()

	if _, err := m.Start(StartOptions{Engine: "nope", Input: "x"}); err == nil {
		t.Error("expected error for unknown engine")
	}
	if _, err := m.Start(StartOptions{Engine: EngineLlamaCpp, Input: "x", Quant: "q9_9"}); err == nil {
		t.Error("expected error for unsupported quantization")
	}
	if _, err := m.Start(StartOptions{Engine: EngineLlamaCpp, Input: filepath.Join(t.TempDir(), "missing"), Quant: "q4_k_m"}); err == nil {
		t.Error("expected error for missing input")
	}

	ggufPath := filepath.Join(t.TempDir(), "model.gguf")
	_ = os.WriteFile(ggufPath, append([]byte("GGUF"), make([]byte, 16)...), 0o644)
	if _, err := m.Start(StartOptions{Engine: EngineUnsloth, Input: ggufPath, Quant: "q4_k_m"}); err == nil || !strings.Contains(err.Error(), "GGUF") {
		t.Errorf("expected gguf/unsloth rejection, got %v", err)
	}
}

func TestSanitizeModelName(t *testing.T) {
	cases := map[string]string{
		"Qwen3-0.6B":             "qwen3-0.6b",
		"  My Model (v2) ":       "my-model-v2",
		`C:\models\Llama-3.2-1B`: "llama-3.2-1b",
		"model.Q4_K_M.gguf":      "model.q4_k_m",
		"中文模型":                   "",
		"../weird/../name":       "name",
		"":                       "",
	}
	for in, want := range cases {
		if got := sanitizeModelName(in); got != want {
			t.Errorf("sanitizeModelName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSplitCRLF(t *testing.T) {
	input := "a\nb\r\nc\rd"
	var got []string
	sc := bufio.NewScanner(strings.NewReader(input))
	sc.Split(splitCRLF)
	for sc.Scan() {
		got = append(got, sc.Text())
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(got) != 4 || got[0] != "a" || got[1] != "b" || got[2] != "c" || got[3] != "d" {
		t.Errorf("split lines = %#v", got)
	}
}

func TestNextOutputDirFriendlyAndCollisionSafe(t *testing.T) {
	root := t.TempDir()
	first, err := nextOutputDir(root, "qwen3-0.6b", "q4_k_m")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "qwen3-0.6b-Q4_K_M"); first != want {
		t.Fatalf("first = %q, want %q", first, want)
	}
	second, err := nextOutputDir(root, "qwen3-0.6b", "q4_k_m")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "qwen3-0.6b-Q4_K_M-2"); second != want {
		t.Fatalf("second = %q, want %q", second, want)
	}
	if _, err := nextOutputDir("relative/dir", "m", "q4_k_m"); err == nil {
		t.Fatal("expected error for relative output dir")
	}
}
