package transfer

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

// failWriter fails after accepting a limited number of bytes, simulating a
// disk-full / I/O error mid-download.
type failWriter struct {
	allow   int
	written int
}

func (w *failWriter) Write(p []byte) (int, error) {
	if w.written >= w.allow {
		return 0, errors.New("simulated disk full")
	}
	n := len(p)
	if w.written+n > w.allow {
		n = w.allow - w.written
	}
	w.written += n
	if n < len(p) {
		return n, errors.New("simulated disk full")
	}
	return n, nil
}

type countingHash struct{ n int }

func (h *countingHash) Write(p []byte) (int, error) { h.n += len(p); return len(p), nil }

func TestCopyReportsDiskWriteError(t *testing.T) {
	d := &downloader{}
	src := strings.NewReader(strings.Repeat("x", 256*1024))
	dst := &failWriter{allow: 32 * 1024}
	h := &countingHash{}
	cancel := func(error) {}

	n, err := d.copy(context.Background(), cancel, dst, src, h)
	if err == nil {
		t.Fatal("copy should fail on disk write error")
	}
	if !errors.Is(err, errDiskWrite) {
		t.Fatalf("error = %v, want errDiskWrite", err)
	}
	if n < 0 {
		t.Fatalf("negative byte count %d", n)
	}
}

func TestCopyCountsOnlyWrittenBytes(t *testing.T) {
	d := &downloader{}
	src := strings.NewReader(strings.Repeat("y", 10*1024))
	dst := &failWriter{allow: 4 * 1024}
	h := &countingHash{}
	cancel := func(error) {}

	n, err := d.copy(context.Background(), cancel, dst, src, h)
	if err == nil {
		t.Fatal("expected short-write failure")
	}
	if n != int64(dst.allow) {
		t.Fatalf("counted %d bytes, want only %d actually written", n, dst.allow)
	}
	if h.n != dst.allow {
		t.Fatalf("hashed %d bytes, want %d (must not hash unwritten bytes)", h.n, dst.allow)
	}
}

func TestCopySuccess(t *testing.T) {
	d := &downloader{}
	payload := strings.Repeat("z", 100*1024)
	src := strings.NewReader(payload)
	var dst strings.Builder
	h := &countingHash{}
	cancel := func(error) {}

	n, err := d.copy(context.Background(), cancel, &dst, src, h)
	if err != nil {
		t.Fatalf("copy: %v", err)
	}
	if n != int64(len(payload)) || dst.Len() != len(payload) {
		t.Fatalf("n=%d written=%d want=%d", n, dst.Len(), len(payload))
	}
	if h.n != len(payload) {
		t.Fatalf("hashed %d want %d", h.n, len(payload))
	}
	_ = io.EOF
}
