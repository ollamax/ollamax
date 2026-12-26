package pluginmarket

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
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
	// CapabilityUI lets a plugin contribute UI surfaces (pages, stylesheets,
	// settings sections) rendered by the Ollamax desktop app.
	CapabilityUI = "ui"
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
	// contributionIDPattern validates ids of contributed UI/settings items.
	contributionIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-_]{0,63}$`)
	knownCapabilities     = map[string]bool{
		CapabilityTool: true, CapabilitySkill: true, CapabilityMCP: true,
		CapabilitySandbox: true, CapabilityEngine: true, CapabilityUI: true,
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
	// Contributes declares UI extension points. Requires capability "ui".
	Contributes *Contributions `json:"contributes,omitempty"`
}

// Contributions declares the UI and settings surfaces a plugin adds to the
// desktop app. Every entry points at a file inside the plugin directory; the
// host serves those files in a sandboxed frame and talks to them through the
// documented postMessage bridge.
type Contributions struct {
	UI       *UIContribution        `json:"ui,omitempty"`
	Settings []SettingsContribution `json:"settings,omitempty"`
}

// UIContribution lists pages (sidebar entries) and stylesheets.
type UIContribution struct {
	Pages  []UIPage  `json:"pages,omitempty"`
	Styles []UIStyle `json:"styles,omitempty"`
}

// UIPage adds a page entry to the app shell. Its content is the plugin's HTML
// document at Entry, rendered in a sandboxed frame.
type UIPage struct {
	ID    string        `json:"id"`
	Title LocalizedText `json:"title"`
	Icon  string        `json:"icon,omitempty"`
	Entry string        `json:"entry"`
}

// UIStyle injects a stylesheet while the plugin is enabled. Plugins can theme
// the app or restyle individual controls.
type UIStyle struct {
	ID   string `json:"id,omitempty"`
	Path string `json:"path"`
}

// SettingsContribution adds a section to the app Settings page. Its body is
// the plugin's HTML document at Entry, rendered in a sandboxed frame wired to
// the plugin's settings store through the host bridge.
type SettingsContribution struct {
	ID          string        `json:"id"`
	Title       LocalizedText `json:"title"`
	Description LocalizedText `json:"description,omitempty"`
	Entry       string        `json:"entry"`
}

const maxContributionsPerKind = 16

func validateContributionEntry(where, entry string) error {
	if !cleanRelPath(entry) {
		return fmt.Errorf("%s must be a clean relative path (no '..', leading '/', backslashes, or drive letters)", where)
	}
	return nil
}

func validateContributes(c *Contributions) error {
	if c == nil {
		return nil
	}
	if c.UI == nil && len(c.Settings) == 0 {
		return fmt.Errorf("contributes must declare at least one ui or settings entry")
	}
	if c.UI != nil {
		if len(c.UI.Pages) > maxContributionsPerKind {
			return fmt.Errorf("contributes.ui.pages: at most %d entries", maxContributionsPerKind)
		}
		seenPage := map[string]bool{}
		for i, p := range c.UI.Pages {
			path := fmt.Sprintf("contributes.ui.pages[%d]", i)
			if !contributionIDPattern.MatchString(p.ID) {
				return fmt.Errorf("%s.id: invalid id %q (lowercase letters, digits, '-' or '_')", path, p.ID)
			}
			if seenPage[p.ID] {
				return fmt.Errorf("%s.id: duplicate page id %q", path, p.ID)
			}
			seenPage[p.ID] = true
			if err := validateLocalized(p.Title, true); err != nil {
				return fmt.Errorf("%s.title: %w", path, err)
			}
			if err := validateContributionEntry(path+".entry", p.Entry); err != nil {
				return err
			}
			if len([]rune(p.Icon)) > 8 {
				return fmt.Errorf("%s.icon: must be at most 8 characters", path)
			}
		}
		if len(c.UI.Styles) > maxContributionsPerKind {
			return fmt.Errorf("contributes.ui.styles: at most %d entries", maxContributionsPerKind)
		}
		for i, st := range c.UI.Styles {
			path := fmt.Sprintf("contributes.ui.styles[%d]", i)
			if st.ID != "" && !contributionIDPattern.MatchString(st.ID) {
				return fmt.Errorf("%s.id: invalid id %q", path, st.ID)
			}
			if err := validateContributionEntry(path+".path", st.Path); err != nil {
				return err
			}
		}
	}
	if len(c.Settings) > maxContributionsPerKind {
		return fmt.Errorf("contributes.settings: at most %d entries", maxContributionsPerKind)
	}
	seenSettings := map[string]bool{}
	for i, sec := range c.Settings {
		path := fmt.Sprintf("contributes.settings[%d]", i)
		if !contributionIDPattern.MatchString(sec.ID) {
			return fmt.Errorf("%s.id: invalid id %q", path, sec.ID)
		}
		if seenSettings[sec.ID] {
			return fmt.Errorf("%s.id: duplicate settings section id %q", path, sec.ID)
		}
		seenSettings[sec.ID] = true
		if err := validateLocalized(sec.Title, true); err != nil {
			return fmt.Errorf("%s.title: %w", path, err)
		}
		if err := validateLocalized(sec.Description, false); err != nil {
			return fmt.Errorf("%s.description: %w", path, err)
		}
		if err := validateContributionEntry(path+".entry", sec.Entry); err != nil {
			return err
		}
	}
	return nil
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
	if m.Contributes != nil {
		if !seenCap[CapabilityUI] {
			return fmt.Errorf("manifest: contributes requires capability %q", CapabilityUI)
		}
		if err := validateContributes(m.Contributes); err != nil {
			return fmt.Errorf("manifest: %w", err)
		}
	}
	return nil
}

// Compatible reports whether the plugin supports the running Ollamax version.
func (m Manifest) Compatible(ollamaxVersion string) (bool, error) {
	return MatchVersionRange(ollamaxVersion, m.Engines.Ollamax)
}
