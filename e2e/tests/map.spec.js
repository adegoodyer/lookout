const { test, expect } = require("@playwright/test");
const { pages } = require("./pages");

const ledger = "/p/example/ledger/phases/map";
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
  expect(labels.some((l) => l.startsWith("✓ rollouts"))).toBe(true); // the project another need is in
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
  expect(await seen(page, ".crit")).toBe(3); // the finished phase's are folded away with it
  await page.click("[data-map=finished]");
  expect(await seen(page, ".crit")).toBe(5);
  const joined = await drawn(page, (cy) => cy.$(".crit").filter((n) => n.data("label").endsWith("1.2")).connectedEdges().targets().map((n) => n.data("label").slice(0, 3)));
  expect(joined.sort()).toEqual(["1.2", "1.3"]);
});

// UAT 4.12: what is finished is out of the way until asked for.
test("a finished phase is folded until it is clicked", async ({ page }) => {
  await open(page, ledger);
  const labels = () => drawn(page, (cy) => cy.nodes().map((n) => n.data("label")));
  const click = async (start) => {
    const at = await drawn(page, (cy, s) => cy.nodes().filter((n) => (n.data("label") || "").startsWith(s)).renderedPosition(), start);
    await page.locator(".map").click({ position: at });
  };
  const fold = "✓ 0 Skeleton\n2 steps done";
  expect(await labels()).toContain(fold);
  expect((await labels()).some((l) => l.startsWith("✓ 0.1"))).toBe(false);
  await click("✓ 0 Skeleton");
  await expect.poll(labels).toContain("✓ 0.1 repo and CI");
  expect(await labels()).not.toContain(fold);
  await page.locator("#map-panel").getByRole("button", { name: "Fold its finished steps" }).click();
  await expect.poll(labels).toContain(fold);
  await page.locator(".map").focus();
  await page.keyboard.press("Enter");
  await expect.poll(labels).toContain("✓ 0.1 repo and CI");
  await page.click("[data-map=finished]");
  await page.click("[data-map=finished]");
  await expect.poll(labels).toContain(fold);
});

// UAT 4.13
test("with nothing selected the panel lists what can start and what is blocked, by what", async ({ page }) => {
  await open(page, ledger);
  const panel = page.locator("#map-panel");
  await expect(panel).toBeHidden(); // out of the way until it is asked for
  await page.locator("#map-side summary").click();
  const under = (title) => panel.locator("h3", { hasText: title }).locator("+ ul");
  await expect(under("Ready to start").locator("li")).toHaveText([/^1\.2 /]);
  await expect(under("Blocked").locator("li")).toHaveText([/^1\.3 .*yours, waits for 1\.2$/]);
  await under("Blocked").getByRole("button").click();
  await expect(panel.locator("h2")).toHaveText("1.3");
});

// UAT 4.14
test("an arrow between finished steps shows only when one is selected", async ({ page }) => {
  await open(page, ledger);
  const past = () => seen(page, "edge.needs.past");
  expect(await past()).toBe(0);
  await page.locator(".map").focus();
  await page.keyboard.press("n");
  await page.keyboard.press("p"); // 1.1, which needs 0.2
  await expect.poll(past).toBe(1);
  await page.keyboard.press("Escape");
  await expect.poll(past).toBe(0);
  const all = await seen(page, "edge.needs");
  await page.click("[data-map=finished]");
  expect(await seen(page, "edge.needs")).toBeGreaterThan(all);
});

for (const path of [ledger, "/p/example/wallboard/phases/map", "/p/example/rollouts/phases/map", "/phases/map"]) {
  test(`no arrow runs behind a step it doesn't join: ${path}`, async ({ page }) => {
    await open(page, path);
    const check = (cy) => {
      const bad = [];
      const steps = cy.nodes(":childless");
      cy.edges().filter((e) => e.visible()).forEach((e) => {
        const line = [e.sourceEndpoint(), ...(e.segmentPoints() || []), e.targetEndpoint()];
        steps.not(e.connectedNodes()).not(e.connectedNodes().children()).forEach((n) => {
          const b = n.boundingBox({ includeLabels: false, includeEdges: false });
          for (let i = 1; i < line.length; i++) {
            for (let k = 0; k <= 200; k++) {
              const x = line[i - 1].x + ((line[i].x - line[i - 1].x) * k) / 200;
              const y = line[i - 1].y + ((line[i].y - line[i - 1].y) * k) / 200;
              if (x > b.x1 && x < b.x2 && y > b.y1 && y < b.y2) return void bad.push(`${e.source().data("label")} > ${n.data("label")}`);
            }
          }
        });
      });
      return [cy.$("edge.routed").length, bad];
    };
    const [some, behind] = await drawn(page, check);
    expect(some, "there are some to check").toBeGreaterThan(0);
    expect(behind).toEqual([]);
    const tilted = await drawn(page, (cy) => cy.$("edge.routed").filter((e) => e.visible() && !e.source().parent().same(e.target().parent())).map((e) => e.segmentPoints()).filter((l) => l.some((p, i) => i && Math.min(Math.abs(p.x - l[i - 1].x), Math.abs(p.y - l[i - 1].y)) > 0.1)).length);
    expect(tilted, "arrows between boxes are level or upright").toBe(0);
    await page.click("[data-map=finished]");
    expect((await drawn(page, check))[1]).toEqual([]);
  });
}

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
  await expect(panel).toContainText("export a month of billing");
  await expect(panel).toContainText("rollouts 1.1");
  await expect(panel.getByRole("link", { name: "Roadmap" })).toHaveAttribute("href", "/p/example/ledger/doc/roadmap");
  await panel.getByRole("button", { name: /^1\.2/ }).click();
  await expect(panel.locator("h2")).toHaveText("1.2");
  await expect(panel).toContainText("Waiting on it");

  await page.locator(".map").focus();
  await page.keyboard.press("Escape");
  await expect(panel).toBeHidden();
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
  await page.mouse.move(box.x + 8, box.y + 200);
  await page.mouse.down();
  await page.mouse.move(box.x + 88, box.y + 200, { steps: 4 });
  await page.mouse.up();
  expect(await x()).toBeGreaterThan(was + 40);
});

test("a finger moves the map", async ({ browser, baseURL }) => {
  const context = await browser.newContext({ baseURL, hasTouch: true, isMobile: true, viewport: { width: 360, height: 780 } });
  const page = await context.newPage();
  await open(page, ledger);
  const box = await page.locator(".map").boundingBox();
  const was = await drawn(page, (cy) => cy.pan().x);
  const cdp = await context.newCDPSession(page);
  const touch = (type, x) => cdp.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x: box.x + x, y: box.y + 200 }] });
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
  await open(page, "/p/example/certs/phases/map");
  await expect(page.locator("#map-panel")).toContainText("Everything is finished");
  await page.click("[data-map=finished]");
  expect(await seen(page, "edge.order")).toBe(1);
  expect(await seen(page, "edge.needs")).toBe(0);
  await open(page, "/phases/map");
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

// UAT 4.15: the map has the whole window under the header, and what floats over it stays inside it and apart.
for (const [width, height] of [[1360, 768], [1920, 1080], [820, 1180], [360, 780], [780, 360]]) {
  test(`the map fills the window at ${width} x ${height}`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await open(page, ledger);
    const box = (s) => page.locator(s).boundingBox();
    const [map, header] = [await box(".map"), await box("header")];
    if (width > 900) {
      expect([map.y, map.x, map.width]).toEqual([0, header.width, width - header.width]);
    } else {
      expect([map.x, map.width]).toEqual([0, width]);
      expect(Math.abs(map.y - header.y - header.height)).toBeLessThan(1);
    }
    expect(Math.abs(map.y + map.height - height)).toBeLessThan(1);
    expect(await page.evaluate(() => document.documentElement.scrollHeight - innerHeight)).toBeLessThanOrEqual(0);
    const small = width <= 900 || height <= 560;
    const key = page.locator(".map-key-in");
    await expect(key).toBeVisible({ visible: !small });
    const shut = await page.locator("#map-key summary").boundingBox();
    expect(shut.x + shut.width, "the key is on the right").toBeGreaterThan(width - 20);
    if (small) await page.locator("#map-key summary").click();
    await expect(key).toBeVisible();
    const inside = async (s) => {
      const b = await box(s);
      expect(b.x, s).toBeGreaterThanOrEqual(0);
      expect(b.y, s).toBeGreaterThanOrEqual(map.y);
      expect(b.x + b.width, s).toBeLessThanOrEqual(width);
      expect(b.y + b.height, s).toBeLessThanOrEqual(height);
      return b;
    };
    await inside(".map-key-in");
    await page.locator("#map-side summary").click();
    await expect(page.locator("#map-panel")).toBeVisible();
    const side = await inside("#map-panel");
    if (small) await expect(key).toBeHidden(); // they open in the same place
    else expect(side.y + side.height).toBeLessThanOrEqual((await inside("#map-key")).y);
  });
}

test("fitting the map leaves nothing behind the key", async ({ page }) => {
  await open(page, ledger);
  await page.click("[data-map=fit]");
  const key = await page.locator("#map-key").boundingBox();
  const map = await page.locator(".map").boundingBox();
  const right = await drawn(page, (cy) => cy.elements().renderedBoundingBox().x2);
  expect(map.x + right).toBeLessThanOrEqual(key.x);
});

test("the map and the list are pages of their own, and each leads to the other in the same version", async ({ page }) => {
  await page.goto(ledger + "?v=feature-search");
  await page.locator(".map-head").getByRole("link", { name: "List" }).click();
  await expect(page).toHaveURL(/\/ledger\/phases\?v=feature-search$/);
  await expect(page.locator(".map-list li").filter({ hasText: "CSV import" })).toHaveCount(1);
  await expect(page.locator(".map")).toHaveCount(0);
  await page.getByRole("link", { name: "Map", exact: true }).and(page.locator(".seg a")).click();
  await expect(page).toHaveURL(/\/ledger\/phases\/map\?v=feature-search$/);
  await page.locator(".map-versions summary").click();
  await page.getByRole("link", { name: "main checkout" }).click();
  await expect(page).toHaveURL(/\/ledger\/phases\/map$/);
});

test("Phases opens on the list, for every project and for one", async ({ page }) => {
  await page.goto("/");
  await page.locator(".site-nav").getByRole("link", { name: "Phases" }).click();
  await expect(page).toHaveURL(/:\d+\/phases$/);
  await expect(page.locator(".flow:visible")).toHaveCount(0);
  await expect(page.locator(".site-nav [aria-current]")).toHaveText("Phases");
  await page.goto("/p/example/ledger");
  await page.locator(".tabs").getByRole("link", { name: "Phases" }).click();
  await expect(page).toHaveURL(/\/ledger\/phases$/);
  await expect(page.locator(".seg [aria-current]")).toHaveText("List");
});

test("each project on Phases switches between a list and a small map, and stays as it was left", async ({ page }) => {
  await page.goto("/phases");
  const part = (name) => page.locator("[data-phases]").filter({ has: page.getByRole("heading", { name }) });
  await part("wallboard").getByRole("button", { name: "Map" }).click();
  await expect(part("wallboard").locator(".flow")).toBeVisible();
  await expect(part("wallboard").locator(".map-list")).toBeHidden();
  await expect(part("ledger").locator(".map-list")).toBeVisible();
  for (const width of [1400, 390]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `at ${width}px`).toBe(true);
  }
  await page.reload();
  await expect(part("wallboard").locator(".flow li")).toHaveCount(4);
  await expect(part("wallboard").locator(".flow")).toBeVisible();
  await part("wallboard").getByRole("button", { name: "List" }).click();
  await expect(part("wallboard").locator(".map-list")).toBeVisible();
  await page.getByRole("link", { name: "All projects on one map" }).click();
  await expect(page).toHaveURL(/\/phases\/map$/);
});

test("on a phone a tapped step stays in sight above its sheet", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 780 });
  await open(page, ledger);
  await page.locator(".map").focus();
  await page.keyboard.press("n");
  const sheet = await page.locator("#map-panel").boundingBox();
  const map = await page.locator(".map").boundingBox();
  const y = await drawn(page, (cy) => cy.$("node:selected").renderedPosition().y);
  expect(map.y + y).toBeLessThan(sheet.y);
});
