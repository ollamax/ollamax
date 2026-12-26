import { t } from "@/i18n";
import { AppSidebar } from "@/components/AppSidebar";
import { ConvertScreen } from "@/components/ConvertScreen";
import { SidebarLayout } from "@/components/layout/layout";
import { createFileRoute } from "@tanstack/react-router";

export const Route = createFileRoute("/convert")({
  validateSearch: (search: Record<string, unknown>) => ({
    input: typeof search.input === "string" ? search.input : "",
  }),
  component: ConvertRoute,
});

function ConvertRoute() {
  const { input } = Route.useSearch();
  return (
    <SidebarLayout
      title={t("格式转换 · GGUF")}
      sidebar={<AppSidebar current="convert" />}
    >
      <div className="h-full w-full overflow-y-auto">
        <ConvertScreen initialInput={input} />
      </div>
    </SidebarLayout>
  );
}
