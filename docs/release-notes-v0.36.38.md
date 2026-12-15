# v0.36.38 — 每镜头可信状态与自动恢复

## 用户能感知的变化

- **实时墙**：一个离线镜头或同设备的一个坏通道，不再占住四路预算里的名额。在线/恢复的镜头照常播放，恢复出帧后约 2 秒内自动重新取流，无需刷新页面。
- **状态更可信**：格子显示「连接中 / 直播 / 缓冲中 / 恢复中 / 离线 / 媒体不可用 / 等待资源 / 状态未知」，只有真正解码且画面在推进时才显示「直播」。
- **概览页**：连接列和顶部「媒体在线」不再把「会话在跑但没有帧」显示成绿色在线，改为 `在线` / `媒体不可用` / `离线` / `状态未知`。
- **相机页**：相机徽标使用同一套媒体语义。

## 实现

- `internal/hub/hub.go`：`gopState` 记录每镜头最近视频帧时间，`Stats` 新增 `lens_last_frame_ms`。
- `internal/web/dist/assets/js/lensstate.js`：新增共享 `mediaState(lensID, live, ctx)` 与 `MEDIA_STATE`。
- `views/live.js`：预算排除只看 `UNAVAILABLE`；`recovering` 集合驱动「恢复中」徽标；2 秒同步保持。
- `views/overview.js`、`views/cameras.js`：改用 `mediaState()` 的文案与语义。
- 测试：`scripts/testing/lensstate_test.mjs` 新增 5 个 `mediaState` 用例（24 项全过）。

## 限制

- 四路 HTTP/1.1 预算保持不变（同源连接预算）；WS 多路复用仍默认关闭（`stream.live_ws=false`）。
- 真实离页/隐藏标签页 30 秒宽限、多用户租约等仍按既有证据，未在本版重做。