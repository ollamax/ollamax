//go:build windows || darwin

package cmd

import (
	"github.com/ollamax/ollamax/app/store"
	"github.com/ollamax/ollamax/envconfig"
)

// desktopModelsRootForCLI returns the models directory configured in the
// shared desktop settings database (authoritative), falling back to envconfig.
func persistModelsDirToDesktopStore(dir string) error {
	st := &store.Store{}
	defer st.Close()
	s, err := st.Settings()
	if err != nil {
		return err
	}
	s.Models = dir
	return st.SetSettings(s)
}

func desktopModelsRootForCLI() string {
	st := &store.Store{}
	defer st.Close()
	if s, err := st.Settings(); err == nil && s.Models != "" {
		return s.Models
	}
	return envconfig.Models()
}

// desktopServeEnvForCLI returns OLLAMAX_* env overrides matching what the GUI
// passes to its managed inference daemon (settings-authoritative model dir and
// cloud opt-in default).
func desktopServeEnvForCLI() []string {
	env := map[string]string{}
	st := &store.Store{}
	defer st.Close()
	if s, err := st.Settings(); err == nil && s.Models != "" {
		env["OLLAMAX_MODELS"] = s.Models
	}
	if disabled, err := st.CloudDisabled(); err == nil && disabled {
		env["OLLAMAX_NO_CLOUD"] = "1"
	}
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	return out
}
