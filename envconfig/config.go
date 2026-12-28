package envconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Host returns the scheme and host. Host can be configured via the OLLAMAX_HOST environment variable.
// Default is scheme "http" and host "127.0.0.1:11434"
func Host() *url.URL {
	defaultPort := "11434"

	s := strings.TrimSpace(Var("OLLAMAX_HOST"))
	scheme, hostport, ok := strings.Cut(s, "://")
	switch {
	case !ok:
		scheme, hostport = "http", s
		if s == "ollama.com" {
			scheme, hostport = "https", "ollama.com:443"
		}
	case scheme == "http":
		defaultPort = "80"
	case scheme == "https":
		defaultPort = "443"
	}

	hostport, path, _ := strings.Cut(hostport, "/")
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = "127.0.0.1", defaultPort
		if ip := net.ParseIP(strings.Trim(hostport, "[]")); ip != nil {
			host = ip.String()
		} else if hostport != "" {
			host = hostport
		}
	}

	if n, err := strconv.ParseInt(port, 10, 32); err != nil || n > 65535 || n < 0 {
		slog.Warn("invalid port, using default", "port", port, "default", defaultPort)
		port = defaultPort
	}

	return &url.URL{
		Scheme: scheme,
		Host:   net.JoinHostPort(host, port),
		Path:   path,
	}
}

// ConnectableHost returns Host() with unspecified bind addresses (0.0.0.0, ::)
// replaced by the corresponding loopback address (127.0.0.1, ::1).
// Unspecified addresses are valid for binding a server socket but not for
// connecting as a client, which fails on Windows.
func ConnectableHost() *url.URL {
	u := Host()
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil {
		return u
	}

	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		if ip.To4() != nil {
			host = "127.0.0.1"
		} else {
			host = "::1"
		}
		u.Host = net.JoinHostPort(host, port)
	}

	return u
}

// AllowedOrigins returns a list of allowed origins. AllowedOrigins can be configured via the OLLAMAX_ORIGINS environment variable.
func AllowedOrigins() (origins []string) {
	if s := Var("OLLAMAX_ORIGINS"); s != "" {
		origins = strings.Split(s, ",")
	}

	// Only loopback HTTP(S) origins and the desktop app scheme are allowed by
	// default. Wildcard non-web schemes (file://*, tauri://*, vscode-*) and
	// 0.0.0.0 are omitted because browser/file origins can carry hostile pages;
	// users who need them can set OLLAMAX_ORIGINS explicitly.
	for _, origin := range []string{"localhost", "127.0.0.1"} {
		origins = append(origins,
			fmt.Sprintf("http://%s", origin),
			fmt.Sprintf("https://%s", origin),
			fmt.Sprintf("http://%s", net.JoinHostPort(origin, "*")),
			fmt.Sprintf("https://%s", net.JoinHostPort(origin, "*")),
		)
	}

	origins = append(origins, "app://*")

	return origins
}

var legacyModelsWarn sync.Once

// Models returns the path to the models directory. Models directory can be configured via the OLLAMAX_MODELS environment variable.
// Default is $HOME/.ollamax/models. If that directory does not exist but an
// upstream $HOME/.ollama/models does, we keep using the old one so existing
// models do not appear to vanish after upgrading (audit P1-3).
func Models() string {
	if s := Var("OLLAMAX_MODELS"); s != "" {
		return s
	}

	home, err := os.UserHomeDir()
	if err != nil {
		panic(err)
	}

	newDir := filepath.Join(home, ".ollamax", "models")
	if st, err := os.Stat(newDir); err == nil && st.IsDir() {
		return newDir
	}
	legacyDir := filepath.Join(home, ".ollama", "models")
	if st, err := os.Stat(legacyDir); err == nil && st.IsDir() {
		legacyModelsWarn.Do(func() {
			slog.Warn("using upstream model directory; set OLLAMAX_MODELS or move it to the new path",
				"legacy", legacyDir, "new", newDir)
		})
		return legacyDir
	}
	return newDir
}

// KeepAlive returns the duration that models stay loaded in memory. KeepAlive can be configured via the OLLAMAX_KEEP_ALIVE environment variable.
// Negative values are treated as infinite. Zero is treated as no keep alive.
// Default is 5 minutes.
func KeepAlive() (keepAlive time.Duration) {
	keepAlive = 5 * time.Minute
	if s := Var("OLLAMAX_KEEP_ALIVE"); s != "" {
		if d, err := time.ParseDuration(s); err == nil {
			keepAlive = d
		} else if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			keepAlive = time.Duration(n) * time.Second
		}
	}

	if keepAlive < 0 {
		return time.Duration(math.MaxInt64)
	}

	return keepAlive
}

// LoadTimeout returns the duration for stall detection during model loads. LoadTimeout can be configured via the OLLAMAX_LOAD_TIMEOUT environment variable.
// Zero or Negative values are treated as infinite.
// Default is 5 minutes.
func LoadTimeout() (loadTimeout time.Duration) {
	loadTimeout = 5 * time.Minute
	if s := Var("OLLAMAX_LOAD_TIMEOUT"); s != "" {
		if d, err := time.ParseDuration(s); err == nil {
			loadTimeout = d
		} else if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			loadTimeout = time.Duration(n) * time.Second
		}
	}

	if loadTimeout <= 0 {
		return time.Duration(math.MaxInt64)
	}

	return loadTimeout
}

func Remotes() []string {
	var r []string
	raw := strings.TrimSpace(Var("OLLAMAX_REMOTES"))
	if raw == "" {
		r = []string{"ollama.com"}
	} else {
		r = strings.Split(raw, ",")
	}
	return r
}

func BoolWithDefault(k string) func(defaultValue bool) bool {
	return func(defaultValue bool) bool {
		if s := Var(k); s != "" {
			b, err := strconv.ParseBool(s)
			if err != nil {
				slog.Warn("invalid boolean environment variable, using default",
					"key", k, "value", s, "default", defaultValue)
				return defaultValue
			}

			return b
		}

		return defaultValue
	}
}

func Bool(k string) func() bool {
	withDefault := BoolWithDefault(k)
	return func() bool {
		return withDefault(false)
	}
}

// LogLevel returns the log level for the application.
// Values are 0 or false INFO (Default), 1 or true DEBUG, 2 TRACE
func LogLevel() slog.Level {
	level := slog.LevelInfo
	if s := Var("OLLAMAX_DEBUG"); s != "" {
		if b, _ := strconv.ParseBool(s); b {
			level = slog.LevelDebug
		} else if i, _ := strconv.ParseInt(s, 10, 64); i != 0 {
			level = slog.Level(i * -4)
		}
	}

	return level
}

var (
	// FlashAttention enables the experimental flash attention feature.
	FlashAttention = BoolWithDefault("OLLAMAX_FLASH_ATTENTION")
	// GoTemplate enables Modelfile TEMPLATE rendering when a model has one.
	GoTemplate = BoolWithDefault("OLLAMAX_GO_TEMPLATE")
	// DebugLogRequests logs inference requests to disk for replay/debugging.
	DebugLogRequests = Bool("OLLAMAX_DEBUG_LOG_REQUESTS")
	// KvCacheType is the quantization type for the K/V cache.
	KvCacheType = String("OLLAMAX_KV_CACHE_TYPE")
	// KvCacheDir selects the MLX persistent conversation-cache directory.
	KvCacheDir = String("OLLAMAX_KV_CACHE_DIR")
	// KvCacheDiskSize sets bytes or a percentage of total disk capacity; zero disables persistence.
	KvCacheDiskSize = String("OLLAMAX_KV_CACHE_DISK_SIZE")
	// KvCacheDiskTTL bounds how long an unused disk checkpoint is retained.
	KvCacheDiskTTL = String("OLLAMAX_KV_CACHE_DISK_TTL")
	// KvCachePolicy selects balanced, lean or warm idle-memory retention.
	KvCachePolicy = String("OLLAMAX_KV_CACHE_POLICY")
	// NoHistory disables readline history.
	NoHistory = Bool("OLLAMAX_NOHISTORY")
	// NoPrune disables automatic model-blob and KV-cache cleanup.
	NoPrune = Bool("OLLAMAX_NOPRUNE")
	// SchedSpread allows scheduling models across all GPUs.
	SchedSpread = Bool("OLLAMAX_SCHED_SPREAD")
	// ContextLength sets the default context length
	ContextLength = Uint("OLLAMAX_CONTEXT_LENGTH", 0)
	// Auth enables authentication between the Ollamax client and server
	UseAuth = Bool("OLLAMAX_AUTH")
	// EnableVulkan controls Vulkan backend discovery.
	EnableVulkan = BoolWithDefault("OLLAMAX_VULKAN")
	// EnableIntegratedGPU controls whether integrated GPUs may be selected.
	EnableIntegratedGPU = BoolWithDefault("OLLAMAX_IGPU_ENABLE")
	// NoCloudEnv checks the OLLAMAX_NO_CLOUD environment variable.
	NoCloudEnv = Bool("OLLAMAX_NO_CLOUD")
	// CreateRemote forces model creation through the server API even when the server is local.
	CreateRemote = Bool("OLLAMAX_CREATE_REMOTE")
)

func String(s string) func() string {
	return func() string {
		return Var(s)
	}
}

var (
	LLMLibrary = String("OLLAMAX_LLM_LIBRARY")
	Editor     = String("OLLAMAX_EDITOR")

	CudaVisibleDevices    = String("CUDA_VISIBLE_DEVICES")
	HipVisibleDevices     = String("HIP_VISIBLE_DEVICES")
	RocrVisibleDevices    = String("ROCR_VISIBLE_DEVICES")
	VkVisibleDevices      = String("GGML_VK_VISIBLE_DEVICES")
	GpuDeviceOrdinal      = String("GPU_DEVICE_ORDINAL")
	HsaOverrideGfxVersion = String("HSA_OVERRIDE_GFX_VERSION")
)

func Uint(key string, defaultValue uint) func() uint {
	return func() uint {
		if s := Var(key); s != "" {
			if n, err := strconv.ParseUint(s, 10, 64); err != nil {
				slog.Warn("invalid environment variable, using default", "key", key, "value", s, "default", defaultValue)
			} else {
				return uint(n)
			}
		}

		return defaultValue
	}
}

var (
	// NumParallel sets the number of parallel model requests. Zero selects the backend default. NumParallel can be configured via the OLLAMAX_NUM_PARALLEL environment variable.
	NumParallel = Uint("OLLAMAX_NUM_PARALLEL", 0)
	// MaxRunners sets the maximum number of loaded models. MaxRunners can be configured via the OLLAMAX_MAX_LOADED_MODELS environment variable.
	MaxRunners = Uint("OLLAMAX_MAX_LOADED_MODELS", 0)
	// MaxQueue sets the maximum number of queued requests. MaxQueue can be configured via the OLLAMAX_MAX_QUEUE environment variable.
	MaxQueue = Uint("OLLAMAX_MAX_QUEUE", 512)
	// MaxTransferStreams caps the number of simultaneous body-bearing
	// transfers during safetensors model pulls/pushes, keeping slower
	// networks from being saturated. Tune higher for fast networks. Has
	// no effect on GGUF transfers, which use the legacy upload/download
	// paths.
	MaxTransferStreams = Uint("OLLAMAX_MAX_TRANSFER_STREAMS", 4)
)

func Uint64(key string, defaultValue uint64) func() uint64 {
	return func() uint64 {
		if s := Var(key); s != "" {
			if n, err := strconv.ParseUint(s, 10, 64); err != nil {
				slog.Warn("invalid environment variable, using default", "key", key, "value", s, "default", defaultValue)
			} else {
				return n
			}
		}

		return defaultValue
	}
}

// Set aside VRAM per GPU
var GpuOverhead = Uint64("OLLAMAX_GPU_OVERHEAD", 0)

type EnvVar struct {
	Name        string
	Value       any
	Description string
}

func AsMap() map[string]EnvVar {
	ret := map[string]EnvVar{
		"OLLAMAX_DEBUG":                {"OLLAMAX_DEBUG", LogLevel(), "Show additional debug information (e.g. OLLAMAX_DEBUG=1)"},
		"OLLAMAX_DEBUG_LOG_REQUESTS":   {"OLLAMAX_DEBUG_LOG_REQUESTS", DebugLogRequests(), "Log inference request bodies and replay curl commands to a temp directory"},
		"OLLAMAX_GO_TEMPLATE":          {"OLLAMAX_GO_TEMPLATE", GoTemplate(true), "Enable Modelfile TEMPLATE based rendering when available"},
		"OLLAMAX_FLASH_ATTENTION":      {"OLLAMAX_FLASH_ATTENTION", FlashAttention(false), "Enabled flash attention"},
		"OLLAMAX_KV_CACHE_TYPE":        {"OLLAMAX_KV_CACHE_TYPE", KvCacheType(), "Quantization type for the K/V cache (default: f16)"},
		"OLLAMAX_KV_CACHE_DISK_TTL":    {"OLLAMAX_KV_CACHE_DISK_TTL", KvCacheDiskTTL(), "MLX conversation disk-cache expiration (default: 24h)"},
		"OLLAMAX_KV_CACHE_DIR":         {"OLLAMAX_KV_CACHE_DIR", KvCacheDir(), "MLX conversation cache directory (default: OS user cache directory)"},
		"OLLAMAX_KV_CACHE_DISK_SIZE":   {"OLLAMAX_KV_CACHE_DISK_SIZE", KvCacheDiskSize(), "MLX conversation disk-cache limit in bytes or percent of total disk size, e.g. 20GiB or 10% (default: 10%; 0 disables)"},
		"OLLAMAX_KV_CACHE_POLICY":      {"OLLAMAX_KV_CACHE_POLICY", KvCachePolicy(), "MLX idle cache retention: balanced (default), lean or warm"},
		"OLLAMAX_GPU_OVERHEAD":         {"OLLAMAX_GPU_OVERHEAD", GpuOverhead(), "Reserve a portion of VRAM per GPU (bytes)"},
		"OLLAMAX_IGPU_ENABLE":          {"OLLAMAX_IGPU_ENABLE", String("OLLAMAX_IGPU_ENABLE")(), "Enable integrated GPUs"},
		"LLAMA_ARG_FIT":                {"LLAMA_ARG_FIT", String("LLAMA_ARG_FIT")(), "Enable llama.cpp automatic fit of unset memory options (default \"on\")"},
		"LLAMA_ARG_FIT_TARGET":         {"LLAMA_ARG_FIT_TARGET", String("LLAMA_ARG_FIT_TARGET")(), "Target free VRAM margin per device for llama.cpp fit (MiB)"},
		"OLLAMAX_HOST":                 {"OLLAMAX_HOST", Host(), "IP Address for the ollamax server (default 127.0.0.1:11434)"},
		"OLLAMAX_KEEP_ALIVE":           {"OLLAMAX_KEEP_ALIVE", KeepAlive(), "The duration that models stay loaded in memory (default \"5m\")"},
		"OLLAMAX_LLM_LIBRARY":          {"OLLAMAX_LLM_LIBRARY", LLMLibrary(), "Set LLM library to bypass autodetection"},
		"OLLAMAX_LOAD_TIMEOUT":         {"OLLAMAX_LOAD_TIMEOUT", LoadTimeout(), "How long to allow model loads to stall before giving up (default \"5m\")"},
		"OLLAMAX_MAX_LOADED_MODELS":    {"OLLAMAX_MAX_LOADED_MODELS", MaxRunners(), "Maximum number of loaded models per GPU"},
		"OLLAMAX_MAX_TRANSFER_STREAMS": {"OLLAMAX_MAX_TRANSFER_STREAMS", MaxTransferStreams(), "Maximum parallel transfer streams for safetensors model pulls/pushes (default 4)"},
		"OLLAMAX_MAX_QUEUE":            {"OLLAMAX_MAX_QUEUE", MaxQueue(), "Maximum number of queued requests"},
		"OLLAMAX_MODELS":               {"OLLAMAX_MODELS", Models(), "The path to the models directory"},
		"OLLAMAX_NO_CLOUD":             {"OLLAMAX_NO_CLOUD", NoCloud(), "Disable Ollamax cloud features (remote inference and web search)"},
		"OLLAMAX_NOHISTORY":            {"OLLAMAX_NOHISTORY", NoHistory(), "Do not preserve readline history"},
		"OLLAMAX_NOPRUNE":              {"OLLAMAX_NOPRUNE", NoPrune(), "Skip automatic model-blob and KV-cache cleanup"},
		"OLLAMAX_NUM_PARALLEL":         {"OLLAMAX_NUM_PARALLEL", NumParallel(), "Maximum number of parallel requests (0 selects the backend default)"},
		"OLLAMAX_ORIGINS":              {"OLLAMAX_ORIGINS", AllowedOrigins(), "A comma separated list of allowed origins"},
		"OLLAMAX_SCHED_SPREAD":         {"OLLAMAX_SCHED_SPREAD", SchedSpread(), "Always schedule model across all GPUs"},
		"OLLAMAX_CONTEXT_LENGTH":       {"OLLAMAX_CONTEXT_LENGTH", ContextLength(), "Context length to use unless otherwise specified (default: 4k/32k/256k based on VRAM)"},
		"OLLAMAX_CREATE_REMOTE":        {"OLLAMAX_CREATE_REMOTE", CreateRemote(), "Force model creation through the server API even when the server is local"},
		"OLLAMAX_EDITOR":               {"OLLAMAX_EDITOR", Editor(), "Path to editor for interactive prompt editing (Ctrl+G)"},
		"OLLAMAX_REMOTES":              {"OLLAMAX_REMOTES", Remotes(), "Allowed hosts for remote models (default \"ollama.com\")"},

		// Informational
		"HTTP_PROXY":  {"HTTP_PROXY", String("HTTP_PROXY")(), "HTTP proxy"},
		"HTTPS_PROXY": {"HTTPS_PROXY", String("HTTPS_PROXY")(), "HTTPS proxy"},
		"NO_PROXY":    {"NO_PROXY", String("NO_PROXY")(), "No proxy"},
	}

	if runtime.GOOS != "windows" {
		// Windows environment variables are case-insensitive so there's no need to duplicate them
		ret["http_proxy"] = EnvVar{"http_proxy", String("http_proxy")(), "HTTP proxy"}
		ret["https_proxy"] = EnvVar{"https_proxy", String("https_proxy")(), "HTTPS proxy"}
		ret["no_proxy"] = EnvVar{"no_proxy", String("no_proxy")(), "No proxy"}
	}

	if runtime.GOOS != "darwin" {
		ret["CUDA_VISIBLE_DEVICES"] = EnvVar{"CUDA_VISIBLE_DEVICES", CudaVisibleDevices(), "Set which NVIDIA devices are visible"}
		ret["HIP_VISIBLE_DEVICES"] = EnvVar{"HIP_VISIBLE_DEVICES", HipVisibleDevices(), "Set which AMD devices are visible by numeric ID"}
		ret["ROCR_VISIBLE_DEVICES"] = EnvVar{"ROCR_VISIBLE_DEVICES", RocrVisibleDevices(), "Set which AMD devices are visible by UUID or numeric ID"}
		ret["GGML_VK_VISIBLE_DEVICES"] = EnvVar{"GGML_VK_VISIBLE_DEVICES", VkVisibleDevices(), "Set which Vulkan devices are visible by numeric ID"}
		ret["GPU_DEVICE_ORDINAL"] = EnvVar{"GPU_DEVICE_ORDINAL", GpuDeviceOrdinal(), "Set which AMD devices are visible by numeric ID"}
		ret["HSA_OVERRIDE_GFX_VERSION"] = EnvVar{"HSA_OVERRIDE_GFX_VERSION", HsaOverrideGfxVersion(), "Override the gfx used for all detected AMD GPUs"}
		ret["OLLAMAX_VULKAN"] = EnvVar{"OLLAMAX_VULKAN", EnableVulkan(true), "Enable Vulkan support"}
	}

	return ret
}

func Values() map[string]string {
	vals := make(map[string]string)
	for k, v := range AsMap() {
		vals[k] = fmt.Sprintf("%v", v.Value)
	}
	return vals
}

var deprecatedEnvWarn sync.Once

// Var returns an environment variable stripped of leading and trailing quotes or spaces.
// Ollamax-specific OLLAMAX_* variables fall back to their upstream OLLAMA_*
// names so existing configurations and third-party integrations keep working.
// The new name always wins when both are set.
func Var(key string) string {
	if value := strings.Trim(strings.TrimSpace(os.Getenv(key)), "\"'"); value != "" {
		return value
	}
	if strings.HasPrefix(key, "OLLAMAX_") {
		legacy := "OLLAMA_" + strings.TrimPrefix(key, "OLLAMAX_")
		if value := strings.Trim(strings.TrimSpace(os.Getenv(legacy)), "\"'"); value != "" {
			deprecatedEnvWarn.Do(func() {
				slog.Warn("upstream environment variable detected; OLLAMAX_* names are preferred",
					"legacy", legacy, "new", key)
			})
			return value
		}
	}
	return ""
}

// serverConfigData holds the parsed fields from ~/.ollamax/server.json.
type serverConfigData struct {
	DisableOllamaxCloud bool `json:"disable_ollamax_cloud,omitempty"`
}

var (
	serverCfgMu     sync.RWMutex
	serverCfgLoaded bool
	serverCfg       serverConfigData
)

func loadServerConfig() {
	serverCfgMu.RLock()
	if serverCfgLoaded {
		serverCfgMu.RUnlock()
		return
	}
	serverCfgMu.RUnlock()

	cfg := serverConfigData{}
	home, err := os.UserHomeDir()
	if err == nil {
		path := filepath.Join(home, ".ollamax", "server.json")
		data, err := os.ReadFile(path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				slog.Debug("envconfig: could not read server config", "error", err)
			}
		} else if err := json.Unmarshal(data, &cfg); err != nil {
			slog.Debug("envconfig: could not parse server config", "error", err)
		}
	}

	serverCfgMu.Lock()
	defer serverCfgMu.Unlock()
	if serverCfgLoaded {
		return
	}
	serverCfg = cfg
	serverCfgLoaded = true
}

func cachedServerConfig() serverConfigData {
	serverCfgMu.RLock()
	defer serverCfgMu.RUnlock()
	return serverCfg
}

// ReloadServerConfig refreshes the cached ~/.ollamax/server.json settings.
func ReloadServerConfig() {
	serverCfgMu.Lock()
	serverCfgLoaded = false
	serverCfg = serverConfigData{}
	serverCfgMu.Unlock()

	loadServerConfig()
}

// NoCloud returns true if Ollamax cloud features are disabled,
// checking both the OLLAMAX_NO_CLOUD environment variable and
// the disable_ollamax_cloud field in ~/.ollamax/server.json.
func NoCloud() bool {
	if NoCloudEnv() {
		return true
	}
	loadServerConfig()
	return cachedServerConfig().DisableOllamaxCloud
}

// NoCloudSource returns the source of the cloud-disabled decision.
// Returns "none", "env", "config", or "both".
func NoCloudSource() string {
	envDisabled := NoCloudEnv()
	loadServerConfig()
	configDisabled := cachedServerConfig().DisableOllamaxCloud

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
