import { t } from "@/i18n";
import { useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Field, Label, Description } from "@/components/ui/fieldset";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { Text } from "@/components/ui/text";
import { Badge } from "@/components/ui/badge";
import { Settings as SettingsType } from "@/gotypes";
import {
  getEnginePlugins,
  getModels,
  installEnginePlugin,
  refreshEnginePlugins,
  removeEnginePlugin,
  resetEnginePlugin,
  setEnginePluginEnabled,
  updateSettings,
} from "@/api";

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

  const { data } = useQuery({
    queryKey: ["engines"],
    queryFn: getEnginePlugins,
  });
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
