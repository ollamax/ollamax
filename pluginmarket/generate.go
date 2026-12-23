package pluginmarket

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// BuildInput points at one local plugin directory containing ollamax.plugin.json.
type BuildInput struct {
	Dir       string   `json:"dir"`
	URL       string   `json:"url"`                 // https URL where the packaged bundle will be served
	Signature string   `json:"signature,omitempty"` // optional cosign bundle URL
	Category  string   `json:"category,omitempty"`  // discovery category (defaults to first capability)
	Labels    []string `json:"labels,omitempty"`
	PublishAt int64    `json:"publishTimestamp,omitempty"` // optional explicit timestamp
}

// BuildSpec is a sources file for the generator (like DSH's generator input).
type BuildSpec struct {
	Title       LocalizedText   `json:"title"`
	Description LocalizedText   `json:"description,omitempty"`
	IndexURL    string          `json:"indexUrl,omitempty"` // https URL where index.json will live (for relative icon validation)
	Metadata    *MarketMetadata `json:"metadata,omitempty"`
	Plugins     []BuildInput    `json:"plugins"`
}

// ComputeDirSHA256 computes a deterministic SHA-256 over all regular files in
// dir (excluding node_modules and dot-prefixed files), hashing for each file
// its slash-separated relative path, NUL byte, and content SHA-256. This gives
// a tamper-evident fingerprint for an unpacked plugin package.
func ComputeDirSHA256(dir string) (string, error) {
	type fileEntry struct {
		rel string
		abs string
	}
	var files []fileEntry
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if p != dir && (name == "node_modules" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			// Symlinks and other non-regular files never count (matches DSH generator safety).
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		files = append(files, fileEntry{rel: filepath.ToSlash(rel), abs: p})
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	h := sha256.New()
	for _, f := range files {
		data, err := os.ReadFile(f.abs)
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(data)
		h.Write([]byte(f.rel))
		h.Write([]byte{0})
		h.Write([]byte(hex.EncodeToString(sum[:])))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// BuildIndex builds and validates a MarketIndex from local plugin directories.
// It never executes plugin code: it only reads ollamax.plugin.json and hashes files.
func BuildIndex(spec BuildSpec, nowUnix int64) (MarketIndex, error) {
	if len(spec.Plugins) == 0 {
		return MarketIndex{}, fmt.Errorf("build spec lists no plugins")
	}
	meta := spec.Metadata
	if meta == nil {
		meta = &MarketMetadata{}
	}
	if meta.Categories == nil {
		meta.Categories = map[string]MarketCategory{}
	}
	if meta.Labels == nil {
		meta.Labels = map[string]MarketCategory{}
	}
	ensureCategory := func(id string) {
		if id != "" {
			if _, ok := meta.Categories[id]; !ok {
				meta.Categories[id] = MarketCategory{Title: LocalizedText{"en": id, "zh": id}}
			}
		}
	}
	ensureLabel := func(id string) {
		if id != "" {
			if _, ok := meta.Labels[id]; !ok {
				meta.Labels[id] = MarketCategory{Title: LocalizedText{"en": id, "zh": id}}
			}
		}
	}

	index := MarketIndex{
		Format:      IndexFormat,
		Title:       spec.Title,
		Description: spec.Description,
		Metadata:    meta,
	}

	for i, in := range spec.Plugins {
		data, err := os.ReadFile(filepath.Join(in.Dir, ManifestFileName))
		if err != nil {
			return MarketIndex{}, fmt.Errorf("plugin %d: read manifest: %w", i, err)
		}
		m, err := ParseManifest(data)
		if err != nil {
			return MarketIndex{}, fmt.Errorf("plugin %d: %w", i, err)
		}
		if !httpsURL(in.URL) {
			return MarketIndex{}, fmt.Errorf("plugin %s: url must be an https:// download URL", m.ID)
		}
		digest, err := ComputeDirSHA256(in.Dir)
		if err != nil {
			return MarketIndex{}, fmt.Errorf("plugin %s: hash directory: %w", m.ID, err)
		}
		ts := in.PublishAt
		if ts == 0 {
			ts = nowUnix
		}
		cat := in.Category
		if cat == "" {
			cat = m.Capabilities[0]
		}
		ensureCategory(cat)
		labels := in.Labels
		if len(labels) == 0 {
			labels = m.Capabilities
		}
		for _, lbl := range labels {
			ensureLabel(lbl)
		}
		var desc LocalizedText
		if m.Description != "" {
			desc = LocalizedText{"en": m.Description, "zh": m.Description}
		}
		index.Plugins = append(index.Plugins, MarketPlugin{
			Name:        m.ID,
			Title:       LocalizedText{"en": m.Name, "zh": m.Name},
			Description: desc,
			Author:      m.Author,
			Homepage:    m.Homepage,
			Metadata:    &PluginMetadata{Category: cat, Labels: labels},
			Versions: []MarketVersion{{
				Version:          m.Version,
				PublishTimestamp: ts,
				Engines:          MarketEngines{Ollamax: m.Engines.Ollamax},
				Source: MarketSource{
					Type:      "https",
					URL:       in.URL,
					SHA256:    digest,
					Signature: in.Signature,
				},
			}},
		})
	}
	if err := ValidateIndex(index, spec.IndexURL); err != nil {
		return MarketIndex{}, err
	}
	return index, nil
}

// WriteIndex serializes idx as indented UTF-8 JSON with a trailing newline.
func WriteIndex(idx MarketIndex) ([]byte, error) {
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
