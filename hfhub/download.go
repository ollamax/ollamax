package hfhub

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ollamax/ollamax/modelstore"
)

// Download status values.
const (
	StatusDownloading = "downloading"
	StatusPaused      = "paused"
	StatusDone        = "done"
	StatusError       = "error"
)

// largeFileThreshold separates files that get the full multi-range connection
// pool (one big file at a time) from small files, which are downloaded
// concurrently as whole files.
const largeFileThreshold = 8 << 20 // 8 MiB

// FileProgress is the per-file state inside a download job.
type FileProgress struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	Downloaded int64  `json:"downloaded"`
	Status     string `json:"status"` // pending | downloading | done | error
	Error      string `json:"error,omitempty"`
}

// Job is an HF repository download job snapshot.
type Job struct {
	ID            string         `json:"id"`
	Repo          string         `json:"repo"`
	Revision      string         `json:"revision"`
	MirrorID      string         `json:"mirrorId"`
	MirrorName    string         `json:"mirrorName"`
	MirrorBaseURL string         `json:"mirrorBaseUrl"`
	MirrorNames   []string       `json:"mirrorNames,omitempty"`
	RepoURL       string         `json:"repoUrl"`
	Status        string         `json:"status"`
	Error         string         `json:"error,omitempty"`
	Files         []FileProgress `json:"files"`
	Downloaded    int64          `json:"downloaded"`
	Total         int64          `json:"total"`
	Speed         int64          `json:"speed"`
	DestDir       string         `json:"destDir"`
	Connections   int            `json:"connections"`
	StartedAt     time.Time      `json:"startedAt"`
	FinishedAt    *time.Time     `json:"finishedAt,omitempty"`
}

// StartRequest asks the manager to download a set of files.
type StartRequest struct {
	Repo        Repo
	Mirror      Mirror
	Mirrors     []Mirror // optional full list of healthy mirrors for multi-source downloads
	Revision    string
	Files       []File
	DestRoot    string
	Connections int
}

type downloadJob struct {
	job     Job
	specs   []File
	mirrors []Mirror
	cancel  context.CancelFunc
	runDone chan struct{}
}

// Manager tracks HF download jobs in memory.
type Manager struct {
	mu    sync.Mutex
	jobs  map[string]*downloadJob
	order []string
	seq   uint64
}

// NewManager creates an empty download manager.
func NewManager() *Manager {
	return &Manager{jobs: map[string]*downloadJob{}}
}

// DefaultManager is used by the UI server when none is injected.
var DefaultManager = NewManager()

func safeRelFile(path string) (string, error) {
	clean := strings.ReplaceAll(strings.TrimSpace(path), "\\", "/")
	if clean == "" {
		return "", errors.New("empty file path")
	}
	if strings.HasPrefix(clean, "/") {
		return "", fmt.Errorf("unsafe file path %q", path)
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("unsafe file path %q", path)
		}
		if strings.ContainsAny(seg, ":\x00") {
			return "", fmt.Errorf("unsafe file path %q", path)
		}
	}
	return filepath.FromSlash(clean), nil
}

func (m *Manager) snapshotLocked(dj *downloadJob) Job {
	out := dj.job
	out.Files = make([]FileProgress, len(dj.job.Files))
	copy(out.Files, dj.job.Files)
	if dj.job.FinishedAt != nil {
		t := *dj.job.FinishedAt
		out.FinishedAt = &t
	}
	return out
}

// Get returns a snapshot of one job.
func (m *Manager) Get(id string) (Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	dj, ok := m.jobs[id]
	if !ok {
		return Job{}, false
	}
	return m.snapshotLocked(dj), true
}

// List returns jobs newest first.
func (m *Manager) List() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, 0, len(m.order))
	for i := len(m.order) - 1; i >= 0; i-- {
		if dj, ok := m.jobs[m.order[i]]; ok {
			out = append(out, m.snapshotLocked(dj))
		}
	}
	return out
}

// Start creates a job and begins downloading in the background.
func (m *Manager) Start(req StartRequest) (Job, error) {
	if len(req.Files) == 0 {
		return Job{}, errors.New("没有要下载的文件")
	}
	if strings.TrimSpace(req.DestRoot) == "" {
		return Job{}, errors.New("download directory is not configured")
	}
	if req.Mirror.BaseURL == "" {
		return Job{}, errors.New("download mirror is required")
	}
	rev := strings.TrimSpace(req.Revision)
	if rev == "" {
		rev = req.Repo.RevisionOrMain()
	}
	dirName := req.Repo.Owner + "__" + req.Repo.Name
	destDir := filepath.Join(req.DestRoot, dirName)

	specs := make([]File, 0, len(req.Files))
	progress := make([]FileProgress, 0, len(req.Files))
	var total int64
	seen := map[string]bool{}
	for _, f := range req.Files {
		rel, err := safeRelFile(f.Path)
		if err != nil {
			return Job{}, err
		}
		key := filepath.Clean(rel)
		if seen[key] {
			continue
		}
		seen[key] = true
		specs = append(specs, f)
		progress = append(progress, FileProgress{Path: f.Path, Size: f.Size, Status: "pending"})
		total += f.Size
	}
	if len(specs) == 0 {
		return Job{}, errors.New("没有要下载的文件")
	}

	conns := req.Connections
	if conns <= 0 {
		conns = 8
	}
	if conns > 32 {
		conns = 32
	}

	mirrors := normalizeMirrors(req.Mirror, req.Mirrors)
	mirrorNames := make([]string, 0, len(mirrors))
	for _, m := range mirrors {
		mirrorNames = append(mirrorNames, m.Name)
	}

	m.mu.Lock()
	m.seq++
	id := "hf-" + strconv.FormatUint(m.seq, 10) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	dj := &downloadJob{
		job: Job{
			ID:            id,
			Repo:          req.Repo.FullName(),
			Revision:      rev,
			MirrorID:      req.Mirror.ID,
			MirrorName:    req.Mirror.Name,
			MirrorBaseURL: req.Mirror.BaseURL,
			MirrorNames:   mirrorNames,
			RepoURL:       RepoPageURL(req.Mirror.BaseURL, req.Repo),
			Status:        StatusDownloading,
			Files:         progress,
			Total:         total,
			DestDir:       destDir,
			Connections:   conns,
			StartedAt:     time.Now(),
		},
		specs:   specs,
		mirrors: mirrors,
	}
	m.jobs[id] = dj
	m.order = append(m.order, id)
	m.startRunLocked(id, req.Repo, rev)
	snap := m.snapshotLocked(dj)
	m.mu.Unlock()
	return snap, nil
}

// Pause cancels in-flight workers; downloaded byte ranges stay on disk and
// Resume continues from the missing ranges. It waits for the workers to stop
// so a subsequent Resume never overlaps writes with the previous run.
func (m *Manager) Pause(id string) (Job, bool) {
	m.mu.Lock()
	dj, ok := m.jobs[id]
	if !ok {
		m.mu.Unlock()
		return Job{}, false
	}
	var cancel context.CancelFunc
	var done chan struct{}
	if dj.job.Status == StatusDownloading {
		dj.job.Status = StatusPaused
		dj.job.Speed = 0
		cancel = dj.cancel
		done = dj.runDone
	}
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
	m.mu.Lock()
	snap := m.snapshotLocked(dj)
	m.mu.Unlock()
	return snap, true
}

// Resume restarts a paused job from the byte ranges already on disk.
func (m *Manager) Resume(id string) (Job, bool) {
	m.mu.Lock()
	dj, ok := m.jobs[id]
	if !ok {
		m.mu.Unlock()
		return Job{}, false
	}
	if dj.job.Status != StatusPaused {
		snap := m.snapshotLocked(dj)
		m.mu.Unlock()
		return snap, true
	}
	prevDone := dj.runDone
	m.mu.Unlock()
	if prevDone != nil {
		select {
		case <-prevDone:
		case <-time.After(5 * time.Second):
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if dj.job.Status != StatusPaused {
		return m.snapshotLocked(dj), true
	}
	repo := Repo{}
	if owner, name, found := strings.Cut(dj.job.Repo, "/"); found {
		repo = Repo{Owner: owner, Name: name}
	}
	dj.job.Status = StatusDownloading
	dj.job.Error = ""
	if dj.job.FinishedAt != nil {
		dj.job.FinishedAt = nil
	}
	m.startRunLocked(id, repo, dj.job.Revision)
	return m.snapshotLocked(dj), true
}

func (m *Manager) startRunLocked(id string, repo Repo, rev string) {
	dj := m.jobs[id]
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	dj.cancel = cancel
	dj.runDone = done
	destDir := dj.job.DestDir
	conns := dj.job.Connections
	mirrors := append([]Mirror(nil), dj.mirrors...)
	specs := append([]File(nil), dj.specs...)
	go func() {
		defer close(done)
		m.run(ctx, dj, repo, rev, mirrors, destDir, conns, specs)
	}()
}

// normalizeMirrors deduplicates the primary mirror plus optional extra sources.
func normalizeMirrors(primary Mirror, extra []Mirror) []Mirror {
	out := make([]Mirror, 0, 1+len(extra))
	seen := map[string]bool{}
	add := func(m Mirror) {
		if m.BaseURL == "" || seen[m.BaseURL] {
			return
		}
		seen[m.BaseURL] = true
		out = append(out, m)
	}
	if primary.BaseURL != "" {
		add(primary)
	}
	for _, m := range extra {
		add(m)
	}
	return out
}

type fileTask struct {
	index  int
	spec   File
	target string
	urls   []string
	cur    atomic.Int64 // bytes present on disk for this file
	done   bool         // guarded by Manager.mu
}

func (m *Manager) run(ctx context.Context, dj *downloadJob, repo Repo, rev string, mirrors []Mirror, destDir string, conns int, specs []File) {
	// Prefer the bundled aria2c accelerator: it handles multi-mirror URIs,
	// split connections, stalled-connection retries, resume control files and
	// SHA-256 verification natively. Fall back to the Go range downloader when
	// aria2 is not bundled or explicitly disabled via OLLAMAX_ARIA2=off.
	if Aria2Path() != "" {
		m.runAria2(ctx, dj, repo, rev, mirrors, destDir, conns, specs)
		return
	}
	defer func() {
		if dj.cancel != nil {
			dj.cancel()
		}
		m.mu.Lock()
		dj.cancel = nil
		m.mu.Unlock()
	}()

	fail := func(err error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			if dj.job.Status == StatusDownloading {
				dj.job.Status = StatusPaused
			}
			dj.job.Speed = 0
			return
		}
		if dj.job.Status != StatusDownloading {
			dj.job.Speed = 0
			return
		}
		dj.job.Status = StatusError
		dj.job.Error = err.Error()
		dj.job.Speed = 0
		now := time.Now()
		dj.job.FinishedAt = &now
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		fail(err)
		return
	}

	tasks := make([]*fileTask, 0, len(specs))
	for i, spec := range specs {
		rel, err := safeRelFile(spec.Path)
		if err != nil {
			fail(err)
			return
		}
		target := filepath.Join(destDir, rel)
		relCheck, relErr := filepath.Rel(destDir, target)
		if relErr != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
			fail(fmt.Errorf("file %q escapes download directory", spec.Path))
			return
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			fail(err)
			return
		}
		var urls []string
		for _, mirror := range mirrors {
			urls = append(urls, ResolveURL(mirror.BaseURL, repo, rev, spec.Path))
		}
		// Rotate the starting mirror per file so small-file workers spread
		// across all healthy mirrors.
		if len(urls) > 1 {
			shift := i % len(urls)
			urls = append(append([]string(nil), urls[shift:]...), urls[:shift]...)
		}
		tasks = append(tasks, &fileTask{
			index:  i,
			spec:   spec,
			target: target,
			urls:   urls,
		})
	}

	// Already-complete files (resume fast path). A lingering state file means
	// the target was pre-allocated by an interrupted run and is incomplete.
	var completeBytes int64
	for _, t := range tasks {
		if st, err := os.Stat(t.target); err == nil && st.Mode().IsRegular() && st.Size() == t.spec.Size && t.spec.SHA256 == "" {
			if _, stateErr := os.Stat(modelstore.StatePath(t.target)); stateErr != nil {
				t.done = true
				t.cur.Store(t.spec.Size)
				completeBytes += t.spec.Size
				m.mu.Lock()
				dj.job.Files[t.index].Downloaded = t.spec.Size
				dj.job.Files[t.index].Status = "done"
				m.mu.Unlock()
			}
		}
	}
	m.mu.Lock()
	dj.job.Downloaded = completeBytes
	m.mu.Unlock()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		errMu    sync.Mutex
		firstErr error
		wg       sync.WaitGroup
	)
	recordErr := func(err error) {
		if err == nil {
			return
		}
		errMu.Lock()
		if firstErr == nil {
			firstErr = err
			cancel()
		}
		errMu.Unlock()
	}

	downloadOne := func(t *fileTask, fileConns int) {
		m.mu.Lock()
		if dj.job.Files[t.index].Status == "pending" {
			dj.job.Files[t.index].Status = "downloading"
		}
		m.mu.Unlock()

		// Seed the per-file counter from bytes already on disk for resumed
		// files that have no download state (partial pre-allocated files get
		// their progress from DownloadFile's first callback instead).
		if _, stateErr := os.Stat(modelstore.StatePath(t.target)); stateErr != nil {
			if st, err := os.Stat(t.target); err == nil && st.Mode().IsRegular() && st.Size() > 0 && st.Size() <= t.spec.Size {
				t.cur.Store(st.Size())
			}
		}
		onProgress := func(cur int64) {
			t.cur.Store(cur)
		}
		err := modelstore.DownloadFileMirrors(runCtx, t.urls, t.target, t.spec.SHA256, modelstore.DownloadOptions{Connections: fileConns}, onProgress)
		if err != nil {
			if runCtx.Err() == nil && !errors.Is(err, context.Canceled) {
				m.mu.Lock()
				st := dj.job.Files[t.index]
				st.Status = "error"
				st.Error = err.Error()
				dj.job.Files[t.index] = st
				m.mu.Unlock()
			}
			recordErr(err)
			return
		}
		fileSize := t.spec.Size
		if st, statErr := os.Stat(t.target); statErr == nil {
			fileSize = st.Size()
		}
		t.cur.Store(fileSize)
		m.mu.Lock()
		t.done = true
		dj.job.Files[t.index].Downloaded = fileSize
		dj.job.Files[t.index].Size = fileSize
		dj.job.Files[t.index].Status = "done"
		m.mu.Unlock()
	}

	// Progress + speed monitor: aggregates the per-file byte counters.
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		var lastTotal int64
		lastAt := time.Now()
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case now := <-ticker.C:
				var total int64
				for _, t := range tasks {
					cur := t.cur.Load()
					if cur > t.spec.Size && t.spec.Size > 0 {
						cur = t.spec.Size
					}
					total += cur
				}
				elapsed := now.Sub(lastAt).Seconds()
				var speed int64
				if elapsed > 0 {
					delta := total - lastTotal
					if delta < 0 {
						delta = 0
					}
					speed = int64(float64(delta) / elapsed)
				}
				lastTotal = total
				lastAt = now
				m.mu.Lock()
				dj.job.Downloaded = total
				dj.job.Speed = speed
				for _, t := range tasks {
					if t.done {
						continue
					}
					cur := t.cur.Load()
					if cur > 0 {
						dj.job.Files[t.index].Downloaded = cur
					}
				}
				m.mu.Unlock()
			}
		}
	}()

	// Plan:
	//   - Large files (>= 8 MiB) are downloaded one at a time using the full
	//     connection pool (multi-range acceleration for big weights).
	//   - Small files run in a worker pool of `conns` workers concurrently
	//     (one connection per file), so repos with many small files download
	//     in parallel instead of one after another.
	var large []*fileTask
	var small []*fileTask
	for _, t := range tasks {
		if t.done {
			continue
		}
		if t.spec.Size >= largeFileThreshold {
			large = append(large, t)
		} else {
			small = append(small, t)
		}
	}
	sort.SliceStable(large, func(i, j int) bool { return large[i].spec.Size > large[j].spec.Size })

	if len(small) > 0 {
		smallCh := make(chan *fileTask)
		workers := conns
		if workers > len(small) {
			workers = len(small)
		}
		if workers < 1 {
			workers = 1
		}
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for t := range smallCh {
					if runCtx.Err() != nil {
						return
					}
					downloadOne(t, 1)
				}
			}()
		}
		go func() {
			defer close(smallCh)
			for _, t := range small {
				select {
				case smallCh <- t:
				case <-runCtx.Done():
					return
				}
			}
		}()
	}

	// Large-file lane: sequential, each using the full multi-range pool.
	if len(large) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, t := range large {
				if runCtx.Err() != nil {
					return
				}
				downloadOne(t, conns)
			}
		}()
	}

	wg.Wait()
	cancel()
	<-monitorDone

	errMu.Lock()
	err := firstErr
	errMu.Unlock()
	if err != nil {
		fail(err)
		return
	}

	var total int64
	m.mu.Lock()
	for i := range dj.job.Files {
		f := &dj.job.Files[i]
		if f.Status == "done" {
			total += f.Size
		}
	}
	now := time.Now()
	dj.job.Downloaded = total
	if dj.job.Total != total {
		dj.job.Total = total
	}
	dj.job.Speed = 0
	dj.job.Status = StatusDone
	dj.job.FinishedAt = &now
	m.mu.Unlock()
}

// SortFilesByPath returns a sorted copy of files (path ascending).
func SortFilesByPath(files []File) []File {
	out := make([]File, len(files))
	copy(out, files)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
