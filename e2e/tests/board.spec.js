const { test, expect } = require("@playwright/test");

test("the overview lists every example project with its status", async ({ page }) => {
  await page.goto("/projects");
  const rows = page.locator("table.projects tbody tr");
  await expect(rows).toHaveCount(6);
  await expect(page.locator('a.pname[href="/p/example/ledger"]')).toBeVisible();
  await expect(rows.filter({ hasText: "ledger" }).locator(".pill")).toHaveText("building");
  await expect(rows.filter({ hasText: "pantry" }).locator(".pill")).toHaveText("live");
  await expect(rows.filter({ hasText: "beacon" })).toContainText("draft in feature-search");
  await expect(rows.filter({ hasText: "ledger" })).toContainText("changed in feature-search");
  await expect(rows.filter({ hasText: "ledger" })).toContainText("3 / 5"); // steps done on master
});

test("what the checks found is counted on the overview and listed on the project", async ({ page }) => {
  await page.goto("/projects");
  const parcel = page.locator("table.projects tbody tr").filter({ hasText: "parcel" });
  await expect(parcel.locator('[data-label="Checks"]')).toContainText(/\d+ warnings/);
  await parcel.getByRole("link", { name: "parcel", exact: true }).click();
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

test("a doc shows its diagram for the theme overwatch is set to", async ({ page }) => {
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

test("overwatch's own 404 page", async ({ page }) => {
  const res = await page.goto("/no-such-page");
  expect(res.status()).toBe(404);
  await expect(page.locator("h1")).toHaveText("Not found");
});

test("a search query in the URL never reaches the log", async ({ page }) => {
  // scripts/e2e.sh searches the log for this text once the tests are done (UAT X.3)
  await page.goto("/projects?q=secret-search-text");
  await expect(page.locator("h1")).toHaveText("Projects");
});

test("a click anywhere on a project's row opens it, and the row's own links still work", async ({ page }) => {
  await page.goto("/projects");
  const ledger = page.locator("table.projects tbody tr").filter({ hasText: "ledger" });
  await ledger.click({ position: { x: 20, y: 5 } }); // a corner of the row, not on any of its words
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

test("the filters are behind a button, and one that is on can be removed without opening it", async ({ page }) => {
  await page.goto("/projects");
  const rows = page.locator("table.projects tbody tr");
  const live = page.locator(".filters").getByRole("link", { name: /^live/ });
  await expect(live).toBeHidden();
  await page.locator(".menu summary").click();
  await expect(live).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(live).toBeHidden();
  await page.locator(".menu summary").click();
  await live.click();
  await expect(page).toHaveURL(/\?status=live$/);
  await expect(rows).toHaveCount(2);
  await page.getByRole("link", { name: /status: live/ }).click();
  await expect(rows).toHaveCount(6);
});

test("a heading sorts, says which way and turns round", async ({ page }) => {
  await page.goto("/projects");
  const heading = (name) => page.locator("table.projects").getByRole("columnheader", { name });
  const names = () => page.locator("table.projects a.pname").allInnerTexts();
  await expect(heading("Project")).toHaveAttribute("aria-sort", "ascending");
  expect(await names()).toEqual(["beacon", "ledger", "pantry", "parcel", "porch", "tally"]);
  await heading("Steps").getByRole("link").click();
  await expect(heading("Steps")).toHaveAttribute("aria-sort", "descending");
  await expect(heading("Steps")).toContainText("↓");
  expect(await names()).toEqual(["pantry", "parcel", "ledger", "porch", "beacon", "tally"]); // no roadmap comes last
  await heading("Steps").getByRole("link").click();
  await expect(heading("Steps")).toHaveAttribute("aria-sort", "ascending");
  expect(await names()).toEqual(["porch", "ledger", "parcel", "pantry", "beacon", "tally"]);
});

test("a row shows the project's next step, which opens there", async ({ page }) => {
  await page.goto("/projects");
  const next = page.locator("table.projects tbody tr").filter({ hasText: "ledger" }).locator(".next-step");
  await expect(next).toContainText("1.2 CSV import");
  await next.click();
  await expect(page).toHaveURL(/\/ledger#step-1\.2$/);
  await expect(page.locator(":target")).toContainText("CSV import");
});

test("a project without a roadmap or acceptance tests is in a table of its own", async ({ page }) => {
  await page.goto("/projects");
  const rows = page.locator("table.others tbody tr");
  await expect(rows).toHaveCount(1);
  await expect(rows).toContainText("shared");
  await page.goto("/projects?sort=-decisions");
  await expect(page.locator("table.others th[aria-sort]")).toHaveText(/Decisions/);
  await page.goto("/projects?status=live");
  await expect(rows).toHaveCount(0);
});

test("the strip leads to the projects with warnings", async ({ page }) => {
  await page.goto("/projects");
  const strip = page.getByRole("list", { name: "At a glance" });
  await strip.getByRole("link", { name: /warnings? in/ }).click();
  await expect(page).toHaveURL(/\?checks=warnings$/);
  await expect(page.locator("a.pname").filter({ hasText: "parcel" })).toBeVisible();
  const [, projects] = (await strip.textContent()).match(/in (\d+) projects?/);
  expect(Number(projects)).toBeLessThan(6); // so the filter has something to leave out
  await expect(page.locator("a.pname")).toHaveCount(Number(projects));
  await page.locator("table.projects th").filter({ hasText: "Steps" }).getByRole("link").click();
  await expect(page).toHaveURL(/checks=warnings&sort=-steps/);
  await page.getByRole("link", { name: /with warnings/ }).click();
  await expect(page).toHaveURL(/\?sort=-steps$/);
});

test("on a wide screen nothing runs into the arrow or wraps", async ({ page }) => {
  for (const width of [1245, 1960]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto("/projects");
    const bad = await page.evaluate(() => {
      const out = [];
      for (const td of document.querySelectorAll("table.board.cards tr.row-link > :last-child, table.board.cards .pie .count")) {
        const box = td.closest("td").getBoundingClientRect();
        const text = document.createRange();
        text.selectNodeContents(td);
        const room = td.matches(".count") ? 0 : 28;
        if (text.getBoundingClientRect().right > box.right - room + 1) out.push(td.textContent.trim());
      }
      return out;
    });
    expect(bad, `at ${width}px`).toEqual([]);
  }
});

test("your steps are in one list, those a project waits on first", async ({ page }) => {
  await page.goto("/yours"); // where it was up to v0.6
  await expect(page).toHaveURL(/:\d+\/$/);
  await page.locator(".site-nav").getByRole("link", { name: "Projects" }).click();
  await page.locator(".brand").click();
  await expect(page.locator("h1")).toHaveText("Next steps");
  await expect(page.locator(".site-nav")).toHaveText(/^\s*Projects\s*Phases\s*Worktrees\s*Activity\s*$/);
  await expect(page.getByRole("heading", { name: "Recent changes" })).toBeVisible();
  const part = (name) => page.locator("section").filter({ has: page.getByRole("heading", { name }) });
  await expect(part("Waiting on you now").locator("li")).toHaveCount(1);
  await expect(part("Waiting on you now")).toContainText("late parcels");
  await expect(part("Later in the current phase")).toContainText("a second bank's format");
  await part("Waiting on you now").getByRole("link").click();
  await expect(page).toHaveURL(/\/p\/example\/parcel#/);
});
