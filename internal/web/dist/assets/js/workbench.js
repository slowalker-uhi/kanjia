// workbench.js — shared playback workbench preferences (Round 48).
//
// One density preference for #/playback and #/sync so the two pages read as a
// single workspace. Density only changes how much room the media takes; it
// never touches the lens/day state a deep link carries.

export const DENSITY_KEY = "kanjia_pb_density";
export const DENSITIES = ["focus", "screen", "timeline"];
export const DENSITY_LABEL = { focus: "聚焦", screen: "同屏", timeline: "专注时间轴" };
export const DENSITY_HINT = {
  focus: "聚焦：单路或主画面尽量大",
  screen: "同屏：多路画面收进首屏",
  timeline: "专注时间轴：媒体让位给时间轴和列表",
};

export function defaultDensity() {
  const narrow = typeof window !== "undefined" && window.matchMedia
    && window.matchMedia("(max-width: 900px)").matches;
  return narrow ? "focus" : "screen";
}

export function loadDensity() {
  try {
    const v = localStorage.getItem(DENSITY_KEY);
    if (DENSITIES.includes(v)) return v;
  } catch {}
  return defaultDensity();
}

export function saveDensity(v) {
  if (!DENSITIES.includes(v)) return;
  try { localStorage.setItem(DENSITY_KEY, v); } catch {}
}

export function densitySegHTML() {
  const cur = loadDensity();
  return DENSITIES.map((d) =>
    `<button data-density="${d}" class="${d === cur ? "on" : ""}" aria-pressed="${d === cur}" title="${DENSITY_HINT[d]}">${DENSITY_LABEL[d]}</button>`
  ).join("");
}

export function bindDensitySeg(el, onChange) {
  if (!el) return;
  const cur = loadDensity();
  const sync = (v) => {
    el.querySelectorAll("button[data-density]").forEach((x) => {
      const on = x.dataset.density === v;
      x.classList.toggle("on", on);
      x.setAttribute("aria-pressed", on ? "true" : "false");
    });
  };
  sync(cur);
  el.onclick = (e) => {
    const b = e.target.closest("button[data-density]");
    if (!b) return;
    const v = b.dataset.density;
    if (!DENSITIES.includes(v)) return;
    saveDensity(v);
    sync(v);
    if (onChange) onChange(v);
  };
}
