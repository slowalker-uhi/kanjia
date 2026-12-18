# Round 44 UI/UX 审计：实时墙六路同屏（v0.36.56）

**版本**：v0.36.56（commit `dd02409`）　**生产镜像**：`sha256:d7e96fb8a685…`（2026-12-18T13:31:12Z 起运行）
**BEFORE 参考**：v0.36.55（R43 生产 AFTER，18 张，`BEFORE_REF`）
**AFTER**：v0.36.56（22 张，全部真实生产；LAB 5 条单独在 `laboratory/`）
**截图包**：`KANJIA-UI-ROUND-44-v0.36.56.zip`（50 项，42 PNG，index 45 条：18 参考 + 22 AFTER + 5 LAB）

## 用户路径与结论

| 页面/路径 | 旧（v0.36.55） | 新（v0.36.56） | 证据 |
|---|---|---|---|
| 实时页 `#/live`，6 格布局，3 路本地 + 3 路异地/自动源 | 4 路直播，2 路 tile 空占位 + 徽标「等待资源」，title「同一时间最多看 4 路，这一路要等前面的镜头让出连接」 | 6 路全部直播（真实生产 6/6，单条 WS，0 条 HTTP 直播请求） | 生产 `wall` 采样 `playing=6`；LAB `wall-accept-before-lab.json`（4 直播 + 2「等待资源」）vs `wall-accept.json`（6 直播） |
| 异地低带宽镜头（auto/云源） | 第 2/3 台从不起会话 | 经 WS 收到 480p fMP4 并出帧；1 路首次采样短暂「缓冲中」，帧推进后「直播」 | `tiles`: 864×480 ready2 frames 90「缓冲中」；864×480 直播 120；848×480 直播 205 |
| 实时页工具栏（布局/选路/翻页/静音/刷新/诊断/画质） | 原样 | 未改；6 格下 `mediaBudget()` 读 16（H.264+MSE）或 4（HEVC/无 MSE） | `live.js` 改动范围；`live-*` 截图 4 视口现均显示 6 路直播 |
| 画质选项 HEVC | 走 HTTP 渐进流（4 路预算） | 不变（已知限制：6 路布局下 HEVC 仍受 HTTP 预算限制） | `docs/ui-feature-map.md` 记录 |
| 事件→回放（回归） | 正常 | 正常（三视口 18922/18926：motion、clip ready、raw none、readyState 4，点击到可播 840/625/…ms） | `flow-after.json` |
| 设置/概览/相机/回放等其余页面 | 不变 | 不变（截图确认无回归） | 22 张 AFTER，overflow 全 0 |

**复用的入口（八问）**：无需新按钮/新导航——改动全在既有实时页的内部传输选择（`Pool.acquire` 按 `muxSupported()` 与 `codec` 选 `MuxPlayer`/`LivePlayer`）与预算常量（`mediaBudget()`）；没有新增设置项、没有新增页面；布局、画质下拉、选择器、静音、诊断等入口保持不变。`stream.live_ws` 开关被移除（不再需要用户配置）；既有 `muxlab.html` 原型页仍在，但不再受开关控制。

**信息层级**：实时画面/直播徽标仍是一级；「缓冲中/重连中」状态词沿用 `paintBadge`；连接细节（WS/HTTP、帧数、字节）只在既有「诊断」面板可见。

**移动端**：`live-desktop` 1440×900、`live-tablet` 1024×768、`live-m390` 390×844、`live-m320` 320×640 均 6 路 tile 无横向溢出（overflow_px 全 0）；所有 6 路画面按既有脱敏规则用不透明色块遮住，遮罩不覆盖固定导航栏；布局与桌面一致（6 格布局）。

**无障碍**：未新增焦点陷阱；tile 内 `<video>` 由既有 `attachStream` 创建（`muted playsinline autoplay`），沿用既有键盘 1–9 单路/Esc/M 快捷键；未做新的 200% 缩放/axe 审计（NOT_RUN，沿用 R33 以来的既有基线说明）。

## 截图索引

- `production/before/`（18）：`BEFORE_REF` v0.36.55（来自 R43 UI ZIP 的 production/after）。
- `production/after/`（22）：`live-desktop/tablet/m390/m320` + 18 张既有视图（events/events-filtered/event-detail-clip/playback/settings-rec/settings-maint/cameras 等）。
- `production/flow-before.json`：R43 flow-after（reference）；`production/flow-after.json`：本轮 3 视口事件短片流程。
- `laboratory/`（5 项）：`lab-wall-before-6.png`（v0.36.55，4 直播 + 2「等待资源」）、`lab-wall-after-6.png`（v0.36.56，6 直播）、`wall-accept-before-lab.json`、`wall-accept.json`、`ws-check.json`。
- `screenshot-index.json` + `SHA256SUMS`（覆盖除自身外全部成员，含 README/index/flow JSON）。

## 已知限制 / 未验证

- 实时墙 6 路布局在 Safari/Firefox 未测（NOT_RUN）；本轮只在真实 Chrome（生产采样脚本 + LAB Playwright Chrome）验证。
- HEVC 画质选项仍走 HTTP 4 路预算（NOT_RUN 6 路 HEVC）。
- 生产端断网/WS 重连抖动未注入（NOT_RUN）；重连/重订阅路径由单元测试与代码审查覆盖。
- 「缓冲中」瞬态（KJ-R44-001，P3 OBSERVING）：生产首采 1 路 864×480 为 `readyState=2`、帧数 90 且在增长；LAB 复核 6 路全部「直播」。
- 生产超过 6 路（最多 16 路）的布局未验证（生产仅 6 个镜头）。
