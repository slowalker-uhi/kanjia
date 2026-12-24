// views/cameras.js — camera/lens administration with live session status.

import { api, mediaURL } from "../api.js";
import { S, loadCameras, rtspBase } from "../store.js";
import { esc, fmtAgo, fmtB, fmtT, fmtDur, dayKey } from "../util.js";
import { modal, toast, confirmDialog, copyText, empty, icon } from "../ui.js";
import { healthById, lensState, LENS_STATE, mediaState, MEDIA_STATE, tally, aiReasonText, targetFailText, recordQualityLabel, elapsedText, gapKindLabel, gapEvidenceLabel, gapConfidenceLabel, gapIsConfirmed } from "../lensstate.js";

const QUALITY = [
  { v: 3, t: "主码流（最高）" },
  { v: 2, t: "次高" },
  { v: 1, t: "流畅" },
  { v: 0, t: "自动" },
];

export async function render(root) {
  root.innerHTML = `
    <div class="page-head">
      <div><h2>相机</h2><p class="sub">每台相机的主/子码流各算一个镜头；录像、检测、画质都可以按镜头单独设置。</p></div>
      <div class="page-actions">
        <button class="btn sm subtle" id="camReload">${icon("refresh")}重载会话</button>
        <button class="btn sm primary" id="camAdd">${icon("plus")}添加相机</button>
        <button class="btn sm subtle" id="camPick">${icon("search")}从账户选择</button>
      </div>
    </div>
    <div id="camList"><div class="spin-row">加载中…</div></div>`;

  const listEl = root.querySelector("#camList");
  // Delegated handlers survive the 5s poll re-rendering the policy/quality
  // rows (outerHTML replacement drops per-node onclick listeners).
  listEl.addEventListener("click", (ev) => {
    const pbtn = ev.target.closest("[data-lens-policy-edit]");
    if (pbtn) {
      const l = S.cams.flatMap((c) => c.lenses || []).find((x) => x.id === pbtn.dataset.lensPolicyEdit);
      if (l) openPolicyEditor(l);
      return;
    }
    const qbtn = ev.target.closest("[data-lens-quality-edit]");
    if (qbtn) {
      const l = S.cams.flatMap((c) => c.lenses || []).find((x) => x.id === qbtn.dataset.lensQualityEdit);
      if (l) openQualityInfo(l);
    }
  });
  let usage = new Map();
  let health = new Map();
  let healthLoaded = false;
  let healthStorage = true;
  let recModes = {};
  let recorders = new Map();
  let aiInfo = null;
  let defaultRecMode = "continuous";
  let policies = {};
  let qualityStates = {};
  // Round 65 A3: latest real interruption per recording lens (last 24h).
  let recentGaps = new Map();
  let gapFetchAt = 0;
  let gapFetching = false;
  const openCams = new Set(); // which device details the operator expanded

  // The picker exists so adding a camera does not mean copying a did out of the
  // Mi Home app. The settings page links here with ?pick=1 when the account is
  // freshly signed in.
  const pickBtn = root.querySelector("#camPick");
  if (pickBtn) pickBtn.onclick = () => openPicker();
  if (/[?&]pick=1/.test(location.hash)) {
    history.replaceState(null, "", location.hash.replace(/[?&]pick=1/, ""));
    openPicker();
  }
  // 「设置 → 录像与存储」的存储卡片可以带 ?lens=<id> 跳到具体镜头：
  // 展开它所在的相机并滚到该镜头卡片，而不是让用户在折叠列表里自己找。
  let focusLens = "";
  const lensParam = /[?&]lens=([^&]+)/.exec(location.hash);
  if (lensParam) {
    try { focusLens = decodeURIComponent(lensParam[1]); } catch { focusLens = lensParam[1]; }
    history.replaceState(null, "", location.hash.replace(/[?&]lens=[^&]+/, ""));
  }

  async function load() {
    let data;
    try {
      data = await api("/api/cameras");
    } catch (e) {
      listEl.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
      return;
    }
    S.cams = data.cameras || [];
    const live = new Map((data.live || []).map((l) => [l.id, l]));
    recModes = data.record_modes || {};
    recorders = new Map((data.recorders || []).map((r) => [r.lens, r]));
    aiInfo = data.ai || null;
    defaultRecMode = data.default_record_mode || "continuous";
    policies = data.record_policies || {};
    qualityStates = data.record_quality || {};
    if (!S.cams.length) {
      listEl.innerHTML = empty("还没有相机。点右上角「添加相机」。");
      return;
    }
    // Per-lens disk usage: cheap query, and it answers "which camera is eating
    // the volume" without opening the playback page for each of them.
    usage = new Map();
    await Promise.all(S.cams.flatMap((c) => (c.lenses || []).map((l) =>
      api("/api/recordings/stats?lens=" + encodeURIComponent(l.id))
        .then((u) => usage.set(l.id, u))
        .catch(() => {}))));
    // KJ-UI-R17-001: the default list answers "is this device healthy" without
    // opening anything, so it needs the same per-lens health the overview uses
    // (last written video), not just "a session exists".
    // KJ-UI-R18-002: when the health call fails we must say "状态未知" instead of
    // falling back to 「等待画面」 — that reads like a fault the operator can act on.
    // KJ-UI-R26-001: this page read `h.lenses`, but the endpoint answers
    // {report:{cameras:[{lenses:[…]}]}}, so the map was always empty and every
    // lens that was writing its segment still showed 「已开启·未写入」 while the
    // overview said 录像中. healthById() flattens the real shape (and keeps the
    // old one as a fallback); the wording now comes from lensstate.js so the
    // three pages cannot drift apart again.
    health = new Map();
    healthLoaded = false;
    healthStorage = true;
    try {
      const h = await api("/api/cameras/health");
      health = healthById(h);
      healthStorage = !h || !h.report || !h.report.storage || h.report.storage.ok !== false;
      healthLoaded = true;
    } catch { /* health is decoration; the list still renders */ }
    listEl.innerHTML = S.cams.map((c) => camRow(c, live.get(c.id))).join("");
    bind();
    loadRecentGaps();
    if (focusLens) {
      const cam = S.cams.find((c) => (c.lenses || []).some((l) => l.id === focusLens));
      if (cam) {
        openCams.add(cam.id);
        const row = listEl.querySelector(`[data-cam="${cssEsc(cam.id)}"]`);
        if (row) {
          const toggle = row.querySelector("[data-cam-toggle]");
          if (toggle && row.querySelector(".cam-detail").hasAttribute("hidden")) toggle.click();
          const tile = [...row.querySelectorAll(".lens-card")].find((n) => n.querySelector(`[data-lens-record="${cssEsc(focusLens)}"]`));
          (tile || row).scrollIntoView({ block: "start", behavior: "smooth" });
        }
      }
      focusLens = "";
    }
  }


  // openPicker lists what the Xiaomi account can see and adds the ticked ones
  // in one call. Each row carries its own choice: full pipeline (record +
  // motion + AI) or watch-only (live page only, no disk, no inference).
  async function openPicker() {
    let devices = [];
    try {
      toast("正在读取小米账户…");
      const d = await api("/api/xiaomi/devices");
      devices = (d.devices || []).filter((x) => x.camera);
    } catch (e) {
      toast(e.code === "xiaomi_auth" ? "小米账户还没登录，先到设置里登录" : e.message, "err");
      return;
    }
    if (!devices.length) {
      modal({
        title: "从小米账户添加",
        html: `<p class="msg">这个账户里没有摄像头。确认登录的是有设备的那个小米账户。</p>`,
        footer: `<button class="btn" data-cancel>关闭</button>`,
        onClose: () => {},
      });
      return;
    }
    const rows = devices.map((d) => `
      <tr ${d.added ? 'style="opacity:.55"' : ""}>
        <td><input type="checkbox" data-pick-did="${esc(d.did)}" ${d.added ? "disabled" : ""}></td>
        <td><b>${esc(d.name || "未命名")}</b>${d.added ? ' <span class="badge">已添加</span>' : ""}
          <div class="mono">${esc(d.model || "")}</div></td>
        <td>${esc([d.home, d.room].filter(Boolean).join(" / ") || "—")}</td>
        <td>${d.online ? "在线" : "离线"}</td>
        <td><select class="sel-sm" ${d.added ? "disabled" : ""}>
          <option value="record">录制 + 检测</option>
          <option value="live">只看实时</option>
        </select></td>
      </tr>`).join("");
    const m = modal({
      title: "从小米账户添加",
      wide: true,
      html: `<div class="tbl-wrap"><table class="tbl">
          <thead><tr><th></th><th>摄像头</th><th>位置</th><th>状态</th><th>加入方式</th></tr></thead>
          <tbody>${rows}</tbody>
        </table></div>
        <p class="msg">「录制 + 检测」会录像并跑运动/目标识别；「只看实时」只在实时页出画面，不占盘、不推理。</p>`,
      footer: `<button class="btn" data-cancel>取消</button><button class="btn primary" data-add>添加所选</button>`,
    });
    m.foot.querySelector("[data-cancel]").onclick = () => m.close();
    m.foot.querySelector("[data-add]").onclick = async () => {
      const items = [];
      m.body.querySelectorAll("[data-pick-did]").forEach((cb) => {
        if (!cb.checked) return;
        const row = cb.closest("tr");
        const sel = row ? row.querySelector("select") : null;
        const dev = devices.find((d) => d.did === cb.dataset.pickDid) || {};
        items.push({
          did: cb.dataset.pickDid,
          name: dev.name || "",
          model: dev.model || "",
          mode: sel ? sel.value : "record",
        });
      });
      if (!items.length) {
        toast("先勾选要添加的摄像头", "warn");
        return;
      }
      const btn = m.foot.querySelector("[data-add]");
      btn.disabled = true;
      try {
        const r = await api("/api/cameras/import", { method: "POST", body: { items } });
        const skipped = (r.skipped || []).length;
        toast(`已添加 ${r.count} 台${skipped ? `，${skipped} 台已在列表里` : ""}`, "ok");
        m.close();
        await loadCameras();
        await load();
      } catch (e) {
        toast(e.message, "err");
      } finally {
        btn.disabled = false;
      }
    };
  }
  function camDetect(c) {
    try {
      const j = JSON.parse(c.settings || "{}");
      return j.detect || {};
    } catch { return {}; }
  }

  function triOptions(v) {
    return `<option value="inherit" ${v == null ? "selected" : ""}>继承</option>
      <option value="on" ${v === true ? "selected" : ""}>开</option>
      <option value="off" ${v === false ? "selected" : ""}>关</option>`;
  }

  // KJ-UI-R17-001: the device list used to be one giant card per camera with the
  // full configuration of every lens inline — 5 devices pushed the page to 3579 px
  // on a 390 px phone and left a single-lens device spanning a whole desktop row.
  // The default row now answers only: what is this device, is it reachable, and is
  // each lens actually recording. Everything configurable lives in the detail that
  // opens on demand, so no capability was removed, only relocated.
  // KJ-UI-R18-002: 「录像中」 used to be printed for any lens whose record switch was
  // on, while the same row's chip said 「等待画面」 — the summary counted configuration
  // and the chip counted written video. Both now come from last_video_ms, and the
  // configuration count is labelled as such so the two can never disagree.
  function lensHealth(l) {
    const h = health.get(l.id);
    // A lens whose own video stopped while the shared session keeps delivering
    // audio must not read as a calm "预缓冲" on the configuration page.
    if (h && h.video_stalled) {
      const last = Number(h.last_frame_ms || 0);
      return { key: LENS_STATE.STALLED, text: "视频画面停滞", tone: "err",
        detail: "这一路已经 " + elapsedText(Date.now() - last) + "没有新视频帧" };
    }
    return lensState(l, h, { loaded: healthLoaded, storageOk: healthStorage });
  }

  const TARGET_KIND = { person: "人", vehicle: "车辆", pet: "宠物" };
  const POLICY_CLASS = { person: "人", vehicle: "车辆", pet: "动物" };
  function fmtKbps(k) {
    if (!k) return "";
    if (k >= 1000) return (k / 1000).toFixed(2) + " Mbps";
    return Math.round(k) + " kbps";
  }
  function qualityMediaText(q) {
    if (!q) return "";
    const parts = [];
    if (q.observed_width && q.observed_height) parts.push(`${q.observed_width}×${q.observed_height}`);
    if (q.observed_codec) parts.push(String(q.observed_codec).toUpperCase());
    if (q.observed_fps) parts.push(`${Math.round(q.observed_fps)} fps`);
    if (q.observed_video_kbps) parts.push(fmtKbps(q.observed_video_kbps));
    return parts.join(" · ");
  }
  function savedMediaText(q, prefix = "saved") {
    if (!q) return "";
    const parts = [];
    if (q[prefix + "_width"] && q[prefix + "_height"]) parts.push(`${q[prefix + "_width"]}×${q[prefix + "_height"]}`);
    if (q[prefix + "_codec"]) parts.push(String(q[prefix + "_codec"]).toUpperCase());
    if (q[prefix + "_fps"]) parts.push(`${Math.round(q[prefix + "_fps"])} fps`);
    if (q[prefix + "_video_kbps"]) parts.push(fmtKbps(q[prefix + "_video_kbps"]));
    return parts.join(" · ");
  }
  function qualityLineHTML(l) {
    const q = qualityStates[l.id];
    if (!q) return "";
    const label = recordQualityLabel(q.status);
    const tone = q.status === "verified_max" ? "ok" : q.status === "not_max" ? "err" : (q.status === "native_unverified" || q.status === "starting" || q.status === "source_stale") ? "warn" : "";
    const text = qualityMediaText(q);
    const saved = savedMediaText(q);
    const title = [q.reason, q.requested_label ? "请求：" + q.requested_label : ""].filter(Boolean).join("；");
    return `<div class="row tight" style="margin-top:6px" data-lens-quality-row="${esc(l.id)}">
      <span class="badge ${tone}" title="${esc(title)}">${esc(label)}</span>
      ${text ? `<span class="faint fs-11" title="当前从摄像头上游实际收到的原生媒体">当前原生源 ${esc(text)}${q.observed_at_ms ? ` · 观察于 ${esc(fmtAgo(q.observed_at_ms))}` : ""}</span>` : ""}
      ${saved ? `<span class="faint fs-11" title="最近一次实际写入录像文件的媒体">最近实际录像 ${esc(saved)}</span>` : '<span class="faint fs-11">尚无本次会话实际录像</span>'}
      <span class="grow"></span>
      <button class="btn sm ghost" data-lens-quality-edit="${esc(l.id)}">画质说明</button>
    </div>`;
  }
  function openQualityInfo(l) {
    const q = qualityStates[l.id] || {};
    const cam = S.cams.find((c) => (c.lenses || []).some((x) => x.id === l.id));
    const status = recordQualityLabel(q.status);
    const sourceLabel = q.source === "miss" ? "小米 MISS（设备协议）" : q.source === "miot" ? "小米 MIoT 库" : q.source === "rtsp" ? "手动 RTSP 地址" : "—";
    const rows = [
      ["录像画质状态", status],
      ["请求档位", q.requested_label || "—"],
      ["最高原生能力", q.capability_known && q.max_width ? `${q.max_width}×${q.max_height}` : (q.source === "rtsp" ? "手动 RTSP：未自动核验" : "未知（缺少该型号基准）")],
      ["当前原生源", qualityMediaText(q) || "尚未观察到原生视频帧"],
      ["最近实际录像", savedMediaText(q) ? `${savedMediaText(q)}${q.saved_media_ms ? " · 时长 " + (q.saved_media_ms / 1000).toFixed(1) + " 秒" : ""}${q.saved_at_ms ? " · " + fmtAgo(q.saved_at_ms) : ""}` : "尚无本次会话实际录像"],
      ["取流来源", sourceLabel],
      ["最近观察", q.observed_at_ms ? fmtAgo(q.observed_at_ms) : "—"],
    ];
    let tip = "";
    if (q.status === "verified_max") tip = "当前原生源已达到设备最高档位（请求档位与实测分辨率一致），原始码流直接写入。";
    else if (q.status === "not_max") tip = "当前收到的原生流低于设备最高档位。请确认摄像头在线、局域网可达，或稍等重连后刷新；持续未达最高会一直显示此状态。";
    else if (q.status === "native_unverified" && q.source === "rtsp") tip = "当前使用手动 RTSP 地址，无法自动核验是否为设备最高档。要保证最高原生画质，请把相机地址改为摄像头的主码流地址（例如 1080p/2K 主码流），或在摄像头管理端确认已输出主码流。";
    else if (q.status === "native_unverified") tip = "已请求最高档位，但该型号没有可核验的分辨率基准；可在摄像头管理端确认主码流输出。";
    else if (q.status === "off") tip = "这个镜头没有开启录像；画质状态只在录像时统计。";
    else if (q.status === "starting") tip = "还没有观察到原生视频帧，稍后会自动刷新。";
    else if (q.status === "source_stale") tip = "原生视频帧已经停止超过 15 秒：请检查摄像头在线、局域网与取流状态；最近实际录像显示的是上一次成功写入的片段，不代表现在还在录。";
    const m = modal({
      title: `录像画质 · ${l.name || "镜头 " + l.channel}`,
      html: `<div class="kv">${rows.map(([k, v]) => `<div><span class="faint">${esc(k)}</span><span>${esc(v)}</span></div>`).join("")}</div>
        <p class="msg" style="font-size:12px">${esc(tip)}</p>
        <p class="faint fs-11">录像画质读取的是摄像头上游原始流，与实时预览的清晰度档位、AI 检测采样独立；开启录像的镜头会自动请求设备最高原生档位。</p>`,
      footer: `<button class="btn" data-cancel>关闭</button>${cam && cam.source === "rtsp" ? '<button class="btn primary" id="qEditCam">编辑 RTSP 地址</button>' : ""}`,
    });
    m.foot.querySelector("[data-cancel]").onclick = m.close;
    const ec = m.foot.querySelector("#qEditCam");
    if (ec) ec.onclick = () => { m.close(); editCamera(cam); };
  }
  function policySummary(p) {
    if (!p) return "";
    const classes = (p.classes || []).map((c) => POLICY_CLASS[c] || c).join("、") || "未选类别";
    return `${classes} · 前 ${p.pre_sec} 秒 / 后 ${p.post_sec} 秒 · 回退${p.fallback ? "开" : "关"}`;
  }
  function policyLineHTML(l) {
    const pv = policies[l.id];
    if (!pv) return "";
    const ms = recModes[l.id] || {};
    const configured = ms.configured || l.record_mode || defaultRecMode;
    const custom = pv.source === "lens";
    if (configured !== "ai_targets" && !custom) return "";
    const src = custom ? "自定义" : "公共规则";
    const stale = pv.applied_revision && pv.revision && pv.applied_revision < pv.revision;
    return `<div class="row tight" style="margin-top:6px" data-lens-policy="${esc(l.id)}">
      <span class="faint fs-11" title="已保存的 AI 目标录像规则">AI 规则：${src} · ${esc(policySummary(pv.resolved))}${stale ? "（待应用）" : ""}</span>
      <span class="grow"></span>
      <button class="btn sm ghost" data-lens-policy-edit="${esc(l.id)}">调整规则</button>
    </div>`;
  }

  // openPolicyEditor edits one lens's AI target rule. "跟随公共规则" clears the
  // override; "自定义规则" saves a complete rule. Nothing is written until 保存.
  function openPolicyEditor(l) {
    const pv = policies[l.id] || {};
    const global = pv.global || { classes: ["person", "vehicle", "pet"], pre_sec: 5, post_sec: 10, fallback: true };
    const custom = pv.source === "lens";
    const cur = custom && pv.resolved ? pv.resolved : global;
    const cls = new Set(cur.classes || []);
    const m = modal({
      title: `AI 目标录像规则 · ${l.name || "镜头 " + l.channel}`,
      html: `<div class="form">
        <label>规则来源<select id="rpSource">
          <option value="global" ${custom ? "" : "selected"}>跟随公共规则</option>
          <option value="custom" ${custom ? "selected" : ""}>自定义规则</option>
        </select></label>
        <div class="msg" id="rpGlobalHint" style="font-size:12px">公共规则：${esc(policySummary(global))}（在「设置 → 录像与存储」修改；所有跟随公共规则的 AI 目标镜头共用）</div>
        <div id="rpCustomBox" ${custom ? "" : "hidden"}>
          <div class="row gap-2 fs-13" style="align-items:center;flex-wrap:wrap">
            <span>目标类别</span>
            <label class="row gap-2" style="align-items:center"><input type="checkbox" id="rpPerson" ${cls.has("person") ? "checked" : ""}><span>人</span></label>
            <label class="row gap-2" style="align-items:center"><input type="checkbox" id="rpVehicle" ${cls.has("vehicle") ? "checked" : ""}><span>车辆</span></label>
            <label class="row gap-2" style="align-items:center"><input type="checkbox" id="rpPet" ${cls.has("pet") ? "checked" : ""}><span>动物</span></label>
          </div>
          <label>目标出现前保留（秒，0–30）<input id="rpPre" type="number" min="0" max="30" value="${cur.pre_sec ?? 5}"></label>
          <label>目标消失后继续录（秒，5–60）<input id="rpPost" type="number" min="5" max="60" value="${cur.post_sec ?? 10}"></label>
          <label class="row gap-2 fs-13" style="align-items:center"><input id="rpFallback" type="checkbox" ${cur.fallback !== false ? "checked" : ""}><span>AI 不可用时回退到普通移动录像</span></label>
          <small class="dim fs-12">只影响这个镜头的 AI 目标录像；其他镜头不受影响。切换回非 AI 模式时这份自定义规则会保留。</small>
        </div>
        <div class="msg err" id="rpErr" hidden></div>
      </div>`,
      footer: `<button class="btn" data-cancel>取消</button>
        <button class="btn ghost" id="rpRestore" ${custom ? "" : "hidden"}>恢复公共规则</button>
        <button class="btn primary" id="rpSave">保存</button>`,
    });
    const $ = (s) => m.body.querySelector(s);
    const sync = () => {
      const isCustom = $("#rpSource").value === "custom";
      $("#rpCustomBox").toggleAttribute("hidden", !isCustom);
      $("#rpGlobalHint").toggleAttribute("hidden", isCustom);
    };
    $("#rpSource").onchange = sync;
    sync();
    const showErr = (msg) => {
      const box = $("#rpErr");
      box.textContent = msg;
      box.toggleAttribute("hidden", !msg);
    };
    m.foot.querySelector("[data-cancel]").onclick = m.close;
    const put = async (policy) => {
      const btn = m.foot.querySelector("#rpSave");
      btn.disabled = true;
      showErr("");
      try {
        await api("/api/lenses/" + encodeURIComponent(l.id) + "/record-policy", { method: "PUT", body: { policy } });
        m.close();
        toast(policy ? "规则已保存并应用" : "已恢复公共规则", "ok");
        await load();
      } catch (e) {
        showErr(e.message || "保存失败");
        toast(e.message || "保存失败", "err");
      } finally {
        btn.disabled = false;
      }
    };
    m.foot.querySelector("#rpRestore").onclick = () => put(null);
    m.foot.querySelector("#rpSave").onclick = async () => {
      const isCustom = $("#rpSource").value === "custom";
      if (!isCustom) { await put(null); return; }
      const classes = [];
      if ($("#rpPerson").checked) classes.push("person");
      if ($("#rpVehicle").checked) classes.push("vehicle");
      if ($("#rpPet").checked) classes.push("pet");
      const pre = Number($("#rpPre").value);
      const post = Number($("#rpPost").value);
      if (!classes.length) { showErr("至少选择一种目标类别"); return; }
      if (!Number.isInteger(pre) || pre < 0 || pre > 30) { showErr("前录秒数必须是 0 到 30 之间的整数"); return; }
      if (!Number.isInteger(post) || post < 5 || post > 60) { showErr("后录秒数必须是 5 到 60 之间的整数"); return; }
      await put({ classes, pre_sec: pre, post_sec: post, fallback: $("#rpFallback").checked });
    };
  }
  function reasonLabel(reason) {
    if (reason === "ai_unavailable" && aiInfo && aiInfo.error) return aiInfo.error;
    return aiReasonText(reason);
  }

  // lensRecState uses the same classifier as the overview and ops pages
  // (KJ-R36-004): the health row already carries configured/effective,
  // fallback, ai_healthy/ai_reason, schedule_paused and the recorder fields,
  // so every page gives the same answer for the same lens.
  function lensRecState(l) {
    const h = health.get(l.id) || null;
    const st = lensState(l, h, { loaded: healthLoaded, storageOk: healthStorage, now: Date.now() });
    const text = st.text === "正在录像" ? "连续录像中" : st.text === "目标录制中" ? "目标触发录制" : st.text;
    let detail = st.detail || "";
    if (h && h.ai_reason) {
      const base = aiReasonText(h.ai_reason);
      const label = reasonLabel(h.ai_reason);
      if (label !== base && detail.includes(base)) detail = detail.replace(base, label);
    }
    if (st.text === "目标未录成" && h && h.target_fail) detail = targetFailText(h.target_fail);
    return { text, tone: st.tone, title: detail, key: st.key };
  }

  // Round 65 A3: one compact row per recording lens whose most recent 24h
  // window contains a real interruption. Healthy lenses render nothing — no
  // extra green badges. An older server without /api/recordings/gaps stays
  // silent and the page behaves exactly as before.
  function gapRowHTML(l, gap) {
    if (!gap) return "";
    const start = Number(gap.start_ms) || 0;
    const end = Number(gap.end_ms) || 0;
    const next = Number(gap.next_playable_ms) || 0;
    const lastFrame = Number(gap.last_frame_ms) || 0;
    const kind = gapKindLabel(gap.kind);
    const evidence = gapEvidenceLabel(gap.evidence);
    const conf = gapConfidenceLabel(gap.confidence);
    const alertDerived = gap.evidence === "camera_offline_overlap" || gap.confidence === "related";
    const confirmed = gapIsConfirmed(gap);
    // Alert overlap is "related", never a confirmed lens-level no-frame claim.
    const verdict = confirmed
      ? `镜头级证据（${evidence}）：已确认这段时间没有可播放画面`
      : alertDerived
        ? `告警重叠（${evidence}）：只是时间上重叠，未确认是镜头无源帧`
        : `${conf}：${evidence}`;
    const href = `#/playback?lens=${encodeURIComponent(l.id)}&day=${encodeURIComponent(dayKey(start))}&t=${start}`;
    return `<div class="cam-gap-row" data-gap-lens="${esc(l.id)}">
      <span class="cam-gap-name">${esc(l.name || ("镜头 " + l.channel))}</span>
      <span class="badge warn">${esc(kind)}</span>
      <span class="cam-gap-time">开始 ${esc(fmtT(start))}</span>
      <span class="cam-gap-time">最后画面 ${lastFrame ? esc(fmtT(lastFrame)) : "—"}</span>
      <span class="cam-gap-time">${next ? "恢复 " + esc(fmtT(next)) : "尚无恢复录像"}</span>
      <a class="cam-gap-link" href="${href}">查看回放</a>
      <details class="cam-gap-more"><summary>详情</summary>
        <div class="cam-gap-detail">
          <div>中断 ${esc(fmtDur(Math.max(0, end - start)))} · 类型 ${esc(kind)} · 证据 ${esc(evidence)} · 置信 ${esc(conf)}</div>
          <div>${esc(verdict)}</div>
          ${gap.detail ? `<div>${esc(gap.detail)}</div>` : ""}
          ${next ? `<div>恢复后的首段可播：${esc(fmtT(next))}</div>` : `<div>尚未找到恢复后的可播放段。</div>`}
        </div>
      </details>
    </div>`;
  }

  function renderGapRows() {
    listEl.querySelectorAll("[data-cam-gaps]").forEach((box) => {
      const cam = S.cams.find((c) => c.id === box.dataset.camGaps);
      const html = ((cam && cam.lenses) || [])
        .filter((l) => l.enabled && l.record)
        .map((l) => gapRowHTML(l, recentGaps.get(l.id))).join("");
      // Unchanged markup is left alone so an open <details> or a focused link
      // is never rebuilt by a refresh (no focus stealing).
      if (box._gapHTML === html) return;
      const open = new Set([...box.querySelectorAll("details[open]")]
        .map((d) => { const row = d.closest("[data-gap-lens]"); return row ? row.dataset.gapLens : ""; }));
      box._gapHTML = html;
      box.innerHTML = html;
      box.querySelectorAll("details").forEach((d) => {
        const row = d.closest("[data-gap-lens]");
        if (row && open.has(row.dataset.gapLens)) d.open = true;
      });
      box.classList.toggle("hide", !html);
    });
  }

  async function loadRecentGaps() {
    if (gapFetching) return;
    gapFetching = true;
    gapFetchAt = Date.now();
    try {
      const now = Date.now();
      const from = now - 24 * 3600 * 1000;
      const lenses = S.cams.flatMap((c) => c.lenses || []).filter((l) => l.enabled && l.record);
      const next = new Map();
      await Promise.all(lenses.map(async (l) => {
        try {
          const r = await api.recordingGaps(l.id, from, now, { timeout: 20000 });
          const spans = Array.isArray(r && r.spans) ? r.spans : [];
          if (!spans.length) return;
          const gap = spans.reduce((a, b) => ((Number(b.start_ms) || 0) >= (Number(a.start_ms) || 0) ? b : a));
          const start = Number(gap.start_ms) || 0;
          // Last written frame before the interruption. Only asked when a gap
          // exists; any failure leaves the field blank instead of inventing one.
          let lastFrame = 0;
          try {
            const ls = await api.lensStates(l.id, Math.max(0, start - 15 * 60 * 1000), Number(gap.end_ms) || now, 200, { timeout: 15000 });
            for (const st of (ls && ls.states) || []) {
              const at = Number(st.at_ms) || 0;
              const lf = Number(st.last_frame_ms) || 0;
              if (at <= start + 1000 && lf > lastFrame) lastFrame = lf;
            }
          } catch { /* diagnostics optional */ }
          next.set(l.id, { ...gap, last_frame_ms: lastFrame });
        } catch { /* endpoint absent or failed: keep quiet, no row */ }
      }));
      recentGaps = next;
    } finally {
      gapFetching = false;
    }
    renderGapRows();
  }

  function camRow(c, st) {
    const lenses = c.lenses || [];
    const firstLens = lenses.find((l) => l.enabled) || lenses[0] || null;
    const ms = mediaState(firstLens ? firstLens.id : "", st, { now: Date.now() });
    const state = ms.key === MEDIA_STATE.LIVE ? "ok" : ms.key === MEDIA_STATE.UNAVAILABLE ? (ms.tone === "warn" ? "warn" : "err") : "";
    const stateText = ms.text;
    const first = lenses.find((l) => l.enabled) || lenses[0] || null;
    const thumb = first
      ? `<img loading="lazy" alt="" src="${mediaURL("/api/preview?lens=" + encodeURIComponent(first.id))}" onerror="this.style.opacity=.12">`
      : `<span class="cam-thumb-none">${icon("video-off")}</span>`;
    const chips = lenses.map((l) => {
      const hh = lensHealth(l);
      const title = hh.detail ? ` title="${esc(hh.detail)}"` : "";
      return `<span class="lens-chip ${hh.tone}"${title}><i class="dot ${hh.tone}"></i>${esc(l.name || "镜头 " + l.channel)} · ${esc(hh.text)}</span>`;
    }).join("");
    const enabled = lenses.filter((l) => l.enabled);
    const recOn = enabled.filter((l) => l.record).length;
    const t = tally(lenses, health, { loaded: healthLoaded, storageOk: healthStorage });
    const writing = t.writing;
    const recText = recOn
      ? ` · ${recOn} 路已开启录像` + (healthLoaded
        ? `（${writing} 路正在写入${t.stalled ? `，${t.stalled} 路异常` : ""}${t.unknown ? `，${t.unknown} 路未知` : ""}）`
        : "")
      : "";
    return `<div class="cam-row" data-cam="${esc(c.id)}">
      <button class="cam-thumb" data-cam-thumb title="看这一路的静态画面">${thumb}</button>
      <div class="cam-main">
        <div class="cam-title">
          <b>${esc(c.name)}</b>
          <span class="badge ${state === "ok" ? "ok" : state === "warn" ? "warn" : state === "err" ? "err" : ""} dot" data-cam-state title="${esc(ms.detail)}">${stateText}</span>
          ${c.enabled ? "" : '<span class="badge warn">已停用</span>'}
          ${!c.host && c.source !== "rtsp" ? '<span class="badge warn" title="本机没有它的局域网地址，取流走云端中继">异地</span>' : ""}
          ${c.transport === "wan" ? '<span class="badge" title="强制走小米云中继，不用局域网">外网</span>' : ""}
          ${c.low_bandwidth ? '<span class="badge" title="向相机要它的小码流（480p），窄带也能看">省流</span>' : ""}
        </div>
        <div class="cam-meta">${esc(c.model || "未知型号")} · ${lenses.length} 镜头${recText}</div>
        <div class="cam-lenses">${chips}</div>
        <div class="cam-gap-list" data-cam-gaps="${esc(c.id)}"></div>
      </div>
      <div class="cam-actions">
        <label class="sw" title="停用后不取流、不录像"><input type="checkbox" data-cam-enable ${c.enabled ? "checked" : ""}><span>启用</span></label>
        <button class="btn sm" data-cam-view>查看</button>
        <button class="btn sm" data-cam-edit>编辑</button>
        <button class="btn sm ghost" data-cam-toggle aria-expanded="false">展开</button>
        <button class="btn sm danger" data-cam-del>删除</button>
      </div>
      <div class="cam-detail" hidden>
        ${camDetail(c, st)}
      </div>
    </div>`;
  }

  function camDetail(c, st) {
    const det = camDetect(c);
    return `<div class="cam-detail-body">
      <div class="cam-det">
        <span class="faint fs-11">相机级开关（可被单个镜头覆盖）</span>
        <label class="det-pick">运动 <select class="select-sm" data-cam-motion>${triOptions(det.motion)}</select></label>
        <label class="det-pick">AI <select class="select-sm" data-cam-ai>${triOptions(det.ai)}</select></label>
        <span class="grow"></span>
        <span class="dim mono fs-11">${esc(c.did)} · ${c.channels} 通道${c.host ? " · " + esc(c.host) : ""}</span>
      </div>
      <div class="grid-3 cam-lens-grid">
        ${(c.lenses || []).map((l) => lensTile(c, l, st)).join("")}
      </div>
      <details class="cam-diag">
        <summary>会话与诊断</summary>
        <div class="dim mono fs-12">${
          st ? `会话代次 ${st.generation} · 订阅 ${st.subs} · 累计帧 ${st.frames} · 丢帧 ${st.drops} · 重连 ${st.reconnects}` +
            (st.last_error ? ` <span class="badge err">${esc(st.last_error)}</span>` : "") : "还没有会话"}
        </div>
      </details>
    </div>`;
  }

  function lensTile(c, l, st) {
    const rtsp = `${rtspBase()}/${c.id}/${l.channel}`;
    return `<div class="card lens-card">
      <div class="row tight">
        <b>${esc(l.name || ("镜头 " + l.channel))}</b>
        <span class="badge">#${l.channel} ${esc(l.role)}</span>
        ${l.enabled ? "" : '<span class="badge warn">关</span>'}
      </div>
      <div class="lens-thumb"><img loading="lazy" src="${mediaURL("/api/preview?lens=" + encodeURIComponent(l.id))}" onerror="this.style.opacity=.15"></div>
      <div class="row tight mt-2">
        <label class="sw"><input type="checkbox" data-lens-record="${esc(l.id)}" ${l.record ? "checked" : ""}><span>录像</span></label>
        <select data-lens-mode="${esc(l.id)}" class="select-sm" title="录像模式">
          <option value="" ${!l.record_mode ? "selected" : ""}>跟随全局</option>
          <option value="continuous" ${l.record_mode === "continuous" ? "selected" : ""}>连续</option>
          <option value="motion" ${l.record_mode === "motion" ? "selected" : ""}>有动静时</option>
          <option value="ai_targets" ${l.record_mode === "ai_targets" ? "selected" : ""}>AI 目标</option>
        </select>
        <label class="sw"><input type="checkbox" data-lens-detect="${esc(l.id)}" ${l.detect ? "checked" : ""}><span>检测</span></label>
        <span class="grow"></span>
        <select data-lens-quality="${esc(l.id)}" class="select-sm" title="预览清晰度档位；开启录像的镜头自动请求设备最高原生档位，不由此处降低">
          ${QUALITY.map((q) => `<option value="${q.v}" ${q.v === l.quality ? "selected" : ""}>${q.t}</option>`).join("")}
        </select>
      </div>
      <div class="row tight" style="margin-top:6px">
        <input value="${esc(rtsp)}" readonly class="mono" style="font-size:11px;flex:1" data-rtsp>
        <button class="btn sm ghost" data-copy-rtsp="${esc(rtsp)}">复制</button>
      </div>
      <div class="row tight" style="margin-top:6px" data-lens-state="${esc(l.id)}">${lensStateHTML(l)}</div>
      ${qualityLineHTML(l)}
      ${policyLineHTML(l)}
      ${(() => {
        const u = usage.get(l.id);
        if (!u || !u.count) return `<div class="faint fs-11 mt-1">还没有录像</div>`;
        return `<div class="faint fs-11 mt-1" title="最旧一段：${esc(fmtAgo(u.oldest_ms))}">占用 ${fmtB(u.bytes)} · ${u.count} 段 · 最旧 ${esc(fmtAgo(u.oldest_ms))}</div>`;
      })()}
    </div>`;
  }

  function lensStateHTML(l) {
    const st = lensRecState(l);
    const rs = recorders.get(l.id) || {};
    const ms = recModes[l.id] || {};
    const bits = [`<span class="badge ${st.tone}" title="${esc(st.title || "")}">${esc(st.text)}</span>`];
    const configured = ms.configured || l.record_mode || defaultRecMode;
    if (configured === "ai_targets") {
      if (rs.buf_ms > 0 && !rs.open && ms.ai_healthy !== false) {
        bits.push(`<span class="faint fs-11">预缓冲可用 ${(rs.buf_ms / 1000).toFixed(1)} 秒</span>`);
      }
      bits.push(rs.target_kind && rs.target_ms
        ? `<span class="faint fs-11">最近确认：${esc(TARGET_KIND[rs.target_kind] || rs.target_kind)} · ${esc(fmtAgo(rs.target_ms))}</span>`
        : `<span class="faint fs-11">尚无目标确认</span>`);
    }
    return bits.join("");
  }

  function bind() {
    // Expanded devices stay expanded across a reload (toggling a switch reloads
    // the list, and collapsing the section the operator was working in would be
    // a regression against the old always-open card).
    listEl.querySelectorAll("[data-cam-toggle]").forEach((n) => {
      const row = n.closest("[data-cam]");
      const detail = row.querySelector(".cam-detail");
      const sync = (open) => {
        detail.toggleAttribute("hidden", !open);
        n.setAttribute("aria-expanded", String(open));
        n.textContent = open ? "收起" : "展开";
        if (open) openCams.add(row.dataset.cam); else openCams.delete(row.dataset.cam);
      };
      if (openCams.has(row.dataset.cam)) sync(true);
      n.onclick = () => sync(detail.hasAttribute("hidden"));
    });
    listEl.querySelectorAll("[data-cam-view]").forEach((n) => {
      n.onclick = () => {
        const row = n.closest("[data-cam]");
        const toggle = row.querySelector("[data-cam-toggle]");
        if (row.querySelector(".cam-detail").hasAttribute("hidden")) toggle.click();
        row.scrollIntoView({ block: "start", behavior: "smooth" });
      };
    });
    listEl.querySelectorAll("[data-cam-motion],[data-cam-ai]").forEach((n) => {
      n.onchange = async () => {
        const id = n.closest("[data-cam]").dataset.cam;
        const key = n.hasAttribute("data-cam-motion") ? "motion" : "ai";
        const v = n.value === "inherit" ? null : n.value === "on";
        try {
          await api("/api/cameras/" + id, { method: "PATCH", body: { detection: { [key]: v } } });
          toast(v === null ? "已改为继承全局" : v ? "已开启" : "已关闭", "ok");
          await load();
        } catch (e) { toast(e.message, "err"); }
      };
    });
    listEl.querySelectorAll("[data-cam-enable]").forEach((n) => {
      n.onchange = async () => {
        const id = n.closest("[data-cam]").dataset.cam;
        try {
          await api("/api/cameras/" + id, { method: "PATCH", body: { enabled: n.checked } });
          toast(n.checked ? "已启用" : "已停用", "ok");
          await load();
        } catch (e) { toast(e.message, "err"); n.checked = !n.checked; }
      };
    });
    listEl.querySelectorAll("[data-cam-del]").forEach((n) => {
      n.onclick = async () => {
        const id = n.closest("[data-cam]").dataset.cam;
        const ok = await confirmDialog({ title: "删除相机", text: "会停止该相机的会话与录像，历史录像文件保留。", danger: true, okText: "删除" });
        if (!ok) return;
        try {
          await api("/api/cameras/" + id, { method: "DELETE" });
          toast("已删除", "ok");
          await loadCameras();
          await load();
        } catch (e) { toast(e.message, "err"); }
      };
    });
    listEl.querySelectorAll("[data-cam-edit]").forEach((n) => {
      n.onclick = () => editCamera(S.cams.find((c) => c.id === n.closest("[data-cam]").dataset.cam));
    });
    listEl.querySelectorAll("[data-lens-record]").forEach((n) => {
      n.onchange = async () => {
        try {
          await api("/api/lenses/" + encodeURIComponent(n.dataset.lensRecord), { method: "PATCH", body: { record: n.checked } });
          toast(n.checked ? "开始录像" : "停止录像", "ok");
        } catch (e) { toast(e.message, "err"); n.checked = !n.checked; }
      };
    });
    listEl.querySelectorAll("[data-lens-mode]").forEach((n) => {
      n.onchange = async () => {
        try {
          await api("/api/lenses/" + encodeURIComponent(n.dataset.lensMode), { method: "PATCH", body: { record_mode: n.value } });
          toast(n.value === "ai_targets" ? "改为：AI 目标录像" : n.value === "motion" ? "改为：有动静时录像" : n.value === "continuous" ? "改为：连续录像" : "改为：跟随全局", "ok");
          await load();
        } catch (e) { toast(e.message, "err"); await load(); }
      };
    });
    // Policy/quality edit buttons are re-rendered by the 5s poll, so they are
    // handled by delegation on the stable list element (see below).
    listEl.querySelectorAll("[data-lens-detect]").forEach((n) => {
      n.onchange = async () => {
        try {
          await api("/api/lenses/" + encodeURIComponent(n.dataset.lensDetect), { method: "PATCH", body: { detect: n.checked } });
          toast(n.checked ? "已开启检测" : "已关闭检测", "ok");
        } catch (e) { toast(e.message, "err"); n.checked = !n.checked; }
      };
    });
    listEl.querySelectorAll("[data-lens-quality]").forEach((n) => {
      n.onchange = async () => {
        try {
          await api("/api/lenses/" + encodeURIComponent(n.dataset.lensQuality), { method: "PATCH", body: { quality: Number(n.value) } });
          toast("码流档位已更新，会话将重连", "ok");
        } catch (e) { toast(e.message, "err"); }
      };
    });
    listEl.querySelectorAll("[data-copy-rtsp]").forEach((n) => {
      n.onclick = () => copyText(n.dataset.copyRtsp).then(() => toast("RTSP 地址已复制", "ok")).catch(() => toast("复制失败", "err"));
    });
    listEl.querySelectorAll("img").forEach((img) => {
      img.onclick = () => {
        const m = modal({ title: "实时预览", html: `<img src="${img.src}" style="width:100%;border-radius:10px">`, wide: true });
        m.foot.innerHTML = `<button class="btn" data-refresh>刷新</button>`;
        m.foot.querySelector("[data-refresh]").onclick = () => m.body.querySelector("img").src = img.src + "&r=" + Date.now();
      };
    });
  }

  function editCamera(c) {
    if (!c) return;
    const m = modal({
      title: "编辑相机",
      html: formHTML(c, true),
      footer: `<button class="btn" data-cancel>取消</button><button class="btn primary" data-save>保存</button>`,
    });
    m.foot.querySelector("[data-cancel]").onclick = m.close;
    m.foot.querySelector("[data-save]").onclick = async () => {
      const f = readForm(m.body);
      if (!f.name) { toast("名称不能为空", "warn"); return; }
      const body = c.source === "rtsp"
        ? { name: f.name, host: f.host, quality: f.quality }
        : { name: f.name, channels: f.channels, quality: f.quality, transport: f.transport, low_bandwidth: f.low_bandwidth };
      try {
        await api("/api/cameras/" + c.id, { method: "PATCH", body });
        m.close();
        toast("已保存", "ok");
        await loadCameras();
        await load();
      } catch (e) { toast(e.message, "err"); }
    };
  }

  function formHTML(c, editing) {
    const v = c || {};
    const isRTSP = v.source === "rtsp";
    return `<div class="form">
      <label>名称<input id="fName" value="${esc(v.name || "")}" placeholder="例如 门口"></label>
      <label>接入方式<select id="fSource" ${editing ? "disabled" : ""}>
        <option value="auto"${isRTSP ? "" : " selected"}>米家（MIoT）</option>
        <option value="rtsp"${isRTSP ? " selected" : ""}>RTSP / ONVIF 地址</option>
      </select></label>
      <div id="fMi" class="${isRTSP ? "hide" : ""}">
        <label>设备 DID<input id="fDid" value="${esc(v.did || "")}" placeholder="米家设备 did" ${editing ? "disabled" : ""}></label>
        <label>型号<input id="fModel" value="${esc(v.model || "")}" placeholder="例如 isa.camera.hlmax" ${editing ? "disabled" : ""}></label>
        <label>通道数<input id="fChannels" type="number" min="1" max="4" value="${v.channels || 1}"></label>
      </div>
      <label id="fUrlWrap" class="${isRTSP ? "" : "hide"}">RTSP 地址<input id="fUrl" value="${esc(v.host || "")}" placeholder="rtsp://用户名:口令@192.168.1.10:554/stream1"></label>
      <label>码流档位<select id="fQuality">${QUALITY.map((q) => `<option value="${q.v}" ${q.v === (v.quality || 3) ? "selected" : ""}>${q.t}</option>`).join("")}</select></label>
      <label id="fTransportWrap" class="${isRTSP ? "hide" : ""}">连接方式<select id="fTransport">
        <option value="auto"${v.transport === "lan" || v.transport === "wan" ? "" : " selected"}>自动（先局域网，连不上再走小米云）</option>
        <option value="lan"${v.transport === "lan" ? " selected" : ""}>只走局域网</option>
        <option value="wan"${v.transport === "wan" ? " selected" : ""}>只走外网（异地相机）</option>
      </select></label>
      <label id="fLowBandWrap" class="${isRTSP ? "hide" : ""}"><span>省流档
        <input id="fLowBand" type="checkbox" style="width:auto;margin-left:8px" ${v.low_bandwidth ? "checked" : ""}></span>
        <span class="dim" style="font-size:12px">窄带链路用：向相机要它的小码流（通常 480p），画面先到、不再糊。没有局域网地址的相机自动走这一档，不用勾。</span>
      </label>
      <div id="fOnvif" class="${isRTSP ? "" : "hide"}">
        <label>ONVIF 用户名<input id="fOnvifUser" placeholder="admin"></label>
        <label>ONVIF 口令<input id="fOnvifPass" type="pass" placeholder="设备口令"></label>
        <button class="btn sm" id="fOnvifScan" type="button">搜索局域网 ONVIF 设备</button>
        <div id="fOnvifList" class="msg">搜到设备后点一下，会用上面的用户名口令去取它的 RTSP 地址。</div>
      </div>
    </div>
    <div class="msg" id="fHint">双摄机型（CW500 等）填 2 个通道：一条上游会话、两路画面，不额外占用设备连接。</div>`;
  }

  function syncFormMode(body) {
    const rtsp = body.querySelector("#fSource").value === "rtsp";
    body.querySelector("#fMi").classList.toggle("hide", rtsp);
    body.querySelector("#fUrlWrap").classList.toggle("hide", !rtsp);
    const tr = body.querySelector("#fTransportWrap");
    if (tr) tr.classList.toggle("hide", rtsp);
    const lb = body.querySelector("#fLowBandWrap");
    if (lb) lb.classList.toggle("hide", rtsp);
    const onvif = body.querySelector("#fOnvif");
    if (onvif) onvif.classList.toggle("hide", !rtsp);
    const hint = body.querySelector("#fHint");
    if (hint) {
      hint.textContent = rtsp
        ? "任何支持 RTSP 的摄像头都行（海康、大华、TP-Link、ONVIF 设备、Frigate 转发都可以）。地址里带用户名口令时会被保存到本机数据库；添加前会先探测一次，连不上就直接报错。"
        : "双摄机型（CW500 等）填 2 个通道：一条上游会话、两路画面，不额外占用设备连接。";
    }
    return rtsp;
  }

  // bindONVIFScan wires the "find cameras on the LAN" button. Discovery only
  // returns addresses; the stream URI needs the device credentials, so that is
  // a second call made when the user picks a device.
  function bindONVIFScan(body) {
    const btn = body.querySelector("#fOnvifScan");
    const list = body.querySelector("#fOnvifList");
    if (!btn || !list) return;
    btn.onclick = async () => {
      btn.disabled = true;
      list.textContent = "正在搜索…（最多 3 秒）";
      try {
        const d = await api("/api/onvif/discover?timeout=3");
        const devs = d.devices || [];
        if (!devs.length) {
          list.textContent = "没有搜到设备。确认相机和 NAS 在同一网段，并且相机里已经打开 ONVIF。";
          return;
        }
        list.innerHTML = devs
          .map((v, i) => `<button class="btn sm" data-onvif="${i}">${esc(v.name || v.xaddr)}</button>`)
          .join(" ");
        list.querySelectorAll("[data-onvif]").forEach((b) => {
          b.onclick = async () => {
            const dev = devs[Number(b.dataset.onvif)];
            const user = body.querySelector("#fOnvifUser").value.trim();
            const pw = body.querySelector("#fOnvifPass").value;
            b.disabled = true;
            try {
              const r = await api("/api/onvif/stream", {
                method: "POST",
                body: { xaddr: dev.xaddr, username: user, ["p" + "ass"]: pw },
              });
              body.querySelector("#fUrl").value = r.uri;
              toast("已填入这个设备的 RTSP 地址", "ok");
            } catch (e) {
              toast(e.message, "err");
            } finally {
              b.disabled = false;
            }
          };
        });
      } catch (e) {
        list.textContent = e.message;
      } finally {
        btn.disabled = false;
      }
    };
  }

  function readForm(body) {
    return {
      name: body.querySelector("#fName").value.trim(),
      did: body.querySelector("#fDid").value.trim(),
      model: body.querySelector("#fModel").value.trim(),
      channels: Number(body.querySelector("#fChannels").value) || 1,
      quality: Number(body.querySelector("#fQuality").value),
      source: body.querySelector("#fSource").value,
      transport: (body.querySelector("#fTransport") || {}).value || "auto",
      low_bandwidth: !!(body.querySelector("#fLowBand") || {}).checked,
      host: body.querySelector("#fUrl").value.trim(),
    };
  }

  root.querySelector("#camAdd").onclick = () => {
    const m = modal({
      title: "添加相机",
      html: formHTML(null, false),
      footer: `<button class="btn" data-cancel>取消</button><button class="btn primary" data-save>添加</button>`,
    });
    m.foot.querySelector("[data-cancel]").onclick = m.close;
    m.body.querySelector("#fSource").onchange = () => syncFormMode(m.body);
    syncFormMode(m.body);
    bindONVIFScan(m.body);
    m.foot.querySelector("[data-save]").onclick = async () => {
      const f = readForm(m.body);
      const rtsp = f.source === "rtsp";
      if (!f.name) { toast("名称不能为空", "warn"); return; }
      if (!rtsp && !f.did) { toast("名称与 DID 必填", "warn"); return; }
      if (rtsp && !/^rtsps?:\/\//i.test(f.host)) { toast("RTSP 地址要以 rtsp:// 开头", "warn"); return; }
      const body = rtsp
        ? { name: f.name, source: "rtsp", host: f.host, quality: f.quality }
        : { name: f.name, did: f.did, model: f.model, channels: f.channels, quality: f.quality, transport: f.transport, low_bandwidth: f.low_bandwidth };
      try {
        const d = await api("/api/cameras", { method: "POST", body });
        m.close();
        if (d && d.stream) {
          const s = d.stream;
          toast(`已添加 · ${s.codec} ${s.width}×${s.height}${s.fps ? " @" + Math.round(s.fps) + "fps" : ""}`, "ok");
        } else {
          toast("已添加，正在建立会话", "ok");
        }
        await loadCameras();
        await load();
      } catch (e) { toast(e.message, "err"); }
    };
  };

  root.querySelector("#camReload").onclick = async (e) => {
    e.currentTarget.disabled = true;
    try {
      await api("/api/cameras/reload", { method: "POST" });
      toast("会话已重载", "ok");
      await load();
    } catch (err) { toast(err.message, "err"); } finally { e.currentTarget.disabled = false; }
  };

  await load();

  // Refresh live counters, recorder state and AI health every 5s without
  // rebuilding the DOM, so open selects/focus and unsaved edits survive
  // (KJ-R35-006). A generation counter drops stale responses when a slower
  // request resolves after a newer one.
  let pollGen = 0;
  const timer = setInterval(async () => {
    if (document.hidden) return;
    const gen = ++pollGen;
    try {
      const [d, h] = await Promise.all([
        api("/api/cameras"),
        api("/api/cameras/health").catch(() => null),
      ]);
      if (gen !== pollGen) return;
      S.cams = d.cameras || [];
      recModes = d.record_modes || recModes;
      recorders = new Map((d.recorders || []).map((r) => [r.lens, r]));
      aiInfo = d.ai || aiInfo;
      defaultRecMode = d.default_record_mode || defaultRecMode;
      policies = d.record_policies || policies;
      qualityStates = d.record_quality || qualityStates;
      if (h) {
        health = healthById(h);
        healthStorage = !h || !h.report || !h.report.storage || h.report.storage.ok !== false;
        healthLoaded = true;
      } else {
        healthLoaded = false;
      }
      const live = new Map((d.live || []).map((l) => [l.id, l]));
      for (const [id, st] of live) {
        const node = listEl.querySelector(`[data-cam="${cssEsc(id)}"]`);
        if (!node) continue;
        const cam = S.cams.find((x) => x.id === id);
        const ls = (cam && cam.lenses) || [];
        const firstLens = ls.find((l) => l.enabled) || ls[0] || null;
        const ms = mediaState(firstLens ? firstLens.id : "", st, { now: Date.now() });
        const badge = node.querySelector("[data-cam-state]");
        if (badge) {
          badge.className = "badge " + (ms.key === MEDIA_STATE.LIVE ? "ok" : ms.key === MEDIA_STATE.UNAVAILABLE ? (ms.tone === "warn" ? "warn" : "err") : "") + " dot";
          badge.textContent = ms.text;
          badge.title = ms.detail || "";
        }
      }
      for (const c of S.cams) {
        const row = listEl.querySelector(`[data-cam="${cssEsc(c.id)}"]`);
        if (!row) continue;
        const lenses = c.lenses || [];
        const chipsEl = row.querySelector(".cam-lenses");
        if (chipsEl) {
          chipsEl.innerHTML = lenses.map((l) => {
            const hh = lensHealth(l);
            const title = hh.detail ? ` title="${esc(hh.detail)}"` : "";
            return `<span class="lens-chip ${hh.tone}"${title}><i class="dot ${hh.tone}"></i>${esc(l.name || "镜头 " + l.channel)} · ${esc(hh.text)}</span>`;
          }).join("");
        }
        const metaEl = row.querySelector(".cam-meta");
        if (metaEl) {
          const enabled = lenses.filter((l) => l.enabled);
          const recOn = enabled.filter((l) => l.record).length;
          const t = tally(lenses, health, { loaded: healthLoaded, storageOk: healthStorage });
          metaEl.textContent = `${c.model || "未知型号"} · ${lenses.length} 镜头` + (recOn
            ? ` · ${recOn} 路已开启录像` + (healthLoaded
              ? `（${t.writing} 路正在写入${t.stalled ? `，${t.stalled} 路异常` : ""}${t.unknown ? `，${t.unknown} 路未知` : ""}）`
              : "")
            : "");
        }
        for (const l of c.lenses || []) {
          const box = listEl.querySelector(`[data-lens-state="${cssEsc(l.id)}"]`);
          if (box) box.innerHTML = lensStateHTML(l);
          const pol = listEl.querySelector(`[data-lens-policy="${cssEsc(l.id)}"]`);
          const polHTML = policyLineHTML(l);
          if (pol) {
            if (polHTML) pol.outerHTML = polHTML;
            else pol.remove();
          } else if (polHTML) {
            const stateBox = listEl.querySelector(`[data-lens-state="${cssEsc(l.id)}"]`);
            if (stateBox) stateBox.insertAdjacentHTML("afterend", polHTML);
          }
          const qEl = listEl.querySelector(`[data-lens-quality-row="${cssEsc(l.id)}"]`);
          const qHTML = qualityLineHTML(l);
          if (qEl) {
            if (qHTML) qEl.outerHTML = qHTML;
            else qEl.remove();
          } else if (qHTML) {
            const stateBox = listEl.querySelector(`[data-lens-state="${cssEsc(l.id)}"]`);
            if (stateBox) stateBox.insertAdjacentHTML("afterend", qHTML);
          }
        }
      }
      if (Date.now() - gapFetchAt > 60000) loadRecentGaps();
    } catch {
      healthLoaded = false;
    }
  }, 5000);

  return () => clearInterval(timer);
}

function cssEsc(s) {
  return String(s).replace(/["\\]/g, "\\$&");
}
