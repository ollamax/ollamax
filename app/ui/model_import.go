//go:build windows || darwin

package ui

import (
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

// ImportGGUFResponse is returned by POST /api/v1/models/import-gguf.
type ImportGGUFResponse struct {
	Model    string   `json:"model"`
	Digest   string   `json:"digest"`
	Size     int64    `json:"size"`
	Replaced []string `json:"replaced,omitempty"`
}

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
	var tmpPath, digest string
	var size int64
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
			h := sha256.New()
			n, cerr := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(part, maxGGUFImportBytes+1))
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
			size = n
			digest = "sha256:" + hex.EncodeToString(h.Sum(nil))
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(part, 8192))
		part.Close()
		fields[fieldName] = strings.TrimSpace(string(data))
	}
	if tmpPath == "" {
		return writeImportJSON(w, http.StatusBadRequest, map[string]any{"error": "missing file field"})
	}
	if err := checkGGUFMagic(tmpPath); err != nil {
		return writeImportJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
	}

	author := strings.ToLower(fields["author"])
	modelName := strings.ToLower(fields["name"])
	tag := strings.ToLower(fields["tag"])
	if tag == "" {
		tag = "latest"
	}
	if !ggufAuthorPattern.MatchString(author) {
		return writeImportJSON(w, http.StatusBadRequest, map[string]any{
			"error": fmt.Sprintf("invalid author %q: use lowercase letters, digits, '-' or '_'", fields["author"]),
		})
	}
	if !ggufModelPattern.MatchString(modelName) {
		return writeImportJSON(w, http.StatusBadRequest, map[string]any{
			"error": fmt.Sprintf("invalid model name %q: use lowercase letters, digits, '.', '-' or '_'", fields["name"]),
		})
	}
	if !ggufModelPattern.MatchString(tag) {
		return writeImportJSON(w, http.StatusBadRequest, map[string]any{
			"error": fmt.Sprintf("invalid tag %q: use lowercase letters, digits, '.', '-' or '_'", fields["tag"]),
		})
	}
	target := author + "/" + modelName + ":" + tag
	if !model.ParseName(target).IsValid() {
		return writeImportJSON(w, http.StatusBadRequest, map[string]any{
			"error": fmt.Sprintf("invalid model name %q", target),
		})
	}
	replace := fields["replace"] == "1" || strings.EqualFold(fields["replace"], "true")

	ctx := r.Context()
	client := s.inferenceClient()

	// Refuse silently replacing an existing model; let the UI confirm first.
	list, err := client.List(ctx)
	if err != nil {
		return fmt.Errorf("list local models: %w", err)
	}
	var existing []string
	seen := map[string]bool{}
	for _, m := range list.Models {
		for _, name := range []string{m.Name, m.Model} {
			if name == "" || seen[name] {
				continue
			}
			if strings.EqualFold(name, target) {
				seen[name] = true
				existing = append(existing, name)
			}
		}
	}
	if len(existing) > 0 && !replace {
		return writeImportJSON(w, http.StatusConflict, map[string]any{
			"error":    "model_exists",
			"message":  "a model with this name already exists",
			"model":    target,
			"existing": existing,
		})
	}
	var replaced []string
	for _, name := range existing {
		if derr := client.Delete(ctx, &api.DeleteRequest{Model: name, Name: name}); derr != nil {
			return fmt.Errorf("delete existing model %q: %w", name, derr)
		}
		replaced = append(replaced, name)
	}

	// Upload the GGUF blob unless the server already has it.
	exists, err := client.HeadBlob(ctx, digest)
	if err != nil {
		return fmt.Errorf("check blob: %w", err)
	}
	if !exists {
		f, oerr := os.Open(tmpPath)
		if oerr != nil {
			return oerr
		}
		uerr := client.CreateBlob(ctx, digest, f)
		_ = f.Close()
		if uerr != nil {
			return fmt.Errorf("upload model blob: %w", uerr)
		}
	}

	createReq := &api.CreateRequest{
		Model: target,
		Files: map[string]string{"model.gguf": digest},
	}
	if lic := fields["license"]; lic != "" {
		createReq.License = []string{lic}
	}
	lastStatus := ""
	if err := client.Create(ctx, createReq, func(resp api.ProgressResponse) error {
		if resp.Status != "" {
			lastStatus = resp.Status
		}
		return nil
	}); err != nil {
		return fmt.Errorf("create model: %w", err)
	}
	if lastStatus != "success" {
		return fmt.Errorf("create model did not finish successfully (last status: %q)", lastStatus)
	}

	return writeImportJSON(w, http.StatusOK, map[string]any{
		"model":    target,
		"digest":   digest,
		"size":     size,
		"replaced": replaced,
	})
}
