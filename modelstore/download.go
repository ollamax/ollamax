package modelstore

// Resumable, multi-connection downloader for ModelScope GGUF files.
//
// Design:
//   - A file is split into N byte ranges; each range has its own .part.N file
//     and goroutine. Completed ranges are skipped on restart (resume).
//   - Each range request uses HTTP Range. If the server ignores Range (200
//     instead of 206), that worker falls back to a plain full download.
//   - After all workers finish, the parts are concatenated into the final
//     target and the parts are removed.
//   - Progress is reported through an atomic counter shared with the job.

import (
	"crypto/sha256"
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
)

const (
	// defaultConnections balances throughput against ModelScope rate limits.
	defaultConnections = 8
	minChunkSize       = 8 << 20 // 8 MiB: below this, use a single connection
	maxConnections     = 16
)

// chunk is one byte range assigned to a worker.
type chunk struct {
	index int
	start int64 // inclusive
	end   int64 // inclusive
}

// planChunks divides [0, size) into at most conn chunks. Returns a single
// chunk for small or unknown sizes so we never issue pointless requests.
func planChunks(size int64, conn int) []chunk {
	if conn < 1 {
		conn = defaultConnections
	}
	if conn > maxConnections {
		conn = maxConnections
	}
	if size <= 0 {
		return []chunk{{index: 0, start: 0, end: -1}} // unknown size
	}
	if size <= minChunkSize || conn == 1 {
		return []chunk{{index: 0, start: 0, end: size - 1}}
	}
	n := conn
	if want := (size + minChunkSize - 1) / minChunkSize; want < int64(n) {
		n = int(want)
	}
	if n < 1 {
		n = 1
	}
	base := size / int64(n)
	rem := size % int64(n)
	out := make([]chunk, 0, n)
	var start int64
	for i := 0; i < n; i++ {
		length := base
		if i < int(rem) {
			length++
		}
		end := start + length - 1
		out = append(out, chunk{index: i, start: start, end: end})
		start = end + 1
	}
	return out
}

// downloadFile downloads url to target with resume + parallel connections.
// downloaded is an atomic progress counter; expectedSha256, when non-empty,
// is verified against the assembled file.
func downloadFile(downloadURL, target, expectedSha256 string, downloaded *atomic.Int64) error {
	partsDir := target + ".parts"
	if err := os.MkdirAll(partsDir, 0o755); err != nil {
		return err
	}

	// Resolve total size via HEAD; fall back to a Range:0-0 GET if HEAD is
	// rejected. A -1 size means streaming single-connection mode.
	size, ranged, err := probe(downloadURL)
	if err != nil {
		return err
	}

	chunks := planChunks(size, defaultConnections)
	if !ranged {
		chunks = []chunk{{index: 0, start: 0, end: -1}}
	}

	var wg sync.WaitGroup
	errs := make([]error, len(chunks))
	for _, c := range chunks {
		wg.Add(1)
		go func(c chunk) {
			defer wg.Done()
			errs[c.index] = downloadChunk(downloadURL, partsDir, c, downloaded)
		}(c)
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return e
		}
	}

	if err := assemble(partsDir, target, chunks); err != nil {
		return err
	}
	if expectedSha256 != "" {
		if err := verifySHA256(target, expectedSha256); err != nil {
			return err
		}
	}
	return os.RemoveAll(partsDir)
}

// probe returns the object size and whether the server supports byte ranges.
func probe(downloadURL string) (int64, bool, error) {
	req, err := http.NewRequest(http.MethodHead, downloadURL, nil)
	if err == nil {
		auth(req)
		resp, err := client().Do(req)
		if err == nil {
			length := resp.ContentLength
			acceptRanges := strings.EqualFold(resp.Header.Get("Accept-Ranges"), "bytes")
			resp.Body.Close()
			if length >= 0 {
				return length, acceptRanges, nil
			}
		}
	}

	// Some endpoints reject HEAD. Probe with a 1-byte range instead.
	req, err = http.NewRequest(http.MethodGet, downloadURL, nil)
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
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1))
	if resp.StatusCode == http.StatusPartialContent {
		// Content-Range: bytes 0-0/TOTAL
		if total, ok := parseTotal(resp.Header.Get("Content-Range")); ok {
			return total, true, nil
		}
		return -1, true, nil
	}
	// Server ignored Range: size unknown, single stream.
	if resp.StatusCode == http.StatusOK {
		return -1, false, nil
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

// downloadChunk fetches one range to .part.N, resuming from an existing file.
func downloadChunk(downloadURL, partsDir string, c chunk, downloaded *atomic.Int64) error {
	partPath := filepath.Join(partsDir, "part."+strconv.Itoa(c.index))
	var resume int64
	if st, err := os.Stat(partPath); err == nil {
		resume = st.Size()
		if c.end >= 0 && resume > c.end-c.start+1 {
			resume = c.end - c.start + 1 // clamp stale oversized part
		}
	}

	req, err := http.NewRequest(http.MethodGet, downloadURL, nil)
	if err != nil {
		return err
	}
	auth(req)
	ranged := c.end >= 0
	if ranged {
		start := c.start + resume
		if start <= c.end {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, c.end))
		}
	}
	resp, err := client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// If we asked for a range but got 200, the server ignored it: restart the
	// whole chunk from zero (resume bytes in the existing file are unusable).
	if ranged && resp.StatusCode == http.StatusOK {
		resume = 0
	} else if ranged && resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("range request failed: HTTP %d", resp.StatusCode)
	} else if !ranged && resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}

	flags := os.O_CREATE | os.O_WRONLY
	if resume == 0 {
		flags |= os.O_TRUNC
	}
	out, err := os.OpenFile(partPath, flags, 0o644)
	if err != nil {
		return err
	}
	if resume > 0 {
		if _, err := out.Seek(0, io.SeekEnd); err != nil {
			out.Close()
			return err
		}
	}
	buf := make([]byte, 1<<20)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				out.Close()
				return err
			}
			downloaded.Add(int64(n))
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			out.Close()
			return readErr
		}
	}
	return out.Close()
}

// assemble concatenates part files in chunk order into target.
func assemble(partsDir, target string, chunks []chunk) error {
	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	for _, c := range chunks {
		partPath := filepath.Join(partsDir, "part."+strconv.Itoa(c.index))
		in, err := os.Open(partPath)
		if err != nil {
			out.Close()
			return err
		}
		if _, err := io.CopyBuffer(out, in, buf); err != nil {
			in.Close()
			out.Close()
			return err
		}
		in.Close()
	}
	return out.Close()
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

// sortedChunkIndexes is used by tests and diagnostics.
func sortedChunkIndexes(chunks []chunk) []int {
	out := make([]int, 0, len(chunks))
	for _, c := range chunks {
		out = append(out, c.index)
	}
	sort.Ints(out)
	return out
}
