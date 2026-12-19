// Run: node --test scripts/testing/player_test.mjs
//
// Round 48 (KJ-R48): DualVideo must never show an element that has no decoded
// frame — otherwise the stage paints an empty black box before the first frame
// and while a new segment loads. No DOM; a tiny fake video element stands in
// for <video>.
import test from "node:test";
import assert from "node:assert/strict";
import { DualVideo } from "../../internal/web/dist/assets/js/player.js";

class FakeVideo {
  constructor() {
    this.dataset = {};
    this.style = {};
    this.listeners = new Map();
    this.src = "";
    this.currentTime = 0;
    this.playbackRate = 1;
    this.muted = false;
    this.paused = true;
    this.videoWidth = 0;
    this.videoHeight = 0;
    this.readyState = 0;
    this.id = "";
  }
  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }
  emit(type) {
    for (const fn of this.listeners.get(type) || []) fn();
  }
  play() { this.paused = false; return Promise.resolve(); }
  pause() { this.paused = true; }
  load() { this.paused = true; }
  removeAttribute(name) { if (name === "src") this.src = ""; }
  getAttribute(name) { return name === "src" ? this.src : null; }
  hasFrame(w = 640, h = 480) {
    this.videoWidth = w;
    this.videoHeight = h;
    this.readyState = 4;
    this.emit("loadeddata");
  }
}

const visible = (v) => v.style.visibility === "visible";

test("both elements start hidden: no frame, no black box", () => {
  const a = new FakeVideo(), b = new FakeVideo();
  const d = new DualVideo(a, b);
  assert.equal(visible(a), false);
  assert.equal(visible(b), false);
  assert.equal(d.current, a);
});

test("preload alone never makes the idle element visible", () => {
  const a = new FakeVideo(), b = new FakeVideo();
  const d = new DualVideo(a, b);
  d.preload("/media/seg1", 1000);
  assert.equal(b.src, "/media/seg1");
  b.hasFrame();
  assert.equal(b.dataset.frame, "1");
  assert.equal(visible(b), false);
  assert.equal(visible(a), false);
});

test("the active element becomes visible only after loadeddata has a size", () => {
  const a = new FakeVideo(), b = new FakeVideo();
  const d = new DualVideo(a, b);
  d.play("/media/seg1", 0);
  assert.equal(d.current, b);
  assert.equal(visible(b), false);
  b.videoWidth = 640; b.videoHeight = 480;
  b.emit("loadeddata");
  assert.equal(visible(b), true);
  assert.equal(b.dataset.frame, "1");
  assert.equal(visible(a), false);
});

test("a swap hides the new element until its first frame arrives", () => {
  const a = new FakeVideo(), b = new FakeVideo();
  const d = new DualVideo(a, b);
  d.play("/media/seg1", 0);
  b.hasFrame();
  assert.equal(visible(b), true);
  d.play("/media/seg2", 0);
  assert.equal(d.current, a);
  assert.equal(visible(b), false);
  assert.equal(visible(a), false);
  a.hasFrame(1920, 1080);
  assert.equal(visible(a), true);
  assert.equal(visible(b), false);
});

test("stop() clears the frame flag and hides everything", () => {
  const a = new FakeVideo(), b = new FakeVideo();
  const d = new DualVideo(a, b);
  d.play("/media/seg1", 0);
  b.hasFrame();
  d.stop();
  assert.equal(visible(b), false);
  assert.equal(visible(a), false);
  assert.equal(b.dataset.frame, undefined);
  assert.equal(a.dataset.frame, undefined);
});

test("playing the same URL again reuses the current element without a new source", () => {
  const a = new FakeVideo(), b = new FakeVideo();
  const d = new DualVideo(a, b);
  d.play("/media/seg1", 0);
  b.hasFrame();
  assert.equal(d.current, b);
  d.play("/media/seg1", 2);
  assert.equal(d.current, b);
  assert.equal(b.currentTime, 2);
  assert.equal(a.src, "");
});

test("emptied clears the frame flag", () => {
  const a = new FakeVideo(), b = new FakeVideo();
  const d = new DualVideo(a, b);
  d.play("/media/seg1", 0);
  b.hasFrame();
  b.emit("emptied");
  assert.equal(visible(b), false);
  assert.equal(b.dataset.frame, undefined);
});
