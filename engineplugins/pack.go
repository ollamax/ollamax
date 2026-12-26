package engineplugins

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ollamax/ollamax/modelstore"
)

// PackRelease is the pinned upstream llama.cpp release whose official Windows
// builds are offered as one-click acceleration packs. Keep in sync with the
// repository's LLAMA_CPP_VERSION file (enforced by a unit test).
const PackRelease = "b13494"

// Pack status values.
const (
	PackStatusDownloading = "downloading"
	PackStatusInstalling  = "installing"
	PackStatusDone        = "done"
	PackStatusError       = "error"
	PackStatusCanceled    = "canceled"
)

// PackSpec describes one downloadable llama.cpp engine build. CUDA packs carry
// an additional Runtime asset (cudart/cublas DLLs) extracted into the same
// engine directory.
type PackSpec struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Backend       string   `json:"backend"`
	Description   string   `json:"description"`
	Vendors       []string `json:"vendors,omitempty"`
	Recommended   bool     `json:"recommended"`
	Asset         string   `json:"asset"`
	Size          int64    `json:"size"`
	SHA256        string   `json:"sha256"`
	RuntimeAsset  string   `json:"runtimeAsset,omitempty"`
	RuntimeSize   int64    `json:"runtimeSize,omitempty"`
	RuntimeSHA256 string   `json:"runtimeSha256,omitempty"`
	EngineID      string   `json:"engineId"`
}

// Catalog lists the official llama.cpp builds offered for one-click install.
// Only Windows amd64 builds are published upstream; other platforms get an
// empty list.
func Catalog() []PackSpec {
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" {
		return nil
	}
	return packCatalog()
}

func packCatalog() []PackSpec {
	specs := []PackSpec{
		{
			ID:          "vulkan",
			Name:        "Vulkan 通用加速",
			Backend:     "vulkan",
			Description: "Intel Arc 核显 / AMD / NVIDIA 通用 Vulkan 后端，无需额外驱动组件",
			Vendors:     []string{"Intel", "AMD", "NVIDIA"},
			Recommended: true,
			Asset:       "llama-" + PackRelease + "-bin-win-vulkan-x64.zip",
			Size:        31021038,
			SHA256:      "8f818781ad7e71cd4456761a57a8dde9b070dc4ec925d8aa76fc5ba84985452f",
		},
		{
			ID:            "cuda12",
			Name:          "NVIDIA CUDA 12.4",
			Backend:       "cuda",
			Description:   "NVIDIA 显卡 CUDA 12.4 后端（含 cudart/cublas 运行时），适配主流驱动",
			Vendors:       []string{"NVIDIA"},
			Asset:         "llama-" + PackRelease + "-bin-win-cuda-12.4-x64.zip",
			Size:          407531181,
			SHA256:        "cd37e242e9178fedc64b9f8adf44efa64ff1ff1d6956834aa794ef4afc8d99c8",
			RuntimeAsset:  "cudart-llama-bin-win-cuda-12.4-x64.zip",
			RuntimeSize:   391443627,
			RuntimeSHA256: "8c79a9b226de4b3cacfd1f83d24f962d0773be79f1e7b75c6af4ded7e32ae1d6",
		},
		{
			ID:            "cuda13",
			Name:          "NVIDIA CUDA 13.5",
			Backend:       "cuda",
			Description:   "NVIDIA 新显卡 / 新驱动 CUDA 13.5 后端（含 cudart/cublas 运行时）",
			Vendors:       []string{"NVIDIA"},
			Asset:         "llama-" + PackRelease + "-bin-win-cuda-13.5-x64.zip",
			Size:          240125803,
			SHA256:        "6021d84d70431d4be9ab5690adf2e79644d9a91ca5f5a4c01edc8565607cbc8b",
			RuntimeAsset:  "cudart-llama-bin-win-cuda-13.5-x64.zip",
			RuntimeSize:   426314199,
			RuntimeSHA256: "c2bf4cc202bfbaaa7a0b75f5082457c3811326947bb216059b72839d844e9cba",
		},
		{
			ID:          "rocm",
			Name:        "AMD ROCm 10.0",
			Backend:     "rocm",
			Description: "AMD 显卡 ROCm 10.0 后端",
			Vendors:     []string{"AMD"},
			Asset:       "llama-" + PackRelease + "-bin-win-rocm-10.0-x64.zip",
			Size:        459649077,
			SHA256:      "e045edf10a3ea5c164d053541a40f9eb3c2a57ea7cf238cb7cf9759178037b11",
		},
		{
			ID:          "sycl",
			Name:        "Intel SYCL",
			Backend:     "sycl",
			Description: "Intel 显卡 SYCL 后端（需要系统已安装 Intel oneAPI 运行时）",
			Vendors:     []string{"Intel"},
			Asset:       "llama-" + PackRelease + "-bin-win-sycl-x64.zip",
			Size:        179465445,
			SHA256:      "18e0afcc16e651dbb120a2b56a175c72e144e690af10f5c351c652cfe8988396",
		},
		{
			ID:          "cpu",
			Name:        "CPU 通用兜底",
			Backend:     "cpu",
			Description: "纯 CPU 官方构建，无 GPU 环境或对照测试用",
			Vendors:     []string{"any"},
			Asset:       "llama-" + PackRelease + "-bin-win-cpu-x64.zip",
			Size:        27699250,
			SHA256:      "60d3182c9ef369847771545e47a28904823e3309ca5c36044f1ab503c00acf9f",
		},
	}
	for i := range specs {
		specs[i].EngineID = deriveID(specs[i].Asset)
	}
	return specs
}

// FindPack looks up a pack by id (or engine id).
func FindPack(id string) (PackSpec, bool) {
	for _, spec := range Catalog() {
		if strings.EqualFold(spec.ID, id) || strings.EqualFold(spec.EngineID, id) {
			return spec, true
		}
	}
	return PackSpec{}, false
}

// PackSources returns download URLs for an asset, in priority order:
// an explicit override base URL, the gh-proxy mirror, the ModelScope dataset
// mirror and finally GitHub itself.
func PackSources(asset string) []string {
	// An explicit base URL pins downloads to that mirror only (self-hosted
	// mirrors, air-gapped deployments and tests).
	if base := strings.TrimSpace(os.Getenv("OLLAMAX_ENGINE_PACK_BASE_URL")); base != "" {
		return []string{strings.TrimRight(base, "/") + "/" + asset}
	}
	gh := "https://github.com/ggml-org/llama.cpp/releases/download/" + PackRelease + "/" + asset
	return []string{
		"https://gh-proxy.org/" + gh,
		"https://gh-proxy.com/" + gh,
		"https://www.modelscope.cn/datasets/jfjijiogkijijg/ollamax-engines/resolve/master/" + asset,
		gh,
	}
}

// DefaultPackCacheDir stores downloaded pack archives between installs.
func DefaultPackCacheDir() string {
	if dir := strings.TrimSpace(os.Getenv("OLLAMAX_ENGINE_PACK_CACHE")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "ollamax-engine-packs")
	}
	return filepath.Join(home, ".ollamax", "cache", "engine-packs")
}

// PackJob is the state of one pack download + install.
type PackJob struct {
	ID         string     `json:"id"`
	PackID     string     `json:"packId"`
	EngineID   string     `json:"engineId"`
	Status     string     `json:"status"`
	Phase      string     `json:"phase"`
	Downloaded int64      `json:"downloaded"`
	Total      int64      `json:"total"`
	Speed      int64      `json:"speed"`
	Source     string     `json:"source,omitempty"`
	Error      string     `json:"error,omitempty"`
	Engine     *Engine    `json:"engine,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type packJobState struct {
	job    PackJob
	cancel context.CancelFunc
	done   chan struct{}
}

// PackManager downloads and installs acceleration packs in the background.
type PackManager struct {
	mu    sync.Mutex
	jobs  map[string]*packJobState
	order []string
	seq   uint64

	// Catalog overrides the built-in pack list (tests / custom builds).
	Catalog []PackSpec
	// CacheDir overrides DefaultPackCacheDir when set.
	CacheDir string
}

// NewPackManager creates an empty pack manager.
func NewPackManager() *PackManager {
	return &PackManager{jobs: map[string]*packJobState{}}
}

// DefaultPackManager is used by the UI server when none is injected.
var DefaultPackManager = NewPackManager()

func (m *PackManager) specs() []PackSpec {
	if m.Catalog != nil {
		return m.Catalog
	}
	return Catalog()
}

func (m *PackManager) findPack(id string) (PackSpec, bool) {
	for _, spec := range m.specs() {
		if strings.EqualFold(spec.ID, id) || strings.EqualFold(spec.EngineID, id) {
			return spec, true
		}
	}
	return PackSpec{}, false
}

func (m *PackManager) snapshotLocked(js *packJobState) PackJob {
	out := js.job
	if js.job.FinishedAt != nil {
		t := *js.job.FinishedAt
		out.FinishedAt = &t
	}
	if js.job.Engine != nil {
		e := *js.job.Engine
		out.Engine = &e
	}
	return out
}

// Get returns a snapshot of one pack job.
func (m *PackManager) Get(id string) (PackJob, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	js, ok := m.jobs[id]
	if !ok {
		return PackJob{}, false
	}
	return m.snapshotLocked(js), true
}

// List returns pack jobs newest first.
func (m *PackManager) List() []PackJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PackJob, 0, len(m.order))
	for i := len(m.order) - 1; i >= 0; i-- {
		if js, ok := m.jobs[m.order[i]]; ok {
			out = append(out, m.snapshotLocked(js))
		}
	}
	return out
}

// Start downloads and installs the pack identified by id.
func (m *PackManager) Start(id string) (PackJob, error) {
	spec, ok := m.findPack(id)
	if !ok {
		return PackJob{}, fmt.Errorf("unknown engine pack %q", id)
	}
	if spec.EngineID != "" {
		if existing, found := Get(spec.EngineID); found {
			if existing.Status == StatusInvalid {
				return PackJob{}, fmt.Errorf("engine %q is already present but invalid: %s (删除后重试)", spec.EngineID, existing.Error)
			}
			return PackJob{}, fmt.Errorf("engine %q is already installed", spec.EngineID)
		}
	}
	engineID := spec.EngineID
	if engineID == "" {
		engineID = deriveID(spec.Asset)
	}
	total := spec.Size + spec.RuntimeSize

	m.mu.Lock()
	m.seq++
	jobID := "pack-" + strconv.FormatUint(m.seq, 10) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	js := &packJobState{
		job: PackJob{
			ID:        jobID,
			PackID:    spec.ID,
			EngineID:  engineID,
			Status:    PackStatusDownloading,
			Phase:     "准备下载",
			Total:     total,
			StartedAt: time.Now(),
		},
	}
	m.jobs[jobID] = js
	m.order = append(m.order, jobID)
	ctx, cancel := context.WithCancel(context.Background())
	js.cancel = cancel
	js.done = make(chan struct{})
	cacheDir := m.CacheDir
	if strings.TrimSpace(cacheDir) == "" {
		cacheDir = DefaultPackCacheDir()
	}
	snap := m.snapshotLocked(js)
	m.mu.Unlock()

	go m.run(ctx, js, spec, engineID, cacheDir)
	return snap, nil
}

// Cancel stops a running pack job.
func (m *PackManager) Cancel(id string) (PackJob, bool) {
	m.mu.Lock()
	js, ok := m.jobs[id]
	if !ok {
		m.mu.Unlock()
		return PackJob{}, false
	}
	var cancel context.CancelFunc
	var done chan struct{}
	if js.job.Status == PackStatusDownloading || js.job.Status == PackStatusInstalling {
		cancel = js.cancel
		done = js.done
	}
	m.mu.Unlock()
	if cancel != nil {
		cancel()
		if done != nil {
			select {
			case <-done:
			case <-time.After(10 * time.Second):
			}
		}
	}
	m.mu.Lock()
	snap := m.snapshotLocked(js)
	m.mu.Unlock()
	return snap, true
}

func (m *PackManager) setPhase(js *packJobState, status, phase string, downloaded int64, source string) {
	m.mu.Lock()
	if js.job.Status == PackStatusDownloading || js.job.Status == PackStatusInstalling {
		if status != "" {
			js.job.Status = status
		}
		if phase != "" {
			js.job.Phase = phase
		}
	}
	if downloaded >= 0 {
		js.job.Downloaded = downloaded
	}
	if source != "" {
		js.job.Source = source
	}
	m.mu.Unlock()
}

func (m *PackManager) finish(js *packJobState, status, errMsg string, engine *Engine) {
	m.mu.Lock()
	defer m.mu.Unlock()
	js.job.Status = status
	js.job.Error = errMsg
	js.job.Speed = 0
	if engine != nil {
		js.job.Engine = engine
	}
	if status == PackStatusDone {
		js.job.Phase = "安装完成"
		js.job.Downloaded = js.job.Total
	} else if status == PackStatusError {
		js.job.Phase = "失败"
	} else if status == PackStatusCanceled {
		js.job.Phase = "已取消"
	}
	now := time.Now()
	js.job.FinishedAt = &now
}

func (m *PackManager) run(ctx context.Context, js *packJobState, spec PackSpec, engineID, cacheDir string) {
	defer func() {
		close(js.done)
		m.mu.Lock()
		js.cancel = nil
		m.mu.Unlock()
	}()
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		m.finish(js, PackStatusError, err.Error(), nil)
		return
	}

	type archive struct {
		asset  string
		size   int64
		sha256 string
		path   string
		label  string
	}
	archives := []archive{{asset: spec.Asset, size: spec.Size, sha256: spec.SHA256, path: filepath.Join(cacheDir, spec.Asset), label: "主程序"}}
	if spec.RuntimeAsset != "" {
		archives = append(archives, archive{asset: spec.RuntimeAsset, size: spec.RuntimeSize, sha256: spec.RuntimeSHA256, path: filepath.Join(cacheDir, spec.RuntimeAsset), label: "CUDA 运行时"})
	}

	var baseDone int64
	for _, arc := range archives {
		label := arc.label
		if label == "" {
			label = "主程序"
		}
		m.setPhase(js, "", fmt.Sprintf("下载 %s（%s）", label, arc.asset), baseDone, "")
		var lastBytes int64
		lastTime := time.Now()
		onProgress := func(cur int64) {
			totalDone := baseDone + cur
			now := time.Now()
			m.mu.Lock()
			js.job.Downloaded = totalDone
			elapsed := now.Sub(lastTime).Seconds()
			if elapsed >= 0.3 {
				delta := totalDone - lastBytes
				if delta < 0 {
					delta = 0
				}
				js.job.Speed = int64(float64(delta) / elapsed)
				lastBytes = totalDone
				lastTime = now
			}
			m.mu.Unlock()
		}

		var dlerr error
		for _, src := range PackSources(arc.asset) {
			if ctx.Err() != nil {
				dlerr = context.Canceled
				break
			}
			if host := sourceHost(src); host != "" {
				m.setPhase(js, "", fmt.Sprintf("下载 %s（%s）", label, arc.asset), baseDone, host)
			}
			err := modelstore.DownloadFile(ctx, src, arc.path, arc.sha256, modelstore.DownloadOptions{}, onProgress)
			if err == nil {
				dlerr = nil
				break
			}
			dlerr = err
			if ctx.Err() != nil {
				dlerr = context.Canceled
				break
			}
		}
		if dlerr != nil {
			if errors.Is(dlerr, context.Canceled) || ctx.Err() != nil {
				m.finish(js, PackStatusCanceled, "", nil)
				return
			}
			m.finish(js, PackStatusError, fmt.Sprintf("下载 %s 失败: %v", arc.asset, dlerr), nil)
			return
		}
		baseDone += arc.size
		m.mu.Lock()
		js.job.Downloaded = baseDone
		js.job.Speed = 0
		m.mu.Unlock()
	}

	m.setPhase(js, PackStatusInstalling, "校验并解压安装", baseDone, "")
	runtimePath := ""
	if len(archives) > 1 {
		runtimePath = archives[1].path
	}
	engine, err := InstallPack(spec, engineID, archives[0].path, runtimePath)
	if err != nil {
		if ctx.Err() != nil {
			m.finish(js, PackStatusCanceled, "", nil)
			return
		}
		m.finish(js, PackStatusError, "安装失败: "+err.Error(), nil)
		return
	}
	m.finish(js, PackStatusDone, "", &engine)
}

func sourceHost(rawURL string) string {
	rest := rawURL
	if idx := strings.Index(rest, "://"); idx >= 0 {
		rest = rest[idx+3:]
	}
	if idx := strings.Index(rest, "/"); idx >= 0 {
		rest = rest[:idx]
	}
	return rest
}

// InstallPack extracts a downloaded pack (and optional runtime archive) into
// the user engine plugin root and writes its manifest.
func InstallPack(spec PackSpec, engineID, mainZipPath, runtimeZipPath string) (Engine, error) {
	root := UserRoot()
	if root == "" {
		return Engine{}, errors.New("no plugin directory available")
	}
	if engineID == "" {
		engineID = spec.EngineID
	}
	if engineID == "" {
		engineID = deriveID(spec.Asset)
	}
	if err := validateID(engineID); err != nil {
		return Engine{}, err
	}
	dir := filepath.Join(root, engineID)
	if _, err := os.Stat(dir); err == nil {
		return Engine{}, fmt.Errorf("engine %q is already installed", engineID)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Engine{}, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(dir)
		}
	}()
	if err := extractZipFile(mainZipPath, dir); err != nil {
		return Engine{}, err
	}
	if runtimeZipPath != "" {
		if err := extractZipFile(runtimeZipPath, dir); err != nil {
			return Engine{}, err
		}
	}
	exe := findBinary(dir, "")
	if exe == "" {
		return Engine{}, fmt.Errorf("zip does not contain %s", exeName())
	}
	if err := containedBinary(dir, exe); err != nil {
		return Engine{}, err
	}
	m := Manifest{
		ID:        engineID,
		Name:      spec.Name,
		Version:   versionFromID(engineID),
		Backend:   spec.Backend,
		Source:    spec.Asset,
		Release:   PackRelease,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if m.Version == "" {
		m.Version = PackRelease
	}
	m.Binary, _ = filepath.Rel(dir, exe)
	m.Location = dir
	if err := writeManifest(dir, m); err != nil {
		return Engine{}, err
	}
	cleanup = false
	e, _ := loadEngine(dir, false)
	return e, nil
}

// extractZipFile extracts an archive into dir with the same bounds and path
// traversal checks as InstallZip, streaming entries from disk so large CUDA
// packs never sit in memory.
func extractZipFile(zipPath, dir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("invalid zip: %w", err)
	}
	defer zr.Close()
	const (
		maxUncompressed = 4 << 30 // 4 GiB
		maxEntries      = 20000
	)
	if len(zr.File) > maxEntries {
		return fmt.Errorf("zip has too many entries (%d > %d)", len(zr.File), maxEntries)
	}
	rootClean := filepath.Clean(dir)
	rootPrefix := rootClean + string(filepath.Separator)
	var total int64
	for _, file := range zr.File {
		name, err := sanitizeEntryName(file.Name)
		if err != nil {
			return err
		}
		target := filepath.Join(rootClean, name)
		rel, relErr := filepath.Rel(rootClean, target)
		if relErr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) ||
			filepath.IsAbs(rel) || !strings.HasPrefix(filepath.Clean(target), rootPrefix) {
			return fmt.Errorf("unsafe archive entry %q", file.Name)
		}
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		total += int64(file.UncompressedSize64)
		if total > maxUncompressed {
			return fmt.Errorf("zip uncompressed size exceeds %d bytes", maxUncompressed)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := file.Open()
		if err != nil {
			return err
		}
		mode := file.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		if strings.EqualFold(filepath.Base(name), exeName()) {
			mode |= 0o111
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			in.Close()
			return err
		}
		_, copyErr := io.CopyBuffer(out, in, make([]byte, 256<<10))
		outCloseErr := out.Close()
		in.Close()
		if copyErr != nil {
			return copyErr
		}
		if outCloseErr != nil {
			return outCloseErr
		}
		if err := os.Chmod(target, mode); err != nil {
			return err
		}
	}
	return nil
}
