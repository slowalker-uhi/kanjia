# v0.36.39 — 刚启动/重连的镜头不再挤掉正在出帧的镜头

## 修复

- `mediaState()`：会话刚启动、这一代还没有任何画面时返回「连接中」（未知），不再当作「在线」。
- `views/live.js` `syncStreams()`：四路预算两段分配——已出帧（LIVE）的镜头先拿名额，剩余名额再给启动中的镜头；确认不可用（UNAVAILABLE）的镜头不参与。
- 结果：容器重启或相机重连后的前 10 秒，正在启动的离线相机不会占走名额，在线的前台异网镜头立即继续播放。

## 验证

- `node --test scripts/testing/lensstate_test.mjs` 25 项全过（新增 starting 用例）。
- `scripts/check_js_syntax.py`、`scripts/check_encoding.py` 通过。