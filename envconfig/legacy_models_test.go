package envconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModelsFallsBackToLegacyDir(t *testing.T) {
	home := t.TempDir()
	legacy := filepath.Join(home, ".ollama", "models")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	setTestHome(t, home)

	if got := Models(); got != legacy {
		t.Fatalf("Models() = %q, want legacy dir %q", got, legacy)
	}
}

func TestModelsPrefersNewDir(t *testing.T) {
	home := t.TempDir()
	legacy := filepath.Join(home, ".ollama", "models")
	newDir := filepath.Join(home, ".ollamax", "models")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}
	setTestHome(t, home)

	if got := Models(); got != newDir {
		t.Fatalf("Models() = %q, want new dir %q", got, newDir)
	}
}

func TestModelsEnvOverrideWins(t *testing.T) {
	home := t.TempDir()
	legacy := filepath.Join(home, ".ollama", "models")
	os.MkdirAll(legacy, 0o755)
	setTestHome(t, home)
	custom := filepath.Join(home, "custom-models")
	t.Setenv("OLLAMAX_MODELS", custom)

	if got := Models(); got != custom {
		t.Fatalf("Models() = %q, want env override %q", got, custom)
	}
}
