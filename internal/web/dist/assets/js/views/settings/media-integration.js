// views/settings/media-integration.js — Streaming & HLS (`stream`), Appearance (`look`),
// RTSP server (`rtsp`), Notifications & MQTT (`hook`), Shared boards & API keys (`share`),
// and Xiaomi account (`xiaomi`).

import { api, mediaURL } from "../../api.js";
import { S, lensName } from "../../store.js";
import { esc, fmtAgo, fmtDate } from "../../util.js";
import { toast, confirmDialog, modal, icon, copyText } from "../../ui.js";
import { getThemePref, setThemePref, currentResolvedTheme } from "../../theme.js";

// ---------------- 1. Appearance (`look` / `ui`) ----------------

export function renderLook(ctx) {
  const { body } = ctx;
  const pref = getThemePref();
  const resolved = currentResolvedTheme();
  body.innerHTML = `<div class="card">
    <div class="card-head"><h3>外观</h3><span class="sub right">立即生效，与右上角主题按钮同步</span></div>
    <div class="card-body">
      <div class="seg" id="lookTheme" role="group" aria-label="界面主题">
        <button data-pref="light" class="${pref === "light" ? "on" : ""}" aria-pressed="${pref === "light"}">浅色</button>
        <button data-pref="dark" class="${pref === "dark" ? "on" : ""}" aria-pressed="${pref === "dark"}">深色</button>
        <button data-pref="system" class="${pref === "system" ? "on" : ""}" aria-pressed="${pref === "system"}">跟随系统</button>
      </div>
      <p class="faint fs-12 mt-3">当前显示：${resolved === "light" ? "浅色" : "深色"}${pref === "system" ? "（跟随系统）" : ""}</p>
    </div>
  </div>`;
  body.querySelectorAll("#lookTheme button").forEach((b) => b.addEventListener("click", () => {
    setThemePref(b.dataset.pref);
    renderLook(ctx);
  }));
}

// ---------------- 2. Streaming / HLS (`stream`) ----------------

export function renderStream(ctx) {
  const { body, state, save, num, saveBtn } = ctx;
  const cfg = state.cfg;
  const enc = (S.info && S.info.encoder) || {};
  const encNow = enc.vaapi ? `${enc.avc_codec || "h264_vaapi"}（GPU）` : `${enc.avc_codec || "libx264"}（CPU）`;

  body.innerHTML = `<div class="card">
    <div class="card-head"><h3>直播与回放码流</h3><span class="sub right">当前编码器：${esc(encNow)}</span></div>
    <div class="card-body">
      <div class="form-grid">
        <label class="field c6"><span>转码编码器</span>
          <select id="vEncoder">
            <option value="auto" ${(cfg.encoder || "auto") === "auto" ? "selected" : ""}>自动（有 VAAPI 就用 GPU）</option>
            <option value="vaapi" ${cfg.encoder === "vaapi" ? "selected" : ""}>VAAPI（GPU）</option>
            <option value="libx264" ${cfg.encoder === "libx264" ? "selected" : ""}>libx264（CPU）</option>
          </select>
          <span class="field-help">当前生效：<b id="vEncNow">${esc(encNow)}</b>${enc.error ? " · " + esc(enc.error) : ""}</span></label>
        <label class="field c6"><span>直播默认编码</span>
          <select id="vCodec">
            <option value="h264" ${cfg.live_codec === "h264" ? "selected" : ""}>H.264（浏览器通用，转码）</option>
            <option value="hevc" ${cfg.live_codec === "hevc" ? "selected" : ""}>HEVC 直通（省 CPU，Safari/新 Chrome）</option>
          </select>
          <span class="field-help">HEVC 直通零转码，但部分浏览器解不出。</span></label>
        <label class="field c6"><span>直播默认高度</span>
          <select id="vLiveH">${[480, 720, 1080].map((h) => `<option value="${h}" ${cfg.live_height === h ? "selected" : ""}>${h}p</option>`).join("")}</select></label>
        <label class="field c6"><span>回放默认高度</span>
          <select id="vPlayH">${[480, 720, 1080].map((h) => `<option value="${h}" ${cfg.playback_height === h ? "selected" : ""}>${h}p</option>`).join("")}</select>
          <span class="field-help">回放按需转码，每观众约 1 个核。</span></label>
      </div>
    </div>
  </div>

  <div class="card">
    <div class="card-head"><h3>HLS</h3><span class="sub right">兼容模式的切片参数</span></div>
    <div class="card-body">
      <div class="form-grid">
        <label class="field c4"><span>切片时长（秒）</span><input id="hSeg" type="number" min="1" max="10" value="${cfg.hls_segment_sec ?? 2}"></label>
        <label class="field c4"><span>播放列表长度</span><input id="hList" type="number" min="2" max="30" value="${cfg.hls_list_size ?? 6}"></label>
        <label class="field c4"><span>空闲关闭（秒）</span><input id="hIdle" type="number" min="5" max="600" value="${cfg.hls_idle_sec ?? 30}">
          <span class="field-help">没人拉播放列表超过该时间就停掉 ffmpeg。</span></label>
      </div>
    </div>
    <div class="card-foot">
      <span class="grow"></span>
      <button class="btn primary" id="vSave">${icon("check")}保存</button>
    </div>
  </div>`;

  saveBtn("#vSave", () => save({
    encoder: body.querySelector("#vEncoder").value,
    live_codec: body.querySelector("#vCodec").value,
    live_height: num("#vLiveH"),
    playback_height: num("#vPlayH"),
    hls_segment_sec: num("#hSeg"),
    hls_list_size: num("#hList"),
    hls_idle_sec: num("#hIdle"),
  }));
}

// ---------------- 3. RTSP (`rtsp`) ----------------

export function renderRTSP(ctx) {
  const { body, state, lenses, save, txt, chk, saveBtn } = ctx;
  const cfg = state.cfg;
  const host = location.hostname || "nas";
  const port = (cfg.rtsp_addr || ":8654").replace(":", "");

  body.innerHTML = `<div class="card">
    <div class="card-head"><h3>RTSP 取流</h3><span class="sub right">给 Frigate / HA / VLC 用</span></div>
    <div class="card-body">
      <div class="form-grid">
        <label class="field inline c6">
          <div><span>启用 RTSP 服务</span><p class="field-help">只支持 RTP-over-TCP（interleaved），单视频轨，无音频</p></div>
          <span class="sw"><input id="rOn" type="checkbox" ${cfg.rtsp_enabled ? "checked" : ""}></span>
        </label>
        <label class="field c6"><span>监听地址</span><input id="rAddr" value="${esc(cfg.rtsp_addr || ":8654")}"></label>
        <label class="field c6"><span>用户名（留空 = 不鉴权）</span><input id="rUser" value="${esc(cfg.rtsp_username || "")}"></label>
        <label class="field c6"><span>密码</span><input id="rPass" type="password" value="${esc(cfg.rtsp_password || "")}" autocomplete="new-password"></label>
      </div>
      <div class="table-wrap mt-3">
        <table class="tbl tight">
          <thead><tr><th>镜头</th><th>地址</th><th></th></tr></thead>
          <tbody>
            ${lenses().map(({ lens }) => {
              const url = `rtsp://${(cfg.rtsp_username || "") ? cfg.rtsp_username + ":••••@" : ""}${host}:${port}/lens/${lens.id}`;
              return `<tr>
                <td>${esc(lensName(lens.id))}</td>
                <td class="mono-block">${esc(url)}</td>
                <td><button type="button" class="btn sm ghost" data-rtsp-copy="${esc(url)}">复制</button></td>
              </tr>`;
            }).join("") || `<tr><td colspan="3" class="dim">还没有镜头</td></tr>`}
          </tbody>
        </table>
      </div>
    </div>
    <div class="card-foot">
      <span class="grow"></span>
      <button class="btn primary" id="rSave">${icon("check")}保存</button>
    </div>
  </div>`;

  body.querySelectorAll("[data-rtsp-copy]").forEach((b) => {
    b.onclick = () => copyText(b.dataset.rtspCopy).then(() => toast("地址已复制", "ok", 1600));
  });
  saveBtn("#rSave", () => save({
    rtsp_enabled: chk("#rOn"),
    rtsp_addr: txt("#rAddr"),
    rtsp_username: txt("#rUser"),
    rtsp_password: txt("#rPass"),
  }));
}

// ---------------- 4. Notifications & MQTT (`hook` / `notify`) ----------------

export function renderHook(ctx) {
  const { body, state, save, num, txt, chk, saveBtn } = ctx;
  const cfg = state.cfg;
  const TYPES = [["person", "有人"], ["vehicle", "车辆"], ["pet", "宠物"], ["motion", "移动"], ["object", "其它"]];
  const chosen = new Set(cfg.notify_types || []);

  body.innerHTML = `<div class="card">
    <div class="card-head"><h3>通知策略</h3><span class="sub right">对所有通道生效</span></div>
    <div class="card-body">
      <div class="form-grid">
        <label class="field inline c6">
          <div><span>启用事件通知</span><p class="field-help">控制 Webhook / MQTT / 邮件的事件推送</p></div>
          <span class="sw"><input id="nOn" type="checkbox" ${cfg.notify_enabled ? "checked" : ""}></span>
        </label>
        <label class="field c3"><span>最低分数</span><input id="nScore" type="number" min="0" max="0.99" step="0.01" value="${cfg.notify_min_score ?? 0}">
          <span class="field-help">0 = 不按分数过滤。</span></label>
        <label class="field c3"><span>同镜头冷却（秒）</span><input id="nCool" type="number" min="0" max="3600" value="${cfg.notify_cooldown_sec ?? 0}">
          <span class="field-help">0 = 不限制。</span></label>
        <label class="field c6"><span>静默开始</span><input id="nQStart" type="time" value="${esc(cfg.notify_quiet_start || "")}"></label>
        <label class="field c6"><span>静默结束</span><input id="nQEnd" type="time" value="${esc(cfg.notify_quiet_end || "")}">
          <span class="field-help">两项都填才生效，可跨零点（22:00 → 07:00）。</span></label>
        <div class="field c12">
          <span>推送的事件类型 <small class="dim">（全不选 = 全部）</small></span>
          <div class="chips" id="nTypes">
            ${TYPES.map(([v, label]) => `<button type="button" class="chip-btn ${chosen.has(v) ? "on" : ""}" data-t="${v}">${label}</button>`).join("")}
          </div>
        </div>
      </div>
    </div>
  </div>

  <div class="card">
    <div class="card-head"><h3>Webhook / MQTT / 邮件 / 手机推送</h3><span class="sub right">配置完可先测试再保存</span></div>
    <div class="card-body">
      <div class="section-title">Webhook</div>
      <div class="form-grid mt-2">
        <label class="field c6"><span>URL</span><input id="hUrl" value="${esc(cfg.webhook_url || "")}" placeholder="https://example.com/kanjia-hook"></label>
        <label class="field c6"><span>签名密钥（可选）</span><input id="hSecret" type="password" value="${esc(cfg.webhook_secret || "")}" placeholder="留空则不签名" autocomplete="new-password"></label>
      </div>
      <p class="field-help mt-1">事件触发时 POST JSON，带 <code>X-Kanjia-Signature: sha256=…</code>；失败重试 3 次（0/1/3 秒）。</p>

      <div class="section-title mt-3">MQTT</div>
      <div class="form-grid mt-2">
        <label class="field inline c6">
          <div><span>启用 MQTT</span><p class="field-help">自动向 Home Assistant 发布发现消息</p></div>
          <span class="sw"><input id="qOn" type="checkbox" ${cfg.mqtt_enabled ? "checked" : ""}></span>
        </label>
        <label class="field c6"><span>Broker</span><input id="qBroker" value="${esc(cfg.mqtt_broker || "")}" placeholder="tcp://127.0.0.1:1883"></label>
        <label class="field c4"><span>Topic 前缀</span><input id="qPrefix" value="${esc(cfg.mqtt_prefix || "kanjia")}"></label>
        <label class="field c4"><span>用户名</span><input id="qUser" value="${esc(cfg.mqtt_username || "")}"></label>
        <label class="field c4"><span>密码</span><input id="qPass" type="password" value="${esc(cfg.mqtt_password || "")}" autocomplete="new-password"></label>
      </div>

      <div class="section-title mt-3">邮件（可选）</div>
      <div class="form-grid mt-2">
        <label class="field inline c6">
          <div><span>事件时发邮件</span><p class="field-help">满足通知策略时发送邮件</p></div>
          <span class="sw"><input id="mOn" type="checkbox" ${cfg.mail_enabled ? "checked" : ""}></span>
        </label>
        <label class="field inline c6">
          <div><span>隐式 TLS（465）</span><p class="field-help">465 端口勾选，587 STARTTLS 不勾</p></div>
          <span class="sw"><input id="mTLS" type="checkbox" ${cfg.smtp_tls ? "checked" : ""}></span>
        </label>
        <label class="field c4"><span>SMTP 主机</span><input id="mHost" value="${esc(cfg.smtp_host || "")}" placeholder="smtp.qq.com"></label>
        <label class="field c2"><span>端口</span><input id="mPort" type="number" min="1" max="65535" value="${cfg.smtp_port || 587}"></label>
        <label class="field c3"><span>用户名</span><input id="mUser" value="${esc(cfg.smtp_user || "")}"></label>
        <label class="field c3"><span>密码</span><input id="mPass" type="password" value="${esc(cfg.smtp_pass || "")}" autocomplete="new-password"></label>
        <label class="field c6"><span>发件人</span><input id="mFrom" value="${esc(cfg.smtp_from || "")}"></label>
        <label class="field c6"><span>收件人（逗号分隔）</span><input id="mTo" value="${esc(cfg.smtp_to || "")}"></label>
      </div>

      <div class="section-title mt-3">手机推送（ntfy / Telegram）</div>
      <div class="form-grid mt-2">
        <label class="field c6"><span>ntfy 地址</span><input id="fNtfy" value="${esc(cfg.ntfy_url || "")}" placeholder="https://ntfy.sh/kanjia-xxxx"></label>
        <label class="field c6"><span>ntfy token（可选）</span><input id="fNtfyTok" type="password" value="${esc(cfg.ntfy_token || "")}" autocomplete="new-password"></label>
        <label class="field c6"><span>Telegram Bot Token</span><input id="fTgTok" type="password" value="${esc(cfg.telegram_token || "")}" placeholder="123456:ABC-DEF…" autocomplete="new-password"></label>
        <label class="field c6"><span>Telegram Chat ID</span><input id="fTgChat" value="${esc(cfg.telegram_chat_id || "")}" placeholder="-1001234567890"></label>
      </div>
      <p class="field-help mt-1">这两路只用于运行告警（相机离线、磁盘不足、录像中断），不受上面的类型/分数/静默时段限制。</p>
      <div class="msg mt-2" id="hTestMsg"></div>
    </div>
    <div class="card-foot">
      <div class="chips">
        <button type="button" class="btn sm ghost" id="hTestHook">测试 Webhook</button>
        <button type="button" class="btn sm ghost" id="hTestMqtt">测试 MQTT</button>
        <button type="button" class="btn sm ghost" id="hTestMail">测试邮件</button>
      </div>
      <span class="grow"></span>
      <button class="btn primary" id="hSave">${icon("check")}保存</button>
    </div>
  </div>`;

  const probe = async (target) => {
    const box = body.querySelector("#hTestMsg");
    box.textContent = "发送中…";
    try {
      await api("/api/notify/test", { method: "POST", body: { target } });
      box.textContent = target === "mqtt" ? "已发布到 <prefix>/camera/<id>/event"
        : target === "mail" ? "测试邮件已发出，检查收件箱（含垃圾箱）"
          : "Webhook 已收到（2xx）";
      toast("测试通知已发送", "ok");
    } catch (e) { box.textContent = "失败：" + e.message; toast(e.message, "err"); }
  };
  saveBtn("#hTestHook", () => probe("webhook"));
  saveBtn("#hTestMqtt", () => probe("mqtt"));
  saveBtn("#hTestMail", () => probe("mail"));
  body.querySelector("#nTypes").onclick = (e) => {
    const b = e.target.closest("button[data-t]");
    if (b) b.classList.toggle("on");
  };
  const selectedTypes = () => Array.from(body.querySelectorAll("#nTypes .chip-btn.on")).map((b) => b.dataset.t);
  saveBtn("#hSave", () => save({
    notify_enabled: chk("#nOn"),
    notify_min_score: num("#nScore"),
    notify_cooldown_sec: num("#nCool"),
    notify_quiet_start: txt("#nQStart"),
    notify_quiet_end: txt("#nQEnd"),
    notify_types: selectedTypes(),
    webhook_url: txt("#hUrl"),
    webhook_secret: txt("#hSecret"),
    ntfy_url: txt("#fNtfy"),
    ntfy_token: txt("#fNtfyTok"),
    telegram_token: txt("#fTgTok"),
    telegram_chat_id: txt("#fTgChat"),
    mqtt_enabled: chk("#qOn"),
    mqtt_broker: txt("#qBroker"),
    mqtt_prefix: txt("#qPrefix"),
    mqtt_username: txt("#qUser"),
    mqtt_password: txt("#qPass"),
    mail_enabled: chk("#mOn"),
    smtp_tls: chk("#mTLS"),
    smtp_host: txt("#mHost"),
    smtp_port: num("#mPort"),
    smtp_user: txt("#mUser"),
    smtp_pass: txt("#mPass"),
    smtp_from: txt("#mFrom"),
    smtp_to: txt("#mTo"),
  }));
}

// ---------------- 5. Share boards & API keys (`share`) ----------------

export async function renderShare(ctx) {
  const { body, lenses, txt, num, chk } = ctx;
  body.innerHTML = `<div class="spin-row"><div class="spinner"></div>加载中…</div>`;
  let boards = [], keys = [];
  try {
    const [b, k] = await Promise.all([api("/api/boards"), api("/api/apikeys")]);
    boards = b.boards || [];
    keys = k.keys || [];
  } catch (e) {
    body.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
    return;
  }

  const lensCells = lenses().map(({ lens }) =>
    `<label class="chk"><input type="checkbox" value="${esc(lens.id)}" data-bd-lens><span>${esc(lens.name || lensName(lens.id))}</span></label>`).join("")
    || `<p class="field-help">还没有镜头。</p>`;

  const stateOf = (b) => {
    if (!b.enabled) return `<span class="badge">已停用</span>`;
    if (b.expires_ms && b.expires_ms < Date.now()) return `<span class="badge err">已过期</span>`;
    return `<span class="badge ok">可用</span>`;
  };
  const boardRows = boards.map((b) => `<tr>
    <td>${esc(b.name)}<div class="ev-sub">${b.lenses.length} 路 · ${b.layout === "wall" ? "四宫格" : b.layout === "carousel" ? "轮播" : "宫格"}${b.show_events ? " · 事件条" : ""}</div></td>
    <td>${stateOf(b)}</td>
    <td class="num">${b.expires_ms ? fmtDate(b.expires_ms) : "永久"}</td>
    <td class="num">${b.last_seen_ms ? fmtAgo(b.last_seen_ms) : "—"}</td>
    <td><div class="chips">
      <button class="btn sm ghost" data-bd-rot="${esc(b.id)}">换链接</button>
      <button class="btn sm ghost" data-bd-toggle="${esc(b.id)}" data-on="${b.enabled ? "1" : ""}">${b.enabled ? "停用" : "启用"}</button>
      <button class="btn sm ghost danger" data-bd-del="${esc(b.id)}">删除</button>
    </div></td></tr>`).join("")
    || `<tr><td colspan="5"><div class="empty">${icon("live")}<b>还没有共享看板</b>创建一个只读看板，把链接发给家人或大屏。</div></td></tr>`;

  const keyRows = keys.map((k) => `<tr>
    <td>${esc(k.name)}<div class="ev-sub">${esc(k.prefix)}… · ${(k.scopes || []).join(" / ") || "read"}</div></td>
    <td class="num">${fmtDate(k.created_at)}</td>
    <td class="num">${k.last_used_ms ? fmtAgo(k.last_used_ms) : "从未使用"}</td>
    <td><button class="btn sm ghost danger" data-key-del="${esc(k.id)}">吊销</button></td></tr>`).join("")
    || `<tr><td colspan="4"><div class="empty">${icon("export")}<b>还没有 API 密钥</b>给脚本或 Home Assistant 一个只读令牌。</div></td></tr>`;

  body.innerHTML = `
    <div class="card">
      <div class="card-head"><h3>共享看板</h3><span class="sub right">免登录只读链接，链接本身即凭证</span></div>
      <div class="card-body">
        <div class="form-grid">
          <label class="field c4"><span>名称</span><input id="bdName" placeholder="客厅大屏"></label>
          <label class="field c4"><span>布局</span><select id="bdLayout"><option value="grid">宫格（自适应）</option><option value="wall">四宫格（固定 2×2）</option><option value="carousel">轮播</option></select></label>
          <label class="field c4"><span>有效期（天）</span><input id="bdDays" type="number" min="0" max="3650" value="7" placeholder="0 = 永久"></label>
          <div class="field c6"><span>包含镜头</span><div class="chk-grid">${lensCells}</div></div>
          <label class="field inline c6"><div><span>显示事件条</span><p class="field-help">最近事件滚动显示；关掉只剩画面</p></div><span class="sw"><input id="bdEvents" type="checkbox" checked></span></label>
        </div>
      </div>
      <div class="card-foot">
        <span class="grow"></span>
        <button class="btn primary" id="bdAdd">${icon("plus")}创建看板</button>
      </div>
    </div>

    <div class="card flush">
      <div class="table-wrap"><table class="tbl">
        <thead><tr><th>看板</th><th>状态</th><th class="num">到期</th><th class="num">最近访问</th><th>操作</th></tr></thead>
        <tbody>${boardRows}</tbody>
      </table></div>
    </div>

    <div class="card">
      <div class="card-head"><h3>API 密钥</h3><span class="sub right">明文只显示一次，服务端只存哈希</span></div>
      <div class="card-body">
        <div class="form-grid">
          <label class="field c6"><span>名称</span><input id="akName" placeholder="home-assistant"></label>
          <label class="field c6"><span>权限</span><select id="akScope"><option value="read">只读</option><option value="write">读写</option></select></label>
        </div>
        <p class="field-help mt-2">用法：<code>curl -H "X-API-Key: kj_…" http://HOST:8600/api/events</code></p>
      </div>
      <div class="card-foot">
        <span class="grow"></span>
        <button class="btn primary" id="akAdd">${icon("plus")}生成密钥</button>
      </div>
    </div>

    <div class="card flush">
      <div class="table-wrap"><table class="tbl">
        <thead><tr><th>密钥</th><th class="num">创建</th><th class="num">最近使用</th><th>操作</th></tr></thead>
        <tbody>${keyRows}</tbody>
      </table></div>
    </div>`;

  const showLink = (title, url) => {
    const m = modal({
      title,
      html: `<p class="field-help">这个链接只显示这一次。任何拿到它的人都能只看画面，不能操作设备。</p>
        <div class="chips mt-3"><input id="lnkVal" class="grow" readonly value="${esc(url)}">
        <button class="btn ghost" id="lnkCopy">${icon("check")}复制</button></div>`,
      footer: `<button class="btn" id="lnkClose">关闭</button>`,
    });
    m.foot.querySelector("#lnkClose").onclick = m.close;
    m.body.querySelector("#lnkCopy").onclick = async () => {
      await copyText(url);
      toast("链接已复制", "ok", 1600);
    };
  };

  body.querySelector("#bdAdd").onclick = async (e) => {
    const name = txt("#bdName");
    const picked = [...body.querySelectorAll("[data-bd-lens]:checked")].map((i) => i.value);
    if (!name) return toast("给看板起个名字", "err");
    if (!picked.length) return toast("至少选一路镜头", "err");
    e.currentTarget.disabled = true;
    try {
      const r = await api("/api/boards", {
        method: "POST",
        body: { name, layout: body.querySelector("#bdLayout").value, lenses: picked, show_events: chk("#bdEvents"), expire_days: num("#bdDays") || 0 },
      });
      showLink("看板已创建", r.url);
      renderShare(ctx);
    } catch (err) {
      toast(err.message, "err", 4000);
      e.currentTarget.disabled = false;
    }
  };

  body.querySelectorAll("[data-bd-rot]").forEach((btn) => {
    btn.onclick = async () => {
      if (!(await confirmDialog({ title: "换新链接？", text: "旧链接会立刻失效，已经打开的页面刷新后就不能再看了。", okText: "换链接" }))) return;
      try {
        const r = await api(`/api/boards/${encodeURIComponent(btn.dataset.bdRot)}/rotate`, { method: "POST" });
        showLink("新链接", r.url);
        renderShare(ctx);
      } catch (err) { toast(err.message, "err", 4000); }
    };
  });
  body.querySelectorAll("[data-bd-toggle]").forEach((btn) => {
    btn.onclick = async () => {
      try {
        await api(`/api/boards/${encodeURIComponent(btn.dataset.bdToggle)}`, { method: "PATCH", body: { enabled: !btn.dataset.on } });
        renderShare(ctx);
      } catch (err) { toast(err.message, "err", 4000); }
    };
  });
  body.querySelectorAll("[data-bd-del]").forEach((btn) => {
    btn.onclick = async () => {
      if (!(await confirmDialog({ title: "删除看板？", text: "链接立即失效，且不会保留访问记录。", okText: "删除", danger: true }))) return;
      try {
        await api(`/api/boards/${encodeURIComponent(btn.dataset.bdDel)}`, { method: "DELETE" });
        toast("已删除", "ok");
        renderShare(ctx);
      } catch (err) { toast(err.message, "err", 4000); }
    };
  });

  body.querySelector("#akAdd").onclick = async (e) => {
    const name = txt("#akName");
    if (!name) return toast("给密钥起个名字", "err");
    e.currentTarget.disabled = true;
    try {
      const r = await api("/api/apikeys", { method: "POST", body: { name, scopes: [body.querySelector("#akScope").value] } });
      const m = modal({
        title: "密钥已生成",
        html: `<p class="field-help">只显示这一次。丢了就吊销重发。</p>
          <div class="chips mt-3"><input class="grow" readonly value="${esc(r.token)}"><button class="btn ghost" id="akCopy">${icon("check")}复制</button></div>`,
        footer: `<button class="btn" id="akClose">关闭</button>`,
      });
      m.foot.querySelector("#akClose").onclick = m.close;
      m.body.querySelector("#akCopy").onclick = async () => { await copyText(r.token); toast("密钥已复制", "ok", 1600); };
      renderShare(ctx);
    } catch (err) {
      toast(err.message, "err", 4000);
      e.currentTarget.disabled = false;
    }
  };
  body.querySelectorAll("[data-key-del]").forEach((btn) => {
    btn.onclick = async () => {
      if (!(await confirmDialog({ title: "吊销密钥？", text: "使用它的脚本会立刻收到 401。", okText: "吊销", danger: true }))) return;
      try {
        await api(`/api/apikeys/${encodeURIComponent(btn.dataset.keyDel)}`, { method: "DELETE" });
        toast("已吊销", "ok");
        renderShare(ctx);
      } catch (err) { toast(err.message, "err", 4000); }
    };
  });
}

// ---------------- 6. Xiaomi account (`xiaomi`) ----------------

export function renderXiaomi(ctx) {
  const { body, state, txt, saveBtn } = ctx;
  const t = state.tok || {};
  const ok = t.has_refresh;
  const left = t.remaining_sec ? Math.round(t.remaining_sec / 3600) : 0;

  body.innerHTML = `<div class="card">
    <div class="card-head">
      <h3>小米账号</h3>
      <span class="sub right"><span class="badge ${ok ? "ok" : "warn"} dot">${ok ? "自动续期已就绪" : "缺少续期凭据"}</span></span>
    </div>
    <div class="card-body">
      <div class="kv">
        <dt>设备标识</dt><dd class="mono">${esc(t.device_id || "—")}</dd>
        <dt>Access Token</dt><dd>${t.has_token ? `有效 · 剩 ${left} 小时` : "未配置"}</dd>
        <dt>Refresh Token</dt><dd>${ok ? "已保存（每 12 小时自动刷新）" : "无"}</dd>
        <dt>PassToken</dt><dd>${t.has_pass_token ? "已保存（可自动重铸）" : "无"}</dd>
        <dt>上次刷新</dt><dd>${t.last_refresh_ms ? fmtAgo(t.last_refresh_ms) : "—"}</dd>
        ${t.last_error ? `<dt>最近错误</dt><dd class="err">${esc(t.last_error)}</dd>` : ""}
      </div>
      <div class="chips mt-3">
        <button class="btn sm primary" id="xQr">扫码登录</button>
        <button class="btn sm" id="xForce">${icon("refresh")}立即刷新</button>
        <button class="btn sm ghost" id="xPick">从账户添加摄像头</button>
      </div>
      <div class="form-grid mt-3">
        <label class="field c6"><span>方式一 · refresh_token</span><input id="xRefresh" placeholder="粘贴 refresh_token（217 字符）"></label>
        <label class="field c4"><span>方式二 · passToken</span><input id="xPass" placeholder="passToken"></label>
        <label class="field c2"><span>userId</span><input id="xUser" type="number" placeholder="314355753"></label>
      </div>
      <div class="chips mt-3">
        <button class="btn sm ghost" id="xSaveRefresh">保存 refresh_token</button>
        <button class="btn sm ghost" id="xSavePass">用 Cookie 铸造凭据</button>
      </div>
      <p class="field-help mt-2">扫码在浏览器里完成，凭据只落在本机数据库。passToken 可在 refresh 失效后自动重铸，无需再扫码。</p>
    </div>
  </div>`;

  saveBtn("#xQr", () => qrLogin(ctx));
  saveBtn("#xPick", () => { location.hash = "#/cameras?pick=1"; });
  saveBtn("#xForce", async (e) => {
    const btn = e.currentTarget;
    btn.disabled = true;
    try {
      await api("/api/system/xiaomi/refresh", { method: "POST" });
      toast("刷新成功，会话正在重建", "ok");
      state.tok = await api("/api/system/xiaomi").catch(() => state.tok);
      setTimeout(() => renderXiaomi(ctx), 1200);
    } catch (err) { toast(err.message, "err"); } finally { btn.disabled = false; }
  });
  saveBtn("#xSaveRefresh", async () => {
    const v = txt("#xRefresh");
    if (v.length < 40) { toast("refresh_token 太短", "warn"); return; }
    try {
      await api("/api/system/xiaomi", { method: "POST", body: { refresh_token: v } });
      toast("已保存，正在兑换", "ok");
      setTimeout(async () => {
        state.tok = await api("/api/system/xiaomi").catch(() => state.tok);
        renderXiaomi(ctx);
      }, 1500);
    } catch (e) { toast(e.message, "err"); }
  });
  saveBtn("#xSavePass", async () => {
    const pass = txt("#xPass");
    const uid = Number(body.querySelector("#xUser").value) || 0;
    if (pass.length < 40) { toast("passToken 太短", "warn"); return; }
    try {
      const r = await api("/api/system/xiaomi", { method: "POST", body: { pass_token: pass, user_id: uid } });
      toast(r.minted ? "已铸造凭据，会话正在重建" : "已保存", "ok");
    } catch (e) { toast(e.message, "err"); }
  });
}

async function qrLogin(ctx) {
  let timer = 0;
  const m = modal({
    title: "米家 App 扫码登录",
    html: `<div class="spin-row"><div class="spinner"></div>正在获取二维码…</div>`,
    onClose: () => { if (timer) clearInterval(timer); },
  });
  try {
    const st = await api("/api/system/xiaomi/login", { method: "POST" });
    if (st.state === "done") {
      m.body.innerHTML = `<div class="msg ok">当前凭据仍然有效，无需重新登录。</div>`;
      return;
    }
    const img = document.createElement("img");
    img.src = mediaURL("/api/system/xiaomi/login/qr") + "&r=" + Date.now();
    img.alt = "米家登录二维码";
    img.className = "qr-img";
    m.body.innerHTML = `<div class="center mb-2">打开米家 App → 我的 → 右上角扫一扫</div>`;
    m.body.appendChild(img);
    const hint = document.createElement("div");
    hint.className = "msg mt-2";
    hint.textContent = "等待扫码…";
    m.body.appendChild(hint);
    timer = setInterval(async () => {
      try {
        const s = await api("/api/system/xiaomi/login");
        if (s.state === "done") {
          clearInterval(timer);
          m.close();
          toast("登录成功，凭据已更新", "ok");
          ctx.state.tok = await api("/api/system/xiaomi").catch(() => ctx.state.tok);
          renderXiaomi(ctx);
        } else if (s.state === "failed" || s.state === "expired") {
          clearInterval(timer);
          hint.textContent = s.error ? "失败：" + s.error : "二维码已过期，请重试";
          hint.className = "msg err mt-2";
        } else if (s.state === "scanned") {
          hint.textContent = "已扫码，请在手机上确认";
        }
      } catch {}
    }, 2500);
  } catch (e) {
    m.body.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
  }
}
