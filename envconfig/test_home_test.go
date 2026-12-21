package envconfig

import "testing"

func setTestHome(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("OLLAMAX_MODELS", "")
	t.Setenv("OLLAMA_MODELS", "")
	ReloadServerConfig()
}
