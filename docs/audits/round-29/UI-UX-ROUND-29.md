# UI/UX 审计 · Round 29

版本：`v0.36.35`（`7a54ef3`）　时间：2026-12-15（Asia/Shanghai）

---

## 一、本轮 UI 状态

本轮没有产品 UI 改动进入生产（WS 原型只挂 LAB 页 `/muxlab.html`，未接入实时页，默认关）；生产界面与 R28 AFTER（v0.36.35，2026-12-15 10:11–10:14 采集）相同。

- 截图：本轮**未重新采集**生产 BEFORE/AFTER（无部署、无 UI 改动；R28 AFTER 是同一版本 v0.36.35 的真实生产截图；R28 报告在 git 历史 `fe0863a`，其截图包按约定从工作区移除前已原样复制为本目录的 Round 29 包）。
- 交付包：`docs/audits/round-29/KANJIA-UI-ROUND-29-v0.36.35.zip` = R28 生产 AFTER 截图包的逐字节副本（SHA-256 `a6e438ff7ec1387e8fcaf43bddc55e16c6226aca9c8b91f6006a425a941761b0`，21,696,249 B），来源与哈希写在同目录 `KANJIA-UI-ROUND-29-v0.36.35-PROVENANCE.md`（不往包内追加文件，避免破坏原 SHA256SUMS 覆盖关系）；**未重新采图凑数**。
- R28 已登记但本轮未处理的 UI 项：320 窄屏缺 live 页截图；移动端事件页仍出现 yard/indoor 位置词（隐私）；`playing` 为累计有帧而非持续播放；`buffering` 徽标与计数矛盾。均保持 OPEN/OBSERVING，未在本轮修复。

## 二、LAB 传输原型页

- `/muxlab.html`（LAB only，不在主导航）：`?lenses=<urlencoded ids>`，每镜头一个 `<video>` + MediaSource，顶部状态栏显示 `ws/ready/lenses/slow/elapsed`，下方 `stats` JSON；`window.__apiProbe(n, timeoutMs)` 与 `window.__sseProbe(ms)` 用于同页延迟/SSE 探测。
- 实测：6 路镜头全部 `live`、1280×720、rVFC 帧增量 358–411/30 s；API p95 72.7 ms（0 超时）；同页 6 路 HTTP 对照 p95 897.6 ms（6 超时）。补上 `mux.attach(tiles)` 后复测（`evidence/mux-6-attach.json`）：6 路帧增量 375/471/386/420/381/469，API p50 3.2 ms / p95 73.8 ms / 0 超时。

## 三、未做

生产实时页接入 WS、慢消费者冻结、320 live 截图、移动端位置词隐私修复、axe 扫描——均 NOT_RUN。

## 四、后续修复 v0.36.36（2026-12-15，生产发布）

KJ-UI-R29-002：默认实时墙（6 路选中）里两台断电离线的异网相机占满 4 路媒体预算，在线的前台异网镜头（第 6 位）从不取流、徽标停在「连接中」。修复后：离线（`stalled`）相机不参与 `MEDIA_BUDGET` 分配并显示「离线 / 相机离线，取不到画面」；预算等待的格子显示「等待资源」；2 s 定时器重新同步预算。生产 v0.36.36 复验：indoor 864×480、yard#1/#2 640×360、前台异网 848×480 四路 `readyState=4`、`currentTime` 持续增长、徽标「直播」；两台断电相机徽标「离线」、无 `<video>` 元素。证据 `evidence/live-budget-before-after.json`。
