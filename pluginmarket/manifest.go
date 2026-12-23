package pluginmarket

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Plugin manifest file name inside a plugin package directory.
const ManifestFileName = "ollamax.plugin.json"

// Capabilities a plugin can declare. They map to the blueprint slots on the
// Ollamax website ("Skills", "MCP", "终端沙盒", "计算器 / 语法校验").
const (
	CapabilityTool    = "tool"
	CapabilitySkill   = "skill"
	CapabilityMCP     = "mcp"
	CapabilitySandbox = "sandbox"
	CapabilityEngine  = "engine"
)

// Permission scopes a plugin can request. Default is least privilege (none).
const (
	PermissionNetLoopback      = "net:loopback"
	PermissionNetOutbound      = "net:outbound"
	PermissionFSReadOnly       = "fs:readonly"
	PermissionFSWorkspaceWrite = "fs:workspace-write"
	PermissionProcessSpawn     = "process:spawn"
)

var (
	knownCapabilities = map[string]bool{
		CapabilityTool: true, CapabilitySkill: true, CapabilityMCP: true,
		CapabilitySandbox: true, CapabilityEngine: true,
	}
	knownPermissions = map[string]bool{
		PermissionNetLoopback: true, PermissionNetOutbound: true,
		PermissionFSReadOnly: true, PermissionFSWorkspaceWrite: true,
		PermissionProcessSpawn: true,
	}
)

// LocalizedText is either a plain string (treated as English) or a map of
// language codes to strings. A localized object must always include "en".
type LocalizedText map[string]string

func (l *LocalizedText) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*l = LocalizedText{"en": s}
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("localized text must be a string or an object of strings")
	}
	*l = LocalizedText(m)
	return nil
}

func (l LocalizedText) MarshalJSON() ([]byte, error) {
	if len(l) == 1 {
		if en, ok := l["en"]; ok {
			return json.Marshal(en)
		}
	}
	return json.Marshal(map[string]string(l))
}

// Text returns the best string for lang, falling back to English.
func (l LocalizedText) Text(lang string) string {
	if v, ok := l[lang]; ok && v != "" {
		return v
	}
	return l["en"]
}

func validateLocalized(l LocalizedText, required bool) error {
	if len(l) == 0 {
		if required {
			return fmt.Errorf("must not be empty")
		}
		return nil
	}
	if strings.TrimSpace(l["en"]) == "" {
		return fmt.Errorf("must include non-empty \"en\"")
	}
	for k, v := range l {
		if strings.TrimSpace(k) == "" || strings.TrimSpace(v) == "" {
			return fmt.Errorf("language %q has an empty value", k)
		}
	}
	return nil
}

// Engines declares the host version range a plugin supports.
type Engines struct {
	Ollamax string `json:"ollamax"`
}

// Manifest is ollamax.plugin.json: the declaration of one Ollamax plugin.
type Manifest struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	Description  string   `json:"description,omitempty"`
	Capabilities []string `json:"capabilities"`
	Permissions  []string `json:"permissions,omitempty"`
	Entry        string   `json:"entry"`
	Engines      Engines  `json:"engines"`
	License      string   `json:"license,omitempty"`
	Homepage     string   `json:"homepage,omitempty"`
	Author       string   `json:"author,omitempty"`
}

// ParseManifest decodes and validates a manifest JSON document. Unknown
// fields are rejected so a typo in a security-relevant key cannot pass silently.
func ParseManifest(data []byte) (Manifest, error) {
	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("invalid manifest JSON: %w", err)
	}
	if err := ValidateManifest(m); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// ValidateManifest checks every field of m.
func ValidateManifest(m Manifest) error {
	if !pluginIDPattern.MatchString(m.ID) || len(m.ID) > 128 {
		return fmt.Errorf("manifest: invalid id %q (lowercase letters, digits, hyphens, optional single / scope)", m.ID)
	}
	if strings.TrimSpace(m.Name) == "" || len(m.Name) > 128 {
		return fmt.Errorf("manifest: name is required (max 128 chars)")
	}
	if !validVersion(m.Version) {
		return fmt.Errorf("manifest: version %q must be exact SemVer (3 or 4 parts, e.g. 1.0.0)", m.Version)
	}
	if len(m.Capabilities) == 0 {
		return fmt.Errorf("manifest: at least one capability is required")
	}
	seenCap := map[string]bool{}
	for _, c := range m.Capabilities {
		if !knownCapabilities[c] {
			return fmt.Errorf("manifest: unknown capability %q", c)
		}
		if seenCap[c] {
			return fmt.Errorf("manifest: duplicate capability %q", c)
		}
		seenCap[c] = true
	}
	seenPerm := map[string]bool{}
	for _, p := range m.Permissions {
		if !knownPermissions[p] {
			return fmt.Errorf("manifest: unknown permission %q", p)
		}
		if seenPerm[p] {
			return fmt.Errorf("manifest: duplicate permission %q", p)
		}
		seenPerm[p] = true
	}
	if !cleanRelPath(m.Entry) {
		return fmt.Errorf("manifest: entry %q must be a clean relative path (no '..', leading '/', backslashes, or drive letters)", m.Entry)
	}
	if strings.TrimSpace(m.Engines.Ollamax) == "" {
		return fmt.Errorf("manifest: engines.ollamax is required (use \"*\" for any version)")
	}
	if err := ValidateRangeExpr(m.Engines.Ollamax); err != nil {
		return fmt.Errorf("manifest: invalid engines.ollamax: %w", err)
	}
	if m.Homepage != "" && !httpOrHTTPSURL(m.Homepage) {
		return fmt.Errorf("manifest: homepage must be an http(s) URL")
	}
	return nil
}

// Compatible reports whether the plugin supports the running Ollamax version.
func (m Manifest) Compatible(ollamaxVersion string) (bool, error) {
	return MatchVersionRange(ollamaxVersion, m.Engines.Ollamax)
}
