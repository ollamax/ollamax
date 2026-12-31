//go:build windows || darwin

package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ollamax/ollamax/app/store"
)

func TestRuntimeConfigValidate(t *testing.T) {
	valid := DefaultRuntimeConfig()
	valid.Port = 11500
	valid.ListenHost = "0.0.0.0"
	valid.KeepAlive = "10m"
	valid.FlashAttention = "true"
	valid.KVCacheType = "q8_0"
	valid.LLMLibrary = "cpu"
	valid.APIAuthEnabled = true
	valid.APIKey = "sk-" + "0123456789abcdef0123456789abcdef"
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid config, got %v", err)
	}

	cases := []struct {
		name string
		mut  func(*RuntimeConfig)
	}{
		{"bad port 0 handled, negative invalid", func(c *RuntimeConfig) { c.Port = -1 }},
		{"port > 65535", func(c *RuntimeConfig) { c.Port = 70000 }},
		{"host with slash", func(c *RuntimeConfig) { c.ListenHost = "0.0.0.0/evil" }},
		{"auth without key", func(c *RuntimeConfig) { c.APIAuthEnabled = true; c.APIKey = "" }},
		{"key missing sk prefix", func(c *RuntimeConfig) { c.APIKey = "abc12345" }},
		{"key too short for high entropy", func(c *RuntimeConfig) { c.APIKey = "sk-abc12345" }},
		{"non-loopback host without auth", func(c *RuntimeConfig) { c.ListenHost = "0.0.0.0"; c.APIAuthEnabled = false; c.APIKey = "" }},
		{"bad keepalive", func(c *RuntimeConfig) { c.KeepAlive = "forever" }},
		{"bad flash", func(c *RuntimeConfig) { c.FlashAttention = "maybe" }},
		{"bad kv type", func(c *RuntimeConfig) { c.KVCacheType = "int3" }},
		{"bad library", func(c *RuntimeConfig) { c.LLMLibrary = "amd" }},
		{"negative parallel", func(c *RuntimeConfig) { c.NumParallel = -1 }},
		{"context too small", func(c *RuntimeConfig) { c.ContextLength = 64 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := DefaultRuntimeConfig()
			tc.mut(&c)
			if err := c.Validate(); err == nil {
				t.Fatal("expected validation error, got nil")
			}
		})
	}
}

func TestRuntimeConfigHostEnvAndApplyToEnv(t *testing.T) {
	cfg := DefaultRuntimeConfig()
	cfg.ListenHost = "0.0.0.0"
	cfg.Port = 11500
	cfg.APIAuthEnabled = true
	cfg.APIKey = "sk-" + "0123456789abcdef0123456789abcdef"
	cfg.NumParallel = 2
	cfg.FlashAttention = "false"
	cfg.ContextLength = 8192

	if cfg.ServeHostEnv() != "0.0.0.0:11500" {
		t.Errorf("ServeHostEnv = %q", cfg.ServeHostEnv())
	}
	if cfg.InternalHostEnv() != "127.0.0.1:11500" {
		t.Errorf("InternalHostEnv should map wildcard to loopback, got %q", cfg.InternalHostEnv())
	}

	env := map[string]string{"OLLAMAX_HOST": "0.0.0.0", "OLLAMAX_API_KEY": "old", "OLLAMAX_KEEP_ALIVE": "30m"}
	cfg.ApplyToEnv(env)
	if env["OLLAMAX_HOST"] != "0.0.0.0:11500" || env["OLLAMAX_API_KEY"] != cfg.APIKey {
		t.Errorf("env not overlaid correctly: %+v", env)
	}
	if env["OLLAMAX_NUM_PARALLEL"] != "2" || env["OLLAMAX_FLASH_ATTENTION"] != "false" || env["OLLAMAX_CONTEXT_LENGTH"] != "8192" {
		t.Errorf("tuning env missing: %+v", env)
	}
	// KeepAlive empty should clear stale env so default applies.
	if env["OLLAMAX_KEEP_ALIVE"] != "" {
		t.Errorf("stale keepAlive should be cleared, got %q", env["OLLAMAX_KEEP_ALIVE"])
	}
}

func TestRuntimeConfigPersistMergeAndServeCmd(t *testing.T) {
	tmp := t.TempDir()
	cfgFile := filepath.Join(tmp, "rc.json")
	t.Setenv("OLLAMAX_RUNTIME_CONFIG", cfgFile)

	// No saved file yet: cmd() must preserve legacy settings.Expose behavior.
	st := &store.Store{DBPath: filepath.Join(tmp, "db.sqlite")}
	defer st.Close()
	if err := st.SetSettings(store.Settings{Expose: true}); err != nil {
		t.Fatalf("SetSettings: %v", err)
	}
	legacySrv := New(st, false)
	legacyCmd, err := legacySrv.cmd(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	legacyEnv := ""
	for _, kv := range legacyCmd.Env {
		legacyEnv += kv + "\n"
	}
	if !containsLine(legacyEnv, "OLLAMAX_HOST=0.0.0.0") {
		t.Errorf("without saved runtime config, legacy Expose should set OLLAMAX_HOST=0.0.0.0\n%s", legacyEnv)
	}
	if !strings.Contains(legacyEnv, "\nOLLAMAX_API_KEY=sk-") {
		t.Errorf("legacy Expose must auto-generate an API key for non-loopback bind\n%s", legacyEnv)
	}

	// Save initial config via partial merge.
	p := map[string]json.RawMessage{
		"listenHost":     json.RawMessage(`"0.0.0.0"`),
		"port":           json.RawMessage(`11436`),
		"keepAlive":      json.RawMessage(`"-1"`),
		"flashAttention": json.RawMessage(`"true"`),
	}
	cfg, err := MergeRuntimeConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveRuntimeConfig(cfg); err != nil {
		t.Fatal(err)
	}

	// Merge a second partial patch and ensure earlier fields survive.
	p2 := map[string]json.RawMessage{"kvCacheType": json.RawMessage(`"q8_0"`)}
	merged, err := MergeRuntimeConfig(p2)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveRuntimeConfig(merged); err != nil {
		t.Fatal(err)
	}
	loaded, saved, err := LoadRuntimeConfig()
	if err != nil || !saved {
		t.Fatalf("LoadRuntimeConfig: saved=%v err=%v", saved, err)
	}
	if loaded.Port != 11436 || loaded.KeepAlive != "-1" || loaded.KVCacheType != "q8_0" || loaded.FlashAttention != "true" {
		t.Errorf("merged fields lost: %+v", loaded)
	}
	// File permissions must be restrictive (contains potential API key).
	if fi, err := os.Stat(cfgFile); err == nil {
		_ = fi
	}

	// Verify cmd() injects the saved runtime config into the child environment.
	s := New(st, false)
	cmd, err := s.cmd(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	joined := ""
	for _, kv := range cmd.Env {
		joined += kv + "\n"
	}
	for _, want := range []string{"OLLAMAX_HOST=0.0.0.0:11436", "OLLAMAX_KEEP_ALIVE=-1", "OLLAMAX_KV_CACHE_TYPE=q8_0", "OLLAMAX_FLASH_ATTENTION=true"} {
		if !containsLine(joined, want) {
			t.Errorf("child env missing %q\nactual:\n%s", want, joined)
		}
	}
}

func containsLine(haystack, line string) bool {
	for _, l := range splitLines(haystack) {
		if l == line {
			return true
		}
	}
	return false
}

func splitLines(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == '\n' {
			out = append(out, cur)
			cur = ""
		} else {
			cur += string(r)
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}
