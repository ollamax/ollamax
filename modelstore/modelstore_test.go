package modelstore

import (
	"path/filepath"
	"testing"
)

func TestGroupVariantsShards(t *testing.T) {
	files := []File{
		{Path: "DeepSeek-R1-Q4_K_M/DeepSeek-R1-Q4_K_M-00003-of-00003.gguf", Size: 30},
		{Path: "DeepSeek-R1-Q4_K_M/DeepSeek-R1-Q4_K_M-00001-of-00003.gguf", Size: 10},
		{Path: "DeepSeek-R1-Q4_K_M/DeepSeek-R1-Q4_K_M-00002-of-00003.gguf", Size: 20},
		{Path: "DeepSeek-R1-BF16.gguf", Size: 100},
	}
	variants := GroupVariants(files)
	if len(variants) != 2 {
		t.Fatalf("expected 2 variants, got %d", len(variants))
	}
	sharded := variants[0]
	if sharded.Quant != "Q4_K_M" || len(sharded.Files) != 3 || sharded.TotalSize != 60 {
		t.Fatalf("unexpected sharded variant: %+v", sharded)
	}
	if sharded.Files[0].Path != "DeepSeek-R1-Q4_K_M/DeepSeek-R1-Q4_K_M-00001-of-00003.gguf" {
		t.Fatalf("shards not sorted: %+v", sharded.Files)
	}
	if variants[1].Quant != "BF16" {
		t.Fatalf("unexpected second variant: %+v", variants[1])
	}
}

func TestQuant(t *testing.T) {
	cases := map[string]string{
		"model-Q8_0.gguf":                  "Q8_0",
		"model.IQ4_XS-00001-of-00002.gguf": "IQ4_XS",
		"model-f16.gguf":                   "F16",
	}
	for file, want := range cases {
		if got := Quant(file); got != want {
			t.Errorf("Quant(%q) = %q, want %q", file, got, want)
		}
	}
}

func TestResolveJobTargetRejectsPathTraversal(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		repo  string
		quant string
		files []string
	}{
		{"../../escape/model", "Q4_K_M", []string{"model.gguf"}},
		{"owner/model", "../../../../tmp/pwn", []string{"model.gguf"}},
		{"owner/../../model", "Q4_K_M", []string{"model.gguf"}},
		{"owner/model", "Q4_K_M", []string{"../../etc/passwd"}},
	}
	for _, c := range cases {
		if _, _, _, _, err := resolveJobTarget(c.repo, c.files, c.quant, root); err == nil {
			t.Errorf("resolveJobTarget(%q, %q, %q) should reject traversal", c.repo, c.quant, c.files)
		}
	}
	if _, _, _, path, err := resolveJobTarget("owner/model", []string{"model.gguf"}, "Q4_K_M", root); err != nil {
		t.Errorf("valid resolveJobTarget failed: %v", err)
	} else if filepath.Base(path) != "Q4_K_M" {
		t.Errorf("unexpected target path %q", path)
	}
}
