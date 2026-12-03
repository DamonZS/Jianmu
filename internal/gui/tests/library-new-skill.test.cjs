// Run with Node's test runner and Playwright on the module path; see README.md.
// A skill made in the Library (josephBenchap on X): Skills > New skill takes
// a name and a description and the agents, posts library/skills/create, and
// opens the new skill in the reader. A refusal is said in the dialog and the
// dialog stays. No native select, no sideways scroll. English and Chinese,
// Chromium and WebKit, 1100 and 420px. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/emo";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const lib = (skills) => ({
  dir: `${HOME}/.jianmu/library`, backups: `${HOME}/.jianmu/backups`, home: HOME,
  agents: [agent("codex", "Codex"), agent("claude", "Claude Code")],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills, servers: [],
});

function server(lang, posts, state) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: state.theme || "light", web: !state.desktop })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: state.theme || "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib(state.skills) });
    if (url.pathname === "/api/library/native") return route.fulfill({ json: [] });
    if (url.pathname === "/api/library/codex-plugins") {
      if (req.method() === "POST") {
        state.pluginPosts.push(req.postDataJSON());
        if (state.pluginPosts.length === 1) return route.fulfill({ status: 400, json: { error: "Codex refused the operation under its current plugin settings or policy" } });
        return route.fulfill({ json: { ok: true } });
      }
      state.pluginReads++;
      return route.fulfill({ json: {
        home: `${HOME}/.codex`, marketplaces: [{ name: "local", source: "example/market" }],
        plugins: [
          { name: "sample", marketplace: "local", installed: state.pluginPosts.length > 1 },
          { name: "restricted", marketplace: "local", unavailable: true },
        ],
      } });
    }
    if (url.pathname === "/api/library/skills/create") {
      const b = req.postDataJSON();
      posts.push(b);
      if (b.name === "taken") return route.fulfill({ status: 400, body: "there is a skill called taken already" });
      state.skills = [{ name: b.name, description: b.description, agents: b.agents }];
      return route.fulfill({ json: { ...lib(state.skills), result: { changed: b.agents, problems: [] } } });
    }
    if (url.pathname === "/api/library/skill") return route.fulfill({ json: { text: `---\nname: ${url.searchParams.get("name")}\n---\n`, path: `${HOME}/.jianmu/library/skills/${url.searchParams.get("name")}/SKILL.md` } });
    if (url.pathname === "/api/library/rtk") return route.fulfill({ json: {} });
    if (url.pathname === "/api/davsync") return route.fulfill({ json: { on: false } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Codex plugins need desktop and explicit confirmation", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const desktop of [false, true]) {
      const page = await browser.newPage({ viewport: { width: desktop ? 420 : 1440, height: 850 } });
      page.setDefaultTimeout(10000);
      const skillPosts = [], state = { desktop, theme: desktop ? "dark" : "light", skills: [], pluginReads: 0, pluginPosts: [] };
      await page.addInitScript(() => { try { localStorage.setItem("jianmu.libTab", "skills"); } catch {} });
      page.on("pageerror", (err) => t.diagnostic(err.message));
      await page.route("**/*", server("en", skillPosts, state));
      await page.goto("http://jianmu.test/");
      await page.locator('button[data-view="library"]').click();
      const name = { name: "Codex plugins", exact: true };
      await page.getByRole("tab", name).or(page.locator(".lib-tabs").getByRole("button", name)).click();
      const panel = page.locator(".lib-codex");
      if (!desktop) {
        await panel.getByText(/Open the Jianmu desktop app/).waitFor();
        assert.equal(state.pluginReads, 0);
        assert.deepEqual(state.pluginPosts, []);
        await page.close();
        continue;
      }
      await panel.getByText("example/market").waitFor();
      await panel.getByText("Unavailable", { exact: true }).waitFor();
      assert.equal(await panel.getByRole("button", { name: "Install: restricted@local" }).isDisabled(), true);
      await panel.getByRole("searchbox", { name: "Filter plugins" }).fill("sample");
      assert.equal(await panel.getByText("restricted", { exact: true }).isVisible(), false);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      const install = panel.getByRole("button", { name: "Install: sample@local" });
      const sheet = page.locator(".lib-codex-sheet");
      await install.click();
      await sheet.getByText("sample@local", { exact: true }).waitFor();
      assert.deepEqual(state.pluginPosts, []);
      await sheet.getByRole("button", { name: "Cancel" }).click();
      await sheet.waitFor({ state: "hidden" });
      assert.deepEqual(state.pluginPosts, []);
      await install.click();
      await sheet.getByRole("button", { name: "Install", exact: true }).click();
      await sheet.getByText(/Codex refused the operation/).waitFor();
      const request = { action: "install-plugin", marketplace: "local", plugin: "sample" };
      assert.deepEqual(state.pluginPosts, [request]);
      await sheet.getByRole("button", { name: "Install", exact: true }).click();
      await panel.getByRole("button", { name: "Uninstall: sample@local" }).waitFor();
      assert.deepEqual(state.pluginPosts, [request, request]);
      assert.equal(state.pluginReads, 2);
      await panel.getByRole("button", { name: "New skill" }).click();
      const skill = page.locator(".lib-newskill");
      await skill.locator("input").first().fill("codex-only");
      await skill.locator("textarea").fill("Does a thing");
      await skill.getByRole("button", { name: "Create" }).click();
      await page.locator(".lib-reader").waitFor();
      assert.deepEqual(skillPosts, [{ name: "codex-only", description: "Does a thing", agents: ["codex"] }]);
      await page.close();
    }
  });

  test(engine + ": Library makes a skill of the user's own", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => { if (errors.length) console.log(errors); await browser.close(); });
    for (const lang of ["en", "zh"]) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} ${width}`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 800 } });
          await ctx.addInitScript(() => { try { localStorage.setItem("jianmu.libTab", "skills"); } catch {} });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          const posts = [], state = { skills: [] };
          await page.route("**/*", server(lang, posts, state));
          await page.goto("http://jianmu.test/");
          await page.locator('button[data-view="library"]').click();
          const v = page.locator("#view-library");
          await v.locator("[data-lib=new-skill]").click();
          const dlg = page.locator(".lib-newskill");
          await dlg.waitFor();
          assert.equal(await dlg.locator("select").count(), 0, "native select");
          const sideways = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          assert(sideways <= 0, `page scrolls sideways by ${sideways}px`);
          // a refusal stays in the dialog
          await dlg.locator("input").first().fill("taken");
          await dlg.locator("textarea").fill("Does a thing");
          await dlg.locator("button.primary").click();
          await dlg.locator(".editor-error").filter({ hasText: "taken" }).waitFor();
          assert.equal(posts.length, 1);
          // one agent unticked, then created
          await dlg.locator("input").first().fill("my-skill");
          await dlg.locator(".lib-ag[data-agent=claude]").click();
          await dlg.locator("button.primary").click();
          await page.locator(".lib-reader").waitFor();
          assert.deepEqual(posts[1], { name: "my-skill", description: "Does a thing", agents: ["codex"] });
          await page.locator(".lib-reader .lib-md").filter({ hasText: "my-skill" }).waitFor();
          await ctx.close();
        });
      }
    }
  });
}
