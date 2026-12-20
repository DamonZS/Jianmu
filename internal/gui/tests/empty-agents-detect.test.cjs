// Run with Node's test runner and Playwright on the module path; see README.md.
// 首次启动空状态：没有检测到工具时，除了说明，还给两个动作——
// 「重新检测工具」走现有的 agents/rescan（和顶栏刷新同一条逻辑，不用演示数据），
// 「查看安装说明」把列表下方的安装命令展开并滚到眼前（面板里没有安装命令，就不显示）。
// 检测中按钮显示忙碌态，检测到后空状态被工具行替换，仍没有就留在空状态并提示已重新检测。
// 五种语言、窗口与面板、Chromium 与 WebKit。无后端，API 在这里伪造。
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const INSTALLS = [
  { id: "claude", name: "Claude Code", icon: "claudecode-color", commands: [{ via: "npm", command: "npm install -g @anthropic-ai/claude-code" }] },
  { id: "opencode", name: "OpenCode", icon: "opencode", commands: [{ via: "npm", command: "npm install -g opencode-ai" }] },
];

function server(lang, ctl) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const state = () => ({ agents: ctl.agents, profiles: [], settings: { lang, theme: "light" } });
    ctl.calls.push(req.method() + " " + url.pathname + url.search);
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
    if (url.pathname === "/api/agents/rescan") {
      if (ctl.gate) await ctl.gate;
      return json(ctl.afterRescan ? ctl.afterRescan() : state());
    }
    if (url.pathname === "/api/agents/install") return json(ctl.installs);
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/plugins/agents") return json([]);
    if (url.pathname === "/api/plugins") return json({ bun: true, plugins: [] });
    if (url.pathname === "/api/update") return json({ state: "latest", current: "0.1.400" });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ totals: {}, days: [], providers: [], models: [], agents: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const AGENT = { id: "claude", name: "Claude Code", icon: "claudecode-color", path: "/test/claude", fields: [{ key: "model", label: "model", value: "", options: [] }] };
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const KEYS = ["Check for agents again", "See how to install", "Checking…", "Agents looked for again"];
const tr = (page, key) => page.evaluate((k) => t(k), key);

async function open(browser, lang, ctl, viewport) {
  const page = await (await browser.newContext({ viewport, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.errors = [];
  page.on("pageerror", (e) => page.errors.push(e.message));
  await page.route("**/*", server(lang, ctl));
  await page.goto("http://jianmu.test/?view=agents");
  await page.locator(".empty-state").waitFor();
  return page;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the empty state checks for agents again and opens the install help", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());

    for (const lang of LANGS) {
      await t.test(lang + ": words and translations", async () => {
        const ctl = { calls: [], agents: [], installs: structuredClone(INSTALLS) };
        const page = await open(browser, lang, ctl, { width: 1000, height: 600 });
        if (lang !== "en") for (const k of KEYS) assert.notEqual(await tr(page, k), k, `${lang} has "${k}"`);
        assert.equal(await page.locator(".empty-state b").textContent(), await tr(page, "No agents found"));
        assert.equal(await page.locator(".empty-detect").textContent(), await tr(page, "Check for agents again"));
        assert.equal(await page.locator(".empty-acts .text.action").textContent(), await tr(page, "See how to install"));
        assert.deepEqual(page.errors, []);
        await page.context().close();
      });
    }

    await t.test("check again runs the real rescan and replaces the empty state once an agent is found", async () => {
      const ctl = { calls: [], agents: [], installs: structuredClone(INSTALLS) };
      let release;
      ctl.gate = new Promise((r) => (release = r));
      ctl.afterRescan = () => ({ agents: [AGENT], profiles: [], settings: { lang: "en", theme: "light" } });
      const page = await open(browser, "en", ctl, { width: 1000, height: 600 });
      assert.equal(await page.locator(".row.agent").count(), 0);
      const btn = page.locator(".empty-detect");
      await btn.click();
      // busy while the rescan is out, and a second click doesn't send another
      await page.waitForFunction(() => document.querySelector(".empty-detect")?.classList.contains("saving"));
      assert.equal(await btn.textContent(), await tr(page, "Checking…"));
      assert.equal(await btn.getAttribute("aria-busy"), "true");
      await btn.click({ force: true }).catch(() => {});
      release();
      await page.locator('.row.agent[data-id="claude"]').waitFor();
      assert.equal(await page.locator(".empty-state").count(), 0, "the empty state is gone");
      assert.equal(ctl.calls.filter((c) => c === "POST /api/agents/rescan").length, 1, "one rescan, the header's own route");
      assert.equal(ctl.calls.filter((c) => /\/api\/sync$|\/api\/update\/check/.test(c)).length, 0, "no model sync or update check");
      assert.equal(await page.locator("#status").textContent(), await tr(page, "Agents looked for again"));
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("still nothing found: the empty state stays and says it looked again", async () => {
      const ctl = { calls: [], agents: [], installs: structuredClone(INSTALLS) };
      const page = await open(browser, "en", ctl, { width: 1000, height: 600 });
      await page.locator(".empty-detect").click();
      await page.waitForFunction(() => document.querySelector("#status")?.textContent);
      assert.equal(ctl.calls.filter((c) => c === "POST /api/agents/rescan").length, 1);
      assert.equal(await page.locator(".empty-state").count(), 1);
      assert.equal(await page.locator(".empty-detect").textContent(), await tr(page, "Check for agents again"), "the button is back, not stuck on Checking…");
      assert.equal(await page.locator(".empty-detect").getAttribute("aria-busy"), null);
      assert.equal(await page.locator("#status").textContent(), await tr(page, "Agents looked for again"));
      // a second try works too
      await page.locator(".empty-detect").click();
      await page.waitForFunction(() => document.querySelector("#status")?.textContent);
      assert.equal(ctl.calls.filter((c) => c === "POST /api/agents/rescan").length, 2);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("see how to install opens the install help under the list", async () => {
      const ctl = { calls: [], agents: [], installs: structuredClone(INSTALLS) };
      const page = await open(browser, "zh", ctl, { width: 1000, height: 600 });
      const box = page.locator("#agentsInstall");
      await box.waitFor();
      assert.equal(await box.locator(".ag-install-head").getAttribute("aria-expanded"), "true", "open while nothing is found");
      assert.equal(await box.locator(".ag-install-row").count(), INSTALLS.length);
      assert.equal(await box.locator(".ag-install-cmd code").first().textContent(), "npm install -g @anthropic-ai/claude-code");
      await page.locator(".empty-acts .text.action").click();
      await page.waitForFunction(() => document.activeElement === document.querySelector("#agentsInstall .ag-install-head"));
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("with no install commands to show, the install help button stays hidden", async () => {
      const ctl = { calls: [], agents: [], installs: [] };
      const page = await open(browser, "zh", ctl, { width: 1000, height: 600 });
      await page.waitForTimeout(150);
      assert.equal(await page.locator("#agentsInstall").count(), 0, "no install box without commands");
      assert.equal(await page.locator(".empty-help").isVisible(), false, "the install help button is hidden");
      assert.equal(await page.locator(".empty-detect").isVisible(), true, "check again is still there");
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });

    await t.test("the panel has check again, and no install help (its commands are the window's)", async () => {
      const ctl = { calls: [], agents: [], installs: structuredClone(INSTALLS) };
      const page = await (await browser.newContext({ viewport: { width: 400, height: 640 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.errors = [];
      page.on("pageerror", (e) => page.errors.push(e.message));
      await page.addInitScript(() => { try { localStorage.setItem("jianmu.panelTab", "agents"); } catch {} });
      await page.route("**/*", server("zh", ctl));
      await page.goto("http://jianmu.test/?mode=panel");
      await page.locator(".empty-state").waitFor();
      assert.equal(await page.locator(".empty-detect").count(), 1);
      assert.equal(await page.locator(".empty-acts .text.action").count(), 0, "no install help in the panel");
      await page.locator(".empty-detect").click();
      await page.waitForFunction(() => document.querySelector("#status")?.textContent);
      assert.equal(ctl.calls.filter((c) => c === "POST /api/agents/rescan").length, 1);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth + 1), true, "no sideways scroll");
      assert.deepEqual(page.errors, []);
      await page.context().close();
    });
  });
}
