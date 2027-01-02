# Notes for coding agents

默认只抽查本次改动的关键路径，减少测试时间；除非用户另有要求，不跑完整回归。

## 盘古记忆 2.0（2026-12-28）

决策模型只在本机运行，用户明确开启后才准备官方容器；不开发付费云端决策或供应商 Batch API。没有 Docker、独显或模型不可用时保留本地规则和原有记忆流程。普通召回继续本地重排，既有生成任务仍由用户选择的建木供应商完成，不以付费决策接口兜底。

降低费用不得停用盘古记忆的自动提取、召回、整合或后台任务。桌面「从对话中学习」保留用户开关和定时运行，按会话增量处理，设置变更不立即补读全部历史。记忆模型的非流式请求若收到流式回复，须在本次请求内聚合，不能将流式数据当作完整 JSON 触发重复推理。见 [盘古记忆](docs/subsystems/memory.md#pangu-memory)。

记忆模型默认「智能省费」：学习、提取、分类、去重与无冲突的单条新事实整合优先低价，复杂整合、冲突判断、知识页更新和反思优先能力。价格未知不等于免费。保留「自动（最快）」和原手选；分任务指定优先于记忆通用模型，桌面学习和整理已有的手选仍优先。不改日常 Agent 模型，不用付费调用分辨任务或测速。

普通召回只查本机，项目背景优先知识页，历史决策、矛盾或深度反思有依据才自动升级，失败回退检索；保留用户主动反思。知识页按水位增量编辑，不确定的新事实交模型判断。无会话头时只认明确的会话 ID 或可核对的已完成历史，缓存键不能当会话 ID。今日记忆用量按需读取网关账本，区分七种用途、缺价和未报告缓存，不把模拟降幅当用户账单。

首次启动由网关自动准备依赖，不要求用户预装 Node、npm、uv 或 Python。复用可用工具和已校验的缓存，缺失时下载到建木缓存，不改系统 PATH。启动模型需校验、断点续传并支持国内镜像；安装与服务就绪分开计时。验证须覆盖无工具空缓存首装和断网缓存重启，不能只用开发机的已安装环境。

中英文 README 统一用「盘古记忆 / Pangu Memory」介绍用户功能和入口，不提及底层记忆引擎名称。

路由图、请求详情和托盘将内置来源 `hindsight`、`memory` 显示为「盘古记忆」和建木双环。保留原始 Agent ID、用量归属和自定义网关 Key 名称。

Agent 引用盘古记忆时统一署名 `🧠 盘古记忆`，保留页面名和正文。知识页搜索对外只列出 `jianmu_search_pages`，提示词和刷新提醒用同名。旧名 `hindsight_search_pages` 仅用于兼容已有调用、权限配置和内部接口。路由不得一直缓存服务启动前的工具清单。对话记忆的 `/health` 只表示就绪，不能据此停机；用 `/health/live` 区分服务存活与持续失联。启动失败可沿用当前模型立即重试。

「应用到 Agent」只分配 `jianmu-memory` 工具，不改变网关接入、模型或指令摘要。管理界面用建木双环、字标和仓库链接，更新时也要覆盖旧缓存。「标记为失效」是需要确认的操作；只有已失效记录才显示「恢复」。换标和改文案不得改写用户记忆、实体或标签。

完整管理入口见 [逐项核对表](docs/subsystems/pangu-console.md)。盘古记忆按需启动并内嵌原版 Hindsight 1.4.1 控制台，连接当前网关的本机引擎，不接管独立的 9999 服务。更正、失效和撤销用来源库及事实 ID 回写，不修改同名建木记忆。观察是派生数据，不按事实编辑。不要为测试开启用户库的审计、防护、Webhook 或改动真实记忆。

见 [盘古记忆](docs/subsystems/memory.md#pangu-memory)。资源库的「记忆」标签直接改名「盘古记忆」，保留 `memory` 标识。页内「对话记忆」默认开启，尊重手动关闭。合并建木生效记忆与原版 Hindsight 的召回、搜索，不迁移旧数据。建木记忆按全局、当前项目、当前 Agent 隔离；共享访客不读本机记忆。保持 `hindsight.json`、MCP 工具名及接口兼容。启用后所有受支持的网关对话统一处理，Hindsight 故障时仍使用建木记忆并放行，不改变供应商重试。建木管理本机服务，提取走建木供应商。不得把注入内容或记忆提取请求回写为新对话。

## Artifacts CLI ordering (2026-12-18)

Release `50300481733`: `PublishPage` records milliseconds and `List` breaks
ties by ID. In `TestArtifactsCommand`, advance the virtual clock between
publishes to test newest-first order. Keep CLI discovery outside `synctest`.

## macOS release runners (2026-12-28)

Release `49533372241` twice lost the hosted ARM64 job before any step ran.
Releases `52291981166`, `52313357797` and `52318903088` lost an Intel
runner before checkout too. Compile the icon and both DMGs on one
`macos-15-intel` runner. Retry allocation once only for a cancelled job
without a checkout result, never for a workflow cancellation or build error.
Use `make app APP_GOARCH=amd64` or `APP_GOARCH=arm64`, keep `assetpack`
native and check each app with `lipo`. Verify and upload each DMG separately.

## Release uploads (2026-12-29)

Release `52325282832` built all six packages but the Windows x64 upload
failed, leaving a draft. Upload one file at a time and retry only missing
or mismatched draft assets. Compare GitHub's uploaded SHA-256 digests with
the build outputs, including `SHA256SUMS` itself, before publishing.

## Release 跨年检查（2027-01-02）

Release `53244474770`：DeepSeek 官方 API 的峰谷估价依赖 `internal/catalog/peak.go` 中的中国节假日表。每年公布下一年安排后补表，保留年度检查。2027 年依据[国办发明电〔2026〕10 号](https://www.gov.cn/zhengce/zhengceku/202611/content_7085102.htm)。记忆整理测试中的笔记日期取自保存记录的 `Created`，不要写死测试运行年份。

## Antigravity desktop on Windows

Detect the desktop app (`antigravity`) via its registered executable and
version (2.15+), even before first sign-in. `agy` is a separate CLI. The
shared `.gemini` folder alone does not establish that the app is installed.

## Cursor desktop (2026-12-15)

Use Private Inference (`cursor-local`) for local desktop routing, not the
standard editor's public base URL override. Keep `cursor` for the CLI and
the retired Cursor subscription in its plugin. The Windows 3.34.23 installer
from Cursor's local channel is labelled Grok Build Private Inference.
When only the standard editor is installed, show Cursor with the Private
Inference download action. Do not offer routing until the private build
is detected; when both exist, show only the private desktop row.
`displayBrand: grok-build` changes the desktop label even when `nameShort`
is still Cursor. The `grok` agent is Grok Build CLI: its connected state
does not describe the desktop model picker.
See [agent wiring](docs/subsystems/agent-wiring.md#cursor-desktop).

## Gateway retry regression (2026-12-14)

Release run `49131864894` exposed Go's `readfrom → write` wrapping on Linux.
Treat the nested write as a write failure, not `readfrom` alone: the source
body can fail too. Never replay a completed write. Regression coverage:
`TestReadFromWriteResetIsClosedBeforeSent` and `TestReusedConnectionResetMidBodyIsSentAgain`.

## Magpie sync baseline

The 2026-12-03 feature port to Jianmu `main` is recorded in
`83df5dc4f0df3e929a2ea7cb0acd07a6ee6709f2`. The upstream review ended at
`yetone/magpie` `54ebb8b1670236fa7b66305683d4f98fefc4dd58`. Its reference
release `v0.1.5490` points to `324354d623935947c9ef9c3bf8ae4a613ad13202`.
For the next sync, compare upstream changes after `54ebb8b` with Jianmu's
current `main` and check outstanding feature gaps against the earlier
port. The port covers selected features within that upstream range.

Artifact speech port (2026-12-03): `bfa5d311` TTS and `4b5d123f`
dictation use separate shell/page HMAC tokens, loopback-only routes and the
existing opaque page CSP. Speech uses the `artifacts` agent and synthetic
microphone/local vendor fixtures in tests. The bounded shell bridge exposes
`toPage`, `on`, `onLoad`, `grants` and `permission(name, readGrant, renderRow)`;
file access lives in a separate module, initialized as
`setupArtifactFiles(C, bridge)`. Preserve neighboring agents' exact hunks.
No commits, pushes or subagents for this port.

Speech verification: artifact package 53 tests and focused gateway 35 tests
passed; Windows/Linux `go vet -tags nogui` and package builds passed. Browser
speech/dictation tests passed 25 with 9 explicit Windows WebKit media skips;
project file shell integration passed Chromium and WebKit after its fixture
declared UTF-8. Removing the two speech routes with a Go overlay made both
successful-request tests fail with 404, and restoring them passed. Race
verification needs CGO and a C compiler, unavailable on this host. Browser
tests use cached Playwright via NODE_PATH and run with test concurrency 1.

Non-Artifacts regression repair (2026-12-03): owns
`internal/agent/desktopapp.go`, `internal/appdir/join_test.go`,
`internal/gui/plugins_agents_test.go`,
`internal/gui/sessions_gateway_keys_test.go` and
`internal/usage/session_provider_test.go`. Windows installer registry
discovery must respect `proc.Isolated`, including outside agent's TestMain.
Desktop session fixtures use named Data/ThreeP folders, not positions in
DesktopDataDirs (Windows also lists Mode). Allocation checks account for
Windows Getenv's allocations; joined paths still add none. Gateway stats
tests keep a stable local date, allowing steady's missing-file retry waits.
Use temporary HOME and pinned jianmu-port-go-cache. No commit/push/delegation.
Verification: all five named regressions reproduced before the fixes;
DesktopSessionAccountMetadata and both appdir tests passed three repetitions,
then full usage/appdir packages passed (70.643s/0.920s). Windows/Linux nogui
vet passed for usage/appdir; formatting and focused diff checks passed.
CLI/GUI post-fix execution is blocked by concurrent Artifacts compilation:
`internal/artifact/store.go:348` refers to undefined `ErrInvalid`. Do not
claim those three tests green until rerun after that separate fix.

Project Claude plugins port (2026-12-03): upstream `0417417e5` and the
strictly required project subagent file sync from `4431e31f`. A project's
`Plugins` adds the existing bundle's skills, servers, subagents and hooks
for selected agents without changing its own item sets, project instructions,
Commands/Rules or plugin identity. Hook ownership is entry based; subagent
ownership is hash based. Preserve the shared hook writer and Codex trust
rekeying. GUI uses `projects/plugin`; CLI uses
`jianmu library project plugin <dir> <name> <agents|none>`.
Use `GOCACHE=D:\Project\Jianmu\.git\jianmu-port-go-cache`.
Do not commit, push or start subagents for this port.

Project plugin verification: 11 project plugin/subagent Go tests passed;
project plugin CLI/API, project instructions CLI/API and Commands/Rules API
passed. Library compatibility checks for instructions, project scope,
plugin lifecycle, Hooks, Commands and Rules passed. Windows and Linux
`go vet -tags nogui` passed for library/cli/gui; gofmt and focused diff checks
were clean. UI: project plugins passed all five languages at 1100/420px in
Chromium and WebKit; Commands passed again with sequential UI execution.
Project instructions, Rules and Claude marketplace UI passed in both engines.
A temporary Go overlay disabling plugin component merging made
`TestProjectPluginRouterKeepsProjectScope` fail with no project server;
the real implementation passed. Logs are in
`C:\Users\Damon\AppData\Local\Temp\jianmu-project-plugin-verification`.
Broader checks exposed `TestLibraryProjectCmd` detecting extra `dsh`, and
`TestPluginAgentMissingSaysSo` expecting slash paths on Windows. Neither
unowned test was changed. No full suite, executable build, deployment,
restart or real agent plugin session was performed.

Artifact runtime/assets/rooms port (2026-12-03): owns `internal/artifact`
runtime.go/runtime.js, caps.go, db.go, assets.go, svg.go, share_data.go,
share_assets.go, and gateway artifacts_api/assets/data/room. Based on
upstream 54ebb8b (a02ad666, e9e65440 and runtime predecessors).
Aquinas owns app/browser-install and shell files; runtime injection is in
artifactPage, with exact db/events/live/upload/assets routes before its
catch-all. Preserve those routes when changing shell dispatch. This slice
serves db/assets/room/user; other recognized capabilities resolve
null until their backend and viewer permission paths are ported.
Keep explicit JIANMU_SHARE_SITE, saved-site binding (including background
asset sync and owner links), no sharing redirects, local-only MCP/runtime,
navigation-only page tokens and opaque page origins. No commit/push/subagents.

Runtime verification: artifact package 49/49; Gateway Artifact/Assets/key-slot
18/18; GUI/CLI Artifacts 4/4; Windows and Linux nogui vet and package build
passed for artifact/gateway/gui/cli. Browser runtime 14/14, room 8/8 across
Chromium/WebKit; explicit sharing plus owner menu 10/10 across five languages
and both engines. Site shares/live/livedb 54/54. Temporary Go overlays disabling
asset-delete synchronization and accepting uppercase room topics failed the
intended assertions; restored source passed. Tests use testenv temporary homes
and GOCACHE D:\Project\Jianmu\.git\jianmu-port-go-cache.
Read-only route inventory passed after the concurrent owner classified
GET /v1/jianmu/recent. The earlier combined browser run had two additional
WebKit page timeouts (English empty/Library-off, Japanese list); both passed
on focused rerun. No clean full combined GUI run is claimed.
CGO is disabled: race tests were not run. No live share, deployment, restart
or release executable was produced. Runtime browser tests use fixture APIs;
their sample/self tests do not mean those backends are enabled in Jianmu.

Claude marketplace port (2026-12-03): upstream
`243c9e19827fd4d94327c17ca090f0dd67a5797f`, owned by `market_claude*`,
the Library marketplace route/client/translations and its CLI route name.
Keep `market_claude.json` byte-identical to upstream blob
`49691e49b29e646f7c17dcf179d5acc7ac3f001e` (317 entries, 304 installable).
Reuse Library installation and preserve native Codex/Claude flows and
Jianmu's existing community mirror. See `docs/subsystems/library.md` for
cache behavior and provenance. No commits, pushes or subagents. Tests use
`GOCACHE=D:\Project\Jianmu\.git\jianmu-port-go-cache` and temporary homes.

Marketplace verification: six ClaudeMarket and four China tests passed;
11 focused Library/native Codex checks passed with no skips, using real
Codex CLI 0.173.0 in its temporary home and OpenSSL on PATH. GUI marketplace
plus new-skill/native Codex regression passed 34/34 across Chromium/WebKit;
existing Claude plugin and Pi market UI checks passed in both engines.
Library GUI API tests, CLI route parity, core budget, Windows/Linux focused
vet and Windows/Linux nogui builds passed. Evidence, screenshots, logs and
local validation binaries are under
`C:\Users\Damon\AppData\Local\Temp\jianmu-claude-market-evidence`.
Full Library tests are not green: `TestCodexOffKeepsAppsOwnConfig/imported`
lost existing app-owned node_repl env keys, and the package hit its six-minute
timeout while running `TestCheckStdio`. Broader GUI Go tests reported Kimi's
Windows path assertion; global i18n reported other tasks' duplicate/shared
and missing keys. Do not describe these broad checks as passing. Native
inventory is an array; browser fixtures must answer `/api/library/native`
with `[]`, not their default `{}`. No live user configuration was changed.
Shared MCP/skill category regression: Chromium 10/10; WebKit 10/10 after
correcting that fixture response. Both engines covered all five languages.

Library commands/rules port (2026-12-03): port `91d27452b` and `3132fa1cd`
as cross-agent Library items, including desktop save/view/agent selection,
hash-based file ownership, backup and WebDAV carry. Preserve Jianmu branding,
existing instruction sets and project instructions. Commands support Claude,
OpenCode, Pi, Gemini, Qwen and Droid; Codex and WSL are unsupported as upstream
documents. Rules support Claude, Cline and Kiro CLI; scoped rules are not
written to Cline. Other tasks own Artifacts, memory and their tab wiring.
Do not commit, push or start subagents. Use
`GOCACHE=D:\Project\Jianmu\.git\jianmu-port-go-cache` for verification.

Library verification: focused `TestCommand|TestRule|TestSubagent` passed;
`TestLibraryCommandsAndRulesAPI` and `TestLibraryCommandsRulesSyncParts`
passed. Commands/rules GUI: 24/24 across Chromium/WebKit, five languages,
420px/1100px. Sidebar groups: 16/16; Hooks, Subagents and loading tests
passed in both engines. Windows/Linux focused nogui vet passed. A temporary
Go overlay breaking Claude's positional argument conversion made
`TestCommandsWordsByPlace` fail; the unchanged implementation passed again.
Global i18n guards report unrelated Artifacts/usage/routing/profile strings;
CLI route parity reports `GET /api/sessions/said` without a command mapping.
Both Windows desktop and nogui builds succeeded (temporary executables under
`C:\Users\Damon\AppData\Local\Temp\jianmu-library-{desktop,port}.exe`).
The full library/davsync/backup run was interrupted after library and davsync
each reached the eight-minute timeout: library also failed
`TestCodexOffKeepsAppsOwnConfig`; timeout stacks name
`TestWorkBuddyInstructionsUnreadFileIsLeftAlone` and
`TestProviderKeysPreserveOtherSecretsSync`. Backup had no reported result.
No live agent or native desktop interaction, deployment, commit or push.

Artifacts integration (2026-12-03): port local publishing from Magpie
e4b7c9bf and explicit sharing from b2177219. Local content stays local until
the user configures `JIANMU_SHARE_SITE=https://usejianmu.ai` and shares from
the GUI or CLI; MCP has no share tool. Preserve loopback-only access, opaque
origin CSP and existing gateway authorization. Own `internal/artifact`,
Artifacts gateway/CLI/Library/GUI paths and minimal wiring. Do not commit,
push, deploy, or start subagents for this task. See
`docs/subsystems/artifacts.md` for the implemented contract.

When delegating Jianmu work, do not select `gpt-6-astra` for subagents.

Artifacts browser install port (2026-12-03): `d220dc2e` app manifest,
title-derived PNG icons, navigation-preload worker/offline page, Library's
Install as app action and five-language install flow are adapted. The new
viewer shell owns installation and frames the existing sandboxed content;
it adds no document API, shell token or page permissions. Pinned versions
do not install. Preserve existing local publish/share configuration,
gateway authorization and content CSP. A late browser install offer
upgrades the fallback help dialog instead of leaving an unusable prompt.
Owned files are artifact app/shell sources/tests, gateway install handlers
and focused tests, exact Library install action/translations/test hunks,
and the browser viewer/install documentation. Concurrent page runtime,
database, assets and room ports are separate work; retain their changes.

Install verification: six focused Go app/shell/gateway tests and targeted
nogui vet passed. Browser install tests passed 18/18 in Chromium/WebKit;
the explicit late-offer regression passed 2/2. Artifacts page tests passed
50/50, then the updated Library install/menu flow passed 10/10 across both
engines and five languages. The first install run exposed the late-offer
WebKit failure before the fix. Windows nogui build succeeded at
`C:\Users\Damon\AppData\Local\Temp\jianmu-artifact-install.exe`.
A wider concurrent Go run was not green: TestArtifactPageStore,
TestArtifactPageEvents, TestArtifactDataTool and
TestArtifactsPublishAndUpdate failed on runtime assertions or Windows
database cleanup. This is not a whole-tree verification claim. No OS-level
app installation, deployment, restart, commit, push or subagent was run.

## Subsystem design and review

Memory import port (2026-12-03): cab9c8ae/dde6bd62 plus cross-session
confirmation and Keep from 92f73f2e are adapted to this checkout's JSON
memory store, without the upstream Markdown storage migration. Owned scope:
memory/claudemem/memdistill, their GUI handlers and tests, exact Library
Memory tab/translations hunks, route registration and test environment
registration. Preserve other tasks' Library changes. Use temporary homes
for tests and GOCACHE `D:\Project\Jianmu\.git\jianmu-port-go-cache`.
Do not commit, push, deploy or start subagents for this port.

Memory port verification: full memory, claudemem and memdistill package
tests passed; focused GUI ClaudeMem/Distill/Dream/Memory tests passed,
including older-import activation when the memory worker starts. Import
and Keep UI tests passed in Chromium and WebKit, all five languages at
980/420; existing Memory UI regression passed in Chromium. Windows/Linux
targeted vet and gofmt passed. Overlay regressions deliberately restoring
candidate imports and disabling cross-session confirmation failed with
behavior assertions, then passed without overlays. No real store was read.
Whole-tree checks are not clean: CLI route parity reports unowned
`GET /api/sessions/said`; global i18n reports other pages' missing/shared
keys; the latest executable build fails in provider/concurrency.go because
Provider.MaxSessions is absent in the shared checkout. No executable was
produced. CGO is disabled, so race tests were not run. Desktop worker
startup is retained; web/serve background worker lifecycle was not ported.

Timed account pauses port (`7dca4939`): preserve `offUntil` with the account's
off/paused state through discovery, deduplication, sign-in and switching.
Manual on/off clears the timer. CLI startup registers `KeepTimedOffWoken`
through `gateway.WhileServing`; preserve that hook when integrating gateway
changes. This port leaves `internal/gateway/gateway.go` to its integration
owner. Do not overwrite other agents' hunks, commit, push or start subagents.

Daily updates follow `toporeduce.cn/api/latest?channel=daily`. Qualification
uses the exact tag commit's successful Release run and actual test job,
not PR-only CI. Preserve Jianmu's update defaults and platform packagers;
Docker promotes the version image by digest. This task must not publish,
deploy, commit or push.

Router Code Mode integration (2026-12-03): owned changes are gateway `hub*`,
`internal/coderun`, minimal local settings retention and the early CLI helper
dispatch. Preserve existing Router authorization and visitor separation. Ported
the bounded execution layer from upstream 8f66d44f and 3a63ede3; `code.js` skills
from 6371c7c4 are integrated through `HubSkills` and Library skill support.
Executable skills and `save_as` remain local-agent-only; calls retain the
request's existing tool permissions. Saving is explicit, successful-code-only,
bounded to 256 KiB, and requires the user's permission to write local files.
Skills follow-up verification (2026-12-03): four coderun tests passed; 30
focused Library/Gateway tests passed, plus the final existing-folder save check.
Coderun vet and Library/Gateway vet passed. Library/Gateway checks used
`%TEMP%/jianmu-skill-verification/overlay.json` to exclude another task's
unfinished `internal/memory/import.go` from compilation; its source was not
changed. Cache: `D:\Project\Jianmu\.git\jianmu-port-go-cache`. No commit,
push, release binary, deployment or live-agent verification for this follow-up.
Do not commit, push or start subagents for this task. See
`docs/subsystems/mcp-router.md` for the current execution boundary and limits.

Verification for this layer: 53 Router/MCP tests passed with
`-run 'TestHub|TestKeyMCP|TestMCP' -skip '^TestHubRootsOfACodexThread$'`;
16 settingsapi, two Router settings and three coderun tests passed. Gateway
verification used a temporary Go overlay removing the unsupported `Resolve`
field from another task's Responses socket test; its source was not changed.
The Codex roots test also fails with the original `hub_mcp.go` restored by
overlay. A broader settings run failed its allocation-count check. Coderun vet
passed on Windows, Linux and macOS; race testing requires unavailable CGO.
CLI compile-only testing and focused package vet passed at one snapshot, but a
later executable build was blocked by another task's `artifacts_mcp.go`
references to undefined `memoryClients` and `rememberMemoryClient`. No release
executable, deployment or live-agent verification was completed. Go cache for
this task is outside the worktree at
`D:\Project\Jianmu\.claude\router-verification-cache-fadd63`.

Before changing a documented subsystem, read its
[design reference](docs/subsystems/README.md) and verify the linked source.
When preparing or reviewing a PR, follow the same page's documentation update,
semantic change description, and review rules.

## Code standards

Write and review changes against the [code standards](docs/code-standards.md).

## Community PRs

Before reviewing a community PR, read [contributors](docs/contributors.md):
what stops a review for possible harm, what is closed unreviewed, and the
authors whose PRs are closed on sight.

## Lessons

Before changing code, read [LESSONS.md](LESSONS.md): what recent merged
work got wrong and the rule that would have caught it.

## Built-in subscriptions that a plugin serves

These built-in subscriptions are retired. Reaching them can break their
vendors' terms, so they moved out of Jianmu into community OpenCode plugins,
which keeps Jianmu itself from being banned. Each one has a plugin that does
the same job:

| Subscription | id | Plugin (npm) | Mover |
| --- | --- | --- | --- |
| Antigravity | `antigravity` | `@magpie-community/opencode-antigravity-auth` | `internal/provider/migrate_antigravity.go` |
| Command Code | `commandcode-plan` | `@magpie-community/opencode-commandcode-auth` | `internal/provider/migrate_side.go` |
| Cursor | `cursor` | `@magpie-community/opencode-cursor-auth` | `internal/provider/migrate_side.go` |
| Devin | `devin` | `@magpie-community/opencode-devin-auth` | `internal/provider/migrate_side.go` |
| Factory | `factory` | `@magpie-community/opencode-factory-auth` | `internal/provider/migrate_factory.go` |
| Grok | `grok` | `@magpie-community/opencode-grok-auth` | `internal/provider/migrate_side.go` |
| Kiro | `kiro` | `@magpie-community/opencode-kiro-auth` | `internal/provider/migrate_kiro.go` |
| Xiaomi MiMo | `mimo-app` | `@magpie-community/opencode-mimo-auth` | `internal/provider/migrate_mimo.go` |
| Qoder, Qoder CN | `qoder`, `qoder-cn` | `@magpie-community/opencode-qoder-auth` | `internal/provider/migrate_qoder.go` |
| WorkBuddy, WorkBuddy AI | `workbuddy`, `workbuddy-ai` | `@magpie-community/opencode-workbuddy-auth` | `internal/provider/migrate_workbuddy.go` |
| ZCode | `zcode` | `@magpie-community/opencode-zcode-auth` | `internal/provider/migrate_zcode.go` |
| Zed | `zed` | `@magpie-community/opencode-zed-auth` | `internal/provider/migrate_zed.go` |

The package names keep the `@magpie-community/` scope, and plugin-facing
request headers go out under both `X-Jianmu-*` and `x-magpie-*`, so the
community's plugins keep working.

The `movers` map in `internal/provider/migrate*.go` is the source of truth.
`TestMovedBuiltinsSayTheirPlugin` fails when a mover has no notice in its
code.

### Which code actually runs

Two cases decide it:

- **Moved:** the user moved the subscription onto its plugin, from the
  editor's "Move to plugin" (or `provider.Adopt`). Its `migrations.json`
  state is `plugin` (`provider.Moved(id)`). A new user never sees a
  deprecated built-in: the Add sheet leaves one with no account out
  (`unusedSub` in app.js), so it is installed from the Plugins page. A user
  who installs the plugin themselves is moved too
  (`provider.HandOver`): at once when the built-in has no accounts, from the
  gateway's hourly loop (`KeepRetiringMoved`) when it has, unless the
  plugin is signed in under its own `-plugin` id already. Until
  then the Add sheet shows the plugin's tile only (`replacedSub` in app.js).
  Since 10-16 the built-ins are being retired: the hourly loop's
  `MoveRetiring` moves every subscription with a mover that still has
  built-in accounts, a user who moved back included, and there is no way
  back. Turning the plugin off turns the subscription off with it; removing
  it records `removed` (accounts kept with the plugin's sign-ins), and
  installing it again gives the subscription back.
- **Not moved:** the user still has accounts from the built-in: the move
  hasn't run yet, or it failed (tried again after six hours). Nothing
  serves them until it runs.
- **Retired:** the built-in's code is gone (`retiredBuiltins` in
  `internal/provider/migrate.go`; `provider.BuiltinRetired(id)`). The
  plugin serves it, moved or not. Accounts not moved yet are served by
  nothing; a line over the Providers list says so, with why and a Move
  (`providers.unmoved`, `unmovedLine` in app.js). With no row of its own,
  the Add sheet leaves it to the Plugins page (`unusedSub`). Every
  subscription in the table above is retired (10-17) except Antigravity,
  which is moved but whose built-in code is still there until every
  account has gone over (11-10); gates ask `provider.PluginServes(id)`
  (moved or retired). Gemini CLI (`gemini`) and the agy agent stay built
  in.

The plugin does everything: sign-in, refresh, models, requests, usage and
errors. It runs in the plugin host (`internal/plugin`). The built-ins'
sign-in, models, usage and gateway translators are gone. What is left of
them in `internal/provider` (and `internal/qoder/endpoints.go`) reads the
built-in's saved accounts so the mover can carry them over. The gateway
sends every request to the plugin's fetch.

So a bug report about one of these subscriptions is usually about the
plugin:

1. Check whether the user's subscription is moved. A moved provider's row in
   `/api/providers` has `move.state == "plugin"`; the provider id is in
   `onPlugins`.
2. Fix the plugin in the community repo,
   [magpie-community/plugins](https://github.com/magpie-community/plugins)
   (`packages/<name>`, provider id = the built-in's id). Publish a new
   version.
3. Raise the mover's `min` to that version. `keepMovedCurrent` then updates
   every moved user's plugin.

This Jianmu-side code still runs for moved subscriptions:

- the plugin host: `internal/plugin`, `host.js`;
- `internal/provider/plugins.go`, `plugin_usage.go` (`movedCards`) and
  `pluginsignin.go`;
- the move itself: `internal/provider/migrate*.go`;
- the GUI's plugin paths in `internal/gui/assets/app.js`: `subOf`,
  `pluginSubs` and `startPluginSignIn`.

The parity tests, `internal/gateway/plugin_*_test.go`, hold each plugin to
what its built-in did.

## Route group sharing port (2026-12-03)

Port upstream 3e9be248 into this worktree: `internal/groupshare`, provider
import preview/public export, and the group GUI/CLI. The existing
`site/worker.js` and `site/groups.js` serve the backend at usejianmu.ai.
Keep the legacy `magpie: "routing-group"` wire marker and accept existing
`jianmu` text exports too. Publish/update/stop/like require explicit user
actions; do not connect group reports to background usage statistics.
Imported groups are local copies; newer versions require review and import.
Preserve concurrent classifier and other uncommitted work. No commits,
pushes, deployments or subagents for this task. Tests use
`GOCACHE=D:\Project\Jianmu\.git\jianmu-port-go-cache`.

## 拓扑 API 桌面入口（2026-12-18）

- Release `50235867317`：桌面专属路由也须在 `internal/cli/settings_parity_test.go` 按窗口用途登记；macOS 钥匙串命令通过 `proc.CommandContext` 启动。提交前运行 `TestEveryRouteHasACommandOrIsNamed` 和 `TestNoCommandBypassesProc`。
- 桌面标题的「建木」右侧提供登录及账号菜单，已登录后显示「公告」。注册受站点开关控制，关闭时弹出「通知」，账号侧公告默认打开「系统公告」。管理、钱包、用量和日志均由官方网页提供，不同步本地历史。
- macOS 顶部导航与账号同排放不下时，导航独占下一行，保留原生窗口按钮的位置。登录状态变化和窗口缩放后重新测量，能放下就恢复单行。
- `jianmu://import?preset=toporeduce&request=…` 与 `jianmu://toporeduce/import?request=…` 共用一次性任务和单实例入口；不带任务的预设保留原通用导入。设备授权、短期调用凭据和签名在 `internal/topo`；仅向固定的 `https://api.toporeduce.cn` 发送。私钥和刷新凭据不得进入供应商配置、诊断日志、导出或链接。
- 标题栏账号菜单移出后自动收起；公告右侧显示设备 `/me` 的钱包及套餐余额，按服务器低额标记分别标红。余额仅在内存中短暂缓存，不写入凭据库。
- 每个账号和原令牌对应一个独立直连供应商；不改现有 Agent、自动路由组或普通手动预设。退出或撤销后停止调用，重新授权后重新导入可更新同一供应商。桌面入口不暴露给 `jianmu web` 或托盘面板。
- 拓扑导入的密钥由系统凭据库保管，编辑器只显示掩码。自动模式按模型的 `supported_endpoint_types` 选接口；每把密钥可独立指定 Chat、Responses、Anthropic 或 Gemini，切换密钥须切换协议。手动选择不覆盖自动发现的端点，重新导入同一令牌时保留。核心脚本预算增加 1,063 字节，用于导入密钥显示、协议选择和端点联动。
