// The cards over the home page: a session's prompt opens one by itself, several stack, and each goes once it is
// answered or put aside. They run an overwatch of their own, which asks for a token, with the prompts the hook would write.
const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { spawn } = require("node:child_process");
const { cpSync, mkdtempSync, mkdirSync, readFileSync, readdirSync, renameSync, rmSync, utimesSync, writeFileSync } = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const port = Number(process.env.LIVE_PORT) + 5;
const base = `http://127.0.0.1:${port}`;
const token = "made-up-token-for-the-card-tests-only";
const iso = (min = 0) => new Date(Date.now() - min * 60_000).toISOString().replace(/\.\d+/, "");

test.describe.configure({ mode: "serial" });
let dir, server, beat;
let said = "";
const put = (file, what) => {
  writeFileSync(`${dir}/.new`, typeof what === "string" ? what : JSON.stringify(what), { mode: 0o600 });
  renameSync(`${dir}/.new`, `${dir}/${file}`);
};
const session = (id, name, state = "busy") => put(`sessions/${id}.json`, { id, name, state, since: iso(30), last: state === "idle" ? "All done." : "", trail: [["busy", iso(30)]], window: "VS Code: example", link: "vscode://file/home/you/example/" });
let round = 0; // Claude Code never uses an ID twice, so neither do these
const pid = (letter) => letter + String(round).padStart(31, "0");
const ask = (letter, id, min, more = {}) => put(`prompts/asked/${pid(letter)}.json`, {
  id: pid(letter), session: id, tool: "Bash", since: iso(min), agent: false, too_long: false, questions: [],
  fields: [{ name: "command", value: `npm run ${letter}` }, { name: "description", value: `Run ${letter}` }, { name: "timeout", value: "600000" }], ...more,
});
const answers = () => Object.fromEntries(readdirSync(`${dir}/prompts/answers`).filter((f) => !f.startsWith(".")).map((f) => [f[0], JSON.parse(readFileSync(`${dir}/prompts/answers/${f}`, "utf8"))]));

test.beforeAll(async () => {
  dir = mkdtempSync(path.join(os.tmpdir(), "overwatch-cards-"));
  for (const d of ["sessions", "state", "prompts/asked", "prompts/answers"]) mkdirSync(`${dir}/${d}`, { recursive: true, mode: 0o700 });
  put("token", token);
  // a copy of the repo, without its worktrees, because the live tests change theirs meanwhile
  const from = process.env.LIVE_DIR;
  cpSync(from, `${dir}/repo`, { recursive: true });
  rmSync(`${dir}/repo/.git/worktrees`, { recursive: true, force: true });
  put("repo/overwatch.yaml", readFileSync(`${from}/overwatch.yaml`, "utf8").replaceAll(from, `${dir}/repo`));
  server = spawn(process.env.LIVE_BIN, ["serve"], {
    env: { ...process.env, OVERWATCH_CONFIG: `${dir}/repo/overwatch.yaml`, OVERWATCH_STATE_DIR: `${dir}/state`, OVERWATCH_SESSIONS_DIR: `${dir}/sessions`, OVERWATCH_PROMPTS_DIR: `${dir}/prompts`, OVERWATCH_TOKEN_FILE: `${dir}/token`, OVERWATCH_LISTEN: `127.0.0.1:${port}` },
    stdio: ["ignore", "pipe", "pipe"],
  });
  for (const out of [server.stdout, server.stderr]) out.on("data", (d) => (said = (said + d).slice(-2000)));
  server.on("exit", (code) => (said += `\nexit ${code}`));
  beat = setInterval(() => { // as a hook that still waits does
    for (const f of readdirSync(`${dir}/prompts/asked`)) try { utimesSync(`${dir}/prompts/asked/${f}`, new Date(), new Date()); } catch { /* it has just been answered */ }
  }, 300);
  await expect(async () => expect(await fetch(`${base}/readyz`).then((r) => r.status, () => said)).toBe(200)).toPass({ timeout: 20_000 });
});
test.afterAll(() => {
  clearInterval(beat);
  server.kill("SIGTERM");
  rmSync(dir, { recursive: true, force: true });
});
test.beforeEach(async ({ page }) => {
  round++;
  for (const d of ["sessions", "prompts/asked", "prompts/answers"]) for (const f of readdirSync(`${dir}/${d}`)) rmSync(`${dir}/${d}/${f}`);
  session("one", "First chat");
  session("two", "Second chat");
  session("three", "Finished chat", "idle");
  await page.goto(`${base}/signin`);
  await page.locator("input[type=password]").fill(token);
  await page.keyboard.press("Enter");
  await expect(page.locator("#live")).toHaveAccessibleName("Live updates: live");
  await expect(page.locator(".run")).toHaveCount(3);
});
const cards = (page) => page.locator("#main .card:visible");
const line = (page, name) => page.locator(".run").filter({ hasText: name }).locator(".run-name a");

test("prompts stack as they come, and each card goes once it is answered", async ({ page }) => {
  await expect(cards(page)).toHaveCount(0);
  await page.evaluate(() => (window.same = true));
  ask("a", "one", 2);
  await expect(cards(page).locator("h2")).toHaveText(["First chat"]); // with no reload and no click
  await expect(cards(page)).toContainText("Run a");
  await expect(cards(page).locator("pre")).toHaveText("npm run a");
  const [command, summary] = [await cards(page).locator("pre").boundingBox(), await cards(page).locator(".prompt-said").boundingBox()];
  expect(summary.y).toBeGreaterThan(command.y + command.height); // the command is read first
  await expect(cards(page)).toContainText("timeout");
  ask("b", "two", 1);
  await expect(cards(page).locator("h2")).toHaveText(["First chat", "Second chat"]);
  await cards(page).first().getByRole("button", { name: "Allow once" }).click();
  await expect.poll(() => answers().a?.allow).toBe(true);
  rmSync(`${dir}/prompts/asked/${pid("a")}.json`, { force: true });
  await expect(cards(page).locator("h2")).toHaveText(["Second chat"]);
  await cards(page).first().getByRole("button", { name: "Deny" }).click();
  await expect.poll(() => answers().b?.allow).toBe(false);
  rmSync(`${dir}/prompts/asked/${pid("b")}.json`, { force: true });
  await expect(cards(page)).toHaveCount(0);
  await expect(page.locator(".ghost")).toHaveCount(0);
  expect(await page.evaluate(() => window.same)).toBe(true);
  await line(page, "First chat").click(); // its line now has the chat to open and nothing to answer
  await expect(cards(page).getByRole("link", { name: "Open chat" })).toBeVisible();
  await expect(cards(page).getByRole("button", { name: "Allow once" })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(cards(page)).toHaveCount(0);
  await expect(page).toHaveURL(`${base}/`);
});

test("a second click meant for the card that left doesn't answer the one that takes its place", async ({ page }) => {
  ask("a", "one", 2);
  ask("b", "two", 1);
  await expect(cards(page)).toHaveCount(2);
  await page.waitForTimeout(1000); // both have been there long enough to answer
  await cards(page).first().getByRole("button", { name: "Allow once" }).click();
  await expect.poll(() => answers().a?.allow).toBe(true);
  rmSync(`${dir}/prompts/asked/${pid("a")}.json`, { force: true });
  await expect(cards(page)).toHaveCount(1);
  expect(await cards(page).locator(".prompt form").evaluate((f) => getComputedStyle(f).pointerEvents)).toBe("none");
  expect(answers().b).toBeUndefined();
  await cards(page).getByRole("button", { name: "Allow once" }).click(); // and a moment later it can be
  await expect.poll(() => answers().b?.allow).toBe(true);
});

test("a refresh leaves the buttons of a card that stays where it was ready to click", async ({ page }) => {
  ask("a", "one", 2);
  const form = cards(page).locator(".prompt form");
  await expect(form).toHaveCSS("pointer-events", "none"); // it has only just come
  await expect(form).toHaveCSS("pointer-events", "auto");
  await page.evaluate(() => {
    window.pauses = 0;
    document.addEventListener("animationstart", (e) => e.animationName === "settle" && window.pauses++);
  });
  session("three", "Finished chat"); // it works again, so the page refreshes
  await expect(page.locator(".run").filter({ hasText: "Finished chat" })).toHaveClass(/is-busy/);
  await page.waitForTimeout(300);
  expect(await page.evaluate(() => window.pauses)).toBe(0);
  await expect(form).toHaveCSS("opacity", "1");
});

test("opening a card leaves the lists below where they are", async ({ page }) => {
  put(`sessions/one.json`, { id: "one", name: "First chat", state: "waiting", for: "permission", since: iso(1), last: "", trail: [["busy", iso(30)]] });
  await expect(page.locator(".run").filter({ hasText: "First chat" })).toHaveClass(/is-waiting/);
  await page.waitForTimeout(600);
  await page.evaluate(() => {
    window.moves = [];
    const animate = Element.prototype.animate;
    Element.prototype.animate = function (...how) {
      if (this.closest(".home")) window.moves.push(this.textContent.trim().slice(0, 40));
      return animate.apply(this, how);
    };
  });
  await line(page, "First chat").click();
  await expect(cards(page)).toHaveCount(1);
  expect(await page.evaluate(() => window.moves)).toEqual([]);
});

test("a card put aside stays away until its line is clicked or it asks something new", async ({ page }) => {
  ask("a", "one", 2);
  await cards(page).getByRole("button", { name: "Put aside First chat" }).click();
  await expect(cards(page)).toHaveCount(0);
  await expect(line(page, "First chat")).toBeFocused();
  session("two", "Second chat", "idle"); // a refresh
  await expect(page.locator(".run").filter({ hasText: "Second chat" })).toHaveClass(/is-idle/);
  await expect(cards(page)).toHaveCount(0);
  expect(answers()).toEqual({});
  await line(page, "First chat").click();
  await expect(cards(page).getByRole("button", { name: "Allow once" })).toBeVisible();
  await line(page, "First chat").click();
  await expect(cards(page)).toHaveCount(0);
  ask("c", "one", 0);
  await expect(cards(page)).toHaveCount(1);
});

test("an answer being written stays as it is while another card comes", async ({ page }) => {
  ask("a", "one", 2, { tool: "AskUserQuestion", fields: [], questions: [{ question: "Which one?", header: "", multi: false, options: [{ label: "This", description: "", preview: "" }, { label: "That", description: "", preview: "" }] }] });
  const own = page.getByRole("textbox", { name: "Your own answer" });
  await own.fill("Neit");
  ask("b", "two", 1);
  await expect(cards(page)).toHaveCount(2);
  await page.keyboard.type("her");
  await expect(own).toHaveValue("Neither");
  await page.keyboard.press("Enter");
  await expect.poll(() => answers().a?.texts).toEqual(["Neither"]);
});

for (const [width, height] of [[1440, 900], [360, 780]]) {
  test(`the cards fit at ${width} px, with the menu and Live in reach`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    ask("a", "one", 2, { fields: [{ name: "command", value: "echo a-very-long-word-".repeat(200) }] });
    ask("b", "two", 1);
    await expect(cards(page)).toHaveCount(2);
    for (const i of [0, 1]) await expect(cards(page).nth(i).locator(".prompt form")).toHaveCSS("opacity", "1");
    const box = await cards(page).first().boundingBox();
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(width);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
    await page.locator("#live").click();
    await expect(page.locator("#live-info")).toBeVisible();
    await page.keyboard.press("Escape");
    for (const colorScheme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme });
      await page.waitForTimeout(300); // the buttons fade from one to the other
      await expect(cards(page).first().locator(".prompt form")).toHaveCSS("opacity", "1");
      const bad = (await new AxeBuilder({ page }).analyze()).violations.filter((v) => ["serious", "critical"].includes(v.impact));
      expect(bad.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).slice(0, 4).join(", ")}`), colorScheme).toEqual([]);
    }
  });
}
