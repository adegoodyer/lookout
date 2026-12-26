const { test, expect } = require("@playwright/test");
const { pages } = require("./pages");

// UAT X.4: every page works at 360 px - nothing scrolls sideways, and every control is at least 44 px to tap.
test.use({ viewport: { width: 360, height: 780 } });

const controls = "header a, header button, .strip a, .chip, .menu summary, .seg button, .seg a, .map-foot summary, .map-foot button, .filter-row a, .versions a, .tabs a, .phases summary, .pager a, .step-to a, .panel-more a, .panel-sum, .next-step, .adrs.mine li, form button";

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

test("on a wide window the pages' links are on the right, beside Search", async ({ page }) => {
  for (const path of ["/", "/phases/map"]) {
    for (const width of [820, 1360]) {
      await page.setViewportSize({ width, height: 768 });
      await page.goto(path);
      const [brand, nav, search] = await Promise.all([".brand", ".site-nav", ".search-btn"].map((s) => page.locator(s).boundingBox()));
      expect(nav.x - brand.x - brand.width, `${path} at ${width}`).toBeGreaterThan(search.x - nav.x - nav.width);
      expect(search.x - nav.x - nav.width).toBeLessThan(24);
      expect(Math.abs(nav.y + nav.height / 2 - search.y - search.height / 2)).toBeLessThan(2);
    }
  }
});

test("a doc is centred, and its tables keep dates and numbers on one line", async ({ page }) => {
  for (const [width, height] of [[1600, 900], [360, 780]]) {
    await page.setViewportSize({ width, height });
    for (const doc of ["readme", "spec", "uat", "roadmap"]) {
      await page.goto("/p/example/ledger/doc/" + doc);
      const box = await page.locator("article.doc").boundingBox();
      expect(Math.abs(box.x - (width - box.x - box.width)), `${doc} at ${width}`).toBeLessThan(2);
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
