package converter

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Job status values.
const (
	StatusRunning  = "running"
	StatusDone     = "done"
	StatusError    = "error"
	StatusCanceled = "canceled"
)

const maxLogLines = 400

// OutputFile is one produced GGUF file.
type OutputFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// Job is a conversion job snapshot.
type Job struct {
	ID             string       `json:"id"`
	Engine         string       `json:"engine"`
	Input          string       `json:"input"`
	OutputDir      string       `json:"outputDir"`
	Quant          string       `json:"quant"`
	ModelName      string       `json:"modelName"`
	Status         string       `json:"status"`
	Phase          string       `json:"phase"`
	Progress       int          `json:"progress"`
	Error          string       `json:"error,omitempty"`
	Logs           []string     `json:"logs"`
	Outputs        []OutputFile `json:"outputs,omitempty"`
	StartedAt      time.Time    `json:"startedAt"`
	FinishedAt     *time.Time   `json:"finishedAt,omitempty"`
	ElapsedSeconds float64      `json:"elapsedSeconds"`
	KeepBase       bool         `json:"keepBase"`
}

// StartOptions configures a new conversion job.
type StartOptions struct {
	Engine    string `json:"engine"`
	Input     string `json:"input"`
	Quant     string `json:"quant"`
	ModelName string `json:"modelName,omitempty"`
	OutputDir string `json:"outputDir,omitempty"`
	KeepBase  bool   `json:"keepBase,omitempty"`
	Threads   int    `json:"threads,omitempty"`
}

type runSpec struct {
	Engine    string
	Python    string
	Input     string
	OutputDir string
	Quant     string
	ModelName string
	KeepBase  bool
	Threads   int
	IsGGUF    bool
}

type jobState struct {
	job    Job
	cancel context.CancelFunc
	done   chan struct{}
}

// Manager tracks conversion jobs in memory.
type Manager struct {
	mu    sync.Mutex
	jobs  map[string]*jobState
	order []string
	seq   uint64
}

// NewManager creates an empty conversion manager.
func NewManager() *Manager {
	return &Manager{jobs: map[string]*jobState{}}
}

// DefaultManager is used by the UI server when none is injected.
var DefaultManager = NewManager()

func sanitizeModelName(name string) string {
	name = strings.TrimSpace(name)
	if idx := strings.LastIndexAny(name, `/\`); idx >= 0 {
		name = name[idx+1:]
	}
	name = strings.TrimSuffix(name, ".gguf")
	name = strings.ToLower(name)
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		case unicode.IsSpace(r), r == ' ', r > 127:
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteByte('-')
			}
		}
	}
	out := strings.Trim(b.String(), "-._")
	if len(out) > 60 {
		cut := out[:60]
		if dash := strings.LastIndex(cut, "-"); dash > 40 {
			cut = cut[:dash]
		}
		out = strings.Trim(cut, "-._")
	}
	return out
}

func (m *Manager) snapshotLocked(js *jobState) Job {
	out := js.job
	// JSON arrays must never be null: the UI reads job.logs.length directly.
	out.Logs = append([]string{}, js.job.Logs...)
	if js.job.Outputs != nil {
		out.Outputs = append([]OutputFile(nil), js.job.Outputs...)
	}
	if js.job.FinishedAt != nil {
		t := *js.job.FinishedAt
		out.FinishedAt = &t
	}
	return out
}

// Get returns a job snapshot.
func (m *Manager) Get(id string) (Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	js, ok := m.jobs[id]
	if !ok {
		return Job{}, false
	}
	return m.snapshotLocked(js), true
}

// List returns jobs newest first.
func (m *Manager) List() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, 0, len(m.order))
	for i := len(m.order) - 1; i >= 0; i-- {
		if js, ok := m.jobs[m.order[i]]; ok {
			out = append(out, m.snapshotLocked(js))
		}
	}
	return out
}

// nextOutputDir picks a human-friendly output folder (<model>-<quant>, with
// -2/-3 suffixes on collisions) under the requested root, creating it.
func nextOutputDir(requestedRoot, modelName, quant string) (string, error) {
	root := strings.TrimSpace(requestedRoot)
	if root == "" {
		root = ConversionsDir()
	}
	if !filepath.IsAbs(root) {
		return "", errors.New("输出目录必须是绝对路径")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	base := modelName + "-" + strings.ToUpper(quant)
	outDir := filepath.Join(root, base)
	for n := 2; ; n++ {
		if _, err := os.Stat(outDir); errors.Is(err, os.ErrNotExist) {
			break
		}
		outDir = filepath.Join(root, fmt.Sprintf("%s-%d", base, n))
		if n > 999 {
			break
		}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	return outDir, nil
}

// Start validates the request and launches a conversion job.
func (m *Manager) Start(opts StartOptions) (Job, error) {
	engine := strings.ToLower(strings.TrimSpace(opts.Engine))
	if engine == "" {
		engine = EngineLlamaCpp
	}
	if engine != EngineUnsloth && engine != EngineLlamaCpp {
		return Job{}, fmt.Errorf("unknown engine %q", opts.Engine)
	}
	quant := strings.ToLower(strings.TrimSpace(opts.Quant))
	if quant == "" {
		quant = "q4_k_m"
	}
	if !IsValidQuant(quant) {
		return Job{}, fmt.Errorf("unsupported quantization %q", opts.Quant)
	}
	insp, err := Inspect(opts.Input)
	if err != nil {
		return Job{}, err
	}
	if insp.IsGGUF && engine == EngineUnsloth {
		return Job{}, errors.New("输入已经是 GGUF 文件：Unsloth 引擎用于 HuggingFace 权重目录转换，GGUF 重新量化请选择 llama.cpp 内置引擎")
	}

	env := Detect(context.Background(), false)
	py, st := pythonForEngine(env, engine)
	if st == nil || !st.Available || py == nil {
		detail := "未知引擎"
		if st != nil {
			detail = st.Detail
		}
		return Job{}, fmt.Errorf("转换引擎不可用：%s", detail)
	}
	if engine == EngineLlamaCpp {
		if !env.ConverterReady || !env.QuantizerReady {
			return Job{}, fmt.Errorf("转换引擎不可用：%s", st.Detail)
		}
	}

	modelName := sanitizeModelName(opts.ModelName)
	if modelName == "" {
		modelName = sanitizeModelName(insp.ModelName)
	}
	if modelName == "" {
		modelName = "model"
	}

	outDir, err := nextOutputDir(opts.OutputDir, modelName, quant)
	if err != nil {
		return Job{}, err
	}

	m.mu.Lock()
	m.seq++
	id := fmt.Sprintf("cv%d-%s", m.seq, strconv.FormatInt(time.Now().Unix(), 36))
	js := &jobState{
		job: Job{
			ID:        id,
			Engine:    engine,
			Input:     insp.Path,
			OutputDir: outDir,
			Quant:     quant,
			ModelName: modelName,
			Status:    StatusRunning,
			Phase:     "准备中",
			StartedAt: time.Now(),
			KeepBase:  opts.KeepBase,
		},
	}
	m.jobs[id] = js
	m.order = append(m.order, id)
	ctx, cancel := context.WithCancel(context.Background())
	js.cancel = cancel
	js.done = make(chan struct{})
	spec := runSpec{
		Engine:    engine,
		Python:    py.Path,
		Input:     insp.Path,
		OutputDir: outDir,
		Quant:     quant,
		ModelName: modelName,
		KeepBase:  opts.KeepBase,
		Threads:   opts.Threads,
		IsGGUF:    insp.IsGGUF,
	}
	snap := m.snapshotLocked(js)
	m.mu.Unlock()

	go m.run(ctx, js, spec)
	return snap, nil
}

// Cancel stops a running conversion (including its child processes).
func (m *Manager) Cancel(id string) (Job, bool) {
	m.mu.Lock()
	js, ok := m.jobs[id]
	if !ok {
		m.mu.Unlock()
		return Job{}, false
	}
	var cancel context.CancelFunc
	var done chan struct{}
	if js.job.Status == StatusRunning {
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

func (m *Manager) setPhase(js *jobState, phase string, progress int) {
	m.mu.Lock()
	if js.job.Status == StatusRunning {
		js.job.Phase = phase
		if progress > js.job.Progress {
			js.job.Progress = progress
		}
	}
	m.mu.Unlock()
}

func (m *Manager) setProgress(js *jobState, progress int) {
	if progress > 100 {
		progress = 100
	}
	m.mu.Lock()
	if js.job.Status == StatusRunning && progress > js.job.Progress {
		js.job.Progress = progress
	}
	m.mu.Unlock()
}

func (m *Manager) setOutputs(js *jobState, paths []string) {
	var outs []OutputFile
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || st.Size() == 0 {
			continue
		}
		outs = append(outs, OutputFile{Path: p, Size: st.Size()})
	}
	m.mu.Lock()
	js.job.Outputs = outs
	m.mu.Unlock()
}

func (m *Manager) appendLog(js *jobState, line string) {
	line = strings.TrimRight(line, "\r\n")
	line = strings.TrimRightFunc(line, unicode.IsSpace)
	if strings.TrimSpace(line) == "" {
		return
	}
	runes := []rune(line)
	if len(runes) > 500 {
		line = string(runes[:500]) + "…"
	}
	m.mu.Lock()
	logs := append(js.job.Logs, line)
	if len(logs) > maxLogLines {
		logs = logs[len(logs)-maxLogLines:]
	}
	js.job.Logs = logs
	m.mu.Unlock()
}

func (m *Manager) run(ctx context.Context, js *jobState, spec runSpec) {
	defer func() {
		close(js.done)
		m.mu.Lock()
		js.cancel = nil
		m.mu.Unlock()
	}()

	var err error
	switch spec.Engine {
	case EngineUnsloth:
		err = m.runUnsloth(ctx, js, spec)
	default:
		err = m.runLlamaCpp(ctx, js, spec)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	js.job.FinishedAt = &now
	js.job.ElapsedSeconds = now.Sub(js.job.StartedAt).Seconds()
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			js.job.Status = StatusCanceled
			js.job.Error = ""
			js.job.Phase = "已取消"
			return
		}
		js.job.Status = StatusError
		js.job.Error = err.Error()
		js.job.Phase = "失败"
		return
	}
	if len(js.job.Outputs) == 0 {
		js.job.Status = StatusError
		js.job.Error = "转换进程结束但没有产出 GGUF 文件"
		js.job.Phase = "失败"
		return
	}
	js.job.Status = StatusDone
	js.job.Progress = 100
	js.job.Phase = "完成"
}

func (m *Manager) runUnsloth(ctx context.Context, js *jobState, spec runSpec) error {
	driver, err := DriverPath()
	if err != nil {
		return err
	}
	convDir, err := EnsureConverter()
	if err != nil {
		return err
	}
	quantizer, err := QuantizerPath()
	if err != nil {
		return err
	}
	args := []string{
		driver,
		"--converter-dir", convDir,
		"--input", spec.Input,
		"--output-dir", spec.OutputDir,
		"--model-name", spec.ModelName,
		"--quant", spec.Quant,
		"--quantizer", quantizer,
	}
	if spec.KeepBase {
		args = append(args, "--keep-base")
	}
	if spec.Threads > 0 {
		args = append(args, "--threads", strconv.Itoa(spec.Threads))
	}
	env := append(os.Environ(),
		"PYTHONIOENCODING=utf-8",
		"PYTHONUNBUFFERED=1",
		"PYTHONUTF8=1",
	)
	if os.Getenv("HF_ENDPOINT") == "" {
		env = append(env, "HF_ENDPOINT=https://hf-mirror.com")
	}
	m.setPhase(js, "启动 Unsloth 转换环境", 3)
	var outputs []string
	err = m.streamCommand(ctx, js, spec.OutputDir, spec.Python, args, env, func(line string) {
		m.appendLog(js, line)
		switch {
		case strings.HasPrefix(line, "OLLAMAX_STAGE:"):
			stage := strings.TrimSpace(strings.TrimPrefix(line, "OLLAMAX_STAGE:"))
			switch stage {
			case "loading_unsloth":
				m.setPhase(js, "加载 Unsloth 环境", 6)
			case "preparing_converter":
				m.setPhase(js, "准备 Unsloth 转换脚本", 15)
			case "converting":
				m.setPhase(js, "转换为 GGUF 权重（"+strings.ToUpper(spec.Quant)+" 基础）", 20)
			case "quantizing":
				m.setPhase(js, "量化为 "+strings.ToUpper(spec.Quant), 75)
			case "done":
				m.setPhase(js, "完成", 99)
			}
		case strings.HasPrefix(line, "OLLAMAX_OUTPUT:"):
			outputs = append(outputs, strings.TrimSpace(strings.TrimPrefix(line, "OLLAMAX_OUTPUT:")))
		}
	})
	if err != nil {
		return err
	}
	m.setOutputs(js, outputs)
	return nil
}

var (
	convertPercentRE = regexp.MustCompile(`Writing:\s*(\d+)%`)
	quantizeStepRE   = regexp.MustCompile(`\[\s*(\d+)/\s*(\d+)\]`)
)

func (m *Manager) updateConvertProgress(js *jobState, line string) {
	if match := convertPercentRE.FindStringSubmatch(line); len(match) == 3 {
		if n, err := strconv.Atoi(match[1]); err == nil {
			m.setProgress(js, 10+n*55/100)
		}
	}
}

func (m *Manager) updateQuantizeProgress(js *jobState, line string) {
	if match := quantizeStepRE.FindStringSubmatch(line); len(match) == 3 {
		n, err1 := strconv.Atoi(match[1])
		total, err2 := strconv.Atoi(match[2])
		if err1 == nil && err2 == nil && total > 0 {
			m.setProgress(js, 70+29*n/total)
		}
	}
}

func (m *Manager) runLlamaCpp(ctx context.Context, js *jobState, spec runSpec) error {
	quantizer, err := QuantizerPath()
	if err != nil {
		return err
	}
	quantUpper := strings.ToUpper(spec.Quant)
	threads := spec.Threads
	if threads <= 0 {
		threads = runtime.NumCPU()
	}
	env := append(os.Environ(),
		"PYTHONIOENCODING=utf-8",
		"PYTHONUNBUFFERED=1",
		"PYTHONUTF8=1",
	)

	if spec.IsGGUF {
		out := filepath.Join(spec.OutputDir, spec.ModelName+"."+quantUpper+".gguf")
		m.setPhase(js, "重新量化 GGUF（"+quantUpper+"）", 10)
		err := m.streamCommand(ctx, js, spec.OutputDir, quantizer, []string{spec.Input, out, quantUpper, strconv.Itoa(threads)}, env, func(line string) {
			m.appendLog(js, line)
			m.updateQuantizeProgress(js, line)
		})
		if err != nil {
			return err
		}
		m.setOutputs(js, []string{out})
		return nil
	}

	convDir, err := EnsureConverter()
	if err != nil {
		return err
	}
	script := filepath.Join(convDir, "convert_hf_to_gguf.py")

	if directQuants[spec.Quant] {
		out := filepath.Join(spec.OutputDir, spec.ModelName+"."+quantUpper+".gguf")
		m.setPhase(js, "转换为 GGUF（"+quantUpper+"）", 10)
		err := m.streamCommand(ctx, js, spec.OutputDir, spec.Python, []string{
			script, spec.Input, "--outfile", out, "--outtype", spec.Quant,
		}, env, func(line string) {
			m.appendLog(js, line)
			m.updateConvertProgress(js, line)
		})
		if err != nil {
			return err
		}
		m.setOutputs(js, []string{out})
		return nil
	}

	baseOut := filepath.Join(spec.OutputDir, spec.ModelName+".BF16.gguf")
	m.setPhase(js, "转换为 GGUF 基础权重（BF16）", 10)
	err = m.streamCommand(ctx, js, spec.OutputDir, spec.Python, []string{
		script, spec.Input, "--outfile", baseOut, "--outtype", "bf16",
	}, env, func(line string) {
		m.appendLog(js, line)
		m.updateConvertProgress(js, line)
	})
	if err != nil {
		return err
	}
	baseInput := baseOut
	baseFiles := []string{baseOut}
	if _, statErr := os.Stat(baseOut); statErr != nil {
		// Sharded output: llama.cpp writes <base>-00001-of-0000N.gguf.
		prefix := spec.ModelName + ".BF16-"
		entries, _ := os.ReadDir(spec.OutputDir)
		var shards []string
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), prefix) && strings.HasSuffix(strings.ToLower(e.Name()), ".gguf") {
				shards = append(shards, filepath.Join(spec.OutputDir, e.Name()))
			}
		}
		sort.Strings(shards)
		if len(shards) == 0 {
			return fmt.Errorf("基础 GGUF 转换未产出文件（期望 %s）", filepath.Base(baseOut))
		}
		baseInput = shards[0]
		baseFiles = shards
	}

	finalOut := filepath.Join(spec.OutputDir, spec.ModelName+"."+quantUpper+".gguf")
	m.setPhase(js, "量化为 "+quantUpper, 70)
	err = m.streamCommand(ctx, js, spec.OutputDir, quantizer, []string{baseInput, finalOut, quantUpper, strconv.Itoa(threads)}, env, func(line string) {
		m.appendLog(js, line)
		m.updateQuantizeProgress(js, line)
	})
	if err != nil {
		return err
	}
	if !spec.KeepBase {
		for _, b := range baseFiles {
			if filepath.Clean(b) != filepath.Clean(finalOut) {
				_ = os.Remove(b)
			}
		}
	}
	m.setOutputs(js, []string{finalOut})
	return nil
}

// streamCommand runs a command, streaming its combined stdout/stderr lines to
// handle, and kills the whole process tree when ctx is cancelled.
func (m *Manager) streamCommand(ctx context.Context, js *jobState, dir, bin string, args []string, env []string, handle func(string)) error {
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = env
	setProcessGroup(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动进程失败: %w", err)
	}

	var wg sync.WaitGroup
	readStream := func(r interface{ Read([]byte) (int, error) }) {
		defer wg.Done()
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 64<<10), 1<<20)
		scanner.Split(splitCRLF)
		for scanner.Scan() {
			handle(scanner.Text())
		}
	}
	wg.Add(2)
	go readStream(stdout)
	go readStream(stderr)

	waitCh := make(chan error, 1)
	go func() {
		wg.Wait()
		waitCh <- cmd.Wait()
	}()

	select {
	case err := <-waitCh:
		if ctx.Err() != nil {
			return context.Canceled
		}
		if err != nil {
			return fmt.Errorf("子进程退出: %w", err)
		}
		return nil
	case <-ctx.Done():
		killProcessTree(cmd)
		<-waitCh
		return context.Canceled
	}
}

// splitCRLF is a bufio.SplitFunc that splits on \n, \r\n or bare \r (progress
// bars in llama.cpp / tqdm redraw with carriage returns).
func splitCRLF(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		if data[i] == '\r' && i+1 == len(data) && !atEOF {
			// Need one more byte to know whether this is \r\n.
			return 0, nil, nil
		}
		adv := i + 1
		if data[i] == '\r' && i+1 < len(data) && data[i+1] == '\n' {
			adv = i + 2
		}
		return adv, data[:i], nil
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}
