// The home page's movement: the bars grow as time passes, and what a refresh changed glides to its new place in place of
// jumping there. Choosing a session, answering one and dismissing one happen without leaving the page. Without this
// script they are plain links and forms.

import htmx from "./vendor/htmx.js";

const EVERY = 5; // seconds between two moves of the bars, which the stylesheet spreads over the time between
const calm = window.matchMedia("(prefers-reduced-motion: reduce)");
const lanes = () => document.querySelector<HTMLElement>("#main .lanes");

// The times along the top and the bars, as they are now.
export function drawLanes(): void {
  const at = lanes();
  if (!at) return;
  const now = Date.now() / 1000;
  const length = Number(at.dataset.hours) * 3600;
  at.querySelectorAll<HTMLElement>("time[data-ago]").forEach((t) => {
    t.textContent = new Date((now - Number(t.dataset.ago) * 60) * 1000).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
  });
  const x = (s: number) => Math.min(1000, Math.max(0, ((s - now + length) / length) * 1000));
  at.querySelectorAll<SVGRectElement>("rect[data-from]").forEach((b) => {
    const from = x(Number(b.dataset.from));
    b.setAttribute("x", from.toFixed(2));
    b.setAttribute("width", (x(b.dataset.to ? Number(b.dataset.to) : now) - from).toFixed(2));
  });
}
window.setInterval(() => {
  if (document.hidden || !lanes()) return;
  lanes()!.classList.add("glide");
  drawLanes();
}, EVERY * 1000);
document.addEventListener("visibilitychange", () => {
  lanes()?.classList.remove("glide");
  if (!document.hidden) drawLanes();
});

// What moves by itself isn't a change to the page: two pages are compared without it.
export const still = (html: string) => html.replace(/ (x|width)="[\d.]+"/g, "").replace(/(<(?:time data-ago="\d+"|span class="sr-only" data-told)>)[^<]*/g, "$1");

type Was = { top: number; left: number };
let was = new Map<string, Was>();
let bars = new Map<string, [string, string]>();
let cards = new Map<string, HTMLElement>(); // a copy of each card, to see off those that go
let widths = new Map<string, number>();
let scrolled = 0;
let busy = false; // there was a page to compare with

// Cards the reader has put aside, by the prompts they had. A new prompt brings its card back, and so does its line.
const ASIDE = "overwatch.aside";
function aside(change?: (all: Set<string>) => void): Set<string> {
  let all = new Set<string>();
  try {
    all = new Set(JSON.parse(sessionStorage.getItem(ASIDE) ?? "[]") as string[]);
    if (change) {
      change(all);
      sessionStorage.setItem(ASIDE, JSON.stringify([...all].slice(-200)));
    }
  } catch {
    // no storage: a card put aside is back with the next refresh
  }
  return all;
}
const cardsNow = () => [...document.querySelectorAll<HTMLElement>("#main .card")];
const asks = (c: HTMLElement) => (c.dataset.prompts ?? "").split(" ").filter(Boolean);
function putAside(): void {
  const all = aside();
  cardsNow().forEach((c) => (c.hidden = c.dataset.chosen === undefined && asks(c).every((p) => all.has(p))));
}
export function drawHome(): void {
  putAside();
  drawLanes();
}

function movers(): Map<string, HTMLElement> {
  const out = new Map<string, HTMLElement>();
  document.querySelectorAll<HTMLElement>("#main [data-move]").forEach((e) => {
    const key = e.dataset.move || (e.textContent ?? "").replace(/\s+/g, " ") + e.querySelector("time")?.getAttribute("datetime");
    if (!out.has(key)) out.set(key, e);
  });
  return out;
}
function barsNow(): Map<string, SVGRectElement> {
  const out = new Map<string, SVGRectElement>();
  document.querySelectorAll<HTMLElement>("#main .run").forEach((r) =>
    r.querySelectorAll<SVGRectElement>("rect[data-from]").forEach((b) => out.set(`${r.dataset.move} ${b.dataset.from}`, b)),
  );
  return out;
}
document.addEventListener("htmx:beforeSwap", () => {
  was = new Map([...movers()].map(([k, e]) => {
    const r = e.getBoundingClientRect();
    return [k, { top: r.top, left: r.left }];
  }));
  bars = new Map([...barsNow()].map(([k, b]) => [k, [getComputedStyle(b).getPropertyValue("x"), getComputedStyle(b).width]]));
  cards = new Map(cardsNow().filter((c) => !c.hidden).map((c) => [c.dataset.move!, c]));
  widths = new Map([...cards].map(([k, c]) => [k, c.offsetWidth]));
  scrolled = document.querySelector("#main .stack")?.scrollTop ?? 0;
  busy = lanes() !== null;
});

function leave(card: HTMLElement, at: DOMRect | Was, width: number): void {
  const ghost = card.cloneNode(true) as HTMLElement;
  ghost.classList.add("ghost");
  ghost.inert = true;
  [ghost, ...ghost.querySelectorAll("[id]")].forEach((e) => e.removeAttribute("id"));
  Object.assign(ghost.style, { top: `${at.top}px`, left: `${at.left}px`, width: `${width}px` });
  document.body.append(ghost);
  ghost.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateX(3rem)" }], { duration: 240, easing: "ease-in" }).onfinish = () => ghost.remove();
}

document.addEventListener("htmx:afterSwap", () => {
  putAside();
  const stack = document.querySelector("#main .stack");
  if (stack) stack.scrollTop = scrolled;
  const moved = cardsNow().filter((c) => !c.hidden && Math.abs((was.get(c.dataset.move!)?.top ?? c.getBoundingClientRect().top) - c.getBoundingClientRect().top) > 1);
  // a card that moves up under the mouse can't be answered by a second click meant for the one that left
  queueMicrotask(() => moved.forEach((c) => c.querySelectorAll(".prompt form").forEach((f) => f.classList.remove("known"))));
  if (!calm.matches && was.size) {
    const ease = "cubic-bezier(0.2, 0.8, 0.2, 1)";
    for (const [key, e] of movers()) {
      const old = was.get(key);
      if (!old) {
        e.animate([{ opacity: 0, transform: e.matches(".card") ? "translateX(3rem)" : "translateY(-0.5rem)" }, { opacity: 1, transform: "none" }], { duration: 320, easing: ease });
        continue;
      }
      const r = e.getBoundingClientRect();
      const [dx, dy] = [old.left - r.left, old.top - r.top];
      if (Math.abs(dx) + Math.abs(dy) > 1) {
        e.animate([{ transform: `translate(${dx}px, ${dy}px)` }, { transform: "none" }], { duration: 380, easing: ease });
      }
    }
    const left = new Set(cardsNow().map((c) => c.dataset.move));
    for (const [key, c] of cards) if (!left.has(key)) leave(c, was.get(key)!, widths.get(key)!);
    // from where a bar was, to where the new page has it
    for (const [key, b] of barsNow()) {
      const old = bars.get(key);
      const to = [b.getAttribute("x")!, b.getAttribute("width")!];
      if (old) b.animate([{ x: old[0], width: old[1] }, { x: `${to[0]}px`, width: `${to[1]}px` }] as unknown as Keyframe[], { duration: 480, easing: ease });
      else if (busy) b.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 480 });
    }
  }
  was.clear();
  drawLanes();
});

// A card goes once it is dealt with, though the reader opened it. One with more to answer stays by itself.
const done = (card: HTMLElement | null) => {
  const close = card?.dataset.chosen === undefined ? null : card.querySelector<HTMLAnchorElement>(".card-h a[data-open]");
  if (close) go(close.href);
  else refresh();
};
const refresh = () => htmx.trigger("#main", "sse:board");
const go = (href: string) => {
  history.replaceState(history.state, "", href);
  refresh();
};
const plain = (e: MouseEvent) => e.button === 0 && !e.ctrlKey && !e.metaKey && !e.shiftKey && !e.altKey;

document.addEventListener("click", (e) => {
  const a = (e.target as Element | null)?.closest<HTMLAnchorElement>("#main a[data-open], #main .home .feed-kinds a");
  if (!a || !lanes() || !plain(e)) return;
  e.preventDefault();
  go(a.href);
});

document.addEventListener("click", (e) => {
  const c = (e.target as Element | null)?.closest("#main [data-aside]")?.closest<HTMLElement>(".card");
  if (!c) return;
  aside((all) => asks(c).forEach((p) => all.add(p)));
  if (!calm.matches) leave(c, c.getBoundingClientRect(), c.offsetWidth);
  putAside();
  document.querySelector<HTMLElement>(`#main [data-move="run-${CSS.escape(c.dataset.card!)}"] a[data-open]`)?.focus({ preventScroll: true });
});

// Escape closes the card that was opened, unless there is something in front of the page to close first.
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape" || document.querySelector("dialog[open], :popover-open")) return;
  const a = document.querySelector<HTMLAnchorElement>("#main .card[data-chosen] .card-h a[data-open]");
  if (a) go(a.href);
});

// An answer or a Dismiss is sent from the page. What can't be sent says so, and its buttons come back to be tried again.
document.addEventListener("submit", (e) => {
  const form = e.target as HTMLFormElement;
  if (!lanes() || !form.matches("#main form[action^='/prompts/'], #main form[data-quiet]")) return;
  e.preventDefault();
  const by = (e as SubmitEvent).submitter as HTMLButtonElement | null;
  const body = new URLSearchParams();
  new FormData(form, by).forEach((v, k) => body.append(k, String(v)));
  const card = form.closest<HTMLElement>(".card");
  const buttons = [...form.querySelectorAll("button")];
  buttons.forEach((b) => (b.disabled = true));
  const note = (text: string) => {
    buttons.forEach((b) => (b.disabled = false));
    const at = document.getElementById("not-sent");
    if (at) {
      at.textContent = text;
      at.hidden = false;
    }
  };
  fetch(form.action, { method: "POST", body, redirect: "manual" }).then(
    async (r) => (r.type === "opaqueredirect" ? done(card) : note((await r.text()).trim().slice(0, 300) || "That wasn't sent. Reload the page and try again.")),
    () => note("Overwatch can't be reached, so that wasn't sent. Try again, or answer in VS Code."),
  );
});
