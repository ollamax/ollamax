import { localizedText } from "@/api";
import { AppSidebar } from "@/components/AppSidebar";
import { PluginFrame } from "@/components/PluginFrame";
import { SidebarLayout } from "@/components/layout/layout";
import { usePluginRuntime } from "@/hooks/usePluginRuntime";
import { useLanguage } from "@/hooks/useLanguage";
import { t } from "@/i18n";
import { createFileRoute, Link } from "@tanstack/react-router";

export const Route = createFileRoute("/plugin-page")({
  validateSearch: (search: Record<string, unknown>) => ({
    plugin: typeof search.plugin === "string" ? search.plugin : "",
    page: typeof search.page === "string" ? search.page : "",
  }),
  component: PluginPageRoute,
});

function PluginPageRoute() {
  const { plugin: pluginId, page: pageId } = Route.useSearch();
  const { language } = useLanguage();
  const { data: runtime } = usePluginRuntime();
  const plugin = (runtime ?? []).find((p) => p.id === pluginId);
  const page = plugin?.manifest.contributes?.ui?.pages?.find(
    (p) => p.id === pageId,
  );
  const title = page
    ? localizedText(page.title, language)
    : t("插件页面不可用");
  return (
    <SidebarLayout title={title} sidebar={<AppSidebar current="plugins" />}>
      <div className="mx-auto h-full w-full max-w-[1100px] overflow-y-auto px-4 pb-8 pt-6 sm:px-6">
        {plugin && page ? (
          <PluginFrame
            plugin={plugin}
            path={page.entry}
            mode="page"
            title={title}
            className="h-[calc(100vh-180px)] min-h-[420px] w-full rounded-xl border border-neutral-200 dark:border-neutral-700"
          />
        ) : (
          <div className="flex flex-col items-start gap-3 text-sm text-neutral-400">
            <p>{t("未找到该插件页面")}</p>
            <Link to="/plugins" className="underline">
              {t("插件商城")}
            </Link>
          </div>
        )}
      </div>
    </SidebarLayout>
  );
}
