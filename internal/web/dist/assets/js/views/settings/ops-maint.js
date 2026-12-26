// views/settings/ops-maint.js — Operations (`ops`), Backup & Diagnostics (`maint`),
// and About (`about`).
//
// `ops` consolidates the former top-level Operations view inside Settings with a
// clean 3-tab structure:
//   Tab 1 (`media`): Running status & media health (4 summary cards + 6-col desktop table / mobile card flow)
//   Tab 2 (`disks`): Storage & disk SMART (per-disk health cards + expandable SMART details)
//   Tab 3 (`audit`): Audit log (actor/action/range/query filters + `.table-wrap` table)
//
// `maint` retains alerts, backup/restore, reconcile, clip backfill, storage patrol,
// ring-buffer logs (`.table-wrap` replacing `.tbl-wrap`), and diagnostics bundle,
// without the misplaced `#sClipInv` fetch (now fixed in `storage.js`).

import { api, download, token } from "../../api.js";
import { esc, fmtT, fmtB, fmtAgo, fmtDate, startOfDay } from "../../util.js";
import { toast, confirmDialog, icon, empty } from "../../ui.js";
import { lensState } from "../../lensstate.js";

const OPS_TABS = [
  { k: "media", label: "运行与媒体健康" },
  { k: "disks", label: "磁盘 SMART" },
  { k: "audit", label: "审计日志" },
];

const AUDIT_RANGES = [
  { k: "", label: "全部时间" },
  { k: "1d", label: "今天" },
  { k: "7d", label: "近 7 天" },
  { k: "30d", label: "近 30 天" },
];

const DISK_HEALTH = {
  passed: { cls: "ok", text: "正常" },
  failing: { cls: "err", text: "即将故障" },
  unknown: { cls: "", text: "未知" },
};

function fmtAge(ms, now) {
  if (!ms) return "—";
  const d = Math.max(0, now - ms);
  if (d < 1000) return "刚刚";
  if (d < 60000) return Math.round(d / 1000) + " 秒前";
  if (d < 3600e3) return Math.round(d / 60000) + " 分钟前";
  return Math.round(d / 3600e3) + " 小时前";
}

function fmtDurSec(ms) {
  if (!ms || ms <= 0) return "—";
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m ${s % 60}s`;
  return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
}

// ---------------- 1. Operations (`ops`) ----------------

export function renderOps(ctx) {
  const { body, query, onCleanup } = ctx;
  const initTab = query && (query.tab === "disks" || query.tab === "audit" || query.tab === "media")
    ? query.tab
    : "media";

  const st = {
    tab: initTab,
    actor: "",
    action: "",
    q: "",
    range: "",
    entries: [],
    cursor: 0,
    done: false,
    loading: false,
    facets: { actions: [], actors: [] },
    facetsLoaded: false,
    forbidden: false,
    disks: [],
    smartctl: null,
    disksError: "",
  };

  let searchTimer = 0;
  onCleanup(() => { if (searchTimer) clearTimeout(searchTimer); });

  body.innerHTML = `
    <div class="card">
      <div class="card-head">
        <h3>运维与健康</h3>
        <div class="ops-head-ctl right">
          <div class="seg" id="opsTabs" role="tablist" aria-label="运维分组">
            ${OPS_TABS.map((t) => `<button type="button" role="tab" aria-selected="${t.k === st.tab}" data-tab="${t.k}" class="${t.k === st.tab ? "on" : ""}">${esc(t.label)}</button>`).join("")}
          </div>
          <button type="button" class="btn sm ghost" id="opsReload">${icon("refresh")}刷新</button>
        </div>
      </div>
      <div class="card-body" id="opsBody"></div>
    </div>`;

  const opsBody = body.querySelector("#opsBody");

  body.querySelector("#opsTabs").addEventListener("click", (e) => {
    const btn = e.target.closest("button[data-tab]");
    if (!btn || btn.dataset.tab === st.tab) return;
    st.tab = btn.dataset.tab;
    body.querySelectorAll("#opsTabs button").forEach((b) => {
      const on = b.dataset.tab === st.tab;
      b.classList.toggle("on", on);
      b.setAttribute("aria-selected", String(on));
    });
    history.replaceState(null, "", `#/settings?sec=ops&tab=${st.tab}`);
    draw();
  });

  body.querySelector("#opsReload").onclick = () => {
    if (st.tab === "audit") {
      st.facetsLoaded = false;
      st.entries = [];
      st.cursor = 0;
      st.done = false;
      loadAudit(true);
    } else if (st.tab === "media") {
      loadMedia();
    } else {
      loadDisks();
    }
  };

  function draw() {
    if (st.tab === "media") drawMedia();
    else if (st.tab === "disks") drawDisks();
    else drawAudit();
  }

  // ---- Tab 1: Running status & media health ----
  function drawMedia() {
    opsBody.innerHTML = `
      <p class="field-help mb-3">「最近写入」看录像进程最后一次真正写入分段的时间；「关键帧」是最近 IDR 距今时间，超过数秒说明上游卡顿或掉帧。</p>
      <div id="opsMediaSummary" class="ops-kpi-grid mb-3"></div>
      <div id="opsMediaList"><div class="spin-row"><div class="spinner"></div>读取媒体健康…</div></div>`;
    loadMedia();
  }

  async function loadMedia() {
    const sumEl = opsBody.querySelector("#opsMediaSummary");
    const listEl = opsBody.querySelector("#opsMediaList");
    if (!listEl || !sumEl) return;
    let d;
    try {
      d = await api("/api/cameras/health");
    } catch (e) {
      sumEl.innerHTML = "";
      listEl.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
      return;
    }
    if (!opsBody.contains(listEl)) return;
    const rep = (d && d.report) || {};
    const now = rep.at_ms || Date.now();
    const cams = rep.cameras || [];
    const storageOk = !(rep.storage && rep.storage.ok === false);

    let camTotal = cams.length;
    let camOnline = 0;
    let camStandby = 0;
    let lensTotal = 0;
    let lensNormal = 0;
    let lensIssue = 0;
    let totalViewers = 0;
    let stalledViewers = 0;
    let totalDrops = 0;

    const items = [];
    for (const c of cams) {
      if (c.online) camOnline++;
      else if (c.policy_idle === true) camStandby++;
      totalViewers += c.viewers || 0;
      stalledViewers += c.viewers_stalled || 0;

      const camBadges = [
        c.online ? `<span class="badge dot ok">在线</span>`
          : c.policy_idle === true ? `<span class="badge">按策略待机</span>`
            : `<span class="badge dot err">离线</span>`,
        c.recovery_stage === "recovery_failed"
          ? `<span class="badge dot err">画面恢复失败</span>`
          : c.recovery_stage === "recovering"
            ? `<span class="badge dot warn">正在恢复（第 ${c.recovery_attempt || 0} 次）</span>`
            : (c.stalled || c.video_stalled) ? `<span class="badge dot warn">画面停滞</span>` : "",
      ].filter(Boolean).join(" ");

      const camSub = [
        c.frames ? `${c.frames} 帧` : "",
        c.last_frame_ms ? `帧 ${fmtAge(c.last_frame_ms, now)}` : "",
        c.reconnects ? `重连 ${c.reconnects}` : "",
        c.audio_active ? "音频到达" : "",
      ].filter(Boolean).join(" · ");

      const outageText = c.outage_ms > 0
        ? fmtDurSec(c.outage_ms)
        : c.down_ms > 0 ? fmtDurSec(c.down_ms) : "—";

      const keyAge = c.keyframe_age_ms >= 0 ? `${Math.round(c.keyframe_age_ms / 1000)}s` : "—";
      const lenses = c.lenses || [];
      if (!lenses.length) {
        items.push({
          camName: c.name || c.id,
          camId: c.id,
          lensLabel: "无可用镜头",
          stateHtml: `<span class="badge">无镜头</span>`,
          mode: "",
          writeText: "—",
          keyText: keyAge,
          segDrops: "0 / 0",
          dropErr: 0,
          viewText: c.viewers ? String(c.viewers) : "—",
          outageText,
          camBadges,
          camSub,
          firstOfCam: true,
        });
        continue;
      }

      lenses.forEach((l, i) => {
        lensTotal++;
        totalDrops += (l.dropped || 0);
        const ls = lensState(null, l, { loaded: true, storageOk, now });
        if (ls.tone === "ok") lensNormal++;
        else if (ls.tone === "err" || ls.tone === "warn") lensIssue++;

        const badgeCls = ls.tone === "ok" ? "badge dot ok"
          : ls.tone === "warn" ? "badge dot warn"
            : ls.tone === "err" ? "badge dot err" : "badge";
        const lensSuffix = (l.lens || "").split("#")[1];
        items.push({
          camName: c.name || c.id,
          camId: c.id,
          lensLabel: lensSuffix ? `镜头 ${lensSuffix}` : (l.lens || ""),
          stateHtml: `<span class="${badgeCls}" title="${esc(ls.detail)}">${esc(ls.text)}</span>`,
          mode: l.mode || "",
          writeText: fmtAge(l.last_write_ms, now),
          keyText: i === 0 ? keyAge : "—",
          segDrops: `${l.segments || 0} 段 / 丢 ${l.dropped || 0}`,
          dropErr: l.segment_errors || 0,
          viewText: i === 0 && c.viewers
            ? `${c.viewers}${c.viewers_stalled ? ` (${c.viewers_stalled}卡)` : ""}`
            : "—",
          outageText: i === 0 ? outageText : "—",
          camBadges: i === 0 ? camBadges : "",
          camSub: i === 0 ? camSub : "",
          firstOfCam: i === 0,
        });
      });
    }

    const camOffline = camTotal - camOnline - camStandby;
    const onlineNote = camOffline === 0
      ? (camStandby ? `${camStandby} 台按策略待机（非故障）` : "全部在线")
      : `${camOffline} 台离线${camStandby ? ` · ${camStandby} 台按策略待机` : ""}`;
    // 4 summary cards
    sumEl.innerHTML = `
      <div class="ops-kpi">
        <span class="ops-kpi-k">在线设备</span>
        <strong class="ops-kpi-v mono">${camOnline} / ${camTotal}</strong>
        <span class="ops-kpi-s">${onlineNote}</span>
      </div>
      <div class="ops-kpi">
        <span class="ops-kpi-k">镜头录制健康</span>
        <strong class="ops-kpi-v mono">${lensNormal} / ${lensTotal}</strong>
        <span class="ops-kpi-s ${lensIssue ? "warn" : ""}">${lensIssue ? `${lensIssue} 路告警或异常` : "状态正常"}</span>
      </div>
      <div class="ops-kpi">
        <span class="ops-kpi-k">存储介质</span>
        <strong class="ops-kpi-v">${storageOk ? `<span class="badge dot ok">可写</span>` : `<span class="badge dot err">异常</span>`}</strong>
        <span class="ops-kpi-s">${totalDrops ? `累计丢帧 ${totalDrops}` : "无丢帧计数"}</span>
      </div>
      <div class="ops-kpi">
        <span class="ops-kpi-k">实时观看</span>
        <strong class="ops-kpi-v mono">${totalViewers}</strong>
        <span class="ops-kpi-s">${stalledViewers ? `${stalledViewers} 路卡顿` : "无卡顿观看者"}</span>
      </div>`;

    if (!cams.length) {
      listEl.innerHTML = empty("还没有配置相机。");
      return;
    }

    // 6-column desktop table (merged secondary details into sub-lines) + mobile card list
    const tableRows = items.map((it) => `<tr>
      <td>
        ${it.firstOfCam ? `<b>${esc(it.camName)}</b><div class="faint mono fs-11">${esc(it.camId)}</div>` : ""}
        <div class="dim fs-12">${esc(it.lensLabel)}</div>
      </td>
      <td>
        ${it.stateHtml}
        ${it.mode ? `<div class="faint fs-11">${esc(it.mode)}</div>` : ""}
      </td>
      <td class="mono">
        <div>${esc(it.writeText)}</div>
        <div class="faint fs-11">关键帧 ${esc(it.keyText)}</div>
      </td>
      <td class="mono">
        <div>${esc(it.segDrops)}</div>
        ${it.dropErr ? `<span class="badge dot err">错误 ${it.dropErr}</span>` : ""}
      </td>
      <td class="mono">
        <div>${esc(it.viewText)}</div>
        <div class="faint fs-11">掉线 ${esc(it.outageText)}</div>
      </td>
      <td>
        ${it.camBadges}
        ${it.camSub ? `<div class="faint mono fs-11">${esc(it.camSub)}</div>` : ""}
      </td>
    </tr>`).join("");

    const mobileCards = items.map((it) => `<article class="ops-m-card">
      <div class="ops-m-head">
        <div>
          <b>${esc(it.camName)}</b>
          <span class="dim fs-12"> · ${esc(it.lensLabel)}</span>
        </div>
        ${it.stateHtml}
      </div>
      <div class="ops-m-grid">
        <div><span class="faint fs-11">最近写入</span><div class="mono fs-12">${esc(it.writeText)}</div></div>
        <div><span class="faint fs-11">关键帧</span><div class="mono fs-12">${esc(it.keyText)}</div></div>
        <div><span class="faint fs-11">段 / 丢帧</span><div class="mono fs-12">${esc(it.segDrops)}</div></div>
        <div><span class="faint fs-11">观看 / 掉线</span><div class="mono fs-12">${esc(it.viewText)} · ${esc(it.outageText)}</div></div>
      </div>
      ${it.camBadges || it.camSub ? `<div class="ops-m-foot">${it.camBadges} <span class="faint mono fs-11">${esc(it.camSub)}</span></div>` : ""}
    </article>`).join("");

    listEl.innerHTML = `
      <div class="table-wrap ops-media-desktop">
        <table class="tbl tight">
          <thead><tr><th>相机 / 镜头</th><th>状态</th><th>写入 / 关键帧</th><th>分段 / 丢帧</th><th>观看 / 掉线</th><th>上游状态</th></tr></thead>
          <tbody>${tableRows}</tbody>
        </table>
      </div>
      <div class="ops-media-mobile">${mobileCards}</div>`;
  }

  // ---- Tab 2: Storage & Disk SMART ----
  function drawDisks() {
    opsBody.innerHTML = `
      <div id="opsDiskNote"></div>
      <div id="opsDiskList"><div class="spin-row"><div class="spinner"></div>读取磁盘 SMART…</div></div>`;
    loadDisks();
  }

  async function loadDisks() {
    const listEl = opsBody.querySelector("#opsDiskList");
    if (!listEl) return;
    try {
      const d = await api("/api/system/disks");
      st.disks = d.disks || [];
      st.smartctl = d.smartctl;
      st.disksError = "";
    } catch (e) {
      st.disksError = e.message;
    }
    drawDiskList();
  }

  function drawDiskList() {
    const listEl = opsBody.querySelector("#opsDiskList");
    const noteEl = opsBody.querySelector("#opsDiskNote");
    if (!listEl || !noteEl) return;
    if (st.disksError) {
      listEl.innerHTML = `<div class="msg err">${esc(st.disksError)}</div>`;
      return;
    }
    noteEl.innerHTML = st.smartctl === false
      ? `<div class="msg warn mb-3">容器内未检测到 <code>smartctl</code>：容量、型号和序列号仍准确，温度与 SMART 健康度不可读。</div>`
      : "";
    if (!st.disks.length) {
      listEl.innerHTML = empty("没找到物理磁盘（可能全都挂在虚拟设备上）。");
      return;
    }

    listEl.innerHTML = `<div class="smart-grid">${st.disks.map((d) => {
      const h = DISK_HEALTH[d.health] || DISK_HEALTH.unknown;
      const kind = d.removable ? "移动盘" : d.rotational ? "机械盘" : "固态盘";
      const days = d.power_on_hours > 0 ? `${Math.round(d.power_on_hours / 24)} 天` : "—";
      const hours = d.power_on_hours > 0 ? `${d.power_on_hours} 小时` : "—";
      const tempText = d.temperature > 0 ? `${d.temperature} °C` : "—";
      const tempWarn = d.temperature >= 55 ? "err" : d.temperature >= 48 ? "warn" : "";
      const realloc = d.smartctl ? (d.reallocated ?? "—") : "—";
      const reallocWarn = d.smartctl && d.reallocated > 0 ? "err" : "";

      return `<article class="smart-card">
        <div class="smart-head">
          <div class="smart-title">
            <b class="mono">${esc(d.name)}</b>
            <span class="badge">${esc(kind)}</span>
          </div>
          <span class="badge dot ${h.cls}">${h.text}</span>
        </div>
        <div class="smart-model">${esc(d.model || "未知型号")} · <span class="mono">${fmtB(d.size_bytes)}</span></div>
        <div class="smart-metrics">
          <div class="smart-metric">
            <span class="smart-metric-k">温度</span>
            <strong class="smart-metric-v mono ${tempWarn}">${esc(tempText)}</strong>
          </div>
          <div class="smart-metric">
            <span class="smart-metric-k">通电时长</span>
            <strong class="smart-metric-v mono">${esc(days)}</strong>
          </div>
          <div class="smart-metric">
            <span class="smart-metric-k">重分配扇区</span>
            <strong class="smart-metric-v mono ${reallocWarn}">${esc(String(realloc))}</strong>
          </div>
        </div>
        ${d.reason ? `<div class="msg ${h.cls === "err" ? "err" : "warn"} mt-2">${esc(d.reason)}</div>` : ""}
        <details class="smart-details">
          <summary>只读详细 SMART 信息</summary>
          <div class="kv mt-2">
            <dt>设备节点</dt><dd class="mono">${esc(d.name)}</dd>
            <dt>序列号</dt><dd class="mono">${esc(d.serial || "—")}</dd>
            <dt>容量</dt><dd class="mono">${fmtB(d.size_bytes)} (${d.size_bytes || 0} B)</dd>
            <dt>通电小时</dt><dd class="mono">${esc(hours)}</dd>
            <dt>SMART 采集</dt><dd>${d.smartctl ? "smartctl 已读取" : "未读取"}</dd>
          </div>
        </details>
      </article>`;
    }).join("")}</div>`;
  }

  // ---- Tab 3: Audit log ----
  function sinceMS() {
    if (st.range === "1d") return startOfDay(Date.now());
    if (st.range === "7d") return Date.now() - 7 * 86400e3;
    if (st.range === "30d") return Date.now() - 30 * 86400e3;
    return 0;
  }

  function drawAudit() {
    opsBody.innerHTML = `
      <div class="toolbar mb-3">
        <label class="toolbar-field"><span>操作者</span>
          <select id="opsActor" class="select-sm"><option value="">全部</option></select>
        </label>
        <label class="toolbar-field"><span>动作</span>
          <select id="opsAction" class="select-sm"><option value="">全部</option></select>
        </label>
        <label class="toolbar-field"><span>时间</span>
          <select id="opsRange" class="select-sm">
            ${AUDIT_RANGES.map((r) => `<option value="${r.k}" ${r.k === st.range ? "selected" : ""}>${esc(r.label)}</option>`).join("")}
          </select>
        </label>
        <label class="toolbar-field grow"><span>关键词</span>
          <input id="opsQuery" type="search" placeholder="动作或详情里包含…" value="${esc(st.q)}">
        </label>
      </div>
      <div id="opsAuditList"><div class="spin-row"><div class="spinner"></div>加载审计日志…</div></div>`;

    const actorSel = opsBody.querySelector("#opsActor");
    const actionSel = opsBody.querySelector("#opsAction");
    const rangeSel = opsBody.querySelector("#opsRange");
    const qInput = opsBody.querySelector("#opsQuery");

    actorSel.onchange = () => { st.actor = actorSel.value; reloadAudit(); };
    actionSel.onchange = () => { st.action = actionSel.value; reloadAudit(); };
    rangeSel.onchange = () => { st.range = rangeSel.value; reloadAudit(); };
    qInput.oninput = () => {
      clearTimeout(searchTimer);
      searchTimer = setTimeout(() => { st.q = qInput.value.trim(); reloadAudit(); }, 250);
    };

    fillFacets();
    if (st.entries.length) drawEntries();
    else loadAudit(true);
  }

  function reloadAudit() {
    st.entries = [];
    st.cursor = 0;
    st.done = false;
    loadAudit(true);
  }

  async function fillFacets() {
    if (st.facetsLoaded) {
      applyFacetOptions();
      return;
    }
    st.facetsLoaded = true;
    try {
      const d = await api("/api/audit/facets");
      st.facets = { actions: d.actions || [], actors: d.actors || [] };
    } catch (e) {
      if (e.status === 403) {
        st.forbidden = true;
        const list = opsBody.querySelector("#opsAuditList");
        if (list) list.innerHTML = empty("审计日志只有管理员能看。");
        return;
      }
      return;
    }
    applyFacetOptions();
  }

  function applyFacetOptions() {
    const actorSel = opsBody.querySelector("#opsActor");
    const actionSel = opsBody.querySelector("#opsAction");
    if (actorSel) {
      actorSel.innerHTML = `<option value="">全部</option>`
        + st.facets.actors.map((a) => `<option value="${esc(a)}" ${a === st.actor ? "selected" : ""}>${esc(a)}</option>`).join("");
    }
    if (actionSel) {
      actionSel.innerHTML = `<option value="">全部</option>`
        + st.facets.actions.map((a) => `<option value="${esc(a.action)}" ${a.action === st.action ? "selected" : ""}>${esc(a.action)} (${a.count})</option>`).join("");
    }
  }

  async function loadAudit(reset) {
    if (st.loading || st.forbidden) return;
    st.loading = true;
    const qs = new URLSearchParams({ limit: "100" });
    if (st.actor) qs.set("actor", st.actor);
    if (st.action) qs.set("action", st.action);
    if (st.q) qs.set("q", st.q);
    const since = sinceMS();
    if (since) qs.set("since", String(since));
    if (!reset && st.cursor) qs.set("before", String(st.cursor));

    try {
      const d = await api("/api/audit?" + qs.toString());
      const rows = d.entries || [];
      st.entries = reset ? rows : st.entries.concat(rows);
      st.cursor = d.next_before || 0;
      st.done = !d.next_before;
    } catch (e) {
      st.loading = false;
      const list = opsBody.querySelector("#opsAuditList");
      if (list) list.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
      return;
    }
    st.loading = false;
    drawEntries();
  }

  function drawEntries() {
    const list = opsBody.querySelector("#opsAuditList");
    if (!list) return;
    if (!st.entries.length) {
      list.innerHTML = empty("这段时间没有操作记录。");
      return;
    }
    list.innerHTML = `
      <div class="table-wrap scroll">
        <table class="tbl tight">
          <thead><tr><th>时间</th><th>操作者</th><th>动作</th><th>详情</th><th>来源</th></tr></thead>
          <tbody>
            ${st.entries.map((e) => `<tr>
              <td class="mono dim nowrap" title="${esc(fmtT(e.ts_ms))}">${esc(fmtAgo(e.ts_ms))}</td>
              <td>${esc(e.actor)}</td>
              <td class="mono">${esc(e.action)}</td>
              <td class="dim">${esc(e.detail || "—")}</td>
              <td class="mono dim">${esc(e.ip || "—")}</td>
            </tr>`).join("")}
          </tbody>
        </table>
      </div>
      <div class="row mt-3">
        ${st.done ? '<span class="dim fs-12">已经到最早一条了。</span>' : `<button class="btn sm ghost" id="opsMore">加载更多</button>`}
      </div>`;

    const more = list.querySelector("#opsMore");
    if (more) more.onclick = () => { more.disabled = true; loadAudit(false); };
  }

  draw();
}

// ---------------- 2. Backup & Diagnostics (`maint`) ----------------

export function renderMaint(ctx) {
  const { body, lenses } = ctx;

  body.innerHTML = `
    <div class="card" id="alerts">
      <div class="card-head"><h3>运行告警</h3><span class="sub right">离线、磁盘、录像中断</span></div>
      <div class="card-body">
        <p class="field-help">后台每 30 秒评估一次：相机掉线超过 1 分钟、录像盘可用低于 5%，以及某路画面超过 45 秒没有写进录像（实测 45–75 秒内报警）。恢复后自动关闭；打开 ntfy 或 Telegram 后同步推送手机。</p>
        <div class="chips mt-3">
          <button class="btn sm" id="alRefresh">${icon("refresh")}刷新</button>
          <label class="toolbar-field"><span>范围</span>
            <select id="alScope" class="select-sm">
              <option value="1">只看未恢复</option>
              <option value="0">全部（含已恢复）</option>
            </select>
          </label>
          <span class="sub" id="alSummary">正在读取…</span>
        </div>
        <div id="alBody"></div>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>备份</h3><span class="sub right">数据库快照 + 配置文件</span></div>
      <div class="card-body">
        <p class="field-help">导出为 tar.gz：<code>manifest.json</code> + <code>config.yaml</code> + <code>kanjia.db</code>（SQLite <code>VACUUM INTO</code> 一致快照，不中断录像）。建议升级或大改配置前下载一份。</p>
        <div class="chips mt-3"><button class="btn primary" id="bkExport">${icon("download")}下载备份</button></div>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>恢复</h3><span class="sub right">先校验，再替换</span></div>
      <div class="card-body">
        <p class="field-help">上传备份包后会先校验 manifest、数据库和配置；通过则暂存并重启服务替换，旧文件自动保存到 <code>data/backup/pre-restore-&lt;时间&gt;/</code>。</p>
        <div class="chips mt-3">
          <input type="file" id="rsFile" accept=".gz,.tgz,application/gzip">
          <button class="btn danger" id="rsGo">${icon("refresh")}上传并恢复</button>
        </div>
        <div class="msg mt-2" id="rsMsg"></div>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>录像索引对账</h3><span class="sub right">磁盘上的文件 vs 数据库</span></div>
      <div class="card-body">
        <p class="field-help">录像先落盘再写索引；写索引失败的文件回放看不到、保留策略也删不掉。对账会把这类文件补进索引并清理失效记录，每小时自动跑一次。</p>
        <div class="kv tight-kv mt-3" id="rcLast"><dt>上次对账</dt><dd>还没有跑过</dd></div>
        <div class="chips mt-3">
          <button class="btn" id="rcDry">${icon("search")}检查</button>
          <button class="btn primary" id="rcGo">${icon("refresh")}立即对账</button>
        </div>
        <div class="msg mt-2" id="rcMsg"></div>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>事件短片补齐</h3><span class="sub right">历史事件有录像素材但还没有短片</span></div>
      <div class="card-body">
        <p class="field-help">补齐按事件时间找真实覆盖的录像段，用 <code>-c copy</code> 补切，不重新编码、不覆盖已有短片。先只读检查再确认补齐同一范围。</p>
        <div class="chips mt-3">
          <button class="btn" id="clDry">${icon("search")}看看缺多少</button>
          <button class="btn primary" id="clGo" disabled>${icon("download")}确认补齐所选范围</button>
        </div>
        <div class="dim fs-12 mt-2" id="clPlan"></div>
        <div class="msg mt-2" id="clMsg"></div>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>存储巡检</h3><span class="sub right">缺口、覆盖与索引一致性</span></div>
      <div class="card-body">
        <p class="field-help">只读巡检每路录像的覆盖与缺口，不会删除任何文件。</p>
        <div class="toolbar mt-3">
          <label class="toolbar-field"><span>范围</span>
            <select id="ptDays" class="select-sm">
              <option value="1">最近 24 小时</option>
              <option value="7" selected>最近 7 天</option>
              <option value="14">最近 14 天</option>
              <option value="30">最近 30 天</option>
            </select>
          </label>
          <button class="btn" id="ptGo">${icon("search")}开始巡检</button>
        </div>
        <div class="msg mt-2" id="ptMsg"></div>
        <div id="ptBody"></div>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>运行日志</h3><span class="sub right">进程内最近 2000 行 · 按天落盘保留 7 天</span></div>
      <div class="card-body">
        <p class="field-help">容器重建会清空 <code>docker logs</code>，这份副本不会。默认只看警告及以上。</p>
        <div class="toolbar mt-3">
          <label class="toolbar-field"><span>级别</span>
            <select id="lgLevel" class="select-sm">
              <option value="warn" selected>警告及以上</option>
              <option value="error">仅错误</option>
              <option value="info">全部</option>
            </select>
          </label>
          <label class="toolbar-field grow"><span>搜索</span>
            <input id="lgQ" type="search" placeholder="camera / 400 / upstream">
          </label>
          <button class="btn sm" id="lgGo">${icon("refresh")}刷新</button>
          <span class="sub" id="lgSum">正在读取…</span>
        </div>
        <div id="lgBody" class="mt-3"></div>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>诊断包</h3><span class="sub right">脱敏后的现场信息</span></div>
      <div class="card-body">
        <p class="field-help">包含版本/运行信息、脱敏设置、ffmpeg 与硬件编码探测、目录可写性、RTSP 连通性与最近 200 条审计。</p>
        <div class="chips mt-3"><button class="btn" id="dgExport">${icon("export")}下载诊断包</button></div>
      </div>
    </div>`;

  const stamp = () => {
    const d = new Date();
    const p = (n) => String(n).padStart(2, "0");
    return `${d.getFullYear()}${p(d.getMonth() + 1)}${p(d.getDate())}-${p(d.getHours())}${p(d.getMinutes())}`;
  };
  body.querySelector("#bkExport").onclick = () => download("/api/backup", `kanjia-backup-${stamp()}.tar.gz`);
  body.querySelector("#dgExport").onclick = () => download("/api/diagnostics", `kanjia-diag-${stamp()}.tar.gz`);

  // Ring-buffer logs (viewer gets 403 -> hide card)
  const lgCard = body.querySelector("#lgBody").closest(".card");
  const lgWhen = (s) => {
    const d = new Date(s);
    const p = (n) => String(n).padStart(2, "0");
    return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
  };
  const loadLogs = async () => {
    const level = body.querySelector("#lgLevel").value;
    const q = body.querySelector("#lgQ").value.trim();
    const sum = body.querySelector("#lgSum");
    const box = body.querySelector("#lgBody");
    sum.textContent = "正在读取…";
    try {
      const r = await api(`/api/logs?level=${level}&limit=200${q ? `&q=${encodeURIComponent(q)}` : ""}`);
      if (!body.contains(box)) return;
      const c = r.counts || {};
      sum.textContent = `${r.count} 条 · 启动以来 信息 ${c.info || 0} / 警告 ${c.warn || 0} / 错误 ${c.error || 0}`;
      if (!r.entries.length) {
        box.innerHTML = `<p class="empty">这个级别下没有记录。</p>`;
        return;
      }
      box.innerHTML = `<div class="table-wrap scroll"><table class="tbl tight">
        <thead><tr><th>时间</th><th>级别</th><th>内容</th></tr></thead><tbody>
        ${r.entries.map((e) => `<tr>
          <td class="mono nowrap">${lgWhen(e.time)}</td>
          <td><span class="badge ${e.level === "ERROR" ? "err" : e.level === "WARN" ? "warn" : "ok"}">${esc(e.level)}</span></td>
          <td>${esc(e.msg)}${e.fields ? ` <span class="sub mono">${esc(Object.keys(e.fields).sort().map((k) => `${k}=${e.fields[k]}`).join(" "))}</span>` : ""}</td>
        </tr>`).join("")}
        </tbody></table></div>`;
    } catch (err) {
      if (/read_only|403/.test(err.message) && lgCard) {
        lgCard.classList.add("hide");
        return;
      }
      if (body.contains(box)) {
        sum.textContent = err.message;
        box.innerHTML = "";
      }
    }
  };
  body.querySelector("#lgGo").onclick = loadLogs;
  body.querySelector("#lgLevel").onchange = loadLogs;
  body.querySelector("#lgQ").onkeydown = (e) => { if (e.key === "Enter") loadLogs(); };
  loadLogs();

  // Reconcile
  const rcLine = (r) => {
    const box = body.querySelector("#rcLast");
    if (!box) return;
    if (!r) {
      box.innerHTML = "<dt>上次对账</dt><dd>还没有跑过</dd>";
      return;
    }
    box.innerHTML = `<dt>上次对账</dt><dd>${fmtDate(r.at_ms)} · 扫描 ${r.scanned} · 补录 ${r.indexed} · 清理 ${r.deleted_rows} · 切片 ${r.deleted_clips || 0}</dd>`;
  };
  const rcRun = async (dry) => {
    const msg = body.querySelector("#rcMsg");
    const btns = [body.querySelector("#rcDry"), body.querySelector("#rcGo")];
    btns.forEach((b) => { b.disabled = true; });
    msg.className = "msg mt-2";
    msg.textContent = dry ? "检查中…" : "对账中…";
    try {
      const r = await api("/api/maintenance/reconcile", { method: "POST", body: { dry_run: dry }, timeout: 180000 });
      rcLine(r.last);
      const res = r.result || {};
      msg.className = "msg ok mt-2";
      const extra = `切片 ${res.deleted_clips || 0} 个孤儿 / ${res.cleared_clips || 0} 条失效引用`;
      msg.textContent = dry
        ? `会补录 ${res.indexed} 个文件（${fmtB(res.bytes || 0)}），清理 ${res.deleted_rows} 条失效段记录、${extra}，跳过 ${res.skipped} 个正在写入的。`
        : `已补录 ${res.indexed} 个文件（${fmtB(res.bytes || 0)}），清理 ${res.deleted_rows} 条失效段记录、${extra}，用时 ${((res.took_ms || 0) / 1000).toFixed(1)}s。`;
    } catch (e) {
      msg.className = "msg err mt-2";
      msg.textContent = e.message || "对账失败";
    } finally {
      btns.forEach((b) => { b.disabled = false; });
    }
  };
  body.querySelector("#rcDry").onclick = () => rcRun(true);
  body.querySelector("#rcGo").onclick = () => rcRun(false);
  api("/api/maintenance/reconcile").then((r) => rcLine(r.last)).catch(() => {});

  // Event clip backfill
  let clipPlan = "";
  const clMsg = body.querySelector("#clMsg");
  const clPlanEl = body.querySelector("#clPlan");
  const clDryBtn = body.querySelector("#clDry");
  const clGoBtn = body.querySelector("#clGo");
  const clRun = async (dry) => {
    if (!dry && !clipPlan) {
      clMsg.className = "msg err mt-2";
      clMsg.textContent = "请先点「看看缺多少」做只读预检，再确认补齐同一范围。";
      return;
    }
    const btns = [clDryBtn, clGoBtn];
    btns.forEach((b) => { b.disabled = true; });
    clMsg.className = "msg mt-2";
    clMsg.textContent = dry ? "只读预检中…" : "补齐中…（按事件逐条切，可能要一会儿）";
    try {
      const payload = dry ? { dry_run: true, limit: 200 } : { plan_id: clipPlan, limit: 200 };
      const r = await api("/api/maintenance/clips", { method: "POST", body: payload, timeout: 300000 });
      const res = r.result || {};
      clMsg.className = "msg ok mt-2";
      const parts = [];
      if (dry) {
        clipPlan = res.plan_id || "";
        clPlanEl.textContent = clipPlan
          ? `预检计划 ${clipPlan}：扫描 ${res.scanned || 0} 条候选事件，其中可完整补切 ${res.recoverable || 0} 条、可部分补切 ${res.partial || 0} 条；确认后只对同一范围执行（计划 10 分钟内有效）。`
          : "没有需要补齐的候选事件。";
        parts.push(`待检查 ${res.candidates || 0} 条`);
        if (res.recoverable) parts.push(`可完整补切 ${res.recoverable} 条`);
        if (res.partial) parts.push(`可部分补切 ${res.partial} 条`);
        if (res.pending) parts.push(`等待录像段闭合 ${res.pending} 条`);
        if (res.unavailable) parts.push(`确认无原始素材 ${res.unavailable} 条`);
        if (res.unknown) parts.push(`状态未知 ${res.unknown} 条`);
        if (res.failed) parts.push(`查询失败 ${res.failed} 条`);
        clMsg.textContent = parts.join("，") + "（只读预检）。";
      } else {
        clipPlan = "";
        clPlanEl.textContent = "";
        parts.push(`补出完整短片 ${res.made || 0} 个、节选 ${res.partial || 0} 个（${fmtB(res.bytes || 0)}）`);
        if (res.failed) parts.push(`失败 ${res.failed} 条`);
        if (res.unavailable) parts.push(`无原始素材 ${res.unavailable} 条`);
        if (res.pending) parts.push(`等待中 ${res.pending} 条`);
        clMsg.textContent = parts.join("，") + `，用时 ${((res.took_ms || 0) / 1000).toFixed(1)}s。`;
      }
      if (res.errors && res.errors.length) clMsg.textContent += ` 首个错误：${res.errors[0]}`;
    } catch (e) {
      clMsg.className = "msg err mt-2";
      clMsg.textContent = e.message || "补齐失败";
      if (e.code === "plan_expired" || (e.message || "").includes("过期")) {
        clipPlan = "";
        clPlanEl.textContent = "计划已过期，请重新点「看看缺多少」。";
      }
    } finally {
      clDryBtn.disabled = false;
      clGoBtn.disabled = !clipPlan;
    }
  };
  clDryBtn.onclick = () => clRun(true);
  clGoBtn.onclick = () => clRun(false);

  // Storage patrol
  const ptRun = async () => {
    const msg = body.querySelector("#ptMsg");
    const box = body.querySelector("#ptBody");
    const btn = body.querySelector("#ptGo");
    const days = Number(body.querySelector("#ptDays").value) || 7;
    btn.disabled = true;
    msg.className = "msg mt-2";
    msg.textContent = "巡检中…（要扫录像目录，录像多时十几秒）";
    box.innerHTML = "";
    try {
      const r = await api(`/api/maintenance/patrol?days=${days}`, { timeout: 180000 });
      const res = r.result || {};
      msg.className = "msg ok mt-2";
      const pct = (res.coverage_pct || 0).toFixed(1);
      msg.textContent = `最近 ${res.days} 天：${res.segments} 段 / ${fmtB(res.bytes || 0)}，平均覆盖 ${pct}%；磁盘上 ${res.orphan_files} 个文件没入库，索引里 ${res.missing_files} 条找不到文件，${res.zero_byte_files} 个空文件。用时 ${((res.took_ms || 0) / 1000).toFixed(1)}s。`;
      if (!(res.lenses || []).length) {
        box.innerHTML = `<p class="field-help mt-2">这段时间没有任何录像段。</p>`;
        return;
      }
      const names = new Map(lenses().map((p) => [p.lens.id, p.lens.name]));
      const hm = (ms) => { const d = new Date(ms); const p = (n) => String(n).padStart(2, "0"); return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`; };
      const rows = res.lenses.map((l) => {
        const cover = ((l.covered_ms || 0) / (res.to_ms - res.from_ms) * 100).toFixed(1);
        const gaps = l.gaps || [];
        const top = gaps.slice(0, 3).map((g) => `${hm(g.from_ms)}–${hm(g.to_ms)}（${g.minutes} 分）`).join("<br>");
        const more = gaps.length > 3 ? `<br><span class="hint">另有 ${gaps.length - 3} 处</span>` : "";
        const gapCell = gaps.length ? top + more : `<span class="badge ok">无缺口</span>`;
        return `<tr><td>${esc(names.get(l.lens_id) || l.lens_id)}</td>
          <td class="num">${cover}%</td>
          <td class="num">${l.segments}</td>
          <td class="num">${fmtB(l.bytes || 0)}</td>
          <td class="fs-12">${gapCell}</td></tr>`;
      }).join("");
      box.innerHTML = `<div class="table-wrap mt-3"><table class="tbl">
        <thead><tr><th>镜头</th><th class="num">覆盖</th><th class="num">段数</th><th class="num">大小</th><th>缺口（最长的几处）</th></tr></thead>
        <tbody>${rows}</tbody></table></div>`;
    } catch (e) {
      msg.className = "msg err mt-2";
      msg.textContent = e.message || "巡检失败";
    } finally {
      btn.disabled = false;
    }
  };
  body.querySelector("#ptGo").onclick = ptRun;

  // Alerts
  const alLoad = async () => {
    const sum = body.querySelector("#alSummary");
    const box = body.querySelector("#alBody");
    const scope = body.querySelector("#alScope").value;
    const openOnly = scope !== "0";
    try {
      const r = await api(`/api/alerts?open=${openOnly ? 1 : 0}&limit=50`);
      if (!body.contains(box)) return;
      const list = r.alerts || [];
      const labels = r.labels || {};
      if (!list.length) {
        sum.textContent = openOnly ? "当前没有未处理的告警" : "还没有任何告警记录";
        box.innerHTML = openOnly
          ? `<p class="field-help mt-2">相机在线、录像盘充足、每路都在正常写入。</p>`
          : `<p class="field-help mt-2">这台机器还没有触发过告警。</p>`;
        return;
      }
      sum.textContent = openOnly ? `${list.length} 条未处理` : `${list.length} 条记录`;
      const hm = (ms) => { const d = new Date(ms); const p = (n) => String(n).padStart(2, "0"); return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`; };
      const rows = list.map((a) => {
        const acked = a.ack_ms > 0;
        const resolved = a.resolved_ms > 0;
        const tail = resolved
          ? `<span class="badge ok">已恢复</span>`
          : (acked ? `<span class="badge ok">已确认</span>` : `<button class="btn sm ghost" data-ack="${a.id}">确认</button>`);
        return `<tr>
          <td>${esc(labels[a.kind] || a.kind)}</td>
          <td class="fs-12">${esc(a.detail || "")}${resolved && a.resolved_note ? ` <span class="hint">(${esc(a.resolved_note)})</span>` : ""}</td>
          <td class="num">${a.count}</td>
          <td class="fs-12 nowrap">${hm(a.last_ms)}</td>
          <td class="fs-12 nowrap">${resolved ? hm(a.resolved_ms) : `<span class="hint">进行中</span>`}</td>
          <td>${tail}</td>
        </tr>`;
      }).join("");
      box.innerHTML = `<div class="table-wrap mt-3"><table class="tbl">
        <thead><tr><th>类型</th><th>说明</th><th class="num">次数</th><th>最近</th><th>恢复</th><th></th></tr></thead>
        <tbody>${rows}</tbody></table></div>`;
      box.querySelectorAll("button[data-ack]").forEach((b) => {
        b.onclick = async () => {
          b.disabled = true;
          try { await api(`/api/alerts/${b.dataset.ack}/ack`, { method: "POST" }); await alLoad(); }
          catch (e) { b.disabled = false; toast(e.message, "err"); }
        };
      });
    } catch (e) {
      if (body.contains(sum)) sum.textContent = "读取失败：" + (e.message || e);
    }
  };
  body.querySelector("#alRefresh").onclick = alLoad;
  body.querySelector("#alScope").onchange = alLoad;
  alLoad();

  // Restore
  body.querySelector("#rsGo").onclick = async (e) => {
    const f = body.querySelector("#rsFile").files[0];
    const msg = body.querySelector("#rsMsg");
    if (!f) return toast("先选一个备份包", "err");
    const ok = await confirmDialog({
      title: "用这个备份覆盖当前数据？",
      text: `将上传 ${f.name}（${fmtB(f.size)}）。校验通过后服务会重启替换数据库与配置，当前文件会保留在 data/backup/ 下。`,
      okText: "上传并恢复",
      danger: true,
    });
    if (!ok) return;
    const btn = e.currentTarget;
    btn.disabled = true;
    msg.className = "msg mt-2";
    msg.textContent = "上传中…";
    try {
      const fd = new FormData();
      fd.append("file", f);
      const res = await fetch("/api/backup/restore", {
        method: "POST",
        headers: { Authorization: `Bearer ${token()}` },
        body: fd,
      });
      const j = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(j.error || `HTTP ${res.status}`);
      msg.className = "msg ok mt-2";
      msg.textContent = j.message || "已暂存，服务正在重启…";
      toast("恢复已排队，服务重启中", "warn", 4000);
      setTimeout(async () => {
        for (let i = 0; i < 30; i++) {
          try {
            const r = await fetch("/api/health");
            if (r.ok) { location.reload(); return; }
          } catch {}
          await new Promise((r) => setTimeout(r, 1000));
        }
        msg.textContent = "服务没有按时回来，请查看日志。";
      }, 2500);
    } catch (err) {
      msg.className = "msg err mt-2";
      msg.textContent = err.message;
      btn.disabled = false;
    }
  };
}

// ---------------- 3. About (`about`) ----------------

export async function renderAbout(ctx) {
  const { body } = ctx;
  let info = {};
  try { info = await api("/api/system/info"); } catch {}
  const c = info.counts || {};
  const vi = info.version && typeof info.version === "object" ? info.version : { version: info.version || "" };
  const verText = [vi.version, vi.commit && vi.commit !== "dev" ? `(${vi.commit})` : ""].filter(Boolean).join(" ");
  const upSec = info.uptime_sec || 0;
  const upText = upSec >= 3600 ? `${Math.floor(upSec / 3600)} 小时 ${Math.floor((upSec % 3600) / 60)} 分` : `${Math.floor(upSec / 60)} 分钟`;

  body.innerHTML = `<div class="card">
    <div class="card-head"><h3>关于 Kanjia</h3><span class="sub right mono">${esc(verText)}</span></div>
    <div class="card-body">
      <div class="kv">
        <dt>版本</dt><dd class="mono">${esc(verText)}</dd>
        <dt>运行时长</dt><dd>${upText}</dd>
        <dt>数据目录</dt><dd class="mono-block">${esc(info.data_dir || "")}</dd>
        <dt>数据库</dt><dd class="mono-block">${esc(info.db_path || "")} · ${fmtB(info.db_bytes || 0)}</dd>
        <dt>统计</dt><dd>${c.cameras || 0} 相机 · ${c.lenses || 0} 镜头 · ${c.segments || 0} 段录像 · ${c.events || 0} 事件</dd>
        <dt>小米源</dt><dd>${esc(info.xiaomi_source || "")} / ${esc(info.xiaomi_region || "")}</dd>
        <dt>MIoT 库</dt><dd>${info.miotlib_ready ? "已加载" : "未找到"}</dd>
        <dt>AI 模型</dt><dd>${info.ai_model_ready ? "已就绪" : "缺失"}</dd>
      </div>
    </div>
  </div>`;
}
