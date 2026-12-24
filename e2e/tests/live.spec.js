// The live tests: a doc saved in a worktree shows in open pages with no reload (UAT 2.1, 2.6), search finds it (UAT 3.4) and a page left open
// says when lookout stops and catches up when it is back (UAT 2.9). They run a lookout of their own (scripts/e2e.sh).
const { test, expect } = require("@playwright/test");
const { spawn } = require("node:child_process");
const { readFileSync, writeFileSync } = require("node:fs");
const path = require("node:path");

const dir = process.env.LIVE_DIR;
const port = process.env.LIVE_PORT;
// how soon a save must show, in ms; a busy machine can allow itself longer
const within = Number(process.env.LIVE_WITHIN || 1000);
const base = `http://127.0.0.1:${port}`;

test.describe.configure({ mode: "serial" });

let server;
async function start() {
  server = spawn(process.env.LIVE_BIN, ["serve"], {
    env: { ...process.env, LOOKOUT_CONFIG: path.join(dir, "lookout.yaml"), LOOKOUT_LISTEN: `127.0.0.1:${port}` },
    stdio: "ignore",
  });
  await expect(async () => expect((await fetch(`${base}/readyz`)).status).toBe(200)).toPass({ timeout: 10_000 });
}
async function stop() {
  const gone = new Promise((done) => server.once("exit", done));
  const asked = Date.now();
  server.kill("SIGTERM");
  await gone;
  return Date.now() - asked;
}

// edit changes a doc in the example's worktree
function edit(doc, from, to) {
  const file = path.join(dir, ".worktrees/feature-search/apps/ledger/docs", doc);
  const text = readFileSync(file, "utf8");
  expect(text).toContain(from);
  writeFileSync(file, text.replace(from, to));
}

test.beforeAll(start);
test.afterAll(stop);

test("ticking a criterion updates the overview, the project page and the feed", async ({ context }) => {
  const errors = [];
  const open = async (url) => {
    const page = await context.newPage();
    page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
    page.on("pageerror", (e) => errors.push(String(e)));
    const stream = page.waitForResponse((r) => r.url().includes("/events"));
    await page.goto(base + url);
    await stream;
    await page.evaluate(() => {
      window.sameLoad = true;
      // when the page really changed: the assertions below only look every so often
      new MutationObserver(() => (window.changedAt ??= Date.now())).observe(document.getElementById("main"), { childList: true });
    });
    return page;
  };
  const overview = await open("/");
  const project = await open("/p/example/ledger?v=feature-search");
  const activity = await open("/activity");
  await expect(activity.locator("#main")).toContainText("Nothing has changed since lookout started");
  const tests = project.locator(".panel").filter({ has: project.locator("#uat-h") });
  const count = async () => parseInt(await tests.locator(".panel-h .count").innerText(), 10);
  const before = await count();
  // a phase the reader opened stays open, and the keyboard stays where it was
  const phase = tests.locator("details").last();
  await phase.locator("summary").click();
  await project.locator(".tabs a").nth(1).focus();

  const saved = Date.now();
  edit("02-user-acceptance-tests.md", "| ⬜ |", "| ✅ |");
  for (const page of [overview, project, activity]) {
    await expect(page.locator(".feed li").first()).toContainText(/criterion .* ticked/, { timeout: 5000 });
    expect((await page.evaluate(() => window.changedAt)) - saved).toBeLessThan(within);
  }
  await expect.poll(count).toBe(before + 1);
  await expect(phase).toHaveAttribute("open", "");
  await expect(project.locator(".tabs a").nth(1)).toBeFocused();
  for (const page of [overview, project, activity]) {
    expect(await page.evaluate(() => window.sameLoad)).toBe(true);
  }
  await expect(activity.locator(".feed li").first()).toContainText("feature-search");
  await activity.locator(".feed li a").first().click();
  await expect(activity).toHaveURL(/\/doc\/uat\?v=feature-search/);
  expect(errors).toEqual([]);
});

// UAT 4.7: the reader's view, selection and open list are left alone.
test("ticking a step in a worktree updates its map", async ({ page }) => {
  const errors = [];
  page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
  page.on("pageerror", (e) => errors.push(String(e)));
  const stream = page.waitForResponse((r) => r.url().includes("/events"));
  await page.goto(base + "/p/example/ledger/map?v=feature-search");
  await stream;
  const map = page.locator(".map[data-drawn]");
  const label = (id) => map.evaluate((el, n) => el._cyreg.cy.nodes().filter((x) => (x.data("label") || "").replace("✓ ", "").startsWith(n)).first().data("label"), id);
  const view = () => map.evaluate((el) => [el._cyreg.cy.zoom(), el._cyreg.cy.pan()]);
  await map.focus();
  await page.keyboard.press("n");
  await page.keyboard.press("+");
  await page.click("[data-map=order]");
  await page.locator("#map-list summary").click();
  const title = await page.locator("#map-panel h2").innerText();
  const before = await view();
  const open = "| ⬜ | " + title + " ";
  expect(await label(title)).toMatch(/to do/);

  const saved = Date.now();
  edit("03-roadmap.md", open, open.replace("⬜", "✅ 2027-01-20"));
  await expect.poll(() => label(title), { timeout: 5000, intervals: [50] }).toMatch(/^✓/);
  expect(Date.now() - saved).toBeLessThan(within);
  await expect(page.locator("#map-panel .panel-state")).toContainText("done");
  await expect(page.locator("#map-list")).toHaveAttribute("open", "");
  await expect(page.locator("#map-list li").filter({ hasText: title }).first()).toContainText("done");
  expect(await view()).toEqual(before);
  expect(await map.evaluate((el) => el._cyreg.cy.$("edge.order").filter((e) => e.visible()).length)).toBe(0);

  edit("03-roadmap.md", open.replace("⬜", "✅ 2027-01-20"), open);
  await expect.poll(() => label(title), { timeout: 5000 }).toMatch(/to do/);
  expect(errors).toEqual([]);
});

test("a changed step can be searched for as soon as it is saved", async ({ request }) => {
  const found = async () => (await (await request.post(`${base}/search`, { form: { q: "marmalade" }, headers: { Origin: base } })).text()).includes("a second bank");
  expect(await found()).toBe(false);
  edit("03-roadmap.md", "a second bank's format", "a second bank's marmalade format");
  const saved = Date.now();
  while (!(await found()) && Date.now() - saved < 10_000) {
    await new Promise((r) => setTimeout(r, 20));
  }
  expect(Date.now() - saved).toBeLessThan(within);
  edit("03-roadmap.md", "marmalade ", "");
  await expect.poll(found).toBe(false);
});

test("a changed doc's diff follows the file", async ({ page }) => {
  const stream = page.waitForResponse((r) => r.url().includes("/events"));
  await page.goto(`${base}/p/example/ledger/doc/uat?v=feature-search`);
  await stream;
  await page.getByRole("link", { name: "Changes", exact: true }).click();
  await expect(page.locator(".hunk ins").first()).toContainText("✅");
  edit("02-user-acceptance-tests.md", "# ", "# Rewritten ");
  await expect(page.locator(".hunk ins").filter({ hasText: "Rewritten" })).toBeVisible();
});

test("an open page says when lookout stops and catches up when it is back", async ({ page }) => {
  await page.goto(`${base}/p/example/ledger?v=feature-search`);
  const banner = page.locator("#live-stopped");
  await expect(banner).toBeHidden();
  expect(await stop()).toBeLessThan(3000); // an open page doesn't hold the stop up
  await expect(banner).toBeVisible();
  await expect(banner).toContainText("Live updates stopped");
  edit("03-roadmap.md", "| ⬜ |", "| ✅ |");
  await start();
  await expect(banner).toBeHidden({ timeout: 10_000 });
  await expect(page.locator(".panel-h").filter({ hasText: "Roadmap" })).toContainText("5 / 5 steps");
});
