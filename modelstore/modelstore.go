// Package modelstore implements the in-app model store backed by ModelScope.
// It searches public models, lists GGUF variants and downloads a selected
// quant into a directory laid out as <models>/store/<owner>/<model>/<quant>/,
// then registers it with Ollama as <owner>/<model>:<quant>.
package modelstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

var endpoint = "https://www.modelscope.cn"

type Model struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Avatar      string   `json:"avatar"`
	Downloads   int64    `json:"downloads"`
	Stars       int64    `json:"stars"`
	StorageSize int64    `json:"storageSize"`
	Tasks       []string `json:"tasks"`
	Libraries   []string `json:"libraries"`
	Tags        []string `json:"tags"`
	HasGGUF     bool     `json:"hasGGUF"`
}

type File struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Sha256 string `json:"sha256"`
}

// Variant is one downloadable quantization. Sharded GGUFs are folded into a
// single variant containing every shard file.
type Variant struct {
	Quant     string `json:"quant"`
	Files     []File `json:"files"`
	TotalSize int64  `json:"totalSize"`
}

type Job struct {
	ID             string   `json:"id"`
	Repo           string   `json:"repo"`
	Files          []string `json:"files"`
	Model          string   `json:"model"`
	Status         string   `json:"status"`
	Error          string   `json:"error"`
	Downloaded     int64    `json:"downloaded"`
	Total          int64    `json:"total"`
	Speed          int64    `json:"speed"` // bytes/sec over a sliding window
	Connections    int      `json:"connections"`
	SHA256Verified bool     `json:"sha256Verified"`
	Path           string   `json:"path"`

	fileSpecs []File
}

type Manager struct {
	mu      sync.Mutex
	jobs    map[string]*Job
	cancels map[string]context.CancelFunc
	seq     uint64
}

func NewManager() *Manager {
	return &Manager{jobs: make(map[string]*Job), cancels: make(map[string]context.CancelFunc)}
}

func (m *Manager) Get(id string) (Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[id]
	if !ok {
		return Job{}, false
	}
	files := make([]string, len(job.Files))
	copy(files, job.Files)
	return Job{
		ID: job.ID, Repo: job.Repo, Files: files, Model: job.Model,
		Status: job.Status, Error: job.Error,
		Downloaded:     atomic.LoadInt64(&job.Downloaded),
		Total:          atomic.LoadInt64(&job.Total),
		Speed:          job.Speed,
		Connections:    job.Connections,
		SHA256Verified: job.SHA256Verified,
		Path:           job.Path,
	}, true
}

// Pause cancels in-flight workers for a downloading job and marks it paused.
// Already-downloaded byte ranges are persisted in .state.json for resume.
func (m *Manager) Pause(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[id]
	if !ok {
		return false
	}
	if job.Status != "downloading" {
		return false
	}
	job.Status = "paused"
	if cancel, ok := m.cancels[id]; ok {
		cancel()
	}
	return true
}

func client() *http.Client {
	return &http.Client{Timeout: 0}
}

func auth(req *http.Request) {
	if token := os.Getenv("MODELSCOPE_API_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
}

type legacyInfo struct {
	avatar string
	tasks  []string
}

const (
	// searchCacheTTL is how long a successful ModelScope search response is
	// reused. The store is read-heavy (open the page, type, come back) and one
	// upstream search costs 0.6-0.8s, so even a short cache makes the common
	// path render instantly.
	searchCacheTTL = 3 * time.Minute
	// legacyCacheTTL is how long author avatars and localized task names are
	// reused. The legacy endpoint is slow when cold (measured 8.4s) so it is
	// cached independently from the primary search.
	legacyCacheTTL = 30 * time.Minute
	// legacyWait bounds how long Search waits for legacy enrichment. The
	// openapi result is complete without it, so a slow legacy call degrades to
	// "no avatar, fallback task names" instead of blocking the UI.
	legacyWait = 900 * time.Millisecond
	// legacyRequestTimeout lets a slow legacy fetch finish in the background
	// (so its cache is warmed for the next call) after Search stopped waiting.
	legacyRequestTimeout = 15 * time.Second
	// searchHTTPTimeout bounds each upstream JSON request so a stalled
	// connection cannot pin a search forever.
	searchHTTPTimeout = 15 * time.Second
)

type searchResult struct {
	models []Model
	total  int64
}

type cachedSearch struct {
	at  time.Time
	res searchResult
}

type cachedLegacy struct {
	at   time.Time
	data map[string]legacyInfo
}

var (
	searchCache sync.Map // map[string]cachedSearch
	searchGroup singleflight.Group

	legacyCache sync.Map // map[string]cachedLegacy
	legacyGroup singleflight.Group
)

func searchCacheKey(query, owner string, page int) string {
	return query + "\x00" + owner + "\x00" + strconv.Itoa(page)
}

func resetSearchCachesForTest() {
	searchCache.Range(func(k, _ any) bool { searchCache.Delete(k); return true })
	legacyCache.Range(func(k, _ any) bool { legacyCache.Delete(k); return true })
}

func cloneModels(in []Model) []Model {
	out := make([]Model, len(in))
	copy(out, in)
	return out
}

func Search(query, owner string, page int) ([]Model, int64, error) {
	if page < 1 {
		page = 1
	}
	key := searchCacheKey(query, owner, page)
	if v, ok := searchCache.Load(key); ok {
		if cs, ok := v.(cachedSearch); ok && time.Since(cs.at) < searchCacheTTL {
			return cloneModels(cs.res.models), cs.res.total, nil
		}
	}

	// Concurrent identical searches share one upstream round-trip.
	v, err, _ := searchGroup.Do(key, func() (any, error) {
		res, err := searchUpstream(query, owner, page)
		if err != nil {
			return nil, err
		}
		searchCache.Store(key, cachedSearch{at: time.Now(), res: res})
		return res, nil
	})
	if err != nil {
		return nil, 0, err
	}
	res, _ := v.(searchResult)
	return cloneModels(res.models), res.total, nil
}

func searchUpstream(query, owner string, page int) (searchResult, error) {
	// Run the legacy enrichment concurrently with the primary search; it only
	// adds avatars and localized task names and never affects correctness.
	legacyCh := make(chan map[string]legacyInfo, 1)
	if page == 1 {
		go func() { legacyCh <- legacyLookup(query, owner) }()
	}

	params := url.Values{}
	if query != "" {
		params.Set("search", query)
	}
	if owner != "" {
		params.Set("owner", owner)
	}
	params.Set("page_number", strconv.Itoa(page))
	params.Set("page_size", "20")

	ctx, cancel := context.WithTimeout(context.Background(), searchHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/openapi/v1/models?"+params.Encode(), nil)
	if err != nil {
		return searchResult{}, err
	}
	auth(req)
	resp, err := client().Do(req)
	if err != nil {
		return searchResult{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return searchResult{}, err
	}
	var result struct {
		Success bool `json:"success"`
		Data    struct {
			Models []struct {
				ID          string   `json:"id"`
				DisplayName string   `json:"display_name"`
				Description string   `json:"description"`
				Downloads   int64    `json:"downloads"`
				Likes       int64    `json:"likes"`
				FileSize    int64    `json:"file_size"`
				Tasks       []string `json:"tasks"`
				Tags        []string `json:"tags"`
			} `json:"models"`
			TotalCount int `json:"total_count"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return searchResult{}, err
	}
	if !result.Success {
		return searchResult{}, fmt.Errorf("modelscope search failed")
	}

	legacy := map[string]legacyInfo{}
	if page == 1 {
		select {
		case legacy = <-legacyCh:
		case <-time.After(legacyWait):
		}
	}

	out := make([]Model, 0, len(result.Data.Models))
	for _, item := range result.Data.Models {
		id := item.ID
		name := id
		if _, after, ok := strings.Cut(id, "/"); ok {
			name = after
		}
		displayName := item.DisplayName
		if displayName == "" {
			displayName = name
		}
		model := Model{
			ID: id, Name: displayName,
			Description: item.Description,
			Downloads:   item.Downloads,
			Stars:       item.Likes,
			StorageSize: item.FileSize,
			Tasks:       []string{},
			Libraries:   []string{},
			Tags:        item.Tags,
		}
		if info, ok := legacy[id]; ok {
			model.Avatar = info.avatar
			if len(info.tasks) > 0 {
				model.Tasks = info.tasks
			}
		}
		if len(model.Tasks) == 0 {
			model.Tasks = item.Tasks
		}
		for _, tag := range item.Tags {
			if lib, ok := strings.CutPrefix(tag, "library:"); ok {
				model.Libraries = append(model.Libraries, lib)
			}
		}
		out = append(out, model)
	}
	return searchResult{models: out, total: int64(result.Data.TotalCount)}, nil
}

// legacyLookup returns cached legacy metadata, or starts a single background
// fetch and returns nil immediately (callers treat nil as "no enrichment").
func legacyLookup(query, owner string) map[string]legacyInfo {
	key := query + "\x00" + owner
	if v, ok := legacyCache.Load(key); ok {
		if cl, ok := v.(cachedLegacy); ok && time.Since(cl.at) < legacyCacheTTL {
			return cl.data
		}
	}
	v, _, _ := legacyGroup.Do(key, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), legacyRequestTimeout)
		defer cancel()
		data := legacySearch(ctx, query, owner)
		if data == nil {
			return map[string]legacyInfo(nil), nil
		}
		legacyCache.Store(key, cachedLegacy{at: time.Now(), data: data})
		return data, nil
	})
	if m, ok := v.(map[string]legacyInfo); ok {
		return m
	}
	return nil
}

func legacySearch(ctx context.Context, query, owner string) map[string]legacyInfo {
	body, _ := json.Marshal(map[string]any{
		"page_number": 1,
		"page_size":   20,
		"Name":        query,
		"Path":        owner,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint+"/api/v1/models", bytes.NewReader(body))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	auth(req)
	resp, err := client().Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}
	var result struct {
		Code int `json:"Code"`
		Data struct {
			Models []struct {
				Path         string `json:"Path"`
				Name         string `json:"Name"`
				Organization struct {
					Avatar string `json:"Avatar"`
				} `json:"Organization"`
				Tasks []struct {
					ChineseName string `json:"ChineseName"`
					Name        string `json:"Name"`
				} `json:"Tasks"`
			} `json:"Models"`
		} `json:"Data"`
	}
	if json.Unmarshal(data, &result) != nil || result.Code != 200 {
		return nil
	}
	out := make(map[string]legacyInfo, len(result.Data.Models))
	for _, item := range result.Data.Models {
		info := legacyInfo{avatar: item.Organization.Avatar}
		for _, task := range item.Tasks {
			if task.ChineseName != "" {
				info.tasks = append(info.tasks, task.ChineseName)
			} else if task.Name != "" {
				info.tasks = append(info.tasks, task.Name)
			}
		}
		out[item.Path+"/"+item.Name] = info
	}
	return out
}

const variantsCacheTTL = 5 * time.Minute

type cachedVariants struct {
	at   time.Time
	data []Variant
}

var (
	variantsCache sync.Map // map[string]cachedVariants
	variantsGroup singleflight.Group
)

// Variants lists downloadable GGUF variants. Sharded files sharing the same
// base name and split count are folded into one variant. Results are cached
// for 5 minutes to avoid repeated slow network round-trips on low-end links.
func Variants(repo string) ([]Variant, error) {
	if v, ok := variantsCache.Load(repo); ok {
		if cv, ok := v.(cachedVariants); ok && time.Since(cv.at) < variantsCacheTTL {
			return cv.data, nil
		}
	}
	v, err, _ := variantsGroup.Do(repo, func() (any, error) {
		out, err := fetchVariants(repo)
		if err != nil {
			return nil, err
		}
		variantsCache.Store(repo, cachedVariants{at: time.Now(), data: out})
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	out, _ := v.([]Variant)
	return out, nil
}

// ResolveVariantFiles returns authoritative file metadata (size, SHA-256) and
// the total byte size for a model's quantization, using cached Variants.
func ResolveVariantFiles(repo, quant string) ([]File, int64, error) {
	variants, err := Variants(repo)
	if err != nil {
		return nil, 0, err
	}
	for _, v := range variants {
		if v.Quant == quant {
			return v.Files, v.TotalSize, nil
		}
	}
	return nil, 0, fmt.Errorf("quant %q not found for %s", quant, repo)
}

func fetchVariants(repo string) ([]Variant, error) {
	ctx, cancel := context.WithTimeout(context.Background(), searchHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/api/v1/models/"+encodeRepo(repo)+"/repo/files?Revision=master&Recursive=true", nil)
	if err != nil {
		return nil, err
	}
	auth(req)
	resp, err := client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var result struct {
		Code int `json:"Code"`
		Data struct {
			Files []struct {
				Path   string `json:"Path"`
				Name   string `json:"Name"`
				Size   int64  `json:"Size"`
				Sha256 string `json:"Sha256"`
			} `json:"Files"`
		} `json:"Data"`
		Message string `json:"Message"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	if result.Code != 200 {
		return nil, fmt.Errorf("modelscope: %s", result.Message)
	}

	gguf := []File{}
	safetensors := []File{}
	for _, f := range result.Data.Files {
		file := File{Path: f.Path, Name: f.Name, Size: f.Size, Sha256: f.Sha256}
		lower := strings.ToLower(f.Path)
		switch {
		case strings.HasSuffix(lower, ".gguf"):
			gguf = append(gguf, file)
		case strings.HasSuffix(lower, ".safetensors"),
			strings.HasSuffix(lower, ".json"),
			strings.HasSuffix(lower, ".txt"),
			strings.HasSuffix(lower, ".model"):
			safetensors = append(safetensors, file)
		}
	}
	variants := GroupVariants(gguf)
	if len(variants) == 0 && len(safetensors) > 0 {
		sort.Slice(safetensors, func(i, j int) bool { return safetensors[i].Path < safetensors[j].Path })
		variant := Variant{Quant: "FP16", Files: safetensors}
		for _, f := range safetensors {
			variant.TotalSize += f.Size
		}
		variants = append(variants, variant)
	}
	return variants, nil
}

// GroupVariants folds sharded GGUF files into single variants.
func GroupVariants(files []File) []Variant {
	type group struct {
		quant string
		files []File
	}
	groups := map[string]*group{}
	for _, file := range files {
		key := file.Path
		if base, _, _, ok := splitShard(filepath.Base(file.Path)); ok {
			key = filepath.ToSlash(filepath.Join(filepath.Dir(file.Path), base)) + "|" + Quant(file.Path)
		}
		g := groups[key]
		if g == nil {
			g = &group{quant: Quant(file.Path)}
			groups[key] = g
		}
		g.files = append(g.files, file)
	}

	preferred := []string{"Q4_K_M", "Q8_0", "Q5_K_M", "Q6_K", "Q4_K_S"}
	rank := func(quant string) int {
		for i, q := range preferred {
			if strings.EqualFold(quant, q) {
				return i
			}
		}
		return len(preferred)
	}

	out := make([]Variant, 0, len(groups))
	for _, g := range groups {
		sort.Slice(g.files, func(i, j int) bool {
			_, iIdx, _, iOK := splitShard(filepath.Base(g.files[i].Path))
			_, jIdx, _, jOK := splitShard(filepath.Base(g.files[j].Path))
			if iOK && jOK && iIdx != jIdx {
				return iIdx < jIdx
			}
			return g.files[i].Path < g.files[j].Path
		})
		variant := Variant{Quant: g.quant, Files: g.files}
		for _, f := range g.files {
			variant.TotalSize += f.Size
		}
		out = append(out, variant)
	}
	sort.Slice(out, func(i, j int) bool {
		if ri, rj := rank(out[i].Quant), rank(out[j].Quant); ri != rj {
			return ri < rj
		}
		return out[i].TotalSize > out[j].TotalSize
	})
	return out
}

var shardPattern = regexp.MustCompile(`(?i)^(.*?)-(\d{5})-of-(\d{5})\.gguf$`)

func splitShard(name string) (base string, index int, count int, ok bool) {
	match := shardPattern.FindStringSubmatch(name)
	if match == nil {
		return "", 0, 0, false
	}
	index, _ = strconv.Atoi(match[2])
	count, _ = strconv.Atoi(match[3])
	return match[1], index, count, true
}

func encodeRepo(repo string) string {
	parts := strings.Split(repo, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func encodePath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

var quantPattern = regexp.MustCompile(`(?i)(IQ[0-9]_[A-Z0-9_]+|Q[0-9]_[A-Z0-9_]+|Q[0-9]|F16|F32|BF16)`)

func Quant(file string) string {
	match := quantPattern.FindString(file)
	if match == "" {
		return "gguf"
	}
	return strings.ToUpper(match)
}

// safeSegment rejects path traversal and separators in user-supplied path
// components. ModelScope owner/name/quant must never escape modelsRoot.
var safeSegment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// resolveJobTarget validates user-supplied repo/files/quant and resolves the
// on-disk target directory. It is pure: safe to call without starting a
// download and without touching the filesystem.
func resolveJobTarget(repo string, files []string, quant, modelsRoot string) (owner, name, resolvedQuant, jobPath string, err error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" {
		return "", "", "", "", fmt.Errorf("invalid model id %q", repo)
	}
	if !safeSegment.MatchString(owner) || !safeSegment.MatchString(name) {
		return "", "", "", "", fmt.Errorf("invalid model id %q: unsafe owner or name", repo)
	}
	if len(files) == 0 {
		return "", "", "", "", fmt.Errorf("no files selected")
	}
	if modelsRoot == "" {
		return "", "", "", "", fmt.Errorf("model directory is not configured")
	}
	if quant == "" {
		quant = Quant(filepath.Base(files[0]))
	}
	if !safeSegment.MatchString(quant) {
		return "", "", "", "", fmt.Errorf("invalid quant %q", quant)
	}
	// Remote file paths must stay inside the model root as well. Reject any
	// path with traversal segments before reducing it to a basename.
	for _, remote := range files {
		for _, seg := range strings.FieldsFunc(remote, func(r rune) bool { return r == '/' || r == '\\' }) {
			if seg == ".." || seg == "." {
				return "", "", "", "", fmt.Errorf("invalid file name %q", remote)
			}
		}
		base := filepath.Base(remote)
		if base == "." || base == "/" || base == ".." || strings.ContainsAny(base, `\/`) {
			return "", "", "", "", fmt.Errorf("invalid file name %q", remote)
		}
		if !safeSegment.MatchString(strings.TrimSuffix(base, filepath.Ext(base))) {
			return "", "", "", "", fmt.Errorf("invalid file name %q", remote)
		}
	}

	jobPath = filepath.Join(modelsRoot, "store", owner, name, quant)
	absRoot, err := filepath.Abs(modelsRoot)
	if err != nil {
		return "", "", "", "", err
	}
	absJob, err := filepath.Abs(jobPath)
	if err != nil {
		return "", "", "", "", err
	}
	rel, err := filepath.Rel(absRoot, absJob)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", "", "", fmt.Errorf("model path escapes root")
	}
	return owner, name, quant, jobPath, nil
}

func (m *Manager) Start(repo string, files []string, quant string, total int64, modelsRoot, ollamaxExe string) (Job, error) {
	specs := make([]File, 0, len(files))
	for _, f := range files {
		specs = append(specs, File{Path: f})
	}
	return m.startWithSpecs(repo, specs, quant, total, modelsRoot, ollamaxExe)
}

// StartFileList starts a download from authoritative File metadata (including
// Size and Sha256 from ModelScope) so integrity is verified server-side.
func (m *Manager) StartFileList(repo string, specs []File, quant, modelsRoot, ollamaxExe string) (Job, error) {
	var total int64
	for _, f := range specs {
		total += f.Size
	}
	return m.startWithSpecs(repo, specs, quant, total, modelsRoot, ollamaxExe)
}

func (m *Manager) startWithSpecs(repo string, specs []File, quant string, total int64, modelsRoot, ollamaxExe string) (Job, error) {
	files := make([]string, len(specs))
	for i, f := range specs {
		files[i] = f.Path
	}
	owner, name, quant, jobPath, err := resolveJobTarget(repo, files, quant, modelsRoot)
	if err != nil {
		return Job{}, err
	}

	m.mu.Lock()
	m.seq++
	id := strconv.FormatUint(m.seq, 10) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	modelName := strings.ToLower(owner+"/"+name) + ":" + strings.ToLower(quant)
	job := &Job{
		ID: id, Repo: repo, Files: files, Model: modelName,
		Status:      "downloading",
		Connections: DownloadOptions{}.normalized().Connections,
		Path:        jobPath,
		fileSpecs:   specs,
	}
	atomic.StoreInt64(&job.Total, total)
	m.jobs[id] = job
	m.mu.Unlock()

	go m.run(job, ollamaxExe)
	result, _ := m.Get(id)
	return result, nil
}

// setStatus writes mutable job state under the manager lock; Get() reads the
// same fields under that lock, so all accesses are race-free. A user-requested
// pause is never overwritten by the resulting context.Canceled error.
func (m *Manager) setStatus(job *Job, status, errMsg string) {
	m.mu.Lock()
	if job.Status == "paused" && status == "error" {
		m.mu.Unlock()
		return
	}
	job.Status = status
	job.Error = errMsg
	if status != "downloading" {
		job.Speed = 0
	}
	m.mu.Unlock()
}

func (m *Manager) run(job *Job, ollamaxExe string) {
	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.cancels[job.ID] = cancel
	m.mu.Unlock()
	defer func() {
		cancel()
		m.mu.Lock()
		delete(m.cancels, job.ID)
		m.mu.Unlock()
	}()

	fail := func(err error) {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			m.mu.Lock()
			if job.Status == "downloading" {
				job.Status = "paused"
			}
			job.Speed = 0
			m.mu.Unlock()
			return
		}
		m.setStatus(job, "error", err.Error())
	}

	if err := os.MkdirAll(job.Path, 0o755); err != nil {
		fail(err)
		return
	}

	specs := job.fileSpecs
	if len(specs) == 0 {
		specs = make([]File, len(job.Files))
		for i, f := range job.Files {
			specs[i] = File{Path: f}
		}
	}

	firstTarget := ""
	var baseDone int64
	allVerified := true
	for _, spec := range specs {
		remote := spec.Path
		base := filepath.Base(remote)
		if base == "." || base == "/" || strings.ContainsAny(base, `\/`) {
			fail(fmt.Errorf("invalid file name %q", remote))
			return
		}
		target := filepath.Join(job.Path, base)
		if firstTarget == "" {
			firstTarget = target
		}
		downloadURL := endpoint + "/models/" + encodeRepo(job.Repo) + "/resolve/master/" + encodePath(remote)

		var lastBytes = baseDone
		lastTime := time.Now()
		onProgress := func(cur int64) {
			totalDone := baseDone + cur
			atomic.StoreInt64(&job.Downloaded, totalDone)
			now := time.Now()
			elapsed := now.Sub(lastTime).Seconds()
			if elapsed >= 0.2 {
				speed := int64(float64(totalDone-lastBytes) / elapsed)
				m.mu.Lock()
				job.Speed = speed
				m.mu.Unlock()
				lastBytes = totalDone
				lastTime = now
			}
		}
		err := DownloadFile(ctx, downloadURL, target, spec.Sha256, DownloadOptions{}, onProgress)
		if err != nil {
			fail(err)
			return
		}
		if spec.Sha256 == "" {
			allVerified = false
		}
		fileSize := spec.Size
		if fileSize <= 0 {
			if st, statErr := os.Stat(target); statErr == nil {
				fileSize = st.Size()
			}
		}
		baseDone += fileSize
		atomic.StoreInt64(&job.Downloaded, baseDone)
	}

	m.mu.Lock()
	job.SHA256Verified = allVerified
	job.Speed = 0
	m.mu.Unlock()

	// Ollamax groups split GGUFs when FROM points at a directory containing all
	// shards; a single-file variant points at the file directly.
	from := firstTarget
	if len(job.Files) > 1 {
		from = job.Path
	}
	modelfile := filepath.Join(job.Path, "Modelfile")
	if err := os.WriteFile(modelfile, []byte("FROM "+filepath.ToSlash(from)+"\n"), 0o644); err != nil {
		fail(err)
		return
	}

	if ollamaxExe == "" {
		ollamaxExe, _ = exec.LookPath("ollamax")
	}
	if ollamaxExe == "" {
		fail(fmt.Errorf("ollamax executable not found"))
		return
	}
	cmd := exec.CommandContext(ctx, ollamaxExe, "create", job.Model, "-f", modelfile)
	combined, err := cmd.CombinedOutput()
	if err != nil {
		fail(fmt.Errorf("ollamax create failed: %v: %s", err, strings.TrimSpace(string(combined))))
		return
	}
	m.setStatus(job, "done", "")
}
