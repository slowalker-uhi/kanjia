// Run: node --test scripts/testing/eventclip_test.mjs
//
// Round 73 (KJ-R73-001): the events page showed 「短片生成失败 · 原始可用」 for
// clips that were interrupted by a restart/shutdown (clip_state "failed" with
// clip_error restart/shutdown/stale_pending), not for real cut failures. The
// card and the detail must say 「短片生成中断」 for those and keep
// 「短片生成失败」 for a real failure.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import {
  CLIP_INTERRUPTED_ERRORS,
  clipInterrupted,
  clipFailedWord,
  clipErrorText,
  clipLabel,
  clipStateText,
} from "../../internal/web/dist/assets/js/eventclip.js";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "internal", "web", "dist");
const events = readFileSync(join(ROOT, "assets", "js", "views", "events.js"), "utf8");

test("restart/shutdown/stale_pending are interruptions, not failures", () => {
  for (const err of ["restart", "shutdown", "stale_pending"]) {
    const e = { clip_state: "failed", clip_error: err };
    assert.equal(clipInterrupted(e), true, err);
    assert.equal(clipFailedWord(e), "短片生成中断");
    assert.equal(clipLabel(e), "短片生成中断，可重试");
    assert.equal(clipStateText(e), "生成中断");
  }
});

test("real failures keep 短片生成失败", () => {
  for (const err of ["cut_failed", "mux", "no_frames", "queue_full", "no_anchor", "no_source", "publish_lookup_failed", "", undefined]) {
    const e = { clip_state: "failed", clip_error: err };
    assert.equal(clipInterrupted(e), false, String(err));
    assert.equal(clipFailedWord(e), "短片生成失败");
    assert.equal(clipLabel(e), "短片生成失败，可重试");
    assert.equal(clipStateText(e), "生成失败");
  }
});

test("interruption reasons only matter in the failed state", () => {
  assert.equal(clipInterrupted({ clip_state: "ready", clip_error: "restart" }), false);
  assert.equal(clipInterrupted({ clip_state: "pending", clip_error: "restart" }), false);
  assert.equal(clipInterrupted({ clip_state: "unavailable", clip_error: "restart" }), false);
  assert.equal(clipInterrupted(null), false);
  assert.equal(clipInterrupted(undefined), false);
});

test("other clip states keep their words", () => {
  assert.equal(clipLabel({ clip_state: "ready" }), "短片可播放");
  assert.equal(clipLabel({ clip_state: "partial" }), "短片可播放（节选）");
  assert.equal(clipLabel({ clip_state: "pending" }), "短片生成中");
  assert.equal(clipLabel({ clip_state: "unavailable" }), "无可用原始素材，无法生成短片");
  assert.equal(clipLabel({ clip_state: "blocked" }), "未开启录像，未生成短片");
  assert.equal(clipLabel({ clip_state: "missing" }), "短片文件缺失");
  assert.equal(clipLabel({}), "暂无短片");
  assert.equal(clipStateText({ clip_state: "ready" }), "可播放");
  assert.equal(clipStateText({ clip_state: "partial" }), "可播放（节选）");
  assert.equal(clipStateText({ clip_state: "pending" }), "正在生成");
  assert.equal(clipStateText({}), "未生成短片");
});

test("clip error labels cover the new reason codes", () => {
  assert.equal(clipErrorText({ clip_error: "shutdown" }), "服务关机导致生成中断");
  assert.equal(clipErrorText({ clip_error: "restart" }), "服务重启导致生成中断");
  assert.equal(clipErrorText({ clip_error: "stale_pending" }), "生成任务长时间未完成");
  assert.equal(clipErrorText({ clip_error: "publish_lookup_failed" }), "保存短片前读取事件失败");
  assert.equal(clipErrorText({ clip_error: "something_new" }), "something_new");
  assert.equal(clipErrorText({ clip_error: "" }), "");
  assert.equal(clipErrorText({}), "");
  // No interruption reason is left showing its raw code.
  for (const err of CLIP_INTERRUPTED_ERRORS) assert.notEqual(clipErrorText({ clip_error: err }), err);
});

test("events.js wires the interrupted word into the card and the hint", () => {
  assert.match(events, /import\s*\{[^}]*clipFailedWord[^}]*\}\s*from\s*"\.\.\/eventclip\.js"/);
  assert.match(events, /else if \(st === "failed"\) \{ clip = clipFailedWord\(e\); clipCls = "warn"; \}/);
  assert.match(events, /<div class="hint">\$\{esc\(clipFailedWord\(e\)\)\}/);
  // The unconditional 「短片生成失败」 wording must not come back.
  assert.doesNotMatch(events, /短片生成失败/);
});
