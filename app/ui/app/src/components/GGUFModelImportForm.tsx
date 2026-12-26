import { useMemo, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import {
  CheckCircleIcon,
  ExclamationTriangleIcon,
} from "@heroicons/react/24/outline";
import { Button } from "@/components/ui/button";
import { t } from "@/i18n";
import {
  GGUFModelExistsError,
  guessGGUFFields,
  sanitizeAuthor,
  sanitizeModelToken,
} from "@/lib/ggufImport";

export type GGUFImportArgs = {
  author: string;
  name: string;
  tag: string;
  license?: string;
  replace: boolean;
};

function baseName(path: string): string {
  const idx = path.lastIndexOf("/");
  const win = path.lastIndexOf("\\");
  const cut = Math.max(idx, win);
  return cut >= 0 ? path.slice(cut + 1) : path;
}

// GGUFModelImportForm registers a local GGUF file (downloaded from the HF
// mirror page or produced by the converter) as an Ollamax model. It asks for
// confirmation before replacing an existing model with the same name.
export function GGUFModelImportForm({
  filePath,
  defaultAuthor,
  submit,
  onClose,
}: {
  filePath: string;
  defaultAuthor: string;
  submit: (args: GGUFImportArgs) => Promise<{ model: string }>;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const guessed = useMemo(
    () => guessGGUFFields(baseName(filePath)),
    [filePath],
  );
  const [author, setAuthor] = useState(defaultAuthor);
  const [name, setName] = useState(guessed.name);
  const [tag, setTag] = useState(guessed.tag);
  const [license, setLicense] = useState("");
  const [busy, setBusy] = useState(false);
  const [conflict, setConflict] = useState<{
    model: string;
    existing: string[];
  } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [savedModel, setSavedModel] = useState<string | null>(null);

  const run = async (replace: boolean) => {
    setBusy(true);
    setError(null);
    try {
      const res = await submit({
        author,
        name,
        tag,
        license: license.trim() || undefined,
        replace,
      });
      setConflict(null);
      setSavedModel(res.model);
      void queryClient.invalidateQueries({ queryKey: ["models"] });
    } catch (err) {
      if (err instanceof GGUFModelExistsError) {
        setConflict({ model: err.model, existing: err.existing });
      } else {
        setError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setBusy(false);
    }
  };

  if (savedModel) {
    return (
      <div className="mt-2 flex items-center gap-2 rounded-xl bg-emerald-50 px-3 py-2 text-sm text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300">
        <CheckCircleIcon className="h-4 w-4" />
        <span>
          {t("已保存到模型列表")}{" "}
          <code className="font-mono">{savedModel}</code>
        </span>
        <button
          type="button"
          className="ml-auto text-xs underline"
          onClick={onClose}
        >
          {t("关闭")}
        </button>
      </div>
    );
  }

  return (
    <div className="mt-2 rounded-xl border border-neutral-200 p-3 dark:border-neutral-700">
      <div className="mb-2 text-xs text-neutral-500">
        {t("导入为模型")}: <span className="font-mono">{filePath}</span>
      </div>
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <label className="text-xs text-neutral-500">
          {t("作者（命名空间）")}
          <input
            className="mt-1 w-full rounded-lg border border-neutral-200 bg-transparent px-2 py-1.5 text-sm text-neutral-900 dark:border-neutral-700 dark:text-white"
            value={author}
            onChange={(e) => setAuthor(e.target.value)}
            placeholder="your-name"
          />
        </label>
        <label className="text-xs text-neutral-500">
          {t("模型名称")}
          <input
            className="mt-1 w-full rounded-lg border border-neutral-200 bg-transparent px-2 py-1.5 text-sm text-neutral-900 dark:border-neutral-700 dark:text-white"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </label>
        <label className="text-xs text-neutral-500">
          {t("标签（量化）")}
          <input
            className="mt-1 w-full rounded-lg border border-neutral-200 bg-transparent px-2 py-1.5 text-sm text-neutral-900 dark:border-neutral-700 dark:text-white"
            value={tag}
            onChange={(e) => setTag(e.target.value)}
          />
        </label>
        <label className="text-xs text-neutral-500">
          {t("许可证（可选）")}
          <input
            className="mt-1 w-full rounded-lg border border-neutral-200 bg-transparent px-2 py-1.5 text-sm text-neutral-900 dark:border-neutral-700 dark:text-white"
            value={license}
            onChange={(e) => setLicense(e.target.value)}
          />
        </label>
      </div>
      <div className="mt-2 text-xs text-neutral-500">
        {t("将保存为")}{" "}
        <code className="font-mono">
          {sanitizeAuthor(author) || "?"}/{sanitizeModelToken(name) || "?"}:
          {tag || "latest"}
        </code>
      </div>
      {conflict && (
        <div className="mt-3 rounded-xl bg-amber-50 p-3 text-sm text-amber-800 dark:bg-amber-950/40 dark:text-amber-200">
          <div className="flex items-start gap-2">
            <ExclamationTriangleIcon className="mt-0.5 h-4 w-4 shrink-0" />
            <div>
              {t("已存在同名模型")}{" "}
              <code className="font-mono">{conflict.model}</code>
              {t("，是否删除原模型并保存新的？")}
            </div>
          </div>
          <div className="mt-2 flex gap-2">
            <Button
              type="button"
              disabled={busy}
              onClick={() => void run(true)}
            >
              {t("删除原模型并保存")}
            </Button>
            <Button
              type="button"
              outline
              disabled={busy}
              onClick={() => setConflict(null)}
            >
              {t("取消")}
            </Button>
          </div>
        </div>
      )}
      {error && <div className="mt-2 text-xs text-rose-500">{error}</div>}
      {!conflict && (
        <div className="mt-3 flex items-center gap-2">
          <Button
            type="button"
            disabled={
              busy ||
              !sanitizeAuthor(author) ||
              !sanitizeModelToken(name) ||
              !sanitizeModelToken(tag)
            }
            onClick={() => void run(false)}
          >
            {busy ? t("正在导入…") : t("保存到我的模型")}
          </Button>
          <Button type="button" outline onClick={onClose}>
            {t("取消")}
          </Button>
        </div>
      )}
    </div>
  );
}
