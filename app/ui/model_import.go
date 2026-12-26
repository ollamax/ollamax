//go:build windows || darwin

package ui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/ollamax/ollamax/api"
	"github.com/ollamax/ollamax/types/model"
)

// maxGGUFImportBytes caps a single imported GGUF file (streamed to a temp
// file, never buffered in memory).
const maxGGUFImportBytes = 64 << 30

var (
	ggufAuthorPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	ggufModelPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
)

// ImportGGUFResponse is returned by POST /api/v1/models/import-gguf and the
// path-based import endpoints.
type ImportGGUFResponse struct {
	Model    string   `json:"model"`
	Digest   string   `json:"digest"`
	Size     int64    `json:"size"`
	Replaced []string `json:"replaced,omitempty"`
}

// errImportModelExists is returned when the target name is already taken and
// replace was not requested; callers translate it to HTTP 409.
type errImportModelExists struct {
	Model    string
	Existing []string
}

func (e *errImportModelExists) Error() string { return "model_exists" }

func writeImportJSON(w http.ResponseWriter, status int, payload map[string]any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(payload)
}

func checkGGUFMagic(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 4)
	if _, err := io.ReadFull(f, buf); err != nil || string(buf) != "GGUF" {
		return errors.New("not a valid GGUF file")
	}
	return nil
}

// hashFile streams path through SHA-256 and returns digest ("sha256:...") and size.
func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxGGUFImportBytes+1))
	if err != nil {
		return "", 0, err
	}
	if n > maxGGUFImportBytes {
		return "", 0, fmt.Errorf("file exceeds %d bytes", int64(maxGGUFImportBytes))
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), n, nil
}

// normalizeGGUFImportFields lowercases and validates the model naming fields.
// It returns the normalized author, name, tag and a target "author/name:tag".
func normalizeGGUFImportFields(author, name, tag string) (string, string, string, string, error) {
	author = strings.ToLower(strings.TrimSpace(author))
	name = strings.ToLower(strings.TrimSpace(name))
	tag = strings.ToLower(strings.TrimSpace(tag))
	if tag == "" {
		tag = "latest"
	}
	if !ggufAuthorPattern.MatchString(author) {
		return "", "", "", "", fmt.Errorf("invalid author %q: use lowercase letters, digits, '-' or '_'", author)
	}
	if !ggufModelPattern.MatchString(name) {
		return "", "", "", "", fmt.Errorf("invalid model name %q: use lowercase letters, digits, '.', '-' or '_'", name)
	}
	if !ggufModelPattern.MatchString(tag) {
		return "", "", "", "", fmt.Errorf("invalid tag %q: use lowercase letters, digits, '.', '-' or '_'", tag)
	}
	target := author + "/" + name + ":" + tag
	if !model.ParseName(target).IsValid() {
		return "", "", "", "", fmt.Errorf("invalid model name %q", target)
	}
	return author, name, tag, target, nil
}

// createGGUFFromFile registers an existing local GGUF file as
// <author>/<name>:<tag>. The blob content is uploaded to the inference server
// unless it already has it. Returns *errImportModelExists when the name is
// taken and replace is false.
func (s *Server) createGGUFFromFile(ctx context.Context, path, author, name, tag, license string, replace bool) (ImportGGUFResponse, error) {
	author, name, tag, target, err := normalizeGGUFImportFields(author, name, tag)
	if err != nil {
		return ImportGGUFResponse{}, &badImportRequestError{msg: err.Error()}
	}
	if err := checkGGUFMagic(path); err != nil {
		return ImportGGUFResponse{}, &badImportRequestError{msg: err.Error()}
	}
	digest, size, err := hashFile(path)
	if err != nil {
		return ImportGGUFResponse{}, err
	}
	client := s.inferenceClient()

	// Refuse silently replacing an existing model; let the UI confirm first.
	list, err := client.List(ctx)
	if err != nil {
		return ImportGGUFResponse{}, fmt.Errorf("list local models: %w", err)
	}
	var existing []string
	seen := map[string]bool{}
	for _, m := range list.Models {
		for _, n := range []string{m.Name, m.Model} {
			if n == "" || seen[n] {
				continue
			}
			if strings.EqualFold(n, target) {
				seen[n] = true
				existing = append(existing, n)
			}
		}
	}
	if len(existing) > 0 && !replace {
		return ImportGGUFResponse{}, &errImportModelExists{Model: target, Existing: existing}
	}
	var replaced []string
	for _, n := range existing {
		if derr := client.Delete(ctx, &api.DeleteRequest{Model: n, Name: n}); derr != nil {
			return ImportGGUFResponse{}, fmt.Errorf("delete existing model %q: %w", n, derr)
		}
		replaced = append(replaced, n)
	}

	// Upload the GGUF blob unless the server already has it.
	exists, err := client.HeadBlob(ctx, digest)
	if err != nil {
		return ImportGGUFResponse{}, fmt.Errorf("check blob: %w", err)
	}
	if !exists {
		f, oerr := os.Open(path)
		if oerr != nil {
			return ImportGGUFResponse{}, oerr
		}
		uerr := client.CreateBlob(ctx, digest, f)
		_ = f.Close()
		if uerr != nil {
			return ImportGGUFResponse{}, fmt.Errorf("upload model blob: %w", uerr)
		}
	}

	createReq := &api.CreateRequest{
		Model: target,
		Files: map[string]string{"model.gguf": digest},
	}
	if lic := strings.TrimSpace(license); lic != "" {
		createReq.License = []string{lic}
	}
	lastStatus := ""
	if err := client.Create(ctx, createReq, func(resp api.ProgressResponse) error {
		if resp.Status != "" {
			lastStatus = resp.Status
		}
		return nil
	}); err != nil {
		return ImportGGUFResponse{}, fmt.Errorf("create model: %w", err)
	}
	if lastStatus != "success" {
		return ImportGGUFResponse{}, fmt.Errorf("create model did not finish successfully (last status: %q)", lastStatus)
	}
	return ImportGGUFResponse{Model: target, Digest: digest, Size: size, Replaced: replaced}, nil
}

// badImportRequestError marks client-side validation failures (HTTP 400).
type badImportRequestError struct{ msg string }

func (e *badImportRequestError) Error() string { return e.msg }

// writeImportError maps import errors to HTTP responses. It returns true when
// the error was fully handled.
func writeImportError(w http.ResponseWriter, err error) (bool, error) {
	var exists *errImportModelExists
	if errors.As(err, &exists) {
		return true, writeImportJSON(w, http.StatusConflict, map[string]any{
			"error":    "model_exists",
			"message":  "a model with this name already exists",
			"model":    exists.Model,
			"existing": exists.Existing,
		})
	}
	var bad *badImportRequestError
	if errors.As(err, &bad) {
		return true, writeImportJSON(w, http.StatusBadRequest, map[string]any{"error": bad.msg})
	}
	return false, nil
}

// importGGUFModel imports a user-supplied .gguf file into the local model
// library as <author>/<name>:<tag>.
//
// Multipart fields: file (required), author, name, tag (default "latest"),
// license (optional), replace ("1" deletes an existing model with the same
// name first).
//
// Returns 409 {"error":"model_exists","model":...,"existing":[...]} when a
// model with the target name already exists and replace is not set, so the UI
// can ask the user whether to delete the old model.
func (s *Server) importGGUFModel(w http.ResponseWriter, r *http.Request) error {
	mr, err := r.MultipartReader()
	if err != nil {
		return fmt.Errorf("expected multipart form upload: %w", err)
	}
	fields := map[string]string{}
	var tmpPath string
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	for {
		part, perr := mr.NextPart()
		if errors.Is(perr, io.EOF) {
			break
		}
		if perr != nil {
			return fmt.Errorf("read upload: %w", perr)
		}
		fieldName := part.FormName()
		if fieldName == "file" {
			tmp, terr := os.CreateTemp("", "ollamax-gguf-*.gguf")
			if terr != nil {
				part.Close()
				return fmt.Errorf("create temp file: %w", terr)
			}
			n, cerr := io.Copy(tmp, io.LimitReader(part, maxGGUFImportBytes+1))
			closeErr := tmp.Close()
			part.Close()
			if cerr != nil {
				_ = os.Remove(tmp.Name())
				return fmt.Errorf("receive file: %w", cerr)
			}
			if closeErr != nil {
				_ = os.Remove(tmp.Name())
				return closeErr
			}
			if n > maxGGUFImportBytes {
				_ = os.Remove(tmp.Name())
				return writeImportJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
					"error": fmt.Sprintf("file exceeds %d bytes", int64(maxGGUFImportBytes)),
				})
			}
			if tmpPath != "" {
				_ = os.Remove(tmpPath)
			}
			tmpPath = tmp.Name()
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(part, 8192))
		part.Close()
		fields[fieldName] = strings.TrimSpace(string(data))
	}
	if tmpPath == "" {
		return writeImportJSON(w, http.StatusBadRequest, map[string]any{"error": "missing file field"})
	}
	replace := fields["replace"] == "1" || strings.EqualFold(fields["replace"], "true")
	resp, err := s.createGGUFFromFile(r.Context(), tmpPath, fields["author"], fields["name"], fields["tag"], fields["license"], replace)
	if err != nil {
		if handled, werr := writeImportError(w, err); handled {
			return werr
		}
		return err
	}
	return writeImportJSON(w, http.StatusOK, map[string]any{
		"model":    resp.Model,
		"digest":   resp.Digest,
		"size":     resp.Size,
		"replaced": resp.Replaced,
	})
}
