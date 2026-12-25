// views/settings/account.js — Account & security (`acct` / `account`).
// Fixes:
// - P1: `POST /api/auth/password` now sends `{ old, new }` matching `handlers_auth.go`
//   instead of `{ old_password, new_password }`.
// - Wraps sessions and users tables in `.table-wrap`.
// - Migrates `.set-grid`/`.set-field` to `.form-grid`/`.field`.

import { api } from "../../api.js";
import { S } from "../../store.js";
import { esc, fmtAgo, fmtDate } from "../../util.js";
import { toast, icon, copyText } from "../../ui.js";

const ROLE_CN = { admin: "管理员", viewer: "只读" };

export async function renderAcct(ctx) {
  const { body, saveBtn } = ctx;

  body.innerHTML = `<div class="card">
    <div class="card-head"><h3>账号与安全</h3><span class="sub right">会话 30 天有效，改密后其它会话立即失效</span></div>
    <div class="card-body">
      <div class="kv">
        <dt>当前用户</dt><dd>${esc(S.user || "admin")}</dd>
        <dt>会话策略</dt><dd>30 天有效，改密后其它会话立即失效</dd>
      </div>
      <div class="form-grid mt-3">
        <label class="field c4"><span>原密码</span><input id="pOld" type="password" autocomplete="current-password"></label>
        <label class="field c4"><span>新密码（至少 10 位）</span><input id="pNew" type="password" autocomplete="new-password"></label>
        <label class="field c4"><span>确认新密码</span><input id="pNew2" type="password" autocomplete="new-password"></label>
      </div>
    </div>
    <div class="card-foot">
      <span class="grow"></span>
      <button class="btn primary" id="pSave">${icon("check")}修改密码</button>
    </div>
  </div>

  <div class="card">
    <div class="card-head"><h3>两步验证（TOTP）</h3><span class="sub right">验证器 6 位动态码</span></div>
    <div class="card-body" id="tfBody"><div class="spin-row"><div class="spinner"></div>读取中…</div></div>
  </div>

  <div class="card">
    <div class="card-head"><h3>登录设备</h3><span class="sub right">已登录的浏览器与客户端</span></div>
    <div class="card-body" id="ssBody"><div class="spin-row"><div class="spinner"></div>读取中…</div></div>
  </div>

  <div class="card" id="usCard">
    <div class="card-head"><h3>用户与权限</h3><span class="sub right">仅管理员可见</span></div>
    <div class="card-body" id="usBody"><div class="spin-row"><div class="spinner"></div>读取中…</div></div>
  </div>`;

  saveBtn("#pSave", async (e) => {
    const oldP = body.querySelector("#pOld").value;
    const n1 = body.querySelector("#pNew").value;
    const n2 = body.querySelector("#pNew2").value;
    if (!oldP) { toast("请输入原密码", "warn"); return; }
    if (n1.length < 10) { toast("新密码至少 10 位", "warn"); return; }
    if (n1 !== n2) { toast("两次输入不一致", "warn"); return; }
    const btn = e.currentTarget;
    btn.disabled = true;
    try {
      // Backend handler (`internal/httpapi/handlers_auth.go`) expects `{ old, new }`.
      await api("/api/auth/password", { method: "POST", body: { old: oldP, new: n1 } });
      toast("密码已更新", "ok");
      body.querySelector("#pOld").value = "";
      body.querySelector("#pNew").value = "";
      body.querySelector("#pNew2").value = "";
    } catch (err) {
      toast(err.message, "err");
    } finally {
      btn.disabled = false;
    }
  });

  // ---- two-factor ----
  const tf = () => body.querySelector("#tfBody");
  function tfOfferView(st) {
    const box = tf();
    if (!box) return;
    box.innerHTML = `<div class="kv">
        <dt>状态</dt><dd>${st.enabled ? `<span class="badge ok dot">已开启</span>` : `<span class="badge">未开启</span>`}</dd>
        <dt>作用</dt><dd>登录时除密码外还要输入验证器里的 6 位验证码</dd>
      </div>
      <div class="row mt-3"><span class="grow"></span>
        ${st.enabled ? `<button class="btn" id="tfOff">关闭</button>` : `<button class="btn primary" id="tfOn">开启</button>`}
      </div>
      <div id="tfStep"></div>`;
    if (st.enabled) {
      box.querySelector("#tfOff").onclick = () => {
        box.querySelector("#tfStep").innerHTML = `<div class="form-grid mt-3">
            <label class="field c6"><span>当前密码</span><input id="tfPw" type="password" autocomplete="current-password"></label>
          </div>
          <div class="row mt-2"><span class="grow"></span><button class="btn danger" id="tfOffOk">确认关闭</button></div>`;
        box.querySelector("#tfOffOk").onclick = async () => {
          try {
            await api("/api/auth/totp/disable", { method: "POST", body: { password: box.querySelector("#tfPw").value } });
            toast("两步验证已关闭", "ok");
            loadTOTP();
          } catch (e) { toast(e.message, "err"); }
        };
      };
    } else {
      box.querySelector("#tfOn").onclick = async () => {
        try {
          const d = await api("/api/auth/totp/setup", { method: "POST" });
          box.querySelector("#tfStep").innerHTML = `<div class="mt-3">
              <div class="fs-13">在验证器（Google Authenticator / 1Password / 微软 Authenticator）里添加这个密钥：</div>
              <div class="mono-block mt-2">${esc(d.secret)}</div>
              <div class="chips mt-2"><button class="btn sm" id="tfCopy">复制密钥</button></div>
              <div class="msg mt-2">也可以直接用 otpauth 链接导入：<span class="mono">${esc(d.uri || "")}</span></div>
            </div>
            <div class="form-grid mt-3">
              <label class="field c6"><span>验证器显示的 6 位验证码</span><input id="tfCode" inputmode="numeric" maxlength="7" placeholder="123456"></label>
            </div>
            <div class="row mt-2"><span class="grow"></span><button class="btn primary" id="tfOk">确认开启</button></div>`;
          box.querySelector("#tfCopy").onclick = () => copyText(d.secret).then(() => toast("已复制", "ok"));
          box.querySelector("#tfOk").onclick = async () => {
            try {
              await api("/api/auth/totp/enable", { method: "POST", body: { code: box.querySelector("#tfCode").value.trim() } });
              toast("两步验证已开启", "ok");
              loadTOTP();
            } catch (e) { toast(e.message, "err"); }
          };
        } catch (e) { toast(e.message, "err"); }
      };
    }
  }
  async function loadTOTP() {
    const box = tf();
    if (!box) return;
    try {
      tfOfferView(await api("/api/auth/totp"));
    } catch (e) {
      box.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
    }
  }
  loadTOTP();

  // ---- sessions ----
  async function loadSessions() {
    const box = body.querySelector("#ssBody");
    if (!box) return;
    try {
      const d = await api("/api/auth/sessions");
      if (!body.contains(box)) return;
      const rows = d.sessions || [];
      box.innerHTML = rows.length
        ? `<div class="table-wrap"><table class="tbl"><thead><tr><th>设备</th><th>登录时间</th><th>最近使用</th><th></th></tr></thead><tbody>
            ${rows.map((s) => `<tr>
              <td>${esc(s.label || "未知浏览器")}${s.current ? ` <span class="badge ok">当前</span>` : ""}</td>
              <td class="num">${fmtDate(s.created_at)}</td>
              <td class="num">${s.last_used_ms ? fmtAgo(s.last_used_ms) : "—"}</td>
              <td class="right">${s.current ? "" : `<button class="btn sm ghost danger" data-revoke="${esc(s.id)}">退出</button>`}</td>
            </tr>`).join("")}
          </tbody></table></div>`
        : `<div class="msg">只有当前这一个会话。</div>`;
      box.querySelectorAll("[data-revoke]").forEach((b) => {
        b.onclick = async () => {
          try {
            await api("/api/auth/sessions/" + encodeURIComponent(b.dataset.revoke), { method: "DELETE" });
            toast("已退出该设备", "ok");
            loadSessions();
          } catch (e) { toast(e.message, "err"); }
        };
      });
    } catch (e) {
      if (body.contains(box)) box.innerHTML = `<div class="msg err">${esc(e.message)}</div>`;
    }
  }
  loadSessions();

  // ---- users (admins only) ----
  let usReset = "";
  let usConfirmDel = "";
  async function loadUsers() {
    const card = body.querySelector("#usCard");
    const box = body.querySelector("#usBody");
    if (!box || !card) return;
    let d;
    try {
      d = await api("/api/users");
    } catch {
      card.classList.add("hide");
      return;
    }
    if (!body.contains(box)) return;
    card.classList.remove("hide");
    const rows = d.users || [];
    const roles = d.roles || ["admin", "viewer"];
    box.innerHTML = `<div class="table-wrap"><table class="tbl"><thead><tr><th>用户名</th><th>角色</th><th>两步验证</th><th>创建时间</th><th></th></tr></thead><tbody>
        ${rows.map((u) => `<tr>
          <td>${esc(u.username)}${u.username === d.me ? ` <span class="badge">我</span>` : ""}</td>
          <td><select class="select-sm" data-role="${esc(u.id)}">${roles.map((r) => `<option value="${esc(r)}"${r === u.role ? " selected" : ""}>${esc(ROLE_CN[r] || r)}</option>`).join("")}</select></td>
          <td>${u.totp_enabled ? `<span class="badge ok">已开启</span>` : "—"}</td>
          <td class="num">${fmtDate(u.created_at)}</td>
          <td class="right"><div class="chips">
            <button class="btn sm ghost" data-reset="${esc(u.id)}">重置密码</button>
            ${u.username === d.me ? "" : `<button class="btn sm ghost danger" data-del="${esc(u.id)}">${usConfirmDel === u.id ? "确认删除" : "删除"}</button>`}
          </div></td>
        </tr>`).join("")}
      </tbody></table></div>
      ${usReset ? `<div class="form-grid mt-3">
        <label class="field c12"><span>给 ${esc((rows.find((u) => u.id === usReset) || {}).username || "")} 设置新的初始密码（至少 8 位）</span><input id="usNewPass" type="password" autocomplete="new-password"></label>
      </div>
      <div class="row mt-2"><span class="field-help grow">对方下次登录会被要求改密码。</span><button class="btn ghost" id="usResetCancel">取消</button><button class="btn primary" id="usResetOk">保存</button></div>` : ""}
      <div class="form-grid mt-3">
        <label class="field c4"><span>用户名</span><input id="usName" placeholder="3-32 位字母数字，如 gran"></label>
        <label class="field c4"><span>初始密码（至少 8 位）</span><input id="usPass" type="password" autocomplete="new-password"></label>
        <label class="field c4"><span>角色</span><select id="usRole"><option value="viewer">只读（能看不能改）</option><option value="admin">管理员</option></select></label>
      </div>
      <div class="row mt-3"><span class="field-help grow">只读账号能看实时、回放、事件，但改不了任何设置。新账号首次登录会被要求改密码。</span><button class="btn primary" id="usAdd">${icon("plus")}添加账号</button></div>`;

    box.querySelectorAll("[data-role]").forEach((sel) => {
      sel.onchange = async () => {
        try {
          await api("/api/users/" + encodeURIComponent(sel.dataset.role), { method: "PATCH", body: { role: sel.value } });
          toast("角色已更新", "ok");
          loadUsers();
        } catch (e) {
          toast(e.message, "err");
          loadUsers();
        }
      };
    });
    box.querySelectorAll("[data-reset]").forEach((b) => {
      b.onclick = () => { usReset = b.dataset.reset; usConfirmDel = ""; loadUsers(); };
    });
    box.querySelectorAll("[data-del]").forEach((b) => {
      b.onclick = async () => {
        const id = b.dataset.del;
        if (usConfirmDel !== id) { usConfirmDel = id; loadUsers(); return; }
        try {
          await api("/api/users/" + encodeURIComponent(id), { method: "DELETE" });
          toast("账号已删除", "ok");
          usConfirmDel = "";
          loadUsers();
        } catch (e) { toast(e.message, "err"); }
      };
    });
    const rc = box.querySelector("#usResetCancel");
    if (rc) rc.onclick = () => { usReset = ""; loadUsers(); };
    const ro = box.querySelector("#usResetOk");
    if (ro) ro.onclick = async () => {
      const v = box.querySelector("#usNewPass").value;
      if (v.length < 8) { toast("初始密码至少 8 位", "warn"); return; }
      try {
        await api("/api/users/" + encodeURIComponent(usReset), { method: "PATCH", body: { password: v } });
        toast("密码已重置", "ok");
        usReset = "";
        loadUsers();
      } catch (e) { toast(e.message, "err"); }
    };
    box.querySelector("#usAdd").onclick = async () => {
      const username = box.querySelector("#usName").value.trim();
      const pass = box.querySelector("#usPass").value;
      if (!username) { toast("请填写用户名", "warn"); return; }
      if (pass.length < 8) { toast("初始密码至少 8 位", "warn"); return; }
      try {
        await api("/api/users", { method: "POST", body: { username, password: pass, role: box.querySelector("#usRole").value } });
        toast("账号已添加", "ok");
        loadUsers();
      } catch (e) { toast(e.message, "err"); }
    };
  }
  loadUsers();
}
