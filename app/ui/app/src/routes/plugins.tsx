import { t } from "@/i18n";
import { AppSidebar } from "@/components/AppSidebar";
import { PluginsScreen } from "@/components/PluginsScreen";
import { SidebarLayout } from "@/components/layout/layout";
import { createFileRoute } from "@tanstack/react-router";

export const Route = createFileRoute("/plugins")({
  component: PluginsRoute,
});

function PluginsRoute() {
  return (
    <SidebarLayout
      title={t("插件商城")}
      sidebar={<AppSidebar current="plugins" />}
    >
      <PluginsScreen />
    </SidebarLayout>
  );
}
