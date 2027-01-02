import { t } from "@/i18n";
import { Link } from "@/components/ui/link";
import { ChatIcon } from "@/components/ChatIcon";
import {
  ArrowsRightLeftIcon,
  CloudArrowDownIcon,
  CommandLineIcon,
  Cog6ToothIcon,
  MagnifyingGlassIcon,
  PuzzlePieceIcon,
  RectangleGroupIcon,
} from "@heroicons/react/24/outline";
import { usePluginRuntime } from "@/hooks/usePluginRuntime";
import { useLanguage } from "@/hooks/useLanguage";
import { localizedText } from "@/api";

type AppSection =
  "apps" | "chat" | "store" | "plugins" | "hf" | "convert" | "cli" | "settings";

export function AppNavigation({ current }: { current: AppSection }) {
  const { language } = useLanguage();
  const { data: runtimePlugins } = usePluginRuntime();
  const contributedPages = (runtimePlugins ?? []).flatMap((plugin) =>
    (plugin.manifest.contributes?.ui?.pages ?? []).map((page) => ({
      plugin,
      page,
    })),
  );
  const itemClass = (section: AppSection) =>
    `flex w-full items-center gap-3 rounded-lg px-2 py-2 text-left text-sm text-neutral-700 hover:bg-neutral-100 dark:text-neutral-100 dark:hover:bg-neutral-800 ${
      current === section ? "bg-neutral-100 dark:bg-neutral-800" : ""
    }`;

  return (
    <div className="flex flex-col gap-0.5">
      <Link to="/connect" className={itemClass("apps")} draggable={false}>
        <RectangleGroupIcon className="h-5 w-5 stroke-current" />
        <span className="truncate">{t("应用")}</span>
      </Link>
      <Link
        to="/c/$chatId"
        params={{ chatId: "new" }}
        mask={{ to: "/" }}
        className={itemClass("chat")}
        draggable={false}
      >
        <ChatIcon />
        <span className="truncate">{t("对话")}</span>
      </Link>
      <Link to="/store" className={itemClass("store")} draggable={false}>
        <MagnifyingGlassIcon className="h-5 w-5 stroke-current" />
        <span className="truncate">{t("模型商店")}</span>
      </Link>
      <Link to="/plugins" className={itemClass("plugins")} draggable={false}>
        <PuzzlePieceIcon className="h-5 w-5 stroke-current" />
        <span className="truncate">{t("插件商城")}</span>
      </Link>
      <Link to="/hf" className={itemClass("hf")} draggable={false}>
        <CloudArrowDownIcon className="h-5 w-5 stroke-current" />
        <span className="truncate">{t("HF 镜像下载")}</span>
      </Link>
      <Link to="/convert" className={itemClass("convert")} draggable={false}>
        <ArrowsRightLeftIcon className="h-5 w-5 stroke-current" />
        <span className="truncate">{t("转换 GGUF")}</span>
      </Link>
      {contributedPages.map(({ plugin, page }) => (
        <Link
          key={`${plugin.id}:${page.id}`}
          to="/plugin-page"
          search={{ plugin: plugin.id, page: page.id }}
          className="flex w-full items-center gap-3 rounded-lg px-2 py-2 text-left text-sm text-neutral-700 hover:bg-neutral-100 dark:text-neutral-100 dark:hover:bg-neutral-800"
          draggable={false}
        >
          <span className="flex h-5 w-5 items-center justify-center text-sm">
            {page.icon || "◆"}
          </span>
          <span className="truncate">
            {localizedText(page.title, language)}
          </span>
        </Link>
      ))}
      <Link to="/cli" className={itemClass("cli")} draggable={false}>
        <CommandLineIcon className="h-5 w-5 stroke-current" />
        <span className="truncate">{t("CLI 终端")}</span>
      </Link>
      <Link to="/settings" className={itemClass("settings")} draggable={false}>
        <Cog6ToothIcon className="h-5 w-5 stroke-current" />
        <span className="truncate">{t("设置")}</span>
      </Link>
    </div>
  );
}

export function AppSidebar({ current }: { current: AppSection }) {
  return (
    <nav className="flex flex-1 flex-col px-4 pb-4 select-none">
      <AppNavigation current={current} />
    </nav>
  );
}
