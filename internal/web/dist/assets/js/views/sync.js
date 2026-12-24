// views/sync.js — compatibility deep link for the one playback workspace (Round 66).
//
// #/sync is no longer an entry of its own: the navigation has a single 回放 item.
// Old bookmarks and links still work — the hash is normalized in place to the
// canonical #/playback?...&mode=multi URL (day/time/lenses/layout preserved) and
// the same workspace renders, so there is never a second page or a second
// player tree. Router tab/title map /sync to 回放.

import { render as renderPlayback } from "./playback.js";

export function render(root, query = {}, opts = {}) {
  const qs = new URLSearchParams();
  const keep = ["day", "lens", "lenses", "t", "layout"];
  for (const k of keep) {
    const v = query[k];
    if (v !== undefined && v !== null && v !== "") qs.set(k, String(v));
  }
  qs.set("mode", "multi");
  const canonical = "#/playback?" + qs.toString();
  if (location.hash !== canonical) history.replaceState(null, "", canonical);
  return renderPlayback(root, { ...query, mode: "multi" }, opts);
}
