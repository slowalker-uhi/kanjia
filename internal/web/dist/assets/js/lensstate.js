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

// Recording quality state vocabulary shared by the cameras page and the
// storage summary (KJ-R37-003): what the recorder is actually saving.
export const RECORD_QUALITY_LABEL = {
  verified_max: "录像：最高原始已验证",
  native_unverified: "录像：原始源（最高未验证）",
  not_max: "录像：未达最高",
  starting: "录像：等待媒体",
  source_stale: "录像：原生源已停止",
  off: "未录制",
};

export function recordQualityLabel(status) {
  return RECORD_QUALITY_LABEL[status] || "画质状态未知";
}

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
  FALLBACK: "fallback",
  PAUSED: "paused",
  UNAVAILABLE: "unavailable",
};

export function aiReasonText(reason) {
  if (reason === "ai_disabled") return "AI 检测在设置里已关闭";
  if (reason === "ai_unavailable") return "AI 模型或运行时不可用";
  if (reason === "detect_off") return "该镜头没有开启检测";
  if (reason === "schedule_paused") return "当前不在检测或录像计划内";
  if (reason === "no_frames") return "没有收到可解码的画面";
  if (reason === "inference_error") return "AI 推理连续失败";
  if (reason === "inference_stuck") return "AI 推理长时间没有结果";
  if (reason === "starting") return "正在建立检测链路";
  return "AI 目标检测不可用";
}

export function targetFailText(reason) {
  if (reason === "no_start_frame") return "目标已确认，但一直没有等到可解码的起始帧";
  if (reason === "write_error") return "目标已确认，但录像写入失败";
  if (reason === "timeout") return "目标已确认，但触发窗口已过期仍未开始写盘";
  return "目标已确认，但没有录成";
}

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
  // AI target mode (KJ-R35-005, KJ-R36-004): one priority order for every
  // page — schedule/detection unavailable, fallback & actual writing, then
  // pre-buffer/target/post-roll/waiting frame. An idle pre-buffer is healthy,
  // never "waiting for a keyframe".
  const aiMode = health.mode === "ai_targets" || health.effective === "ai_targets" || health.configured === "ai_targets";
  if (aiMode) {
    if (health.schedule_paused) {
      return { key: LENS_STATE.PAUSED, text: "按计划暂停", tone: "", detail: "当前时段不在检测或录像计划内" };
    }
    if (health.fallback) {
      const why = aiReasonText(health.ai_reason);
      if (health.open) {
        const stamp = Number(health.last_video_ms || health.last_write_ms || 0);
        if (stamp && now - stamp > WRITING_WINDOW_MS) {
          return { key: LENS_STATE.STALLED, text: "停写 " + agoText(now - stamp), tone: "err",
            detail: why + "；已回退到移动录像，但画面已经 " + agoText(now - stamp) + "没写进来" };
        }
        return { key: LENS_STATE.FALLBACK, text: "故障回退·移动录像中", tone: "warn",
          detail: why + "；已回退到「有动静时」录像" };
      }
      return { key: LENS_STATE.FALLBACK, text: "故障回退·等待动静", tone: "warn",
        detail: why + "；已回退到「有动静时」录像，等待画面变化" };
    }
    if (health.ai_healthy === false) {
      const why = aiReasonText(health.ai_reason);
      const noFallback = health.ai_reason === "no_frames" || health.ai_reason === "detect_off" || health.ai_reason === "ai_disabled" || health.ai_reason === "schedule_paused";
      return { key: LENS_STATE.UNAVAILABLE, text: noFallback ? "检测不可用" : "AI 不可用", tone: "warn",
        detail: why + "，目标录像无法触发" + (noFallback ? "；当前也无法回退到移动录像，可先切换为连续录像或修复检测" : "") };
    }
    if (health.target_fail) {
      return { key: LENS_STATE.STALLED, text: "目标未录成", tone: "err", detail: targetFailText(health.target_fail) };
    }
    if (health.open) {
      const stamp = Number(health.last_video_ms || health.last_write_ms || 0);
      if (stamp && now - stamp > WRITING_WINDOW_MS) {
        return { key: LENS_STATE.STALLED, text: "停写 " + agoText(now - stamp), tone: "err",
          detail: "目标录像段已打开，但画面已经 " + agoText(now - stamp) + "没写进来" };
      }
      if (health.target_active) {
        return { key: LENS_STATE.RECORDING, text: "目标录制中", tone: "ok",
          detail: "目标仍在确认中" + (health.pre_ms > 0 ? "，实际前摇 " + (health.pre_ms / 1000).toFixed(1) + " 秒" : "") };
      }
      return { key: LENS_STATE.RECORDING, text: "收尾中", tone: "ok",
        detail: "最后一次确认目标后继续保留" + (health.post_remain_ms > 0 ? "，约 " + Math.ceil(health.post_remain_ms / 1000) + " 秒后收尾" : "") };
    }
    if (health.waiting_start) {
      return { key: LENS_STATE.WAITING, text: "等待起始帧", tone: "", detail: "目标已确认，等待下一个可解码关键帧开始写盘" };
    }
    const covered = health.buf_ms > 0 ? "，预缓冲已覆盖 " + (health.buf_ms / 1000).toFixed(1) + " 秒" : "，缓冲尚未建立";
    return { key: LENS_STATE.WAITING, text: "预缓冲", tone: "", detail: "AI 目标录像：等待确认的目标" + covered };
  }
  if (health.mode === "motion") {
    if (!health.open) {
      return { key: LENS_STATE.EVENT, text: "等待动静", tone: "", detail: "运动录像：触发后才写" };
    }
    const stamp = Number(health.last_video_ms || health.last_write_ms || 0);
    if (!stamp) {
      return { key: LENS_STATE.WAITING, text: "等待有效视频", tone: "warn", detail: "这一路还没有写出过视频" };
    }
    const age = now - stamp;
    if (age <= WRITING_WINDOW_MS) {
      return { key: LENS_STATE.RECORDING, text: "有动静时录像中", tone: "ok", detail: "最后一帧视频 " + agoText(age) };
    }
    return { key: LENS_STATE.STALLED, text: "停写 " + agoText(age), tone: "err",
      detail: "录像段还开着，但画面已经 " + agoText(age) + "没写进来" };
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
function healthOpen(health) {
  return !!(health && health.open);
}

export function tally(lenses, healthById, ctx) {
  const out = { on: 0, writing: 0, waiting: 0, stalled: 0, unknown: 0 };
  for (const l of lenses || []) {
    if (!l || l.enabled === false || !l.record) continue;
    out.on += 1;
    const st = lensState(l, healthById ? healthById.get(l.id) : null, ctx);
    if (st.key === LENS_STATE.RECORDING) out.writing += 1;
    else if (st.key === LENS_STATE.FALLBACK) out.writing += healthOpen(healthById ? healthById.get(l.id) : null) ? 1 : 0;
    else if (st.key === LENS_STATE.STALLED || st.key === LENS_STATE.STORAGE) out.stalled += 1;
    else if (st.key === LENS_STATE.UNKNOWN) out.unknown += 1;
    else out.waiting += 1;
  }
  return out;
}

// healthById(report) flattens /api/cameras/health into lens id -> lens health.
// Accepts both the real shape (report.cameras[].lenses[]) and a bare
// {lenses: []} answer so an older build cannot silently blank the map again.
// mediaState(lensID, live, ctx) -> { key, text, tone, detail }
//
// One vocabulary for "can this lens show a picture right now", shared by the
// live wall, the overview and the cameras page. `live` is one entry of
// /api/system/info .live[] (camera-level); ctx.infoAt is when that snapshot
// arrived and ctx.online is the device status when the page has it. A lens is
// unavailable only on evidence: the hub session is stalled (no frame for
// 10 s), or this lens itself has no fresh frame while the camera is running.
// Unknown (no snapshot yet / snapshot too old) never excludes a lens: the wall
// still tries it, and only a real decoded frame earns the 直播 badge.
export const MEDIA_STATE = { LIVE: "live", UNAVAILABLE: "unavailable", UNKNOWN: "unknown" };

// Video-frame recovery vocabulary (KJ-R47-001). The hub now judges a session
// by video frames: audio arriving is not a picture. These helpers turn the
// hub's recovery fields into one readable sentence for every page.
export function recoveryReasonText(reason) {
  if (reason === "upstream_ended") return "上游连接已结束";
  if (reason === "video_stalled") return "音频仍在到达，但视频帧停滞";
  if (reason === "no_frames") return "上游没有送出任何画面";
  if (reason === "no_keyframe_after_drop") return "关键帧等待超时";
  if (reason === "lens_video_stalled") return "共享会话中这一路视频停滞";
  if (reason === "terminal") return "上游需要修改配置才能恢复";
  return "视频画面停滞";
}

function audioHint(live) {
  if (!live) return "";
  if (live.audio_active) return "音频仍在到达";
  if (Number(live.last_audio_ms || 0) > 0) return "音频已停止";
  return "没有音频";
}

function recoveryOthers(live, lensID) {
  const affected = Array.isArray(live.recovery_affected_lenses) ? live.recovery_affected_lenses : [];
  const others = affected.filter((id) => id && id !== lensID);
  if (others.length > 0) return " · 同设备其他镜头也受影响";
  if (live.recovery_shared) return " · 共享会话恢复，其他镜头可能受影响";
  return "";
}

export function mediaState(lensID, live, ctx) {
  const opt = ctx || {};
  const now = typeof opt.now === "number" ? opt.now : Date.now();
  const staleMs = typeof opt.staleMs === "number" ? opt.staleMs : 15000;
  if (opt.online === false) {
    return { key: MEDIA_STATE.UNAVAILABLE, text: "离线", tone: "err", detail: "设备当前离线" };
  }
  if (!live) {
    return { key: MEDIA_STATE.UNKNOWN, text: "状态未知", tone: "", detail: "还没有取到媒体状态" };
  }
  if (opt.infoAt && now - opt.infoAt > staleMs) {
    return { key: MEDIA_STATE.UNKNOWN, text: "状态未知", tone: "", detail: "媒体状态已过期" };
  }
  const lastVideo = Number(live.last_video_ms || live.last_frame_ms || 0);
  const videoAge = now - lastVideo;
  const affected = Array.isArray(live.recovery_affected_lenses) ? live.recovery_affected_lenses : [];
  const mine = affected.length === 0 || affected.includes(lensID);
  if (mine && live.recovery_stage === "recovery_failed") {
    return { key: MEDIA_STATE.UNAVAILABLE, text: "画面恢复失败", tone: "err",
      detail: "恢复失败：" + recoveryReasonText(live.recovery_reason) + " · 已尝试 " + (live.recovery_attempt || 0) +
        " 次 · 最后视频帧 " + clockText(lastVideo) + " · " + audioHint(live) + " · 正在等待下一次重连" };
  }
  if (mine && live.recovery_stage === "recovering") {
    return { key: MEDIA_STATE.UNAVAILABLE, text: "正在恢复画面", tone: "warn",
      detail: "第 " + (live.recovery_attempt || 0) + " 次恢复 · 开始 " + clockText(live.recovery_start_ms) +
        " · 最后视频帧 " + clockText(lastVideo) + " · " + audioHint(live) + recoveryOthers(live, lensID) };
  }
  if (live.video_stalled || live.stalled) {
    const why = lastVideo > 0
      ? "已 " + elapsedText(videoAge) + "没有新视频帧（最后视频帧 " + clockText(lastVideo) + "）"
      : "还没有收到视频帧";
    return { key: MEDIA_STATE.UNAVAILABLE, text: "视频画面停滞", tone: "err",
      detail: why + " · " + audioHint(live) + " · 正在等待自动恢复" };
  }
  if (live.running === false) {
    return { key: MEDIA_STATE.UNKNOWN, text: "未在取流", tone: "", detail: "还没有人观看，打开后开始取流" };
  }
  const seen = Array.isArray(live.lenses) ? live.lenses : [];
  const lensLast = Number((live.lens_last_frame_ms || {})[lensID] || 0);
  if (!lensLast && seen.length === 0) {
    // A session that just (re)started has not delivered a frame yet. That is
    // "starting", not live and not unavailable: the wall may still try it,
    // but a lens that is already delivering frames keeps its slot first.
    return { key: MEDIA_STATE.UNKNOWN, text: "连接中", tone: "", detail: "还没有收到这一代的画面" };
  }
  if (live.lens_video_stalled && live.lens_video_stalled[lensID]) {
    return { key: MEDIA_STATE.UNAVAILABLE, text: "视频画面停滞", tone: "err",
      detail: "这一路已 " + elapsedText(now - (lensLast || 0)) + "没有新视频帧（最后视频帧 " + clockText(lensLast) + "） · " +
        audioHint(live) + " · 正在等待自动恢复" };
  }
  if (lensLast && now - lensLast > staleMs) {
    return { key: MEDIA_STATE.UNAVAILABLE, text: "视频画面停滞", tone: "err",
      detail: "这一路已 " + elapsedText(now - lensLast) + "没有新视频帧（最后视频帧 " + clockText(lensLast) + "） · " + audioHint(live) };
  }
  if (!lensLast && seen.length > 0 && !seen.includes(lensID) && (live.frames || 0) > 0) {
    return { key: MEDIA_STATE.UNAVAILABLE, text: "视频画面停滞", tone: "err", detail: "同设备的其它镜头有画面，这一路没有视频帧" };
  }
  return { key: MEDIA_STATE.LIVE, text: "在线", tone: "ok", detail: "最近有画面" };
}

export function healthById(body) {
  const map = new Map();
  const rep = (body && body.report) || {};
  const cams = rep.cameras || [];
  for (const c of cams) for (const l of c.lenses || []) if (l && l.lens) map.set(l.lens, l);
  for (const l of (body && body.lenses) || []) if (l && l.lens && !map.has(l.lens)) map.set(l.lens, l);
  return map;
}

// ---------------------------------------------------------------------------
// Overview: one truthful state per lens, from ONE /api/cameras/health snapshot.
//
// The overview used to mix two clocks: the live-session counters from
// /api/system/info and the per-lens recording health from /api/cameras/health
// (KJ-UI-R33-006). The band counted camera sessions while the table described
// lenses, so a healthy AI target lens waiting for its next target could show
// as not having a picture. These helpers take their answer only from the
// health snapshot: the same camera row, the same lens row, the same at_ms.
// ---------------------------------------------------------------------------

export const MEDIA_STALE_MS = 15000;

export const OVERVIEW_STATE = {
  PICTURE: "picture",
  STALLED: "stalled",
  RECOVERING: "recovering",
  RECOVERY_FAILED: "recovery_failed",
  OFFLINE: "offline",
  UNKNOWN: "unknown",
  IDLE: "idle",
  // STANDBY: a policy-idle camera (no recording, no detection). The runtime
  // does not dial it (KJ-R69-006), so "no status yet" is by policy, not an
  // offline fault. It connects on demand when the live view is opened.
  STANDBY: "standby",
};

export const OVERVIEW_KEYS = ["picture", "stalled", "recovering", "recovery_failed", "offline", "unknown", "idle", "standby"];

export const OVERVIEW_LABEL = {
  picture: "有画面",
  stalled: "视频画面停滞",
  recovering: "正在恢复画面",
  recovery_failed: "画面恢复失败",
  offline: "离线",
  unknown: "状态未知",
  idle: "录像策略等待目标",
  standby: "按策略待机",
};

export function clockText(ms) {
  if (!(ms > 0)) return "--:--";
  const d = new Date(ms);
  const p = (n) => String(n).padStart(2, "0");
  return p(d.getHours()) + ":" + p(d.getMinutes()) + ":" + p(d.getSeconds());
}

export function elapsedText(ms) {
  if (!(ms > 0)) return "0 秒";
  if (ms < 60e3) return Math.max(1, Math.floor(ms / 1000)) + " 秒";
  if (ms < 3600e3) return Math.floor(ms / 60e3) + " 分钟";
  if (ms < 86400e3) return Math.floor(ms / 3600e3) + " 小时";
  return Math.floor(ms / 86400e3) + " 天";
}

function recordHint(lens, health, now) {
  const recordOn = lens ? lens.record !== false : health.record !== false;
  if (!recordOn) return " · 录像：未开启（只预览）";
  const st = lensState(lens || { record: true }, health, { loaded: true, storageOk: true, now });
  return " · 录像：" + st.text;
}

// overviewState(lens, cam, health, ctx) -> { key, text, tone, detail, lastFrameMS, lastOnlineMS? }
//
//   lens    one entry of /api/cameras .lenses[]  (id, enabled, record, record_mode)
//   cam     one entry of report.cameras[]         (online, running, stalled, last_online_ms, lenses)
//   health  that camera's lens row (report.cameras[].lenses[]) or null
//   ctx     { loaded, now, atMS }  — loaded:false when the health request failed
//
// The main state is about the picture and the recording policy. Recording is
// said in the detail, never as the main state, so "录像中" can no longer hide
// that the picture stopped, and a healthy AI target pre-buffer reads
// 「等待目标（策略）」 instead of a recording fault.
export function overviewState(lens, cam, health, ctx) {
  const opt = ctx || {};
  const now = typeof opt.now === "number" ? opt.now : Date.now();
  const atMS = Number(opt.atMS || 0);
  const at = atMS > 0 ? `（采样 ${clockText(atMS)}）` : "";
  const cfg = lens || null;

  if (opt.loaded === false) {
    return { key: OVERVIEW_STATE.UNKNOWN, text: "状态未知", tone: "",
      detail: "尚未取得足够证据：没有取得健康报告" + at, lastFrameMS: 0 };
  }
  if (!cam || !health) {
    return { key: OVERVIEW_STATE.UNKNOWN, text: "状态未知", tone: "",
      detail: "尚未取得足够证据：这一路没有出现在健康报告里" + at, lastFrameMS: 0 };
  }
  const lastFrame = Number(health.last_frame_ms || 0);
  const lastOnline = Number(cam.last_online_ms || 0);
  if ((cfg && cfg.enabled === false) || cam.enabled === false) {
    return { key: OVERVIEW_STATE.UNKNOWN, text: "状态未知", tone: "",
      detail: "设备或镜头已停用，不取流也不录像" + at, lastFrameMS: lastFrame };
  }
  // A policy-idle camera is deliberately not dialled (KJ-R69-006): no status
  // yet is by policy, not an offline fault. Once a viewer opens the live view
  // the camera reports online and the normal picture branch below takes over.
  if (cam.policy_idle === true && cam.online !== true) {
    return { key: OVERVIEW_STATE.STANDBY, text: "按策略待机", tone: "",
      detail: "录像与检测均未开启，不主动取流；打开实时预览时再连接" + at, lastFrameMS: lastFrame };
  }
  if (cam.online === false) {
    const last = lastOnline > 0 ? `最后在线 ${clockText(lastOnline)}` : "本次启动以来没有上线";
    return { key: OVERVIEW_STATE.OFFLINE, text: "离线", tone: "err",
      detail: last + " · 该设备的直播、录像与检测都不可用", lastFrameMS: lastFrame, lastOnlineMS: lastOnline };
  }
  const audio = audioHint(cam);
  const recStage = cam.recovery_stage || "";
  const affected = Array.isArray(cam.recovery_affected_lenses) ? cam.recovery_affected_lenses : [];
  const lensID = (cfg && cfg.id) || health.lens || "";
  const mine = affected.length === 0 || !lensID || affected.includes(lensID);
  if (mine && recStage === "recovery_failed") {
    const last = lastFrame > 0 ? `最后视频帧 ${clockText(lastFrame)}（${elapsedText(now - lastFrame)}前）` : "还没有收到视频帧";
    return { key: OVERVIEW_STATE.RECOVERY_FAILED, text: "画面恢复失败", tone: "err",
      detail: `恢复失败：${recoveryReasonText(cam.recovery_reason)} · 已尝试 ${cam.recovery_attempt || 0} 次 · ${last} · ${audio} · 正在等待下一次重连` +
        recordHint(cfg, health, now), lastFrameMS: lastFrame };
  }
  if (mine && recStage === "recovering") {
    const others = affected.filter((id) => id && id !== lensID);
    const scope = others.length > 0
      ? `同设备其他镜头也受影响（${others.length} 路）`
      : (Array.isArray(cam.lenses) && cam.lenses.length > 1 ? "不影响其他镜头" : "");
    return { key: OVERVIEW_STATE.RECOVERING, text: "正在恢复画面", tone: "warn",
      detail: `第 ${cam.recovery_attempt || 0} 次恢复 · 开始 ${clockText(cam.recovery_start_ms)} · 最后视频帧 ${clockText(lastFrame)} · ${audio}` +
        (scope ? ` · ${scope}` : "") + recordHint(cfg, health, now), lastFrameMS: lastFrame };
  }
  if (cam.stalled || cam.video_stalled || health.video_stalled) {
    const why = lastFrame > 0
      ? `已经 ${elapsedText(now - lastFrame)}没有新视频帧（最后视频帧 ${clockText(lastFrame)}） · ${audio}`
      : `会话已经停滞，没有收到这一代的视频帧 · ${audio}`;
    return { key: OVERVIEW_STATE.STALLED, text: "视频画面停滞", tone: "err",
      detail: why + " · 正在等待自动恢复" + recordHint(cfg, health, now), lastFrameMS: lastFrame };
  }
  if (cam.running === false) {
    return { key: OVERVIEW_STATE.UNKNOWN, text: "状态未知", tone: "",
      detail: "尚未取得足够证据：设备在线，但当前没有取流" + at, lastFrameMS: lastFrame };
  }
  if (!(lastFrame > 0)) {
    return { key: OVERVIEW_STATE.UNKNOWN, text: "状态未知", tone: "",
      detail: "尚未取得足够证据：这一代还没有收到视频帧" + at, lastFrameMS: 0 };
  }
  const age = now - lastFrame;
  if (age > MEDIA_STALE_MS) {
    return { key: OVERVIEW_STATE.STALLED, text: "视频画面停滞", tone: "err",
      detail: `已经 ${elapsedText(age)}没有新视频帧（最后视频帧 ${clockText(lastFrame)}） · ${audio} · 正在等待自动恢复` + recordHint(cfg, health, now),
      lastFrameMS: lastFrame };
  }

  const recordOn = cfg ? cfg.record !== false : health.record !== false;
  if (!recordOn) {
    return { key: OVERVIEW_STATE.PICTURE, text: "有画面", tone: "ok",
      detail: `最后视频帧 ${clockText(lastFrame)}（${elapsedText(age)}前） · 录像：未开启（只预览）`, lastFrameMS: lastFrame };
  }
  const aiMode = health.mode === "ai_targets" || health.effective === "ai_targets" || health.configured === "ai_targets";
  const st = lensState(cfg || { record: true }, health, { loaded: true, storageOk: true, now });
  const idle = aiMode && health.ai_healthy !== false && !health.schedule_paused && !health.fallback &&
    !health.target_fail && !health.open && !health.waiting_start && st.key === LENS_STATE.WAITING;
  if (idle) {
    const covered = health.buf_ms > 0 ? `，预缓冲 ${(health.buf_ms / 1000).toFixed(1)} 秒` : "，缓冲尚未建立";
    return { key: OVERVIEW_STATE.IDLE, text: "等待目标（策略）", tone: "",
      detail: `最后视频帧 ${clockText(lastFrame)}（${elapsedText(age)}前） · 录像：AI 目标模式等待确认的目标${covered}`,
      lastFrameMS: lastFrame };
  }
  return { key: OVERVIEW_STATE.PICTURE, text: "有画面", tone: "ok",
    detail: `最后视频帧 ${clockText(lastFrame)}（${elapsedText(age)}前） · 录像：${st.text}`, lastFrameMS: lastFrame };
}

// overviewCounts(states) -> { picture, stalled, recovering, recovery_failed, offline, unknown, idle }
export function overviewCounts(states) {
  const out = {};
  for (const k of OVERVIEW_KEYS) out[k] = 0;
  for (const st of states || []) {
    if (st && out[st.key] !== undefined) out[st.key] += 1;
  }
  return out;
}

// overviewHealthyCopy(counts, totalLenses) -> { title, summary }
//
// Healthy-branch hero copy for the overview. Uses the SAME three buckets the
// status band and the KPI sub-line show: 有画面 (picture) / 等待目标 (idle) /
// 按策略待机 (standby). `idle` lenses are waiting for their next target — they
// are NOT folded into "有画面" (KJ-R72-001: the hero used to say
// "3 路镜头有画面" while the band right below said "0 有画面").
export function overviewHealthyCopy(counts, totalLenses) {
  const c = counts || {};
  const picture = c.picture || 0;
  const idle = c.idle || 0;
  const standby = c.standby || 0;
  const healthy = picture + idle;
  const segs = [];
  if (picture) segs.push(`${picture} 路有画面`);
  if (idle) segs.push(`${idle} 路等待目标（按策略预缓冲，非故障）`);
  if (standby) segs.push(`${standby} 路按策略待机（未取流，非故障）`);

  let title;
  if (standby > 0) {
    const active = [];
    if (picture) active.push(`${picture} 路有画面`);
    if (idle) active.push(`${idle} 路等待目标`);
    title = active.length
      ? `${active.join("，")}，${standby} 路按策略待机`
      : `${standby} 路镜头按策略待机（未取流，非故障）`;
  } else if (idle > 0 && picture === 0) {
    title = `${totalLenses} 路镜头在线，按策略等待目标`;
  } else {
    title = `${healthy} / ${totalLenses} 路镜头状态健康`;
  }
  const summary = segs.length
    ? segs.join(" · ")
    : "所有启用镜头均正常出图与按计划工作，当前无未处理故障告警。";
  return { title, summary };
}

// ---- Live wall standby helpers (Round 72, D1 option A) --------------------
//
// The live wall reads GET /api/cameras/health once (read-only, no new backend
// field) to know which lenses belong to a policy_idle camera — a camera that
// records nothing and runs no detection, so the runtime does not dial it until
// a viewer opens the live view (KJ-R69-006). Those lenses get an explicit
// "按策略待机 · 正在按需连接" hint while connecting, and sort after the active
// lenses in the default (unsaved) selection.

// liveStandbyIDs(healthBody, lensCams) -> Set<lensID>
//   healthBody: { ok, report: { cameras: [{ id, policy_idle, lenses: [{ lens }] }] } }
//   lensCams:   [{ id, camID }]  (id = lens id, camID = camera id)
// A missing body / report / field yields an empty Set so the wall falls back to
// its previous behaviour without blocking playback.
export function liveStandbyIDs(healthBody, lensCams) {
  const out = new Set();
  const rep = healthBody && healthBody.report;
  const cams = rep && Array.isArray(rep.cameras) ? rep.cameras : [];
  const idleCam = new Set();
  for (const c of cams) {
    if (!c || c.policy_idle !== true) continue;
    if (c.id != null) idleCam.add(String(c.id));
    for (const lh of (Array.isArray(c.lenses) ? c.lenses : [])) {
      if (lh && lh.lens) out.add(lh.lens);
    }
  }
  if (!idleCam.size) return out;
  for (const lc of (lensCams || [])) {
    if (lc && lc.id != null && idleCam.has(String(lc.camID))) out.add(lc.id);
  }
  return out;
}

// liveDefaultSelection(ids, standbyIDs, limit) -> [lensID]
// Default (no saved kanjia_live_sel) live-wall selection: active lenses first,
// standby lenses after, original order kept inside each group; still `limit`
// ids in total (same count the wall always picked: ids.slice(0, limit)).
export function liveDefaultSelection(ids, standbyIDs, limit = 6) {
  const keep = Math.max(0, Number(limit) || 0);
  const active = [];
  const standby = [];
  for (const id of (ids || [])) {
    if (standbyIDs && typeof standbyIDs.has === "function" && standbyIDs.has(id)) standby.push(id);
    else active.push(id);
  }
  return active.concat(standby).slice(0, keep);
}

// Round 73 (KJ-R73-001): a policy_idle (standby) lens that cannot be reached
// stops dialing after this many retries. The initial failure counts as attempt
// 1; the 4th entry into "reconnecting" (initial + 3 retries) stops.
export const LIVE_STANDBY_MAX_RETRIES = 3;

// liveStandbyRetry({ standby, fails, state, lastState }) -> { count, stop, entering }
//
// Counts entries into "reconnecting" (a real state transition, never the 2 s
// repaint). stop is true only for a standby lens once the count passes the
// cap; an active lens keeps retrying without a limit.
export function liveStandbyRetry(t) {
  const o = t || {};
  const prev = Math.max(0, Number(o.fails) || 0);
  const entering = o.state === "reconnecting" && o.lastState !== "reconnecting";
  if (!entering) return { count: prev, stop: false, entering: false };
  const count = prev + 1;
  return { count, stop: o.standby === true && count > LIVE_STANDBY_MAX_RETRIES, entering: true };
}

// liveStandbyAttempt({ standby, fails, unavailable }) -> { count, stop }
//
// Round 73 (KJ-R73-001): a standby lens can also fail without an
// onState("reconnecting") transition. When the media state marks it UNAVAILABLE
// (recovering / recovery failed) syncStreams stops its stream; that stop is
// still a failed attempt, so it counts toward the same cap. unavailable=false
// leaves the count alone (the onState path owns those transitions), and an
// active lens is never stopped.
export function liveStandbyAttempt(t) {
  const o = t || {};
  const prev = Math.max(0, Number(o.fails) || 0);
  if (o.unavailable !== true) return { count: prev, stop: false };
  const count = prev + 1;
  return { count, stop: o.standby === true && count > LIVE_STANDBY_MAX_RETRIES };
}

// liveTileConnectHint(t) -> { badge, badgeClass, tone, overlay, title, detail, action }
//
// One place for the live tile's state badge + overlay copy (Round 72):
//   - stopped (standby gave up)            -> badge 已停止, overlay「已重试 3 次，仍未连接」+「重连」button
//   - state === "reconnecting"            -> badge 重连中, overlay「连接超时，正在重试（第 N 次）」
//   - live frame (progressed)             -> badge 直播, no overlay
//   - picture but no progress             -> badge 缓冲中, no overlay
//   - recovering (recovering set)         -> badge 恢复中, no overlay
//   - bytes arriving but no picture yet   -> badge 等待解码, no overlay
//   - connecting (state "connecting", or state "live" with bytes === 0 —
//     fetch returned before the first keyframe) -> overlay 正在连接画面…;
//     a standby lens gets「按策略待机 · 正在按需连接，首次连接约需十几秒」
//     and badge 按需连接 (warn, never err).
// action: "retry" asks the tile to show its 重连 button; "" hides it.
// t: { state, bytes, width, live, recovering, standby, fails, stopped }
export function liveTileConnectHint(t) {
  const o = t || {};
  const fails = Math.max(0, Number(o.fails) || 0);
  const standby = o.standby === true;
  const retryTitle = fails > 0 ? `连接超时，正在重试（第 ${fails} 次）` : "";
  const standbyDetail = standby ? "按策略待机 · 首次连接约需十几秒" : "";
  const out = { badge: "连接中", badgeClass: "badge", tone: "", overlay: false, title: "", detail: "", action: "" };

  if (o.stopped === true) {
    out.badge = "已停止";
    out.badgeClass = "badge warn dot";
    out.tone = "warn";
    out.overlay = true;
    out.title = "已重试 3 次，仍未连接";
    out.detail = "按策略待机 · 自动重连已停止，点「重连」再试";
    out.action = "retry";
    return out;
  }
  if (o.state === "reconnecting") {
    out.badge = "重连中";
    out.badgeClass = "badge warn dot";
    out.tone = "warn";
    out.overlay = true;
    out.title = retryTitle || "连接超时，正在重连…";
    out.detail = standbyDetail;
    return out;
  }
  if (o.live) {
    out.badge = "直播";
    out.badgeClass = "badge ok dot";
    out.tone = "ok";
    return out;
  }
  if ((Number(o.width) || 0) > 0) {
    out.badge = "缓冲中";
    out.badgeClass = "badge warn dot";
    out.tone = "warn";
    return out;
  }
  if (o.recovering) {
    out.badge = "恢复中";
    out.badgeClass = "badge warn dot";
    out.tone = "warn";
    return out;
  }
  if ((Number(o.bytes) || 0) > 0) {
    out.badge = "等待解码";
    out.badgeClass = "badge warn dot";
    out.tone = "warn";
    return out;
  }
  // connecting: "connecting", or "live" before the first byte arrived
  out.overlay = true;
  if (fails > 0) {
    out.title = retryTitle;
    out.detail = standbyDetail;
    if (standby) {
      out.badge = "按需连接";
      out.badgeClass = "badge warn dot";
      out.tone = "warn";
    }
  } else if (standby) {
    out.badge = "按需连接";
    out.badgeClass = "badge warn dot";
    out.tone = "warn";
    out.title = "按策略待机 · 正在按需连接，首次连接约需十几秒";
  } else {
    out.title = "正在连接画面…";
  }
  return out;
}

// overviewAction(key, lensID) -> { label, path, query } — one main action per
// overview state. The live wall is for a lens with a fresh picture; every
// other state leads to the camera page's per-lens diagnostics / policy editor.
export function overviewAction(key, lensID) {
  if (key === OVERVIEW_STATE.PICTURE) return { label: "查看实时画面", path: "/live", query: { lens: lensID } };
  if (key === OVERVIEW_STATE.STANDBY) return { label: "查看实时画面", path: "/live", query: { lens: lensID } };
  if (key === OVERVIEW_STATE.IDLE) return { label: "查看录像策略", path: "/cameras", query: { lens: lensID } };
  if (key === OVERVIEW_STATE.OFFLINE) return { label: "查看相机诊断", path: "/cameras", query: { lens: lensID } };
  if (key === OVERVIEW_STATE.STALLED) return { label: "查看相机", path: "/cameras", query: { lens: lensID } };
  if (key === OVERVIEW_STATE.RECOVERING) return { label: "查看相机", path: "/cameras", query: { lens: lensID } };
  if (key === OVERVIEW_STATE.RECOVERY_FAILED) return { label: "查看诊断", path: "/cameras", query: { lens: lensID } };
  return { label: "查看诊断", path: "/cameras", query: { lens: lensID } };
}

// overviewIssues(entries, openAlerts, opts) -> [{ key, kind, tone, text, path, query }]
//
// The overview shows ONE summary of things that need attention. Two sources
// describe the same facts — the health snapshot (offline cameras, stalled
// pictures) and the open alerts table (camera_offline, record_gap, target_fail,
// disk_*) — so they are merged here by object: a camera offline is one entry
// no matter how many alerts and lenses mention it, and one lens appears once
// with its reasons listed. Healthy lenses, idle AI target lenses and closed
// alerts produce no entry at all: they belong to the state band and the lens
// table, not to the banner area (KJ-UI-R33-006).
//
//   entries    [{ id, camID, key, detail }] — from overviewState, one per lens
//   openAlerts .alerts[] of /api/alerts?open=1
//   opts       { lensName(id), camName(id) }
export function overviewIssues(entries, openAlerts, opts) {
  const o = opts || {};
  const ln = typeof o.lensName === "function" ? o.lensName : (id) => id;
  const cn = typeof o.camName === "function" ? o.camName : (id) => id;
  const issues = new Map();
  const ensure = (key, init) => {
    let it = issues.get(key);
    if (!it) {
      it = Object.assign({ key, reasons: [], detail: "", path: "/cameras", query: {} }, init);
      issues.set(key, it);
    }
    return it;
  };
  const pushReason = (it, reason) => {
    if (reason && !it.reasons.includes(reason)) it.reasons.push(reason);
  };

  for (const e of entries || []) {
    if (e.key === OVERVIEW_STATE.OFFLINE) {
      const it = ensure("offline|" + e.camID, { kind: "offline", tone: "err", subject: e.camID });
      if (!it.detail) it.detail = e.detail || "";
      pushReason(it, "离线");
    } else if (e.key === OVERVIEW_STATE.STALLED || e.key === OVERVIEW_STATE.RECOVERING || e.key === OVERVIEW_STATE.RECOVERY_FAILED) {
      const tone = e.key === OVERVIEW_STATE.RECOVERING ? "warn" : "err";
      const it = ensure("lens|" + e.id, { kind: "lens", tone, subject: e.id, query: { lens: e.id } });
      if (!it.detail) it.detail = e.detail || "";
      if (tone === "err") it.tone = "err";
      pushReason(it, e.key === OVERVIEW_STATE.STALLED ? "视频画面停滞"
        : e.key === OVERVIEW_STATE.RECOVERING ? "正在恢复画面" : "画面恢复失败");
    }
  }

  for (const a of openAlerts || []) {
    if (!a || !a.kind || !a.subject) continue;
    if (a.kind === "camera_offline") {
      const it = ensure("offline|" + a.subject, { kind: "offline", tone: "err", subject: a.subject });
      if (!it.detail) it.detail = a.detail || "";
      it.tone = "err";
      pushReason(it, "离线告警");
    } else if (a.kind === "record_gap" || a.kind === "target_fail") {
      const it = ensure("lens|" + a.subject, { kind: "lens", tone: "err", subject: a.subject, query: { lens: a.subject } });
      if (!it.detail) it.detail = a.detail || "";
      it.tone = "err";
      pushReason(it, a.kind === "record_gap" ? "停录告警" : "目标未录成");
    } else if (a.kind === "disk_low" || a.kind === "disk_failing") {
      const it = ensure("disk", { kind: "disk", tone: a.kind === "disk_failing" ? "err" : "warn", subject: a.subject || "disk", path: "/settings", query: { sec: "rec" } });
      if (!it.detail) it.detail = a.detail || "";
      if (a.kind === "disk_failing") it.tone = "err";
      pushReason(it, a.kind === "disk_failing" ? "存储设备异常" : "磁盘空间不足");
    }
  }

  const out = [];
  for (const it of issues.values()) {
    let text = "";
    if (it.kind === "offline") {
      text = `设备离线：${cn(it.subject)}` + (it.detail ? ` — ${it.detail}` : "");
    } else if (it.kind === "lens") {
      text = `录像异常：${ln(it.subject)}（${it.reasons.join("、")}）` + (it.detail ? ` — ${it.detail}` : "");
    } else {
      text = `存储告警：${it.reasons.join("、")}` + (it.detail ? ` — ${it.detail}` : "");
    }
    out.push({ key: it.key, kind: it.kind, tone: it.tone, text, path: it.path, query: it.query });
  }
  return out;
}


// Round 65 A3 — one vocabulary for real recording interruptions, shared by
// the playback gap bands, the gap detail panel and the cameras page row.
// Labels live here (no imports) so the Node tests and every view agree.
export const GAP_KIND_LABEL = {
  no_source_frames: '无源画面',
  camera_offline_overlap: '摄像头离线（告警重叠）',
  source_reconnecting: '源重连中',
  policy_idle: '按策略未录',
  scheduled_pause: '录像计划暂停',
  storage_guard: '存储保护暂停',
  capacity_paused: '容量保护暂停',
  index_gap: '索引/媒体暂不可用',
  unknown: '原因未知',
};
export const GAP_EVIDENCE_LABEL = {
  lens_no_frames: '镜头无源帧',
  camera_offline_overlap: '摄像头离线告警重叠',
  policy: '录像策略',
  storage_guard: '存储保护',
  index_gap: '索引/媒体',
  unknown: '未知',
};
export const GAP_CONFIDENCE_LABEL = {
  confirmed: '已确认（镜头级证据）',
  related: '相关（告警重叠，未确认）',
  unknown: '未知',
};

export function gapKindLabel(kind) {
  return GAP_KIND_LABEL[kind] || GAP_KIND_LABEL.unknown;
}
export function gapEvidenceLabel(evidence) {
  return GAP_EVIDENCE_LABEL[evidence] || GAP_EVIDENCE_LABEL.unknown;
}
export function gapConfidenceLabel(confidence) {
  return GAP_CONFIDENCE_LABEL[confidence] || GAP_CONFIDENCE_LABEL.unknown;
}

// An alert overlap is never lens-level confirmation, even if a server labels
// it otherwise: only confirmed lens_no_frames (or another confirmed
// non-alert evidence) counts as a confirmed interruption.
export function gapIsConfirmed(span) {
  if (!span) return false;
  return span.confidence === 'confirmed' && span.evidence !== 'camera_offline_overlap';
}
