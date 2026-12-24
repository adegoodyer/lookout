// The dependency map: a graph lookout serves as JSON, laid out by dagre and drawn by Cytoscape.js. This is a script of
// its own because of those two libraries: only a map page loads it (<div class="map" data-graph="...">), and it has a
// budget of its own in cmd/build.

import cytoscape from "./vendor/cytoscape.js";
import { Graph, layout } from "./vendor/dagre.js";

interface MapNode {
  id: string;
  label: string;
  phase?: string; // the id of the phase whose box it is in
}
interface MapEdge {
  from: string;
  to: string;
}
interface MapGraph {
  phases: MapNode[];
  steps: MapNode[];
  edges: MapEdge[];
}

const stepWidth = 180;
const stepHeight = 44;

// place asks dagre where each step goes, left to right, with a phase's steps kept together.
function place(g: MapGraph): Map<string, { x: number; y: number }> {
  const d = new Graph({ compound: true, multigraph: true });
  d.setGraph({ rankdir: "LR", nodesep: 16, ranksep: 56 });
  d.setDefaultEdgeLabel(() => ({}));
  for (const p of g.phases) d.setNode(p.id, {});
  for (const s of g.steps) {
    d.setNode(s.id, { width: stepWidth, height: stepHeight });
    if (s.phase) d.setParent(s.id, s.phase);
  }
  g.edges.forEach((e, i) => d.setEdge(e.from, e.to, {}, String(i)));
  layout(d);
  return new Map(g.steps.map((s) => [s.id, { x: d.node(s.id).x, y: d.node(s.id).y }]));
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

export function draw(el: HTMLElement, g: MapGraph): void {
  keepStylesOut();
  const at = place(g);
  const colour = (name: string) => getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  cytoscape({
    container: el,
    elements: [
      ...g.phases.map((p) => ({ data: { id: p.id, label: p.label } })),
      ...g.steps.map((s) => ({ data: { id: s.id, label: s.label, parent: s.phase }, position: at.get(s.id) })),
      ...g.edges.map((e) => ({ data: { source: e.from, target: e.to } })),
    ],
    layout: { name: "preset" },
    style: [
      { selector: "node", style: { shape: "round-rectangle", width: stepWidth, height: stepHeight, label: "data(label)", "font-size": 12, "text-valign": "center", "text-wrap": "ellipsis", "text-max-width": `${stepWidth - 16}px`, color: colour("--c-hl"), "background-color": colour("--c-surface"), "border-width": 1, "border-color": colour("--c-line-firm") } },
      { selector: ":parent", style: { "text-valign": "top", "background-color": colour("--c-sunken"), padding: 16 } },
      { selector: "edge", style: { width: 1.5, "curve-style": "bezier", "line-color": colour("--c-dim"), "target-arrow-color": colour("--c-dim"), "target-arrow-shape": "triangle" } },
    ],
  });
  el.dataset.drawn = String(g.steps.length);
}

async function start(): Promise<void> {
  const el = document.querySelector<HTMLElement>(".map[data-graph]");
  if (!el) return;
  const res = await fetch(el.dataset.graph!);
  if (res.ok) draw(el, await res.json());
}
void start();
