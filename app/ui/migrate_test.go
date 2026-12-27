//go:build windows || darwin

package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ollamax/ollamax/app/store"
)

func TestMigrateModelsCopiesAndDeletesSource(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "from")
	to := filepath.Join(root, "to")
	for _, dir := range []string{
		filepath.Join(from, "blobs"),
		filepath.Join(from, "manifests-v2", "ollama.com", "tester", "demo"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	blob := []byte("fake-gguf-weights")
	if err := os.WriteFile(filepath.Join(from, "blobs", "sha256-abc"), blob, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(from, "manifests-v2", "ollama.com", "tester", "demo", "latest"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}

	st := &store.Store{DBPath: filepath.Join(root, "db.sqlite")}
	t.Cleanup(func() { _ = st.Close() })
	restarted := false
	s := &Server{Store: st, Restart: func() { restarted = true }}

	body := `{"from":` + mustJSON(t, from) + `,"to":` + mustJSON(t, to) + `,"deleteSource":true}`
	rec := httptest.NewRecorder()
	if err := s.migrateModels(rec, httptest.NewRequest(http.MethodPost, "/api/v1/models/migrate", strings.NewReader(body))); err != nil {
		t.Fatalf("migrateModels: %v", err)
	}
	var resp MigrateModelsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Files != 2 || !resp.DeletedSource {
		t.Fatalf("unexpected response: %+v", resp)
	}
	got, err := os.ReadFile(filepath.Join(to, "blobs", "sha256-abc"))
	if err != nil || string(got) != string(blob) {
		t.Fatalf("blob not migrated: %q, %v", got, err)
	}
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Fatalf("source directory still exists: %v", err)
	}
	settings, err := st.Settings()
	if err != nil || settings.Models != to {
		t.Fatalf("settings.Models = %q, want %q (err=%v)", settings.Models, to, err)
	}
	if !restarted {
		t.Error("expected inference service restart")
	}
}

func TestMigrateModelsRejectsSameDirectory(t *testing.T) {
	root := t.TempDir()
	st := &store.Store{DBPath: filepath.Join(root, "db.sqlite")}
	t.Cleanup(func() { _ = st.Close() })
	s := &Server{Store: st, Restart: func() {}}
	body := `{"from":` + mustJSON(t, root) + `,"to":` + mustJSON(t, root) + `,"deleteSource":true}`
	rec := httptest.NewRecorder()
	if err := s.migrateModels(rec, httptest.NewRequest(http.MethodPost, "/api/v1/models/migrate", strings.NewReader(body))); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
