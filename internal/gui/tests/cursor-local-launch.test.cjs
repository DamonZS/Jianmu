// Run with Node's test runner and Playwright on the module path; see README.md.
// Cursor Private Inference (#299) is connected as other agents are, with no
// command to run (mamba on Discord: a launch command of its own was out of
// keeping with the rest): its row has the switch, which asks jianmu to set
// the build's CURSOR_LOCAL_AGENT_* variables for the user, and says to open
// it again; the command that starts it from a shell stays, as the square
// beside it, not the row's one control. In English and Chinese. No backend:
// the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const LAUNCH = "CURSOR_LOCAL_AGENT_BASE_URL=http://127.0.0.1:3425/v1 CURSOR_LOCAL_AGENT_API_KEY=jianmu-cursor-local '/Applications/Cursor.app/Contents/MacOS/Cursor'";
const models = [{ value: "jianmu/deepseek/pro", label: "jianmu/deepseek/pro", ref: "deepseek/pro" }];
const agent = (id, name) => ({
  id, name, path: "/test/" + id, wired: true,
  fields: [{ key: "model", label: "model", value: "jianmu/deepseek/pro", options: models }],
});
const NOTICE = "Cursor Private Inference reads jianmu's gateway from CURSOR_LOCAL_AGENT_BASE_URL and CURSOR_LOCAL_AGENT_API_KEY, now set for your user: quit it and open it again.";
const cursorLocal = (on) => ({
  id: "cursor-local", name: "Cursor Private Inference", icon: "cursor", path: "", launch: LAUNCH, wired: on,
  menu: true, noNames: true, models: { shown: 8, listed: 8, by: [{ name: "Routing groups", n: 1 }, { name: "Relay", n: 7 }] },
  fields: [{ key: "provider", label: "provider", value: on ? "jianmu" : "", options: [{ value: "jianmu", label: "jianmu", icon: "jianmu" }] }],
});
const state = {
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex"), agent("pi", "Pi"),
    cursorLocal(false)],
  profiles: [],
};

function server(lang, copies, asked = [], initial = state, web = true) {
  let cur = initial;
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.hostname === "downloads.cursor.com") return route.fulfill({ status: 204 });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { ...cur, settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/agents/installer/cursor-local") {
      asked.push(req.method());
      if (asked.length === 1) return route.fulfill({ status: 503, json: { error: "unavailable" } });
      return route.fulfill({ json: { url: "https://downloads.cursor.com/local-mode/build/win32/x64/setup.exe" } });
    }
    if (url.pathname === "/api/agents/disconnect/cursor-local") {
      asked.push(url.pathname);
      cur = state;
      return route.fulfill({ json: { ...cur, settings: { lang, theme: "light" } } });
    }
    if (url.pathname.startsWith("/api/agents/connect/")) {
      asked.push(url.pathname);
      cur = { ...cur, agents: cur.agents.map((a) => (a.id === "cursor-local" ? cursorLocal(true) : a)) };
      return route.fulfill({ json: { ...cur, settings: { lang, theme: "light" }, connected: { how: "jianmu" }, notice: NOTICE } });
    }
    if (url.pathname === "/api/copy") { copies.push(req.postDataJSON().text); return route.fulfill({ json: {} }); }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const row = `.row.agent[data-id="cursor-local"]`;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Cursor Private Inference is connected by its switch", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const [lang, mode] of [["zh", "window"], ["en", "window"], ["zh-TW", "window"], ["ja", "window"], ["de", "window"], ["zh", "panel"]]) {
      await t.test(`${lang} ${mode}: ordinary Cursor offers a download, not a connection`, async () => {
        const page = await browser.newPage({ viewport: { width: lang === "zh" ? 656 : 420, height: 600 } });
        page.setDefaultTimeout(5000);
        page.on("pageerror", (err) => errors.push(err.message));
        const asked = [];
        const editor = { id: "cursor-local", name: lang === "zh" ? "Grok Build" : "Cursor", icon: "cursor", path: "", fields: [], needsPrivateInference: true };
        const agents = [agent("grok", "Grok Build CLI"), editor];
        const web = lang !== "zh";
        await page.route("**/*", server(lang, [], asked, { agents, profiles: [] }, web));
        await page.goto("http://jianmu.test/" + (mode === "panel" ? "?mode=panel" : ""));
        const desktop = page.locator(row);
        const download = desktop.locator(".ag-add");
        await download.waitFor();
        assert.equal(await desktop.locator(".name").textContent(), editor.name);
        assert.equal(await page.locator('.agent[data-id="grok"] .ag-conn').getAttribute("aria-checked"), "true");
        assert.equal(await desktop.locator(".ag-conn, .ag-menu, .launch").count(), 0);
        assert.deepEqual(asked, []);
        assert(await desktop.evaluate((el) => el.scrollWidth <= el.clientWidth + 1));
        if (process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, `cursor-regular-${engine}-${lang}-${mode}.png`) });
        await download.click();
        await page.locator("#status.err").waitFor();
        assert(await download.isEnabled());
        const url = "https://downloads.cursor.com/local-mode/build/win32/x64/setup.exe";
        const request = page.waitForRequest(web ? url : "**/api/open");
        await download.click();
        const opened = await request;
        if (!web) assert.equal(opened.postDataJSON().url, url);
        assert.deepEqual(asked, ["POST", "POST"]);
        await page.close();
      });
    }
    const W = { en: { conn: "Connect Cursor Private Inference to jianmu", said: "Cursor Private Inference is connected to jianmu" }, zh: { conn: "将 Cursor Private Inference 接入 jianmu", said: "Cursor Private Inference 已接入 jianmu" } };
    for (const lang of ["en", "zh"]) {
      await t.test(lang + ": the switch connects it, no command to run", async () => {
        const copies = [], asked = [];
        const viewport = lang === "zh" ? { width: 656, height: 594 } : { width: 1100, height: 900 };
        const page = await (await browser.newContext({ viewport })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, copies, asked));
        await page.goto("http://jianmu.test/");
        // not connected, it is among the others, as any agent is
        await page.locator(".agent-more").click();
        const sw = page.locator(`${row} .ag-conn`);
        await sw.waitFor({ state: "visible" });
        assert.equal(await sw.getAttribute("aria-label"), W[lang].conn);
        assert.equal(await sw.getAttribute("aria-checked"), "false");
        assert.equal(await page.locator(`${row} .field.launch-solo`).count(), 0, "the command is still the row's one control");
        await sw.click();
        await page.locator(`${row} .ag-conn[aria-checked="true"]`).waitFor();
        assert.deepEqual(asked, ["/api/agents/connect/cursor-local"]);
        const said = await page.locator("#status").textContent();
        assert(said.includes(W[lang].said) && said.includes("quit it and open it again"), said);
        assert.deepEqual(copies, [], "nothing copied");
        const desktop = page.locator(row);
        assert.match(await desktop.locator(".ag-menu .v").textContent(), /8/);
        await desktop.locator(".ag-link").click();
        const details = desktop.locator(".ag-exp");
        await details.locator(".ag-chips .ag-quiet").waitFor();
        assert.equal(await details.locator(".ag-chip").count(), 2);
        assert.match(await details.locator(".ag-chips").textContent(), /Relay/);
        if (process.env.SHOTS) {
          await page.locator("#status:empty").waitFor({ state: "attached", timeout: 20000 });
          await desktop.screenshot({ path: path.join(process.env.SHOTS, `cursor-local-${engine}-${lang}.png`), animations: "disabled" });
        }
        const disconnect = details.locator(".ag-foot .red");
        await details.evaluate((box) => Promise.all(box.getAnimations().map((animation) => animation.finished)));
        if (await disconnect.evaluate((button) => button.getBoundingClientRect().bottom > innerHeight)) {
          await page.mouse.move(viewport.width / 2, viewport.height / 2);
          await page.mouse.wheel(0, viewport.height);
        }
        await disconnect.click();
        await page.locator(".disconnect-ask .bar .danger-fill").click();
        await desktop.locator('.ag-conn[aria-checked="false"]').waitFor({ state: "attached" });
        assert.deepEqual(asked, ["/api/agents/connect/cursor-local", "/api/agents/disconnect/cursor-local"]);
      });
    }

    assert.deepEqual(errors, []);
  });
}
