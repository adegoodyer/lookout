const { test, expect } = require("@playwright/test");
const { readFileSync } = require("node:fs");
const { join } = require("node:path");
const { pages } = require("./pages");

// UAT 4.10: the libraries behind the map are in a script of their own, which no other page loads.
test("no page but the map loads the map's script", async ({ request }) => {
  for (const path of pages) {
    expect(await (await request.get(path)).text(), path).not.toMatch(/\/static\/dist\/map\./);
  }
});

test("the map's libraries lay out and draw a graph within the CSP", async ({ page }) => {
  const manifest = JSON.parse(readFileSync(join(__dirname, "../../web/static/dist/manifest.json"), "utf8"));
  const refused = [];
  page.on("console", (m) => m.type() === "error" && refused.push(m.text()));
  page.on("pageerror", (e) => refused.push(String(e)));
  await page.route("**/test-graph.json", (route) =>
    route.fulfill({
      json: {
        phases: [{ id: "p1", label: "1 Accounts" }, { id: "p2", label: "2 Reports" }],
        steps: [{ id: "a", label: "1.1 one", phase: "p1" }, { id: "b", label: "1.2 two", phase: "p1" }, { id: "c", label: "2.1 three", phase: "p2" }],
        edges: [{ from: "a", to: "b" }, { from: "b", to: "c" }],
      },
    }),
  );
  await page.goto("/about");
  await page.evaluate((src) => {
    const map = document.createElement("div");
    map.className = "map";
    map.dataset.graph = "/test-graph.json";
    document.querySelector("main").replaceChildren(map);
    const script = document.createElement("script");
    script.src = src;
    document.head.append(script);
  }, `/static/dist/${manifest["map.js"]}`);
  await expect(page.locator(".map[data-drawn='3'] canvas").first()).toBeVisible();
  const inked = await page.locator(".map canvas").evaluateAll(async (all) => {
    await new Promise((done) => setTimeout(done, 300)); // Cytoscape draws on a later frame
    return all.some((c) => c.getContext("2d").getImageData(0, 0, c.width, c.height).data.some((v) => v !== 0));
  });
  expect(inked, "something is drawn").toBe(true);
  expect(refused).toEqual([]);
});
