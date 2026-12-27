// Package hfhub resolves Hugging Face repository links into working mirrors
// and downloads repository files with multi-connection, resumable transfers.
//
// In mainland China huggingface.co is frequently unreachable. Given a link
// such as https://huggingface.co/owner/repo the resolver probes every known
// mirror in parallel (API health, latency and a real download throughput
// sample), then returns the best working mirror link.
package hfhub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ollamax/ollamax/envconfig"
)

const userAgent = "Ollamax-HFHub/1.0"

var (
	// ErrNotModelRepo is returned for dataset/space links.
	ErrNotModelRepo = errors.New("only model repository links are supported")
	segmentPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$`)
	sha256Pattern   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Repo identifies a Hugging Face model repository.
type Repo struct {
	Owner    string `json:"owner"`
	Name     string `json:"name"`
	Revision string `json:"revision,omitempty"`
	Subpath  string `json:"subpath,omitempty"`
}

// FullName returns "owner/name".
func (r Repo) FullName() string { return r.Owner + "/" + r.Name }

// RevisionOrMain returns the pinned revision or "main".
func (r Repo) RevisionOrMain() string {
	if strings.TrimSpace(r.Revision) == "" {
		return "main"
	}
	return r.Revision
}

var knownHosts = []string{
	"huggingface.co",
	"hf.co",
	"hf-mirror.com",
	"hf-mirror.net",
	"hf-mirror.co",
}

func isKnownHost(host string) bool {
	host = strings.ToLower(host)
	for _, h := range knownHosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// ParseURL accepts a Hugging Face style link (huggingface.co, hf.co,
// hf-mirror.com, hf-mirror.net or a bare "owner/name") and extracts the
// repository reference. Supported page forms:
//
//	https://huggingface.co/owner/name
//	https://huggingface.co/owner/name/tree/main[/subdir]
//	https://huggingface.co/owner/name/blob/main/file.gguf
//	https://huggingface.co/owner/name/resolve/main/file.gguf
func ParseURL(raw string) (Repo, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Repo{}, errors.New("请输入 Hugging Face 模型链接")
	}
	if !strings.Contains(raw, "://") {
		// Scheme-less input: a known host gets https:// prepended; otherwise
		// treat it as the bare "owner/name" form.
		head := strings.SplitN(strings.Trim(raw, "/"), "/", 2)[0]
		if isKnownHost(head) {
			raw = "https://" + raw
		} else {
			parts := strings.Split(strings.Trim(raw, "/"), "/")
			if len(parts) < 2 || strings.ContainsAny(raw, " \t\r\n") {
				return Repo{}, errors.New("无法识别的链接：请输入 https://huggingface.co/<owner>/<repo>")
			}
			return parseSegments(parts)
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return Repo{}, fmt.Errorf("无法解析链接: %w", err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return Repo{}, errors.New("仅支持 http/https 链接")
	}
	if !isKnownHost(u.Hostname()) {
		return Repo{}, fmt.Errorf("不是 Hugging Face 链接（%s）：请粘贴 huggingface.co 或 hf-mirror 的模型链接", u.Hostname())
	}
	segs := splitPath(u.Path)
	if len(segs) < 2 {
		return Repo{}, errors.New("链接缺少仓库名：应为 https://huggingface.co/<owner>/<repo>")
	}
	return parseSegments(segs)
}

func splitPath(p string) []string {
	var out []string
	for _, seg := range strings.Split(p, "/") {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "." {
			continue
		}
		out = append(out, seg)
	}
	return out
}

func parseSegments(segs []string) (Repo, error) {
	head := strings.ToLower(segs[0])
	switch head {
	case "datasets", "spaces":
		return Repo{}, ErrNotModelRepo
	}
	if len(segs) < 2 {
		return Repo{}, errors.New("链接缺少仓库名")
	}
	owner, name := segs[0], segs[1]
	if !segmentPattern.MatchString(owner) || !segmentPattern.MatchString(name) {
		return Repo{}, fmt.Errorf("仓库名不合法: %s/%s", owner, name)
	}
	repo := Repo{Owner: owner, Name: name}
	rest := segs[2:]
	if len(rest) == 0 {
		return repo, nil
	}
	switch strings.ToLower(rest[0]) {
	case "tree", "blob", "resolve":
		if len(rest) >= 2 {
			repo.Revision = rest[1]
		}
		if len(rest) > 2 {
			repo.Subpath = strings.Join(rest[2:], "/")
		}
	case "commit":
		if len(rest) >= 2 {
			repo.Revision = rest[1]
		}
	}
	return repo, nil
}

// Mirror is one candidate Hugging Face endpoint.
type Mirror struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	BaseURL string `json:"baseUrl"`
}

// DefaultMirrors returns the built-in mirror candidates in display order.
// OLLAMAX_HF_MIRRORS can override the list with comma-separated entries in
// "id=url" or plain "url" form.
func DefaultMirrors() []Mirror {
	if raw := strings.TrimSpace(os.Getenv("OLLAMAX_HF_MIRRORS")); raw != "" {
		var out []Mirror
		seen := map[string]bool{}
		for _, item := range strings.Split(raw, ",") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			id, base := "", item
			if left, right, ok := strings.Cut(item, "="); ok {
				id, base = strings.TrimSpace(left), strings.TrimSpace(right)
			}
			base = strings.TrimRight(base, "/")
			u, err := url.Parse(base)
			if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
				continue
			}
			if id == "" {
				id = strings.ToLower(u.Hostname())
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, Mirror{ID: id, Name: u.Hostname(), BaseURL: base})
		}
		if len(out) > 0 {
			return out
		}
	}
	return []Mirror{
		{ID: "hf-mirror-net", Name: "HF-Mirror 加速站", BaseURL: "https://hf-mirror.net"},
		{ID: "hf-mirror-com", Name: "HF-Mirror 公益镜像", BaseURL: "https://hf-mirror.com"},
		{ID: "huggingface", Name: "Hugging Face 官方", BaseURL: "https://huggingface.co"},
	}
}

// MirrorByID resolves a mirror id or base URL against DefaultMirrors.
func MirrorByID(idOrURL string) (Mirror, bool) {
	idOrURL = strings.TrimRight(strings.TrimSpace(idOrURL), "/")
	for _, m := range DefaultMirrors() {
		if strings.EqualFold(m.ID, idOrURL) || strings.EqualFold(m.BaseURL, idOrURL) {
			return m, true
		}
	}
	return Mirror{}, false
}

// RepoPageURL returns the human-facing repository page on a mirror.
func RepoPageURL(baseURL string, repo Repo) string {
	return strings.TrimRight(baseURL, "/") + "/" + repo.Owner + "/" + repo.Name
}

// ResolveURL returns the direct file download URL on a mirror.
func ResolveURL(baseURL string, repo Repo, rev, filePath string) string {
	if strings.TrimSpace(rev) == "" {
		rev = repo.RevisionOrMain()
	}
	escaped := make([]string, 0, 4)
	for _, seg := range strings.Split(filePath, "/") {
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		escaped = append(escaped, url.PathEscape(seg))
	}
	return strings.TrimRight(baseURL, "/") + "/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Name) +
		"/resolve/" + url.PathEscape(rev) + "/" + strings.Join(escaped, "/")
}

// File is one file inside a repository as reported by the tree API.
type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
	LFS    bool   `json:"lfs,omitempty"`
}

// MirrorCheck is the probe outcome for one mirror.
type MirrorCheck struct {
	Mirror      Mirror `json:"mirror"`
	RepoURL     string `json:"repoUrl"`
	OK          bool   `json:"ok"`
	StatusCode  int    `json:"statusCode,omitempty"`
	LatencyMS   int64  `json:"latencyMs"`
	SpeedBps    int64  `json:"speedBps,omitempty"`
	SampleFile  string `json:"sampleFile,omitempty"`
	FileCount   int    `json:"fileCount,omitempty"`
	TotalSize   int64  `json:"totalSize,omitempty"`
	ResolvedURL string `json:"resolvedUrl,omitempty"`
	Error       string `json:"error,omitempty"`
}

// Resolution is the result of resolving a Hugging Face link.
type Resolution struct {
	Input     string        `json:"input"`
	Repo      Repo          `json:"repo"`
	Suggested *MirrorCheck  `json:"suggested,omitempty"`
	Mirrors   []MirrorCheck `json:"mirrors"`
	Message   string        `json:"message,omitempty"`
}

var httpClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	},
}

func newRequest(ctx context.Context, method, rawURL string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	return req, nil
}

const (
	probeAPITimeout    = 8 * time.Second
	probeSpeedTimeout  = 12 * time.Second
	probeSpeedSample   = 256 << 10 // 256 KiB
	probeSpeedMaxFiles = 1
)

// ProbeMirror checks one mirror for repo: it calls the model API, lists the
// repository tree and samples a real download to estimate throughput.
func ProbeMirror(ctx context.Context, baseURL string, repo Repo) MirrorCheck {
	m := Mirror{}
	for _, candidate := range DefaultMirrors() {
		if strings.EqualFold(strings.TrimRight(candidate.BaseURL, "/"), strings.TrimRight(baseURL, "/")) {
			m = candidate
			break
		}
	}
	if m.BaseURL == "" {
		m = Mirror{ID: strings.TrimPrefix(strings.TrimPrefix(baseURL, "https://"), "http://"), Name: baseURL, BaseURL: strings.TrimRight(baseURL, "/")}
	}
	return probeMirror(ctx, m, repo)
}

func probeMirror(ctx context.Context, m Mirror, repo Repo) MirrorCheck {
	check := MirrorCheck{Mirror: m, RepoURL: RepoPageURL(m.BaseURL, repo)}
	apiCtx, cancel := context.WithTimeout(ctx, probeAPITimeout)
	defer cancel()
	start := time.Now()
	req, err := newRequest(apiCtx, http.MethodGet, strings.TrimRight(m.BaseURL, "/")+"/api/models/"+url.PathEscape(repo.Owner)+"/"+url.PathEscape(repo.Name))
	if err != nil {
		check.Error = err.Error()
		return check
	}
	resp, err := httpClient.Do(req)
	check.LatencyMS = time.Since(start).Milliseconds()
	if check.LatencyMS <= 0 {
		check.LatencyMS = 1
	}
	if err != nil {
		check.Error = friendlyNetError(err)
		return check
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	check.StatusCode = resp.StatusCode
	if resp.StatusCode != http.StatusOK {
		check.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests {
			check.Error = "HTTP 429 请求过于频繁"
		} else if resp.StatusCode == http.StatusNotFound {
			check.Error = "仓库不存在（HTTP 404）"
		} else if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			check.Error = fmt.Sprintf("需要授权或受限仓库（HTTP %d）", resp.StatusCode)
		}
		_ = body
		return check
	}
	check.OK = true

	// Enrich with tree listing + real throughput sample. Failures here do not
	// invalidate the mirror: the API already answered successfully.
	filesCtx, filesCancel := context.WithTimeout(ctx, probeSpeedTimeout)
	defer filesCancel()
	files, err := listFilesWithClient(filesCtx, m.BaseURL, repo, repo.RevisionOrMain())
	if err != nil || len(files) == 0 {
		return check
	}
	check.FileCount = len(files)
	var total int64
	var sample *File
	for i := range files {
		total += files[i].Size
		if files[i].Size > 0 && (sample == nil || files[i].Size > sample.Size) {
			sample = &files[i]
		}
	}
	check.TotalSize = total
	if sample == nil {
		return check
	}
	check.SampleFile = sample.Path
	sampleURL := ResolveURL(m.BaseURL, repo, repo.RevisionOrMain(), sample.Path)
	check.ResolvedURL = sampleURL
	check.SpeedBps = sampleSpeed(filesCtx, sampleURL, sample.Size)
	return check
}

func friendlyNetError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "context deadline exceeded"), strings.Contains(low, "timeout"), strings.Contains(low, "timed out"):
		return "连接超时"
	case strings.Contains(low, "no such host"):
		return "域名无法解析"
	case strings.Contains(low, "connection reset"), strings.Contains(low, "eof"):
		return "连接被重置"
	default:
		return msg
	}
}

// sampleSpeed downloads up to probeSpeedSample bytes with a Range request and
// returns measured bytes per second (0 when the mirror does not answer).
func sampleSpeed(ctx context.Context, rawURL string, size int64) int64 {
	req, err := newRequest(ctx, http.MethodGet, rawURL)
	if err != nil {
		return 0
	}
	limit := int64(probeSpeedSample)
	if size > 0 && size < limit {
		limit = size
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", limit-1))
	start := time.Now()
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return 0
	}
	n, _ := io.Copy(io.Discard, io.LimitReader(resp.Body, limit))
	elapsed := time.Since(start).Seconds()
	if n <= 0 {
		return 0
	}
	if elapsed < 0.001 {
		elapsed = 0.001
	}
	return int64(float64(n) / elapsed)
}

// ProbeAll probes every mirror in parallel and returns results in mirror order.
func ProbeAll(ctx context.Context, repo Repo) []MirrorCheck {
	mirrors := DefaultMirrors()
	checks := make([]MirrorCheck, len(mirrors))
	var wg sync.WaitGroup
	for i, m := range mirrors {
		wg.Add(1)
		go func(i int, m Mirror) {
			defer wg.Done()
			checks[i] = probeMirror(ctx, m, repo)
		}(i, m)
	}
	wg.Wait()
	return checks
}

// pickBest selects the working mirror with the highest measured throughput,
// falling back to the lowest API latency when no speed sample is available.
func pickBest(checks []MirrorCheck) *MirrorCheck {
	var candidates []*MirrorCheck
	for i := range checks {
		if checks[i].OK {
			candidates = append(candidates, &checks[i])
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if (a.SpeedBps > 0) != (b.SpeedBps > 0) {
			return a.SpeedBps > 0
		}
		if a.SpeedBps != b.SpeedBps {
			return a.SpeedBps > b.SpeedBps
		}
		return a.LatencyMS < b.LatencyMS
	})
	best := *candidates[0]
	return &best
}

type cachedProbe struct {
	at     time.Time
	checks []MirrorCheck
}

var (
	probeCacheMu sync.Mutex
	probeCache   = map[string]cachedProbe{}
)

const probeCacheTTL = 3 * time.Minute

func probeCacheKey(repo Repo) string {
	parts := []string{repo.FullName(), repo.RevisionOrMain()}
	for _, m := range DefaultMirrors() {
		parts = append(parts, m.ID+"="+m.BaseURL)
	}
	return strings.Join(parts, "|")
}

// ProbeAllCached caches ProbeAll results for a few minutes so the mirror
// resolution step and the download step share one probe run.
func ProbeAllCached(ctx context.Context, repo Repo) []MirrorCheck {
	key := probeCacheKey(repo)
	probeCacheMu.Lock()
	if entry, ok := probeCache[key]; ok && time.Since(entry.at) < probeCacheTTL {
		checks := append([]MirrorCheck(nil), entry.checks...)
		probeCacheMu.Unlock()
		return checks
	}
	probeCacheMu.Unlock()

	checks := ProbeAll(ctx, repo)
	probeCacheMu.Lock()
	probeCache[key] = cachedProbe{at: time.Now(), checks: checks}
	probeCacheMu.Unlock()
	return checks
}

// ResetProbeCacheForTest clears cached mirror probes.
func ResetProbeCacheForTest() {
	probeCacheMu.Lock()
	probeCache = map[string]cachedProbe{}
	probeCacheMu.Unlock()
}

// RankMirrors returns every healthy mirror ordered best-first (measured
// throughput, then API latency).
func RankMirrors(checks []MirrorCheck) []Mirror {
	var ok []MirrorCheck
	for _, c := range checks {
		if c.OK {
			ok = append(ok, c)
		}
	}
	sort.SliceStable(ok, func(i, j int) bool {
		a, b := ok[i], ok[j]
		if (a.SpeedBps > 0) != (b.SpeedBps > 0) {
			return a.SpeedBps > 0
		}
		if a.SpeedBps != b.SpeedBps {
			return a.SpeedBps > b.SpeedBps
		}
		return a.LatencyMS < b.LatencyMS
	})
	out := make([]Mirror, 0, len(ok))
	for _, c := range ok {
		out = append(out, c.Mirror)
	}
	return out
}

// Resolve parses rawURL, probes all mirrors in parallel and suggests the best
// working mirror link.
func Resolve(ctx context.Context, rawURL string) (Resolution, error) {
	repo, err := ParseURL(rawURL)
	if err != nil {
		return Resolution{}, err
	}
	checks := ProbeAllCached(ctx, repo)
	res := Resolution{Input: strings.TrimSpace(rawURL), Repo: repo, Mirrors: checks}
	res.Suggested = pickBest(checks)
	if res.Suggested == nil {
		res.Message = "所有镜像均无法访问该仓库，请检查链接或网络"
	}
	return res, nil
}

// DefaultDownloadsDir is where repository snapshots are stored.
// OLLAMAX_HF_DOWNLOADS overrides it; the default sits next to the models dir.
func DefaultDownloadsDir() string {
	if dir := strings.TrimSpace(os.Getenv("OLLAMAX_HF_DOWNLOADS")); dir != "" {
		return dir
	}
	return filepath.Join(filepath.Dir(envconfig.Models()), "downloads")
}
