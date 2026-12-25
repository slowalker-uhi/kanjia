// router.js — hash routing: #/live?lens=abc#1
//
// Every dispatch renders into its own pane. A slow view that resolves after the
// operator already navigated elsewhere writes into a detached node instead of
// clobbering the page it no longer owns.

import { closeActivePopover } from "./ui.js";

const routes = new Map();
let current = null;
let dispose = null;
let generation = 0;
let activeAbort = null;

export function route(path, handler) { routes.set(path, handler); }

export function parseHash() {
  const raw = (location.hash || "#/overview").replace(/^#/, "");
  const [pathPart, queryPart = ""] = raw.split("?");
  const path = "/" + (pathPart.replace(/^\/+/, "") || "overview");
  const query = Object.fromEntries(new URLSearchParams(queryPart));
  return { path, query };
}

export function navigate(path, query = {}) {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) if (v !== undefined && v !== null && v !== "") q.set(k, v);
  const s = q.toString();
  location.hash = "#" + path + (s ? "?" + s : "");
}

export function currentRoute() { return current; }

const TAB_TITLE = {
  overview: "概览",
  live: "实时",
  playback: "回放",
  events: "事件",
  cameras: "设备",
  settings: "设置",
};

async function dispatch() {
  const gen = ++generation;
  const r = parseHash();

  // Close any open popovers/modals/drawers before leaving the previous route.
  closeActivePopover();
  const modalHost = document.getElementById("modalHost");
  if (modalHost && modalHost.childElementCount) {
    let guard = modalHost.childElementCount + 2;
    while (modalHost.childElementCount && guard-- > 0) {
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    }
    modalHost.innerHTML = "";
  }

  // Compatibility redirect: #/ops -> #/settings?sec=ops (preserving tab/filter params).
  // The unified topbar has 6 entries; operations & diagnostics live inside Settings.
  if (r.path === "/ops") {
    const qs = new URLSearchParams();
    qs.set("sec", "ops");
    for (const [k, v] of Object.entries(r.query)) {
      if (k !== "sec" && v !== undefined && v !== null && v !== "") qs.set(k, v);
    }
    const canonical = "#/settings?" + qs.toString();
    if (location.hash !== canonical) history.replaceState(null, "", canonical);
    r.path = "/settings";
    r.query = Object.fromEntries(qs);
  }

  const handler = routes.get(r.path) || routes.get("/overview");
  if (activeAbort) { try { activeAbort.abort(); } catch {} activeAbort = null; }
  if (dispose) { try { dispose(); } catch (e) { console.error(e); } dispose = null; }
  current = r;
  // The live stream pool reads this to decide whether a stream is "in the
  // background" and needs its own stop control.
  document.body.dataset.view = r.path;

  const host = document.getElementById("view");
  host.innerHTML = "";
  const pane = document.createElement("div");
  pane.className = "view-pane";
  host.appendChild(pane);

  // A view may still be awaiting its first render when the user navigates
  // again. The signal lets it stop its own work right away; the generation
  // check below guarantees a late completion cannot touch global state.
  const ctrl = new AbortController();
  activeAbort = ctrl;
  let out;
  try {
    out = await handler(pane, r.query, { signal: ctrl.signal });
  } catch (err) {
    if (gen !== generation) return;
    console.error("view " + r.path + " failed", err);
    pane.innerHTML =
      '<div class="card"><h3>这个页面渲染失败</h3>' +
      '<p class="dim">' + String(err && err.message ? err.message : err) + "</p>" +
      '<pre class="mono-block" style="white-space:pre-wrap;max-height:240px;overflow:auto">' +
      String((err && err.stack) || "").replace(/[<>&]/g, (c) => ({ "<": "&lt;", ">": "&gt;", "&": "&amp;" }[c])) +
      "</pre></div>";
  }
  if (gen !== generation) {
    if (typeof out === "function") { try { out(); } catch (e) { console.error(e); } }
    return;
  }
  if (typeof out === "function") dispose = out;

  // #/sync maps to 回放; #/ops already canonicalized to /settings.
  const tab = r.path === "/sync" ? "playback" : r.path.replace(/^\//, "");
  document.querySelectorAll("#nav a").forEach((a) => {
    a.classList.toggle("on", a.dataset.tab === tab);
  });
  // On mobile, highlight the "更多" button when viewing secondary routes (cameras/settings).
  const moreBtn = document.getElementById("navMore");
  if (moreBtn) moreBtn.classList.toggle("on", tab === "cameras" || tab === "settings");
  document.title = "kanjia · " + (TAB_TITLE[tab] || tab);
  document.dispatchEvent(new CustomEvent("kanjia:route", { detail: r }));
}

export function startRouter() {
  window.addEventListener("hashchange", dispatch);
  return dispatch();
}
