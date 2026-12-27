//go:build windows || darwin

package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// MigrateModelsRequest moves an existing model store to the directory chosen
// in Settings. DeleteSource is only honoured when explicitly requested by the
// user after verifying that every file copied successfully.
type MigrateModelsRequest struct {
	From         string `json:"from"`
	To           string `json:"to"`
	DeleteSource bool   `json:"deleteSource"`
}

type MigrateModelsResponse struct {
	From          string `json:"from"`
	To            string `json:"to"`
	Files         int64  `json:"files"`
	Bytes         int64  `json:"bytes"`
	DeletedSource bool   `json:"deletedSource"`
}

func (s *Server) migrateModels(w http.ResponseWriter, r *http.Request) error {
	var req MigrateModelsRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		return writeHFError(w, http.StatusBadRequest, "invalid request body")
	}
	from := filepath.Clean(strings.TrimSpace(strings.Trim(req.From, `"'`)))
	to := filepath.Clean(strings.TrimSpace(strings.Trim(req.To, `"'`)))
	if !filepath.IsAbs(from) || !filepath.IsAbs(to) {
		return writeHFError(w, http.StatusBadRequest, "源目录与目标目录必须是绝对路径")
	}
	if sameDirPath(from, to) {
		return writeHFError(w, http.StatusBadRequest, "源目录与目标目录相同，无需迁移")
	}
	info, err := os.Stat(from)
	if err != nil || !info.IsDir() {
		return writeHFError(w, http.StatusBadRequest, "源模型目录不存在或不可访问")
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		return writeHFError(w, http.StatusInternalServerError, "无法创建目标目录："+err.Error())
	}

	var files, totalBytes int64
	err = filepath.WalkDir(from, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(from, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return errors.New("unsafe model path")
		}
		target := filepath.Join(to, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		srcInfo, err := d.Info()
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		// Content-addressed blobs and store weights with the same size are
		// already present in the destination.
		if dstInfo, err := os.Stat(target); err == nil && dstInfo.Size() == srcInfo.Size() &&
			(strings.HasPrefix(rel, "blobs"+string(filepath.Separator)) || strings.HasPrefix(rel, "store"+string(filepath.Separator))) {
			files++
			totalBytes += srcInfo.Size()
			return nil
		}
		if err := copyFile(path, target); err != nil {
			return fmt.Errorf("copy %s: %w", rel, err)
		}
		files++
		totalBytes += srcInfo.Size()
		return nil
	})
	if err != nil {
		return writeHFError(w, http.StatusInternalServerError, "迁移失败："+err.Error())
	}

	// Verify every source file is present in the destination with the exact size.
	verifyErr := filepath.WalkDir(from, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		srcInfo, err := d.Info()
		if err != nil {
			return err
		}
		dstInfo, err := os.Stat(filepath.Join(to, rel))
		if err != nil {
			return fmt.Errorf("missing in destination: %s", rel)
		}
		if dstInfo.Size() != srcInfo.Size() {
			return fmt.Errorf("size mismatch in destination: %s", rel)
		}
		return nil
	})
	if verifyErr != nil {
		return writeHFError(w, http.StatusInternalServerError, "迁移校验失败，未删除源目录："+verifyErr.Error())
	}

	deleted := false
	if req.DeleteSource {
		if err := os.RemoveAll(from); err != nil {
			return writeHFError(w, http.StatusInternalServerError, "迁移成功但删除源目录失败："+err.Error())
		}
		deleted = true
	}

	settings, err := s.Store.Settings()
	if err != nil {
		return err
	}
	settings.Models = to
	if err := s.Store.SetSettings(settings); err != nil {
		return err
	}
	s.Restart()

	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(MigrateModelsResponse{
		From:          from,
		To:            to,
		Files:         files,
		Bytes:         totalBytes,
		DeletedSource: deleted,
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	if _, err := io.CopyBuffer(out, in, buf); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
