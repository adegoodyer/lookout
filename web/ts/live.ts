// Live pages. The layout gives a page that shows the board an SSE connection and a <main> that fetches the page again
// on each "board" event (htmx and its SSE extension do both). This adds what they leave out: a banner while the
// connection is down, no connection while the tab is hidden, and a refresh that doesn't disturb the reader.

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

  constructor(private url: string) {
    super();
    document.addEventListener("visibilitychange", this.visible);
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
    this.drop();
  }

  private pass = (e: Event): void => {
    const m = e as MessageEvent;
    this.seen = m.lastEventId || this.seen;
    this.dispatchEvent(new MessageEvent(m.type, { data: m.data, lastEventId: m.lastEventId }));
  };

  private visible = (): void => {
    if (document.hidden) {
      this.drop();
    } else if (!this.source) {
      this.connect();
    }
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

// The banner waits a moment: leaving a page also breaks its connection, and a blip isn't worth a word.
let warn = 0;
document.addEventListener("htmx:sseError", () => {
  if (!warn) {
    warn = window.setTimeout(() => document.getElementById("live-stopped")?.removeAttribute("hidden"), 1000);
  }
});
document.addEventListener("htmx:sseOpen", () => {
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
let focused: { href: string; nth: number } | null = null;
let shown = "";
let missed = false;
let button = ""; // how to find the button the keyboard was on

function findButton(b: HTMLButtonElement | null | undefined): string {
  if (b?.dataset.dialog) return `#main [data-dialog="${CSS.escape(b.dataset.dialog)}"]`;
  const action = b?.form?.getAttribute("action");
  return action ? `#main form[action="${CSS.escape(action)}"] button` : "";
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

const links = (href: string) => [...document.querySelectorAll<HTMLAnchorElement>("#main a")].filter((a) => a.getAttribute("href") === href);

document.addEventListener("htmx:beforeSwap", (e) => {
  const d = (e as CustomEvent).detail;
  if (d.xhr.status === 404) {
    d.shouldSwap = true; // the project or worktree has gone, and overwatch's own page says so
    d.isError = false;
  }
  const html: string = d.xhr.responseText;
  const main = html.slice(html.indexOf("<main"), html.lastIndexOf("</main>"));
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
  button = findButton(document.activeElement?.closest<HTMLButtonElement>("#main button"));
  const a = document.activeElement?.closest<HTMLAnchorElement>("#main a");
  const href = a?.getAttribute("href");
  focused = a && href ? { href, nth: links(href).indexOf(a) } : null;
});

document.addEventListener("htmx:afterSwap", () => {
  document.querySelectorAll<HTMLDetailsElement>("#main details[data-keep]").forEach((x) => {
    x.open = opened.get(x.dataset.keep ?? "") ?? x.open;
  });
  if (focused) {
    links(focused.href)[focused.nth]?.focus({ preventScroll: true });
  } else if (button) {
    document.querySelector<HTMLElement>(button)?.focus({ preventScroll: true });
  }
  localTimes();
});

// localTimes puts each <time> in the reader's own time zone; the server only knows its own.
export function localTimes(): void {
  const today = new Date().toDateString();
  document.querySelectorAll<HTMLTimeElement>("#main time[datetime]").forEach((t) => {
    const at = new Date(t.dateTime);
    const clock = at.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
    t.textContent = at.toDateString() === today ? clock : at.toLocaleDateString("en-GB", { day: "numeric", month: "short" }) + " " + clock;
    t.title = at.toLocaleString("en-GB");
  });
}
