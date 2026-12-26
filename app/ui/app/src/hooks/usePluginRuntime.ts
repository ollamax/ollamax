import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import { getPluginRuntime, type RuntimePlugin } from "@/api";

export const pluginRuntimeQueryKey = ["plugins", "runtime"] as const;

// Enabled plugins that contribute UI (pages, styles, settings sections).
// retry: 0 so an older backend without plugin endpoints does not stall boot.
export function usePluginRuntime() {
  return useQuery({
    queryKey: pluginRuntimeQueryKey,
    queryFn: getPluginRuntime,
    staleTime: 30_000,
    retry: 0,
  });
}

// Injects stylesheets contributed by enabled plugins into <head> and removes
// them again when plugins are disabled or uninstalled.
export function usePluginStyles(plugins: RuntimePlugin[] | undefined) {
  useEffect(() => {
    const selector = "link[data-ollamax-plugin-style]";
    const existing = new Map(
      Array.from(document.querySelectorAll<HTMLLinkElement>(selector)).map(
        (el) => [el.dataset.ollamaxPluginStyle ?? "", el],
      ),
    );
    const desired = new Map<string, string>();
    for (const plugin of plugins ?? []) {
      for (const style of plugin.manifest.contributes?.ui?.styles ?? []) {
        const key = `${plugin.id}:${style.id ?? style.path}`;
        desired.set(key, `${plugin.assetBase}${style.path}`);
      }
    }
    for (const [key, el] of existing) {
      if (!desired.has(key)) {
        el.remove();
        existing.delete(key);
      }
    }
    for (const [key, href] of desired) {
      const current = existing.get(key);
      if (current) {
        if (current.getAttribute("href") !== href)
          current.setAttribute("href", href);
        continue;
      }
      const link = document.createElement("link");
      link.rel = "stylesheet";
      link.href = href;
      link.dataset.ollamaxPluginStyle = key;
      document.head.appendChild(link);
    }
  }, [plugins]);
}
