# 引擎插件规范（Engine Plugin Contract）

本项目的推理引擎是可插拔的。Ollamax 主进程（Go HTTP 服务 + 桌面 App）只负责调度，
真正的矩阵运算全部在独立的 `llama-server` 子进程里完成。插件层遵守以下规矩：

## 1. 进程隔离（最硬的一条）

- 插件二进制**永远不在主进程内加载**，只作为独立子进程启动。
- 插件崩溃、卡死、OOM 只会结束该次推理，不会让 `ollamax` 服务或桌面 App 退出。
- 启动参数固定：`--model <路径> --port <随机端口> --host 127.0.0.1 --no-webui --offline`。

## 2. 目录与清单

插件放在以下两个根目录（用户目录优先）：

| 系统 | 用户目录 | 安装目录 |
|---|---|---|
| Windows | `%LOCALAPPDATA%\Ollamax\plugins\engines` | `<安装目录>\lib\ollamax\plugins\engines` |
| macOS / Linux | `~/.ollamax/plugins/engines` | `<安装目录>/lib/ollamax/plugins/engines` |

每个插件是一个子目录，包含：

```
<plugins-root>/<engine-id>/
  manifest.json
  llama-server.exe        (或 Linux/macOS 的 llama-server)
  ggml-*.dll / *.so / *.dylib
```

`manifest.json` 示例：

```json
{
  "id": "llama-b13526-bin-win-vulkan-x64",
  "name": "llama.cpp b13526 Vulkan",
  "version": "b13526",
  "backend": "vulkan",
  "source": "ggml-org/llama.cpp b13526 release",
  "binary": "llama-server.exe"
}
```

- `id` 必须匹配 `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`，不能是 `.` / `..`，不能含路径分隔符。
- `binary` 必须是插件目录内的相对路径；符号链接不允许逃出插件目录。
- 找不到二进制或 ID 非法的插件仍会出现在列表里，但状态是 `invalid`，绝不会被启动。

## 3. 健康检查

- 每次真正使用插件前，运行 `<binary> --version`，超时 3 秒；结果缓存 30 秒。
- 健康检查失败的插件被跳过，自动回退到内置 llama-server。
- 可通过 `OLLAMAX_ENGINE_NO_PROBE=1` 关闭探测（用于离线测试/自动化）。

## 4. 失败熔断

- 启动失败或 `WaitUntilRunning` 超时都会记入 `manifest.json` 的 `failures` / `last_error`。
- 连续失败 3 次后 `auto_disabled=true`，后续所有查找直接回退内置引擎。
- 一次成功加载会清零失败计数。
- 设置页提供「重置」按钮，清除失败状态并重新启用。

## 5. 可插拔

- `List()` 每次都重新扫描目录，安装 / 删除 / 启用 / 禁用**无需重启**主进程。
- 模型与引擎的绑定关系存在 App 设置里，经 `OLLAMAX_MODEL_ENGINES` / `OLLAMAX_DEFAULT_ENGINE`
  传递给后端进程；改绑定后需要重启后端服务（下次启动 App 自动生效）。
- 内置引擎永远作为最后兜底，永远不能被删除。

## 6. 当前随附的引擎

插件使用**稳定 ID**，与上游版本号解耦。更新时只替换目录内容，模型绑定不会失效：

| ID | 后端 | 说明 |
|---|---|---|
| `llama-cpu` | CPU | 通用兜底，无 GPU 可用 |
| `llama-vulkan` | Vulkan | Intel Arc / AMD / NVIDIA 通用 GPU 后端 |
| `ik-llama-cpu` | CPU | ik_llama.cpp，额外 SOTA 量化格式 |

manifest 里的 `release` / `updated_at` 记录当前版本和更新时间。

## 7. 热更新

- `scripts/update-engine-plugins.ps1` 是唯一入口：
  - `-Check` 查看已装版本与上游最新版本
  - `-Engine llama-vulkan` 只更新某个引擎
  - `-Engine ik-llama-cpu -Rebuild` 从源码拉取并重建 ik_llama.cpp
  - 所有更新都先解压到 staging 目录，再原子替换目标目录（旧目录改 `.old` 后删除）
- Ollamax 会**自动检测可执行文件变化**（mtime / 大小）并使健康检查缓存失效，
  所以替换文件后无需重启；设置页的「刷新引擎」按钮可立即强制重新探测。
- 新增引擎只要符合第 2 节的目录/清单约定即可被识别，不需要改 Go 代码——这是
  "解耦 + 快速适配"的核心：上游怎么演进，只影响插件目录，不影响主程序。

## 8. 扩展到其他来源

- CUDA / ROCm / SYCL / OpenVINO 版本的 llama.cpp
- 其他 llama.cpp 分支（如 ik_llama.cpp）
- 未来的新推理引擎（只要实现 llama-server HTTP API）

把解压后的目录放进插件根目录并写好 `manifest.json` 即可，不需要改 Ollamax 源码。
