// node --test site/: the Docker image's tags the docs name are tags a
// workflow writes. jianmu releases many times a day, and a Renovate user
// had a PR for each one (YaoFur on X): daily moves once a day, by
// .github/workflows/docker-daily.yml, and is in the docs in every language.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";

const read = (p) => readFileSync(new URL(p, import.meta.url), "utf8");
const workflows = readdirSync(new URL("../.github/workflows/", import.meta.url))
  .filter((f) => /\.ya?ml$/.test(f))
  .map((f) => [f, read("../.github/workflows/" + f)]);

// the floating tags in the Tags row of the docs' table (a version's tags,
// 0.1.1150 and 0.1, are left out)
function tagsIn(page) {
  const row = read(page).split("\n").find((l) => /<tr><td><b>(Tags|标签|タグ)<\/b>/.test(l));
  assert.ok(row, page + ": no Tags row");
  return [...row.matchAll(/<code>([^<]+)<\/code>/g)].map((m) => m[1]).filter((c) => !/^v?\d/.test(c) && c !== "main").sort();
}

const pages = ["./public/docs/docker.html", "./public/docs/zh/docker.html", "./public/docs/ja/docker.html"];

test("every language's docs name the same tags, daily among them", () => {
  const en = tagsIn(pages[0]);
  assert.ok(en.includes("daily"), "daily isn't in the Tags row: " + en);
  for (const p of pages.slice(1)) assert.deepEqual(tagsIn(p), en, p);
});

test("every tag the docs name is one a workflow writes", () => {
  for (const tag of tagsIn(pages[0])) {
    const by = workflows.filter(([, y]) => y.includes(`"$IMAGE:${tag}"`) || y.includes(`type=raw,value=${tag},`)).map(([f]) => f);
    assert.ok(by.length, `no workflow writes $IMAGE:${tag}`);
  }
});

test("daily follows the Daily feed's version by digest, without a build", () => {
  const y = read("../.github/workflows/docker-daily.yml");
  const crons = [...y.matchAll(/cron:\s*'([^']+)'/g)].map((m) => m[1]);
  assert.equal(crons.length, 1, "one schedule");
  const [min, hour, dom, mon, dow] = crons[0].split(/\s+/);
  assert.ok(/^\d+$/.test(min) && hour === "*" && dom === "*" && mon === "*" && dow === "*", "hourly: " + crons[0]);
  assert.match(y, /https:\/\/toporeduce.cn\/api\/latest\?channel=daily/);
  assert.match(y, /source="\$IMAGE:v\$version"/);
  assert.match(y, /imagetools create --prefer-index=false -t "\$IMAGE:daily" "\$IMAGE@\$wanted"/);
  assert.doesNotMatch(y, /\$IMAGE:latest/);
  assert.doesNotMatch(y, /build-push-action|docker (buildx )?build\s/);
  assert.match(y, /workflows: \[Release, Docker\]/);
});

test("daily requires an explicit Daily selection before inspecting an image", () => {
  const y = read("../.github/workflows/docker-daily.yml");
  assert.match(y, /jq -er 'select\(\.channel == "daily"\) \| \.version'/);
  assert.match(y, /Daily feed did not return a Daily selection[\s\S]*?exit 0[\s\S]*?source="\$IMAGE:v\$version"/);
});

test("daily waits for a missing version image and surfaces other registry errors", () => {
  const y = read("../.github/workflows/docker-daily.yml");
  assert.match(y, /if ! wanted=\$\(digest "\$source" 2>&1\); then/);
  assert.match(y, /"ERROR: \$source: not found"[\s\S]*?exit 0[\s\S]*?exit 1[\s\S]*?imagetools create/);
});
