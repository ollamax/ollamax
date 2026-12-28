//go:build windows || darwin

package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// RuntimeConfig holds CLI-grade knobs surfaced in the desktop Settings page.
// Values map to OLLAMAX_* environment variables passed to `ollamax serve`.
type RuntimeConfig struct {
	// Local API
	ListenHost     string `json:"listenHost"`     // e.g. 127.0.0.1 or 0.0.0.0
	Port           int    `json:"port"`           // 1-65535, 0 means default 11434
	APIAuthEnabled bool   `json:"apiAuthEnabled"` // require Bearer key for non-loopback clients
	APIKey         string `json:"apiKey"`         // sk-... key
	Origins        string `json:"origins"`        // OLLAMAX_ORIGINS override (e.g. "*" or http://localhost:3000)

	// Concurrency & scheduling
	NumParallel     int    `json:"numParallel"`     // OLLAMAX_NUM_PARALLEL (0 = server default)
	MaxLoadedModels int    `json:"maxLoadedModels"` // OLLAMAX_MAX_LOADED_MODELS
	MaxQueue        int    `json:"maxQueue"`        // OLLAMAX_MAX_QUEUE
	KeepAlive       string `json:"keepAlive"`       // OLLAMAX_KEEP_ALIVE ("5m", "0", "-1")
	ContextLength   int    `json:"contextLength"`   // OLLAMAX_CONTEXT_LENGTH (0 = inherit/auto)
	NumThreads      int    `json:"numThreads"`      // OLLAMAX_NUM_THREADS (0 = auto)

	// Engine & memory
	FlashAttention string `json:"flashAttention"` // "", "true", "false"
	KVCacheType    string `json:"kvCacheType"`    // "", "f16", "q8_0", "q4_0", ...
	LLMLibrary     string `json:"llmLibrary"`     // "", "cpu", "cuda", "vulkan", "rocm"
	VulkanEnabled  string `json:"vulkanEnabled"`  // "", "true", "false"
	IntegratedGPU  bool   `json:"integratedGpu"`  // OLLAMAX_IGPU_ENABLE
	Debug          bool   `json:"debug"`          // OLLAMAX_DEBUG
}

// DefaultRuntimeConfig returns safe local-only defaults.
func DefaultRuntimeConfig() RuntimeConfig {
	return RuntimeConfig{
		ListenHost: "127.0.0.1",
		Port:       11434,
	}
}

var (
	apiKeyPattern   = regexp.MustCompile(`^sk-[A-Za-z0-9_-]{24,128}$`)
	keepAliveFormat = regexp.MustCompile(`^(-1|0|([0-9]+(ms|s|m|h))+)$`)
)

func isLoopbackListenHost(host string) bool {
	h := strings.TrimSpace(host)
	switch h {
	case "", "localhost", "127.0.0.1":
		return true
	case "::1", "[::1]":
		return true
	}
	if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// Validate checks every field and rejects values that would break serving.
func (c RuntimeConfig) Validate() error {
	host := strings.TrimSpace(c.ListenHost)
	if host == "" {
		host = "127.0.0.1"
	}
	if strings.ContainsAny(host, `/\ `) || strings.Contains(host, "?") || strings.Contains(host, "#") {
		return fmt.Errorf("invalid listen host %q", c.ListenHost)
	}
	if c.Port != 0 && (c.Port < 1 || c.Port > 65535) {
		return fmt.Errorf("invalid port %d (must be 1-65535)", c.Port)
	}
	if c.APIKey != "" && !apiKeyPattern.MatchString(c.APIKey) {
		return errors.New("API key must start with 'sk-' followed by 24-128 letters, digits, '_' or '-'")
	}
	if c.APIAuthEnabled && c.APIKey == "" {
		return errors.New("API key is required when API authentication is enabled")
	}
	if !isLoopbackListenHost(host) && (!c.APIAuthEnabled || c.APIKey == "") {
		return errors.New("non-loopback listen host requires API authentication with a high-entropy key")
	}
	if c.Origins != "" {
		if strings.ContainsAny(c.Origins, "\r\n") {
			// Allow comma-separated origins but never raw control characters.
			return errors.New("origins must be comma-separated on a single line")
		}
	}
	if c.KeepAlive != "" && !keepAliveFormat.MatchString(c.KeepAlive) {
		return fmt.Errorf("invalid keepAlive %q (expected e.g. 5m, 0, -1)", c.KeepAlive)
	}
	if c.NumParallel < 0 || c.NumParallel > 64 ||
		c.MaxLoadedModels < 0 || c.MaxLoadedModels > 128 ||
		c.MaxQueue < 0 || c.MaxQueue > 65536 ||
		c.NumThreads < 0 || c.NumThreads > 256 {
		return errors.New("concurrency or thread value out of allowed range")
	}
	if c.ContextLength != 0 && (c.ContextLength < 256 || c.ContextLength > 1048576) {
		return fmt.Errorf("contextLength %d out of range (0 or 256-1048576)", c.ContextLength)
	}
	if c.FlashAttention != "" && c.FlashAttention != "true" && c.FlashAttention != "false" {
		return errors.New("flashAttention must be '', 'true' or 'false'")
	}
	switch c.KVCacheType {
	case "", "f16", "q8_0", "q4_0", "q4_1", "q5_0", "q5_1":
	default:
		return fmt.Errorf("unsupported kvCacheType %q", c.KVCacheType)
	}
	switch c.LLMLibrary {
	case "", "cpu", "cuda", "vulkan", "rocm":
	default:
		return fmt.Errorf("unsupported llmLibrary %q", c.LLMLibrary)
	}
	if c.VulkanEnabled != "" && c.VulkanEnabled != "true" && c.VulkanEnabled != "false" {
		return errors.New("vulkanEnabled must be '', 'true' or 'false'")
	}
	return nil
}

func (c RuntimeConfig) normalizedPort() int {
	if c.Port == 0 {
		return 11434
	}
	return c.Port
}

func (c RuntimeConfig) normalizedListenHost() string {
	if strings.TrimSpace(c.ListenHost) == "" {
		return "127.0.0.1"
	}
	return strings.TrimSpace(c.ListenHost)
}

// ServeHostEnv is OLLAMAX_HOST for the `ollamax serve` child (may be 0.0.0.0).
func (c RuntimeConfig) ServeHostEnv() string {
	return net.JoinHostPort(c.normalizedListenHost(), strconv.Itoa(c.normalizedPort()))
}

// InternalHostEnv is OLLAMAX_HOST for the GUI's own inference client.
// Wildcard bind addresses are mapped to loopback so the GUI never loses its
// own daemon after opening the network.
func (c RuntimeConfig) InternalHostEnv() string {
	h := c.normalizedListenHost()
	if h == "0.0.0.0" || h == "::" || h == "" {
		h = "127.0.0.1"
	}
	return net.JoinHostPort(h, strconv.Itoa(c.normalizedPort()))
}

// ApplyToEnv overlays non-default knobs onto the serve child environment.
// Existing settings.Expose / settings.Browser / settings.ContextLength have
// already been applied by the caller, so non-zero values here take precedence.
func (c RuntimeConfig) ApplyToEnv(env map[string]string) {
	// Local API (only override host when a non-default or non-localhost setting
	// exists OR port differs, preserving settings.Expose compatibility when the
	// user never customized listen fields).
	env["OLLAMAX_HOST"] = c.ServeHostEnv()
	if c.Origins != "" {
		env["OLLAMAX_ORIGINS"] = c.Origins
	}
	if c.APIAuthEnabled && c.APIKey != "" {
		env["OLLAMAX_API_KEY"] = c.APIKey
	} else {
		// Explicit empty clears any ambient OLLAMAX_API_KEY for the child.
		env["OLLAMAX_API_KEY"] = ""
	}

	putInt := func(key string, v int) {
		if v > 0 {
			env[key] = strconv.Itoa(v)
		} else {
			env[key] = ""
		}
	}
	putStr := func(key, v string) {
		env[key] = strings.TrimSpace(v)
	}

	putInt("OLLAMAX_NUM_PARALLEL", c.NumParallel)
	putInt("OLLAMAX_MAX_LOADED_MODELS", c.MaxLoadedModels)
	putInt("OLLAMAX_MAX_QUEUE", c.MaxQueue)
	putInt("OLLAMAX_CONTEXT_LENGTH", c.ContextLength)
	putInt("OLLAMAX_NUM_THREADS", c.NumThreads)
	putStr("OLLAMAX_KEEP_ALIVE", c.KeepAlive)
	putStr("OLLAMAX_FLASH_ATTENTION", c.FlashAttention)
	putStr("OLLAMAX_KV_CACHE_TYPE", c.KVCacheType)
	putStr("OLLAMAX_LLM_LIBRARY", c.LLMLibrary)
	putStr("OLLAMAX_VULKAN", c.VulkanEnabled)
	env["OLLAMAX_IGPU_ENABLE"] = strconv.FormatBool(c.IntegratedGPU)
	env["OLLAMAX_DEBUG"] = strconv.FormatBool(c.Debug)
}

// runtimeConfigPath returns the JSON config path (override via env for tests).
func runtimeConfigPath() string {
	if p := strings.TrimSpace(os.Getenv("OLLAMAX_RUNTIME_CONFIG")); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(".", "ollamax-runtime-config.json")
	}
	return filepath.Join(dir, "Ollamax", "runtime-config.json")
}

var runtimeConfigMu sync.Mutex

// LoadRuntimeConfig returns the saved config and whether a saved file existed.
func LoadRuntimeConfig() (RuntimeConfig, bool, error) {
	runtimeConfigMu.Lock()
	defer runtimeConfigMu.Unlock()
	return loadRuntimeConfigUnlocked()
}

func loadRuntimeConfigUnlocked() (RuntimeConfig, bool, error) {
	p := runtimeConfigPath()
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultRuntimeConfig(), false, nil
		}
		return DefaultRuntimeConfig(), false, err
	}
	cfg := DefaultRuntimeConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultRuntimeConfig(), false, fmt.Errorf("parse runtime config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		// Corrupt saved config must never prevent the app from booting: fall
		// back to safe defaults and report the problem via return of defaults.
		return DefaultRuntimeConfig(), false, nil
	}
	return cfg, true, nil
}

// SaveRuntimeConfig validates and persists cfg atomically with 0600 permissions
// (the file may contain an API key).
// withRequiredAPIKey guarantees a high-entropy key on non-loopback listeners.
func withRequiredAPIKey(cfg RuntimeConfig) RuntimeConfig {
	if !isLoopbackListenHost(cfg.ListenHost) {
		if strings.TrimSpace(cfg.APIKey) == "" {
			if key := generateHighEntropyAPIKey(); key != "" {
				cfg.APIKey = key
			}
		}
		cfg.APIAuthEnabled = cfg.APIKey != ""
	}
	return cfg
}

func SaveRuntimeConfig(cfg RuntimeConfig) error {
	cfg = withRequiredAPIKey(cfg)
	if err := cfg.Validate(); err != nil {
		return err
	}
	runtimeConfigMu.Lock()
	defer runtimeConfigMu.Unlock()
	p := runtimeConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// MergeRuntimeConfig applies a partial JSON patch over the saved config and
// validates the merged result.
func MergeRuntimeConfig(patch map[string]json.RawMessage) (RuntimeConfig, error) {
	cur, _, err := LoadRuntimeConfig()
	if err != nil {
		return RuntimeConfig{}, err
	}
	if patch != nil {
		raw, err := json.Marshal(patch)
		if err != nil {
			return RuntimeConfig{}, err
		}
		if err := json.Unmarshal(raw, &cur); err != nil {
			return RuntimeConfig{}, fmt.Errorf("invalid runtime config patch: %w", err)
		}
	}
	cur = withRequiredAPIKey(cur)
	if err := cur.Validate(); err != nil {
		return RuntimeConfig{}, err
	}
	return cur, nil
}
