// Run: node --test scripts/testing/theme_test.mjs
//
// Round 45 (KJ-R45): static guarantees around the light / dark theme.
//   - every palette variable used by canvas/timeline code exists in both themes
//   - timeline.js carries no hard-coded colours (must come from themePalette())
//   - index.html applies data-theme before the stylesheets load (no FOUC)
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const ROOT = join(dirname(fileURLToPath(import.meta.url)), "..", "..", "internal", "web", "dist");
const tokens = readFileSync(join(ROOT, "assets", "css", "tokens.css"), "utf8");
const timeline = readFileSync(join(ROOT, "assets", "js", "timeline.js"), "utf8");
const util = readFileSync(join(ROOT, "assets", "js", "util.js"), "utf8");
const index = readFileSync(join(ROOT, "index.html"), "utf8");

function block(css, selector) {
  const at = css.indexOf(selector + "{");
  assert.ok(at >= 0, `selector ${selector} missing`);
  let depth = 0, i = css.indexOf("{", at), start = i + 1;
  for (; i < css.length; i++) {
    if (css[i] === "{") depth++;
    else if (css[i] === "}") { depth--; if (depth === 0) break; }
  }
  return css.slice(start, i);
}

test("both themes define the canvas/timeline palette", () => {
  const dark = block(tokens, ":root");
  const light = block(tokens, ':root[data-theme="light"]');
  const vars = ["--tl-track", "--tl-tick", "--tl-label", "--tl-failed", "--tl-failed-text",
    "--tl-event-only", "--tl-segment", "--tl-sel", "--tl-sel-edge", "--tl-playhead", "--tl-hover", "--tl-span",
    "--media-matte", "--type-person", "--type-vehicle", "--type-pet", "--type-motion", "--type-object",
    "--bg", "--surface", "--surface-2", "--text", "--dim", "--line", "--accent", "--ok", "--warn", "--danger", "--info"];
  for (const v of vars) {
    assert.match(dark, new RegExp(v.replace(/[-]/g, "\\-") + "\\s*:"), `dark ${v} missing`);
    assert.match(light, new RegExp(v.replace(/[-]/g, "\\-") + "\\s*:"), `light ${v} missing`);
  }
  assert.notEqual(dark.match(/--media-matte:\s*([^;]+)/)[1], light.match(/--media-matte:\s*([^;]+)/)[1]);
});

test("timeline.js has no hard-coded colour literals", () => {
  const hex = timeline.match(/#[0-9a-fA-F]{3,8}\b/g) || [];
  assert.deepEqual(hex, [], `hard-coded colours in timeline.js: ${hex.join(", ")}`);
  assert.ok(timeline.includes("themePalette"), "timeline.js must read colours via themePalette()");
  assert.ok(timeline.includes("kanjia:theme"), "timeline.js must redraw on theme changes");
});

test("canvas palette helper resolves through CSS variables", () => {
  assert.ok(util.includes("function themePalette"), "util.js must export themePalette (as a function)");
  assert.ok(util.includes("cssVar("), "themePalette should read CSS custom properties");
  assert.ok(util.includes('"kanjia:theme"') || util.includes("'kanjia:theme'"), "theme change must invalidate the palette cache");
});

test("index.html applies the saved theme before stylesheets load", () => {
  const head = index.slice(0, index.indexOf("</head>"));
  const cssAt = head.indexOf("tokens.css");
  const bootAt = head.indexOf("kanjia_theme");
  assert.ok(bootAt >= 0, "pre-init theme script missing");
  assert.ok(cssAt >= 0 && bootAt < cssAt, "theme must be set before tokens.css is loaded");
  assert.ok(head.includes('data-theme'), "pre-init script must set data-theme on <html>");
  assert.ok(head.includes('name="theme-color"'), "theme-color meta missing");
});

test("theme helper contract: three preferences backed by one key", () => {
  const theme = readFileSync(join(ROOT, "assets", "js", "theme.js"), "utf8");
  for (const name of ["getThemePref", "setThemePref", "resolveTheme", "applyTheme", "toggleTheme", "initTheme"]) {
    assert.ok(theme.includes(`export function ${name}`), `theme.js must export ${name}`);
  }
  assert.ok(theme.includes('"kanjia_theme"'));
  for (const pref of ["light", "dark", "system"]) assert.ok(theme.includes(`"${pref}"`), `pref ${pref} missing`);
  assert.ok(theme.includes('data-theme-pref'), "resolved pref stored on the root");
  assert.ok(theme.includes("prefers-color-scheme") && theme.includes("matchMedia"), "system preference must follow the OS");
});
