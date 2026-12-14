// lensstate.js — one vocabulary for "is this lens writing video right now".
//
// Three pages answer that question and used to answer it with three different
// words: the cameras page said 「已开启·未写入」, the overview 「未写入」/「录像中」,
// the ops media tab 「未录像」/「等待关键帧」. Worse, the cameras page read
// `h.lenses` from /api/cameras/health, which returns `report.cameras[].lenses[]`,
// so the map stayed empty and every recording lens was reported as not writing
// while the overview showed it recording (KJ-UI-R26-001).
//
// The mapping lives here now. It has no imports so a Node test can import it
// directly, and every page passes the same health record and the same clock.
//
// The 45 s window is the same one the alerting code uses (KJ-UI-R13-009):
// "recording" means a video frame was written within it.

export const WRITING_WINDOW_MS = 45e3;

export const LENS_STATE = {
  DISABLED: "disabled",
  OFF: "off",
  UNKNOWN: "unknown",
  STORAGE: "storage",
  KEYFRAME: "keyframe",
  EVENT: "event",
  WAITING: "waiting",
  RECORDING: "recording",
  STALLED: "stalled",
};

export function agoText(ms) {
  if (!(ms > 0)) return "很久";
  if (ms < 60e3) return "刚刚";
  if (ms < 3600e3) return Math.floor(ms / 60e3) + " 分钟前";
  if (ms < 86400e3) return Math.floor(ms / 3600e3) + " 小时前";
  return Math.floor(ms / 86400e3) + " 天前";
}

// lensState(lens, health, ctx) -> { key, text, tone, detail }
//
//   lens    one entry of /api/cameras .lenses[]   (enabled, record, record_mode)
//           — may be null when the page only has the health report (ops media
//           tab), in which case the state comes from the health record alone.
//   health  one entry of /api/cameras/health .report.cameras[].lenses[]  or null
//   ctx     { loaded, storageOk, now }
//
// `loaded: false` means the health request itself failed — that is "unknown",
// never "not writing". `storageOk: false` outranks the per-lens numbers because
// a lens cannot write onto a volume that is gone.
export function lensState(lens, health, ctx) {
  const opt = ctx || {};
  const now = typeof opt.now === "number" ? opt.now : Date.now();
  const loaded = opt.loaded !== false;
  const storageOk = opt.storageOk !== false;
  const cfg = lens || null;
  // The record switch comes from the lens config when the page has it, and from
  // the health row when it does not (the ops tab only has the report). Both are
  // configuration, so a lens the owner keeps out of the recorder reads
  // 「未开录像」 instead of a fault it never had.
  const record = cfg && cfg.record !== undefined ? cfg.record : health ? health.record : undefined;

  if (cfg && cfg.enabled === false) {
    return { key: LENS_STATE.DISABLED, text: "已停用", tone: "warn", detail: "设备被停用，不取流也不录像" };
  }
  if (record === false) {
    return { key: LENS_STATE.OFF, text: "未开录像", tone: "", detail: "这一路只做预览与检测" };
  }
  if (!loaded) {
    return { key: LENS_STATE.UNKNOWN, text: "状态未知", tone: "", detail: "取不到录像健康数据" };
  }
  if (!storageOk) {
    return { key: LENS_STATE.STORAGE, text: "存储异常", tone: "err", detail: "录像卷不可用，写入无法继续" };
  }
  if (!health) {
    return { key: LENS_STATE.UNKNOWN, text: "状态未知", tone: "", detail: "这一路没有出现在健康报告里" };
  }
  if (health.waiting_keyframe) {
    return { key: LENS_STATE.KEYFRAME, text: "等待关键帧", tone: "warn", detail: "已经连上，等关键帧才能开始写" };
  }
  if (health.recording === false) {
    if (health.mode === "motion") {
      return { key: LENS_STATE.EVENT, text: "等待事件", tone: "", detail: "运动录像：触发后才写" };
    }
    return { key: LENS_STATE.WAITING, text: "等待有效视频", tone: "warn", detail: "录像开关是开的，还没有写出视频" };
  }
  const stamp = Number(health.last_video_ms || health.last_write_ms || 0);
  if (!stamp) {
    return { key: LENS_STATE.WAITING, text: "等待有效视频", tone: "warn", detail: "这一路还没有写出过视频" };
  }
  const age = now - stamp;
  if (age <= WRITING_WINDOW_MS) {
    return {
      key: LENS_STATE.RECORDING,
      text: "正在录像",
      tone: "ok",
      detail: "最后一帧视频 " + agoText(age),
    };
  }
  return {
    key: LENS_STATE.STALLED,
    text: "停写 " + agoText(age),
    tone: "err",
    detail: "录像开关是开的，但画面已经 " + agoText(age) + "没写进来",
  };
}

// tally(lenses, healthById, ctx) -> { on, writing, waiting, stalled, unknown }
// `on` counts the lenses whose record switch is on, which is configuration and
// must never be read as "writing" (KJ-UI-R18-002).
export function tally(lenses, healthById, ctx) {
  const out = { on: 0, writing: 0, waiting: 0, stalled: 0, unknown: 0 };
  for (const l of lenses || []) {
    if (!l || l.enabled === false || !l.record) continue;
    out.on += 1;
    const st = lensState(l, healthById ? healthById.get(l.id) : null, ctx);
    if (st.key === LENS_STATE.RECORDING) out.writing += 1;
    else if (st.key === LENS_STATE.STALLED || st.key === LENS_STATE.STORAGE) out.stalled += 1;
    else if (st.key === LENS_STATE.UNKNOWN) out.unknown += 1;
    else out.waiting += 1;
  }
  return out;
}

// healthById(report) flattens /api/cameras/health into lens id -> lens health.
// Accepts both the real shape (report.cameras[].lenses[]) and a bare
// {lenses: []} answer so an older build cannot silently blank the map again.
export function healthById(body) {
  const map = new Map();
  const rep = (body && body.report) || {};
  const cams = rep.cameras || [];
  for (const c of cams) for (const l of c.lenses || []) if (l && l.lens) map.set(l.lens, l);
  for (const l of (body && body.lenses) || []) if (l && l.lens && !map.has(l.lens)) map.set(l.lens, l);
  return map;
}
