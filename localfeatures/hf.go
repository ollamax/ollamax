package localfeatures

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ollamax/ollamax/hfhub"
)

// ResolveHFMirrors returns the healthy mirrors ordered best-first. An explicit
// mirror id is placed first but other healthy mirrors stay in the list so large
// downloads can spread ranges across all of them.
func ResolveHFMirrors(ctx context.Context, mirrorID string, repo hfhub.Repo) ([]hfhub.Mirror, error) {
	var pinned *hfhub.Mirror
	if strings.TrimSpace(mirrorID) != "" {
		m, ok := hfhub.MirrorByID(mirrorID)
		if !ok {
			return nil, &BadImportError{Msg: fmt.Sprintf("unknown mirror %q", mirrorID)}
		}
		pinned = &m
	}
	healthy := hfhub.RankMirrors(hfhub.ProbeAllCached(ctx, repo))
	if len(healthy) == 0 {
		if pinned != nil {
			return []hfhub.Mirror{*pinned}, nil
		}
		return nil, errors.New("所有镜像均无法访问该仓库，请检查链接或网络")
	}
	if pinned == nil {
		return healthy, nil
	}
	out := []hfhub.Mirror{*pinned}
	for _, m := range healthy {
		if m.BaseURL != pinned.BaseURL {
			out = append(out, m)
		}
	}
	return out, nil
}

// HFFilesResult is the repository file listing for a mirror.
type HFFilesResult struct {
	Repo       string       `json:"repo"`
	Revision   string       `json:"revision"`
	RepoURL    string       `json:"repoUrl"`
	Mirror     hfhub.Mirror `json:"mirror"`
	Files      []hfhub.File `json:"files"`
	TotalSize  int64        `json:"totalSize"`
	GGUFFiles  []string     `json:"ggufFiles"`
	SourceLink string       `json:"sourceLink"`
}

// ListHFFiles lists repository files through the chosen (or best) mirror.
func ListHFFiles(ctx context.Context, rawURL, mirrorID string) (HFFilesResult, error) {
	repo, err := hfhub.ParseURL(rawURL)
	if err != nil {
		return HFFilesResult{}, &BadImportError{Msg: err.Error()}
	}
	mirrors, err := ResolveHFMirrors(ctx, mirrorID, repo)
	if err != nil {
		return HFFilesResult{}, err
	}
	mirror := mirrors[0]
	files, err := hfhub.ListFiles(ctx, mirror.BaseURL, repo, repo.RevisionOrMain())
	if err != nil {
		return HFFilesResult{}, err
	}
	var total int64
	for _, f := range files {
		total += f.Size
	}
	return HFFilesResult{
		Repo:       repo.FullName(),
		Revision:   repo.RevisionOrMain(),
		RepoURL:    hfhub.RepoPageURL(mirror.BaseURL, repo),
		Mirror:     mirror,
		Files:      files,
		TotalSize:  total,
		GGUFFiles:  hfhub.GGUFPaths(files),
		SourceLink: "https://huggingface.co/" + repo.FullName(),
	}, nil
}

// StartHFDownloadOptions configures a multi-mirror download.
type StartHFDownloadOptions struct {
	URL         string
	Mirror      string
	Files       []string // empty + GGUFOnly => all GGUF files
	GGUFOnly    bool
	Connections int
	DestDir     string
}

// StartHFDownload validates and starts an HF multi-mirror download on mgr.
func StartHFDownload(ctx context.Context, mgr *hfhub.Manager, opts StartHFDownloadOptions) (hfhub.Job, error) {
	repo, err := hfhub.ParseURL(opts.URL)
	if err != nil {
		return hfhub.Job{}, &BadImportError{Msg: err.Error()}
	}
	mirrors, err := ResolveHFMirrors(ctx, opts.Mirror, repo)
	if err != nil {
		return hfhub.Job{}, err
	}
	mirror := mirrors[0]
	all, err := hfhub.ListFiles(ctx, mirror.BaseURL, repo, repo.RevisionOrMain())
	if err != nil {
		return hfhub.Job{}, err
	}
	reqFiles := opts.Files
	if len(reqFiles) == 0 {
		if opts.GGUFOnly {
			reqFiles = hfhub.GGUFPaths(all)
			if len(reqFiles) == 0 {
				return hfhub.Job{}, &BadImportError{Msg: "仓库内没有 GGUF 文件；请用 --files 指定文件名"}
			}
		} else {
			return hfhub.Job{}, &BadImportError{Msg: "请选择要下载的文件（--files a,b 或 --gguf）"}
		}
	}
	selected, err := hfhub.SelectFiles(all, reqFiles)
	if err != nil {
		return hfhub.Job{}, &BadImportError{Msg: err.Error()}
	}
	destRoot := HFDownloadsDir()
	if custom := strings.TrimSpace(strings.Trim(opts.DestDir, `"'`)); custom != "" {
		if !filepath.IsAbs(custom) {
			return hfhub.Job{}, &BadImportError{Msg: "保存位置必须是绝对路径"}
		}
		destRoot = filepath.Clean(custom)
	}
	return mgr.Start(hfhub.StartRequest{
		Repo:        repo,
		Mirror:      mirror,
		Mirrors:     mirrors,
		Revision:    repo.RevisionOrMain(),
		Files:       selected,
		DestRoot:    destRoot,
		Connections: opts.Connections,
	})
}
