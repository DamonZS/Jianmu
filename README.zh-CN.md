<div align="center">

# Jianmu（建木）

### 所有 Agent 的模型，一处搞定。

**一个本地网关，统一管理每个 Agent 的模型、供应商、额度和路由。**<br>
让 Claude Code、Codex、Gemini CLI 等都能用上你能访问的任何模型，<br>
额度用完时，它会悄悄切到你的下一个账号。

[![License](https://img.shields.io/badge/license-MIT-111111)](LICENSE) ![Windows](https://img.shields.io/badge/Windows-0078D4?logo=windows&logoColor=white) ![macOS](https://img.shields.io/badge/macOS-000000?logo=apple&logoColor=white) ![Linux](https://img.shields.io/badge/Linux-FCC624?logo=linux&logoColor=black) ![Docker](https://img.shields.io/badge/Docker-2496ED?logo=docker&logoColor=white)

**[下载](https://github.com/DamonZS/Jianmu/releases)** &nbsp;·&nbsp; **[官网](https://toporeduce.cn)** &nbsp;·&nbsp; **[完整参考](docs/reference.md)** &nbsp;·&nbsp; **[插件](https://github.com/DamonZS/jianmu-commonity)** &nbsp;·&nbsp; [English](README.md) · **简体中文**

</div>

<br>

## Jianmu 适合你吗？

每个 Agent 都把模型写在自己的配置文件里，格式各不相同，key 和 base URL 各管各的。花钱买的订阅只能在一个 Agent 里用。Jianmu 把这些收进一个应用和一个本地网关：

- **任意 Agent 用任意模型**，在一张表里选。Jianmu 按每个 Agent 自己的格式写入它的配置。
- **一个供应商处处能用**：API key、本地模型，或者你登录着的订阅。
- **额度用完也不断**：下一个账号自动接上，路由组还能换到别的模型或供应商。
- **只维护一份**：指令、MCP 服务器和技能只写一次，写进所有 Agent。
- **换个 Agent，不用重讲项目约定**：[盘古记忆](#盘古记忆)让同一项目里的 Agent 共用记忆。

如果你用不止一个 Agent、不止一个供应商或不止一个账号，它就适合你。如果只用一个 Agent、只用它自家的订阅，而且够用，那就不需要它。

## 快速开始

**1 · 安装**。到 [Releases](https://github.com/DamonZS/Jianmu/releases) 下载适合你系统的版本。

**2 · 添加供应商**。打开 Jianmu，进入「供应商」添加。选一个预设并粘贴 key，或者登录一个订阅。我们自己的中转 `https://api.toporeduce.cn` 排在最前。

**3 · 选模型**。在 Agents 页给每个 Agent 选一个模型，开一个新会话就用上了。

其他任何能填 base URL 的工具也都能用这个网关：

```sh
export OPENAI_BASE_URL=http://127.0.0.1:3425/v1
export ANTHROPIC_BASE_URL=http://127.0.0.1:3425
```

## 功能

| | |
| :-- | :-- |
| **供应商与账号** | 多密钥、多账号、订阅桥接、额度读取与自动切换 |
| **网关路由** | 路由组、回退、九种路由策略、请求中间件与会话聚合 |
| **Agent 接线** | 按各 Agent 自己的配置格式写入网关地址，支持漂移检测、干净断开与 WSL |
| **资源库** | 指令、MCP 服务器、技能统一维护，一次写进所有 Agent |
| **插件** | 内置插件可关停；社区插件在独立的 Bun 宿主里运行，工具以 MCP 形式提供给所有 Agent |
| **[盘古记忆](#盘古记忆)** | 自动提取和召回对话中的相关记忆，Agent 也能通过 MCP 搜索、保存和删除记忆 |
| **同步与备份** | 口令加密的配置包，可存到 WebDAV、S3 或 GitHub |
| **四种形态** | 桌面窗口与托盘、`jianmu web`（浏览器或手机）、`jianmu tui`、`jianmu serve`（纯网关） |

`127.0.0.1:3425` 上的网关同时支持 OpenAI Chat、OpenAI Responses、Anthropic Messages 和 Gemini，并在它们之间互相转换。

## 盘古记忆

打开 **资源库 → 盘古记忆**。盘古记忆 2.0 默认在本机查找相关记忆。以下三种用法可以同时使用：

| 想让 Agent 怎么用 | 怎么设置 |
| :-- | :-- |
| 对话时自动想起相关信息 | 在「Agent」页接入建木，选择通过建木调用的模型。「对话记忆」默认开启，网关会为受支持的对话补充相关记忆，并在对话后提取新信息。无需配置 MCP。 |
| 让指定 Agent 主动搜索和保存记忆 | 在「Jianmu Memory · MCP」一行点「应用到 Agent」，勾选 Agent，点「应用」，再新开会话。只改变记忆工具的分配，不切换模型。 |
| 让 Agent 启动时读到记忆摘要 | 在「指令」中选好 Agent，开启「写入 Agent 的指令」。摘要会写入这些 Agent 的指令文件。 |

**试一下跨 Agent 记忆**：给 Claude Code 和 Codex 都启用记忆工具。在 Claude Code 里说「请记住，仅限当前项目：提交说明用中文，首行标明模块」。再用 Codex 打开同一项目，问「查一下项目记忆，提交说明怎么写？」。保存时还可以选择「所有地方」或限定某个 Agent。

- **按需反思**：问「项目约定是什么」时优先参考知识页，普通召回不额外调用生成模型。追问「当初为什么决定这样做」或核对矛盾记忆时，有相关材料才自动反思。反思失败仍可使用检索结果。也可以主动使用「反思」。
- **本地决策模型（可选）**：在「对话记忆 → 记忆模型」中开启。首次使用会下载镜像，需要本机 Docker 和可供容器使用的 NVIDIA 显卡。它帮助识别重复事实、筛选知识页更新，并在证据足够时提前结束反思检索。不可用时继续使用本地规则和原有记忆流程，不会切换到云端决策服务。普通使用无需独显。
- **智能省费**：学习、提取、去重和简单整合优先选低价模型；复杂整合、冲突判断、知识页更新和反思优先选强模型。知识页有新内容时尽量只改相关部分。没有报价时按近期速度选择。「记忆模型」可分阶段指定，或统一手选、切换「自动（最快）」。手选优先，不影响日常编程模型。
- **查看花费**：点「对话记忆」旁的「今日记忆用量」，按用途和模型查看调用、输入输出、缓存命中率与估算费用。缺价调用单独提示。记忆提取、整理和反思仍可能收费；随对话发送的记忆文本计入 Agent 请求。
- **增量学习**：桌面端开启「从对话中学习」后，定时读取已安静 30 分钟的会话。只有助手回复或纯寒暄时不调用学习模型；通常只发送上一轮和新增内容，折叠重复日志、代码，保留批准和纠错。修改设置不会批量补读历史；需要时可点「读取全部未读」。
- **查找与整理**：按意思跨语言搜索、查看来源、更正事实。要停用一条记忆，点「标记为失效」并确认；可在「表格 → 已失效」中恢复。另可开启「从对话中学习」和「每晚整理」，提取候选记忆、合并重复项、归档过时内容。
- **查看回答依据**：用「召回分析」查看命中了哪些记忆，用「反思」基于记忆提问并核对依据。通过记忆图谱、知识页面和心智模型梳理信息之间的联系。
- **管理资料与记录**：文档库支持上传和检索文本、图片、音频、视频。本机共提供 21 个管理入口，可在「记忆工具」中查看会话、实体关系、后台任务、审计日志和模型请求。

首次使用请先配置可用的文本模型并保持联网。建木会自动准备运行环境和本地模型，无需手动安装 Node.js、npm、uv 或 Python。首次下载可能需要几分钟和数 GB 磁盘空间。可在「对话记忆」查看进度；下载失败时点「重试」，已校验的组件会复用，模型可断点续传。「插件」页的「国内镜像」开关可让建木优先使用国内镜像。

记忆库存放在本机。召回内容会占用正常对话的输入额度。学习、提取、整合、反思和知识页面更新可能向所选供应商发送相关内容并产生费用，积压任务也可能在对话结束后继续处理。

## 从源码构建

需要 Go 1.26.8 或更高。

```sh
make build            # 桌面版（本机平台）
make cli              # 无界面版，可交叉编译
make build-release    # 桌面版，前端资源打包成 zip 内嵌
make test             # go vet 与全部测试
make test-ui          # 浏览器回归测试（node --test，需要 Playwright）
make icons            # 重新生成托盘与应用图标
```

Linux 桌面版用 cgo 链接 GTK 3 与 WebKitGTK 4.1，只能在本机原生构建（Debian/Ubuntu：`libgtk-3-dev libwebkit2gtk-4.1-dev libwayland-dev libfontconfig1-dev`）。Windows 桌面版走系统 WebView2，不需要 cgo，可用 `make release-windows` 交叉编译。

## 发布与 CI

| 工作流 | 触发 | 做什么 |
| --- | --- | --- |
| `ci.yml` | push 到 `main`、pull request | 运行 `make test`（`go vet` 与 `go test ./...`） |
| `docker.yml` | push 到 `main` | 构建多架构镜像（amd64 与 arm64），推送到 `ghcr.io/damonzs/jianmu` |
| `release.yml` | push 到 `main`、`v*` 标签 | 确定下一个版本号，按提交生成更新说明，构建所有目标，生成 `SHA256SUMS` 并发布 GitHub Release |

发布产物：

- `jianmu-windows-x64.exe`、`jianmu-windows-arm64.exe`
- `jianmu-macos-x64.dmg`、`jianmu-macos-arm64.dmg`（未公证）
- `jianmu-linux-x64`、`jianmu-linux-arm64`
- Source code (zip) 与 Source code (tar.gz)

产物文件名必须与更新器一致（`internal/update/update.go` 的 `BinaryAsset` 与 `AppAsset`）。

## 更新源

自更新通过 `https://toporeduce.cn/api/latest` 获取版本信息（可用 `JIANMU_UPDATE_FEED` 覆盖）。该接口需要返回：

```json
{
  "version": "0.2.0",
  "notes": "...",
  "url": "https://github.com/DamonZS/Jianmu/releases/tag/v0.2.0",
  "assets": {
    "jianmu-windows-x64.exe": { "url": "...", "size": 123, "sha256": "..." }
  }
}
```

`sha256` 是必需的，缺失的资产会被拒绝安装。

## 文档

- `docs/subsystems/`：各子系统的设计与契约。
- `docs/code-standards.md`：代码约定。
- `docs/reference.md`：完整参考手册（英文）。

## 许可

[MIT](LICENSE)。版权所有 Damon，[toporeduce.cn](https://toporeduce.cn)。第三方组件的许可见 `THIRD_PARTY_NOTICES`，也可在「设置 › 关于 › 开源许可」中查看。
