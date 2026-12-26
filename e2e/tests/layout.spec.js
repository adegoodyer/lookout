const { test, expect } = require("@playwright/test");
const { pages } = require("./pages");

// UAT X.4: every page works at 360 px - nothing scrolls sideways, and every control is at least 44 px to tap.
test.use({ viewport: { width: 360, height: 780 } });

const controls = ".free a, .hush summary, .run-drop, .detail-do .btn, .live-at button, header a, header button, .strip a, .chip, .menu summary, .seg button, .seg a, .map-foot summary, .map-foot button, .filter-row a, .versions a, .tabs a, .phases summary, .pager a, .step-to a, .panel-more a, .next-step, .mine .row-link, .mine summary, .reader-list a, .reader-back, select, form button";

for (const path of pages) {
  test(`360 px: ${path}`, async ({ page }) => {
    await page.goto(path);
    const sideways = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(sideways, "the page scrolls sideways").toBeLessThanOrEqual(0);
    for (const c of await page.locator(controls).all()) {
      if (!(await c.isVisible())) continue;
      const box = await c.boundingBox();
      expect(box.height, `${await c.evaluate((e) => e.outerHTML.slice(0, 80))} is ${box.height}px tall`).toBeGreaterThanOrEqual(44);
    }
  });
}

test("the menu is a rail down the left of a wide window and a bar along the top of a narrow one", async ({ page }) => {
  for (const path of ["/", "/phases/map"]) {
    for (const [width, height] of [[1360, 768], [1360, 620], [920, 620], [820, 768]]) {
      await page.setViewportSize({ width, height });
      await page.goto(path);
      const [rail, main] = [await page.locator(".rail").boundingBox(), await page.locator("#main").boundingBox()];
      if (width > 900) {
        expect([rail.x, rail.y, rail.height], `${path} at ${width}`).toEqual([0, 0, height]);
        expect(Math.abs(main.x - rail.width)).toBeLessThan(1);
        expect(await page.locator(".rail").evaluate((r) => r.scrollHeight - r.clientHeight), "all of it shows").toBeLessThanOrEqual(0);
      } else {
        expect([rail.x, rail.y, rail.width]).toEqual([0, 0, await page.evaluate(() => document.documentElement.clientWidth)]);
        expect(rail.height).toBeLessThan(70);
      }
    }
  }
});

test("the menu stays where it is from page to page, connected or not", async ({ page }) => {
  for (const width of [820, 1360]) {
    await page.setViewportSize({ width, height: 768 });
    const seen = new Set();
    for (const path of ["/", "/projects", "/roadmaps", "/phases", "/phases/map", "/steps", "/worktrees", "/activity", "/settings"]) {
      await page.goto(path, { waitUntil: "commit" });
      const at = async () => seen.add(Math.round((await page.locator(".site-nav a").first().boundingBox()).x));
      await page.evaluate(() => document.fonts.ready);
      await at();
      if (await page.locator("#live").count()) await expect(page.locator("#live")).toHaveAccessibleName("Live updates: live");
      await at();
    }
    expect([...seen], `at ${width}`).toHaveLength(1);
  }
});

test("a doc is centred, and its tables keep dates and numbers on one line", async ({ page }) => {
  for (const [width, height] of [[1600, 900], [360, 780]]) {
    await page.setViewportSize({ width, height });
    for (const doc of ["readme", "spec", "uat", "roadmap"]) {
      await page.goto("/p/example/ledger/doc/" + doc);
      const [box, main] = [await page.locator("article.doc").boundingBox(), await page.locator("#main").boundingBox()];
      expect(Math.abs(box.x - main.x - (main.x + main.width - box.x - box.width)), `${doc} at ${width}`).toBeLessThan(2);
      const split = await page.locator(".prose :is(td, th).short").evaluateAll((all) => all.filter((c) => {
        const r = document.createRange();
        r.selectNodeContents(c);
        return r.getBoundingClientRect().height > 2 * parseFloat(getComputedStyle(c).fontSize);
      }).map((c) => c.textContent));
      expect(split, `${doc} at ${width}`).toEqual([]);
      await expect(page.getByRole("link", { name: "Open on GitHub" }).first()).toBeVisible();
    }
  }
});

test("the icon, the manifest and every icon it names are served", async ({ page, request }) => {
  await page.goto("/");
  const links = await page.locator('link[rel="icon"], link[rel="apple-touch-icon"], link[rel="manifest"]').evaluateAll((all) => all.map((l) => l.href));
  expect(links).toHaveLength(3);
  const manifest = links.find((l) => l.endsWith("manifest.json"));
  const { icons } = await (await request.get(manifest)).json();
  for (const url of [...links, ...icons.map((i) => new URL(i.src, manifest).href)]) expect((await request.get(url)).status(), url).toBe(200);
});

test("the widest table fits beside the menu", async ({ page }) => {
  for (const width of [1100, 1261, 1280, 1341, 1440]) {
    await page.setViewportSize({ width, height: 800 });
    await page.goto("/projects");
    expect(await page.locator(".panel:has(table)").first().evaluate((e) => e.scrollWidth - e.clientWidth), `at ${width}`).toBeLessThanOrEqual(1);
  }
});

test("the two lists below the timeline are equally wide and start level", async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/");
  const tops = await page.locator(".home h2").evaluateAll((all) => all.map((h) => Math.round(h.getBoundingClientRect().top)));
  expect(tops).toHaveLength(2);
  const wide = await page.locator(".home > section").evaluateAll((all) => all.map((h) => Math.round(h.getBoundingClientRect().width)));
  expect(Math.abs(wide[0] - wide[1])).toBeLessThanOrEqual(1);
  expect(Math.max(...tops) - Math.min(...tops)).toBeLessThanOrEqual(1);
  const left = (s) => page.locator(s).first().evaluate((e) => Math.round(e.getBoundingClientRect().left));
  expect(new Set([await left("h1"), await left(".axis > span"), await left(".run-what"), await left(".home h2")]).size).toBe(1);
});

test("Live is at the top right of every page that updates, and left of the hours on the home page, clear of both", async ({ page }) => {
  for (const width of [1440, 820, 360]) {
    await page.setViewportSize({ width, height: 800 });
    for (const path of ["/", "/projects", "/roadmaps", "/phases", "/phases/map", "/p/example/ledger", "/worktrees", "/activity"]) {
      await page.goto(path);
      const live = await page.locator("#live").boundingBox();
      if (path === "/phases/map" && width === 360) continue; // a phone's map has no room for it
      const hours = path === "/" ? await page.locator(".home-h .seg").boundingBox() : { x: width, y: live.y, height: live.height };
      expect(hours.x - live.x - live.width, `${path} at ${width}`).toBeGreaterThanOrEqual(0);
      expect(hours.x - live.x - live.width, `${path} at ${width}`).toBeLessThan(50);
      expect(Math.abs(hours.y + hours.height / 2 - live.y - live.height / 2), `${path} at ${width}: level`).toBeLessThanOrEqual(1);
      expect(live.y).toBeLessThan(width > 900 ? 40 : 180);
      const over = await page.evaluate((b) => [...document.querySelectorAll("#main :is(a, button, summary, h1, input)")].filter((e) => {
        const words = document.createRange();
        words.selectNodeContents(e);
        const r = (e.tagName === "H1" ? words : e).getBoundingClientRect();
        return r.width && r.left < b.x + b.width && r.right > b.x && r.top < b.y + b.height && r.bottom > b.y && e.checkVisibility();
      }).map((e) => e.outerHTML.slice(0, 80)), live);
      expect(over, `${path} at ${width}`).toEqual([]);
    }
  }
});
