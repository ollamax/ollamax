package plugininstall

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/ollamax/ollamax/pluginmarket"
)

func TestSymlinkEntryRejected(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mh := &zip.FileHeader{Name: "ollamax.plugin.json", Method: zip.Store}
	mh.SetMode(0o644)
	w, err := zw.CreateHeader(mh)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(makeManifestJSON("ollamax/demo", "1.0.0")))

	sh := &zip.FileHeader{Name: "bin/evil", Method: zip.Store}
	sh.SetMode(os.ModeSymlink | 0o777)
	sw, err := zw.CreateHeader(sh)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = sw.Write([]byte("/etc/passwd"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	blob := buf.Bytes()
	srv, url := serveBlob(t, blob)
	inst := newTestInstaller(t, srv)

	_, err = inst.Install(context.Background(), "ollamax/demo", pluginmarket.MarketVersion{
		Version: "1.0.0", PublishTimestamp: 1,
		Source: pluginmarket.MarketSource{Type: "https", URL: url, SHA256: sha256Hex(blob)},
	})
	if err == nil {
		t.Fatal("expected symlink entry to be rejected")
	}
}

func TestConcurrentInstallsAreSerialized(t *testing.T) {
	const n = 8
	ids := make([]string, n)
	blobs := make(map[string][]byte, n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("ollamax/p%d", i)
		ids[i] = id
		blobs[id] = buildZip(t, []zipEntry{
			{name: "ollamax.plugin.json", body: makeManifestJSON(id, "0.1.0")},
			{name: "bin/run", body: "ok"},
		})
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/pkg/")
		if b, ok := blobs[id]; ok {
			_, _ = w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	inst, err := New(Config{Root: t.TempDir(), Client: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_, err := inst.Install(context.Background(), id, pluginmarket.MarketVersion{
				Version: "0.1.0", PublishTimestamp: 1,
				Source: pluginmarket.MarketSource{
					Type: "https", URL: srv.URL + "/pkg/" + id, SHA256: sha256Hex(blobs[id]),
				},
			})
			errs <- err
		}(id)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent install failed: %v", err)
		}
	}
	lf, err := inst.List()
	if err != nil || len(lf.Plugins) != n {
		t.Fatalf("expected %d plugins in lock, got %d (%v)", n, len(lf.Plugins), err)
	}
}
