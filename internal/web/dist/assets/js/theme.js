// theme.js — light / dark / system appearance. The same localStorage key
// (kanjia_theme) backs the topbar toggle and the settings 外观 section.
//
// index.html has a tiny inline pre-init script that sets data-theme before the
// stylesheets load, so the first paint already uses the chosen theme (no
// flash). This module keeps the preference, the resolved theme, the
// theme-color meta and matchMedia (for "system") in sync afterwards.

const KEY = "kanjia_theme";
const META = { dark: "#0b0e13", light: "#f4f2ee" };

export function getThemePref() {
  try {
    const v = localStorage.getItem(KEY);
    return v === "light" || v === "dark" ? v : "system";
  } catch (_) {
    return "system";
  }
}

export function resolveTheme(pref) {
  if (pref === "light" || pref === "dark") return pref;
  try {
    return window.matchMedia && window.matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark";
  } catch (_) {
    return "dark";
  }
}

export function currentResolvedTheme() {
  return document.documentElement.getAttribute("data-theme") === "light" ? "light" : "dark";
}

export function applyTheme(pref = getThemePref()) {
  const resolved = resolveTheme(pref);
  document.documentElement.setAttribute("data-theme", resolved);
  document.documentElement.setAttribute("data-theme-pref", pref);
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.setAttribute("content", META[resolved] || META.dark);
  document.dispatchEvent(new CustomEvent("kanjia:theme", { detail: { pref, resolved } }));
  return resolved;
}

export function setThemePref(pref) {
  const p = pref === "light" || pref === "dark" ? pref : "system";
  try { localStorage.setItem(KEY, p); } catch (_) { /* private mode */ }
  return applyTheme(p);
}

export function toggleTheme() {
  // Toggle flips the *resolved* theme and stores an explicit choice.
  return setThemePref(currentResolvedTheme() === "dark" ? "light" : "dark");
}

export function initTheme() {
  applyTheme(getThemePref());
  try {
    const mq = window.matchMedia("(prefers-color-scheme: light)");
    const on = () => { if (getThemePref() === "system") applyTheme("system"); };
    if (mq.addEventListener) mq.addEventListener("change", on);
    else if (mq.addListener) mq.addListener(on);
  } catch (_) { /* ignore */ }
}
