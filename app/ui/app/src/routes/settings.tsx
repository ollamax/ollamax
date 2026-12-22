import { t } from "@/i18n";
import { AppSidebar } from "@/components/AppSidebar";
import { SidebarLayout } from "@/components/layout/layout";
import { createFileRoute } from "@tanstack/react-router";
import Settings from "@/components/Settings";

export const Route = createFileRoute("/settings")({
  component: SettingsRoute,
});

function SettingsRoute() {
  return (
    <SidebarLayout
      title={t("设置")}
      sidebar={<AppSidebar current="settings" />}
    >
      <Settings />
    </SidebarLayout>
  );
}
