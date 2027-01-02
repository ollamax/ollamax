# CLI ↔ GUI 功能对等说明

Ollamax 的目标是：**在 CLI 能做的事，在桌面 GUI 里都能做；在 GUI 里能做的事，用 CLI 都能做**，并且两端调用**同一套后端逻辑**，行为与持久化状态保持一致。

## 架构原则

1. **共享后端逻辑** — 目录设置、HF 多镜像解析与下载、GGUF 导入注册、模型目录迁移、模型商店下载等逻辑统一位于跨平台 `localfeatures` 包；GUI 的 HTTP 处理器（`app/ui`）与 CLI 子命令（`cmd/localfeatures*.go`）都是它的调用方。
2. **共享持久化存储**
   - 桌面设置（模型目录、上下文长度、监听开关、自动更新等）读写同一个 SQLite 数据库（`store.Store` 默认路径）。
   - 会话历史读写同一个会话库（`ollamax chats ...`）。
   - 路径偏好持久化在 `~/.ollamax/paths.json`；运行时调优持久化在 `runtime-config.json`；云开关持久化在 `~/.ollamax/server.json`。
   - 插件市场/插件安装状态持久化在 `~/.ollamax/plugins`（`pluginhost`），引擎插件在引擎插件目录（`engineplugins`），因此 CLI 和 GUI 互能看到对方安装/启停的结果。
3. **CLI → GUI 双向入口**
   - 桌面端侧边栏「**CLI 终端**」（路由 `/cli`）内置真实 `ollamax` 命令执行器（后端 `/api/v1/cli/*`），**可直接运行所有 CLI 子命令**（如 `pull`、`push`、`create`、`show`、`cp`、`ps`、`stop`、`run`、`launch`、`hf`、`convert`、`store`、`engines`、`plugins`、`config`、`models`、`chats` 等），并提供无需记语法的快捷表单面板。
   - 为避免与桌面托管冲突，`serve` / `runner` / `gpu-discover` 不在 GUI 内执行（推理服务由 GUI 自动托管）；其余用户命令均支持实时输出、停止（取消）与历史记录。

## 功能对等矩阵

| 能力 | GUI 入口 | CLI 等价命令 |
| --- | --- | --- |
| 对话推理 | 对话页 / `/c/new` | `ollamax run MODEL "PROMPT"`（或在 GUI `/cli` 执行 `run`） |
| 会话历史管理 | 对话侧边栏（新建/重命名/删除） | `ollamax chats list / show / rename / delete`（或 GUI `/cli`） |
| 本地模型列表 / 详情 / 复制 / 删除 | 模型选择器 / GUI `/cli` 快捷面板 | `ollamax list`、`show`、`cp`、`rm`（或 GUI `/cli`） |
| 运行中模型 / 停止模型 | GUI `/cli` 面板 | `ollamax ps`、`ollamax stop MODEL` |
| 从 Registry 拉取 / 推送 / Modelfile 创建 | GUI `/cli` 面板 | `ollamax pull / push / create` |
| 启动集成工具（Claude/Codex/OpenClaw 等） | 应用页 `/connect`、GUI `/cli` `launch` 面板 | `ollamax launch INTEGRATION` |
| ModelScope 模型商店搜索 / 查看量化 / 下载 | 模型商店 `/store` | `ollamax store search [Q]`、`store files REPO`、`store download REPO --quant Q` |
| HF 镜像探测 / 文件列表 / 多镜像下载 | HF 镜像下载 `/hf` | `ollamax hf resolve URL`、`hf files URL`、`hf download URL --gguf`（支持 `--dest`、`--files`、`--connections`） |
| HF 下载完成后导入为模型 | `/hf` 页面「导入为模型」 | `ollamax hf download URL --gguf --import` 或 `ollamax import FILE.gguf` |
| 本地 GGUF 导入 | 转换页导入卡片 / `POST /api/v1/models/import-gguf` | `ollamax import FILE.gguf --author A --name N [--replace]` |
| GGUF 转换环境检测 / 检查 / 转换 / 自动导入 | 转换页 `/convert` | `ollamax convert status`、`convert inspect PATH`、`convert run INPUT --quant q4_k_m [--import]` |
| 自定义 HF 下载目录 / 转换输出目录 | 设置页 / 下载与转换页路径框 | `ollamax config paths` / `ollamax config paths set --hf-dir DIR --convert-dir DIR` |
| 引擎插件列表 / zip 安装 / 启停 / 删除 / 重置 / 刷新 | 设置页「推理引擎插件」 | `ollamax engines list / install-zip / enable / disable / remove / reset / refresh` |
| 官方 llama.cpp 加速引擎包安装 | 设置页「加速引擎包」 | `ollamax engines packs` / `ollamax engines install-pack ID` |
| 市场插件目录 / 安装 / 卸载 / 启停 / 设置 | 插件商城 `/plugins` | `ollamax plugins market / installed / install / uninstall / enable / disable / settings-get / settings-set` |
| 桌面设置（模型目录、上下文、监听等） | 设置页 | `ollamax config show` / `ollamax config set --models DIR --context-length N ...` |
| 运行时参数（监听端口、API Key、并发、keepAlive） | 设置页运行时配置 | `ollamax config runtime` / `ollamax config runtime set --json '{...}'` 或参数 |
| 云端功能开关 | 设置页「云端」开关 | `ollamax config cloud` / `ollamax config cloud-set --enabled=true\|false` |
| 模型目录迁移（复制+校验+可选删旧） | 设置页模型目录迁移提示 | `ollamax models migrate --from DIR --to DIR [--delete-source --yes]` |

## 使用注意

- CLI 的长任务（`hf download`、`store download`、`convert run`）默认在**前台执行并显示实时进度/日志**；按 `Ctrl+C` 会安全暂停/取消并保留断点（`.aria2` / `.state.json`），重跑同一命令即可续传。
- `import`、`hf download --import`、`convert run --import`、`store download` 需要本地推理服务在运行；若未运行，CLI 会自动后台拉起 `ollamax serve`（并按桌面设置写入 `OLLAMAX_MODELS` 与云端开关）。
- 在桌面 GUI 的「CLI 终端」执行 `run` 或 `launch` 会打开对应外部工具；桌面聊天界面本身仍是最佳交互对话入口。
