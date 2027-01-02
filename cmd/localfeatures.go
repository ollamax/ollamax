package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/ollamax/ollamax/api"
	"github.com/ollamax/ollamax/converter"
	"github.com/ollamax/ollamax/engineplugins"
	"github.com/ollamax/ollamax/hfhub"
	"github.com/ollamax/ollamax/llm"
	"github.com/ollamax/ollamax/localfeatures"
	"github.com/ollamax/ollamax/modelstore"
	"github.com/ollamax/ollamax/pluginhost"
	"github.com/ollamax/ollamax/version"
)

// newLocalFeaturesCommands returns CLI subcommands that expose every desktop
// GUI capability. All commands delegate to the same shared packages (and
// localfeatures) that the GUI HTTP handlers call.
func newLocalFeaturesCommands() []*cobra.Command {
	return []*cobra.Command{
		newHFCommand(),
		newConvertCommand(),
		newStoreCommand(),
		newImportGGUFCommand(),
		newEnginesCommand(),
		newPluginsCommand(),
		newModelsFeatureCommand(),
	}
}

func printJSONOr(cmd *cobra.Command, asJSON bool, v any, human func()) error {
	if asJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	human()
	return nil
}

func ptrBoolStr(p *bool) string {
	if p == nil {
		return "true(default)"
	}
	if *p {
		return "true"
	}
	return "false"
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

func apiClientForLocal() (*api.Client, error) {
	return api.ClientFromEnvironment()
}

// ensureInferenceDaemon verifies the local inference server is reachable and
// starts a detached `ollamax serve` process if not (for operations like GGUF
// import or ModelScope store registration that call `create`).
func ensureInferenceDaemon(ctx context.Context) (*api.Client, error) {
	client, err := apiClientForLocal()
	if err != nil {
		return nil, err
	}
	if err := client.Heartbeat(ctx); err == nil {
		return client, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("locate ollamax binary: %w", err)
	}
	serve := exec.Command(exe, "serve")
	serve.Env = append(os.Environ(), desktopServeEnvForCLI()...)
	serve.Stdout = nil
	serve.Stderr = nil
	serve.Stdin = nil
	detachServeCmd(serve)
	fmt.Fprintln(os.Stderr, "推理服务未运行，正在后台启动 ollamax serve…")
	if err := serve.Start(); err != nil {
		return nil, fmt.Errorf("启动推理服务失败: %w", err)
	}
	if serve.Process != nil {
		_ = serve.Process.Release()
	}
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		if err := client.Heartbeat(ctx); err == nil {
			return client, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return nil, errors.New("等待推理服务启动超时；请手动运行 `ollamax serve` 后重试")
}

var invalidModelTokenRe = regexp.MustCompile(`[^a-z0-9._-]+`)

func deriveImportNames(ggufPath string) (name, tag string) {
	rawBase := strings.ToLower(strings.TrimSuffix(filepath.Base(ggufPath), ".gguf"))
	q := strings.ToLower(modelstore.Quant(filepath.Base(ggufPath)))
	if q == "gguf" { // modelstore.Quant fallback sentinel for non-quant files
		q = ""
	}
	if q != "" {
		trimmed := strings.Trim(strings.TrimSuffix(rawBase, "-"+q), "-._")
		if trimmed != "" {
			rawBase = trimmed
		}
		tag = q
	} else {
		tag = "latest"
	}
	name = strings.Trim(invalidModelTokenRe.ReplaceAllString(rawBase, "-"), "-._")
	if name == "" {
		name = "model"
	}
	if len(name) > 64 {
		name = strings.Trim(name[:64], "-._")
	}
	return name, tag
}

func importGGUFWithClient(ctx context.Context, path, author, name, tag, license string, replace bool, asJSON bool, cmd *cobra.Command) error {
	if author == "" {
		author = "local"
	}
	if name == "" || tag == "" {
		dn, dt := deriveImportNames(path)
		if name == "" {
			name = dn
		}
		if tag == "" {
			tag = dt
		}
	}
	client, err := ensureInferenceDaemon(ctx)
	if err != nil {
		return err
	}
	res, err := localfeatures.ImportGGUFFromFile(ctx, client, path, author, name, tag, license, replace)
	if err != nil {
		var exists *localfeatures.ModelExistsError
		if errors.As(err, &exists) {
			return fmt.Errorf("模型 %s 已存在（加 --replace 覆盖）", exists.Model)
		}
		return err
	}
	return printJSONOr(cmd, asJSON, res, func() {
		fmt.Fprintf(cmd.OutOrStdout(), "已导入模型 %s (%s, %s)\n", res.Model, res.Digest[:19]+"…", formatBytes(res.Size))
	})
}

func newImportGGUFCommand() *cobra.Command {
	var author, name, tag, license string
	var replace, asJSON bool
	c := &cobra.Command{
		Use:     "import FILE.gguf",
		Aliases: []string{"import-gguf"},
		Short:   "Import a local GGUF file into the model library (same engine as GUI import)",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return importGGUFWithClient(cmd.Context(), args[0], author, name, tag, license, replace, asJSON, cmd)
		},
	}
	c.Flags().StringVar(&author, "author", "local", "Author namespace for the imported model")
	c.Flags().StringVar(&name, "name", "", "Model name (default: derived from filename)")
	c.Flags().StringVar(&tag, "tag", "", "Model tag (default: quant from filename or latest)")
	c.Flags().StringVar(&license, "license", "", "Optional license string stored in model metadata")
	c.Flags().BoolVar(&replace, "replace", false, "Replace an existing model with the same name")
	c.Flags().BoolVar(&asJSON, "json", false, "Output JSON")
	return c
}

// --- HF mirror download ---

func newHFCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "hf",
		Short: "Hugging Face multi-mirror downloads (CLI equivalent of GUI /hf)",
	}
	var mirrorID string
	var filesAsJSON bool
	files := &cobra.Command{
		Use:   "files URL",
		Short: "List files in a Hugging Face repository via best/pinned mirror",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := localfeatures.ListHFFiles(cmd.Context(), args[0], mirrorID)
			if err != nil {
				return err
			}
			return printJSONOr(cmd, filesAsJSON, res, func() {
				out := cmd.OutOrStdout()
				fmt.Fprintf(out, "镜像: %s (%s)  文件数: %d  总大小: %s  GGUF 文件数: %d\n", res.Mirror.Name, res.Mirror.ID, len(res.Files), formatBytes(res.TotalSize), len(res.GGUFFiles))
				for _, f := range res.Files {
					fmt.Fprintf(out, "  %-55s %10s\n", f.Path, formatBytes(f.Size))
				}
			})
		},
	}
	files.Flags().StringVar(&mirrorID, "mirror", "", "Pin mirror ID (default: fastest healthy mirror)")
	files.Flags().BoolVar(&filesAsJSON, "json", false, "Output JSON")

	var resolveJSON bool
	resolve := &cobra.Command{
		Use:   "resolve URL",
		Short: "Probe HF mirrors for a repository and rank them by health/speed",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := hfhub.Resolve(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return printJSONOr(cmd, resolveJSON, res, func() {
				for _, m := range res.Mirrors {
					mark := "✗"
					if m.OK {
						mark = "✓"
					}
					fmt.Fprintf(cmd.OutOrStdout(), "%s %-22s %-28s %5dms\n", mark, m.Mirror.ID, m.Mirror.BaseURL, m.LatencyMS)
				}
				if res.Suggested != nil {
					fmt.Fprintf(cmd.OutOrStdout(), "推荐镜像: %s\n", res.Suggested.Mirror.BaseURL)
				}
			})
		},
	}
	resolve.Flags().BoolVar(&resolveJSON, "json", false, "Output JSON")

	var (
		hfFilesList []string
		hfGGUFOnly  bool
		hfMirror    string
		hfConns     int
		hfDest      string
		hfImport    bool
		hfAuthor    string
		hfTag       string
		hfReplace   bool
		hfJSON      bool
	)
	download := &cobra.Command{
		Use:   "download URL",
		Short: "Download HF files with multi-mirror acceleration (foreground with progress; Ctrl+C pauses for resume)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			mgr := hfhub.DefaultManager
			job, err := localfeatures.StartHFDownload(ctx, mgr, localfeatures.StartHFDownloadOptions{
				URL:         args[0],
				Mirror:      hfMirror,
				Files:       hfFilesList,
				GGUFOnly:    hfGGUFOnly,
				Connections: hfConns,
				DestDir:     hfDest,
			})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(os.Stderr, "开始下载 %s → %s (任务 %s)\n", job.Repo, job.DestDir, job.ID)
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			lastPct := -1
			for {
				cur, ok := mgr.Get(job.ID)
				if !ok {
					return errors.New("download job disappeared")
				}
				pct := 0
				if cur.Total > 0 {
					pct = int(cur.Downloaded * 100 / cur.Total)
				}
				if cur.Status != hfhub.StatusDownloading {
					switch cur.Status {
					case hfhub.StatusDone:
						fmt.Fprintf(os.Stderr, "下载完成: %s (%s)\n", cur.DestDir, formatBytes(cur.Downloaded))
						if hfImport {
							for _, fp := range cur.Files {
								if !strings.EqualFold(filepath.Ext(fp.Path), ".gguf") {
									continue
								}
								localPath := filepath.Join(cur.DestDir, filepath.FromSlash(fp.Path))
								if err := importGGUFWithClient(ctx, localPath, hfAuthor, "", hfTag, "", hfReplace, hfJSON, cmd); err != nil {
									return err
								}
							}
						}
						if hfJSON {
							enc := json.NewEncoder(out)
							enc.SetIndent("", "  ")
							return enc.Encode(cur)
						}
						return nil
					case hfhub.StatusPaused:
						return fmt.Errorf("下载已暂停（断点已保存）。重跑同一命令即可续传")
					default:
						return fmt.Errorf("下载失败: %s", cur.Error)
					}
				}
				if ctx.Err() != nil {
					mgr.Pause(cur.ID)
					fmt.Fprintln(os.Stderr, "收到中断信号，正在暂停（断点已保存，重跑可续传）…")
					// Give pause a moment to settle state files.
					time.Sleep(2 * time.Second)
					return errors.New("已暂停（Ctrl+C），重跑同一命令可续传")
				}
				if pct != lastPct {
					fmt.Fprintf(os.Stderr, "  %3d%%  %s / %s  速度 %s/s\n", pct, formatBytes(cur.Downloaded), formatBytes(cur.Total), formatBytes(cur.Speed))
					lastPct = pct
				}
				select {
				case <-ctx.Done():
				case <-ticker.C:
				}
			}
		},
	}
	download.Flags().StringSliceVar(&hfFilesList, "files", nil, "Comma-separated repository file paths to download")
	download.Flags().BoolVar(&hfGGUFOnly, "gguf", false, "Download all .gguf files in the repository (when --files is omitted)")
	download.Flags().StringVar(&hfMirror, "mirror", "", "Preferred mirror ID (e.g. hf-mirror-net, huggingface)")
	download.Flags().IntVar(&hfConns, "connections", 16, "Parallel connections per file (4-32)")
	download.Flags().StringVar(&hfDest, "dest", "", "Destination directory (default: configured HF downloads dir)")
	download.Flags().BoolVar(&hfImport, "import", false, "Automatically import downloaded GGUF files into local models")
	download.Flags().StringVar(&hfAuthor, "author", "local", "Author namespace when used with --import")
	download.Flags().StringVar(&hfTag, "tag", "", "Model tag when used with --import")
	download.Flags().BoolVar(&hfReplace, "replace", false, "Replace existing models when importing")
	download.Flags().BoolVar(&hfJSON, "json", false, "Print final result as JSON")

	root.AddCommand(files, resolve, download)
	return root
}

// --- GGUF conversion ---

func newConvertCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "convert",
		Short: "GGUF conversion & quantization (CLI equivalent of GUI /convert)",
	}
	var statusRefresh, statusJSON bool
	status := &cobra.Command{
		Use:   "status",
		Short: "Show conversion runtime availability (Unsloth / llama.cpp) and quantizations",
		RunE: func(cmd *cobra.Command, args []string) error {
			env := converter.Detect(cmd.Context(), statusRefresh)
			return printJSONOr(cmd, statusJSON, env, func() {
				out := cmd.OutOrStdout()
				fmt.Fprintf(out, "转换器目录: %s  Quantizer: %s  输出目录: %s\n", env.ConverterDir, env.Quantizer, localfeatures.ConverterOutputDir())
				for _, e := range env.Engines {
					state := "不可用"
					if e.Available {
						state = "可用"
					}
					fmt.Fprintf(out, "  引擎 %-10s %s  %s\n", e.Name, state, e.Detail)
				}
				fmt.Fprintf(out, "量化选项: %s\n", strings.Join(env.Quantizations, ", "))
			})
		},
	}
	status.Flags().BoolVar(&statusRefresh, "refresh", false, "Re-probe runtimes instead of cache")
	status.Flags().BoolVar(&statusJSON, "json", false, "Output JSON")

	var inspectJSON bool
	inspect := &cobra.Command{
		Use:   "inspect PATH",
		Short: "Inspect a local GGUF file or HF weights directory before converting",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := converter.Inspect(args[0])
			if err != nil {
				return err
			}
			return printJSONOr(cmd, inspectJSON, res, func() {
				out := cmd.OutOrStdout()
				fmt.Fprintf(out, "模型: %s  架构: %s  精度: %s  总大小: %s  权重文件: %d\n", res.ModelName, res.Architecture, res.Dtype, formatBytes(res.TotalBytes), res.FileCount)
				if res.IsGGUF {
					fmt.Fprintln(out, "该文件已是 GGUF，可直接重新量化或导入。")
				}
			})
		},
	}
	inspect.Flags().BoolVar(&inspectJSON, "json", false, "Output JSON")

	var opts converter.StartOptions
	var convImport, convReplace bool
	var convAuthor string
	run := &cobra.Command{
		Use:   "run INPUT",
		Short: "Convert/quantize weights to GGUF (foreground with live logs; Ctrl+C cancels)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			opts.Input = args[0]
			if opts.OutputDir == "" {
				opts.OutputDir = localfeatures.ConverterOutputDir()
			}
			mgr := converter.DefaultManager
			job, err := mgr.Start(opts)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(os.Stderr, "转换任务 %s 启动: engine=%s quant=%s 输出目录=%s\n", job.ID, job.Engine, job.Quant, job.OutputDir)
			logSeen := 0
			ticker := time.NewTicker(800 * time.Millisecond)
			defer ticker.Stop()
			for {
				cur, ok := mgr.Get(job.ID)
				if !ok {
					return errors.New("conversion job disappeared")
				}
				for i := logSeen; i < len(cur.Logs); i++ {
					fmt.Fprintln(os.Stderr, "  [log] "+cur.Logs[i])
				}
				logSeen = len(cur.Logs)
				if ctx.Err() != nil {
					mgr.Cancel(cur.ID)
					return errors.New("已取消转换任务 (Ctrl+C)")
				}
				switch cur.Status {
				case converter.StatusDone:
					fmt.Fprintf(cmd.OutOrStdout(), "转换完成（%s，%d%%）:\n", cur.Quant, cur.Progress)
					for _, o := range cur.Outputs {
						fmt.Fprintf(out, "  %s (%s)\n", o.Path, formatBytes(o.Size))
					}
					if convImport {
						for _, o := range cur.Outputs {
							if err := importGGUFWithClient(ctx, o.Path, convAuthor, cur.ModelName, strings.ToLower(cur.Quant), "", convReplace, false, cmd); err != nil {
								return err
							}
						}
					}
					return nil
				case converter.StatusError:
					return fmt.Errorf("转换失败: %s", cur.Error)
				case converter.StatusCanceled:
					return errors.New("转换已取消")
				}
				select {
				case <-ctx.Done():
				case <-ticker.C:
				}
			}
		},
	}
	run.Flags().StringVar(&opts.Engine, "engine", converter.EngineLlamaCpp, "Conversion engine: llamacpp or unsloth")
	run.Flags().StringVar(&opts.Quant, "quant", "q4_k_m", "Target quantization (q4_k_m, q8_0, f16, ...)")
	run.Flags().StringVar(&opts.ModelName, "name", "", "Model name for output naming")
	run.Flags().StringVar(&opts.OutputDir, "output-dir", "", "Output root directory")
	run.Flags().BoolVar(&opts.KeepBase, "keep-base", false, "Keep intermediate base model")
	run.Flags().IntVar(&opts.Threads, "threads", 0, "Thread count (0 = auto)")
	run.Flags().BoolVar(&convImport, "import", false, "Automatically import resulting GGUF(s) into local models")
	run.Flags().StringVar(&convAuthor, "author", "local", "Author namespace when used with --import")
	run.Flags().BoolVar(&convReplace, "replace", false, "Replace existing models when importing")

	root.AddCommand(status, inspect, run)
	return root
}

// --- ModelScope model store ---

func newStoreCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "store",
		Short: "ModelScope model store (CLI equivalent of GUI /store)",
	}
	var owner string
	var page int
	var searchJSON bool
	search := &cobra.Command{
		Use:   "search [QUERY]",
		Short: "Search models on ModelScope store",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q := ""
			if len(args) > 0 {
				q = args[0]
			}
			models, total, err := modelstore.Search(q, owner, page)
			if err != nil {
				return err
			}
			return printJSONOr(cmd, searchJSON, map[string]any{"models": models, "total": total}, func() {
				out := cmd.OutOrStdout()
				fmt.Fprintf(out, "共 %d 个模型（第 %d 页）:\n", total, page)
				for _, m := range models {
					fmt.Fprintf(out, "  %s  %s\n", m.ID, m.Description)
				}
			})
		},
	}
	search.Flags().StringVar(&owner, "owner", "", "Filter by author namespace")
	search.Flags().IntVar(&page, "page", 1, "Page number")
	search.Flags().BoolVar(&searchJSON, "json", false, "Output JSON")

	var filesJSON bool
	files := &cobra.Command{
		Use:   "files REPO",
		Short: "List GGUF variants/quants for a ModelScope repository",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			vs, err := modelstore.Variants(args[0])
			if err != nil {
				return err
			}
			return printJSONOr(cmd, filesJSON, map[string]any{"variants": vs}, func() {
				out := cmd.OutOrStdout()
				for _, v := range vs {
					paths := make([]string, 0, len(v.Files))
					for _, f := range v.Files {
						paths = append(paths, f.Path)
					}
					fmt.Fprintf(out, "  %-12s %-55s %10s\n", v.Quant, strings.Join(paths, ","), formatBytes(v.TotalSize))
				}
			})
		},
	}
	files.Flags().BoolVar(&filesJSON, "json", false, "Output JSON")

	var dlQuant string
	var dlFiles []string
	var dlModelsDir string
	var dlJSON bool
	dl := &cobra.Command{
		Use:   "download REPO",
		Short: "Download GGUF variant from ModelScope and register as a local model (resumable via Ctrl+C)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			if _, err := ensureInferenceDaemon(ctx); err != nil {
				return err
			}
			modelsRoot := dlModelsDir
			if modelsRoot == "" {
				modelsRoot = desktopModelsRootForCLI()
			}
			mgr := modelstore.NewManager()
			job, err := localfeatures.StartStoreDownload(mgr, args[0], dlFiles, dlQuant, 0, modelsRoot, os.Args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "商店下载 %s (%s) → %s\n", job.Repo, job.Model, job.Path)
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for {
				cur, ok := mgr.Get(job.ID)
				if !ok {
					return errors.New("store download job disappeared")
				}
				if cur.Status != "downloading" {
					if cur.Status == "done" {
						fmt.Fprintf(cmd.OutOrStdout(), "已就绪模型: %s (路径: %s, SHA-256 校验=%v)\n", cur.Model, cur.Path, cur.SHA256Verified)
						return nil
					}
					if cur.Status == "paused" {
						return errors.New("下载已暂停（.state.json 已保存），重跑命令可续传")
					}
					return fmt.Errorf("下载失败: %s", cur.Error)
				}
				if ctx.Err() != nil {
					mgr.Pause(cur.ID)
					time.Sleep(2 * time.Second)
					return errors.New("已暂停 (Ctrl+C)，重跑同一命令可断点续传")
				}
				pct := 0
				if cur.Total > 0 {
					pct = int(cur.Downloaded * 100 / cur.Total)
				}
				fmt.Fprintf(os.Stderr, "  %3d%%  %s / %s  %s/s\n", pct, formatBytes(cur.Downloaded), formatBytes(cur.Total), formatBytes(cur.Speed))
				select {
				case <-ctx.Done():
				case <-ticker.C:
				}
			}
		},
	}
	dl.Flags().StringVar(&dlQuant, "quant", "", "Quantization to download (default: backend auto-pick)")
	dl.Flags().StringSliceVar(&dlFiles, "files", nil, "Specific files to download instead of quant")
	dl.Flags().StringVar(&dlModelsDir, "models-dir", "", "Model store root directory (default: settings.Models)")
	dl.Flags().BoolVar(&dlJSON, "json", false, "Output final status JSON")

	root.AddCommand(search, files, dl)
	return root
}

// --- Engine plugins & packs ---

func newEnginesCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "engines",
		Short: "Manage inference engine plugins and official llama.cpp acceleration packs",
	}
	var listJSON bool
	list := &cobra.Command{
		Use:   "list",
		Short: "List installed engine plugins",
		RunE: func(cmd *cobra.Command, args []string) error {
			engines := engineplugins.List()
			v, exe, _ := llm.BundledLlamaVersion()
			return printJSONOr(cmd, listJSON, map[string]any{"engines": engines, "bundledVersion": v, "bundledExe": exe}, func() {
				out := cmd.OutOrStdout()
				fmt.Fprintf(out, "内置 llama 版本: %s (%s)\n", v, exe)
				for _, e := range engines {
					fmt.Fprintf(out, "  %-28s %-10s enabled=%s %s\n", e.ID, e.Backend, ptrBoolStr(e.Enabled), e.Status)
				}
			})
		},
	}
	list.Flags().BoolVar(&listJSON, "json", false, "Output JSON")

	var packsJSON bool
	packs := &cobra.Command{
		Use:   "packs",
		Short: "List official llama.cpp acceleration packs and install status",
		RunE: func(cmd *cobra.Command, args []string) error {
			installed := map[string]bool{}
			for _, e := range engineplugins.List() {
				installed[e.ID] = true
			}
			rows := make([]map[string]any, 0)
			for _, s := range engineplugins.Catalog() {
				rows = append(rows, map[string]any{"id": s.ID, "engineId": s.EngineID, "name": s.Name, "size": s.Size, "recommended": s.Recommended, "installed": installed[s.EngineID]})
			}
			return printJSONOr(cmd, packsJSON, rows, func() {
				for _, s := range engineplugins.Catalog() {
					st := "未安装"
					if installed[s.EngineID] {
						st = "已安装"
					}
					fmt.Fprintf(cmd.OutOrStdout(), "  %-18s %-28s %-6s %10s\n", s.ID, s.Name, st, formatBytes(s.Size))
				}
			})
		},
	}
	packs.Flags().BoolVar(&packsJSON, "json", false, "Output JSON")

	installPack := &cobra.Command{
		Use:   "install-pack PACK_ID",
		Short: "Download and install an official llama.cpp engine pack (e.g. vulkan, cuda12)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_ = cmd
			job, err := engineplugins.DefaultPackManager.Start(args[0])
			if err != nil {
				return err
			}
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				cur, ok := engineplugins.DefaultPackManager.Get(job.ID)
				if !ok {
					return errors.New("engine pack job not found")
				}
				if cur.Status == engineplugins.PackStatusDownloading || cur.Status == engineplugins.PackStatusInstalling {
					if cur.Total > 0 {
						fmt.Fprintf(os.Stderr, "\r  [%s] %s %3d%% (%s / %s)", cur.Status, cur.Phase, int(cur.Downloaded*100/cur.Total), formatBytes(cur.Downloaded), formatBytes(cur.Total))
					} else {
						fmt.Fprintf(os.Stderr, "\r  [%s] %s", cur.Status, cur.Phase)
					}
					<-ticker.C
					continue
				}
				fmt.Fprintln(os.Stderr)
				if cur.Status == engineplugins.PackStatusDone {
					fmt.Fprintf(cmd.OutOrStdout(), "引擎包 %s 安装完成\n", cur.EngineID)
					return nil
				}
				return fmt.Errorf("安装引擎包失败: %s (%s)", cur.Status, cur.Error)
			}
		},
	}

	installZip := &cobra.Command{
		Use:   "install-zip ZIP_PATH",
		Short: "Install a custom llama.cpp engine plugin from a local zip file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := os.Open(args[0])
			if err != nil {
				return err
			}
			defer f.Close()
			e, err := engineplugins.InstallZip(f, filepath.Base(args[0]))
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "已安装引擎插件 %s (%s)\n", e.ID, e.Exe)
			return nil
		},
	}

	simple := func(use, short string, fn func(id string) error) *cobra.Command {
		return &cobra.Command{
			Use:   use,
			Short: short,
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				if err := fn(args[0]); err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "OK\n")
				return nil
			},
		}
	}
	enable := simple("enable ENGINE_ID", "Enable engine plugin", func(id string) error { return engineplugins.SetEnabled(id, true) })
	disable := simple("disable ENGINE_ID", "Disable engine plugin", func(id string) error { return engineplugins.SetEnabled(id, false) })
	remove := simple("remove ENGINE_ID", "Remove engine plugin", engineplugins.Remove)
	reset := simple("reset ENGINE_ID", "Reset engine plugin to default state", engineplugins.Reset)
	refresh := &cobra.Command{
		Use: "refresh", Short: "Re-scan installed engine plugins",
		RunE: func(cmd *cobra.Command, args []string) error {
			engineplugins.Refresh()
			fmt.Fprintln(cmd.OutOrStdout(), "OK")
			return nil
		},
	}
	root.AddCommand(list, packs, installPack, installZip, enable, disable, remove, reset, refresh)
	return root
}

// --- Marketplace plugins ---

func pluginHostForCLI() (*pluginhost.Host, error) {
	return pluginhost.New(pluginhost.Config{OllamaxVersion: version.Version})
}

func newPluginsCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "plugins",
		Short: "Manage marketplace plugins (CLI equivalent of GUI /plugins)",
	}
	var marketRefresh bool
	market := &cobra.Command{
		Use: "market", Short: "Show plugin marketplace catalog",
		RunE: func(cmd *cobra.Command, args []string) error {
			h, err := pluginHostForCLI()
			if err != nil {
				return err
			}
			cat, err := h.Catalog(cmd.Context(), marketRefresh)
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(cat)
		},
	}
	market.Flags().BoolVar(&marketRefresh, "refresh", false, "Force refresh catalog from marketplace")

	installed := &cobra.Command{
		Use: "installed", Short: "List installed plugins",
		RunE: func(cmd *cobra.Command, args []string) error {
			h, err := pluginHostForCLI()
			if err != nil {
				return err
			}
			list, err := h.Installed()
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(map[string]any{"plugins": list})
		},
	}
	var installVersion string
	install := &cobra.Command{
		Use: "install PLUGIN_ID", Short: "Install a plugin from the marketplace (SHA-256 verified)",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			h, err := pluginHostForCLI()
			if err != nil {
				return err
			}
			p, err := h.Install(cmd.Context(), args[0], installVersion)
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(p)
		},
	}
	install.Flags().StringVar(&installVersion, "version", "", "Specific version (default: latest)")

	idArgCmd := func(use, short string, fn func(context.Context, *pluginhost.Host, string) error) *cobra.Command {
		return &cobra.Command{
			Use: use, Short: short, Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				h, err := pluginHostForCLI()
				if err != nil {
					return err
				}
				if err := fn(cmd.Context(), h, args[0]); err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), "OK")
				return nil
			},
		}
	}
	uninstall := idArgCmd("uninstall PLUGIN_ID", "Uninstall a plugin", func(_ context.Context, h *pluginhost.Host, id string) error { return h.Uninstall(id) })
	enable := idArgCmd("enable PLUGIN_ID", "Enable a plugin", func(_ context.Context, h *pluginhost.Host, id string) error { return h.SetEnabled(id, true) })
	disable := idArgCmd("disable PLUGIN_ID", "Disable a plugin", func(_ context.Context, h *pluginhost.Host, id string) error { return h.SetEnabled(id, false) })

	getSettings := &cobra.Command{
		Use: "settings-get PLUGIN_ID", Short: "Print plugin settings JSON",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			h, err := pluginHostForCLI()
			if err != nil {
				return err
			}
			s, err := h.GetSettings(args[0])
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(s)
		},
	}
	var setJSON string
	var setPairs []string
	setSettings := &cobra.Command{
		Use: "settings-set PLUGIN_ID", Short: "Update plugin settings (--json '{\"k\":v}' or --set k=v)",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			vals := map[string]any{}
			if strings.TrimSpace(setJSON) != "" {
				if err := json.Unmarshal([]byte(setJSON), &vals); err != nil {
					return fmt.Errorf("--json 解析失败: %w", err)
				}
			}
			for _, kv := range setPairs {
				k, v, ok := strings.Cut(kv, "=")
				if !ok {
					return fmt.Errorf("--set 需要 key=value 格式: %q", kv)
				}
				vals[k] = v
			}
			h, err := pluginHostForCLI()
			if err != nil {
				return err
			}
			saved, err := h.SetSettings(args[0], vals)
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(saved)
		},
	}
	setSettings.Flags().StringVar(&setJSON, "json", "", "Full JSON object of settings")
	setSettings.Flags().StringSliceVar(&setPairs, "set", nil, "key=value pairs (repeatable)")

	runtimeCmd := &cobra.Command{
		Use: "runtime", Short: "List runtime-enabled plugins contributed to UI",
		RunE: func(cmd *cobra.Command, args []string) error {
			h, err := pluginHostForCLI()
			if err != nil {
				return err
			}
			p, err := h.Runtime()
			if err != nil {
				return err
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(map[string]any{"plugins": p})
		},
	}
	root.AddCommand(market, installed, install, uninstall, enable, disable, getSettings, setSettings, runtimeCmd)
	return root
}

// --- Model store directory migration (shared with GUI Settings) ---

func newModelsFeatureCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "models",
		Short: "Advanced model directory operations (CLI equivalent of GUI Settings model paths)",
	}
	var mFrom, mTo string
	var mDeleteSource, mYes bool
	migrate := &cobra.Command{
		Use:   "migrate",
		Short: "Copy models to a new directory, verify sizes, optionally remove old directory and update settings",
		RunE: func(cmd *cobra.Command, args []string) error {
			if mFrom == "" || mTo == "" {
				return errors.New("必须指定 --from 与 --to")
			}
			if !mYes && !mDeleteSource {
				fmt.Fprintln(os.Stderr, "提示: 加上 --delete-source 可在校验通过后删除源目录；当前仅复制不删除。")
			}
			if mDeleteSource && !mYes {
				return errors.New("删除源目录是不可逆操作，请加 --yes 确认")
			}
			res, err := localfeatures.MigrateModels(mFrom, mTo, mDeleteSource)
			if err != nil {
				return err
			}
			if err := persistModelsDirToDesktopStore(res.To); err != nil {
				return fmt.Errorf("迁移完成但更新设置失败: %w", err)
			}
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(res)
		},
	}
	migrate.Flags().StringVar(&mFrom, "from", "", "Source models directory (absolute path)")
	migrate.Flags().StringVar(&mTo, "to", "", "Target models directory (absolute path)")
	migrate.Flags().BoolVar(&mDeleteSource, "delete-source", false, "Remove source directory after size verification (requires --yes)")
	migrate.Flags().BoolVar(&mYes, "yes", false, "Confirm destructive source removal")
	root.AddCommand(migrate)
	return root
}
