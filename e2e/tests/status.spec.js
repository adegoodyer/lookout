const { test, expect } = require("@playwright/test");
const { pages } = require("./pages");

// UAT X.7: status is never shown by colour alone - every coloured mark carries a word.
for (const path of pages) {
  test(`words with colours: ${path}`, async ({ page }) => {
    await page.goto(path);
    for (const mark of await page.locator(".pill, .tick, .adr-status, .changed-mark, a.changed, .text-warn, .text-ok").all()) {
      // textContent, not innerText: a mark inside a closed phase is hidden, and hidden text reads as ""
      expect((await mark.textContent()).trim(), await mark.evaluate((e) => e.outerHTML.slice(0, 80))).not.toBe("");
    }
  });
}
