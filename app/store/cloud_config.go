//go:build windows || darwin

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ollamax/ollamax/envconfig"
)

const serverConfigFilename = "server.json"

type serverConfig struct {
	DisableOllamaxCloud bool `json:"disable_ollamax_cloud,omitempty"`
}

// CloudDisabled returns whether cloud features should be disabled.
// The source of truth is: OLLAMAX_NO_CLOUD OR ~/.ollamax/server.json:disable_ollamax_cloud.
func (s *Store) CloudDisabled() (bool, error) {
	disabled, _, err := s.CloudStatus()
	return disabled, err
}

// CloudStatus returns whether cloud is disabled and the source of that decision.
// Source is one of: "none", "env", "config", "both".
func (s *Store) CloudStatus() (bool, string, error) {
	if err := s.ensureDB(); err != nil {
		return false, "", err
	}

	configDisabled, explicitConfig, err := readServerConfigCloudDisabled()
	if err != nil {
		return false, "", err
	}

	envDisabled := envconfig.NoCloudEnv()
	disabled := envDisabled || configDisabled
	// Only explicit config flags contribute to source reporting; the implicit
	// opt-in default is reported as "default".
	source := cloudStatusSource(envDisabled, explicitConfig && configDisabled)
	if disabled && !envDisabled && !explicitConfig {
		source = "default"
	}
	return disabled, source, nil
}

// SetCloudEnabled writes the cloud setting to ~/.ollamax/server.json.
func (s *Store) SetCloudEnabled(enabled bool) error {
	if err := s.ensureDB(); err != nil {
		return err
	}
	return setCloudEnabled(enabled)
}

func setCloudEnabled(enabled bool) error {
	configPath, err := serverConfigPath()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		return fmt.Errorf("create server config directory: %w", err)
	}

	configMap := map[string]any{}
	if data, err := os.ReadFile(configPath); err == nil {
		if err := json.Unmarshal(data, &configMap); err != nil {
			// If the existing file is invalid JSON, overwrite with a fresh object.
			configMap = map[string]any{}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read server config: %w", err)
	}

	configMap["disable_ollamax_cloud"] = !enabled

	data, err := json.MarshalIndent(configMap, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal server config: %w", err)
	}
	data = append(data, '\n')

	if err := os.WriteFile(configPath, data, 0o644); err != nil {
		return fmt.Errorf("write server config: %w", err)
	}

	return nil
}

// readServerConfigCloudDisabled returns (disabled, explicitConfigSet, error).
func readServerConfigCloudDisabled() (bool, bool, error) {
	configPath, err := serverConfigPath()
	if err != nil {
		return false, false, err
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Cloud is opt-in by default: no prompts are sent to any remote
			// endpoint until the user explicitly enables it.
			return true, false, nil
		}
		return false, false, fmt.Errorf("read server config: %w", err)
	}

	var cfg serverConfig
	if json.Unmarshal(data, &cfg) != nil {
		return true, false, nil
	}
	// Explicit when the JSON key is present.
	var rawMap map[string]json.RawMessage
	_ = json.Unmarshal(data, &rawMap)
	_, explicit := rawMap["disable_ollamax_cloud"]
	return cfg.DisableOllamaxCloud, explicit, nil
}

func serverConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".ollamax", serverConfigFilename), nil
}

func cloudStatusSource(envDisabled bool, configDisabled bool) string {
	switch {
	case envDisabled && configDisabled:
		return "both"
	case envDisabled:
		return "env"
	case configDisabled:
		return "config"
	default:
		return "none"
	}
}
