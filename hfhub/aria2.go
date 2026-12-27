package hfhub

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ollamax/ollamax/modelstore"
)

// Aria2Path returns the path of the bundled aria2c accelerator, or "" when
// unavailable. OLLAMAX_ARIA2 can override it with an explicit path (or "off"
// to force the built-in Go downloader for tests).
func Aria2Path() string {
	if custom := strings.TrimSpace(os.Getenv("OLLAMAX_ARIA2")); custom != "" {
		switch strings.ToLower(custom) {
		case "off", "0", "none", "false":
			return ""
		}
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
		if p, err := exec.LookPath(custom); err == nil {
			return p
		}
		return ""
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	name := "aria2c"
	if runtime.GOOS == "windows" {
		name = "aria2c.exe"
	}
	candidate := filepath.Join(filepath.Dir(exe), "lib", "ollamax", "aria2", name)
	if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
		return candidate
	}
	return ""
}

type aria2RPC struct {
	URL    string
	Secret string
	Client *http.Client
}

func (r *aria2RPC) call(ctx context.Context, method string, params ...any) (json.RawMessage, error) {
	all := make([]any, 0, 1+len(params))
	all = append(all, "token:"+r.Secret)
	all = append(all, params...)
	payload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  all,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.URL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("aria2 rpc HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}
	if envelope.Error != nil {
		return nil, fmt.Errorf("aria2 rpc %s: %s", method, envelope.Error.Message)
	}
	return envelope.Result, nil
}

type aria2Session struct {
	cmd  *exec.Cmd
	rpc  *aria2RPC
	done chan struct{}
	once sync.Once
}

func (s *aria2Session) close(graceful bool) {
	if s == nil {
		return
	}
	s.once.Do(func() {
		if graceful && s.rpc != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, _ = s.rpc.call(ctx, "aria2.shutdown")
			cancel()
			select {
			case <-s.done:
				return
			case <-time.After(3 * time.Second):
			}
		}
		killAria2Process(s.cmd)
		select {
		case <-s.done:
		case <-time.After(2 * time.Second):
		}
	})
}

type aria2Status struct {
	Status          string `json:"status"`
	TotalLength     string `json:"totalLength"`
	CompletedLength string `json:"completedLength"`
	DownloadSpeed   string `json:"downloadSpeed"`
	ErrorMessage    string `json:"errorMessage"`
}

func startAria2(ctx context.Context, bin, destDir string, conns int) (*aria2Session, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	secretBytes := make([]byte, 16)
	if _, err := rand.Read(secretBytes); err != nil {
		return nil, err
	}
	secret := hex.EncodeToString(secretBytes)
	if conns < 4 {
		conns = 4
	}
	args := []string{
		"--no-conf",
		"--enable-rpc=true",
		"--rpc-listen-port=" + strconv.Itoa(port),
		"--rpc-listen-all=false",
		"--rpc-secret=" + secret,
		"--rpc-max-request-size=16M",
		"--dir=" + destDir,
		"--continue=true",
		"--file-allocation=none",
		"--max-tries=6",
		"--retry-wait=2",
		"--timeout=20",
		"--connect-timeout=15",
		"--split=" + strconv.Itoa(conns),
		"--min-split-size=1M",
		"--max-connection-per-server=8",
		"--auto-file-renaming=false",
		"--allow-overwrite=false",
		"--summary-interval=0",
		"--download-result=hide",
		"--console-log-level=warn",
		"--quiet=true",
	}
	cmd := exec.Command(bin, args...)
	setAria2ProcAttr(cmd)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start aria2: %w", err)
	}
	s := &aria2Session{
		cmd:  cmd,
		rpc:  &aria2RPC{URL: fmt.Sprintf("http://127.0.0.1:%d/jsonrpc", port), Secret: secret, Client: &http.Client{Timeout: 8 * time.Second}},
		done: make(chan struct{}),
	}
	go func() {
		_ = cmd.Wait()
		close(s.done)
	}()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-s.done:
			return nil, errors.New("aria2 exited before RPC became ready")
		case <-ctx.Done():
			s.close(false)
			return nil, ctx.Err()
		default:
		}
		probeCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		_, err := s.rpc.call(probeCtx, "aria2.getVersion")
		cancel()
		if err == nil {
			return s, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.close(false)
	return nil, errors.New("aria2 RPC did not become ready")
}

// runAria2 downloads the job through the bundled aria2c daemon using its RPC
// interface: multiple mirror URIs per file, parallel split downloads, resume
// via .aria2 control files, stall/timeout retries and SHA-256 verification.
func (m *Manager) runAria2(ctx context.Context, dj *downloadJob, repo Repo, rev string, mirrors []Mirror, destDir string, conns int, specs []File) {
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
		interrupted := errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled)
		if interrupted {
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
		if relCheck, relErr := filepath.Rel(destDir, target); relErr != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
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
		if len(urls) > 1 {
			shift := i % len(urls)
			urls = append(append([]string(nil), urls[shift:]...), urls[:shift]...)
		}
		tasks = append(tasks, &fileTask{index: i, spec: spec, target: target, urls: urls})
	}

	// Fast path for files already downloaded by a previous run.
	var completeBytes int64
	for _, t := range tasks {
		if st, err := os.Stat(t.target); err == nil && st.Mode().IsRegular() && st.Size() == t.spec.Size {
			t.done = true
			t.cur.Store(t.spec.Size)
			completeBytes += t.spec.Size
			m.mu.Lock()
			dj.job.Files[t.index].Downloaded = t.spec.Size
			dj.job.Files[t.index].Status = "done"
			m.mu.Unlock()
		}
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	session, err := startAria2(runCtx, Aria2Path(), destDir, conns)
	if err != nil {
		fail(err)
		return
	}
	defer session.close(true)

	gids := make(map[string]*fileTask, len(tasks))
	for _, t := range tasks {
		if t.done {
			continue
		}
		rel, relErr := filepath.Rel(destDir, t.target)
		if relErr != nil {
			fail(relErr)
			return
		}
		opts := map[string]string{"out": filepath.ToSlash(rel)}
		if t.spec.SHA256 != "" {
			opts["checksum"] = "sha-256=" + t.spec.SHA256
		}
		raw, err := session.rpc.call(runCtx, "aria2.addUri", t.urls, opts)
		if err != nil {
			fail(fmt.Errorf("aria2 add %s: %w", t.spec.Path, err))
			return
		}
		var gid string
		if err := json.Unmarshal(raw, &gid); err != nil || gid == "" {
			fail(fmt.Errorf("aria2 add %s: invalid gid", t.spec.Path))
			return
		}
		gids[gid] = t
		m.mu.Lock()
		dj.job.Files[t.index].Status = "downloading"
		m.mu.Unlock()
	}

	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-runCtx.Done():
			fail(runCtx.Err())
			return
		case <-ticker.C:
		}
		var speed int64
		for gid, t := range gids {
			raw, err := session.rpc.call(runCtx, "aria2.tellStatus", gid)
			if err != nil {
				if runCtx.Err() != nil {
					fail(runCtx.Err())
					return
				}
				continue
			}
			var st aria2Status
			if err := json.Unmarshal(raw, &st); err != nil {
				continue
			}
			completed, _ := strconv.ParseInt(st.CompletedLength, 10, 64)
			dlSpeed, _ := strconv.ParseInt(st.DownloadSpeed, 10, 64)
			t.cur.Store(completed)
			speed += dlSpeed
			switch st.Status {
			case "complete":
				if sz, statErr := os.Stat(t.target); statErr == nil {
					completed = sz.Size()
				}
				t.cur.Store(completed)
				t.done = true
				m.mu.Lock()
				dj.job.Files[t.index].Downloaded = completed
				dj.job.Files[t.index].Size = completed
				dj.job.Files[t.index].Status = "done"
				m.mu.Unlock()
				delete(gids, gid)
			case "error":
				msg := st.ErrorMessage
				if msg == "" {
					msg = "aria2 download failed"
				}
				m.mu.Lock()
				f := dj.job.Files[t.index]
				f.Status = "error"
				f.Error = msg
				dj.job.Files[t.index] = f
				m.mu.Unlock()
				fail(fmt.Errorf("下载 %s 失败：%s", t.spec.Path, msg))
				return
			case "active", "waiting", "paused":
				m.mu.Lock()
				if dj.job.Files[t.index].Status != "downloading" {
					dj.job.Files[t.index].Status = "downloading"
				}
				if completed > 0 {
					dj.job.Files[t.index].Downloaded = completed
				}
				m.mu.Unlock()
			}
		}
		var total int64
		for _, t := range tasks {
			total += t.cur.Load()
		}
		m.mu.Lock()
		dj.job.Downloaded = total
		dj.job.Speed = speed
		m.mu.Unlock()
		if len(gids) == 0 {
			break
		}
	}

	// aria2 verifies --checksum, but double-check locally as well so corrupt
	// output can never be imported as a model.
	for _, t := range tasks {
		if t.spec.SHA256 != "" {
			if err := modelstore.VerifySHA256(t.target, t.spec.SHA256); err != nil {
				fail(fmt.Errorf("校验 %s 失败：%w", t.spec.Path, err))
				return
			}
		}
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
	dj.job.Total = total
	dj.job.Speed = 0
	dj.job.Status = StatusDone
	dj.job.FinishedAt = &now
	m.mu.Unlock()
}
