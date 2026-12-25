// ui.js — shared DOM primitives: mount, el, icon, toast, modal, drawer,
// popover, confirmDialog, statusBadge, emptyState, empty, spinner, copyText.

import { esc } from "./util.js";

export { esc };

const FOCUSABLE =
  'a[href],button:not([disabled]),input:not([disabled]):not([type="hidden"]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])';

export function mount(root, html) {
  root.innerHTML = html;
  return root.firstElementChild;
}

export function el(html) {
  const t = document.createElement("template");
  t.innerHTML = html.trim();
  return t.content.firstElementChild;
}

// Icons live in the inline sprite in index.html; this only references them.
export function icon(name, cls = "") {
  return `<svg class="ic ${cls}" aria-hidden="true" focusable="false"><use href="#i-${name}"/></svg>`;
}

// toast shows a transient message in the bottom-right stack (max 3).
export function toast(message, kind = "", ms = 3200) {
  const host = document.getElementById("toasts");
  if (!host) return;
  while (host.children.length >= 3) host.firstElementChild.remove();
  const glyph = kind === "ok" ? "check" : kind === "err" ? "alert" : "warn";
  const node = el(`<div class="toast ${esc(kind)}" role="status">${icon(glyph)}<span>${esc(message)}</span></div>`);
  host.appendChild(node);
  const kill = () => { node.style.opacity = "0"; setTimeout(() => node.remove(), 200); };
  const timer = setTimeout(kill, ms);
  node.addEventListener("click", () => { clearTimeout(timer); kill(); });
}

function attachDialogKeys(container, onClose) {
  const onKey = (e) => {
    // Only the topmost dialog inside #modalHost should handle Escape/Tab.
    const host = document.getElementById("modalHost");
    if (host && host.lastElementChild && host.lastElementChild !== container) return;
    if (e.key === "Escape") { e.stopPropagation(); onClose(); return; }
    if (e.key !== "Tab") return;
    const items = [...container.querySelectorAll(FOCUSABLE)].filter((n) => n.offsetParent !== null);
    if (!items.length) return;
    const first = items[0], last = items[items.length - 1];
    if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
  };
  document.addEventListener("keydown", onKey, true);
  return () => document.removeEventListener("keydown", onKey, true);
}

// modal renders a centered dialog for confirmations, short forms, and pickers.
export function modal({ title = "", html = "", footer = "", wide = false, onClose } = {}) {
  const host = document.getElementById("modalHost");
  // The footer is always present, even when the caller fills it later: several
  // views write m.foot.innerHTML after creation. Empty footers are hidden by CSS.
  const wrap = el(`<div class="modal">
    <div class="modal-card ${wide ? "wide" : ""}" role="dialog" aria-modal="true" aria-label="${esc(title)}">
      <div class="modal-head"><b>${esc(title)}</b>
        <button class="btn ghost icon sm" type="button" data-close aria-label="关闭">${icon("x")}</button></div>
      <div class="modal-body"></div>
      <div class="modal-foot"></div>
    </div>
  </div>`);
  wrap.querySelector(".modal-body").innerHTML = html;
  if (footer) wrap.querySelector(".modal-foot").innerHTML = footer;
  const restore = document.activeElement;
  host.appendChild(wrap);

  let closed = false;
  let detachKeys = null;
  const close = () => {
    if (closed) return;
    closed = true;
    if (detachKeys) detachKeys();
    wrap.remove();
    if (restore && restore.focus) { try { restore.focus(); } catch {} }
    if (onClose) onClose();
  };
  wrap.addEventListener("click", (e) => { if (e.target === wrap) close(); });
  wrap.querySelectorAll("[data-close]").forEach((b) => b.addEventListener("click", close));
  detachKeys = attachDialogKeys(wrap, close);

  const first = wrap.querySelector(
    'input:not([type=hidden]),select,textarea,button[data-close],.modal-foot .btn'
  );
  if (first) setTimeout(() => { try { first.focus(); } catch {} }, 0);

  return {
    root: wrap,
    body: wrap.querySelector(".modal-body"),
    foot: wrap.querySelector(".modal-foot"),
    close,
    setTitle(t) {
      wrap.querySelector(".modal-head b").textContent = t;
      wrap.querySelector(".modal-card").setAttribute("aria-label", t);
    },
  };
}

// drawer renders a desktop right slide-over (440–640px, default 520px) that
// automatically adapts to a bottom/full sheet on mobile (<= 720px).
// Mounts inside #modalHost so route changes & playback keyboard guards stay
// consistent with modal().
export function drawer({ title = "", subtitle = "", html = "", footer = "", width = 520, fullMobile = false, onClose } = {}) {
  const host = document.getElementById("modalHost");
  const w = typeof width === "number" ? `${width}px` : String(width || "520px");
  const wrap = el(`<div class="drawer-backdrop" data-dialog="drawer">
    <div class="drawer-panel ${fullMobile ? "sheet-full" : ""}" style="--drawer-w:${esc(w)}" role="dialog" aria-modal="true" aria-label="${esc(title)}">
      <div class="drawer-handle" aria-hidden="true"></div>
      <div class="drawer-head">
        <div class="drawer-head-text">
          <div class="drawer-title">${esc(title)}</div>
          <div class="drawer-sub${subtitle ? "" : " hide"}">${esc(subtitle)}</div>
        </div>
        <button class="btn ghost icon sm" type="button" data-close aria-label="关闭">${icon("x")}</button>
      </div>
      <div class="drawer-body"></div>
      <div class="drawer-foot"></div>
    </div>
  </div>`);
  wrap.querySelector(".drawer-body").innerHTML = html;
  if (footer) wrap.querySelector(".drawer-foot").innerHTML = footer;
  const restore = document.activeElement;
  host.appendChild(wrap);

  let closed = false;
  let detachKeys = null;
  const close = () => {
    if (closed) return;
    closed = true;
    if (detachKeys) detachKeys();
    wrap.remove();
    if (restore && restore.focus) { try { restore.focus(); } catch {} }
    if (onClose) onClose();
  };
  wrap.addEventListener("click", (e) => { if (e.target === wrap) close(); });
  wrap.querySelectorAll("[data-close]").forEach((b) => b.addEventListener("click", close));
  detachKeys = attachDialogKeys(wrap, close);

  const first = wrap.querySelector(FOCUSABLE);
  if (first) setTimeout(() => { try { first.focus(); } catch {} }, 0);

  return {
    root: wrap,
    panel: wrap.querySelector(".drawer-panel"),
    body: wrap.querySelector(".drawer-body"),
    foot: wrap.querySelector(".drawer-foot"),
    close,
    setTitle(t, sub) {
      wrap.querySelector(".drawer-title").textContent = t;
      wrap.querySelector(".drawer-panel").setAttribute("aria-label", t);
      if (sub !== undefined) {
        const s = wrap.querySelector(".drawer-sub");
        s.textContent = sub;
        s.classList.toggle("hide", !sub);
      }
    },
  };
}

let activePopover = null;
export function closeActivePopover() {
  if (activePopover) activePopover.close();
}

// popover renders a lightweight floating panel anchored to anchorEl.
// Only one popover is open at a time; outside click, Escape, scroll/resize
// repositioning, and route changes all close it cleanly.
export function popover(anchorEl, { html = "", align = "end", label = "", onClose } = {}) {
  if (activePopover && activePopover.anchor === anchorEl) {
    activePopover.close();
    return null;
  }
  closeActivePopover();

  const panel = el(`<div class="popover-panel" role="dialog" ${label ? `aria-label="${esc(label)}"` : ""}></div>`);
  panel.innerHTML = html;
  document.body.appendChild(panel);

  const position = () => {
    if (!anchorEl || !anchorEl.getBoundingClientRect) return;
    const rect = anchorEl.getBoundingClientRect();
    const pw = panel.offsetWidth || 220;
    const ph = panel.offsetHeight || 120;
    const pad = 8;
    let left = align === "start" ? rect.left : align === "center" ? rect.left + (rect.width - pw) / 2 : rect.right - pw;
    left = Math.max(pad, Math.min(window.innerWidth - pw - pad, left));
    let top = rect.bottom + 6;
    if (top + ph > window.innerHeight - pad && rect.top - ph - 6 >= pad) {
      top = rect.top - ph - 6;
    }
    panel.style.left = Math.round(left) + "px";
    panel.style.top = Math.round(Math.max(pad, top)) + "px";
  };
  position();

  let closed = false;
  const onDocClick = (e) => {
    if (panel.contains(e.target) || (anchorEl && anchorEl.contains(e.target))) return;
    close();
  };
  const onKey = (e) => {
    if (e.key === "Escape") { e.stopPropagation(); close(); }
  };
  const onResize = () => position();

  const close = () => {
    if (closed) return;
    closed = true;
    if (activePopover && activePopover.panel === panel) activePopover = null;
    document.removeEventListener("pointerdown", onDocClick, true);
    document.removeEventListener("keydown", onKey, true);
    window.removeEventListener("resize", onResize);
    panel.remove();
    if (anchorEl && anchorEl.setAttribute) anchorEl.setAttribute("aria-expanded", "false");
    if (onClose) onClose();
  };

  if (anchorEl && anchorEl.setAttribute) anchorEl.setAttribute("aria-expanded", "true");
  document.addEventListener("pointerdown", onDocClick, true);
  document.addEventListener("keydown", onKey, true);
  window.addEventListener("resize", onResize);
  panel.querySelectorAll("[data-close]").forEach((b) => b.addEventListener("click", close));

  const api = { panel, anchor: anchorEl, close, position };
  activePopover = api;
  return api;
}

export function confirmDialog({ title = "确认", text = "", okText = "确定", danger = false } = {}) {
  return new Promise((resolve) => {
    const m = modal({
      title,
      html: `<div class="hint" style="color:var(--dim);line-height:1.7">${esc(text)}</div>`,
      footer: `<button class="btn" type="button" data-no>取消</button>
               <button class="btn ${danger ? "danger solid" : "primary"}" type="button" data-yes>${esc(okText)}</button>`,
      onClose: () => resolve(false),
    });
    // Resolve BEFORE closing: modal's onClose resolves false, and the first
    // resolution wins — closing first would turn every "确定" into a cancel.
    m.foot.querySelector("[data-no]").onclick = () => { resolve(false); m.close(); };
    m.foot.querySelector("[data-yes]").onclick = () => { resolve(true); m.close(); };
  });
}

// statusBadge renders a unified semantic badge (tone: ok | warn | err | info | muted).
export function statusBadge(tone = "muted", label = "", { dot = true, pulse = false, title = "" } = {}) {
  const map = { ok: "ok", warn: "warn", err: "err", danger: "err", info: "info", blue: "info", muted: "" };
  const cls = ["badge", map[tone] || "", dot ? "dot" : "", pulse ? "pulse" : ""].filter(Boolean).join(" ");
  const attr = title ? ` title="${esc(title)}"` : "";
  return `<span class="${cls}"${attr}>${esc(label)}</span>`;
}

// emptyState renders a structured empty state with icon, title, description,
// and optional CTA HTML (button/link).
export function emptyState({ icon: glyph = "alert", title = "暂无数据", desc = "", actionHtml = "" } = {}) {
  return `<div class="empty">
    ${icon(glyph, "lg")}
    <b>${esc(title)}</b>
    ${desc ? `<div class="empty-desc">${esc(desc)}</div>` : ""}
    ${actionHtml ? `<div class="empty-act">${actionHtml}</div>` : ""}
  </div>`;
}

export async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    toast("已复制", "ok", 1400);
  } catch {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand("copy"); toast("已复制", "ok", 1400); } catch { toast("复制失败", "err"); }
    ta.remove();
  }
}

export const spinner = (text = "加载中…") => `<div class="spin-row"><div class="spinner"></div>${esc(text)}</div>`;

// Legacy 2-arg helper kept for existing views.
export const empty = (text = "暂无数据", glyph = "alert") =>
  emptyState({ icon: glyph, title: text });
