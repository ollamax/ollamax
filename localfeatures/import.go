package localfeatures

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ollamax/ollamax/api"
	"github.com/ollamax/ollamax/converter"
	"github.com/ollamax/ollamax/hfhub"
	"github.com/ollamax/ollamax/types/model"
)

const MaxGGUFImportBytes = 64 << 30

var (
	ggufAuthorPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	ggufModelPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
)

// ImportGGUFResponse is the result of registering a local GGUF file.
type ImportGGUFResponse struct {
	Model    string   `json:"model"`
	Digest   string   `json:"digest"`
	Size     int64    `json:"size"`
	Replaced []string `json:"replaced,omitempty"`
}

// ModelExistsError is returned when target name exists and replace is false.
type ModelExistsError struct {
	Model    string
	Existing []string
}

func (e *ModelExistsError) Error() string { return "model_exists" }

// BadImportError marks invalid user input (CLI usage / HTTP 400).
type BadImportError struct{ Msg string }

func (e *BadImportError) Error() string { return e.Msg }

// GGUFClient is the subset of api.Client used to register GGUF files.
type GGUFClient interface {
	List(ctx context.Context) (*api.ListResponse, error)
	Delete(ctx context.Context, req *api.DeleteRequest) error
	HeadBlob(ctx context.Context, digest string) (bool, error)
	CreateBlob(ctx context.Context, digest string, r io.Reader) error
	Create(ctx context.Context, req *api.CreateRequest, fn api.CreateProgressFunc) error
}

// CheckGGUFMagic verifies the 4-byte GGUF header.
func CheckGGUFMagic(path string) error {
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

// HashFile streams path through SHA-256 and returns digest ("sha256:...") and size.
func HashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, MaxGGUFImportBytes+1))
	if err != nil {
		return "", 0, err
	}
	if n > MaxGGUFImportBytes {
		return "", 0, fmt.Errorf("file exceeds %d bytes", int64(MaxGGUFImportBytes))
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), n, nil
}

// NormalizeGGUFImportFields lowercases and validates naming fields.
func NormalizeGGUFImportFields(author, name, tag string) (string, string, string, string, error) {
	author = strings.ToLower(strings.TrimSpace(author))
	name = strings.ToLower(strings.TrimSpace(name))
	tag = strings.ToLower(strings.TrimSpace(tag))
	if tag == "" {
		tag = "latest"
	}
	if !ggufAuthorPattern.MatchString(author) {
		return "", "", "", "", &BadImportError{Msg: fmt.Sprintf("invalid author %q: use lowercase letters, digits, '-' or '_'", author)}
	}
	if !ggufModelPattern.MatchString(name) {
		return "", "", "", "", &BadImportError{Msg: fmt.Sprintf("invalid model name %q: use lowercase letters, digits, '.', '-' or '_'", name)}
	}
	if !ggufModelPattern.MatchString(tag) {
		return "", "", "", "", &BadImportError{Msg: fmt.Sprintf("invalid tag %q: use lowercase letters, digits, '.', '-' or '_'", tag)}
	}
	target := author + "/" + name + ":" + tag
	if !model.ParseName(target).IsValid() {
		return "", "", "", "", &BadImportError{Msg: fmt.Sprintf("invalid model name %q", target)}
	}
	return author, name, tag, target, nil
}

// ImportGGUFFromFile registers an existing local GGUF file as
// <author>/<name>:<tag> through the inference server.
func ImportGGUFFromFile(ctx context.Context, client GGUFClient, path, author, name, tag, license string, replace bool) (ImportGGUFResponse, error) {
	author, name, tag, target, err := NormalizeGGUFImportFields(author, name, tag)
	if err != nil {
		return ImportGGUFResponse{}, err
	}
	_ = author
	_ = name
	_ = tag
	if err := CheckGGUFMagic(path); err != nil {
		return ImportGGUFResponse{}, &BadImportError{Msg: err.Error()}
	}
	digest, size, err := HashFile(path)
	if err != nil {
		return ImportGGUFResponse{}, err
	}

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
		return ImportGGUFResponse{}, &ModelExistsError{Model: target, Existing: existing}
	}
	var replaced []string
	for _, n := range existing {
		if derr := client.Delete(ctx, &api.DeleteRequest{Model: n, Name: n}); derr != nil {
			return ImportGGUFResponse{}, fmt.Errorf("delete existing model %q: %w", n, derr)
		}
		replaced = append(replaced, n)
	}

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

// PathWithinRoot reports whether path resolves inside root.
func PathWithinRoot(path, root string) bool {
	if root == "" {
		return false
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	if eval, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = eval
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	if eval, err := filepath.EvalSymlinks(absPath); err == nil {
		absPath = eval
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ImportLocalGGUF imports a GGUF file by local path. When allowAnyPath is false
// (GUI HTTP boundary), only files inside managed conversion/HF directories are
// accepted. The CLI passes true because the local user explicitly names a path.
func ImportLocalGGUF(ctx context.Context, client GGUFClient, rawPath, author, name, tag, license string, replace, allowAnyPath bool) (ImportGGUFResponse, error) {
	raw := strings.TrimSpace(strings.Trim(rawPath, `"`))
	if raw == "" {
		return ImportGGUFResponse{}, &BadImportError{Msg: "missing file path"}
	}
	if !strings.EqualFold(filepath.Ext(raw), ".gguf") {
		return ImportGGUFResponse{}, &BadImportError{Msg: "only .gguf files can be imported"}
	}
	if !allowAnyPath {
		allowed := PathWithinRoot(raw, ConverterOutputDir()) ||
			PathWithinRoot(raw, HFDownloadsDir()) ||
			PathWithinRoot(raw, converter.ConversionsDir()) ||
			PathWithinRoot(raw, hfhub.DefaultDownloadsDir())
		if !allowed {
			return ImportGGUFResponse{}, &BadImportError{Msg: "只能导入 Ollamax 转换输出或 HF 下载目录中的 GGUF 文件"}
		}
	}
	st, err := os.Stat(raw)
	if err != nil || !st.Mode().IsRegular() {
		return ImportGGUFResponse{}, &BadImportError{Msg: "file not found"}
	}
	return ImportGGUFFromFile(ctx, client, raw, author, name, tag, license, replace)
}

// ImportFromHFJob imports a downloaded file from a completed HF download job.
func ImportFromHFJob(ctx context.Context, client GGUFClient, mgr *hfhub.Manager, jobID, relPath, author, name, tag, license string, replace bool) (ImportGGUFResponse, error) {
	job, ok := mgr.Get(jobID)
	if !ok {
		return ImportGGUFResponse{}, &BadImportError{Msg: "download job not found"}
	}
	if job.Status != hfhub.StatusDone {
		return ImportGGUFResponse{}, fmt.Errorf("download job is not finished")
	}
	if !strings.EqualFold(filepath.Ext(relPath), ".gguf") {
		return ImportGGUFResponse{}, &BadImportError{Msg: "only .gguf files can be imported"}
	}
	clean := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(relPath, `\`, "/")))
	if filepath.IsAbs(clean) || clean == "." || strings.HasPrefix(clean, "..") {
		return ImportGGUFResponse{}, &BadImportError{Msg: "invalid file path"}
	}
	target := filepath.Join(job.DestDir, clean)
	rel, err := filepath.Rel(job.DestDir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ImportGGUFResponse{}, &BadImportError{Msg: "invalid file path"}
	}
	st, err := os.Stat(target)
	if err != nil || !st.Mode().IsRegular() {
		return ImportGGUFResponse{}, &BadImportError{Msg: "downloaded file not found"}
	}
	return ImportGGUFFromFile(ctx, client, target, author, name, tag, license, replace)
}
