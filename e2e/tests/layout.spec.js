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
