import { localizedText } from "@/api";
import { PluginFrame } from "@/components/PluginFrame";
import { usePluginRuntime } from "@/hooks/usePluginRuntime";
import { useLanguage } from "@/hooks/useLanguage";

// Settings sections contributed by enabled plugins. Each section is rendered
// inside a sandboxed frame and persists its values through the plugin's
// settings store.
export function PluginSettingsSections() {
  const { language } = useLanguage();
  const { data: plugins } = usePluginRuntime();
  const sections = (plugins ?? []).flatMap((plugin) =>
    (plugin.manifest.contributes?.settings ?? []).map((section) => ({
      plugin,
      section,
    })),
  );
  if (sections.length === 0) return null;
  return (
    <>
      {sections.map(({ plugin, section }) => {
        const title = localizedText(section.title, language);
        const description = localizedText(section.description, language);
        return (
          <div
            key={`${plugin.id}:${section.id}`}
            data-settings-card
            className="hairline overflow-hidden rounded-xl bg-white dark:bg-neutral-800"
          >
            <div className="p-4">
              <div className="mb-1 text-xs text-neutral-400">{plugin.name}</div>
              <h2 className="mb-1 text-base font-medium text-neutral-900 dark:text-white">
                {title}
              </h2>
              {description && (
                <p className="mb-3 text-xs text-neutral-500 dark:text-neutral-400">
                  {description}
                </p>
              )}
              <PluginFrame
                plugin={plugin}
                path={section.entry}
                mode="settings"
                title={title}
              />
            </div>
          </div>
        );
      })}
    </>
  );
}
