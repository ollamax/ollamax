import { t } from "@/i18n";
import { useCallback, useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  MagnifyingGlassIcon,
  ArrowDownTrayIcon,
} from "@heroicons/react/24/outline";
import {
  getStoreFiles,
  getStoreJob,
  searchStore,
  startStoreDownload,
  type StoreJob,
  type StoreModel,
  type StoreVariant,
} from "@/api";
import { Button } from "@/components/ui/button";

function formatSize(bytes: number): string {
  if (!bytes) return "";
  if (bytes >= 1024 ** 3) return `${(bytes / 1024 ** 3).toFixed(1)} GB`;
  if (bytes >= 1024 ** 2) return `${(bytes / 1024 ** 2).toFixed(0)} MB`;
  return `${(bytes / 1024).toFixed(0)} KB`;
}

function AuthorAvatar({ model }: { model: StoreModel }) {
  const author = model.id.split("/")[0] || "?";
  const [failed, setFailed] = useState(false);
  return (
    <div className="relative flex h-8 w-8 shrink-0 items-center justify-center overflow-hidden rounded-full bg-neutral-200 text-xs font-medium text-neutral-600 dark:bg-neutral-700 dark:text-neutral-200">
      {author.slice(0, 1).toUpperCase()}
      {model.avatar && !failed && (
        <img
          src={model.avatar}
          alt={author}
          className="absolute inset-0 h-full w-full object-cover"
          onError={() => setFailed(true)}
        />
      )}
    </div>
  );
}

export function StoreScreen() {
  const queryClient = useQueryClient();
  const [query, setQuery] = useState("");
  const [debounced, setDebounced] = useState("");
  const [owner, setOwner] = useState("");
  const [models, setModels] = useState<StoreModel[]>([]);
  const [page, setPage] = useState(1);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [searchError, setSearchError] = useState<string | null>(null);
  const [selected, setSelected] = useState<StoreModel | null>(null);
  const [variantQuant, setVariantQuant] = useState("");
  const [job, setJob] = useState<StoreJob | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(query), 350);
    return () => window.clearTimeout(timer);
  }, [query]);

  const load = useCallback(
    async (targetPage: number, append: boolean) => {
      if (append) setLoadingMore(true);
      else {
        setLoading(true);
        setModels([]);
      }
      try {
        const result = await searchStore(debounced, targetPage, owner);
        setModels((current) =>
          append ? [...current, ...result.models] : result.models,
        );
        setTotal(result.total);
        setPage(targetPage);
        setSearchError(null);
      } catch (err) {
        setSearchError(err instanceof Error ? err.message : String(err));
      } finally {
        setLoading(false);
        setLoadingMore(false);
      }
    },
    [debounced, owner],
  );

  useEffect(() => {
    void load(1, false);
  }, [load]);

  const files = useQuery({
    queryKey: ["store", "files", selected?.id],
    queryFn: () => getStoreFiles(selected!.id),
    enabled: !!selected,
  });

  const variants = useMemo<StoreVariant[]>(
    () => files.data?.variants ?? [],
    [files.data],
  );

  useEffect(() => {
    if (variants.length > 0) {
      setVariantQuant((current) =>
        variants.some((v) => v.quant === current) ? current : variants[0].quant,
      );
    }
  }, [variants]);

  const jobQuery = useQuery({
    queryKey: ["store", "job", job?.id],
    queryFn: () => getStoreJob(job!.id),
    enabled: !!job && job.status === "downloading",
    refetchInterval: 1000,
  });
  const currentJob = jobQuery.data ?? job;

  const download = useMutation({
    mutationFn: (target: {
      repo: string;
      files: string[];
      quant: string;
      total: number;
    }) => startStoreDownload(target),
    onSuccess: (started) => {
      setError(null);
      setJob(started);
      queryClient.invalidateQueries({ queryKey: ["models"] });
    },
    onError: (err) =>
      setError(err instanceof Error ? err.message : String(err)),
  });

  const selectedVariant = variants.find((v) => v.quant === variantQuant);
  const progress =
    currentJob && currentJob.total > 0
      ? Math.min(100, (currentJob.downloaded / currentJob.total) * 100)
      : 0;

  return (
    <div className="mx-auto flex h-full w-full max-w-[1400px] flex-col overflow-y-auto px-4 pb-6 pt-4 sm:px-6">
      <div className="relative mb-4 shrink-0">
        <MagnifyingGlassIcon className="pointer-events-none absolute left-4 top-1/2 h-5 w-5 -translate-y-1/2 text-neutral-400" />
        <input
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          placeholder={t("搜索模型")}
          className="w-full rounded-2xl border border-neutral-200 bg-neutral-50 py-3 pl-12 pr-4 text-sm outline-none focus:border-neutral-400 dark:border-neutral-700 dark:bg-neutral-800 dark:text-white"
        />
      </div>
      {owner && (
        <div className="mb-3 flex items-center gap-2 text-sm text-neutral-500 dark:text-neutral-400">
          {t("作者：")}
          {owner}
          <Button type="button" color="white" onClick={() => setOwner("")}>
            {t("清除筛选")}
          </Button>
        </div>
      )}
      {error && searchError && (
        <div className="mb-3 text-sm text-red-600 dark:text-red-400">
          {error} {searchError}
        </div>
      )}
      {!error && searchError && (
        <div className="mb-3 text-sm text-red-600 dark:text-red-400">
          {searchError}
        </div>
      )}
      {error && !searchError && (
        <div className="mb-3 text-sm text-red-600 dark:text-red-400">
          {error}
        </div>
      )}

      <div className="flex min-h-0 flex-1 flex-col gap-4 lg:flex-row lg:gap-6">
        <div className="flex w-full shrink-0 flex-col lg:w-[420px]">
          <div className="max-h-[42vh] min-h-0 flex-1 overflow-y-auto pr-1 lg:max-h-none">
            {loading && models.length === 0 && (
              <p className="text-sm text-neutral-400">{t("正在搜索模型…")}</p>
            )}
            {!loading && models.length === 0 && (
              <p className="text-sm text-neutral-400">{t("未找到模型")}</p>
            )}
            <div className="space-y-2">
              {models.map((model) => (
                <div
                  key={model.id}
                  role="button"
                  tabIndex={0}
                  onClick={() => {
                    setSelected(model);
                    setVariantQuant("");
                    setJob(null);
                  }}
                  onKeyDown={(event) => {
                    if (event.key === "Enter") {
                      setSelected(model);
                      setVariantQuant("");
                      setJob(null);
                    }
                  }}
                  className={`flex w-full cursor-pointer gap-3 rounded-2xl border p-4 text-left transition-colors ${
                    selected?.id === model.id
                      ? "border-neutral-400 bg-neutral-50 dark:border-neutral-500 dark:bg-neutral-800"
                      : "border-neutral-200 hover:bg-neutral-50 dark:border-neutral-700 dark:hover:bg-neutral-800"
                  }`}
                >
                  <button
                    type="button"
                    title={t("查看该作者的所有模型")}
                    onClick={(event) => {
                      event.stopPropagation();
                      setOwner(model.id.split("/")[0]);
                      setQuery("");
                    }}
                  >
                    <AuthorAvatar model={model} />
                  </button>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate font-medium">{model.name}</span>
                      <span className="shrink-0 text-xs text-neutral-400">
                        魔搭
                      </span>
                    </div>
                    <div className="mt-1 truncate text-xs text-neutral-400">
                      {model.id}
                    </div>
                    {model.description && (
                      <p className="mt-2 line-clamp-2 text-sm text-neutral-600 dark:text-neutral-300">
                        {model.description}
                      </p>
                    )}
                    <div className="mt-3 flex flex-wrap gap-1">
                      {(model.tasks ?? []).slice(0, 3).map((task) => (
                        <span
                          key={task}
                          className="rounded-full bg-indigo-50 px-2 py-0.5 text-xs text-indigo-600 dark:bg-indigo-950 dark:text-indigo-300"
                        >
                          {task}
                        </span>
                      ))}
                      {(model.libraries ?? []).slice(0, 2).map((lib) => (
                        <span
                          key={lib}
                          className="rounded-full bg-neutral-100 px-2 py-0.5 text-xs text-neutral-500 dark:bg-neutral-700 dark:text-neutral-300"
                        >
                          {lib}
                        </span>
                      ))}
                    </div>
                    <div className="mt-2 text-xs text-neutral-400">
                      {t("下载")} {model.downloads.toLocaleString()} ·{" "}
                      {formatSize(model.storageSize)}
                    </div>
                  </div>
                </div>
              ))}
            </div>
          </div>
          {models.length > 0 && models.length < total && (
            <Button
              type="button"
              color="white"
              className="mt-2 w-full shrink-0"
              disabled={loadingMore}
              onClick={() => void load(page + 1, true)}
            >
              {loadingMore ? t("加载中…") : t("加载更多")} {t("共")}{" "}
              {total.toLocaleString()} {t("个模型")}
            </Button>
          )}
        </div>

        <div className="min-h-[50vh] w-full flex-1 overflow-y-auto rounded-2xl border border-neutral-200 p-4 dark:border-neutral-700 lg:min-h-0 lg:p-6">
          {!selected ? (
            <p className="text-sm text-neutral-400">
              {t("选择一个模型查看详情")}
            </p>
          ) : (
            <div className="space-y-5">
              <div className="flex items-start gap-4">
                <AuthorAvatar model={selected} />
                <div className="min-w-0">
                  <h2 className="text-xl font-medium">{selected.name}</h2>
                  <p className="mt-1 text-xs text-neutral-400">{selected.id}</p>
                  {selected.description && (
                    <p className="mt-3 whitespace-pre-line text-sm text-neutral-600 dark:text-neutral-300">
                      {selected.description}
                    </p>
                  )}
                </div>
              </div>

              <div>
                <h3 className="mb-2 text-sm font-medium">{t("可下载版本")}</h3>
                {files.isLoading ? (
                  <p className="text-sm text-neutral-400">
                    {t("正在获取版本…")}
                  </p>
                ) : variants.length === 0 ? (
                  <p className="text-sm text-neutral-400">
                    {t("该模型没有 GGUF 文件")}
                  </p>
                ) : (
                  <div className="space-y-1">
                    {variants.map((item) => (
                      <button
                        key={item.quant}
                        type="button"
                        onClick={() => setVariantQuant(item.quant)}
                        className={`flex w-full items-center justify-between rounded-lg border px-3 py-2 text-left text-sm ${
                          variantQuant === item.quant
                            ? "border-neutral-400 bg-neutral-50 dark:border-neutral-500 dark:bg-neutral-800"
                            : "border-neutral-200 dark:border-neutral-700"
                        }`}
                      >
                        <span>
                          {item.quant}
                          {item.files.length > 1 && (
                            <span className="ml-2 text-xs text-neutral-400">
                              {" "}
                              {item.files.length} {t("个分片")}
                            </span>
                          )}
                        </span>
                        <span className="text-xs text-neutral-400">
                          {formatSize(item.totalSize)}
                        </span>
                      </button>
                    ))}
                  </div>
                )}
              </div>

              {selectedVariant && (
                <div className="space-y-3">
                  <Button
                    type="button"
                    disabled={
                      download.isPending || currentJob?.status === "downloading"
                    }
                    onClick={() => {
                      setError(null);
                      download.mutate({
                        repo: selected.id,
                        files: selectedVariant.files.map((file) => file.path),
                        quant: selectedVariant.quant,
                        total: selectedVariant.totalSize,
                      });
                    }}
                  >
                    <ArrowDownTrayIcon className="mr-2 h-4 w-4" />
                    {t("下载并添加到 Ollamax")}
                  </Button>
                  {currentJob && (
                    <div className="space-y-1">
                      <div className="text-sm">
                        {currentJob.status === "done"
                          ? `${t("完成")}：${currentJob.model}`
                          : currentJob.status === "error"
                            ? `${t("失败")}：${currentJob.error}`
                            : `${t("下载中")} ${progress.toFixed(0)}%`}
                      </div>
                      {currentJob.status === "downloading" && (
                        <div className="h-2 w-full overflow-hidden rounded-full bg-neutral-200 dark:bg-neutral-700">
                          <div
                            className="h-full bg-neutral-800 dark:bg-neutral-200"
                            style={{ width: `${progress}%` }}
                          />
                        </div>
                      )}
                      {currentJob.path && (
                        <div className="truncate text-xs text-neutral-400">
                          {currentJob.path}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
