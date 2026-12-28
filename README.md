<div align="center">

# Jianmu

### Every agent's model. One place.

**One local gateway for every agent's models, providers, quotas and routing.**<br>
Point Claude Code, Codex, Gemini CLI and more at any model you can reach,<br>
and when a quota runs out, it quietly moves on to your next account.

[![License](https://img.shields.io/badge/license-MIT-111111)](LICENSE) ![Windows](https://img.shields.io/badge/Windows-0078D4?logo=windows&logoColor=white) ![macOS](https://img.shields.io/badge/macOS-000000?logo=apple&logoColor=white) ![Linux](https://img.shields.io/badge/Linux-FCC624?logo=linux&logoColor=black) ![Docker](https://img.shields.io/badge/Docker-2496ED?logo=docker&logoColor=white)

**[Download](https://github.com/DamonZS/Jianmu/releases)** &nbsp;·&nbsp; **[Website](https://toporeduce.cn)** &nbsp;·&nbsp; **[Reference](docs/reference.md)** &nbsp;·&nbsp; **[Plugins](https://github.com/DamonZS/jianmu-commonity)** &nbsp;·&nbsp; **English** · [简体中文](README.zh-CN.md)

</div>

<br>

## Is Jianmu for you?

Each agent keeps its model in its own file, in its own format, with its own keys and base URLs. A subscription you pay for works in one agent and nowhere else. Jianmu puts all of that behind one app and one local gateway:

- **Pick any model for any agent** from one list. Jianmu writes the agent's own config in its own format.
- **Use one provider everywhere**: an API key, a local model, or a subscription you are signed in to.
- **Keep going when a quota runs out**: the next account takes over, and a routing group can move on to another model or provider.
- **Keep one source of truth**: instructions, MCP servers and skills are written once and put into every agent.
- **Switch agents without repeating project conventions**: [Pangu Memory](#pangu-memory) lets agents working on the same project share what they learn.

It is for you if you use more than one agent, more than one provider, or more than one account. If one agent on its vendor's own plan is enough, you don't need it.

## Quick start

**1 · Install.** Download the build for your system from [Releases](https://github.com/DamonZS/Jianmu/releases).

**2 · Add a provider.** Open Jianmu, go to Providers and add one. Pick a preset and paste a key, or sign in with a subscription. Our own relay, `https://api.toporeduce.cn`, is listed first.

**3 · Pick a model** for each agent on the Agents page. A new session is on the new model.

Anything else that takes a base URL can use the gateway too:

```sh
export OPENAI_BASE_URL=http://127.0.0.1:3425/v1
export ANTHROPIC_BASE_URL=http://127.0.0.1:3425
```

## What it does

| | |
| :-- | :-- |
| **Providers and accounts** | Many keys, many accounts, subscription bridges, quota reading and automatic switching |
| **Gateway routing** | Routing groups, fallbacks, nine routing strategies, request middleware and session aggregation |
| **Agent wiring** | Writes the gateway address into each agent's own config format, detects drift, disconnects cleanly, and supports WSL |
| **Library** | Instructions, MCP servers and skills maintained in one place and written to every agent |
| **Plugins** | Built-in plugins can be switched off. Community plugins run in an isolated Bun host and offer their tools to every agent over MCP |
| **[Pangu Memory](#pangu-memory)** | Automatically extracts and recalls relevant memories from conversations. Agents can also search, save and delete memories over MCP |
| **Sync and backup** | Passphrase-encrypted config bundles stored on WebDAV, S3 or GitHub |
| **Four forms** | Desktop window and tray, `jianmu web` (browser or phone), `jianmu tui`, and `jianmu serve` (gateway only) |

The gateway at `127.0.0.1:3425` speaks OpenAI Chat, OpenAI Responses, Anthropic Messages and Gemini, and translates between them.

## Pangu Memory

Open **Library → Pangu Memory**. Pangu Memory 2.0 looks up relevant memories locally by default. Agents can use it in three ways, separately or together:

| What you want | How to set it up |
| :-- | :-- |
| Recall relevant context automatically | Connect the agent on the **Agents** page and use a model routed through Jianmu. **Conversation memory** is on by default. The gateway adds relevant context to supported chats and extracts new information afterwards. No MCP setup is needed. |
| Let specific agents search and save memories | Next to **Jianmu Memory · MCP**, click **Apply to agents**, select the agents, click **Apply** and start a new session. This only assigns memory tools. It doesn't switch models. |
| Read a summary at startup | Choose the agents under **Instructions** and turn on **In the agents' instructions**. Jianmu writes the summary to those agents' instruction files. |

**Try it across agents.** Give Claude Code and Codex the memory tools. Tell Claude Code, “Save this for this project only: write commit messages in Chinese and name the module on the first line.” Open the same project in Codex and ask, “Check project memory. How do we write commit messages here?” You can also save memories globally or for one agent only.

- **Reflect when needed.** Ordinary recall makes no extra generative model call. Questions about project conventions favor knowledge pages. Questions like “Why did we choose this architecture?” or requests to reconcile conflicting memories can trigger reflection when evidence is available. If reflection fails, Jianmu falls back to search results. You can still request reflection directly.
- **Local decision model (optional).** Enable it under **Conversation memory → Memory models**. First use downloads a container image and requires local Docker with NVIDIA GPU access. The model helps identify repeated facts, filter knowledge page updates and stop reflection searches when the evidence is sufficient. If unavailable, Jianmu keeps the local rules and existing memory workflows, without switching to a cloud decision service. Ordinary use needs no dedicated GPU.
- **Smart saving** favors lower prices for learning, extraction, deduplication and simple consolidation. Complex merges, conflicts, page updates and reflection favor stronger models. Knowledge pages use incremental edits when possible. With no prices, Jianmu uses recent speed measurements. Under **Memory models**, choose per stage, pick one for all stages or switch to **Automatic (fastest)**. Manual choices take priority. Your coding model stays the same.
- **Check costs.** Open **Today's memory usage** next to **Conversation memory** for calls, input, output, cache hit rates and estimated costs by task and model. Calls without known prices are flagged separately. Extraction, tidying and reflection can still incur charges. Memories sent with a chat count toward the agent's input.
- **Learn incrementally.** When enabled, **Learn from conversations** periodically reads desktop sessions quiet for 30 minutes. Assistant-only updates and greetings alone don't trigger a learning call. Jianmu normally sends the last exchange and new content, folding repeated logs and code while keeping approvals and corrections. Changing settings doesn't start a bulk read. Click **Read all pending** to catch up immediately.
- **Find and organize memories.** Search by meaning across languages, check sources and correct facts. To retire a memory, click **Invalidate** and confirm. Restore it under **Table → Invalidated**. Optionally enable **Learn from conversations** to suggest memories from past sessions and **Tidy up every night** to merge duplicates and archive outdated notes.
- **Check the evidence.** Use **Recall analyzer** to see which memories matched and **Reflect on memories** to ask a question and review the supporting evidence. Explore connections in the memory graph, knowledge pages and mental models.
- **Manage content and activity.** Upload and search text, images, audio and video in **Document banks**. The local console has 21 views. Open **Memory tools** to review sessions, entity relationships, background tasks, audit logs and model requests.

Configure a working text model and stay online for the first start. Jianmu prepares the runtime and local models automatically. You don't need to install Node.js, npm, uv or Python yourself. Allow several minutes and several GB of disk space. Follow progress in **Conversation memory**. **Try again** reuses verified components and resumes model downloads. The China mirror switch on the Plugins page puts those mirrors first.

Memory banks are stored locally. Recalled context counts towards the chat's input tokens. Learning, extraction, consolidation, reflection and knowledge page updates may send content to your provider and incur charges. Pending tasks can continue after a conversation ends.

## Build from source

Requires Go 1.26.8 or newer.

```sh
make build            # desktop build for this platform
make cli              # headless build, can be cross-compiled
make build-release    # desktop build with the UI assets packed into a zip
make test             # go vet and all tests
make test-ui          # browser regression tests (node --test, needs Playwright)
make icons            # regenerate tray and app icons
```

The Linux desktop build links GTK 3 and WebKitGTK 4.1 through cgo and must be built natively (Debian or Ubuntu: `libgtk-3-dev libwebkit2gtk-4.1-dev libwayland-dev libfontconfig1-dev`). The Windows desktop build uses the system WebView2, needs no cgo, and can be cross-compiled with `make release-windows`.

## Releases and CI

| Workflow | Trigger | What it does |
| --- | --- | --- |
| `ci.yml` | push to `main`, pull request | Runs `make test` (`go vet` and `go test ./...`) |
| `docker.yml` | push to `main` | Builds a multi-arch image (amd64 and arm64) for `ghcr.io/damonzs/jianmu` |
| `release.yml` | push to `main`, `v*` tags | Picks the next version, writes the update notes from the commits, builds every target, writes `SHA256SUMS` and publishes the GitHub release |

Release assets:

- `jianmu-windows-x64.exe`, `jianmu-windows-arm64.exe`
- `jianmu-macos-x64.dmg`, `jianmu-macos-arm64.dmg` (Apple notarization status is in the release notes)
- `jianmu-linux-x64`, `jianmu-linux-arm64`
- Source code (zip) and Source code (tar.gz)

Asset names must match what the updater expects (`BinaryAsset` and `AppAsset` in `internal/update/update.go`).

On Apple Silicon, download `jianmu-macos-arm64.dmg` from GitHub Releases. Open the DMG, drag `jianmu.app` to `Applications`, then open it from Applications. The release job mounts the finished DMG to check the link and the app's signature before upload.

The release workflow compiles the adaptive Finder and Dock icon from `build/darwin/AppIcon.icon` once on the Intel macOS runner with Xcode 26. Both Mac builds embed that catalog before signing. Local `make app` builds use the bundled double-ring `.icns`.

Without Apple credentials, the job ad-hoc signs the app bundle and publishes the DMG without notarization. If macOS says it cannot verify the developer and you trust the download, use Open Anyway in System Settings → Privacy & Security if available. See [Apple's guidance](https://support.apple.com/en-us/102445).

To enable Developer ID signing and notarization, configure all five GitHub Actions secrets:

- `MACOS_CERTIFICATE`: Base64-encoded Developer ID Application `.p12` containing the certificate and private key.
- `MACOS_CERTIFICATE_PASSWORD`: the password for that `.p12`.
- `APPLE_NOTARY_KEY`: Base64-encoded App Store Connect team API key (`.p8`) for notarization.
- `APPLE_NOTARY_KEY_ID` and `APPLE_NOTARY_ISSUER_ID`: the key and issuer IDs for that API key.

With these secrets, the job uploads each DMG after Apple accepts it and the stapled ticket validates. The release checksum covers the final DMG in either mode.
If an older installation has no Developer ID or comes from a different Apple team, install the new app from the DMG once. The in-app updater requires the same signing team.

## Update feed

Self-update reads `https://toporeduce.cn/api/latest` (override with `JIANMU_UPDATE_FEED`). It must return:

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

`sha256` is required; an asset without it is refused.

## Documentation

- `docs/subsystems/`: design and contracts of each subsystem.
- `docs/code-standards.md`: code conventions.
- `docs/reference.md`: the full reference manual.

## License

[MIT](LICENSE). Copyright (c) Damon, [toporeduce.cn](https://toporeduce.cn). Third-party licenses are in `THIRD_PARTY_NOTICES`, shown as well in Settings › About › Open source licenses.
