package cmd

import "testing"

func TestDeriveImportNames(t *testing.T) {
	cases := []struct {
		path, wantName, wantTag string
	}{
		{"C:/dl/Qwen3-0.6B-Q4_K_M.gguf", "qwen3-0.6b", "q4_k_m"},
		{"qwen2.5-1.5b-instruct-q4_k_m.gguf", "qwen2.5-1.5b-instruct", "q4_k_m"},
		{"model.gguf", "model", "latest"},
		{"Llama-3.2-1B.gguf", "llama-3.2-1b", "latest"},
	}
	for _, tc := range cases {
		n, tag := deriveImportNames(tc.path)
		if n != tc.wantName || tag != tc.wantTag {
			t.Errorf("deriveImportNames(%q) = (%q, %q), want (%q, %q)", tc.path, n, tag, tc.wantName, tc.wantTag)
		}
	}
}

func TestLocalFeaturesCommandsRegistered(t *testing.T) {
	root := NewCLI()
	want := []string{"hf", "convert", "store", "import", "engines", "plugins", "models", "config", "chats"}
	seen := map[string]bool{}
	for _, c := range root.Commands() {
		seen[c.Name()] = true
	}
	for _, w := range want {
		if !seen[w] {
			t.Errorf("expected command %q to be registered on ollamax root", w)
		}
	}
}
