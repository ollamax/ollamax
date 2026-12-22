// Package modelstore implements the in-app model store backed by ModelScope.
// It searches public models, lists GGUF variants and downloads a selected
// quant into a directory laid out as <models>/store/<owner>/<model>/<quant>/,
// then registers it with Ollama as <owner>/<model>:<quant>.
package modelstore

import (
	"bytes"
	"encoding/json"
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
)

const endpoint = "https://www.modelscope.cn"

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
	ID         string   `json:"id"`
	Repo       string   `json:"repo"`
	Files      []string `json:"files"`
	Model      string   `json:"model"`
	Status     string   `json:"status"`
	Error      string   `json:"error"`
	Downloaded int64    `json:"downloaded"`
	Total      int64    `json:"total"`
	Path       string   `json:"path"`
}

type Manager struct {
	mu   sync.Mutex
	jobs map[string]*Job
	seq  uint64
}

func NewManager() *Manager {
	return &Manager{jobs: make(map[string]*Job)}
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
		Downloaded: atomic.LoadInt64(&job.Downloaded),
		Total:      atomic.LoadInt64(&job.Total),
		Path:       job.Path,
	}, true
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

func Search(query, owner string, page int) ([]Model, int64, error) {
	if page < 1 {
		page = 1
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

	req, err := http.NewRequest(http.MethodGet, endpoint+"/openapi/v1/models?"+params.Encode(), nil)
	if err != nil {
		return nil, 0, err
	}
	auth(req)
	resp, err := client().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, err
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
		return nil, 0, err
	}
	if !result.Success {
		return nil, 0, fmt.Errorf("modelscope search failed")
	}

	// The legacy endpoint supplies author avatars and Chinese task names. It
	// ignores pagination, so use it only as an enrichment map for the first page.
	legacy := map[string]legacyInfo{}
	if page == 1 {
		legacy = legacySearch(query, owner)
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
	return out, int64(result.Data.TotalCount), nil
}

func legacySearch(query, owner string) map[string]legacyInfo {
	body, _ := json.Marshal(map[string]any{
		"page_number": 1,
		"page_size":   20,
		"Name":        query,
		"Path":        owner,
	})
	req, err := http.NewRequest(http.MethodPut, endpoint+"/api/v1/models", bytes.NewReader(body))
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

// Variants lists downloadable GGUF variants. Sharded files sharing the same
// base name and split count are folded into one variant.
func Variants(repo string) ([]Variant, error) {
	req, err := http.NewRequest(http.MethodGet, endpoint+"/api/v1/models/"+encodeRepo(repo)+"/repo/files?Revision=master&Recursive=true", nil)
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
		Status: "downloading",
		Path:   jobPath,
	}
	atomic.StoreInt64(&job.Total, total)
	m.jobs[id] = job
	m.mu.Unlock()

	go m.run(job, ollamaxExe)
	result, _ := m.Get(id)
	return result, nil
}

// setStatus writes mutable job state under the manager lock; Get() reads the
// same fields under that lock, so all accesses are race-free.
func (m *Manager) setStatus(job *Job, status, errMsg string) {
	m.mu.Lock()
	job.Status = status
	job.Error = errMsg
	m.mu.Unlock()
}

func (m *Manager) run(job *Job, ollamaxExe string) {
	fail := func(err error) {
		m.setStatus(job, "error", err.Error())
	}
	if err := os.MkdirAll(job.Path, 0o755); err != nil {
		fail(err)
		return
	}

	firstTarget := ""
	var progress atomic.Int64
	for _, remote := range job.Files {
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
		if err := downloadFile(downloadURL, target, "", &progress); err != nil {
			fail(err)
			return
		}
		atomic.StoreInt64(&job.Downloaded, progress.Load())
	}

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
	cmd := exec.Command(ollamaxExe, "create", job.Model, "-f", modelfile)
	combined, err := cmd.CombinedOutput()
	if err != nil {
		fail(fmt.Errorf("ollamax create failed: %v: %s", err, strings.TrimSpace(string(combined))))
		return
	}
	m.setStatus(job, "done", "")
}
