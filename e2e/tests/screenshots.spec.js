const { test } = require("@playwright/test");

// The README's screenshots, from the example repo - never anyone's real repos. Run with SCREENSHOTS=1 (task
// screenshots); a normal run skips them, so the tests never rewrite docs/images.
test.skip(!process.env.SCREENSHOTS, "set SCREENSHOTS=1 to retake the README's screenshots");
test.use({ viewport: { width: 1360, height: 560 }, deviceScaleFactor: 1 });

for (const scheme of ["light", "dark"]) {
  test(`overview, ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme });
    await page.goto("/");
    await page.screenshot({ path: `../docs/images/overview-${scheme}.png` });
  });
  test(`project, ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme });
    await page.goto("/p/example/ledger");
    await page.screenshot({ path: `../docs/images/project-${scheme}.png` });
  });
  test(`map, ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme });
    await page.setViewportSize({ width: 1360, height: 860 });
    await page.goto("/p/example/ledger/map");
    await page.locator(".map[data-drawn]").focus();
    await page.keyboard.press("n");
    await page.keyboard.press("n");
    await page.waitForTimeout(300); // Cytoscape draws on a later frame
    await page.screenshot({ path: `../docs/images/map-${scheme}.png` });
  });
}
