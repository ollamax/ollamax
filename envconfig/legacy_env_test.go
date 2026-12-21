package envconfig

import "testing"

func TestVarLegacyFallback(t *testing.T) {
	// New name wins when both are set.
	t.Setenv("OLLAMAX_TEST_FALLBACK_KEY", "new")
	t.Setenv("OLLAMA_TEST_FALLBACK_KEY", "old")
	if got := Var("OLLAMAX_TEST_FALLBACK_KEY"); got != "new" {
		t.Fatalf("new name should win: got %q", got)
	}

	// Legacy name is used when the new one is absent.
	t.Setenv("OLLAMAX_TEST_FALLBACK_KEY2", "")
	t.Setenv("OLLAMA_TEST_FALLBACK_KEY2", "legacy-value")
	if got := Var("OLLAMAX_TEST_FALLBACK_KEY2"); got != "legacy-value" {
		t.Fatalf("legacy fallback: got %q, want legacy-value", got)
	}

	// Neither set -> empty.
	if got := Var("OLLAMAX_TEST_FALLBACK_KEY3"); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
}

func TestVarNonOllamaxKeyUnaffected(t *testing.T) {
	// A key without the OLLAMAX_ prefix must not be remapped.
	t.Setenv("MODELSCOPE_API_TOKEN", "token-value")
	if got := Var("MODELSCOPE_API_TOKEN"); got != "token-value" {
		t.Fatalf("got %q, want token-value", got)
	}
}
