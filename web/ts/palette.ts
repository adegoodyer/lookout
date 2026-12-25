// The search palette: Ctrl+K, or / outside a text field. The server finds and draws the results - this opens it,
// sends what is typed and moves the choice. The search box keeps the keyboard throughout and points at the chosen
// result (aria-activedescendant), as a screen reader expects of a combobox.

const PAUSE = 80; // ms without a key before it asks

const dialog = document.getElementById("palette") as HTMLDialogElement | null;
const box = dialog?.querySelector<HTMLInputElement>("input[name=q]");
const list = dialog?.querySelector<HTMLElement>("[data-results]");
const said = dialog?.querySelector<HTMLElement>("[role=status]");

let timer = 0;
let asking: AbortController | null = null;

const options = () => [...(list?.querySelectorAll<HTMLAnchorElement>("[role=option]") ?? [])];

function choose(to: number): void {
  const all = options();
  const n = all.length ? (to + all.length) % all.length : -1;
  all.forEach((o, i) => o.setAttribute("aria-selected", String(i === n)));
  box?.setAttribute("aria-expanded", String(all.length > 0));
  if (n >= 0) {
    box?.setAttribute("aria-activedescendant", all[n].id);
    all[n].scrollIntoView({ block: "nearest" });
  } else {
    box?.removeAttribute("aria-activedescendant");
  }
}

const chosen = () => options().findIndex((o) => o.getAttribute("aria-selected") === "true");

function show(html: string): void {
  if (!list || !said) {
    return;
  }
  list.innerHTML = html; // overwatch's own template, which escapes every word from the docs
  said.textContent = list.querySelector("[data-count]")?.textContent ?? "";
  choose(0);
}

function problem(text: string): void {
  if (list && said) {
    list.replaceChildren();
    said.textContent = text;
    choose(0);
  }
}

// the page of the project being read, whose results come first
const here = () => /^\/p\/[^/]+\/[^/]+/.exec(location.pathname)?.[0] ?? "";

async function ask(): Promise<void> {
  asking?.abort();
  const mine = (asking = new AbortController());
  const q = box?.value.trim() ?? "";
  if (!q) {
    show("");
    return;
  }
  try {
    const res = await fetch("/search", { method: "POST", body: new URLSearchParams({ q, in: here() }), signal: mine.signal });
    const body = await res.text();
    if (mine.signal.aborted) {
      return;
    }
    if (res.ok) {
      show(body);
    } else {
      problem(res.status === 401 ? "Signed out - reload the page to sign in." : body.trim());
    }
  } catch {
    if (!mine.signal.aborted) {
      problem("Overwatch didn't answer - is it still running?");
    }
  }
}

function open(): void {
  if (dialog && !dialog.open) {
    dialog.showModal();
    box?.select();
    void ask(); // the board may have changed since these words were last asked about
  }
}

const typing = (t: EventTarget | null) => t instanceof HTMLElement && (t.isContentEditable || t.matches("input, textarea, select"));

document.addEventListener("keydown", (e) => {
  const ctrlK = (e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "k";
  const slash = e.key === "/" && !e.ctrlKey && !e.metaKey && !e.altKey && !typing(e.target);
  if (dialog && (ctrlK || slash)) {
    e.preventDefault();
    open();
  }
});

document.addEventListener("click", (e) => {
  const link = (e.target as Element | null)?.closest("[data-action=search]");
  if (link && dialog && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
    e.preventDefault(); // without this script it opens the search page
    open();
  }
});

box?.addEventListener("input", () => {
  window.clearTimeout(timer);
  timer = window.setTimeout(() => void ask(), PAUSE);
});

box?.addEventListener("keydown", (e) => {
  if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault();
    choose(chosen() + (e.key === "ArrowDown" ? 1 : -1));
  } else if (e.key === "Enter" && !e.isComposing) {
    const o = options()[chosen()];
    if (o) {
      e.preventDefault(); // with no result, the form opens the search page
      o.click();
    }
  }
});

dialog?.addEventListener("click", (e) => {
  // a click on the backdrop is a click on the dialog itself; a result on this same page only moves to its place
  if (e.target === dialog || (e.target as Element).closest("[role=option]")) {
    dialog.close();
  }
});

// A step or criterion is inside a closed phase: open it, then go there.
function reveal(): void {
  let id = "";
  try {
    id = decodeURIComponent(location.hash.slice(1));
  } catch {
    return;
  }
  const el = id ? document.getElementById(id) : null;
  const phase = el?.closest("details");
  if (el && phase) {
    phase.open = true;
    el.scrollIntoView({ block: "center" });
  }
}
window.addEventListener("hashchange", reveal);
reveal();
