//go:build windows || darwin

package ui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/ollamax/ollamax/api"
)

type fakeOllama struct {
	srv *httptest.Server

	mu          sync.Mutex
	models      map[string]bool
	blobs       map[string]bool
	blobUploads int
	creates     []api.CreateRequest
	deletes     []string
}

func newFakeOllama(t *testing.T) *fakeOllama {
	t.Helper()
	f := &fakeOllama{models: map[string]bool{}, blobs: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tags", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		type m struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		}
		out := struct {
			Models []m `json:"models"`
		}{}
		for name := range f.models {
			out.Models = append(out.Models, m{Name: name, Model: name})
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/api/blobs/", func(w http.ResponseWriter, r *http.Request) {
		digest := strings.TrimPrefix(r.URL.Path, "/api/blobs/")
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.Method {
		case http.MethodHead:
			if f.blobs[digest] {
				w.WriteHeader(http.StatusOK)
			} else {
				w.WriteHeader(http.StatusNotFound)
			}
		case http.MethodPost:
			_, _ = io.Copy(io.Discard, r.Body)
			f.blobs[digest] = true
			f.blobUploads++
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/create", func(w http.ResponseWriter, r *http.Request) {
		var req api.CreateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.creates = append(f.creates, req)
		f.models[req.Model] = true
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write([]byte(`{"status":"parsing GGUF"}` + "\n" + `{"status":"success"}` + "\n"))
	})
	mux.HandleFunc("/api/delete", func(w http.ResponseWriter, r *http.Request) {
		var req api.DeleteRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		delete(f.models, req.Model)
		f.deletes = append(f.deletes, req.Model)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func buildImportBody(t *testing.T, fields map[string]string, file []byte, filename string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if file != nil {
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(file); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, mw.FormDataContentType()
}

func postImport(t *testing.T, s *Server, body *bytes.Buffer, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/models/import-gguf", body)
	req.Header.Set("Content-Type", contentType)
	req.AddCookie(&http.Cookie{Name: "token", Value: "test-token"})
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	return rr
}

func TestImportGGUFHappyPathAndReplaceFlow(t *testing.T) {
	fake := newFakeOllama(t)
	t.Setenv("OLLAMAX_HOST", fake.srv.URL)
	s := &Server{Token: "test-token"}

	gguf := append([]byte("GGUF"), bytes.Repeat([]byte{7}, 128)...)
	sum := sha256.Sum256(gguf)
	wantDigest := "sha256:" + hex.EncodeToString(sum[:])

	body, ct := buildImportBody(t, map[string]string{
		"author": "MyAuthor",
		"name":   "MyModel",
		"tag":    "Q4_K_M",
	}, gguf, "mymodel-q4_k_m.gguf")
	rr := postImport(t, s, body, ct)
	if rr.Code != http.StatusOK {
		t.Fatalf("import = %d: %s", rr.Code, rr.Body.String())
	}
	var resp ImportGGUFResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	wantName := "myauthor/mymodel:q4_k_m"
	if resp.Model != wantName || resp.Digest != wantDigest || resp.Size != int64(len(gguf)) {
		t.Fatalf("unexpected response: %+v", resp)
	}

	fake.mu.Lock()
	if len(fake.creates) != 1 {
		t.Fatalf("create calls = %d, want 1", len(fake.creates))
	}
	created := fake.creates[0]
	uploaded := fake.blobUploads
	fake.mu.Unlock()
	if created.Model != wantName {
		t.Fatalf("create model = %q, want %q", created.Model, wantName)
	}
	if created.Files["model.gguf"] != wantDigest {
		t.Fatalf("create files = %+v, want model.gguf -> %s", created.Files, wantDigest)
	}
	if uploaded != 1 {
		t.Fatalf("blob uploads = %d, want 1", uploaded)
	}

	// Importing the same name again must not silently overwrite.
	body2, ct2 := buildImportBody(t, map[string]string{
		"author": "myauthor", "name": "mymodel", "tag": "q4_k_m",
	}, gguf, "mymodel-q4_k_m.gguf")
	rr = postImport(t, s, body2, ct2)
	if rr.Code != http.StatusConflict {
		t.Fatalf("conflict import = %d, want 409: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "model_exists") || !strings.Contains(rr.Body.String(), wantName) {
		t.Fatalf("unexpected conflict body: %s", rr.Body.String())
	}
	fake.mu.Lock()
	if len(fake.creates) != 1 || len(fake.deletes) != 0 {
		t.Fatalf("conflict must not create/delete: creates=%d deletes=%v", len(fake.creates), fake.deletes)
	}
	fake.mu.Unlock()

	// replace=1 deletes the old model first, then creates the new one.
	body3, ct3 := buildImportBody(t, map[string]string{
		"author": "myauthor", "name": "mymodel", "tag": "q4_k_m", "replace": "1",
	}, gguf, "mymodel-q4_k_m.gguf")
	rr = postImport(t, s, body3, ct3)
	if rr.Code != http.StatusOK {
		t.Fatalf("replace import = %d: %s", rr.Code, rr.Body.String())
	}
	var replacedResp ImportGGUFResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &replacedResp); err != nil {
		t.Fatal(err)
	}
	if len(replacedResp.Replaced) != 1 || replacedResp.Replaced[0] != wantName {
		t.Fatalf("replaced = %v, want [%s]", replacedResp.Replaced, wantName)
	}
	fake.mu.Lock()
	var deletes []string
	deletes = append(deletes, fake.deletes...)
	creates := len(fake.creates)
	blobUploads := fake.blobUploads
	fake.mu.Unlock()
	if len(deletes) != 1 || deletes[0] != wantName {
		t.Fatalf("deletes = %v, want [%s]", deletes, wantName)
	}
	if creates != 2 {
		t.Fatalf("creates = %d, want 2", creates)
	}
	// The blob already exists on the second import: no re-upload.
	if blobUploads != 1 {
		t.Fatalf("blob uploads after replace = %d, want 1 (blob reused)", blobUploads)
	}
}

func TestImportGGUFRejectsInvalidInput(t *testing.T) {
	fake := newFakeOllama(t)
	t.Setenv("OLLAMAX_HOST", fake.srv.URL)
	s := &Server{Token: "test-token"}

	// Not a GGUF file.
	body, ct := buildImportBody(t, map[string]string{"author": "a", "name": "b", "tag": "latest"}, []byte("not a gguf file"), "bad.gguf")
	rr := postImport(t, s, body, ct)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "GGUF") {
		t.Fatalf("bad magic = %d: %s", rr.Code, rr.Body.String())
	}

	gguf := append([]byte("GGUF"), 1, 2, 3)
	// Invalid author (uppercase / spaces are normalized or rejected).
	body, ct = buildImportBody(t, map[string]string{"author": "bad author!", "name": "m", "tag": "latest"}, gguf, "x.gguf")
	rr = postImport(t, s, body, ct)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "invalid author") {
		t.Fatalf("bad author = %d: %s", rr.Code, rr.Body.String())
	}
	// Invalid model name.
	body, ct = buildImportBody(t, map[string]string{"author": "ok", "name": "bad/name", "tag": "latest"}, gguf, "x.gguf")
	rr = postImport(t, s, body, ct)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "invalid model name") {
		t.Fatalf("bad name = %d: %s", rr.Code, rr.Body.String())
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.creates) != 0 {
		t.Fatalf("invalid inputs must not create models: %+v", fake.creates)
	}
}
