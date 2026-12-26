// Unit tests for internal/web/dist/assets/js/lensstate.js.
//
// Run: node --test scripts/testing/lensstate_test.mjs
//
// The first case is the regression behind KJ-UI-R26-001: /api/cameras/health
// answers {report:{cameras:[{lenses:[…]}]}}, and the cameras page read
// {lenses:[…]} at the top level, so the map was empty and every lens that was
// writing its segment showed 「已开启·未写入」.

import test from "node:test";
import assert from "node:assert/strict";

import {
  LENS_STATE, WRITING_WINDOW_MS, agoText, healthById, lensState, tally,
  MEDIA_STATE, mediaState, recoveryReasonText,
  OVERVIEW_STATE, overviewState, overviewCounts, overviewAction, overviewIssues,
  overviewHealthyCopy, liveStandbyIDs, liveDefaultSelection, liveTileConnectHint,
  LIVE_STANDBY_MAX_RETRIES, liveStandbyRetry, liveStandbyAttempt,
  clockText, elapsedText,
} from "../../internal/web/dist/assets/js/lensstate.js";

const NOW = 1797215515908;

function lens(over) {
  return Object.assign({ id: "L1", enabled: true, record: true, record_mode: "" }, over);
}

function health(over) {
  return Object.assign({ lens: "L1", recording: true, mode: "continuous", last_video_ms: NOW - 500 }, over);
}

const ctx = (over) => Object.assign({ loaded: true, storageOk: true, now: NOW }, over);

test("the real health payload is flattened by lens id", () => {
  const body = {
    ok: true,
    report: {
      at_ms: NOW,
      storage: { ok: true },
      cameras: [
        { id: "cam1", lenses: [{ lens: "cam1#1", recording: true, last_video_ms: NOW - 10 }] },
        { id: "cam2", lenses: [{ lens: "cam2#1", recording: false }, { lens: "cam2#2", recording: true }] },
      ],
    },
  };
  const map = healthById(body);
  assert.equal(map.size, 3);
  assert.equal(map.get("cam1#1").recording, true);
  assert.equal(map.get("cam2#2").recording, true);
  assert.equal(map.has("cam2#3"), false);
});

test("a legacy top-level lenses list still fills the map", () => {
  const map = healthById({ lenses: [{ lens: "old#1", recording: true }] });
  assert.equal(map.get("old#1").recording, true);
});

test("an empty or failed answer gives an empty map, not undefined", () => {
  assert.equal(healthById(null).size, 0);
  assert.equal(healthById({}).size, 0);
  assert.equal(healthById({ report: {} }).size, 0);
});

test("without lens configuration the state comes from the health record", () => {
  const st = lensState(null, health({ last_video_ms: NOW - 300 }), ctx());
  assert.equal(st.key, LENS_STATE.RECORDING);
  const off = lensState(null, health({ recording: false, mode: "motion" }), ctx());
  assert.equal(off.key, LENS_STATE.EVENT);
});

// The ops media tab only has the health report. A lens the owner keeps out of
// the recorder must read 「未开录像」 there too, not 「等待有效视频」, which is what
// the report used to say for three of the six production lenses.
test("the health record alone can say a lens is not meant to record", () => {
  const st = lensState(null, health({ record: false, recording: false }), ctx());
  assert.equal(st.key, LENS_STATE.OFF);
  assert.equal(st.text, "未开录像");
  assert.equal(st.tone, "");
});

test("the lens configuration wins over the health row", () => {
  const st = lensState(lens({ record: true }), health({ record: false, recording: false, mode: "" }), ctx());
  assert.equal(st.key, LENS_STATE.WAITING);
});

test("a disabled lens outranks everything else", () => {
  const st = lensState(lens({ enabled: false }), health(), ctx());
  assert.equal(st.key, LENS_STATE.DISABLED);
  assert.equal(st.text, "已停用");
});

test("a lens without the record switch is not a fault", () => {
  const st = lensState(lens({ record: false }), health({ recording: false }), ctx());
  assert.equal(st.key, LENS_STATE.OFF);
  assert.equal(st.tone, "");
});

test("a failed health request is unknown, never 'not writing'", () => {
  const st = lensState(lens(), null, ctx({ loaded: false }));
  assert.equal(st.key, LENS_STATE.UNKNOWN);
  assert.equal(st.text, "状态未知");
});

test("an unusable volume outranks the per-lens numbers", () => {
  const st = lensState(lens(), health({ recording: false }), ctx({ storageOk: false }));
  assert.equal(st.key, LENS_STATE.STORAGE);
  assert.equal(st.tone, "err");
});

test("waiting for a keyframe is said out loud", () => {
  const st = lensState(lens(), health({ waiting_keyframe: true }), ctx());
  assert.equal(st.key, LENS_STATE.KEYFRAME);
  assert.equal(st.text, "等待关键帧");
});

test("motion recording that has not triggered waits for an event", () => {
  const st = lensState(lens({ record_mode: "motion" }), health({ recording: false, mode: "motion" }), ctx());
  assert.equal(st.key, LENS_STATE.EVENT);
  assert.equal(st.text, "等待动静");
});

test("continuous recording with nothing written yet waits for valid video", () => {
  const st = lensState(lens(), health({ recording: false, last_video_ms: 0 }), ctx());
  assert.equal(st.key, LENS_STATE.WAITING);
  assert.equal(st.text, "等待有效视频");
});

test("a fresh video frame means recording", () => {
  const st = lensState(lens(), health({ last_video_ms: NOW - 1000 }), ctx());
  assert.equal(st.key, LENS_STATE.RECORDING);
  assert.equal(st.text, "正在录像");
  assert.equal(st.tone, "ok");
});

test("the writing window is exactly the alerting window", () => {
  const edge = lensState(lens(), health({ last_video_ms: NOW - WRITING_WINDOW_MS }), ctx());
  assert.equal(edge.key, LENS_STATE.RECORDING);
  const late = lensState(lens(), health({ last_video_ms: NOW - WRITING_WINDOW_MS - 1 }), ctx());
  assert.equal(late.key, LENS_STATE.STALLED);
  assert.match(late.text, /^停写 /);
});

test("last_write_ms is accepted when last_video_ms is absent", () => {
  const st = lensState(lens(), health({ last_video_ms: 0, last_write_ms: NOW - 2000 }), ctx());
  assert.equal(st.key, LENS_STATE.RECORDING);
});

test("tally counts configuration on and real writing apart", () => {
  const lenses = [lens({ id: "a" }), lens({ id: "b" }), lens({ id: "c" }), lens({ id: "d", record: false })];
  const map = new Map([
    ["a", health({ lens: "a", last_video_ms: NOW - 1000 })],
    ["b", health({ lens: "b", recording: false })],
    ["c", health({ lens: "c", last_video_ms: NOW - 10 * 60e3 })],
  ]);
  const t = tally(lenses, map, ctx());
  assert.deepEqual(t, { on: 3, writing: 1, waiting: 1, stalled: 1, unknown: 0 });
});

test("tally treats a missing health record as unknown, not stalled", () => {
  const t = tally([lens({ id: "x" })], new Map(), ctx());
  assert.equal(t.on, 1);
  assert.equal(t.unknown, 1);
  assert.equal(t.stalled, 0);
});

test("ago text stays short", () => {
  assert.equal(agoText(0), "很久");
  assert.equal(agoText(5e3), "刚刚");
  assert.equal(agoText(120e3), "2 分钟前");
  assert.equal(agoText(3 * 3600e3), "3 小时前");
});

// Round 31 (KJ-UI-R31-001): one media-state vocabulary for the live wall, the
// overview and the cameras page. A camera that is stalled is unavailable; a
// single dead channel of a running camera is unavailable on its own; an
// unknown or expired snapshot never excludes a lens (the wall still tries it).
test("mediaState: a stalled camera is unavailable for every lens", () => {
  const live = { running: true, stalled: true, frames: 0, lenses: [] };
  const ms = mediaState("cam#1", live, { now: NOW });
  assert.equal(ms.key, MEDIA_STATE.UNAVAILABLE);
  assert.equal(ms.text, "视频画面停滞");
});

test("mediaState: a running camera with a fresh per-lens frame is live", () => {
  const live = { running: true, stalled: false, frames: 100, lenses: ["cam#1"], lens_last_frame_ms: { "cam#1": NOW - 500 } };
  const ms = mediaState("cam#1", live, { now: NOW });
  assert.equal(ms.key, MEDIA_STATE.LIVE);
  assert.equal(ms.text, "在线");
});

test("mediaState: one dead channel of a running dual-lens camera is unavailable alone", () => {
  const live = { running: true, stalled: false, frames: 100, lenses: ["cam#1"], lens_last_frame_ms: { "cam#1": NOW - 500, "cam#2": NOW - 60e3 } };
  assert.equal(mediaState("cam#2", live, { now: NOW }).key, MEDIA_STATE.UNAVAILABLE);
  assert.equal(mediaState("cam#1", live, { now: NOW }).key, MEDIA_STATE.LIVE);
  const noStamp = { running: true, stalled: false, frames: 100, lenses: ["cam#1"] };
  assert.equal(mediaState("cam#2", noStamp, { now: NOW }).key, MEDIA_STATE.UNAVAILABLE);
});

test("mediaState: unknown or expired snapshots do not exclude a lens", () => {
  assert.equal(mediaState("cam#1", null, { now: NOW }).key, MEDIA_STATE.UNKNOWN);
  const live = { running: true, stalled: false, frames: 100, lenses: ["cam#1"], lens_last_frame_ms: { "cam#1": NOW - 500 } };
  assert.equal(mediaState("cam#1", live, { now: NOW + 60e3, infoAt: NOW }).key, MEDIA_STATE.UNKNOWN);
  assert.equal(mediaState("cam#1", { running: false }, { now: NOW }).key, MEDIA_STATE.UNKNOWN);
});

test("mediaState: a device the account reports offline reads 离线", () => {
  const ms = mediaState("cam#1", { running: true, stalled: false }, { now: NOW, online: false });
  assert.equal(ms.key, MEDIA_STATE.UNAVAILABLE);
  assert.equal(ms.text, "离线");
});

test("mediaState: a just-started session with no frame yet is starting, not live", () => {
  const live = { running: true, stalled: false, frames: 0, lenses: [] };
  const ms = mediaState("cam#1", live, { now: NOW });
  assert.equal(ms.key, MEDIA_STATE.UNKNOWN);
  assert.equal(ms.text, "连接中");
});

// --- Overview states (KJ-UI-R33-006) -------------------------------------

function ovCam(over) {
  return Object.assign({
    id: "cam1", enabled: true, online: true, running: true, stalled: false,
    frames: 100, lenses: [], last_online_ms: NOW - 30e3,
  }, over);
}

function ovHealth(over) {
  return Object.assign({
    lens: "L1", mode: "ai_targets", configured: "ai_targets", effective: "ai_targets",
    record: true, recording: true, open: false, ai_healthy: true, motion_ready: true,
    last_frame_ms: NOW - 500, buf_ms: 11000, pre_ms: 5000,
  }, over);
}

const ovCtx = (over) => Object.assign({ loaded: true, now: NOW, atMS: NOW - 1000 }, over);

test("overview: a healthy AI target lens waiting for its next target is 等待目标（策略）", () => {
  const st = overviewState(lens(), ovCam(), ovHealth(), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.IDLE);
  assert.equal(st.text, "等待目标（策略）");
  assert.match(st.detail, /最后视频帧/);
  assert.match(st.detail, /预缓冲 11\.0 秒/);
  assert.doesNotMatch(st.detail, /不可用|失败|停写/);
});

test("overview: an active AI target recording keeps the picture as main state and recording as detail", () => {
  const st = overviewState(lens(), ovCam(), ovHealth({ open: true, target_active: true, last_video_ms: NOW - 500 }), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.PICTURE);
  assert.equal(st.text, "有画面");
  assert.match(st.detail, /录像：目标录制中/);
});

test("overview: a continuous recording shows 正在录像 in the detail", () => {
  const st = overviewState(lens(), ovCam(), ovHealth({ mode: "continuous", configured: "continuous", effective: "continuous", open: true, last_video_ms: NOW - 500 }), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.PICTURE);
  assert.match(st.detail, /录像：正在录像/);
});

test("overview: an offline camera says 离线 with the last online time and the impact", () => {
  const cam = ovCam({ online: false, running: false });
  const st = overviewState(lens(), cam, ovHealth(), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.OFFLINE);
  assert.equal(st.text, "离线");
  assert.match(st.detail, /最后在线/);
  assert.match(st.detail, /直播、录像与检测都不可用/);
  const never = overviewState(lens(), ovCam({ online: false, running: false, last_online_ms: 0 }), ovHealth(), ovCtx());
  assert.match(never.detail, /本次启动以来没有上线/);
});

test("overview: a stalled session and a stale per-lens frame both read 画面停滞 and keep recording visible", () => {
  const stalled = overviewState(lens(), ovCam({ stalled: true }), ovHealth({ last_frame_ms: NOW - 90e3 }), ovCtx());
  assert.equal(stalled.key, OVERVIEW_STATE.STALLED);
  assert.equal(stalled.text, "视频画面停滞");
  assert.match(stalled.detail, /已经 1 分钟没有新视频帧/);
  assert.match(stalled.detail, /录像：/);

  const stale = overviewState(lens(), ovCam(), ovHealth({ last_frame_ms: NOW - 20e3 }), ovCtx());
  assert.equal(stale.key, OVERVIEW_STATE.STALLED);
  const fresh = overviewState(lens(), ovCam(), ovHealth({ last_frame_ms: NOW - 500 }), ovCtx());
  assert.equal(fresh.key, OVERVIEW_STATE.IDLE);
});

test("overview: a running session without a frame yet is 状态未知, not stalled and not live", () => {
  const st = overviewState(lens(), ovCam(), ovHealth({ last_frame_ms: 0 }), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.UNKNOWN);
  assert.equal(st.text, "状态未知");
  assert.match(st.detail, /尚未取得足够证据/);
  const notRunning = overviewState(lens(), ovCam({ running: false }), ovHealth({ last_frame_ms: NOW - 500 }), ovCtx());
  assert.equal(notRunning.key, OVERVIEW_STATE.UNKNOWN);
});

test("overview: a failed or missing health report stays 状态未知 with the sampling time", () => {
  const failed = overviewState(lens(), ovCam(), ovHealth(), ovCtx({ loaded: false }));
  assert.equal(failed.key, OVERVIEW_STATE.UNKNOWN);
  assert.match(failed.detail, /尚未取得足够证据/);
  const missing = overviewState(lens(), null, ovHealth(), ovCtx());
  assert.equal(missing.key, OVERVIEW_STATE.UNKNOWN);
});

test("overview: a disabled device is 状态未知, not 离线", () => {
  const st = overviewState(lens(), ovCam({ enabled: false, online: false, running: false }), ovHealth(), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.UNKNOWN);
  assert.match(st.detail, /已停用/);
});

test("overview: a preview-only lens with a fresh picture is 有画面 with recording off in the detail", () => {
  const st = overviewState(lens({ record: false }), ovCam(), ovHealth({ record: false, mode: "" }), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.PICTURE);
  assert.match(st.detail, /录像：未开启/);
});

test("overview: an AI target lens in schedule pause is not a fault", () => {
  const st = overviewState(lens(), ovCam(), ovHealth({ schedule_paused: true }), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.PICTURE);
  assert.match(st.detail, /录像：按计划暂停/);
});

test("overview: counts and actions cover every state once", () => {
  const states = [
    overviewState(lens(), ovCam(), ovHealth(), ovCtx()),
    overviewState(lens(), ovCam(), ovHealth({ open: true, target_active: true, last_video_ms: NOW - 500 }), ovCtx()),
    overviewState(lens(), ovCam({ online: false, running: false }), ovHealth(), ovCtx()),
    overviewState(lens(), ovCam({ stalled: true }), ovHealth({ last_frame_ms: NOW - 90e3 }), ovCtx()),
    overviewState(lens(), ovCam(), ovHealth({ last_frame_ms: 0 }), ovCtx()),
  ];
  const counts = overviewCounts(states);
  assert.deepEqual(counts, { picture: 1, stalled: 1, recovering: 0, recovery_failed: 0, offline: 1, unknown: 1, idle: 1, standby: 0 });
  for (const key of Object.keys(OVERVIEW_STATE).map((k) => OVERVIEW_STATE[k])) {
    const a = overviewAction(key, "cam1#1");
    assert.ok(a.label && a.path, key + " must have an action");
    assert.equal(a.query.lens, "cam1#1");
  }
  assert.equal(overviewAction(OVERVIEW_STATE.PICTURE, "cam1#1").path, "/live");
  assert.equal(overviewAction(OVERVIEW_STATE.IDLE, "cam1#1").label, "查看录像策略");
  assert.equal(overviewAction(OVERVIEW_STATE.STANDBY, "cam1#1").path, "/live");
});

// KJ-R69-006: a policy-idle camera (record off, detection off) is not dialled
// by the runtime, so "no status yet" is by policy, not an offline fault. It
// reads as neutral standby, and once a viewer opens the stream the normal
// picture branch takes over.
test("overview: a policy-idle camera is 按策略待机, not 离线", () => {
  const cam = ovCam({ online: false, running: false, policy_idle: true });
  const st = overviewState(lens({ record: false, detect: false }), cam, ovHealth({ record: false, mode: "" }), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.STANDBY);
  assert.equal(st.text, "按策略待机");
  assert.equal(st.tone, "");
  assert.match(st.detail, /不主动取流/);
  assert.match(st.detail, /打开实时预览时再连接/);
  assert.doesNotMatch(st.detail, /离线|不可用|故障/);
});

test("overview: a policy-idle camera with an open viewer falls through to 有画面 (只预览)", () => {
  const cam = ovCam({ online: true, running: true, policy_idle: true });
  const st = overviewState(lens({ record: false, detect: false }), cam, ovHealth({ record: false, mode: "" }), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.PICTURE);
  assert.equal(st.text, "有画面");
  assert.match(st.detail, /录像：未开启/);
});

test("overview: a policy-idle camera whose viewer is still connecting stays neutral, never 离线", () => {
  const cam = ovCam({ online: false, running: true, policy_idle: true });
  const st = overviewState(lens({ record: false, detect: false }), cam, ovHealth({ record: false, mode: "" }), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.STANDBY);
  assert.notEqual(st.tone, "err");
});

test("overview: policy_idle=false keeps the old offline verdict", () => {
  const cam = ovCam({ online: false, running: false, policy_idle: false });
  const st = overviewState(lens(), cam, ovHealth(), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.OFFLINE);
});

test("overviewIssues: standby lenses produce no alert entry", () => {
  const names = { lensName: (id) => `镜头${id}`, camName: (id) => `设备${id}` };
  const issues = overviewIssues([
    { id: "L1", camID: "C1", key: OVERVIEW_STATE.PICTURE, detail: "最后画面 12:00:00 · 录像：正在录像" },
    { id: "L4", camID: "C3", key: OVERVIEW_STATE.STANDBY, detail: "录像与检测均未开启，不主动取流；打开实时预览时再连接（采样 12:00:00）" },
    { id: "L5", camID: "C4", key: OVERVIEW_STATE.STANDBY, detail: "录像与检测均未开启，不主动取流；打开实时预览时再连接（采样 12:00:00）" },
  ], [], names);
  assert.equal(issues.length, 0);
});

test("overview: clock and elapsed texts are stable", () => {
  assert.equal(clockText(0), "--:--");
  assert.match(clockText(NOW), /^\d\d:\d\d:\d\d$/);
  assert.equal(elapsedText(0), "0 秒");
  assert.equal(elapsedText(20e3), "20 秒");
  assert.equal(elapsedText(2 * 60e3), "2 分钟");
  assert.equal(elapsedText(2 * 3600e3), "2 小时");
});

test("overviewIssues: healthy and idle AI target lenses produce no alert entry", () => {
  const names = { lensName: (id) => `镜头${id}`, camName: (id) => `设备${id}` };
  const issues = overviewIssues([
    { id: "L1", camID: "C1", key: OVERVIEW_STATE.PICTURE, detail: "最后画面 12:00:00 · 录像：正在录像" },
    { id: "L2", camID: "C1", key: OVERVIEW_STATE.IDLE, detail: "最后画面 12:00:00 · 录像：AI 目标模式等待确认的目标" },
    { id: "L3", camID: "C1", key: OVERVIEW_STATE.UNKNOWN, detail: "尚未取得足够证据" },
  ], [], names);
  assert.equal(issues.length, 0);
});

test("overviewIssues: a stalled lens and its alert merge into one entry with name, duration and reason", () => {
  const names = { lensName: () => "门口", camName: () => "前门" };
  const entries = [{ id: "L1", camID: "C1", key: OVERVIEW_STATE.STALLED, detail: "已经 2 分钟没有新画面（最后画面 12:00:00） · 录像：停写 2 分钟" }];
  const alerts = [{ kind: "record_gap", subject: "L1", detail: "镜头 门口 已经 2 分钟 没有写入画面" }];
  const issues = overviewIssues(entries, alerts, names);
  assert.equal(issues.length, 1);
  assert.equal(issues[0].kind, "lens");
  assert.match(issues[0].text, /门口/);
  assert.match(issues[0].text, /画面停滞/);
  assert.match(issues[0].text, /停录告警/);
  assert.equal(issues[0].query.lens, "L1");
  assert.equal((issues[0].text.match(/画面停滞/g) || []).length, 1);
});

test("overviewIssues: one offline entry per camera even if both lenses and an alert report it", () => {
  const names = { lensName: () => "x", camName: (id) => (id === "C9" ? "院子" : id) };
  const entries = [
    { id: "L9a", camID: "C9", key: OVERVIEW_STATE.OFFLINE, detail: "最后在线 11:00:00 · 该设备的直播、录像与检测都不可用" },
    { id: "L9b", camID: "C9", key: OVERVIEW_STATE.OFFLINE, detail: "最后在线 11:00:00 · 该设备的直播、录像与检测都不可用" },
  ];
  const alerts = [
    { kind: "camera_offline", subject: "C9", detail: "相机 院子 已离线 10 分钟" },
    { kind: "camera_offline", subject: "C9", detail: "相机 院子 已离线 10 分钟" },
  ];
  const issues = overviewIssues(entries, alerts, names);
  assert.equal(issues.length, 1);
  assert.equal(issues[0].kind, "offline");
  assert.match(issues[0].text, /院子/);
  assert.match(issues[0].text, /最后在线/);
  assert.equal((issues[0].text.match(/离线/g) || []).length, 1);
});

test("overviewIssues: disk alerts merge into one storage entry", () => {
  const issues = overviewIssues([], [
    { kind: "disk_low", subject: "recordings", detail: "录像卷剩余 2%" },
    { kind: "disk_failing", subject: "recordings", detail: "录像卷读写错误" },
  ], {});
  assert.equal(issues.length, 1);
  assert.equal(issues[0].kind, "disk");
  assert.match(issues[0].text, /磁盘空间不足/);
  assert.match(issues[0].text, /存储设备异常/);
  assert.equal(issues[0].path, "/settings");
});

// --- Video-frame stall and recovery (KJ-R47-001, Round 49) ----------------

test("mediaState: audio still arriving does not make a stalled video live", () => {
  const live = {
    running: true, stalled: true, video_stalled: true, frames: 100,
    last_video_ms: NOW - 30e3, last_audio_ms: NOW - 500, audio_active: true,
  };
  const ms = mediaState("cam#1", live, { now: NOW });
  assert.equal(ms.key, MEDIA_STATE.UNAVAILABLE);
  assert.equal(ms.text, "视频画面停滞");
  assert.match(ms.detail, /没有新视频帧/);
  assert.match(ms.detail, /最后视频帧/);
  assert.match(ms.detail, /音频仍在到达/);
});

test("mediaState: a recovery episode reads 正在恢复画面 with attempt, start and last video frame", () => {
  const live = {
    running: true, stalled: true, video_stalled: true, frames: 100,
    last_video_ms: NOW - 30e3, last_audio_ms: NOW - 500, audio_active: true,
    recovery_stage: "recovering", recovery_reason: "video_stalled", recovery_attempt: 2,
    recovery_start_ms: NOW - 5e3, recovery_shared: true,
    recovery_affected_lenses: ["cam#1", "cam#2"],
  };
  const ms = mediaState("cam#1", live, { now: NOW });
  assert.equal(ms.key, MEDIA_STATE.UNAVAILABLE);
  assert.equal(ms.text, "正在恢复画面");
  assert.match(ms.detail, /第 2 次恢复/);
  assert.match(ms.detail, /最后视频帧/);
  assert.match(ms.detail, /其他镜头也受影响/);
});

test("mediaState: recovery_failed names the reason instead of pretending to be live", () => {
  const live = {
    running: true, stalled: true, video_stalled: true,
    last_video_ms: NOW - 60e3, last_audio_ms: NOW - 60e3, audio_active: false,
    recovery_stage: "recovery_failed", recovery_reason: "video_stalled", recovery_attempt: 3,
  };
  const ms = mediaState("cam#1", live, { now: NOW });
  assert.equal(ms.key, MEDIA_STATE.UNAVAILABLE);
  assert.equal(ms.text, "画面恢复失败");
  assert.match(ms.detail, /音频已停止/);
  assert.match(ms.detail, /已尝试 3 次/);
});

test("mediaState: a lens-level recovery only affects the stalled lens of a shared session", () => {
  const live = {
    running: true, stalled: false, video_stalled: false, frames: 100,
    lenses: ["cam#1", "cam#2"],
    lens_last_frame_ms: { "cam#1": NOW - 500, "cam#2": NOW - 30e3 },
    lens_video_stalled: { "cam#2": true },
    recovery_stage: "recovering", recovery_reason: "lens_video_stalled", recovery_attempt: 1,
    recovery_start_ms: NOW - 2e3, recovery_shared: true, recovery_affected_lenses: ["cam#2"],
  };
  assert.equal(mediaState("cam#1", live, { now: NOW }).key, MEDIA_STATE.LIVE);
  const stalled = mediaState("cam#2", live, { now: NOW });
  assert.equal(stalled.key, MEDIA_STATE.UNAVAILABLE);
  assert.equal(stalled.text, "正在恢复画面");
});

test("recoveryReasonText: every hub reason has readable Chinese", () => {
  for (const r of ["upstream_ended", "video_stalled", "no_frames", "no_keyframe_after_drop", "lens_video_stalled", "terminal"]) {
    assert.ok(recoveryReasonText(r).length > 0, r);
  }
  assert.match(recoveryReasonText("video_stalled"), /视频帧停滞/);
});

test("overview: a recovering lens shows attempt, start, audio and whether other lenses are affected", () => {
  const cam = ovCam({
    stalled: true, video_stalled: true, last_video_ms: NOW - 30e3,
    audio_active: true, last_audio_ms: NOW - 500,
    recovery_stage: "recovering", recovery_reason: "video_stalled", recovery_attempt: 2,
    recovery_start_ms: NOW - 5e3, recovery_shared: true,
    recovery_affected_lenses: ["L1", "L2"],
    lenses: [{ lens: "L1" }, { lens: "L2" }],
  });
  const st = overviewState(lens(), cam, ovHealth({ last_frame_ms: NOW - 30e3 }), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.RECOVERING);
  assert.equal(st.text, "正在恢复画面");
  assert.match(st.detail, /第 2 次恢复/);
  assert.match(st.detail, /开始 /);
  assert.match(st.detail, /最后视频帧/);
  assert.match(st.detail, /音频仍在到达/);
  assert.match(st.detail, /其他镜头也受影响/);
});

test("overview: a failed recovery shows the reason, attempts and last video frame", () => {
  const cam = ovCam({
    stalled: true, video_stalled: true, last_video_ms: NOW - 120e3,
    audio_active: false, last_audio_ms: NOW - 120e3,
    recovery_stage: "recovery_failed", recovery_reason: "video_stalled", recovery_attempt: 3,
  });
  const st = overviewState(lens(), cam, ovHealth({ last_frame_ms: NOW - 120e3 }), ovCtx());
  assert.equal(st.key, OVERVIEW_STATE.RECOVERY_FAILED);
  assert.equal(st.text, "画面恢复失败");
  assert.match(st.detail, /恢复失败/);
  assert.match(st.detail, /已尝试 3 次/);
  assert.match(st.detail, /最后视频帧/);
});

test("overview: one lens-level recovery leaves the other lens of the camera as 有画面", () => {
  const cam = ovCam({
    stalled: false, video_stalled: false,
    recovery_stage: "recovering", recovery_reason: "lens_video_stalled", recovery_attempt: 1,
    recovery_start_ms: NOW - 2e3, recovery_shared: true, recovery_affected_lenses: ["L2"],
    lenses: [{ lens: "L1" }, { lens: "L2" }],
  });
  const healthy = overviewState(lens({ id: "L1" }), cam, ovHealth({ lens: "L1", last_frame_ms: NOW - 500 }), ovCtx());
  assert.equal(healthy.key, OVERVIEW_STATE.IDLE);
  const stalled = overviewState(lens({ id: "L2" }), cam, ovHealth({ lens: "L2", last_frame_ms: NOW - 30e3 }), ovCtx());
  assert.equal(stalled.key, OVERVIEW_STATE.RECOVERING);
});

test("overviewIssues: stalled and recovering merge into one lens entry, escalating tone on an alert", () => {
  const names = { lensName: () => "门口", camName: () => "前门" };
  const entries = [{ id: "L1", camID: "C1", key: OVERVIEW_STATE.RECOVERING, detail: "第 1 次恢复 · 最后视频帧 12:00:00" }];
  const alone = overviewIssues(entries, [], names);
  assert.equal(alone.length, 1);
  assert.equal(alone[0].tone, "warn");
  assert.match(alone[0].text, /正在恢复画面/);
  const merged = overviewIssues(entries, [{ kind: "record_gap", subject: "L1", detail: "停写" }], names);
  assert.equal(merged.length, 1);
  assert.equal(merged[0].tone, "err");
  assert.match(merged[0].text, /正在恢复画面/);
  assert.match(merged[0].text, /停录告警/);
});

// Round 72 (KJ-R72-001): hero title/summary must use the same buckets as the
// status band and the KPI sub-line — 有画面 / 等待目标 / 按策略待机 — and must
// never count idle (waiting for target) lenses as "有画面".
test("overviewHealthyCopy: idle lenses are 等待目标, never 有画面 (v0.37.1 regression)", () => {
  const copy = overviewHealthyCopy({ picture: 0, idle: 3, standby: 3 }, 6);
  assert.equal(copy.title, "3 路等待目标，3 路按策略待机");
  assert.doesNotMatch(copy.title, /有画面/);
  assert.match(copy.summary, /3 路等待目标/);
  assert.match(copy.summary, /3 路按策略待机/);
  assert.doesNotMatch(copy.summary, /有画面/);
});

test("overviewHealthyCopy: no idle keeps the previous wording", () => {
  assert.equal(overviewHealthyCopy({ picture: 2, idle: 0, standby: 3 }, 5).title, "2 路有画面，3 路按策略待机");
  assert.equal(overviewHealthyCopy({ picture: 0, idle: 0, standby: 3 }, 3).title, "3 路镜头按策略待机（未取流，非故障）");
  assert.equal(overviewHealthyCopy({ picture: 4, idle: 0, standby: 0 }, 4).title, "4 / 4 路镜头状态健康");
  assert.equal(overviewHealthyCopy({ picture: 4, idle: 0, standby: 0 }, 4).summary, "4 路有画面");
});

test("overviewHealthyCopy: mixed picture + idle + standby lists each bucket separately", () => {
  const copy = overviewHealthyCopy({ picture: 2, idle: 1, standby: 3 }, 6);
  assert.equal(copy.title, "2 路有画面，1 路等待目标，3 路按策略待机");
  assert.equal(copy.summary, "2 路有画面 · 1 路等待目标（按策略预缓冲，非故障） · 3 路按策略待机（未取流，非故障）");
});

test("overviewHealthyCopy: idle only without standby stays 在线 · 按策略等待目标", () => {
  const copy = overviewHealthyCopy({ picture: 0, idle: 3, standby: 0 }, 3);
  assert.equal(copy.title, "3 路镜头在线，按策略等待目标");
  assert.doesNotMatch(copy.title, /有画面/);
  assert.match(copy.summary, /3 路等待目标/);
});

test("overviewHealthyCopy: picture + idle without standby counts both as healthy", () => {
  const copy = overviewHealthyCopy({ picture: 2, idle: 1, standby: 0 }, 3);
  assert.equal(copy.title, "3 / 3 路镜头状态健康");
  assert.equal(copy.summary, "2 路有画面 · 1 路等待目标（按策略预缓冲，非故障）");
});

// Round 72 (D1 option A): live wall standby helpers.
const LIVECAMS = [
  { id: "L1", camID: "C1" }, { id: "L2", camID: "C1" },
  { id: "L3", camID: "C2" }, { id: "L4", camID: "C2" },
  { id: "L5", camID: "C3" }, { id: "L6", camID: "C3" },
];
const healthBody = (cams) => ({ ok: true, report: { at_ms: NOW, cameras: cams } });

test("liveStandbyIDs: only cameras with policy_idle=true mark their lenses as standby", () => {
  const body = healthBody([
    { id: "C1", policy_idle: false, online: true, lenses: [{ lens: "L1" }, { lens: "L2" }] },
    { id: "C2", policy_idle: true, online: false, lenses: [{ lens: "L3" }, { lens: "L4" }] },
    { id: "C3", policy_idle: true, online: false, lenses: [] },
  ]);
  const ids = liveStandbyIDs(body, LIVECAMS);
  assert.deepEqual([...ids].sort(), ["L3", "L4", "L5", "L6"]);
});

test("liveStandbyIDs: failed or partial health answers fall back to an empty set", () => {
  assert.equal(liveStandbyIDs(null, LIVECAMS).size, 0);
  assert.equal(liveStandbyIDs({ ok: false, error: "runtime_unavailable" }, LIVECAMS).size, 0);
  assert.equal(liveStandbyIDs(healthBody([{ id: "C2", lenses: [{ lens: "L3" }] }]), LIVECAMS).size, 0);
  assert.equal(liveStandbyIDs(healthBody([]), LIVECAMS).size, 0);
});

test("liveDefaultSelection: active lenses first, standby after, same count, stable order", () => {
  const ids = ["L1", "L2", "L3", "L4", "L5", "L6"];
  const standby = new Set(["L2", "L5"]);
  assert.deepEqual(liveDefaultSelection(ids, standby, 6), ["L1", "L3", "L4", "L6", "L2", "L5"]);
  // same 6 ids as ids.slice(0, 6): only the order changed
  assert.deepEqual([...liveDefaultSelection(ids, standby, 6)].sort(), [...ids].sort());
  // no standby information -> unchanged default
  assert.deepEqual(liveDefaultSelection(ids, new Set(), 6), ids.slice(0, 6));
  // all standby -> original order kept
  assert.deepEqual(liveDefaultSelection(ids, new Set(ids), 6), ids.slice(0, 6));
  // cap still applies to the combined list
  assert.deepEqual(liveDefaultSelection(ids, standby, 4), ["L1", "L3", "L4", "L6"]);
});

test("liveTileConnectHint: connecting shows an overlay, not a black tile with only a badge", () => {
  const active = liveTileConnectHint({ state: "connecting", bytes: 0, width: 0, live: false, recovering: false, standby: false, fails: 0 });
  assert.equal(active.overlay, true);
  assert.equal(active.badge, "连接中");
  assert.equal(active.badgeClass, "badge");
  assert.equal(active.tone, "");
  assert.match(active.title, /正在连接画面/);
  // state "live" with bytes === 0 (fetch answered before the first keyframe)
  const early = liveTileConnectHint({ state: "live", bytes: 0, width: 0, live: false, recovering: false, standby: false, fails: 0 });
  assert.equal(early.overlay, true);
  assert.equal(early.badge, "连接中");
});

test("liveTileConnectHint: standby lens gets the on-demand hint (warn, never err)", () => {
  const h = liveTileConnectHint({ state: "connecting", bytes: 0, width: 0, live: false, recovering: false, standby: true, fails: 0 });
  assert.equal(h.overlay, true);
  assert.equal(h.badge, "按需连接");
  assert.equal(h.badgeClass, "badge warn dot");
  assert.equal(h.tone, "warn");
  assert.equal(h.title, "按策略待机 · 正在按需连接，首次连接约需十几秒");
  assert.equal(h.detail, "");
});

test("liveTileConnectHint: retries are numbered on reconnecting and during the retry attempt", () => {
  const rc = liveTileConnectHint({ state: "reconnecting", bytes: 0, width: 0, live: false, recovering: false, standby: false, fails: 2 });
  assert.equal(rc.overlay, true);
  assert.equal(rc.badge, "重连中");
  assert.equal(rc.badgeClass, "badge warn dot");
  assert.equal(rc.title, "连接超时，正在重试（第 2 次）");
  // the retry attempt itself: fetch answered, still no bytes
  const attempt = liveTileConnectHint({ state: "live", bytes: 0, width: 0, live: false, recovering: false, standby: false, fails: 2 });
  assert.equal(attempt.overlay, true);
  assert.equal(attempt.title, "连接超时，正在重试（第 2 次）");
  // standby retry keeps the standby explanation as the detail line
  const st = liveTileConnectHint({ state: "reconnecting", bytes: 0, width: 0, live: false, recovering: false, standby: true, fails: 1 });
  assert.equal(st.title, "连接超时，正在重试（第 1 次）");
  assert.equal(st.detail, "按策略待机 · 首次连接约需十几秒");
  assert.equal(st.badge, "重连中");
  // ... while the retry attempt itself (state live, no bytes, standby) is 按需连接
  const stAttempt = liveTileConnectHint({ state: "live", bytes: 0, width: 0, live: false, recovering: false, standby: true, fails: 1 });
  assert.equal(stAttempt.title, "连接超时，正在重试（第 1 次）");
  assert.equal(stAttempt.badge, "按需连接");
  assert.equal(stAttempt.tone, "warn");
});

test("liveTileConnectHint: first frame brings back 直播 and hides the overlay", () => {
  const live = liveTileConnectHint({ state: "live", bytes: 4096, width: 1280, live: true, recovering: false, standby: true, fails: 1 });
  assert.equal(live.overlay, false);
  assert.equal(live.badge, "直播");
  assert.equal(live.badgeClass, "badge ok dot");
  assert.equal(live.tone, "ok");
});

test("liveTileConnectHint: existing non-connecting states keep their badge and no overlay", () => {
  const buffering = liveTileConnectHint({ state: "live", bytes: 4096, width: 1280, live: false, recovering: false, standby: false, fails: 0 });
  assert.equal(buffering.badge, "缓冲中");
  assert.equal(buffering.overlay, false);
  const recovering = liveTileConnectHint({ state: "connecting", bytes: 0, width: 0, live: false, recovering: true, standby: false, fails: 0 });
  assert.equal(recovering.badge, "恢复中");
  assert.equal(recovering.overlay, false);
  const decoding = liveTileConnectHint({ state: "live", bytes: 128, width: 0, live: false, recovering: false, standby: false, fails: 0 });
  assert.equal(decoding.badge, "等待解码");
  assert.equal(decoding.overlay, false);
  // Round 73: every non-stopped branch hides the retry button (action "").
  for (const h of [buffering, recovering, decoding]) assert.equal(h.action, "");
});

// Round 73 (KJ-R73-001): standby lenses stop after 3 retries.
test("liveStandbyRetry: standby counts 0->1->2->3 without stopping, 3->4 stops", () => {
  assert.equal(LIVE_STANDBY_MAX_RETRIES, 3);
  let fails = 0;
  for (let i = 1; i <= 3; i++) {
    // each retry attempt reached "live" (or "connecting") and failed again
    const r = liveStandbyRetry({ standby: true, fails, state: "reconnecting", lastState: "live" });
    assert.deepEqual(r, { count: i, stop: false, entering: true });
    fails = r.count;
  }
  const stop = liveStandbyRetry({ standby: true, fails, state: "reconnecting", lastState: "live" });
  assert.deepEqual(stop, { count: 4, stop: true, entering: true });
});

test("liveStandbyRetry: an active lens is never stopped, however many retries", () => {
  for (const fails of [0, 3, 4, 9, 100]) {
    const r = liveStandbyRetry({ standby: false, fails, state: "reconnecting", lastState: "live" });
    assert.equal(r.count, fails + 1);
    assert.equal(r.stop, false);
    assert.equal(r.entering, true);
  }
  // standby missing entirely behaves like active
  assert.equal(liveStandbyRetry({ fails: 4, state: "reconnecting", lastState: "live" }).stop, false);
});

test("liveStandbyRetry: only a real transition into reconnecting counts", () => {
  assert.deepEqual(liveStandbyRetry({ standby: true, fails: 2, state: "live", lastState: "live" }),
    { count: 2, stop: false, entering: false });
  assert.deepEqual(liveStandbyRetry({ standby: true, fails: 2, state: "reconnecting", lastState: "reconnecting" }),
    { count: 2, stop: false, entering: false });
  assert.deepEqual(liveStandbyRetry({ standby: true, fails: 2, state: "connecting", lastState: "reconnecting" }),
    { count: 2, stop: false, entering: false });
  assert.deepEqual(liveStandbyRetry({ standby: true, fails: 2, state: "live", lastState: "reconnecting" }),
    { count: 2, stop: false, entering: false });
  // missing lastState is a transition (first state report is reconnecting)
  assert.deepEqual(liveStandbyRetry({ standby: true, fails: 0, state: "reconnecting" }),
    { count: 1, stop: false, entering: true });
});

test("liveStandbyRetry: after a manual reset the standby lens gets 3 retries again", () => {
  const first = liveStandbyRetry({ standby: true, fails: 0, state: "reconnecting", lastState: "" });
  assert.deepEqual(first, { count: 1, stop: false, entering: true });
  // 重连 clears fails/lastState: the next failure starts at 1 again and does not stop
  let fails = 0;
  let lastState = "";
  for (let i = 0; i < 3; i++) {
    const r = liveStandbyRetry({ standby: true, fails, state: "reconnecting", lastState });
    assert.equal(r.count, i + 1);
    assert.equal(r.stop, false);
    fails = r.count;
    lastState = "live";
  }
});

// Round 73 (KJ-R73-001): the UNAVAILABLE stop path in syncStreams also counts a
// failed attempt for a standby lens, so the cap holds even when the media state
// never produces an onState("reconnecting") transition.
test("liveStandbyAttempt: UNAVAILABLE stop counts 1..3 without stopping, 4 stops", () => {
  let fails = 0;
  for (let i = 1; i <= 3; i++) {
    const r = liveStandbyAttempt({ standby: true, fails, unavailable: true });
    assert.deepEqual(r, { count: i, stop: false });
    fails = r.count;
  }
  assert.deepEqual(liveStandbyAttempt({ standby: true, fails, unavailable: true }), { count: 4, stop: true });
});

test("liveStandbyAttempt: no UNAVAILABLE stop does not count; active lenses never stop", () => {
  assert.deepEqual(liveStandbyAttempt({ standby: true, fails: 2, unavailable: false }), { count: 2, stop: false });
  assert.deepEqual(liveStandbyAttempt({ standby: true, fails: 2 }), { count: 2, stop: false });
  assert.deepEqual(liveStandbyAttempt({ standby: false, fails: 4, unavailable: true }), { count: 5, stop: false });
  assert.deepEqual(liveStandbyAttempt({ fails: 4, unavailable: true }), { count: 5, stop: false });
});

test("liveTileConnectHint: a stopped standby lens shows 已停止, retry copy and the retry action", () => {
  const h = liveTileConnectHint({ stopped: true, standby: true, fails: 4 });
  assert.equal(h.badge, "已停止");
  assert.equal(h.badgeClass, "badge warn dot");
  assert.equal(h.tone, "warn");
  assert.equal(h.overlay, true);
  assert.equal(h.title, "已重试 3 次，仍未连接");
  assert.equal(h.detail, "按策略待机 · 自动重连已停止，点「重连」再试");
  assert.equal(h.action, "retry");
  // stopped wins over any other state fields that are still set
  const h2 = liveTileConnectHint({ stopped: true, standby: true, state: "reconnecting", live: true, width: 1280, fails: 4 });
  assert.equal(h2.badge, "已停止");
  assert.equal(h2.action, "retry");
  // a stopped tile is still warn, never err
  assert.doesNotMatch(h.badgeClass, /err/);
  assert.equal(h.tone, "warn");
});
