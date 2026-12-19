// Run: node --test scripts/testing/workbench_test.mjs
//
// Round 48 (KJ-R48): shared playback-workbench density preference.
// No DOM; localStorage and matchMedia are stubbed before importing the module.
import test from "node:test";
import assert from "node:assert/strict";

const store = new Map();
let narrow = false;
globalThis.localStorage = {
  getItem: (k) => (store.has(k) ? store.get(k) : null),
  setItem: (k, v) => store.set(k, String(v)),
  removeItem: (k) => store.delete(k),
  clear: () => store.clear(),
};
globalThis.window = { matchMedia: () => ({ matches: narrow }) };

const wb = await import("../../internal/web/dist/assets/js/workbench.js");

function fakeSeg() {
  const buttons = wb.DENSITIES.map((d) => {
    const b = { dataset: { density: d }, attrs: {}, on: false, setAttribute(k, v) { b.attrs[k] = v; } };
    b.classList = { toggle(c, v) { if (c === "on") b.on = !!v; } };
    return b;
  });
  return { buttons, querySelectorAll: () => buttons, onclick: null };
}

test("default density follows the viewport width", () => {
  store.clear();
  narrow = false;
  assert.equal(wb.defaultDensity(), "screen");
  narrow = true;
  assert.equal(wb.defaultDensity(), "focus");
  narrow = false;
});

test("loadDensity returns the default when unset or invalid", () => {
  store.clear();
  assert.equal(wb.loadDensity(), "screen");
  store.set(wb.DENSITY_KEY, "bogus");
  assert.equal(wb.loadDensity(), "screen");
});

test("saveDensity persists valid values and ignores invalid ones", () => {
  store.clear();
  wb.saveDensity("timeline");
  assert.equal(wb.loadDensity(), "timeline");
  wb.saveDensity("nope");
  assert.equal(wb.loadDensity(), "timeline");
});

test("density labels are the three workbench modes", () => {
  assert.deepEqual(wb.DENSITIES, ["focus", "screen", "timeline"]);
  assert.equal(wb.DENSITY_LABEL.focus, "聚焦");
  assert.equal(wb.DENSITY_LABEL.screen, "同屏");
  assert.equal(wb.DENSITY_LABEL.timeline, "专注时间轴");
});

test("densitySegHTML marks the current density", () => {
  store.clear();
  wb.saveDensity("timeline");
  const html = wb.densitySegHTML();
  assert.match(html, /data-density="focus"/);
  assert.match(html, /data-density="screen"/);
  assert.match(html, /data-density="timeline" class="on" aria-pressed="true"/);
});

test("bindDensitySeg syncs state and reports changes", () => {
  store.clear();
  const el = fakeSeg();
  const seen = [];
  wb.bindDensitySeg(el, (v) => seen.push(v));
  assert.equal(el.buttons.find((b) => b.dataset.density === "screen").on, true);
  el.onclick({ target: { closest: () => el.buttons[2] } });
  assert.deepEqual(seen, ["timeline"]);
  assert.equal(store.get(wb.DENSITY_KEY), "timeline");
  assert.equal(el.buttons[2].on, true);
  assert.equal(el.buttons[1].on, false);
});
