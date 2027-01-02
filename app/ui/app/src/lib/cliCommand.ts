// Pure helpers for building and quoting ollamax CLI commands in the GUI console.

export function quoteArg(arg: string): string {
  if (arg === "") return '""';
  if (!/[\s"]/.test(arg)) return arg;
  return '"' + arg.replace(/\\/g, "\\\\").replace(/"/g, '\\"') + '"';
}

export interface CLIOperationField {
  key: string;
  label: string;
  placeholder?: string;
  defaultValue?: string;
  required?: boolean;
  type?: "text" | "select" | "checkbox";
  options?: string[];
}

export interface CLIOperation {
  id: string;
  group: string;
  label: string;
  command: string;
  fields?: CLIOperationField[];
}

export const CLI_OPERATIONS: CLIOperation[] = [
  // 模型（原生 CLI 模型命令）
  {
    id: "list",
    group: "模型管理",
    label: "本地模型列表 (list)",
    command: "list",
  },
  { id: "ps", group: "模型管理", label: "正在运行的模型 (ps)", command: "ps" },
  {
    id: "pull",
    group: "模型管理",
    label: "拉取模型 (pull)",
    command: "pull",
    fields: [
      {
        key: "model",
        label: "模型名",
        placeholder: "qwen3:0.6b",
        required: true,
      },
    ],
  },
  {
    id: "run",
    group: "模型管理",
    label: "运行模型推理 (run)",
    command: "run",
    fields: [
      {
        key: "model",
        label: "模型名",
        placeholder: "qwen3:0.6b",
        required: true,
      },
      {
        key: "prompt",
        label: "提示词",
        placeholder: "用一句话介绍自己",
        required: true,
      },
    ],
  },
  {
    id: "show",
    group: "模型管理",
    label: "模型详情 (show)",
    command: "show",
    fields: [
      {
        key: "model",
        label: "模型名",
        placeholder: "qwen3:0.6b",
        required: true,
      },
    ],
  },
  {
    id: "push",
    group: "模型管理",
    label: "推送模型到仓库 (push)",
    command: "push",
    fields: [
      {
        key: "model",
        label: "远端模型名",
        placeholder: "namespace/model:tag",
        required: true,
      },
    ],
  },
  {
    id: "create",
    group: "模型管理",
    label: "从 Modelfile 创建 (create)",
    command: "create",
    fields: [
      {
        key: "model",
        label: "目标模型名",
        placeholder: "my-model",
        required: true,
      },
      {
        key: "file",
        label: "Modelfile 路径",
        placeholder: "C:\\models\\Modelfile",
        required: true,
      },
    ],
  },
  {
    id: "stop",
    group: "模型管理",
    label: "停止模型 (stop)",
    command: "stop",
    fields: [{ key: "model", label: "模型名", required: true }],
  },
  {
    id: "cp",
    group: "模型管理",
    label: "复制模型 (cp)",
    command: "cp",
    fields: [
      { key: "source", label: "源模型", required: true },
      { key: "dest", label: "目标名", required: true },
    ],
  },
  {
    id: "rm",
    group: "模型管理",
    label: "删除本地模型 (rm)",
    command: "rm",
    fields: [{ key: "model", label: "模型名", required: true }],
  },
  // 集成启动（CLI launch）
  {
    id: "launch",
    group: "集成与终端",
    label: "启动集成工具 (launch)",
    command: "launch",
    fields: [
      {
        key: "integration",
        label: "集成名称",
        placeholder: "claude / codex / opencode ...",
        defaultValue: "claude",
        required: true,
      },
    ],
  },
  {
    id: "version",
    group: "集成与终端",
    label: "版本信息 (version)",
    command: "--version",
  },
  // GUI 特色能力对应的 CLI 新命令
  {
    id: "hf-resolve",
    group: "下载与转换",
    label: "HF 镜像探测 (hf resolve)",
    command: "hf resolve",
    fields: [
      {
        key: "url",
        label: "HF 仓库链接",
        placeholder: "https://huggingface.co/Qwen/Qwen3-0.6B-GGUF",
        required: true,
      },
    ],
  },
  {
    id: "hf-files",
    group: "下载与转换",
    label: "HF 文件列表 (hf files)",
    command: "hf files",
    fields: [{ key: "url", label: "HF 仓库链接", required: true }],
  },
  {
    id: "hf-download",
    group: "下载与转换",
    label: "HF 多镜像下载 (hf download)",
    command: "hf download",
    fields: [
      { key: "url", label: "HF 仓库链接", required: true },
      {
        key: "files",
        label: "文件名（逗号分隔，留空下载全部 GGUF）",
        defaultValue: "",
      },
    ],
  },
  {
    id: "convert-status",
    group: "下载与转换",
    label: "转换环境检查 (convert status)",
    command: "convert status",
  },
  {
    id: "convert-run",
    group: "下载与转换",
    label: "运行 GGUF 转换 (convert run)",
    command: "convert run",
    fields: [
      { key: "input", label: "输入权重目录/GGUF 路径", required: true },
      {
        key: "quant",
        label: "量化精度",
        defaultValue: "q4_k_m",
        required: true,
      },
    ],
  },
  {
    id: "store-search",
    group: "下载与转换",
    label: "魔搭商店搜索 (store search)",
    command: "store search",
    fields: [
      { key: "q", label: "关键词", placeholder: "Qwen3", required: true },
    ],
  },
  // 引擎与插件
  {
    id: "engines-list",
    group: "引擎与插件",
    label: "引擎插件列表 (engines list)",
    command: "engines list",
  },
  {
    id: "engines-packs",
    group: "引擎与插件",
    label: "加速引擎包目录 (engines packs)",
    command: "engines packs",
  },
  {
    id: "engines-install-pack",
    group: "引擎与插件",
    label: "安装引擎包 (engines install-pack)",
    command: "engines install-pack",
    fields: [
      {
        key: "id",
        label: "引擎包 ID",
        placeholder: "vulkan / cuda12 / cuda13 / cpu",
        defaultValue: "vulkan",
        required: true,
      },
    ],
  },
  {
    id: "plugins-market",
    group: "引擎与插件",
    label: "插件市场目录 (plugins market)",
    command: "plugins market",
  },
  {
    id: "plugins-installed",
    group: "引擎与插件",
    label: "已安装插件 (plugins installed)",
    command: "plugins installed",
  },
  // 设置与迁移
  {
    id: "config-show",
    group: "设置与迁移",
    label: "查看桌面设置 (config show)",
    command: "config show",
  },
  {
    id: "config-paths",
    group: "设置与迁移",
    label: "查看目录设置 (config paths)",
    command: "config paths",
  },
  {
    id: "chats-list",
    group: "设置与迁移",
    label: "GUI 会话列表 (chats list)",
    command: "chats list",
  },
];

export function buildQuickCommand(
  opId: string,
  values: Record<string, string>,
): { command: string; error?: string } {
  const op = CLI_OPERATIONS.find((o) => o.id === opId);
  if (!op) return { command: "", error: "未知操作" };
  for (const f of op.fields ?? []) {
    if (f.required && !(values[f.key] ?? "").trim()) {
      return { command: "", error: `请填写「${f.label}」` };
    }
  }
  const tokens = op.command.split(" ");
  if (op.id === "run") {
    tokens.push(values.model.trim(), values.prompt ?? "");
  } else if (op.id === "create") {
    tokens.push(values.model.trim(), "-f", (values.file ?? "").trim());
  } else if (op.id === "hf-download") {
    tokens.push(values.url.trim());
    const fl = (values.files ?? "").trim();
    if (fl) tokens.push("--files", fl);
    else tokens.push("--gguf");
  } else if (op.id === "convert-run") {
    tokens.push(
      values.input.trim(),
      "--quant",
      values.quant.trim() || "q4_k_m",
    );
  } else {
    for (const f of op.fields ?? []) {
      const v = (values[f.key] ?? "").trim();
      if (v) tokens.push(v);
    }
  }
  return { command: tokens.map(quoteArg).join(" ") };
}
