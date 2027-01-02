//go:build !(windows || darwin)

package cmd

import "github.com/ollamax/ollamax/envconfig"

func persistModelsDirToDesktopStore(string) error { return nil }

func desktopModelsRootForCLI() string {
	return envconfig.Models()
}

func desktopServeEnvForCLI() []string {
	return nil
}
