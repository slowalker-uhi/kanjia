// eventclip.js — one vocabulary for the event clip lifecycle text.
//
// Round 73 (KJ-R73-001): the server maps a real cut failure and an interrupted
// task (restart / shutdown / stale pending) to the same clip_state "failed"
// (event_coverage.go clipStateOf). They are different facts: an interrupted
// clip never failed to cut — the process went away — and the backfill will
// retry it. The card and the detail drawer must say 「短片生成中断」 for those
// and keep 「短片生成失败」 for a real failure (cut_failed / mux / no_frames /
// queue_full ...).
//
// No imports, so a Node test can import it directly (like lensstate.js).
// Keep CLIP_INTERRUPTED_ERRORS in sync with store.ClipInterruptedErrors.

export const CLIP_INTERRUPTED_ERRORS = ["restart", "shutdown", "stale_pending"];

// clipInterrupted(e) is true when a failed-looking clip is really an
// interrupted task: clip_state "failed" (the server bucket for failed +
// recoverable) with one of the interruption reasons.
export function clipInterrupted(e) {
  if (!e || e.clip_state !== "failed") return false;
  return CLIP_INTERRUPTED_ERRORS.includes(e.clip_error || "");
}

// Short word for the card's second line and the media hint.
export function clipFailedWord(e) {
  return clipInterrupted(e) ? "短片生成中断" : "短片生成失败";
}

const CLIP_ERROR_LABEL = {
  restart: "服务重启导致生成中断",
  shutdown: "服务关机导致生成中断",
  stale_pending: "生成任务长时间未完成",
  publish_lookup_failed: "保存短片前读取事件失败",
  queue_full: "生成队列已满",
  no_anchor: "原始录像段没有覆盖事件触发时刻",
  no_source: "没有可用的原始录像素材",
  cut_failed: "从原始录像截取短片失败",
};

export function clipErrorText(e) {
  if (!e || !e.clip_error) return "";
  return CLIP_ERROR_LABEL[e.clip_error] || e.clip_error;
}

// Full sentence for the card title / detail / media block.
export function clipLabel(e) {
  switch (e && e.clip_state) {
    case "ready": return "短片可播放";
    case "partial": return "短片可播放（节选）";
    case "pending": return "短片生成中";
    case "failed": return clipInterrupted(e) ? "短片生成中断，可重试" : "短片生成失败，可重试";
    case "unavailable": return "无可用原始素材，无法生成短片";
    case "blocked": return "未开启录像，未生成短片";
    case "missing": return "短片文件缺失";
    default: return "暂无短片";
  }
}

// Short state word for the detail diagnostics line (retryInfoHTML).
export function clipStateText(e) {
  switch (e && e.clip_state) {
    case "ready": return "可播放";
    case "partial": return "可播放（节选）";
    case "pending": return "正在生成";
    case "failed": return clipInterrupted(e) ? "生成中断" : "生成失败";
    case "unavailable": return "无可用源素材";
    case "blocked": return "未开启录像";
    case "missing": return "短片文件缺失";
    default: return "未生成短片";
  }
}
