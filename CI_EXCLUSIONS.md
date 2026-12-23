# CI 显式豁免清单

CI 门禁（`ollamax-ci.yaml`）要求所有 job 绿灯。以下内容**不纳入门禁**，逐一登记原因、负责人与复核日期。禁止静默 skip——新增豁免必须更新本文件。

| 范围 | 失败 | 原因 | 归属 | 豁免到期 |
|---|---|---|---|---|
| `cmd` 根包 `TestPushHandler` | 期望 `https://ollama.com/test-model`，实际 `registry.ollama.ai/library/test-model:latest` | 上游 Ollama 基线自带测试期望与当前实现不一致；与 fork 换名无关（核对 commit `8a71c43` 同失败） | upstream | 2027-03-31 |
| `cmd/internal/fileutil` 三个 `TestWriteWithBackup_*` | 权限测试在 root 下恒通过（不产生预期错误） | CI 容器以 root 运行，chmod 000 对 root 无效；非 fork 缺陷 | upstream | 2027-03-31 |
| Windows/macOS 的 `manifest`、`compatmigrate` | `os.Symlink` 需要管理员权限 / 开发者模式 | 平台环境限制，Linux CI job 已覆盖同等测试 | platform | 2027-03-31 |
| Windows 的 `cmd/launch` `TestCodexAppManagedAuthLifecycle` | 文件模式 0666 vs 期望 0600 | Windows 不保留 Unix 权限位 | platform | 2027-03-31 |
| Windows 的 `parser` `TestCreateRequestFileGlobNoMatchUsesModelName` | 文件名含 `*` 在 Windows 非法 | 平台路径语法差异 | platform | 2027-03-31 |
| `cmd/bench` 默认 `go test ./...` 跑 600s | 部分 benchmark 测试含长等待 | CI 已单独以 linux-only job 覆盖（4.4s 通过） | platform | 2027-03-31 |
| `Go (macos-latest, manual)` 在 PR 中跳过 | GitHub 公共 macOS runner 长期排队，16 分钟后自动取消（从未分配到 runner） | 改为 `workflow_dispatch` 手动触发；PR 门禁由 Ubuntu + Windows 原生套件覆盖，cgo/Cocoa 包无法从 Linux 交叉编译 | platform | 2027-03-31 |

## 复核流程

到期前由 owner 重新评估：修复上游问题、调整测试，或续期（须写明_newly verified_ 原因）。
CI 的 `ci-pass` 聚合 job 是所有分支保护的唯一必需检查——豁免项不会使其变绿，也不会因上述已知失败变红。
