// The dependency map: a graph lookout serves as JSON, laid out by dagre and drawn by Cytoscape.js. This is a script of
// its own because of those two libraries: only a map page loads it (<div class="map" data-graph="...">), and it has a
// budget of its own in cmd/build. What it draws, and the list under it, come from internal/graph.

import cytoscape from "./vendor/cytoscape.js";
import { Graph, layout } from "./vendor/dagre.js";

interface Box {
  id: string;
  label: string;
  project: string;
  group: string;
  done: number;
  total: number;
  current?: boolean;
  other?: boolean;
}
interface Step {
  id: string;
  box: string;
  label: string;
  title: string;
  text: string;
  state: string;
  cycle?: boolean;
  yours?: boolean;
  finished?: boolean;
  count?: string;
  url: string;
  doc: string;
  source?: string;
  missing?: string[];
  notes?: string[];
}
interface Crit {
  id: string;
  label: string;
  text: string;
  done: boolean;
  url: string;
}
interface Edge {
  from: string;
  to: string;
  kind: "needs" | "order" | "criterion";
  cycle?: boolean;
}
interface MapGraph {
  boxes: Box[];
  nodes: Step[];
  criteria: Crit[];
  edges: Edge[];
}
interface Point {
  x: number;
  y: number;
}

const step = { w: 196, h: 56 };
const crit = { w: 58, h: 22, gap: 6, perRow: 3 };
const gap = { box: 72, pad: 18 };

// owners says which step each criterion is drawn under: the first that names it.
function owners(g: MapGraph): Map<string, string[]> {
  const under = new Map<string, string[]>();
  const placed = new Set<string>();
  for (const e of g.edges) {
    if (e.kind !== "criterion" || placed.has(e.from)) continue;
    placed.add(e.from);
    under.set(e.to, [...(under.get(e.to) ?? []), e.from]);
  }
  return under;
}

// place works out where everything goes. dagre lays out each box by itself, so what a step needs is above it. A
// project's phases then stand side by side in order, with the steps it needs in other projects before them and those
// that wait on it after. On the portfolio each project is a row, its phases left to right.
function place(g: MapGraph, criteria: boolean): Map<string, Point> {
  const at = new Map<string, Point>();
  const boxOf = new Map(g.nodes.map((n) => [n.id, n.box]));
  const portfolio = g.boxes.every((b) => b.id === `project:${b.group}`);
  const under = criteria ? owners(g) : new Map<string, string[]>();
  const rows = (id: string) => Math.ceil((under.get(id)?.length ?? 0) / crit.perRow);
  const needed = new Set(g.edges.filter((e) => e.kind === "needs").map((e) => boxOf.get(e.from)));
  const boxes = portfolio
    ? g.boxes
    : [...g.boxes.filter((b) => b.other && needed.has(b.id)), ...g.boxes.filter((b) => !b.other), ...g.boxes.filter((b) => b.other && !needed.has(b.id))];

  let edge = 0;
  for (const b of boxes) {
    const d = new Graph();
    d.setGraph({ rankdir: portfolio ? "LR" : "TB", nodesep: 20, ranksep: portfolio ? 40 : 26 });
    d.setDefaultEdgeLabel(() => ({}));
    const mine = g.nodes.filter((n) => n.box === b.id);
    if (mine.length === 0) continue;
    for (const n of mine) d.setNode(n.id, { width: step.w, height: step.h + rows(n.id) * (crit.h + crit.gap) });
    for (const e of g.edges) {
      if (e.kind !== "criterion" && e.from !== e.to && boxOf.get(e.from) === b.id && boxOf.get(e.to) === b.id) d.setEdge(e.from, e.to);
    }
    layout(d);
    const size = d.graph() as unknown as { width: number; height: number };
    for (const n of mine) {
      const p = d.node(n.id);
      const top = p.y - p.height / 2;
      const spot = portfolio ? { x: p.x, y: edge + p.y } : { x: edge + p.x, y: top + step.h / 2 };
      at.set(n.id, spot);
      (under.get(n.id) ?? []).forEach((c, i) => {
        at.set(c, {
          x: spot.x + ((i % crit.perRow) - (crit.perRow - 1) / 2) * (crit.w + crit.gap),
          y: spot.y + step.h / 2 + crit.gap + crit.h / 2 + Math.floor(i / crit.perRow) * (crit.h + crit.gap),
        });
      });
    }
    edge += (portfolio ? size.height : size.width) + gap.box;
  }
  return at;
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
    { selector: "node", style: { shape: "round-rectangle", width: step.w, height: step.h, label: "data(label)", "font-family": font, "font-size": 12, "text-valign": "center", "text-wrap": "wrap", "line-height": 1.35, color: c("hl"), "background-color": c("surface"), "border-width": 1, "border-color": c("line-firm") } },
    { selector: "node.done", style: { color: c("ok"), "border-color": c("ok") } },
    { selector: "node.current", style: { color: c("acc"), "border-color": c("acc"), "border-width": 2 } },
    { selector: "node.blocked", style: { color: c("warn"), "border-color": c("warn"), "border-width": 2 } },
    { selector: "node.cycle", style: { "border-style": "double", "border-width": 5, "border-color": c("warn"), color: c("warn") } },
    { selector: "node.aside", style: { color: c("dim"), "border-color": c("dim"), "border-style": "dotted" } },
    { selector: "node.box", style: { "text-valign": "top", "text-margin-y": -6, "font-weight": 600, "font-size": 13, "text-wrap": "ellipsis", "text-max-width": "data(room)", color: c("hl"), "background-color": c("sunken"), "border-color": c("line-firm"), padding: `${gap.pad}px` } },
    { selector: "node.crit", style: { width: crit.w, height: crit.h, "font-size": 10, color: c("body"), "background-color": c("surface") } },
    { selector: "edge", style: { width: 1.5, "curve-style": "bezier", "target-arrow-shape": "triangle", "arrow-scale": 0.9, ...line(c("dim")) } },
    { selector: "edge.needs", style: { width: 2, ...line(c("body")) } },
    { selector: "edge.order", style: { "line-style": "dashed" } },
    { selector: "edge.criterion", style: { "line-style": "dotted", "target-arrow-shape": "none" } },
    { selector: "edge.cycle", style: { ...line(c("warn")) } },
    { selector: ".off", style: { display: "none" } },
    { selector: ".faded", style: { opacity: 0.3 } },
    { selector: "edge.near", style: { width: 3, "z-index": 9, ...line(c("acc")) } },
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

// elements is the graph as Cytoscape takes it, in place, with what is switched off hidden.
function elements(g: MapGraph, on: { order: boolean; criteria: boolean }): cytoscape.ElementDefinition[] {
  const nodes = new Map(g.nodes.map((n) => [n.id, n]));
  const crits = new Set(g.criteria.map((c) => c.id));
  const at = place(g, on.criteria);
  const off = { needs: "", order: on.order ? "" : "off", criterion: on.criteria ? "" : "off" };
  const homes = new Map([...owners(g)].flatMap(([s, all]) => all.map((c) => [c, s] as const)));

  // a box's title gets the width its steps take up
  const room = (id: string) => {
    const xs = g.nodes.filter((n) => n.box === id).map((n) => at.get(n.id)!.x);
    return `${Math.max(...xs) - Math.min(...xs) + step.w}px`;
  };
  const filled = g.boxes.filter((b) => g.nodes.some((n) => n.box === b.id));
  const drawn = new Set([...filled.map((b) => b.id), ...nodes.keys(), ...crits.keys()]);
  return [
    ...filled.map((b) => ({ data: { id: b.id, label: `${b.label} - ${b.done} / ${b.total}`, room: room(b.id) }, classes: "box", grabbable: false })),
    ...g.nodes.map((n) => ({
      data: { id: n.id, parent: n.box, label: cut(`${n.label} ${n.title}`.trim(), 29) + "\n" + words(n) },
      position: at.get(n.id),
      classes: [n.state === "set aside" ? "aside" : n.state.replace(" ", ""), n.cycle ? "cycle" : ""].join(" "),
      grabbable: false,
    })),
    ...g.criteria.map((c) => ({
      data: { id: c.id, parent: nodes.get(homes.get(c.id) ?? "")?.box, label: (c.done ? "✓ " : "") + c.label },
      position: at.get(c.id),
      classes: `crit ${off.criterion}`,
      grabbable: false,
    })),
    ...g.edges
      .filter((e) => drawn.has(e.from) && drawn.has(e.to))
      .map((e) => ({ data: { source: e.from, target: e.to }, classes: [e.kind, e.cycle ? "cycle" : "", off[e.kind]].join(" ") })),
  ];
}

// draw shows the graph and returns what puts a newer one in its place.
export function draw(el: HTMLElement, first: MapGraph): (g: MapGraph) => void {
  keepStylesOut();
  const panel = document.getElementById("map-panel");
  const hint = panel?.innerHTML ?? "";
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
  const on = { order: true, criteria: false };
  const cy = cytoscape({
    container: el,
    elements: elements(first, on),
    layout: { name: "preset" },
    style: styles(),
    minZoom: 0.08,
    maxZoom: 2.5,
    boxSelectionEnabled: false,
  });

  const show = (id: string) => {
    cy.elements().unselect();
    cy.getElementById(id).select();
    const n = cy.getElementById(id);
    const view = cy.extent();
    const p = n.position();
    if (p.x < view.x1 || p.x > view.x2 || p.y < view.y1 || p.y > view.y2 || cy.zoom() < 0.5) {
      cy.zoom(Math.max(cy.zoom(), 0.9));
      cy.center(n);
    }
  };

  const name = (n: Step, from: Step) => {
    const other = boxes.get(n.box)!.group !== boxes.get(from.box)!.group;
    return `${other ? boxes.get(n.box)!.project + " " : ""}${n.label} ${n.title}`.trim();
  };
  const list = (title: string, items: HTMLElement[]) => (items.length ? [make("h3", title), make("ul", "", ...items)] : []);

  function describe(id: string): Node[] {
    const c = crits.get(id);
    const go = (to: string, text: string, after = "") => {
      const b = make("button", text) as HTMLButtonElement;
      b.type = "button";
      b.addEventListener("click", () => show(to));
      return make("li", "", b, ...(after ? [make("span", `- ${after}`)] : []));
    };
    if (c) {
      const named = g.edges.filter((e) => e.kind === "criterion" && e.from === id).map((e) => nodes.get(e.to)!);
      const links = make("p", "", link("Open the criterion", c.url));
      links.className = "links";
      return [make("h2", `Criterion ${c.label}`), state(c.done ? "met" : "not met yet"), make("p", c.text), ...list("Steps that name it", named.map((n) => go(n.id, `${n.label} ${n.title}`.trim(), n.state))), links];
    }
    const b = boxes.get(id);
    if (b) return [make("h2", b.label), state(`${b.done} of ${b.total} done`)];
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
    const on = cy.$(":selected");
    cy.elements().removeClass("faded near");
    if (on.empty()) {
      if (panel) panel.innerHTML = hint; // the page's own, as it was served
      el.dataset.selected = "";
      return;
    }
    const id = on.first().id();
    el.dataset.selected = id;
    if (!on.first().hasClass("box")) {
      const edges = on.connectedEdges().not(".order");
      edges.addClass("near");
      const near = on.union(edges).union(edges.connectedNodes());
      cy.elements().not(near).not(".box").addClass("faded");
    }
    panel?.replaceChildren(...describe(id));
  };
  cy.on("select unselect", selected);

  // The first view is the whole map when it can be read at that size, or else what is next.
  const fit = () => cy.fit(undefined, 24);
  const upNext = () => g.nodes.find((n) => !n.finished && !boxes.get(n.box)!.other);
  const next = upNext();
  fit();
  if (cy.zoom() > 1.2) {
    cy.zoom(1.2);
    cy.center();
  } else if (cy.zoom() < 0.55 && next) {
    cy.zoom(0.8);
    cy.center(cy.getElementById(next.id));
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
      const to = place(g, on.criteria);
      cy.batch(() => {
        to.forEach((p, id) => cy.getElementById(id).position(p));
        cy.$(".crit, edge.criterion").toggleClass("off", !on.criteria);
      });
    },
  };
  function press(b: HTMLElement): boolean {
    const pressed = b.getAttribute("aria-pressed") !== "true";
    b.setAttribute("aria-pressed", String(pressed));
    return pressed;
  }
  document.querySelectorAll<HTMLElement>("[data-map]").forEach((b) => b.addEventListener("click", () => acts[b.dataset.map!]?.(b)));

  const walk = (by: number) => {
    const i = g.nodes.findIndex((n) => n.id === el.dataset.selected);
    const from = i < 0 ? g.nodes.findIndex((n) => n === upNext()) - by : i;
    show(g.nodes[(from + by + g.nodes.length) % g.nodes.length].id);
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
  return (now) => {
    const was = el.dataset.selected;
    replacing = true;
    read(now);
    cy.batch(() => {
      cy.elements().remove();
      cy.add(elements(now, on));
      if (was) cy.getElementById(was).select();
    });
    replacing = false;
    selected();
    el.dataset.drawn = String(now.nodes.length);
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
    update = draw(el, JSON.parse(shown));
  } catch (e) {
    el.textContent = "The map couldn't be drawn. The list below has the same steps and what they need.";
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
      const now = await get().catch(() => shown); // the page's own banner says when lookout has gone
      if (now !== shown) {
        shown = now;
        update(JSON.parse(now));
      }
    }
    busy = false;
  };
  document.addEventListener("lookout:board", () => void refresh());
}
void start();
