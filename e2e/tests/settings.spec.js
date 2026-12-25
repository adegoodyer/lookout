const { test, expect } = require("@playwright/test");

// UAT 1.14: the settings change at once, stay across reloads and are on before first paint.
test("settings apply at once and are kept", async ({ page }) => {
  await page.goto("/settings");
  await page.getByRole("button", { name: "Dark", exact: true }).click();
  await page.getByRole("button", { name: "Larger", exact: true }).click();
  await page.getByRole("button", { name: "Serif", exact: true }).click();
  const html = page.locator("html");
  await expect(html).toHaveAttribute("data-theme", "dark");
  await expect(html).toHaveAttribute("data-text-size", "xl");
  await expect(html).toHaveAttribute("data-font", "serif");
  await page.reload();
  await expect(html).toHaveAttribute("data-theme", "dark");
  await expect(page.getByRole("button", { name: "Dark", exact: true })).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("button", { name: "Reset to defaults", exact: true }).click();
  await expect(html).not.toHaveAttribute("data-theme", /.+/);
});

test("the theme is on before first paint - from the inline script, not the page script", async ({ page }) => {
  await page.goto("/settings");
  await page.evaluate(() => localStorage.setItem("overwatch.settings", JSON.stringify({ theme: "dark" })));
  // with the page script blocked, only the layout's inline script can set the theme
  await page.route(/\/static\/dist\/app\.[^/]+\.js$/, (route) => route.abort());
  await page.goto("/");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  const bg = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--c-page").trim());
  expect(bg).toBe("#262624");
});
