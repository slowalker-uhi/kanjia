// views/sync.js — multi-lens entry of the unified playback workspace (Round 50).
//
// #/sync is kept as a deep link: it opens the same workspace as #/playback in
// 多镜头 mode. All state (day/time/lenses/mode/layout/density) lives in the
// workspace view (views/playback.js + workspace.js); there is no separate
// multi-lens page any more, so switching 单镜头/多镜头 never leaves the view.

import { render as renderPlayback } from "./playback.js";

export function render(root, query = {}, opts = {}) {
  return renderPlayback(root, { ...query, mode: "multi" }, opts);
}
