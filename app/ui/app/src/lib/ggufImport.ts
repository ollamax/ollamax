import { API_BASE } from "@/lib/config";
import { t } from "@/i18n";

const AUTHOR_TOKEN = /^[a-z0-9][a-z0-9_-]{0,63}$/;
const MODEL_TOKEN = /^[a-z0-9][a-z0-9._-]{0,63}$/;

export function sanitizeAuthor(value: string): string {
  return value
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9_-]+/g, "-")
    .replace(/^[^a-z0-9]+/, "")
    .replace(/[-._]+$/, "")
    .slice(0, 64);
}

export function sanitizeModelToken(value: string): string {
  return value
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9._-]+/g, "-")
    .replace(/^[^a-z0-9]+/, "")
    .replace(/[-._]{2,}/g, "-")
    .replace(/[-._]+$/, "")
    .slice(0, 64);
}

export function isValidAuthor(value: string): boolean {
  return AUTHOR_TOKEN.test(value);
}

export function isValidModelToken(value: string): boolean {
  return MODEL_TOKEN.test(value);
}

// Guess a model name and tag from a GGUF file name:
//   "Qwen3-8B-Q4_K_M.gguf" -> { name: "qwen3-8b", tag: "q4_k_m" }
//   "my-model.gguf"        -> { name: "my-model", tag: "latest" }
export function guessGGUFFields(fileName: string): {
  name: string;
  tag: string;
} {
  const base = fileName.replace(/^.*[\\/]/, "").replace(/\.gguf$/i, "");
  const quant =
    /(?:[-_.](Q\d+_[KMS](?:_[SML])?|Q\d+_\d+|Q\d+_K|IQ\d+_[A-Z_]+|F16|F32|BF16|FP16|FP32))$/i.exec(
      base,
    );
  let rawName = base;
  let tag = "latest";
  if (quant) {
    tag = quant[1].toLowerCase();
    rawName = base.slice(0, quant.index);
  }
  const name = sanitizeModelToken(rawName) || "model";
  return { name, tag: isValidModelToken(tag) ? tag : "latest" };
}

export function formatFileSize(bytes: number): string {
  if (bytes >= 1024 ** 3) return `${(bytes / 1024 ** 3).toFixed(2)} GB`;
  if (bytes >= 1024 ** 2) return `${(bytes / 1024 ** 2).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(0)} KB`;
  return `${bytes} B`;
}

// Thrown by importGGUFModel when the target model name already exists and the
// user has not confirmed replacing it yet.
export class GGUFModelExistsError extends Error {
  readonly model: string;
  readonly existing: string[];
  constructor(model: string, existing: string[]) {
    super("model_exists");
    this.name = "GGUFModelExistsError";
    this.model = model;
    this.existing = existing;
  }
}

export interface ImportGGUFResult {
  model: string;
  digest?: string;
  size?: number;
  replaced?: string[];
}

export function importGGUFModel(args: {
  file: File;
  author: string;
  name: string;
  tag: string;
  license?: string;
  replace?: boolean;
  onProgress?: (percent: number) => void;
}): Promise<ImportGGUFResult> {
  return new Promise((resolve, reject) => {
    const form = new FormData();
    form.append("file", args.file, args.file.name);
    form.append("author", args.author);
    form.append("name", args.name);
    form.append("tag", args.tag || "latest");
    if (args.license) form.append("license", args.license);
    form.append("replace", args.replace ? "1" : "0");

    const xhr = new XMLHttpRequest();
    xhr.open("POST", `${API_BASE}/api/v1/models/import-gguf`);
    xhr.upload.onprogress = (event) => {
      if (event.lengthComputable && args.onProgress) {
        args.onProgress(Math.round((event.loaded / event.total) * 100));
      }
    };
    xhr.onerror = () => reject(new Error(t("导入模型失败")));
    xhr.onload = () => {
      let payload: unknown = null;
      try {
        payload = JSON.parse(xhr.responseText);
      } catch {
        // not JSON
      }
      if (xhr.status >= 200 && xhr.status < 300 && payload) {
        resolve(payload as ImportGGUFResult);
        return;
      }
      const errField =
        payload && typeof payload === "object"
          ? (payload as { error?: unknown }).error
          : undefined;
      if (xhr.status === 409 && errField === "model_exists") {
        const p = payload as { model?: string; existing?: string[] };
        reject(new GGUFModelExistsError(p.model ?? "", p.existing ?? []));
        return;
      }
      const message =
        typeof errField === "string" && errField
          ? errField
          : xhr.responseText.trim() || `HTTP ${xhr.status}`;
      reject(new Error(message));
    };
    xhr.send(form);
  });
}
