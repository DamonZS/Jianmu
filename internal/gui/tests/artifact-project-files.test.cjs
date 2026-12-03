const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const artifact = path.resolve(__dirname, "../../artifact");
const script = (name) => fs.readFileSync(path.join(artifact, name), "utf8").trimEnd();
const origin = "http://127.0.0.1:56780";
const api = "/a/test/_api";

for (const [name, engine] of Object.entries({ chromium, webkit })) {
  test(`${name}: the viewer authorizes and revokes project file access`, async (t) => {
    const browser = await engine.launch(name === "chromium" ? { channel: "chromium" } : {});
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 420, height: 680 } });
    page.setDefaultTimeout(5000);
    const errors = [];
    page.on("pageerror", (error) => errors.push(error.message));
    const operations = [];
    await page.route(`${origin}/**`, async (route) => {
      const url = new URL(route.request().url());
      const html = (body, headers = {}) => route.fulfill({ body, contentType: "text/html; charset=utf-8", headers });
      if (url.pathname === "/") {
        const config = { id: "test", title: "Files", src: "/content", api, token: "viewer-fixture", files: true, version: 1, lang: "en" };
        return html(`<iframe id="page" title="Files"></iframe><div id="ui"></div><script>${script("shell-files.js")}\n${script("shell.js")}(${JSON.stringify(config)});</script>`);
      }
      if (url.pathname === "/content") {
        const config = { origin, api, caps: { files: {} }, viewer: { id: "me" } };
        return html(`<button id="read">Read project file</button><button id="permissions">Permissions</button><output>Ready</output><script>${script("runtime.js")}(${JSON.stringify(config)});\n` +
          `const result = document.querySelector('output');
          document.querySelector('#read').onclick = async () => { try {
            const file = await (await claude.use('files')).read('README.md');
            result.textContent = new TextDecoder().decode(file.bytes);
          } catch (error) { result.textContent = error.code; } };
          document.querySelector('#permissions').onclick = async () => (await claude.use('permissions')).manage();</script>`,
        { "Content-Security-Policy": "sandbox allow-scripts" });
      }
      if (url.pathname === api + "/files") {
        const input = route.request().postDataJSON();
        operations.push(input.op);
        assert.equal(route.request().headers().origin, origin);
        assert.equal(input.t, "viewer-fixture");
        assert.equal(input.version, 1);
        if (input.op === "where") return route.fulfill({ json: { folder: "C:/workspace/project", name: "project" } });
        assert.equal(input.op, "read");
        assert.equal(input.path, "README.md");
        return route.fulfill({ body: "Project README", headers: { "X-Magpie-Size": "14", "X-Magpie-Revision": "one" } });
      }
      return route.fulfill({ status: 404 });
    });
    await page.goto(origin);
    const frame = page.frameLocator("#page");
    await frame.getByRole("button", { name: "Read project file" }).click();
    const consent = page.getByRole("dialog", { name: "Allow this page to read this project folder?" });
    try { await consent.getByText("C:/workspace/project").waitFor(); }
    catch (error) { throw new Error(JSON.stringify({ errors, operations, result: await frame.locator("output").textContent() }), { cause: error }); }
    assert.deepEqual(operations, ["where"]);
    await consent.getByRole("button", { name: "Allow reading" }).click();
    await frame.getByText("Project README", { exact: true }).waitFor();
    assert.deepEqual(operations, ["where", "read"]);
    await frame.getByRole("button", { name: "Permissions" }).click();
    await page.getByRole("button", { name: "Revoke file access" }).click();
    await page.getByRole("button", { name: "Close", exact: true }).click();
    await frame.getByRole("button", { name: "Read project file" }).click();
    await consent.getByRole("button", { name: "Cancel" }).click();
    await frame.getByText("not_granted", { exact: true }).waitFor();
    assert.deepEqual(operations, ["where", "read", "where"]);
  });
}
