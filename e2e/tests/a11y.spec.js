const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;
const { pages } = require("./pages");

// UAT X.5: axe-core finds no serious or critical violation on any page, in either theme.
for (const scheme of ["light", "dark"]) {
  for (const path of pages) {
    test(`axe, ${scheme}: ${path}`, async ({ page }) => {
      await page.emulateMedia({ colorScheme: scheme });
      await page.goto(path);
      // open every phase, so what they hide is checked too
      for (const d of await page.locator("details").all()) await d.evaluate((e) => (e.open = true));
      const results = await new AxeBuilder({ page }).analyze();
      const bad = results.violations.filter((v) => v.impact === "serious" || v.impact === "critical");
      expect(bad.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).slice(0, 5).join(", ")}`)).toEqual([]);
    });
  }
}
