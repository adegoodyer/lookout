// The Phases page shows each project as a list or as a small map. The choice is kept in this browser, by project.

const KEY = "overwatch.phases-as-map";

function chosen(): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? "[]");
    return Array.isArray(v) ? v.filter((x) => typeof x === "string") : [];
  } catch {
    return [];
  }
}

let maps = new Set(chosen());

function show(section: HTMLElement): void {
  const map = maps.has(section.dataset.phases!);
  section.querySelector<HTMLElement>(".map-list")!.hidden = map;
  section.querySelector<HTMLElement>(".flow")!.hidden = !map;
  section.querySelector<HTMLElement>(".seg")!.hidden = false; // it does nothing without this script
  section.querySelectorAll<HTMLElement>("[data-show]").forEach((b) => b.setAttribute("aria-pressed", String((b.dataset.show === "map") === map)));
}

const all = () => document.querySelectorAll<HTMLElement>("[data-phases]").forEach(show);

document.addEventListener("click", (e) => {
  const b = (e.target as Element).closest<HTMLElement>("[data-show]");
  const section = b?.closest<HTMLElement>("[data-phases]");
  if (!b || !section) return;
  if (b.dataset.show === "map") maps.add(section.dataset.phases!);
  else maps.delete(section.dataset.phases!);
  try {
    if (maps.size) localStorage.setItem(KEY, JSON.stringify([...maps]));
    else localStorage.removeItem(KEY);
  } catch {
    // private browsing: it lasts as long as the page
  }
  show(section);
});
document.addEventListener("htmx:afterSwap", all); // a live update brings the lists back
all();
