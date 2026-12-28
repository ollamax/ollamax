import { t } from "@/i18n";
import { useCallback, useEffect, useState } from "react";
import { Switch } from "@/components/ui/switch";
import { Button } from "@/components/ui/button";
import {
  buildClientSnippet,
  generateAPIKey,
  getRuntimeConfig,
  isValidAPIKeyFormat,
  isValidPort,
  resolveBaseURLs,
  saveRuntimeConfig,
  type RuntimeConfig,
  type SnippetKind,
} from "@/lib/runtimeConfig";

function useRuntimeConfigData() {
  const [cfg, setCfg] = useState<RuntimeConfig | null>(null);
  const [lanIPs, setLanIPs] = useState<string[]>([]);
  const [internalHost, setInternalHost] = useState("");
  const [saving, setSaving] = useState(false);
  const [status, setStatus] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    getRuntimeConfig()
      .then((res) => {
        if (cancelled) return;
        setCfg(res.config);
        setLanIPs(res.lanIPs || []);
        setInternalHost(res.internalHost);
      })
      .catch((e) => {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const setField = useCallback(
    <K extends keyof RuntimeConfig>(key: K, value: RuntimeConfig[K]) => {
      setCfg((prev) => (prev ? { ...prev, [key]: value } : prev));
      setStatus(null);
    },
    [],
  );

  const save = useCallback(async (patch: Partial<RuntimeConfig>) => {
    setSaving(true);
    setError(null);
    setStatus(null);
    try {
      const res = await saveRuntimeConfig(patch);
      setCfg(res.config);
      setLanIPs(res.lanIPs || []);
      setInternalHost(res.internalHost);
      setStatus(t("已保存并重启推理服务"));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  }, []);

  return { cfg, setField, save, saving, status, error, lanIPs, internalHost };
}

const inputCls =
  "w-full rounded-lg border border-neutral-200 bg-neutral-50 px-3 py-1.5 text-sm text-neutral-900 outline-none focus:border-neutral-400 dark:border-neutral-700 dark:bg-neutral-900 dark:text-neutral-100";

function SaveBar({
  onSave,
  onReset,
  saving,
  status,
  error,
  saveLabel,
}: {
  onSave: () => void;
  onReset?: () => void;
  saving: boolean;
  status: string | null;
  error: string | null;
  saveLabel: string;
}) {
  return (
    <div className="mt-4 flex flex-wrap items-center justify-between gap-3 border-t border-neutral-100 pt-4 dark:border-neutral-700/60">
      <div className="min-h-5 min-w-0 flex-1 text-xs">
        {error && (
          <span className="text-red-600 dark:text-red-400">{error}</span>
        )}
        {!error && status && (
          <span className="text-emerald-600 dark:text-emerald-400">
            {status}
          </span>
        )}
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {onReset && (
          <Button
            type="button"
            color="white"
            className="shrink-0 whitespace-nowrap"
            disabled={saving}
            onClick={onReset}
          >
            {t("恢复默认")}
          </Button>
        )}
        <Button
          type="button"
          className="shrink-0 whitespace-nowrap"
          disabled={saving}
          onClick={onSave}
        >
          {saving ? t("正在应用…") : saveLabel}
        </Button>
      </div>
    </div>
  );
}

const SNIPPET_TABS: { kind: SnippetKind; label: string }[] = [
  { kind: "openai-python", label: "OpenAI Python" },
  { kind: "openai-js", label: "OpenAI.js" },
  { kind: "curl", label: "curl" },
  { kind: "claude-code", label: "Claude Code" },
  { kind: "codex", label: "Codex" },
];

export function LocalAPISettingsCard() {
  const { cfg, setField, save, saving, status, error, lanIPs, internalHost } =
    useRuntimeConfigData();
  const [snippetKind, setSnippetKind] = useState<SnippetKind>("openai-python");
  const [showLan, setShowLan] = useState(false);
  const [showKey, setShowKey] = useState(false);
  const [copied, setCopied] = useState(false);

  if (!cfg) {
    return (
      <div className="rounded-xl bg-white p-4 text-sm text-neutral-400 dark:bg-neutral-800">
        {error ? error : t("正在加载本地 API 配置…")}
      </div>
    );
  }

  const keyValid = !cfg.apiAuthEnabled || isValidAPIKeyFormat(cfg.apiKey);
  const portValid = isValidPort(Number(cfg.port));
  const canSave = keyValid && portValid && !saving;
  const urls = resolveBaseURLs(cfg, lanIPs);
  const activeBase =
    showLan && cfg.listenHost === "0.0.0.0" ? urls.lan : urls.loopback;
  const snippet = buildClientSnippet(snippetKind, {
    baseURL: activeBase,
    apiKey: cfg.apiKey || "sk-local",
    model: "qwen3:8b",
  });

  const copySnippet = async () => {
    try {
      await navigator.clipboard.writeText(snippet);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      setCopied(false);
    }
  };

  return (
    <div className="space-y-4">
      {/* Listen address & port */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-[220px] flex-1">
          <div className="text-sm font-medium text-neutral-900 dark:text-white">
            {t("本地 API 监听地址与端口")}
          </div>
          <div className="text-xs text-neutral-500 dark:text-neutral-400">
            {t(
              "默认仅本机可访问；开放局域网后手机、平板或其他电脑可调用。保存后自动重启推理服务。",
            )}
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <div className="flex shrink-0 rounded-lg border border-neutral-200 p-0.5 dark:border-neutral-700">
            {[
              { host: "127.0.0.1", label: t("仅本机") },
              { host: "0.0.0.0", label: t("开放局域网") },
            ].map((opt) => (
              <button
                key={opt.host}
                type="button"
                onClick={() => setField("listenHost", opt.host)}
                className={`shrink-0 whitespace-nowrap rounded-md px-3 py-1 text-xs transition-colors duration-150 motion-reduce:transition-none ${
                  (cfg.listenHost || "127.0.0.1") === opt.host
                    ? "bg-neutral-900 text-white dark:bg-neutral-100 dark:text-neutral-900"
                    : "text-neutral-600 hover:bg-neutral-100 dark:text-neutral-300 dark:hover:bg-neutral-700"
                }`}
              >
                {opt.label}
              </button>
            ))}
          </div>
          <div className="w-28 shrink-0">
            <input
              type="number"
              min={1}
              max={65535}
              value={cfg.port}
              aria-label={t("本地 API 端口")}
              onChange={(e) => setField("port", Number(e.target.value))}
              className={`${inputCls} font-mono`}
            />
          </div>
        </div>
      </div>
      {!portValid && (
        <p className="text-xs text-red-600 dark:text-red-400">
          {t("端口必须在 1–65535 之间")}
        </p>
      )}
      {internalHost && (
        <div className="text-xs text-neutral-400">
          {t("当前连接地址：")}
          <span className="font-mono text-neutral-600 dark:text-neutral-300">{`http://${internalHost}`}</span>
          {cfg.listenHost === "0.0.0.0" && lanIPs.length > 0 && (
            <span className="ml-3 font-mono text-neutral-500">
              {t("局域网：")}
              {lanIPs.map((ip) => `http://${ip}:${cfg.port}`).join("  ")}
            </span>
          )}
        </div>
      )}

      {/* API key */}
      <div className="flex items-center justify-between gap-4 border-t border-neutral-100 pt-4 dark:border-neutral-700/60">
        <div className="min-w-0">
          <div className="text-sm font-medium text-neutral-900 dark:text-white">
            {t("API 密钥鉴权（sk- 密钥）")}
          </div>
          <div className="text-xs text-neutral-500 dark:text-neutral-400">
            {t(
              "开启后局域网请求必须携带 Bearer 密钥；本机回环免密，GUI 自身不会被锁死。",
            )}
          </div>
        </div>
        <Switch
          className="shrink-0"
          checked={cfg.apiAuthEnabled}
          onChange={(checked) => {
            setField("apiAuthEnabled", checked);
            if (checked && !cfg.apiKey) setField("apiKey", generateAPIKey());
          }}
        />
      </div>
      {cfg.apiAuthEnabled && (
        <div className="flex flex-wrap items-center gap-2">
          <input
            type={showKey ? "text" : "password"}
            value={cfg.apiKey}
            aria-label="API Key"
            onChange={(e) => setField("apiKey", e.target.value.trim())}
            placeholder="sk-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
            className={`${inputCls} min-w-[220px] flex-1 font-mono`}
          />
          <Button
            type="button"
            color="white"
            className="shrink-0 whitespace-nowrap"
            onClick={() => setField("apiKey", generateAPIKey())}
          >
            {t("生成密钥")}
          </Button>
          <Button
            type="button"
            color="white"
            className="shrink-0 whitespace-nowrap"
            onClick={() => setShowKey(!showKey)}
          >
            {showKey ? t("隐藏") : t("显示")}
          </Button>
        </div>
      )}
      {!keyValid && (
        <p className="text-xs text-red-600 dark:text-red-400">
          {t(
            "密钥须以 sk- 开头并包含 24–128 位字母、数字或 - _（建议点击生成密钥）",
          )}
        </p>
      )}
      {cfg.listenHost === "0.0.0.0" && !cfg.apiAuthEnabled && (
        <div className="rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:bg-amber-950/40 dark:text-amber-300">
          {t(
            "安全提示：局域网监听必须启用密钥鉴权；后端会在未配置密钥时自动生成并启用高熵 API Key。",
          )}
        </div>
      )}

      {/* CORS */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-t border-neutral-100 pt-4 dark:border-neutral-700/60">
        <div className="min-w-[220px] flex-1">
          <div className="text-sm font-medium text-neutral-900 dark:text-white">
            {t("浏览器跨域来源（OLLAMAX_ORIGINS）")}
          </div>
          <div className="text-xs text-neutral-500 dark:text-neutral-400">
            {t(
              "网页应用、浏览器插件跨域直连时需要配置；多个来源用英文逗号分隔。",
            )}
          </div>
        </div>
        <div className="flex min-w-[260px] flex-1 items-center gap-2 sm:max-w-md">
          <input
            value={cfg.origins}
            onChange={(e) => setField("origins", e.target.value)}
            placeholder="* 或 https://example.com"
            aria-label="OLLAMAX_ORIGINS"
            className={`${inputCls} min-w-0 flex-1 font-mono`}
          />
          <Button
            type="button"
            color="white"
            className="shrink-0 whitespace-nowrap"
            onClick={() => setField("origins", "*")}
          >
            {t("设为 *")}
          </Button>
        </div>
      </div>

      {/* Client integration snippets */}
      <div className="border-t border-neutral-100 pt-4 dark:border-neutral-700/60">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <span className="text-sm font-medium text-neutral-900 dark:text-white">
            {t("接入编程工具与客户端")}
          </span>
          {cfg.listenHost === "0.0.0.0" && lanIPs.length > 0 && (
            <button
              type="button"
              onClick={() => setShowLan(!showLan)}
              className="text-xs text-neutral-500 underline underline-offset-2 dark:text-neutral-400"
            >
              {showLan ? t("切换为本机地址预览") : t("切换为局域网地址预览")}
            </button>
          )}
        </div>
        <div className="mb-2 flex flex-wrap gap-1">
          {SNIPPET_TABS.map((tab) => (
            <button
              key={tab.kind}
              type="button"
              onClick={() => setSnippetKind(tab.kind)}
              className={`shrink-0 whitespace-nowrap rounded-md px-2.5 py-1 text-xs transition-colors duration-150 motion-reduce:transition-none ${
                snippetKind === tab.kind
                  ? "bg-neutral-900 text-white dark:bg-neutral-100 dark:text-neutral-900"
                  : "bg-neutral-100 text-neutral-600 dark:bg-neutral-700/60 dark:text-neutral-300"
              }`}
            >
              {tab.label}
            </button>
          ))}
        </div>
        <pre className="max-h-56 overflow-auto rounded-xl bg-neutral-50 p-3 font-mono text-xs text-neutral-800 dark:bg-neutral-900 dark:text-neutral-200">
          {snippet}
        </pre>
        <div className="mt-2 flex justify-end">
          <Button
            type="button"
            color="white"
            className="shrink-0 whitespace-nowrap"
            onClick={() => void copySnippet()}
          >
            {copied ? t("已复制") : t("复制配置")}
          </Button>
        </div>
      </div>

      <SaveBar
        saving={saving}
        status={status}
        error={error}
        saveLabel={t("保存并重启推理服务")}
        onSave={() => {
          if (!canSave) return;
          void save({
            listenHost: cfg.listenHost,
            port: Number(cfg.port),
            origins: cfg.origins,
            apiAuthEnabled: cfg.apiAuthEnabled,
            apiKey: cfg.apiKey,
          });
        }}
      />
    </div>
  );
}

export function InferenceTuningSettingsCard() {
  const { cfg, setField, save, saving, status, error } = useRuntimeConfigData();

  if (!cfg) {
    return (
      <div className="rounded-xl bg-white p-4 text-sm text-neutral-400 dark:bg-neutral-800">
        {error ? error : t("正在加载推理调优配置…")}
      </div>
    );
  }

  const numInput = (
    key: keyof Pick<
      RuntimeConfig,
      | "numParallel"
      | "maxLoadedModels"
      | "maxQueue"
      | "contextLength"
      | "numThreads"
    >,
    label: string,
    hint: string,
    placeholder: string,
  ) => (
    <label className="block space-y-1">
      <span className="block text-sm font-medium text-neutral-900 dark:text-white">
        {label}
      </span>
      <span className="block text-xs text-neutral-500 dark:text-neutral-400">
        {hint}
      </span>
      <input
        type="number"
        min={0}
        value={cfg[key] as number}
        placeholder={placeholder}
        onChange={(e) => setField(key, Number(e.target.value))}
        className={`${inputCls} mt-1`}
      />
    </label>
  );

  const selectField = (
    key: keyof Pick<
      RuntimeConfig,
      | "keepAlive"
      | "flashAttention"
      | "kvCacheType"
      | "llmLibrary"
      | "vulkanEnabled"
    >,
    label: string,
    hint: string,
    options: { value: string; label: string }[],
  ) => (
    <label className="block space-y-1">
      <span className="block text-sm font-medium text-neutral-900 dark:text-white">
        {label}
      </span>
      <span className="block text-xs text-neutral-500 dark:text-neutral-400">
        {hint}
      </span>
      <select
        value={cfg[key] as string}
        onChange={(e) => setField(key, e.target.value)}
        className={`${inputCls} mt-1`}
      >
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
    </label>
  );

  const saveTuning = () =>
    void save({
      numParallel: Number(cfg.numParallel) || 0,
      maxLoadedModels: Number(cfg.maxLoadedModels) || 0,
      maxQueue: Number(cfg.maxQueue) || 0,
      contextLength: Number(cfg.contextLength) || 0,
      numThreads: Number(cfg.numThreads) || 0,
      keepAlive: cfg.keepAlive,
      flashAttention: cfg.flashAttention,
      kvCacheType: cfg.kvCacheType,
      llmLibrary: cfg.llmLibrary,
      vulkanEnabled: cfg.vulkanEnabled,
      integratedGpu: cfg.integratedGpu,
      debug: cfg.debug,
    });

  const resetTuning = () => {
    const patch: Partial<RuntimeConfig> = {
      numParallel: 0,
      maxLoadedModels: 0,
      maxQueue: 0,
      contextLength: 0,
      numThreads: 0,
      keepAlive: "",
      flashAttention: "",
      kvCacheType: "",
      llmLibrary: "",
      vulkanEnabled: "",
      integratedGpu: false,
      debug: false,
    };
    (Object.entries(patch) as [keyof RuntimeConfig, never][]).forEach(
      ([k, v]) => setField(k, v),
    );
    void save(patch);
  };

  return (
    <div className="space-y-4">
      <p className="text-xs text-neutral-500 dark:text-neutral-400">
        {t(
          "以下参数与命令行 OLLAMAX_* 环境变量一一对应，保存后自动重启推理服务并立即生效。",
        )}
      </p>
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        {numInput(
          "numParallel",
          t("并行请求数（OLLAMAX_NUM_PARALLEL）"),
          t("0 为默认值（通常为 4）；内存充裕时可调高以并发推理"),
          "0 = 默认",
        )}
        {numInput(
          "maxLoadedModels",
          t("最大同时加载模型数（OLLAMAX_MAX_LOADED_MODELS）"),
          t("0 为默认；显存/内存紧张时设为 1 可减少多模型驻留"),
          "0 = 默认",
        )}
        {numInput(
          "maxQueue",
          t("最大排队请求数（OLLAMAX_MAX_QUEUE）"),
          t("超出队列上限的请求会被快速拒绝，避免内存堆积"),
          "0 = 默认",
        )}
        {selectField(
          "keepAlive",
          t("模型驻留时长（OLLAMAX_KEEP_ALIVE）"),
          t("请求结束后模型在内存中保留多久"),
          [
            { value: "", label: t("默认（约 5 分钟）") },
            { value: "5m", label: "5m" },
            { value: "10m", label: "10m" },
            { value: "30m", label: "30m" },
            { value: "1h", label: "1h" },
            { value: "0", label: t("0（用完立即卸载，省内存）") },
            { value: "-1", label: t("-1（常驻内存，响应最快）") },
          ],
        )}
        {numInput(
          "contextLength",
          t("默认上下文长度（OLLAMAX_CONTEXT_LENGTH）"),
          t("0 为模型/硬件自动推荐；显存紧张可设为 4096"),
          "0 = 自动",
        )}
        {numInput(
          "numThreads",
          t("CPU 线程数（OLLAMAX_NUM_THREADS）"),
          t("0 为自动（物理核心数）；低功耗笔记本可手动限制以降温"),
          "0 = 自动",
        )}
        {selectField(
          "flashAttention",
          t("Flash Attention（OLLAMAX_FLASH_ATTENTION）"),
          t("降低长上下文 KV 显存占用并加速注意力计算"),
          [
            { value: "", label: t("自动 / 默认") },
            { value: "true", label: t("开启") },
            { value: "false", label: t("关闭") },
          ],
        )}
        {selectField(
          "kvCacheType",
          t("KV 缓存精度（OLLAMAX_KV_CACHE_TYPE）"),
          t("q8_0 / q4_0 可显著降低 KV 显存占用，适合大上下文低显存场景"),
          [
            { value: "", label: t("默认（f16）") },
            { value: "f16", label: "f16" },
            { value: "q8_0", label: "q8_0" },
            { value: "q4_0", label: "q4_0" },
          ],
        )}
        {selectField(
          "llmLibrary",
          t("推理后端库（OLLAMAX_LLM_LIBRARY）"),
          t("强制指定推理库；CPU-only 设备可选 cpu 避开 GPU 探测开销"),
          [
            { value: "", label: t("自动") },
            { value: "cpu", label: "cpu" },
            { value: "cuda", label: "cuda" },
            { value: "vulkan", label: "vulkan" },
            { value: "rocm", label: "rocm" },
          ],
        )}
        {selectField(
          "vulkanEnabled",
          t("Vulkan 支持（OLLAMAX_VULKAN）"),
          t("开启后可使用 Vulkan 后端加速核显/非 CUDA 显卡"),
          [
            { value: "", label: t("默认") },
            { value: "true", label: t("开启") },
            { value: "false", label: t("关闭") },
          ],
        )}
      </div>

      <div className="flex flex-wrap items-center justify-between gap-4 border-t border-neutral-100 pt-4 dark:border-neutral-700/60">
        <div className="flex min-w-0 flex-wrap items-center gap-x-8 gap-y-3">
          <div className="flex min-w-0 shrink-0 items-center gap-3">
            <Switch
              className="shrink-0"
              checked={cfg.integratedGpu}
              onChange={(c) => setField("integratedGpu", c)}
            />
            <div className="min-w-0">
              <div className="text-sm font-medium text-neutral-900 dark:text-white">
                {t("启用核显加速（OLLAMAX_IGPU_ENABLE）")}
              </div>
              <div className="text-xs text-neutral-500 dark:text-neutral-400">
                {t("Intel / AMD 集成显卡推理加速")}
              </div>
            </div>
          </div>
          <div className="flex min-w-0 shrink-0 items-center gap-3">
            <Switch
              className="shrink-0"
              checked={cfg.debug}
              onChange={(c) => setField("debug", c)}
            />
            <div className="text-sm font-medium whitespace-nowrap text-neutral-900 dark:text-white">
              {t("调试日志（OLLAMAX_DEBUG）")}
            </div>
          </div>
        </div>
      </div>

      <SaveBar
        saving={saving}
        status={status}
        error={error}
        saveLabel={t("保存并重启推理服务")}
        onSave={saveTuning}
        onReset={resetTuning}
      />
    </div>
  );
}
