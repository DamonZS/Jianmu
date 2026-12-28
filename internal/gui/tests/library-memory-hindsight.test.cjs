const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/mem";
const library = {
  dir: `${HOME}/.jianmu/library`, backups: `${HOME}/.jianmu/backups`, home: HOME,
  agents: [{ id: "codex", name: "Codex", icon: "", instructions: `${HOME}/.codex/AGENTS.md` }],
  instructions: { shared: "", sets: [{ id: "default", name: "", on: true, text: "" }], agents: [] },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
};
const at = (d) => `2026-11-0${d}T10:00:00Z`;
function memories() {
  return {
    memories: [
      { id: "m1", text: "Use pnpm, never npm, in this repo", kind: "rule", scope: "global", origin: "user", status: "active", created: at(1), updated: at(2) },
      { id: "m2", text: "Answers in Chinese", kind: "preference", scope: "global", origin: "user", status: "active", created: at(1), updated: at(1) },
    ],
    projects: {}, digest: true, agents: [],
  };
}
function distill() {
  return {
    on: false, model: "", auto: "dt/small", running: false,
    models: [{ id: "dt/small", name: "Small", providerName: "DT" }, { id: "dt/m1", name: "Model One", providerName: "DT" }],
  };
}
function hindsight(extra = {}) {
  return {
    on: true, model: "", fastest: false, extractModel: "", consolidateModel: "", reflectModel: "",
    localDecision: false,
    state: "ready", auto: "dt/small", autoExtract: "dt/small", autoConsolidate: "dt/small", autoReflect: "dt/small",
    ...extra,
  };
}
function memoryUsage() {
  return {
    calls: 28, input: 18000, output: 2600, cache_read: 6000, cache_write: 2000, cache_unknown: 1000, cache_unknown_calls: 2, cost: 0.125, unpriced: 3,
    rows: [
      { agent: "hindsight", model: "dt/m1", kind: "pangu_retain", calls: 8, input: 7000, output: 900, cache_read: 3000, cache_write: 1000, cost: 0.06, unpriced: 0 },
      { agent: "hindsight", model: "dt/m1", kind: "pangu_dedup", calls: 3, input: 2000, output: 300, cache_read: 1000, cache_write: 500, cost: 0.025, unpriced: 0 },
      { agent: "hindsight", model: "dt/m1", kind: "pangu_consolidate", calls: 4, input: 3000, output: 500, cache_read: 1500, cache_write: 500, cost: 0.02, unpriced: 0 },
      { agent: "hindsight", model: "dt/m1", kind: "pangu_reflect", calls: 2, input: 1500, output: 300, cache_read: 500, cache_write: 0, cost: 0.01, unpriced: 0 },
      { agent: "hindsight", model: "dt/m1", kind: "pangu_page", calls: 3, input: 2000, output: 300, cache_read: 0, cache_write: 0, cost: 0.007, unpriced: 0 },
      { agent: "memory", model: "dt/small", kind: "pangu_learn", calls: 2, input: 1000, output: 100, cache_unknown: 1000, cache_unknown_calls: 2, cost: 0, unpriced: 1 },
      { agent: "memory", model: "dt/small", kind: "pangu_tidy", calls: 1, input: 500, output: 50, cost: 0.003, unpriced: 0 },
      { agent: "memory", model: "dt/small", calls: 5, input: 1000, output: 150, cost: 0, unpriced: 2 },
    ],
  };
}

function server(lang, mem, dist, hs, sent, lib = library, agents = []) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents, profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib });
    if (["/api/library/market/server", "/api/library/servers/agents", "/api/library/servers/on"].includes(url.pathname)) {
      const body = route.request().postDataJSON();
      sent.push({ path: url.pathname, body });
      if (body.id) lib.servers.push({ name: body.id, transport: "stdio", agents: [...body.agents] });
      else if (body.agents) lib.servers[0].agents = body.agents;
      else lib.servers[0].hidden = !body.on;
      return route.fulfill({ json: lib });
    }
    if (url.pathname === "/api/memory/hindsight" && url.searchParams.get("usage") === "today") {
      sent.push({ path: url.pathname + url.search });
      if (hs.usageError) return route.fulfill({ status: 500, json: { error: hs.usageError } });
      return route.fulfill({ json: hs.usage || memoryUsage() });
    }
    if (url.pathname === "/api/memory/hindsight") {
      if (route.request().method() === "POST") {
        const body = route.request().postDataJSON();
        sent.push({ path: url.pathname, body });
        hs.on = body.on;
        hs.model = body.model || "";
        hs.fastest = !!body.fastest;
        hs.extractModel = body.extractModel || "";
        hs.consolidateModel = body.consolidateModel || "";
        hs.reflectModel = body.reflectModel || "";
        hs.localDecision = !!body.localDecision;
        if (body.localDecision) hs.decisionState = hs.decisionOn || "starting";
        else delete hs.decisionState;
        hs.decisionGets = 0;
        hs.state = body.on ? (hs.afterOn || "starting") : "off";
        delete hs.stage;
        delete hs.percent;
        if (body.on && hs.state === "degraded") hs.problem = hs.onProblem || "node";
        else delete hs.problem;
        hs.gets = 0;
      } else if (hs.on) {
        hs.gets = (hs.gets || 0) + 1;
        if (hs.state === "starting" && hs.gets >= (hs.readyAfter || 1)) {
          hs.state = "ready";
          delete hs.stage;
          delete hs.percent;
        }
        if (hs.localDecision && hs.decisionState === "starting") {
          hs.decisionGets = (hs.decisionGets || 0) + 1;
          if (hs.decisionGets >= (hs.decisionReadyAfter || 1)) hs.decisionState = hs.decisionAfter || "ready";
        }
      }
      const out = {
        on: hs.on, model: hs.model, fastest: !!hs.fastest,
        extractModel: hs.extractModel || "", consolidateModel: hs.consolidateModel || "", reflectModel: hs.reflectModel || "",
        localDecision: !!hs.localDecision,
        state: hs.state, auto: hs.auto,
        autoExtract: hs.autoExtract || hs.auto, autoConsolidate: hs.autoConsolidate || hs.auto, autoReflect: hs.autoReflect || hs.auto,
      };
      if (hs.problem) out.problem = hs.problem;
      if (hs.decisionState) out.decisionState = hs.decisionState;
      if (hs.state === "starting" && hs.stage) out.stage = hs.stage;
      if (hs.state === "starting" && typeof hs.percent === "number") out.percent = hs.percent;
      return route.fulfill({ json: out });
    }
    if (url.pathname === "/api/memory/distill") return route.fulfill({ json: dist });
    if (url.pathname === "/api/memory/semantic") return route.fulfill({ json: null });
    if (url.pathname === "/api/memory/console") {
      const body = route.request().postDataJSON();
      sent.push({ path: url.pathname, body });
      if (hs.consoleError) return route.fulfill({ json: { state: "install" } });
      if (!hs.started) { hs.started = true; return route.fulfill({ json: { state: "starting" } }); }
      return route.fulfill({ json: { state: "ready", url: "http://localhost:18321", banks: [{ id: "personal", scope: "global", count: 2 }] } });
    }
    if (url.pathname === "/api/memory/curate") {
      sent.push({ path: url.pathname, body: route.request().postDataJSON() });
      return route.fulfill({ status: 204 });
    }
    if (url.pathname === "/api/memory/rank") {
      const body = route.request().postDataJSON();
      sent.push({ path: url.pathname, body });
      return route.fulfill({ json: { ids: [], hindsight: ["Use pnpm for the docs site"], hits: hs.hits } });
    }
    if (url.pathname === "/api/memory/claudemem") return route.fulfill({ json: { found: false, new: 0 } });
    if (url.pathname === "/api/memory") {
      if (route.request().method() === "POST") {
        const body = route.request().postDataJSON();
        sent.push({ path: url.pathname, body });
        const m = mem.memories.find((x) => x.id === body.id);
        if (m) Object.assign(m, body);
      }
      return route.fulfill({ json: mem });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const view = "#view-library";
const words = {
  en: {
    tab: "Pangu Memory",
    name: "Conversation memory",
    auto: "Automatic (fastest)",
    smart: "Smart saving",
    models: "Memory models",
    extract: "Extraction, deduplication and light consolidation",
    merge: "Consolidation and conflicts",
    reflect: "Deep reflection",
    ld: "Local decision model",
    ldNote: "Runs the decision model on this computer with Docker and NVIDIA. Downloads the model when turned on. If the local model is unavailable, local rules are used instead of a cloud decision model.",
    ldStarting: "Starting the local decision model…",
    ldReady: "Local decision model is ready",
    ldFallback: "The local decision model isn't available. Using local rules instead of a cloud decision model.",
    usage: "Today's memory usage",
    recall: "Local recall",
    autoReflect: "Auto reflection",
    off: "The selected model reads conversations to extract memories.",
    starting: "Jianmu is starting conversation memory…",
    ready: "Conversation memory is ready",
    degraded: "Conversation memory unavailable: {problem}. Chats continue with local memories.",
  },
  zh: {
    tab: "盘古记忆",
    name: "对话记忆",
    auto: "自动（最快）",
    smart: "智能省费",
    models: "记忆模型",
    extract: "提取、去重与轻量整合",
    merge: "整合与冲突判断",
    reflect: "深度反思",
    ld: "本地决策模型",
    ldNote: "使用本机的 Docker 和 NVIDIA 运行决策模型，开启时会下载模型。本机模型不可用时使用本地规则，不转到云端决策模型。",
    ldStarting: "正在启动本地决策模型…",
    ldReady: "本地决策模型已就绪",
    ldFallback: "本机决策模型不可用，使用本地规则，不转到云端决策模型。",
    usage: "今日记忆用量",
    recall: "本地召回",
    autoReflect: "自动反思",
    off: "所选模型会读取对话，提取记忆。",
    starting: "建木正在启动对话记忆…",
    ready: "对话记忆已就绪",
  },
  "zh-TW": {
    tab: "盤古記憶",
    name: "對話記憶",
    auto: "自動（最快）",
    smart: "智慧省費",
    models: "記憶模型",
    extract: "擷取、去重與輕量整合",
    merge: "整合與衝突判斷",
    reflect: "深度反思",
    ld: "本機決策模型",
    ldNote: "使用本機的 Docker 和 NVIDIA 執行決策模型，開啟時會下載模型。本機模型無法使用時使用本機規則，不轉到雲端決策模型。",
    ldStarting: "正在啟動本機決策模型…",
    ldReady: "本機決策模型已就緒",
    ldFallback: "本機決策模型無法使用，使用本機規則，不轉到雲端決策模型。",
    usage: "今日記憶用量",
    recall: "本機召回",
    autoReflect: "自動反思",
    off: "所選模型會讀取對話，擷取記憶。",
    starting: "建木正在啟動對話記憶…",
    ready: "對話記憶已就緒",
  },
  ja: {
    tab: "Pangu Memory",
    name: "会話の記憶",
    auto: "自動（最速）",
    smart: "スマート節約",
    models: "メモリモデル",
    extract: "抽出・重複排除・軽量統合",
    merge: "統合と競合判定",
    reflect: "深いリフレクション",
    ld: "ローカル判定モデル",
    ldNote: "このコンピューターの Docker と NVIDIA で判定モデルを実行します。オンにするとモデルをダウンロードします。ローカルモデルを利用できない場合は、クラウドの判定モデルではなくローカルルールを使用します。",
    ldStarting: "ローカル判定モデルを起動しています…",
    ldReady: "ローカル判定モデルの準備ができました",
    ldFallback: "ローカル判定モデルを利用できないため、クラウドの判定モデルではなくローカルルールを使用しています。",
    usage: "今日のメモリ使用量",
    recall: "ローカル想起",
    autoReflect: "自動リフレクション",
    off: "選択したモデルが会話を読み、記憶を抽出します。",
    starting: "建木は会話の記憶を起動しています…",
    ready: "会話の記憶の準備ができました",
  },
  de: {
    tab: "Pangu Memory",
    name: "Gesprächsgedächtnis",
    auto: "Automatisch (schnellste)",
    smart: "Intelligentes Sparen",
    models: "Memory-Modelle",
    extract: "Extraktion, Deduplizierung und leichte Zusammenführung",
    merge: "Zusammenführung und Konflikte",
    reflect: "Tiefe Reflexion",
    ld: "Lokales Entscheidungsmodell",
    ldNote: "Führt das Entscheidungsmodell auf diesem Computer mit Docker und NVIDIA aus. Beim Einschalten wird das Modell heruntergeladen. Wenn das lokale Modell nicht verfügbar ist, werden lokale Regeln statt eines Cloud-Entscheidungsmodells verwendet.",
    ldStarting: "Das lokale Entscheidungsmodell wird gestartet…",
    ldReady: "Das lokale Entscheidungsmodell ist bereit",
    ldFallback: "Das lokale Entscheidungsmodell ist nicht verfügbar. Statt eines Cloud-Entscheidungsmodells werden lokale Regeln verwendet.",
    usage: "Heutige Speichernutzung",
    recall: "Lokaler Abruf",
    autoReflect: "Automatische Reflexion",
    off: "Das gewählte Modell liest Gespräche, um Erinnerungen zu extrahieren.",
    starting: "Jianmu startet das Gesprächsgedächtnis…",
    ready: "Das Gesprächsgedächtnis ist bereit",
  },
};

const problems = {
  node: "Node.js couldn't be installed",
  uvx: "uvx couldn't be installed",
  python: "Python couldn't be installed",
  model: "No model is available",
  runtime: "The local memory runtime couldn't be downloaded",
  models: "The local memory model couldn't be downloaded",
  startup: "The local memory service couldn't start",
  timeout: "The local memory service timed out during startup",
  port: "Port 9078 is in use",
  daemon: "The local memory service isn't responding",
  request: "A request failed",
  write: "Writing a memory failed",
  gateway: "The gateway isn't available",
};

const stages = {
  node: "Setting up Node.js for conversation memory…",
  uvx: "Setting up uvx for conversation memory…",
  python: "Setting up Python for conversation memory…",
  runtime: "Downloading the local memory runtime…",
  models: "Downloading the local memory model…",
  startup: "Starting the local memory service…",
};

const retryable = ["node", "uvx", "python", "runtime", "models", "startup", "timeout", "port", "daemon"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": applying Pangu tools changes only the selected agents, not chat or instruction routing", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const ctx = await browser.newContext({ viewport: { width: 420, height: 760 } });
    await ctx.addInitScript(() => localStorage.setItem("jianmu.libTab", "memory"));
    const page = await ctx.newPage();
    const sent = [];
    const lib = structuredClone(library);
    lib.agents[0].mcp = `${HOME}/.codex/config.toml`;
    lib.agents.push({ id: "claude", name: "Claude Code", icon: "", mcp: `${HOME}/.claude.json` }, { id: "editor", name: "Editor", icon: "" });
    const mem = { ...memories(), agents: ["claude"] };
    const connected = [{ id: "codex", name: "Codex", icon: "", wired: true, fields: [] }];
    await page.route("**/*", server("zh", mem, distill(), hindsight(), sent, lib, connected));
    const open = async () => {
      await page.goto("http://jianmu.test/");
      await page.locator('button[data-view="library"]').click();
      await page.locator(".lib-memtools").waitFor();
    };
    await open();
    assert.match(await page.locator(".lib-memhindsight").textContent(), /已接入建木：Codex/);
    assert.match(await page.locator(".lib-memdigest").textContent(), /Claude Code/);
    const edit = page.locator(".lib-memtools").getByText("应用到 Agent", { exact: true });
    await edit.click();
    const picker = page.locator("#modal .lib-memory-agents");
    assert.equal(await picker.locator("[data-agent]").count(), 2);
    assert.ok(await picker.locator(".primary").isDisabled());
    await picker.locator('[data-agent="codex"]').click();
    await picker.locator(".primary").click();
    await picker.waitFor({ state: "hidden" });
    assert.deepEqual(sent, [{ path: "/api/library/market/server", body: { id: "jianmu-memory", values: {}, agents: ["codex"] } }]);
    assert.match(await page.locator(".lib-memtools .sub").textContent(), /Codex/);
    lib.servers[0].agents.push("hidden");
    await open();
    await edit.click();
    assert.equal(await picker.locator('[data-agent="codex"]').getAttribute("aria-pressed"), "true");
    await picker.locator('[data-agent="codex"]').click();
    await picker.locator('[data-agent="claude"]').click();
    await picker.locator(".primary").click();
    await picker.waitFor({ state: "hidden" });
    assert.deepEqual(sent.slice(1), [{ path: "/api/library/servers/agents", body: { name: "jianmu-memory", agents: ["hidden", "claude"] } }]);
    lib.servers[0].hidden = true;
    await open();
    assert.equal(await edit.count(), 0);
    await page.locator(".lib-memtools .lib-switch").click();
    await edit.waitFor();
    assert.deepEqual(sent.at(-1), { path: "/api/library/servers/on", body: { name: "jianmu-memory", on: true } });
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1));
  });

  test(engine + ": Pangu tools open the managed bank and corrections stay with the source", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const ctx = await browser.newContext({ viewport: { width: 660, height: 633 }, reducedMotion: "reduce" });
    await ctx.addInitScript(() => localStorage.setItem("jianmu.libTab", "memory"));
    const page = await ctx.newPage();
    const sent = [];
    const hit = { bank: "personal", id: "123e4567-e89b-12d3-a456-426614174000", type: "world", text: "Use pnpm for the docs site", documentId: "doc1" };
    const hs = hindsight({ hits: [hit], consoleError: true });
    const fixture = server("en", memories(), distill(), hs, sent);
    await page.route("**/*", route => new URL(route.request().url()).port === "18321"
      ? route.fulfill({ contentType: "text/html", body: "<p>Managed bank</p>" }) : fixture(route));
    await page.goto("http://localhost:18320/");
    await page.locator('button[data-view="library"]').click();
    await page.locator('[data-memory-view="home"]').click();
    const modal = page.locator("#modal");
    await modal.getByText("Try again", { exact: true }).waitFor();
    hs.consoleError = false;
    await modal.getByText("Try again", { exact: true }).click();
    const frame = modal.locator("iframe");
    await frame.waitFor();
    assert.equal(await frame.getAttribute("src"), "http://localhost:18321/banks/jianmu%3A%3Apersonal?view=home");
    assert.deepEqual(sent.filter(item => item.path === "/api/memory/console").map(item => item.body.start), [true, true, false]);
    await modal.getByText("Close", { exact: true }).click();
    await modal.waitFor({ state: "hidden" });
    await page.locator(".lib-memory-more").click();
    await page.locator(".proto-menu .pm-item", { hasText: "Bank operations" }).click();
    await frame.waitFor();
    assert.match(await frame.getAttribute("src"), /view=profile&bankConfigTab=operations$/);
    await modal.getByText("Close", { exact: true }).click();
    await modal.waitFor({ state: "hidden" });
    await page.locator("input.lib-memq").fill("pnpm");
    await page.locator(".lib-memrecall button").click();
    assert.match(await modal.textContent(), /doc1/);
    await modal.locator("textarea").fill("Use pnpm everywhere");
    await modal.getByText("Save", { exact: true }).click();
    await modal.waitFor({ state: "hidden" });
    assert.deepEqual(sent.findLast(item => item.path === "/api/memory/curate")?.body, { id: hit.id, bank: hit.bank, text: "Use pnpm everywhere" });
    await page.locator(".lib-memrecall button").click();
    await modal.getByText("Invalidate memory", { exact: true }).click();
    assert.equal(sent.filter(item => item.path === "/api/memory/curate").length, 1);
    await modal.getByText("Confirm invalidation", { exact: true }).click();
    await modal.getByText("Undo", { exact: true }).click();
    await modal.getByText("Invalidate memory", { exact: true }).waitFor();
    assert.deepEqual(sent.filter(item => item.path === "/api/memory/curate").slice(1).map(item => item.body.state), ["invalidated", "valid"]);
    assert.equal(sent.filter(item => item.path === "/api/memory").length, 0);
  });

  test(engine + ": Hindsight has its own row, switch, model and status in the Memory tab", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const w = words[lang];
        const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("jianmu.libTab", "memory"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const sent = [];
        const mem = memories();
        const dist = distill();
        const hs = hindsight({ on: false, state: "off" });
        await page.route("**/*", server(lang, mem, dist, hs, sent));
        const open = async () => {
          await page.goto("http://jianmu.test/");
          await page.locator('button[data-view="library"]').click();
          await page.locator(`${view} .lib-memhindsight`).waitFor();
        };
        const row = page.locator(`${view} .lib-memhindsight`);
        const picker = row.locator(".lib-hsmodel");
        const sw = row.locator(".lib-acts > button.lib-switch");
        const more = row.locator("details.lib-hsmodelmore");
        const fits = async () => {
          assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "the page scrolls sideways");
          const card = await page.locator(`${view} .lib-memcard`).boundingBox();
          for (const b of await row.locator(":scope > *, .lib-acts > *, .lib-hshead > *, .lib-hsmode").all()) {
            const r = await b.boundingBox();
            if (r) assert.ok(r.x + r.width <= card.x + card.width + 1, "the row is cut off");
          }
        };
        await open();

        const tabs = page.locator(`${view} .lib-tabs .opt`);
        assert.equal((await tabs.nth(1).textContent()).trim(), w.tab);
        assert.equal(await tabs.nth(1).getAttribute("data-seg"), "memory");
        assert.equal((await page.locator(`${view} .lib-tabs .opt.on`).textContent()).trim(), w.tab);
        assert.equal(await row.locator(".name").textContent(), w.name);
        assert.equal(await row.locator(".lib-hsver").textContent(), "2.0");
        assert.equal(await row.locator(".lib-hsusage").textContent(), w.usage);
        assert.deepEqual(await row.locator(".lib-hsmode").allTextContents(), [w.recall, w.autoReflect]);
        assert.equal(await row.locator(".lib-hsmode.on").count(), 0, "items off with conversation memory");
        assert.equal(await sw.getAttribute("aria-label"), w.name);
        assert.equal(await row.locator(".sub").textContent(), w.off);
        assert.equal(await sw.getAttribute("aria-checked"), "false");
        assert.equal(await picker.textContent(), w.smart);
        assert.equal(await page.locator(`${view} select`).count(), 0, "a native select");
        assert.equal(await page.locator(`${view} .lib-memdistill button.lib-switch`).getAttribute("aria-checked"), "false");
        assert.equal(await page.locator(`${view} .lib-memdistill .lib-distmodel`).count(), 0);
        assert.equal(await more.locator("summary").textContent(), w.models);
        await more.locator("summary").click();
        const phases = more.locator(".lib-hsmodelrow");
        assert.equal(await phases.count(), 3);
        for (const [i, label] of [w.extract, w.merge, w.reflect].entries()) {
          assert.equal(await phases.nth(i).locator(":scope > span").textContent(), label);
          assert.match(await phases.nth(i).locator(".lib-hsphase").textContent(), /Small/);
        }
        await fits();

        await picker.click();
        assert.equal(await page.locator(".proto-menu .pm-item").count(), 4);
        assert.equal(await page.locator(".proto-menu .pm-item").first().locator(".pm-name").textContent(), w.smart);
        assert.match(await page.locator(".proto-menu .pm-item").nth(1).textContent(), new RegExp(w.auto.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
        assert.match(await page.locator(".proto-menu .pm-item").nth(1).textContent(), /Small/);
        await page.locator(".proto-menu .pm-item", { hasText: "Model One" }).click();
        await page.waitForFunction(() => /Model One/.test(document.querySelector("#view-library .lib-memhindsight .lib-hsmodel")?.textContent || ""));
        assert.deepEqual(sent.at(-1), { path: "/api/memory/hindsight", body: { on: false, model: "dt/m1" } });

        await sw.click();
        await page.waitForFunction(() => document.querySelector("#view-library .lib-memhindsight > .lib-acts > button.lib-switch")?.getAttribute("aria-checked") === "true");
        assert.deepEqual(sent.at(-1), { path: "/api/memory/hindsight", body: { on: true, model: "dt/m1" } });
        await row.locator(".sub", { hasText: w.starting }).waitFor();
        await row.locator(".sub", { hasText: w.ready }).waitFor({ timeout: 8000 });
        assert.equal(await row.locator(".sub.err").count(), 0, "a healthy row is not an error");
        assert.equal(await row.locator(".lib-hsmode.on").count(), 2, "local recall and auto reflection are on");
        const decision = more.locator(".lib-hsdecision");
        const local = decision.locator("button.lib-switch");
        assert.equal(await local.getAttribute("aria-label"), w.ld);
        assert.equal(await decision.locator(".lib-hsdecisionnote").textContent(), w.ldNote);
        hs.afterOn = "ready";
        hs.decisionAfter = lang === "zh" ? "fallback" : "ready";
        await local.click();
        await decision.locator(".lib-hsdecisionstate", { hasText: w.ldStarting }).waitFor();
        assert.deepEqual(sent.at(-1).body, { on: true, model: "dt/m1", localDecision: true });
        await decision.locator(".lib-hsdecisionstate", { hasText: hs.decisionAfter === "ready" ? w.ldReady : w.ldFallback }).waitFor({ timeout: 8000 });
        assert.equal(await decision.locator(".lib-hsdecisionnote").count(), 0);
        await local.click();
        await decision.locator(".lib-hsdecisionnote").waitFor();
        assert.deepEqual(sent.at(-1).body, { on: true, model: "dt/m1", localDecision: false });
        delete hs.afterOn;
        await fits();

        const search = page.locator(`${view} input.lib-memq`);
        const recalled = page.locator(`${view} .lib-memrecall`);
        await search.fill("pnpm");
        await recalled.waitFor();
        assert.match(await recalled.textContent(), /Use pnpm for the docs site/);
        assert.ok((await recalled.textContent()).includes(w.name));
        assert.equal(await recalled.locator("button, input, .chev").count(), 0);
        assert.equal(await page.locator(`${view} .lib-mems .lib-mem`).count(), 2);
        assert.deepEqual(sent.at(-1), { path: "/api/memory/rank", body: { q: "pnpm", status: "active" } });
        await page.locator(`${view} .lib-memstatus .opt`).last().click();
        await recalled.waitFor({ state: "detached" });
        await search.fill("");
        await page.locator(`${view} .lib-memstatus .opt`).first().click();

        await picker.click();
        await page.locator(".proto-menu .pm-item").first().click();
        await page.waitForFunction((label) => document.querySelector("#view-library .lib-memhindsight .lib-hsmodel")?.textContent === label, w.smart);
        assert.deepEqual(sent.at(-1), { path: "/api/memory/hindsight", body: { on: true, model: "" } });
        assert.equal(await picker.textContent(), w.smart);

        await sw.click();
        await page.waitForFunction(() => document.querySelector("#view-library .lib-memhindsight > .lib-acts > button.lib-switch")?.getAttribute("aria-checked") === "false");
        assert.deepEqual(sent.at(-1), { path: "/api/memory/hindsight", body: { on: false, model: "" } });
        assert.equal(await row.locator(".lib-hsmode.on").count(), 0, "local recall and auto reflection turn off");
        assert.equal(await row.locator(".sub").textContent(), w.off);
        assert.equal(sent.filter((x) => x.path === "/api/memory/distill").length, 0, "distill was changed");
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });

  test(engine + ": memory model picks follow defaults and survive mode changes, switches and retries", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const ctx = await browser.newContext({ viewport: { width: 420, height: 860 }, reducedMotion: "reduce" });
    await ctx.addInitScript(() => { try { localStorage.setItem("jianmu.libTab", "memory"); } catch {} });
    const page = await ctx.newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    page.on("pageerror", (e) => errors.push(e.message));
    const sent = [];
    const mem = memories();
    const dist = distill();
    const hs = hindsight({ autoConsolidate: "dt/m1", autoReflect: "dt/m1" });
    await page.route("**/*", server("en", mem, dist, hs, sent));
    const row = page.locator(`${view} .lib-memhindsight`);
    const picker = row.locator(".lib-hsmodel");
    const phase = (i) => row.locator(".lib-hsmodelrow").nth(i).locator(".lib-hsphase");
    const last = () => sent.findLast((x) => x.path === "/api/memory/hindsight")?.body;
    await page.goto("http://jianmu.test/");
    await page.locator('button[data-view="library"]').click();
    await row.waitFor();
    await row.locator("details.lib-hsmodelmore > summary").click();

    assert.equal(await picker.textContent(), "Smart saving");
    assert.equal(await phase(0).textContent(), "Default · Small");
    assert.equal(await phase(1).textContent(), "Default · Model One");
    assert.equal(await phase(2).textContent(), "Default · Model One");

    await phase(0).click();
    assert.equal(await page.locator(".proto-menu .pm-item").count(), 3);
    assert.match(await page.locator(".proto-menu .pm-item").first().textContent(), /Default/);
    assert.match(await page.locator(".proto-menu .pm-item").first().textContent(), /Small/);
    await page.locator(".proto-menu .pm-item", { hasText: "Model One" }).click();
    await page.waitForFunction(() => /Model One/.test(document.querySelector("#view-library .lib-memhindsight .lib-hsmodelrow .lib-hsphase")?.textContent || ""));
    assert.deepEqual(last(), { on: true, model: "", extractModel: "dt/m1" });

    await phase(1).click();
    await page.locator(".proto-menu .pm-item", { hasText: "Small" }).click();
    await page.waitForFunction(() => /Small/.test(document.querySelectorAll("#view-library .lib-memhindsight .lib-hsphase")[1]?.textContent || ""));
    assert.deepEqual(last(), { on: true, model: "", extractModel: "dt/m1", consolidateModel: "dt/small" });

    await picker.click();
    await page.locator(".proto-menu .pm-item", { hasText: "Automatic (fastest)" }).click();
    await page.waitForFunction(() => document.querySelector("#view-library .lib-memhindsight .lib-hsmodel")?.textContent === "Automatic (fastest)");
    assert.deepEqual(last(), { on: true, model: "", fastest: true, extractModel: "dt/m1", consolidateModel: "dt/small" });
    assert.match(await picker.getAttribute("title"), /Small/);
    assert.equal(await phase(2).textContent(), "Default · Small", "the default stage follows the fastest mode");

    await row.locator(".lib-acts > button.lib-switch").click();
    await page.waitForFunction(() => document.querySelector("#view-library .lib-memhindsight > .lib-acts > button.lib-switch")?.getAttribute("aria-checked") === "false");
    assert.deepEqual(last(), { on: false, model: "", fastest: true, extractModel: "dt/m1", consolidateModel: "dt/small" });

    await row.locator(".lib-acts > button.lib-switch").click();
    await page.waitForFunction(() => document.querySelector("#view-library .lib-memhindsight > .lib-acts > button.lib-switch")?.getAttribute("aria-checked") === "true");
    assert.deepEqual(last(), { on: true, model: "", fastest: true, extractModel: "dt/m1", consolidateModel: "dt/small" });
    await row.locator(".sub", { hasText: "Conversation memory is ready" }).waitFor({ timeout: 8000 });

    await picker.click();
    await page.locator(".proto-menu .pm-item").first().click();
    await page.waitForFunction(() => document.querySelector("#view-library .lib-memhindsight .lib-hsmodel")?.textContent === "Smart saving");
    assert.deepEqual(last(), { on: true, model: "", extractModel: "dt/m1", consolidateModel: "dt/small" });
    assert.equal("fastest" in last(), false, "switching back to the default clears the fastest flag");
    assert.equal(await phase(2).textContent(), "Default · Model One", "the default stage returns to its smart candidate");

    await phase(0).click();
    await page.locator(".proto-menu .pm-item").first().click();
    await page.waitForFunction(() => /^Default/.test(document.querySelector("#view-library .lib-memhindsight .lib-hsmodelrow .lib-hsphase")?.textContent || ""));
    assert.deepEqual(last(), { on: true, model: "", consolidateModel: "dt/small" });

    hs.state = "degraded";
    hs.problem = "node";
    hs.gets = 0;
    await page.reload();
    await page.locator('button[data-view="library"]').click();
    await row.waitFor();
    const retry = row.locator(".lib-memory-retry");
    await retry.waitFor();
    await retry.click();
    await row.locator(".sub", { hasText: "Conversation memory is ready" }).waitFor({ timeout: 8000 });
    assert.deepEqual(last(), { on: true, model: "", consolidateModel: "dt/small" });

    await row.locator("details.lib-hsmodelmore > summary").click();
    await phase(1).click();
    await page.locator(".proto-menu .pm-item").first().click();
    await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-memhindsight .lib-hsphase")[1]?.textContent === "Default · Model One");
    assert.deepEqual(last(), { on: true, model: "" }, "no overrides sends the legacy body");
    assert.deepEqual(errors, []);
    await ctx.close();
  });

  test(engine + ": Pangu Memory is on by default and an off choice survives reload", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) {
      await t.test(lang, async () => {
        const w = words[lang];
        const ctx = await browser.newContext({ viewport: { width: 980, height: 860 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("jianmu.libTab", "memory"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const sent = [];
        const hs = hindsight();
        await page.route("**/*", server(lang, memories(), distill(), hs, sent));
        const row = page.locator(`${view} .lib-memhindsight`);
        const sw = row.locator(".lib-acts > button.lib-switch");
        const open = async () => {
          await page.goto("http://jianmu.test/");
          await page.locator('button[data-view="library"]').click();
          await row.waitFor();
        };

        await open();
        assert.equal((await page.locator(`${view} .lib-tabs .opt.on`).textContent()).trim(), w.tab);
        assert.equal(await page.locator(`${view} .lib-tabs .opt.on`).getAttribute("data-seg"), "memory");
        assert.equal(await row.locator(".name").textContent(), w.name);
        assert.equal(await sw.getAttribute("aria-label"), w.name);
        assert.equal(await sw.getAttribute("aria-checked"), "true");
        assert.equal(await row.locator(".sub").textContent(), w.ready);

        await sw.click();
        await page.waitForFunction(() => document.querySelector("#view-library .lib-memhindsight > .lib-acts > button.lib-switch")?.getAttribute("aria-checked") === "false");
        assert.deepEqual(sent.at(-1), { path: "/api/memory/hindsight", body: { on: false, model: "" } });
        assert.equal(await row.locator(".sub").textContent(), w.off);
        const posts = sent.filter((x) => x.path === "/api/memory/hindsight").length;

        await page.reload();
        await page.locator('button[data-view="library"]').click();
        await row.waitFor();
        assert.equal(await sw.getAttribute("aria-checked"), "false");
        assert.equal(await row.locator(".sub").textContent(), w.off);
        assert.equal(sent.filter((x) => x.path === "/api/memory/hindsight").length, posts, "reloading turned Pangu Memory back on");
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });

  test(engine + ": first start shows each setup stage and its percent while conversation memory starts", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const ctx = await browser.newContext({ viewport: { width: 420, height: 860 }, reducedMotion: "reduce" });
    await ctx.addInitScript(() => { try { localStorage.setItem("jianmu.libTab", "memory"); } catch {} });
    const page = await ctx.newPage();
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    page.on("pageerror", (e) => errors.push(e.message));
    const sent = [];
    const hs = hindsight({ on: true, state: "starting", stage: "node", percent: 0, readyAfter: 999 });
    await page.route("**/*", server("en", memories(), distill(), hs, sent));
    const row = page.locator(`${view} .lib-memhindsight`);
    const open = async () => {
      await page.goto("http://jianmu.test/");
      await page.locator('button[data-view="library"]').click();
      await row.locator(".sub").waitFor();
    };
    const fits = async (what) => {
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), `${what} scrolls sideways`);
    };
    await open();
    assert.equal(await row.locator(".sub").textContent(), stages.node + " · 0%");
    await fits("the first stage");
    for (const [name, line] of Object.entries(stages)) {
      if (name === "node") continue;
      hs.stage = name;
      if (name === "models") hs.percent = 42;
      else delete hs.percent;
      await open();
      assert.equal(await row.locator(".sub").textContent(), line + (name === "models" ? " · 42%" : ""), name);
      await fits(name);
    }
    hs.stage = "models";
    hs.percent = 80;
    await page.waitForFunction((expected) => document.querySelector("#view-library .lib-memhindsight .sub")?.textContent === expected,
      stages.models + " · 80%", { timeout: 8000 });
    delete hs.percent;
    await page.waitForFunction((expected) => document.querySelector("#view-library .lib-memhindsight .sub")?.textContent === expected,
      stages.models, { timeout: 8000 });
    delete hs.stage;
    await page.waitForFunction((expected) => document.querySelector("#view-library .lib-memhindsight .sub")?.textContent === expected,
      words.en.starting, { timeout: 8000 });
    hs.state = "ready";
    await row.locator(".sub", { hasText: words.en.ready }).waitFor({ timeout: 8000 });
    await ctx.close();
    assert.deepEqual(errors, []);
  });

  test(engine + ": Hindsight degrades with a clear reason, polls while degraded, and keeps an open memory edit", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const open = async (lang, width, hs, mem, dist, sent) => {
      const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
      await ctx.addInitScript(() => { try { localStorage.setItem("jianmu.libTab", "memory"); } catch {} });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, mem, dist, hs, sent));
      await page.goto("http://jianmu.test/");
      await page.locator('button[data-view="library"]').click();
      await page.locator(`${view} .lib-memhindsight`).waitFor();
      return [ctx, page];
    };

    for (const [problem, why] of Object.entries(problems)) {
      const sent = [];
      const mem = memories();
      const hs = hindsight({ on: true, state: "degraded", problem, model: "dt/m1" });
      const [ctx, page] = await open("en", 980, hs, mem, distill(), sent);
      const row = page.locator(`${view} .lib-memhindsight`);
      const text = await row.locator(".sub.err").textContent();
      assert.equal(text, words.en.degraded.replace("{problem}", why), problem + ": " + text);
      assert.equal(await row.locator(".lib-acts > button.lib-switch").getAttribute("aria-checked"), "true");
      assert.equal(await row.locator(".lib-hsmodel").count(), 1, problem + ": no model picker");
      assert.match(await row.locator(".lib-hsmodel").textContent(), /Model One/, problem + ": model was not kept");
      const retry = row.locator(".lib-memory-retry");
      if (retryable.includes(problem)) {
        await retry.click();
        await row.locator(".sub", { hasText: words.en.ready }).waitFor({ timeout: 8000 });
        assert.deepEqual(sent.findLast(item => item.path === "/api/memory/hindsight")?.body, { on: true, model: "dt/m1" });
        assert.match(await row.locator(".lib-hsmodel").textContent(), /Model One/, problem + ": model was not kept");
      }
      assert.equal(await retry.count(), 0);
      await ctx.close();
    }

    {
      const sent = [];
      const mem = memories();
      const hs = hindsight({ on: true, state: "degraded", problem: "node" });
      hs.gets = 0;
      const [ctx, page] = await open("en", 980, hs, mem, distill(), sent);
      await page.waitForTimeout(2300);
      assert.ok(hs.gets > 0, "degraded did not poll");
      hs.state = "ready";
      delete hs.problem;
      await page.locator(`${view} .lib-memhindsight .sub`, { hasText: words.en.ready }).waitFor({ timeout: 8000 });
      const atReady = hs.gets;
      await page.waitForTimeout(2300);
      assert.equal(hs.gets, atReady, "ready kept polling");
      await ctx.close();
    }

    {
      const sent = [];
      const mem = memories();
      const dist = distill();
      const hs = hindsight({ on: false, state: "off" });
      const [ctx, page] = await open("en", 980, hs, mem, dist, sent);
      const rows = page.locator(`${view} .lib-mems .lib-mem`);
      await rows.first().waitFor();
      await rows.filter({ hasText: "Use pnpm" }).click();
      const ta = page.locator(`${view} textarea[data-lib="mem:m1"]`);
      await ta.waitFor();
      await ta.fill("Use pnpm in this repo");
      const row = page.locator(`${view} .lib-memhindsight`);
      await row.locator(".lib-acts > button.lib-switch").click();
      await row.locator(".sub", { hasText: words.en.starting }).waitFor();
      await row.locator(".sub", { hasText: words.en.ready }).waitFor({ timeout: 8000 });
      assert.equal(await ta.inputValue(), "Use pnpm in this repo");
      assert.equal(await page.locator(`${view} .lib-memdetail`).count(), 1, "the edit closed");
      await page.locator(`${view} .lib-tabs .opt`).first().click();
      await page.locator(`${view} .lib-tabs .opt`).nth(1).click();
      await page.locator(`${view} .lib-memdetail`).waitFor();
      assert.equal(await page.locator(`${view} textarea[data-lib="mem:m1"]`).inputValue(), "Use pnpm in this repo");
      await page.locator(`${view} .lib-memdetail .primary`).click();
      await page.waitForFunction(() => !document.querySelector("#view-library .lib-memdetail"));
      const saved = sent.findLast((x) => x.path === "/api/memory");
      assert.equal(saved.body.text, "Use pnpm in this repo");
      assert.equal(saved.body.id, "m1");
      await ctx.close();
    }
    assert.deepEqual(errors, []);
  });

  test(engine + ": Pangu Memory 2.0 loads today's usage on demand with model, purpose and unpriced details", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) {
      await t.test(lang, async () => {
        const w = words[lang];
        const ctx = await browser.newContext({ viewport: { width: 420, height: 860 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("jianmu.libTab", "memory"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const sent = [];
        const hs = hindsight({ usage: memoryUsage() });
        await page.route("**/*", server(lang, memories(), distill(), hs, sent));
        await page.goto("http://jianmu.test/");
        await page.locator('button[data-view="library"]').click();
        const row = page.locator(`${view} .lib-memhindsight`);
        await row.waitFor();
        const tr = (key, vars = {}) => page.evaluate(([l, k, v]) => ((l !== "en" && I18N[l]?.[k]) || k).replace(/\{(\w+)\}/g, (_, n) => v[n]), [lang, key, vars]);
        assert.equal(await row.locator(".lib-hsver").textContent(), "2.0");
        assert.equal(await row.locator(".lib-hsusage").textContent(), w.usage);
        assert.deepEqual(await row.locator(".lib-hsmode").allTextContents(), [w.recall, w.autoReflect]);
        assert.equal(await row.locator(".lib-hsmode.on").count(), 2);
        assert.equal(sent.filter((x) => x.path === "/api/memory/hindsight?usage=today").length, 0, "usage was read before opening");

        await row.locator(".lib-hsusage").click();
        const modal = page.locator("#modal .lib-memusage");
        await modal.waitFor();
        await modal.locator(".lib-mu-total").waitFor();
        assert.equal(sent.filter((x) => x.path === "/api/memory/hindsight?usage=today").length, 1);
        assert.equal(await modal.locator(".ehead b").textContent(), w.usage);
        const total = (metric) => modal.locator(`.lib-mu-metric[data-metric="${metric}"] .v`);
        assert.equal(await total("calls").textContent(), "28");
        assert.equal(await total("input").textContent(), "18.0K");
        assert.equal(await total("output").textContent(), "2.6K");
        assert.equal(await total("hit").textContent(), "24%");
        assert.equal(await total("cost").textContent(), "$0.125+");
        assert.equal(await modal.locator(".lib-mu-body > .lib-mu-warn").textContent(), await tr("{n} calls had no known price and are not counted", { n: 3 }));

        const rows = modal.locator(".lib-mu-row");
        assert.equal(await rows.count(), 8);
        assert.deepEqual(await modal.locator(".lib-mu-kind").allTextContents(), [
          await tr("Memory extraction"),
          await tr("Deduplicate memories"),
          await tr("Consolidate memories"),
          await tr("Deep reflection"),
          await tr("Update knowledge pages"),
          await tr("Learn from conversations"),
          await tr("Tidy memories"),
          await tr("Other memory calls"),
        ]);
        assert.deepEqual(await modal.locator(".lib-mu-src").allTextContents(), [
          await tr("Pangu Memory"), await tr("Pangu Memory"), await tr("Pangu Memory"), await tr("Pangu Memory"), await tr("Pangu Memory"),
          await tr("Jianmu memory"), await tr("Jianmu memory"), await tr("Jianmu memory"),
        ]);
        const first = rows.first();
        assert.equal(await first.locator(".lib-mu-model").textContent(), "dt/m1");
        assert.equal(await first.locator('.lib-mu-val[data-metric="calls"] b').textContent(), "8");
        assert.equal(await first.locator('.lib-mu-val[data-metric="input"] b').textContent(), "7.0K");
        assert.equal(await first.locator('.lib-mu-val[data-metric="output"] b').textContent(), "900");
        assert.equal(await first.locator('.lib-mu-val[data-metric="hit"] b').textContent(), "27%");
        assert.equal(await first.locator('.lib-mu-val[data-metric="cost"] b').textContent(), "$0.060");
        const unpricedOne = rows.nth(5);
        assert.equal(await unpricedOne.locator('.lib-mu-val[data-metric="hit"] b').textContent(), "—");
        assert.equal(await unpricedOne.locator('.lib-mu-val[data-metric="cost"] b').textContent(), "—");
        assert.equal(await unpricedOne.locator(".lib-mu-warn").textContent(), await tr("{n} call had no known price and is not counted", { n: 1 }));
        const unpricedTwo = rows.nth(7);
        assert.equal(await unpricedTwo.locator('.lib-mu-val[data-metric="cost"] b').textContent(), "—");
        assert.equal(await unpricedTwo.locator(".lib-mu-warn").textContent(), await tr("{n} calls had no known price and are not counted", { n: 2 }));

        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "the page scrolls sideways");
        const box = await modal.boundingBox();
        for (const item of await modal.locator(".lib-mu-metric, .lib-mu-row").all()) {
          const r = await item.boundingBox();
          if (r) assert.ok(r.x + r.width <= box.x + box.width + 1, "a usage cell is cut off");
        }
        assert.equal(await modal.evaluate((el) => el.scrollWidth <= el.clientWidth + 1), true, "the usage editor scrolls sideways");
        await modal.locator(".bar button").click();
        await modal.waitFor({ state: "detached" });
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
