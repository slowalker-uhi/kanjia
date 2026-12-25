// views/settings.js — Lightweight Settings shell (~170 lines) dispatching to
// 5 domain submodules under `views/settings/`:
//   - storage.js           (`rec`, `plan` / `sched`)
//   - intelligence.js      (`motion`, `ai`, `face`)
//   - media-integration.js (`stream`, `look` / `ui`, `rtsp`, `hook` / `notify`, `share`, `xiaomi`)
//   - account.js           (`acct` / `account`)
//   - ops-maint.js         (`ops`, `maint`, `about`)
//
// Preserves all deep links (`#/settings?sec=...` and `#/ops` via compat wrapper),
// keeps a single `#setNav.onclick` handler, syncs hash query on switch, and runs
// active section cleanup callbacks before switching or unmounting.

import { api } from "../api.js";
import { S, loadCameras } from "../store.js";
import { esc } from "../util.js";
import { toast, icon } from "../ui.js";

import { renderRec, renderPlan } from "./settings/storage.js";
import { renderMotion, renderAI, renderFace } from "./settings/intelligence.js";
import { renderStream, renderLook, renderRTSP, renderHook, renderShare, renderXiaomi } from "./settings/media-integration.js";
import { renderAcct } from "./settings/account.js";
import { renderOps, renderMaint, renderAbout } from "./settings/ops-maint.js";

const NAV = [
  { sec: "rec", label: "录像与存储", ic: "disk", g: "录像与存储" },
  { sec: "plan", label: "计划与保留", ic: "clock" },
  { sec: "motion", label: "运动检测", ic: "events", g: "智能检测" },
  { sec: "ai", label: "AI 检测", ic: "search" },
  { sec: "face", label: "人脸识别", ic: "user" },
  { sec: "stream", label: "播放与码流", ic: "play", g: "媒体与集成" },
  { sec: "look", label: "外观", ic: "sun" },
  { sec: "rtsp", label: "RTSP 取流", ic: "export" },
  { sec: "hook", label: "通知与 MQTT", ic: "alert" },
  { sec: "share", label: "共享与接入", ic: "live" },
  { sec: "xiaomi", label: "小米账号", ic: "user", g: "设备与账户" },
  { sec: "acct", label: "账号与安全", ic: "user" },
  { sec: "ops", label: "运维与健康", ic: "alert", g: "系统维护" },
  { sec: "maint", label: "备份与诊断", ic: "disk" },
  { sec: "about", label: "关于", ic: "check" },
];

const SECTION_ALIAS = {
  sched: "plan",
  ui: "look",
  notify: "hook",
  account: "acct",
};

const SECTIONS = {
  rec: renderRec,
  plan: renderPlan,
  motion: renderMotion,
  ai: renderAI,
  face: renderFace,
  stream: renderStream,
  look: renderLook,
  rtsp: renderRTSP,
  hook: renderHook,
  share: renderShare,
  xiaomi: renderXiaomi,
  acct: renderAcct,
  ops: renderOps,
  maint: renderMaint,
  about: renderAbout,
};

function resolveSec(raw) {
  const k = SECTION_ALIAS[raw] || raw;
  return SECTIONS[k] ? k : "rec";
}

export async function render(root, query = {}) {
  root.innerHTML = `
    <div class="page-head">
      <div><h2>设置</h2><p class="sub">每个分区改完都要点该分区右下角的保存按钮才会生效；保存前会校验，越界的值会指出具体字段，不会静默归零。</p></div>
    </div>
    <div class="set">
      <nav class="set-nav" id="setNav" aria-label="设置分区">
        ${NAV.map((n, i) => `${n.g ? `<div class="set-group">${esc(n.g)}</div>` : ""}<a href="#/settings?sec=${n.sec}" data-sec="${n.sec}" class="${i === 0 ? "on" : ""}">${icon(n.ic)}<span>${n.label}</span></a>`).join("")}
      </nav>
      <div class="set-body" id="setBody"><div class="spin-row"><div class="spinner"></div>加载中…</div></div>
    </div>`;

  const body = root.querySelector("#setBody");
  const state = {
    cfg: null,
    tok: null,
    cams: { cameras: [] },
    ai: null,
    store: null,
    hk: null,
  };

  try {
    const [cfg, tok, cams, ai, store, hk] = await Promise.all([
      api("/api/settings"),
      api("/api/system/xiaomi").catch(() => null),
      api("/api/cameras").catch(() => ({ cameras: [] })),
      api("/api/ai/status").catch(() => null),
      api("/api/storage").catch(() => null),
      api("/api/maintenance/housekeeping").catch(() => null),
    ]);
    state.cfg = cfg;
    state.tok = tok;
    state.cams = cams;
    state.ai = ai;
    state.store = store;
    state.hk = hk;
    S.cfg = cfg;
  } catch (e) {
    body.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
    return;
  }

  const lenses = () => (state.cams.cameras || []).flatMap((c) => (c.lenses || []).map((l) => ({ cam: c, lens: l })));

  async function save(patch, note) {
    try {
      const r = await api("/api/settings", { method: "PUT", body: patch });
      S.cfg = r.settings || S.cfg;
      state.cfg = r.settings || state.cfg;
      const changed = r.changed && Object.keys(r.changed).length;
      toast(
        note || (r.restart_needed
          ? `已保存${changed ? `（${changed} 项变更）` : ""}，服务正在重启（约 3 秒后生效）`
          : "已保存并立即生效"),
        r.restart_needed ? "warn" : "ok",
        2600,
      );
      return true;
    } catch (e) {
      toast(e.message, "err", 4000);
      return false;
    }
  }

  const num = (sel) => Number(body.querySelector(sel).value);
  const txt = (sel) => body.querySelector(sel).value.trim();
  const chk = (sel) => body.querySelector(sel).checked;
  const saveBtn = (id, fn) => {
    const el = body.querySelector(id);
    if (el) el.onclick = fn;
  };

  let current = "rec";
  let cleanups = [];
  let activeQuery = query || {};

  function runCleanups() {
    while (cleanups.length) {
      const fn = cleanups.pop();
      try { fn(); } catch {}
    }
  }

  function makeCtx() {
    return {
      root,
      body,
      state,
      query: activeQuery,
      lenses,
      save,
      num,
      txt,
      chk,
      saveBtn,
      onCleanup: (fn) => { if (typeof fn === "function") cleanups.push(fn); },
      reloadCameras: async () => {
        state.cams = await api("/api/cameras").catch(() => state.cams);
        loadCameras(true).catch(() => {});
      },
      rerender: () => show(current, { replaceURL: false }),
      navigateSec: (sec, extra) => show(sec, { replaceURL: true, extra }),
    };
  }

  function show(rawSec, opts = {}) {
    const sec = resolveSec(rawSec);
    runCleanups();
    current = sec;
    if (opts.extra) activeQuery = { ...activeQuery, ...opts.extra, sec };
    root.querySelectorAll("#setNav a").forEach((a) => a.classList.toggle("on", a.dataset.sec === sec));
    const active = root.querySelector("#setNav a.on");
    if (active && active.scrollIntoView) active.scrollIntoView({ block: "nearest", inline: "nearest" });
    if (opts.replaceURL) {
      const qs = new URLSearchParams({ sec });
      if (sec === "ops" && activeQuery.tab) qs.set("tab", activeQuery.tab);
      history.replaceState(null, "", `#/settings?${qs.toString()}`);
    }
    SECTIONS[sec](makeCtx());
  }

  // Single navigation click handler (fixes the historical duplicate `#setNav.onclick`).
  root.querySelector("#setNav").onclick = (e) => {
    const a = e.target.closest("a[data-sec]");
    if (!a) return;
    e.preventDefault();
    show(a.dataset.sec, { replaceURL: true });
  };

  const hashQ = new URLSearchParams((location.hash.split("?")[1]) || "");
  const initialSec = (query && query.sec) || hashQ.get("sec") || "rec";
  activeQuery = {
    ...(query || {}),
    sec: resolveSec(initialSec),
    tab: (query && query.tab) || hashQ.get("tab") || "",
  };
  show(activeQuery.sec, { replaceURL: false });

  return () => {
    runCleanups();
    S.cfg = state.cfg;
  };
}
