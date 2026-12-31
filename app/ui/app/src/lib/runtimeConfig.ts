// Client-side types, API helpers and pure generators for the Local API and
// CLI runtime tuning settings cards.

import { API_BASE } from "./config";
import { t } from "@/i18n";

export interface RuntimeConfig {
  listenHost: string;
  port: number;
  apiAuthEnabled: boolean;
  apiKey: string;
  origins: string;
  numParallel: number;
  maxLoadedModels: number;
  maxQueue: number;
  keepAlive: string;
  contextLength: number;
  numThreads: number;
  flashAttention: string;
  kvCacheType: string;
  llmLibrary: string;
  vulkanEnabled: string;
  integratedGpu: boolean;
  debug: boolean;
}

export interface RuntimeConfigPayload {
  config: RuntimeConfig;
  saved: boolean;
  serveHostEnv: string;
  internalHost: string;
  apiOpenAIBase: string;
  apiAnthropic: string;
  lanIPs: string[];
}

export async function getRuntimeConfig(): Promise<RuntimeConfigPayload> {
  const response = await fetch(`${API_BASE}/api/v1/runtime-config`);
  if (!response.ok) throw new Error(t("获取本地 API 配置失败"));
  return (await response.json()) as RuntimeConfigPayload;
}

export async function saveRuntimeConfig(
  patch: Partial<RuntimeConfig>,
): Promise<RuntimeConfigPayload> {
  const response = await fetch(`${API_BASE}/api/v1/runtime-config`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
  if (!response.ok) {
    let msg = t("保存本地 API 配置失败");
    try {
      const body = (await response.json()) as { error?: string };
      if (body.error) msg = body.error;
    } catch {
      // ignore non-JSON error bodies
    }
    throw new Error(msg);
  }
  return (await response.json()) as RuntimeConfigPayload;
}

// generateAPIKey creates a high-entropy sk- + 32-char token using Web Crypto.
export function generateAPIKey(length = 32): string {
  const alphabet =
    "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789";
  const bytes = new Uint8Array(length);
  globalThis.crypto.getRandomValues(bytes);
  let out = "sk-";
  for (let i = 0; i < length; i++) {
    out += alphabet[bytes[i] % alphabet.length];
  }
  return out;
}

export function isValidAPIKeyFormat(key: string): boolean {
  return /^sk-[A-Za-z0-9_-]{24,128}$/.test(key);
}

export function isValidPort(port: number): boolean {
  return Number.isInteger(port) && port >= 1 && port <= 65535;
}

export function isValidAPIKey(key: string): boolean {
  return isValidAPIKeyFormat(key);
}

// resolveDisplayBaseURLs returns the base URLs to show/copy in snippets.
// When listening on 0.0.0.0 we surface the first LAN IP (for other devices)
// alongside loopback for local tools.
export function resolveBaseURLs(
  config: Pick<RuntimeConfig, "listenHost" | "port">,
  lanIPs: string[],
): { loopback: string; lan: string } {
  const port = isValidPort(config.port) ? config.port : 11434;
  const loopback = `http://127.0.0.1:${port}`;
  let host = config.listenHost?.trim() || "127.0.0.1";
  if (host === "0.0.0.0" || host === "::") {
    host = lanIPs && lanIPs.length > 0 ? lanIPs[0] : "127.0.0.1";
  }
  if (host.includes(":") && !host.startsWith("[")) host = `[${host}]`;
  const lan = `http://${host}:${port}`;
  return { loopback, lan };
}

export type SnippetKind =
  "openai-python" | "openai-js" | "curl" | "claude-code" | "codex";

export function buildClientSnippet(
  kind: SnippetKind,
  opts: { baseURL: string; apiKey: string; model: string },
): string {
  const base = opts.baseURL.replace(/\/+$/, "");
  const key = opts.apiKey || "sk-local";
  const model = opts.model.trim() || "qwen3:8b";
  switch (kind) {
    case "openai-python":
      return `from openai import OpenAI

client = OpenAI(
    base_url="${base}/v1",
    api_key="${key}",
)

resp = client.chat.completions.create(
    model="${model}",
    messages=[{"role": "user", "content": "你好"}],
)
print(resp.choices[0].message.content)`;
    case "openai-js":
      return `import OpenAI from "openai";

const client = new OpenAI({
  baseURL: "${base}/v1",
  apiKey: "${key}",
});

const res = await client.chat.completions.create({
  model: "${model}",
  messages: [{ role: "user", content: "你好" }],
});
console.log(res.choices[0].message.content);`;
    case "curl":
      return `curl ${base}/v1/chat/completions \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{"model":"${model}","messages":[{"role":"user","content":"你好"}]}'`;
    case "claude-code":
      return `# 写入 shell 环境变量后启动 Claude Code（使用 /v1/messages 兼容端点）
export ANTHROPIC_BASE_URL="${base}"
export ANTHROPIC_AUTH_TOKEN="${key}"
export ANTHROPIC_API_KEY="${key}"
export ANTHROPIC_MODEL="${model}"
export ANTHROPIC_SMALL_FAST_MODEL="${model}"
claude`;
    case "codex":
      return `# ~/.codex/config.toml
model_provider = "ollamax-local"
model = "${model}"

[model_providers.ollamax-local]
name = "Ollamax Local API"
base_url = "${base}/v1"
env_key = "OLLAMAX_API_KEY"
wire_api = "chat"

# 然后在 shell 中设置环境变量：
export OLLAMAX_API_KEY="${key}"`;
  }
}
