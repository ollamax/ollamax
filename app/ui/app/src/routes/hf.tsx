import { t } from "@/i18n";
import { AppSidebar } from "@/components/AppSidebar";
import { HFDownloadScreen } from "@/components/HFDownloadScreen";
import { SidebarLayout } from "@/components/layout/layout";
import { createFileRoute } from "@tanstack/react-router";

export const Route = createFileRoute("/hf")({
  component: HFDownloadRoute,
});

function HFDownloadRoute() {
  return (
    <SidebarLayout
      title={t("HF 镜像下载")}
      sidebar={<AppSidebar current="hf" />}
    >
      <div className="h-full w-full overflow-y-auto">
        <HFDownloadScreen />
      </div>
    </SidebarLayout>
  );
}
