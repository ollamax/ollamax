//go:build windows || darwin

package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// GUI CLI console: lets the desktop GUI run any ollamax CLI command without a
// shell. Only known ollamax verbs are permitted; daemon-owning verbs (`serve`,
// `runner`, `gpu-discover`) are rejected because the GUI manages its own daemon.

const (
	cliMaxConcurrent  = 4
	cliMaxOutputBytes = 2 << 20 // 2 MiB per run (oldest bytes trimmed once exceeded)
	cliDefaultTimeout = 15 * time.Minute
	cliMaxTimeoutSec  = 3600
)

// cliAllowedVerbs maps the first CLI token to true for user-facing commands.
var cliAllowedVerbs = map[string]bool{
	"run": true, "pull": true, "push": true, "create": true, "show": true,
	"list": true, "ls": true, "ps": true, "stop": true, "cp": true, "rm": true,
	"launch": true, "hf": true, "convert": true, "store": true, "import": true,
	"import-gguf": true, "engines": true, "plugins": true, "config": true,
	"models": true, "chats": true, "help": true, "--help": true, "-h": true,
	"--version": true, "-v": true, "version": true,
}

// SplitCLICommand tokenizes a command line without invoking a shell.
// Backslash is literal (Windows paths like C:\Users\foo) except inside double
// quotes where \" escapes a quote.
func SplitCLICommand(line string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inSingle, inDouble, hasToken := false, false, false
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case inSingle:
			if r == '\'' {
				inSingle = false
			} else {
				cur.WriteRune(r)
			}
		case inDouble:
			if r == '\\' {
				// Standard Windows command-line rule: backslashes before a
				// quote are halved; odd count escapes the quote.
				n := 0
				for i+n < len(runes) && runes[i+n] == '\\' {
					n++
				}
				if i+n < len(runes) && runes[i+n] == '"' {
					for k := 0; k < n/2; k++ {
						cur.WriteRune('\\')
					}
					i += n
					if n%2 == 1 {
						cur.WriteRune('"')
					} else {
						inDouble = false
					}
				} else {
					for k := 0; k < n; k++ {
						cur.WriteRune('\\')
					}
					i += n - 1
				}
			} else if r == '"' {
				inDouble = false
			} else {
				cur.WriteRune(r)
			}
		default:
			switch {
			case r == '\'':
				inSingle = true
				hasToken = true
			case r == '"':
				inDouble = true
				hasToken = true
			case r == ' ' || r == '\t' || r == '\n':
				if hasToken {
					args = append(args, cur.String())
					cur.Reset()
					hasToken = false
				}
			default:
				cur.WriteRune(r)
				hasToken = true
			}
		}
	}
	if inSingle || inDouble {
		return nil, errors.New("命令存在未闭合的引号")
	}
	if hasToken {
		args = append(args, cur.String())
	}
	return args, nil
}

var ansiEscapeRe = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]|\x1b\\][^\x07]*\x07")

type cliConsoleRun struct {
	mu         sync.Mutex
	id         string
	command    string
	args       []string
	status     string // running, done, error, canceled
	exitCode   *int
	output     []byte
	truncated  bool
	cancel     context.CancelFunc
	cancelled  bool
	startedAt  time.Time
	finishedAt *time.Time
}

func (r *cliConsoleRun) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.output) < cliMaxOutputBytes {
		remain := cliMaxOutputBytes - len(r.output)
		if len(p) > remain {
			r.output = append(r.output, p[:remain]...)
			r.truncated = true
		} else {
			r.output = append(r.output, p...)
		}
	} else {
		r.truncated = true
	}
	return len(p), nil
}

func (r *cliConsoleRun) snapshot() cliConsoleSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := strings.TrimRight(string(r.output), "\x00")
	out = ansiEscapeRe.ReplaceAllString(out, "")
	if r.truncated {
		out += "\n...[输出超过 2 MiB，已截断后续内容]...\n"
	}
	return cliConsoleSnapshot{
		ID:         r.id,
		Command:    r.command,
		Args:       append([]string(nil), r.args...),
		Status:     r.status,
		ExitCode:   r.exitCode,
		Output:     out,
		Truncated:  r.truncated,
		StartedAt:  r.startedAt,
		FinishedAt: r.finishedAt,
	}
}

type cliConsoleSnapshot struct {
	ID         string     `json:"id"`
	Command    string     `json:"command"`
	Args       []string   `json:"args"`
	Status     string     `json:"status"`
	ExitCode   *int       `json:"exitCode"`
	Output     string     `json:"output"`
	Truncated  bool       `json:"truncated"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type cliConsoleManagerT struct {
	mu    sync.Mutex
	seq   uint64
	runs  map[string]*cliConsoleRun
	order []string
}

var cliConsoleRegistry = &cliConsoleManagerT{runs: map[string]*cliConsoleRun{}}

func resolveOllamaxCLI() (string, error) {
	if env := strings.TrimSpace(os.Getenv("OLLAMAX_CLI_PATH")); env != "" {
		if st, err := os.Stat(env); err == nil && !st.IsDir() {
			return env, nil
		}
	}
	if self, err := os.Executable(); err == nil {
		dir := filepath.Dir(self)
		for _, name := range []string{"ollamax.exe", "ollamax"} {
			c := filepath.Join(dir, name)
			if st, err := os.Stat(c); err == nil && !st.IsDir() {
				return c, nil
			}
		}
	}
	for _, name := range []string{"ollamax.exe", "ollamax"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", errors.New("未找到 ollamax CLI 可执行文件（请确认 ollamax.exe 与 GUI 同目录）")
}

// parseCLIArgs validates a typed command line for both the embedded console
// and the real-terminal launcher. It never invokes a shell; every token is
// passed as a discrete argv element.
func parseCLIArgs(line string) ([]string, error) {
	args, err := SplitCLICommand(strings.TrimSpace(line))
	if err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, errors.New("请输入 CLI 命令")
	}
	// Allow optional leading "ollamax" / "ollamax.exe" for convenience.
	if isOllamaxPrefix(args[0]) {
		args = args[1:]
	}
	if len(args) == 0 {
		return nil, errors.New("请指定要执行的子命令（例如 pull qwen3:0.6b）")
	}
	verb := strings.ToLower(args[0])
	if !cliAllowedVerbs[verb] {
		if verb == "serve" || verb == "runner" || verb == "gpu-discover" {
			return nil, fmt.Errorf("子命令 %q 由桌面 GUI 自动托管，无需在控制台启动；可直接使用 `run` / `ps` / `stop` 或 GUI 内的新版子命令", verb)
		}
		return nil, fmt.Errorf("出于安全考虑，仅允许执行 ollamax 官方子命令；不支持 %q", verb)
	}
	// Reject PowerShell / cmd metacharacters in real-terminal arguments so a
	// GUI request can never inject a second command into the terminal line.
	for _, a := range args {
		if strings.ContainsAny(a, ";|&`$()\r\n") {
			return nil, errors.New("参数包含不允许的终端控制字符")
		}
	}
	return args, nil
}

func (m *cliConsoleManagerT) start(line string) (*cliConsoleRun, error) {
	args, err := parseCLIArgs(line)
	if err != nil {
		return nil, err
	}
	exe, err := resolveOllamaxCLI()
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	running := 0
	for _, r := range m.runs {
		r.mu.Lock()
		if r.status == "running" {
			running++
		}
		r.mu.Unlock()
	}
	if running >= cliMaxConcurrent {
		m.mu.Unlock()
		return nil, errors.New("同时运行的命令已达上限（4 个），请先停止部分任务")
	}
	m.seq++
	id := fmt.Sprintf("cli-%d-%x", time.Now().UnixNano(), m.seq)
	ctx, cancel := context.WithTimeout(context.Background(), cliDefaultTimeout)
	run := &cliConsoleRun{
		id:        id,
		command:   strings.TrimSpace(line),
		args:      args,
		status:    "running",
		cancel:    cancel,
		startedAt: time.Now(),
	}
	m.runs[id] = run
	m.order = append(m.order, id)
	// Keep registry bounded (last 100 runs).
	for len(m.order) > 100 {
		oldest := m.order[0]
		m.order = m.order[1:]
		if r, ok := m.runs[oldest]; ok {
			r.mu.Lock()
			if r.status != "running" {
				delete(m.runs, oldest)
			}
			r.mu.Unlock()
		}
	}
	m.mu.Unlock()

	go m.execute(ctx, run, exe, args)
	return run, nil
}

func isOllamaxPrefix(s string) bool {
	b := strings.ToLower(filepath.Base(s))
	return b == "ollamax" || b == "ollamax.exe"
}

// runCLIProcess executes the CLI binary with non-interactive stdin. It is a
// package var so tests can substitute a fast in-process fake.
var runCLIProcess = func(ctx context.Context, exe string, args []string, out io.Writer) (int, error) {
	c := exec.CommandContext(ctx, exe, args...)
	c.Stdin = strings.NewReader("")
	c.Stdout = out
	c.Stderr = out
	c.Env = append(os.Environ(), "NO_COLOR=1", "TERM=dumb")
	err := c.Run()
	code := 0
	if c.ProcessState != nil {
		code = c.ProcessState.ExitCode()
	}
	return code, err
}

func (m *cliConsoleManagerT) execute(ctx context.Context, run *cliConsoleRun, exe string, args []string) {
	defer run.cancel()
	code, err := runCLIProcess(ctx, exe, args, run)
	run.mu.Lock()
	wasCanceled := run.cancelled || ctx.Err() != nil
	run.mu.Unlock()
	if wasCanceled {
		run.finish("canceled", code)
	} else if err != nil || code != 0 {
		if code == 0 {
			code = -1
		}
		run.finish("error", code)
	} else {
		run.finish("done", 0)
	}
}

func (r *cliConsoleRun) finish(status string, code int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status != "running" {
		return
	}
	r.status = status
	r.exitCode = &code
	now := time.Now()
	r.finishedAt = &now
}

func (m *cliConsoleManagerT) get(id string) (cliConsoleSnapshot, bool) {
	m.mu.Lock()
	r, ok := m.runs[id]
	m.mu.Unlock()
	if !ok {
		return cliConsoleSnapshot{}, false
	}
	return r.snapshot(), true
}

func (m *cliConsoleManagerT) cancel(id string) (cliConsoleSnapshot, bool) {
	m.mu.Lock()
	r, ok := m.runs[id]
	m.mu.Unlock()
	if !ok {
		return cliConsoleSnapshot{}, false
	}
	r.mu.Lock()
	r.cancelled = true
	cancel := r.cancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return r.snapshot(), true
}

func (s *Server) cliStatus(w http.ResponseWriter, _ *http.Request) error {
	exe, err := resolveOllamaxCLI()
	available := err == nil
	payload := map[string]any{"available": available}
	if available {
		payload["executable"] = exe
	} else {
		payload["error"] = err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(payload)
}

func (s *Server) cliExec(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Command string `json:"command"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		return writeHFError(w, http.StatusBadRequest, "invalid request body")
	}
	run, err := cliConsoleRegistry.start(req.Command)
	if err != nil {
		return writeHFError(w, http.StatusBadRequest, err.Error())
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	return json.NewEncoder(w).Encode(run.snapshot())
}

func (s *Server) cliGet(w http.ResponseWriter, r *http.Request) error {
	snap, ok := cliConsoleRegistry.get(r.PathValue("id"))
	if !ok {
		return writeHFError(w, http.StatusNotFound, "cli execution not found")
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(snap)
}

func (s *Server) cliCancel(w http.ResponseWriter, r *http.Request) error {
	snap, ok := cliConsoleRegistry.cancel(r.PathValue("id"))
	if !ok {
		return writeHFError(w, http.StatusNotFound, "cli execution not found")
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(snap)
}

// launchTerminalProcess is a package var so tests can substitute a fake.
var launchTerminalProcess = launchCLITerminal

// parseTerminalArgs validates a command for the real-terminal launcher. An
// empty command is valid and launches bare `ollamax` (interactive TUI menu).
func parseTerminalArgs(line string) ([]string, error) {
	if strings.TrimSpace(line) == "" {
		return nil, nil
	}
	return parseCLIArgs(line)
}

// cliOpenTerminal launches a real interactive OS terminal (Windows Terminal or
// PowerShell on Windows, Terminal.app on macOS) running the validated ollamax
// command with full TTY support (interactive welcome menu, run REPL, colors).
func (s *Server) cliOpenTerminal(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Command string `json:"command"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		return writeHFError(w, http.StatusBadRequest, "invalid request body")
	}
	exe, err := resolveOllamaxCLI()
	if err != nil {
		return writeHFError(w, http.StatusBadRequest, err.Error())
	}
	args, err := parseTerminalArgs(req.Command)
	if err != nil {
		return writeHFError(w, http.StatusBadRequest, err.Error())
	}
	if err := launchTerminalProcess(exe, args); err != nil {
		return writeHFError(w, http.StatusInternalServerError, "无法打开终端："+err.Error())
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(map[string]any{
		"opened":  true,
		"binary":  exe,
		"command": strings.TrimSpace(req.Command),
	})
}
