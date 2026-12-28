package pluginhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ollamax/ollamax/plugininstall"
	"github.com/ollamax/ollamax/pluginmarket"
)

const (
	// StateFileName is the per-plugin state file inside the plugin root.
	StateFileName = "plugins.state.json"
	// StateFormat is the plugins.state.json schema version.
	StateFormat = 1
	// DefaultCatalogTTL is how long a fetched marketplace index is reused.
	DefaultCatalogTTL = 5 * time.Minute
	// MaxSettingsBytes caps one plugin's settings JSON document.
	MaxSettingsBytes = 64 << 10
	// MaxAssetBytes caps a single static UI asset served to the frontend.
	MaxAssetBytes = 16 << 20
)

// DefaultRoot returns the default plugin root directory: OLLAMAX_PLUGINS_DIR
// when set, otherwise ~/.ollamax/plugins.
func DefaultRoot() string {
	if v := strings.TrimSpace(os.Getenv("OLLAMAX_PLUGINS_DIR")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", ".ollamax", "plugins")
	}
	return filepath.Join(home, ".ollamax", "plugins")
}

// Config configures a Host.
type Config struct {
	// Root is the managed plugin root directory. Defaults to DefaultRoot().
	Root string
	// OllamaxVersion is the running Ollamax version, used for engine range checks.
	OllamaxVersion string
	// MarketURL is the marketplace index URL. Defaults to pluginmarket.DefaultMarketplaceURL.
	MarketURL string
	// Client is the HTTP client used for index downloads. Defaults to a 30s client.
	Client *http.Client
	// CatalogTTL controls marketplace index caching. Defaults to DefaultCatalogTTL.
	CatalogTTL time.Duration
	// RequireSignature rejects plugin bundles that do not declare a Signature URL.
	RequireSignature bool
}

// PluginState is the per-plugin persisted state.
type PluginState struct {
	Enabled  bool           `json:"enabled"`
	Settings map[string]any `json:"settings,omitempty"`
}

// StateFile is plugins.state.json.
type StateFile struct {
	Format  int                    `json:"format"`
	Plugins map[string]PluginState `json:"plugins"`
}

// InstalledPlugin is one installed plugin as returned to the UI.
type InstalledPlugin struct {
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Version      string                 `json:"version"`
	Enabled      bool                   `json:"enabled"`
	Capabilities []string               `json:"capabilities"`
	Permissions  []string               `json:"permissions"`
	InstalledAt  int64                  `json:"installedAt"`
	Settings     map[string]any         `json:"settings,omitempty"`
	Manifest     *pluginmarket.Manifest `json:"manifest,omitempty"`
	// Error is set when the installed manifest cannot be parsed any more.
	Error string `json:"error,omitempty"`
}

// Catalog is the marketplace index plus cache metadata.
type Catalog struct {
	Source    string                   `json:"source"`
	FetchedAt int64                    `json:"fetchedAt"`
	Stale     bool                     `json:"stale,omitempty"`
	Index     pluginmarket.MarketIndex `json:"index"`
}

// RuntimePlugin is the state the desktop UI needs to render plugin surfaces.
type RuntimePlugin struct {
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	Version   string                 `json:"version"`
	Manifest  *pluginmarket.Manifest `json:"manifest"`
	Settings  map[string]any         `json:"settings,omitempty"`
	AssetBase string                 `json:"assetBase"`
}

// Host manages installed plugins, their state and the marketplace catalog.
type Host struct {
	root       string
	installer  *plugininstall.Installer
	version    string
	marketURL  string
	client     *http.Client
	catalogTTL time.Duration

	mu    sync.Mutex // guards state file mutations
	catMu sync.Mutex // serializes catalog refreshes
	cat   pluginmarket.MarketIndex
	catAt time.Time
	catOK bool
}

// New validates cfg and returns a Host.
func New(cfg Config) (*Host, error) {
	root := strings.TrimSpace(cfg.Root)
	if root == "" {
		root = DefaultRoot()
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: pluginmarket.DefaultMarketplaceHTTPTimeout}
	}
	requireSig := cfg.RequireSignature || os.Getenv("OLLAMAX_REQUIRE_PLUGIN_SIGNATURE") == "1"
	inst, err := plugininstall.New(plugininstall.Config{Root: abs, Client: cfg.Client, RequireSignature: requireSig})
	if err != nil {
		return nil, err
	}
	marketURL := strings.TrimSpace(cfg.MarketURL)
	if marketURL == "" {
		marketURL = pluginmarket.DefaultMarketplaceURL
	}
	ttl := cfg.CatalogTTL
	if ttl <= 0 {
		ttl = DefaultCatalogTTL
	}
	return &Host{
		root:       abs,
		installer:  inst,
		version:    cfg.OllamaxVersion,
		marketURL:  marketURL,
		client:     client,
		catalogTTL: ttl,
	}, nil
}

// Root returns the managed plugin root directory.
func (h *Host) Root() string { return h.root }

func (h *Host) statePath() string { return filepath.Join(h.root, StateFileName) }

func (h *Host) readState() (StateFile, error) {
	empty := StateFile{Format: StateFormat, Plugins: map[string]PluginState{}}
	data, err := os.ReadFile(h.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	var st StateFile
	if err := json.Unmarshal(data, &st); err != nil {
		return empty, fmt.Errorf("read %s: %w", StateFileName, err)
	}
	if st.Plugins == nil {
		st.Plugins = map[string]PluginState{}
	}
	return st, nil
}

func (h *Host) writeState(st StateFile) error {
	if err := os.MkdirAll(h.root, 0o755); err != nil {
		return err
	}
	st.Format = StateFormat
	if st.Plugins == nil {
		st.Plugins = map[string]PluginState{}
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(h.root, ".state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, h.statePath()); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// stateFor returns the state of id, defaulting to enabled when no record exists
// (freshly installed plugins are usable immediately).
func stateFor(st StateFile, id string) PluginState {
	if ps, ok := st.Plugins[id]; ok {
		return ps
	}
	return PluginState{Enabled: true}
}

func (h *Host) installedSet() (map[string]bool, error) {
	lf, err := h.installer.List()
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(lf.Plugins))
	for id := range lf.Plugins {
		set[id] = true
	}
	return set, nil
}

// Installed returns every installed plugin with its state and parsed manifest.
func (h *Host) Installed() ([]InstalledPlugin, error) {
	lf, err := h.installer.List()
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	st, stErr := h.readState()
	h.mu.Unlock()
	if stErr != nil {
		return nil, stErr
	}
	out := make([]InstalledPlugin, 0, len(lf.Plugins))
	for id, entry := range lf.Plugins {
		ps := stateFor(st, id)
		item := InstalledPlugin{
			ID:           id,
			Name:         entry.Name,
			Version:      entry.Version,
			Enabled:      ps.Enabled,
			Capabilities: entry.Capabilities,
			Permissions:  entry.Permissions,
			InstalledAt:  entry.InstalledAt,
			Settings:     ps.Settings,
		}
		dir, derr := h.installer.PluginDir(id)
		if derr == nil {
			if data, rerr := os.ReadFile(filepath.Join(dir, pluginmarket.ManifestFileName)); rerr == nil {
				if m, perr := pluginmarket.ParseManifest(data); perr == nil {
					item.Manifest = &m
					if item.Name == "" {
						item.Name = m.Name
					}
				} else {
					item.Error = perr.Error()
				}
			}
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// Catalog returns the marketplace index, cached for CatalogTTL. On refresh
// failure the last known good index is served with Stale=true.
func (h *Host) Catalog(ctx context.Context, refresh bool) (Catalog, error) {
	h.catMu.Lock()
	defer h.catMu.Unlock()
	if !refresh && h.catOK && time.Since(h.catAt) < h.catalogTTL {
		return Catalog{Source: h.marketURL, FetchedAt: h.catAt.Unix(), Index: h.cat}, nil
	}
	idx, err := pluginmarket.FetchIndex(ctx, h.client, h.marketURL)
	if err != nil {
		if h.catOK {
			return Catalog{Source: h.marketURL, FetchedAt: h.catAt.Unix(), Stale: true, Index: h.cat}, nil
		}
		return Catalog{}, err
	}
	h.cat = idx
	h.catAt = time.Now()
	h.catOK = true
	return Catalog{Source: h.marketURL, FetchedAt: h.catAt.Unix(), Index: idx}, nil
}

func (h *Host) findVersion(ctx context.Context, id, version string) (pluginmarket.MarketVersion, error) {
	cat, err := h.Catalog(ctx, false)
	if err != nil {
		return pluginmarket.MarketVersion{}, fmt.Errorf("load marketplace index: %w", err)
	}
	var plugin *pluginmarket.MarketPlugin
	for i := range cat.Index.Plugins {
		if cat.Index.Plugins[i].Name == id {
			plugin = &cat.Index.Plugins[i]
			break
		}
	}
	if plugin == nil {
		return pluginmarket.MarketVersion{}, fmt.Errorf("plugin %q not found in marketplace", id)
	}
	if len(plugin.Versions) == 0 {
		return pluginmarket.MarketVersion{}, fmt.Errorf("plugin %q has no versions", id)
	}
	if version == "" {
		// ParseIndex sorts versions newest first.
		return plugin.Versions[0], nil
	}
	for _, v := range plugin.Versions {
		if v.Version == version {
			return v, nil
		}
	}
	return pluginmarket.MarketVersion{}, fmt.Errorf("version %q not found for plugin %q", version, id)
}

// Install downloads, verifies and activates id at version (latest when empty).
func (h *Host) Install(ctx context.Context, id, version string) (InstalledPlugin, error) {
	if err := pluginmarket.ValidatePluginID(id); err != nil {
		return InstalledPlugin{}, err
	}
	target, err := h.findVersion(ctx, id, version)
	if err != nil {
		return InstalledPlugin{}, err
	}
	if h.version != "" && target.Engines.Ollamax != "" {
		if ok, err := pluginmarket.MatchVersionRange(h.version, target.Engines.Ollamax); err == nil && !ok {
			return InstalledPlugin{}, fmt.Errorf("plugin %q %s requires Ollamax %s (current %s)", id, target.Version, target.Engines.Ollamax, h.version)
		}
	}
	if _, err := h.installer.Install(ctx, id, target); err != nil {
		return InstalledPlugin{}, err
	}

	h.mu.Lock()
	st, stErr := h.readState()
	if stErr == nil {
		ps := stateFor(st, id)
		ps.Enabled = true
		st.Plugins[id] = ps
		stErr = h.writeState(st)
	}
	h.mu.Unlock()
	if stErr != nil {
		return InstalledPlugin{}, stErr
	}

	list, err := h.Installed()
	if err != nil {
		return InstalledPlugin{}, err
	}
	for _, p := range list {
		if p.ID == id {
			return p, nil
		}
	}
	return InstalledPlugin{ID: id, Version: target.Version, Enabled: true}, nil
}

// Uninstall removes an installed plugin and its state.
func (h *Host) Uninstall(id string) error {
	if err := pluginmarket.ValidatePluginID(id); err != nil {
		return err
	}
	if err := h.installer.Uninstall(id); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if st, err := h.readState(); err == nil {
		if _, ok := st.Plugins[id]; ok {
			delete(st.Plugins, id)
			_ = h.writeState(st)
		}
	}
	return nil
}

// SetEnabled toggles a plugin's enabled flag.
func (h *Host) SetEnabled(id string, enabled bool) error {
	if err := pluginmarket.ValidatePluginID(id); err != nil {
		return err
	}
	installed, err := h.installedSet()
	if err != nil {
		return err
	}
	if !installed[id] {
		return fmt.Errorf("plugin %q is not installed", id)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st, err := h.readState()
	if err != nil {
		return err
	}
	ps := stateFor(st, id)
	ps.Enabled = enabled
	st.Plugins[id] = ps
	return h.writeState(st)
}

// GetSettings returns a plugin's settings object (never nil).
func (h *Host) GetSettings(id string) (map[string]any, error) {
	if err := pluginmarket.ValidatePluginID(id); err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st, err := h.readState()
	if err != nil {
		return nil, err
	}
	ps := stateFor(st, id)
	if ps.Settings == nil {
		return map[string]any{}, nil
	}
	return ps.Settings, nil
}

// SetSettings replaces a plugin's settings object.
func (h *Host) SetSettings(id string, values map[string]any) (map[string]any, error) {
	if err := pluginmarket.ValidatePluginID(id); err != nil {
		return nil, err
	}
	installed, err := h.installedSet()
	if err != nil {
		return nil, err
	}
	if !installed[id] {
		return nil, fmt.Errorf("plugin %q is not installed", id)
	}
	if values == nil {
		values = map[string]any{}
	}
	blob, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("settings must be JSON-serializable: %w", err)
	}
	if len(blob) > MaxSettingsBytes {
		return nil, fmt.Errorf("settings exceed %d bytes", MaxSettingsBytes)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st, err := h.readState()
	if err != nil {
		return nil, err
	}
	ps := stateFor(st, id)
	ps.Settings = values
	st.Plugins[id] = ps
	if err := h.writeState(st); err != nil {
		return nil, err
	}
	return values, nil
}

// Runtime returns enabled plugins that contribute UI or settings surfaces.
func (h *Host) Runtime() ([]RuntimePlugin, error) {
	installed, err := h.Installed()
	if err != nil {
		return nil, err
	}
	out := []RuntimePlugin{}
	for _, p := range installed {
		if !p.Enabled || p.Manifest == nil || p.Manifest.Contributes == nil {
			continue
		}
		out = append(out, RuntimePlugin{
			ID:        p.ID,
			Name:      p.Name,
			Version:   p.Version,
			Manifest:  p.Manifest,
			Settings:  p.Settings,
			AssetBase: AssetPrefix + p.ID + "/",
		})
	}
	return out, nil
}

// AssetPrefix is the public URL prefix for plugin static assets.
const AssetPrefix = "/api/v1/plugin-market/asset/"

// ResolveAssetPath splits a decoded asset route path (the part after
// AssetPrefix) into the longest matching installed plugin id and the relative
// asset path inside that plugin.
func (h *Host) ResolveAssetPath(rest string) (id, rel string, ok bool) {
	installed, err := h.installedSet()
	if err != nil {
		return "", "", false
	}
	best := ""
	for cand := range installed {
		if strings.HasPrefix(rest, cand+"/") && len(cand) > len(best) {
			best = cand
		}
	}
	if best == "" {
		return "", "", false
	}
	return best, strings.TrimPrefix(rest, best+"/"), true
}

func cleanAssetRel(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\") ||
		strings.Contains(p, "\\") || strings.Contains(p, ":") || strings.ContainsRune(p, 0) {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// Asset reads a static file from an installed, enabled plugin. rel is a
// slash-separated path relative to the plugin root. It returns the file bytes
// and the Content-Type to serve them with.
func (h *Host) Asset(id, rel string) ([]byte, string, error) {
	if err := pluginmarket.ValidatePluginID(id); err != nil {
		return nil, "", err
	}
	installed, err := h.installedSet()
	if err != nil {
		return nil, "", err
	}
	if !installed[id] {
		return nil, "", fmt.Errorf("plugin %q is not installed", id)
	}
	h.mu.Lock()
	st, stErr := h.readState()
	h.mu.Unlock()
	if stErr == nil && !stateFor(st, id).Enabled {
		return nil, "", fmt.Errorf("plugin %q is disabled", id)
	}
	if !cleanAssetRel(rel) {
		return nil, "", fmt.Errorf("invalid asset path")
	}
	dir, err := h.installer.PluginDir(id)
	if err != nil {
		return nil, "", err
	}
	rootAbs, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", err
	}
	target := filepath.Join(rootAbs, filepath.FromSlash(rel))
	relToRoot, err := filepath.Rel(rootAbs, target)
	if err != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return nil, "", fmt.Errorf("asset path escapes plugin directory")
	}
	info, err := os.Stat(target)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() {
		return nil, "", fmt.Errorf("asset %q is not a regular file", rel)
	}
	if info.Size() > MaxAssetBytes {
		return nil, "", fmt.Errorf("asset %q exceeds %d bytes", rel, MaxAssetBytes)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, "", err
	}
	return data, AssetContentType(rel), nil
}

// AssetContentType maps a plugin asset path to its Content-Type.
func AssetContentType(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".txt", ".md":
		return "text/plain; charset=utf-8"
	}
	return "application/octet-stream"
}
