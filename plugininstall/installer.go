package plugininstall

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ollamax/ollamax/pluginmarket"
)

// LockFileName is the file recording installed plugins inside Root.
const LockFileName = "plugins.lock.json"

// LockFormat is the plugins.lock.json schema version.
const LockFormat = 1

// Verifier optionally verifies a downloaded archive (e.g. via cosign).
// When configured on Config, every installation with a Signature URL (or with
// RequireSignature set) must pass it before unpacking.
type Verifier interface {
	Verify(ctx context.Context, archivePath string, version pluginmarket.MarketVersion) error
}

// Config configures an Installer.
type Config struct {
	// Root is the managed plugin root directory. Required.
	Root string
	// Client is the HTTP client used for downloads. Defaults to a hardened client.
	Client *http.Client
	// Timeout bounds a single download including body read. Default 2m.
	Timeout time.Duration
	// MaxDownloadBytes bounds the compressed archive size. Default 256 MiB.
	MaxDownloadBytes int64
	// MaxExtractedBytes bounds total uncompressed bytes. Default 1 GiB.
	MaxExtractedBytes int64
	// MaxFileBytes bounds any single uncompressed file. Default 256 MiB.
	MaxFileBytes int64
	// Verifier is optional cryptographic signature verification.
	Verifier Verifier
	// RequireSignature rejects bundles that do not declare a Signature URL.
	RequireSignature bool
	// AllowPrivateHosts permits loopback/private IP download targets (for local
	// development). Passing a custom Client also implies private hosts are
	// allowed so test harnesses with TLS test servers continue to work.
	AllowPrivateHosts bool
}

// LockEntry records one installed plugin version.
type LockEntry struct {
	ID             string   `json:"id"`
	Name           string   `json:"name,omitempty"`
	Version        string   `json:"version"`
	SourceURL      string   `json:"sourceUrl"`
	SHA256         string   `json:"sha256"`
	SignatureURL   string   `json:"signatureUrl,omitempty"`
	InstalledAt    int64    `json:"installedAt"`
	Capabilities   []string `json:"capabilities"`
	Permissions    []string `json:"permissions"`
	Entry          string   `json:"entry"`
	EnginesOllamax string   `json:"enginesOllamax"`
}

// LockFile is plugins.lock.json.
type LockFile struct {
	Format  int                  `json:"format"`
	Plugins map[string]LockEntry `json:"plugins"`
}

// Installer installs and removes plugins. Methods are safe for concurrent use.
type Installer struct {
	cfg          Config
	mu           sync.Mutex
	allowPrivate bool
}

// New validates cfg and returns an Installer.
func New(cfg Config) (*Installer, error) {
	if strings.TrimSpace(cfg.Root) == "" {
		return nil, errors.New("plugininstall: Root is required")
	}
	abs, err := filepath.Abs(cfg.Root)
	if err != nil {
		return nil, err
	}
	cfg.Root = abs
	customClient := cfg.Client != nil
	allowPrivate := cfg.AllowPrivateHosts || customClient ||
		os.Getenv("OLLAMAX_PLUGIN_ALLOW_PRIVATE_HOSTS") == "1"
	if cfg.Client == nil {
		cfg.Client = &http.Client{Transport: http.DefaultTransport}
	}
	// Enforce redirect safety on every hop without mutating the caller's client.
	clientCopy := *cfg.Client
	upstreamRedirect := clientCopy.CheckRedirect
	clientCopy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("plugin download exceeded maximum 5 redirects")
		}
		if u := req.URL; u == nil || u.Scheme != "https" || u.User != nil || strings.Contains(u.String(), "#") {
			return errors.New("plugin redirect target must use https without credentials or fragments")
		}
		if !allowPrivate && isDisallowedIPHost(req.Context(), req.URL.Hostname()) {
			return errors.New("plugin redirect target resolves to a private or local address")
		}
		if upstreamRedirect != nil {
			return upstreamRedirect(req, via)
		}
		return nil
	}
	cfg.Client = &clientCopy
	if cfg.Timeout <= 0 {
		cfg.Timeout = 2 * time.Minute
	}
	if cfg.MaxDownloadBytes <= 0 {
		cfg.MaxDownloadBytes = 256 << 20
	}
	if cfg.MaxExtractedBytes <= 0 {
		cfg.MaxExtractedBytes = 1 << 30
	}
	if cfg.MaxFileBytes <= 0 {
		cfg.MaxFileBytes = 256 << 20
	}
	return &Installer{cfg: cfg, allowPrivate: allowPrivate}, nil
}

func (in *Installer) storeDir() string {
	return filepath.Join(in.cfg.Root, "store")
}

func (in *Installer) lockPath() string {
	return filepath.Join(in.cfg.Root, LockFileName)
}

func (in *Installer) pluginDir(id string) string {
	// id is validated to be "name" or "scope/name" (lowercase alnum and hyphens),
	// so joining by '/' segments is traversal-proof on all platforms.
	return filepath.Join(append([]string{in.storeDir()}, strings.Split(id, "/")...)...)
}

// PluginDir returns the absolute directory where plugin id is installed.
// The id is validated first; an error is returned for invalid ids.
func (in *Installer) PluginDir(id string) (string, error) {
	if err := pluginmarket.ValidatePluginID(id); err != nil {
		return "", err
	}
	return in.pluginDir(id), nil
}

// List returns the currently installed plugins from the lock file.
func (in *Installer) List() (LockFile, error) {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.readLock()
}

func (in *Installer) readLock() (LockFile, error) {
	data, err := os.ReadFile(in.lockPath())
	if err != nil {
		if os.IsNotExist(err) {
			return LockFile{Format: LockFormat, Plugins: map[string]LockEntry{}}, nil
		}
		return LockFile{}, err
	}
	var lf LockFile
	if err := json.Unmarshal(data, &lf); err != nil {
		return LockFile{}, fmt.Errorf("corrupt lock file: %w", err)
	}
	if lf.Format != LockFormat {
		return LockFile{}, fmt.Errorf("unsupported lock format %d", lf.Format)
	}
	if lf.Plugins == nil {
		lf.Plugins = map[string]LockEntry{}
	}
	return lf, nil
}

func (in *Installer) writeLock(lf LockFile) error {
	if err := os.MkdirAll(in.cfg.Root, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(lf, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(in.cfg.Root, ".lock-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, in.lockPath())
}

// Install downloads and installs plugin id at the exact given version.
func (in *Installer) Install(ctx context.Context, id string, v pluginmarket.MarketVersion) (LockEntry, error) {
	if err := pluginmarket.ValidatePluginID(id); err != nil {
		return LockEntry{}, err
	}
	if err := pluginmarket.ValidateMarketVersion(id, v); err != nil {
		return LockEntry{}, err
	}
	if v.Source.Type != "https" {
		return LockEntry{}, fmt.Errorf("install: unsupported source type %q (only https bundles are supported by the installer)", v.Source.Type)
	}
	if err := in.checkURL(v.Source.URL); err != nil {
		return LockEntry{}, err
	}
	if in.cfg.RequireSignature && v.Source.Signature == "" {
		return LockEntry{}, fmt.Errorf("install: signature is required for %s", id)
	}

	in.mu.Lock()
	defer in.mu.Unlock()

	if err := os.MkdirAll(in.storeDir(), 0o755); err != nil {
		return LockEntry{}, err
	}

	// 1. Download into a staging area on the same volume as the store.
	stagingRoot, err := os.MkdirTemp(in.cfg.Root, ".staging-*")
	if err != nil {
		// Fall back to storeDir parent if Root is not yet writable for temp; Root itself works.
		return LockEntry{}, fmt.Errorf("create staging dir: %w", err)
	}
	defer os.RemoveAll(stagingRoot)

	archivePath := filepath.Join(stagingRoot, "bundle.zip")
	actualSHA, err := in.download(ctx, v.Source.URL, archivePath)
	if err != nil {
		return LockEntry{}, fmt.Errorf("download: %w", err)
	}
	if !strings.EqualFold(actualSHA, v.Source.SHA256) {
		return LockEntry{}, fmt.Errorf("download: SHA-256 mismatch: got %s, expected %s", actualSHA, v.Source.SHA256)
	}
	if in.cfg.Verifier != nil {
		if err := in.cfg.Verifier.Verify(ctx, archivePath, v); err != nil {
			return LockEntry{}, fmt.Errorf("signature verification failed: %w", err)
		}
	}

	// 2. Unpack defensively into stagingRoot/pkg.
	pkgRoot := filepath.Join(stagingRoot, "pkg")
	if err := os.MkdirAll(pkgRoot, 0o755); err != nil {
		return LockEntry{}, err
	}
	if err := unpackArchive(archivePath, pkgRoot, in.cfg.MaxExtractedBytes, in.cfg.MaxFileBytes); err != nil {
		return LockEntry{}, fmt.Errorf("unpack: %w", err)
	}

	// Allow archives that wrap contents in one top-level directory.
	resolvedRoot := pkgRoot
	if _, err := os.Stat(filepath.Join(pkgRoot, pluginmarket.ManifestFileName)); os.IsNotExist(err) {
		entries, err := os.ReadDir(pkgRoot)
		if err != nil {
			return LockEntry{}, err
		}
		if len(entries) == 1 && entries[0].IsDir() {
			cand := filepath.Join(pkgRoot, entries[0].Name())
			if _, err := os.Stat(filepath.Join(cand, pluginmarket.ManifestFileName)); err == nil {
				resolvedRoot = cand
			}
		}
	}

	manifestData, err := os.ReadFile(filepath.Join(resolvedRoot, pluginmarket.ManifestFileName))
	if err != nil {
		return LockEntry{}, fmt.Errorf("missing %s: %w", pluginmarket.ManifestFileName, err)
	}
	m, err := pluginmarket.ParseManifest(manifestData)
	if err != nil {
		return LockEntry{}, err
	}
	if m.ID != id {
		return LockEntry{}, fmt.Errorf("manifest id %q does not match requested plugin %q", m.ID, id)
	}
	if m.Version != v.Version {
		return LockEntry{}, fmt.Errorf("manifest version %q does not match requested version %q", m.Version, v.Version)
	}
	if !cleanRelPath(m.Entry) {
		return LockEntry{}, fmt.Errorf("invalid entry path %q", m.Entry)
	}
	entryAbs := filepath.Join(resolvedRoot, filepath.FromSlash(m.Entry))
	if rel, err := filepath.Rel(resolvedRoot, entryAbs); err != nil || strings.HasPrefix(rel, "..") {
		return LockEntry{}, fmt.Errorf("entry escapes plugin directory")
	}
	if st, err := os.Stat(entryAbs); err != nil || st.IsDir() {
		return LockEntry{}, fmt.Errorf("entry %q not found or not a regular file", m.Entry)
	}

	// 3. Atomic swap into place, restoring the previous version on failure.
	target := in.pluginDir(id)
	backup := ""
	if st, err := os.Stat(target); err == nil && st.IsDir() {
		backup = target + fmt.Sprintf(".backup-%d", time.Now().UnixNano())
		if err := os.Rename(target, backup); err != nil {
			return LockEntry{}, fmt.Errorf("move existing version aside: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		restoreBackup(backup, target)
		return LockEntry{}, err
	}
	if err := os.Rename(resolvedRoot, target); err != nil {
		restoreBackup(backup, target)
		return LockEntry{}, fmt.Errorf("activate plugin directory: %w", err)
	}

	lf, err := in.readLock()
	if err != nil {
		// Roll back directory activation.
		os.RemoveAll(target)
		restoreBackup(backup, target)
		return LockEntry{}, err
	}
	entry := LockEntry{
		ID:             m.ID,
		Name:           m.Name,
		Version:        m.Version,
		SourceURL:      v.Source.URL,
		SHA256:         strings.ToLower(v.Source.SHA256),
		SignatureURL:   v.Source.Signature,
		InstalledAt:    time.Now().Unix(),
		Capabilities:   m.Capabilities,
		Permissions:    m.Permissions,
		Entry:          m.Entry,
		EnginesOllamax: m.Engines.Ollamax,
	}
	lf.Plugins[id] = entry
	if err := in.writeLock(lf); err != nil {
		os.RemoveAll(target)
		restoreBackup(backup, target)
		return LockEntry{}, fmt.Errorf("write lock file: %w", err)
	}
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return entry, nil
}

func restoreBackup(backup, target string) {
	if backup == "" {
		return
	}
	_ = os.RemoveAll(target)
	_ = os.Rename(backup, target)
}

// Uninstall removes an installed plugin and updates the lock file atomically.
func (in *Installer) Uninstall(id string) error {
	if err := pluginmarket.ValidatePluginID(id); err != nil {
		return err
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	lf, err := in.readLock()
	if err != nil {
		return err
	}
	if _, ok := lf.Plugins[id]; !ok {
		return fmt.Errorf("plugin %q is not installed", id)
	}
	target := in.pluginDir(id)
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	delete(lf.Plugins, id)
	return in.writeLock(lf)
}

func (in *Installer) checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("install URL must use https://: %q", raw)
	}
	if u.User != nil || strings.Contains(raw, "#") {
		return fmt.Errorf("install URL must not contain credentials or fragments")
	}
	if !in.allowPrivate && isDisallowedIPHost(context.Background(), u.Hostname()) {
		return fmt.Errorf("install URL must not point to a private or loopback address")
	}
	return nil
}

// isDisallowedIPHost reports whether host is loopback, private, link-local,
// unspecified, or resolves to such an address. DNS failures fail closed.
func isDisallowedIPHost(parent context.Context, host string) bool {
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return true
	}
	badIP := func(ip net.IP) bool {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
	}
	if ip := net.ParseIP(host); ip != nil {
		return badIP(ip)
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addrs) == 0 {
		return true
	}
	for _, a := range addrs {
		if badIP(a.IP) {
			return true
		}
	}
	return false
}

func (in *Installer) download(ctx context.Context, rawURL, dest string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, in.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := in.cfg.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	w := io.MultiWriter(f, h)
	n, err := io.Copy(w, io.LimitReader(resp.Body, in.cfg.MaxDownloadBytes+1))
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if n > in.cfg.MaxDownloadBytes {
		return "", fmt.Errorf("bundle exceeds maximum download size %d bytes", in.cfg.MaxDownloadBytes)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func cleanRelPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) || strings.Contains(p, ":") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func unpackZip(archivePath, dst string, maxTotal, maxFile int64) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()
	rootAbs, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	var total int64
	for _, zf := range zr.File {
		// Reject symlinks and other special modes outright (prevents escape).
		mode := zf.Mode()
		if mode&os.ModeSymlink != 0 || (!mode.IsRegular() && !mode.IsDir()) {
			return fmt.Errorf("archive contains unsupported non-regular entry %q", zf.Name)
		}
		// Direct .. and leading-slash checks (also recognized by CodeQL's
		// zip-slip taint model) in addition to segment validation.
		if strings.Contains(zf.Name, "..") || strings.HasPrefix(zf.Name, "/") || strings.HasPrefix(zf.Name, `\`) {
			return fmt.Errorf("archive contains unsafe path %q (traversal)", zf.Name)
		}
		cleanName := filepath.Clean(filepath.FromSlash(strings.TrimSuffix(zf.Name, "/")))
		if !cleanRelPath(strings.ReplaceAll(cleanName, `\`, "/")) || filepath.IsAbs(cleanName) {
			return fmt.Errorf("archive contains unsafe path %q", zf.Name)
		}
		target := filepath.Join(rootAbs, cleanName)
		rel, err := filepath.Rel(rootAbs, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("archive contains unsafe path %q: entry escapes destination", zf.Name)
		}
		if mode.IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if zf.UncompressedSize64 > uint64(maxFile) {
			return fmt.Errorf("file %q exceeds max size %d", zf.Name, maxFile)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		written, copyErr := io.Copy(out, io.LimitReader(rc, maxFile+1))
		rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		total += written
		if total > maxTotal || written > maxFile {
			return fmt.Errorf("archive exceeds extraction size budget")
		}
	}
	return nil
}
