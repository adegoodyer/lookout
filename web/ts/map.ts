// The dependency map: a graph overwatch serves as JSON, laid out by dagre and drawn by Cytoscape.js. This is a script of
// its own because of those two libraries: only a map page loads it (<div class="map" data-graph="...">), and it has a
// budget of its own in cmd/build. What it draws, and the list page, come from internal/graph.

import cytoscape from "./vendor/cytoscape.js";
import { type Box, type Crit, type Edge, type MapGraph, type Plan, type Step, type Unit, crit, gap, isPortfolio, plan, step } from "./maplayout.js";

// Where a step is unfinished, what it still waits for.
const before = (g: MapGraph, id: string, kinds: Edge["kind"][]) => g.edges.filter((e) => e.to === id && kinds.includes(e.kind)).map((e) => e.from);

// ready says which steps could be started now: nothing they need or follow is unfinished. The first of a phase follows
// the phase before it, unless the doc says what it needs.
function ready(g: MapGraph): Step[] {
  const nodes = new Map(g.nodes.map((n) => [n.id, n]));
  const boxes = new Map(g.boxes.map((b) => [b.id, b]));
  return g.nodes.filter((n) => {
    if (n.finished || n.state === "blocked" || boxes.get(n.box)!.other) return false;
    if (n.state === "current") return true;
    const first = before(g, n.id, ["needs", "order"]);
    if (first.length) return first.every((id) => nodes.get(id)?.finished);
    return before(g, n.box, ["order"]).every((id) => boxes.get(id)!.done === boxes.get(id)!.total);
  });
}

// upNext is the ready step that most unfinished work waits on, so an old loose end doesn't come before the real work.
function upNext(g: MapGraph): Step | undefined {
  const nodes = new Map(g.nodes.map((n) => [n.id, n]));
  const waiting = (id: string, seen = new Set<string>()): number => {
    for (const e of g.edges) {
      if (e.from !== id || e.kind === "criterion" || seen.has(e.to) || !nodes.has(e.to) || nodes.get(e.to)!.finished) continue;
      seen.add(e.to);
      waiting(e.to, seen);
    }
    return seen.size;
  };
  const from = ready(g);
  const most = Math.max(...from.map((n) => waiting(n.id)));
  return from.find((n) => waiting(n.id) === most) ?? g.nodes.find((n) => !n.finished) ?? g.nodes[0];
}

// Cytoscape adds a <style> element unless one with this id is there, and the CSP refuses it. The one rule in it, a
// position for the container, is .map's in tailwind.css.
function keepStylesOut(): void {
  const id = "__________cytoscape_stylesheet";
  if (document.getElementById(id)) return;
  const mark = document.createElement("meta");
  mark.id = id;
  document.head.append(mark);
}

const cut = (s: string, n: number) => (s.length > n ? s.slice(0, n - 1).trimEnd() + "…" : s);

function words(n: Step): string {
  return n.state + (n.cycle ? " - cycle" : "") + (n.yours ? " - yours" : "") + (n.count ? ` - ${n.count}` : "");
}

function styles(): cytoscape.StylesheetStyle[] {
  const css = getComputedStyle(document.documentElement);
  const c = (name: string) => css.getPropertyValue(`--c-${name}`).trim();
  const font = css.getPropertyValue("--f-ui").trim();
  const line = (color: string) => ({ "line-color": color, "target-arrow-color": color });
  return [
    { selector: "node", style: { shape: "round-rectangle", width: step.w, height: step.h, label: "data(label)", "font-family": font, "font-size": 13, "text-valign": "center", "text-wrap": "wrap", "line-height": 1.35, color: c("hl"), "background-color": c("surface"), "border-width": 1, "border-color": c("line-firm") } },
    { selector: "node.done", style: { height: step.done, color: c("dim"), "border-color": c("line") } },
    { selector: "node.fold", style: { height: step.fold, color: c("body"), "background-color": c("sunken"), "border-color": c("line-firm") } },
    { selector: "node.current", style: { color: c("acc"), "border-color": c("acc"), "border-width": 2 } },
    { selector: "node.blocked", style: { color: c("warn"), "border-color": c("warn"), "border-width": 2 } },
    { selector: "node.cycle", style: { "border-style": "double", "border-width": 5, "border-color": c("warn"), color: c("warn") } },
    { selector: "node.aside", style: { color: c("dim"), "border-color": c("dim"), "border-style": "dotted" } },
    { selector: "node.box", style: { "text-valign": "top", "text-margin-y": -6, "font-weight": 600, "font-size": 14, "text-wrap": "ellipsis", "text-max-width": "data(room)", color: c("hl"), "background-color": c("sunken"), "border-color": c("line-firm"), padding: `${gap.pad}px` } },
    { selector: "node.crit", style: { width: crit.w, height: crit.h, "font-size": 10, color: c("body"), "background-color": c("surface") } },
    { selector: "edge", style: { width: 1.5, "curve-style": "bezier", "target-arrow-shape": "triangle", "arrow-scale": 0.9, ...line(c("dim")) } },
    { selector: "edge.needs", style: { width: 2, ...line(c("body")) } },
    { selector: "edge.order", style: { "line-style": "dashed" } },
    { selector: "edge.routed", style: { "curve-style": "round-segments", "segment-radii": 6, "segment-weights": "data(weights)", "segment-distances": "data(distances)", "edge-distances": "endpoints", "source-endpoint": "data(out)", "target-endpoint": "data(into)" } },
    { selector: "edge.across", style: { "curve-style": "round-taxi", "taxi-direction": "horizontal", "taxi-turn": "-22px", "taxi-turn-min-distance": 4, "taxi-radius": 6 } },
    { selector: "edge.past", style: { display: "none" } },
    { selector: "edge.criterion", style: { "line-style": "dotted", "target-arrow-shape": "none" } },
    { selector: "edge.cycle", style: { ...line(c("warn")) } },
    { selector: ".off", style: { display: "none" } },
    { selector: ".faded", style: { opacity: 0.3 } },
    { selector: "edge.near", style: { display: "element", width: 3, "z-index": 9, ...line(c("acc")) } },
    { selector: "node:selected", style: { "border-color": c("acc"), "border-style": "solid", "border-width": 4 } },
  ] as cytoscape.StylesheetStyle[];
}

// make is an element with text and children: doc text is only ever text here, never HTML.
function make(tag: string, text = "", ...children: Node[]): HTMLElement {
  const el = document.createElement(tag);
  el.textContent = text;
  el.append(...children);
  return el;
}

function state(text: string): HTMLElement {
  const p = make("p", text);
  p.className = "panel-state";
  return p;
}

function link(text: string, href: string): HTMLElement {
  const a = make("a", text) as HTMLAnchorElement;
  a.href = href;
  return a;
}

const wide = 25; // the letters that fit across a step

const foldLabel = (u: Unit, b: Box) => {
  const many = `${u.steps.length} ${u.steps[0].count ? "phase" : "step"}${u.steps.length === 1 ? "" : "s"} done`;
  if (!u.parent) return `${cut(`✓ ${b.label}`, wide)}\n${many}`;
  if (!u.steps[0].count) return `✓ ${many}`;
  return `✓ ${u.steps[0].label} - ${u.steps[u.steps.length - 1].label}\n${many}`;
};

// elements is the graph as Cytoscape takes it, in place, with what is switched off hidden.
function elements(g: MapGraph, p: Plan, on: { order: boolean; criteria: boolean; finished: boolean }): cytoscape.ElementDefinition[] {
  const nodes = new Map(g.nodes.map((n) => [n.id, n]));
  const boxes = new Map(g.boxes.map((b) => [b.id, b]));
  // a box's title gets the width its steps take up
  const room = (id: string) => {
    const xs = p.units.filter((u) => u.parent === id).map((u) => p.at.get(u.id)!.x);
    return Math.max(...xs) - Math.min(...xs) + step.w;
  };
  const around = g.boxes.filter((b) => p.units.some((u) => u.parent === b.id));
  const crits = g.criteria.filter((c) => p.owner.has(c.id));
  const drawn = new Set([...around.map((b) => b.id), ...p.units.map((u) => u.id), ...crits.map((c) => c.id)]);
  const off = { needs: "", order: on.order ? "" : "off", criterion: on.criteria ? "" : "off" };

  const edges = new Map<string, cytoscape.ElementDefinition>();
  for (const e of g.edges) {
    const [from, to] = [p.home.get(e.from) ?? e.from, p.home.get(e.to) ?? e.to];
    const key = JSON.stringify([from, to, e.kind]);
    if (from === to || !drawn.has(from) || !drawn.has(to) || edges.has(key)) continue;
    const past = !on.finished && nodes.get(e.from)?.finished && nodes.get(e.to)?.finished;
    const way = e.kind === "needs" || (e.kind === "order" && !boxes.has(from)) ? p.route(from, to) : e.kind === "order" ? p.over(from, to) : undefined;
    edges.set(key, { data: { source: from, target: to, weights: way?.weights, distances: way?.distances, out: way?.out, into: way?.into }, classes: [e.kind, e.cycle ? "cycle" : "", past ? "past" : "", way ? "routed" : "", p.columns.has(from) && p.columns.get(from) !== p.columns.get(to) && !way ? "across" : "", off[e.kind]].join(" ") });
  }
  return [
    ...around.map((b) => ({ data: { id: b.id, label: `${cut(b.label, Math.floor((room(b.id) + 2 * gap.pad) / 7.5) - 8)} - ${b.done} / ${b.total}`, room: `${room(b.id) + 2 * gap.pad}px` }, classes: "box", grabbable: false })),
    ...p.units.map((u) => {
      const n = u.steps[0];
      const name = `${n.label} ${n.title}`.trim();
      const parent = u.parent || undefined;
      if (u.fold) return { data: { id: u.id, parent, label: foldLabel(u, boxes.get(n.box)!) }, position: p.at.get(u.id), classes: "fold", grabbable: false };
      return {
        data: { id: u.id, parent, label: n.state === "done" ? cut(`✓ ${name}`, wide) : `${cut(name, wide)}\n${words(n)}` },
        position: p.at.get(u.id),
        classes: [n.state === "set aside" ? "aside" : n.state.replace(" ", ""), n.cycle ? "cycle" : ""].join(" "),
        grabbable: false,
      };
    }),
    ...crits.map((c) => ({
      data: { id: c.id, parent: nodes.get(p.owner.get(c.id)!)!.box, label: (c.done ? "✓ " : "") + c.label },
      position: p.at.get(c.id) ?? { ...p.at.get(p.owner.get(c.id)!)! },
      classes: `crit ${off.criterion}`,
      grabbable: false,
    })),
    ...edges.values(),
  ];
}

// draw shows the graph and returns what puts a newer one in its place.
export function draw(el: HTMLElement, first: MapGraph): (g: MapGraph) => void {
  keepStylesOut();
  const panel = document.getElementById("map-panel");
  const hint = panel?.textContent ?? "";
  const side = document.getElementById("map-side") as HTMLDetailsElement | null;
  const what = side?.querySelector("summary span");
  const left = what?.textContent ?? "";
  const key = document.getElementById("map-key") as HTMLDetailsElement | null;
  const small = window.matchMedia("(max-width: 900px), (max-height: 560px)"); // as in tailwind.css
  // The steps' panel opens for a selection and goes again with it, unless the reader opened it themselves.
  let byHand = false;
  side?.querySelector("summary")?.addEventListener("click", () => (byHand = !side.open));
  // on a small screen the two are sheets in the same place
  for (const [a, b] of [[side, key], [key, side]]) a?.addEventListener("toggle", () => small.matches && a.open && b && (b.open = false));
  let g: MapGraph;
  let boxes: Map<string, Box>;
  let nodes: Map<string, Step>;
  let crits: Map<string, Crit>;
  const read = (now: MapGraph) => {
    g = now;
    boxes = new Map(g.boxes.map((b) => [b.id, b]));
    nodes = new Map(g.nodes.map((n) => [n.id, n]));
    crits = new Map(g.criteria.map((c) => [c.id, c]));
  };
  read(first);
  const on = { order: true, criteria: false, finished: false };
  const opened = new Set<string>(); // the finished boxes unfolded by hand
  let now = plan(first, on, opened);
  const cy = cytoscape({
    container: el,
    elements: elements(first, now, on),
    layout: { name: "preset" },
    style: styles(),
    minZoom: 0.08,
    maxZoom: 2.5,
    boxSelectionEnabled: false,
  });

  // room is the part of the canvas nothing floats over: what is fitted or centred goes there. The key and the panel take
  // their side away on a wide screen and the bottom on a small one.
  const room = () => {
    const top = document.getElementById("map-head")?.offsetHeight ?? 0;
    const taken = small.matches ? 0 : Math.max(...[side, key].map((d) => (d?.open ? d.offsetWidth + 12 : 0)));
    const sheet = [side, key].find((d) => d?.open)?.lastElementChild as HTMLElement | undefined;
    const below = small.matches ? 64 + (sheet?.offsetHeight ?? 0) : 0;
    return { x: 0, y: top + 12, w: cy.width() - taken, h: Math.max(cy.height() - top - 12 - below, 40) };
  };
  const centre = (what: cytoscape.CollectionReturnValue) => {
    const [r, b, z] = [room(), what.boundingBox(), cy.zoom()];
    cy.pan({ x: r.x + r.w / 2 - ((b.x1 + b.x2) / 2) * z, y: r.y + r.h / 2 - ((b.y1 + b.y2) / 2) * z });
  };
  const fitTo = (what: cytoscape.CollectionReturnValue, pad: number) => {
    const [r, b] = [room(), what.boundingBox()];
    cy.zoom(Math.min((r.w - 2 * pad) / b.w, (r.h - 2 * pad) / b.h));
    centre(what);
  };

  // show selects a step, a box or a criterion, unfolding what it is in.
  const show = (id: string) => {
    const box = nodes.get(id)?.box;
    if (box && now.home.get(id) !== id) {
      opened.add(box);
      rebuild();
    }
    cy.elements().unselect();
    const n = cy.getElementById(id);
    n.select();
    const [r, p] = [room(), n.renderedPosition()];
    if (p.x < r.x || p.x > r.x + r.w || p.y < r.y || p.y > r.y + r.h || cy.zoom() < 0.5) {
      cy.zoom(Math.max(cy.zoom(), 0.9));
      centre(n);
    }
  };

  // turn folds or unfolds one box, which stays where it is on the screen.
  const turn = (box: string, open: boolean) => {
    const corner = (id: string) => cy.getElementById(id).renderedBoundingBox({ includeLabels: false });
    const from = [...now.units].find((u) => u.steps[0].box === box && u.fold);
    const was = corner(open && from && !from.parent ? from.id : box);
    if (open) opened.add(box);
    else opened.delete(box);
    rebuild();
    const is = corner(box);
    cy.panBy({ x: was.x1 - is.x1, y: was.y1 - is.y1 });
    cy.elements().unselect();
    cy.getElementById(box).select();
  };

  const name = (n: Step, from: Step) => {
    const other = boxes.get(n.box)!.group !== boxes.get(from.box)!.group;
    return `${other ? boxes.get(n.box)!.project + " " : ""}${n.label} ${n.title}`.trim();
  };
  const list = (title: string, items: HTMLElement[]) => (items.length ? [make("h3", title), make("ul", "", ...items)] : []);

  const button = (text: string, act: () => void) => {
    const b = make("button", text) as HTMLButtonElement;
    b.type = "button";
    b.addEventListener("click", act);
    return b;
  };
  const go = (to: string, text: string, after = "") => make("li", "", button(text, () => show(to)), ...(after ? [make("span", `- ${after}`)] : []));

  // summary is what the panel says when nothing is selected: what can be done next and what can't, and why.
  function summary(): Node[] {
    const portfolio = isPortfolio(g);
    const mine = g.nodes.filter((n) => !n.finished && !boxes.get(n.box)!.other);
    const full = (n: Step) => `${portfolio ? boxes.get(n.box)!.project + " " : ""}${n.label} ${n.title}`.trim();
    const can = ready(g);
    const stuck = mine.filter((n) => n.state === "blocked");
    const why = (n: Step) => {
      const names = before(g, n.id, ["needs"]).map((id) => nodes.get(id)!).filter((o) => !o.finished).map((o) => {
        const b = boxes.get(o.box)!;
        return `${b.group === boxes.get(n.box)!.group ? "" : b.project + " "}${o.label || o.title}`;
      });
      return names.length ? `waits for ${names.join(", ")}` : "";
    };
    const later = mine.length - can.length - stuck.length;
    const what = portfolio ? "phase" : "step";
    const more = make("p", later ? `${later} more ${what}${later === 1 ? " comes" : "s come"} after those.` : "");
    more.className = "panel-state";
    const tip = make("p", hint);
    tip.className = "panel-state";
    return [
      make("h2", mine.length ? "What's left" : "Everything is finished"),
      ...list(portfolio ? "Under way" : "Ready to start", can.map((n) => go(n.id, full(n), n.yours ? "yours" : ""))),
      ...list("Blocked", stuck.map((n) => go(n.id, full(n), [n.yours ? "yours" : "", why(n)].filter(Boolean).join(", ")))),
      ...(later ? [more] : []),
      tip,
    ];
  }

  function describe(id: string): Node[] {
    const c = crits.get(id);
    if (c) {
      const named = g.edges.filter((e) => e.kind === "criterion" && e.from === id).map((e) => nodes.get(e.to)!);
      const links = make("p", "", link("Open the criterion", c.url));
      links.className = "links";
      return [make("h2", `Criterion ${c.label}`), state(c.done ? "met" : "not met yet"), make("p", c.text), ...list("Steps that name it", named.map((n) => go(n.id, `${n.label} ${n.title}`.trim(), n.state))), links];
    }
    const u = now.units.find((u) => u.fold && u.id === id);
    const b = boxes.get(u?.steps[0].box ?? id);
    if (b && !nodes.has(id)) {
      const steps = u?.steps ?? g.nodes.filter((n) => n.box === b.id);
      const what = steps[0]?.count ? "phases" : "steps";
      const can = u ? button(`Show its ${what}`, () => turn(b.id, true)) : opened.has(b.id) && !on.finished ? button(`Fold its finished ${what}`, () => turn(b.id, false)) : undefined;
      const links = make("p", "", ...(can ? [can] : []));
      links.className = "links";
      return [make("h2", b.label), state(`${b.done} of ${b.total} done`), ...(can ? [links] : []), ...list(what, steps.map((n) => go(n.id, `${n.label} ${n.title}`.trim(), words(n))))];
    }
    const n = nodes.get(id)!;
    const ends = (mine: "from" | "to", far: "from" | "to") => g.edges.filter((e) => e.kind === "needs" && e[mine] === id).map((e) => nodes.get(e[far])!).map((o) => go(o.id, name(o, n), o.state));
    const met = g.edges.filter((e) => e.kind === "criterion" && e.to === id).map((e) => crits.get(e.from)!);
    const links = make("p", "", link(n.count ? "Open its map" : "Open the step", n.url), link("Roadmap", n.doc), ...(n.source ? [link("Source", n.source)] : []));
    links.className = "links";
    const said = [...(n.missing ?? []).map((m) => `${m} - no step has this number`), ...(n.notes ?? [])];
    return [
      make("h2", `${n.label} ${n.count ? n.title : ""}`.trim() || "Step"),
      state(`${words(n)} - ${boxes.get(n.box)!.label}`),
      ...(n.count ? [] : [make("p", n.text)]),
      ...list("Needs", [...ends("to", "from"), ...said.map((s) => make("li", s))]),
      ...list("Waiting on it", ends("from", "to")),
      ...list("Criteria", met.map((m) => make("li", m.done ? "✓ " : "", link(m.label, m.url), make("span", m.text)))),
      links,
    ];
  }

  let replacing = false;
  const selected = () => {
    if (replacing) return;
    const picked = cy.$(":selected");
    const id = picked.empty() ? "" : picked.first().id();
    const fresh = id !== (el.dataset.selected ?? "");
    if (side && fresh) side.open = id !== "" || byHand;
    if (what) what.textContent = id ? "Selected" : left;
    cy.elements().removeClass("faded near");
    if (picked.empty()) {
      panel?.replaceChildren(...summary());
      el.dataset.selected = "";
      return;
    }
    el.dataset.selected = id;
    if (!picked.first().hasClass("box")) {
      const edges = picked.connectedEdges().not(".order, .off");
      edges.addClass("near");
      const near = picked.union(edges).union(edges.connectedNodes());
      cy.elements().not(near).not(".box").addClass("faded");
    }
    panel?.replaceChildren(...describe(id));
    const [r, p] = [room(), picked.first().renderedPosition()];
    if (fresh && small.matches && (p.y > r.y + r.h || p.y < r.y)) centre(picked.first()); // out from under the sheet
  };
  cy.on("select unselect", selected);

  cy.on("tap", "node.fold", (e) => {
    const u = now.units.find((u) => u.id === e.target.id());
    if (u) turn(u.steps[0].box, true);
  });
  selected();

  // The first view is the whole map when it can be read at that size, or else what is left and what that waits for.
  const fit = () => fitTo(cy.elements(), 24);
  const least = 0.6;
  fit();
  if (cy.zoom() < least) {
    const left = cy.collection(now.units.filter((u) => u.steps.some((n) => !n.finished)).map((u) => cy.getElementById(u.id)) as never);
    const all = left.union(left.incomers("edge.needs").sources());
    if (isPortfolio(g)) {
      const box = cy.elements().boundingBox();
      const r = room();
      cy.zoom(Math.min(1, Math.max(least, (r.w - 48) / box.w)));
      cy.pan({ x: 24 - box.x1 * cy.zoom(), y: r.y + 24 - box.y1 * cy.zoom() });
    } else {
      fitTo(all, 40);
      if (cy.zoom() < least) {
        cy.zoom(0.8);
        centre(cy.getElementById(now.home.get(upNext(g)?.id ?? "") ?? ""));
      }
    }
  }
  if (cy.zoom() > 1.2) {
    cy.zoom(1.2);
    centre(cy.elements());
  }

  const zoom = (by: number) => cy.zoom({ level: cy.zoom() * by, renderedPosition: { x: cy.width() / 2, y: cy.height() / 2 } });
  const acts: Record<string, (b: HTMLElement) => void> = {
    in: () => zoom(1.25),
    out: () => zoom(0.8),
    fit,
    order: (b) => {
      on.order = press(b);
      cy.$("edge.order").toggleClass("off", !on.order);
    },
    criteria: (b) => {
      on.criteria = press(b);
      rebuild();
    },
    finished: (b) => {
      on.finished = press(b);
      opened.clear();
      rebuild();
      fit();
    },
  };
  function press(b: HTMLElement): boolean {
    const pressed = b.getAttribute("aria-pressed") !== "true";
    b.setAttribute("aria-pressed", String(pressed));
    return pressed;
  }
  document.querySelectorAll<HTMLElement>("[data-map]").forEach((b) => b.addEventListener("click", () => acts[b.dataset.map!]?.(b)));

  const walk = (by: number) => {
    const ids = now.units.map((u) => u.id);
    const i = ids.indexOf(el.dataset.selected ?? "");
    const from = i < 0 ? ids.indexOf(now.home.get(upNext(g)?.id ?? "") ?? "") - by : i;
    show(ids[(from + by + ids.length) % ids.length]);
  };
  const pan = (x: number, y: number) => cy.panBy({ x, y });
  const keys: Record<string, () => void> = {
    ArrowLeft: () => pan(60, 0),
    ArrowRight: () => pan(-60, 0),
    ArrowUp: () => pan(0, 60),
    ArrowDown: () => pan(0, -60),
    "+": () => zoom(1.25),
    "=": () => zoom(1.25),
    "-": () => zoom(0.8),
    "0": fit,
    n: () => walk(1),
    p: () => walk(-1),
    Enter: () => {
      const u = now.units.find((u) => u.fold && u.id === el.dataset.selected);
      if (u) turn(u.steps[0].box, true);
    },
    Escape: () => cy.elements().unselect(),
  };
  el.addEventListener("keydown", (e) => {
    const act = e.ctrlKey || e.metaKey || e.altKey ? undefined : keys[e.key.length === 1 ? e.key.toLowerCase() : e.key];
    if (act) {
      e.preventDefault();
      act();
    }
  });

  // the canvas takes its colours and font from the page, so it follows the theme and Settings
  const restyle = () => cy.style(styles());
  new MutationObserver(restyle).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "data-font"] });
  window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", restyle);
  void document.fonts.ready.then(restyle);
  el.dataset.drawn = String(first.nodes.length);

  // The view and the selection stay as they are: a change shows where the reader is looking.
  function rebuild(): void {
    const was = el.dataset.selected;
    replacing = true;
    now = plan(g, on, opened, was); // was: a step finished while it is selected stays in view
    cy.batch(() => {
      cy.elements().remove();
      cy.add(elements(g, now, on));
      if (was) cy.getElementById(was).select();
    });
    replacing = false;
    selected();
    el.dataset.drawn = String(g.nodes.length);
  }
  return (newer) => {
    read(newer);
    rebuild();
  };
}

async function start(): Promise<void> {
  const el = document.querySelector<HTMLElement>(".map[data-graph]");
  if (!el) return;
  const get = async () => {
    const res = await fetch(el.dataset.graph!);
    if (!res.ok) throw new Error(String(res.status));
    return res.text();
  };
  let shown: string;
  let update: (g: MapGraph) => void;
  try {
    shown = await get();
    // the canvas measures a label once, so the fonts have to be there first
    const font = getComputedStyle(document.documentElement).getPropertyValue("--f-ui").trim();
    await Promise.all(["400", "600"].map((w) => document.fonts.load(`${w} 13px ${font}`))).catch(() => undefined);
    update = draw(el, JSON.parse(shown));
  } catch (e) {
    el.textContent = "The map couldn't be drawn. The list has the same steps and what they need.";
    throw e;
  }

  // live.ts says when the board has changed. One fetch at a time, and one more if it changed meanwhile.
  let busy = false;
  let again = false;
  const refresh = async () => {
    again = true;
    if (busy) return;
    busy = true;
    while (again && el.isConnected) {
      again = false;
      const now = await get().catch(() => shown); // the page's own banner says when overwatch has gone
      if (now !== shown) {
        shown = now;
        update(JSON.parse(now));
      }
    }
    busy = false;
  };
  document.addEventListener("overwatch:board", () => void refresh());
}
void start();
