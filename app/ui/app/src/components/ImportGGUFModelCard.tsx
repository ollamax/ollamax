import { useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowUpTrayIcon } from "@heroicons/react/24/outline";
import { t } from "@/i18n";
import { Button } from "@/components/ui/button";
import {
  GGUFModelExistsError,
  formatFileSize,
  guessGGUFFields,
  importGGUFModel,
  isValidAuthor,
  isValidModelToken,
  sanitizeAuthor,
  sanitizeModelToken,
} from "@/lib/ggufImport";

function isGGUFFile(file: File): boolean {
  return /\.gguf$/i.test(file.name);
}

const fieldCls =
  "w-full rounded-lg border border-neutral-200 bg-neutral-50 px-3 py-1.5 text-sm text-neutral-900 outline-none focus:border-neutral-400 dark:border-neutral-700 dark:bg-neutral-900 dark:text-neutral-100";

function ImportGGUFModal({
  file,
  onClose,
  onSaved,
}: {
  file: File;
  onClose: () => void;
  onSaved: (model: string) => void;
}) {
  const queryClient = useQueryClient();
  const guessed = guessGGUFFields(file.name);
  const [author, setAuthor] = useState("");
  const [name, setName] = useState(guessed.name);
  const [tag, setTag] = useState(guessed.tag);
  const [license, setLicense] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [progress, setProgress] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const [conflict, setConflict] = useState<{
    model: string;
    existing: string[];
  } | null>(null);

  const cleanAuthor = sanitizeAuthor(author);
  const cleanName = sanitizeModelToken(name);
  const cleanTag = sanitizeModelToken(tag) || "latest";
  const preview = `${cleanAuthor || "?"}/${cleanName || "?"}:${cleanTag}`;
  const canSubmit =
    !submitting &&
    isValidAuthor(cleanAuthor) &&
    isValidModelToken(cleanName) &&
    isValidModelToken(cleanTag);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !submitting) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [submitting, onClose]);

  const submit = async (replace: boolean) => {
    setSubmitting(true);
    setError(null);
    setProgress(0);
    setConflict(null);
    try {
      const result = await importGGUFModel({
        file,
        author: cleanAuthor,
        name: cleanName,
        tag: cleanTag,
        license: license.trim() || undefined,
        replace,
        onProgress: setProgress,
      });
      void queryClient.invalidateQueries({ queryKey: ["models"] });
      onSaved(result.model);
    } catch (err) {
      if (err instanceof GGUFModelExistsError) {
        setConflict({ model: err.model || preview, existing: err.existing });
      } else {
        setError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 p-4"
      role="dialog"
      aria-modal="true"
      aria-label={t("导入 GGUF 模型")}
      onMouseDown={(event) => {
        if (event.target === event.currentTarget && !submitting) onClose();
      }}
    >
      <div className="w-full max-w-lg rounded-2xl border border-neutral-200 bg-white p-5 shadow-xl dark:border-neutral-700 dark:bg-neutral-800">
        <h2 className="text-base font-medium text-neutral-900 dark:text-white">
          {t("导入 GGUF 模型")}
        </h2>
        <div className="mt-2 flex items-center justify-between gap-3 rounded-lg bg-neutral-50 px-3 py-2 text-xs dark:bg-neutral-900">
          <span className="min-w-0 truncate font-mono text-neutral-700 dark:text-neutral-200">
            {file.name}
          </span>
          <span className="shrink-0 text-neutral-400">
            {formatFileSize(file.size)}
          </span>
        </div>

        {conflict ? (
          <div className="mt-4 space-y-3">
            <div className="rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-800 dark:bg-amber-950/40 dark:text-amber-300">
              {t("已存在同名模型")}{" "}
              <code className="font-mono">{conflict.model}</code>
              {t("，是否删除原模型并保存新的？")}
            </div>
            <div className="flex justify-end gap-2">
              <Button
                type="button"
                color="white"
                disabled={submitting}
                onClick={() => setConflict(null)}
              >
                {t("取消")}
              </Button>
              <Button
                type="button"
                disabled={submitting}
                onClick={() => void submit(true)}
              >
                {submitting ? t("正在导入…") : t("删除原模型并保存")}
              </Button>
            </div>
          </div>
        ) : (
          <div className="mt-4 space-y-3">
            <label className="block space-y-1">
              <span className="text-xs font-medium text-neutral-600 dark:text-neutral-300">
                {t("作者（命名空间）")}
              </span>
              <input
                type="text"
                value={author}
                onChange={(event) => setAuthor(event.target.value)}
                placeholder={t("例如你的名字或 nickname")}
                className={fieldCls}
                autoFocus
              />
            </label>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <label className="block space-y-1">
                <span className="text-xs font-medium text-neutral-600 dark:text-neutral-300">
                  {t("模型名称")}
                </span>
                <input
                  type="text"
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  className={fieldCls}
                />
              </label>
              <label className="block space-y-1">
                <span className="text-xs font-medium text-neutral-600 dark:text-neutral-300">
                  {t("标签（量化）")}
                </span>
                <input
                  type="text"
                  value={tag}
                  onChange={(event) => setTag(event.target.value)}
                  className={fieldCls}
                />
              </label>
            </div>
            <label className="block space-y-1">
              <span className="text-xs font-medium text-neutral-600 dark:text-neutral-300">
                {t("许可证（可选）")}
              </span>
              <input
                type="text"
                value={license}
                onChange={(event) => setLicense(event.target.value)}
                placeholder="MIT / Apache-2.0 / Llama-3.1"
                className={fieldCls}
              />
            </label>
            <div className="rounded-lg bg-neutral-50 px-3 py-2 text-xs text-neutral-500 dark:bg-neutral-900 dark:text-neutral-400">
              {t("将保存为")}{" "}
              <code className="font-mono text-neutral-800 dark:text-neutral-200">
                {preview}
              </code>
            </div>
            {error && (
              <div className="rounded-lg bg-red-50 px-3 py-2 text-xs text-red-600 dark:bg-red-950/40 dark:text-red-400">
                {error}
              </div>
            )}
            {submitting && (
              <div className="space-y-1">
                <div className="h-1.5 w-full overflow-hidden rounded-full bg-neutral-200 dark:bg-neutral-700">
                  <div
                    className="h-full origin-left bg-neutral-800 transition-transform duration-150 ease-out motion-reduce:transition-none dark:bg-neutral-200"
                    style={{ transform: `scaleX(${progress / 100})` }}
                  />
                </div>
                <div className="text-xs text-neutral-400">
                  {t("正在导入…")} {progress}%
                </div>
              </div>
            )}
            <div className="flex justify-end gap-2">
              <Button
                type="button"
                color="white"
                disabled={submitting}
                onClick={onClose}
              >
                {t("取消")}
              </Button>
              <Button
                type="button"
                disabled={!canSubmit}
                onClick={() => void submit(false)}
              >
                {submitting ? t("正在导入…") : t("保存到我的模型")}
              </Button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

// Settings card: drop or pick a local .gguf file, fill in author / model
// details in the dialog, and save it into the local model library.
export function ImportGGUFModelCard() {
  const inputRef = useRef<HTMLInputElement>(null);
  const [dragOver, setDragOver] = useState(false);
  const [file, setFile] = useState<File | null>(null);
  const [saved, setSaved] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const pick = (candidate: File | null | undefined) => {
    setSaved(null);
    setError(null);
    if (!candidate) return;
    if (!isGGUFFile(candidate)) {
      setError(t("不是有效的 GGUF 文件"));
      return;
    }
    setFile(candidate);
  };

  return (
    <div
      data-settings-card
      className="hairline overflow-hidden rounded-xl bg-white dark:bg-neutral-800"
    >
      <div className="space-y-3 p-4">
        <div>
          <h2 className="text-base font-medium text-neutral-900 dark:text-white">
            {t("导入本地 GGUF 模型")}
          </h2>
          <p className="mt-1 text-xs text-neutral-500 dark:text-neutral-400">
            {t(
              "把下载好的 .gguf 文件拖到这里，或点击选择，填写作者与名称后即可保存到你的模型库。",
            )}
          </p>
        </div>
        <div
          role="button"
          tabIndex={0}
          aria-label={t("选择 GGUF 文件")}
          onClick={() => inputRef.current?.click()}
          onKeyDown={(event) => {
            if (event.key === "Enter" || event.key === " ") {
              event.preventDefault();
              inputRef.current?.click();
            }
          }}
          onDragOver={(event) => {
            event.preventDefault();
            setDragOver(true);
          }}
          onDragLeave={() => setDragOver(false)}
          onDrop={(event) => {
            event.preventDefault();
            setDragOver(false);
            pick(event.dataTransfer.files?.[0]);
          }}
          className={`flex cursor-pointer flex-col items-center justify-center gap-2 rounded-xl border border-dashed px-4 py-6 text-center transition-colors motion-reduce:transition-none ${
            dragOver
              ? "border-neutral-400 bg-neutral-50 dark:border-neutral-400 dark:bg-neutral-700/40"
              : "border-neutral-300 hover:bg-neutral-50 dark:border-neutral-600 dark:hover:bg-neutral-700/30"
          }`}
        >
          <ArrowUpTrayIcon className="h-6 w-6 text-neutral-400" />
          <div className="text-sm text-neutral-700 dark:text-neutral-200">
            {t("拖入 GGUF 文件，或点击选择")}
          </div>
          <div className="text-xs text-neutral-400">
            {t("仅支持 .gguf 单文件模型")}
          </div>
          <input
            ref={inputRef}
            type="file"
            accept=".gguf,.GGUF"
            className="hidden"
            onChange={(event) => {
              pick(event.target.files?.[0]);
              event.target.value = "";
            }}
          />
        </div>
        {error && (
          <div className="rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-700 dark:bg-amber-950/40 dark:text-amber-300">
            {error}
          </div>
        )}
        {saved && (
          <div className="rounded-lg bg-emerald-50 px-3 py-2 text-xs text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300">
            {t("已保存到模型列表")} <code className="font-mono">{saved}</code>
          </div>
        )}
        {file && (
          <ImportGGUFModal
            key={`${file.name}:${file.size}`}
            file={file}
            onClose={() => setFile(null)}
            onSaved={(model) => {
              setFile(null);
              setSaved(model);
            }}
          />
        )}
      </div>
    </div>
  );
}
