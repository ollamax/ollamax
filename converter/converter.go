// Package converter turns Hugging Face weight directories (FP16/BF16/FP32
// safetensors) and existing GGUF files into GGUF models using either the
// Unsloth conversion pipeline (unsloth_zoo) or the built-in llama.cpp
// converter + llama-quantize binaries.
package converter

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ollamax/ollamax/llm"
)

//go:embed assets/llama-convert-b13494.zip assets/unsloth_driver.py
var assets embed.FS

const (
	// ConverterVersion is the pinned llama.cpp source tag whose conversion
	// scripts are embedded in the binary. Keep in sync with LLAMA_CPP_VERSION.
	ConverterVersion = "b13494"

	// EngineUnsloth runs Unsloth's llama.cpp conversion pipeline
	// (unsloth_zoo.llama_cpp.convert_to_gguf + quantize_gguf).
	EngineUnsloth = "unsloth"
	// EngineLlamaCpp runs the bundled llama.cpp converter + llama-quantize.
	EngineLlamaCpp = "llamacpp"
)

// Quantizations lists the GGUF target formats offered in the UI.
var Quantizations = []string{
	"f16", "bf16", "q8_0", "q4_k_m", "q4_k_s", "q5_k_m", "q5_k_s", "q6_k", "q3_k_m", "q2_k",
}

// directQuants are produced by the llama.cpp converter directly; the others
// convert to a 16-bit base GGUF first and then run llama-quantize.
var directQuants = map[string]bool{"f16": true, "bf16": true, "f32": true, "q8_0": true}

// IsValidQuant reports whether quant is a supported output quantization.
func IsValidQuant(quant string) bool {
	for _, q := range Quantizations {
		if q == quant {
			return true
		}
	}
	return false
}

// ToolsDir holds Ollamax-managed helper files (conversion scripts, driver).
func ToolsDir() string {
	if dir := strings.TrimSpace(os.Getenv("OLLAMAX_TOOLS_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "ollamax-tools")
	}
	return filepath.Join(home, ".ollamax", "tools")
}

// ConversionsDir is the default output root for conversion jobs.
func ConversionsDir() string {
	if dir := strings.TrimSpace(os.Getenv("OLLAMAX_CONVERSIONS_DIR")); dir != "" {
		return dir
	}
	return filepath.Join(filepath.Dir(ToolsDir()), "conversions")
}

// ConverterDir is where the embedded llama.cpp conversion scripts unpack.
func ConverterDir() string {
	return filepath.Join(ToolsDir(), "llama.cpp-convert", ConverterVersion)
}

var (
	ensureMu   sync.Mutex
	ensureDone bool
)

// EnsureConverter unpacks the embedded llama.cpp conversion scripts
// (convert_hf_to_gguf.py + conversion/ + gguf-py/) into ConverterDir.
func EnsureConverter() (string, error) {
	dir := ConverterDir()
	ensureMu.Lock()
	defer ensureMu.Unlock()
	marker := filepath.Join(dir, ".ready-"+ConverterVersion)
	if ensureDone {
		if _, err := os.Stat(marker); err == nil {
			return dir, nil
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "convert_hf_to_gguf.py")); err == nil {
		if _, err := os.Stat(marker); err == nil {
			ensureDone = true
			return dir, nil
		}
	}
	zipData, err := assets.ReadFile("assets/llama-convert-b13494.zip")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return "", fmt.Errorf("unpack converter: %w", err)
	}
	rootClean := filepath.Clean(dir)
	rootPrefix := rootClean + string(filepath.Separator)
	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, ":") {
			return "", fmt.Errorf("unsafe converter archive entry %q", f.Name)
		}
		target := filepath.Join(rootClean, name)
		rel, relErr := filepath.Rel(rootClean, target)
		if relErr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) ||
			filepath.IsAbs(rel) || !strings.HasPrefix(filepath.Clean(target), rootPrefix) {
			return "", fmt.Errorf("unsafe converter archive entry %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			rc.Close()
			return "", err
		}
		_, copyErr := io.CopyBuffer(out, rc, make([]byte, 64<<10))
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return "", copyErr
		}
	}
	if err := os.WriteFile(marker, []byte(ConverterVersion+"\n"), 0o644); err != nil {
		return "", err
	}
	ensureDone = true
	return dir, nil
}

// DriverPath writes the Unsloth driver script into ToolsDir and returns its path.
func DriverPath() (string, error) {
	src, err := assets.ReadFile("assets/unsloth_driver.py")
	if err != nil {
		return "", err
	}
	dir := ToolsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "unsloth_convert_driver.py")
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, src) {
		return path, nil
	}
	sum := sha256.Sum256(src)
	sidecar := filepath.Join(dir, "unsloth_convert_driver.sha256")
	if existing, err := os.ReadFile(sidecar); err == nil && strings.TrimSpace(string(existing)) == hex.EncodeToString(sum[:]) {
		if _, statErr := os.Stat(path); statErr == nil {
			return path, nil
		}
	}
	if err := os.WriteFile(path, src, 0o644); err != nil {
		return "", err
	}
	_ = os.WriteFile(sidecar, []byte(hex.EncodeToString(sum[:])+"\n"), 0o644)
	return path, nil
}

// QuantizerPath locates llama-quantize (override: OLLAMAX_LLAMA_QUANTIZE).
func QuantizerPath() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("OLLAMAX_LLAMA_QUANTIZE")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom, nil
		}
		return "", fmt.Errorf("OLLAMAX_LLAMA_QUANTIZE=%q does not exist", custom)
	}
	exe, err := llm.FindLlamaServer()
	if err != nil {
		return "", err
	}
	name := "llama-quantize"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	candidate := filepath.Join(filepath.Dir(exe), name)
	if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
		return candidate, nil
	}
	return "", fmt.Errorf("llama-quantize not found next to %s", exe)
}

// ---------------------------------------------------------------------------
// Python / Unsloth environment detection
// ---------------------------------------------------------------------------

// PythonInfo describes one detected Python interpreter.
type PythonInfo struct {
	Path            string `json:"path"`
	Version         string `json:"version,omitempty"`
	UnslothVersion  string `json:"unslothVersion,omitempty"`
	HasUnsloth      bool   `json:"hasUnsloth"`
	HasUnslothZoo   bool   `json:"hasUnslothZoo"`
	HasTorch        bool   `json:"hasTorch"`
	HasTransformers bool   `json:"hasTransformers"`
	HasSafetensors  bool   `json:"hasSafetensors"`
	HasGGUF         bool   `json:"hasGguf"`
	HasNumpy        bool   `json:"hasNumpy"`
	Bundled         bool   `json:"bundled,omitempty"`
	Error           string `json:"error,omitempty"`
}

// EngineStatus reports whether a conversion engine can run.
type EngineStatus struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Version   string `json:"version,omitempty"`
	Detail    string `json:"detail"`
	Python    string `json:"python,omitempty"`
}

// Environment is the full conversion capability report.
type Environment struct {
	Engines        []EngineStatus `json:"engines"`
	Recommended    string         `json:"recommended"`
	ConverterDir   string         `json:"converterDir"`
	ConverterReady bool           `json:"converterReady"`
	Quantizer      string         `json:"quantizer"`
	QuantizerReady bool           `json:"quantizerReady"`
	Pythons        []PythonInfo   `json:"pythons"`
	Quantizations  []string       `json:"quantizations"`
	Platform       string         `json:"platform"`
}

type pythonCmd struct {
	Path    string
	Args    []string
	Bundled bool
}

// BundledPython returns the Python interpreter shipped inside the installer
// payload (lib/ollamax/converter/python) when present. OLLAMAX_BUNDLED_PYTHON
// overrides the lookup.
func BundledPython() string {
	if custom := strings.TrimSpace(os.Getenv("OLLAMAX_BUNDLED_PYTHON")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
		return ""
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	base := filepath.Dir(exe)
	var candidate string
	if runtime.GOOS == "windows" {
		candidate = filepath.Join(base, "lib", "ollamax", "converter", "python", "python.exe")
	} else {
		candidate = filepath.Join(base, "lib", "ollamax", "converter", "python", "bin", "python3")
	}
	if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
		return candidate
	}
	return ""
}

const pythonProbeScript = `import json, sys, importlib.util as u, importlib.metadata as m
def has(n):
    try:
        return u.find_spec(n) is not None
    except Exception:
        return False
mods = {n: has(n) for n in ["unsloth", "unsloth_zoo", "torch", "transformers", "safetensors", "gguf", "numpy"]}
try:
    uv = m.version("unsloth")
except Exception:
    uv = ""
print(json.dumps({"executable": sys.executable, "version": sys.version.split()[0], "modules": mods, "unsloth_version": uv}))
`

// findPythonCandidates discovers Python interpreters that might own Unsloth
// or the conversion dependencies. OLLAMAX_PYTHON takes priority.
func findPythonCandidates() []pythonCmd {
	var out []pythonCmd
	seen := map[string]bool{}
	addCmd := func(cmd pythonCmd) {
		cmd.Path = strings.TrimSpace(cmd.Path)
		if cmd.Path == "" {
			return
		}
		key := strings.ToLower(cmd.Path) + "\x00" + strings.Join(cmd.Args, " ")
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, cmd)
	}
	add := func(path string, args ...string) {
		addCmd(pythonCmd{Path: path, Args: args})
	}
	if custom := strings.TrimSpace(os.Getenv("OLLAMAX_PYTHON")); custom != "" {
		add(custom)
	}
	// Bundled minimal runtime shipped with the installer (unsloth_zoo + torch).
	if bundled := BundledPython(); bundled != "" {
		addCmd(pythonCmd{Path: bundled, Bundled: true})
	}
	// Python installed alongside an `unsloth` console script (the common case
	// for pip --user installs on Windows and venvs on Unix).
	if loc, err := exec.LookPath("unsloth"); err == nil {
		dir := filepath.Dir(loc)
		if runtime.GOOS == "windows" {
			add(filepath.Join(filepath.Dir(dir), "python.exe"))
		} else {
			add(filepath.Join(dir, "python"))
			add(filepath.Join(dir, "python3"))
		}
	}
	if runtime.GOOS == "windows" {
		add("python")
		add("python3")
		add("py", "-3")
	} else {
		add("python3")
		add("python")
	}
	return out
}

func probePython(ctx context.Context, py pythonCmd) PythonInfo {
	info := PythonInfo{Path: py.Path, Bundled: py.Bundled}
	probeCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	args := append(append([]string{}, py.Args...), "-c", pythonProbeScript)
	cmd := exec.CommandContext(probeCtx, py.Path, args...)
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUNBUFFERED=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if probeCtx.Err() != nil {
			info.Error = "检测超时"
		} else {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = err.Error()
			}
			if len(msg) > 200 {
				msg = msg[:200]
			}
			info.Error = msg
		}
		return info
	}
	line := strings.TrimSpace(stdout.String())
	if idx := strings.LastIndexByte(line, '\n'); idx >= 0 {
		line = line[idx+1:]
	}
	var parsed struct {
		Executable string          `json:"executable"`
		Version    string          `json:"version"`
		Modules    map[string]bool `json:"modules"`
		Unsloth    string          `json:"unsloth_version"`
	}
	if err := json.Unmarshal([]byte(line), &parsed); err != nil {
		info.Error = "无法解析 Python 检测结果"
		return info
	}
	info.Path = parsed.Executable
	info.Version = parsed.Version
	info.UnslothVersion = parsed.Unsloth
	info.HasUnsloth = parsed.Modules["unsloth"]
	info.HasUnslothZoo = parsed.Modules["unsloth_zoo"]
	info.HasTorch = parsed.Modules["torch"]
	info.HasTransformers = parsed.Modules["transformers"]
	info.HasSafetensors = parsed.Modules["safetensors"]
	info.HasGGUF = parsed.Modules["gguf"]
	info.HasNumpy = parsed.Modules["numpy"]
	return info
}

func (p PythonInfo) hasLlamaCppDeps() bool {
	return p.HasTorch && p.HasSafetensors && p.HasNumpy
}

func (p PythonInfo) hasUnslothDeps() bool {
	return p.HasUnsloth && p.HasUnslothZoo && p.HasTorch
}

var (
	envMu       sync.Mutex
	envCache    *Environment
	envCachedAt time.Time
)

const envCacheTTL = 60 * time.Second

// Detect inspects the machine for usable conversion engines. Results are
// cached for a minute unless refresh is true.
func Detect(ctx context.Context, refresh bool) Environment {
	envMu.Lock()
	if !refresh && envCache != nil && time.Since(envCachedAt) < envCacheTTL {
		cached := *envCache
		envMu.Unlock()
		return cached
	}
	envMu.Unlock()

	candidates := findPythonCandidates()
	infos := make([]PythonInfo, len(candidates))
	var wg sync.WaitGroup
	for i, cand := range candidates {
		wg.Add(1)
		go func(i int, cand pythonCmd) {
			defer wg.Done()
			infos[i] = probePython(ctx, cand)
		}(i, cand)
	}
	wg.Wait()
	filtered := infos[:0]
	for _, info := range infos {
		if info.Error == "" {
			filtered = append(filtered, info)
		}
	}
	// Keep failed probes out of the python list but remember them? Expose only
	// successfully probed interpreters to keep the UI focused.
	pythons := filtered

	convDir, convErr := EnsureConverter()
	convReady := convErr == nil && convDir != ""
	quantizer, qErr := QuantizerPath()
	quantReady := qErr == nil && quantizer != ""

	var unslothPy, llamacppPy *PythonInfo
	for i := range pythons {
		if unslothPy == nil && pythons[i].hasUnslothDeps() {
			unslothPy = &pythons[i]
		}
		if llamacppPy == nil && pythons[i].hasLlamaCppDeps() {
			llamacppPy = &pythons[i]
		}
	}

	unsloth := EngineStatus{ID: EngineUnsloth, Name: "Unsloth"}
	switch {
	case unslothPy != nil:
		unsloth.Available = true
		unsloth.Version = unslothPy.UnslothVersion
		unsloth.Python = unslothPy.Path
		unsloth.Detail = fmt.Sprintf("Unsloth %s · Python %s%s", unslothPy.UnslothVersion, unslothPy.Version, bundledSuffix(unslothPy))
	case len(pythons) == 0:
		unsloth.Detail = "未检测到 Python 环境，请先安装 Python 与 Unsloth"
	default:
		unsloth.Detail = "检测到 Python，但未安装 Unsloth（可执行 pip install unsloth，或设置 OLLAMAX_PYTHON 指向已安装的 Python）"
	}

	llamacpp := EngineStatus{ID: EngineLlamaCpp, Name: "llama.cpp 内置"}
	switch {
	case !convReady:
		llamacpp.Detail = "内置转换脚本不可用：" + errString(convErr)
	case !quantReady:
		llamacpp.Detail = "未找到 llama-quantize：" + errString(qErr)
	case llamacppPy == nil:
		llamacpp.Detail = "未找到含 torch / safetensors / numpy 的 Python 环境"
	default:
		llamacpp.Available = true
		llamacpp.Version = ConverterVersion
		llamacpp.Python = llamacppPy.Path
		llamacpp.Detail = fmt.Sprintf("llama.cpp %s 转换脚本 + llama-quantize · Python %s%s", ConverterVersion, llamacppPy.Version, bundledSuffix(llamacppPy))
		if !llamacppPy.HasTransformers {
			llamacpp.Detail += "（缺少 transformers，部分模型可能失败）"
		}
	}

	recommended := EngineLlamaCpp
	if unsloth.Available {
		recommended = EngineUnsloth
	}
	env := Environment{
		Engines:        []EngineStatus{unsloth, llamacpp},
		Recommended:    recommended,
		ConverterDir:   convDir,
		ConverterReady: convReady,
		Quantizer:      quantizer,
		QuantizerReady: quantReady,
		Pythons:        pythons,
		Quantizations:  Quantizations,
		Platform:       runtime.GOOS + "/" + runtime.GOARCH,
	}
	envMu.Lock()
	envCache = &env
	envCachedAt = time.Now()
	envMu.Unlock()
	return env
}

func bundledSuffix(p *PythonInfo) string {
	if p != nil && p.Bundled {
		return "（内置运行时）"
	}
	return ""
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// pythonForEngine picks the interpreter for an engine from a fresh Detect.
func pythonForEngine(env Environment, engine string) (*PythonInfo, *EngineStatus) {
	for i := range env.Engines {
		if env.Engines[i].ID == engine {
			if !env.Engines[i].Available {
				return nil, &env.Engines[i]
			}
			for j := range env.Pythons {
				if env.Pythons[j].Path == env.Engines[i].Python {
					return &env.Pythons[j], &env.Engines[i]
				}
			}
			return nil, &env.Engines[i]
		}
	}
	return nil, nil
}

// ---------------------------------------------------------------------------
// Input inspection
// ---------------------------------------------------------------------------

// InspectResult describes a conversion input (HF model directory or .gguf).
type InspectResult struct {
	Path         string `json:"path"`
	IsDir        bool   `json:"isDir"`
	IsGGUF       bool   `json:"isGGUF"`
	LooksLikeHF  bool   `json:"looksLikeHF"`
	ModelName    string `json:"modelName"`
	Architecture string `json:"architecture,omitempty"`
	ModelType    string `json:"modelType,omitempty"`
	Dtype        string `json:"dtype,omitempty"`
	Format       string `json:"format,omitempty"`
	TotalBytes   int64  `json:"totalBytes"`
	FileCount    int    `json:"fileCount"`
	ShardCount   int    `json:"shardCount,omitempty"`
	Warning      string `json:"warning,omitempty"`
}

var shardNamePattern = regexp.MustCompile(`(?i)^(.+)-(\d{5})-of-(\d{5})\.(safetensors|bin|pt|pth)$`)

// Inspect validates a conversion input path and summarizes its contents.
func Inspect(path string) (InspectResult, error) {
	raw := strings.TrimSpace(strings.Trim(path, `"`))
	if raw == "" {
		return InspectResult{}, errors.New("请输入模型目录或 GGUF 文件路径")
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return InspectResult{}, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return InspectResult{}, fmt.Errorf("路径不存在: %s", abs)
		}
		return InspectResult{}, err
	}
	res := InspectResult{Path: abs, IsDir: st.IsDir()}
	if !st.IsDir() {
		if !strings.EqualFold(filepath.Ext(abs), ".gguf") {
			return InspectResult{}, errors.New("仅支持 HuggingFace 模型目录或 .gguf 文件")
		}
		f, err := os.Open(abs)
		if err != nil {
			return InspectResult{}, err
		}
		magic := make([]byte, 4)
		_, rerr := f.Read(magic)
		f.Close()
		if rerr != nil || string(magic) != "GGUF" {
			return InspectResult{}, errors.New("不是有效的 GGUF 文件（缺少 GGUF 文件头）")
		}
		res.IsGGUF = true
		res.Format = "gguf"
		res.ModelName = strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
		res.TotalBytes = st.Size()
		res.FileCount = 1
		return res, nil
	}

	res.ModelName = filepath.Base(abs)
	cfgPath := filepath.Join(abs, "config.json")
	cfg, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return InspectResult{}, errors.New("目录中没有 config.json：这不是 HuggingFace 格式的模型目录")
		}
		return InspectResult{}, err
	}
	var parsed struct {
		Architectures []string `json:"architectures"`
		ModelType     string   `json:"model_type"`
		TorchDtype    string   `json:"torch_dtype"`
		Dtype         string   `json:"dtype"`
	}
	if err := json.Unmarshal(cfg, &parsed); err != nil {
		return InspectResult{}, fmt.Errorf("config.json 解析失败: %w", err)
	}
	if len(parsed.Architectures) > 0 {
		res.Architecture = parsed.Architectures[0]
	}
	res.ModelType = parsed.ModelType
	res.Dtype = parsed.TorchDtype
	if res.Dtype == "" {
		res.Dtype = parsed.Dtype
	}

	entries, err := os.ReadDir(abs)
	if err != nil {
		return InspectResult{}, err
	}
	weights := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		switch {
		case strings.HasSuffix(lower, ".safetensors"):
			res.Format = "safetensors"
			if info, err := entry.Info(); err == nil {
				res.TotalBytes += info.Size()
			}
			weights++
			if shardNamePattern.MatchString(name) {
				res.ShardCount++
			}
		case strings.HasSuffix(lower, ".bin"), strings.HasSuffix(lower, ".pt"), strings.HasSuffix(lower, ".pth"):
			if res.Format == "" {
				res.Format = "pytorch"
			}
			if info, err := entry.Info(); err == nil {
				res.TotalBytes += info.Size()
			}
			weights++
			if shardNamePattern.MatchString(name) {
				res.ShardCount++
			}
		}
	}
	res.FileCount = weights
	if weights == 0 {
		return res, errors.New("目录中没有找到模型权重文件（.safetensors / .bin / .pt）")
	}
	res.LooksLikeHF = true
	if res.ShardCount == 1 {
		res.ShardCount = 0
	}
	return res, nil
}
