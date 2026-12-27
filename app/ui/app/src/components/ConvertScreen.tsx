import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowPathIcon,
  ArrowsRightLeftIcon,
  CheckCircleIcon,
  DocumentIcon,
  FolderOpenIcon,
  XCircleIcon,
} from "@heroicons/react/24/outline";
import { Button } from "@/components/ui/button";
import CopyButton from "@/components/CopyButton";
import { GGUFModelImportForm } from "@/components/GGUFModelImportForm";
import { t } from "@/i18n";
import { formatFileSize, sanitizeModelToken } from "@/lib/ggufImport";
import {
  cancelConverterJob,
  getConverterJob,
  getConverterStatus,
  getPaths,
  importLocalGGUF,
  inspectConverterInput,
  listHFDownloads,
  savePaths,
  startConverterJob,
  type ConverterEnvironment,
  type ConverterInspect,
  type ConverterJob,
} from "@/api";

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function baseName(path: string): string {
  const idx = Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\"));
  return idx >= 0 ? path.slice(idx + 1) : path;
}

function ConvertJobPanel({
  jobId,
  onReset,
}: {
  jobId: string;
  onReset: () => void;
}) {
  const [importFile, setImportFile] = useState<string | null>(null);
  const [logsExpanded, setLogsExpanded] = useState(false);
  const logRef = useRef<HTMLPreElement>(null);
  const jobQuery = useQuery({
    queryKey: ["converter", "job", jobId],
    queryFn: () => getConverterJob(jobId),
    refetchInterval: (query) => {
      const data = query.state.data as ConverterJob | undefined;
      return data && data.status === "running" ? 1000 : false;
    },
  });
  const job = jobQuery.data;
  const queryClient = useQueryClient();
  const cancelMutation = useMutation({
    mutationFn: () => cancelConverterJob(jobId),
    onSuccess: (next) => {
      queryClient.setQueryData(["converter", "job", jobId], next);
    },
  });

  const logs = job?.logs ?? [];
  const logCount = logs.length;
  useEffect(() => {
    const el = logRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [logCount]);

  if (!job) {
    return (
      <div className="text-sm text-neutral-400">{t("正在加载转换任务…")}</div>
    );
  }

  return (
    <div className="space-y-3 rounded-2xl border border-neutral-200 p-4 dark:border-neutral-700">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium text-neutral-900 dark:text-white">
          {job.modelName}
        </span>
        <span className="text-xs text-neutral-400">
          {job.engine === "unsloth" ? "Unsloth" : "llama.cpp"} →{" "}
          {job.quant.toUpperCase()}
        </span>
        {job.status === "running" && (
          <span className="ml-auto flex items-center gap-2 text-xs text-blue-600 dark:text-blue-400">
            <ArrowPathIcon className="h-4 w-4 animate-spin" />
            {t("转换中")}
          </span>
        )}
        {job.status === "done" && (
          <span className="ml-auto flex items-center gap-1 text-xs text-emerald-600 dark:text-emerald-400">
            <CheckCircleIcon className="h-4 w-4" />
            {t("转换完成")}
          </span>
        )}
        {job.status === "error" && (
          <span className="ml-auto flex items-center gap-1 text-xs text-rose-500">
            <XCircleIcon className="h-4 w-4" />
            {job.error || t("转换失败")}
          </span>
        )}
        {job.status === "canceled" && (
          <span className="ml-auto text-xs text-neutral-400">
            {t("已取消")}
          </span>
        )}
      </div>

      <div>
        <div className="h-2 w-full overflow-hidden rounded-full bg-neutral-200 dark:bg-neutral-800">
          <div
            className={`h-full rounded-full transition-all duration-500 ${
              job.status === "error"
                ? "bg-rose-500"
                : job.status === "done"
                  ? "bg-emerald-500"
                  : "bg-blue-500"
            }`}
            style={{ width: `${Math.max(2, Math.min(100, job.progress))}%` }}
          />
        </div>
        <div className="mt-1.5 flex flex-wrap items-center gap-x-3 text-xs text-neutral-500 dark:text-neutral-400">
          <span>{job.phase}</span>
          <span>{job.progress}%</span>
          <span>
            {t("已用时")} {job.elapsedSeconds.toFixed(0)}s
          </span>
          {job.status === "running" && (
            <Button
              type="button"
              outline
              className="ml-auto"
              disabled={cancelMutation.isPending}
              onClick={() => cancelMutation.mutate()}
            >
              {t("取消转换")}
            </Button>
          )}
        </div>
      </div>

      {job.status === "done" && job.outputs && job.outputs.length > 0 && (
        <div className="space-y-2">
          <div className="flex flex-wrap items-center gap-2 rounded-xl bg-neutral-50 px-3 py-2 text-xs dark:bg-neutral-900">
            <span className="text-neutral-500">{t("输出目录")}</span>
            <code className="min-w-0 flex-1 break-all font-mono">
              {job.outputDir}
            </code>
            <CopyButton content={job.outputDir} size="md" />
          </div>
          {job.outputs.map((out) => (
            <div key={out.path}>
              <div className="flex items-center gap-2">
                <span className="min-w-0 flex-1 truncate text-sm font-medium">
                  {baseName(out.path)}
                </span>
                <span className="shrink-0 text-xs text-neutral-400">
                  {formatFileSize(out.size)}
                </span>
                {importFile !== out.path && (
                  <Button type="button" onClick={() => setImportFile(out.path)}>
                    {t("导入为模型")}
                  </Button>
                )}
              </div>
              {importFile === out.path && (
                <GGUFModelImportForm
                  filePath={out.path}
                  defaultAuthor="local"
                  submit={(args) =>
                    importLocalGGUF({ path: out.path, ...args })
                  }
                  onClose={() => setImportFile(null)}
                />
              )}
            </div>
          ))}
          <div>
            <Button type="button" outline onClick={onReset}>
              {t("再转一个")}
            </Button>
          </div>
        </div>
      )}

      <div>
        <div className="mb-1 flex items-center justify-between text-xs text-neutral-500">
          <span>{t("转换日志")}</span>
          <button
            type="button"
            className="text-blue-600 hover:underline dark:text-blue-400"
            onClick={() => setLogsExpanded((v) => !v)}
          >
            {logsExpanded ? t("收起日志") : t("展开日志")}
          </button>
        </div>
        <pre
          ref={logRef}
          className={`overflow-auto rounded-xl bg-neutral-950 p-3 text-[11px] leading-relaxed whitespace-pre-wrap text-neutral-200 ${
            logsExpanded ? "max-h-96" : "max-h-36"
          }`}
        >
          {logs.length > 0 ? logs.join("\n") : t("等待日志输出…")}
        </pre>
      </div>
    </div>
  );
}

export function ConvertScreen({
  initialInput = "",
}: {
  initialInput?: string;
}) {
  const [input, setInput] = useState(initialInput);
  const [inspectResult, setInspectResult] = useState<ConverterInspect | null>(
    null,
  );
  const [inspectError, setInspectError] = useState<string | null>(null);
  const [engine, setEngine] = useState<string>("");
  const [quant, setQuant] = useState("q4_k_m");
  const [modelName, setModelName] = useState("");
  const [actionError, setActionError] = useState<string | null>(null);
  const [activeJobId, setActiveJobId] = useState<string | null>(null);
  const [outputDir, setOutputDir] = useState("");
  const lastAutoInspect = useRef("");
  const queryClient = useQueryClient();
  const pathsQuery = useQuery({ queryKey: ["paths"], queryFn: getPaths });

  useEffect(() => {
    if (pathsQuery.data && !outputDir) {
      setOutputDir(pathsQuery.data.converterOutputDir);
    }
  }, [pathsQuery.data, outputDir]);

  const browseOutputDir = async () => {
    const dir = await window.webview?.selectConvertDirectory?.();
    if (dir) setOutputDir(dir);
  };

  const statusQuery = useQuery({
    queryKey: ["converter", "status"],
    queryFn: () => getConverterStatus(),
    staleTime: 30_000,
  });
  const env: ConverterEnvironment | undefined = statusQuery.data;

  useEffect(() => {
    if (env && !engine) {
      setEngine(env.recommended);
    }
  }, [env, engine]);

  const hfQuery = useQuery({
    queryKey: ["hf", "downloads", "recent"],
    queryFn: listHFDownloads,
    staleTime: 30_000,
  });
  const recentDirs = (hfQuery.data ?? [])
    .filter((job) => job.status === "done")
    .map((job) => ({ repo: job.repo, dir: job.destDir }))
    .filter(
      (item, index, arr) =>
        arr.findIndex((other) => other.dir === item.dir) === index,
    )
    .slice(0, 4);

  const inspectMutation = useMutation({
    mutationFn: (value: string) => inspectConverterInput(value),
    onSuccess: (res) => {
      setInspectResult(res);
      setInspectError(null);
      setActionError(null);
      const guess = sanitizeModelToken(res.modelName);
      if (guess) setModelName(guess);
      if (res.isGGUF && engine === "unsloth") {
        setEngine("llamacpp");
      }
    },
    onError: (err) => {
      setInspectResult(null);
      setInspectError(errorText(err));
    },
  });

  useEffect(() => {
    const value = initialInput.trim();
    if (value && lastAutoInspect.current !== value) {
      lastAutoInspect.current = value;
      setInput(value);
      inspectMutation.mutate(value);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [initialInput]);

  const startMutation = useMutation({
    mutationFn: () =>
      startConverterJob({
        engine: engine || "llamacpp",
        input,
        quant,
        modelName: modelName.trim() || undefined,
        outputDir: outputDir.trim() || undefined,
      }),
    onSuccess: (job) => {
      setActionError(null);
      setActiveJobId(job.id);
      if (outputDir.trim()) {
        void savePaths({ converterOutputDir: outputDir.trim() }).then(() =>
          queryClient.invalidateQueries({ queryKey: ["paths"] }),
        );
      }
    },
    onError: (err) => setActionError(errorText(err)),
  });

  const refreshStatus = () => {
    void getConverterStatus(true).then(() => statusQuery.refetch());
  };

  const runInspect = () => {
    const value = input.trim();
    if (!value) return;
    inspectMutation.mutate(value);
  };

  const pickRecent = (dir: string) => {
    setInput(dir);
    setInspectResult(null);
    setInspectError(null);
    inspectMutation.mutate(dir);
  };

  const browseDirectory = async () => {
    const dir = await window.webview?.selectConvertDirectory?.();
    if (dir) pickRecent(dir);
  };

  const browseGGUF = async () => {
    const file = await window.webview?.selectConvertGGUF?.();
    if (file) pickRecent(file);
  };

  const currentEngineStatus = env?.engines.find((e) => e.id === engine);

  return (
    <div className="mx-auto w-full max-w-4xl space-y-5 px-6 py-8">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h2 className="flex items-center gap-2 text-lg font-semibold text-neutral-900 dark:text-white">
            <ArrowsRightLeftIcon className="h-5 w-5" />
            {t("格式转换 · GGUF")}
          </h2>
          <p className="mt-1 text-sm text-neutral-500 dark:text-neutral-400">
            {t(
              "把 HuggingFace 权重（FP16/BF16 等）或已有 GGUF 转成 GGUF 模型，内置 Unsloth 转换引擎",
            )}
          </p>
        </div>
        <Button
          type="button"
          outline
          disabled={statusQuery.isFetching}
          onClick={refreshStatus}
        >
          <ArrowPathIcon
            className={`h-4 w-4 ${statusQuery.isFetching ? "animate-spin" : ""}`}
          />
          {t("重新检测环境")}
        </Button>
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        {(env?.engines ?? []).map((e) => {
          const blockedByGGUF = !!inspectResult?.isGGUF && e.id === "unsloth";
          const disabled = !e.available || blockedByGGUF;
          const selected = engine === e.id;
          return (
            <button
              key={e.id}
              type="button"
              disabled={disabled}
              onClick={() => setEngine(e.id)}
              className={`rounded-2xl border p-3 text-left transition-colors ${
                selected
                  ? "border-blue-400 bg-blue-50/60 dark:border-blue-500 dark:bg-blue-950/30"
                  : "border-neutral-200 dark:border-neutral-700"
              } ${disabled ? "cursor-not-allowed opacity-60" : "cursor-pointer"}`}
            >
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-medium text-neutral-900 dark:text-white">
                  {e.name}
                </span>
                {e.version && (
                  <span className="text-xs text-neutral-400">v{e.version}</span>
                )}
                {env?.recommended === e.id && (
                  <span className="rounded-full bg-blue-100 px-2 py-0.5 text-xs text-blue-700 dark:bg-blue-900/50 dark:text-blue-300">
                    {t("推荐")}
                  </span>
                )}
                <span
                  className={`ml-auto flex items-center gap-1 text-xs ${
                    e.available
                      ? "text-emerald-600 dark:text-emerald-400"
                      : "text-neutral-400"
                  }`}
                >
                  {e.available ? (
                    <CheckCircleIcon className="h-4 w-4" />
                  ) : (
                    <XCircleIcon className="h-4 w-4" />
                  )}
                  {e.available ? t("可用") : t("不可用")}
                </span>
              </div>
              <div className="mt-1.5 text-xs text-neutral-500 dark:text-neutral-400">
                {blockedByGGUF
                  ? t(
                      "输入已是 GGUF 文件，Unsloth 引擎只处理 HuggingFace 权重目录，请用 llama.cpp 引擎重新量化",
                    )
                  : e.detail}
              </div>
            </button>
          );
        })}
      </div>

      <div className="space-y-3 rounded-2xl border border-neutral-200 p-4 dark:border-neutral-700">
        <div className="text-sm font-medium text-neutral-900 dark:text-white">
          {t("输入模型")}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <input
            className="min-w-0 flex-1 rounded-lg border border-neutral-200 bg-transparent px-3 py-2 text-sm text-neutral-900 outline-none focus:border-blue-400 dark:border-neutral-700 dark:text-white"
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") runInspect();
            }}
            placeholder={t(
              "本地模型目录或 .gguf 文件路径，例如 D:\\models\\Qwen3-0.6B",
            )}
          />
          {window.webview?.selectConvertDirectory && (
            <Button
              type="button"
              outline
              onClick={() => void browseDirectory()}
            >
              <FolderOpenIcon className="h-4 w-4" />
              {t("浏览文件夹")}
            </Button>
          )}
          {window.webview?.selectConvertGGUF && (
            <Button type="button" outline onClick={() => void browseGGUF()}>
              <DocumentIcon className="h-4 w-4" />
              {t("选择 GGUF 文件")}
            </Button>
          )}
          <Button
            type="button"
            outline
            disabled={!input.trim() || inspectMutation.isPending}
            onClick={runInspect}
          >
            {t("检测")}
          </Button>
        </div>
        {recentDirs.length > 0 && (
          <div className="flex flex-wrap items-center gap-2 text-xs text-neutral-500">
            <span>{t("最近下载：")}</span>
            {recentDirs.map((item) => (
              <button
                key={item.dir}
                type="button"
                className="rounded-full border border-neutral-200 px-2 py-1 hover:bg-neutral-100 dark:border-neutral-700 dark:hover:bg-neutral-800"
                title={item.dir}
                onClick={() => pickRecent(item.dir)}
              >
                {item.repo}
              </button>
            ))}
          </div>
        )}
        {inspectError && (
          <div className="rounded-xl bg-rose-50 px-3 py-2 text-sm text-rose-600 dark:bg-rose-950/30 dark:text-rose-300">
            {inspectError}
          </div>
        )}
        {inspectResult && (
          <div className="rounded-xl bg-neutral-50 px-3 py-2 text-xs text-neutral-600 dark:bg-neutral-900 dark:text-neutral-300">
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
              <span className="font-medium text-neutral-900 dark:text-white">
                {inspectResult.modelName}
              </span>
              <span>
                {inspectResult.isGGUF
                  ? "GGUF"
                  : `${inspectResult.format || t("未知格式")} · ${
                      inspectResult.dtype || t("未知精度")
                    }`}
              </span>
              {inspectResult.architecture && (
                <span>{inspectResult.architecture}</span>
              )}
              <span>{formatFileSize(inspectResult.totalBytes)}</span>
              {inspectResult.fileCount > 0 && (
                <span>
                  {inspectResult.fileCount} {t("个权重文件")}
                  {inspectResult.shardCount
                    ? ` (${inspectResult.shardCount} ${t("分片")})`
                    : ""}
                </span>
              )}
            </div>
          </div>
        )}
      </div>

      <div className="space-y-3 rounded-2xl border border-neutral-200 p-4 dark:border-neutral-700">
        <div className="text-sm font-medium text-neutral-900 dark:text-white">
          {t("输出设置")}
        </div>
        <div>
          <div className="mb-1.5 text-xs text-neutral-500">
            {t("目标格式（量化）")}
          </div>
          <div className="flex flex-wrap gap-1.5">
            {(env?.quantizations ?? []).map((q) => (
              <button
                key={q}
                type="button"
                onClick={() => setQuant(q)}
                className={`rounded-lg border px-2.5 py-1.5 text-xs font-medium uppercase ${
                  quant === q
                    ? "border-blue-400 bg-blue-50 text-blue-700 dark:border-blue-500 dark:bg-blue-950/40 dark:text-blue-300"
                    : "border-neutral-200 text-neutral-600 hover:bg-neutral-50 dark:border-neutral-700 dark:text-neutral-300 dark:hover:bg-neutral-800"
                }`}
              >
                {q}
                {q === "q4_k_m" && (
                  <span className="ml-1 text-[10px] normal-case opacity-70">
                    {t("推荐")}
                  </span>
                )}
              </button>
            ))}
          </div>
        </div>
        <div>
          <div className="mb-1 text-xs text-neutral-500">{t("输出目录")}</div>
          <div className="flex flex-wrap items-center gap-2">
            <input
              className="min-w-0 flex-1 rounded-lg border border-neutral-200 bg-transparent px-3 py-1.5 font-mono text-xs text-neutral-900 dark:border-neutral-700 dark:text-white"
              value={outputDir}
              onChange={(e) => setOutputDir(e.target.value)}
              placeholder={pathsQuery.data?.defaultConverterOutputDir}
            />
            {window.webview?.selectConvertDirectory && (
              <Button
                type="button"
                outline
                onClick={() => void browseOutputDir()}
              >
                <FolderOpenIcon className="h-4 w-4" />
                {t("浏览")}
              </Button>
            )}
          </div>
        </div>
        <label className="block text-xs text-neutral-500">
          {t("输出模型名称")}
          <input
            className="mt-1 w-full max-w-sm rounded-lg border border-neutral-200 bg-transparent px-3 py-1.5 text-sm text-neutral-900 dark:border-neutral-700 dark:text-white"
            value={modelName}
            onChange={(e) => setModelName(e.target.value)}
            placeholder="model-name"
          />
        </label>
        <div className="text-xs text-neutral-500">
          {t("输出文件：")}
          <code className="font-mono">
            {(sanitizeModelToken(modelName) || "model") +
              "." +
              quant.toUpperCase() +
              ".gguf"}
          </code>
        </div>
        {actionError && (
          <div className="rounded-xl bg-rose-50 px-3 py-2 text-sm text-rose-600 dark:bg-rose-950/30 dark:text-rose-300">
            {actionError}
          </div>
        )}
        <div className="flex flex-wrap items-center gap-3">
          <Button
            type="button"
            disabled={
              !input.trim() ||
              startMutation.isPending ||
              !env ||
              !currentEngineStatus?.available
            }
            onClick={() => startMutation.mutate()}
          >
            {startMutation.isPending ? t("正在启动…") : t("开始转换")}
          </Button>
          {env && !currentEngineStatus?.available && (
            <span className="text-xs text-neutral-400">
              {t("当前所选引擎不可用，请检查上方环境状态")}
            </span>
          )}
        </div>
      </div>

      {activeJobId && (
        <ConvertJobPanel
          jobId={activeJobId}
          onReset={() => {
            setActiveJobId(null);
            setInspectResult(null);
            setInspectError(null);
          }}
        />
      )}
    </div>
  );
}
