import { t } from "@/i18n";
import { AppSidebar } from "@/components/AppSidebar";
import { CLIScreen } from "@/components/CLIScreen";
import { SidebarLayout } from "@/components/layout/layout";
import { createFileRoute } from "@tanstack/react-router";

export const Route = createFileRoute("/cli")({
  component: CLIRoute,
});

function CLIRoute() {
  return (
    <SidebarLayout title={t("CLI 终端")} sidebar={<AppSidebar current="cli" />}>
      <div className="h-full w-full overflow-y-auto">
        <CLIScreen />
      </div>
    </SidebarLayout>
  );
}
