const { test, expect } = require("@playwright/test");
const { pages } = require("./pages");

const ledger = "/p/example/ledger/map";
// what Cytoscape holds: the drawing itself is a canvas
const drawn = (page, f, arg) => page.locator(".map").evaluate((el, [body, a]) => new Function("cy", "a", `return (${body})(cy, a)`)(el._cyreg.cy, a), [f.toString(), arg]);
const seen = (page, selector) => drawn(page, (cy, s) => cy.$(s).filter((e) => e.visible()).length, selector);

async function open(page, path) {
  const refused = [];
  page.on("console", (m) => m.type() === "error" && refused.push(m.text()));
  page.on("pageerror", (e) => refused.push(String(e)));
  await page.goto(path);
  await expect(page.locator(".map[data-drawn]")).toBeVisible();
  return refused;
}

// UAT 4.10: the libraries behind the map are in a script of their own, which no other page loads.
test("no page but the map loads the map's script", async ({ request }) => {
  for (const path of pages) {
    const has = /\/static\/dist\/map\./.test(await (await request.get(path)).text());
    expect(has, path).toBe(/\/map(\?|$)/.test(path));
  }
});

// UAT 4.1, 4.2: boxes, steps with their status in words, solid and dashed arrows, and the order can be switched off.
test("a project's map is drawn within the CSP", async ({ page }) => {
  const refused = await open(page, ledger);
  const inked = await page.locator(".map canvas").evaluateAll(async (all) => {
    await new Promise((done) => setTimeout(done, 300)); // Cytoscape draws on a later frame
    return all.some((c) => c.getContext("2d").getImageData(0, 0, c.width, c.height).data.some((v) => v !== 0));
  });
  expect(inked, "something is drawn").toBe(true);
  expect(refused).toEqual([]);
  const labels = await drawn(page, (cy) => cy.nodes().map((n) => n.data("label")));
  expect(labels.join("\n")).toMatch(/1\.3 .*\nblocked - yours/);
  expect(labels.join("\n")).toMatch(/1\.2 .*\nto do/);
  expect(labels.some((l) => l.startsWith("parcel"))).toBe(true); // the project another need is in
  expect(await drawn(page, (cy) => [cy.$("edge.needs").first().style("line-style"), cy.$("edge.order").first().style("line-style")])).toEqual(["solid", "dashed"]);
  expect(await seen(page, "edge.order")).toBeGreaterThan(0);
  await page.click("[data-map=order]");
  await expect(page.locator("[data-map=order]")).toHaveAttribute("aria-pressed", "false");
  expect(await seen(page, "edge.order")).toBe(0);
  expect(await seen(page, "edge.needs")).toBeGreaterThan(0);
});

// UAT 4.4
test("criteria are off until switched on, then joined to their steps", async ({ page }) => {
  await open(page, ledger);
  expect(await seen(page, ".crit")).toBe(0);
  await page.click("[data-map=criteria]");
  expect(await seen(page, ".crit")).toBeGreaterThan(3);
  const joined = await drawn(page, (cy) => cy.$(".crit").filter((n) => n.data("label").endsWith("1.2")).connectedEdges().targets().map((n) => n.data("label").slice(0, 3)));
  expect(joined.sort()).toEqual(["1.2", "1.3"]);
});

// UAT 4.6: with the mouse and with the keyboard alone.
test("selecting a step shows its text, criteria and dependencies", async ({ page }) => {
  await open(page, ledger);
  const panel = page.locator("#map-panel");
  const at = await drawn(page, (cy) => {
    const n = cy.nodes().filter((x) => (x.data("label") || "").startsWith("1.3"));
    cy.center(n);
    return n.renderedPosition();
  });
  await page.locator(".map").click({ position: at });
  await expect(panel.locator("h2")).toHaveText("1.3");
  await expect(panel).toContainText("export a month of statements");
  await expect(panel).toContainText("parcel 1.1");
  await expect(panel.getByRole("link", { name: "Roadmap" })).toHaveAttribute("href", "/p/example/ledger/doc/roadmap");
  await panel.getByRole("button", { name: /^1\.2/ }).click();
  await expect(panel.locator("h2")).toHaveText("1.2");
  await expect(panel).toContainText("Waiting on it");

  await page.locator(".map").focus();
  await page.keyboard.press("Escape");
  await expect(panel).toContainText("Select a step");
  await page.keyboard.press("n");
  await expect(panel.locator("h2")).toHaveText("1.2"); // it starts at what is next
  await page.keyboard.press("p");
  await expect(panel.locator("h2")).toHaveText("1.1");
});

// UAT 4.1: the wheel, the keys and the buttons all move it.
test("the map pans and zooms", async ({ page }) => {
  await open(page, ledger);
  const zoom = () => drawn(page, (cy) => cy.zoom());
  const x = () => drawn(page, (cy) => cy.pan().x);
  await page.locator(".map").hover();
  let was = await zoom();
  await expect(async () => {
    await page.mouse.wheel(0, -200); // ignored for a moment after the page itself scrolls, as it has just done
    expect(await zoom()).toBeGreaterThan(was);
  }).toPass();
  await page.locator(".map").focus();
  was = await zoom();
  await page.keyboard.press("-");
  expect(await zoom()).toBeLessThan(was);
  was = await x();
  await page.keyboard.press("ArrowRight");
  expect(await x()).toBe(was - 60);
  const box = await page.locator(".map").boundingBox();
  was = await x();
  await page.mouse.move(box.x + 8, box.y + 8);
  await page.mouse.down();
  await page.mouse.move(box.x + 88, box.y + 8, { steps: 4 });
  await page.mouse.up();
  expect(await x()).toBeGreaterThan(was + 40);
});

test("a finger moves the map", async ({ browser, baseURL }) => {
  const context = await browser.newContext({ baseURL, hasTouch: true, isMobile: true, viewport: { width: 360, height: 780 } });
  const page = await context.newPage();
  await open(page, ledger);
  await page.locator(".map").scrollIntoViewIfNeeded();
  const box = await page.locator(".map").boundingBox();
  const was = await drawn(page, (cy) => cy.pan().x);
  const cdp = await context.newCDPSession(page);
  const touch = (type, x) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x: box.x + x, y: box.y + 10 }] });
  await touch("touchStart", 40);
  for (const x of [60, 80, 100, 120]) await touch("touchMove", x);
  await touch("touchEnd");
  expect(await drawn(page, (cy) => cy.pan().x)).toBeGreaterThan(was + 30);
  await context.close();
});

test("the map follows the theme", async ({ page }) => {
  await open(page, ledger);
  const colour = () => drawn(page, (cy) => cy.$("node.blocked").style("color"));
  const was = await colour();
  await page.click("[data-action=theme-toggle]");
  await expect.poll(colour).not.toBe(was);
});

// UAT 4.8, and the portfolio.
test("a roadmap with no Needs column, and every project, still draw", async ({ page }) => {
  await open(page, "/p/example/pantry/map");
  expect(await seen(page, "edge.order")).toBe(1);
  expect(await seen(page, "edge.needs")).toBe(0);
  await open(page, "/map");
  expect(await seen(page, "edge.needs")).toBeGreaterThan(0);
  await page.locator(".map").focus();
  await page.keyboard.press("n");
  await expect(page.locator("#map-panel").getByRole("link", { name: "Open its map" })).toBeVisible();
});

// UAT N.14
test("a circle of needs is drawn and marked", async ({ page }) => {
  const step = (id, state) => ({ id, box: "b", label: id, title: "step", text: "step", state, cycle: true, url: "/", doc: "/" });
  await page.route("**/graph.json", (r) =>
    r.fulfill({
      json: {
        boxes: [{ id: "b", label: "1 Loop", project: "loop", group: "g", done: 0, total: 2 }],
        nodes: [step("1.2", "blocked"), step("1.3", "blocked")],
        criteria: [],
        edges: [{ from: "1.3", to: "1.2", kind: "needs", cycle: true }, { from: "1.2", to: "1.3", kind: "needs", cycle: true }],
      },
    }),
  );
  expect(await open(page, ledger)).toEqual([]);
  expect(await drawn(page, (cy) => cy.$("node.cycle").map((n) => n.data("label")))).toEqual(["1.2 step\nblocked - cycle", "1.3 step\nblocked - cycle"]);
});

test("a map that can't be loaded says so", async ({ page }) => {
  await page.route("**/graph.json", (r) => r.fulfill({ status: 500 }));
  await page.goto(ledger);
  await expect(page.locator(".map")).toContainText("couldn't be drawn");
});
