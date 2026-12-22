import { t } from "@/i18n";
import {
  Dialog,
  DialogPanel,
  DialogTitle,
  Description,
} from "@headlessui/react";

export function CodexConnectedIntro({ onDone }: { onDone: () => void }) {
  return (
    <Dialog open onClose={() => {}} className="relative z-50">
      <div
        className="claude-connected-backdrop fixed inset-0 bg-black/20 dark:bg-black/50"
        aria-hidden="true"
      />
      <div className="fixed inset-0 flex items-center justify-center overflow-y-auto p-6">
        <DialogPanel className="claude-connected-dialog relative max-h-full w-full max-w-md overflow-y-auto rounded-2xl bg-white font-sans shadow-2xl ring-1 ring-black/10 dark:bg-neutral-800 dark:ring-white/10">
          <img
            src="/chatgpt-connected.png"
            alt={t("ChatGPT Codex 模型选择器中的 Ollamax 模型与 OpenAI 模型")}
            width={1172}
            height={1084}
            className="h-auto w-full object-contain"
            draggable={false}
          />
          <div className="p-6">
            <DialogTitle className="font-rounded text-lg font-medium leading-6 text-neutral-950 dark:text-neutral-100">
              {t("在 ChatGPT 中使用 Ollamax 模型")}
            </DialogTitle>
            <Description className="mt-2 text-[13px] leading-5 text-neutral-500 dark:text-neutral-400">
              {t(
                "点击“继续”打开 ChatGPT。在 Codex 模式下，从模型选择器中为你的任务选择一个\r\n              Ollamax 模型。",
              )}
            </Description>
            <div className="mt-5 flex justify-end">
              <button
                type="button"
                data-autofocus
                onClick={onDone}
                className="rounded-full bg-neutral-100 px-6 py-2 text-sm font-normal text-neutral-950 transition-colors hover:bg-neutral-200 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-neutral-500 dark:bg-white dark:hover:bg-neutral-100"
              >
                {t("继续")}
              </button>
            </div>
          </div>
        </DialogPanel>
      </div>
    </Dialog>
  );
}
