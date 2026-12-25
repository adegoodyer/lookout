// Board sync in the browser: export, a step ticked in the docs, a target that is down, and Unbind with its question
// (UAT 5.2, 5.4, 5.10, 5.11, 5.15, X.10). They run an overwatch of their own and a small receiver (scripts/e2e.sh).
const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { spawn } = require("node:child_process");
const { readFileSync, writeFileSync } = require("node:fs");
const http = require("node:http");
const path = require("node:path");

const dir = process.env.SYNC_DIR;
const port = Number(process.env.SYNC_PORT);
const base = `http://127.0.0.1:${port}`;
const id = "lookout:example/ledger";

test.describe.configure({ mode: "serial" });

const boards = new Map();
let down = false;
const receiver = http.createServer((req, res) => {
  let body = "";
  req.on("data", (d) => (body += d));
  req.on("end", () => {
    const answer = (status, v) => {
      res.writeHead(status, { "Content-Type": "application/json" });
      res.end(v ? JSON.stringify(v) : "");
    };
    const board = decodeURIComponent(req.url).replace(/^\/boards\/?/, "");
    if (down) return answer(503, { detail: "back in a minute" });
    if (req.headers.authorization !== "Bearer e2e-token") return answer(401, {});
    if (req.method === "GET") return answer(200, { boards: [...boards.keys()].map((k) => ({ id: k })) });
    if (req.method === "DELETE") return boards.delete(board), answer(204);
    const had = boards.has(board);
    if (!had && req.headers["if-match"]) return answer(412, {});
    boards.set(board, JSON.parse(body));
    answer(had ? 200 : 201, { changed: true, cards: {}, url: "https://boards.example.com/b/1" });
  });
});

let server;
test.beforeAll(async () => {
  await new Promise((up) => receiver.listen(port + 1, "127.0.0.1", up));
  writeFileSync(path.join(dir, "token"), "e2e-token\n", { mode: 0o600 });
  const config = readFileSync(path.join(dir, "overwatch.yaml"), "utf8");
  writeFileSync(path.join(dir, "sync.yaml"), `${config}sync:\n  targets:\n    - name: hub\n      url: http://127.0.0.1:${port + 1}\n      token_file: ${dir}/token\n`);
  server = spawn(process.env.LIVE_BIN, ["serve"], {
    env: { ...process.env, OVERWATCH_CONFIG: path.join(dir, "sync.yaml"), OVERWATCH_LISTEN: `127.0.0.1:${port}`, OVERWATCH_URL: base },
    stdio: "ignore",
  });
  await expect(async () => expect((await fetch(`${base}/readyz`)).status).toBe(200)).toPass({ timeout: 10_000 });
});
test.afterAll(() => {
  server.kill("SIGTERM");
  receiver.close();
});

const roadmap = (at = "") => path.join(dir, at, "apps/ledger/docs/03-roadmap.md");
const cards = () => boards.get(id).lists.flatMap((l) => l.cards);
const doneSteps = () => cards().filter((c) => c.id.startsWith("step:") && c.done).length;

// tick marks the first open step done
function tick(file) {
  const text = readFileSync(file, "utf8");
  expect(text).toContain("| ⬜ ");
  writeFileSync(file, text.replace(/\| ⬜ +\|/, "| ✅ 2027-01-09 |"));
}

test("export, then a ticked step follows and a worktree's doesn't", async ({ page }) => {
  await page.goto(`${base}/p/example/ledger`);
  const panel = page.getByRole("region", { name: "Board sync" });
  await panel.getByRole("button", { name: "Export to hub" }).click();
  await expect(panel.getByRole("link", { name: "the board in hub" })).toHaveAttribute("href", "https://boards.example.com/b/1");
  expect(boards.get(id).lists.slice(0, 2).map((l) => l.title)).toEqual(["Decisions", "Questions"]);
  expect(cards().find((c) => c.id.startsWith("step:")).links[0].url).toContain(`${base}/p/example/ledger#step-`);

  const before = doneSteps();
  tick(roadmap(".worktrees/feature-search"));
  await page.waitForTimeout(6500); // longer than overwatch waits after a change
  expect(doneSteps()).toBe(before);
  tick(roadmap());
  await expect.poll(doneSteps, { timeout: 10_000 }).toBe(before + 1);
});

test("a target that is down shows on the page, and Sync now catches up", async ({ page }) => {
  await page.goto(`${base}/p/example/ledger`);
  const panel = page.getByRole("region", { name: "Board sync" });
  down = true;
  await panel.getByRole("button", { name: "Sync now" }).click();
  await expect(panel).toContainText("Problem: hub answered 503: back in a minute. Overwatch tries again at");
  const { violations } = await new AxeBuilder({ page }).include("#main").analyze();
  expect(violations.filter((v) => ["serious", "critical"].includes(v.impact))).toEqual([]);
  down = false;
  await panel.getByRole("button", { name: "Sync now" }).click();
  await expect(panel).toContainText("Last synced");
  await expect(panel).not.toContainText("Problem");
});

test("Unbind asks first, with Cancel focused, and survives a live update", async ({ page }) => {
  let native = 0;
  page.on("dialog", (d) => (native++, d.dismiss()));
  await page.goto(`${base}/p/example/ledger`);
  const panel = page.getByRole("region", { name: "Board sync" });
  const opener = panel.getByRole("button", { name: "Unbind…" });
  const ask = page.getByRole("dialog", { name: "Unbind ledger from hub?" });
  await opener.click();
  await expect(ask.getByRole("button", { name: "Cancel" })).toBeFocused();
  const { violations } = await new AxeBuilder({ page }).include("dialog[open]").analyze();
  expect(violations.filter((v) => ["serious", "critical"].includes(v.impact))).toEqual([]);

  const refreshed = page.waitForResponse((r) => r.url() === `${base}/p/example/ledger`);
  const text = readFileSync(roadmap(), "utf8");
  writeFileSync(roadmap(), text.replace(/^# .*/, "# Roadmap, edited"));
  await refreshed;
  await expect(ask).toBeVisible();
  await page.keyboard.press("Enter"); // Cancel
  await expect(ask).toBeHidden();
  await expect(opener).toBeFocused();
  expect(boards.has(id)).toBe(true);

  await opener.click();
  await page.keyboard.press("Escape");
  await expect(ask).toBeHidden();
  await opener.click();
  await ask.getByRole("button", { name: "Unbind" }).click();
  await expect(panel).toContainText("The board is still in hub, as an ordinary one.");
  await expect(panel.getByRole("button", { name: "Export to hub" })).toBeVisible();
  expect(boards.has(id)).toBe(false);
  expect(native).toBe(0);
});

for (const width of [360, 1280]) {
  test(`the panel fits at ${width} px with 44 px buttons`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    await page.goto(`${base}/p/example/ledger`);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
    expect((await page.getByRole("button", { name: "Export to hub" }).boundingBox()).height).toBeGreaterThanOrEqual(44);
  });
}
