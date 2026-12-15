# v0.36.37 — 实验性 WebSocket 实时传输默认关闭

## 问题

Round 29 的多路复用实时传输原型（`/api/live/ws` 与 LAB 页 `/muxlab.html`）随正式镜像发布，但没有任何服务端开关：路由直接注册、静态树原样提供页面。知道会话令牌的同源客户端（或没有 Origin 头的非浏览器客户端 + 令牌）可以升级并订阅镜头，即使实时墙并没有启用它。原型尚未通过权限、租约与背压门禁，正常部署不应该能建立这样的媒体消费者。

## 修复

- 新增配置 `stream.live_ws`（布尔，默认 false）。
- 关闭时：`GET /api/live/ws` 在 WebSocket 升级之前返回 404 `live ws is disabled`；`/muxlab.html` 与 `/assets/js/livews.js` 返回 404。
- 打开时：进入原型原有的首消息认证、Origin 校验与订阅流程；行为与 v0.36.36 相同。
- HTTP/1.1 实时路径、四路预算与其它功能不变；生产配置不需要改动（未写即关闭）。

## 验证

- `go test ./internal/config ./internal/httpapi`：新增 `TestLiveWSPrototypeIsOffByDefault` 与 `TestLiveWSFlagOpensThePrototype`。
- 部署后生产实测：`/muxlab.html` 与 `/api/live/ws` 返回 404，实时墙 4 路直播保持。