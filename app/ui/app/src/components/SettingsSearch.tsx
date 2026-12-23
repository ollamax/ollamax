import { t } from "@/i18n";
import { MagnifyingGlassIcon, XMarkIcon } from "@heroicons/react/24/outline";
import React, { useEffect, useState } from "react";
import { applySettingsFilter } from "@/utils/settingsFilter";

// Non-intrusive settings filter: filters pre-rendered [data-settings-card]
// blocks without remounting them, keeping form state intact and layout work
// minimal on low-end devices.
export default function SettingsSearch({
  containerRef,
}: {
  containerRef: React.RefObject<HTMLElement | null>;
}) {
  const [query, setQuery] = useState("");
  const [counts, setCounts] = useState<{
    visible: number;
    total: number;
  } | null>(null);

  useEffect(() => {
    if (!query.trim()) {
      setCounts(null);
      applySettingsFilter(containerRef.current, "");
      return;
    }
    const res = applySettingsFilter(containerRef.current, query);
    if (res.total > 0) setCounts(res);
  }, [query, containerRef]);

  return (
    <div className="sticky top-0 z-10 -mx-1 mb-4 px-1 pb-2 pt-1">
      <div className="relative flex items-center rounded-xl border border-neutral-200 bg-white dark:border-neutral-700 dark:bg-neutral-800">
        <MagnifyingGlassIcon className="pointer-events-none absolute left-3 h-4 w-4 text-neutral-400" />
        <input
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape") setQuery("");
          }}
          placeholder={t("搜索设置…")}
          aria-label={t("搜索设置…")}
          className="w-full bg-transparent py-2.5 pl-9 pr-16 text-sm text-neutral-900 outline-none placeholder:text-neutral-400 dark:text-neutral-100"
        />
        <div className="absolute right-2.5 flex items-center gap-1.5">
          {query && counts && (
            <span className="text-xs tabular-nums text-neutral-400">
              {counts.visible}
            </span>
          )}
          {query ? (
            <button
              type="button"
              onClick={() => setQuery("")}
              aria-label={t("清除筛选")}
              className="rounded-md p-1 text-neutral-400 transition-colors duration-150 hover:bg-neutral-100 hover:text-neutral-600 motion-reduce:transition-none dark:hover:bg-neutral-700"
            >
              <XMarkIcon className="h-3.5 w-3.5" />
            </button>
          ) : null}
        </div>
      </div>
    </div>
  );
}

export function SettingsSkeleton() {
  return (
    <div
      role="status"
      aria-label={t("正在加载设置…")}
      className="mx-auto max-w-4xl space-y-4 p-1"
    >
      {[0, 1, 2, 3].map((i) => (
        <div
          key={i}
          className="rounded-xl border border-neutral-200 bg-white p-4 dark:border-neutral-800 dark:bg-neutral-900"
        >
          <div className="h-4 w-28 animate-pulse rounded bg-neutral-200 motion-reduce:animate-none dark:bg-neutral-700" />
          <div className="mt-3 h-3 w-3/5 animate-pulse rounded bg-neutral-100 motion-reduce:animate-none dark:bg-neutral-800" />
        </div>
      ))}
    </div>
  );
}
