// The README's animated picture: the map of an example project while its roadmap is edited. Every frame is the page as
// it was after a real save, with the edited row above it. task screenshots runs this and joins the frames into a GIF.
const { test, expect } = require("@playwright/test");
const { spawn } = require("node:child_process");
const { mkdirSync, readFileSync, writeFileSync } = require("node:fs");
const path = require("node:path");

test.skip(!process.env.DEMO_FRAMES, "task screenshots sets DEMO_FRAMES to where the frames go");
test.use({ viewport: { width: 1360, height: 540 }, deviceScaleFactor: 2 });
test.describe.configure({ mode: "serial" });

const dir = process.env.LIVE_DIR;
const base = `http://127.0.0.1:${process.env.LIVE_PORT}`;
const edits = [
  ["porch", "2.2", "2027-01-16"],
  ["ledger", "1.2", "2027-01-17"],
  ["porch", "2.3", "2027-01-18"],
  ["porch", "3.1", "2027-01-19"],
  ["porch", "2.4", "2027-01-20"],
  ["porch", "3.2", "2027-01-22"],
];
const doc = (project) => path.join(dir, "apps", project, "docs/03-roadmap.md");

let server;
test.beforeAll(async () => {
  server = spawn(process.env.LIVE_BIN, ["serve"], {
    env: { ...process.env, LOOKOUT_CONFIG: path.join(dir, "lookout.yaml"), LOOKOUT_LISTEN: new URL(base).host },
    stdio: "ignore",
  });
  await expect(async () => expect((await fetch(`${base}/readyz`)).status).toBe(200)).toPass({ timeout: 10_000 });
});
test.afterAll(() => server?.kill("SIGTERM"));

for (const scheme of ["light", "dark"]) {
  test(`demo, ${scheme}`, async ({ page }) => {
    const before = new Map(["porch", "ledger"].map((p) => [p, readFileSync(doc(p), "utf8")]));
    const out = path.join(process.env.DEMO_FRAMES, scheme);
    mkdirSync(out, { recursive: true });
    await page.emulateMedia({ colorScheme: scheme });
    const stream = page.waitForResponse((r) => r.url().includes("/events"));
    await page.goto(`${base}/p/example/porch/map`);
    await stream;
    const map = page.locator(".map[data-drawn]");
    await expect(map).toBeVisible();

    await page.evaluate(() => {
      const strip = document.createElement("p");
      strip.id = "demo";
      Object.assign(strip.style, { font: "400 15px var(--font-mono)", padding: "14px 18px", marginTop: "12px", border: "1px solid var(--c-line)", borderRadius: "12px", background: "var(--c-surface)", whiteSpace: "pre" });
      strip.append(document.createElement("span"), document.createElement("span"));
      strip.firstChild.style.color = "var(--c-dim)";
      document.querySelector(".map-area").before(strip);
    });
    const say = (file, row) =>
      page.locator("#demo").evaluate((el, [f, r]) => {
        el.children[0].textContent = f;
        el.children[1].textContent = r;
      }, [file, row]);

    // the last run's edits have been put back, but the page may have been drawn just before that
    const drawn = () => map.evaluate((el) => JSON.stringify(el._cyreg.cy.nodes().map((n) => n.data("label"))));
    await expect.poll(drawn, { timeout: 5000 }).toMatch(/2\.2 birthdays\\nto do/);
    await page.click("[data-map=fit]");
    await page.locator("#demo").evaluate((el) => scrollTo(0, el.getBoundingClientRect().top + scrollY - 90)); // under the page's header, all in view

    let frame = 0;
    const shoot = async (ms) => {
      await page.waitForTimeout(250); // Cytoscape draws on a later frame
      const [a, b] = [await page.locator("#demo").boundingBox(), await map.boundingBox()];
      expect(b.y + b.height).toBeLessThanOrEqual(540);
      await page.screenshot({ path: path.join(out, `${String(frame++).padStart(2, "0")}-${ms}.png`), clip: { x: b.x, y: a.y, width: b.width, height: b.y + b.height - a.y } });
    };

    try {
      await say("apps/porch/docs/03-roadmap.md", "   phase 2 is in progress");
      await shoot(2000);
      for (const [project, id, date] of edits) {
        const text = readFileSync(doc(project), "utf8");
        const row = text.split("\n").find((l) => l.startsWith(`| ⬜ | ${id} `));
        const was = await drawn();
        await say(`apps/${project}/docs/03-roadmap.md   `, row.replace("⬜", `✅ ${date}`));
        await shoot(900);
        writeFileSync(doc(project), text.replace(row, row.replace("⬜", `✅ ${date}`)));
        await expect.poll(drawn, { timeout: 5000 }).not.toBe(was);
        await page.locator("[data-map=fit]").dispatchEvent("click"); // without scrolling to it
        await shoot(project === edits.at(-1)[0] && id === edits.at(-1)[1] ? 3500 : 1700);
      }
    } finally {
      for (const [p, text] of before) writeFileSync(doc(p), text);
    }
  });
}
