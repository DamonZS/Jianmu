# Memory

What the agents know from earlier conversations, kept once for all of
them: a preference the user states in Claude Code is known to Codex the
next day. It is read and written three ways: an MCP server every agent can
mount, a digest written into the instructions of the agents ticked under
Library → Instructions, and the Library's Pangu Memory tab.

## Source of truth

`memory.json` in jianmu's config folder ([internal/memory/memory.go](../../internal/memory/memory.go)).

- One writer at a time across jianmus (`filelock`), written through a temp
  file, the last good generation kept beside it (`lastgood`).
- A file that can't be read is unknown, never empty: nothing is written
  over it, searches fail, and `Digest` returns an error so the instructions
  keep what the agent has (`TestUnreadableFileIsNeverWrittenOver`,
  `TestCutShortFileReadFromItsBackup`).

A memory is one short text (`MaxText` runes) with:

| Field | Values | Meaning |
| --- | --- | --- |
| `scope` | `global`, `project:<key>`, `agent:<id>` | where it holds. A project is the git repository, keyed by its remote (`ProjectOf`, `RemoteKey`), so every clone and worktree shares it. An agent id has no `@wsl:…` suffix. |
| `kind` | profile, preference, rule, reference, fact, procedure, episode | how long it stays true and where it goes in the digest. A field of its own, not a tag. |
| `tags` | free words (`CleanTags`) | the user's own grouping. |
| `origin` | user, agent, imported, inferred | who wrote it. An agent's save never changes text the user wrote (`TestUsersMemoryNotChangedByAnAgentsSave`). |
| `status` | active, candidate, archived, superseded | only active ones are searched by default and digested. Candidates wait under "To review". |
| `pinned` | bool | first in lists and digests. |

Times (`created`, `updated`) are RFC3339 in the zone the memory was saved
in, with its offset. `memory_search` and the dream's notes show them in the
reader's local zone (`memoryStamp`, `TestMemorySearchDatesInLocalTime`); a
memory saved earlier, stored as UTC, reads the same way.

`Save` keeps one memory per scope and text (`TestSaveKeepsOneOfTheSameText`)
and refuses empty or over-long text, an unknown kind and a bad scope
(`TestSaveRefusesWhatIsntAMemory`).
`Forget` archives; `Remove` deletes.

### Local claude-mem import

The Pangu Memory tab offers `GET /api/memory/claudemem` (`{found, new, error}`)
and `POST /api/memory/claudemem` (the memory view plus `imported`).
`internal/claudemem` finds `claude-mem.db` through `CLAUDE_MEM_DATA_DIR`,
then `~/.claude-mem/settings.json` (root or `env`), then `~/.claude-mem`.
It only reads the source: without a WAL it opens immutable; with WAL and
SHM it opens read-only; a WAL without SHM is read from a temporary copy.
Legacy text and newer title/narrative/facts columns are supported, and
deleted sessions are excluded. No external service receives this data.

Observations and summaries become imported memories in use immediately,
with original dates and stable IDs. A repository found from a session's
cwd wins for scope, then a unique known project name; otherwise the memory
is global with a project tag. `memory.Import` writes chunks of 500 to the
existing local JSON store. IDs already present or removed, and normalized
text already in that scope in any state, are skipped. An unreadable store
is an error and is never replaced. A partial import can be resumed by
importing again. `KeepImports`, when the GUI memory worker starts, activates older imported
candidates without marking them user-edited; archived imports stay archived.
The nightly tidy never sends untouched imports to a model (`Untouched`).

### Confirmation across conversations

An inferred candidate becomes active when the same normalized text in the
same scope is proposed from two distinct `(agent, session)` pairs
(`memory.Confirms`). Re-reading one session cannot confirm its own finding;
removed or archived findings remain dismissed. Only active memories are
shown as already known to distillation, allowing another conversation to
confirm a candidate. This matches text, rather than comparing meanings.

While learning is on, Advanced offers “Keep what is learned at once”.
It persists `memdistill.State.Keep` through the optional `keep` field on
`POST /api/memory/distill`; omitting it preserves the setting. The default
is off. Turning it on activates future findings, not existing candidates.
The last run's `kept` field makes its progress line distinguish findings
in use from findings awaiting review.

This checkout starts the memory workers from the desktop GUI, not from
the shared web backend. The import routes work in web mode too, but this
port does not move the workers or add web/serve background learning.

Focused verification: `go test ./internal/memory ./internal/claudemem
./internal/memdistill`, GUI tests matching `ClaudeMem|Distill|Dream|Memory`,
and `library-memory-claudemem.test.cjs` / `library-memory-keep.test.cjs`.

## Runtime paths

### MCP server

[internal/gateway/memory_mcp.go](../../internal/gateway/memory_mcp.go):
`memory_search`, `memory_save`, `memory_forget`, Streamable HTTP at
`MemoryMCPPath` (`/mcp/jianmu/memory`), served like the search server
(`serveMCP`) but to the agents on this computer alone, as the hub gives it
(`HereOnly`): memory is what is known about this computer's user, and its
digest goes into every agent's instructions here, so another computer's
gateway key (which may be a friend's, and may use every MCP server unless
it is held to some) and a web page, even one Settings lists, are turned
away (`TestMemoryMCPGuarded`).

- The Library offers it in the market as `jianmu-memory`
  ([market.go](../../internal/library/market.go)), run as
  `jianmu mcp memory` ([browsermcp.RunMemory](../../internal/browsermcp/browsermcp.go)),
  which relays stdio to the gateway with the folder the agent started it in
  (`X-Magpie-Cwd`) and the client name from `initialize`
  (`X-Magpie-Mcp-Client`).
- Behind the [MCP router](mcp-router.md) the hub passes the caller in the
  call's `_meta` instead (`HubRootsMeta`, `HubClientMeta`;
  `TestMemoryMCPHubMetaNamesTheProject`).
- Without a folder the server can't name the project, nor the agent without
  a client name: such a save says so instead of guessing, and a save with
  no scope is kept for everyone (`TestMemoryMCPSaysWhatItCantKnow`).
- A save through MCP is active at once, origin `agent`.

### Pangu Memory

Library → **Pangu Memory** (资源库 → 盘古记忆) combines active Jianmu memories
and local Hindsight recall. **Conversation memory** (对话记忆) is on by
default when `hindsight.json` is absent. A saved off choice survives restarts.
It is independent of the instruction digest and Learn from conversations.
Turning it off stops the combined lookup, the managed console and new
Hindsight processing; neither store is deleted.
`GET /api/memory/hindsight` and `POST` with
`{on,model}` accept optional `fastest`, `extractModel`, `consolidateModel`,
`reflectModel` and `localDecision`. Both return the saved choices, `auto` (fastest),
`autoExtract`, `autoConsolidate`, `autoReflect` (Smart saving candidates),
`state` and a fixed `problem` code on failure. `hindsight.json` beside
`memory.json` holds only the choices.
During `starting`, `stage` identifies `node`, `uvx`, `runtime`, `python`,
`models` or `startup`. Optional `percent` counts downloaded bytes for the
current stage, not overall installation time. **Try again** after a setup
or startup failure resubmits the current choice and skips the one-minute
retry delay without restarting an already running service.

For a local user's turn, [scoped recall](../../internal/memory/pangu.go)
reads active global, current project and current agent memories. It adds
pinned items, relevant hits and standing preferences, rules and profile
within 2,400 characters, skipping text already in the instructions or the
Hindsight block. No candidates, archived items, other projects or other
agents are added. A local edit, archive or removal takes effect on the next
lookup. Hindsight gets the original, scrubbed conversation, not the combined
prompt. Neither store is bulk-copied to the other; deleting a local memory
does not erase facts Hindsight independently learned from conversations.
While the service starts or is unavailable, local recall still works.

Search in **In use** or ask an agent to `memory_search`. The local rows keep
their IDs and actions. Additional MCP matches are labeled `[盘古记忆]` and excluded
from Jianmu's bulk actions. Local users can correct, invalidate or restore a
source fact from Details. Observations are derived and remain read-only.
`POST /api/memory/curate` accepts a personal or project bank, fact UUID and
one of `text` or `state` (`invalidated` or `valid`), never a destination URL.
The tab's All search looks in local personal
and project banks, never shared banks. It checks up to 1,000 recent banks
in batches of four within five seconds, returning up to 200 additional
results. A selected project or global filter restricts the bank. MCP searches
only the caller's scopes, filling the requested limit with local hits first.
Empty queries, agent-only, kind and tag filters use Jianmu alone. A search
calls the local recall API without starting a plugin session or Git seeding.

The [integrated console and feature checklist](pangu-console.md) cover the
native graph, knowledge pages and document banks, advanced Recall/Reflect,
source documents, sessions, configurations, logs and operations. The local
window requests `POST /api/memory/console` with `{start:true}` on demand,
then `{start:false}` to check readiness. Only the managed Hindsight client
can start it. A failed console install does not stop conversation memory.

**Apply to agents** assigns the `jianmu-memory` MCP server to the agents
selected in the Library. It does not enable gateway routing or instruction
digests. The three rows show these settings separately, not a per-turn log.
The [console installer](../../internal/hindsight/console_package.go) applies
Jianmu artwork and UI labels to the verified package and existing local UI
caches. It leaves API handlers, memory banks and the standalone app alone.
When updating the console package, check the header's two logo crops, the
mobile repository link, the yearly review and the invalidate/restore dialog.

The process listening for the gateway owns [the service](../../internal/hindsight/service.go).
After a text model is available, it checks for Node.js 22+ and uvx and
[downloads missing tools](../../internal/hindsight/tools.go) into the
application cache. The console uses that same Node executable. The two
bundled npm lockfile entries are unpacked directly after SHA-512 verification;
no npm or install scripts run. Keep the runtime entry hashes in sync with
the lockfile. No system PATH, Python installation or agent config is edited.

[Python setup](../../internal/hindsight/python.go) first checks upgrades for a
working offline uv environment. New installs use private uv and managed Python
directories (3.11 x64 on Windows to avoid the Python 3.12 WMI probe, 3.12
elsewhere). It prepares `hindsight-embed` and `hindsight-api` 1.4.1 before
the service startup deadline. [Startup models](../../internal/hindsight/models.go)
use the original embedding and reranking weights from a matching local
snapshot or verified, resumable downloads. Only these two model paths are
overridden; document embedding is still separate. The Plugins mirror switch
puts domestic sources first, with fallback in either direction. Initial setup
can take several minutes and several GB. Offline restart still needs access
to the configured inference provider. The loopback service uses port
9078 and a private home under `hindsight` in the configuration directory.
Before restarting its profile the bridge checks `/health/live` and waits for
the old listener to go away. During use, a failed `/health` readiness check
switches chats to local memories. If `/health/live` still answers `alive`,
the same service resumes on recovery. Three consecutive failed probes or a
closed bridge connection trigger a restart instead.
Windows PostgreSQL checks its companion executables through `ComSpec`; the
child-only [launcher](../../internal/hindsight/postgres_windows.go) uses
`cmd /d` so an AutoRun banner can't corrupt the version string.

[The adapter](../../internal/hindsight/bridge.mjs) uses the official DSH
workspace's `RuntimeCore`. [Pangu Memory 2.0](../../internal/hindsight/prompt.mjs)
sets `autoInject: recall` on each user turn, including unconsolidated facts
and preferring observations (low budget, 1,000 tokens). Project background
queries prefer up to three matching knowledge page snippets. A local rule
recognizes questions about decision history, contradictory memories and
explicit deep reflection. Only with evidence does it request low-budget
reflection, falling back to pages or local hits on failure or empty output.
Tool continuations reuse the last injection. Explicit MCP reflection keeps
the original tool budget. Successful transcripts still go to `onTranscript`.
The local `jianmu-memory` MCP server lists the runtime tools alongside the
three original tools. Search knowledge pages with `jianmu_search_pages`
(`jianmu-memory__jianmu_search_pages` through the router). While conversation
memory starts, clients can discover the search tool before it can answer.
The old `hindsight_search_pages` name still works for existing calls and
permissions but is not listed separately. At startup Jianmu derives a cached
adapter from the pinned package. Its guides and reminders use the public name
and credit `🧠 盘古记忆 (<page>)` without rewriting page titles or stored content.
Reconnect clients that cached the old tool list and start a fresh conversation
to pick up the new instructions.

The [gateway adapter](../../internal/gateway/hindsight.go) scopes local
conversations by the `memory.ProjectOf` key or a personal bank without a
directory. Only a local project registered in Library can supply an actual
directory to the plugin's Git seeding. Other banks get isolated workspaces.
Shared callers use a separate bank keyed by gateway caller scope and folder,
not a client-declared session alone. Clients sharing an identity and folder
share that bank. A session header takes priority over `client_metadata.session_id`
and Claude's embedded session ID. With neither, a completed transcript prefix
can link the next turn in the same bank, agent, key and origin. The in-memory
index keeps only digests and session IDs (4,096 entries, 24 hours). A missing
or ambiguous match starts a fresh session. Prompt cache keys are not IDs.
The transcript contains scrubbed user/assistant text and tool names, not
headers, tool arguments, tool outputs, hidden reasoning or media. It is the
conversation visible to the gateway, not an import of host-private events.

The database runs locally, but reflection, extraction, and page updates
use the chosen Jianmu provider and may send content there and incur charges.
The private model callback accepts Chat/Responses on loopback, goes
through the serving gateway, and marks its own requests in-process to avoid
recursion. A stage's manual model wins, then the shared memory model, then
the selected automatic mode. No agent model or routing group is changed.
[`AutomaticMemory`](../../internal/gateway/memory_model.go) excludes resting
and exhausted seats and non-chat models. It sends no speed or classification
probes. Missing prerequisites or a stopped service leave the conversation
route working. Startup is retried in the background.

- **Smart saving** (default) ranks extraction, classification, deduplication
  and simple consolidation (one new fact with no prior observation, capacity
  constraint or recognized correction)
  by current input plus output price (`PriceAt` and `In`, as in Cheapest
  first), using speed to break ties. A known zero counts; an unknown price
  does not. Complex consolidation, conflict decisions, page refresh and reflection
  use the routing templates' strength ranking among priced candidates, with
  the cheaper provider first for otherwise equal models. This is a catalog
  heuristic, not a quality measurement or a spending cap.
- **Automatic (fastest)**, also the fallback when no prices are known, estimates
  a 200-token answer from recent first-token time and throughput using
  `routes.Estimate`. With no measurements it uses the first eligible model.

The managed worker stays on. Startup skips the paid model verification
request. Retain and consolidation each allow two concurrent model calls
and one retry per call; the consolidation batch has two outer attempts.
These are engine limits, not a cap on gateway failover or the total cost
of a job. The private callback consumes `jianmu_task` before routing. The
engine sends deduplication through its consolidation client; the response
schema `_DedupDecision` identifies it in both strict and prompt-schema mode.
The managed default chunk size is 6,000 characters, reducing repeated
extraction instructions without truncating the source. The private
[`/v1/decisions` callback](../../internal/gateway/memory_decision.go) uses
the same caller checks but no provider. Only matching sentences and occurrence
dates count as restatements; uncertain matches still reach the model. For
incremental page refresh the engine scopes changes by watermark, tags and
fact type. The callback skips lines already present and sends remaining
changes to the delta editor without a reflect loop. The engine still handles
retractions, initial builds, topic changes and full refresh requests.

`localDecision` is off by default. When enabled, the [local service](../../internal/hindsight/decision_service.go)
starts the official `hs-decide-1-flash:1127` container in the background;
`decisionState` reports `starting`, `ready` or `fallback`. The engine's
`typesafe` option selects the System One wire format, **not** its hosted
service: the base URL is the gateway's private loopback listener. The
[decision adapter](../../internal/gateway/memory_decision.go) sends the
engine's questions to the local plugin only. It checks the plugin identity
header and does not follow redirects. No provider key is needed for decisions.
The engine cross-checks restatements, filters page deltas by semantic impact,
and uses rank, depth and sufficiency judgments to stop retrieval early.
On failure, the adapter handles consolidation and page changes with the
existing rules. It returns no fabricated scores: the engine keeps evidence
and lets the ordinary reflection loop decide when to finish. Normal recall
always retains its existing local reranker. This does not enable the provider
Batch API or change where generative tasks run.

For page and reflection Chat requests that use the pinned tool schema format,
the gateway places the fixed function list before bank-specific context in the
same system message. Unknown formats and user messages are left untouched.
Memory calls use a task and fixed-prefix digest as a cache routing hint on
eligible providers, preserving explicit keys. `GET /api/memory/hindsight?usage=today`
reads the local ledger on demand for `hindsight` and `memory`, grouping by
agent, model and task (retain, dedup, consolidate, page, reflect, learn, tidy).
Unknown prices and unreported cache counters are not treated as zero. The
agent's own input cost for injected text stays with the agent.
The economical tasks ask for the lowest known Chat reasoning
level (thinking off on DeepSeek) unless explicitly set. A Chat
provider that returns SSE to a non-streaming memory request is decoded
into one completion without a second generation. Errors and cut streams
are not reported as successful extractions.

Verification: `go test -tags nogui ./internal/hindsight` and
`go test -tags nogui ./internal/memory ./internal/gateway ./internal/gui -run 'TestPangu|TestHindsight'`
and `node --test internal/hindsight/prompt.test.mjs` or
`internal/gui/tests/library-memory-hindsight.test.cjs` for the relevant path.

### Other memory services

EverMe and Nowledge Mem are not built in: both publish an MCP server, so the
Library's market offers them as servers (`evermeServer`, `nowledgeServer` in
[market.go](../../internal/library/market.go)), added in one step beside
Jianmu Memory and given to the agents like any server
(`TestThirdPartyMemoryServers`). Their memories live in their own service;
jianmu's digest, Pangu Memory tab, distillation and search don't read or write them.
EverMe runs `npx -y @everme/memory-mcp` with the agent id and `evt_` token
its console or `evercli auth login` gives (`EVERME_API_BASE` defaults to the
managed backend, editable for a self-hosted one). Nowledge Mem is its
Streamable HTTP endpoint on `127.0.0.1:14242/mcp`; a Mem reached through
Access Anywhere takes its address and an `Authorization: Bearer` key, edited
after adding.

### Digest in the instructions

[internal/memory/digest.go](../../internal/memory/digest.go) renders one
digest per scope within a budget (global 4000, project 1500, agent 1000,
the whole 8000 characters), pinned and longer-lived kinds first, no memory
cut in the middle. The text goes to every agent's vendor: it names neither
jianmu nor any vendor.

The digest changes only when published, so an agent's instructions — and
the prompt cache built on them — change mid-session only then
(`TestDigestChangesOnlyWhenPublished`):

- a change the user makes in the GUI publishes at once
  (`library.PublishMemory(false)` from [internal/gui/memory.go](../../internal/gui/memory.go));
- `KeepLinked`'s loop publishes once a day for what agents saved meanwhile
  (`PublishMemory(true)` → `memory.PublishDue`, which writes nothing while
  memory has never held anything).

`Library.memoryDigest` adds the agent's digest (global, its own, and each
project's under the folders it was seen in) to the instructions of the
agents ticked under Instructions, unless `Instructions.NoMemory`
(`TestMemoryDigestInInstructions`). The Pangu Memory tab's instructions switch sets it.

### GUI

[internal/gui/memory.go](../../internal/gui/memory.go):

| Route | Does |
| --- | --- |
| `GET /api/memory` | `{memories, projects, digest, agents}` |
| `POST /api/memory` | `{id?, …Input}`: `Edit` with an id, else `Save` as the user's |
| `POST /api/memory/remove` | `{ids}` |
| `POST /api/memory/status` | `{ids, status}`: `SetStatus`, in one write, as `Edit` by the user per memory (`TestSetStatusOfSome`, `TestMemoryStatusRouteActsOnSome`) |
| `POST /api/memory/digest` | `{on}` |

A reply after a change carries `problem` when publishing the digest
failed. The tab is in [plugins/library/client.js](../../internal/gui/assets/plugins/library/client.js)
(`renderMemory`), tested by `internal/gui/tests/library-memory.test.cjs`.
Its Select puts a box on each memory listed: a click picks one, a
Shift-click the range from the last one clicked, ↑ ↓ move between the
boxes (Shift picks as it goes), ⌘A / Ctrl+A picks every one shown, Escape
ends it. The bar under the list keeps (To review), archives (In use) or
restores (Archived) the ones picked through `/api/memory/status`, and
deletes them on a second click through `/api/memory/remove`; a search or
filter unpicks what it hides (RealZeroP27 on X,
`library-memory-select.test.cjs`).

### Distillation

`internal/memdistill` reads finished conversations into candidate
memories. It is off until switched on under Memory → Learn from
conversations; switched on, it looks back seven days (`Back`) and no
further (`State.Since`), unless a range is picked.

- How far back (`State.Days`, `SetRange`): 7, 30, 90 or 365 days, or All
  (`memdistill.All`, -1); 0 is the 7-day default, so a state from before
  the picker keeps its own `Since` until a range is picked
  (`TestRangePicked`). Every range reads from the latest 400 conversations
  (`Listed`).
- **Read all pending** processes the backlog (`ReadAll`, through `distillNow`),
  one request at a time. The row
  shows how far it has gone (`Progress`, `doing` of `of` in the view)
  with a Stop (`Stop`, `POST /api/memory/distill/stop`; switching off
  stops it too). A stop or a failure leaves the rest for the next run,
  and the row says how many (`State.Left`) (`TestBacklogReadAtOnce`,
  `TestStopEndsTheRun`). Before, every run read 10, and 400 took 40
  hours (RealZeroP27 on X).
- State is `distill.json` beside `memory.json` (`memdistill.Path`):
  the switch, the model, the reasoning level, the range, the
  conversations done, and the last run's time, counts, error and how
  many it left. A
  conversation's mark is dropped once it is before `Since`, or older
  than 30 days and past the oldest conversation listed; before that a
  conversation older than 30 days was read again every hour
  (`TestOldConversationReadOnce`). It is written through temp-and-rename
  under a file lock; an unreadable file runs nothing
  (`TestUnreadableStateRunsNothing`).
- `Keep` runs 5 minutes after the GUI backend starts, then hourly
  (`keepDistilling` in `internal/gui/memory_distill.go`). `Run` takes at
  most 30 conversations (`PerRun`, more than a busy hour brings) quiet for 30 minutes (`Quiet`) with at
  least two turns, and skips the gateway's own records, read-only
  agents, subagent sessions and its own agent (`memory`). One run at a
  time, in this process and across processes (`.run` lock).
- Each successful read saves a user-turn count and prefix digest (`cursors`)
  beside its `done` mark. No message text is stored there. An assistant-only
  update advances the mark without a model call. Pure greetings, thanks or
  nudges alone also advance the cursor without a call. An append sends one previous
  exchange plus the new turns. The [filter](../../internal/memdistill/filter.go)
  folds runs of repeated log lines and repeated code from the same speaker;
  quotes are checked against the unfiltered segment. A missing cursor, shortened history or edited
  prefix falls back to the normal bounded transcript. A failed model request
  advances neither cursor nor mark (`TestIncrementalReadsOnlyNewTurns`).
- What is sent: the conversation's user and assistant text only (no
  tools, no reasoning), cut to 24k characters keeping the head and the
  tail, plus the memories already kept for that project, under neutral
  instructions that name neither jianmu nor the vendor
  (`TestWhatIsSent`, `TestLongConversationCut`).
- The request goes through the gateway this process serves
  (`distillComplete`), as `x-api-key: jianmu-memory`, so it is routed,
  masked and counted in Usage under the agent `memory`
  (`TestDistillCompleteThroughGateway`). Unless the user picked a desktop
  model, learning follows the extraction selection (`auto`) and nightly
  tidy follows consolidation (`autoDream`). A reasoning level picked (`State.Effort`,
  `SetEffort`) is fitted to the model's levels and sent as thinking with
  room for it (`gateway.WithSideEffort`, as Vision and Searcher do);
  Default requests the lowest known level and leaves unknown models alone.
  Run and the nightly tidy both use it
  (`TestEffortPicked`).
- Each proposal is saved as an inferred candidate (To review) with its
  conversation as the source and the quote it rests on; at most 5 per
  conversation. A proposal whose quote isn't in what the user wrote
  (letters and digits compared, `bare`) is dropped: on real
  conversations those were the assistant's own instructions said back. A text the user deleted or archived is never proposed
  again (`memory.Dismissed`, `TestDeletedNotProposedAgain`).
- A failed request stops the run, records the error for the row, and
  leaves the conversation to be read again next time
  (`TestFailureAndCap`).
- Routes: `GET /api/memory/distill`, `POST /api/memory/distill`
  `{on, model, effort?, days?}` (settings never start a read;
  a bad level or range is a 400,
  `TestDistillRangeAndEffortRoutes`) and
  `POST /api/memory/distill/run`. The row polls every 2s while a run
  goes and reloads the memories when it ends.

### Dreaming

The nightly tidy (`internal/memdistill/dream.go`, `internal/memory/tidy.go`):
a model is shown each scope's memories and names the ones that say the
same thing, merged into one, and the ones no longer true, set aside. It is
off until switched on under Memory → Tidy up every night.

- Due once a day from 03:00 local (`DreamHour`), never before the first
  03:00 after it was switched on (`Dreams`, `TestDreamsOnceANight`). `Keep`
  runs it after the hourly distill run; Tidy now runs it at once. It
  shares distillation's manual model override, run lock and `distill.json`.
- What is sent: per scope with two or more active or candidate memories
  and at least one not fixed, up to 120 (`perAsk`) a request, each as
  `nN | kind | date | used N× | [fixed |] text — why`. Ids are replaced by
  the short names, and a name not shown is ignored. The prompt names
  neither jianmu nor the vendor.
- What the user wrote or pinned (`memory.Fixed`) is never rewritten or
  set aside. Merged with others, it is the one kept and the others go into
  it; two fixed ones are never merged (`TestTidyNeverChangesTheUsers`).
  A merge across scopes or of a memory no longer in use isn't done.
- A merge makes a new inferred memory carrying every member's tags and
  sources, active when any member was. The members are kept, superseded
  by it. A stale memory is archived with the model's reason.
- An inferred candidate left unreviewed for 30 days (`Unreviewed`) is
  archived as well, with no request needed.
- A failure leaves memory and the previous undo intact. `dreamTried` keeps
  it from retrying every hour until the next night. Tidy now can retry
  immediately (`TestDreamFailureChangesNothing`).
- What the last tidy did is kept in `distill.json` (`changes`). Undo puts
  it back once (`Untidy`), leaving what the user changed since: a memory
  they brought back or archived, or a merged one they edited
  (`TestUntidyKeepsWhatTheUserChanged`).
- Routes: `POST /api/memory/dream` `{on}`, `POST /api/memory/dream/run`
  and `POST /api/memory/dream/undo`; `GET /api/memory/distill` carries
  `dreaming`.

### Search by meaning

[internal/memembed](../../internal/memembed/memembed.go) ranks a search by
what it means as well as by its words, so "什么时候上线" finds "Releases go
out on Tuesdays". It is off until switched on under Memory → Search by
meaning, since it downloads a model (~135 MB).

- The model is paraphrase-multilingual-MiniLM-L12-v2, Xenova's int8 ONNX
  at a pinned revision, fetched from Hugging Face with each file's size
  and sha256 checked (`pii.Fetch`) into
  `<cache>/paraphrase-multilingual-MiniLM-L12-v2/<rev>`. It
  runs in Go on the PII guard's BERT code (`guard.LoadEmbedder`); nothing
  leaves the computer. Its vectors match ONNX Runtime's to cosine 0.995
  and are no further from fp32 than ONNX Runtime's own
  (`TestEmbedderMatchesONNXRuntime`). A search and a memory are read the
  same way, with no prefix. multilingual-e5-small was tried first: its
  cosines sat in 0.78 to 0.89 for everything, and a Chinese search ranked
  Chinese memories over the English one it meant.
- Switched off, the model folder is deleted (`Set`). The switch is
  `memory-semantic.json` in the config folder; one that can't be read is
  off (`TestNotThereIsWords`).
- What is read: each active or candidate memory's text and why, as an
  one text, keyed by its sha256 in `vectors.bin` beside the model, once,
  and again when its text changes; vectors of texts gone are dropped
  (`TestIndexReadsOnce`). `Keep` reads them in the backend each minute and
  on a nudge (`Poke`); a search reads up to 16 missing ones itself, and
  with none read yet it is by words while Keep reads. The model is let go
  after 10 minutes unused.
- Ranking (`memory.Semantic`, `fuse` in
  [search.go](../../internal/memory/search.go)): the memories whose
  cosine with the query passes `Near` (0.30) and is within `Within` (0.15)
  of the best are fused with the word hits by reciprocal rank (`rrfK` 20),
  pinned ×1.2 and non-global ×1.1. Calibrated on 97 real memories and 16
  queries, half in Chinese for English memories: the one sought scored a
  median 0.47, the rest a median 0.16; 12 of 16 found with ~4 others each
  (`TestSearchFindsByMeaning`).
- Every search goes through it: the MCP server's `memory_search` and the
  Pangu Memory tab, which asks `POST /api/memory/rank` `{q, status, scope?}` (ids, best
  first, not noted as used; null when both searches are off, plus optional
  `hindsight` text results and structured `hits` with bank, ID, type and
  source document for Pangu Memory) and lists what it ranked
  first, then what holds the words. `GET`/`POST /api/memory/semantic`
  `{on}` give the row its state: the download's progress, the memories
  read, and why either failed.

### Backups and sync

Memory goes to another computer in a backup file (the scheduled backups
too) and in sync (WebDAV, S3, GitHub), merged memory by memory, never one
computer's memory.json over the other's.
[sync.go](../../internal/memory/sync.go) owns it.

- What goes (`memory.Bundle`, `Collect`): the memories in every state, the
  projects, the dismissed distilled texts, the suggestions turned down and
  the deletions. The digest published into the agents' instructions and the
  vectors (memembed) are this computer's own and are made again after a
  change. A memory.json that can't be read stops the backup or sync instead
  of going as no memory (`TestCollectUnreadableIsAnError`,
  `TestCollectStopsOnUnreadableMemory`).
- Merging (`Combine`, the same either way round): of two copies of one
  memory, the one changed later stays, unless that change wasn't the user's
  (`Edited` is when the user last changed it) and the other copy is pinned
  or the user's while it isn't: an agent's forget or a tidy on one computer
  never undoes a pin made on another (`TestSyncMachineChangeNeverOverUsersOwn`).
  `Used` and `Uses` are the most of both, and leave `Hash` alone, so a
  search is no change to push (`TestSyncKeepsMostUses`).
- Deleting: `Remove`, and Untidy's delete of a merged memory, note the id
  in `removed` for 180 days (`keepRemoved`), so a computer that still has
  it doesn't bring it back; a copy changed after the deletion stays
  (`TestSyncDeletionStaysDeleted`, `TestSyncEditAfterDeletionKeepsIt`).
- Switches: sync's **Memory** tick (`davsync.Config.Memory`, on unless
  turned off, since a sync file is always sealed with a passphrase), and
  Export's **With memory** and Import's **Bring in memory too**, both on.
  A computer with the tick off sends none and takes none, and leaves the
  server's copy as it was (`TestSyncMemory`, `TestBackupMergesMemory`).
- After a sync or restore changes memory, `library.PublishMemory` writes the
  digests again.

### Promotion

Memory suggests making more of what it holds
([promote.go](../../internal/memory/promote.go)). The suggestions sit
over the In use list, unsearched and not narrowed to a scope
(`memSuggestions` in the library plugin's client.js), and come with
`GET /api/memory` (`suggestions`).

- To hold everywhere (`ToGlobal`): active project memories that say the
  same in two or more projects. The same means the same text (`norm`), or
  at least 60% of their words in common with six words or more on each
  side (`sameWords`); two short texts sharing words are as often two
  facts. A memory whose sources' folders (`Source.Dir`, by the projects'
  roots) are in two projects counts for both. Taken (`Promote`,
  `POST /api/memory/promote`), the one kept first (the user's own or
  pinned, the most used, the latest) becomes global and the others are
  superseded by it, their tags, sources and uses carried over; a global
  memory with the same text already is the one kept. It is the user's
  change, so a sync keeps it (`TestPromoteKeepsTheUsersOwn`,
  `TestPromoteIntoTheGlobalOne`, `TestSuggestGlobalAcrossProjects`,
  `TestSuggestGlobalBySourceFolder`).
- To be a skill (`ToSkill`): an active procedure that searches returned
  five times or more (`skillUses`). Taken (`library.MemorySkill`,
  `POST /api/memory/skill`), it becomes a skill of the library's own: a
  SKILL.md with the first line as its description, named from its first
  words (from its id when it has fewer than two Latin words), given to the
  agents ticked for instructions, or to every agent with skills when none
  is. The memory is archived then, noted with the skill's name
  (`MadeSkill`), so it isn't in the digest beside the skill
  (`TestMemorySkill`, `TestSuggestSkillAndDecline`).
- Turned down (`Decline`, `POST /api/memory/decline`): the key goes in
  `declined` (the last 500), which goes with sync, so it isn't suggested
  on another computer either. A global suggestion's key is its memories'
  ids, so another project joining it is a new suggestion.

## Verification

```sh
mote-run go test ./internal/memory ./internal/backup ./internal/davsync ./internal/memdistill ./internal/memembed ./internal/library
mote-run sh -c 'JIANMU_EMBED_DIR=$HOME/models/pml go test -run Embedder ./internal/pii/guard'
mote-run go test -run 'Distill|Dream' ./internal/gui
mote-run go test -tags nogui -run 'MemoryMCP|OwnMCP' ./internal/gateway
mote-run go test ./internal/browsermcp ./internal/cli
mote-run node --test internal/gui/tests/library-memory.test.cjs internal/gui/tests/library-memory-select.test.cjs internal/gui/tests/library-memory-suggest.test.cjs
```
