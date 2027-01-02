const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

// The toporeduce account beside the window's name in the desktop app.
const words = { login: "登录", tokens: "令牌管理", logs: "日志", dashboard: "数据看板", wallet: "钱包", settings: "设置", external: "在浏览器中打开", logout: "退出登录" };

function account(overrides = {}) {
  const topo = { id: 0, name: "", unread: true, balance: { wallet: "¥90.00", wallet_low: true, plan: "¥123.00", plan_low: false }, ...overrides };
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
  if (options.mac) await page.addInitScript(() => { Object.defineProperty(Navigator.prototype, "platform", { get: () => "MacIntel" }); });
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

  test(`${engine}: signing in on a narrow Mac leaves every navigation tab in view`, async (t) => {
    const { page, errors } = await open(t, engine, { ...account(), mac: true });
    await page.setViewportSize({ width: 658, height: 598 });
    await page.locator(".top #nav").waitFor();
    await page.locator("#topoLogin").click();
    await page.locator("#topoBalance").waitFor();
    await page.waitForFunction(() => parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--top-h")) === document.querySelector(".top").offsetHeight);
    const layout = await page.evaluate(() => {
      const nav = document.querySelector("#nav"), bar = nav.getBoundingClientRect();
      const account = document.querySelector("#topo").getBoundingClientRect();
      const actions = document.querySelector(".actions").getBoundingClientRect();
      return {
        tabs: nav.clientWidth, content: nav.scrollWidth,
        separate: bar.top >= Math.max(account.bottom, actions.bottom) && bar.bottom <= document.querySelector(".top").getBoundingClientRect().bottom,
        title: account.left >= 96 && account.right <= actions.left && actions.right <= innerWidth,
      };
    });
    assert.equal(layout.tabs, layout.content, "navigation needs horizontal scrolling after sign-in");
    assert(layout.separate && layout.title, JSON.stringify(layout));
    await page.setViewportSize({ width: 980, height: 598 });
    await page.waitForFunction(() => document.querySelector("#nav").getBoundingClientRect().top < document.querySelector("#topo").getBoundingClientRect().bottom);
    assert.deepEqual(errors, []);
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

  test(`${engine}: a signed-in account shows its wallet and plan balance, red where each is low`, async (t) => {
    const opts = account();
    opts.topoCaption = true;
    const { page, errors } = await open(t, engine, opts);
    const strip = page.locator("#topoBalance");
    await page.locator("#topo").waitFor({ state: "visible" });
    assert.equal(await strip.isVisible(), false);

    await page.locator("#topoLogin").click();
    const wallet = page.locator("#topoBalance .tb-wallet"), plan = page.locator("#topoBalance .tb-plan");
    await wallet.waitFor();
    assert.equal(await wallet.textContent(), "¥90.00");
    assert.equal(await plan.textContent(), "¥123.00");
    assert.match(await wallet.getAttribute("class"), / low/);
    assert.doesNotMatch(await plan.getAttribute("class"), / low/);
    assert.equal(await wallet.getAttribute("title"), "余额");
    assert.equal(await plan.getAttribute("title"), "套餐");
    const colors = await page.evaluate(() => {
      const probe = document.createElement("span");
      probe.style.color = getComputedStyle(document.body).getPropertyValue("--red");
      document.body.append(probe);
      const red = getComputedStyle(probe).color;
      probe.remove();
      return {
        red,
        wallet: getComputedStyle(document.querySelector(".tb-wallet")).color,
        plan: getComputedStyle(document.querySelector(".tb-plan")).color,
        plain: getComputedStyle(document.querySelector("#topoBalance")).color,
      };
    });
    assert.equal(colors.wallet, colors.red);
    assert.equal(colors.plan, colors.plain);

    opts.topo.balance = { wallet: "¥12.00", wallet_low: false, plan: "¥3.00", plan_low: true };
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await page.locator("#topoBalance .tb-wallet").filter({ hasText: "¥12.00" }).waitFor();
    assert.doesNotMatch(await wallet.getAttribute("class"), / low/);
    assert.match(await plan.getAttribute("class"), / low/);

    await page.setViewportSize({ width: 645, height: 800 });
    assert.equal(await strip.isVisible(), true);
    const caption = await page.locator("#topoCaption .caption-actions").boundingBox();
    const shown = await strip.boundingBox();
    assert.ok(shown.x + shown.width <= caption.x, "the balance runs into the window's buttons");
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
    await page.setViewportSize({ width: 420, height: 800 });
    assert.equal(await strip.isVisible(), true);
    assert.ok(await page.evaluate(() => document.querySelector("#topoCaption").scrollWidth <= innerWidth));

    await page.locator("#topoUser").click();
    const out = page.waitForRequest((r) => r.url().includes("/api/topo/open"));
    await page.locator(".row-menu").getByRole("menuitem", { name: words.logout, exact: true }).click();
    await out;
    await page.locator("#topoLogin").waitFor({ state: "visible" });
    assert.equal(await strip.isVisible(), false);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the account menu closes when the mouse leaves it, but the gap is crossable`, async (t) => {
    const opts = account({ id: 7, name: "forest", unread: false });
    const { page, errors } = await open(t, engine, opts);
    await page.locator("#topoUser").waitFor({ state: "visible" });

    await page.locator("#topoUser").click();
    const menu = page.locator(".row-menu");
    await menu.waitFor();
    const anchor = await page.locator("#topoUser").boundingBox(), box = await menu.boundingBox();
    await page.mouse.move(anchor.x + anchor.width / 2, anchor.y + anchor.height / 2);
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 4 });
    await page.waitForTimeout(150);
    assert.equal(await menu.isVisible(), true, "the menu closed while the mouse crossed the gap");

    await page.mouse.move(4, box.y + box.height / 2);
    await page.waitForTimeout(500);
    assert.equal(await page.locator(".row-menu").count(), 0, "the menu stayed open after the mouse left");
    assert.deepEqual(errors, []);
  });
}
