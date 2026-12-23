package pluginmarket

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const (
	// IndexFormat is the marketplace index schema version.
	IndexFormat = 1
	// MaxIndexBytes is the default maximum accepted index size (128 MiB, like DSH).
	MaxIndexBytes = 128 << 20
	// MaxInlineIconBytes is the maximum decoded size of an inline data: icon (32 KiB).
	MaxInlineIconBytes = 32 << 10
)

// MarketIndexError describes an index validation failure at a JSON path.
type MarketIndexError struct {
	Path   string
	Reason string
}

func (e *MarketIndexError) Error() string {
	return fmt.Sprintf("market index error at %s: %s", e.Path, e.Reason)
}

func indexErr(path, reason string) error {
	return &MarketIndexError{Path: path, Reason: reason}
}

// MarketSource describes where a plugin version is fetched from.
type MarketSource struct {
	Type string `json:"type"` // "https" or "git"

	// https source
	URL         string `json:"url,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	Signature   string `json:"signature,omitempty"` // optional cosign bundle (.sigstore.json) URL
	RegistryURL string `json:"-"`

	// git source
	Commit string `json:"commit,omitempty"`
	Path   string `json:"path,omitempty"`
}

// MarketEngines is the engine compatibility range attached to a version.
type MarketEngines struct {
	Ollamax string `json:"ollamax,omitempty"`
}

// MarketVersion is one installable version of a plugin.
type MarketVersion struct {
	Version          string        `json:"version"`
	PublishTimestamp int64         `json:"publishTimestamp"`
	Source           MarketSource  `json:"source"`
	Engines          MarketEngines `json:"engines,omitempty"`
}

// MarketRepository links to source code.
type MarketRepository struct {
	URL       string `json:"url"`
	Directory string `json:"directory,omitempty"`
}

// PluginMetadata holds discovery classification for a plugin.
type PluginMetadata struct {
	Category string              `json:"category,omitempty"`
	Labels   []string            `json:"labels,omitempty"`
	SortKeys map[string]*float64 `json:"sortKeys,omitempty"`
}

// MarketPlugin is one plugin entry in the index.
type MarketPlugin struct {
	Name        string            `json:"name"`
	Title       LocalizedText     `json:"title,omitempty"`
	Description LocalizedText     `json:"description,omitempty"`
	Icon        string            `json:"icon,omitempty"`
	Author      string            `json:"author,omitempty"`
	Homepage    string            `json:"homepage,omitempty"`
	Repository  *MarketRepository `json:"repository,omitempty"`
	Metadata    *PluginMetadata   `json:"metadata,omitempty"`
	Versions    []MarketVersion   `json:"versions"`
}

// MarketCategory declares a category for filtering.
type MarketCategory struct {
	Title LocalizedText `json:"title"`
}

// MarketSortKey declares a sortable metric.
type MarketSortKey struct {
	Title LocalizedText `json:"title"`
	Order string        `json:"order,omitempty"`
}

// MarketMetadata declares index-level filter and sort vocabularies.
type MarketMetadata struct {
	Categories map[string]MarketCategory `json:"categories,omitempty"`
	Labels     map[string]MarketCategory `json:"labels,omitempty"`
	SortKeys   map[string]MarketSortKey  `json:"sortKeys,omitempty"`
}

// MarketIndex is the root document ("format": 1).
type MarketIndex struct {
	Format      int             `json:"format"`
	Title       LocalizedText   `json:"title"`
	Description LocalizedText   `json:"description,omitempty"`
	Metadata    *MarketMetadata `json:"metadata,omitempty"`
	Plugins     []MarketPlugin  `json:"plugins"`
}

// InstallSpec is the resolved, integrity-locked target to install.
type InstallSpec struct {
	Name         string
	Version      string
	Kind         string // "https" or "git"
	URL          string // download URL (https) or git URL with #commit
	SHA256       string // expected sha256 for https kind
	SignatureURL string
	SubPath      string // optional sub-directory for git kind
}

// InstallTarget resolves the exact install parameters for a version.
func InstallTarget(pluginName string, v MarketVersion) (InstallSpec, error) {
	switch v.Source.Type {
	case "https":
		return InstallSpec{
			Name: pluginName, Version: v.Version, Kind: "https",
			URL: v.Source.URL, SHA256: v.Source.SHA256, SignatureURL: v.Source.Signature,
		}, nil
	case "git":
		url := strings.TrimSuffix(v.Source.URL, ".git") + ".git"
		return InstallSpec{
			Name: pluginName, Version: v.Version, Kind: "git",
			URL: url + "#" + v.Source.Commit, SubPath: v.Source.Path,
		}, nil
	}
	return InstallSpec{}, fmt.Errorf("unsupported source type %q", v.Source.Type)
}

// ParseIndex parses and validates an index JSON document. Relative icon URLs
// are validated relative to sourceURL when sourceURL is provided.
func ParseIndex(data []byte, sourceURL string) (MarketIndex, error) {
	if len(data) > MaxIndexBytes {
		return MarketIndex{}, fmt.Errorf("index exceeds %d bytes", MaxIndexBytes)
	}
	var idx MarketIndex
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&idx); err != nil {
		return MarketIndex{}, fmt.Errorf("invalid index JSON: %w", err)
	}
	// Reject trailing garbage after the JSON object.
	if dec.More() {
		return MarketIndex{}, fmt.Errorf("unexpected trailing data after index JSON")
	}
	if err := ValidateIndex(idx, sourceURL); err != nil {
		return MarketIndex{}, err
	}
	for i := range idx.Plugins {
		versions := idx.Plugins[i].Versions
		sort.Slice(versions, func(a, b int) bool {
			cmp, _ := compareVersions(versions[a].Version, versions[b].Version)
			return cmp > 0
		})
	}
	return idx, nil
}

func validateIcon(icon, baseURL string) error {
	if strings.HasPrefix(icon, "data:") {
		// data:image/(svg+xml|png|jpeg|webp);base64,<payload>
		const marker = ";base64,"
		idx := strings.Index(icon, marker)
		if idx < 0 {
			return fmt.Errorf("data: icon must be base64-encoded")
		}
		mime := strings.TrimPrefix(icon[:idx], "data:")
		switch mime {
		case "image/svg+xml", "image/png", "image/jpeg", "image/webp":
		default:
			return fmt.Errorf("unsupported icon mime type %q", mime)
		}
		raw, err := base64.StdEncoding.DecodeString(icon[idx+len(marker):])
		if err != nil {
			return fmt.Errorf("invalid base64 icon")
		}
		if len(raw) > MaxInlineIconBytes {
			return fmt.Errorf("inline icon exceeds %d bytes", MaxInlineIconBytes)
		}
		return nil
	}
	if strings.Contains(icon, "://") {
		if !httpsURL(icon) {
			return fmt.Errorf("absolute icon URL must use https://")
		}
		return nil
	}
	// Relative icon: resolved against the index URL, must not traverse upwards
	// or carry credentials/fragments, and must not start with // (scheme-relative).
	if strings.HasPrefix(icon, "//") || strings.Contains(icon, "..") || strings.Contains(icon, `#`) {
		return fmt.Errorf("invalid relative icon path %q", icon)
	}
	if baseURL != "" && !httpsURL(baseURL) {
		// Local files (file://) are allowed only for git-sourced indexes; keep https strict.
		return fmt.Errorf("relative icon requires an https index URL")
	}
	return nil
}

// ValidateIndex checks every rule of the format. Unknown object members are
// ignored (forward compatibility), but declared fields and source types must
// have valid values. Only the first violation is returned.
func ValidateIndex(idx MarketIndex, sourceURL string) error {
	if idx.Format != IndexFormat {
		return indexErr("format", fmt.Sprintf("must be %d, got %d", IndexFormat, idx.Format))
	}
	if err := validateLocalized(idx.Title, true); err != nil {
		return indexErr("title", err.Error())
	}
	if err := validateLocalized(idx.Description, false); err != nil {
		return indexErr("description", err.Error())
	}
	if idx.Metadata != nil {
		for k, c := range idx.Metadata.Categories {
			if err := validateLocalized(c.Title, true); err != nil {
				return indexErr("metadata.categories."+k+".title", err.Error())
			}
		}
		for k, l := range idx.Metadata.Labels {
			if err := validateLocalized(l.Title, true); err != nil {
				return indexErr("metadata.labels."+k+".title", err.Error())
			}
		}
		for k, sk := range idx.Metadata.SortKeys {
			if err := validateLocalized(sk.Title, true); err != nil {
				return indexErr("metadata.sortKeys."+k+".title", err.Error())
			}
			if sk.Order != "" && sk.Order != "asc" && sk.Order != "desc" {
				return indexErr("metadata.sortKeys."+k+".order", "must be asc or desc")
			}
		}
	}
	if len(idx.Plugins) == 0 {
		return indexErr("plugins", "must contain at least one plugin")
	}
	seen := map[string]bool{}
	for i, p := range idx.Plugins {
		pPath := fmt.Sprintf("plugins[%d]", i)
		if !pluginIDPattern.MatchString(p.Name) || len(p.Name) > 128 {
			return indexErr(pPath+".name", fmt.Sprintf("invalid plugin name %q", p.Name))
		}
		if seen[p.Name] {
			return indexErr(pPath+".name", fmt.Sprintf("duplicate plugin name %q", p.Name))
		}
		seen[p.Name] = true
		if err := validateLocalized(p.Title, false); err != nil {
			return indexErr(pPath+".title", err.Error())
		}
		if err := validateLocalized(p.Description, false); err != nil {
			return indexErr(pPath+".description", err.Error())
		}
		if p.Icon != "" {
			if err := validateIcon(p.Icon, sourceURL); err != nil {
				return indexErr(pPath+".icon", err.Error())
			}
		}
		if p.Homepage != "" && !httpOrHTTPSURL(p.Homepage) {
			return indexErr(pPath+".homepage", "must be an http(s) URL")
		}
		if p.Repository != nil {
			if !httpOrHTTPSURL(p.Repository.URL) {
				return indexErr(pPath+".repository.url", "must be an http(s) URL")
			}
			if p.Repository.Directory != "" && !cleanRelPath(p.Repository.Directory) {
				return indexErr(pPath+".repository.directory", "must be a clean relative path")
			}
		}
		if p.Metadata != nil {
			if p.Metadata.Category != "" && idx.Metadata != nil {
				if _, ok := idx.Metadata.Categories[p.Metadata.Category]; !ok {
					return indexErr(pPath+".metadata.category", fmt.Sprintf("undeclared category %q", p.Metadata.Category))
				}
			}
			for j, lbl := range p.Metadata.Labels {
				if idx.Metadata == nil {
					return indexErr(pPath+".metadata.labels", "labels require root metadata.labels")
				}
				if _, ok := idx.Metadata.Labels[lbl]; !ok {
					return indexErr(fmt.Sprintf("%s.metadata.labels[%d]", pPath, j), fmt.Sprintf("undeclared label %q", lbl))
				}
			}
		}
		if len(p.Versions) == 0 {
			return indexErr(pPath+".versions", "must list at least one version")
		}
		seenVer := map[string]bool{}
		for j, v := range p.Versions {
			vPath := fmt.Sprintf("%s.versions[%d]", pPath, j)
			if !validVersion(v.Version) {
				return indexErr(vPath+".version", fmt.Sprintf("must be exact SemVer (3 or 4 parts), got %q", v.Version))
			}
			if seenVer[v.Version] {
				return indexErr(vPath+".version", fmt.Sprintf("duplicate version %q", v.Version))
			}
			seenVer[v.Version] = true
			if v.PublishTimestamp <= 0 {
				return indexErr(vPath+".publishTimestamp", "must be a positive Unix timestamp")
			}
			if err := ValidateRangeExpr(v.Engines.Ollamax); err != nil {
				return indexErr(vPath+".engines.ollamax", err.Error())
			}
			switch v.Source.Type {
			case "https":
				if !httpsURL(v.Source.URL) {
					return indexErr(vPath+".source.url", "https source URL must use https:// without credentials or fragments")
				}
				if !validHexDigest(v.Source.SHA256, 64) {
					return indexErr(vPath+".source.sha256", "must be 64 lowercase hex characters")
				}
				if v.Source.Signature != "" {
					if !httpsURL(v.Source.Signature) && !cleanRelPath(v.Source.Signature) {
						return indexErr(vPath+".source.signature", "must be an https URL or relative path")
					}
				}
			case "git":
				if !httpsURL(v.Source.URL) {
					return indexErr(vPath+".source.url", "git source URL must use https://")
				}
				if !validHexDigest(v.Source.Commit, 40) {
					return indexErr(vPath+".source.commit", "must be a full 40-hex commit SHA")
				}
				if v.Source.Path != "" && !cleanRelPath(v.Source.Path) {
					return indexErr(vPath+".source.path", "must be a clean relative path")
				}
			default:
				return indexErr(vPath+".source.type", fmt.Sprintf("must be https or git, got %q", v.Source.Type))
			}
		}
	}
	return nil
}

// ValidatePluginID checks a plugin identifier ("scope/name" or "name").
func ValidatePluginID(id string) error {
	if !pluginIDPattern.MatchString(id) || len(id) > 128 {
		return fmt.Errorf("invalid plugin id %q", id)
	}
	return nil
}

// ValidateMarketVersion checks a single version record's fields (same rules
// as index validation) so callers installing outside a full index stay safe.
func ValidateMarketVersion(pluginName string, v MarketVersion) error {
	idx := MarketIndex{
		Format:  IndexFormat,
		Title:   LocalizedText{"en": "check"},
		Plugins: []MarketPlugin{{Name: pluginName, Versions: []MarketVersion{v}}},
	}
	return ValidateIndex(idx, "")
}
