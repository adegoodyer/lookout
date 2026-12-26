const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;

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
  expect(bg).toBe("#10161c");
});

test("the menu collapses to its icons and back, and stays that way from page to page", async ({ page }) => {
  await page.setViewportSize({ width: 1360, height: 620 });
  await page.goto("/");
  const rail = page.locator(".rail");
  const wide = async () => Math.round((await rail.boundingBox()).width);
  const full = await wide();
  await page.getByRole("button", { name: "Collapse the menu" }).click();
  await expect.poll(wide).toBeLessThan(70);
  const back = page.getByRole("button", { name: "Expand the menu" });
  await expect(back).toHaveAttribute("aria-expanded", "false");
  await expect(back).toBeFocused();
  await page.getByRole("link", { name: "Projects", exact: true }).first().click(); // the icons keep their names
  await expect(page).toHaveURL(/\/projects$/);
  expect(await wide()).toBeLessThan(70);
  await expect(page.locator(".site-nav a").first()).toHaveAttribute("title", "Sessions");
  expect(await rail.evaluate((r) => [r.scrollWidth - r.clientWidth, r.scrollHeight - r.clientHeight]), "all of it shows").toEqual([0, 0]);
  const bad = (await new AxeBuilder({ page }).analyze()).violations.filter((v) => ["serious", "critical"].includes(v.impact));
  expect(bad.map((v) => v.id)).toEqual([]);
  await back.click();
  await expect.poll(wide).toBe(full);
  await expect(page.locator(".site-nav a").first()).not.toHaveAttribute("title", /.+/);
});
