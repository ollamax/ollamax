package server

import (
	"testing"

	"github.com/ollamax/ollamax/envconfig"
)

func setTestHome(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("OLLAMAX_MODELS", "")
	envconfig.ReloadServerConfig()
}
