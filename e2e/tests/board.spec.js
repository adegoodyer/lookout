const { test, expect } = require("@playwright/test");

test("the overview lists every example project with its status", async ({ page }) => {
  await page.goto("/");
  const rows = page.locator("table.board tbody tr");
  await expect(rows).toHaveCount(5);
  await expect(page.locator('a.pname[href="/p/example/ledger"]')).toBeVisible();
  await expect(rows.filter({ hasText: "ledger" }).locator(".pill")).toHaveText("building");
  await expect(rows.filter({ hasText: "pantry" }).locator(".pill")).toHaveText("live");
  await expect(rows.filter({ hasText: "beacon" })).toContainText("draft in feature-search");
  await expect(rows.filter({ hasText: "ledger" })).toContainText("changed in feature-search");
  await expect(rows.filter({ hasText: "ledger" })).toContainText("3 / 5"); // steps done on master
});

test("what the checks found is counted on the overview and listed on the project", async ({ page }) => {
  await page.goto("/");
  const parcel = page.locator("table.board tbody tr").filter({ hasText: "parcel" });
  await expect(parcel.locator('[data-label="Checks"]')).toContainText(/\d+ warnings/);
  await parcel.getByRole("link", { name: "parcel" }).click();
  const panel = page.locator("section").filter({ has: page.getByRole("heading", { name: "To check" }) });
  await expect(panel).toContainText("step 1.2 is on line 9 as well as line 10");
  await expect(panel).toContainText("apps/parcel/docs/03-roadmap.md line 10");
  await expect(page.locator(".items li").filter({ hasText: "late parcels" })).toHaveCount(1); // and both rows still show
  await expect(page.locator(".items li").filter({ hasText: /1\.2\s+the list/ })).toHaveCount(1);
});

test("a worktree's version shows its own progress", async ({ page }) => {
  await page.goto("/p/example/ledger");
  await page.getByRole("link", { name: /feature-search/ }).click();
  await expect(page).toHaveURL(/\?v=feature-search/);
  await expect(page.locator(".panel-h").filter({ hasText: "Roadmap" })).toContainText("4 / 5 steps");
  await expect(page.locator(".tabs")).toContainText("changed");
});

test("a doc shows its diagram for the theme lookout is set to", async ({ page }) => {
  await page.goto("/p/example/ledger/doc/spec");
  const light = page.locator(".themed .theme-light");
  const dark = page.locator(".themed .theme-dark");
  await expect(light).toBeVisible();
  await expect(dark).toBeHidden();
  await page.getByRole("button", { name: "Switch between light and dark" }).click();
  await expect(dark).toBeVisible();
  await expect(light).toBeHidden();
  const res = await page.request.get(await dark.getAttribute("src"));
  expect(res.status()).toBe(200);
});

test("lookout's own 404 page", async ({ page }) => {
  const res = await page.goto("/no-such-page");
  expect(res.status()).toBe(404);
  await expect(page.locator("h1")).toHaveText("Not found");
});

test("a search query in the URL never reaches the log", async ({ page }) => {
  // scripts/e2e.sh searches the log for this text once the tests are done (UAT X.3)
  await page.goto("/?q=secret-search-text");
  await expect(page.locator("h1")).toHaveText("Projects");
});

test("a click anywhere on a project's row opens it, and the row's own links still work", async ({ page }) => {
  await page.goto("/");
  const ledger = page.locator("table.board tbody tr").filter({ hasText: "ledger" });
  await ledger.click(); // the middle of the row, well away from its name
  await expect(page).toHaveURL(/\/p\/example\/ledger$/);
  await page.goBack();
  await ledger.getByRole("link", { name: "changed in feature-search" }).click();
  await expect(page).toHaveURL(/\/p\/example\/ledger\?v=feature-search$/);
});

test("the decisions are one tab, and each leads to the next", async ({ page }) => {
  await page.goto("/p/example/ledger");
  const tabs = page.locator(".tabs");
  await expect(tabs).not.toContainText("ADR");
  await tabs.getByRole("link", { name: /^Decisions/ }).click();
  await expect(page).toHaveURL(/\/ledger\/decisions$/);
  await page.getByRole("link", { name: /^ADR 0001/ }).click();
  await expect(tabs.locator("[aria-current]")).toContainText("Decisions");
  await page.locator('.pager a[rel="next"]').click();
  await expect(page).toHaveURL(/adr-0002$/);
  await expect(page.locator('.pager a[rel="prev"]')).toContainText("ADR 0001");
});
