import { t } from "@/i18n";
import { AppSidebar } from "@/components/AppSidebar";
import { StoreScreen } from "@/components/StoreScreen";
import { SidebarLayout } from "@/components/layout/layout";
import { createFileRoute } from "@tanstack/react-router";

export const Route = createFileRoute("/store")({
  component: StoreRoute,
});

function StoreRoute() {
  return (
    <SidebarLayout
      title={t("模型商店")}
      sidebar={<AppSidebar current="store" />}
    >
      <StoreScreen />
    </SidebarLayout>
  );
}
