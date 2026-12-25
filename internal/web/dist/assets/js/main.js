// main.js — boot, auth gate, routing table, account popover, mobile sheet, light polling.

import { api, setToken, setUnauthorizedHandler, setPressureHandler, token } from "./api.js";
import { pool } from "./streams.js";
import { S, loadCameras, loadInfo, emit } from "./store.js";
import { route, startRouter } from "./router.js";
import { toast, drawer, popover, icon, esc } from "./ui.js";
import { clearEventCtx } from "./evctx.js";
import * as overview from "./views/overview.js";
import * as live from "./views/live.js";
import * as playback from "./views/playback.js";
import * as events from "./views/events.js";
import * as sync from "./views/sync.js";
import * as cameras from "./views/cameras.js";
import * as settings from "./views/settings.js";
import * as ops from "./views/ops.js";
import { initTheme, toggleTheme, currentResolvedTheme } from "./theme.js";

const $ = (id) => document.getElementById(id);

function showLogin(message) {
  $("boot").classList.add("hide");
  $("app").classList.add("hide");
  $("login").classList.remove("hide");
  $("pwForm").classList.add("hide");
  $("loginForm").classList.remove("hide");
  if (message) $("loginMsg").textContent = message;
  setTimeout(() => $("loginPass")?.focus(), 60);
}

function showApp() {
  $("boot").classList.add("hide");
  $("login").classList.add("hide");
  $("app").classList.remove("hide");
}

// A brand-new account must set its own password before anything else works.
function showPasswordChange() {
  $("boot").classList.add("hide");
  $("app").classList.add("hide");
  $("login").classList.remove("hide");
  $("loginForm").classList.add("hide");
  $("pwForm").classList.remove("hide");
  $("pwMsg").textContent = "";
  setTimeout(() => $("pwOld")?.focus(), 60);
}

// Password visibility toggles on login & forced password-change forms.
document.querySelectorAll("[data-pw-toggle]").forEach((btn) => {
  btn.addEventListener("click", () => {
    const input = $(btn.dataset.pwToggle);
    if (!input) return;
    const showing = input.type === "text";
    input.type = showing ? "password" : "text";
    btn.setAttribute("aria-pressed", showing ? "false" : "true");
    btn.setAttribute("aria-label", showing ? "显示密码" : "隐藏密码");
    const use = btn.querySelector("use");
    if (use) use.setAttribute("href", showing ? "#i-eye" : "#i-eye-off");
  });
});

$("pwForm").addEventListener("submit", async (ev) => {
  ev.preventDefault();
  const oldPw = $("pwOld").value;
  const pw = $("pwNew").value;
  if (pw.length < 8) { $("pwMsg").textContent = "新密码至少 8 位"; return; }
  if (pw !== $("pwNew2").value) { $("pwMsg").textContent = "两次输入的新密码不一致"; return; }
  try {
    await api("/api/auth/password", { method: "POST", body: { old: oldPw, new: pw } });
    $("pwForm").classList.add("hide");
    $("loginForm").classList.remove("hide");
    $("pwOld").value = ""; $("pwNew").value = ""; $("pwNew2").value = "";
    toast("密码已修改", "ok", 3000);
    await boot();
  } catch (e) {
    $("pwMsg").textContent = e.message || "修改失败";
  }
});

let pollTimer = 0;
let pollVisBound = false;
function startPolling() {
  stopPolling();
  const tick = async () => {
    if (document.hidden) return;
    const dot = $("netChip");
    try {
      await loadInfo();
      emit();
      if (dot) {
        dot.className = "net-dot live";
        dot.title = "服务已连接";
        dot.setAttribute("aria-label", "服务已连接");
      }
    } catch {
      if (dot) {
        dot.className = "net-dot bad";
        dot.title = "连接中断";
        dot.setAttribute("aria-label", "连接中断");
      }
    }
  };
  pollTimer = setInterval(tick, 5000);
  if (!pollVisBound) {
    pollVisBound = true;
    document.addEventListener("visibilitychange", () => { if (!document.hidden && pollTimer) tick(); });
  }
}

function stopPolling() {
  if (pollTimer) clearInterval(pollTimer);
  pollTimer = 0;
}

function roleLabel(role) {
  if (role === "admin") return "管理员";
  if (role === "viewer") return "只读成员";
  return role || "已登录";
}

function syncUserBadge() {
  const name = S.user || "admin";
  const who = $("who");
  if (who) who.textContent = name;
  const av = $("acctAvatar");
  if (av) av.textContent = (name.trim()[0] || "A").toUpperCase();
  const btn = $("acctBtn");
  if (btn) btn.title = `${name}（${roleLabel(S.role)}）`;
}

async function doLogout() {
  try { await api("/api/auth/logout", { method: "POST" }); } catch {}
  setToken("");
  clearEventCtx();
  stopPolling();
  pool.stopAll();
  location.hash = "";
  showLogin();
}

async function boot() {
  setUnauthorizedHandler(() => {
    stopPolling();
    clearEventCtx();
    pool.stopAll();
    showLogin("登录已失效，请重新登录");
  });
  // A page that is already gone from #/live keeps its streams for the grace
  // window; if its own requests start timing out, the connection budget is the
  // reason, so give it back at once instead of waiting for the deadline
  // (KJ-UI-R22-001).
  setPressureHandler(() => {
    if (document.body.dataset.view !== "/live" && pool.size) pool.stopAll();
  });

  if (!token()) return showLogin();

  try {
    const st = await api("/api/auth/status");
    if (!st.authenticated) return showLogin();
    if (S.user && S.user !== (st.username || "admin")) clearEventCtx();
    S.user = st.username || "admin";
    S.role = st.role || "";
    syncUserBadge();
    if (st.must_change_password) {
      return showPasswordChange();
    }
    showApp();
    await loadCameras().catch(() => {});
    await loadInfo().catch(() => {});
    startPolling();
    await startRouter();
    api("/api/version").then((v) => {
      const ver = v.version || "";
      const verEl = $("ver");
      if (verEl) verEl.textContent = ver;
      const brand = $("brandLink");
      if (brand && ver) brand.title = `kanjia ${ver}`;
    }).catch(() => {});
  } catch (e) {
    showLogin(e.message || "启动失败");
  }
}

$("loginForm").addEventListener("submit", async (ev) => {
  ev.preventDefault();
  const btn = $("loginBtn");
  const msg = $("loginMsg");
  btn.disabled = true;
  msg.className = "msg";
  msg.textContent = "正在登录…";
  try {
    const d = await api("/api/auth/login", {
      method: "POST",
      body: {
        username: $("loginUser").value.trim(),
        password: $("loginPass").value,
        code: ($("loginCode") ? $("loginCode").value.trim() : ""),
      },
    });
    setToken(d.token);
    $("loginPass").value = "";
    if ($("loginCode")) $("loginCode").value = "";
    $("loginCodeWrap").classList.add("hide");
    msg.textContent = "";
    await boot();
    if (location.hash) window.dispatchEvent(new HashChangeEvent("hashchange"));
  } catch (e) {
    if (e.code === "totp_required" || e.code === "totp_invalid") {
      $("loginCodeWrap").classList.remove("hide");
      $("loginCode").focus();
      msg.className = e.code === "totp_invalid" ? "msg err" : "msg";
      msg.textContent = e.code === "totp_invalid" ? "动态验证码不正确" : "请输入验证器里的 6 位验证码";
    } else {
      msg.className = "msg err";
      msg.textContent = e.status === 429 ? "尝试过于频繁，请稍后再试" : (e.message || "登录失败");
    }
  } finally {
    btn.disabled = false;
  }
});

// Account popover on topbar right (username + role, account & security, ops, about, logout).
const acctBtn = $("acctBtn");
if (acctBtn) {
  acctBtn.addEventListener("click", () => {
    const ver = ($("ver")?.textContent || "").trim();
    const html = `
      <div class="pop-head">
        <b>${esc(S.user || "admin")}</b>
        <span>${esc(roleLabel(S.role))}${ver ? ` · ${esc(ver)}` : ""}</span>
      </div>
      <a class="pop-item" href="#/settings?sec=acct" data-close>${icon("user", "sm")}<span>账号与安全</span></a>
      <a class="pop-item" href="#/settings?sec=ops" data-close>${icon("disk", "sm")}<span>系统运维与诊断</span></a>
      <a class="pop-item" href="#/settings?sec=about" data-close>${icon("warn", "sm")}<span>关于与版本</span></a>
      <div class="pop-sep"></div>
      <button class="pop-item danger" type="button" id="logoutBtn">${icon("logout", "sm")}<span>退出登录</span></button>
    `;
    const pop = popover(acctBtn, { html, align: "end", label: "账号菜单" });
    if (!pop) return;
    const out = pop.panel.querySelector("#logoutBtn");
    if (out) out.addEventListener("click", () => { pop.close(); doLogout(); });
  });
}

// Phones keep 5 entries on the bottom bar (概览/实时/回放/事件/更多).
// "更多" opens a bottom Sheet containing secondary routes, theme switch, and account/logout.
function openMore() {
  const btn = $("navMore");
  const dark = currentResolvedTheme() === "dark";
  const ver = ($("ver")?.textContent || "").trim();
  const html = `<div class="more-list">
    <a class="more-item" href="#/cameras" data-close>
      <span class="more-ic">${icon("cameras")}</span>
      <span class="more-item-body"><b>设备</b><span>摄像头、镜头与检测设置</span></span>
    </a>
    <a class="more-item" href="#/settings" data-close>
      <span class="more-ic">${icon("settings")}</span>
      <span class="more-item-body"><b>设置</b><span>录像、检测、共享与系统偏好</span></span>
    </a>
    <a class="more-item" href="#/settings?sec=ops" data-close>
      <span class="more-ic">${icon("disk")}</span>
      <span class="more-item-body"><b>系统运维与诊断</b><span>审计日志、媒体状态与磁盘健康</span></span>
    </a>
    <div class="more-sep"></div>
    <button class="more-item" type="button" data-more-theme>
      <span class="more-ic">${icon(dark ? "sun" : "moon")}</span>
      <span class="more-item-body"><b>外观主题</b><span>当前：${dark ? "深色" : "浅色"}，轻点切换</span></span>
    </button>
    <a class="more-item" href="#/settings?sec=acct" data-close>
      <span class="more-ic">${icon("user")}</span>
      <span class="more-item-body"><b>账号与安全</b><span>${esc(S.user || "admin")} · ${esc(roleLabel(S.role))}${ver ? ` · ${esc(ver)}` : ""}</span></span>
    </a>
    <button class="more-item danger" type="button" data-more-logout>
      <span class="more-ic">${icon("logout")}</span>
      <span class="more-item-body"><b>退出登录</b><span>结束当前浏览器会话</span></span>
    </button>
  </div>`;
  const sheet = drawer({
    title: "更多",
    html,
    width: 440,
    onClose: () => btn && btn.setAttribute("aria-expanded", "false"),
  });
  if (btn) btn.setAttribute("aria-expanded", "true");
  const themeRow = sheet.body.querySelector("[data-more-theme]");
  if (themeRow) {
    themeRow.addEventListener("click", () => {
      toggleTheme();
      sheet.close();
    });
  }
  const logoutRow = sheet.body.querySelector("[data-more-logout]");
  if (logoutRow) {
    logoutRow.addEventListener("click", () => {
      sheet.close();
      doLogout();
    });
  }
}

$("navMore").addEventListener("click", openMore);

route("/overview", overview.render);
route("/live", live.render);
route("/playback", playback.render);
route("/sync", sync.render);
route("/events", events.render);
route("/cameras", cameras.render);
route("/ops", ops.render);
// Compatibility bridge: until Settings integrates the "ops" section directly in
// Phase 3 (view-cameras-settings), visiting #/settings?sec=ops (including via
// the #/ops redirect) delegates cleanly to views/ops.js.
route("/settings", (pane, query, ctx) => {
  if (query && query.sec === "ops") {
    return ops.render(pane, query, ctx);
  }
  return settings.render(pane, query, ctx);
});

// Offline shell. Service workers only run in a secure context, so this is a
// no-op on plain http://<lan-ip>; the app keeps working exactly as before.
if ("serviceWorker" in navigator) {
  const tag = new URL(import.meta.url).searchParams.get("v") || "";
  const url = "/sw.js" + (tag ? "?v=" + encodeURIComponent(tag) : "");
  navigator.serviceWorker.register(url).catch(() => {});
}

function syncThemeButton() {
  const dark = currentResolvedTheme() === "dark";
  const use = document.getElementById("themeIcon");
  if (use) use.setAttribute("href", dark ? "#i-sun" : "#i-moon");
  const btn = $("themeBtn");
  if (btn) {
    btn.title = dark ? "切换到浅色主题" : "切换到深色主题";
    btn.setAttribute("aria-label", btn.title);
  }
}
initTheme();
syncThemeButton();
window.addEventListener("kanjia:themechange", syncThemeButton);
$("themeBtn").addEventListener("click", () => { toggleTheme(); });

boot();
