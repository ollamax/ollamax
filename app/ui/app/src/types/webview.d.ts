// Type declarations for webview API functions

interface ImageData {
  filename: string;
  path: string;
  dataURL: string; // base64 encoded file data
}

interface MenuItem {
  label: string;
  enabled?: boolean;
  separator?: boolean;
}

interface ClaudeDesktopStatus {
  supported: boolean;
  used: boolean;
  installed: boolean;
  configured?: boolean;
  connected: boolean;
  running: boolean;
  startFailed: boolean;
  portConflict: boolean;
  gatewayPort?: number;
  routedRequests?: number;
  error?: string;
  autoMode?: boolean;
  modelSource?: "user" | "endpoint" | "fallback";
  maxModels?: number;
  models?: ClaudeDesktopModelStatus[];
  mappings?: ClaudeDesktopMappingStatus[];
}

interface ClaudeDesktopMappingStatus {
  routeId: string;
  routeName: string;
  model?: string;
}

interface ClaudeDesktopModelStatus {
  name: string;
  displayName: string;
  description?: string;
  cloud?: boolean;
  selected: boolean;
  autoMode?: boolean;
  availability?: "unknown" | "available" | "unavailable";
  reason?:
    | "cloud_off"
    | "sign_in_required"
    | "upgrade_required"
    | "verification_unavailable"
    | "model_not_installed";
  requiredPlan?: string;
}

interface ClaudeDesktopActionResult {
  status: ClaudeDesktopStatus;
  error?: string;
  mappingsApplied?: boolean;
  restartConfirmationRequired?: boolean;
}

interface CodexDesktopStatus {
  used?: boolean;
  supported: boolean;
  installed: boolean;
  connected: boolean;
  disconnectPending?: boolean;
  running: boolean;
  model?: string;
  models?: string[];
  maxModels?: number;
  requests?: number;
}

interface CodexDesktopActionResult {
  status: CodexDesktopStatus;
  error?: string;
  restartConfirmationRequired?: boolean;
}

interface CodexDesktopModelsSettings {
  supported: boolean;
  installed: boolean;
  connected: boolean;
  running: boolean;
  usesDefaults: boolean;
  selected: string[];
  available: string[];
  models?: CodexDesktopModelStatus[];
  maxModels: number;
}

interface CodexDesktopModelStatus {
  name: string;
  displayName: string;
  description?: string;
  recommended?: boolean;
  selected: boolean;
  availability?: "unknown" | "available" | "unavailable";
  reason?:
    | "cloud_off"
    | "sign_in_required"
    | "upgrade_required"
    | "verification_unavailable"
    | "model_not_installed";
  requiredPlan?: string;
}

interface CodexDesktopModelsSettingsResult {
  settings: CodexDesktopModelsSettings;
  error?: string;
  warning?: string;
  restartConfirmationRequired?: boolean;
}

type ClaudeDesktopInstallResult = "opened" | "cancelled" | "failed";
type CodexDesktopInstallResult = "opened" | "cancelled" | "failed";

interface WebviewAPI {
  selectFile: () => Promise<ImageData | null>;
  selectMultipleFiles: () => Promise<ImageData[] | null>;
  selectModelsDirectory: () => Promise<string | null>;
  selectWorkingDirectory: () => Promise<string | null>;
  selectConvertDirectory: () => Promise<string | null>;
  selectConvertGGUF: () => Promise<string | null>;
}

declare global {
  interface Window {
    webview?: WebviewAPI;
    drag?: () => void;
    doubleClick?: () => void;
    activateOllamax?: () => void;
    getClaudeDesktopConnectionSummary?: () => Promise<ClaudeDesktopStatus>;
    getClaudeDesktopRequestCount?: () => Promise<number>;
    setClaudeDesktopConnected?: (
      enabled: boolean,
      restartConfirmed: boolean,
    ) => Promise<ClaudeDesktopActionResult>;
    prepareClaudeDesktopConnection?: () => Promise<ClaudeDesktopActionResult>;
    openClaudeDesktop?: () => Promise<string>;
    markCodexDesktopIntegrationUsed?: () => Promise<string>;
    getCodexDesktopStatus?: () => Promise<CodexDesktopStatus>;
    getCodexDesktopRequestCount?: () => Promise<number>;
    setCodexDesktopConnected?: (
      enabled: boolean,
      restartConfirmed: boolean,
    ) => Promise<CodexDesktopActionResult>;
    installCodexDesktop?: () => Promise<CodexDesktopInstallResult>;
    applyCodexDesktopModels?: (
      models: string[],
      restartConfirmed: boolean,
    ) => Promise<CodexDesktopModelsSettingsResult>;
    resetCodexDesktopModels?: () => Promise<CodexDesktopModelsSettingsResult>;
    installClaudeDesktop?: () => Promise<ClaudeDesktopInstallResult>;
    applyClaudeDesktopMappings?: (
      mappings: Record<string, string>,
      restartConfirmed: boolean,
    ) => Promise<ClaudeDesktopActionResult>;
    resetClaudeDesktopMappings?: (
      restartConfirmed: boolean,
    ) => Promise<ClaudeDesktopActionResult>;
    setClaudeDesktopAutoMode?: (
      enabled: boolean,
      restartConfirmed: boolean,
    ) => Promise<ClaudeDesktopActionResult>;
    setOnboardingWindow?: (enabled: boolean) => void;
    menu: (items: MenuItem[]) => Promise<string | null>;
    selectFiles?: () => void;
    selectModelsDirectory?: () => void;
    selectWorkingDirectory?: () => void;
    selectConvertDirectory?: () => void;
    selectConvertGGUF?: () => void;
    __selectConvertDirectoryCallback?: ((path: string | null) => void) | null;
    __selectConvertGGUFCallback?: ((path: string | null) => void) | null;
    ready?: () => void;
    resize?: (width: number, height: number) => void;
    setContextMenuItems?: (items: MenuItem[]) => void;
    handleContextMenuResult?: (selected: string | null) => void;
    __selectFilesCallback?: ((data: ImageData[] | null) => void) | null;
    __selectModelsDirectoryCallback?: ((path: string | null) => void) | null;
    __selectWorkingDirectoryCallback?: ((path: string | null) => void) | null;
    OLLAMAX_TOOLS?: boolean;
    OLLAMAX_WEBSEARCH?: boolean;
    OLLAMAX_PLATFORM?: "darwin" | "windows";
  }

  namespace JSX {
    interface IntrinsicElements {
      input: React.DetailedHTMLProps<
        React.InputHTMLAttributes<HTMLInputElement> & {
          webkitdirectory?: string;
          directory?: string;
        },
        HTMLInputElement
      >;
    }
  }

  interface File {
    readonly webkitRelativePath: string;
  }
}

export type {
  ClaudeDesktopActionResult,
  ClaudeDesktopInstallResult,
  ClaudeDesktopMappingStatus,
  ClaudeDesktopModelStatus,
  ClaudeDesktopStatus,
  CodexDesktopActionResult,
  CodexDesktopInstallResult,
  CodexDesktopModelsSettings,
  CodexDesktopModelStatus,
  CodexDesktopModelsSettingsResult,
  CodexDesktopStatus,
  ContextMenuItem,
  ContextMenuResult,
  ImageData,
  WebviewAPI,
};
