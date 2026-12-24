// Where everything on the map goes: what is folded away, the places of the rest and the way each arrow takes.

import { Graph, layout } from "./vendor/dagre.js";

export interface Box {
  id: string;
  label: string;
  project: string;
  group: string;
  done: number;
  total: number;
  current?: boolean;
  other?: boolean;
}
export interface Step {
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
export interface Crit {
  id: string;
  label: string;
  text: string;
  done: boolean;
  url: string;
}
export interface Edge {
  from: string;
  to: string;
  kind: "needs" | "order" | "criterion";
  cycle?: boolean;
}
export interface MapGraph {
  boxes: Box[];
  nodes: Step[];
  criteria: Crit[];
  edges: Edge[];
}
export interface Point {
  x: number;
  y: number;
}

// Unit is one thing drawn: a step, or a fold standing for the finished steps in it.
export interface Unit {
  id: string;
  parent: string; // the box around it, or "" for a whole box folded
  steps: Step[];
  fold: boolean;
  w: number;
  h: number;
}
export interface Route {
  out: string; // where on each step it starts and ends, from the middle
  into: string;
  weights: string;
  distances: string;
}
export interface Plan {
  units: Unit[];
  home: Map<string, string>; // the unit or box that stands for each step and box
  at: Map<string, Point>;
  columns: Map<string, number>; // the column each box stands in, or on the portfolio its row
  owner: Map<string, string>; // the step each criterion is drawn under
  route(from: string, to: string): Route | undefined; // undefined: a straight line will do
  over(from: string, to: string): Route | undefined; // the way from box to box when another stands between them
}

export const step = { w: 188, h: 56, done: 34, fold: 48 };
export const crit = { w: 58, h: 22, gap: 6, perRow: 3 };
export const gap = { box: 72, column: 60, pad: 18, stack: 26 };
const stackMost = 6;
const fewDone = 2; // this many finished steps are left as they are in a phase still going

export const isPortfolio = (g: MapGraph) => g.boxes.every((b) => b.id === `project:${b.group}`);

// fold puts a finished box in one unit, and the finished steps of a phase still going in another. On the portfolio it is
// each run of finished phases, so the row keeps its order. What is selected (keep) is never folded away.
function fold(g: MapGraph, all: boolean, opened: Set<string>, keep: string): Unit[] {
  const units: Unit[] = [];
  const one = (n: Step): Unit => ({ id: n.id, parent: n.box, steps: [n], fold: false, w: step.w, h: n.state === "done" ? step.done : step.h });
  const folded = (id: string, parent: string, steps: Step[]): Unit => ({ id, parent, steps, fold: true, w: step.w, h: step.fold });
  const portfolio = isPortfolio(g);
  for (const b of g.boxes) {
    const mine = g.nodes.filter((n) => n.box === b.id);
    if (!mine.length) continue;
    if (all || opened.has(b.id)) units.push(...mine.map(one));
    else if (mine.every((n) => n.finished && n.id !== keep)) units.push(folded(b.id, "", mine));
    else if (!portfolio) {
      const over = mine.filter((n) => n.state === "done" && n.id !== keep);
      const away = new Set(over.length > fewDone ? over : []);
      if (away.size) units.push(folded(`run:${b.id}`, b.id, [...away]));
      units.push(...mine.filter((n) => !away.has(n)).map(one));
    }
    else {
      for (let i = 0; i < mine.length; ) {
        let end = i;
        while (end < mine.length && mine[end].finished && mine[end].id !== keep) end++;
        if (end - i > 1) units.push(folded(`run:${mine[i].id}`, b.id, mine.slice(i, end)));
        else units.push(one(mine[i]));
        i = Math.max(end, i + 1);
      }
    }
  }
  return units;
}

// inOrder is the boxes as they stand: a project's phases as in the doc, each with the steps it needs elsewhere just
// before it, and those waiting on the project at the end. Finished ones come first, clear of the arrows. On the portfolio the finished projects come last.
function inOrder(g: MapGraph, whole: Set<string>): Box[] {
  if (isPortfolio(g)) return [...g.boxes.filter((b) => !whole.has(b.id)), ...g.boxes.filter((b) => whole.has(b.id))];
  const boxOf = new Map(g.nodes.map((n) => [n.id, n.box]));
  const rest = new Set(g.boxes.filter((b) => b.other));
  const out = [...rest].filter((b) => whole.has(b.id));
  for (const b of out) rest.delete(b);
  for (const b of g.boxes.filter((b) => !b.other)) {
    for (const o of rest) {
      if (g.edges.some((e) => e.kind === "needs" && boxOf.get(e.from) === o.id && boxOf.get(e.to) === b.id)) {
        out.push(o);
        rest.delete(o);
      }
    }
    out.push(b);
  }
  return [...out, ...rest];
}

interface Spot {
  col: number; // the column its box stands in, or the row on the portfolio
  box: string;
  top: number; // of its row of steps
  bottom: number;
}

export function plan(g: MapGraph, on: { criteria: boolean; finished: boolean }, opened: Set<string>, keep = ""): Plan {
  const portfolio = isPortfolio(g);
  const units = fold(g, on.finished, opened, keep);
  const home = new Map<string, string>();
  for (const u of units) {
    if (u.fold && !u.parent) home.set(u.id, u.id);
    for (const n of u.steps) home.set(n.id, u.id);
  }

  const under = new Map<string, string[]>();
  const owner = new Map<string, string>();
  for (const e of g.edges) {
    if (e.kind !== "criterion" || owner.has(e.from) || home.get(e.to) !== e.to) continue;
    owner.set(e.from, e.to);
    under.set(e.to, [...(under.get(e.to) ?? []), e.from]);
  }
  const tall = (u: Unit) => u.h + (on.criteria ? Math.ceil((under.get(u.id)?.length ?? 0) / crit.perRow) * (crit.h + crit.gap) : 0);

  const at = new Map<string, Point>();
  const spots = new Map<string, Spot>();
  const columns = new Map<string, number>();
  const middles = new Map<string, Point & { half: number }>(); // of each box, and half its width
  const starts: number[] = []; // where each column starts, or each row on the portfolio
  const whole = new Map(units.filter((u) => u.fold && !u.parent).map((u) => [u.id, u]));
  const inner = new Map<string, Point[]>(); // the way dagre found for an arrow past other steps in its box
  const apart = portfolio ? gap.box : gap.column;
  let edge = 0;
  let col = -1;
  let stacked = 0; // folds stand together, in a column or on the portfolio in rows
  for (const b of inOrder(g, new Set(whole.keys()))) {
    const closed = whole.get(b.id);
    if (closed) {
      if (stacked === 0 || stacked === stackMost) {
        stacked = 0;
        starts[++col] = edge;
        edge += (portfolio ? closed.h : closed.w) + apart;
      }
      columns.set(b.id, col);
      const p = portfolio
        ? { x: closed.w / 2 + stacked * (closed.w + gap.stack), y: starts[col] + closed.h / 2 }
        : { x: starts[col] + closed.w / 2, y: closed.h / 2 + stacked * (closed.h + gap.stack) };
      at.set(b.id, p);
      middles.set(b.id, { ...p, half: closed.w / 2 });
      spots.set(b.id, { col, box: b.id, top: p.y - closed.h / 2, bottom: p.y + closed.h / 2 });
      stacked++;
      continue;
    }
    const mine = units.filter((u) => u.parent === b.id);
    if (!mine.length) continue;
    stacked = 0;
    starts[++col] = edge;
    columns.set(b.id, col);
    const d = new Graph();
    d.setGraph({ rankdir: portfolio ? "LR" : "TB", nodesep: 20, ranksep: portfolio ? 40 : 26 });
    d.setDefaultEdgeLabel(() => ({}));
    const ids = new Set(mine.map((u) => u.id));
    for (const u of mine) d.setNode(u.id, { width: u.w, height: tall(u) });
    for (const e of g.edges) {
      const [from, to] = [home.get(e.from) ?? "", home.get(e.to) ?? ""];
      if (e.kind !== "criterion" && from !== to && ids.has(from) && ids.has(to)) d.setEdge(from, to);
    }
    layout(d);
    const size = d.graph() as unknown as { width: number; height: number };
    middles.set(b.id, { x: edge + size.width / 2, y: size.height / 2, half: size.width / 2 + gap.pad });
    // a row is the steps dagre put level with each other: arrows run between the rows
    const rows = new Map<number, { top: number; bottom: number }>();
    const level = (y: number) => (portfolio ? 0 : Math.round(y));
    for (const u of mine) {
      const p = d.node(u.id);
      const r = rows.get(level(p.y)) ?? { top: Infinity, bottom: -Infinity };
      rows.set(level(p.y), { top: Math.min(r.top, p.y - p.height / 2), bottom: Math.max(r.bottom, p.y + p.height / 2) });
    }
    const off = portfolio ? { x: 0, y: edge } : { x: edge, y: 0 };
    for (const u of mine) {
      const p = d.node(u.id);
      const spot = { x: off.x + p.x, y: off.y + p.y - p.height / 2 + u.h / 2 };
      const r = rows.get(level(p.y))!;
      at.set(u.id, spot);
      spots.set(u.id, { col, box: b.id, top: off.y + r.top, bottom: off.y + r.bottom });
      if (!on.criteria) continue;
      (under.get(u.id) ?? []).forEach((c, i) =>
        at.set(c, {
          x: spot.x + ((i % crit.perRow) - (crit.perRow - 1) / 2) * (crit.w + crit.gap),
          y: spot.y + u.h / 2 + crit.gap + crit.h / 2 + Math.floor(i / crit.perRow) * (crit.h + crit.gap),
        }),
      );
    }
    for (const e of d.edges()) {
      const bends = (d.edge(e) as unknown as { points: Point[] }).points;
      if (bends.length > 3) inner.set(JSON.stringify([e.v, e.w]), bends.slice(1, -1).map((p) => ({ x: off.x + p.x, y: off.y + p.y })));
    }
    edge += (portfolio ? size.height : size.width) + apart;
  }

  // Arrows from one step share a lane and those from different steps get one each, so they don't merge.
  const lanes = new Map<string, Map<string, number>>();
  const lane = (where: string, from: string) => {
    const used = lanes.get(where) ?? new Map<string, number>();
    lanes.set(where, used);
    if (!used.has(from)) used.set(from, used.size);
    return used.get(from)!;
  };
  const height = new Map(units.map((u) => [u.id, u.h]));

  const between = (i: number, from: string) => (starts[i] ?? edge) - apart / 2 + [0, 6, -6, 9, -9][lane(`gap ${i}`, from) % 5];

  function over(from: string, to: string): Route | undefined {
    const [a, z] = [middles.get(from), middles.get(to)];
    const [c1, c2] = [columns.get(from), columns.get(to)];
    if (!a || !z || c1 === undefined || c2 === undefined || c2 - c1 < 2 || portfolio) return undefined;
    const y = -58 - (lane("top", from) % 6) * 7;
    const [x1, x2] = [between(c1 + 1, from), between(c2, from)];
    return bend({ x: a.x + a.half, y: a.y }, { x: z.x - z.half, y: z.y }, [{ x: x1, y: a.y }, { x: x1, y }, { x: x2, y }, { x: x2, y: z.y }], `${a.half}px 0px`, `${-z.half}px 0px`);
  }

  function route(from: string, to: string): Route | undefined {
    const [a, z] = [spots.get(from), spots.get(to)];
    if (!a || !z) return undefined;
    const past = inner.get(JSON.stringify([from, to]));
    // in pixels: a share of the height would count the border, which differs from step to step, and tilt the lines
    const down = [`0px ${height.get(from)! / 2}px`, `0px ${-height.get(to)! / 2}px`] as const;
    if (past) {
      const [p, q] = [at.get(from)!, at.get(to)!];
      if (portfolio) return bend({ x: p.x + step.w / 2, y: p.y }, { x: q.x - step.w / 2, y: q.y }, past, `${step.w / 2}px 0px`, `${-step.w / 2}px 0px`);
      return bend({ x: p.x, y: p.y + height.get(from)! / 2 }, { x: q.x, y: q.y - height.get(to)! / 2 }, past, ...down);
    }
    if (a.box === z.box || a.col === z.col) return undefined;
    const s = { x: at.get(from)!.x, y: at.get(from)!.y + height.get(from)! / 2 };
    const t = { x: at.get(to)!.x, y: at.get(to)!.y - height.get(to)! / 2 };
    const points: Point[] = [];
    if (portfolio) {
      const out = a.bottom + gap.pad + 8;
      const into = z.top - gap.pad + 6;
      if (z.col === a.col + 1) points.push({ x: s.x, y: out }, { x: t.x, y: out });
      else {
        const x = -40 - (lane("side", from) % 6) * 7;
        points.push({ x: s.x, y: out }, { x, y: out }, { x, y: into }, { x: t.x, y: into });
      }
    } else {
      const right = z.col > a.col;
      const [g1, g2] = [right ? a.col + 1 : a.col, right ? z.col : z.col + 1];
      const out = a.bottom + 11;
      const into = z.top - 12;
      points.push({ x: s.x, y: out }, { x: between(g1, from), y: out });
      if (g1 !== g2) {
        const y = -58 - (lane("top", from) % 6) * 7; // over the boxes and their titles
        points.push({ x: between(g1, from), y }, { x: between(g2, from), y });
      }
      points.push({ x: between(g2, from), y: into }, { x: t.x, y: into });
    }
    return bend(s, t, points, ...down);
  }
  return { units, home, at, columns, owner, route, over };
}

// bend is a way through points as Cytoscape takes it: how far along the straight line each is, and how far to the side.
function bend(s: Point, t: Point, points: Point[], out: string, into: string): Route {
  const [dx, dy] = [t.x - s.x, t.y - s.y];
  const long = Math.hypot(dx, dy) || 1;
  const n = (v: number) => v.toFixed(4);
  return {
    out,
    into,
    weights: points.map((p) => n(((p.x - s.x) * dx + (p.y - s.y) * dy) / long ** 2)).join(" "),
    distances: points.map((p) => n(((p.y - s.y) * dx - (p.x - s.x) * dy) / long)).join(" "),
  };
}
