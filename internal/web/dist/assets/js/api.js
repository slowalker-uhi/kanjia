// api.js — one fetch wrapper: bearer token, JSON, 401 handling, typed errors.

export class ApiError extends Error {
  constructor(message, status, code) {
    super(message);
    this.name = "ApiError";
    this.status = status || 0;
    this.code = code || "";
  }
}

let onUnauthorized = () => {};
export const setUnauthorizedHandler = (fn) => { onUnauthorized = fn; };

// PRESSURE_MS is when a request is slow enough that the page's own connection
// budget is suspect: one origin gets six HTTP/1.1 connections, and four live
// streams can take all of them (KJ-UI-R19-002). A request that is aborted by the
// timeout or crawls past this line is the signal to give the budget back.
const PRESSURE_MS = 4000;
let onPressure = null;
let pressureAt = 0;
// setPressureHandler connects the page's release hook; it is called at most once
// per 10 s so a burst of aborted requests cannot turn into a stop storm.
export const setPressureHandler = (fn) => { onPressure = fn; };
function pressure(ms, why) {
  if (!onPressure) return;
  const now = Date.now();
  if (now - pressureAt < 10000) return;
  pressureAt = now;
  try { onPressure({ ms, why }); } catch (_) {}
}

export const token = () => localStorage.getItem("kanjia_token") || "";
export const setToken = (t) => {
  if (t) localStorage.setItem("kanjia_token", t);
  else localStorage.removeItem("kanjia_token");
};

// mediaURL builds a same-origin URL for <img>/<video> tags, where no header can
// be sent: the session token rides in the query string instead.
export function mediaURL(path) {
  const t = token();
  return path + (path.includes("?") ? "&" : "?") + "t=" + encodeURIComponent(t);
}

export async function api(path, opts = {}) {
  const { method = "GET", body, signal, headers = {}, timeout = 30000 } = opts;
  const h = Object.assign({ Accept: "application/json" }, headers);
  const t = token();
  if (t) h.Authorization = "Bearer " + t;
  let payload;
  if (typeof FormData !== "undefined" && body instanceof FormData) {
    // Multipart: the browser must set Content-Type with the boundary itself.
    payload = body;
  } else if (body !== undefined && body !== null) {
    h["Content-Type"] = "application/json";
    payload = typeof body === "string" ? body : JSON.stringify(body);
  }

  const ctrl = new AbortController();
  const startedAt = Date.now();
  const timer = setTimeout(() => ctrl.abort(), timeout);
  if (signal) signal.addEventListener("abort", () => ctrl.abort(), { once: true });

  let res;
  try {
    res = await fetch(path, { method, headers: h, body: payload, signal: ctrl.signal, credentials: "same-origin" });
  } catch (e) {
    clearTimeout(timer);
    if (e.name === "AbortError") {
      pressure(Date.now() - startedAt, "aborted");
      throw new ApiError("请求已取消", 0, "aborted");
    }
    pressure(Date.now() - startedAt, "network");
    throw new ApiError("无法连接服务器", 0, "network");
  }
  clearTimeout(timer);
  if (Date.now() - startedAt > PRESSURE_MS) pressure(Date.now() - startedAt, "slow");

  const text = await res.text();
  let data = null;
  if (text) { try { data = JSON.parse(text); } catch { data = text; } }

  if (res.status === 401) {
    // The login endpoint answers 401 for "password ok, code needed" too. That
    // is not an expired session: nobody was signed in yet, and kicking the
    // caller back to the login screen would swallow the reason.
    const code = (data && data.code) || "";
    if (code === "totp_required" || code === "totp_invalid") {
      throw new ApiError((data && data.error) || "需要动态验证码", 401, code);
    }
    // No token was sent, so this is a login attempt and not a dead session:
    // answering "session expired" to somebody who just mistyped the password
    // is false, and it hides the reason the server gave.
    if (!t) {
      throw new ApiError("用户名或密码不正确", 401, code || "unauthorized");
    }
    // A request issued before a fresh login can land after it; only the token
    // that actually failed is allowed to clear the session.
    if (token() === t) {
      setToken("");
      onUnauthorized();
    }
    throw new ApiError("登录已失效", 401, "unauthorized");
  }
  if (!res.ok) {
    // Some handlers answer {"error":"<code>","message":"<human text>"} (the
    // face enrollment endpoints do); writeErr answers {"error":"<human text>"}.
    // Prefer the human message whenever one is present so the toast never
    // shows a bare machine code like "enroll_failed".
    const msg = (data && (data.message || data.error)) || `HTTP ${res.status}`;
    const err = new ApiError(msg, res.status, (data && data.code) || "");
    // Round 68 (KJ-R67-007): the server tags every response with X-Request-Id
    // so a failed request can be matched to its log line.
    err.requestId = res.headers.get("x-request-id") || "";
    throw err;
  }
  return data;
}

// download fetches a URL with the bearer token and saves it as a file.
export async function download(url, filename) {
  const t = token();
  const res = await fetch(url, { headers: t ? { Authorization: "Bearer " + t } : {} });
  if (!res.ok) throw new ApiError(`下载失败 HTTP ${res.status}`, res.status);
  const blob = await res.blob();
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 4000);
}

// downloadStream is download with a byte counter and a cancel path.
//
// The export endpoint streams a fragmented MP4 and does not send
// Content-Length (the length depends on how many segments have footage), so
// there is no honest percentage: onProgress reports bytes received and
// total === 0. Callers must show "已接收 N" rather than a fake progress bar.
// Aborting the signal stops the fetch, which makes the server's write fail and
// its export process exit — the temp work is per-request, so nothing leaks.
export async function downloadStream(url, filename, { onProgress, signal } = {}) {
  const t = token();
  const res = await fetch(url, {
    headers: t ? { Authorization: "Bearer " + t } : {},
    signal,
  });
  if (!res.ok) throw new ApiError(`导出失败 HTTP ${res.status}`, res.status);
  const total = Number(res.headers.get("Content-Length") || 0);
  const reader = res.body.getReader();
  const chunks = [];
  let got = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    chunks.push(value);
    got += value.byteLength;
    if (onProgress) onProgress(got, total);
  }
  const blob = new Blob(chunks, { type: "video/mp4" });
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 4000);
  return got;
}

// recordingGaps returns the recording interruptions of one lens inside
// [from, to] (CONTRACT-A2). The answer is
//   { ok, lens, from_ms, to_ms, playable: [{start_ms, end_ms}],
//     spans: [{start_ms, end_ms, gap_ms, kind, label, evidence, confidence,
//              detail, prev_playable_ms, next_playable_ms}] }
// Spans are sorted, clipped to [from, to] and never shorter than 30 s. A server
// that does not know the endpoint (404) or fails is reported as an ApiError so
// callers can degrade silently to the plain recording index.
export function recordingGaps(lens, from, to, opts = {}) {
  const q = new URLSearchParams();
  q.set("lens", String(lens));
  q.set("from", String(Math.max(0, Math.round(Number(from) || 0))));
  q.set("to", String(Math.max(0, Math.round(Number(to) || 0))));
  return api("/api/recordings/gaps?" + q.toString(), opts);
}

// lensStates returns the recorded state transitions of one lens (same
// contract): { ok, lens, states: [{lens, state, reason, at_ms, last_frame_ms,
// gen, evidence, mode, detail}] }, oldest first. A failed/unknown endpoint is
// left to the caller to ignore.
export function lensStates(lens, from, to, limit = 200, opts = {}) {
  const q = new URLSearchParams();
  q.set("lens", String(lens));
  q.set("from", String(Math.max(0, Math.round(Number(from) || 0))));
  q.set("to", String(Math.max(0, Math.round(Number(to) || 0))));
  const n = Math.round(Number(limit) || 0);
  q.set("limit", String(n > 0 ? Math.min(1000, n) : 200));
  return api("/api/diagnostics/lens-states?" + q.toString(), opts);
}

// Both helpers are also reachable as api.recordingGaps(...) / api.lensStates(...)
// so a view that only imports the default-style wrapper keeps one call shape.
api.recordingGaps = recordingGaps;
api.lensStates = lensStates;

// Round 66: recorded-day availability. GET /api/recordings/days answers which
// local days really have indexed recording segments (never event days, never
// empty days): { ok, timezone, days: [{day, segment_count, lens_count}],
//   has_more, next_before, scope }. lens/lenses narrow the count to the
// workspace's lenses; omitting both means every lens.
export function recordingDays(params = {}, opts = {}) {
  const q = new URLSearchParams();
  if (params.lens) q.set("lens", String(params.lens));
  if (params.lenses && params.lenses.length) q.set("lenses", params.lenses.join(","));
  if (params.from) q.set("from", String(Math.round(Number(params.from) || 0)));
  if (params.to) q.set("to", String(Math.round(Number(params.to) || 0)));
  if (params.limit) q.set("limit", String(Math.round(Number(params.limit) || 0)));
  if (params.before) q.set("before", String(params.before));
  return api("/api/recordings/days?" + q.toString(), opts);
}
api.recordingDays = recordingDays;
