// views/ops.js — Compatibility wrapper delegating `#/ops` (and main.js's
// `sec === "ops"` bridge) into the integrated Settings Operations section
// (`views/settings.js` -> `views/settings/ops-maint.js`).

import * as settings from "./settings.js";

export function render(pane, query, ctx) {
  const merged = { ...(query || {}), sec: "ops" };
  return settings.render(pane, merged, ctx);
}
