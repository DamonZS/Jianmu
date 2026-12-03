const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: spending refreshes for a key without a limit`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await browser.newPage();
    page.setDefaultTimeout(6000);
    await page.clock.install();
    const key = { id: "laptop", name: "Laptop", masked: "sk-jianmu-key-…111111", spend: {
      today: { calls: 1, tokens: 100, cost: .01 },
      month: { calls: 1, tokens: 100, cost: .01 },
      total: { calls: 1, tokens: 100, cost: .01 },
    } };
    await page.route("**/*", fixture("en", "light", [], { lan: true, keys: [key] }));
    await page.goto("http://jianmu.test/?view=gateway");
    const spend = page.locator('#gatewayKeys .acc[data-key="laptop"] .key-spend');
    await spend.waitFor();
    assert.match(await spend.textContent(), /\$0.01/);
    key.spend.total = { calls: 2, tokens: 200, cost: .02 };
    const refreshed = page.waitForResponse((response) => new URL(response.url()).pathname === "/api/caller-keys");
    await page.clock.fastForward(15000);
    await refreshed;
    await page.waitForFunction(() => document.querySelector(".key-spend")?.textContent.includes("$0.02"));
    assert.match(await spend.textContent(), /\$0.02/);
  });
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1000, 360]) {
      test(`${engine} ${lang} ${width}: caller keys show spending without a limit`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(6000);
        const errors = [];
        page.on("pageerror", (error) => errors.push(error.message));
        const keys = [
          { id: "laptop", name: "Laptop", masked: "sk-jianmu-key-…111111", spend: {
            today: { calls: 3, tokens: 1750, cost: .004, unpriced: 1 },
            month: { calls: 40, tokens: 125000, cost: 1.25 },
            total: { calls: 120, tokens: 2400000, cost: 31.5 },
          } },
          { id: "server", name: "Server", masked: "sk-jianmu-key-…222222",
            limit: { period: "day", tokens: 1000000 },
            used: { period: "day", calls: 1, tokens: 100, tokenLimit: 1000000, tokensLeft: 999900,
              reset: new Date(Date.now() + 864e5).toISOString() },
            spend: { today: {}, month: {}, total: { calls: 7, tokens: 9000, cost: .02 } } },
          { id: "work", name: "Work", masked: "sk-jianmu-key-…333333", spend: { today: {}, month: {}, total: {} } },
        ];
        await page.route("**/*", fixture(lang, "light", [], { lan: true, keys }));
        await page.goto("http://jianmu.test/?view=gateway");
        const laptop = page.locator('#gatewayKeys .acc[data-key="laptop"] .key-spend');
        await laptop.waitFor();
        const segments = laptop.locator(":scope > span");
        assert.equal(await segments.count(), 3);
        const text = await segments.allTextContents();
        assert.match(text[0], /1.8K.*\$0.004\+/);
        assert.match(text[1], /\$1.25/);
        assert.match(text[2], /\$31.50/);
        assert.match(await segments.first().getAttribute("title"), /3/);
        const server = page.locator('#gatewayKeys .acc[data-key="server"]');
        assert.equal(await server.locator(".key-limit:not(.key-spend)").count(), 1);
        const empty = await server.locator(".key-spend > span").allTextContents();
        assert.ok(empty[0].endsWith("—") && empty[1].endsWith("—"));
        assert.equal(await page.locator('#gatewayKeys .acc[data-key="work"] .key-spend').count(), 0);
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth));
        assert.deepEqual(errors, []);
      });
    }
  }
}
