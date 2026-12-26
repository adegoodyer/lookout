// overwatch's page script: the display settings and the theme toggle. The settings live in this browser only
// (localStorage, "overwatch.settings") and only what differs from the default is stored, so a later default reaches
// anyone who never chose. The inline script in the layout applies them before first paint; this keeps them in step
// after that.

import "./vendor/htmx-sse.js";
import { ALERTS, blocked, localTimes } from "./live";
import { drawHome } from "./lanes";
import "./palette";
import "./phases";
import "./filter";

type Settings = {
  theme?: "light" | "dark"; // absent = follow the system
  size?: "s" | "l" | "xl"; // absent = default
  font?: "serif" | "hyperlegible"; // absent = sans
  menu?: "icons"; // absent = the names show too
};

const KEY = "overwatch.settings";

// each setting's attribute on <html> - the CSS reads them
const ATTRS: Record<keyof Settings, string> = {
  theme: "data-theme",
  size: "data-text-size",
  font: "data-font",
  menu: "data-menu",
};

function load(): Settings {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? "{}");
    return v && typeof v === "object" ? (v as Settings) : {};
  } catch {
    return {};
  }
}

function save(s: Settings): void {
  try {
    if (Object.keys(s).length > 0) {
      localStorage.setItem(KEY, JSON.stringify(s));
    } else {
      localStorage.removeItem(KEY);
    }
  } catch {
    // storage off or full: the choice still applies to this page
  }
}

function apply(s: Settings): void {
  const root = document.documentElement;
  for (const key of Object.keys(ATTRS) as (keyof Settings)[]) {
    const v = s[key];
    if (v) {
      root.setAttribute(ATTRS[key], v);
    } else {
      root.removeAttribute(ATTRS[key]);
    }
  }
  // without their names, the menu's icons say what they are when pointed at
  const icons = s.menu === "icons";
  document.querySelectorAll<HTMLElement>(".rail :is(.site-nav a, .site-tools .icon-btn)").forEach((e) => {
    if (icons) e.title = e.querySelector("span")?.textContent?.trim() ?? "";
    else e.removeAttribute("title");
  });
  const fold = document.querySelector<HTMLElement>("[data-action=menu-toggle]");
  if (fold) {
    fold.title = icons ? "Expand the menu" : "Collapse the menu";
    fold.setAttribute("aria-label", fold.title);
    fold.setAttribute("aria-expanded", String(!icons));
  }
  // the controls show what is chosen; "" is the default
  document.querySelectorAll<HTMLButtonElement>("button[data-setting]").forEach((b) => {
    const key = b.dataset.setting as keyof Settings;
    b.setAttribute("aria-pressed", String((s[key] ?? "") === (b.dataset.value ?? "")));
  });
}

function dark(s: Settings): boolean {
  return s.theme === "dark" || (!s.theme && window.matchMedia("(prefers-color-scheme: dark)").matches);
}

function onClick(e: MouseEvent): void {
  const control = (e.target as Element | null)?.closest<HTMLElement>("[data-setting], [data-action]");
  if (!control) {
    return;
  }
  const s = load();
  if (control.dataset.action === "reset") {
    save({});
    apply({});
    return;
  }
  if (control.dataset.action === "theme-toggle") {
    s.theme = dark(s) ? "light" : "dark";
  } else if (control.dataset.action === "menu-toggle") {
    if (s.menu) delete s.menu;
    else s.menu = "icons";
  } else if (control.dataset.setting) {
    const key = control.dataset.setting as keyof Settings;
    const value = control.dataset.value ?? "";
    if (value) {
      (s as Record<string, string>)[key] = value;
    } else {
      delete s[key];
    }
  }
  save(s);
  apply(s);
}

apply(load());
localTimes();
drawHome();
blocked();

// Notifications have a switch of their own: turning them on needs the browser's permission first.
const alerts = [...document.querySelectorAll<HTMLButtonElement>("button[data-alerts]")];
function showAlerts(note = ""): void {
  let on = false;
  try {
    on = localStorage.getItem(ALERTS) === "on" && "Notification" in window && Notification.permission === "granted";
  } catch {
    // no storage: off
  }
  alerts.forEach((b) => b.setAttribute("aria-pressed", String((b.dataset.alerts === "on") === on)));
  const at = document.getElementById("alerts-note");
  if (at) at.textContent = note;
}
alerts.forEach((b) =>
  b.addEventListener("click", async () => {
    const on = b.dataset.alerts === "on";
    if (on && !("Notification" in window)) return showAlerts("This browser has none for this address.");
    if (on && (await Notification.requestPermission()) !== "granted") return showAlerts("The browser blocks them. Allow notifications for this site in its settings, then turn them on here.");
    try {
      localStorage.setItem(ALERTS, on ? "on" : "off");
    } catch {
      return showAlerts("This browser doesn't let the page keep the choice.");
    }
    showAlerts();
  }),
);
showAlerts();
document.addEventListener("click", onClick);

// The filter menu closes on a click outside it and on Escape, which gives the keyboard back to its button.
document.addEventListener("click", (e) => {
  document.querySelectorAll<HTMLDetailsElement>("details:is(.menu, .map-versions)[open]").forEach((m) => {
    if (!m.contains(e.target as Node)) {
      m.open = false;
    }
  });
});
document.addEventListener("keydown", (e) => {
  const menu = e.key === "Escape" ? document.querySelector<HTMLDetailsElement>("details:is(.menu, .map-versions)[open]") : null;
  if (menu) {
    menu.open = false;
    menu.querySelector("summary")?.focus();
  }
});
