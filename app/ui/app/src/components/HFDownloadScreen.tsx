import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ArrowPathIcon,
  CheckCircleIcon,
  CloudArrowDownIcon,
  FolderOpenIcon,
  LinkIcon,
  PauseIcon,
  PlayIcon,
  XCircleIcon,
} from "@heroicons/react/24/outline";
import { Button } from "@/components/ui/button";
import { Link } from "@/components/ui/link";
import CopyButton from "@/components/CopyButton";
import { GGUFModelImportForm } from "@/components/GGUFModelImportForm";
import { t } from "@/i18n";
import { formatFileSize, sanitizeAuthor } from "@/lib/ggufImport";
import {
  getHFDownload,
  getPaths,
  importHFDownload,
  listHFFiles,
  pauseHFDownload,
  resolveHFMirror,
  resumeHFDownload,
  savePaths,
  startHFDownload,
  type HFFilesResponse,
  type HFJob,
  type HFMirrorCheck,
  type HFResolution,
} from "@/api";

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function baseName(path: string): string {
  const idx = path.lastIndexOf("/");
  return idx >= 0 ? path.slice(idx + 1) : path;
}

function MirrorRow({
  check,
  recommended,
}: {
  check: HFMirrorCheck;
  recommended: boolean;
}) {
  return (
    <div
      className={`flex flex-wrap items-center gap-x-4 gap-y-1 rounded-xl border px-3 py-2 text-sm ${
        recommended
          ? "border-emerald-300 bg-emerald-50/60 dark:border-emerald-800 dark:bg-emerald-950/30"
          : "border-neutral-200 dark:border-neutral-700"
      }`}
    >
      <div className="flex min-w-0 flex-1 items-center gap-2">
        {check.ok ? (
          <CheckCircleIcon className="h-4 w-4 shrink-0 text-emerald-500" />
        ) : (
          <XCircleIcon className="h-4 w-4 shrink-0 text-neutral-400" />
        )}
        <span className="font-medium text-neutral-900 dark:text-white">
          {check.mirror.name}
        </span>
        <span className="truncate text-xs text-neutral-400">
          {check.mirror.baseUrl}
        </span>
        {recommended && (
          <span className="shrink-0 rounded-full bg-emerald-100 px-2 py-0.5 text-xs text-emerald-700 dark:bg-emerald-900/50 dark:text-emerald-300">
            {t("推荐")}
          </span>
        )}
      </div>
      <div className="flex shrink-0 items-center gap-3 text-xs text-neutral-500 dark:text-neutral-400">
        {check.ok ? (
          <>
            <span>
              {t("延迟")} {check.latencyMs} ms
            </span>
            {!!check.speedBps && (
              <span>{formatFileSize(check.speedBps)}/s</span>
            )}
          </>
        ) : (
          <span className="text-rose-500">{check.error || t("无法访问")}</span>
        )}
      </div>
    </div>
  );
}

function JobPanel({ jobId }: { jobId: string }) {
  const [importingFile, setImportingFile] = useState<string | null>(null);
  const queryClient = useQueryClient();
  const jobQuery = useQuery({
    queryKey: ["hf", "job", jobId],
    queryFn: () => getHFDownload(jobId),
    refetchInterval: (query) => {
      const data = query.state.data as HFJob | undefined;
      return data && data.status === "downloading" ? 500 : false;
    },
  });
  const job = jobQuery.data;

  const pauseMutation = useMutation({
    mutationFn: () => pauseHFDownload(jobId),
    onSuccess: (next) => {
      queryClient.setQueryData(["hf", "job", jobId], next);
    },
  });
  const resumeMutation = useMutation({
    mutationFn: () => resumeHFDownload(jobId),
    onSuccess: (next) => {
      queryClient.setQueryData(["hf", "job", jobId], next);
      void queryClient.invalidateQueries({ queryKey: ["hf", "job", jobId] });
    },
  });

  if (!job) {
    return (
      <div className="text-sm text-neutral-400">{t("正在加载下载任务…")}</div>
    );
  }
  const percent =
    job.total > 0 ? Math.min(100, (job.downloaded / job.total) * 100) : 0;
  const ggufFiles = job.files
    .filter((f) => /\.gguf$/i.test(f.path) && f.status === "done")
    .map((f) => f.path);
  const author = sanitizeAuthor(job.repo.split("/")[0] || "") || "local";

  return (
    <div className="space-y-3 rounded-2xl border border-neutral-200 p-4 dark:border-neutral-700">
      <div className="flex flex-wrap items-center gap-2">
        <CloudArrowDownIcon className="h-5 w-5 text-neutral-400" />
        <span className="font-medium text-neutral-900 dark:text-white">
          {job.repo}
        </span>
        <span className="text-xs text-neutral-400">
          {(job.mirrorNames?.length
            ? job.mirrorNames.join(" + ")
            : job.mirrorName) || job.mirrorName}{" "}
          · {job.connections} {t("线程")}
        </span>
        <div className="ml-auto flex items-center gap-2">
          {job.status === "downloading" && (
            <Button
              type="button"
              outline
              disabled={pauseMutation.isPending}
              onClick={() => pauseMutation.mutate()}
            >
              <PauseIcon className="h-4 w-4" />
              {t("暂停")}
            </Button>
          )}
          {job.status === "paused" && (
            <Button
              type="button"
              disabled={resumeMutation.isPending}
              onClick={() => resumeMutation.mutate()}
            >
              <PlayIcon className="h-4 w-4" />
              {t("继续")}
            </Button>
          )}
        </div>
      </div>

      <div>
        <div className="h-2 w-full overflow-hidden rounded-full bg-neutral-200 dark:bg-neutral-800">
          <div
            className={`h-full rounded-full transition-all duration-300 ${
              job.status === "error"
                ? "bg-rose-500"
                : job.status === "done"
                  ? "bg-emerald-500"
                  : "bg-blue-500"
            }`}
            style={{ width: `${percent}%` }}
          />
        </div>
        <div className="mt-1.5 flex flex-wrap items-center gap-x-3 text-xs text-neutral-500 dark:text-neutral-400">
          <span>
            {formatFileSize(job.downloaded)} / {formatFileSize(job.total)}
          </span>
          {job.status === "downloading" && (
            <span>{formatFileSize(job.speed)}/s</span>
          )}
          {job.status === "paused" && <span>{t("已暂停")}</span>}
          {job.status === "done" && <span>{t("已完成")}</span>}
          {job.status === "error" && (
            <span className="text-rose-500">{job.error || t("下载失败")}</span>
          )}
        </div>
      </div>

      <div className="max-h-64 space-y-1 overflow-y-auto text-xs">
        {job.files.map((f) => (
          <div
            key={f.path}
            className="flex items-center gap-2 rounded-lg bg-neutral-50 px-2 py-1 dark:bg-neutral-900"
          >
            <span className="min-w-0 flex-1 truncate font-mono">{f.path}</span>
            <span className="shrink-0 text-neutral-400">
              {f.status === "done"
                ? formatFileSize(f.size)
                : `${formatFileSize(f.downloaded)} / ${formatFileSize(f.size)}`}
            </span>
            <span
              className={`shrink-0 ${
                f.status === "done"
                  ? "text-emerald-500"
                  : f.status === "error"
                    ? "text-rose-500"
                    : "text-neutral-400"
              }`}
            >
              {f.status === "done"
                ? t("完成")
                : f.status === "downloading"
                  ? t("下载中")
                  : f.status === "error"
                    ? t("失败")
                    : t("等待中")}
            </span>
          </div>
        ))}
      </div>

      {job.status === "done" && (
        <div className="space-y-2">
          <div className="flex flex-wrap items-center gap-2 rounded-xl bg-neutral-50 px-3 py-2 text-xs dark:bg-neutral-900">
            <span className="text-neutral-500">{t("保存位置")}</span>
            <code className="min-w-0 flex-1 break-all font-mono">
              {job.destDir}
            </code>
            <CopyButton content={job.destDir} size="md" />
          </div>
          {ggufFiles.length > 0 ? (
            <div className="space-y-2">
              {ggufFiles.map((path) => (
                <div key={path}>
                  <div className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 truncate text-sm font-medium">
                      {baseName(path)}
                    </span>
                    {importingFile !== path && (
                      <Button
                        type="button"
                        onClick={() => setImportingFile(path)}
                      >
                        {t("导入为模型")}
                      </Button>
                    )}
                  </div>
                  {importingFile === path && (
                    <GGUFModelImportForm
                      filePath={path}
                      defaultAuthor={author}
                      submit={(args) =>
                        importHFDownload(job.id, { path, ...args })
                      }
                      onClose={() => setImportingFile(null)}
                    />
                  )}
                </div>
              ))}
            </div>
          ) : (
            <div className="flex flex-wrap items-center gap-3 rounded-xl bg-blue-50 px-3 py-2 text-sm text-blue-700 dark:bg-blue-950/30 dark:text-blue-300">
              <span>
                {t("下载完成。该仓库是原始权重（非 GGUF），可以接着转换：")}
              </span>
              <Link
                to="/convert"
                search={{ input: job.destDir }}
                className="inline-flex items-center gap-1 rounded-lg bg-blue-600 px-2.5 py-1.5 text-xs font-medium text-white hover:bg-blue-700"
              >
                {t("用 Unsloth 转成 GGUF")}
              </Link>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

export function HFDownloadScreen() {
  const [url, setUrl] = useState("");
  const [resolution, setResolution] = useState<HFResolution | null>(null);
  const [filesResp, setFilesResp] = useState<HFFilesResponse | null>(null);
  const [filesError, setFilesError] = useState<string | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [connections, setConnections] = useState(16);
  const [actionError, setActionError] = useState<string | null>(null);
  const [activeJobId, setActiveJobId] = useState<string | null>(null);
  const [destDir, setDestDir] = useState("");
  const queryClient = useQueryClient();
  const pathsQuery = useQuery({ queryKey: ["paths"], queryFn: getPaths });

  useEffect(() => {
    if (pathsQuery.data && !destDir) {
      setDestDir(pathsQuery.data.hfDownloadsDir);
    }
  }, [pathsQuery.data, destDir]);

  const browseDestDir = async () => {
    const dir = await window.webview?.selectConvertDirectory?.();
    if (dir) setDestDir(dir);
  };

  const resolveMutation = useMutation({
    onMutate: () => {
      // Hide results from a previous link while the new probe is running so a
      // stale file list can never be submitted with the new URL.
      setResolution(null);
      setFilesResp(null);
      setFilesError(null);
      setSelected([]);
      setActiveJobId(null);
      setActionError(null);
    },
    mutationFn: async (link: string) => {
      const res = await resolveHFMirror(link);
      let files: HFFilesResponse | null = null;
      let ferr: string | null = null;
      if (res.suggested) {
        try {
          files = await listHFFiles(link, res.suggested.mirror.id);
        } catch (err) {
          ferr = errorText(err);
        }
      }
      return { res, files, ferr };
    },
    onSuccess: ({ res, files, ferr }) => {
      setResolution(res);
      setFilesResp(files);
      setFilesError(ferr);
      setActionError(null);
      setActiveJobId(null);
      if (files) {
        const ggufs = files.ggufFiles ?? [];
        setSelected(
          ggufs.length > 0
            ? ggufs
            : files.files.filter((f) => f.size > 0).map((f) => f.path),
        );
      } else {
        setSelected([]);
      }
    },
    onError: (err) => {
      setResolution(null);
      setFilesResp(null);
      setFilesError(null);
      setSelected([]);
      setActionError(errorText(err));
    },
  });

  const startMutation = useMutation({
    mutationFn: () =>
      startHFDownload({
        url,
        mirror: resolution?.suggested?.mirror.id ?? "",
        files: selected,
        connections,
        destDir: destDir.trim() || undefined,
      }),
    onSuccess: (job) => {
      setActionError(null);
      setActiveJobId(job.id);
      if (destDir.trim()) {
        void savePaths({ hfDownloadsDir: destDir.trim() }).then(() =>
          queryClient.invalidateQueries({ queryKey: ["paths"] }),
        );
      }
    },
    onError: (err) => setActionError(errorText(err)),
  });

  const totalSelectedSize = useMemo(() => {
    if (!filesResp) return 0;
    const set = new Set(selected);
    return filesResp.files
      .filter((f) => set.has(f.path))
      .reduce((sum, f) => sum + f.size, 0);
  }, [filesResp, selected]);

  const allSelected =
    !!filesResp &&
    filesResp.files.length > 0 &&
    selected.length === filesResp.files.length;

  const handleResolve = () => {
    const link = url.trim();
    if (!link) return;
    resolveMutation.mutate(link);
  };

  const toggleSelected = (path: string) => {
    setSelected((prev) =>
      prev.includes(path) ? prev.filter((p) => p !== path) : [...prev, path],
    );
  };

  const toggleAll = () => {
    if (!filesResp) return;
    setSelected(allSelected ? [] : filesResp.files.map((f) => f.path));
  };

  return (
    <div className="mx-auto w-full max-w-4xl space-y-5 px-6 py-8">
      <div>
        <h2 className="flex items-center gap-2 text-lg font-semibold text-neutral-900 dark:text-white">
          <LinkIcon className="h-5 w-5" />
          {t("HF 镜像下载")}
        </h2>
        <p className="mt-1 text-sm text-neutral-500 dark:text-neutral-400">
          {t(
            "粘贴 Hugging Face 模型链接，内置 aria2 自动探测镜像并多线程加速下载",
          )}
        </p>
      </div>

      <div className="rounded-2xl border border-neutral-200 p-4 dark:border-neutral-700">
        <div className="flex flex-wrap items-center gap-2">
          <input
            className="min-w-0 flex-1 rounded-lg border border-neutral-200 bg-transparent px-3 py-2 text-sm text-neutral-900 outline-none focus:border-blue-400 dark:border-neutral-700 dark:text-white"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") handleResolve();
            }}
            placeholder={t(
              "粘贴模型链接，例如 https://huggingface.co/Anindya121/Llama-Nova-1B-Chat",
            )}
          />
          <Button
            type="button"
            disabled={!url.trim() || resolveMutation.isPending}
            onClick={handleResolve}
          >
            {resolveMutation.isPending ? (
              <>
                <ArrowPathIcon className="h-4 w-4 animate-spin" />
                {t("正在探测镜像…")}
              </>
            ) : (
              t("解析镜像")
            )}
          </Button>
        </div>
        <div className="mt-3 flex flex-wrap items-center gap-2 text-xs text-neutral-500">
          <span className="shrink-0">{t("保存位置")}</span>
          <input
            className="min-w-0 flex-1 rounded-lg border border-neutral-200 bg-transparent px-2 py-1.5 font-mono text-xs text-neutral-900 dark:border-neutral-700 dark:text-white"
            value={destDir}
            onChange={(e) => setDestDir(e.target.value)}
            placeholder={pathsQuery.data?.defaultHFDownloadsDir}
          />
          {window.webview?.selectConvertDirectory && (
            <Button type="button" outline onClick={() => void browseDestDir()}>
              <FolderOpenIcon className="h-4 w-4" />
              {t("浏览")}
            </Button>
          )}
        </div>
        {actionError && (
          <div className="mt-3 rounded-xl bg-rose-50 px-3 py-2 text-sm text-rose-600 dark:bg-rose-950/30 dark:text-rose-300">
            {actionError}
          </div>
        )}
      </div>

      {resolution && (
        <div className="space-y-3 rounded-2xl border border-neutral-200 p-4 dark:border-neutral-700">
          <div className="text-sm font-medium text-neutral-900 dark:text-white">
            {t("镜像探测结果")}
          </div>
          <div className="space-y-2">
            {resolution.mirrors.map((check) => (
              <MirrorRow
                key={check.mirror.id}
                check={check}
                recommended={
                  resolution.suggested?.mirror.id === check.mirror.id
                }
              />
            ))}
          </div>
          {resolution.suggested ? (
            <div className="flex flex-wrap items-center gap-2 rounded-xl bg-emerald-50 px-3 py-2 text-sm dark:bg-emerald-950/30">
              <span className="text-emerald-700 dark:text-emerald-300">
                {t("解析出的可用链接")}
              </span>
              <a
                href={resolution.suggested.repoUrl}
                target="_blank"
                rel="noreferrer"
                className="min-w-0 flex-1 break-all font-mono text-xs text-emerald-800 underline dark:text-emerald-200"
              >
                {resolution.suggested.repoUrl}
              </a>
              <CopyButton content={resolution.suggested.repoUrl} size="md" />
            </div>
          ) : (
            <div className="rounded-xl bg-amber-50 px-3 py-2 text-sm text-amber-800 dark:bg-amber-950/40 dark:text-amber-200">
              {resolution.message || t("所有镜像均无法访问该仓库")}
            </div>
          )}
          {filesError && (
            <div className="text-sm text-rose-500">{filesError}</div>
          )}
        </div>
      )}

      {filesResp && (
        <div className="space-y-3 rounded-2xl border border-neutral-200 p-4 dark:border-neutral-700">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-medium text-neutral-900 dark:text-white">
              {filesResp.repo}
            </span>
            <span className="text-xs text-neutral-400">
              {filesResp.files.length} {t("个文件")} ·{" "}
              {formatFileSize(filesResp.totalSize)}
            </span>
            <button
              type="button"
              className="ml-auto text-xs text-blue-600 hover:underline dark:text-blue-400"
              onClick={toggleAll}
            >
              {allSelected ? t("全不选") : t("全选")}
            </button>
          </div>
          <div className="max-h-72 space-y-1 overflow-y-auto">
            {filesResp.files.map((f) => (
              <label
                key={f.path}
                className="flex cursor-pointer items-center gap-2 rounded-lg px-2 py-1 text-sm hover:bg-neutral-50 dark:hover:bg-neutral-900"
              >
                <input
                  type="checkbox"
                  className="h-4 w-4 shrink-0"
                  checked={selected.includes(f.path)}
                  onChange={() => toggleSelected(f.path)}
                />
                <span className="min-w-0 flex-1 truncate font-mono text-xs">
                  {f.path}
                </span>
                <span className="shrink-0 text-xs text-neutral-400">
                  {formatFileSize(f.size)}
                </span>
              </label>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <span className="text-xs text-neutral-500">
              {t("已选")} {selected.length} {t("个文件")} ·{" "}
              {formatFileSize(totalSelectedSize)}
            </span>
            <label className="flex items-center gap-1.5 text-xs text-neutral-500">
              {t("线程")}
              <select
                className="rounded-lg border border-neutral-200 bg-transparent px-2 py-1 text-xs dark:border-neutral-700"
                value={connections}
                onChange={(e) => setConnections(Number(e.target.value))}
              >
                {[4, 8, 16, 32].map((n) => (
                  <option key={n} value={n}>
                    {n}
                  </option>
                ))}
              </select>
            </label>
            <Button
              type="button"
              className="ml-auto"
              disabled={selected.length === 0 || startMutation.isPending}
              onClick={() => startMutation.mutate()}
            >
              <CloudArrowDownIcon className="h-4 w-4" />
              {startMutation.isPending
                ? t("正在启动…")
                : t("开始下载（多线程加速）")}
            </Button>
          </div>
        </div>
      )}

      {activeJobId && <JobPanel jobId={activeJobId} />}
    </div>
  );
}
