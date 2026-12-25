// timeline.js — canvas timeline: day coverage spans, recorded segments, open
// (still writing) tail, event markers, drag-select, wheel/pinch zoom, hover
// tooltip, smooth touch scrubbing. All times are epoch milliseconds. Colors
// come from themePalette() so the canvas follows the current light/dark theme.

import { fmtHM, fmtHMS, fmtDur, labelOf, colorOf, themePalette, clamp } from "./util.js";

const STEPS = [60e3, 300e3, 900e3, 1800e3, 3600e3, 7200e3, 6 * 3600e3];

export class Timeline {
  constructor(canvas, opts = {}) {
    this.canvas = canvas;
    this.ctx = canvas.getContext("2d");
    this.onSeek = opts.onSeek || (() => {});
    this.onSelect = opts.onSelect || (() => {});
    this.onHover = opts.onHover || (() => {});
    this.onZoom = opts.onZoom || (() => {});

    this.day = { from: 0, to: 0 };     // full extent (one day)
    this.view = { from: 0, to: 0 };    // zoom window
    this.segments = [];
    this.spans = [];                   // day coverage summary from /api/timeline
    this.open = null;                  // {open,start_ms,...} open segment hint
    this.events = [];
    this.queryFailed = false;          // index query failed: gaps are unknown, not empty
    this.cursor = 0;                   // playhead
    this.hover = null;
    this.drag = null;                  // {x0, x1, moved, pointerType}
    this.tip = null;
    this._raf = 0;

    this._onTheme = () => this.draw();
    window.addEventListener("kanjia:themechange", this._onTheme);
    document.addEventListener("kanjia:theme", this._onTheme);

    this.bind();
    this.resize();
  }

  setDay(from, to) {
    this.day = { from, to };
    this.view = { from, to };
    this.draw();
  }

  setView(from, to) {
    const minSpan = 60e3;
    if (to - from < minSpan) to = from + minSpan;
    this.view = { from: clamp(from, this.day.from, this.day.to), to: clamp(to, this.day.from, this.day.to) };
    this.draw();
  }

  // setZoomSpan centers a zoom window of `spanMs` (e.g. 24h/6h/1h/15m) around
  // `centerMs` (defaulting to current cursor or midpoint) clamped to the day.
  setZoomSpan(spanMs, centerMs) {
    const full = Math.max(60e3, this.day.to - this.day.from);
    const nextSpan = clamp(Number(spanMs) || full, 60e3, full);
    if (nextSpan >= full) {
      this.view = { from: this.day.from, to: this.day.to };
    } else {
      const anchor = Number.isFinite(centerMs) ? centerMs : (this.cursor || (this.day.from + full / 2));
      let from = anchor - nextSpan / 2;
      let to = from + nextSpan;
      if (from < this.day.from) { from = this.day.from; to = from + nextSpan; }
      if (to > this.day.to) { to = this.day.to; from = to - nextSpan; }
      this.view = { from, to };
    }
    this.onZoom(this.view.from, this.view.to);
    this.draw();
  }

  setData(segments, events, opts = {}) {
    this.segments = (segments || []).slice().sort((a, b) => a.start_ms - b.start_ms);
    this.events = events || [];
    this.queryFailed = !!opts.queryFailed;
    this.spans = (opts.spans || []).slice().sort((a, b) => a.start_ms - b.start_ms);
    this.open = opts.open || null;
    this.draw();
  }

  setSpans(spans, open) {
    this.spans = (spans || []).slice().sort((a, b) => a.start_ms - b.start_ms);
    if (open !== undefined) this.open = open;
    this.draw();
  }

  setCursor(ms) {
    this.cursor = ms;
    this.draw();
  }

  scheduleDraw() {
    if (this._raf) return;
    this._raf = requestAnimationFrame(() => {
      this._raf = 0;
      this.draw();
    });
  }

  bind() {
    const c = this.canvas;
    c.addEventListener("pointerdown", (e) => {
      if (e.pointerType === "mouse" && e.button !== 0) return;
      try { c.setPointerCapture(e.pointerId); } catch {}
      const x = this.x(e);
      this.drag = { x0: x, x1: x, moved: false, pointerType: e.pointerType || "mouse" };
      if (e.pointerType === "touch") {
        const t = this.time(x);
        this.hover = t;
        this.showTip(e, t);
        this.scheduleDraw();
      }
    });
    c.addEventListener("pointermove", (e) => {
      const x = this.x(e);
      if (this.drag) {
        this.drag.x1 = x;
        if (Math.abs(this.drag.x1 - this.drag.x0) > 4) this.drag.moved = true;
        const t = this.time(x);
        this.hover = t;
        this.showTip(e, t);
        this.onHover(t);
        this.scheduleDraw();
        return;
      }
      const t = this.time(x);
      this.hover = t;
      this.showTip(e, t);
      this.onHover(t);
      this.scheduleDraw();
    });
    c.addEventListener("pointerup", (e) => {
      const x = this.x(e);
      const d = this.drag;
      this.drag = null;
      if (!d) return;
      if (d.pointerType === "touch") {
        this.hover = null;
        this.hideTip();
        this.onSeek(this.time(x));
      } else if (d.moved && Math.abs(x - d.x0) > 4) {
        const a = this.time(Math.min(d.x0, x));
        const b = this.time(Math.max(d.x0, x));
        this.onSelect(a, b);
      } else {
        this.onSeek(this.time(x));
      }
      this.draw();
    });
    c.addEventListener("pointercancel", () => {
      this.drag = null;
      this.hover = null;
      this.hideTip();
      this.draw();
    });
    c.addEventListener("pointerleave", () => {
      if (this.drag) return;
      this.hover = null;
      this.hideTip();
      this.draw();
    });
    c.addEventListener("wheel", (e) => {
      e.preventDefault();
      const t = this.time(this.x(e));
      const span = this.view.to - this.view.from;
      const factor = e.deltaY > 0 ? 1.5 : 1 / 1.5;
      const nextSpan = clamp(span * factor, 60e3, this.day.to - this.day.from);
      const ratio = (t - this.view.from) / span;
      let from = t - nextSpan * ratio;
      let to = from + nextSpan;
      if (from < this.day.from) { from = this.day.from; to = from + nextSpan; }
      if (to > this.day.to) { to = this.day.to; from = to - nextSpan; }
      this.view = { from, to };
      this.onZoom(from, to);
      this.draw();
    }, { passive: false });
    c.addEventListener("dblclick", () => {
      this.view = { ...this.day };
      this.onZoom(this.view.from, this.view.to);
      this.draw();
    });
    this.ro = new ResizeObserver(() => this.resize());
    this.ro.observe(c);
  }

  resize() {
    const dpr = Math.min(2, window.devicePixelRatio || 1);
    const w = this.canvas.clientWidth || 800;
    const h = this.canvas.clientHeight || 64;
    this.canvas.width = Math.round(w * dpr);
    this.canvas.height = Math.round(h * dpr);
    this.ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    this.w = w;
    this.h = h;
    this.draw();
  }

  x(e) {
    const r = this.canvas.getBoundingClientRect();
    return clamp(e.clientX - r.left, 0, this.w);
  }

  time(x) {
    const span = this.view.to - this.view.from;
    return this.view.from + (x / Math.max(1, this.w)) * span;
  }

  xOf(t) {
    const span = this.view.to - this.view.from || 1;
    return ((t - this.view.from) / span) * this.w;
  }

  draw() {
    const c = this.ctx;
    if (!c) return;
    const { w, h } = this;
    const P = themePalette();
    c.clearRect(0, 0, w, h);

    // track background
    c.fillStyle = P.track;
    c.fillRect(0, 18, w, h - 22);

    // day coverage spans (from /api/timeline): draw subtly so a day with many
    // segments still reads as "recorded / not recorded / writing".
    const segY = 24, segH = h - 34;
    for (const s of this.spans) {
      const x0 = this.xOf(s.start_ms), x1 = this.xOf(s.end_ms);
      if (x1 < 0 || x0 > w) continue;
      c.fillStyle = P.span;
      c.fillRect(Math.max(0, x0), segY, Math.max(1, Math.min(w, x1) - Math.max(0, x0)), segH);
    }
    if (this.open && this.open.open) {
      const x0 = this.xOf(this.open.start_ms), x1 = w;
      if (x1 > 0 && x0 < w) {
        c.fillStyle = P.eventOnly;
        c.globalAlpha = 0.45;
        c.fillRect(Math.max(0, x0), segY, Math.max(1, Math.min(w, x1) - Math.max(0, x0)), segH);
        c.globalAlpha = 1;
      }
    }

    // ruler ticks
    const span = Math.max(1, this.view.to - this.view.from);
    const pxPerMs = w / span;
    let step = STEPS[STEPS.length - 1];
    for (const s of STEPS) if (s * pxPerMs >= 62) { step = s; break; }
    const first = Math.ceil(this.view.from / step) * step;
    c.font = "10px -apple-system,Segoe UI,sans-serif";
    c.textBaseline = "top";
    for (let t = first; t <= this.view.to; t += step) {
      const x = Math.round(this.xOf(t)) + 0.5;
      c.strokeStyle = P.chart ? P.chart.grid : P.tick;
      c.beginPath();
      c.moveTo(x, 14);
      c.lineTo(x, h - 4);
      c.stroke();
      c.fillStyle = P.chart ? P.chart.axis : P.label;
      const label = step >= 3600e3 ? fmtHM(t) : fmtHMS(t);
      c.fillText(label, Math.min(x + 3, Math.max(0, w - 42)), 1);
    }

    if (this.queryFailed) {
      c.fillStyle = P.failed;
      c.fillRect(0, segY, w, segH);
      c.fillStyle = P.failedText;
      c.font = "11px -apple-system,Segoe UI,sans-serif";
      c.fillText("索引查询失败：录像状态未知", 8, segY + 6);
    }
    // events without any saved recording: show the gap as "event only"
    for (const e of this.events) {
      const a = e.start_ms, b = Math.max(e.end_ms || 0, e.start_ms + 1000);
      const covered = this.segments.some((s) => s.start_ms < b && s.end_ms > a);
      if (covered) continue;
      const x0 = Math.max(0, this.xOf(a)), x1 = Math.min(w, this.xOf(b));
      if (x1 < 0 || x0 > w) continue;
      c.fillStyle = P.eventOnly;
      c.fillRect(x0, segY + segH - 4, Math.max(2, x1 - x0), 3);
    }
    for (const s of this.segments) {
      const x0 = this.xOf(s.start_ms), x1 = this.xOf(s.end_ms);
      if (x1 < 0 || x0 > w) continue;
      const left = Math.max(0, x0), right = Math.min(w, x1);
      c.fillStyle = P.segment;
      c.fillRect(left, segY, Math.max(1.5, right - left), segH);
    }

    // event markers
    for (const e of this.events) {
      const x = this.xOf(e.start_ms);
      if (x < -3 || x > w + 3) continue;
      c.fillStyle = colorOf(e.type);
      c.beginPath();
      c.arc(x, segY - 4, 2.6, 0, Math.PI * 2);
      c.fill();
    }

    // drag selection (mouse only; touch drag scrubs directly)
    if (this.drag && this.drag.moved && this.drag.pointerType !== "touch") {
      const a = Math.min(this.drag.x0, this.drag.x1), b = Math.max(this.drag.x0, this.drag.x1);
      c.fillStyle = P.sel;
      c.fillRect(a, 18, b - a, h - 22);
      c.strokeStyle = P.selEdge;
      c.strokeRect(a + 0.5, 18.5, b - a - 1, h - 23);
    }

    // playhead
    const mark = (this.drag && this.drag.pointerType === "touch" && this.hover) ? this.hover : this.cursor;
    if (mark) {
      const x = this.xOf(mark);
      if (x >= 0 && x <= w) {
        c.strokeStyle = P.playhead;
        c.lineWidth = 1.25;
        c.beginPath();
        c.moveTo(x + 0.5, 14);
        c.lineTo(x + 0.5, h - 2);
        c.stroke();
        c.fillStyle = P.playhead;
        c.beginPath();
        c.moveTo(x, 14);
        c.lineTo(x - 4, 9);
        c.lineTo(x + 4, 9);
        c.closePath();
        c.fill();
      }
    }

    // hover line
    if (this.hover && !this.drag) {
      const x = this.xOf(this.hover);
      c.strokeStyle = P.hover;
      c.lineWidth = 1;
      c.beginPath();
      c.moveTo(x + 0.5, 18);
      c.lineTo(x + 0.5, h - 4);
      c.stroke();
    }
  }

  showTip(e, t) {
    if (!this.tip) {
      this.tip = document.createElement("div");
      this.tip.className = "tl-tip";
      this.canvas.parentElement.appendChild(this.tip);
    }
    const seg = this.segments.find((s) => s.start_ms <= t && s.end_ms >= t);
    const near = this.events.filter((ev) => Math.abs(ev.start_ms - t) < (this.view.to - this.view.from) / 60).slice(0, 2);
    const evHere = this.events.some((ev) => ev.start_ms <= t && Math.max(ev.end_ms || 0, ev.start_ms + 1000) >= t);
    const lines = [`<b class="mono">${fmtHMS(t)}</b>`];
    if (this.queryFailed) lines.push("索引查询失败，录像状态未知");
    else if (seg) lines.push(`录像中 · 剩余 ${fmtDur(seg.end_ms - t)}`);
    else if (evHere) lines.push("有事件记录，但未保存录像");
    else if (this.open && this.open.open && t >= this.open.start_ms) lines.push("正在写入（尚未闭合）");
    else lines.push("未保存录像");
    for (const ev of near) {
      const dotCls = `tl-ev-dot tl-ev-${ev.type || "object"}`;
      lines.push(`<span class="${dotCls}">●</span> ${labelOf(ev.type)} ${fmtHM(ev.start_ms)}`);
    }
    this.tip.innerHTML = lines.join("<br>");
    const rect = this.canvas.getBoundingClientRect();
    const host = this.canvas.parentElement.getBoundingClientRect();
    const tw = 176;
    let left = e.clientX - host.left + 12;
    if (left + tw > host.width) left = Math.max(4, host.width - tw - 6);
    this.tip.style.left = Math.round(left) + "px";
    this.tip.style.top = Math.round(Math.max(0, e.clientY - rect.top - 58)) + "px";
    this.tip.style.width = tw + "px";
  }

  hideTip() {
    if (this.tip) { this.tip.remove(); this.tip = null; }
  }

  destroy() {
    if (this._raf) cancelAnimationFrame(this._raf);
    this.hideTip();
    if (this.ro) this.ro.disconnect();
    window.removeEventListener("kanjia:themechange", this._onTheme);
    document.removeEventListener("kanjia:theme", this._onTheme);
  }
}
