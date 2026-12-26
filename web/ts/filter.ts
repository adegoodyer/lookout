// The box above the list of roadmaps: it narrows the list by project, repo or current step as the reader types. Enter
// opens the first one left. With none left, or without this script, it is a search of every doc.

const box = () => document.querySelector<HTMLInputElement>("#main [data-filter]");
const rows = () => [...document.querySelectorAll<HTMLElement>("#main .reader-list li")];

function filter(): void {
  const input = box();
  if (!input) return;
  const words = input.value.toLowerCase().split(/\s+/).filter(Boolean);
  let left = 0;
  for (const row of rows()) {
    const text = (row.textContent ?? "").toLowerCase();
    row.hidden = !words.every((w) => text.includes(w));
    if (!row.hidden) left++;
  }
  const none = document.querySelector("#main [data-filter-none]");
  if (none) none.textContent = left ? "" : "No roadmap matches. Press Enter to search every doc.";
}

document.addEventListener("input", (e) => {
  if (e.target === box()) filter();
});
document.addEventListener("htmx:afterSwap", () => window.setTimeout(filter)); // once what was typed is back
document.addEventListener("submit", (e) => {
  const input = box();
  if (!input || e.target !== input.form) return;
  const first = rows().find((r) => !r.hidden)?.querySelector("a");
  if (first || !input.value.trim()) e.preventDefault();
  if (first && input.value.trim()) location.href = first.href;
});
