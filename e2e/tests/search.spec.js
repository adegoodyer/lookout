// Search: the palette from the keyboard, and the same results as a page without JavaScript.
const { test, expect } = require("@playwright/test");
const AxeBuilder = require("@axe-core/playwright").default;

const palette = (page) => page.getByRole("dialog", { name: "Search" });
const options = (page) => palette(page).getByRole("option");
const chosen = (page) => palette(page).locator('[role=option][aria-selected="true"]');

test("Ctrl+K and / open the palette, and / in a text field doesn't", async ({ page }) => {
  await page.goto("/");
  await page.keyboard.press("Control+k");
  await expect(palette(page)).toBeVisible();
  await expect(palette(page).getByRole("combobox")).toBeFocused();
  await page.keyboard.type("a/b");
  await expect(palette(page).getByRole("combobox")).toHaveValue("a/b");
  await page.keyboard.press("Escape");
  await expect(palette(page)).toBeHidden();
  await page.keyboard.press("/");
  await expect(palette(page)).toBeVisible();
  await expect(palette(page).getByRole("combobox")).toHaveValue("a/b");
});

test("Enter opens a step where it is, inside its closed phase", async ({ page }) => {
  await page.goto("/worktrees");
  const step = await firstOf(page, /^Steps/);
  await page.keyboard.press("Control+k");
  await page.keyboard.type(step.query);
  await expect(chosen(page)).toHaveAttribute("href", step.href);
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(new RegExp(step.href.replace(/[.?#]/g, "\\$&") + "$"));
  await expect(page.locator(":target")).toBeInViewport();
  await expect(page.locator(":target")).toContainText(step.text);
});

test("arrows move the choice and wrap round", async ({ page }) => {
  await page.goto("/");
  await page.keyboard.press("Control+k");
  await page.keyboard.type("ledger");
  await expect(options(page).first()).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("ArrowDown");
  await expect(options(page).nth(1)).toHaveAttribute("aria-selected", "true");
  await expect(palette(page).getByRole("combobox")).toHaveAttribute("aria-activedescendant", await options(page).nth(1).getAttribute("id"));
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("ArrowUp");
  await expect(options(page).last()).toHaveAttribute("aria-selected", "true");
  await expect(options(page).last()).toBeInViewport();
});

test("a result on the page already open closes the palette and goes there", async ({ page }) => {
  await page.goto("/");
  const step = await firstOf(page, /^Steps/);
  await page.goto(step.href.split("#")[0]);
  await page.keyboard.press("Control+k");
  await page.keyboard.type(step.query);
  await expect(chosen(page)).toHaveAttribute("href", step.href);
  await page.keyboard.press("Enter");
  await expect(palette(page)).toBeHidden();
  await expect(page.locator(":target")).toBeInViewport();
});

test("nothing found says so", async ({ page }) => {
  await page.goto("/");
  await page.keyboard.press("Control+k");
  await page.keyboard.type("zzzznothing");
  await expect(palette(page).getByRole("status")).toHaveText("Nothing matches.");
});

for (const scheme of ["light", "dark"]) {
  test(`the open palette has no serious accessibility problems (${scheme})`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme });
    await page.goto("/");
    await page.keyboard.press("Control+k");
    await page.keyboard.type("ledger");
    await expect(options(page).first()).toBeVisible();
    const { violations } = await new AxeBuilder({ page }).include("#palette").analyze();
    expect(violations.filter((v) => ["serious", "critical"].includes(v.impact)).map((v) => v.id + ": " + v.nodes[0].html)).toEqual([]);
  });
}

test.describe("without JavaScript", () => {
  test.use({ javaScriptEnabled: false });
  test("the header's search is a page with the same results", async ({ page }) => {
    await page.goto("/");
    await page.getByRole("link", { name: "Search", exact: true }).click();
    await page.getByRole("searchbox").fill("ledger");
    await page.getByRole("button", { name: "Search" }).click();
    await expect(page.getByRole("heading", { name: "Projects" })).toBeVisible();
    expect(await page.locator(".results a").count()).toBeGreaterThan(3);
  });
});

// firstOf is a real result of a kind, from the page, so the tests don't repeat the example repo's words.
async function firstOf(page, kind) {
  const res = await page.request.get("/search?q=ledger");
  expect(res.ok()).toBe(true);
  const p = await page.context().newPage();
  await p.goto("/search?q=ledger");
  const a = p.locator(".results").filter({ has: p.getByRole("heading", { name: kind }) }).locator("a").first();
  const out = { href: await a.getAttribute("href"), text: (await a.locator(".r-text").innerText()).slice(0, 30), id: await a.locator(".item-id").innerText() };
  await p.close();
  out.query = "ledger " + out.text.split(" ").slice(0, 4).join(" ");
  return out;
}
