import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  ArrowPathIcon,
  CommandLineIcon,
  PlayIcon,
  StopIcon,
  TrashIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import { Button } from "@/components/ui/button";
import CopyButton from "@/components/CopyButton";
import { t } from "@/i18n";
import {
  cancelCLIRun,
  getCLIRun,
  getCLIStatus,
  openCLITerminal,
  startCLIRun,
  type CLIRun,
} from "@/api";
import { buildQuickCommand, CLI_OPERATIONS } from "@/lib/cliCommand";

const HISTORY_KEY = "ollamax:cli-history";

function loadHistory(): string[] {
  try {
    const raw = localStorage.getItem(HISTORY_KEY);
    const arr = raw ? JSON.parse(raw) : [];
    return Array.isArray(arr) ? arr.filter((x) => typeof x === "string") : [];
  } catch {
    return [];
  }
}

function saveHistory(list: string[]) {
  try {
    localStorage.setItem(HISTORY_KEY, JSON.stringify(list.slice(-60)));
  } catch {
    // ignore storage quota errors
  }
}

export function CLIScreen() {
  const statusQuery = useQuery({
    queryKey: ["cliStatus"],
    queryFn: getCLIStatus,
  });

  const groups = useMemo(
    () => Array.from(new Set(CLI_OPERATIONS.map((o) => o.group))),
    [],
  );
  const [opId, setOpId] = useState(CLI_OPERATIONS[0].id);
  const selectedOp = useMemo(
    () => CLI_OPERATIONS.find((o) => o.id === opId) ?? CLI_OPERATIONS[0],
    [opId],
  );
  const [fieldValues, setFieldValues] = useState<Record<string, string>>({});
  const [quickError, setQuickError] = useState<string | null>(null);

  const selectOp = (nextId: string) => {
    setOpId(nextId);
    setQuickError(null);
    const next = CLI_OPERATIONS.find((o) => o.id === nextId);
    const defaults: Record<string, string> = {};
    for (const f of next?.fields ?? []) {
      if (f.defaultValue !== undefined) defaults[f.key] = f.defaultValue;
    }
    setFieldValues(defaults);
  };

  const [input, setInput] = useState("");
  const [history, setHistory] = useState<string[]>(() => loadHistory());
  const [historyIndex, setHistoryIndex] = useState<number>(-1);
  const [runs, setRuns] = useState<Record<string, CLIRun>>({});
  const [order, setOrder] = useState<string[]>([]);
  const [activeId, setActiveId] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [autoScroll, setAutoScroll] = useState(true);
  const preRef = useRef<HTMLPreElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  // Poll all currently running executions.
  const runningIds = useMemo(
    () =>
      order.filter((id) => runs[id] && runs[id].status === "running").join(","),
    [order, runs],
  );
  useEffect(() => {
    if (!runningIds) return;
    let cancelled = false;
    const ids = runningIds.split(",").filter(Boolean);
    const timer = window.setInterval(async () => {
      for (const id of ids) {
        try {
          const snap = await getCLIRun(id);
          if (cancelled) return;
          setRuns((prev) => ({ ...prev, [snap.id]: snap }));
        } catch {
          // transient polling error ignored; next tick retries
        }
      }
    }, 700);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [runningIds]);

  const activeRun = activeId ? runs[activeId] : undefined;

  useEffect(() => {
    if (autoScroll && preRef.current) {
      preRef.current.scrollTop = preRef.current.scrollHeight;
    }
  }, [activeRun?.output, autoScroll]);

  const launch = useCallback(async (command: string) => {
    const trimmed = command.trim();
    if (!trimmed) return;
    setError(null);
    try {
      const started = await startCLIRun(trimmed);
      setRuns((prev) => ({ ...prev, [started.id]: started }));
      setOrder((prev) =>
        [...prev.filter((x) => x !== started.id), started.id].slice(-20),
      );
      setActiveId(started.id);
      setInput("");
      setHistoryIndex(-1);
      setHistory((prev) => {
        const next = [...prev.filter((x) => x !== trimmed), trimmed].slice(-60);
        saveHistory(next);
        return next;
      });
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  const openRealTerminal = async (command: string) => {
    setError(null);
    try {
      await openCLITerminal(command.trim());
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const runQuick = (fillOnly: boolean, inTerminal = false) => {
    const res = buildQuickCommand(opId, fieldValues);
    if (res.error) {
      setQuickError(res.error);
      return;
    }
    setQuickError(null);
    if (fillOnly) {
      setInput(res.command);
      inputRef.current?.focus();
    } else if (inTerminal) {
      void openRealTerminal(res.command);
    } else {
      void launch(res.command);
    }
  };

  const stopActive = async () => {
    if (!activeRun || activeRun.status !== "running") return;
    try {
      const snap = await cancelCLIRun(activeRun.id);
      setRuns((prev) => ({ ...prev, [snap.id]: snap }));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  return (
    <div className="mx-auto w-full max-w-5xl space-y-4 px-6 py-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 className="flex items-center gap-2 text-lg font-semibold text-neutral-900 dark:text-white">
            <CommandLineIcon className="h-5 w-5" />
            {t("CLI 终端与命令面板")}
          </h2>
          <p className="mt-1 text-xs text-neutral-500 dark:text-neutral-400">
            {t(
              "内置控制台适合非交互命令；需要交互式菜单、run 对话或彩色 TUI 时，点「在真实终端打开」唤起 Windows Terminal / PowerShell。CLI 也能调用 GUI 的全部能力。",
            )}
          </p>
        </div>
        {statusQuery.data?.executable && (
          <code className="max-w-full truncate rounded bg-neutral-100 px-2 py-1 font-mono text-[11px] text-neutral-500 dark:bg-neutral-800 dark:text-neutral-400">
            {statusQuery.data.executable}
          </code>
        )}
      </div>

      {statusQuery.data && !statusQuery.data.available && (
        <div className="rounded-xl bg-rose-50 px-3 py-2 text-xs text-rose-600 dark:bg-rose-950/30 dark:text-rose-300">
          {statusQuery.data.error || t("未找到 ollamax CLI 可执行文件")}
        </div>
      )}

      {/* Quick operation builder */}
      <div className="space-y-3 rounded-2xl border border-neutral-200 p-4 dark:border-neutral-700">
        <div className="text-xs font-medium text-neutral-600 dark:text-neutral-300">
          {t("快捷操作（不会懂 CLI 语法也能用）")}
        </div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <label className="flex flex-col gap-1 text-xs text-neutral-500">
            {t("分类")}
            <select
              className="rounded-lg border border-neutral-200 bg-transparent px-2 py-1.5 text-xs text-neutral-900 dark:border-neutral-700 dark:text-white"
              value={selectedOp.group}
              onChange={(e) => {
                const first = CLI_OPERATIONS.find(
                  (o) => o.group === e.target.value,
                );
                if (first) selectOp(first.id);
              }}
            >
              {groups.map((g) => (
                <option key={g} value={g}>
                  {g}
                </option>
              ))}
            </select>
          </label>
          <label className="flex flex-col gap-1 text-xs text-neutral-500">
            {t("操作")}
            <select
              className="rounded-lg border border-neutral-200 bg-transparent px-2 py-1.5 text-xs text-neutral-900 dark:border-neutral-700 dark:text-white"
              value={opId}
              onChange={(e) => selectOp(e.target.value)}
            >
              {CLI_OPERATIONS.filter((o) => o.group === selectedOp.group).map(
                (o) => (
                  <option key={o.id} value={o.id}>
                    {o.label}
                  </option>
                ),
              )}
            </select>
          </label>
        </div>

        {(selectedOp.fields ?? []).length > 0 && (
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            {(selectedOp.fields ?? []).map((f) => (
              <label
                key={f.key}
                className="flex flex-col gap-1 text-xs text-neutral-500"
              >
                {f.label}
                <input
                  className="rounded-lg border border-neutral-200 bg-transparent px-2.5 py-1.5 text-xs text-neutral-900 dark:border-neutral-700 dark:text-white"
                  value={fieldValues[f.key] ?? f.defaultValue ?? ""}
                  placeholder={f.placeholder}
                  onChange={(e) =>
                    setFieldValues((prev) => ({
                      ...prev,
                      [f.key]: e.target.value,
                    }))
                  }
                />
              </label>
            ))}
          </div>
        )}

        {quickError && (
          <div className="text-xs text-rose-600 dark:text-rose-400">
            {quickError}
          </div>
        )}

        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" onClick={() => runQuick(false)}>
            <PlayIcon className="h-4 w-4" />
            {t("直接执行")}
          </Button>
          <Button type="button" outline onClick={() => runQuick(true)}>
            {t("填入命令行")}
          </Button>
          <Button type="button" outline onClick={() => runQuick(false, true)}>
            <CommandLineIcon className="h-4 w-4" />
            {t("在真实终端执行")}
          </Button>
        </div>
      </div>

      {/* Terminal */}
      <div className="rounded-2xl border border-neutral-200 dark:border-neutral-700">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-neutral-200 px-3 py-2 dark:border-neutral-700">
          <div className="flex flex-wrap items-center gap-1.5">
            {order.length === 0 && (
              <span className="text-xs text-neutral-400">
                {t("暂无运行记录")}
              </span>
            )}
            {order.map((id) => {
              const r = runs[id];
              if (!r) return null;
              const label =
                r.args.slice(0, 2).join(" ").slice(0, 22) || r.command;
              const dotClass =
                r.status === "running"
                  ? "bg-blue-500 animate-pulse"
                  : r.status === "done"
                    ? "bg-emerald-500"
                    : "bg-rose-500";
              return (
                <span
                  key={id}
                  className={`inline-flex items-center gap-1.5 rounded-lg px-2 py-1 text-xs ${
                    activeId === id
                      ? "bg-neutral-200 text-neutral-900 dark:bg-neutral-700 dark:text-white"
                      : "text-neutral-500 hover:bg-neutral-100 dark:hover:bg-neutral-800"
                  }`}
                >
                  <button
                    type="button"
                    className="flex items-center gap-1.5"
                    onClick={() => setActiveId(id)}
                  >
                    <span className={`h-2 w-2 rounded-full ${dotClass}`} />
                    <span className="max-w-[160px] truncate font-mono">
                      {label}
                    </span>
                  </button>
                  <button
                    type="button"
                    aria-label={t("关闭标签")}
                    className="text-neutral-400 hover:text-neutral-700 dark:hover:text-white"
                    onClick={() => {
                      setOrder((prev) => prev.filter((x) => x !== id));
                      if (activeId === id) {
                        const remaining = order.filter((x) => x !== id);
                        setActiveId(remaining[remaining.length - 1] ?? null);
                      }
                    }}
                  >
                    <XMarkIcon className="h-3.5 w-3.5" />
                  </button>
                </span>
              );
            })}
          </div>

          {activeRun && (
            <div className="flex items-center gap-2 text-xs text-neutral-500">
              <span className="font-mono">
                {activeRun.status === "running"
                  ? t("运行中…")
                  : `${activeRun.status} (${activeRun.exitCode ?? "-"})`}
              </span>
              {activeRun.status === "running" ? (
                <Button type="button" outline onClick={() => void stopActive()}>
                  <StopIcon className="h-3.5 w-3.5" />
                  {t("停止")}
                </Button>
              ) : (
                <Button
                  type="button"
                  outline
                  onClick={() => {
                    setOrder((prev) => prev.filter((x) => x !== activeRun.id));
                    setRuns((prev) => {
                      const next = { ...prev };
                      delete next[activeRun.id];
                      return next;
                    });
                    setActiveId(null);
                  }}
                >
                  <TrashIcon className="h-3.5 w-3.5" />
                  {t("清除")}
                </Button>
              )}
              <CopyButton content={activeRun.output || ""} size="sm" />
            </div>
          )}
        </div>

        <pre
          ref={preRef}
          className="h-96 overflow-auto bg-neutral-950 p-4 font-mono text-xs leading-relaxed whitespace-pre-wrap text-neutral-100"
        >
          {activeRun
            ? `$ ollamax ${activeRun.args.join(" ")}\n${activeRun.output || (activeRun.status === "running" ? t("等待输出…") : "")}`
            : t(
                "在上方选择快捷操作，或在下方直接输入 CLI 命令（如 pull qwen3:0.6b、launch claude、ps、list）。",
              )}
        </pre>

        <form
          className="flex items-center gap-2 border-t border-neutral-200 p-3 dark:border-neutral-700"
          onSubmit={(e) => {
            e.preventDefault();
            void launch(input);
          }}
        >
          <span className="font-mono text-sm text-neutral-400">ollamax</span>
          <input
            ref={inputRef}
            className="min-w-0 flex-1 rounded-lg border border-neutral-200 bg-transparent px-3 py-1.5 font-mono text-xs text-neutral-900 outline-none focus:border-blue-400 dark:border-neutral-700 dark:text-white"
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "ArrowUp") {
                e.preventDefault();
                if (history.length === 0) return;
                const nextIdx =
                  historyIndex === -1
                    ? history.length - 1
                    : Math.max(0, historyIndex - 1);
                setHistoryIndex(nextIdx);
                setInput(history[nextIdx]);
              } else if (e.key === "ArrowDown") {
                e.preventDefault();
                if (historyIndex === -1) return;
                if (historyIndex >= history.length - 1) {
                  setHistoryIndex(-1);
                  setInput("");
                } else {
                  const nextIdx = historyIndex + 1;
                  setHistoryIndex(nextIdx);
                  setInput(history[nextIdx]);
                }
              } else if (e.key === "l" && (e.ctrlKey || e.metaKey)) {
                e.preventDefault();
                setInput("");
              }
            }}
            placeholder={t(
              '输入子命令，例如 list、ps、pull qwen3:0.6b、run model "你好"…',
            )}
          />
          <label className="flex items-center gap-1 text-xs text-neutral-500">
            <input
              type="checkbox"
              checked={autoScroll}
              onChange={(e) => setAutoScroll(e.target.checked)}
            />
            {t("自动滚动")}
          </label>
          <Button
            type="button"
            outline
            disabled={statusQuery.data?.available === false}
            onClick={() => void openRealTerminal(input)}
            title={t("留空直接打开 ollamax 交互式菜单")}
          >
            <CommandLineIcon className="h-3.5 w-3.5" />
            {t("在真实终端打开")}
          </Button>
          <Button
            type="submit"
            disabled={!input.trim() || statusQuery.data?.available === false}
          >
            <ArrowPathIcon className="h-3.5 w-3.5" />
            {t("执行")}
          </Button>
        </form>
      </div>

      {error && (
        <div className="rounded-xl bg-rose-50 px-3 py-2 text-xs text-rose-600 dark:bg-rose-950/30 dark:text-rose-300">
          {error}
        </div>
      )}
    </div>
  );
}
