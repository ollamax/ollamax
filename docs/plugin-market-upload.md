# Ollamax 插件商城：数据结构与 Web 上传规范

面向官网 / Web 团队（社区插件上传页面）。Ollamax 桌面端直接从魔搭公共数据集读取商城索引与插件包，不需要独立服务器。

## 1. 存储位置（ModelScope 数据集）

- 数据集：`jfjijiogkijijg/ollamax-plugins`（公开，匿名可读）
  - 页面：<https://www.modelscope.cn/datasets/jfjijiogkijijg/ollamax-plugins>
  - 客户端内置索引 URL：`https://www.modelscope.cn/datasets/jfjijiogkijijg/ollamax-plugins/resolve/master/index.json`
  - 插件包 URL：`https://www.modelscope.cn/datasets/jfjijiogkijijg/ollamax-plugins/resolve/master/packages/<file>.7z`
  - 列文件 API：`GET https://www.modelscope.cn/api/v1/datasets/jfjijiogkijijg/ollamax-plugins/repo/tree?Revision=master&Root=<dir>`
    → `{"Code":200,"Data":{"Files":[{"Path","Name","Size","Sha256",...}]}}`
  - 单文件 API：`GET https://www.modelscope.cn/api/v1/datasets/jfjijiogkijijg/ollamax-plugins/repo?Revision=master&FilePath=<path>`（200，直接返回内容；`resolve/master` 地址会 302 到 CDN，跟随即可）

数据集目录：

```
index.json                 # format 1 市场索引（唯一事实源）
packages/<id>-<version>.7z # 插件包（7z 压缩），id 中的 "/" 换成 "-"
README.md
```

写入需要 ModelScope Access Token（`ms-...`，属于数据集所有者）。**token 只能放在服务端**（或本地脚本），不得出现在浏览器页面/前端源码里。

上传方式（任选）：

- Python SDK（推荐）：`pip install modelscope_hub`，然后
  `HubApi(token=...).upload_file(repo_id, "dataset", local_path, "packages/x.7z")` /
  `HubApi(token=...).upload_folder(repo_id, "dataset", folder_path)`（自动走 LFS）。
- 魔搭网页上传，或 `git lfs clone https://www.modelscope.cn/datasets/jfjijiogkijijg/ollamax-plugins.git` 后 push。

## 2. 插件包（`.7z`）

- 7z 压缩（文件头 `37 7A BC AF 27 1C`）。解压后根目录必须有 `ollamax.plugin.json`；用唯一顶层目录包一层也允许。
- 文件名：`packages/<owner>-<name>-<version>.7z`，例如 `ollamax-ui-demo-1.0.0.7z`。
- 上传端校验（与客户端一致，源实现见 `pluginmarket` / `plugininstall`）：
  - 包内 manifest 的 `id`、`version` 必须与索引条目一致；`entry` 指向的文件必须存在；
  - 解压路径安全：禁止绝对路径、`..`、反斜杠、盘符、符号链接/特殊文件；
  - 计算 `.7z` 文件的 SHA-256（小写 hex），写入索引的 `source.sha256`；
  - 客户端上限：下载 ≤ 256 MiB、解压总量 ≤ 1 GiB、单文件 ≤ 256 MiB；建议单包 < 50 MB。

本地打包命令（Ollamax 仓库自带）：

```sh
go run ./cmd/ollamax-market pack --dir <插件目录> --out packages/<id>-<version>.7z
# 输出 sha256，填入 index.json
```

## 3. `ollamax.plugin.json`（manifest）

必填：`id`、`name`、`version`、`capabilities`（至少一个）、`entry`、`engines.ollamax`。
可选：`description`、`permissions`、`license`、`homepage`、`author`、`contributes`。

| 字段 | 规则 |
| --- | --- |
| `id` | `^[a-z0-9][a-z0-9-]*(/[a-z0-9][a-z0-9-]*)?$`，≤128 字符，如 `ollamax/ui-demo` |
| `version` | 3 或 4 段数字版本号，如 `1.0.0`、`0.0.0.1` |
| `capabilities` | `tool` / `skill` / `mcp` / `sandbox` / `engine` / `ui`，不可重复 |
| `permissions` | `net:loopback` / `net:outbound` / `fs:readonly` / `fs:workspace-write` / `process:spawn` |
| `entry` | 包内相对路径（无 `..`、无前导 `/`、无反斜杠），对应文件必须存在 |
| `engines.ollamax` | 版本范围表达式，如 `*` 或 `>=0.0.0.1 <1.0.0` |

### UI 扩展点（`contributes`，需要 `capabilities` 含 `"ui"`）

```json
{
  "contributes": {
    "ui": {
      "pages": [
        { "id": "demo", "title": { "en": "UI Demo", "zh": "演示" }, "icon": "✦", "entry": "ui/page.html" }
      ],
      "styles": [{ "id": "amber", "path": "styles/amber.css" }]
    },
    "settings": [
      {
        "id": "general",
        "title": { "en": "Settings", "zh": "设置" },
        "description": { "en": "…", "zh": "…" },
        "entry": "ui/settings.html"
      }
    ]
  }
}
```

- `title` / `description` 可以是字符串（视为英文）或 `{ "en": "...", "zh": "..." }`（必须含非空 `en`，否则用字符串）。
- 条目 `id`：`^[a-z0-9][a-z0-9-_]{0,63}$`；每类最多 16 项，同类型 id 不可重复。
- `entry` / `path` 必须是指向包内文件的干净相对路径；`icon` ≤ 8 字符（如 emoji）。
- `ui.pages` → 客户端侧栏入口（沙箱 iframe 页面）；`settings` → 设置页分区；`ui.styles` → 启用时注入全局 `<link rel="stylesheet">`。

### 插件 UI 与宿主的桥接（postMessage）

插件页面以 `<iframe sandbox="allow-scripts allow-forms">` 加载（opaque origin）：不能访问宿主 DOM / Cookie，也不能联网（页面 CSP `connect-src 'none'`）。
页面通过 `parent.postMessage({ source: "ollamax-plugin", ... }, "*")` 通信：

| 方向 | 消息 |
| --- | --- |
| 插件 → 宿主 | `{type:"ready"}` |
| 插件 → 宿主 | `{type:"resize", height:<px>}`（宿主据此调整 iframe 高度） |
| 插件 → 宿主 | `{type:"settings:get"}`（宿主动作：回发 `settings` 消息） |
| 插件 → 宿主 | `{type:"settings:set", values:{...}}`（保存到插件设置存储后回发 `settings`） |
| 宿主 → 插件 | `{type:"init", pluginId, mode:"page"|"settings", locale:"zh"|"en", theme:"light"|"dark", settings:{...}}` |
| 宿主 → 插件 | `{type:"settings", settings:{...}}` / `{type:"error", message:"..."}` |

宿主发出的消息都带 `source: "ollamax-host"`。样例见数据集中的 `ollamax/ui-demo`（页面 + 设置分区 + 样式）。

## 4. `index.json`（format 1）

```json
{
  "format": 1,
  "title": { "en": "Ollamax Plugins", "zh": "Ollamax 插件商城" },
  "description": { "en": "…", "zh": "…" },
  "metadata": {
    "categories": {
      "ui": { "title": { "en": "UI & Themes", "zh": "界面与主题" } }
    },
    "labels": { "featured": { "title": { "en": "Featured", "zh": "精选" } } }
  },
  "plugins": [
    {
      "name": "ollamax/ui-demo",
      "title": { "en": "UI Demo Plugin", "zh": "UI 演示插件" },
      "description": { "en": "…", "zh": "…" },
      "author": "Ollamax",
      "homepage": "https://github.com/ollamax/ollamax",
      "metadata": { "category": "ui", "labels": ["featured"] },
      "versions": [
        {
          "version": "1.0.0",
          "publishTimestamp": 1798290000,
          "source": {
            "type": "https",
            "url": "https://www.modelscope.cn/datasets/jfjijiogkijijg/ollamax-plugins/resolve/master/packages/ollamax-ui-demo-1.0.0.7z",
            "sha256": "<64 位小写 hex>"
          },
          "engines": { "ollamax": "*" }
        }
      ]
    }
  ]
}
```

强制校验规则（客户端解析时会拒绝，源实现 `pluginmarket.ValidateIndex`）：

- `format` 必须为 `1`；`title` 必须含非空 `en`（`description` 可选，规则相同）；
- `plugins` 非空；`name` 合法且唯一；`versions` 至少 1 个且版本号唯一；
- `source.type` 为 `https`：`url` 必须 `https://`、无凭据、无 `#fragment`；`sha256` 为 64 位小写十六进制；
- `engines.ollamax` 为合法版本范围（空字符串/`*` 均可）；
- `metadata.category` / `metadata.labels` 必须先在顶层 `metadata` 中声明；
- `publishTimestamp` 为正整数（Unix 秒）；
- 未知字段会被忽略，不认识的 `source.type` 会报错。

## 5. 建议的 Web 上传流程（给官网「提交插件」页面）

1. 表单收集：插件 `id`、名称、描述、作者、分类、可选图标、插件 `.7z` 包（或先让作者用 `ollamax-market pack` 在本地打包）。图标可用 `data:image/png;base64,...`（≤32 KiB）或 https URL。
2. 服务端（Node/Python/Go 均可，token 只在此处）：
   - 校验包为 7z、解压检查越界路径与符号链接，解析 `ollamax.plugin.json`，确认 `id`/`version` 与表单一致、`entry` 存在；
   - 计算 `.7z` 的 SHA-256；
   - `upload_file` 上传到 `packages/<file>.7z`；
   - 读出当前 `index.json`，把该版本的条目插入/更新（保留其他插件），更新顶层 `metadata` 如需新增分类；
   - 用 `ollamax-market verify index.json`（或等价校验）确认通过后，`upload_file` 覆盖 `index.json`；
   - commit message 建议：`Add <id> <version>` / `Update <id> <version>`。
3. 桌面端有 5 分钟目录缓存；用户点「刷新」即可立即看到。
4. 所有写入都只经过同一数据集，无需额外后端、数据库或 CDN。

> 安全提醒：上传端应限制包体积（建议 ≤ 50 MB）、拒绝同名版本覆盖（或显式要求版本号递增）、保留操作日志。不要把 ModelScope token 暴露给浏览器。
