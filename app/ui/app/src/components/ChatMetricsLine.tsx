import { t } from "@/i18n";
import type { ChatMetrics } from "@/gotypes";

export function formatCount(value: number): string {
  if (!value) return "0";
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}M`;
  if (value >= 1_000) return `${(value / 1_000).toFixed(1)}k`;
  return String(value);
}

export function formatSeconds(value: number): string {
  if (!value) return "0s";
  if (value < 1) return `${Math.round(value * 1000)}ms`;
  if (value < 60) return `${value.toFixed(1)}s`;
  const minutes = Math.floor(value / 60);
  const seconds = Math.round(value % 60);
  return `${minutes}m ${seconds}s`;
}

export function ChatMetricsLine({
  metrics,
  model,
  createdAt,
  updatedAt,
}: {
  metrics?: ChatMetrics | null;
  model?: string;
  createdAt?: unknown;
  updatedAt?: unknown;
}) {
  // Old messages were generated before metrics were recorded. All we can
  // honestly show is the real wall-clock duration from their timestamps.
  if (!metrics) {
    const start = new Date(String(createdAt ?? "")).getTime();
    const end = new Date(String(updatedAt ?? "")).getTime();
    const duration =
      Number.isFinite(start) && Number.isFinite(end) && end > start
        ? (end - start) / 1000
        : 0;
    if (duration <= 0) return null;
    return (
      <span
        className="flex flex-wrap items-center gap-x-2 text-[11px] leading-4 text-neutral-400 dark:text-neutral-500"
        title={t("此消息生成于指标功能启用之前，仅显示真实耗时")}
      >
        {model && (
          <>
            <span className="max-w-[180px] truncate font-medium text-neutral-500 dark:text-neutral-400">
              {model}
            </span>
            <span aria-hidden="true">·</span>
          </>
        )}
        <span>
          {t("总耗时")} {formatSeconds(duration)}
        </span>
      </span>
    );
  }

  const ttft = (metrics.loadDuration || 0) + (metrics.promptEvalDuration || 0);
  const tokensPerSecond =
    metrics.evalDuration > 0 ? metrics.evalCount / metrics.evalDuration : 0;
  const cached = metrics.promptEvalCachedCount || 0;
  const ctx = metrics.promptEvalCount || 0;

  return (
    <span
      className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] leading-4 text-neutral-400 dark:text-neutral-500"
      title={`${t("总耗时")} ${formatSeconds(metrics.totalDuration || 0)} · ${t("生成")} ${metrics.evalCount} tokens`}
    >
      {model && (
        <>
          <span className="max-w-[180px] truncate font-medium text-neutral-500 dark:text-neutral-400">
            {model}
          </span>
          <span aria-hidden="true">·</span>
        </>
      )}
      {ttft > 0 && (
        <>
          <span>
            {t("首字")} {formatSeconds(ttft)}
          </span>
          <span aria-hidden="true">·</span>
        </>
      )}
      {ctx > 0 && (
        <>
          <span title={`${t("上下文")} ${ctx} tokens`}>
            {t("上下文")} {formatCount(ctx)}
            {cached > 0 && ` (${formatCount(cached)} ${t("缓存")})`}
          </span>
          <span aria-hidden="true">·</span>
        </>
      )}
      {tokensPerSecond > 0 && (
        <>
          <span className="tabular-nums">
            {tokensPerSecond.toFixed(1)} tok/s
          </span>
          <span aria-hidden="true">·</span>
        </>
      )}
      {metrics.totalDuration > 0 && (
        <span>{formatSeconds(metrics.totalDuration)}</span>
      )}
    </span>
  );
}

export default ChatMetricsLine;
