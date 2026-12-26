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

// Round 72 (KJ-R71-005): allow whitespace between the selector and `{`
// (`tokens.css` writes `:root {`, not `:root{`), and escape regex characters in
// selectors such as `:root[data-theme="light"]`.
function block(css, selector) {
  const esc = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const m = new RegExp(esc + "\\s*\\{").exec(css);
  assert.ok(m, `selector ${selector} missing`);
  let depth = 0, i = m.index + m[0].length - 1, start = i + 1;
  for (; i < css.length; i++) {
    if (css[i] === "{") depth++;
    else if (css[i] === "}") { depth--; if (depth === 0) break; }
  }
  return css.slice(start, i);
}

// ---- Round 72: WCAG AA contrast invariants on the token pairs the UI uses ----
// Same arithmetic as runs/r72/check_contrast.py: resolve var() aliases, composite
// translucent tokens over their base surface (HUD chips over a white frame =
// worst case), then apply the WCAG 2.1 relative-luminance formula.
function parseColor(v) {
  v = v.trim();
  if (v.startsWith("#")) {
    let h = v.slice(1);
    if (h.length === 3) h = h.split("").map((c) => c + c).join("");
    return [parseInt(h.slice(0, 2), 16), parseInt(h.slice(2, 4), 16), parseInt(h.slice(4, 6), 16), 1];
  }
  const m = /^rgba?\(([^)]+)\)$/.exec(v);
  assert.ok(m, `unsupported colour ${v}`);
  const p = m[1].split(",").map((x) => x.trim());
  return [+p[0], +p[1], +p[2], p.length > 3 ? +p[3] : 1];
}
function decls(blockText) {
  const out = {};
  for (const m of blockText.matchAll(/(--[A-Za-z0-9_-]+)\s*:\s*([^;]+);/g)) out[m[1]] = m[2].trim();
  return out;
}
function colorOf(theme, dark, name) {
  let cur = name;
  for (let i = 0; i < 8; i++) {
    const raw = theme[cur] ?? dark[cur];
    assert.ok(raw, `token ${cur} missing`);
    const m = /^var\(\s*(--[A-Za-z0-9_-]+)\s*\)$/.exec(raw.trim());
    if (!m) return parseColor(raw);
    cur = m[1];
  }
  throw new Error(`var() cycle at ${name}`);
}
function over(fg, bg) {
  return [fg[0] * fg[3] + bg[0] * (1 - fg[3]), fg[1] * fg[3] + bg[1] * (1 - fg[3]), fg[2] * fg[3] + bg[2] * (1 - fg[3]), 1];
}
function lum(c) {
  const f = (x) => { x /= 255; return x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4; };
  return 0.2126 * f(c[0]) + 0.7152 * f(c[1]) + 0.0722 * f(c[2]);
}
function contrastRatio(a, b) {
  const la = lum(a), lb = lum(b);
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
}
function pairRatio(theme, dark, fgTok, bgTok, baseTok) {
  let fg = colorOf(theme, dark, fgTok);
  let bg = colorOf(theme, dark, bgTok);
  if (bg[3] < 1) {
    const base = baseTok === "@white" ? [255, 255, 255, 1] : colorOf(theme, dark, baseTok);
    bg = over(bg, base);
  }
  if (fg[3] < 1) fg = over(fg, bg);
  return contrastRatio(fg, bg);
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

test("WCAG AA: button, badge and status-text tokens stay >= 4.5:1 in both themes", () => {
  const dark = decls(block(tokens, ":root"));
  const light = decls(block(tokens, ':root[data-theme="light"]'));
  const pairs = [
    // solid buttons (white ink) — Round 72 replaced --accent / --ok / --danger fills
    ["btn.primary", "--accent-ink", "--accent-solid", null],
    ["btn.primary:hover", "--accent-ink", "--accent-solid-hover", null],
    ["btn.ok", "--accent-ink", "--ok-solid", null],
    ["btn.ok:hover", "--accent-ink", "--ok-solid-hover", null],
    ["btn.danger.solid", "--danger-solid-ink", "--danger-solid", null],
    // ok badge on every surface tier (KJ-R70-006)
    ["badge.ok @surface", "--ok-ink", "--ok-bg", "--surface"],
    ["badge.ok @surface-2", "--ok-ink", "--ok-bg", "--surface-2"],
    ["badge.ok @surface-3", "--ok-ink", "--ok-bg", "--surface-3"],
    // faint helper text on elevated surfaces
    ["faint @surface-2", "--faint", "--surface-2", null],
    ["faint @surface-3", "--faint", "--surface-3", null],
    // status-band numbers use -ink tokens, not --ok / --info
    ["band ok number", "--ok-ink", "--surface", null],
    ["band info number", "--info-ink", "--surface", null],
    // HUD chips over the worst-case bright video frame
    ["hud ok chip @white", "--media-hud-fg", "--media-hud-ok", "@white"],
    ["hud warn chip @white", "--media-hud-fg", "--media-hud-warn", "@white"],
    ["hud info chip @white", "--media-hud-fg", "--media-hud-info", "@white"],
  ];
  for (const [label, fg, bg, base] of pairs) {
    for (const [themeName, theme] of [["dark", dark], ["light", light]]) {
      const r = pairRatio(theme, dark, fg, bg, base);
      assert.ok(r >= 4.5, `${themeName} ${label}: ${r.toFixed(2)} < 4.5`);
    }
  }
});
