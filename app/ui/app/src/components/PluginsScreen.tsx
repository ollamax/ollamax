import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowPathIcon, PuzzlePieceIcon } from "@heroicons/react/24/outline";
import {
  getInstalledPlugins,
  getPluginCatalog,
  installPlugin,
  localizedText,
  setPluginEnabled,
  uninstallPlugin,
  type InstalledPlugin,
  type PluginMarketPlugin,
} from "@/api";
import { useLanguage } from "@/hooks/useLanguage";
import { t } from "@/i18n";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

function MarketplaceCard({
  plugin,
  language,
  installed,
  busyId,
  onInstall,
}: {
  plugin: PluginMarketPlugin;
  language: string;
  installed?: InstalledPlugin;
  busyId: string | null;
  onInstall: (version?: string) => void;
}) {
  const latest = plugin.versions[0]?.version;
  const title = localizedText(plugin.title, language) || plugin.name;
  const description = localizedText(plugin.description, language);
  const installedCurrent = !!installed && installed.version === latest;
  return (
    <div className="flex flex-wrap items-start gap-4 rounded-2xl border border-neutral-200 p-4 dark:border-neutral-700">
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-medium text-neutral-900 dark:text-white">
            {title}
          </span>
          {plugin.author && (
            <span className="text-xs text-neutral-400">{plugin.author}</span>
          )}
          {latest && (
            <span className="text-xs text-neutral-400">v{latest}</span>
          )}
        </div>
        <div className="mt-1 truncate text-xs text-neutral-400">
          {plugin.name}
        </div>
        {description && (
          <p className="mt-2 text-sm text-neutral-600 dark:text-neutral-300">
            {description}
          </p>
        )}
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {installedCurrent ? (
          <span className="text-xs text-emerald-600 dark:text-emerald-400">
            {t("已安装")}
          </span>
        ) : (
          <Button
            type="button"
            disabled={busyId === plugin.name}
            onClick={() => onInstall(latest)}
          >
            {installed ? t("更新") : t("安装")}
          </Button>
        )}
      </div>
    </div>
  );
}

export function PluginsScreen() {
  const { language } = useLanguage();
  const queryClient = useQueryClient();
  const [actionError, setActionError] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);

  const catalogQuery = useQuery({
    queryKey: ["plugins", "catalog"],
    queryFn: () => getPluginCatalog(),
    staleTime: 5 * 60_000,
    retry: 1,
  });
  const installedQuery = useQuery({
    queryKey: ["plugins", "installed"],
    queryFn: getInstalledPlugins,
  });

  const refreshAll = () => {
    void queryClient.invalidateQueries({ queryKey: ["plugins"] });
  };

  const installMutation = useMutation({
    mutationFn: (vars: { id: string; version?: string }) =>
      installPlugin(vars.id, vars.version),
    onMutate: (vars) => {
      setBusyId(vars.id);
      setActionError(null);
    },
    onSuccess: () => refreshAll(),
    onError: (err) => setActionError(errorText(err)),
    onSettled: () => setBusyId(null),
  });

  const uninstallMutation = useMutation({
    mutationFn: (id: string) => uninstallPlugin(id),
    onMutate: (id) => {
      setBusyId(id);
      setActionError(null);
    },
    onSuccess: () => refreshAll(),
    onError: (err) => setActionError(errorText(err)),
    onSettled: () => setBusyId(null),
  });

  const enableMutation = useMutation({
    mutationFn: (vars: { id: string; enabled: boolean }) =>
      setPluginEnabled(vars.id, vars.enabled),
    onSuccess: () => refreshAll(),
    onError: (err) => setActionError(errorText(err)),
  });

  const refreshCatalog = () => {
    setActionError(null);
    void getPluginCatalog(true)
      .then(() => queryClient.invalidateQueries({ queryKey: ["plugins"] }))
      .catch((err) => setActionError(errorText(err)));
  };

  const installed = installedQuery.data ?? [];
  const catalog = catalogQuery.data;
  const marketPlugins = catalog?.index.plugins ?? [];
  const installedById = new Map(installed.map((p) => [p.id, p]));

  return (
    <div className="mx-auto flex h-full w-full max-w-[1100px] flex-col gap-6 overflow-y-auto px-4 pb-8 pt-4 sm:px-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-xl font-medium text-neutral-900 dark:text-white">
            {t("插件商城")}
          </h1>
          <p className="mt-1 text-sm text-neutral-500 dark:text-neutral-400">
            {t("社区插件，数据来自魔搭数据集")}
            {catalog?.stale ? ` · ${t("离线缓存")}` : ""}
          </p>
        </div>
        <Button type="button" color="white" onClick={refreshCatalog}>
          <ArrowPathIcon className="mr-2 h-4 w-4" />
          {t("刷新")}
        </Button>
      </div>

      {actionError && (
        <div className="rounded-lg bg-red-50 px-3 py-2 text-sm text-red-600 dark:bg-red-950/40 dark:text-red-400">
          {actionError}
        </div>
      )}

      {catalogQuery.error && !catalog && (
        <div className="rounded-xl border border-neutral-200 p-4 text-sm text-red-600 dark:border-neutral-700 dark:text-red-400">
          {errorText(catalogQuery.error)}
        </div>
      )}

      {installed.length > 0 && (
        <section className="space-y-2">
          <h2 className="text-sm font-medium text-neutral-500 dark:text-neutral-400">
            {t("已安装")}
          </h2>
          {installed.map((plugin) => (
            <div
              key={plugin.id}
              className="flex flex-wrap items-center gap-3 rounded-2xl border border-neutral-200 p-4 dark:border-neutral-700"
            >
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="truncate font-medium text-neutral-900 dark:text-white">
                    {plugin.name || plugin.id}
                  </span>
                  <span className="text-xs text-neutral-400">
                    v{plugin.version}
                  </span>
                  {plugin.error && (
                    <span className="text-xs text-red-500">{plugin.error}</span>
                  )}
                </div>
                <div className="mt-1 truncate text-xs text-neutral-400">
                  {plugin.id}
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-2">
                <Switch
                  checked={plugin.enabled}
                  onChange={(checked) =>
                    enableMutation.mutate({ id: plugin.id, enabled: checked })
                  }
                />
                <Button
                  type="button"
                  color="white"
                  disabled={busyId === plugin.id}
                  onClick={() => {
                    if (window.confirm(`${t("卸载插件")} ${plugin.id}?`)) {
                      uninstallMutation.mutate(plugin.id);
                    }
                  }}
                >
                  {t("卸载")}
                </Button>
              </div>
            </div>
          ))}
        </section>
      )}

      <section className="space-y-2">
        {catalogQuery.isLoading && marketPlugins.length === 0 && (
          <p className="text-sm text-neutral-400">{t("正在加载插件商城…")}</p>
        )}
        {!catalogQuery.isLoading &&
          marketPlugins.length === 0 &&
          !catalogQuery.error && (
            <div className="flex flex-col items-center justify-center py-16 text-neutral-400">
              <PuzzlePieceIcon className="mb-3 h-10 w-10" />
              <p className="text-sm">{t("插件商城暂无插件")}</p>
            </div>
          )}
        {marketPlugins.map((plugin) => (
          <MarketplaceCard
            key={plugin.name}
            plugin={plugin}
            language={language}
            installed={installedById.get(plugin.name)}
            busyId={busyId}
            onInstall={(version) =>
              installMutation.mutate({ id: plugin.name, version })
            }
          />
        ))}
      </section>
    </div>
  );
}
