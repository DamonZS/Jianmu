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
  return { on: true, model: "", state: "ready", auto: "dt/small", ...extra };
}

function server(lang, mem, dist, hs, sent) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: library });
    if (url.pathname === "/api/memory/hindsight") {
      if (route.request().method() === "POST") {
        const body = route.request().postDataJSON();
        sent.push({ path: url.pathname, body });
        hs.on = body.on;
        hs.model = body.model;
        hs.state = body.on ? (hs.afterOn || "starting") : "off";
        if (body.on && hs.state === "degraded") hs.problem = hs.onProblem || "node";
        else delete hs.problem;
        hs.gets = 0;
      } else if (hs.on) {
        hs.gets = (hs.gets || 0) + 1;
        if (hs.state === "starting" && hs.gets >= (hs.readyAfter || 1)) hs.state = "ready";
      }
      const out = { on: hs.on, model: hs.model, state: hs.state, auto: hs.auto };
      if (hs.problem) out.problem = hs.problem;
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
    off: "Combine Jianmu memories with Hindsight. The selected model reads conversations to extract memories.",
    starting: "Hindsight is starting the local service…",
    ready: "Hindsight is running on this computer",
    degraded: "Hindsight unavailable: {problem}. Conversations continue with Jianmu memories.",
  },
  zh: {
    tab: "盘古记忆",
    name: "对话记忆",
    auto: "自动（最快）",
    off: "同时使用建木记忆和 Hindsight。所选模型会读取对话，提取记忆。",
    starting: "Hindsight 正在启动本机服务…",
    ready: "Hindsight 正在这台电脑上运行",
  },
  "zh-TW": {
    tab: "盤古記憶",
    name: "對話記憶",
    auto: "自動（最快）",
    off: "同時使用建木記憶和 Hindsight。所選模型會讀取對話，擷取記憶。",
    starting: "Hindsight 正在啟動本機服務…",
    ready: "Hindsight 正在這台電腦上執行",
  },
  ja: {
    tab: "Pangu Memory",
    name: "会話の記憶",
    auto: "自動（最速）",
    off: "Jianmu の記憶と Hindsight を併用します。選択したモデルが会話を読み、記憶を抽出します。",
    starting: "Hindsight はローカルサービスを起動しています…",
    ready: "Hindsight はこのコンピューター上で実行中です",
  },
  de: {
    tab: "Pangu Memory",
    name: "Gesprächsgedächtnis",
    auto: "Automatisch (schnellste)",
    off: "Jianmu-Erinnerungen mit Hindsight kombinieren. Das gewählte Modell liest Gespräche, um Erinnerungen zu extrahieren.",
    starting: "Hindsight startet den lokalen Dienst…",
    ready: "Hindsight läuft auf diesem Computer",
  },
};

const problems = {
  node: "Node.js isn't installed",
  uvx: "uvx isn't installed",
  model: "No model is available",
  runtime: "The runtime couldn't start",
  daemon: "The local service stopped",
  request: "A request failed",
  write: "Writing a memory failed",
  gateway: "The gateway isn't available",
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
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
        const sw = row.locator("button.lib-switch");
        const fits = async () => {
          assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "the page scrolls sideways");
          const card = await page.locator(`${view} .lib-memcard`).boundingBox();
          for (const b of await row.locator(":scope > *, .lib-acts > *").all()) {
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
        assert.equal(await sw.getAttribute("aria-label"), w.name);
        assert.equal(await row.locator(".sub").textContent(), w.off);
        assert.equal(await sw.getAttribute("aria-checked"), "false");
        assert.equal(await picker.textContent(), w.auto);
        assert.match(await picker.getAttribute("title"), /Small/);
        assert.equal(await page.locator(`${view} select`).count(), 0, "a native select");
        assert.equal(await page.locator(`${view} .lib-memdistill button.lib-switch`).getAttribute("aria-checked"), "false");
        assert.equal(await page.locator(`${view} .lib-memdistill .lib-distmodel`).count(), 0);
        await fits();

        await picker.click();
        assert.equal(await page.locator(".proto-menu .pm-item").count(), 3);
        assert.match(await page.locator(".proto-menu .pm-item").first().textContent(), new RegExp(w.auto.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
        assert.match(await page.locator(".proto-menu .pm-item").first().textContent(), /Small/);
        await page.locator(".proto-menu .pm-item", { hasText: "Model One" }).click();
        await page.waitForFunction(() => /Model One/.test(document.querySelector("#view-library .lib-memhindsight .lib-hsmodel")?.textContent || ""));
        assert.deepEqual(sent.at(-1), { path: "/api/memory/hindsight", body: { on: false, model: "dt/m1" } });

        await sw.click();
        await page.waitForFunction(() => document.querySelector("#view-library .lib-memhindsight button.lib-switch")?.getAttribute("aria-checked") === "true");
        assert.deepEqual(sent.at(-1), { path: "/api/memory/hindsight", body: { on: true, model: "dt/m1" } });
        await row.locator(".sub", { hasText: w.starting }).waitFor();
        await row.locator(".sub", { hasText: w.ready }).waitFor({ timeout: 8000 });
        assert.equal(await row.locator(".sub.err").count(), 0, "a healthy row is not an error");
        await fits();

        const search = page.locator(`${view} input.lib-memq`);
        const recalled = page.locator(`${view} .lib-memrecall`);
        await search.fill("pnpm");
        await recalled.waitFor();
        assert.match(await recalled.textContent(), /Use pnpm for the docs site.*Hindsight/);
        assert.equal(await recalled.locator("button, input, .chev").count(), 0);
        assert.equal(await page.locator(`${view} .lib-mems .lib-mem`).count(), 2);
        assert.deepEqual(sent.at(-1), { path: "/api/memory/rank", body: { q: "pnpm", status: "active" } });
        await page.locator(`${view} .lib-memstatus .opt`).last().click();
        await recalled.waitFor({ state: "detached" });
        await search.fill("");
        await page.locator(`${view} .lib-memstatus .opt`).first().click();

        await picker.click();
        await page.locator(".proto-menu .pm-item").first().click();
        await page.waitForFunction((label) => document.querySelector("#view-library .lib-memhindsight .lib-hsmodel")?.textContent === label, w.auto);
        assert.deepEqual(sent.at(-1), { path: "/api/memory/hindsight", body: { on: true, model: "" } });
        assert.equal(await picker.textContent(), w.auto);
        assert.match(await picker.getAttribute("title"), /Small/);

        await sw.click();
        await page.waitForFunction(() => document.querySelector("#view-library .lib-memhindsight button.lib-switch")?.getAttribute("aria-checked") === "false");
        assert.deepEqual(sent.at(-1), { path: "/api/memory/hindsight", body: { on: false, model: "" } });
        assert.equal(await row.locator(".sub").textContent(), w.off);
        assert.equal(sent.filter((x) => x.path === "/api/memory/distill").length, 0, "distill was changed");
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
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
        const sw = row.locator("button.lib-switch");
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
        await page.waitForFunction(() => document.querySelector("#view-library .lib-memhindsight button.lib-switch")?.getAttribute("aria-checked") === "false");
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
      const hs = hindsight({ on: true, state: "degraded", problem });
      const [ctx, page] = await open("en", 980, hs, mem, distill(), sent);
      const row = page.locator(`${view} .lib-memhindsight`);
      const text = await row.locator(".sub.err").textContent();
      assert.equal(text, words.en.degraded.replace("{problem}", why), problem + ": " + text);
      assert.equal(await row.locator("button.lib-switch").getAttribute("aria-checked"), "true");
      assert.equal(await row.locator(".lib-hsmodel").count(), 1, problem + ": no model picker");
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
      await page.locator(`${view} .lib-memhindsight .sub`, { hasText: "Hindsight is running on this computer" }).waitFor({ timeout: 8000 });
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
      await row.locator("button.lib-switch").click();
      await row.locator(".sub", { hasText: "Hindsight is starting the local service…" }).waitFor();
      await row.locator(".sub", { hasText: "Hindsight is running on this computer" }).waitFor({ timeout: 8000 });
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
}
