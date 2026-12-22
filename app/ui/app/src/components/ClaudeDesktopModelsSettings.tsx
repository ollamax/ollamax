import { t } from "@/i18n";
import { desktopModels, invalidateDesktopModels } from "@/lib/desktopModels";
import {
  getClaudeDesktopAvailableModels,
  getClaudeDesktopModelsSettings,
} from "@/api";
import { Button } from "@/components/ui/button";
import { Description, Field, Label } from "@/components/ui/fieldset";
import { Switch } from "@/components/ui/switch";
import { claudeDesktopRecoveryMessage } from "@/lib/claudeDesktop";
import { claudeDesktopModelStatusLabel } from "@/lib/claudeDesktopModelStatus";
import type {
  ClaudeDesktopActionResult,
  ClaudeDesktopMappingStatus,
  ClaudeDesktopModelStatus,
  ClaudeDesktopStatus,
} from "@/types/webview";
import {
  ArrowPathIcon,
  ArrowRightIcon,
  CheckIcon,
  ChevronUpDownIcon,
  MagnifyingGlassIcon,
} from "@heroicons/react/20/solid";
import { Popover, PopoverButton, PopoverPanel } from "@headlessui/react";
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";

export interface ClaudeDesktopModelsSettingsHandle {
  resetToDefaults: () => Promise<boolean>;
}

interface ClaudeDesktopModelsSettingsProps {
  initialStatus?: ClaudeDesktopStatus;
  initialLocalModels?: string[];
  initialCloudModels?: string[];
  includeCloudModels?: boolean;
  accountKey?: string;
  onDraftChange?: (hasChanges: boolean) => void;
  showSectionHeading?: boolean;
}

const fallbackRoutes: ClaudeDesktopMappingStatus[] = [
  { routeId: "claude-fable-5", routeName: "Fable 5" },
  { routeId: "claude-opus-5", routeName: "Opus 5" },
  { routeId: "claude-sonnet-5", routeName: "Sonnet 5" },
  {
    routeId: "claude-haiku-4-5-20251001",
    routeName: "Haiku 4.5",
  },
  { routeId: "claude-sonnet-4-6", routeName: "Sonnet 4.6" },
];

function isInvalidModelName(name: string): boolean {
  const normalized = name.trim().toLowerCase().replace(/[-:]+/g, " ");
  return normalized === "ollamax cloud";
}

function visibleModels(
  status: ClaudeDesktopStatus,
): ClaudeDesktopModelStatus[] {
  return (status.models ?? []).filter(
    (model) => !isInvalidModelName(model.name) && model.reason !== "cloud_off",
  );
}

function modelIsAvailable(model: ClaudeDesktopModelStatus): boolean {
  return !model.availability || model.availability === "available";
}

function initialMappings(
  status: ClaudeDesktopStatus,
): ClaudeDesktopMappingStatus[] {
  const models = visibleModels(status);
  const known = new Set(models.map((model) => model.name));
  const available = new Set(
    models.filter(modelIsAvailable).map((model) => model.name),
  );
  const routes = (
    status.mappings?.length ? status.mappings : fallbackRoutes
  ).map((route) => ({ ...route }));

  if (!status.mappings?.length) {
    const selected = models.filter(
      (model) => model.selected && available.has(model.name),
    );
    selected.slice(0, routes.length).forEach((model, index) => {
      routes[index].model = model.name;
    });
  }

  for (const route of routes) {
    if (route.model && !known.has(route.model)) route.model = undefined;
  }
  if (!routes.some((route) => route.model)) {
    const first = models.find(modelIsAvailable);
    if (first && routes.length > 0) routes[0].model = first.name;
  }
  return routes;
}

function mappingsEqual(
  left: ClaudeDesktopMappingStatus[],
  right: ClaudeDesktopMappingStatus[],
): boolean {
  return (
    left.length === right.length &&
    left.every(
      (route, index) =>
        route.routeId === right[index]?.routeId &&
        (route.model ?? "") === (right[index]?.model ?? ""),
    )
  );
}

function mappingRecord(
  mappings: ClaudeDesktopMappingStatus[],
): Record<string, string> {
  return Object.fromEntries(
    mappings
      .filter((route) => route.model)
      .map((route) => [route.routeId, route.model ?? ""]),
  );
}

function formatModelList(names: string[]): string {
  if (names.length < 2) return names[0] ?? "";
  if (names.length === 2) return `${names[0]}${t(" 或 ")}${names[1]}`;
  return `${names.slice(0, -1).join("、")}${t(" 或 ")}${names[names.length - 1]}`;
}

interface ClaudeModelPickerProps {
  id: string;
  routeName: string;
  value?: string;
  models: ClaudeDesktopModelStatus[];
  disabled: boolean;
  onChange: (model: string) => void;
  onOpen: () => void;
  loading: boolean;
}

function ClaudeModelPicker({
  id,
  routeName,
  value,
  models,
  disabled,
  onChange,
  onOpen,
  loading,
}: ClaudeModelPickerProps) {
  return (
    <Popover className="relative min-w-0">
      <PopoverButton
        id={id}
        aria-label={`${t("用于 ")}${routeName}${t(" 的 Ollamax 模型")}`}
        aria-haspopup="listbox"
        disabled={disabled}
        className="flex min-h-9 w-full items-center gap-2 rounded-lg bg-neutral-50 px-3 py-1.5 text-left text-sm text-neutral-800 outline-none ring-1 ring-inset ring-neutral-200 hover:bg-neutral-100 focus:ring-2 focus:ring-blue-500 disabled:cursor-not-allowed disabled:opacity-50 dark:bg-neutral-700 dark:text-neutral-100 dark:ring-neutral-600 dark:hover:bg-neutral-600"
      >
        <span
          className={`min-w-0 flex-1 truncate ${value ? "" : "text-neutral-400"}`}
        >
          {value || t("选择模型")}
        </span>
        <ChevronUpDownIcon className="h-4 w-4 flex-shrink-0 text-neutral-400" />
      </PopoverButton>

      <PopoverPanel
        anchor={{ to: "bottom end", gap: 8, padding: 8 }}
        className="z-50 flex w-[var(--button-width)] min-w-64 flex-col overflow-hidden rounded-2xl border border-neutral-100 bg-white text-[15px] text-neutral-800 shadow-xl shadow-black/5 [--anchor-max-height:19rem] dark:border-neutral-600/40 dark:bg-neutral-800 dark:text-white"
      >
        {({ close }) => (
          <>
            {loading && (
              <p role="status" className="px-3 py-2 text-neutral-400">
                {t("正在加载模型…")}
              </p>
            )}
            <ClaudeModelPickerOptions
              routeName={routeName}
              value={value}
              models={models}
              onOpen={onOpen}
              onChange={(model) => {
                onChange(model);
                close();
              }}
            />
          </>
        )}
      </PopoverPanel>
    </Popover>
  );
}

function ClaudeModelPickerOptions({
  routeName,
  value,
  models,
  onChange,
  onOpen,
}: Pick<
  ClaudeModelPickerProps,
  "routeName" | "value" | "models" | "onChange" | "onOpen"
>) {
  const [query, setQuery] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);
  const normalizedQuery = query.trim().toLowerCase();
  const filteredModels = models.filter((model) =>
    model.displayName.toLowerCase().includes(normalizedQuery),
  );

  useEffect(() => {
    searchRef.current?.focus({ preventScroll: true });
  }, []);

  useEffect(() => {
    onOpen();
  }, [onOpen]);

  return (
    <>
      <div className="flex flex-none items-center gap-2 border-b border-neutral-100 px-3 py-2 dark:border-neutral-700">
        <MagnifyingGlassIcon className="h-4 w-4 flex-shrink-0 text-neutral-400" />
        <input
          ref={searchRef}
          type="text"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          placeholder={t("搜索模型...")}
          aria-label={`${t("搜索 ")}${routeName}${t(" 的模型")}`}
          autoCorrect="off"
          autoComplete="off"
          className="min-w-0 flex-1 border-none bg-transparent py-0.5 outline-none"
        />
      </div>
      <div role="listbox" className="min-h-0 overflow-y-auto py-1">
        {filteredModels.map((model) => {
          const available = modelIsAvailable(model);
          const statusLabel = claudeDesktopModelStatusLabel(model);
          const selected = value === model.name;
          return (
            <button
              key={model.name}
              type="button"
              role="option"
              aria-selected={selected}
              disabled={!available}
              onClick={() => onChange(model.name)}
              className="flex w-full cursor-pointer items-start gap-2 px-3 py-2 text-left hover:bg-neutral-100 focus:bg-neutral-100 focus:outline-none disabled:cursor-not-allowed disabled:opacity-45 dark:hover:bg-neutral-700/60 dark:focus:bg-neutral-700/60"
            >
              <span className="mt-0.5 h-4 w-4 flex-shrink-0">
                {selected && <CheckIcon className="h-4 w-4" />}
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate">{model.displayName}</span>
                {statusLabel && (
                  <span className="mt-0.5 block truncate text-xs text-neutral-400">
                    {statusLabel}
                  </span>
                )}
              </span>
            </button>
          );
        })}
        {filteredModels.length === 0 && (
          <p className="px-3 py-2 text-neutral-400">{t("未找到模型")}</p>
        )}
      </div>
    </>
  );
}

export const ClaudeDesktopModelsSettings = forwardRef<
  ClaudeDesktopModelsSettingsHandle,
  ClaudeDesktopModelsSettingsProps
>(function ClaudeDesktopModelsSettings(
  {
    initialStatus,
    initialLocalModels,
    initialCloudModels,
    includeCloudModels = false,
    accountKey,
    onDraftChange,
    showSectionHeading = true,
  },
  ref,
) {
  const [status, setStatus] = useState<ClaudeDesktopStatus | null>(
    initialStatus ?? null,
  );
  const [models, setModels] = useState<ClaudeDesktopModelStatus[]>(() =>
    initialStatus ? visibleModels(initialStatus) : [],
  );
  const [mappings, setMappings] = useState<ClaudeDesktopMappingStatus[]>(() =>
    initialStatus ? initialMappings(initialStatus) : [],
  );
  const [savedMappings, setSavedMappings] = useState<
    ClaudeDesktopMappingStatus[]
  >(() => (initialStatus ? initialMappings(initialStatus) : []));
  const [localModels, setLocalModels] = useState<string[]>(
    initialLocalModels ?? [],
  );
  const [accountCloudModels, setAccountCloudModels] = useState<string[]>(
    initialCloudModels ?? [],
  );
  const catalogRequested = useRef(false);
  const [catalogLoading, setCatalogLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [applying, setApplying] = useState(false);
  const [resettingMappings, setResettingMappings] = useState(false);
  const [autoModeApplying, setAutoModeApplying] = useState(false);
  const [autoModeOverride, setAutoModeOverride] = useState<boolean | null>(
    null,
  );
  const draftRef = useRef({ mappings, savedMappings });
  const statusRequestRef = useRef(0);
  const operationInFlightRef = useRef(false);
  draftRef.current = { mappings, savedMappings };

  const applyStatus = useCallback(
    (next: ClaudeDesktopStatus, preserveDraft = false) => {
      const nextMappings = initialMappings(next);
      const draft = draftRef.current;
      const keepDraft =
        preserveDraft && !mappingsEqual(draft.mappings, draft.savedMappings);
      setStatus(next);
      setModels(visibleModels(next));
      if (!keepDraft) {
        setMappings(nextMappings);
        setSavedMappings(nextMappings);
      }
      setError(null);
    },
    [],
  );

  const refreshStatus = useCallback(
    async (catalog = catalogRequested.current) => {
      const request = ++statusRequestRef.current;
      const isCurrent = () =>
        request === statusRequestRef.current && !operationInFlightRef.current;
      try {
        const summary = await getClaudeDesktopModelsSettings(false);
        if (!isCurrent()) return;
        const discover = catalog && summary.used && summary.installed;
        setCatalogLoading(discover);
        const results = await Promise.allSettled([
          (discover
            ? desktopModels(
                [
                  "claude",
                  accountKey,
                  includeCloudModels,
                  { ...summary, routedRequests: undefined },
                ],
                (signal) => getClaudeDesktopModelsSettings(true, signal),
              )
            : Promise.resolve(summary)
          ).then((next) => {
            if (isCurrent()) {
              applyStatus(
                { ...next, routedRequests: summary.routedRequests },
                true,
              );
            }
          }),
          (discover && !initialLocalModels
            ? desktopModels(
                ["claude", "inventory", accountKey, includeCloudModels],
                () => getClaudeDesktopAvailableModels(includeCloudModels),
              )
            : Promise.resolve(null)
          ).then((installed) => {
            if (!isCurrent() || !installed) return;
            setLocalModels(installed.map((model) => model.model));
            setAccountCloudModels(
              installed
                .filter((model) => model.isCloud())
                .map((model) => model.model),
            );
          }),
        ]);
        if (isCurrent()) {
          if (results[0].status === "rejected")
            setError(t("Ollamax 无法读取 Claude 连接状态。"));
          else if (results[1].status === "rejected")
            setError(t("Ollamax 无法加载你的模型。"));
        }
      } catch {
        if (isCurrent()) {
          setError(t("Ollamax 无法读取 Claude 连接状态。"));
        }
      } finally {
        if (request === statusRequestRef.current) setCatalogLoading(false);
      }
    },
    [accountKey, includeCloudModels, initialLocalModels, applyStatus],
  );

  useEffect(() => {
    if (!initialStatus) void refreshStatus();
    const handleFocus = () => void refreshStatus();
    window.addEventListener("focus", handleFocus);
    return () => {
      ++statusRequestRef.current;
      window.removeEventListener("focus", handleFocus);
    };
  }, [initialStatus, refreshStatus]);

  const openCatalog = useCallback(() => {
    catalogRequested.current = true;
    setCatalogLoading(true);
    void refreshStatus(true);
  }, [refreshStatus]);

  const catalogModels = useMemo(() => {
    const installedNames = new Set(localModels);
    const resolved: ClaudeDesktopModelStatus[] = models.map((model) =>
      model.availability === "unknown" && installedNames.has(model.name)
        ? { ...model, availability: "available" }
        : model,
    );
    const current = new Set(models.map((model) => model.name));
    const installed: ClaudeDesktopModelStatus[] = localModels
      .filter((name) => !current.has(name) && !isInvalidModelName(name))
      .sort((left, right) => left.localeCompare(right))
      .map((name) => ({
        name,
        displayName: name,
        selected: false,
        availability: "available",
      }));
    return [...resolved, ...installed];
  }, [localModels, models]);

  const hasDraftChanges = !mappingsEqual(mappings, savedMappings);
  const assignedModels = mappings
    .map((route) => route.model)
    .filter((model): model is string => Boolean(model));
  const hasInvalidMapping = assignedModels.some((name) => {
    const model = catalogModels.find((candidate) => candidate.name === name);
    return !model || !modelIsAvailable(model);
  });
  const busy = applying || resettingMappings || autoModeApplying;

  useEffect(() => {
    onDraftChange?.(hasDraftChanges);
  }, [hasDraftChanges, onDraftChange]);

  const updateMapping = (routeId: string, model: string) => {
    setError(null);
    setMappings((current) =>
      current.map((route) =>
        route.routeId === routeId
          ? { ...route, model: model || undefined }
          : route,
      ),
    );
  };

  const runMappingAction = useCallback(
    async (
      action: (restartConfirmed: boolean) => Promise<ClaudeDesktopActionResult>,
      failureMessage: string,
    ): Promise<boolean> => {
      try {
        let result = await action(false);
        if (result.restartConfirmationRequired) {
          applyStatus(result.status, true);
          if (
            !window.confirm(
              t("要重启 Claude Desktop 吗？任何正在运行的任务都将停止。"),
            )
          ) {
            return false;
          }
          result = await action(true);
        }
        ++statusRequestRef.current;
        if (result.error) {
          applyStatus(result.status, !result.mappingsApplied);
          setError(result.error);
          return Boolean(result.mappingsApplied);
        }
        applyStatus(result.status);
        return true;
      } catch {
        setError(failureMessage);
        return false;
      }
    },
    [applyStatus],
  );

  const applyChanges = async () => {
    const applyMappings = window.applyClaudeDesktopMappings;
    if (!applyMappings) {
      setError(t("Claude 路由设置仅在 Ollamax macOS 应用中可用。"));
      return;
    }
    if (assignedModels.length === 0) {
      setError(t("请至少为 Claude 选择一个 Ollamax 模型。"));
      return;
    }
    if (hasDraftChanges && hasInvalidMapping) {
      setError(t("请选择你的账户和设备可用的模型。"));
      return;
    }
    if (operationInFlightRef.current) return;

    const mappingsToApply = mappingRecord(mappings);
    setApplying(true);
    setCatalogLoading(false);
    setError(null);
    operationInFlightRef.current = true;
    ++statusRequestRef.current;
    await invalidateDesktopModels("claude");
    try {
      await runMappingAction(
        (restartConfirmed) => applyMappings(mappingsToApply, restartConfirmed),
        t("Ollamax 无法应用 Claude 模型映射。"),
      );
    } finally {
      ++statusRequestRef.current;
      await invalidateDesktopModels("claude");
      operationInFlightRef.current = false;
      setApplying(false);
    }
  };

  const toggleAutoMode = async (checked: boolean) => {
    if (!window.setClaudeDesktopAutoMode) {
      setError(t("自动模式仅在 Ollamax macOS 应用中可用。"));
      return;
    }
    setError(null);
    setAutoModeOverride(checked);
    setAutoModeApplying(true);
    setCatalogLoading(false);
    operationInFlightRef.current = true;
    ++statusRequestRef.current;
    await invalidateDesktopModels("claude");
    try {
      let result = await window.setClaudeDesktopAutoMode(checked, false);
      if (result.restartConfirmationRequired) {
        applyStatus(result.status, true);
        if (
          !window.confirm(
            t("要重启 Claude 以更改自动模式吗？任何正在运行的任务都将停止。"),
          )
        ) {
          return;
        }
        result = await window.setClaudeDesktopAutoMode(checked, true);
      }
      ++statusRequestRef.current;
      applyStatus(result.status);
      if (result.error) setError(result.error);
    } catch {
      setError(t("Ollamax 无法更新 Claude 自动模式。"));
    } finally {
      ++statusRequestRef.current;
      await invalidateDesktopModels("claude");
      operationInFlightRef.current = false;
      setAutoModeOverride(null);
      setAutoModeApplying(false);
    }
  };

  const resetToDefaults = useCallback(async (): Promise<boolean> => {
    if (operationInFlightRef.current) return false;

    const resetMappings = window.resetClaudeDesktopMappings;
    if (!resetMappings) {
      setError(t("Ollamax 无法重置 Claude 模型映射。"));
      return false;
    }

    setResettingMappings(true);
    setCatalogLoading(false);
    setError(null);
    operationInFlightRef.current = true;
    ++statusRequestRef.current;
    await invalidateDesktopModels("claude");
    try {
      return await runMappingAction(
        resetMappings,
        t("Ollamax 无法重置 Claude 模型映射。"),
      );
    } finally {
      ++statusRequestRef.current;
      await invalidateDesktopModels("claude");
      operationInFlightRef.current = false;
      setResettingMappings(false);
    }
  }, [runMappingAction]);

  useImperativeHandle(ref, () => ({ resetToDefaults }), [resetToDefaults]);

  if (!status?.supported || !status.used) return null;

  const autoModeModelNames = Array.from(
    new Set([
      ...models.filter((model) => model.autoMode).map((model) => model.name),
      ...accountCloudModels,
    ]),
  );
  const autoModeModelSet = new Set(autoModeModelNames);
  const autoModeAvailable =
    !hasDraftChanges &&
    assignedModels.length > 0 &&
    assignedModels.some((name) => autoModeModelSet.has(name));
  const autoMode = autoModeAvailable
    ? (autoModeOverride ?? status.autoMode ?? false)
    : (status.autoMode ?? false);
  const autoModeDescription = hasDraftChanges
    ? t("请先启动或重启 Claude 以应用模型更改，然后再更改自动模式。")
    : autoModeAvailable
      ? t("由 Claude 决定何时在做出更改前询问。")
      : accountCloudModels.length > 0
        ? t("从 Ollamax.com 选择一个云端模型以使用自动模式。")
        : autoModeModelNames.length > 0
          ? `${t("请选择 ")}${formatModelList(autoModeModelNames)}${t(" 之一以使用自动模式。")}`
          : t("自动模式需要你的 Ollamax.com 账户可用的云端模型。");

  const guidance =
    claudeDesktopRecoveryMessage(status.error, error) ??
    (hasDraftChanges && status.running
      ? t("重启 Claude 将停止任何正在运行的任务。")
      : null);

  return (
    <div
      aria-label={showSectionHeading ? undefined : t("Claude 设置")}
      className="space-y-2"
    >
      {showSectionHeading && (
        <h2
          id="apps-settings-heading"
          className="px-1 text-xs font-medium uppercase tracking-wider text-neutral-400 dark:text-neutral-500"
        >
          {t("应用")}
        </h2>
      )}
      <div
        aria-labelledby="claude-settings-heading"
        className="overflow-visible rounded-xl bg-white p-4 dark:bg-neutral-800"
      >
        <div className="flex items-start space-x-3">
          <img
            src="/launch-icons/claude.svg"
            alt=""
            className="mt-0.5 h-5 w-5 flex-shrink-0"
          />
          <div className="min-w-0 flex-1">
            <div className="flex items-start justify-between gap-4">
              <div>
                <h2
                  id="claude-settings-heading"
                  className="text-sm font-medium text-neutral-900 dark:text-white"
                >
                  Claude
                </h2>
                <p className="mt-1 text-base/6 text-zinc-500 sm:text-sm/6 dark:text-zinc-400">
                  {t("为每个模型选项选择 Claude 使用的 Ollamax 模型。")}
                </p>
              </div>
              <Button
                type="button"
                color="white"
                onClick={applyChanges}
                disabled={
                  busy ||
                  assignedModels.length === 0 ||
                  (hasDraftChanges && hasInvalidMapping) ||
                  (status.running && !hasDraftChanges)
                }
                className="flex-shrink-0"
              >
                {(applying || resettingMappings) && (
                  <ArrowPathIcon data-slot="icon" className="animate-spin" />
                )}
                {resettingMappings
                  ? t("正在重置…")
                  : applying
                    ? status.running
                      ? t("正在重启…")
                      : t("正在启动…")
                    : status.running
                      ? t("重启 Claude")
                      : t("启动 Claude")}
              </Button>
            </div>

            <div className="mt-4 w-full max-w-xl space-y-1">
              {mappings.map((mapping) => (
                <div
                  key={mapping.routeId}
                  className="relative grid min-h-12 grid-cols-[5.5rem_3.75rem_minmax(0,1fr)] items-center gap-2 py-1 max-sm:grid-cols-1 max-sm:gap-2"
                >
                  <div className="min-w-0">
                    <span className="block text-sm font-medium text-neutral-800 dark:text-neutral-200">
                      {mapping.routeName}
                    </span>
                  </div>
                  <ArrowRightIcon
                    aria-hidden="true"
                    className="absolute left-[6.6625rem] h-4 w-4 -translate-x-1/2 text-neutral-300 dark:text-neutral-500 max-sm:hidden"
                  />
                  <div className="col-start-3 w-2/3 min-w-0 max-sm:col-start-auto max-sm:w-full">
                    <ClaudeModelPicker
                      id={`claude-route-${mapping.routeId}`}
                      routeName={mapping.routeName}
                      value={mapping.model ?? ""}
                      disabled={busy}
                      loading={catalogLoading}
                      onOpen={openCatalog}
                      models={catalogModels}
                      onChange={(model) =>
                        updateMapping(mapping.routeId, model)
                      }
                    />
                  </div>
                </div>
              ))}
            </div>

            <Field className="mt-3 w-full max-w-xl border-t border-neutral-200 pt-3 dark:border-neutral-700">
              <div className="flex items-center justify-between gap-4">
                <div className="min-w-0">
                  <Label>{t("启用自动模式")}</Label>
                  <Description>{autoModeDescription}</Description>
                </div>
                <Switch
                  checked={autoMode}
                  disabled={busy || !autoModeAvailable}
                  onChange={(checked) => void toggleAutoMode(checked)}
                  className="flex-shrink-0"
                />
              </div>
            </Field>

            {guidance && (
              <p
                role={error || status.error ? "alert" : "status"}
                className="mt-3 w-full max-w-xl text-xs leading-5 text-neutral-500 dark:text-neutral-400"
              >
                {guidance}
              </p>
            )}
          </div>
        </div>
      </div>
    </div>
  );
});
