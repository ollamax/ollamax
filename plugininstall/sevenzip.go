package plugininstall

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/bodgit/sevenzip"
)

// archiveMagic7z is the 7z signature ("7z\xBC\xAF\x27\x1C").
var archiveMagic7z = []byte{0x37, 0x7A, 0xBC, 0xAF, 0x27, 0x1C}

// unpackArchive detects the archive format from its magic bytes and unpacks it
// into dst with the same defensive rules used for zip bundles.
func unpackArchive(archivePath, dst string, maxTotal, maxFile int64) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	magic := make([]byte, len(archiveMagic7z))
	n, _ := io.ReadFull(f, magic)
	_ = f.Close()
	if n == len(archiveMagic7z) && string(magic) == string(archiveMagic7z) {
		return unpackSevenZip(archivePath, dst, maxTotal, maxFile)
	}
	return unpackZip(archivePath, dst, maxTotal, maxFile)
}

// unpackSevenZip extracts a 7z plugin bundle. It applies the same rules as
// unpackZip: no absolute paths, no ".." segments, no backslashes or drive
// letters, no symlinks or special files, and strict per-file/total budgets.
func unpackSevenZip(archivePath, dst string, maxTotal, maxFile int64) error {
	sz, err := sevenzip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer sz.Close()
	rootAbs, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	var total int64
	for _, f := range sz.File {
		// Reject symlinks and other special modes outright (prevents escape).
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 || (!mode.IsRegular() && !mode.IsDir()) {
			return fmt.Errorf("archive contains unsupported non-regular entry %q", f.Name)
		}
		// Direct .. and leading-slash checks (also recognized by CodeQL's
		// zip-slip taint model) in addition to segment validation.
		if strings.Contains(f.Name, "..") || strings.HasPrefix(f.Name, "/") || strings.HasPrefix(f.Name, `\`) {
			return fmt.Errorf("archive contains unsafe path %q (traversal)", f.Name)
		}
		cleanName := filepath.Clean(filepath.FromSlash(strings.TrimSuffix(f.Name, "/")))
		if !cleanRelPath(strings.ReplaceAll(cleanName, `\`, "/")) || filepath.IsAbs(cleanName) {
			return fmt.Errorf("archive contains unsafe path %q", f.Name)
		}
		target := filepath.Join(rootAbs, cleanName)
		rel, err := filepath.Rel(rootAbs, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("archive contains unsafe path %q: entry escapes destination", f.Name)
		}
		if mode.IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if f.UncompressedSize > uint64(maxFile) {
			return fmt.Errorf("file %q exceeds max size %d", f.Name, maxFile)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
		if err != nil {
			rc.Close()
			return err
		}
		written, copyErr := io.Copy(out, io.LimitReader(rc, maxFile+1))
		rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		total += written
		if total > maxTotal || written > maxFile {
			return fmt.Errorf("archive exceeds extraction size budget")
		}
	}
	return nil
}
