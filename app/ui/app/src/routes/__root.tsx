import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, Outlet } from "@tanstack/react-router";
import { getSettings } from "@/api";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCloudStatus } from "@/hooks/useCloudStatus";
import { useLanguage } from "@/hooks/useLanguage";
import { preloadChatData } from "@/lib/chatPreload";
import { usePluginRuntime, usePluginStyles } from "@/hooks/usePluginRuntime";
import { preventPageSelectAll } from "@/lib/keyboard";
import { useEffect } from "react";

function RootComponent() {
  const queryClient = useQueryClient();
  const { language } = useLanguage();
  const { data: runtimePlugins } = usePluginRuntime();
  usePluginStyles(runtimePlugins);

  useEffect(() => {
    document.addEventListener("keydown", preventPageSelectAll);
    return () => document.removeEventListener("keydown", preventPageSelectAll);
  }, []);

  useEffect(() => {
    void preloadChatData(queryClient);
  }, [queryClient]);

  // This hook ensures settings are fetched on app startup
  useQuery({
    queryKey: ["settings"],
    queryFn: getSettings,
  });
  // Fetch cloud status on startup (best-effort)
  useCloudStatus();

  return (
    <div key={language}>
      <Outlet />
    </div>
  );
}

export const Route = createRootRouteWithContext<{
  queryClient: QueryClient;
}>()({
  component: RootComponent,
});
