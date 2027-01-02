package localfeatures

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ollamax/ollamax/api"
)

type fakeGGUFClient struct {
	models  map[string]bool
	blobs   map[string]bool
	deleted []string
	created []string
}

func (f *fakeGGUFClient) List(context.Context) (*api.ListResponse, error) {
	out := &api.ListResponse{}
	for name := range f.models {
		out.Models = append(out.Models, api.ListModelResponse{Name: name, Model: name})
	}
	return out, nil
}

func (f *fakeGGUFClient) Delete(_ context.Context, req *api.DeleteRequest) error {
	delete(f.models, req.Model)
	f.deleted = append(f.deleted, req.Model)
	return nil
}

func (f *fakeGGUFClient) HeadBlob(_ context.Context, digest string) (bool, error) {
	return f.blobs[digest], nil
}

func (f *fakeGGUFClient) CreateBlob(_ context.Context, digest string, _ io.Reader) error {
	f.blobs[digest] = true
	return nil
}

func (f *fakeGGUFClient) Create(_ context.Context, req *api.CreateRequest, fn api.CreateProgressFunc) error {
	f.models[req.Model] = true
	f.created = append(f.created, req.Model)
	return fn(api.ProgressResponse{Status: "success"})
}

func TestImportGGUFFromFile(t *testing.T) {
	ctx := context.Background()
	fc := &fakeGGUFClient{models: map[string]bool{}, blobs: map[string]bool{}}
	dir := t.TempDir()
	ggufPath := filepath.Join(dir, "model.gguf")
	os.WriteFile(ggufPath, append([]byte("GGUF"), make([]byte, 64)...), 0o644)

	res, err := ImportGGUFFromFile(ctx, fc, ggufPath, "  AuthorX ", "My-Model", "", "MIT", false)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.Model != "authorx/my-model:latest" {
		t.Fatalf("model = %q", res.Model)
	}
	if len(fc.created) != 1 || len(fc.blobs) != 1 {
		t.Fatalf("expected blob upload and create, got %+v", fc)
	}

	// Existing model without replace -> ModelExistsError.
	_, err = ImportGGUFFromFile(ctx, fc, ggufPath, "authorx", "my-model", "latest", "", false)
	var existsErr *ModelExistsError
	if !errors.As(err, &existsErr) {
		t.Fatalf("expected ModelExistsError, got %v", err)
	}

	// With replace -> deletes existing and creates again.
	res, err = ImportGGUFFromFile(ctx, fc, ggufPath, "authorx", "my-model", "latest", "", true)
	if err != nil || len(res.Replaced) == 0 || len(fc.deleted) == 0 {
		t.Fatalf("expected replace to delete old model, got %+v err=%v", res, err)
	}

	// Bad GGUF magic rejected.
	bad := filepath.Join(dir, "bad.gguf")
	os.WriteFile(bad, []byte("NOPE"), 0o644)
	if _, err := ImportGGUFFromFile(ctx, fc, bad, "a", "b", "", "", false); err == nil {
		t.Fatal("expected bad magic rejection")
	}
}

func TestPathWithinRoot(t *testing.T) {
	root := t.TempDir()
	if !PathWithinRoot(filepath.Join(root, "sub", "m.gguf"), root) {
		t.Fatal("child inside root should be allowed")
	}
	if PathWithinRoot(root+"-sibling/m.gguf", root) {
		t.Fatal("sibling with prefix must be rejected")
	}
	if PathWithinRoot(filepath.Join(root, "..", "escape.gguf"), root) {
		t.Fatal("parent escape must be rejected")
	}
}

func TestUpdatePathSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	custom := t.TempDir()

	p, err := UpdatePathSettings(&custom, nil)
	if err != nil || p.HFDownloadsDir != custom {
		t.Fatalf("update paths: %+v %v", p, err)
	}
	v := BuildPathsView("/models/test")
	if v.HFDownloadsDir != custom || v.DefaultHFDownloadsDir == "" {
		t.Fatalf("paths view: %+v", v)
	}
	rel := "not-absolute"
	if _, err := UpdatePathSettings(&rel, nil); err == nil {
		t.Fatal("relative path must be rejected")
	}
	empty := ""
	p, err = UpdatePathSettings(&empty, nil)
	if err != nil || p.HFDownloadsDir != "" {
		t.Fatalf("reset to default failed: %+v %v", p, err)
	}
}

func TestMigrateModelsCore(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "src")
	to := filepath.Join(root, "dst")
	os.MkdirAll(filepath.Join(from, "blobs"), 0o755)
	os.MkdirAll(filepath.Join(from, "manifests-v2"), 0o755)
	os.WriteFile(filepath.Join(from, "blobs", "b1"), []byte("0123456789"), 0o644)
	os.WriteFile(filepath.Join(from, "manifests-v2", "m1"), []byte("{}"), 0o644)

	res, err := MigrateModels(from, to, false)
	if err != nil || res.Files != 2 || res.DeletedSource {
		t.Fatalf("copy-only migrate: %+v %v", res, err)
	}
	if _, err := os.Stat(from); err != nil {
		t.Fatalf("source must still exist when deleteSource=false")
	}

	res, err = MigrateModels(from, to, true)
	if err != nil || !res.DeletedSource {
		t.Fatalf("delete-source migrate: %+v %v", res, err)
	}
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Fatalf("source should be removed")
	}

	if _, err := MigrateModels(to, to, false); err == nil {
		t.Fatal("same dir must return error")
	}
}
