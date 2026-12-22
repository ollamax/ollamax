import { getLanguage, t } from "@/i18n";
import { CodexConnectedIntro } from "./CodexConnectedIntro";
import type { IntegrationStatus } from "@/api";
import { INTEGRATION_ICONS } from "@/lib/launchCommands";
import type {
  CodexDesktopActionResult,
  CodexDesktopStatus,
} from "@/types/webview";
import { CommandLineIcon } from "@heroicons/react/24/outline";
import { IntegrationConnectButton } from "@/components/IntegrationConnectButton";
import {
  useMutation,
  useMutationState,
  useQueryClient,
} from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";

export const CODEX_DESKTOP_INSTALL_TIMEOUT_MS = 120_000;
const acknowledgmentKey = ["codex-desktop-acknowledgment"];

const CONNECTION_PHASE_KEYS = [
  "idle",
  "installing",
  "waiting-for-install",
  "connecting",
  "saving",
  "disconnecting",
] as const;

type CodexConnectPhase = (typeof CONNECTION_PHASE_KEYS)[number];
void CONNECTION_PHASE_KEYS;

function getConnectionProgress(): Record<
  CodexConnectPhase,
  { label: string; description: string } | null
> {
  return {
    idle: null,
    installing: {
      label: t("正在下载…"),
      description: t("Ollamax 正在下载 ChatGPT 安装程序…"),
    },
    "waiting-for-install": {
      label: t("正在完成安装…"),
      description: t("完成安装 ChatGPT，Ollamax 将自动进行连接。"),
    },
    connecting: {
      label: t("正在连接…"),
      description: t("正在将 ChatGPT 连接到 Ollamax…"),
    },
    saving: {
      label: t("正在保存…"),
      description: t("正在保存进度…"),
    },
    disconnecting: {
      label: t("正在断开连接…"),
      description: t("正在恢复 ChatGPT 的常规连接…"),
    },
  };
}

interface CodexDesktopRowProps {
  integration: IntegrationStatus;
  initialStatus?: CodexDesktopStatus;
}

function CodexIcon({ integration }: { integration: IntegrationStatus }) {
  const icon = INTEGRATION_ICONS[integration.id];
  return (
    <div className="flex h-10 w-10 shrink-0 items-center justify-center overflow-hidden rounded-xl bg-transparent">
      {icon ? (
        <>
          <img
            src={icon.src}
            alt=""
            className={`${icon.className ?? "h-7 w-7"} rounded-sm object-contain ${icon.darkSrc ? "dark:hidden" : ""}`}
          />
          {icon.darkSrc && (
            <img
              src={icon.darkSrc}
              alt=""
              className={`${icon.className ?? "h-7 w-7"} hidden rounded-sm object-contain dark:block`}
            />
          )}
        </>
      ) : (
        <CommandLineIcon className="h-6 w-6 stroke-[1.5] text-neutral-700 dark:text-neutral-300" />
      )}
    </div>
  );
}

function codexDesktopDescription(
  status: CodexDesktopStatus | null,
  defaultDescription: string,
): string {
  if (status?.disconnectPending) return t("无法断开 ChatGPT 连接，请重试。");
  if (!status?.connected) return defaultDescription;
  const requestCount = status.requests ?? 0;
  if (getLanguage() === "en") {
    return `Connected to Ollamax · ${requestCount} ${requestCount === 1 ? "request" : "requests"} this session`;
  }
  return `${t("已连接到 Ollamax · 本次会话 ")}${requestCount}${t(" 次请求")}`;
}

export function CodexDesktopRow({
  integration,
  initialStatus,
}: CodexDesktopRowProps) {
  const [status, setStatus] = useState<CodexDesktopStatus | null>(
    initialStatus ?? null,
  );
  const [phase, setPhase] = useState<CodexConnectPhase>("idle");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [showIntro, setShowIntro] = useState(false);
  const introRestartConfirmed = useRef(false);
  const used = useRef(false);
  const mounted = useRef(true);
  const operationInFlight = useRef(false);
  const statusRequest = useRef(0);
  const queryClient = useQueryClient();
  const acknowledgment = useMutation({
    mutationKey: acknowledgmentKey,
    // Keep the save and its retry available across Apps page navigation.
    gcTime: Infinity,
    retry: false,
    networkMode: "always",
    mutationFn: async () => {
      if (!window.markCodexDesktopIntegrationUsed)
        throw new Error("Acknowledgment is unavailable");
      const saveError = await window.markCodexDesktopIntegrationUsed();
      if (saveError) throw new Error(saveError);
    },
  });
  const acknowledgmentStates = useMutationState({
    filters: { mutationKey: acknowledgmentKey, exact: true },
    select: (mutation) => mutation.state.status,
  });
  const acknowledgmentStatus =
    acknowledgmentStates[acknowledgmentStates.length - 1];
  const savingAcknowledgment = acknowledgmentStates.includes("pending");
  const acknowledgmentFailed =
    acknowledgmentStates.includes("error") &&
    acknowledgmentStatus !== "success" &&
    !status?.used &&
    !used.current;

  const beginOperation = useCallback(
    (nextPhase: CodexConnectPhase) => {
      if (
        !mounted.current ||
        operationInFlight.current ||
        queryClient.isMutating({ mutationKey: acknowledgmentKey })
      )
        return false;
      operationInFlight.current = true;
      ++statusRequest.current;
      setPhase(nextPhase);
      setError(null);
      setNotice(null);
      return true;
    },
    [queryClient],
  );

  const finishOperation = useCallback(
    (nextPhase: CodexConnectPhase = "idle") => {
      operationInFlight.current = false;
      if (mounted.current) setPhase(nextPhase);
    },
    [],
  );

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  useEffect(() => {
    if (acknowledgmentStatus !== "success") return;
    used.current = true;
    setStatus((current) =>
      current && !current.used ? { ...current, used: true } : current,
    );
  }, [acknowledgmentStatus]);

  const refreshStatus = useCallback(async () => {
    if (operationInFlight.current || !window.getCodexDesktopStatus) return;
    const request = ++statusRequest.current;
    const isCurrent = () =>
      mounted.current &&
      request === statusRequest.current &&
      !operationInFlight.current;
    try {
      const next = await window.getCodexDesktopStatus();
      if (!isCurrent()) return;
      setStatus(next);
      if (next.used) {
        used.current = true;
      }
      setError(null);
      setNotice(null);
    } catch {
      if (isCurrent()) setError(t("Ollamax 无法读取 ChatGPT 连接状态。"));
    }
  }, []);

  useEffect(() => {
    if (!initialStatus) void refreshStatus();
    const onFocus = () => void refreshStatus();
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  }, [initialStatus, refreshStatus]);

  useEffect(() => {
    if (!status?.connected || !window.getCodexDesktopRequestCount) return;

    let active = true;
    let checking = false;
    const refreshRequestCount = async () => {
      if (!active || checking || document.visibilityState === "hidden") return;
      checking = true;
      try {
        const requests = await window.getCodexDesktopRequestCount?.();
        if (!active || requests === undefined) return;
        setStatus((current) => {
          if (!current || current.requests === requests) return current;
          return { ...current, requests };
        });
      } catch {
        // The next interval or window-focus refresh can recover the count.
      } finally {
        checking = false;
      }
    };

    void refreshRequestCount();
    const interval = window.setInterval(refreshRequestCount, 1000);
    return () => {
      active = false;
      window.clearInterval(interval);
    };
  }, [status?.connected]);

  useEffect(() => {
    if (phase !== "waiting-for-install") return;

    let active = true;
    let checking = false;
    let completing = false;
    const checkForInstall = async () => {
      if (
        !active ||
        checking ||
        completing ||
        operationInFlight.current ||
        !window.getCodexDesktopStatus ||
        !window.setCodexDesktopConnected
      ) {
        return;
      }
      checking = true;
      try {
        const next = await window.getCodexDesktopStatus();
        if (!active || !mounted.current) return;
        setStatus(next);
        if (!next.installed) return;
        if (!beginOperation("connecting")) return;
        completing = true;

        if (next.running) {
          setError(t("ChatGPT 已安装。点击“连接”以使用 Ollamax 模型重启它。"));
          return;
        }

        if (!next.used && !used.current) {
          introRestartConfirmed.current = false;
          setShowIntro(true);
          return;
        }

        const result = await window.setCodexDesktopConnected(true, false);
        if (!mounted.current) return;
        setStatus(result.status);
        if (result.restartConfirmationRequired) {
          setError(t("ChatGPT 已安装。点击“连接”以使用 Ollamax 模型重启它。"));
        } else if (result.error || !result.status.connected) {
          setError(result.error || t("Ollamax 无法将其模型添加到 ChatGPT。"));
        } else {
          setNotice(t("Ollamax 模型已添加，与 Codex 模型并存"));
        }
      } catch {
        if (!mounted.current || (!active && !completing)) return;
        setPhase("idle");
        setError(t("Ollamax 无法完成连接 ChatGPT。"));
      } finally {
        checking = false;
        if (completing) finishOperation();
      }
    };

    void checkForInstall();
    const interval = window.setInterval(checkForInstall, 1000);
    const timeout = window.setTimeout(() => {
      if (!active || completing) return;
      active = false;
      setPhase("idle");
      setError(t("未检测到 ChatGPT 安装，请重试。"));
    }, CODEX_DESKTOP_INSTALL_TIMEOUT_MS);
    return () => {
      active = false;
      window.clearInterval(interval);
      window.clearTimeout(timeout);
    };
  }, [phase, beginOperation, finishOperation]);

  const connected = status?.connected ?? false;
  const disconnectPending = status?.disconnectPending ?? false;
  const installed = status?.installed ?? integration.installed ?? false;
  const pending = phase !== "idle" || savingAcknowledgment;
  const displayedConnected =
    phase === "disconnecting"
      ? false
      : connected ||
        showIntro ||
        phase === "installing" ||
        phase === "waiting-for-install" ||
        phase === "connecting";
  const progress =
    getConnectionProgress()[savingAcknowledgment ? "saving" : phase];
  const statusLabel = progress?.label ?? null;
  const actionError =
    error ??
    (acknowledgmentFailed ? t("Ollamax 无法保存你的进度，请重试。") : null);
  const description =
    actionError ??
    notice ??
    progress?.description ??
    codexDesktopDescription(
      status,
      installed
        ? t("在 ChatGPT 的 Codex 模式下使用 Ollamax 模型。")
        : t("我们将下载 ChatGPT 并将其连接到 Ollamax。"),
    );

  const saveAcknowledgment = async (): Promise<boolean> => {
    if (queryClient.isMutating({ mutationKey: acknowledgmentKey }))
      return false;
    try {
      await acknowledgment.mutateAsync();
      used.current = true;
      if (mounted.current) {
        setStatus((current) =>
          current ? { ...current, used: true } : current,
        );
      }
      return true;
    } catch {
      return false;
    }
  };

  const retryAcknowledgment = async () => {
    if (pending || !acknowledgmentFailed || !beginOperation("saving")) return;
    try {
      await saveAcknowledgment();
    } finally {
      finishOperation();
      if (mounted.current) void refreshStatus();
    }
  };

  const toggleConnection = async (fromIntro = false) => {
    const enabled = fromIntro || (!connected && !disconnectPending);
    const nextPhase = enabled
      ? installed
        ? "connecting"
        : "installing"
      : "disconnecting";
    if (pending || (showIntro && !fromIntro) || !beginOperation(nextPhase))
      return;
    let finalPhase: CodexConnectPhase = "idle";
    let restartConfirmed = fromIntro && introRestartConfirmed.current;
    if (fromIntro) {
      setShowIntro(false);
      introRestartConfirmed.current = false;
    }
    try {
      if (!window.setCodexDesktopConnected) {
        setError(t("ChatGPT 集成不可用。"));
        return;
      }
      if (enabled && !installed) {
        if (!window.installCodexDesktop || !window.getCodexDesktopStatus) {
          setError(t("Ollamax 无法安装 ChatGPT。"));
          return;
        }
        const installResult = await window.installCodexDesktop();
        if (!mounted.current) return;
        if (installResult === "opened") finalPhase = "waiting-for-install";
        else if (installResult !== "cancelled")
          setError(t("Ollamax 无法安装 ChatGPT。"));
        return;
      }
      if (fromIntro || (enabled && !status?.used && !used.current)) {
        if (!window.getCodexDesktopStatus) {
          setError(t("Ollamax 无法读取 ChatGPT 连接状态。"));
          return;
        }
        const liveStatus = await window.getCodexDesktopStatus();
        if (!mounted.current) return;
        setStatus(liveStatus);
        if (liveStatus.running && !restartConfirmed) {
          restartConfirmed = window.confirm(
            t(
              "要重启 ChatGPT 以添加 Ollamax 模型吗？任何正在运行的任务都将停止。",
            ),
          );
          if (!restartConfirmed) return;
        }

        if (!fromIntro && !liveStatus.used && !used.current) {
          introRestartConfirmed.current = restartConfirmed;
          setShowIntro(true);
          return;
        }
      }

      let result: CodexDesktopActionResult =
        await window.setCodexDesktopConnected(enabled, restartConfirmed);

      if (!mounted.current) return;
      setStatus(result.status);
      if (result.restartConfirmationRequired) {
        // Keep focus-driven status refreshes from discarding this operation
        // while the native confirmation dialog temporarily owns focus.
        if (
          !window.confirm(
            enabled
              ? t(
                  "要重启 ChatGPT 以添加 Ollamax 模型吗？任何正在运行的任务都将停止。",
                )
              : t(
                  "要重启 ChatGPT 以移除 Ollamax 模型吗？任何正在运行的任务都将停止。",
                ),
          ) ||
          !mounted.current
        ) {
          return;
        }
        result = await window.setCodexDesktopConnected(enabled, true);
        if (!mounted.current) return;
        setStatus(result.status);
      }

      if (result.restartConfirmationRequired) return;
      if (result.error) {
        setError(result.error);
        return;
      }
      if (
        result.status.connected !== enabled ||
        (!enabled && result.status.disconnectPending)
      ) {
        setError(
          enabled
            ? t("Ollamax 无法将其模型添加到 ChatGPT。")
            : t("Ollamax 无法从 ChatGPT 移除其模型。"),
        );
        return;
      }
      if (fromIntro) {
        setPhase("saving");
        if (!(await saveAcknowledgment())) return;
      }
      if (enabled) {
        setNotice(t("Ollamax 模型已添加，与 Codex 模型并存"));
      } else {
        setNotice(t("已移除 Ollamax 模型 · Codex 模型仍可继续使用"));
      }
    } catch {
      setError(
        nextPhase === "installing"
          ? t("Ollamax 无法安装 ChatGPT。")
          : enabled
            ? t("Ollamax 无法将其模型添加到 ChatGPT。")
            : t("Ollamax 无法从 ChatGPT 移除其模型。"),
      );
    } finally {
      finishOperation(finalPhase);
    }
  };

  return (
    <div
      id="integration-chatgpt"
      className="flex items-center gap-4 rounded-2xl border border-neutral-200 bg-neutral-50 px-5 py-3 dark:border-neutral-700 dark:bg-neutral-800/50"
    >
      <div className="flex min-w-0 flex-1 items-center gap-4">
        <CodexIcon integration={integration} />
        <div className="min-w-0">
          <p className="text-base font-medium text-neutral-950 dark:text-neutral-100">
            ChatGPT
          </p>
          <p
            role={actionError ? "alert" : notice ? "status" : undefined}
            className="mt-1 text-[13px] leading-5 text-neutral-500 dark:text-neutral-400"
          >
            {description}
          </p>
        </div>
      </div>
      <div className="ml-auto flex shrink-0 items-center gap-2.5">
        {acknowledgmentFailed && (
          <button
            type="button"
            aria-label={t("重试保存进度")}
            disabled={pending}
            onClick={() => void retryAcknowledgment()}
            className="text-xs font-medium text-neutral-700 hover:underline disabled:cursor-wait disabled:opacity-50 dark:text-neutral-300"
          >
            {t("重试")}
          </button>
        )}
        <IntegrationConnectButton
          connected={displayedConnected}
          busy={pending}
          progress={statusLabel}
          idleLabel={disconnectPending ? t("重试断开连接") : undefined}
          label={
            disconnectPending
              ? t("重试断开 ChatGPT 连接")
              : showIntro
                ? t("完成连接 ChatGPT")
                : connected
                  ? t("从 ChatGPT 移除 Ollamax 模型")
                  : pending
                    ? t("正在连接 ChatGPT")
                    : t("将 Ollamax 模型添加到 ChatGPT")
          }
          title={
            disconnectPending
              ? t("完成断开 ChatGPT 连接")
              : connected
                ? t("移除 Ollamax 模型")
                : installed
                  ? t("添加 Ollamax 模型")
                  : t("安装 ChatGPT 并添加 Ollamax 模型")
          }
          disabled={pending || showIntro}
          onClick={() => void toggleConnection()}
        />
      </div>
      {showIntro && (
        <CodexConnectedIntro onDone={() => void toggleConnection(true)} />
      )}
    </div>
  );
}
