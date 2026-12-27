package modelstore

// Multi-connection, resumable downloader for ModelScope GGUF files.
//
// Architecture (v2 — direct offset writes, no re-assembly):
//   - The target file is pre-allocated (Truncate to size) and every worker
//     writes its byte range directly into the target via WriteAt. This removes
//     the old N .part files + full-file concatenation pass, cutting disk writes
//     and peak disk usage in half on low-end hardware.
//   - Pending byte ranges are split into pieces (default 16 MiB) and pulled
//     from a channel by a pool of workers (default 8). Fast connections do
//     more work; a slow connection never stalls the whole file (no straggler).
//   - Completed ranges are persisted atomically to <target>.state.json so a
//     pause, crash, or cancel resumes from the exact missing byte intervals.
//   - Strict Range enforcement: if a worker gets HTTP 200 instead of 206, all
//     parallel workers abort and the download falls back to a clean single
//     stream, preventing corrupted files with duplicated ranges.
//   - SHA-256 is verified before declaring success; a mismatch removes the
//     corrupt file.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultConnections = 8
	minChunkSize       = 8 << 20  // 8 MiB (used by planChunks)
	maxConnections     = 32       // pool cap for high-bandwidth links
	defaultPieceSize   = 16 << 20 // 16 MiB work items in the shared queue
	minPieceSize       = 4 << 20
	maxPieceSize       = 64 << 20
)

var errServerIgnoredRange = errors.New("server ignored Range header (HTTP 200)")

// DownloadOptions tunes parallelism and piece size.
type DownloadOptions struct {
	Connections int
	PieceSize   int64
}

func (o DownloadOptions) normalized() DownloadOptions {
	if o.Connections <= 0 {
		o.Connections = defaultConnections
		if env := os.Getenv("OLLAMAX_STORE_CONNECTIONS"); env != "" {
			if n, err := strconv.Atoi(env); err == nil && n > 0 {
				o.Connections = n
			}
		}
	}
	if o.Connections > maxConnections {
		o.Connections = maxConnections
	}
	if o.Connections < 1 {
		o.Connections = 1
	}
	if o.PieceSize < minPieceSize {
		o.PieceSize = defaultPieceSize
	}
	if o.PieceSize > maxPieceSize {
		o.PieceSize = maxPieceSize
	}
	return o
}

// byteRange is an inclusive [start, end] byte interval.
type byteRange struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

func (r byteRange) length() int64 { return r.End - r.Start + 1 }

// chunk is retained for planChunks and fixed-range planning.
type chunk struct {
	index int
	start int64
	end   int64
}

// planChunks divides [0, size) into at most conn contiguous ranges.
func planChunks(size int64, conn int) []chunk {
	if conn < 1 {
		conn = defaultConnections
	}
	if conn > 16 {
		conn = 16
	}
	if size <= 0 {
		return []chunk{{index: 0, start: 0, end: -1}}
	}
	if size <= minChunkSize || conn == 1 {
		return []chunk{{index: 0, start: 0, end: size - 1}}
	}
	n := conn
	if want := (size + minChunkSize - 1) / minChunkSize; want < int64(n) {
		n = int(want)
	}
	base := size / int64(n)
	rem := size % int64(n)
	out := make([]chunk, 0, n)
	var start int64
	for i := 0; i < n; i++ {
		length := base
		if int64(i) < rem {
			length++
		}
		end := start + length - 1
		out = append(out, chunk{index: i, start: start, end: end})
		start = end + 1
	}
	return out
}

// mergeRanges sorts and merges overlapping/adjacent intervals.
func mergeRanges(in []byteRange) []byteRange {
	if len(in) == 0 {
		return nil
	}
	sorted := append([]byteRange(nil), in...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Start != sorted[j].Start {
			return sorted[i].Start < sorted[j].Start
		}
		return sorted[i].End < sorted[j].End
	})
	out := []byteRange{sorted[0]}
	for _, r := range sorted[1:] {
		last := &out[len(out)-1]
		if r.Start <= last.End+1 {
			if r.End > last.End {
				last.End = r.End
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

// missingRanges returns the intervals in [0, size) not covered by completed.
func missingRanges(size int64, completed []byteRange) []byteRange {
	merged := mergeRanges(completed)
	var out []byteRange
	var cur int64
	for _, r := range merged {
		if r.Start >= size {
			break
		}
		if r.End < 0 {
			continue
		}
		start := r.Start
		if start < 0 {
			start = 0
		}
		end := r.End
		if end >= size {
			end = size - 1
		}
		if cur < start {
			out = append(out, byteRange{Start: cur, End: start - 1})
		}
		if end+1 > cur {
			cur = end + 1
		}
	}
	if cur < size {
		out = append(out, byteRange{Start: cur, End: size - 1})
	}
	return out
}

func splitPieces(ranges []byteRange, pieceSize int64) []byteRange {
	var out []byteRange
	for _, r := range ranges {
		for s := r.Start; s <= r.End; s += pieceSize {
			end := s + pieceSize - 1
			if end > r.End {
				end = r.End
			}
			out = append(out, byteRange{Start: s, End: end})
		}
	}
	return out
}

// downloadState records completed byte intervals on disk for resume.
type downloadState struct {
	Size      int64       `json:"size"`
	SHA256    string      `json:"sha256,omitempty"`
	Completed []byteRange `json:"completed"`
}

func statePath(target string) string { return target + ".state.json" }

// StatePath exposes the resume-state file path for a download target so
// callers can tell a finished file from a pre-allocated partial one.
func StatePath(target string) string { return statePath(target) }

func loadState(target string, size int64, sha string) []byteRange {
	data, err := os.ReadFile(statePath(target))
	if err != nil {
		return nil
	}
	var st downloadState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil
	}
	if st.Size != size || strings.ToLower(st.SHA256) != strings.ToLower(sha) {
		return nil
	}
	if info, err := os.Stat(target); err != nil || info.Size() != size {
		return nil
	}
	return mergeRanges(st.Completed)
}

// writeState persists state atomically (write temp + rename). Caller holds mu.
func writeState(target string, size int64, sha string, completed []byteRange) {
	st := downloadState{Size: size, SHA256: sha, Completed: mergeRanges(completed)}
	data, err := json.Marshal(st)
	if err != nil {
		return
	}
	tmp := statePath(target) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, statePath(target))
}

// progressReporter throttles callbacks to at most one per interval.
type progressReporter struct {
	mu       sync.Mutex
	lastAt   time.Time
	callback func(int64)
	interval time.Duration
}

func (p *progressReporter) report(downloaded int64, force bool) {
	if p.callback == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if !force && now.Sub(p.lastAt) < p.interval {
		return
	}
	p.lastAt = now
	p.callback(downloaded)
}

// DownloadFile downloads downloadURL to target with parallel offset writes,
// resumable state, optional SHA-256 verification, context cancellation, and a
// throttled progress callback reporting total bytes present on disk.
func DownloadFile(ctx context.Context, downloadURL, target, expectedSha256 string, opts DownloadOptions, onProgress func(int64)) error {
	if downloadURL == "" || target == "" {
		return errors.New("download url and target are required")
	}
	return downloadFromSources(ctx, []string{downloadURL}, target, expectedSha256, opts, onProgress)
}

// DownloadFileMirrors is like DownloadFile but spreads parallel range requests
// across every mirror in urls and fails over per range, so aggregate speed is
// the sum of all healthy mirrors instead of a single endpoint.
func DownloadFileMirrors(ctx context.Context, urls []string, target, expectedSha256 string, opts DownloadOptions, onProgress func(int64)) error {
	var sources []string
	seen := map[string]bool{}
	for _, u := range urls {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		sources = append(sources, u)
	}
	if len(sources) == 0 || target == "" {
		return errors.New("download url and target are required")
	}
	if len(sources) == 1 {
		return DownloadFile(ctx, sources[0], target, expectedSha256, opts, onProgress)
	}
	return downloadFromSources(ctx, sources, target, expectedSha256, opts, onProgress)
}

func downloadFromSources(ctx context.Context, sources []string, target, expectedSha256 string, opts DownloadOptions, onProgress func(int64)) error {
	opts = opts.normalized()

	// Fast path: an already-complete, hash-verified file needs zero network IO.
	if expectedSha256 != "" {
		if info, err := os.Stat(target); err == nil && info.Mode().IsRegular() {
			if verifySHA256(target, expectedSha256) == nil {
				if onProgress != nil {
					onProgress(info.Size())
				}
				return nil
			}
		}
	}

	rep := &progressReporter{lastAt: time.Now().Add(-time.Second), callback: onProgress, interval: 100 * time.Millisecond}
	rep.report(0, true)

	size, ranged, primaryURL, err := probeSources(ctx, sources)
	if err != nil {
		return err
	}

	if !ranged || size <= 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		return downloadSingle(ctx, primaryURL, target, expectedSha256, rep)
	}

	err = downloadParallel(ctx, sources, primaryURL, target, size, expectedSha256, opts, rep)
	if errors.Is(err, errServerIgnoredRange) {
		// Inconsistent server behavior: reset target and state and fall back to
		// a clean single stream so the file can never contain duplicated data.
		_ = os.Remove(target)
		_ = os.Remove(statePath(target))
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		rep.report(0, true)
		return downloadSingle(ctx, primaryURL, target, expectedSha256, rep)
	}
	return err
}

// probeSources probes mirrors in order and returns the size/range capability
// (and the URL that answered). Mirrors that fail are skipped.
func probeSources(ctx context.Context, sources []string) (int64, bool, string, error) {
	var lastErr error
	var fallbackURL string
	var fallbackSize int64
	var fallbackRanged bool
	for _, u := range sources {
		size, ranged, err := probeContext(ctx, u)
		if err != nil {
			lastErr = err
			continue
		}
		if ranged && size > 0 {
			return size, true, u, nil
		}
		if fallbackURL == "" && size > 0 {
			fallbackURL, fallbackSize, fallbackRanged = u, size, ranged
		}
	}
	if fallbackURL != "" {
		return fallbackSize, fallbackRanged, fallbackURL, nil
	}
	if lastErr == nil {
		lastErr = errors.New("download probe failed")
	}
	return -1, false, sources[0], lastErr
}

func downloadSingle(ctx context.Context, downloadURL, target, expectedSha256 string, rep *progressReporter) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return err
	}
	auth(req)
	resp, err := client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			out.Close()
			return err
		}
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				return werr
			}
			written += int64(n)
			rep.report(written, false)
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			out.Close()
			return readErr
		}
	}
	if err := out.Close(); err != nil {
		return err
	}
	rep.report(written, true)
	return finishVerify(target, expectedSha256)
}

func downloadParallel(ctx context.Context, sources []string, primaryURL, target string, size int64, expectedSha256 string, opts DownloadOptions, rep *progressReporter) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	completed := loadState(target, size, expectedSha256)

	f, err := os.OpenFile(target, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	// Windows cannot delete an open file; close before hashing/removal.
	closeFile := func() {
		_ = f.Close()
	}
	defer closeFile()
	if err := f.Truncate(size); err != nil {
		return fmt.Errorf("pre-allocate target: %w", err)
	}

	var initial int64
	for _, r := range completed {
		initial += r.length()
	}
	if initial > size {
		initial = size
		completed = []byteRange{{Start: 0, End: size - 1}}
	}
	var downloaded atomic.Int64
	downloaded.Store(initial)
	rep.report(initial, true)

	pending := missingRanges(size, completed)
	if len(pending) == 0 {
		rep.report(size, true)
		closeFile()
		if err := finishVerify(target, expectedSha256); err != nil {
			return err
		}
		_ = os.Remove(statePath(target))
		return nil
	}
	pieces := splitPieces(pending, opts.PieceSize)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	queue := make(chan byteRange, len(pieces))
	for _, p := range pieces {
		queue <- p
	}
	close(queue)

	var (
		mu        sync.Mutex
		firstErr  error
		doneRange []byteRange
	)
	doneRange = append(doneRange, completed...)

	workerCount := opts.Connections
	if len(pieces) < workerCount {
		workerCount = len(pieces)
	}

	var wg sync.WaitGroup
	var sourceSeq atomic.Int64
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case r, ok := <-queue:
					if !ok {
						return
					}
					err := fetchRange(ctx, sources, &sourceSeq, f, r, &downloaded, rep)
					if err != nil {
						mu.Lock()
						if firstErr == nil {
							firstErr = err
							cancel()
						}
						mu.Unlock()
						return
					}
					mu.Lock()
					doneRange = append(doneRange, r)
					writeState(target, size, expectedSha256, doneRange)
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()

	if firstErr != nil {
		mu.Lock()
		writeState(target, size, expectedSha256, doneRange)
		mu.Unlock()
		return firstErr
	}
	if err := ctx.Err(); err != nil {
		// Context cancelled (pause/uninstall app): persist progress for resume.
		mu.Lock()
		writeState(target, size, expectedSha256, doneRange)
		mu.Unlock()
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	closeFile()
	rep.report(size, true)
	if err := finishVerify(target, expectedSha256); err != nil {
		return err
	}
	_ = os.Remove(statePath(target))
	return nil
}

// fetchRange downloads one byte range, rotating the starting mirror across
// workers and failing over to the next mirror on request errors.
func fetchRange(ctx context.Context, sources []string, sourceSeq *atomic.Int64, f *os.File, r byteRange, downloaded *atomic.Int64, rep *progressReporter) error {
	if len(sources) == 0 {
		return errors.New("no download source")
	}
	base := int(sourceSeq.Add(1) - 1)
	attempts := len(sources) * 2
	if attempts < 2 {
		attempts = 2
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		downloadURL := sources[(base+attempt)%len(sources)]
		written, err := fetchRangeOnce(ctx, downloadURL, f, r, downloaded, rep)
		if err == nil {
			return nil
		}
		if written > 0 {
			downloaded.Add(-written)
		}
		if errors.Is(err, errServerIgnoredRange) {
			// Server ignored Range: abort parallel download (never write part
			// of a full file at a range offset).
			return errServerIgnoredRange
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		lastErr = err
	}
	return lastErr
}

// fetchRangeOnce performs a single Range GET attempt and returns the number of
// bytes written to the destination on failure (so callers can roll back the
// progress counter before retrying).
func fetchRangeOnce(ctx context.Context, downloadURL string, f *os.File, r byteRange, downloaded *atomic.Int64, rep *progressReporter) (int64, error) {
	readCtx, readCancel := context.WithCancel(ctx)
	defer readCancel()
	req, err := http.NewRequestWithContext(readCtx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", r.Start, r.End))
	auth(req)
	resp, err := client().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		return 0, errServerIgnoredRange
	}
	if resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("range request failed: HTTP %d", resp.StatusCode)
	}
	buf := make([]byte, 1<<20)
	var offset = r.Start
	var written int64
	// A stalled mirror must never hang a worker indefinitely: cancel this
	// attempt after 20s without progress so the caller can fail over.
	stall := time.AfterFunc(20*time.Second, readCancel)
	defer stall.Stop()
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			stall.Reset(20 * time.Second)
		}
		if readErr != nil && ctx.Err() == nil && readCtx.Err() != nil && !errors.Is(readErr, io.EOF) {
			return written, fmt.Errorf("range stalled: %w", readErr)
		}
		if n > 0 {
			if offset+int64(n)-1 > r.End {
				n = int(r.End - offset + 1)
			}
			if n > 0 {
				if _, werr := f.WriteAt(buf[:n], offset); werr != nil {
					return written, werr
				}
				offset += int64(n)
				written += int64(n)
				cur := downloaded.Add(int64(n))
				rep.report(cur, false)
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return written, readErr
		}
	}
	if offset-1 != r.End {
		return written, fmt.Errorf("range %d-%d short read: got %d bytes", r.Start, r.End, offset-r.Start)
	}
	return written, nil
}

func finishVerify(target, expectedSha256 string) error {
	if expectedSha256 == "" {
		return nil
	}
	if err := verifySHA256(target, expectedSha256); err != nil {
		// Remove corrupt payload so a retry never reuses poison bytes.
		if rmErr := os.Remove(target); rmErr != nil && !os.IsNotExist(rmErr) {
			return fmt.Errorf("%w; also failed to remove corrupt file: %v", err, rmErr)
		}
		_ = os.Remove(statePath(target))
		return err
	}
	return nil
}

// probe returns the object size and whether the server supports byte ranges.
func probe(downloadURL string) (int64, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return probeContext(ctx, downloadURL)
}

func probeContext(ctx context.Context, downloadURL string) (int64, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, downloadURL, nil)
	if err == nil {
		auth(req)
		resp, err := client().Do(req)
		if err == nil {
			length := resp.ContentLength
			acceptRanges := strings.EqualFold(resp.Header.Get("Accept-Ranges"), "bytes")
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if length >= 0 {
				return length, acceptRanges, nil
			}
		}
	}

	req, err = http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return -1, false, err
	}
	req.Header.Set("Range", "bytes=0-0")
	auth(req)
	resp, err := client().Do(req)
	if err != nil {
		return -1, false, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1))
	if resp.StatusCode == http.StatusPartialContent {
		if total, ok := parseTotal(resp.Header.Get("Content-Range")); ok {
			return total, true, nil
		}
		return -1, true, nil
	}
	if resp.StatusCode == http.StatusOK {
		return resp.ContentLength, false, nil
	}
	return -1, false, fmt.Errorf("probe failed: HTTP %d", resp.StatusCode)
}

func parseTotal(contentRange string) (int64, bool) {
	_, after, ok := strings.Cut(contentRange, "/")
	if !ok {
		return 0, false
	}
	total, err := strconv.ParseInt(strings.TrimSpace(after), 10, 64)
	if err != nil || total < 0 {
		return 0, false
	}
	return total, true
}

// VerifySHA256 checks that the file on disk matches the expected hex digest.
func VerifySHA256(path, want string) error {
	return verifySHA256(path, want)
}

func verifySHA256(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := fmt.Sprintf("%x", h.Sum(nil))
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("sha256 mismatch: got %s, want %s", got, want)
	}
	return nil
}
