package hfhub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	maxTreePages    = 40
	maxTreeResponse = 8 << 20 // 8 MiB per page
)

type treeLink struct {
	Next struct {
		URL string `json:"url"`
	} `json:"next"`
}

type treeEntry struct {
	Type string `json:"type"`
	OID  string `json:"oid"`
	Size int64  `json:"size"`
	Path string `json:"path"`
	LFS  *struct {
		OID         string `json:"oid"`
		Size        int64  `json:"size"`
		PointerSize int64  `json:"pointerSize"`
	} `json:"lfs"`
}

// ListFiles returns every file of repo on the given mirror. Results are cached
// briefly so clicking "开始下载" right after resolving a link does not repeat a
// possibly slow mirror API round-trip.
type fileCacheEntry struct {
	at    time.Time
	files []File
}

const fileCacheTTL = 2 * time.Minute

var (
	fileCacheMu sync.Mutex
	fileCache   = map[string]fileCacheEntry{}
)

func ListFiles(ctx context.Context, baseURL string, repo Repo, rev string) ([]File, error) {
	if strings.TrimSpace(rev) == "" {
		rev = repo.RevisionOrMain()
	}
	key := strings.TrimRight(baseURL, "/") + "|" + repo.FullName() + "|" + rev
	fileCacheMu.Lock()
	if entry, ok := fileCache[key]; ok && time.Since(entry.at) < fileCacheTTL {
		files := append([]File(nil), entry.files...)
		fileCacheMu.Unlock()
		return files, nil
	}
	fileCacheMu.Unlock()

	files, err := listFilesWithClient(ctx, baseURL, repo, rev)
	if err == nil {
		fileCacheMu.Lock()
		fileCache[key] = fileCacheEntry{at: time.Now(), files: append([]File(nil), files...)}
		fileCacheMu.Unlock()
	}
	return files, err
}

func listFilesWithClient(ctx context.Context, baseURL string, repo Repo, rev string) ([]File, error) {
	if strings.TrimSpace(rev) == "" {
		rev = repo.RevisionOrMain()
	}
	base := strings.TrimRight(baseURL, "/")
	next := base + "/api/models/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Name) +
		"/tree/" + url.PathEscape(rev) + "?recursive=true"

	seen := map[string]bool{}
	var files []File
	for page := 0; page < maxTreePages && next != ""; page++ {
		req, err := newRequest(ctx, http.MethodGet, next)
		if err != nil {
			return nil, err
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("list repository files: %w", err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxTreeResponse))
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read repository tree: %w", readErr)
		}
		if resp.StatusCode != http.StatusOK {
			if resp.StatusCode == http.StatusNotFound {
				return nil, fmt.Errorf("仓库不存在或无权访问（HTTP 404）")
			}
			return nil, fmt.Errorf("仓库文件列表请求失败（HTTP %d）", resp.StatusCode)
		}
		var entries []treeEntry
		if err := json.Unmarshal(body, &entries); err != nil {
			return nil, fmt.Errorf("解析仓库文件列表失败: %w", err)
		}
		for _, entry := range entries {
			if entry.Type != "file" || entry.Path == "" {
				continue
			}
			if seen[entry.Path] {
				continue
			}
			seen[entry.Path] = true
			f := File{Path: entry.Path, Size: entry.Size}
			if entry.LFS != nil {
				f.LFS = true
				if entry.LFS.Size > 0 {
					f.Size = entry.LFS.Size
				}
				if sha256Pattern.MatchString(strings.ToLower(entry.LFS.OID)) {
					f.SHA256 = strings.ToLower(entry.LFS.OID)
				}
			}
			files = append(files, f)
		}
		next = nextPageURL(base, resp.Header.Get("Link"))
	}
	return files, nil
}

// nextPageURL extracts rel="next" from an RFC 5988 Link header and resolves
// it against the mirror base URL.
func nextPageURL(base, linkHeader string) string {
	if strings.TrimSpace(linkHeader) == "" {
		return ""
	}
	for _, part := range strings.Split(linkHeader, ",") {
		sections := strings.Split(part, ";")
		if len(sections) < 2 {
			continue
		}
		target := strings.TrimSpace(sections[0])
		if !strings.HasPrefix(target, "<") || !strings.HasSuffix(target, ">") {
			continue
		}
		isNext := false
		for _, attr := range sections[1:] {
			if strings.TrimSpace(attr) == `rel="next"` {
				isNext = true
				break
			}
		}
		if !isNext {
			continue
		}
		target = strings.TrimSuffix(strings.TrimPrefix(target, "<"), ">")
		baseURL, err := url.Parse(base)
		if err != nil {
			return target
		}
		rel, err := url.Parse(target)
		if err != nil {
			return ""
		}
		return baseURL.ResolveReference(rel).String()
	}
	return ""
}

// SelectFiles filters files by the requested relative paths. Empty requested
// selects everything; unknown paths produce an error listing the first miss.
func SelectFiles(all []File, requested []string) ([]File, error) {
	if len(requested) == 0 {
		out := make([]File, len(all))
		copy(out, all)
		return out, nil
	}
	byPath := make(map[string]File, len(all))
	for _, f := range all {
		byPath[f.Path] = f
	}
	var out []File
	seen := map[string]bool{}
	for _, path := range requested {
		path = strings.TrimPrefix(strings.TrimSpace(strings.ReplaceAll(path, "\\", "/")), "/")
		if path == "" || seen[path] {
			continue
		}
		f, ok := byPath[path]
		if !ok {
			return nil, fmt.Errorf("仓库中不存在文件 %q", path)
		}
		seen[path] = true
		out = append(out, f)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("未选择任何文件")
	}
	return out, nil
}

// GGUFPaths returns the paths of files that look like GGUF models.
func GGUFPaths(files []File) []string {
	var out []string
	for _, f := range files {
		if strings.EqualFold(pathExt(f.Path), ".gguf") {
			out = append(out, f.Path)
		}
	}
	return out
}

func pathExt(path string) string {
	base := path
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	if i := strings.LastIndex(base, "."); i >= 0 {
		return base[i:]
	}
	return ""
}
