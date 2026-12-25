// views/settings/intelligence.js — Motion detection (`motion`), AI detection (`ai`),
// and Face recognition (`face`).
//
// Upgrades:
// - Motion exclude-zone canvas & region-rule canvas read theme CSS tokens via `cssVar()`
//   and subscribe to `window` `"kanjia:themechange"` for live dark/light redraws.
// - Cleans up live motion polling timer, abort controllers, object URLs, and theme listener
//   when leaving the section via `ctx.onCleanup(...)`.
// - Fixes broken `.zone-wrap` selector when no lenses exist (`#zEmpty` / `#rEmpty`).
// - Replaces invalid `icon("video")` with `icon("snap")` and legacy `.sel-sm` with `.select-sm`.
// - Wraps all tables in `.table-wrap`, migrates `.set-grid`/`.set-field` to `.form-grid`/`.field`,
//   and removes static inline styles.

import { api, mediaURL, token } from "../../api.js";
import { lensName } from "../../store.js";
import { esc, fmtAgo, fmtDate, cssVar } from "../../util.js";
import { toast, confirmDialog, modal, icon } from "../../ui.js";

const COCO = {
  0: "人", 1: "自行车", 2: "汽车", 3: "摩托车", 4: "飞机", 5: "公交车", 6: "火车",
  7: "卡车", 8: "船", 9: "红绿灯", 10: "消防栓", 11: "停止标志", 12: "停车计时器",
  13: "长椅", 14: "鸟", 15: "猫", 16: "狗", 17: "马", 18: "羊", 19: "牛",
  20: "大象", 21: "熊", 22: "斑马", 23: "长颈鹿", 24: "背包", 25: "雨伞",
  26: "手提包", 27: "领带", 28: "行李箱", 39: "瓶子", 41: "杯子", 56: "椅子",
  57: "沙发", 58: "盆栽", 60: "餐桌", 62: "电视", 63: "笔记本", 64: "鼠标",
  66: "键盘", 67: "手机", 73: "书", 75: "花瓶",
};
const classLabel = (c) => COCO[c] || `类别 ${c}`;
const COCO_EN = {
  0: "person", 1: "bicycle", 2: "car", 3: "motorcycle", 5: "bus", 7: "truck",
  14: "bird", 15: "cat", 16: "dog", 17: "horse", 18: "sheep", 19: "cow",
  20: "elephant", 21: "bear", 22: "zebra", 23: "giraffe", 24: "backpack",
  26: "handbag", 28: "suitcase", 39: "bottle", 41: "cup", 56: "chair",
  57: "sofa", 58: "potted plant", 67: "cell phone",
};

const PRESETS = [
  { name: "低（只看大动作）", th: 0.02, cd: 60, cf: 2 },
  { name: "中（推荐）", th: 0.008, cd: 30, cf: 2 },
  { name: "高（树叶也会触发）", th: 0.004, cd: 15, cf: 1 },
];

function parseBlob(lens) {
  if (!lens || !lens.settings) return {};
  try { return JSON.parse(lens.settings) || {}; } catch { return {}; }
}

function rectsToMask(rects) {
  const mask = new Uint8Array(64);
  for (const r of rects || []) {
    const [x, y, w, h] = r;
    for (let by = 0; by < 8; by++) {
      for (let bx = 0; bx < 8; bx++) {
        const cx = (bx + 0.5) / 8;
        const cy = (by + 0.5) / 8;
        if (cx >= x && cx <= x + w && cy >= y && cy <= y + h) mask[by * 8 + bx] = 1;
      }
    }
  }
  return mask;
}

function maskToRects(mask) {
  const rects = [];
  for (let by = 0; by < 8; by++) {
    let bx = 0;
    while (bx < 8) {
      if (!mask[by * 8 + bx]) { bx++; continue; }
      const start = bx;
      while (bx < 8 && mask[by * 8 + bx]) bx++;
      rects.push([start / 8, by / 8, (bx - start) / 8, 1 / 8]);
    }
  }
  return rects;
}

// ---------------- 1. Motion ----------------

export function renderMotion(ctx) {
  const { body, state, lenses, save, num, chk, saveBtn, onCleanup } = ctx;
  const cfg = state.cfg;
  const list = lenses();

  body.innerHTML = `
    <div class="card">
      <div class="card-head"><h3>运动检测</h3><span class="sub right">16×16 格亮度差，跑在解码帧缩略图上（160×90）</span></div>
      <div class="card-body">
        <div class="chips mb-3">
          ${PRESETS.map((p, i) => `<button type="button" class="btn sm ghost" data-preset="${i}">${esc(p.name)}</button>`).join("")}
        </div>
        <div class="form-grid">
          <label class="field inline c6">
            <div><span>启用运动检测</span><p class="field-help">全局开关，单个镜头可在下方覆盖</p></div>
            <span class="sw"><input id="mOn" type="checkbox" ${cfg.motion_enabled ? "checked" : ""}></span>
          </label>
          <label class="field c6">
            <span>灵敏度阈值（越小越敏感）</span>
            <input id="mTh" type="number" step="0.001" min="0.002" max="0.5" value="${cfg.motion_threshold}">
            <span class="field-help">画面切成 16×16 共 256 格，阈值 = 亮度变化超过 6 级的格子占比。0.004 极敏感、0.008 常用、0.02 只抓大动作。</span>
          </label>
          <label class="field c4">
            <span>采样间隔（毫秒）</span>
            <input id="mIv" type="number" min="100" max="5000" step="100" value="${cfg.motion_interval_ms}">
            <span class="field-help">越小越灵敏，CPU 越高（500ms = 2fps）。</span>
          </label>
          <label class="field c4">
            <span>冷却时间（秒）</span>
            <input id="mCd" type="number" min="0" max="3600" value="${cfg.motion_cooldown_sec}">
            <span class="field-help">触发后这段时间内不再报。</span>
          </label>
          <label class="field c4">
            <span>连续确认帧数</span>
            <input id="mCf" type="number" min="1" max="10" value="${cfg.motion_confirm_frames}">
          </label>
        </div>
      </div>
      <div class="card-foot">
        <span class="grow"></span>
        <button class="btn primary" id="mSave">${icon("check")}保存</button>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>实时运动量</h3><span class="sub right">每 2 秒刷新，判断「没事件」是画面没动还是检测故障</span></div>
      <div class="table-wrap">
        <table class="tbl tight">
          <thead><tr><th>镜头</th><th class="num">最近分数</th><th class="num">变化格数</th><th class="num">累计帧</th><th>最近触发</th></tr></thead>
          <tbody id="mvBody"><tr><td colspan="5" class="dim">读取中…</td></tr></tbody>
        </table>
      </div>
      <div class="card-body">
        <p class="field-help">分数 = 变化格子占未屏蔽格子的比例；变化格数 ≥ 阈值×256 才会触发。站到镜头前走动一下，数字应立刻跳动。</p>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>排除区</h3><span class="sub right">在真实画面上圈出不想判定的地方</span></div>
      <div class="card-body">
        <div class="toolbar mb-2">
          <select id="zLens" class="select-sm">${list.map(({ cam, lens }) => `<option value="${esc(lens.id)}">${esc(cam.name)} · ${esc(lensName(lens.id))}</option>`).join("")}</select>
          <button class="btn sm ghost" id="zGrab">重新抓帧</button>
          <button class="btn sm ghost" id="zClear">清空</button>
          <button class="btn sm ghost" id="zAll">全选</button>
          <span class="grow"></span>
          <span class="badge" id="zCount"></span>
          <button class="btn sm primary" id="zSave">保存排除区</button>
        </div>
        <div class="zone-stage" id="zStage">
          <img id="zImg" alt="" draggable="false">
          <canvas id="zCanvas" width="960" height="960"></canvas>
          <div class="zone-empty" id="zEmpty">${list.length ? "正在取当前画面…" : "还没有镜头"}</div>
        </div>
        <div class="zone-hint">画面是镜头刚刚解码的一帧。点一格或按住拖动来涂抹/擦除，亮起的区域不参与运动判定。适合排除树影、马路、常亮的灯与空调外机。</div>
        <div class="zone-hint faint" id="zShotInfo"></div>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>区域规则</h3><span class="sub right">兴趣区 / 越线 / 停留，画在同一张真实画面上</span></div>
      <div class="card-body">
        <div class="toolbar mb-2">
          <select id="rLens" class="select-sm">${list.map(({ cam, lens }) => `<option value="${esc(lens.id)}">${esc(cam.name)} · ${esc(lensName(lens.id))}</option>`).join("")}</select>
          <button class="btn sm ghost" id="rGrab">重新抓帧</button>
          <span class="grow"></span>
          <button class="btn sm ghost" id="rModeInc">画兴趣区</button>
          <button class="btn sm ghost" id="rModeDwell">画停留区</button>
          <button class="btn sm ghost" id="rModeLine">画越线</button>
          <select id="rDir" class="select-sm" title="越线方向"><option value="any">任意方向</option><option value="in">进入</option><option value="out">离开</option></select>
          <button class="btn sm ghost" id="rUndo">撤销</button>
          <button class="btn sm primary" id="rSave">保存规则</button>
        </div>
        <div class="zone-stage" id="rStage">
          <img id="rImg" alt="" draggable="false">
          <canvas id="rCanvas" width="960" height="960"></canvas>
          <div class="zone-empty" id="rEmpty">${list.length ? "正在取当前画面…" : "还没有镜头"}</div>
        </div>
        <div class="zone-hint" id="rHint">先点一种规则再画：兴趣区与停留区是拖矩形，越线是点两下（起点、终点）。有兴趣区时只有框中心落在区内的目标才会产生事件；停留区默认停 20 秒触发一次；越线按方向只报一次。</div>
        <div class="table-wrap mt-2">
          <table class="tbl tight">
            <thead><tr><th>类型</th><th>名称</th><th>参数</th><th></th></tr></thead>
            <tbody id="rBody"></tbody>
          </table>
        </div>
        <div class="zone-hint faint" id="rInfo"></div>
      </div>
    </div>

    <div class="card flush">
      <div class="card-head"><h3>每镜头覆盖</h3><span class="sub right">镜头 → 相机 → 全局，就近优先</span></div>
      <div class="table-wrap">
        <table class="tbl">
          <thead><tr><th>镜头</th><th>运动</th><th>AI</th><th>阈值</th><th>冷却</th><th>排除区</th><th></th></tr></thead>
          <tbody id="ovBody">${list.map(({ cam, lens }) => `<tr data-ov="${esc(lens.id)}">
            <td><b>${esc(lensName(lens.id))}</b><div class="dim fs-12">${esc(cam.name)}</div></td>
            <td class="ov-m">…</td><td class="ov-a">…</td><td class="ov-t">…</td><td class="ov-c">…</td><td class="ov-z">…</td>
            <td><button class="btn sm ghost" data-edit="${esc(lens.id)}">编辑</button></td></tr>`).join("") || `<tr><td colspan="7" class="dim">还没有镜头</td></tr>`}
          </tbody>
        </table>
      </div>
    </div>`;

  body.querySelectorAll("[data-preset]").forEach((b) => {
    b.onclick = () => {
      const p = PRESETS[Number(b.dataset.preset)];
      body.querySelector("#mTh").value = p.th;
      body.querySelector("#mCd").value = p.cd;
      body.querySelector("#mCf").value = p.cf;
    };
  });
  saveBtn("#mSave", () => save({
    motion_enabled: chk("#mOn"),
    motion_threshold: num("#mTh"),
    motion_interval_ms: num("#mIv"),
    motion_cooldown_sec: num("#mCd"),
    motion_confirm_frames: num("#mCf"),
  }));

  const mvTimer = setInterval(async () => {
    const tbody = body.querySelector("#mvBody");
    if (!tbody || !body.isConnected) { clearInterval(mvTimer); return; }
    try {
      const info = await api("/api/system/info");
      if (!body.contains(tbody)) return;
      const rows = (info.motion || []).map((m) => {
        const pct = (m.last_score * 100).toFixed(1);
        const fire = m.last_fire_ms ? fmtAgo(m.last_fire_ms) : "—";
        return `<tr><td>${esc(lensName(m.lens))}</td><td class="num">${pct}%</td><td class="num">${m.last_changed || 0}</td><td class="num">${m.frames}</td><td>${fire}</td></tr>`;
      });
      tbody.innerHTML = rows.length ? rows.join("") : `<tr><td colspan="5" class="dim">没有正在解码的镜头</td></tr>`;
    } catch {
      if (body.contains(tbody)) tbody.innerHTML = `<tr><td colspan="5" class="dim">读取失败</td></tr>`;
    }
  }, 2000);

  // --- exclusion zones canvas ---
  let mask = new Uint8Array(64);
  const shot = body.querySelector("#zImg");
  const cv = body.querySelector("#zCanvas");
  const zCtx = cv.getContext("2d");
  const count = body.querySelector("#zCount");
  const emptyEl = body.querySelector("#zEmpty");
  const shotInfo = body.querySelector("#zShotInfo");

  function drawZones() {
    const w = cv.width, h = cv.height, cw = w / 8, ch = h / 8;
    const fill = cssVar("--zone-draw") || cssVar("--danger-bg");
    const edge = cssVar("--zone-draw-edge") || cssVar("--danger");
    const line = cssVar("--zone-line") || cssVar("--line-strong");
    zCtx.clearRect(0, 0, w, h);
    for (let i = 0; i < 64; i++) {
      if (!mask[i]) continue;
      const x = (i % 8) * cw, y = Math.floor(i / 8) * ch;
      zCtx.fillStyle = fill;
      zCtx.fillRect(x, y, cw, ch);
      zCtx.strokeStyle = edge;
      zCtx.lineWidth = Math.max(1, w / 480);
      zCtx.strokeRect(x + 0.5, y + 0.5, cw - 1, ch - 1);
    }
    zCtx.beginPath();
    zCtx.strokeStyle = line;
    zCtx.lineWidth = 1;
    for (let i = 1; i < 8; i++) {
      zCtx.moveTo(i * cw, 0); zCtx.lineTo(i * cw, h);
      zCtx.moveTo(0, i * ch); zCtx.lineTo(w, i * ch);
    }
    zCtx.stroke();
    const n = mask.reduce((a, b) => a + b, 0);
    count.textContent = `已排除 ${n}/64 格 · ${Math.round((n / 64) * 100)}%`;
  }

  function sizeCanvas() {
    const w = shot.naturalWidth || 960, h = shot.naturalHeight || 960;
    if (cv.width !== w || cv.height !== h) { cv.width = w; cv.height = h; }
    drawZones();
  }

  let shotAbort = null;
  function loadShot() {
    const id = body.querySelector("#zLens").value;
    if (!id) return;
    if (shotAbort) shotAbort.abort();
    const ac = new AbortController();
    shotAbort = ac;
    emptyEl.classList.remove("hide");
    emptyEl.textContent = "正在取当前画面…";
    shotInfo.textContent = "";
    const url = () => mediaURL(`/api/preview?lens=${encodeURIComponent(id)}&ts=${Date.now()}`);
    const fail = (msg) => {
      if (ac.signal.aborted) return;
      emptyEl.classList.remove("hide");
      emptyEl.textContent = msg;
      shot.removeAttribute("src");
      sizeCanvas();
    };
    const attempt = (n) => {
      fetch(url(), { signal: ac.signal, cache: "no-store" })
        .then(async (r) => {
          if (r.status === 503 && n < 3) {
            await new Promise((res) => setTimeout(res, 800 * (n + 1)));
            return attempt(n + 1);
          }
          if (r.status === 404) return fail("取不到画面：这个镜头已经不存在，刷新页面再看");
          if (r.status === 401) return fail("登录已过期，请重新登录");
          if (!r.ok) return fail(`取不到画面（HTTP ${r.status}）`);
          const blob = await r.blob();
          if (ac.signal.aborted) return;
          if (shot.dataset.objurl) URL.revokeObjectURL(shot.dataset.objurl);
          const objurl = URL.createObjectURL(blob);
          shot.dataset.objurl = objurl;
          shot.onload = () => {
            emptyEl.classList.add("hide");
            shotInfo.textContent = `画面 ${shot.naturalWidth}×${shot.naturalHeight} · ${new Date().toLocaleTimeString()}`;
            sizeCanvas();
          };
          shot.src = objurl;
        })
        .catch((e) => {
          if (e && e.name === "AbortError") return;
          fail("取不到画面：网络错误，稍后再试");
        });
    };
    attempt(0);
  }

  let painting = null, dragging = false;
  const cellAt = (e) => {
    const r = cv.getBoundingClientRect();
    if (!r.width || !r.height) return -1;
    const x = (e.clientX - r.left) / r.width, y = (e.clientY - r.top) / r.height;
    if (x < 0 || y < 0 || x >= 1 || y >= 1) return -1;
    return Math.min(7, Math.floor(y * 8)) * 8 + Math.min(7, Math.floor(x * 8));
  };
  cv.addEventListener("pointerdown", (e) => {
    const i = cellAt(e);
    if (i < 0) return;
    dragging = true;
    painting = !mask[i];
    mask[i] = painting ? 1 : 0;
    try { cv.setPointerCapture(e.pointerId); } catch {}
    drawZones();
    e.preventDefault();
  });
  cv.addEventListener("pointermove", (e) => {
    if (!dragging) return;
    const i = cellAt(e);
    if (i < 0 || !!mask[i] === painting) return;
    mask[i] = painting ? 1 : 0;
    drawZones();
  });
  const endPaint = (e) => {
    if (!dragging) return;
    dragging = false;
    painting = null;
    try { cv.releasePointerCapture(e.pointerId); } catch {}
  };
  cv.addEventListener("pointerup", endPaint);
  cv.addEventListener("pointercancel", endPaint);
  cv.addEventListener("pointerleave", endPaint);

  body.querySelector("#zClear").onclick = () => { mask = new Uint8Array(64); drawZones(); };
  body.querySelector("#zAll").onclick = () => { mask = new Uint8Array(64).fill(1); drawZones(); };
  body.querySelector("#zGrab").onclick = loadShot;

  async function loadZones() {
    const id = body.querySelector("#zLens").value;
    if (!id) return;
    const item = list.find((x) => x.lens.id === id);
    mask = rectsToMask(parseBlob(item ? item.lens : null).exclude || []);
    drawZones();
    loadShot();
    try {
      const d = await api(`/api/lenses/${encodeURIComponent(id)}/zones`);
      if (!body.isConnected || body.querySelector("#zLens").value !== id) return;
      mask = rectsToMask((d && d.exclude) || []);
      if (item) item.lens.settings = JSON.stringify({ ...parseBlob(item.lens), exclude: (d && d.exclude) || [] });
      drawZones();
      const info = body.querySelector("#zShotInfo");
      if (info && d && d.applied === false) {
        info.textContent = "这个镜头当前没有解码管线，排除区要等「检测」打开后才生效";
      }
    } catch {}
  }
  body.querySelector("#zLens").onchange = loadZones;
  body.querySelector("#zSave").onclick = async () => {
    const id = body.querySelector("#zLens").value;
    if (!id) return;
    const rects = maskToRects(mask);
    if (rects.length > 8) { toast("排除区最多 8 块，请合并格子", "warn"); return; }
    try {
      await api(`/api/lenses/${encodeURIComponent(id)}/zones`, { method: "PUT", body: { exclude: rects } });
      const item = list.find((x) => x.lens.id === id);
      if (item) item.lens.settings = JSON.stringify({ ...parseBlob(item.lens), exclude: rects });
      toast(rects.length ? "排除区已保存并立即生效" : "已清空排除区", "ok");
    } catch (e) { toast(e.message, "err"); }
  };

  // --- region rules canvas ---
  const rImg = body.querySelector("#rImg");
  const rCv = body.querySelector("#rCanvas");
  const rCtx = rCv.getContext("2d");
  const rEmpty = body.querySelector("#rEmpty");
  const rInfo = body.querySelector("#rInfo");
  const rBodyEl = body.querySelector("#rBody");
  const rLens = body.querySelector("#rLens");
  const rDir = body.querySelector("#rDir");
  const KIND_CN = { include: "兴趣区", dwell: "停留", line: "越线" };

  function ruleColors() {
    return {
      line: {
        include: cssVar("--ok"),
        dwell: cssVar("--ev-dwell") || cssVar("--warn"),
        line: cssVar("--ev-line") || cssVar("--info"),
      },
      fill: {
        include: cssVar("--ok-bg"),
        dwell: cssVar("--warn-bg"),
      },
      fallbackLine: cssVar("--media-hud-fg") || cssVar("--fg"),
      fallbackFill: cssVar("--accent-soft"),
    };
  }

  let rrules = [];
  let rmode = "include";
  let dragFrom = null, dragTo = null, lineFrom = null, hoverPt = null;

  const rPoint = (e) => {
    const r = rCv.getBoundingClientRect();
    if (!r.width || !r.height) return null;
    const x = (e.clientX - r.left) / r.width, y = (e.clientY - r.top) / r.height;
    if (x < 0 || y < 0 || x > 1 || y > 1) return null;
    return { x, y };
  };
  const ruleParams = (r) => {
    if (r.kind === "line") {
      const [x1, y1, x2, y2] = r.line;
      const d = r.direction === "in" ? "进入" : r.direction === "out" ? "离开" : "任意";
      return `${d} · (${x1.toFixed(2)},${y1.toFixed(2)})→(${x2.toFixed(2)},${y2.toFixed(2)})`;
    }
    const [x, y, w, h] = r.rect;
    const base = `x ${x.toFixed(2)} y ${y.toFixed(2)} · ${w.toFixed(2)}×${h.toFixed(2)}`;
    return r.kind === "dwell" ? `${base} · ${r.sec || 20} 秒` : base;
  };

  function drawRules() {
    const pal = ruleColors();
    const w = rCv.width, h = rCv.height;
    rCtx.clearRect(0, 0, w, h);
    const box = (kind, x, y, rw, rh) => {
      rCtx.strokeStyle = pal.line[kind] || pal.fallbackLine;
      rCtx.fillStyle = pal.fill[kind] || pal.fallbackFill;
      rCtx.lineWidth = Math.max(2, w / 320);
      rCtx.fillRect(x * w, y * h, rw * w, rh * h);
      rCtx.strokeRect(x * w, y * h, rw * w, rh * h);
    };
    rrules.forEach((r) => {
      if (r.kind === "line") {
        const [x1, y1, x2, y2] = r.line;
        rCtx.strokeStyle = pal.line.line;
        rCtx.lineWidth = Math.max(2, w / 300);
        rCtx.beginPath();
        rCtx.moveTo(x1 * w, y1 * h);
        rCtx.lineTo(x2 * w, y2 * h);
        rCtx.stroke();
        rCtx.fillStyle = pal.line.line;
        rCtx.beginPath();
        rCtx.arc(x1 * w, y1 * h, Math.max(3, w / 90), 0, Math.PI * 2);
        rCtx.fill();
        return;
      }
      const [x, y, rw, rh] = r.rect;
      box(r.kind, x, y, rw, rh);
    });
    if (dragFrom && dragTo && (rmode === "include" || rmode === "dwell")) {
      const x = Math.min(dragFrom.x, dragTo.x), y = Math.min(dragFrom.y, dragTo.y);
      const rw = Math.abs(dragTo.x - dragFrom.x), rh = Math.abs(dragTo.y - dragFrom.y);
      box(rmode, x, y, rw, rh);
    }
    if (rmode === "line" && lineFrom && hoverPt) {
      rCtx.strokeStyle = pal.line.line;
      rCtx.setLineDash([8, 6]);
      rCtx.lineWidth = Math.max(2, w / 320);
      rCtx.beginPath();
      rCtx.moveTo(lineFrom.x * w, lineFrom.y * h);
      rCtx.lineTo(hoverPt.x * w, hoverPt.y * h);
      rCtx.stroke();
      rCtx.setLineDash([]);
    }
  }

  function renderRuleList() {
    rBodyEl.innerHTML = rrules.length ? rrules.map((r, i) => `<tr>
      <td>${KIND_CN[r.kind] || esc(r.kind)}</td>
      <td>${esc(r.name || KIND_CN[r.kind] || "")}</td>
      <td class="mono fs-12">${esc(ruleParams(r))}</td>
      <td><button class="btn sm ghost" data-rdel="${i}">删除</button></td></tr>`).join("")
      : `<tr><td colspan="4" class="dim">还没有规则。不画规则时，所有通过闸门的检测都会成为事件。</td></tr>`;
    rBodyEl.querySelectorAll("[data-rdel]").forEach((b) => {
      b.onclick = () => {
        rrules.splice(Number(b.dataset.rdel), 1);
        renderRuleList();
        drawRules();
      };
    });
    rInfo.textContent = rrules.length ? `共 ${rrules.length} 条规则 · 保存后立即生效` : "当前没有规则";
  }

  function sizeRuleCanvas() {
    const w = rImg.naturalWidth || 960, h = rImg.naturalHeight || 960;
    if (rCv.width !== w || rCv.height !== h) { rCv.width = w; rCv.height = h; }
    drawRules();
  }

  let ruleAbort = null;
  function loadRuleShot() {
    const id = rLens.value;
    if (!id) return;
    if (ruleAbort) ruleAbort.abort();
    const ac = new AbortController();
    ruleAbort = ac;
    rEmpty.classList.remove("hide");
    rEmpty.textContent = "正在取当前画面…";
    const url = () => mediaURL(`/api/preview?lens=${encodeURIComponent(id)}&ts=${Date.now()}`);
    const fail = (msg) => {
      if (ac.signal.aborted) return;
      rEmpty.classList.remove("hide");
      rEmpty.textContent = msg;
      rImg.removeAttribute("src");
      sizeRuleCanvas();
    };
    const attempt = (n) => {
      fetch(url(), { signal: ac.signal, cache: "no-store" })
        .then(async (r) => {
          if (r.status === 503 && n < 3) {
            await new Promise((res) => setTimeout(res, 800 * (n + 1)));
            return attempt(n + 1);
          }
          if (r.status === 404) return fail("取不到画面：这个镜头已经不存在，刷新页面再看");
          if (r.status === 401) return fail("登录已过期，请重新登录");
          if (!r.ok) return fail(`取不到画面（HTTP ${r.status}），先确认它的「检测」是开着的`);
          const blob = await r.blob();
          if (ac.signal.aborted) return;
          if (rImg.dataset.objurl) URL.revokeObjectURL(rImg.dataset.objurl);
          const objurl = URL.createObjectURL(blob);
          rImg.dataset.objurl = objurl;
          rImg.onload = () => {
            rEmpty.classList.add("hide");
            sizeRuleCanvas();
          };
          rImg.src = objurl;
        })
        .catch((e) => {
          if (e && e.name === "AbortError") return;
          fail("取不到画面：网络错误，稍后再试");
        });
    };
    attempt(0);
  }

  function syncRuleButtons() {
    [["#rModeInc", "include"], ["#rModeDwell", "dwell"], ["#rModeLine", "line"]].forEach(([sel, k]) => {
      const b = body.querySelector(sel);
      if (!b) return;
      b.classList.toggle("primary", rmode === k);
      b.classList.toggle("ghost", rmode !== k);
    });
  }
  function setRuleMode(kind) {
    rmode = rmode === kind ? null : kind;
    dragFrom = dragTo = lineFrom = hoverPt = null;
    syncRuleButtons();
    drawRules();
  }
  syncRuleButtons();
  body.querySelector("#rModeInc").onclick = () => setRuleMode("include");
  body.querySelector("#rModeDwell").onclick = () => setRuleMode("dwell");
  body.querySelector("#rModeLine").onclick = () => setRuleMode("line");
  body.querySelector("#rGrab").onclick = loadRuleShot;
  body.querySelector("#rUndo").onclick = () => {
    if (lineFrom) { lineFrom = null; hoverPt = null; drawRules(); return; }
    if (rrules.length) { rrules.pop(); renderRuleList(); drawRules(); }
  };

  rCv.addEventListener("pointerdown", (e) => {
    const p = rPoint(e);
    if (!p) return;
    if (!rmode) { toast("先选一种规则：兴趣区、停留区或越线", "warn"); return; }
    if (rmode === "line") {
      if (!lineFrom) { lineFrom = p; hoverPt = p; drawRules(); return; }
      const dx = p.x - lineFrom.x, dy = p.y - lineFrom.y;
      if (Math.hypot(dx, dy) < 0.03) { toast("线太短了，再点远一点", "warn"); return; }
      rrules.push({
        id: `line-${Date.now().toString(36)}`,
        kind: "line",
        name: "越线",
        line: [lineFrom.x, lineFrom.y, p.x, p.y],
        direction: rDir.value || "any",
      });
      lineFrom = null;
      hoverPt = null;
      renderRuleList();
      drawRules();
      return;
    }
    dragFrom = p;
    dragTo = p;
    try { rCv.setPointerCapture(e.pointerId); } catch {}
    drawRules();
    e.preventDefault();
  });
  rCv.addEventListener("pointermove", (e) => {
    const p = rPoint(e);
    if (!p) return;
    hoverPt = p;
    if (dragFrom) { dragTo = p; drawRules(); return; }
    if (lineFrom) drawRules();
  });
  const endRuleDrag = (e) => {
    if (!dragFrom) return;
    const to = dragTo || dragFrom;
    const x = Math.min(dragFrom.x, to.x), y = Math.min(dragFrom.y, to.y);
    const w = Math.abs(to.x - dragFrom.x), h = Math.abs(to.y - dragFrom.y);
    dragFrom = dragTo = null;
    try { rCv.releasePointerCapture(e.pointerId); } catch {}
    if (w < 0.03 || h < 0.03) { drawRules(); return; }
    rrules.push({
      id: `${rmode}-${Date.now().toString(36)}`,
      kind: rmode,
      name: KIND_CN[rmode] || rmode,
      rect: [x, y, w, h],
      ...(rmode === "dwell" ? { sec: 20 } : {}),
    });
    renderRuleList();
    drawRules();
  };
  rCv.addEventListener("pointerup", endRuleDrag);
  rCv.addEventListener("pointercancel", endRuleDrag);

  async function loadRules() {
    const id = rLens.value;
    if (!id) return;
    try {
      const d = await api(`/api/lenses/${encodeURIComponent(id)}/rules`);
      if (!body.isConnected || rLens.value !== id) return;
      rrules = (d && d.rules) || [];
      rInfo.textContent = rrules.length ? `共 ${rrules.length} 条规则 · 保存后立即生效` : "当前没有规则";
    } catch (e) {
      rInfo.textContent = e.message;
    }
    renderRuleList();
    drawRules();
    loadRuleShot();
  }
  rLens.onchange = loadRules;
  body.querySelector("#rSave").onclick = async () => {
    const id = rLens.value;
    if (!id) return;
    try {
      const d = await api(`/api/lenses/${encodeURIComponent(id)}/rules`, { method: "PUT", body: { rules: rrules } });
      rInfo.textContent = `已保存 ${d.count || 0} 条规则，立即生效`;
      toast(rrules.length ? "区域规则已保存" : "已清空区域规则", "ok");
    } catch (e) { toast(e.message, "err"); }
  };

  // --- per-lens overrides ---
  const rows = body.querySelectorAll("[data-ov]");
  const srcLabel = (src) => (src === "lens" ? "镜头" : src === "camera" ? "相机" : "全局");
  const stateCell = (on, src) => `<span class="badge ${on ? "ok" : ""}">${on ? "开" : "关"}</span><span class="faint fs-11 ml-2">${srcLabel(src)}</span>`;
  rows.forEach(async (tr) => {
    const id = tr.dataset.ov;
    try {
      const d = await api(`/api/lenses/${encodeURIComponent(id)}/settings`);
      if (!body.contains(tr)) return;
      const st = d.settings || {}, eff = d.effective || {}, det = d.detection || {};
      tr.querySelector(".ov-m").innerHTML = stateCell(!!det.motion, det.motion_source);
      tr.querySelector(".ov-a").innerHTML = stateCell(!!det.ai, det.ai_source);
      tr.querySelector(".ov-t").textContent = (st.motion && st.motion.threshold != null) ? st.motion.threshold : `${eff.threshold} (全局)`;
      tr.querySelector(".ov-c").textContent = (st.motion && st.motion.cooldown_sec != null) ? `${st.motion.cooldown_sec}s` : `${eff.cooldown_sec}s (全局)`;
      const z = (st.exclude || []).length;
      tr.querySelector(".ov-z").textContent = z ? `${z} 块` : "—";
    } catch {
      if (body.contains(tr)) tr.querySelector(".ov-m").textContent = "—";
    }
  });
  body.querySelectorAll("[data-edit]").forEach((b) => { b.onclick = () => editLens(ctx, b.dataset.edit); });

  const onTheme = () => {
    drawZones();
    drawRules();
  };
  window.addEventListener("kanjia:themechange", onTheme);

  onCleanup(() => {
    clearInterval(mvTimer);
    if (shotAbort) shotAbort.abort();
    if (ruleAbort) ruleAbort.abort();
    if (shot.dataset.objurl) URL.revokeObjectURL(shot.dataset.objurl);
    if (rImg.dataset.objurl) URL.revokeObjectURL(rImg.dataset.objurl);
    window.removeEventListener("kanjia:themechange", onTheme);
  });

  if (list.length) {
    loadZones();
    loadRules();
  } else {
    drawZones();
    renderRuleList();
    drawRules();
  }
}

async function editLens(ctx, id) {
  let d;
  try { d = await api(`/api/lenses/${encodeURIComponent(id)}/settings`); }
  catch (e) { toast(e.message, "err"); return; }
  const st = d.settings || {}, mo = st.motion || {}, aiB = st.ai || {}, eff = d.effective || {};
  const cam = d.camera || {}, glob = d.global || {};
  const tri = (v) => `<option value="inherit" ${v == null ? "selected" : ""}>继承（相机/全局）</option>
    <option value="on" ${v === true ? "selected" : ""}>开</option>
    <option value="off" ${v === false ? "selected" : ""}>关</option>`;
  const m = modal({
    title: `镜头设置 · ${lensName(id)}`,
    html: `
      <div class="form-grid">
        <label class="field c6"><span>运动检测</span><select id="lmMode">${tri(mo.enabled)}</select>
          <span class="field-help">相机层：${cam.motion == null ? "继承全局" : cam.motion ? "开" : "关"} · 全局：${glob.motion ? "开" : "关"}</span></label>
        <label class="field c6"><span>AI 检测</span><select id="laMode">${tri(aiB.enabled)}</select>
          <span class="field-help">相机层：${cam.ai == null ? "继承全局" : cam.ai ? "开" : "关"} · 全局：${glob.ai ? "开" : "关"}</span></label>
        <label class="field c6"><span>阈值（留空继承全局 ${eff.threshold}）</span>
          <input id="lmTh" type="number" step="0.001" min="0.002" max="0.5" value="${mo.threshold ?? ""}" placeholder="继承"></label>
        <label class="field c6"><span>冷却秒（留空继承全局 ${eff.cooldown_sec}）</span>
          <input id="lmCd" type="number" min="0" max="3600" value="${mo.cooldown_sec ?? ""}" placeholder="继承"></label>
        <label class="field c6"><span>最小连通格数（留空继承默认 4）</span>
          <input id="lmArea" type="number" min="1" max="64" value="${mo.min_area ?? ""}" placeholder="继承">
          <span class="field-help">变化区域连成一片至少这么多格才算「确认移动」；否则标为小面积噪声。</span></label>
        <label class="field c6"><span>亮度突跳阈值（留空继承默认 20）</span>
          <input id="lmEnv" type="number" min="1" max="120" step="1" value="${mo.env_luma ?? ""}" placeholder="继承">
          <span class="field-help">整幅画面亮度突跳超过该值时，事件标为「疑似环境变化」。</span></label>
      </div>
      <div class="hint">关掉运动检测但保留 AI 时，解码器仍会运行、只跳过运动事件；两个都关才会释放解码管线。保存后该镜头会在 3–5 秒内重建。</div>`,
    footer: `<button class="btn ghost" data-close>取消</button><button class="btn primary" id="lmSave">保存</button>`,
  });
  m.foot.querySelector("[data-close]").onclick = () => m.close();
  m.foot.querySelector("#lmSave").onclick = async () => {
    const thRaw = m.body.querySelector("#lmTh").value.trim();
    const cdRaw = m.body.querySelector("#lmCd").value.trim();
    const areaRaw = m.body.querySelector("#lmArea").value.trim();
    const envRaw = m.body.querySelector("#lmEnv").value.trim();
    const mode = (sel) => {
      const v = m.body.querySelector(sel).value;
      return v === "inherit" ? undefined : v === "on";
    };
    const mv = mode("#lmMode"), av = mode("#laMode");
    const payload = {
      exclude: st.exclude || [],
      motion: {
        ...(mv === undefined ? {} : { enabled: mv }),
        ...(thRaw === "" ? {} : { threshold: Number(thRaw) }),
        ...(cdRaw === "" ? {} : { cooldown_sec: Number(cdRaw) }),
        ...(areaRaw === "" ? {} : { min_area: Number(areaRaw) }),
        ...(envRaw === "" ? {} : { env_luma: Number(envRaw) }),
      },
      ai: { ...(av === undefined ? {} : { enabled: av }) },
    };
    try {
      await api(`/api/lenses/${encodeURIComponent(id)}/settings`, { method: "PUT", body: payload });
      toast("已保存，3–5 秒内该镜头按新设置重建", "ok", 3000);
      m.close();
      ctx.rerender();
    } catch (e) { toast(e.message, "err", 4000); }
  };
}

// ---------------- 2. AI ----------------

export function renderAI(ctx) {
  const { body, state, lenses, save, num, chk, saveBtn } = ctx;
  const cfg = state.cfg;
  const ai = state.ai;
  const ready = ai && ai.ready;
  const byName = {};
  for (const [id, zh] of Object.entries(COCO)) { byName[zh] = Number(id); byName[COCO_EN[id]] = Number(id); }
  const active = (cfg.ai_classes && cfg.ai_classes.length)
    ? cfg.ai_classes
    : ((ai && ai.classes) || []).map((n) => (typeof n === "number" ? n : byName[n])).filter((n) => n !== undefined);
  const classes = new Set(active);
  const all = [0, 1, 2, 3, 5, 7, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 26, 28, 39, 41, 56, 57, 58, 67];
  const cms = cfg.ai_class_min_score || {};
  const kindSc = (k, dflt) => (typeof cms[k] === "number" ? cms[k] : dflt);

  body.innerHTML = `
    <div class="card">
      <div class="card-head">
        <h3>AI 目标检测</h3>
        <span class="sub right"><span class="badge ${ready ? "ok" : "warn"} dot">${ready ? "运行中" : "未就绪"}</span></span>
      </div>
      <div class="card-body">
        <div class="kv">
          <dt>运行库</dt><dd>${ai && ai.lib_ready ? `ONNX Runtime ${esc(ai.runtime || "")}` : "缺失"}</dd>
          <dt>模型</dt><dd class="mono-block">${esc((ai && ai.model_path) || "-")}</dd>
          <dt>推理耗时</dt><dd>${ai && ai.last_infer_ms ? `${ai.last_infer_ms} ms/帧` : "—"}</dd>
          <dt>固定目标抑制</dt><dd>${(() => {
            const ls = (ai && ai.lenses) || [];
            const st = ls.reduce((n, l) => n + (l.dropped_static || 0), 0);
            const sk = ls.reduce((n, l) => n + (l.dropped_still || 0), 0);
            const sp = ls.reduce((n, l) => n + (l.skipped_still || 0), 0);
            const tr = ls.reduce((n, l) => n + (l.dropped_transient || 0), 0);
            if (!st && !sk && !sp && !tr) return "—";
            const parts = [`${st} 次重复目标`, `${sk} 次画面无变化`];
            if (tr) parts.push(`${tr} 次单帧误检`);
            if (sp) parts.push(`${sp} 帧静止跳过推理`);
            return parts.join("、");
          })()}</dd>
          ${ai && ai.error ? `<dt>状态</dt><dd class="err">${esc(ai.error)}</dd>` : ""}
        </div>
        <div class="form-grid mt-3">
          <label class="field inline c6">
            <div><span>启用 AI 检测</span><p class="field-help">全局开关，可按镜头覆盖</p></div>
            <span class="sw"><input id="aOn" type="checkbox" ${cfg.ai_enabled ? "checked" : ""}></span>
          </label>
          <label class="field c6"><span>置信度阈值</span><input id="aSc" type="number" step="0.01" min="0.1" max="0.99" value="${cfg.ai_min_score}">
            <span class="field-help">0.45 平衡；0.30 抓得全但误报多。</span></label>
          <label class="field c4"><span>采样帧率（fps）</span><input id="aFps" type="number" step="0.5" min="0.1" max="10" value="${cfg.ai_fps}">
            <span class="field-help">与运动检测共用同一条解码管道。</span></label>
          <label class="field c4"><span>同类事件合并窗口（秒）</span><input id="aGap" type="number" min="0" max="3600" value="${cfg.ai_event_gap_sec ?? 20}">
            <span class="field-help">窗口内重复命中只延长同一条事件。</span></label>
          <label class="field c4"><span>推理线程数</span><input id="aThr" type="number" min="0" max="16" value="${cfg.ai_threads ?? 2}">
            <span class="field-help">0 表示默认 2。</span></label>
          <label class="field c12"><span>推理后端</span>
            <select id="aProv">
              <option value="cpu" ${(cfg.ai_provider || "cpu") === "cpu" ? "selected" : ""}>CPU（ONNX Runtime）</option>
              <option value="openvino" ${cfg.ai_provider === "openvino" ? "selected" : ""}>OpenVINO（需带该后端的推理库）</option>
            </select>
            <span class="field-help">OpenVINO 需要替换成带该执行后端的 libonnxruntime；不支持时自动回落到 CPU。</span></label>
        </div>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>按类型阈值</h3><span class="sub right">覆盖上面的全局置信度</span></div>
      <div class="card-body">
        <div class="form-grid">
          <label class="field c4"><span>人 person</span><input id="aTp" type="number" step="0.01" min="0.1" max="0.99" value="${kindSc("person", 0.45)}">
            <span class="field-help">固定误报较多时可调高到 0.55。</span></label>
          <label class="field c4"><span>宠物 pet</span><input id="aTpet" type="number" step="0.01" min="0.1" max="0.99" value="${kindSc("pet", 0.35)}">
            <span class="field-help">猫狗像素较少，阈值低于人。</span></label>
          <label class="field c4"><span>车辆 vehicle</span><input id="aTv" type="number" step="0.01" min="0.1" max="0.99" value="${kindSc("vehicle", 0.5)}">
            <span class="field-help">车体明显，可适当提高减少反光误报。</span></label>
        </div>
        <p class="field-help mt-2">同一位置反复出现的目标（灯笼、停放车辆）会被自动记为「场景」并抑制重复事件。</p>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>关注类别</h3><span class="sub right">其余类别直接丢弃</span></div>
      <div class="card-body">
        <div class="chk-grid">
          ${all.map((c) => `<label class="chk"><input type="checkbox" data-cls="${c}" ${classes.has(c) ? "checked" : ""}><span>${esc(classLabel(c))}</span></label>`).join("")}
        </div>
        <div class="row mt-3">
          <button type="button" class="btn sm ghost" id="aAll">全选</button>
          <button type="button" class="btn sm ghost" id="aNone">全不选</button>
          <span class="grow"></span>
          <span class="dim fs-12">默认：人 / 车 / 宠物</span>
        </div>
      </div>
      <div class="card-foot">
        <span class="grow"></span>
        <button class="btn primary" id="aSave">${icon("check")}保存</button>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>自检</h3><span class="sub right">立即抓一帧跑一次推理</span></div>
      <div class="card-body">
        <div class="toolbar">
          <select id="aTestLens" class="select-sm">${lenses().map(({ cam, lens }) => `<option value="${esc(lens.id)}">${esc(cam.name)} · ${esc(lensName(lens.id))}</option>`).join("")}</select>
          <button class="btn sm" id="aTest">${icon("search")}开始检测</button>
          <span class="grow"></span>
          <span class="dim fs-12" id="aTestMsg"></span>
        </div>
        <div id="aTestBox" class="mt-3"></div>
      </div>
    </div>`;

  saveBtn("#aSave", () => {
    const picked = [...body.querySelectorAll("[data-cls]")].filter((n) => n.checked).map((n) => Number(n.dataset.cls));
    if (!picked.length) { toast("至少选一个类别", "warn"); return; }
    save({
      ai_enabled: chk("#aOn"),
      ai_min_score: num("#aSc"),
      ai_fps: num("#aFps"),
      ai_event_gap_sec: num("#aGap"),
      ai_provider: body.querySelector("#aProv") ? body.querySelector("#aProv").value : undefined,
      ai_threads: num("#aThr"),
      ai_classes: picked,
      ai_class_min_score: {
        person: num("#aTp"),
        pet: num("#aTpet"),
        vehicle: num("#aTv"),
      },
    });
  });
  saveBtn("#aAll", () => body.querySelectorAll("[data-cls]").forEach((n) => { n.checked = true; }));
  saveBtn("#aNone", () => body.querySelectorAll("[data-cls]").forEach((n) => { n.checked = false; }));
  saveBtn("#aTest", async () => {
    const lens = body.querySelector("#aTestLens").value;
    if (!lens) { toast("还没有镜头", "warn"); return; }
    const msg = body.querySelector("#aTestMsg");
    const box = body.querySelector("#aTestBox");
    msg.textContent = "检测中…";
    try {
      const r = await api("/api/ai/test", { method: "POST", body: { lens } });
      msg.textContent = `${r.count} 个目标 · ${r.ms} ms`;
      box.innerHTML = `<div class="ai-test-grid">
        <img class="ai-test-thumb" src="${esc(r.thumb)}" alt="AI 自检画面">
        <div class="table-wrap"><table class="tbl tight"><thead><tr><th>类型</th><th>置信度</th><th>位置</th></tr></thead><tbody>
          ${(r.detections || []).map((d) => `<tr><td>${esc(d.label || classLabel(d.class))}</td><td>${d.score.toFixed(3)}</td><td class="mono">${d.box.x.toFixed(2)}, ${d.box.y.toFixed(2)} · ${d.box.w.toFixed(2)}×${d.box.h.toFixed(2)}</td></tr>`).join("") || `<tr><td colspan="3" class="dim">这一帧没有目标</td></tr>`}
        </tbody></table></div></div>`;
    } catch (e) { msg.textContent = "失败：" + e.message; }
  });
}

// ---------------- 3. Face recognition ----------------

function reasonLabel(k) {
  return ({
    mount_missing: "存储没挂上",
    segment_pending: "分段还没写完",
    permission: "权限不对",
    io_timeout: "读取超时",
    corrupt: "文件损坏",
    retention_deleted: "录像已被清理",
    cancelled: "被取消",
    interrupted: "被中断",
    no_frame: "取不到帧",
    event_deleted: "事件已删除",
    store_failed: "入库失败",
    unknown: "未分类",
  })[k] || k;
}

function queueText(st) {
  const q = st && st.queue;
  const w = st && st.worker;
  if (!q && !w) return "队列：没有数据（旧版本或未启用识别）。";
  const bits = [];
  if (w) {
    if (w.paused) bits.push("后台已暂停");
    else if (!w.loop) bits.push("后台未启动");
    else if (w.running) bits.push("后台在跑");
    else bits.push("后台空闲");
    if (w.last_run_ms) bits.push(`上次动作 ${fmtAgo(w.last_run_ms)}`);
    if (w.last_tasks) bits.push(`那批 ${w.last_tasks} 个`);
    if (w.deferred) bits.push(`给实时画面让路 ${w.deferred} 次`);
  }
  if (q) {
    bits.push(`待处理 ${q.pending || 0}`);
    if (q.due) bits.push(`其中到期 ${q.due}`);
    if (q.blocked) bits.push(`环境阻塞 ${q.blocked}`);
    if (q.failed) bits.push(`已放弃 ${q.failed}`);
    if (q.done) bits.push(`已完成 ${q.done}`);
    const reasons = Object.entries(q.reasons || {}).sort((a, b) => b[1] - a[1]).slice(0, 3)
      .map(([k, n]) => `${reasonLabel(k)} ${n}`).join(" / ");
    if (reasons) bits.push(`原因：${reasons}`);
  }
  if (w && w.last_error) bits.push(`最近错误：${w.last_error}`);
  return `队列：${bits.join(" · ")}`;
}

function modelText(st) {
  if (!st || !st.model) return "";
  const bits = [`模型 ${st.model}`];
  if (st.model_fp_short) bits.push(`指纹 ${st.model_fp_short}`);
  const stateLabel = ({
    ok: "身份已确认",
    legacy: "旧特征待确认",
    changed: "模型文件换过，旧特征已隔离",
    unknown: "身份未知",
  })[st.model_fp_state] || "身份未知";
  bits.push(stateLabel);
  if (st.faces_usable != null && st.faces) bits.push(`${st.faces_usable}/${st.faces} 张参与匹配`);
  if (st.faces_legacy) bits.push(`${st.faces_legacy} 张旧特征未确认来源`);
  if (st.faces_quarantined && st.model_fp_state !== "legacy") bits.push(`${st.faces_quarantined} 张已隔离`);
  if (st.model_fp_state === "legacy") bits.push("确认前不会重算，也不会删除");
  return bits.join(" · ");
}

function counterText(st) {
  const c = (st && st.counters) || {};
  const model = st && st.model ? `${(st.detector || "").toUpperCase()} + ${st.model} ${st.dim || ""} 维 · ` : "";
  if (!c.events) return `${model}还没有跑过识别。`;
  const rej = Object.keys(c).filter((k) => k.startsWith("rejected:"))
    .map((k) => `${k.slice("rejected:".length)} ${c[k]}`).join(" / ");
  return `${model}已看 ${c.events} 个有人事件 · 原生帧 ${c.native_ok || 0} 张 · 检出 ${c.detections || 0} 张脸 · 存下 ${c.candidates || 0} 张${rej ? ` · 丢掉：${rej}` : ""}`;
}

function consistencyText(fc) {
  if (!fc) return "历史资料一致性：暂无结果";
  if (!fc.checked) return `历史资料一致性：${fc.note || "暂无可检查的人脸"}`;
  const extra = [];
  if (fc.suspect) extra.push(`不一致 ${fc.suspect}`);
  if (fc.missing) extra.push(`图片缺失/不可读 ${fc.missing}`);
  if (fc.unsupported) extra.push(`无法重算 ${fc.unsupported}`);
  if (fc.unknown_model) extra.push(`来源/模型未确认 ${fc.unknown_model}`);
  if (fc.other_model) extra.push(`其他模型 ${fc.other_model}`);
  const tail = extra.length ? `（${extra.join("，")}）` : "";
  return `历史资料一致性：已检查 ${fc.checked} 条，一致 ${fc.consistent} 条，需复核 ${fc.needs_review} 条${tail}${fc.needs_review ? " · 仅报告，不自动修改" : ""}`;
}

function suggestModal(personID, personName, onDone) {
  const urls = [];
  const release = () => { urls.forEach((u) => URL.revokeObjectURL(u)); urls.length = 0; };
  const m = modal({
    title: `从候选里挑${personName ? ` · ${esc(personName)}` : ""}`,
    html: `<p class="field-help">这些是最近没认出来的候选里，最像这个人的几张（按相似度排序）。挑几张一起录进来，样本多了才认得稳。</p>
      <div class="face-pick mt-2" id="sgGrid"><div class="spin-row"><div class="spinner"></div>加载中…</div></div>`,
    footer: `<button class="btn" data-close>取消</button><button class="btn primary" id="sgGo" disabled>录入选中的 0 张</button>`,
    onClose: release,
  });
  const grid = m.body.querySelector("#sgGrid");
  const go = m.foot.querySelector("#sgGo");
  const chosen = new Set();
  const sync = () => {
    go.disabled = chosen.size === 0;
    go.textContent = `录入选中的 ${chosen.size} 张`;
  };
  (async () => {
    let list = [];
    try {
      list = (await api(`/api/persons/${personID}/faces/suggest?limit=12`)).suggestions || [];
    } catch (err) {
      grid.innerHTML = `<div class="empty">${icon("alert")}<b>取不到建议</b>${esc(err.message)}</div>`;
      return;
    }
    if (!list.length) {
      grid.innerHTML = `<div class="empty">${icon("user")}<b>没有像这个人的候选</b>先给这个人录一张，之后再有类似的就会出现在这里。</div>`;
      return;
    }
    grid.innerHTML = list.map((c) => `<button type="button" class="face-item" data-cid="${c.candidate_id}"
      title="相似度 ${c.score} · 质量 ${c.quality}${c.seen > 1 ? ` · 见过 ${c.seen} 次` : ""}">
      <img data-cid="${c.candidate_id}" alt="候选">
      <span>${c.score.toFixed(2)}${c.seen > 1 ? ` · ${c.seen}次` : ""}</span><i class="face-no" data-no="${c.candidate_id}" title="不是这个人">✕</i></button>`).join("");
    await Promise.all(list.map(async (c) => {
      try {
        const res = await fetch(`/api/faces/candidates/${c.candidate_id}/thumb`, { headers: { Authorization: `Bearer ${token()}` } });
        if (!res.ok) return;
        const url = URL.createObjectURL(await res.blob());
        urls.push(url);
        const img = grid.querySelector(`img[data-cid="${c.candidate_id}"]`);
        if (img) img.src = url;
      } catch {}
    }));
  })();
  grid.onclick = async (e) => {
    const no = e.target.closest(".face-no");
    if (no) {
      const id = Number(no.dataset.no) || 0;
      if (!id) return;
      no.classList.add("busy");
      try {
        await api("/api/faces/labels", { method: "POST", body: { candidate_id: id, person_id: 0 } });
        const row = no.closest(".face-item");
        if (row) row.remove();
        chosen.delete(id);
        sync();
      } catch (err) {
        no.classList.remove("busy");
        toast(err.message, "err", 4000);
      }
      return;
    }
    const item = e.target.closest(".face-item");
    if (!item) return;
    const id = Number(item.dataset.cid) || 0;
    if (!id) return;
    if (chosen.has(id)) chosen.delete(id); else chosen.add(id);
    item.classList.toggle("on", chosen.has(id));
    sync();
  };
  go.onclick = async () => {
    go.disabled = true;
    try {
      const j = await api(`/api/persons/${personID}/faces/batch`, { method: "POST", body: { candidate_ids: [...chosen] } });
      release();
      m.close();
      if (j.added > 0) toast(`录入了 ${j.added} 张`, "ok");
      if (j.problems && j.problems.length) toast(`${j.problems.length} 张没录上：${j.problems[0]}`, "warn", 5000);
      if (onDone) onDone();
    } catch (err) {
      toast(err.message, "err", 4500);
      sync();
    }
  };
}

export async function renderFace(ctx) {
  const { body, state, lenses, save, num, txt, chk, saveBtn } = ctx;
  const cfg = state.cfg;
  body.innerHTML = `<div class="spin-row"><div class="spinner"></div>加载中…</div>`;
  let st = null, people = [];
  try {
    const [s, p] = await Promise.all([
      api("/api/faces/status").catch(() => null),
      api("/api/persons"),
    ]);
    st = s;
    people = p.persons || [];
  } catch (e) {
    body.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
    return;
  }

  const ready = st && st.ready;
  const badge = !st ? `<span class="badge">未知</span>`
    : ready ? `<span class="badge ok dot">运行中</span>`
      : `<span class="badge warn dot">未运行</span>`;

  const rows = people.map((p) => `<tr>
    <td>${esc(p.name)}${p.note ? `<div class="ev-sub">${esc(p.note)}</div>` : ""}</td>
    <td class="num">${p.face_count}</td>
    <td class="num">${fmtDate(p.created_at)}</td>
    <td><div class="chips">
      <button class="btn sm ghost" data-face-add="${p.id}">${icon("plus")}录入人脸</button>
      <button class="btn sm ghost" data-face-list="${p.id}">查看</button>
      <button class="btn sm ghost danger" data-person-del="${p.id}">删除</button>
    </div></td></tr>`).join("")
    || `<tr><td colspan="4"><div class="empty">${icon("user")}<b>还没有人物</b>先建一个人，再从照片或历史事件里录入人脸。</div></td></tr>`;

  const personChips = people.map((p) =>
    `<button type="button" class="chip-btn ${(cfg.notify_persons || []).includes(p.name) ? "on" : ""}" data-np="${esc(p.name)}">${esc(p.name)}</button>`).join("")
    || `<span class="field-help">还没有人物。</span>`;

  body.innerHTML = `
    <div class="card">
      <div class="card-head"><h3>人脸识别</h3><span class="sub right">${badge}${st && st.error ? ` ${esc(st.error)}` : ""}</span></div>
      <div class="card-body">
        <div class="form-grid">
          <label class="field inline c6"><div><span>启用识别</span><p class="field-help">${st && st.detector ? `${(st.detector || "").toUpperCase()} 找人脸、${st.model || ""} 提特征` : "YuNet 找人脸、SFace 提特征"}，全部在本机完成，不上传云端</p></div>
            <span class="sw"><input id="fOn" type="checkbox" ${cfg.face_enabled ? "checked" : ""}></span></label>
          <label class="field inline c6"><div><span>保留陌生人</span><p class="field-help">未匹配的人脸只记一条「陌生人」，便于回看</p></div>
            <span class="sw"><input id="fKeep" type="checkbox" ${cfg.face_keep_unknown ? "checked" : ""}></span></label>
          <label class="field c3"><span>检测阈值</span><input id="fScore" type="number" step="0.01" min="0.3" max="0.99" value="${cfg.face_min_score}"><p class="field-help">低于此分不算人脸</p></label>
          <label class="field c3"><span>匹配阈值</span><input id="fThr" type="number" step="0.01" min="0.1" max="0.99" value="${cfg.face_match_threshold}"><p class="field-help">余弦相似度，0.42 起</p></label>
          <label class="field c3"><span>领先幅度</span><input id="fMargin" type="number" step="0.01" min="0" max="0.5" value="${cfg.face_match_margin}"><p class="field-help">两个相似的人宁可判未知</p></label>
          <label class="field c3"><span>最小人脸（像素）</span><input id="fPx" type="number" step="1" min="16" max="512" value="${cfg.face_min_face_px}"></label>
          <label class="field c3"><span>识别间隔（秒）</span><input id="fCool" type="number" step="1" min="0" max="3600" value="${cfg.face_cooldown_sec}"><p class="field-help">同一镜头两次识别的最小间隔</p></label>
          <div class="field c9"><span>按人通知</span>
            <div class="chips" id="fPeople">${personChips}</div>
            <p class="field-help">选中的名字才会在识别后单独发一封邮件；不选则沿用普通事件通知。</p></div>
        </div>
        <div class="chips mt-3">
          <button class="btn primary" id="fSave">${icon("check")}保存识别设置</button>
          <span class="field-help">当前阈值 ${st ? st.match_threshold : "—"} / 幅度 ${st ? st.match_margin : "—"} · ${st ? st.persons : 0} 人 ${st ? st.faces : 0} 张人脸</span>
        </div>
        <div class="chips mt-2">
          <button class="btn sm" id="fScanNative">${icon("refresh")}从录像回扫</button>
          <button class="btn sm" id="fRetryScan" title="把上次放弃的事件重新排队">${icon("refresh")}重试失败项</button>
          <button class="btn sm" id="fScanPause" title="暂停后台回扫，把算力让给实时预览">${st && st.worker && st.worker.paused ? `${icon("play")}继续回扫` : `${icon("pause")}暂停回扫`}</button>
          <button class="btn sm" id="fCalib" title="按现有的人物库给每张候选打分">看看分数</button>
          ${st && st.faces_stale ? `<button class="btn sm" id="fRebuild">${icon("refresh")}重算 ${st.faces_stale} 张旧人脸</button>` : ""}
          ${st && st.model_action === "confirm_identity" ? `<button class="btn sm" id="fAdoptModel" title="确认 models 目录里现在的这个模型文件就是当初生成这些旧特征的那一个">${icon("check")}确认模型身份</button>` : ""}
          <span class="field-help" id="fCounters">${counterText(st)}</span>
        </div>
        <p class="field-help mt-2" id="fModel">${modelText(st)}</p>
        <p class="field-help mt-2" id="fQueue">${queueText(st)}</p>
        <p class="field-help mt-2" id="fConsist">历史资料一致性：检查中…</p>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>人物库</h3><span class="sub right">一个人可以录入多张，匹配时取最高分</span></div>
      <div class="card-body">
        <div class="form-grid">
          <label class="field c4"><span>姓名</span><input id="pName" placeholder="张三"></label>
          <label class="field c5"><span>备注</span><input id="pNote" placeholder="家人 / 快递员"></label>
          <div class="field c3 self-end"><button class="btn primary" id="pAdd">${icon("plus")}新建人物</button></div>
        </div>
      </div>
      <div class="table-wrap">
        <table class="tbl">
          <thead><tr><th>人物</th><th class="num">人脸数</th><th class="num">创建</th><th>操作</th></tr></thead>
          <tbody>${rows}</tbody>
        </table>
      </div>
    </div>

    <div class="card">
      <div class="card-head"><h3>试一张照片</h3><span class="sub right">不写入人物库，只看会认出谁</span></div>
      <div class="card-body">
        <div class="chips">
          <input id="ftFile" type="file" accept="image/*">
          <button class="btn" id="ftGo">${icon("search")}开始识别</button>
        </div>
        <div class="chips mt-2">
          <select id="ftLens" class="select-sm">${lenses().map(({ cam, lens }) => `<option value="${esc(lens.id)}">${esc(cam.name)} · ${esc(lensName(lens.id))}</option>`).join("")}</select>
          <button class="btn" id="ftLive">${icon("snap")}用当前画面试一次</button>
        </div>
        <p class="field-help mt-2">「用当前画面试一次」会抓这个镜头此刻的一帧来跑识别，不写入人物库。</p>
        <div id="ftOut" class="mt-3"></div>
      </div>
    </div>`;

  const upload = async (url, file) => {
    const fd = new FormData();
    fd.append("file", file);
    const res = await fetch(url, {
      method: "POST",
      headers: { Authorization: `Bearer ${token()}` },
      body: fd,
    });
    const j = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(j.message || `HTTP ${res.status}`);
    return j;
  };

  api("/api/faces/consistency").then((fc) => {
    const el = body.querySelector("#fConsist");
    if (el) el.textContent = consistencyText(fc);
  }).catch(() => {
    const el = body.querySelector("#fConsist");
    if (el) el.textContent = "历史资料一致性：检查失败（不影响已有资料）";
  });

  saveBtn("#fSave", async (e) => {
    e.currentTarget.disabled = true;
    await save({
      face_enabled: chk("#fOn"),
      face_keep_unknown: chk("#fKeep"),
      face_min_score: num("#fScore"),
      face_match_threshold: num("#fThr"),
      face_match_margin: num("#fMargin"),
      face_min_face_px: num("#fPx"),
      face_cooldown_sec: num("#fCool"),
      notify_persons: [...body.querySelectorAll("#fPeople .chip-btn.on")].map((b) => b.dataset.np),
    }, "人脸设置已保存");
    e.currentTarget.disabled = false;
  });

  body.querySelector("#fPeople").onclick = (e) => {
    const b = e.target.closest("button[data-np]");
    if (b) b.classList.toggle("on");
  };

  const rebuildBtn = body.querySelector("#fRebuild");
  if (rebuildBtn) rebuildBtn.onclick = async (e) => {
    e.currentTarget.disabled = true;
    try {
      const r = await api("/api/faces/rebuild", { method: "POST", body: {}, timeout: 300000 });
      toast(r.message || "重算完成", "ok");
      renderFace(ctx);
    } catch (err) {
      toast(err.message, "err");
      e.currentTarget.disabled = false;
    }
  };

  const adoptBtn = body.querySelector("#fAdoptModel");
  if (adoptBtn) adoptBtn.onclick = async (e) => {
    e.currentTarget.disabled = true;
    try {
      const j = await api("/api/faces/model/adopt", { method: "POST", body: {}, timeout: 60000 });
      toast(`已确认 ${j.adopted || 0} 张旧人脸属于当前模型`, "ok");
      renderFace(ctx);
    } catch (err) {
      toast(err.message, "err");
      e.currentTarget.disabled = false;
    }
  };

  body.querySelector("#fCalib").onclick = async (e) => {
    const btn = e.currentTarget;
    btn.disabled = true;
    try {
      const j = await api("/api/faces/calibrate", { timeout: 60000 });
      const c = j.calibration || {};
      toast(c.hint || "没有可标定的数据", "ok", 7000);
    } catch (err) {
      toast(err.message, "err", 4500);
    }
    btn.disabled = false;
  };

  const scanSummary = (r) => {
    const parts = [`本次看了 ${r.scanned || 0} 个事件`];
    if (r.stored) parts.push(`新存 ${r.stored} 张`);
    if (r.merged) parts.push(`合并 ${r.merged} 张`);
    if (r.rejected) parts.push(`挡下 ${r.rejected} 张`);
    if (r.failed) parts.push(`${r.failed} 个待重试`);
    if (r.blocked) parts.push(`${r.blocked} 个等存储恢复`);
    if (r.permanent) parts.push(`${r.permanent} 个录像已不可读`);
    if (r.cancelled) parts.push(`${r.cancelled} 个被中断`);
    if (r.pending) parts.push(`队列还剩 ${r.pending} 个`);
    return parts.join("，");
  };

  const retryBtn = body.querySelector("#fRetryScan");
  if (retryBtn) retryBtn.onclick = async (e) => {
    const btn = e.currentTarget;
    const label = btn.innerHTML;
    btn.disabled = true;
    btn.innerHTML = `${icon("refresh")}重试中…`;
    try {
      const j = await api("/api/faces/scan", { method: "POST", body: { hours: 24, limit: 40, retry_failed: true }, timeout: 300000 });
      const r = j.result || {};
      toast(`重新排队 ${j.requeued || 0} 个，${scanSummary(r)}`, j.requeued ? "ok" : "warn", 6000);
      if (j.message) toast(j.message, "warn", 6000);
      renderFace(ctx);
    } catch (err) {
      toast(err.message || "重试失败", "err");
    } finally {
      btn.disabled = false;
      btn.innerHTML = label;
    }
  };

  const pauseBtn = body.querySelector("#fScanPause");
  if (pauseBtn) pauseBtn.onclick = async (e) => {
    const btn = e.currentTarget;
    const wasPaused = !!(st && st.worker && st.worker.paused);
    btn.disabled = true;
    try {
      await api(`/api/faces/scan/${wasPaused ? "resume" : "pause"}`, { method: "POST" });
      toast(wasPaused ? "回扫已继续" : "回扫已暂停，实时预览优先", "ok", 3000);
      renderFace(ctx);
    } catch (err) {
      toast(err.message || "操作失败", "err");
      btn.disabled = false;
    }
  };

  body.querySelector("#fScanNative").onclick = async (e) => {
    const btn = e.currentTarget;
    const label = btn.innerHTML;
    btn.disabled = true;
    btn.innerHTML = `${icon("refresh")}回扫中…`;
    try {
      const j = await api("/api/faces/scan", { method: "POST", body: { hours: 24, limit: 40 }, timeout: 300000 });
      const r = j.result || {};
      toast(scanSummary(r), r.stored || r.merged ? "ok" : "warn", 6000);
      if (j.message) toast(j.message, "warn", 6000);
      renderFace(ctx);
    } catch (err) {
      toast(err.message || "回扫失败", "err");
    } finally {
      btn.disabled = false;
      btn.innerHTML = label;
    }
  };

  body.querySelector("#pAdd").onclick = async (e) => {
    const name = txt("#pName");
    if (!name) return toast("先填姓名", "err");
    e.currentTarget.disabled = true;
    try {
      await api("/api/persons", { method: "POST", body: { name, note: txt("#pNote") } });
      toast("已创建", "ok");
      renderFace(ctx);
    } catch (err) {
      toast(err.message, "err", 4000);
      e.currentTarget.disabled = false;
    }
  };

  body.querySelectorAll("[data-person-del]").forEach((btn) => {
    btn.onclick = async () => {
      if (!(await confirmDialog({ title: "删除人物？", text: "这个人的人脸特征和事件关联都会一起删除。", okText: "删除", danger: true }))) return;
      try {
        await api(`/api/persons/${btn.dataset.personDel}`, { method: "DELETE" });
        toast("已删除", "ok");
        renderFace(ctx);
      } catch (err) { toast(err.message, "err", 4000); }
    };
  });

  body.querySelectorAll("[data-face-add]").forEach((btn) => {
    btn.onclick = () => {
      const id = btn.dataset.faceAdd;
      const person = people.find((p) => String(p.id) === String(id));
      const urls = [];
      let picked = 0;
      let closed = false;
      let gen = 0;
      let abort = null;
      let submitting = false;
      let listIds = new Set();
      const release = () => { urls.forEach((u) => URL.revokeObjectURL(u)); urls.length = 0; };

      const m = modal({
        title: `录入人脸${person ? ` · ${esc(person.name)}` : ""}`,
        html: `<p class="field-help">下面是最近事件里检测到的人脸，点一张选中就能录入——不用自己找照片。</p>
          <div class="chips mt-2" id="fpScope">
            <button type="button" class="chip-btn on" data-scope="unknown">还没命名</button>
            <button type="button" class="chip-btn" data-scope="all">全部（含已识别）</button>
            <button type="button" class="btn sm ghost" id="fpScan">${icon("refresh")}扫描最近事件</button>
            <select class="select-sm" id="fpSort" title="列表顺序">
              <option value="recent">最近</option>
              <option value="quality">最清晰</option>
              <option value="score">检测分最高</option>
            </select>
            <span class="field-help" id="fpInfo"></span>
          </div>
          <div class="face-pick mt-2" id="fpGrid"><div class="spin-row"><div class="spinner"></div>加载中…</div></div>
          <details class="mt-3">
            <summary class="field-help">列表里没有？上传一张照片</summary>
            <div class="chips mt-2"><input id="fpFile" type="file" accept="image/*">
              <button class="btn sm" id="fpUp">上传并录入</button></div>
          </details>`,
        footer: `<button class="btn" data-close>取消</button><button class="btn primary" id="fpGo" disabled>录入所选</button>`,
        onClose: () => { closed = true; if (abort) abort.abort(); release(); },
      });
      const grid = m.body.querySelector("#fpGrid");
      const info = m.body.querySelector("#fpInfo");
      const sortSel = m.body.querySelector("#fpSort");
      const curSort = () => (sortSel ? sortSel.value : "recent");
      const go = m.foot.querySelector("#fpGo");

      const load = async (scope, sort) => {
        const my = ++gen;
        if (abort) abort.abort();
        abort = new AbortController();
        release();
        picked = 0;
        listIds = new Set();
        go.disabled = true;
        grid.innerHTML = `<div class="spin-row"><div class="spinner"></div>加载中…</div>`;
        info.textContent = "";
        let list = [];
        try {
          list = (await api(`/api/faces/candidates?limit=24&scope=${scope}&sort=${sort || "recent"}`, { signal: abort.signal })).candidates || [];
        } catch (err) {
          if (closed || my !== gen) return;
          grid.innerHTML = `<div class="empty">${icon("alert")}<b>读取失败</b>${esc(err.message)}</div>`;
          return;
        }
        if (closed || my !== gen) return;
        if (!list.length) {
          grid.innerHTML = `<div class="empty">${icon("user")}<b>还没有可挑选的人脸</b>只收正对镜头、看得清的脸（检测分 ≥ 0.62、脸宽 ≥ 24 像素、脸落在人框内、清晰度和朝向过质量门限）。让人站到镜头前正对镜头再点「扫描最近事件」。</div>`;
          return;
        }
        listIds = new Set(list.map((c) => c.id));
        grid.innerHTML = list.map((c) => {
          const stateTxt = c.state === "suspect" ? " · 拿不准" : (c.name ? ` · ${esc(c.name)}` : "");
          const q = c.quality ? ` · 质量 ${c.quality}` : "";
          const times = c.seen > 1 ? ` · 出现 ${c.seen} 次` : "";
          return `<button type="button" class="face-item${c.state === "suspect" ? " suspect" : ""}" data-cid="${c.id}" title="${fmtDate(c.created_at)} · 分数 ${c.score}${q}${times}">
          <img data-cid="${c.id}" alt="人脸">
          <span>${fmtDate(c.created_at).slice(5)}${stateTxt}${c.seen > 1 ? ` ×${c.seen}` : ""}</span></button>`;
        }).join("");
        await Promise.all(list.map(async (c) => {
          try {
            const res = await fetch(c.thumb, { headers: { Authorization: `Bearer ${token()}` }, signal: abort.signal });
            if (!res.ok) return;
            const url = URL.createObjectURL(await res.blob());
            if (closed || my !== gen) { URL.revokeObjectURL(url); return; }
            urls.push(url);
            const img = grid.querySelector(`img[data-cid="${c.id}"]`);
            if (img) img.src = url;
          } catch {}
        }));
        if (closed || my !== gen) return;
        if (scope === "unknown") info.textContent = "只显示还没命名的人脸。";
      };

      grid.onclick = (e) => {
        const item = e.target.closest(".face-item");
        if (!item || submitting) return;
        const cid = Number(item.dataset.cid) || 0;
        if (!listIds.has(cid)) return;
        grid.querySelectorAll(".face-item.on").forEach((el) => el.classList.remove("on"));
        item.classList.add("on");
        picked = cid;
        go.disabled = !picked;
      };
      m.body.querySelector("#fpScope").onclick = (e) => {
        const b = e.target.closest("button[data-scope]");
        if (!b) return;
        m.body.querySelectorAll("#fpScope .chip-btn").forEach((el) => el.classList.toggle("on", el === b));
        load(b.dataset.scope, curSort());
      };

      const scan = m.body.querySelector("#fpScan");
      scan.onclick = async () => {
        if (scan.disabled || closed) return;
        const label = scan.innerHTML;
        scan.disabled = true;
        scan.innerHTML = "扫描中…";
        try {
          const j = await api("/api/faces/candidates/scan", { method: "POST", body: {} });
          if (closed) return;
          if (j.stored > 0) toast(`找到 ${j.stored} 张人脸`, "ok");
          else toast(j.message || "最近的事件里没有可用的人脸", "warn", 4500);
          const cur = m.body.querySelector("#fpScope .chip-btn.on");
          await load(cur ? cur.dataset.scope : "unknown", curSort());
        } catch (err) {
          if (!closed) toast(err.message, "err", 4500);
        }
        if (!closed) { scan.disabled = false; scan.innerHTML = label; }
      };

      const finish = (msg) => {
        if (closed) return;
        closed = true;
        if (abort) abort.abort();
        toast(msg, "ok");
        release();
        m.close();
        renderFace(ctx);
      };

      go.onclick = async () => {
        if (!picked || submitting || closed || !listIds.has(picked)) return;
        submitting = true;
        go.disabled = true;
        try {
          await api(`/api/persons/${id}/faces`, { method: "POST", body: { candidate_id: picked } });
          finish("已录入这张人脸");
        } catch (err) {
          if (!closed) {
            toast(err.message, "err", 4500);
            submitting = false;
            go.disabled = !picked;
          }
        }
      };

      m.body.querySelector("#fpUp").onclick = async (e) => {
        const file = m.body.querySelector("#fpFile").files[0];
        if (!file) return toast("先选一张照片", "err");
        if (submitting || closed) return;
        const btnEl = e.currentTarget;
        submitting = true;
        btnEl.disabled = true;
        try {
          await upload(`/api/persons/${id}/faces`, file);
          finish("已从照片录入");
        } catch (err) {
          if (!closed) {
            toast(err.message, "err", 4500);
            submitting = false;
            btnEl.disabled = false;
          }
        }
      };

      if (sortSel) sortSel.onchange = () => {
        const on = m.body.querySelector("#fpScope .chip-btn.on");
        load(on ? on.dataset.scope : "unknown", curSort());
      };
      load("unknown", curSort());
    };
  });

  body.querySelectorAll("[data-face-list]").forEach((btn) => {
    btn.onclick = async () => {
      const id = btn.dataset.faceList;
      let faces = [];
      try {
        faces = (await api(`/api/persons/${id}/faces`)).faces || [];
      } catch (err) { return toast(err.message, "err"); }
      const list = faces.map((f) => `<tr>
        <td class="num">#${f.id}</td>
        <td>${esc(f.source || "—")}</td>
        <td class="num">${fmtDate(f.created_at)}</td>
        <td><button class="btn sm ghost danger" data-face-del="${f.id}" data-pid="${id}">删除</button></td></tr>`).join("")
        || `<tr><td colspan="4"><div class="empty">${icon("user")}<b>还没有录入人脸</b>至少录一张才能认出这个人。</div></td></tr>`;
      const m = modal({
        title: "已录入的人脸",
        html: `<div class="table-wrap"><table class="tbl"><thead><tr><th>编号</th><th>来源</th><th>时间</th><th></th></tr></thead><tbody>${list}</tbody></table></div>`,
        footer: `<button class="btn primary" id="flSuggest">从候选里挑</button><button class="btn" data-close>关闭</button>`,
      });
      const sg = m.foot.querySelector("#flSuggest");
      if (sg) sg.onclick = () => {
        const person = people.find((p) => String(p.id) === String(id));
        suggestModal(id, person ? person.name : "", () => {
          m.close();
          renderFace(ctx);
        });
      };
      m.body.querySelectorAll("[data-face-del]").forEach((b) => {
        b.onclick = async () => {
          try {
            await api(`/api/persons/${b.dataset.pid}/faces/${b.dataset.faceDel}`, { method: "DELETE" });
            m.close();
            renderFace(ctx);
            toast("已删除", "ok");
          } catch (err) { toast(err.message, "err", 4000); }
        };
      });
    };
  });

  const rejectText = { low_score: "分数不够", too_small: "脸太小", no_person: "不在人身上", too_dark: "太暗" };
  const drawFaces = (out, faces, hint) => {
    if (!faces.length) {
      out.innerHTML = `<div class="empty">${icon("alert")}<b>没有检测到人脸</b>${esc(hint)}</div>`;
      return;
    }
    const kept = faces.filter((f) => !f.rejected).length;
    out.innerHTML = `<div class="table-wrap"><table class="tbl"><thead><tr><th>结果</th><th class="num">检测分</th><th class="num">匹配分</th><th class="num">人脸尺寸</th><th>会进候选</th></tr></thead><tbody>${
      faces.map((f) => `<tr><td>${f.matched ? `<span class="badge ok">${esc(f.name)}</span>` : `<span class="badge">陌生人</span>`}</td>
        <td class="num">${f.score}</td><td class="num">${f.matched ? f.match : "—"}</td>
        <td class="num">${Math.round(f.box.w)}×${Math.round(f.box.h)}</td>
        <td>${f.rejected ? `<span class="badge warn">不会 · ${esc(rejectText[f.rejected] || f.rejected)}</span>` : `<span class="badge ok">会</span>`}</td></tr>`).join("")}</tbody></table></div>
      <p class="field-help mt-2">${kept ? `其中 ${kept} 张会被收进候选池。` : "这张画面里的脸都不会被收进候选池——真人正对镜头、光线够亮、人框够大时才会。"}</p>`;
  };

  body.querySelector("#ftGo").onclick = async (e) => {
    const btn = e.currentTarget;
    const file = body.querySelector("#ftFile").files[0];
    if (!file) return toast("先选一张照片", "err");
    btn.disabled = true;
    const out = body.querySelector("#ftOut");
    out.innerHTML = `<div class="spin-row"><div class="spinner"></div>识别中…</div>`;
    try {
      const r = await upload("/api/faces/test", file);
      drawFaces(out, r.faces || [], "换一张更正面、光线更好的照片试试。");
    } catch (err) {
      out.innerHTML = `<div class="msg err">${esc(err.message)}</div>`;
    }
    btn.disabled = false;
  };

  body.querySelector("#ftLive").onclick = async (e) => {
    const btn = e.currentTarget;
    const lens = body.querySelector("#ftLens").value;
    if (!lens) return toast("还没有镜头", "warn");
    const out = body.querySelector("#ftOut");
    btn.disabled = true;
    out.innerHTML = `<div class="spin-row"><div class="spinner"></div>抓取画面并识别…</div>`;
    try {
      const res = await fetch(mediaURL(`/api/preview?lens=${encodeURIComponent(lens)}&ts=${Date.now()}`), {
        headers: { Authorization: `Bearer ${token()}` },
      });
      if (!res.ok) throw new Error(`取不到画面（HTTP ${res.status}）：这个镜头现在没有解码，先确认它的「检测」是开着的`);
      const blob = await res.blob();
      const file = new File([blob], "live.jpg", { type: blob.type || "image/jpeg" });
      const r = await upload("/api/faces/test", file);
      drawFaces(out, r.faces || [], "站到镜头前、正面对着镜头、别背光，再点一次。");
    } catch (err) {
      out.innerHTML = `<div class="msg err">${esc(err.message)}</div>`;
    }
    btn.disabled = false;
  };
}
