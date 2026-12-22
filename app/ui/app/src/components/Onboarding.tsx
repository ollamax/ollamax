import { t } from "@/i18n";
import CopyButton from "@/components/CopyButton";
import { CodexDesktopRow } from "@/components/CodexDesktopRow";
import Logo from "@/components/Logo";
import type { OnboardingStep } from "@/lib/onboarding";
import { IntegrationConnectButton } from "@/components/IntegrationConnectButton";
import { Transition } from "@headlessui/react";
import {
  getIntegrationStatuses,
  type IntegrationStatus,
  type IntegrationStatuses,
} from "@/api";
import { INTEGRATION_ICONS } from "@/lib/launchCommands";
import {
  CLAUDE_CONNECTION_TIMEOUT_MS,
  ClaudeConnectionTimeoutError,
  claudeDesktopRecoveryMessage,
  claudeDesktopRequestCountLabel,
  isClaudeConfigured,
  isClaudeConnectionComplete,
  optimisticClaudeConnectionState,
  scheduleClaudeInstallTimeout,
  withClaudeConnectionTimeout,
} from "@/lib/claudeDesktop";
import { isWindowsPlatform } from "@/lib/platform";
import type {
  ClaudeDesktopActionResult,
  ClaudeDesktopStatus,
  CodexDesktopStatus,
} from "@/types/webview";
import { copyTextToClipboard } from "@/utils/clipboard";
import {
  ArrowsRightLeftIcon,
  CommandLineIcon,
  ShieldCheckIcon,
} from "@heroicons/react/24/outline";
import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";

export const FIRST_MODEL_COMMAND = "ollamax";

type ClaudeConnectPhase =
  | "idle"
  | "installing"
  | "waiting-for-install"
  | "connecting"
  | "launching"
  | "disconnecting";

export function shouldShowClaudeConnectedIntro(status: ClaudeDesktopStatus) {
  return status.connected && !status.startFailed && !status.used;
}

function setClaudeConnection(
  enabled: boolean,
  deferLaunch = false,
  restartConfirmed = false,
) {
  if (enabled && deferLaunch && window.prepareClaudeDesktopConnection) {
    return window.prepareClaudeDesktopConnection();
  }
  if (!window.setClaudeDesktopConnected) {
    throw new Error(t("Claude Desktop 连接不可用"));
  }
  return window.setClaudeDesktopConnected(enabled, restartConfirmed);
}

function getClaudeConnectionSummary() {
  return window.getClaudeDesktopConnectionSummary?.() ?? Promise.resolve(null);
}

interface ScreenProps {
  isSigningIn: boolean;
  signInError: string | null;
  onSignIn: () => void;
}

interface WelcomeScreenProps extends ScreenProps {
  isAuthenticated: boolean;
  isLeaving?: boolean;
  completionError?: string | null;
  onRetryCompletion?: () => void;
  onLocal: () => void;
  onSignUp: () => void;
}

interface RunOllamaxScreenProps {
  completionError: string | null;
  onRetryCompletion: () => void;
}

interface ConnectAppsScreenProps {
  initialIntegrations?: IntegrationStatuses;
  initialClaudeStatus?: ClaudeDesktopStatus;
  initialCodexStatus?: CodexDesktopStatus;
}

function TitleBar({ onSignIn }: { onSignIn?: () => void }) {
  const isMacOS =
    typeof navigator !== "undefined" &&
    navigator.platform.toLowerCase().includes("mac");

  return (
    <header
      className={`relative flex shrink-0 items-center justify-center bg-white ${isMacOS ? "h-[52px]" : "h-10"}`}
      onDoubleClick={() => window.doubleClick?.()}
      onMouseDown={() => window.drag?.()}
    >
      {onSignIn && (
        <button
          type="button"
          className="absolute inset-y-0 right-5 flex cursor-pointer items-center rounded-md px-2 text-sm font-normal leading-none text-neutral-500 hover:text-neutral-900 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-neutral-500"
          onClick={onSignIn}
          onMouseDown={(event) => event.stopPropagation()}
        >
          {t("登录")}
        </button>
      )}
    </header>
  );
}

function OnboardingIcon({ compact = false }: { compact?: boolean }) {
  return (
    <div className="flex items-center justify-center">
      <Logo
        size={compact ? 42 : 54}
        containerClassName="mb-0"
        showBackground={false}
      />
    </div>
  );
}

function OnboardingCard({ children }: { children: ReactNode }) {
  return (
    <section className="flex min-h-0 flex-1 items-center justify-center overflow-y-auto bg-white px-6 pb-10 pt-0">
      <div className="flex w-full max-w-[760px] flex-col items-center justify-center bg-white px-10 py-6 text-center">
        {children}
      </div>
    </section>
  );
}

function getOllamaxFeatures() {
  return [
    {
      title: t("连接你的应用"),
      description: t("用开源模型为现有编程应用提供支持"),
      icon: CommandLineIcon,
    },
    {
      title: t("轻松切换模型"),
      description: t("一键在前沿模型之间切换。"),
      icon: ArrowsRightLeftIcon,
    },
    {
      title: t("你的数据始终属于你"),
      description: t("你的提示词数据不会被记录，也不会用于训练。"),
      icon: ShieldCheckIcon,
    },
  ];
}

export function IntroScreen({
  completionError = null,
  onContinue,
  onRetryCompletion,
  isLeaving = false,
}: {
  completionError?: string | null;
  isLeaving?: boolean;
  onContinue: () => void;
  onRetryCompletion?: () => void;
}) {
  return (
    <main className="light-only flex h-screen w-full flex-col overflow-hidden bg-white text-neutral-950">
      <TitleBar />

      <section className="flex min-h-0 flex-1 items-center justify-center overflow-y-auto px-6 pb-10">
        <div className="mx-auto flex min-h-full w-full max-w-[620px] flex-col items-center justify-center py-4 text-center">
          <div className="flex flex-col items-center justify-center gap-2">
            <img
              src="/hello.png"
              alt={t("Ollamax 招手")}
              className="h-[72px] w-[72px] select-none object-contain"
              draggable={false}
            />
            <h1 className="font-rounded text-2xl font-medium leading-8">
              {t("欢迎使用 Ollamax！")}
            </h1>
          </div>
          <p className="mt-4 max-w-[380px] text-sm leading-6 text-neutral-500">
            {t("用编程智能体运行开源模型，减少开支，同时保护数据隐私。")}
          </p>
          <div className="mx-auto mt-8 flex w-fit max-w-full flex-col gap-6 text-left">
            {getOllamaxFeatures().map((feature) => {
              const Icon = feature.icon;

              return (
                <div key={feature.title} className="flex items-start gap-4">
                  <Icon className="mt-0.5 h-7 w-7 shrink-0 stroke-[1.5] text-neutral-700" />
                  <div>
                    <h2 className="text-sm font-medium text-neutral-950">
                      {feature.title}
                    </h2>
                    <p className="mt-0.5 text-[13px] leading-5 text-neutral-500">
                      {feature.description}
                    </p>
                  </div>
                </div>
              );
            })}
          </div>

          <button
            type="button"
            className="mt-8 flex h-11 w-full max-w-[240px] cursor-pointer items-center justify-center rounded-full bg-neutral-900 px-5 font-sans text-sm font-normal text-white transition-colors hover:bg-neutral-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-neutral-500"
            onClick={onContinue}
            disabled={isLeaving}
            aria-busy={isLeaving || undefined}
          >
            {t("继续")}
          </button>
          <InlineError message={completionError} />
          {completionError && onRetryCompletion && (
            <button
              type="button"
              className="mt-2 cursor-pointer rounded-md px-3 py-1 text-sm font-normal text-neutral-600 underline decoration-neutral-300 underline-offset-4 hover:text-neutral-950 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-neutral-500"
              onClick={onRetryCompletion}
            >
              {t("再试一次")}
            </button>
          )}
        </div>
      </section>
    </main>
  );
}

function InlineError({
  message,
  className = "mt-3 text-sm",
}: {
  message: string | null;
  className?: string;
}) {
  if (!message) return null;

  return (
    <p role="alert" className={`${className} text-red-600`}>
      {message}
    </p>
  );
}

export function WelcomeScreen({
  isAuthenticated,
  isSigningIn,
  isLeaving = false,
  signInError,
  completionError = null,
  onSignIn,
  onSignUp,
  onLocal,
  onRetryCompletion,
}: WelcomeScreenProps) {
  return (
    <main className="light-only flex min-h-screen w-full flex-col bg-white text-neutral-950">
      <TitleBar onSignIn={isAuthenticated ? undefined : onSignIn} />
      <OnboardingCard>
        <OnboardingIcon />
        <h1 className="mt-7 font-rounded text-2xl font-medium leading-8">
          {t("创建账户")}
        </h1>
        <p className="mt-3 max-w-[400px] text-sm leading-6 text-neutral-400">
          {t("创建账户，以使用更快、更大的开源模型。")}
        </p>
        <p className="mt-1 max-w-[400px] text-sm leading-6 text-neutral-400">
          {t("你的数据绝不会被记录或用于训练。")}
        </p>

        <div className="mt-7 flex w-full max-w-[240px] flex-col items-center">
          <button
            type="button"
            className="flex h-11 w-full cursor-pointer items-center justify-center rounded-full bg-neutral-900 px-5 font-sans text-sm font-normal text-white transition-colors hover:bg-neutral-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-neutral-500 disabled:cursor-wait disabled:opacity-70"
            onClick={onSignUp}
            disabled={isSigningIn || isLeaving}
            aria-busy={isSigningIn || isLeaving}
          >
            {isLeaving
              ? t("正在打开应用…")
              : isSigningIn
                ? t("请在浏览器中完成…")
                : t("注册")}
          </button>
          <button
            type="button"
            className="mt-2 cursor-pointer rounded-md px-3 py-2 text-sm font-normal text-neutral-600 underline decoration-neutral-300 underline-offset-4 hover:text-neutral-950 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-neutral-500"
            onClick={onLocal}
            disabled={isLeaving}
          >
            {t("不用了，我在本地使用 Ollamax")}
          </button>
          <InlineError message={signInError ?? completionError} />
          {completionError && onRetryCompletion && (
            <button
              type="button"
              className="mt-2 cursor-pointer rounded-md px-3 py-1 text-sm font-normal text-neutral-600 underline decoration-neutral-300 underline-offset-4 hover:text-neutral-950 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-neutral-500"
              onClick={onRetryCompletion}
            >
              {t("再试一次")}
            </button>
          )}
        </div>
      </OnboardingCard>
    </main>
  );
}

export function RunOllamaxScreen({
  completionError,
  onRetryCompletion,
}: RunOllamaxScreenProps) {
  return (
    <main className="light-only flex min-h-screen w-full flex-col bg-white text-neutral-950">
      <TitleBar />
      <OnboardingCard>
        <OnboardingIcon compact />
        <h1 className="mt-6 font-rounded text-[22px] font-medium leading-7">
          {t("运行 Ollamax")}
        </h1>

        <div className="mt-6 grid h-12 w-full max-w-[330px] grid-cols-[minmax(0,1fr)_32px] items-center rounded-full bg-neutral-100 px-4 pr-3">
          <code className="min-w-0 truncate text-left font-mono text-sm">
            {FIRST_MODEL_COMMAND}
          </code>
          <CopyButton
            content={FIRST_MODEL_COMMAND}
            size="md"
            title={t("复制命令到剪贴板")}
            className="shrink-0 text-neutral-400 hover:!bg-transparent hover:!text-neutral-400"
          />
        </div>

        <p className="mt-3 max-w-xs text-[13px] leading-5 text-neutral-400">
          {t("在终端中运行以下命令以开始使用。")}
        </p>

        <InlineError message={completionError} />
        {completionError && (
          <button
            type="button"
            className="mt-2 cursor-pointer rounded-md px-3 py-1 text-sm font-normal text-neutral-600 underline decoration-neutral-300 underline-offset-4 hover:text-neutral-950 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-neutral-500"
            onClick={onRetryCompletion}
          >
            {t("再试一次")}
          </button>
        )}
      </OnboardingCard>
    </main>
  );
}

function LaunchCommandIcon({ id }: { id: string }) {
  const icon = INTEGRATION_ICONS[id];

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

export function ClaudeConnectedIntro({ onDone }: { onDone: () => void }) {
  return (
    <div className="claude-connected-backdrop fixed inset-0 z-50 flex items-center justify-center bg-black/20 p-6 dark:bg-black/50">
      <section
        role="dialog"
        aria-modal="true"
        aria-labelledby="claude-connected-title"
        aria-describedby="claude-connected-description"
        className="claude-connected-dialog relative w-full max-w-md overflow-hidden rounded-2xl bg-white font-sans shadow-2xl ring-1 ring-black/10 dark:bg-neutral-800 dark:ring-white/10"
      >
        <img
          src="/claude-connected.png"
          alt={t("Ollamax 设置中的 Claude 模型映射示例")}
          width={896}
          height={768}
          className="h-auto w-full object-contain"
          draggable={false}
        />
        <div className="p-6 pt-8">
          <h2
            id="claude-connected-title"
            className="font-rounded text-lg font-medium leading-6 text-neutral-950 dark:text-neutral-100"
          >
            {t("在 Claude 中轻松使用 Ollamax 模型")}
          </h2>
          <p
            id="claude-connected-description"
            className="mt-2 text-[13px] leading-5 text-neutral-500 dark:text-neutral-400"
          >
            {t(
              "Ollamax 会自动为你路由 Claude 模型。打开 Ollamax\r\n            设置即可更改 Claude Desktop 使用的模型。",
            )}
          </p>
          <div className="mt-11 flex justify-end">
            <button
              type="button"
              autoFocus
              className="rounded-full bg-neutral-100 px-6 py-2 text-sm font-normal text-neutral-950 transition-colors hover:bg-neutral-200 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-neutral-500 dark:bg-white dark:hover:bg-neutral-100"
              onClick={onDone}
            >
              {t("继续")}
            </button>
          </div>
        </div>
      </section>
    </div>
  );
}

export function ConnectAppsScreen({
  initialIntegrations,
  initialClaudeStatus,
  initialCodexStatus,
}: ConnectAppsScreenProps) {
  const isWindows = isWindowsPlatform();
  const [copyNotice, setCopyNotice] = useState<{
    sequence: number;
    id: string;
    name: string;
    command: string;
    copied: boolean;
    visible: boolean;
  } | null>(null);
  const copyInFlight = useRef(false);
  const copySequence = useRef(0);
  const copyNoticeRef = useRef<HTMLDivElement>(null);
  const [initialClaudeStatusSettled, setInitialClaudeStatusSettled] = useState(
    Boolean(initialClaudeStatus),
  );
  const [claudeError, setClaudeError] = useState<string | null>(null);
  const [claudeStatus, setClaudeStatus] = useState<ClaudeDesktopStatus | null>(
    initialClaudeStatus ?? null,
  );
  const [claudePhase, setClaudePhase] = useState<ClaudeConnectPhase>("idle");
  const [showClaudeConnectedIntro, setShowClaudeConnectedIntro] =
    useState(false);
  const claudeConnectedIntroPending = useRef(false);
  const claudeRestartConfirmed = useRef(false);
  const screenMounted = useRef(true);
  const [integrationStatuses, setIntegrationStatuses] =
    useState<IntegrationStatuses | null>(initialIntegrations ?? null);
  const [statusError, setStatusError] = useState(false);

  useEffect(() => {
    screenMounted.current = true;
    return () => {
      screenMounted.current = false;
    };
  }, []);

  useEffect(() => {
    if (!copyNotice?.copied) return;
    const timeout = window.setTimeout(() => {
      setCopyNotice((current) => current && { ...current, visible: false });
    }, 6000);
    return () => window.clearTimeout(timeout);
  }, [copyNotice?.sequence, copyNotice?.copied]);

  useEffect(() => {
    if (!copyNotice?.visible || copyNotice.copied) return;

    const dismiss = () => {
      setCopyNotice((current) =>
        current && !current.copied ? { ...current, visible: false } : current,
      );
    };
    const onPointerDown = (event: PointerEvent) => {
      if (!copyNoticeRef.current?.contains(event.target as Node)) dismiss();
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !event.defaultPrevented) dismiss();
    };
    window.addEventListener("pointerdown", onPointerDown);
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("pointerdown", onPointerDown);
      window.removeEventListener("keydown", onKeyDown);
    };
  }, [copyNotice?.copied, copyNotice?.visible]);

  const refreshClaudeStatus = useCallback(async () => {
    if (isWindows) return null;
    if (!window.getClaudeDesktopConnectionSummary) {
      return null;
    }
    try {
      const status = await getClaudeConnectionSummary();
      if (!status || !screenMounted.current) return null;
      setClaudeStatus(status);
      setClaudeError(null);
      return status;
    } catch {
      if (screenMounted.current) {
        setClaudeError(t("Ollamax 无法读取 Claude 连接状态。"));
      }
      return null;
    }
  }, [isWindows]);

  useEffect(() => {
    let active = true;
    const integrations = initialIntegrations
      ? Promise.resolve(initialIntegrations)
      : getIntegrationStatuses();

    void integrations.then(
      (statuses) => {
        if (!active) return;
        setIntegrationStatuses(statuses);
      },
      () => {
        if (!active) return;
        setStatusError(true);
      },
    );

    return () => {
      active = false;
    };
  }, [initialIntegrations]);

  useEffect(() => {
    let active = true;
    const claude = initialClaudeStatus
      ? Promise.resolve(initialClaudeStatus)
      : getClaudeConnectionSummary();

    void claude.then(
      (status) => {
        if (!active) return;
        setClaudeStatus(status);
        setInitialClaudeStatusSettled(true);
      },
      () => {
        if (!active) return;
        setClaudeError(t("Ollamax 无法读取 Claude 连接状态。"));
        setInitialClaudeStatusSettled(true);
      },
    );

    return () => {
      active = false;
    };
  }, [initialClaudeStatus]);

  const openConnectedClaude = useCallback(
    async (status: ClaudeDesktopStatus) => {
      if (!status.connected || status.running || !window.openClaudeDesktop) {
        return null;
      }
      try {
        return (await window.openClaudeDesktop()) || null;
      } catch {
        return t("Ollamax 已连接 Claude，但无法打开该应用。");
      }
    },
    [],
  );

  const finishClaudeConnection = useCallback(
    async (status: ClaudeDesktopStatus) => {
      if (claudeConnectedIntroPending.current) return null;
      if (shouldShowClaudeConnectedIntro(status)) {
        claudeConnectedIntroPending.current = true;
        setShowClaudeConnectedIntro(true);
        window.activateOllamax?.();
        return null;
      }

      return openConnectedClaude(status);
    },
    [openConnectedClaude],
  );

  const reconcileLateClaudeAction = useCallback(
    (enabled: boolean) =>
      (settled: PromiseSettledResult<ClaudeDesktopActionResult>) => {
        if (!screenMounted.current) return;

        if (settled.status === "fulfilled") {
          const result = settled.value;
          setClaudeStatus(result.status);
          setClaudeError(result.error || null);
          if (result.error || !enabled) return;

          void finishClaudeConnection(result.status).then(
            (completionError) => {
              if (completionError && screenMounted.current) {
                setClaudeError(completionError);
              }
            },
            () => {
              if (screenMounted.current) {
                setClaudeError(t("Ollamax 已连接 Claude，但无法打开该应用。"));
              }
            },
          );
          return;
        }

        void refreshClaudeStatus().then(() => {
          if (screenMounted.current) {
            setClaudeError(
              enabled
                ? t("Ollamax 无法连接到 Claude。")
                : t("Ollamax 无法断开与 Claude 的连接。"),
            );
          }
        });
      },
    [finishClaudeConnection, refreshClaudeStatus],
  );

  const dismissClaudeConnectedIntro = async () => {
    if (!window.setClaudeDesktopConnected || claudePhase !== "idle") return;
    setClaudePhase("launching");
    try {
      const liveStatus = await withClaudeConnectionTimeout(
        getClaudeConnectionSummary(),
      );
      if (!screenMounted.current) return;
      if (!liveStatus) {
        throw new Error(t("Claude Desktop 连接状态不可用"));
      }
      setClaudeStatus(liveStatus);

      let restartConfirmed = claudeRestartConfirmed.current;
      if (liveStatus.running && !restartConfirmed) {
        restartConfirmed = window.confirm(
          t(
            "要重启 Claude Desktop 以使用 Ollamax 吗？任何正在运行的任务都将停止。",
          ),
        );
        if (!screenMounted.current) return;
        if (!restartConfirmed) {
          setClaudePhase("idle");
          return;
        }
      }

      claudeConnectedIntroPending.current = false;
      claudeRestartConfirmed.current = false;
      setShowClaudeConnectedIntro(false);
      const result = await withClaudeConnectionTimeout(
        window.setClaudeDesktopConnected(true, restartConfirmed),
        CLAUDE_CONNECTION_TIMEOUT_MS,
        reconcileLateClaudeAction(true),
      );
      setClaudeStatus(result.status);
      setClaudeError(result.error || null);
    } catch (error) {
      setClaudeError(
        error instanceof ClaudeConnectionTimeoutError
          ? t("Claude 启动时间过长。请检查 Claude 并重试。")
          : t("Ollamax 已连接 Claude，但无法打开该应用。"),
      );
    } finally {
      setClaudePhase("idle");
    }
  };

  useEffect(() => {
    const handleFocus = () => void refreshClaudeStatus();
    window.addEventListener("focus", handleFocus);
    return () => window.removeEventListener("focus", handleFocus);
  }, [refreshClaudeStatus]);

  useEffect(() => {
    if (!claudeStatus?.connected || !window.getClaudeDesktopRequestCount) {
      return;
    }

    let active = true;
    let checking = false;
    const refreshRequestCount = async () => {
      if (!active || checking || document.visibilityState === "hidden") return;
      checking = true;
      try {
        const routedRequests = await window.getClaudeDesktopRequestCount?.();
        if (!active || routedRequests === undefined) return;
        setClaudeStatus((current) => {
          if (!current || current.routedRequests === routedRequests) {
            return current;
          }
          return { ...current, routedRequests };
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
  }, [claudeStatus?.connected]);

  useEffect(() => {
    if (claudePhase !== "waiting-for-install") return;

    let active = true;
    let completing = false;
    let checking = false;
    const checkForInstall = async () => {
      if (checking) return;
      if (
        !window.getClaudeDesktopConnectionSummary ||
        !window.setClaudeDesktopConnected
      ) {
        return;
      }
      checking = true;
      try {
        const status = await withClaudeConnectionTimeout(
          getClaudeConnectionSummary(),
        );
        if (!status) return;
        if (!active) return;
        setClaudeStatus(status);
        if (!status.installed || completing) return;
        completing = true;

        if (status.running) {
          setClaudePhase("idle");
          setClaudeError(
            t("Claude 已安装。请开启“连接”，以使用 Ollamax 重启它。"),
          );
          return;
        }

        setClaudePhase("connecting");
        claudeRestartConfirmed.current = false;
        const result = await withClaudeConnectionTimeout(
          setClaudeConnection(true, !status.used, false),
          CLAUDE_CONNECTION_TIMEOUT_MS,
          reconcileLateClaudeAction(true),
        );
        if (!screenMounted.current) return;
        setClaudeStatus(result.status);
        let actionError = result.error || null;
        if (!actionError && result.status.connected) {
          actionError = await finishClaudeConnection(result.status);
        } else if (!actionError) {
          actionError = t("Ollamax 无法连接到 Claude。");
        }
        setClaudeError(actionError);
        setClaudePhase("idle");
      } catch (error) {
        if (!screenMounted.current) return;
        setClaudePhase("idle");
        setClaudeError(
          error instanceof ClaudeConnectionTimeoutError
            ? t("Claude 连接时间过长。请检查 Claude 并重试。")
            : t("Ollamax 无法完成 Claude 的连接。"),
        );
      } finally {
        checking = false;
      }
    };

    void checkForInstall();
    const interval = window.setInterval(checkForInstall, 1000);
    const timeout = scheduleClaudeInstallTimeout(() => {
      if (!active) return;
      setClaudePhase("idle");
      setClaudeError(t("未检测到 Claude 安装。请重试。"));
    });
    return () => {
      active = false;
      window.clearInterval(interval);
      window.clearTimeout(timeout);
    };
  }, [claudePhase, finishClaudeConnection, reconcileLateClaudeAction]);

  const copyLaunchCommand = async (item: IntegrationStatus) => {
    if (!item.command || copyInFlight.current) return;
    copyInFlight.current = true;
    let copied = false;
    try {
      copied = await copyTextToClipboard(item.command);
    } catch {
      // Keep the command available for manual copying when clipboard access fails.
    } finally {
      copyInFlight.current = false;
    }
    if (!screenMounted.current) return;
    setCopyNotice({
      sequence: ++copySequence.current,
      id: item.id,
      name: item.name,
      command: item.command,
      copied,
      visible: true,
    });
  };

  const connectClaude = async () => {
    if (claudePhase !== "idle") return;
    if (
      !window.getClaudeDesktopConnectionSummary ||
      !window.setClaudeDesktopConnected
    ) {
      setClaudeError(t("Claude 连接仅在 Ollamax macOS 应用中可用。"));
      return;
    }

    setCopyNotice((current) => current && { ...current, visible: false });
    setClaudeError(null);
    const enabling = claudeStatus ? !isClaudeConfigured(claudeStatus) : true;
    setClaudePhase(enabling ? "connecting" : "disconnecting");

    let status: ClaudeDesktopStatus | null;
    try {
      status = await withClaudeConnectionTimeout(getClaudeConnectionSummary());
    } catch (error) {
      setClaudePhase("idle");
      setClaudeError(
        error instanceof ClaudeConnectionTimeoutError
          ? enabling
            ? t("Claude 连接耗时过长。请重试。")
            : t("Claude 断开连接耗时过长。请重试。")
          : t("Ollamax 无法读取 Claude 连接状态。"),
      );
      return;
    }
    if (!screenMounted.current) return;
    if (!status) {
      setClaudePhase("idle");
      setClaudeError(t("Ollamax 无法读取 Claude 连接状态。"));
      return;
    }
    setClaudeStatus(status);

    // Claude's profile can change between refreshes. If it already matches
    // the requested state, finish the UI flow without restarting Claude.
    if (isClaudeConnectionComplete(enabling, status)) {
      claudeRestartConfirmed.current = false;
      const completionError = enabling
        ? await finishClaudeConnection(status)
        : null;
      setClaudeError(completionError);
      setClaudePhase("idle");
      return;
    }

    if (enabling && !status.installed) {
      if (!window.installClaudeDesktop) {
        setClaudePhase("idle");
        setClaudeError(t("Ollamax 无法打开 Claude 安装程序。"));
        return;
      }
      setClaudePhase("installing");
      let installResult: "opened" | "cancelled" | "failed" = "failed";
      try {
        installResult = await window.installClaudeDesktop();
      } catch {
        // The error below is shared with a rejected native install request.
      }
      if (installResult === "cancelled") {
        setClaudePhase("idle");
        return;
      }
      if (installResult !== "opened") {
        setClaudePhase("idle");
        setClaudeError(t("Ollamax 无法打开 Claude 安装程序。"));
        return;
      }
      setClaudePhase("waiting-for-install");
      return;
    }

    let restartConfirmed = false;
    if (status.running) {
      restartConfirmed = window.confirm(
        enabling
          ? t(
              "要重启 Claude Desktop 以使用 Ollamax 吗？任何正在运行的任务都将停止。",
            )
          : t(
              "要重启 Claude Desktop 以移除 Ollamax 吗？任何正在运行的任务都将停止。",
            ),
      );
      if (!screenMounted.current) return;
      if (!restartConfirmed) {
        setClaudePhase("idle");
        return;
      }
    }

    claudeRestartConfirmed.current = restartConfirmed;
    try {
      const result = await withClaudeConnectionTimeout(
        setClaudeConnection(
          enabling,
          enabling && !status.used,
          restartConfirmed,
        ),
        CLAUDE_CONNECTION_TIMEOUT_MS,
        reconcileLateClaudeAction(enabling),
      );
      setClaudeStatus(result.status);
      let actionError = result.error || null;
      if (!actionError && enabling && result.status.connected) {
        const openError = await finishClaudeConnection(result.status);
        actionError = openError;
      } else if (
        !actionError &&
        (enabling ? !result.status.connected : result.status.configured)
      ) {
        actionError = enabling
          ? t("Ollamax 无法连接到 Claude。")
          : t("Ollamax 无法断开与 Claude 的连接。");
      }
      setClaudeError(actionError);
    } catch (error) {
      setClaudeError(
        error instanceof ClaudeConnectionTimeoutError
          ? enabling
            ? t("Claude 连接耗时过长。请重试。")
            : t("Claude 断开连接耗时过长。请重试。")
          : enabling
            ? t("Ollamax 无法连接到 Claude。")
            : t("Ollamax 无法断开与 Claude 的连接。"),
      );
    } finally {
      if (!claudeConnectedIntroPending.current) {
        claudeRestartConfirmed.current = false;
      }
      setClaudePhase("idle");
    }
  };

  const claudeIntegration = isWindows
    ? undefined
    : integrationStatuses?.find((item) => item.id === "claude-desktop");
  const codexIntegration = isWindows
    ? undefined
    : (integrationStatuses?.find((item) => item.id === "chatgpt") ?? {
        id: "chatgpt",
        name: t("ChatGPT（桌面版）"),
        description: t("在 ChatGPT 中使用 Ollamax 模型"),
        installed: false,
      });
  const launchIntegrations =
    integrationStatuses?.filter(
      (item) =>
        item.id !== "claude-desktop" && item.id !== "chatgpt" && item.command,
    ) ?? [];
  const claudeConnected = claudeStatus?.connected ?? false;
  const claudeConfigured = claudeStatus
    ? isClaudeConfigured(claudeStatus)
    : false;
  const pendingClaudeConnection =
    claudePhase === "installing" ||
    claudePhase === "waiting-for-install" ||
    claudePhase === "connecting" ||
    claudePhase === "launching"
      ? true
      : claudePhase === "disconnecting"
        ? false
        : null;
  const claudeToggleConfigured = optimisticClaudeConnectionState(
    claudeConfigured,
    pendingClaudeConnection,
  );
  const claudeInstalled =
    claudeStatus?.installed ?? claudeIntegration?.installed ?? false;
  const isConnectingClaude = claudePhase !== "idle";
  const claudeStatusLabel =
    claudePhase === "installing"
      ? t("正在下载…")
      : claudePhase === "waiting-for-install"
        ? t("正在完成安装…")
        : claudePhase === "connecting"
          ? t("正在连接…")
          : claudePhase === "launching"
            ? t("正在打开…")
            : claudePhase === "disconnecting"
              ? t("正在断开连接…")
              : null;
  const claudeGuidance = claudeDesktopRecoveryMessage(
    claudeStatus?.error,
    claudeError,
  );
  const launchIntegrationCard = (item: IntegrationStatus) => {
    const copied =
      copyNotice?.id === item.id && copyNotice.copied && copyNotice.visible;
    return (
      <button
        key={item.id}
        id={`integration-${item.id}`}
        type="button"
        onClick={() => copyLaunchCommand(item)}
        aria-label={
          copied
            ? `${item.name}${t(" 命令已复制")}`
            : `${t("复制 ")}${item.name}${t(" 命令")}`
        }
        title={t(item.description)}
        className="relative isolate flex min-w-0 items-center gap-3 rounded-2xl border border-neutral-200 bg-white px-4 py-3 text-left transition-colors duration-700 hover:bg-neutral-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-neutral-500 motion-reduce:transition-none dark:border-neutral-700 dark:bg-neutral-900 dark:hover:bg-neutral-800"
      >
        {copied && (
          <span
            key={copyNotice?.sequence}
            aria-hidden="true"
            className="apps-copy-card-feedback pointer-events-none absolute inset-0 -z-10 rounded-[inherit] bg-neutral-100 ring-1 ring-inset ring-neutral-300/70 dark:bg-neutral-700/60 dark:ring-neutral-500/50"
          />
        )}
        <LaunchCommandIcon id={item.id} />
        <span className="min-w-0 flex-1 truncate text-sm font-medium text-neutral-950 dark:text-neutral-100">
          {t(item.name)}
        </span>
      </button>
    );
  };
  const claudeRow = claudeIntegration ? (
    <div
      id={`integration-${claudeIntegration.id}`}
      className="flex items-center gap-4 rounded-2xl border border-neutral-200 bg-neutral-50 px-5 py-3 transition-colors duration-700 motion-reduce:transition-none dark:border-neutral-700 dark:bg-neutral-800/50"
    >
      <div className="flex min-w-0 flex-1 items-center gap-4">
        <LaunchCommandIcon id={claudeIntegration.id} />
        <div className="min-w-0">
          <p className="text-base font-medium text-neutral-950 dark:text-neutral-100">
            Claude Code
          </p>
          <p
            role={claudeGuidance ? "alert" : undefined}
            className="mt-1 text-[13px] leading-5 text-neutral-500 dark:text-neutral-400"
          >
            {claudeGuidance ??
              (claudeConnected
                ? `${t("已连接到 Ollamax · ")}${claudeDesktopRequestCountLabel(claudeStatus?.routedRequests ?? 0)}`
                : claudePhase === "installing"
                  ? t("Ollamax 正在下载 Claude 安装程序…")
                  : claudePhase === "waiting-for-install"
                    ? t("完成安装 Claude，Ollamax 将自动进行连接。")
                    : claudePhase === "connecting"
                      ? t("正在将 Claude 连接到 Ollamax…")
                      : claudePhase === "launching"
                        ? t("正在打开 Claude…")
                        : claudePhase === "disconnecting"
                          ? t("正在恢复 Claude 的常规连接…")
                          : !claudeInstalled
                            ? t("我们将下载 Claude 并将其连接到 Ollamax。")
                            : t("在 Claude Code 中使用 Ollamax 模型。"))}
          </p>
        </div>
      </div>
      <IntegrationConnectButton
        connected={claudeToggleConfigured}
        busy={!initialClaudeStatusSettled || isConnectingClaude}
        progress={isConnectingClaude ? claudeStatusLabel : null}
        label={
          claudeConfigured
            ? t("断开 Claude")
            : isConnectingClaude
              ? t("正在连接 Claude")
              : t("连接 Claude")
        }
        title={claudeConfigured ? t("断开连接") : t("连接")}
        disabled={!initialClaudeStatusSettled || isConnectingClaude}
        onClick={connectClaude}
      />
    </div>
  ) : null;

  return (
    <main className="relative flex min-h-0 w-full flex-1 flex-col overflow-hidden bg-white text-neutral-950 dark:bg-neutral-900 dark:text-neutral-100">
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain px-6 pb-6 pt-4">
        <section className="min-h-0 flex-1">
          <div className="mx-auto w-full max-w-[620px] text-left">
            {integrationStatuses ? (
              <div className="space-y-8 pb-4 pt-2">
                {(claudeIntegration || codexIntegration) && (
                  <section aria-labelledby="recommended-heading">
                    <h2
                      id="recommended-heading"
                      className="text-xs font-medium uppercase tracking-wider text-neutral-400 dark:text-neutral-500"
                    >
                      {t("推荐")}
                    </h2>
                    <div className="mt-2 space-y-2 bg-white dark:bg-neutral-900">
                      {claudeRow}
                      {codexIntegration && (
                        <CodexDesktopRow
                          integration={codexIntegration}
                          initialStatus={initialCodexStatus}
                        />
                      )}
                    </div>
                  </section>
                )}

                {launchIntegrations.length > 0 && (
                  <section aria-labelledby="terminal-heading">
                    <h2
                      id="terminal-heading"
                      className="text-xs font-medium uppercase tracking-wider text-neutral-400 dark:text-neutral-500"
                    >
                      {isWindows ? t("应用") : t("其他应用")}
                    </h2>
                    <div className="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-2">
                      {launchIntegrations.map(launchIntegrationCard)}
                    </div>
                  </section>
                )}

                {!claudeIntegration &&
                  !codexIntegration &&
                  launchIntegrations.length === 0 && (
                    <p className="py-12 text-center text-sm text-neutral-400 dark:text-neutral-500">
                      {t("未找到应用。")}
                    </p>
                  )}
              </div>
            ) : statusError ? (
              <p role="alert" className="mt-8 text-sm text-red-600">
                {t("无法加载集成。")}
              </p>
            ) : (
              <p className="mt-8 text-sm text-neutral-400 dark:text-neutral-500">
                {t("正在检查集成…")}
              </p>
            )}
          </div>
        </section>
      </div>
      {copyNotice && (
        <Transition
          appear
          show={copyNotice.visible}
          as="div"
          className="apps-copy-hint pointer-events-none absolute right-4 top-4 z-30 w-[360px] max-w-[calc(100%-2rem)]"
        >
          <div
            ref={copyNoticeRef}
            role={copyNotice.copied ? "status" : "alert"}
            aria-live={copyNotice.copied ? "polite" : "assertive"}
            aria-atomic="true"
            className={`flex items-start gap-3 rounded-2xl border border-neutral-200/80 bg-neutral-100/95 p-4 text-[13px] shadow-lg shadow-black/10 backdrop-blur-xl dark:border-white/10 dark:bg-neutral-700/90 dark:shadow-black/30 ${!copyNotice.copied && copyNotice.visible ? "pointer-events-auto" : ""}`}
          >
            <div aria-hidden="true" className="shrink-0">
              <LaunchCommandIcon id={copyNotice.id} />
            </div>
            <div className="min-w-0 flex-1">
              <p className="font-semibold leading-5 text-neutral-900 dark:text-neutral-100">
                {copyNotice.copied
                  ? t("启动命令已复制。")
                  : `${t("无法复制 ")}${copyNotice.name}${t(" 命令")}`}
              </p>
              <p className="mt-0.5 leading-5 text-neutral-600 dark:text-neutral-200">
                {copyNotice.copied
                  ? t("将其粘贴到终端中")
                  : t("选择并复制下方命令，然后将其粘贴到终端中。")}
              </p>
              {!copyNotice.copied && (
                <code className="mt-2 block select-all break-all rounded-md bg-white/70 px-3 py-2 text-xs dark:bg-neutral-900/60">
                  {copyNotice.command}
                </code>
              )}
            </div>
          </div>
        </Transition>
      )}
      {showClaudeConnectedIntro && (
        <ClaudeConnectedIntro
          onDone={() => void dismissClaudeConnectedIntro()}
        />
      )}
    </main>
  );
}

interface OnboardingProps extends ScreenProps {
  completionError: string | null;
  isAuthenticated: boolean;
  onOpenApps: () => Promise<boolean>;
  onRetryCompletion: () => void;
  onSignUp: () => void;
  onUseLocal: () => void;
}

export default function Onboarding(props: OnboardingProps) {
  const [step, setStep] = useState<OnboardingStep>("intro");
  const [isLeaving, setIsLeaving] = useState(false);
  const leavingRef = useRef(false);
  const authenticationHandoffStarted = useRef(false);
  const { onOpenApps } = props;

  const leave = useCallback(async () => {
    if (leavingRef.current) return;
    leavingRef.current = true;
    setIsLeaving(true);
    const opened = await onOpenApps();
    if (!opened) {
      leavingRef.current = false;
      setIsLeaving(false);
    }
  }, [onOpenApps]);

  useEffect(() => {
    window.setOnboardingWindow?.(true);
    return () => window.setOnboardingWindow?.(false);
  }, []);

  useEffect(() => {
    if (!props.isAuthenticated) {
      authenticationHandoffStarted.current = false;
      return;
    }
    if (step !== "welcome" || authenticationHandoffStarted.current) return;
    // A failed save waits for an explicit retry, even if query updates replace
    // the callback. StrictMode must not start a second completion either.
    authenticationHandoffStarted.current = true;
    void leave();
  }, [step, props.isAuthenticated, leave]);

  if (step === "run") {
    return (
      <RunOllamaxScreen
        completionError={props.completionError}
        onRetryCompletion={props.onRetryCompletion}
      />
    );
  }

  if (step === "intro") {
    return (
      <IntroScreen
        completionError={props.completionError}
        isLeaving={isLeaving}
        onRetryCompletion={() => void leave()}
        onContinue={() => {
          if (props.isAuthenticated) void leave();
          else setStep("welcome");
        }}
      />
    );
  }

  return (
    <WelcomeScreen
      {...props}
      isLeaving={isLeaving}
      onRetryCompletion={() => void leave()}
      onLocal={() => {
        if (leavingRef.current) return;
        props.onUseLocal();
        setStep("run");
      }}
    />
  );
}
