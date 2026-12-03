const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.JIANMU_ASSETS || path.resolve(__dirname, "../assets");
const labels = { en: "Project instructions", zh: "项目指令", "zh-TW": "專案指令", ja: "プロジェクトの指示", de: "Projektanweisungen" };
const press = async (page, locator) => {
  const box = await locator.boundingBox();
  await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
};
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: project instructions`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [lang, label] of Object.entries(labels)) await t.test(lang, async (subtest) => {
      const context = await browser.newContext({ viewport: { width: 980, height: 900 } });
      subtest.after(() => context.close());
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      const errors = [], posts = [];
      page.on("pageerror", (error) => errors.push(error.message));
      let fail = false;
      const project = { dir: "/code/app", name: "app", skills: {}, servers: {}, instr: "Original", instrAgents: ["claude"] };
      const lib = { dir: "/library", home: "/home/test", agents: [{ id: "claude", name: "Claude Code", icon: "" }, { id: "codex", name: "Codex", icon: "" }, { id: "unknown", name: "Unknown", icon: "" }], instructions: { sets: [], agents: [] }, projects: [project], projectInstructions: { claude: "CLAUDE.md", codex: "AGENTS.md" }, skills: [], servers: [], foundSkills: [], foundServers: [] };
      await context.addInitScript(() => localStorage.setItem("jianmu.libTab", "instructions"));
      await page.route("**/*", async (route) => {
        const url = new URL(route.request().url());
        if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:true};` });
        if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
        if (url.pathname === "/api/library/projects/instructions") {
          const body = route.request().postDataJSON();
          posts.push(body);
          if (fail) return route.fulfill({ status: 500, json: { error: "Cannot write project" } });
          project.instr = body.instr;
          project.instrAgents = body.agents;
          return route.fulfill({ json: { ...lib, result: { changed: [], problems: [] } } });
        }
        if (url.pathname === "/api/library") return route.fulfill({ json: lib });
        if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
        if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
        if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
        const file = url.pathname === "/plugins/library/client.js" && process.env.JIANMU_LIBRARY_CLIENT
          ? process.env.JIANMU_LIBRARY_CLIENT : path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
        return route.fulfill({ body: await fs.readFile(file), contentType: { ".js": "text/javascript", ".css": "text/css", ".html": "text/html", ".svg": "image/svg+xml" }[path.extname(file)] });
      });
      await page.goto("http://jianmu.test/");
      await page.locator('button[data-view="library"]').click();
      await page.locator(".lib-sets").waitFor();
      const card = page.locator(".lib-project");
      assert.equal(await card.count(), 1, "Instructions lists existing projects");
      await press(page, card.locator(".lib-projhead"));
      const form = card.locator("form"), text = form.getByLabel(label, { exact: true });
      assert.equal(await text.inputValue(), "Original");
      assert.equal(await form.locator(".lib-ag").count(), 2);
      if (process.env.ARTIFACT_DIR && lang === "zh") {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await card.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `project-instructions-${engine}.png`) });
      }
      await text.fill("中文\n<script>literal</script>");
      await text.press("Enter");
      assert.equal(posts.length, 0);
      await form.locator('[data-agent="codex"]').click();
      await form.locator('[data-agent="claude"]').click();
      assert.equal(posts.length, 0);
      await form.locator('[type="submit"]').click();
      await page.waitForFunction(() => !document.querySelector('#view-library[aria-busy="true"]'));
      assert.deepEqual(posts[0], { dir: "/code/app", instr: "中文\n<script>literal</script>\n", agents: ["codex"] });
      await text.fill("Failed draft");
      fail = true;
      await form.locator('[type="submit"]').click();
      await page.waitForFunction(() => document.querySelector("#status").textContent.includes("Cannot write project"));
      assert.equal(await text.inputValue(), "Failed draft");
      assert.equal(await text.isEnabled(), true);
      await form.locator(".lib-acts button").first().click();
      assert.equal(await text.inputValue(), project.instr);
      fail = false;
      await text.fill("");
      await form.locator('[data-agent="codex"]').click();
      await text.press("Control+s");
      await page.waitForFunction(() => !document.querySelector('#view-library[aria-busy="true"]'));
      assert.deepEqual(posts.at(-1), { dir: "/code/app", instr: "", agents: [] });
      await press(page, card.locator(".lib-projhead"));
      await press(page, card.locator(".lib-projhead"));
      assert.equal(await text.inputValue(), "");
      await page.setViewportSize({ width: 420, height: 900 });
      assert.equal(await form.evaluate((element) => element.scrollWidth <= element.clientWidth), true);
      assert.deepEqual(errors, []);
    });
  });
}
