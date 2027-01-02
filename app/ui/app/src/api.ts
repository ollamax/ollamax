import { t } from "@/i18n";
import {
  ChatResponse,
  ChatsResponse,
  ChatEvent,
  DownloadEvent,
  ErrorEvent,
  InferenceComputeResponse,
  ModelCapabilitiesResponse,
  Model,
  ChatRequest,
  Settings,
  User,
} from "@/gotypes";
import { parseJsonlFromResponse } from "./util/jsonl-parsing";
import { ollamaxClient as ollamax } from "./lib/ollamax-client";
import type { ModelResponse } from "ollama/browser";
import { API_BASE, OLLAMAX_DOT_COM } from "./lib/config";
import type {
  ClaudeDesktopStatus,
  CodexDesktopModelsSettingsResult,
} from "./types/webview";

// Extend Model class with utility methods
declare module "@/gotypes" {
  interface Model {
    isCloud(): boolean;
  }
}

Model.prototype.isCloud = function (): boolean {
  return this.model.endsWith("cloud");
};

// ApiError preserves the HTTP status and response body so callers (and React
// Query error states) can distinguish offline/network failures from 4xx/5xx.
export class ApiError extends Error {
  readonly status: number;
  readonly body?: string;

  constructor(status: number, message: string, body?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.body = body;
  }
}

async function assertOk(
  response: Response,
  fallbackMessage: string,
): Promise<void> {
  if (response.ok) return;
  let body = "";
  try {
    body = (await response.text()).slice(0, 8192);
  } catch {
    // Response body may be unreadable; keep the status as the primary signal.
  }
  throw new ApiError(response.status, fallbackMessage, body);
}

export type CloudStatusSource = "env" | "config" | "both" | "none";
export interface CloudStatusResponse {
  disabled: boolean;
  source: CloudStatusSource;
}

export interface IntegrationStatus {
  id: string;
  name: string;
  description: string;
  installed?: boolean;
  command?: string;
}

export type IntegrationStatuses = IntegrationStatus[];

export async function getIntegrationStatuses(): Promise<IntegrationStatuses> {
  const response = await fetch(`${API_BASE}/api/v1/integrations`);
  if (!response.ok) {
    throw new Error(`${t("获取集成状态失败：")}${response.status}`);
  }
  return response.json();
}

async function getDesktopModelSettings<T>(
  integration: string,
  catalog: boolean,
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch(
    `${API_BASE}/api/v1/integrations/${integration}/models?catalog=${catalog}`,
    { signal },
  );
  if (!response.ok) {
    throw new Error(
      `${t("获取 ")}${integration}${t(" 模型设置失败：")}${response.status}`,
    );
  }
  return response.json();
}

export function getClaudeDesktopModelsSettings(
  catalog: boolean,
  signal?: AbortSignal,
) {
  return getDesktopModelSettings<ClaudeDesktopStatus>(
    "claude-desktop",
    catalog,
    signal,
  );
}

export function getCodexDesktopModelsSettings(
  catalog: boolean,
  signal?: AbortSignal,
) {
  return getDesktopModelSettings<CodexDesktopModelsSettingsResult>(
    "chatgpt",
    catalog,
    signal,
  );
}

// Helper function to convert Uint8Array to base64
function uint8ArrayToBase64(uint8Array: Uint8Array): string {
  const chunkSize = 0x8000; // 32KB chunks to avoid stack overflow
  let binary = "";

  for (let i = 0; i < uint8Array.length; i += chunkSize) {
    const chunk = uint8Array.subarray(i, i + chunkSize);
    binary += String.fromCharCode(...chunk);
  }

  return btoa(binary);
}

export async function fetchUser(): Promise<User | null> {
  const response = await fetch(`${API_BASE}/api/me`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
    },
  });

  if (response.ok) {
    const userData: User = await response.json();

    if (userData.avatarurl && !userData.avatarurl.startsWith("http")) {
      userData.avatarurl = `${OLLAMAX_DOT_COM}${userData.avatarurl}`;
    }

    return userData;
  }

  if (response.status === 401 || response.status === 403) {
    return null;
  }

  throw new Error(`${t("获取用户失败：")}${response.status}`);
}

export async function fetchConnectUrl(): Promise<string> {
  const response = await fetch(`${API_BASE}/api/me`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
    },
  });

  if (response.status === 401) {
    const data = await response.json();
    if (data.signin_url) {
      const connectUrl = new URL(data.signin_url);
      connectUrl.searchParams.set("launch", "true");
      return connectUrl.toString();
    }
  }

  throw new Error(t("获取连接链接失败"));
}

export async function disconnectUser(): Promise<void> {
  const response = await fetch(`${API_BASE}/api/signout`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
    },
  });

  if (!response.ok) {
    throw new Error(t("断开用户连接失败"));
  }
}

export async function getChats(): Promise<ChatsResponse> {
  const response = await fetch(`${API_BASE}/api/v1/chats`);
  await assertOk(response, t("获取对话列表失败"));
  const data = await response.json();
  return new ChatsResponse(data);
}

export async function getChat(chatId: string): Promise<ChatResponse> {
  const response = await fetch(`${API_BASE}/api/v1/chat/${chatId}`);
  await assertOk(response, t("获取对话失败"));
  const data = await response.json();
  return new ChatResponse(data);
}

export async function getModels(query?: string): Promise<Model[]> {
  try {
    const { models: modelsResponse } = await ollamax.list();

    let models: Model[] = modelsResponse
      .filter((m: ModelResponse) => {
        const families = m.details?.families;

        if (!families || families.length === 0) {
          return true;
        }

        const isBertOnly = families.every((family: string) =>
          family.toLowerCase().includes("bert"),
        );

        return !isBertOnly;
      })
      .map((m: ModelResponse) => {
        // Remove the latest tag from the returned model
        const modelName = m.name.replace(/:latest$/, "");

        return new Model({
          model: modelName,
          digest: m.digest,
          modified_at: m.modified_at ? new Date(m.modified_at) : undefined,
        });
      });

    // Filter by query if provided
    if (query) {
      const normalizedQuery = query.toLowerCase().trim();

      const filteredModels = models.filter((m: Model) => {
        return m.model.toLowerCase().startsWith(normalizedQuery);
      });

      let exactMatch = false;
      for (const m of filteredModels) {
        if (m.model.toLowerCase() === normalizedQuery) {
          exactMatch = true;
          break;
        }
      }

      // Add query if it's in the registry and not already in the list
      if (!exactMatch) {
        const result = await getModelUpstreamInfo(new Model({ model: query }));
        const existsUpstream = result.exists;
        if (existsUpstream) {
          filteredModels.push(new Model({ model: query }));
        }
      }

      models = filteredModels;
    }

    return models;
  } catch (err) {
    throw new Error(`${t("获取模型失败：")}${err}`);
  }
}

export async function getClaudeDesktopAvailableModels(
  includeCloudModels = false,
): Promise<Model[]> {
  try {
    const [localResult, cloudResult] = await Promise.all([
      ollamax.list(),
      includeCloudModels
        ? fetch(`${API_BASE}/api/v1/models/cloud`)
            .then(async (response) => {
              if (!response.ok) {
                throw new Error(`cloud model list returned ${response.status}`);
              }
              return (await response.json()) as { models?: ModelResponse[] };
            })
            .catch((error) => {
              console.warn("Failed to fetch cloud models:", error);
              return { models: [] };
            })
        : Promise.resolve({ models: [] as ModelResponse[] }),
    ]);

    const localModels = localResult.models.filter((model: ModelResponse) => {
      const response = model as ModelResponse & {
        remote_model?: string;
        remote_host?: string;
      };
      const name = model.name.replace(/:latest$/, "");
      return (
        !response.remote_model &&
        !response.remote_host &&
        !name.endsWith("cloud")
      );
    });
    const cloudModels = (cloudResult.models ?? []).map((model) => {
      const name = model.name.replace(/:latest$/, "");
      const tag = name.slice(name.lastIndexOf(":") + 1).toLowerCase();
      const explicitCloud =
        name.endsWith(":cloud") ||
        (name.includes(":") && tag.endsWith("-cloud"));
      return {
        ...model,
        name: explicitCloud ? name : `${name}:cloud`,
      };
    });

    const seen = new Set<string>();
    return [...localModels, ...cloudModels]
      .filter((model: ModelResponse) => {
        const base = model.name.replace(/:latest$/, "").replace(/:cloud$/, "");
        if (!base || seen.has(base)) return false;

        const families = model.details?.families;
        const supported =
          !families ||
          families.length === 0 ||
          !families.every((family: string) =>
            family.toLowerCase().includes("bert"),
          );
        if (supported) seen.add(base);
        return supported;
      })
      .map(
        (model: ModelResponse) =>
          new Model({
            model: model.name.replace(/:latest$/, ""),
            digest: model.digest,
            modified_at: model.modified_at
              ? new Date(model.modified_at)
              : undefined,
          }),
      );
  } catch (err) {
    throw new Error(`${t("获取 Ollamax 模型失败：")}${err}`);
  }
}

export async function getModelCapabilities(
  modelName: string,
): Promise<ModelCapabilitiesResponse> {
  try {
    const showResponse = await ollamax.show({ model: modelName });

    return new ModelCapabilitiesResponse({
      capabilities: Array.isArray(showResponse.capabilities)
        ? showResponse.capabilities
        : [],
    });
  } catch (error) {
    // Model might not be downloaded yet, return empty capabilities
    console.error(`Failed to get capabilities for ${modelName}:`, error);
    return new ModelCapabilitiesResponse({ capabilities: [] });
  }
}

export type ChatEventUnion = ChatEvent | DownloadEvent | ErrorEvent;

export async function* sendMessage(
  chatId: string,
  message: string,
  model: Model,
  attachments?: Array<{ filename: string; data: Uint8Array }>,
  signal?: AbortSignal,
  index?: number,
  webSearch?: boolean,
  fileTools?: boolean,
  forceUpdate?: boolean,
  think?: boolean | string,
): AsyncGenerator<ChatEventUnion> {
  // Convert Uint8Array to base64 for JSON serialization
  const serializedAttachments = attachments?.map((att) => ({
    filename: att.filename,
    data: uint8ArrayToBase64(att.data),
  }));

  // Send think parameter when it's explicitly set (true, false, or a non-empty string).
  const shouldSendThink =
    think !== undefined &&
    (typeof think === "boolean" || (typeof think === "string" && think !== ""));

  const response = await fetch(`${API_BASE}/api/v1/chat/${chatId}`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify(
      new ChatRequest({
        model: model.model,
        prompt: message,
        ...(index !== undefined ? { index } : {}),
        ...(serializedAttachments !== undefined
          ? { attachments: serializedAttachments }
          : {}),
        // Always send web_search as a boolean value (default to false)
        web_search: webSearch ?? false,
        file_tools: fileTools ?? false,
        ...(forceUpdate !== undefined ? { forceUpdate } : {}),
        ...(shouldSendThink ? { think } : {}),
      }),
    ),
    signal,
  });

  await assertOk(response, t("发送消息失败"));
  const events = parseJsonlFromResponse<
    ChatEventUnion | { eventName?: undefined; error?: unknown }
  >(response);
  let terminalEventReceived = false;
  try {
    for await (const event of events) {
      if (!event.eventName && typeof event.error === "string") {
        if (terminalEventReceived) continue;
        terminalEventReceived = true;
        yield new ErrorEvent({ eventName: "error", error: event.error });
        continue;
      }

      terminalEventReceived ||=
        event.eventName === "done" || event.eventName === "error";
      switch (event.eventName) {
        case "download":
          yield new DownloadEvent(event);
          break;
        case "error":
          yield new ErrorEvent(event);
          break;
        default:
          yield new ChatEvent(event);
          break;
      }
    }
  } catch (error) {
    if (terminalEventReceived || signal?.aborted) return;
    console.error("chat stream failed", error);
  }

  if (!terminalEventReceived && !signal?.aborted) {
    yield new ErrorEvent({
      eventName: "error",
      error: t("请求已中断。"),
    });
  }
}

export async function getSettings(): Promise<{
  settings: Settings;
  effectiveModelsDir?: string;
  legacyModelsDir?: string;
  modelsDirMismatch?: boolean;
}> {
  const response = await fetch(`${API_BASE}/api/v1/settings`);
  await assertOk(response, t("获取设置失败"));
  const data = await response.json();
  return {
    settings: new Settings(data.settings),
    effectiveModelsDir: data.effectiveModelsDir,
    legacyModelsDir: data.legacyModelsDir,
    modelsDirMismatch: data.modelsDirMismatch,
  };
}

export async function updateSettings(settings: Settings): Promise<{
  settings: Settings;
  effectiveModelsDir?: string;
  legacyModelsDir?: string;
  modelsDirMismatch?: boolean;
}> {
  const response = await fetch(`${API_BASE}/api/v1/settings`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify(settings),
  });
  if (!response.ok) {
    const error = await response.text();
    throw new Error(error || t("更新设置失败"));
  }
  const data = await response.json();
  return {
    settings: new Settings(data.settings),
    effectiveModelsDir: data.effectiveModelsDir,
    legacyModelsDir: data.legacyModelsDir,
    modelsDirMismatch: data.modelsDirMismatch,
  };
}

export async function updateCloudSetting(
  enabled: boolean,
): Promise<CloudStatusResponse> {
  const response = await fetch(`${API_BASE}/api/v1/cloud`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify({ enabled }),
  });
  if (!response.ok) {
    const error = await response.text();
    throw new Error(error || t("更新云设置失败"));
  }

  const data = await response.json();
  return {
    disabled: Boolean(data.disabled),
    source: (data.source as CloudStatusSource) || "none",
  };
}

export async function renameChat(chatId: string, title: string): Promise<void> {
  const response = await fetch(`${API_BASE}/api/v1/chat/${chatId}/rename`, {
    method: "PUT",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify({ title: title.trim() }),
  });
  if (!response.ok) {
    const error = await response.text();
    throw new Error(error || t("重命名对话失败"));
  }
}

export async function deleteChat(chatId: string): Promise<void> {
  const response = await fetch(`${API_BASE}/api/v1/chat/${chatId}`, {
    method: "DELETE",
  });
  if (!response.ok) {
    const error = await response.text();
    throw new Error(error || t("删除对话失败"));
  }
}

// Get upstream information for model staleness checking
export async function getModelUpstreamInfo(
  model: Model,
): Promise<{ stale: boolean; exists: boolean; error?: string }> {
  try {
    const response = await fetch(`${API_BASE}/api/v1/model/upstream`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
      },
      body: JSON.stringify({
        model: model.model,
      }),
    });

    if (!response.ok) {
      console.warn(
        `Failed to check upstream for ${model.model}: ${response.status}`,
      );
      return { stale: false, exists: false };
    }

    const data = await response.json();

    if (data.error) {
      console.warn(`Upstream check: ${data.error}`);
      return { stale: false, exists: false, error: data.error };
    }

    return { stale: !!data.stale, exists: true };
  } catch (error) {
    console.warn(`Error checking model staleness:`, error);
    return { stale: false, exists: false };
  }
}

export async function* pullModel(
  modelName: string,
  signal?: AbortSignal,
): AsyncGenerator<{
  status: string;
  digest?: string;
  total?: number;
  completed?: number;
  done?: boolean;
}> {
  const response = await fetch(`${API_BASE}/api/v1/models/pull`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify({ name: modelName }),
    signal,
  });

  if (!response.ok) {
    throw new Error(`${t("拉取模型失败：")}${response.statusText}`);
  }

  for await (const event of parseJsonlFromResponse<{
    status: string;
    digest?: string;
    total?: number;
    completed?: number;
    done?: boolean;
  }>(response)) {
    yield event;
  }
}

export interface ModelRecommendation {
  model: string;
  description: string;
  context_length?: number;
  max_output_tokens?: number;
  vram_bytes?: number;
}

export interface ModelRecommendationsResponse {
  recommendations: ModelRecommendation[];
}

export async function getModelRecommendations(): Promise<
  ModelRecommendation[]
> {
  const response = await fetch(
    `${API_BASE}/api/experimental/model-recommendations`,
  );
  if (!response.ok) {
    throw new Error(`${t("获取模型推荐失败：")}${response.statusText}`);
  }
  const data: ModelRecommendationsResponse = await response.json();
  return data.recommendations || [];
}

export async function getInferenceCompute(): Promise<InferenceComputeResponse> {
  const response = await fetch(`${API_BASE}/api/v1/inference-compute`);
  if (!response.ok) {
    throw new Error(`${t("获取推理算力失败：")}${response.statusText}`);
  }

  const data = await response.json();
  return new InferenceComputeResponse(data);
}

export async function fetchHealth(): Promise<boolean> {
  try {
    // Use the /api/version endpoint as a health check
    const response = await fetch(`${API_BASE}/api/version`, {
      method: "GET",
      headers: {
        "Content-Type": "application/json",
      },
    });

    if (response.ok) {
      const data = await response.json();
      // If we get a version back, the server is healthy
      return !!data.version;
    }

    return false;
  } catch (error) {
    console.error("Error checking health:", error);
    return false;
  }
}

export async function getCloudStatus(): Promise<CloudStatusResponse | null> {
  const response = await fetch(`${API_BASE}/api/v1/cloud`);
  if (!response.ok) {
    throw new Error(`${t("获取云状态失败：")}${response.status}`);
  }

  const data = await response.json();
  return {
    disabled: Boolean(data.disabled),
    source: (data.source as CloudStatusSource) || "none",
  };
}

export interface EnginePlugin {
  id: string;
  name: string;
  version?: string;
  backend?: string;
  binary?: string;
  source?: string;
  enabled: boolean | null;
  builtin: boolean;
  location: string;
  exe: string;
  status?: string;
  error?: string;
  failures?: number;
  last_error?: string;
  auto_disabled?: boolean;
}

export interface EngineList {
  engines: EnginePlugin[];
  bundledVersion: string;
  bundledExe: string;
}

export async function getEnginePlugins(): Promise<EngineList> {
  const response = await fetch(`${API_BASE}/api/v1/plugins/engines`);
  if (!response.ok) {
    throw new Error(t("获取引擎列表失败"));
  }
  return (await response.json()) as EngineList;
}

export async function installEnginePlugin(file: File): Promise<EnginePlugin> {
  const body = new FormData();
  body.append("zip", file);
  const response = await fetch(`${API_BASE}/api/v1/plugins/engines`, {
    method: "POST",
    body,
  });
  if (!response.ok) {
    let detail = "";
    try {
      detail = (await response.json()).error ?? "";
    } catch {
      // ignore
    }
    throw new Error(`${t("安装引擎失败：")}${detail || response.statusText}`);
  }
  return (await response.json()) as EnginePlugin;
}

export async function removeEnginePlugin(id: string): Promise<void> {
  const response = await fetch(
    `${API_BASE}/api/v1/plugins/engines/${encodeURIComponent(id)}`,
    { method: "DELETE" },
  );
  if (!response.ok) {
    throw new Error(t("删除引擎失败"));
  }
}

export async function setEnginePluginEnabled(
  id: string,
  enabled: boolean,
): Promise<void> {
  const response = await fetch(
    `${API_BASE}/api/v1/plugins/engines/${encodeURIComponent(id)}/enable`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ enabled }),
    },
  );
  if (!response.ok) {
    throw new Error(t("更新引擎失败"));
  }
}

export async function refreshEnginePlugins(): Promise<void> {
  const response = await fetch(`${API_BASE}/api/v1/plugins/engines/refresh`, {
    method: "POST",
  });
  if (!response.ok) {
    throw new Error(t("刷新引擎失败"));
  }
}

export async function resetEnginePlugin(id: string): Promise<void> {
  const response = await fetch(
    `${API_BASE}/api/v1/plugins/engines/${encodeURIComponent(id)}/reset`,
    { method: "POST" },
  );
  if (!response.ok) {
    throw new Error(t("重置引擎失败"));
  }
}

export interface StoreModel {
  id: string;
  name: string;
  description: string;
  avatar: string;
  downloads: number;
  stars: number;
  storageSize: number;
  tasks: string[];
  libraries: string[];
  tags: string[];
  hasGGUF: boolean;
}

export interface StoreFile {
  path: string;
  name: string;
  size: number;
  sha256: string;
}

export interface StoreVariant {
  quant: string;
  files: StoreFile[];
  totalSize: number;
}

export interface StoreJob {
  id: string;
  repo: string;
  files: string[];
  model: string;
  status: string;
  error: string;
  downloaded: number;
  total: number;
  speed?: number;
  connections?: number;
  sha256Verified?: boolean;
  path: string;
}

export async function searchStore(
  query: string,
  page = 1,
  owner = "",
): Promise<{ models: StoreModel[]; total: number }> {
  const params = new URLSearchParams({ q: query, page: String(page) });
  if (owner) params.set("owner", owner);
  const response = await fetch(`${API_BASE}/api/v1/store/search?${params}`);
  if (!response.ok) {
    throw new Error(t("搜索模型商店失败"));
  }
  return (await response.json()) as {
    models: StoreModel[];
    total: number;
  };
}

export async function getStoreFiles(
  repo: string,
): Promise<{ variants: StoreVariant[] }> {
  const response = await fetch(
    `${API_BASE}/api/v1/store/files/${repo
      .split("/")
      .map(encodeURIComponent)
      .join("/")}`,
  );
  if (!response.ok) {
    throw new Error(t("获取模型文件失败"));
  }
  return (await response.json()) as { variants: StoreVariant[] };
}

export async function startStoreDownload(target: {
  repo: string;
  files: string[];
  quant: string;
  total: number;
}): Promise<StoreJob> {
  const response = await fetch(`${API_BASE}/api/v1/store/download`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(target),
  });
  if (!response.ok) {
    throw new Error(t("开始下载失败"));
  }
  return (await response.json()) as StoreJob;
}

export async function getStoreJob(id: string): Promise<StoreJob> {
  const response = await fetch(
    `${API_BASE}/api/v1/store/jobs/${encodeURIComponent(id)}`,
  );
  if (!response.ok) {
    throw new Error(t("查询下载进度失败"));
  }
  return (await response.json()) as StoreJob;
}

export async function pauseStoreJob(id: string): Promise<StoreJob> {
  const response = await fetch(
    `${API_BASE}/api/v1/store/jobs/${encodeURIComponent(id)}/pause`,
    { method: "POST" },
  );
  await assertOk(response, t("暂停下载失败"));
  return (await response.json()) as StoreJob;
}

// ---------------------------------------------------------------------------
// Plugin marketplace + installed plugin runtime (beta3 plugin system)
// ---------------------------------------------------------------------------

export type PluginLocalizedText = string | Record<string, string>;

export function localizedText(
  value: PluginLocalizedText | undefined,
  lang: string,
): string {
  if (!value) return "";
  if (typeof value === "string") return value;
  return value[lang] || value.en || Object.values(value)[0] || "";
}

export interface PluginMarketSource {
  type: string;
  url?: string;
  sha256?: string;
  signature?: string;
}

export interface PluginMarketVersion {
  version: string;
  publishTimestamp: number;
  source: PluginMarketSource;
  engines?: { ollamax?: string };
}

export interface PluginMarketPlugin {
  name: string;
  title?: PluginLocalizedText;
  description?: PluginLocalizedText;
  icon?: string;
  author?: string;
  homepage?: string;
  versions: PluginMarketVersion[];
}

export interface PluginCatalog {
  source: string;
  fetchedAt: number;
  stale?: boolean;
  index: {
    format: number;
    title: PluginLocalizedText;
    description?: PluginLocalizedText;
    plugins: PluginMarketPlugin[];
  };
}

export interface PluginContributionPage {
  id: string;
  title: PluginLocalizedText;
  icon?: string;
  entry: string;
}

export interface PluginContributionStyle {
  id?: string;
  path: string;
}

export interface PluginContributionSettings {
  id: string;
  title: PluginLocalizedText;
  description?: PluginLocalizedText;
  entry: string;
}

export interface PluginManifest {
  id: string;
  name: string;
  version: string;
  description?: string;
  capabilities: string[];
  permissions?: string[];
  entry: string;
  engines: { ollamax: string };
  license?: string;
  homepage?: string;
  author?: string;
  contributes?: {
    ui?: {
      pages?: PluginContributionPage[];
      styles?: PluginContributionStyle[];
    };
    settings?: PluginContributionSettings[];
  };
}

export interface InstalledPlugin {
  id: string;
  name: string;
  version: string;
  enabled: boolean;
  capabilities: string[];
  permissions: string[];
  installedAt: number;
  settings?: Record<string, unknown>;
  manifest?: PluginManifest;
  error?: string;
}

export interface RuntimePlugin {
  id: string;
  name: string;
  version: string;
  manifest: PluginManifest;
  settings?: Record<string, unknown>;
  assetBase: string;
}

async function pluginErrorMessage(response: Response): Promise<string> {
  let body = "";
  try {
    body = (await response.text()).slice(0, 8192);
  } catch {
    // ignore unreadable body
  }
  try {
    const parsed = JSON.parse(body) as { error?: string };
    if (parsed && typeof parsed.error === "string" && parsed.error) {
      return parsed.error;
    }
  } catch {
    // not JSON
  }
  return body.trim() || `HTTP ${response.status}`;
}

async function pluginRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`${API_BASE}${path}`, init);
  if (!response.ok) {
    throw new Error(await pluginErrorMessage(response));
  }
  return (await response.json()) as T;
}

function pluginJSONInit(method: string, body: unknown): RequestInit {
  return {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  };
}

export function getPluginCatalog(refresh = false): Promise<PluginCatalog> {
  return pluginRequest<PluginCatalog>(
    `/api/v1/plugin-market/catalog${refresh ? "?refresh=1" : ""}`,
  );
}

export async function getInstalledPlugins(): Promise<InstalledPlugin[]> {
  const res = await pluginRequest<{ plugins: InstalledPlugin[] }>(
    "/api/v1/plugin-market/installed",
  );
  return res.plugins ?? [];
}

export function installPlugin(
  id: string,
  version?: string,
): Promise<InstalledPlugin> {
  return pluginRequest<InstalledPlugin>(
    "/api/v1/plugin-market/install",
    pluginJSONInit("POST", { id, version: version ?? "" }),
  );
}

export function uninstallPlugin(id: string): Promise<{ ok: boolean }> {
  return pluginRequest<{ ok: boolean }>(
    "/api/v1/plugin-market/uninstall",
    pluginJSONInit("POST", { id }),
  );
}

export function setPluginEnabled(
  id: string,
  enabled: boolean,
): Promise<{ id: string; enabled: boolean }> {
  return pluginRequest<{ id: string; enabled: boolean }>(
    "/api/v1/plugin-market/enable",
    pluginJSONInit("POST", { id, enabled }),
  );
}

export async function getPluginSettings(
  id: string,
): Promise<Record<string, unknown>> {
  const res = await pluginRequest<{
    id: string;
    settings: Record<string, unknown>;
  }>(`/api/v1/plugin-market/settings?id=${encodeURIComponent(id)}`);
  return res.settings ?? {};
}

export async function savePluginSettings(
  id: string,
  values: Record<string, unknown>,
): Promise<Record<string, unknown>> {
  const res = await pluginRequest<{
    id: string;
    settings: Record<string, unknown>;
  }>("/api/v1/plugin-market/settings", pluginJSONInit("PUT", { id, values }));
  return res.settings ?? {};
}

export async function getPluginRuntime(): Promise<RuntimePlugin[]> {
  const res = await pluginRequest<{ plugins: RuntimePlugin[] }>(
    "/api/v1/plugin-market/runtime",
  );
  return res.plugins ?? [];
}

// ---------------------------------------------------------------------------
// HF mirror resolution + multi-thread downloads
// ---------------------------------------------------------------------------

export type HFMirror = { id: string; name: string; baseUrl: string };

export type HFMirrorCheck = {
  mirror: HFMirror;
  repoUrl: string;
  ok: boolean;
  statusCode?: number;
  latencyMs: number;
  speedBps?: number;
  sampleFile?: string;
  fileCount?: number;
  totalSize?: number;
  resolvedUrl?: string;
  error?: string;
};

export type HFRepoRef = {
  owner: string;
  name: string;
  revision?: string;
  subpath?: string;
};

export type HFResolution = {
  input: string;
  repo: HFRepoRef;
  suggested?: HFMirrorCheck;
  mirrors: HFMirrorCheck[];
  message?: string;
};

export type HFRepoFile = {
  path: string;
  size: number;
  sha256?: string;
  lfs?: boolean;
};

export type HFFilesResponse = {
  repo: string;
  revision: string;
  repoUrl: string;
  mirror: HFMirror;
  files: HFRepoFile[];
  totalSize: number;
  ggufFiles: string[];
  sourceLink: string;
};

export type HFFileProgress = {
  path: string;
  size: number;
  downloaded: number;
  status: string;
  error?: string;
};

export type HFJob = {
  id: string;
  repo: string;
  revision: string;
  mirrorId: string;
  mirrorName: string;
  mirrorBaseUrl: string;
  mirrorNames?: string[];
  repoUrl: string;
  status: "downloading" | "paused" | "done" | "error";
  error?: string;
  files: HFFileProgress[];
  downloaded: number;
  total: number;
  speed: number;
  destDir: string;
  connections: number;
  startedAt: string;
  finishedAt?: string;
};

export function resolveHFMirror(url: string): Promise<HFResolution> {
  return pluginRequest<HFResolution>(
    "/api/v1/hf/resolve",
    pluginJSONInit("POST", { url }),
  );
}

export function listHFFiles(
  url: string,
  mirror = "",
): Promise<HFFilesResponse> {
  return pluginRequest<HFFilesResponse>(
    "/api/v1/hf/files",
    pluginJSONInit("POST", { url, mirror }),
  );
}

export function startHFDownload(args: {
  url: string;
  mirror?: string;
  files: string[];
  connections?: number;
  destDir?: string;
}): Promise<HFJob> {
  return pluginRequest<HFJob>(
    "/api/v1/hf/downloads",
    pluginJSONInit("POST", args),
  );
}

export function getHFDownload(id: string): Promise<HFJob> {
  return pluginRequest<HFJob>(`/api/v1/hf/downloads/${encodeURIComponent(id)}`);
}

export async function listHFDownloads(): Promise<HFJob[]> {
  const res = await pluginRequest<{ jobs: HFJob[] }>("/api/v1/hf/downloads");
  return res.jobs ?? [];
}

export function pauseHFDownload(id: string): Promise<HFJob> {
  return pluginRequest<HFJob>(
    `/api/v1/hf/downloads/${encodeURIComponent(id)}/pause`,
    { method: "POST" },
  );
}

export function resumeHFDownload(id: string): Promise<HFJob> {
  return pluginRequest<HFJob>(
    `/api/v1/hf/downloads/${encodeURIComponent(id)}/resume`,
    { method: "POST" },
  );
}

export async function importHFDownload(
  jobId: string,
  args: {
    path: string;
    author: string;
    name: string;
    tag: string;
    license?: string;
    replace?: boolean;
  },
): Promise<{
  model: string;
  digest?: string;
  size?: number;
  replaced?: string[];
}> {
  const response = await fetch(
    `${API_BASE}/api/v1/hf/downloads/${encodeURIComponent(jobId)}/import`,
    pluginJSONInit("POST", args),
  );
  let body = "";
  try {
    body = await response.text();
  } catch {
    // ignore unreadable body
  }
  let payload: unknown = null;
  try {
    payload = JSON.parse(body);
  } catch {
    // not JSON
  }
  if (response.ok && payload) {
    return payload as {
      model: string;
      digest?: string;
      size?: number;
      replaced?: string[];
    };
  }
  const errObj = payload as {
    error?: string;
    model?: string;
    existing?: string[];
  } | null;
  if (response.status === 409 && errObj?.error === "model_exists") {
    // Lazy import avoids a runtime cycle with api -> ggufImport -> i18n? none,
    // but keep the dependency local to the conflict path.
    const { GGUFModelExistsError } = await import("./lib/ggufImport");
    throw new GGUFModelExistsError(errObj.model ?? "", errObj.existing ?? []);
  }
  throw new Error(errObj?.error || body.trim() || `HTTP ${response.status}`);
}

// ---------------------------------------------------------------------------
// GGUF conversion (Unsloth pipeline + built-in llama.cpp tools)
// ---------------------------------------------------------------------------

export type ConverterEngineStatus = {
  id: string;
  name: string;
  available: boolean;
  version?: string;
  detail: string;
  python?: string;
};

export type ConverterPythonInfo = {
  path: string;
  version?: string;
  unslothVersion?: string;
  hasUnsloth: boolean;
  hasTorch: boolean;
};

export type ConverterEnvironment = {
  engines: ConverterEngineStatus[];
  recommended: string;
  converterDir: string;
  converterReady: boolean;
  quantizer: string;
  quantizerReady: boolean;
  pythons: ConverterPythonInfo[];
  quantizations: string[];
  platform: string;
};

export type ConverterInspect = {
  path: string;
  isDir: boolean;
  isGGUF: boolean;
  looksLikeHF: boolean;
  modelName: string;
  architecture?: string;
  modelType?: string;
  dtype?: string;
  format?: string;
  totalBytes: number;
  fileCount: number;
  shardCount?: number;
};

export type ConverterOutputFile = { path: string; size: number };

export type ConverterJob = {
  id: string;
  engine: string;
  input: string;
  outputDir: string;
  quant: string;
  modelName: string;
  status: "running" | "done" | "error" | "canceled";
  phase: string;
  progress: number;
  error?: string;
  logs: string[];
  outputs?: ConverterOutputFile[];
  startedAt: string;
  finishedAt?: string;
  elapsedSeconds: number;
  keepBase?: boolean;
};

export function getConverterStatus(
  refresh = false,
): Promise<ConverterEnvironment> {
  return pluginRequest<ConverterEnvironment>(
    `/api/v1/converter/status${refresh ? "?refresh=1" : ""}`,
  );
}

export function inspectConverterInput(
  input: string,
): Promise<ConverterInspect> {
  return pluginRequest<ConverterInspect>(
    "/api/v1/converter/inspect",
    pluginJSONInit("POST", { input }),
  );
}

export function startConverterJob(args: {
  engine: string;
  input: string;
  quant: string;
  modelName?: string;
  outputDir?: string;
  keepBase?: boolean;
}): Promise<ConverterJob> {
  return pluginRequest<ConverterJob>(
    "/api/v1/converter/jobs",
    pluginJSONInit("POST", args),
  );
}

export function getConverterJob(id: string): Promise<ConverterJob> {
  return pluginRequest<ConverterJob>(
    `/api/v1/converter/jobs/${encodeURIComponent(id)}`,
  );
}

export function cancelConverterJob(id: string): Promise<ConverterJob> {
  return pluginRequest<ConverterJob>(
    `/api/v1/converter/jobs/${encodeURIComponent(id)}/cancel`,
    { method: "POST" },
  );
}

async function importLocalResponse(response: Response): Promise<{
  model: string;
  digest?: string;
  size?: number;
  replaced?: string[];
}> {
  let body = "";
  try {
    body = await response.text();
  } catch {
    // ignore unreadable body
  }
  let payload: unknown = null;
  try {
    payload = JSON.parse(body);
  } catch {
    // not JSON
  }
  if (response.ok && payload) {
    return payload as {
      model: string;
      digest?: string;
      size?: number;
      replaced?: string[];
    };
  }
  const errObj = payload as {
    error?: string;
    model?: string;
    existing?: string[];
  } | null;
  if (response.status === 409 && errObj?.error === "model_exists") {
    const { GGUFModelExistsError } = await import("./lib/ggufImport");
    throw new GGUFModelExistsError(errObj.model ?? "", errObj.existing ?? []);
  }
  throw new Error(errObj?.error || body.trim() || `HTTP ${response.status}`);
}

export async function importLocalGGUF(args: {
  path: string;
  author: string;
  name: string;
  tag: string;
  license?: string;
  replace?: boolean;
}): Promise<{
  model: string;
  digest?: string;
  size?: number;
  replaced?: string[];
}> {
  const response = await fetch(
    `${API_BASE}/api/v1/models/import-local`,
    pluginJSONInit("POST", args),
  );
  return importLocalResponse(response);
}

// ---------------------------------------------------------------------------
// Acceleration engine packs (official llama.cpp Vulkan / CUDA / CPU builds)
// ---------------------------------------------------------------------------

export type EnginePackSpec = {
  id: string;
  name: string;
  backend: string;
  description: string;
  vendors?: string[];
  recommended?: boolean;
  asset: string;
  size: number;
  sha256: string;
  runtimeAsset?: string;
  runtimeSize?: number;
  runtimeSha256?: string;
  engineId: string;
  installed: boolean;
  installedEngine?: EnginePlugin;
};

export type EnginePackJob = {
  id: string;
  packId: string;
  engineId: string;
  status: "downloading" | "installing" | "done" | "error" | "canceled";
  phase: string;
  downloaded: number;
  total: number;
  speed: number;
  source?: string;
  error?: string;
  engine?: EnginePlugin;
  startedAt: string;
  finishedAt?: string;
};

export type EnginePacksResponse = {
  release: string;
  packs: EnginePackSpec[];
  jobs: EnginePackJob[];
};

export function getEnginePacks(): Promise<EnginePacksResponse> {
  return pluginRequest<EnginePacksResponse>("/api/v1/plugins/engine-packs");
}

export function installEnginePack(id: string): Promise<EnginePackJob> {
  return pluginRequest<EnginePackJob>(
    `/api/v1/plugins/engine-packs/${encodeURIComponent(id)}/install`,
    { method: "POST" },
  );
}

export function getEnginePackJob(jobId: string): Promise<EnginePackJob> {
  return pluginRequest<EnginePackJob>(
    `/api/v1/plugins/engine-packs/jobs/${encodeURIComponent(jobId)}`,
  );
}

export function cancelEnginePackJob(jobId: string): Promise<EnginePackJob> {
  return pluginRequest<EnginePackJob>(
    `/api/v1/plugins/engine-packs/jobs/${encodeURIComponent(jobId)}/cancel`,
    { method: "POST" },
  );
}

// User-configurable file locations (HF downloads, GGUF conversion output)
export type PathsView = {
  hfDownloadsDir: string;
  defaultHFDownloadsDir: string;
  converterOutputDir: string;
  defaultConverterOutputDir: string;
  effectiveModelsDir: string;
  settingsModelsDir: string;
  modelsDirMismatch: boolean;
};

export function getPaths(): Promise<PathsView> {
  return pluginRequest<PathsView>("/api/v1/paths");
}

export function savePaths(args: {
  hfDownloadsDir?: string;
  converterOutputDir?: string;
}): Promise<PathsView> {
  return pluginRequest<PathsView>(
    "/api/v1/paths",
    pluginJSONInit("POST", args),
  );
}

// Migrate the model store to the directory chosen in Settings.
export function migrateModels(args: {
  from: string;
  to: string;
  deleteSource: boolean;
}): Promise<{
  from: string;
  to: string;
  files: number;
  bytes: number;
  deletedSource: boolean;
}> {
  return pluginRequest("/api/v1/models/migrate", pluginJSONInit("POST", args));
}

// --- Built-in CLI console (run ollamax CLI commands inside GUI) ---

export interface CLIStatus {
  available: boolean;
  executable?: string;
  error?: string;
}

export interface CLIRun {
  id: string;
  command: string;
  args: string[];
  status: "running" | "done" | "error" | "canceled";
  exitCode: number | null;
  output: string;
  truncated: boolean;
  startedAt: string;
  finishedAt?: string;
}

export function getCLIStatus(): Promise<CLIStatus> {
  return fetch(`${API_BASE}/api/v1/cli/status`).then(async (r) => {
    if (!r.ok) throw new Error(`HTTP ${r.status}`);
    return r.json();
  });
}

export function startCLIRun(command: string): Promise<CLIRun> {
  return fetch(`${API_BASE}/api/v1/cli/exec`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ command }),
  }).then(async (r) => {
    const data = await r.json().catch(() => ({}));
    if (!r.ok) {
      throw new Error(data.error || `HTTP ${r.status}`);
    }
    return data;
  });
}

export function getCLIRun(id: string): Promise<CLIRun> {
  return fetch(`${API_BASE}/api/v1/cli/exec/${encodeURIComponent(id)}`).then(
    async (r) => {
      const data = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(data.error || `HTTP ${r.status}`);
      return data;
    },
  );
}

export function cancelCLIRun(id: string): Promise<CLIRun> {
  return fetch(`${API_BASE}/api/v1/cli/exec/${encodeURIComponent(id)}/cancel`, {
    method: "POST",
  }).then(async (r) => {
    if (!r.ok) throw new Error(`HTTP ${r.status}`);
    return r.json();
  });
}

export function openCLITerminal(
  command = "",
): Promise<{ opened: boolean; binary: string; command: string }> {
  return fetch(`${API_BASE}/api/v1/cli/open-terminal`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ command }),
  }).then(async (r) => {
    const data = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(data.error || `HTTP ${r.status}`);
    return data;
  });
}
