// Live pages. The layout gives a page that shows the board an SSE connection and a <main> that fetches the page again
// on each "board" event (htmx and its SSE extension do both). This adds what they leave out: a banner while the
// connection is down, no connection while the tab is hidden, and a refresh that doesn't disturb the reader.

import { still } from "./lanes";
import htmx from "./vendor/htmx.js";

// the CSP allows no inline styles and no eval, and overwatch uses neither
htmx.config.includeIndicatorStyles = false;
htmx.config.allowEval = false;
htmx.config.historyEnabled = false;

// Stream is an EventSource that closes while its tab is hidden. A browser allows six connections to one host over
// HTTP/1.1, shared by all its tabs, so a stream for each open tab would soon leave none for loading pages. Coming back,
// it says the last thing it saw and overwatch sends what it missed.
class Stream extends EventTarget {
  onopen: ((e: Event) => void) | null = null;
  onerror: ((e: Event) => void) | null = null;
  private source: EventSource | null = null;
  private names = new Set<string>();
  private seen = "";
  private ended = false;
  private retry = 0;
  private left = false;
  private waiting: AbortController | null = null; // for its turn to listen in the background, or while it does

  constructor(private url: string) {
    super();
    document.addEventListener("visibilitychange", this.visible);
    window.addEventListener("pagehide", this.leave);
    window.addEventListener("pageshow", this.leave);
    this.visible();
  }

  get readyState(): number {
    return this.ended ? EventSource.CLOSED : (this.source?.readyState ?? EventSource.CONNECTING);
  }

  override addEventListener(name: string, listener: EventListenerOrEventListenerObject | null): void {
    super.addEventListener(name, listener);
    if (!this.names.has(name)) {
      this.names.add(name);
      this.source?.addEventListener(name, this.pass);
    }
  }

  close(): void {
    this.ended = true;
    document.removeEventListener("visibilitychange", this.visible);
    window.removeEventListener("pagehide", this.leave);
    window.removeEventListener("pageshow", this.leave);
    this.waiting?.abort();
    this.drop();
  }

  private pass = (e: Event): void => {
    const m = e as MessageEvent;
    this.seen = m.lastEventId || this.seen;
    last = Date.now();
    count++;
    connection("on");
    this.dispatchEvent(new MessageEvent(m.type, { data: m.data, lastEventId: m.lastEventId }));
  };

  private visible = (): void => {
    this.waiting?.abort();
    this.waiting = null;
    if (!document.hidden && !this.left) {
      if (!this.source) this.connect();
      return;
    }
    this.drop();
    // Sessions goes on listening behind other tabs, for its title and notifications, but only one such tab at a time
    if (!this.left && document.querySelector("#main [data-blocked]") && "locks" in navigator) {
      const turn = (this.waiting = new AbortController());
      navigator.locks
        .request("overwatch.background", { signal: turn.signal }, () => {
          if (turn.signal.aborted) return;
          this.connect();
          return new Promise<void>((done) => turn.signal.addEventListener("abort", () => done()));
        })
        .catch(() => {}); // it came back to the front before its turn
    }
  };

  // A page that is left may live on for a while, and its connection with it.
  private leave = (e: PageTransitionEvent): void => {
    this.left = e.type === "pagehide";
    this.visible();
  };

  private drop(): void {
    window.clearTimeout(this.retry);
    this.source?.close();
    this.source = null;
  }

  private connect(): void {
    this.drop();
    const url = new URL(this.url, location.href);
    if (this.seen) {
      url.searchParams.set("seen", this.seen);
    }
    const source = new EventSource(url);
    this.source = source;
    this.names.forEach((n) => source.addEventListener(n, this.pass));
    source.onopen = (e) => this.onopen?.(e);
    source.onerror = (e) => {
      // the browser tries again by itself unless it was refused outright
      if (source.readyState === EventSource.CLOSED) {
        this.retry = window.setTimeout(() => this.connect(), 2000);
      }
      this.onerror?.(e);
    };
  }
}
(htmx as { createEventSource?: (url: string) => unknown }).createEventSource = (url) => new Stream(url);

// The mark in the header says how the connection is, and its popup says more.
let state: "wait" | "on" | "off" = "wait";
let since = Date.now(); // when it came to this state
let last = 0; // when the last update came
let count = 0;
const words = {
  wait: ["Connecting", "Connecting to Overwatch."],
  on: ["Live", "This page updates by itself when something changes."],
  off: ["Stopped", "The connection to Overwatch is lost, so this page may be out of date. It tries again every 2 seconds and catches up by itself."],
} as const;

function connection(now: typeof state): void {
  state = now;
  const mark = document.getElementById("live");
  if (!mark) return;
  const [word, about] = words[state];
  const clock = (at: number) => new Date(at).toLocaleTimeString("en-GB");
  mark.dataset.live = state;
  mark.setAttribute("aria-label", "Live updates: " + word.toLowerCase());
  mark.querySelector(".live-word")!.textContent = word;
  const say = (part: string, text: string) => {
    const at = document.querySelector(`#live-info [data-live-is="${part}"]`);
    if (at) at.textContent = text;
  };
  say("about", about);
  say("since-label", state === "off" ? "Lost at" : "Connected since");
  say("since", clock(since));
  say("last", last ? clock(last) : "none since the page opened");
  say("count", String(count));
}

// The banner waits a moment: leaving a page also breaks its connection, and a blip isn't worth a word.
let warn = 0;
document.addEventListener("htmx:sseError", () => {
  if (state === "on") since = Date.now();
  connection("off");
  if (!warn) {
    warn = window.setTimeout(() => document.getElementById("live-stopped")?.removeAttribute("hidden"), 1000);
  }
});
document.addEventListener("htmx:sseOpen", () => {
  since = Date.now();
  connection("on");
  window.clearTimeout(warn);
  warn = 0;
  document.getElementById("live-stopped")?.setAttribute("hidden", "");
});

// A map page keeps its drawing, so where the reader has moved to and what they have selected stay put. Only the parts
// around it are replaced, and map.ts fetches the graph again. False when the new page has no map: then all of it swaps.
function refreshMap(html: string): boolean {
  const page = new DOMParser().parseFromString(html, "text/html");
  if (!page.querySelector(".map[data-graph]")) return false;
  document.querySelectorAll<HTMLElement>("#main [data-part]").forEach((old) => {
    const part = page.getElementById(old.id);
    if (!part) return;
    if (old instanceof HTMLDetailsElement) (part as HTMLDetailsElement).open = old.open;
    old.querySelectorAll<HTMLDetailsElement>("details[data-keep]").forEach((d) => {
      const now = part.querySelector<HTMLDetailsElement>(`details[data-keep="${CSS.escape(d.dataset.keep!)}"]`);
      if (now) now.open = d.open;
    });
    if (part.outerHTML !== old.outerHTML) old.replaceWith(document.adoptNode(part));
  });
  document.dispatchEvent(new Event("overwatch:board"));
  return true;
}

// What the reader had open and where the keyboard was, put back after the page's content is replaced.
let opened = new Map<string, boolean>();
let focused: { href: string; nth: number; row: string } | null = null;
let shown = "";
let missed = false;
let button = ""; // how to find the button the keyboard was on

// An answer being written outlives the refresh: what is typed or ticked in a form, by the prompt it is for.
type Draft = { form: string; name: string; value: string; on: boolean; at: [number, number] | null };
let drafts: Draft[] = [];
let asked = new Set<string>(); // the prompts that were there before the refresh
const draftFields = () => [...document.querySelectorAll<HTMLInputElement>("#main form[data-draft] input:not([type=hidden])")];
const ticks = (i: HTMLInputElement) => i.type === "radio" || i.type === "checkbox";

function keepDrafts(): void {
  asked = new Set([...document.querySelectorAll("#main .prompt")].map((p) => p.id));
  drafts = draftFields().map((i) => ({
    form: i.form?.dataset.draft ?? "", name: i.name, value: i.value, on: i.checked,
    at: i === document.activeElement ? (ticks(i) ? [0, 0] : [i.selectionStart ?? 0, i.selectionEnd ?? 0]) : null,
  }));
}

function putDrafts(): void {
  // on the forms, because htmx puts the class of anything with an id back to the new page's a moment later
  asked.forEach((id) => document.getElementById(id)?.querySelectorAll("form").forEach((f) => f.classList.add("known")));
  for (const i of draftFields()) {
    const was = drafts.find((d) => d.form === i.form?.dataset.draft && d.name === i.name && (!ticks(i) || d.value === i.value));
    if (!was) continue;
    if (ticks(i)) i.checked = was.on;
    else i.value = was.value;
    if (was.at) {
      i.focus({ preventScroll: true });
      if (!ticks(i)) i.setSelectionRange(...was.at);
    }
  }
}

function findButton(b: HTMLButtonElement | null | undefined): string {
  if (b?.dataset.dialog) return `#main [data-dialog="${CSS.escape(b.dataset.dialog)}"]`;
  const action = b?.form?.getAttribute("action");
  // the same button of the form, never another: one may allow what the other denies
  return b && action ? `#main form[action="${CSS.escape(action)}"] button${b.name ? `[name="${CSS.escape(b.name)}"]` : ""}${b.value ? `[value="${CSS.escape(b.value)}"]` : ""}` : "";
}

// A page's own dialogs. Escape closes one too, and the browser gives the keyboard back to the button that opened it.
document.addEventListener("click", (e) => {
  const at = e.target as Element | null;
  const opener = at?.closest<HTMLElement>("[data-dialog]");
  if (opener) (document.getElementById(opener.dataset.dialog ?? "") as HTMLDialogElement | null)?.showModal();
  if (at?.closest("[data-close]")) at.closest("dialog")?.close();
});
document.addEventListener(
  "close",
  () => {
    if (missed) {
      missed = false;
      htmx.trigger("#main", "sse:board");
    }
  },
  true, // close doesn't bubble
);

// a session's line, whose address changes as its card opens and closes
const lineOf = (row: string) => document.querySelector<HTMLElement>(`#main [data-move="${CSS.escape(row.replace(/^card-/, "run-"))}"] a[data-open]`);
const rowOf = (a: Element) => a.closest<HTMLElement>("[data-move]")?.dataset.move ?? "";
const links = (href: string, row: string) => [...document.querySelectorAll<HTMLAnchorElement>("#main a")].filter((a) => a.getAttribute("href") === href && rowOf(a) === row);

document.addEventListener("htmx:beforeSwap", (e) => {
  const d = (e as CustomEvent).detail;
  if (d.xhr.status === 404) {
    d.shouldSwap = true; // the project or worktree has gone, and overwatch's own page says so
    d.isError = false;
  }
  const html: string = d.xhr.responseText;
  const main = still(html.slice(html.indexOf("<main"), html.lastIndexOf("</main>")));
  if (document.querySelector("#main dialog[open]")) {
    d.shouldSwap = false; // a question is being asked: the page catches up once it is answered
    missed = true;
    return;
  }
  if (document.querySelector(".map[data-graph]") && refreshMap(html)) {
    d.shouldSwap = false;
    return;
  }
  if (main === shown) {
    d.shouldSwap = false; // the change was somewhere else: leave the page, its selection and its scroll alone
    return;
  }
  shown = main;
  opened = new Map([...document.querySelectorAll<HTMLDetailsElement>("#main details[data-keep]")].map((x) => [x.dataset.keep ?? "", x.open]));
  keepDrafts();
  button = findButton(document.activeElement?.closest<HTMLButtonElement>("#main button"));
  const a = document.activeElement?.closest<HTMLAnchorElement>("#main a");
  const href = a?.getAttribute("href");
  focused = a && href ? { href, nth: links(href, rowOf(a)).indexOf(a), row: rowOf(a) } : null;
});

document.addEventListener("htmx:afterSwap", () => {
  document.querySelectorAll<HTMLDetailsElement>("#main details[data-keep]").forEach((x) => {
    x.open = opened.get(x.dataset.keep ?? "") ?? x.open;
  });
  if (focused) {
    (links(focused.href, focused.row)[focused.nth] ?? lineOf(focused.row))?.focus({ preventScroll: true });
  } else if (button) {
    document.querySelector<HTMLElement>(button)?.focus({ preventScroll: true });
  }
  putDrafts();
  localTimes();
  sayAgain();
  blocked();
});

function howLong(ms: number): string {
  const min = Math.floor(ms / 60_000);
  if (min < 1) return "just now";
  if (min < 60) return `${min} min`;
  if (min < 48 * 60) return `${Math.floor(min / 60)} h ${min % 60 ? `${min % 60} min` : ""}`.trim();
  return `${Math.floor(min / 1440)} days`;
}
setInterval(() => document.querySelector("#main time[data-since]") && localTimes(), 30_000);

// localTimes puts each <time> in the reader's own time zone; the server only knows its own.
export function localTimes(): void {
  const today = new Date().toDateString();
  document.querySelectorAll<HTMLTimeElement>("#main time[datetime]").forEach((t) => {
    const at = new Date(t.dateTime);
    if (t.dataset.since !== undefined) {
      t.textContent = howLong(Date.now() - at.getTime());
      t.title = "since " + at.toLocaleString("en-GB");
      return;
    }
    const clock = at.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
    t.textContent = at.toDateString() === today ? clock : at.toLocaleDateString("en-GB", { day: "numeric", month: "short" }) + " " + clock;
    t.title = at.toLocaleString("en-GB");
  });
}

// Sessions that can't go on without the reader: one that is new to the list is a
// desktop notification while the page isn't in front, for a reader who turned those on in Settings.
export const ALERTS = "overwatch.alerts";
let stuck: Set<string> | null = null; // null until the first look, which is no news

export function blocked(): void {
  const list = document.querySelector("#main [data-blocked]");
  if (!list) return;
  const all = [...list.querySelectorAll<HTMLElement>("[data-id]")];
  const key = (i: HTMLElement) => `${i.dataset.id} ${i.dataset.since}`;
  const fresh = stuck ? all.filter((i) => !stuck!.has(key(i))) : [];
  stuck = new Set(all.map(key));
  let on = false;
  try {
    on = localStorage.getItem(ALERTS) === "on";
  } catch {
    // no storage, no choice
  }
  if (!on || document.hasFocus() || !("Notification" in window) || Notification.permission !== "granted") return;
  for (const i of fresh) {
    const n = new Notification(i.textContent || "A session", { body: i.dataset.for, tag: "overwatch " + i.dataset.id });
    n.onclick = () => {
      window.focus();
      n.close();
    };
  }
}

// A link to a chat opens it in the VS Code window used last, and would start a second copy of it in any window but its
// own. So the first click on a session brings up its window, and one more within two minutes opens the chat there.
let armed = { chat: "", until: 0 };
let disarm = 0;

function sayAgain(): void {
  document.querySelectorAll<HTMLAnchorElement>("#main a[data-chat]").forEach((a) => {
    const say = a.closest(".card")?.querySelector(".run-again");
    if (say) say.textContent = a.dataset.chat === armed.chat && Date.now() < armed.until ? "Click again to open the chat" : "";
  });
}

document.addEventListener("click", (e) => {
  const a = (e.target as Element | null)?.closest<HTMLAnchorElement>("#main a[data-chat]");
  if (!a) return;
  const chat = a.dataset.chat ?? "";
  if (chat === armed.chat && Date.now() < armed.until) {
    e.preventDefault();
    location.href = chat;
    return;
  }
  armed = { chat, until: Date.now() + 120_000 };
  window.clearTimeout(disarm);
  disarm = window.setTimeout(sayAgain, 120_100);
  sayAgain();
});
