package localfeatures

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ValidationError marks bad request parameters (HTTP 400 in GUI, usage error
// in CLI).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// MigrateModelsResult reports model-store migration statistics.
type MigrateModelsResult struct {
	From          string `json:"from"`
	To            string `json:"to"`
	Files         int64  `json:"files"`
	Bytes         int64  `json:"bytes"`
	DeletedSource bool   `json:"deletedSource"`
}

// MigrateModels copies all model files from one model store directory to
// another, verifies every copied file size, deletes the source directory only
// when deleteSource is explicitly true, and returns statistics. It does not
// modify persistent settings or restart daemons — callers own those steps.
func MigrateModels(fromRaw, toRaw string, deleteSource bool) (MigrateModelsResult, error) {
	from := filepath.Clean(strings.TrimSpace(strings.Trim(fromRaw, `"'`)))
	to := filepath.Clean(strings.TrimSpace(strings.Trim(toRaw, `"'`)))
	if !filepath.IsAbs(from) || !filepath.IsAbs(to) {
		return MigrateModelsResult{}, &ValidationError{Msg: "源目录与目标目录必须是绝对路径"}
	}
	if SameDirPath(from, to) {
		return MigrateModelsResult{}, &ValidationError{Msg: "源目录与目标目录相同，无需迁移"}
	}
	info, err := os.Stat(from)
	if err != nil || !info.IsDir() {
		return MigrateModelsResult{}, &ValidationError{Msg: "源模型目录不存在或不可访问"}
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		return MigrateModelsResult{}, fmt.Errorf("无法创建目标目录：%w", err)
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
		if dstInfo, err := os.Stat(target); err == nil && dstInfo.Size() == srcInfo.Size() &&
			(strings.HasPrefix(rel, "blobs"+string(filepath.Separator)) || strings.HasPrefix(rel, "store"+string(filepath.Separator))) {
			files++
			totalBytes += srcInfo.Size()
			return nil
		}
		if err := copyModelFile(path, target); err != nil {
			return fmt.Errorf("copy %s: %w", rel, err)
		}
		files++
		totalBytes += srcInfo.Size()
		return nil
	})
	if err != nil {
		return MigrateModelsResult{}, fmt.Errorf("迁移失败：%w", err)
	}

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
		return MigrateModelsResult{}, fmt.Errorf("迁移校验失败，未删除源目录：%w", verifyErr)
	}

	deleted := false
	if deleteSource {
		if err := os.RemoveAll(from); err != nil {
			return MigrateModelsResult{}, fmt.Errorf("迁移成功但删除源目录失败：%w", err)
		}
		deleted = true
	}

	return MigrateModelsResult{
		From:          from,
		To:            to,
		Files:         files,
		Bytes:         totalBytes,
		DeletedSource: deleted,
	}, nil
}

func copyModelFile(src, dst string) error {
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
