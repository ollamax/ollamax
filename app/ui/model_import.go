//go:build windows || darwin

package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/ollamax/ollamax/localfeatures"
)

const maxGGUFImportBytes = localfeatures.MaxGGUFImportBytes

// ImportGGUFResponse is shared with the CLI/localfeatures implementation.
type ImportGGUFResponse = localfeatures.ImportGGUFResponse

type errImportModelExists struct {
	Model    string
	Existing []string
}

func (e *errImportModelExists) Error() string { return "model_exists" }

type badImportRequestError struct{ msg string }

func (e *badImportRequestError) Error() string { return e.msg }

func writeImportJSON(w http.ResponseWriter, status int, payload map[string]any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(payload)
}

func translateImportErr(err error) error {
	if err == nil {
		return nil
	}
	var exists *localfeatures.ModelExistsError
	if errors.As(err, &exists) {
		return &errImportModelExists{Model: exists.Model, Existing: exists.Existing}
	}
	var bad *localfeatures.BadImportError
	if errors.As(err, &bad) {
		return &badImportRequestError{msg: bad.Msg}
	}
	return err
}

// createGGUFFromFile delegates to the shared localfeatures implementation used
// by the CLI.
func (s *Server) createGGUFFromFile(ctx context.Context, path, author, name, tag, license string, replace bool) (ImportGGUFResponse, error) {
	resp, err := localfeatures.ImportGGUFFromFile(ctx, s.inferenceClient(), path, author, name, tag, license, replace)
	return resp, translateImportErr(err)
}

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

// importGGUFModel imports a user-supplied .gguf file (multipart upload) into
// the local model library as <author>/<name>:<tag>.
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
				_ = os.Remove(tmp.Name())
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
