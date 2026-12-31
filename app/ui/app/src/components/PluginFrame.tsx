import { useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { savePluginSettings, type RuntimePlugin } from "@/api";
import { useLanguage } from "@/hooks/useLanguage";

// Host <-> plugin bridge (postMessage). Plugin documents run in an opaque-origin
// sandboxed iframe: they cannot touch the host DOM, cookies or network; all
// interaction goes through these messages.
//
//   host   -> plugin : {source:"ollamax-host", type:"init", pluginId, mode, locale, theme, settings}
//                      {source:"ollamax-host", type:"settings", settings}
//                      {source:"ollamax-host", type:"error", message}
//   plugin -> host   : {source:"ollamax-plugin", type:"ready"}
//                      {source:"ollamax-plugin", type:"resize", height}
//                      {source:"ollamax-plugin", type:"settings:get"}
//                      {source:"ollamax-plugin", type:"settings:set", values:{...}}

interface PluginToHostMessage {
  source?: string;
  type?: string;
  height?: number;
  values?: Record<string, unknown>;
}

export function PluginFrame({
  plugin,
  path,
  title,
  mode = "page",
  className,
}: {
  plugin: RuntimePlugin;
  path: string;
  title?: string;
  mode?: "page" | "settings";
  className?: string;
}) {
  const iframeRef = useRef<HTMLIFrameElement>(null);
  const queryClient = useQueryClient();
  const { language } = useLanguage();
  const [height, setHeight] = useState<number | undefined>(
    mode === "settings" ? 160 : undefined,
  );

  // Latest values for the message handler without re-subscribing every render.
  const pluginRef = useRef(plugin);
  pluginRef.current = plugin;
  const languageRef = useRef(language);
  languageRef.current = language;

  const post = (message: Record<string, unknown>) => {
    // The sandboxed iframe intentionally has no allow-same-origin, so its
    // origin is opaque ("null") and postMessage requires targetOrigin "*".
    // Inbound messages are authenticated by strict event.source binding to
    // this iframe's contentWindow below.
    iframeRef.current?.contentWindow?.postMessage(message, "*");
  };

  const sanitizeSettings = (input: Record<string, unknown>) => {
    const out: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(input)) {
      if (k === "__proto__" || k === "constructor" || k === "prototype") {
        continue;
      }
      out[k] = v;
    }
    return out;
  };

  const sendInit = () => {
    const current = pluginRef.current;
    post({
      source: "ollamax-host",
      type: "init",
      pluginId: current.id,
      mode,
      locale: languageRef.current,
      theme: document.documentElement.classList.contains("dark")
        ? "dark"
        : "light",
      settings: current.settings ?? {},
    });
  };

  useEffect(() => {
    const onMessage = (event: MessageEvent) => {
      if (event.source !== iframeRef.current?.contentWindow) return;
      const data = event.data as PluginToHostMessage | undefined;
      if (!data || data.source !== "ollamax-plugin") return;
      switch (data.type) {
        case "ready":
          sendInit();
          break;
        case "settings:get":
          post({
            source: "ollamax-host",
            type: "settings",
            settings: pluginRef.current.settings ?? {},
          });
          break;
        case "settings:set": {
          const values =
            data.values && typeof data.values === "object"
              ? sanitizeSettings(data.values)
              : {};
          void savePluginSettings(pluginRef.current.id, values)
            .then((saved) => {
              post({
                source: "ollamax-host",
                type: "settings",
                settings: saved,
              });
              void queryClient.invalidateQueries({ queryKey: ["plugins"] });
            })
            .catch((err: unknown) => {
              post({
                source: "ollamax-host",
                type: "error",
                message: err instanceof Error ? err.message : String(err),
              });
            });
          break;
        }
        case "resize":
          if (typeof data.height === "number" && Number.isFinite(data.height)) {
            setHeight(Math.max(60, Math.min(4000, Math.round(data.height))));
          }
          break;
      }
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
    // sendInit/post only read refs, so the handler is stable per mount.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode, queryClient]);

  // Re-init when navigating to another contributed document or switching language.
  useEffect(() => {
    sendInit();
    const timer = window.setTimeout(sendInit, 500);
    return () => window.clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path, language, mode, plugin.id]);

  return (
    <iframe
      ref={iframeRef}
      title={title ?? plugin.name}
      src={`${plugin.assetBase}${path}`}
      sandbox="allow-scripts allow-forms"
      onLoad={sendInit}
      style={height ? { height: `${height}px` } : undefined}
      className={
        className ??
        "w-full rounded-xl border border-neutral-200 dark:border-neutral-700"
      }
    />
  );
}
