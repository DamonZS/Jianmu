const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

// The toporeduce account beside the window's name in the desktop app.
const words = { login: "登录", tokens: "令牌管理", logs: "日志", dashboard: "数据看板", wallet: "钱包", settings: "设置", external: "在浏览器中打开", logout: "退出登录" };

function account(overrides = {}) {
  const topo = { id: 0, name: "", unread: true, ...overrides };
  return {
    topo,
    topoOpen(page) {
      if (page === "login") Object.assign(topo, { id: 7, name: "forest", unread: true, notice: "已登录拓扑 API" });
      if (page === "announcements") topo.unread = false;
      if (page === "logout") Object.assign(topo, { id: 0, name: "", unread: false, notice: "" });
    },
  };
}

async function open(t, engine, options, url = "http://jianmu.test/") {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const events = [];
  const page = await (await browser.newContext({ viewport: { width: 1100, height: 800 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(6000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", fixture("zh", "light", events, options));
  await page.goto(url);
  return { page, events, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the toporeduce account signs in, opens its pages and logs out`, async (t) => {
    const opts = account();
    opts.topoCaption = true;
    const { page, errors } = await open(t, engine, opts);

    await page.locator("#topo").waitFor({ state: "visible" });
    assert.equal(await page.locator("#topoCaption #topo").isVisible(), true);
    assert.equal(await page.locator("#topoCaption [data-caption]").count(), 3);
    assert.equal(await page.evaluate(() => document.querySelector("#topo").getBoundingClientRect().bottom <= document.querySelector(".top").getBoundingClientRect().top), true);
    assert.equal(await page.locator("#topoLogin").isVisible(), true);
    assert.equal((await page.locator("#topoLogin").textContent()).trim(), words.login);
    assert.equal(await page.locator("#topoUser").isVisible(), false);
    assert.equal(await page.locator("#topoBell").isVisible(), false);
    assert.equal(await page.locator("#topoDot").isVisible(), false);

    let opened = page.waitForRequest((r) => r.url().includes("/api/topo/open"));
    await page.locator("#topoLogin").click();
    assert.equal(JSON.parse((await opened).postData()).page, "login");
    await page.locator("#topoUser").waitFor({ state: "visible" });
    assert.match(await page.locator("#topoUser").textContent(), /forest/);
    assert.equal(await page.locator("#topoLogin").isVisible(), false);
    assert.equal(await page.locator("#topoBell").isVisible(), true);
    assert.equal((await page.locator("#topoBell").textContent()).trim(), "公告");
    assert.equal(await page.locator("#topoBell span").isVisible(), true);
    assert.equal(await page.locator("#topoDot").isVisible(), true);
    await page.locator("#status").filter({ hasText: "已登录拓扑 API" }).waitFor();
    await page.evaluate(() => { $("#status").textContent = ""; window.dispatchEvent(new Event("focus")); });
    await page.waitForTimeout(700);
    assert.equal(await page.locator("#status").textContent(), "");

    await page.locator("#topoUser").click();
    const menu = page.locator(".row-menu");
    await menu.waitFor();
    for (const name of [words.tokens, words.logs, words.dashboard, words.wallet, words.settings, words.external, words.logout]) {
      assert.equal(await menu.getByRole("menuitem", { name, exact: true }).count(), 1, name);
    }
    for (const item of await menu.getByRole("menuitem").all()) assert.equal(await item.locator("svg").count(), 1);
    opened = page.waitForRequest((r) => r.url().includes("/api/topo/open"));
    await menu.getByRole("menuitem", { name: words.logs, exact: true }).click();
    assert.equal(JSON.parse((await opened).postData()).page, "logs");

    opened = page.waitForRequest((r) => r.url().includes("/api/topo/open"));
    await page.locator("#topoBell").click();
    assert.equal(JSON.parse((await opened).postData()).page, "announcements");
    await page.locator("#topoDot").waitFor({ state: "hidden" });

    await page.locator("#topoUser").click();
    opened = page.waitForRequest((r) => r.url().includes("/api/topo/open"));
    await page.locator(".row-menu").getByRole("menuitem", { name: words.logout, exact: true }).click();
    assert.equal(JSON.parse((await opened).postData()).page, "logout");
    await page.locator("#topoLogin").waitFor({ state: "visible" });
    assert.equal(await page.locator("#topoUser").isVisible(), false);
    assert.equal(await page.locator("#topoBell").isVisible(), false);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the strip is desktop-only, stays at a narrow width and leaves the Mac title alone`, async (t) => {
    const opts = account();
    const { page, events, errors } = await open(t, engine, opts);
    await page.locator("#topo").waitFor({ state: "visible" });

    const win = await page.evaluate(() => document.documentElement.classList.contains("win"));
    if (win) assert.equal((await page.locator(".topo-name").textContent()).trim(), "建木");
    await page.evaluate(() => {
      document.documentElement.classList.remove("win");
      document.body.classList.add("mac");
    });
    assert.equal(await page.locator(".topo-name").isVisible(), false);
    assert.equal(await page.locator(".brand").isVisible(), true);

    await page.setViewportSize({ width: 420, height: 800 });
    assert.equal(await page.locator("#topo").isVisible(), true);
    assert.equal(await page.locator("#topoLogin").isVisible(), true);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "the strip pushed the page wider");
    assert.deepEqual(errors, []);

    const web = account();
    const webPage = await open(t, engine, { ...web, web: true });
    assert.equal(await webPage.page.locator("#topo").isVisible(), false);
    assert.equal(webPage.events.some((e) => e.action === "topo-status"), false);
    assert.deepEqual(webPage.errors, []);

    const panel = account();
    const panelPage = await open(t, engine, panel, "http://jianmu.test/?mode=panel");
    assert.equal(await panelPage.page.locator("#topo").isVisible(), false);
    assert.deepEqual(panelPage.errors, []);
    assert.equal(events.some((e) => e.action === "topo-status"), true);
  });

  test(`${engine}: an import failure is said once, as an error`, async (t) => {
    const opts = account({ id: 7, name: "forest", unread: false, notice: "导入失败，请检查令牌权限和可用模型" });
    const { page, errors } = await open(t, engine, opts);
    const said = page.locator("#status");
    await said.filter({ hasText: "导入失败" }).waitFor();
    assert.match(await said.getAttribute("class"), /err/);
    await page.evaluate(() => { $("#status").textContent = ""; window.dispatchEvent(new Event("focus")); });
    await page.waitForTimeout(700);
    assert.equal(await said.textContent(), "");
    assert.deepEqual(errors, []);
  });
}
