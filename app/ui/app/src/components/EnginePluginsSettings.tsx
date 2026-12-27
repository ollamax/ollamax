import { t } from "@/i18n";
import { useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Field, Label, Description } from "@/components/ui/fieldset";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { Text } from "@/components/ui/text";
import { Badge } from "@/components/ui/badge";
import { Settings as SettingsType } from "@/gotypes";
import {
  cancelEnginePackJob,
  getEnginePackJob,
  getEnginePacks,
  getEnginePlugins,
  getModels,
  installEnginePack,
  installEnginePlugin,
  refreshEnginePlugins,
  removeEnginePlugin,
  resetEnginePlugin,
  setEnginePluginEnabled,
  updateSettings,
  type EnginePackJob,
} from "@/api";
import { formatFileSize } from "@/lib/ggufImport";

const selectClass =
  "rounded-lg border border-zinc-950/10 bg-white px-2 py-1 text-sm dark:border-white/10 dark:bg-neutral-800 dark:text-white";

export function EnginePluginsSettings({
  settings,
}: {
  settings: SettingsType;
}) {
  const queryClient = useQueryClient();
  const fileRef = useRef<HTMLInputElement>(null);
  const [error, setError] = useState<string | null>(null);
  const [packJobId, setPackJobId] = useState<string | null>(null);

  const { data } = useQuery({
    queryKey: ["engines"],
    queryFn: getEnginePlugins,
  });
  const packsQuery = useQuery({
    queryKey: ["enginePacks"],
    queryFn: getEnginePacks,
    staleTime: 30_000,
  });
  const packJobQuery = useQuery({
    queryKey: ["enginePacks", "job", packJobId],
    queryFn: () => getEnginePackJob(packJobId as string),
    enabled: !!packJobId,
    refetchInterval: (query) => {
      const job = query.state.data as EnginePackJob | undefined;
      return job &&
        (job.status === "downloading" || job.status === "installing")
        ? 1000
        : false;
    },
  });
  const packJob = packJobQuery.data;
  useEffect(() => {
    if (!packJob || packJob.status !== "done") return;
    void queryClient.invalidateQueries({ queryKey: ["engines"] });
    void queryClient.invalidateQueries({ queryKey: ["enginePacks"] });
  }, [packJob, queryClient]);
  const engines = data?.engines ?? [];
  const { data: models = [] } = useQuery({
    queryKey: ["models"],
    queryFn: () => getModels(),
  });

  const bindings = useMemo<Record<string, string>>(() => {
    try {
      const parsed = JSON.parse(settings.ModelEngines || "{}");
      return parsed && typeof parsed === "object" ? parsed : {};
    } catch {
      return {};
    }
  }, [settings.ModelEngines]);

  const refresh = () => {
    queryClient.invalidateQueries({ queryKey: ["engines"] });
    queryClient.invalidateQueries({ queryKey: ["settings"] });
  };

  const install = useMutation({
    mutationFn: installEnginePlugin,
    onSuccess: () => {
      setError(null);
      refresh();
    },
    onError: (err) =>
      setError(err instanceof Error ? err.message : String(err)),
  });
  const remove = useMutation({
    mutationFn: removeEnginePlugin,
    onSuccess: refresh,
    onError: (err) =>
      setError(err instanceof Error ? err.message : String(err)),
  });
  const toggle = useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) =>
      setEnginePluginEnabled(id, enabled),
    onSuccess: refresh,
    onError: (err) =>
      setError(err instanceof Error ? err.message : String(err)),
  });
  const reset = useMutation({
    mutationFn: resetEnginePlugin,
    onSuccess: refresh,
    onError: (err) =>
      setError(err instanceof Error ? err.message : String(err)),
  });
  const refreshEngines = useMutation({
    mutationFn: refreshEnginePlugins,
    onSuccess: refresh,
    onError: (err) =>
      setError(err instanceof Error ? err.message : String(err)),
  });
  const startPack = useMutation({
    mutationFn: installEnginePack,
    onSuccess: (job) => {
      setError(null);
      setPackJobId(job.id);
      queryClient.setQueryData(["enginePacks", "job", job.id], job);
    },
    onError: (err) => {
      setError(err instanceof Error ? err.message : String(err));
    },
  });
  const cancelPack = useMutation({
    mutationFn: cancelEnginePackJob,
    onSuccess: (job) => {
      queryClient.setQueryData(["enginePacks", "job", job.id], job);
      setPackJobId(null);
    },
    onError: (err) => {
      setError(err instanceof Error ? err.message : String(err));
    },
  });
  const saveSettings = useMutation({
    mutationFn: updateSettings,
    onSuccess: refresh,
    onError: (err) =>
      setError(err instanceof Error ? err.message : String(err)),
  });

  const setBinding = (model: string, engineID: string) => {
    const next = { ...bindings };
    if (engineID) next[model] = engineID;
    else delete next[model];
    saveSettings.mutate(
      new SettingsType({
        ...settings,
        ModelEngines: JSON.stringify(next),
      }),
    );
  };

  const setDefault = (engineID: string) => {
    saveSettings.mutate(
      new SettingsType({ ...settings, DefaultEngine: engineID }),
    );
  };

  return (
    <section aria-labelledby="engines-settings-heading" className="space-y-2">
      <div className="flex items-center justify-between px-1">
        <h2
          id="engines-settings-heading"
          className="text-xs font-medium uppercase tracking-wider text-neutral-400 dark:text-neutral-500"
        >
          {t("推理引擎插件")}
        </h2>
        <Button
          type="button"
          disabled={refreshEngines.isPending}
          onClick={() => refreshEngines.mutate()}
        >
          {t("刷新引擎")}
        </Button>
      </div>
      <div className="space-y-4 rounded-xl bg-white p-4 dark:bg-neutral-800">
        <Field>
          <Label>{t("加速引擎包")}</Label>
          <Description>
            {t(
              "预装官方 llama.cpp 加速后端（Vulkan 推荐 / CUDA 12.4 + cudart / CUDA 13.5 + cudart / CPU 兜底），开箱即用；未预装时可一键下载安装",
            )}
          </Description>
          {packJob &&
            (packJob.status === "downloading" ||
              packJob.status === "installing") && (
              <div className="mt-3 rounded-lg border border-neutral-200 p-3 text-sm dark:border-neutral-700">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium">
                    {packJob.phase || t("处理中…")}
                  </span>
                  {packJob.source && (
                    <span className="text-xs text-neutral-400">
                      {packJob.source}
                    </span>
                  )}
                  <Button
                    type="button"
                    outline
                    className="ml-auto"
                    disabled={cancelPack.isPending}
                    onClick={() => cancelPack.mutate(packJob.id)}
                  >
                    {t("取消")}
                  </Button>
                </div>
                <div className="mt-2 h-2 w-full overflow-hidden rounded-full bg-neutral-200 dark:bg-neutral-700">
                  <div
                    className="h-full rounded-full bg-blue-500 transition-all duration-300"
                    style={{
                      width: `${
                        packJob.total > 0
                          ? Math.min(
                              100,
                              (packJob.downloaded / packJob.total) * 100,
                            )
                          : 0
                      }%`,
                    }}
                  />
                </div>
                <div className="mt-1 text-xs text-neutral-500">
                  {formatFileSize(packJob.downloaded)} /{" "}
                  {formatFileSize(packJob.total)}
                  {packJob.status === "downloading" && packJob.speed > 0
                    ? ` · ${formatFileSize(packJob.speed)}/s`
                    : ""}
                </div>
              </div>
            )}
          {packJob && packJob.status === "error" && (
            <Text className="mt-2 text-sm text-red-600 dark:text-red-400">
              {t("安装失败")}: {packJob.error}
            </Text>
          )}
          {packJob && packJob.status === "done" && (
            <Text className="mt-2 text-sm text-green-600 dark:text-green-400">
              {t("安装完成")}: {packJob.engine?.name || packJob.engineId}
            </Text>
          )}
          <div className="mt-2 space-y-2">
            {(packsQuery.data?.packs ?? []).length === 0 ? (
              <Description>
                {packsQuery.isLoading
                  ? t("正在加载…")
                  : t("当前平台暂无可用的加速引擎包")}
              </Description>
            ) : (
              (packsQuery.data?.packs ?? []).map((pack) => {
                const busyOnThis =
                  startPack.isPending && startPack.variables === pack.id;
                return (
                  <div
                    key={pack.id}
                    className="flex flex-wrap items-center gap-3 rounded-lg border border-neutral-200 p-3 dark:border-neutral-700"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-sm font-medium">{pack.name}</span>
                        <Badge>{pack.backend}</Badge>
                        {pack.recommended && (
                          <Badge color="blue">{t("推荐")}</Badge>
                        )}
                        {pack.installed && (
                          <Badge color="green">{t("已安装")}</Badge>
                        )}
                      </div>
                      <Description>{pack.description}</Description>
                      <Description className="text-xs">
                        {formatFileSize(pack.size + (pack.runtimeSize ?? 0))}
                        {pack.runtimeAsset ? " · 含 CUDA 运行时" : ""}
                      </Description>
                    </div>
                    <div className="flex shrink-0 items-center gap-2">
                      {!pack.installed && (
                        <Button
                          type="button"
                          disabled={startPack.isPending || !!packJobId}
                          onClick={() => startPack.mutate(pack.id)}
                        >
                          {busyOnThis ? t("正在启动…") : t("下载并安装")}
                        </Button>
                      )}
                    </div>
                  </div>
                );
              })
            )}
          </div>
        </Field>

        <Field>
          <Label>{t("添加引擎")}</Label>
          <Description>
            {t("把 llama.cpp 发布包的 zip 拖进来，即可添加新的推理引擎版本。")}
          </Description>
          <div className="mt-2">
            <input
              ref={fileRef}
              type="file"
              accept=".zip"
              className="hidden"
              onChange={(event) => {
                const file = event.target.files?.[0];
                if (file) install.mutate(file);
                event.target.value = "";
              }}
            />
            <Button
              type="button"
              color="white"
              disabled={install.isPending}
              onClick={() => fileRef.current?.click()}
            >
              {install.isPending ? t("安装中…") : t("选择 zip 文件")}
            </Button>
          </div>
        </Field>

        {error && (
          <Text className="text-sm text-red-600 dark:text-red-400">
            {error}
          </Text>
        )}

        <Field>
          <Label>{t("已安装引擎")}</Label>
          <Description>
            {t("当前内置 llama 版本：")}
            {data?.bundledVersion || t("未知")}
          </Description>
          <div className="mt-2 space-y-2">
            {engines.length === 0 ? (
              <Description>{t("暂无引擎插件")}</Description>
            ) : (
              engines.map((engine) => (
                <div
                  key={engine.id}
                  className="flex items-center justify-between gap-3 rounded-lg border border-neutral-200 p-3 dark:border-neutral-700"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="truncate text-sm font-medium">
                        {engine.name || engine.id}
                      </span>
                      {engine.builtin && <Badge>{t("内置")}</Badge>}
                      {engine.enabled === false && (
                        <Badge color="red">{t("已禁用")}</Badge>
                      )}
                      {engine.auto_disabled && (
                        <Badge color="red">{t("已自动禁用")}</Badge>
                      )}
                      {engine.status === "invalid" && (
                        <Badge color="red">{t("失效")}</Badge>
                      )}
                    </div>
                    <Description className="truncate">
                      {[engine.version, engine.backend, engine.source]
                        .filter(Boolean)
                        .join(" · ")}
                    </Description>
                    {(engine.error || engine.last_error) && (
                      <Description className="truncate text-red-600 dark:text-red-400">
                        {t("失败次数")}
                        {engine.failures ?? 0}:{" "}
                        {engine.error || engine.last_error}
                      </Description>
                    )}
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    <Switch
                      checked={engine.enabled !== false}
                      disabled={engine.builtin || toggle.isPending}
                      onChange={(checked) =>
                        toggle.mutate({ id: engine.id, enabled: checked })
                      }
                    />
                    {!engine.builtin &&
                      (engine.status !== "ok" || engine.auto_disabled) && (
                        <Button
                          type="button"
                          disabled={reset.isPending}
                          onClick={() => reset.mutate(engine.id)}
                        >
                          {t("重置")}
                        </Button>
                      )}
                    {!engine.builtin && (
                      <Button
                        type="button"
                        color="red"
                        disabled={remove.isPending}
                        onClick={() => remove.mutate(engine.id)}
                      >
                        {t("删除")}
                      </Button>
                    )}
                  </div>
                </div>
              ))
            )}
          </div>
        </Field>

        <Field>
          <Label>{t("默认引擎")}</Label>
          <Description>{t("没有单独绑定的模型使用此引擎。")}</Description>
          <select
            className={`${selectClass} mt-2`}
            value={settings.DefaultEngine || ""}
            disabled={saveSettings.isPending}
            onChange={(event) => setDefault(event.target.value)}
          >
            <option value="">{t("跟随内置引擎")}</option>
            {engines.map((engine) => (
              <option key={engine.id} value={engine.id}>
                {engine.name || engine.id}
              </option>
            ))}
          </select>
        </Field>

        <Field>
          <Label>{t("模型绑定")}</Label>
          <Description>{t("为每个模型选择要使用的推理引擎。")}</Description>
          <div className="mt-2 space-y-2">
            {models.map((model) => (
              <div
                key={model.model}
                className="flex items-center justify-between gap-3"
              >
                <span className="truncate text-sm">{model.model}</span>
                <select
                  className={selectClass}
                  value={bindings[model.model] || ""}
                  disabled={saveSettings.isPending}
                  onChange={(event) =>
                    setBinding(model.model, event.target.value)
                  }
                >
                  <option value="">{t("跟随默认")}</option>
                  {engines.map((engine) => (
                    <option key={engine.id} value={engine.id}>
                      {engine.name || engine.id}
                    </option>
                  ))}
                </select>
              </div>
            ))}
          </div>
        </Field>
      </div>
    </section>
  );
}
