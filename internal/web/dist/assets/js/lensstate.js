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
  if (live.stalled) {
    return { key: MEDIA_STATE.UNAVAILABLE, text: "媒体不可用", tone: "err", detail: "相机已经很久没有送出画面" };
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
  if (lensLast && now - lensLast > staleMs) {
    return { key: MEDIA_STATE.UNAVAILABLE, text: "媒体不可用", tone: "err", detail: "这一路 " + agoText(now - lensLast) + "没有新画面" };
  }
  if (!lensLast && seen.length > 0 && !seen.includes(lensID) && (live.frames || 0) > 0) {
    return { key: MEDIA_STATE.UNAVAILABLE, text: "媒体不可用", tone: "err", detail: "同设备的其它镜头有画面，这一路没有" };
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
