export type Language = "zh" | "en";

const STORAGE_KEY = "ollamax.language";

const en: Record<string, string> = {
  "获取集成状态失败：${response.status}":
    "Failed to fetch integration statuses: ${response.status}",
  "获取 ${integration} 模型设置失败：${response.status}":
    "Failed to fetch ${integration} model settings: ${response.status}",
  "获取用户失败：${response.status}":
    "Failed to fetch user: ${response.status}",
  获取连接链接失败: "Failed to fetch connect URL",
  断开用户连接失败: "Failed to disconnect user",
  "获取模型失败：${err}": "Failed to fetch models: ${err}",
  "获取 Ollamax 模型失败：${err}": "Failed to fetch Ollamax models: ${err}",
  "请求已中断。": "The request was interrupted.",
  获取设置失败: "Failed to fetch settings",
  更新设置失败: "Failed to update settings",
  更新云设置失败: "Failed to update cloud setting",
  重命名对话失败: "Failed to rename chat",
  删除对话失败: "Failed to delete chat",
  "拉取模型失败：${response.statusText}":
    "Failed to pull model: ${response.statusText}",
  "获取模型推荐失败：${response.statusText}":
    "Failed to fetch model recommendations: ${response.statusText}",
  "获取推理算力失败：${response.statusText}":
    "Failed to fetch inference compute: ${response.statusText}",
  "获取云状态失败：${response.status}":
    "Failed to fetch cloud status: ${response.status}",
  选择文件失败: "Failed to select files",
  "打开文件选择对话框时出错，请重试。":
    "An error occurred while trying to open the file selection dialog. Please try again.",
  联网搜索需要登录: "Web search requires authentication",
  云端模型需要登录: "Cloud models require authentication",
  "联网搜索需要 Ollamax 账户": "Web search requires an Ollamax account",
  "云端模型需要 Ollamax 账户": "Cloud models require an Ollamax account",
  "按 ESC 取消编辑": "Press ESC to cancel editing",
  此模型不支持图片: "This model does not support images",
  "移除 ${attachment.filename}": "Remove ${attachment.filename}",
  "移除 ${fileError.filename}": "Remove ${fileError.filename}",
  发送消息: "Send a message",
  上传多个文件: "Upload multiple files",
  今天: "Today",
  本周: "This week",
  更早: "Older",
  "确定要删除此对话吗？": "Are you sure you want to remove this chat?",
  重命名: "Rename",
  删除: "Delete",
  加载对话失败: "Error loading chats",
  "已复制！": "Copied!",
  "${names[0]} 或 ${names[1]}": "${names[0]} or ${names[1]}",
  '${names.slice(0, -1).join("、")} 或 ${names[names.length - 1]}':
    '${names.slice(0, -1).join(", ")}, or ${names[names.length - 1]}',
  "用于 ${routeName} 的 Ollamax 模型": "Ollamax model for ${routeName}",
  选择模型: "Select a model",
  选择多个模型: "Select models",
  再试一次: "Try again",
  "正在加载模型…": "Loading models…",
  "搜索模型...": "Find model...",
  "搜索 ${routeName} 的模型": "Find model for ${routeName}",
  "Ollamax 无法读取 Claude 连接状态。":
    "Ollamax could not read the Claude connection status.",
  "Ollamax 无法加载你的模型。": "Ollamax could not load your models.",
  "要重启 Claude Desktop 吗？任何正在运行的任务都将停止。":
    "Restart Claude Desktop? Any running task will stop.",
  "Claude 路由设置仅在 Ollamax macOS 应用中可用。":
    "Claude routing settings are available in the Ollamax macOS app.",
  "请至少为 Claude 选择一个 Ollamax 模型。":
    "Choose at least one Ollamax model for Claude.",
  "请选择你的账户和设备可用的模型。":
    "Choose models available to your account and device.",
  "Ollamax 无法应用 Claude 模型映射。":
    "Ollamax could not apply the Claude model mappings.",
  "自动模式仅在 Ollamax macOS 应用中可用。":
    "Auto mode is available in the Ollamax macOS app.",
  "要重启 Claude 以更改自动模式吗？任何正在运行的任务都将停止。":
    "Restart Claude to change auto mode? Any running task will stop.",
  "Ollamax 无法更新 Claude 自动模式。":
    "Ollamax could not update Claude auto mode.",
  "Ollamax 无法重置 Claude 模型映射。":
    "Ollamax could not reset the Claude model mappings.",
  "请先启动或重启 Claude 以应用模型更改，然后再更改自动模式。":
    "Start or restart Claude to apply model changes before changing auto mode.",
  "由 Claude 决定何时在做出更改前询问。":
    "Let Claude decide when to ask before making changes.",
  "从 Ollamax.com 选择一个云端模型以使用自动模式。":
    "Select a cloud model from Ollamax.com to use auto mode.",
  "请选择 ${formatModelList(autoModeModelNames)} 之一以使用自动模式。":
    "Select one of ${formatModelList(autoModeModelNames)} to use auto mode.",
  "自动模式需要你的 Ollamax.com 账户可用的云端模型。":
    "Auto mode needs a cloud model available to your Ollamax.com account.",
  "重启 Claude 将停止任何正在运行的任务。":
    "Restarting Claude will stop any running task.",
  "Claude 设置": "Claude settings",
  应用: "Apps",
  "为每个模型选项选择 Claude 使用的 Ollamax 模型。":
    "Choose which Ollamax model Claude uses for each model option.",
  "正在重置…": "Resetting…",
  "正在重启…": "Restarting…",
  "正在启动…": "Starting…",
  "重启 Claude": "Restart Claude",
  "启动 Claude": "Start Claude",
  "ChatGPT Codex 模型选择器中的 Ollamax 模型与 OpenAI 模型":
    "Ollamax models alongside OpenAI models in the ChatGPT Codex model picker",
  "在 ChatGPT 中使用 Ollamax 模型": "Use Ollamax models in ChatGPT",
  "Ollamax 模型。":
    "Click Continue to open ChatGPT. In Codex mode, choose an Ollamax",
  继续: "Continue",
  云端模型已关闭: "Cloud models are off",
  需要登录: "Sign in required",
  "需要 ${model.requiredPlan[0]?.toUpperCase()}${model.requiredPlan.slice(1)} 套餐":
    "${model.requiredPlan[0]?.toUpperCase()}${model.requiredPlan.slice(1)} plan required",
  需要升级: "Upgrade required",
  当前无法使用: "Access unavailable",
  未安装: "Not installed",
  "搜索 ChatGPT 模型": "Find ChatGPT model",
  "Ollamax 无法加载 ChatGPT 模型设置。":
    "Ollamax could not load the ChatGPT model settings.",
  "ChatGPT 模型设置仅在 Ollamax macOS 应用中可用。":
    "ChatGPT model settings are available in the Ollamax macOS app.",
  "请至少为 ChatGPT 选择一个模型。": "Choose at least one model for ChatGPT.",
  "要重启 ChatGPT 以更新 Ollamax 模型吗？任何正在运行的任务都将停止。":
    "Restart ChatGPT to update Ollamax models? Any running task will stop.",
  "要重启 ChatGPT 以添加 Ollamax 模型吗？任何正在运行的任务都将停止。":
    "Restart ChatGPT to add Ollamax models? Any running task will stop.",
  "ChatGPT 打开时间超出预期，请重试。":
    "ChatGPT is taking longer than expected to open. Try again.",
  "Ollamax 无法应用 ChatGPT 模型。":
    "Ollamax could not apply the ChatGPT models.",
  "Ollamax 无法重置 ChatGPT 模型。":
    "Ollamax could not reset the ChatGPT models.",
  "保存并重启 ChatGPT": "Save & restart ChatGPT",
  "重启 ChatGPT": "Restart ChatGPT",
  "保存并启动 ChatGPT": "Save & start ChatGPT",
  "启动 ChatGPT": "Start ChatGPT",
  "添加 ChatGPT 模型": "Add ChatGPT model",
  "移除 ${model}": "Remove ${model}",
  推荐模型: "Recommended models",
  "正在下载…": "Downloading…",
  "Ollamax 正在下载 ChatGPT 安装程序…":
    "Ollamax is downloading the ChatGPT installer…",
  "正在完成安装…": "Finish installing…",
  "完成安装 ChatGPT，Ollamax 将自动进行连接。":
    "Finish installing ChatGPT. Ollamax will connect it automatically.",
  "正在连接…": "Connecting…",
  "正在将 ChatGPT 连接到 Ollamax…": "Connecting ChatGPT to Ollamax…",
  "正在保存…": "Saving…",
  "正在保存进度…": "Saving your progress…",
  "正在断开连接…": "Disconnecting…",
  "正在恢复 ChatGPT 的常规连接…": "Restoring ChatGPT’s usual connection…",
  "无法断开 ChatGPT 连接，请重试。": "Couldn’t disconnect ChatGPT. Try again.",
  "已连接到 Ollamax · 本次会话 ${requestCount} 次请求":
    'Connected to Ollamax · ${requestCount} ${requestCount === 1 ? "request" : "requests"} this session',
  "Ollamax 无法读取 ChatGPT 连接状态。":
    "Ollamax could not read the ChatGPT connection status.",
  "ChatGPT 已安装。点击“连接”以使用 Ollamax 模型重启它。":
    "ChatGPT is installed. Click Connect to restart it with Ollamax models.",
  "Ollamax 无法将其模型添加到 ChatGPT。":
    "Ollamax could not add its models to ChatGPT.",
  "Ollamax 模型已添加，与 Codex 模型并存":
    "Ollamax models added alongside Codex models",
  "Ollamax 无法完成连接 ChatGPT。":
    "Ollamax could not finish connecting ChatGPT.",
  "未检测到 ChatGPT 安装，请重试。":
    "ChatGPT installation wasn’t detected. Try again.",
  "Ollamax 无法保存你的进度，请重试。":
    "Ollamax couldn’t save your progress. Please try again.",
  "在 ChatGPT 的 Codex 模式下使用 Ollamax 模型。":
    "Use Ollamax models in Codex mode in ChatGPT.",
  "我们将下载 ChatGPT 并将其连接到 Ollamax。":
    "We’ll download ChatGPT and connect it to Ollamax.",
  "ChatGPT 集成不可用。": "The ChatGPT integration is unavailable.",
  "Ollamax 无法安装 ChatGPT。": "Ollamax could not install ChatGPT.",
  "要重启 ChatGPT 以移除 Ollamax 模型吗？任何正在运行的任务都将停止。":
    "Restart ChatGPT to remove Ollamax models? Any running task will stop.",
  "Ollamax 无法从 ChatGPT 移除其模型。":
    "Ollamax could not remove its models from ChatGPT.",
  "已移除 Ollamax 模型 · Codex 模型仍可继续使用":
    "Ollamax models removed · Codex models remain available",
  重试保存进度: "Retry saving progress",
  重试: "Retry",
  界面遇到问题: "Something went wrong in the interface",
  获取对话列表失败: "Failed to fetch chats",
  获取对话失败: "Failed to fetch chat",
  发送消息失败: "Failed to send message",
  暂停: "Pause",
  继续下载: "Resume download",
  已暂停: "Paused",
  剩余: "left",
  重试下载: "Retry download",
  "SHA-256 已校验": "SHA-256 verified",
  暂停下载失败: "Failed to pause download",
  "本地 API": "Local API",
  "推理与资源调度（CLI 参数）": "Inference & Resource Tuning (CLI Options)",
  "本地 API 监听地址与端口": "Listen Address & Port",
  "默认仅本机可访问；开放局域网后手机、平板或其他电脑可调用。保存后自动重启推理服务。":
    "Localhost only by default. LAN mode lets phones or other PCs call this machine. Saves and restarts the inference server.",
  仅本机: "Local only",
  开放局域网: "LAN access",
  "本地 API 端口": "Local API port",
  "端口必须在 1–65535 之间": "Port must be between 1 and 65535",
  "当前连接地址：": "Active local endpoint: ",
  "局域网：": "LAN: ",
  "API 密钥鉴权（sk- 密钥）": "API Key Auth (sk- key)",
  "开启后局域网请求必须携带 Bearer 密钥；本机回环免密，GUI 自身不会被锁死。":
    "LAN requests must carry a Bearer key; loopback stays keyless so the GUI never locks itself out.",
  生成密钥: "Generate key",
  隐藏: "Hide",
  显示: "Show",
  "密钥须以 sk- 开头并包含 24–128 位字母、数字或 - _（建议点击生成密钥）":
    "Key must start with sk- followed by 24-128 letters, digits, '-' or '_' (click Generate Key recommended)",
  "安全提示：局域网监听必须启用密钥鉴权；后端会在未配置密钥时自动生成并启用高熵 API Key。":
    "Security: LAN listening requires API key authentication; a high-entropy key is generated and enabled if none is configured.",
  "浏览器跨域来源（OLLAMAX_ORIGINS）": "CORS Origins (OLLAMAX_ORIGINS)",
  "网页应用、浏览器插件跨域直连时需要配置；多个来源用英文逗号分隔。":
    "Required for web apps or browser extensions calling cross-origin. Separate multiple origins with commas.",
  "设为 *": "Set to *",
  接入编程工具与客户端: "Client & Coding Tool Snippets",
  切换为本机地址预览: "Preview loopback address",
  切换为局域网地址预览: "Preview LAN address",
  复制配置: "Copy config",
  保存并重启推理服务: "Save & restart inference server",
  已保存并重启推理服务: "Saved & restarted inference server",
  "正在应用…": "Applying…",
  恢复默认: "Restore defaults (CLI)",
  "正在加载本地 API 配置…": "Loading local API settings…",
  "正在加载推理调优配置…": "Loading inference tuning…",
  "获取本地 API 配置失败": "Failed to load local API settings",
  "保存本地 API 配置失败": "Failed to save local API settings",
  "以下参数与命令行 OLLAMAX_* 环境变量一一对应，保存后自动重启推理服务并立即生效。":
    "These map to CLI OLLAMAX_* environment variables and take effect after the server restarts.",
  "并行请求数（OLLAMAX_NUM_PARALLEL）":
    "Parallel requests (OLLAMAX_NUM_PARALLEL)",
  "0 为默认值（通常为 4）；内存充裕时可调高以并发推理":
    "0 = default (usually 4); raise with enough RAM for concurrent runs",
  "最大同时加载模型数（OLLAMAX_MAX_LOADED_MODELS）":
    "Max loaded models (OLLAMAX_MAX_LOADED_MODELS)",
  "0 为默认；显存/内存紧张时设为 1 可减少多模型驻留":
    "0 = default; set to 1 to limit VRAM/RAM on tight systems",
  "最大排队请求数（OLLAMAX_MAX_QUEUE）":
    "Max queued requests (OLLAMAX_MAX_QUEUE)",
  "超出队列上限的请求会被快速拒绝，避免内存堆积":
    "Reject excess requests fast instead of piling up in memory",
  "模型驻留时长（OLLAMAX_KEEP_ALIVE）":
    "Keep-alive duration (OLLAMAX_KEEP_ALIVE)",
  请求结束后模型在内存中保留多久:
    "How long a model stays in memory after a request",
  "默认（约 5 分钟）": "Default (~5m)",
  "0（用完立即卸载，省内存）": "0 (unload immediately, saves RAM)",
  "-1（常驻内存，响应最快）": "-1 (keep in RAM, lowest latency)",
  "默认上下文长度（OLLAMAX_CONTEXT_LENGTH）":
    "Default context length (OLLAMAX_CONTEXT_LENGTH)",
  "0 为模型/硬件自动推荐；显存紧张可设为 4096":
    "0 = auto by model/hardware; try 4096 on tight VRAM",
  "CPU 线程数（OLLAMAX_NUM_THREADS）": "CPU threads (OLLAMAX_NUM_THREADS)",
  "0 为自动（物理核心数）；低功耗笔记本可手动限制以降温":
    "0 = auto (physical cores); cap threads on thin laptops to reduce heat",
  "Flash Attention（OLLAMAX_FLASH_ATTENTION）":
    "Flash Attention (OLLAMAX_FLASH_ATTENTION)",
  "降低长上下文 KV 显存占用并加速注意力计算":
    "Reduces KV memory usage and speeds up long-context attention",
  "自动 / 默认": "Auto / default",
  开启: "On",
  "KV 缓存精度（OLLAMAX_KV_CACHE_TYPE）":
    "KV cache quantization (OLLAMAX_KV_CACHE_TYPE)",
  "q8_0 / q4_0 可显著降低 KV 显存占用，适合大上下文低显存场景":
    "q8_0 / q4_0 cuts KV memory for large context on small GPUs",
  "默认（f16）": "Default (f16)",
  "推理后端库（OLLAMAX_LLM_LIBRARY）":
    "Inference backend library (OLLAMAX_LLM_LIBRARY)",
  "强制指定推理库；CPU-only 设备可选 cpu 避开 GPU 探测开销":
    "Pin inference backend; pick cpu to skip GPU detection on CPU-only machines",
  自动: "Auto",
  "Vulkan 支持（OLLAMAX_VULKAN）": "Vulkan support (OLLAMAX_VULKAN)",
  "开启后可使用 Vulkan 后端加速核显/非 CUDA 显卡":
    "Enable Vulkan backend for iGPUs and non-CUDA GPUs",
  "启用核显加速（OLLAMAX_IGPU_ENABLE）":
    "Enable iGPU acceleration (OLLAMAX_IGPU_ENABLE)",
  "Intel / AMD 集成显卡推理加速":
    "Accelerate inference on Intel / AMD integrated GPUs",
  "调试日志（OLLAMAX_DEBUG）": "Debug logging (OLLAMAX_DEBUG)",
  重试断开连接: "Retry disconnect",
  "重试断开 ChatGPT 连接": "Retry disconnecting ChatGPT",
  "完成连接 ChatGPT": "Finish connecting ChatGPT",
  "从 ChatGPT 移除 Ollamax 模型": "Remove Ollamax models from ChatGPT",
  "正在连接 ChatGPT": "Connecting ChatGPT",
  "将 Ollamax 模型添加到 ChatGPT": "Add Ollamax models to ChatGPT",
  "完成断开 ChatGPT 连接": "Finish disconnecting ChatGPT",
  "移除 Ollamax 模型": "Remove Ollamax models",
  "添加 Ollamax 模型": "Add Ollamax models",
  "安装 ChatGPT 并添加 Ollamax 模型": "Install ChatGPT and add Ollamax models",
  已复制: "Copied",
  复制: "Copy",
  登录: "Sign in",
  "云端模型需要登录 Ollamax 账户": "Cloud models require an Ollamax account",
  更新: "Update",
  "${model.model} 有可用新版本":
    "A newer version of ${model.model} is available",
  "将文件拖到此处，或从剪贴板粘贴以添加到消息中":
    "Drop files here or paste from clipboard to add them to your message",
  "正在检查…": "Checking…",
  断开连接: "Disconnect",
  连接: "Connect",
  联网搜索结果: "Web search results",
  "获取结果：": "Fetch results for",
  网页获取结果: "Web fetch results",
  原始工具结果: "Raw tool result",
  "搜索结果：${searchTerm}": 'Search results for "${searchTerm}"',
  未知页面: "Unknown page",
  页面: "Page",
  "页面 #${cursor}": "Page #${cursor}",
  滚动中: "Scrolling",
  "参数：": "Arguments:",
  "结果：": "Result:",
  编辑: "edit",
  "加载中…": "Loading…",
  选择一个模型: "Select a model",
  未找到模型: "No models found",
  "Claude Desktop 连接不可用": "Claude Desktop connection is unavailable",
  连接你的应用: "Connect your apps",
  用开源模型为现有编程应用提供支持:
    "Power your existing coding apps with open models",
  轻松切换模型: "Easily switch models",
  "一键在前沿模型之间切换。": "Swap between frontier models in one click.",
  你的数据始终属于你: "Your data stays yours",
  "你的提示词数据不会被记录，也不会用于训练。":
    "Your prompt data is never logged or trained on.",
  "Ollamax 招手": "Ollamax waving",
  "欢迎使用 Ollamax！": "Welcome to Ollamax!",
  "用编程智能体运行开源模型，减少开支，同时保护数据隐私。":
    "Run open models with your coding agents so you can spend less while keeping your data private.",
  创建账户: "Create an account",
  "创建账户，以使用更快、更大的开源模型。":
    "Create your account for access to faster, larger open models.",
  "你的数据绝不会被记录或用于训练。":
    "Your data is never logged or trained on.",
  "正在打开应用…": "Opening apps…",
  "请在浏览器中完成…": "Finish in your browser…",
  注册: "Sign up",
  "不用了，我在本地使用 Ollamax": "No thanks, I'll use Ollamax locally",
  "运行 Ollamax": "Run Ollamax",
  复制命令到剪贴板: "Copy command to clipboard",
  "在终端中运行以下命令以开始使用。":
    "Run this command in your terminal to get started.",
  "Ollamax 设置中的 Claude 模型映射示例":
    "Example Claude model mappings in Ollamax settings",
  "在 Claude 中轻松使用 Ollamax 模型":
    "Easily access Ollamax models in your Claude",
  "Ollamax 会自动为你路由 Claude 模型。打开 Ollamax":
    "Ollamax automatically routes Claude models for you. Open settings in Ollamax",
  "设置即可更改 Claude Desktop 使用的模型。":
    "to update which models are used by Claude Desktop.",
  "Ollamax 已连接 Claude，但无法打开该应用。":
    "Ollamax connected Claude, but could not open the app.",
  "Ollamax 无法连接到 Claude。": "Ollamax could not connect to Claude.",
  "Ollamax 无法断开与 Claude 的连接。":
    "Ollamax could not disconnect from Claude.",
  "Claude Desktop 连接状态不可用":
    "Claude Desktop connection status is unavailable",
  "要重启 Claude Desktop 以使用 Ollamax 吗？任何正在运行的任务都将停止。":
    "Restart Claude Desktop to use Ollamax? Any running task will stop.",
  "Claude 启动时间过长。请检查 Claude 并重试。":
    "Claude is taking too long to launch. Check Claude and try again.",
  "Claude 已安装。请开启“连接”，以使用 Ollamax 重启它。":
    "Claude is installed. Turn on Connect to restart it with Ollamax.",
  "Claude 连接时间过长。请检查 Claude 并重试。":
    "Claude is taking too long to connect. Check Claude and try again.",
  "Ollamax 无法完成 Claude 的连接。":
    "Ollamax could not finish connecting Claude.",
  "未检测到 Claude 安装。请重试。":
    "Claude installation wasn’t detected. Try again.",
  "Claude 连接仅在 Ollamax macOS 应用中可用。":
    "Claude connection is available in the Ollamax macOS app.",
  'Claude ${enabling ? "连接" : "断开连接"}耗时过长。请重试。':
    'Claude is taking too long to ${enabling ? "connect" : "disconnect"}. Try again.',
  "Ollamax 无法打开 Claude 安装程序。":
    "Ollamax could not open the Claude installer.",
  "要重启 Claude Desktop 以移除 Ollamax 吗？任何正在运行的任务都将停止。":
    "Restart Claude Desktop to remove Ollamax? Any running task will stop.",
  "ChatGPT（桌面版）": "ChatGPT (Desktop)",
  "正在打开…": "Opening…",
  "${item.name} 命令已复制": "${item.name} command copied",
  "复制 ${item.name} 命令": "Copy ${item.name} command",
  "已连接到 Ollamax · ${claudeDesktopRequestCountLabel(claudeStatus?.routedRequests ?? 0)}":
    "Connected to Ollamax · ${claudeDesktopRequestCountLabel(claudeStatus?.routedRequests ?? 0)}",
  "Ollamax 正在下载 Claude 安装程序…":
    "Ollamax is downloading the Claude installer…",
  "完成安装 Claude，Ollamax 将自动进行连接。":
    "Finish installing Claude. Ollamax will connect it automatically.",
  "正在将 Claude 连接到 Ollamax…": "Connecting Claude to Ollamax…",
  "正在打开 Claude…": "Opening Claude…",
  "正在恢复 Claude 的常规连接…": "Restoring Claude’s usual connection…",
  "我们将下载 Claude 并将其连接到 Ollamax。":
    "We’ll download Claude and connect it to Ollamax.",
  "在 Claude Code 中使用 Ollamax 模型。":
    "Use Ollamax models in your Claude Code.",
  "断开 Claude": "Disconnect Claude",
  "正在连接 Claude": "Connecting Claude",
  "连接 Claude": "Connect Claude",
  推荐: "Recommended",
  其他应用: "Other apps",
  "未找到应用。": "No apps found.",
  "无法加载集成。": "Couldn't load integrations.",
  "正在检查集成…": "Checking integrations…",
  "启动命令已复制。": "Launch command copied.",
  "无法复制 ${copyNotice.name} 命令":
    "Couldn't copy the ${copyNotice.name} command",
  将其粘贴到终端中: "Paste it into your terminal",
  "放弃尚未应用的应用模型更改？": "Discard unapplied app model changes?",
  "Ollamax 无法重置所有设置。请检查上方设置后重试。":
    "Ollamax could not reset every setting. Check the settings above and try again.",
  "无法获取连接 URL": "Failed to get connect URL",
  "无法连接到 Ollamax 账户": "Failed to connect to Ollamax account",
  "无法断开 Ollamax 账户": "Failed to disconnect Ollamax account",
  管理: "Manage",
  退出登录: "Sign out",
  "当前 OLLAMAX_NO_CLOUD 环境变量正在强制关闭云端功能。":
    "The OLLAMAX_NO_CLOUD environment variable is currently forcing cloud off.",
  "启用云端模型和联网搜索。": "Enable cloud models and web search.",
  "有可用更新时自动下载。": "Automatically download updates when available.",
  "不会自动下载更新。": "Updates will not be downloaded automatically.",
  "允许其他设备或服务访问 Ollamax。":
    "Allow other devices or services to access Ollamax.",
  浏览: "Browse",
  "上下文长度决定本地大语言模型能记住并用于生成回复的对话内容长度。":
    "Context length determines how much of your conversation local LLMs can remember and use to generate responses.",
  使用多轮工具来满足用户请求: "Use multi-turn tools to fulfill user requests",
  使用单轮工具来满足用户请求: "Use single-turn tools to fulfill user requests",
  恢复默认设置: "Reset to defaults",
  已保存: "Saved",
  "搜索：${searchTerm}": "Search: ${searchTerm}",
  低: "Low",
  中: "Medium",
  高: "High",
  关闭思考模式: "Disable think mode",
  开启思考模式: "Enable think mode",
  "思考等级：${displayLabel}": "Thinking level: ${displayLabel}",
  "思考中…": "Thinking...",
  思考了片刻: "Thought for a moment",
  "思考了 ${thinkingTime.toFixed(1)} 秒":
    "Thought for ${thinkingTime.toFixed(1)} seconds",
  关闭联网搜索: "Disable web search",
  开启联网搜索: "Enable web search",
  隐藏侧边栏: "Hide sidebar",
  显示侧边栏: "Show sidebar",
  新对话: "New chat",
  未选择模型: "No model selected",
  "Claude 连接超时": "Claude connection timed out",
  "本次会话 ${count} 个请求":
    '${count} ${count === 1 ? "request" : "requests"} this session',
  "Claude 最多支持 ${maxModels} 个模型。请先取消选择一个模型，再添加其他模型。":
    "Claude supports up to ${maxModels} models. Deselect one to add another.",
  设置尚未加载: "Settings are not loaded",
  "无法保存设置。请重试。": "Unable to save setup. Please try again.",
  未返回登录链接: "No sign-in URL was returned",
  "无法开始登录。请重试。": "Unable to start sign in. Please try again.",
  "连接耗时超出预期。请重试。":
    "Connection is taking longer than expected. Please try again.",
  设置: "Settings",
  响应体为空: "Response body is null",
  不支持的文件类型: "File type not supported",
  文件过大: "File too large",
  文件验证失败: "File validation failed",
  读取文件出错: "Error reading file",
  对话: "Chat",
  错误: "Error",
  "点击“继续”打开 ChatGPT。在 Codex 模式下，从模型选择器中为你的任务选择一个":
    "Click Continue to open ChatGPT. In Codex mode, choose an Ollamax",
  "选择并复制下方命令，然后将其粘贴到终端中。":
    "Select and copy the command below, then paste it into your terminal.",
  启用智能体模式: "Enable Agent Mode",
  启用工具模式: "Enable Tools Mode",
  "Claude 连接耗时过长。请重试。":
    "Claude is taking too long to connect. Try again.",
  "Claude 断开连接耗时过长。请重试。":
    "Claude is taking too long to disconnect. Try again.",
  界面语言: "Language",
  "选择界面显示语言。": "Choose the language used in the interface.",
  "获取集成状态失败：": "Failed to fetch integration statuses: ",
  "获取 ": "Failed to fetch ",
  " 模型设置失败：": " model settings: ",
  "获取用户失败：": "Failed to fetch user: ",
  "获取模型失败：": "Failed to fetch models: ",
  "获取 Ollamax 模型失败：": "Failed to fetch Ollamax models: ",
  "拉取模型失败：": "Failed to pull model: ",
  "获取模型推荐失败：": "Failed to fetch model recommendations: ",
  "获取推理算力失败：": "Failed to fetch inference compute: ",
  "获取云状态失败：": "Failed to fetch cloud status: ",
  "移除 ": "Remove ",
  " 或 ": " or ",
  "用于 ": "Ollamax model for ",
  " 的 Ollamax 模型": "",
  "搜索 ": "Find model for ",
  " 的模型": "",
  "请选择 ": "Select one of ",
  " 之一以使用自动模式。": " to use auto mode.",
  启用自动模式: "Enable auto mode",
  "点击“继续”打开 ChatGPT。在 Codex 模式下，从模型选择器中为你的任务选择一个\r\n              Ollamax 模型。":
    "Click Continue to open ChatGPT. In Codex mode, choose an Ollamax model from the model picker for your task.",
  "点击“继续”打开 ChatGPT。在 Codex 模式下，从模型选择器中为你的任务选择一个\n              Ollamax 模型。":
    "Click Continue to open ChatGPT. In Codex mode, choose an Ollamax model from the model picker for your task.",
  "需要 ": "",
  " 套餐": " plan required",
  最多选择: "Choose up to ",
  " 个 Ollamax 模型在 ChatGPT 中使用。": " Ollamax models to use in ChatGPT.",
  "选择 ChatGPT 模型": "Select ChatGPT models",
  "已连接到 Ollamax · 本次会话 ": "Connected to Ollamax · ",
  " 次请求": " requests this session",
  " 有可用新版本": " is available",
  正在下载模型: "Downloading model",
  "搜索结果：": "Search results for ",
  "（第": "(lines ",
  " 行，共": " of ",
  " 行）": ")",
  "页面 #": "Page #",
  正在搜索: "Searching for ",
  "正在打开链接 #": "Opening link #",
  "，来自": " from ",
  "正在滚动到第 ": "Scrolling to line ",
  " 行（": " on ",
  正在: "Searching on ",
  "中搜索 ": " for ",
  "名称：": "name: ",
  正在获取: "Fetching for ",
  正在调用: "Calling ",
  "Ollamax 会自动为你路由 Claude 模型。打开 Ollamax\r\n            设置即可更改 Claude Desktop 使用的模型。":
    "Ollamax automatically routes Claude models for you. Open settings in Ollamax to update which models are used by Claude Desktop.",
  "Ollamax 会自动为你路由 Claude 模型。打开 Ollamax\n            设置即可更改 Claude Desktop 使用的模型。":
    "Ollamax automatically routes Claude models for you. Open settings in Ollamax to update which models are used by Claude Desktop.",
  " 命令已复制": " command copied",
  "复制 ": "Copy ",
  " 命令": " command",
  "已连接到 Ollamax · ": "Connected to Ollamax · ",
  "无法复制 ": "Couldn't copy the ",
  加载设置失败: "Failed to load settings",
  升级: "Upgrade",
  "Ollamax 账户": "Ollamax account",
  未连接: "Not connected",
  云端: "Cloud",
  自动下载更新: "Auto-download updates",
  "允许网络访问 Ollamax": "Expose Ollamax to the network",
  模型存储位置: "Model location",
  "存储模型文件的位置。": "Location where models are stored.",
  上下文长度: "Context length",
  "搜索：": "Search: ",
  "思考等级：": "Thinking level: ",
  "思考了 ": "Thought for ",
  " 秒": " seconds",
  "本次会话 ": "",
  " 个请求": " requests this session",
  "Claude 最多支持 ": "Claude supports up to ",
  " 个模型。请先取消选择一个模型，再添加其他模型。":
    " models. Deselect one to add another.",
  "正在加载对话…": "Loading chat...",
  未找到对话: "Chat not found",
  "个 Ollamax 模型在 ChatGPT 中使用。": "Ollamax models to use in ChatGPT.",
  "行，共": " of ",
  "行）": ")",
  中搜索: " for ",
  "点击“继续”打开 ChatGPT。在 Codex 模式下，从模型选择器中为你的任务选择一个\\r\\n              Ollamax 模型。":
    "Click Continue to open ChatGPT. In Codex mode, choose an Ollamax model from the model picker for your task.",
  "Ollamax 会自动为你路由 Claude 模型。打开 Ollamax\\r\\n            设置即可更改 Claude Desktop 使用的模型。":
    "Ollamax automatically routes Claude models for you. Open settings in Ollamax to update which models are used by Claude Desktop.",
  终端: "Terminal",
  在终端中运行本地模型: "Run local models from your terminal",
  "Claude Code（桌面版）": "Claude Code (Desktop)",
  "在 Claude Desktop 中使用 Ollamax 模型":
    "Use Ollamax models in Claude Desktop",
  推理引擎插件: "Inference engine plugins",
  添加引擎: "Add engine",
  "把 llama.cpp 发布包的 zip 拖进来，即可添加新的推理引擎版本。":
    "Drop a llama.cpp release zip here to add a new inference engine version.",
  "安装中…": "Installing…",
  "选择 zip 文件": "Choose zip file",
  "安装引擎失败：": "Failed to install engine: ",
  获取引擎列表失败: "Failed to load engines",
  删除引擎失败: "Failed to delete engine",
  更新引擎失败: "Failed to update engine",
  重置引擎失败: "Failed to reset engine",
  刷新引擎失败: "Failed to refresh engines",
  刷新引擎: "Refresh engines",
  重置: "Reset",
  失效: "Broken",
  已自动禁用: "Auto-disabled",
  首字: "First token",
  上下文: "Context",
  缓存: "cached",
  总耗时: "Total time",
  生成: "Generated",
  "此消息生成于指标功能启用之前，仅显示真实耗时":
    "Generated before metrics were enabled; only real elapsed time is shown",
  失败次数: "Failures",
  已安装引擎: "Installed engines",
  暂无引擎插件: "No engine plugins",
  内置: "Builtin",
  已禁用: "Disabled",
  默认引擎: "Default engine",
  "没有单独绑定的模型使用此引擎。":
    "Models without an explicit binding use this engine.",
  跟随内置引擎: "Use bundled engine",
  模型绑定: "Model bindings",
  "为每个模型选择要使用的推理引擎。":
    "Choose the inference engine used by each model.",
  跟随默认: "Use default",
  "当前内置 llama 版本：": "Bundled llama version: ",
  未知: "Unknown",
  模型商店: "Model store",
  搜索模型: "Search models",
  "正在搜索模型…": "Searching models…",
  选择一个模型查看详情: "Select a model to see details",
  可下载版本: "Available variants",
  "正在获取版本…": "Loading variants…",
  "该模型没有 GGUF 文件": "This model has no GGUF files",
  "下载并添加到 Ollamax": "Download and add to Ollamax",
  完成: "Done",
  失败: "Failed",
  下载中: "Downloading",
  下载: "Downloads",
  搜索模型商店失败: "Failed to search model store",
  获取模型文件失败: "Failed to load model files",
  开始下载失败: "Failed to start download",
  查询下载进度失败: "Failed to query download progress",
  个分片: " shards",
  加载更多: "Load more",
  共: "of",
  个模型: " models",
  "作者：": "Author: ",
  清除筛选: "Clear filter",
  查看该作者的所有模型: "View all models by this author",
  插件商城: "Plugins",
  "社区插件，数据来自魔搭数据集":
    "Community plugins hosted on a ModelScope dataset",
  刷新: "Refresh",
  已安装: "Installed",
  安装: "Install",
  卸载: "Uninstall",
  "正在加载插件商城…": "Loading plugin marketplace…",
  插件商城暂无插件: "No plugins yet",
  离线缓存: "offline cache",
  插件页面不可用: "Plugin page unavailable",
  未找到该插件页面: "Plugin page not found",
  卸载插件: "Uninstall plugin",
  "导入 GGUF 模型": "Import GGUF model",
  "导入本地 GGUF 模型": "Import a local GGUF model",
  "把下载好的 .gguf 文件拖到这里，或点击选择，填写作者与名称后即可保存到你的模型库。":
    "Drop a .gguf file here or click to choose one, then fill in the author and model details to save it to your model library.",
  "拖入 GGUF 文件，或点击选择": "Drop a GGUF file here, or click to choose",
  "仅支持 .gguf 单文件模型": "Single .gguf file only",
  "不是有效的 GGUF 文件": "Not a valid GGUF file",
  导入模型失败: "Failed to import model",
  已保存到模型列表: "Saved to models:",
  "作者（命名空间）": "Author (namespace)",
  "例如你的名字或 nickname": "e.g. your name or nickname",
  模型名称: "Model name",
  "标签（量化）": "Tag (quantization)",
  "许可证（可选）": "License (optional)",
  将保存为: "Will be saved as",
  保存到我的模型: "Save to my models",
  "正在导入…": "Importing…",
  已存在同名模型: "A model with this name already exists:",
  "，是否删除原模型并保存新的？":
    " — delete the existing model and save the new one?",
  删除原模型并保存: "Delete existing and save",
  取消: "Cancel",
  "选择 GGUF 文件": "Choose GGUF file",
  浏览文件夹: "Browse folder",
  "HF 镜像下载": "HF Mirror Download",
  下载失败: "Download failed",
  "下载完成。该仓库是原始权重（非 GGUF），可以接着转换：":
    "Download complete. This repository contains raw weights (not GGUF); convert it next:",
  不可用: "Unavailable",
  个文件: "files",
  个权重文件: "weight files",
  保存位置: "Saved to",
  全不选: "Deselect all",
  全选: "Select all",
  关闭: "Close",
  再转一个: "Convert another",
  分片: "shards",
  取消转换: "Cancel conversion",
  可用: "Available",
  导入为模型: "Import as model",
  已取消: "Canceled",
  已完成: "Completed",
  已用时: "Elapsed",
  已选: "Selected",
  延迟: "Latency",
  "开始下载（多线程加速）": "Start download (multi-threaded)",
  开始转换: "Start conversion",
  "当前所选引擎不可用，请检查上方环境状态":
    "The selected engine is unavailable; check the environment status above",
  所有镜像均无法访问该仓库: "No mirror can reach this repository",
  "把 HuggingFace 权重（FP16/BF16 等）或已有 GGUF 转成 GGUF 模型，内置 Unsloth 转换引擎":
    "Convert HuggingFace weights (FP16/BF16 etc.) or existing GGUF files into GGUF models with the built-in Unsloth pipeline",
  无法访问: "Unreachable",
  "最近下载：": "Recent downloads:",
  未知格式: "unknown format",
  未知精度: "unknown dtype",
  "本地模型目录或 .gguf 文件路径，例如 D:\\models\\Qwen3-0.6B":
    "Local model directory or .gguf file path, e.g. D:\\models\\Qwen3-0.6B",
  "格式转换 · GGUF": "Format Conversion · GGUF",
  检测: "Inspect",
  "正在加载下载任务…": "Loading download job…",
  "正在加载转换任务…": "Loading conversion job…",
  "正在探测镜像…": "Probing mirrors…",
  "用 Unsloth 转成 GGUF": "Convert to GGUF with Unsloth",
  "目标格式（量化）": "Target format (quantization)",
  等待中: "Waiting",
  "等待日志输出…": "Waiting for log output…",
  "粘贴 Hugging Face 模型链接，内置 aria2 自动探测镜像并多线程加速下载":
    "Paste a Hugging Face model link; bundled aria2 probes mirrors and downloads with multi-threaded acceleration",
  线程: "threads",
  解析出的可用链接: "Resolved working link",
  解析镜像: "Resolve mirror",
  "转换 GGUF": "Convert GGUF",
  转换中: "Converting",
  转换失败: "Conversion failed",
  转换完成: "Conversion complete",
  转换日志: "Conversion log",
  "输入已是 GGUF 文件，Unsloth 引擎只处理 HuggingFace 权重目录，请用 llama.cpp 引擎重新量化":
    "Input is already a GGUF file; the Unsloth engine converts HuggingFace weight directories, use the llama.cpp engine to re-quantize",
  输入模型: "Input model",
  "输出文件：": "Output file:",
  输出模型名称: "Output model name",
  输出目录: "Output directory",
  输出设置: "Output settings",
  重新检测环境: "Re-detect environment",
  镜像探测结果: "Mirror probe results",
  下载并安装: "Download & install",
  加速引擎包: "Acceleration engine packs",
  "预装官方 llama.cpp 加速后端（Vulkan 推荐 / CUDA 12.4 + cudart / CUDA 13.5 + cudart / CPU 兜底），开箱即用；未预装时可一键下载安装":
    "Pre-installed official llama.cpp backends (Vulkan recommended / CUDA 12.4 + cudart / CUDA 13.5 + cudart / CPU fallback) work out of the box; one-click download if missing",
  "处理中…": "Working…",
  安装失败: "Install failed",
  安装完成: "Installed",
  当前平台暂无可用的加速引擎包:
    "No acceleration engine packs available on this platform",
  "正在加载…": "Loading…",
  展开日志: "Expand logs",
  收起日志: "Collapse logs",
  "启用云端模型与联网搜索（需登录，对话内容可能发送到云端）。":
    "Enable cloud models and web search (sign-in required; conversations may be sent to the cloud).",
  "有可用更新时自动下载安装包（默认关闭，避免占用带宽和磁盘）。":
    "Automatically download the installer when an update is available (off by default to save bandwidth and disk).",
  "仅手动检查更新，不会自动下载安装包。":
    "Check for updates manually; never download installers automatically.",
  "允许局域网其他设备访问本机 Ollamax 服务（默认关闭，公共网络请勿开启）。":
    "Allow other devices on your LAN to access this Ollamax service (off by default; do not enable on public networks).",
  "存储模型文件的位置。切换目录后请重启推理服务，已有模型不会自动迁移。":
    "Where model files are stored. Restart the inference service after changing; existing models are not moved automatically.",
  "HF 下载保存位置": "HF download folder",
  "HF 镜像下载的文件默认保存到这里，也可在下载页单独修改。":
    "Files downloaded from HF mirrors are saved here by default; you can override per download.",
  "GGUF 转换输出位置": "GGUF conversion output folder",
  "转换生成的 GGUF 文件默认保存到这里，也可在转换页单独修改。":
    "Converted GGUF files are saved here by default; you can override per conversion.",
  "检测到旧目录仍有模型：": "Models still exist in the previous directory:",
  "设置中的目录为最高指令，可将旧模型迁移过来并删除旧目录：":
    "The directory in Settings is authoritative; migrate existing models there and remove the old directory:",
  迁移并删除旧目录: "Migrate and remove old directory",
  "是否把旧目录的模型迁移到新目录并删除旧目录？":
    "Migrate models from the old directory to the new one and delete the old directory?",
  仅切换目录: "Only switch directory",
  "CLI 终端与命令面板": "CLI Terminal & Command Panel",
  "所有 CLI 命令都可以在桌面端直接执行；CLI 命令行也能调用 GUI 的下载、转换、商店、引擎、插件与设置能力。":
    "Run every CLI command from the desktop app, and use GUI features (downloads, conversion, store, engines, plugins, settings) from the CLI.",
  "未找到 ollamax CLI 可执行文件": "ollamax CLI executable not found",
  "快捷操作（不会懂 CLI 语法也能用）":
    "Quick operations (no CLI syntax needed)",
  分类: "Category",
  操作: "Operation",
  直接执行: "Run now",
  填入命令行: "Fill input",
  "CLI 终端": "CLI Terminal",
  暂无运行记录: "No runs yet",
  "运行中…": "Running…",
  停止: "Stop",
  清除: "Clear",
  "等待输出…": "Waiting for output…",
  自动滚动: "Auto-scroll",
  执行: "Run",
  关闭标签: "Close tab",
  "内置控制台适合非交互命令；需要交互式菜单、run 对话或彩色 TUI 时，点「在真实终端打开」唤起 Windows Terminal / PowerShell。CLI 也能调用 GUI 的全部能力。":
    "The embedded console suits non-interactive commands. For the interactive menu, `run` REPL or colored TUI, click 'Open in real terminal' to launch Windows Terminal / PowerShell. CLI also exposes all GUI capabilities.",
  在真实终端执行: "Run in real terminal",
  在真实终端打开: "Open in real terminal",
  "留空直接打开 ollamax 交互式菜单":
    "Leave empty to open the interactive ollamax menu",
};

let current: Language = (() => {
  try {
    const saved = localStorage.getItem(STORAGE_KEY);
    return saved === "en" || saved === "zh" ? saved : "zh";
  } catch {
    return "zh";
  }
})();

const listeners = new Set<() => void>();

export function getLanguage(): Language {
  return current;
}

export function setLanguage(lang: Language) {
  if (lang === current) return;
  current = lang;
  try {
    localStorage.setItem(STORAGE_KEY, lang);
  } catch {
    // Ignore storage failures (e.g. private mode).
  }
  listeners.forEach((fn) => fn());
}

export function subscribeLanguage(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

// Strings in the source are Simplified Chinese. In English mode we translate
// them back using the English source strings captured before localization.
// Technical terms, identifiers and product names are intentionally unchanged.
export function t(text: string): string {
  return current === "zh" ? text : (en[text] ?? text);
}
