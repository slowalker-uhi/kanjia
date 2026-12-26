# UI/UX 审计 — Round 73

- 产品版本：**v0.37.5**（tag `v0.37.5` → `12a502c92c15c6135a48d9cc3185fd7e1860a138`；回填 `ef51db45c93febc05d10fe5ed5c887bf6ec56b0c`；产品提交 `6349bf7` / `6d95763`）；本轮经历 **v0.37.3**（`dc267a3`：待机 3 次上限 + 「重连」按钮、实时转码降载/收口/退避）、**v0.37.4**（`b681316`：事件短片「短片生成中断」文案 + 自愈 + 重剪 + 实时 `sink.put` 死锁修复）、**v0.37.5**（`12a502c`：音频 Ogg 时间线 1 s 上界，**无 UI 变化**）；基线/回滚 v0.37.2（`af222f4`）
- 本轮性质：只读生产健康审查（v0.37.2）→ 实时页稳定性与事件短片两条根因审计 → 用户确认 D1（「短片生成中断 · 原始可用」）、D2（重启后自动限速重剪）、实时墙待机策略 A（3 次上限 + 「重连」按钮）→ 三次发布、飞牛生产部署 → 生产 BEFORE/AFTER 截图。本轮**有** UI 变更（v0.37.3 / v0.37.4），全部在前端（CSS/JS）、前端测试与门禁，**不新增页面或一级导航**。
- 规范依据：`docs/ui-ux-guidelines.md`、`docs/ui-feature-map.md`（Round 73 的 v0.37.3 / v0.37.4 / v0.37.5 节已在对应 release 提交更新）

## 一、结论

- **v0.37.3 实时页待机镜头（KJ-R73-001）**：3 次重试上限 + 「已停止」遮罩（徽章「已停止」、标题「已重试 3 次，仍未连接」、副文案「按策略待机 · 自动重连已停止，点「重连」再试」）+ 「重连」按钮（`@media (hover:none)` ≥44 px）。LAB 32 项 0 失败；生产 v0.37.3 观察 36.07 s 停止、点击后重试 1 次；v0.37.5 AFTER probe 仍可见 1 个「已停止」tile 与「重连」按钮，点击后回到「按需连接」。
- **v0.37.4 事件页「短片生成中断 · 原始可用」（KJ-R73-006）**：`eventclip.js` 把 `restart` / `shutdown` / `stale_pending` 与真实失败分开；事件卡片、事件详情标签/状态词、错误文案全部切换；真失败仍为「短片生成失败」。`eventclip_test.mjs` 6 用例 + LAB + 生产 `eventclip.js` 资源断言与 AFTER probe `module.eventclip` 验证；生产 drain 后 interrupted 行 0（35 条 recoverable 均为 `no_anchor`，仍按「生成失败」显示，正确）。
- **v0.37.5 无 UI 变化**（音频 Ogg 时间线上界为内部修复）；AFTER 108 张与 v0.37.4 的 UI 一致（数据漂移除外）。
- **BEFORE/AFTER 均通过**：BEFORE（v0.37.2）108/108（console 28 / HTTP 12 全部来自事件详情 404 风暴与已知 thumb 404，overflow 0 / pageerror 0）；AFTER（v0.37.5）108/108、**0 overflow / 0 console / 0 pageerror / 0 HTTP**；PNG 108 全可读、泄露扫描 0。
- **对比度与触控保持**：AFTER probe 读生产 `tokens.css` **63/63 PASS**（暗/亮 0 失败，min pair dot ok/surface 7.95/5.02，本地 sha256 一致）；触控 390/320 各 **29 项全部命中**（`below_44 []`、`center_miss []`、min hit 43）；390/320 溢出 0。
- **对比**：同名 108/108，**74 变化 / 34 未变**；74 对配对图；field diffs 126；heading diffs 2（overview 数据漂移）。
- **开放/残留**：KJ-R72-009、KJ-R72-010（P3 OPEN/DEFERRED，沿用）；320 px 回放页无录像时 `#wsLocState` 徽章裁切（既有行为，未处理）；`contrast-legacy-*` 5 项仅作对照；KJ-R70-012 CSP Report-Only、KJ-R70-013 `share.html` 未采集（NOT_RUN）。

## 二、R73 UI 变更与验证

| 问题（ID） | 修复前证据 | 修复（提交） | 修复后验证 |
| --- | --- | --- | --- |
| 实时页待机（`policy_idle`）镜头无限重试、无「已停止」态、无重连入口（**KJ-R73-001**，P2；v0.37.3） | v0.37.2：camera-4 待机镜头在 240 s 观察内 36 次重试、无上限；遮罩只有「按需连接 / 连接超时，正在重试（第 N 次）」，无停止态、无按钮 | `lensstate.js` `LIVE_STANDBY_MAX_RETRIES=3`、`liveStandbyRetry`、`liveStandbyAttempt`、`liveTileConnectHint` 新增 `stopped` 分支（徽章「已停止」`badge warn dot`，遮罩「已重试 3 次，仍未连接」+「按策略待机 · 自动重连已停止，点「重连」再试」+ `action:"retry"`）；`views/live.js` `gaveUp` Set、`paintStoppedTile`、`<button data-role="retry" aria-label="重连">重连</button>`、点击清 `gaveUp/stopped/fails/lastState` 后 `syncStreams()`、`reconnectAll` 清 `gaveUp`；`v-monitor.css` `@media (hover:none)` 下 `.tile .offline .btn` ≥44 px；`fa242f0` 把 `UNAVAILABLE` 停止也计入上限（防 恢复中 ↔ 画面恢复失败 振荡） | LAB 32 项 0 失败：36.1 s 后停止（4 次订阅），停止后 15 s 无新订阅，「重连」→ 第 5 次订阅、4 次后再次停止（8），390×844 / 320×568 命中盒 239×44、溢出 0、`?lens=` solo 1 格、默认活跃优先不变；生产 v0.37.3 180 s：36.07 s 进入「已停止」、36–180 s 无新拨号、180.28 s 点击 → 「连接超时，正在重试（第 1 次）」；v0.37.5 AFTER probe：`stopped_count 1`、标题「已重试 3 次，仍未连接」、副文案正确、`retry_visible 1`、点击后「按需连接」、saved 顺序不变、solo 1 格 stopped；8/8 live AFTER 截图 `stopped_badges 1 / stopped_titles 1 / retry_visible 1`；`lensstate_test.mjs` +7 条 |
| 事件页把重启/关机中断的短片显示为「短片生成失败 · 原始可用」（**KJ-R73-006**，P2；v0.37.4） | v0.37.2：874 条失败桶中 857 条 `restart` + 14 条 `shutdown`（871 = 99.7%）是进程重启/关机把 pending 记成可恢复失败；真失败 0 条；`clipStateOf` 把 `recoverable` 并入 `failed`，`events.js` 对 `failed` 一律「短片生成失败」，与「原始可用」拼成「短片生成失败 · 原始可用」 | `internal/web/dist/assets/js/eventclip.js`（新，无 import、Node 可导入）：`CLIP_INTERRUPTED_ERRORS=["restart","shutdown","stale_pending"]`、`clipInterrupted`、`clipFailedWord`（「短片生成中断」/「短片生成失败」）、`clipErrorText`、`clipLabel`、`clipStateText`；`views/events.js` 改为导入；`CLIP_ERROR_LABEL` 补 `shutdown`（服务关机导致生成中断）/`stale_pending`/`publish_lookup_failed`；`eventclip_test.mjs` 6 用例接入 CI 与 `gate.sh`（`10d2f28`） | `eventclip_test.mjs` 6/6；LAB：重启后卡片显示「短片生成中断 · 原始部分可用」、0 page error；生产 v0.37.4 `eventclip.js` 资源断言（2606 B，含 `CLIP_INTERRUPTED_ERRORS`、两种文案、helpers、新 error labels）+ `events.js` 导入；v0.37.5 AFTER probe `module.eventclip`：`wordInterrupted 短片生成中断`、`wordFailed 短片生成失败`、`labelInterrupted 短片生成中断，可重试`、`stateInterrupted 生成中断`、`errorRestart 服务重启导致生成中断`、`errorNoAnchor 原始录像段没有覆盖事件触发时刻`、`interruptedErrors [restart, shutdown, stale_pending]`；事件页 47 卡 0 interrupted / 0 failed（drain 后均 playable）；`events_api` recoverable 35 全为 `no_anchor`（仍按「生成失败」显示，正确） |
| 实时页 `sink.put` 阻塞死锁修复（**KJ-R73-012** / **KJ-R73-002**，P1；v0.37.4 / v0.37.5） | v0.37.2/v0.37.3：camera-2 两路每 26–40 s（v0.37.3 约 18–40 s）黑屏重连；无 UI 文案错误（「连接超时，正在重连…」属实） | 纯内部（`live_put.go`、`live.go`、`audiofeed.go`、`hub.go`）；v0.37.5 `opusMaxGapSamples=48000`。**无 UI 改动** | 生产 v0.37.5 300 s：camera-2 两路各 1 会话 296.74 s、0 skipped/starved、0 sink full、0 audiofeed idle、hub drops Δ0；15 min ERROR 0 / open 告警 0；AFTER 8/8 live 截图 6 格、无「重连中」循环（camera-4 待机「已停止」除外） |

- 防堆叠八问（本轮）：未新增页面、一级导航或弹窗——① 复用现有入口（实时 tile 遮罩 + 按钮；事件卡片/详情既有文案位）；② 并入现有组件（不新增组件，`eventclip.js` 只是纯函数模块）；③ 未重复展示同一信息；④ 属普通用户高频（实时、事件）；⑤ 设置项未新增；⑥ 不增加操作步骤（待机自动重试仍保留 3 次，仅失败后才需手动「重连」；事件短片状态自动恢复）；⑦ 保持原视觉层级（只改文案/状态词/一个按钮）；⑧ 390/320 无溢出、触控 ≥44 px。
- 设计取舍：D1 = 选项 A（`restart`/`shutdown`/`stale_pending` → 「短片生成中断」，真失败保持「短片生成失败」；不引入新的 `interrupted` API 状态，旧客户端/统计兼容）；D2 = 选项 A（启动后自动限速重剪 + 保留手动「再次重试」）；待机策略 A（3 次后停止 + 手动「重连」，不改为点击占位）。

## 三、BEFORE / AFTER 生产截图与对比

| 项 | 内容 |
| --- | --- |
| BEFORE | 生产 v0.37.2（`af222f4`），108/108，2026-12-26T12:15:39Z → 12:20:33Z（4m54s），`runs/r73/before-prod/`（9,081,072 B，PNG 8,938,401 B）；console 28、HTTP 非预期 12（expected 16）、pageerror 0、overflow 0；异常全部来自事件详情 404 风暴（max_id=29382，9 个事件 ID 404 但 DB 存在）与已知 thumb 404；run1 107/108（`event-detail-mobile-dark` 因 404 超时失败，修补 `open_event_detail` 最多 4 张卡重试后 run2 108/108）；`alerts-open-before.json` open 0 |
| AFTER | 生产 v0.37.5（`12a502c`），108/108，2026-12-26T18:52:56Z → 19:01:35Z（8m39s），`runs/r73/after-prod/`（9,727,406 B，PNG 9,597,007 B）；**console 0、pageerror 0、HTTP 0、overflow 0、body 0**；PNG 108（0 bad/missing/orphan）；`verify-after.json` problems []、leaks {}、`redacted_all true`、`blurred_media_sum 148`；UI 版本徽章 `v0.37.5`；`alerts-open-after.json` open 0 |
| 矩阵 | 4 视口（desktop 1440×900 30 张 / tablet 1024×768 24 张 / mobile 390×844 30 张 / mobile320 320×568 24 张）× dark 54 / light 54 × 15 页（login 4、offline 4、overview 8、live 8、playback 8、playback-multi 8、events 8、event-detail 4、cameras 8、settings-rec 8、settings-face 8、settings-ops 8、settings-acct 8、settings-maint 8、settings-about 8） |
| 对比 | `runs/r73/after/compare-summary.json`（19:07:14Z）：同名集合 108/108；**74 变化 / 34 未变**（login 4、offline 4、settings-rec 8 未变；cameras 8/8、event-detail 4/4、events 8/8、live 8/8、overview 8/8、playback 8/8、playback-multi 8/8、settings-about 8/8、settings-acct 4/8、settings-face 2/8、settings-maint 4/8、settings-ops 4/8 变化）；field diffs 126；heading diffs 2（overview-mobile320-light / overview-tablet-dark，Hero 文案由「N 路有画面…」→「3 路等待目标，3 路按策略待机」的常规数据漂移）；配对 74 对（`before-after/` 148 张，字节级复制）；像素差异 74 张 |
| 变化归因 | v0.37.3 / v0.37.4 的 UI 改动（待机「已停止」+「重连」按钮、事件短片「短片生成中断」文案、实时页状态与运行数据）+ 常规数据漂移（事件列表、图表、uptime、实时帧、回放时间轴、相机缩略图） |
| 截图包 | `docs/audits/round-73/KANJIA-UI-ROUND-73-v0.37.5.zip`：32,696,758 B，sha256 `426b072c214bd0bb22778d530b57f784407eda377730a8126ec946ab768c7df6`；375 entries / 364 PNG（108 BEFORE + 108 AFTER + 148 配对副本 / 74 对）；索引 364 条；`SHA256SUMS` 374 成员；`testzip ok`、`leaks {}`、`redacted_all true`、`blurred_total 293`、`independent_verify ok true`；构建 19:07:22Z；不入库（`.gitignore`），交付所有者 |

### 3.1 AFTER probe 关键断言（`runs/r73/after/probe-ui.json`，19:02:26Z，v0.37.5）

- **概览**：Hero「3 路等待目标，3 路按策略待机」/ 徽章「全部健康」/ 摘要「3 路等待目标（按策略预缓冲，非故障） · 3 路按策略待机（未取流，非故障）」；KPI 副行「0 路有画面 · 3 路等待目标 · 3 路按策略待机」；状态带 all 6 / picture 0 / idle 3 / standby 3 / offline 0；recent row 1440 双主题 70 px / row / 96×54 / `::before` none / bar 3 px（390 62 px、320 58 px）。
- **实时**：默认顺序活跃 3 在前、待机 3 在后（`active_first true`）；默认 `standby_hint_titles 3`、`standby_badge_warn 3`、`standby_err 0`；6 s 后 `retry 1 / hints 2`；**`stopped_count 1`**（camera-4）标题「已重试 3 次，仍未连接」/ 副文案「按策略待机 · 自动重连已停止，点「重连」再试」/ 按钮「重连」可见；点击后 `after_badge 按需连接` / 遮罩「按策略待机 · 正在按需连接，首次连接约需十几秒」；已保存选择顺序不变（`order_unchanged true`，仍有 1 条待机提示）；solo `?lens=` 1 格 stopped + 重连按钮。
- **事件**：`events_api` total 29616 / playable 28096 / generating 0 / recoverable 35 / unavailable 744 / none 741；`recoverable_interrupted 0`、`recoverable_clip_error {no_anchor: 35}`；事件页 47 卡：`count_interrupted 0 / count_failed 0 / count_playable 47`，`clip_words {短片可播 · 原始可用: 47}`；事件详情打开正常、`detail_http_4xx []`。
- **模块**：`retryCap 3`、`hintStopped` 字段齐全、`standbyRetry`（1..3 不 stop、4 stop、11 不 stop、非 transition 不计）、`standbyAttempt`（3 不 stop、4 stop、100 不 stop）；`eventclip` 文案/错误标签/`interruptedErrors` 全部符合。
- **对比度 / 触控 / 溢出**：`contrast` 63/63 PASS、theme failures dark 0 / light 0、`tokens_sha256_local_match true`；`touch` mobile390 与 mobile320 各 29 项全部命中、`below_44 []`、`center_miss []`、`min_hit 43`；`overflow_390_320` overview/live/playback/events/settings-rec 的 doc/body 溢出均为 0。
- **浏览器事件**：`browser_events` console 0 / pageerror 0 / http 0。
- **AFTER 截图里的实时状态**：8/8 live 截图均 `tile_count 6`、`standby_hint_titles 2`、`stopped_badges 1`、`stopped_titles 1`、`retry_visible 1`（v0.37.3 的待机停止态 + 重连按钮在生产截图里可见）。

## 四、开放 UI 项与未验证项

- **KJ-R72-009**（P3 OPEN/DEFERRED）：相机页活跃镜头黄色告警条「原因未知 / 尚无恢复录像」——需先查后端 gap/recovery 判定语义；本轮未处理。
- **KJ-R72-010**（P3 OPEN/DEFERRED）：设备页待机镜头「未在取流 + 异地」与概览/运维「按策略待机」用词不一致——本轮未处理。
- **320 px 回放页 `#wsLocState` 徽章裁切**（既有行为，未处理）：主镜头无录像时「空档/无录像 1 路」徽章被 `.ws-stage-card{overflow:hidden}` 裁切；doc/body `scrollWidth-clientWidth` 仍为 0（AFTER 108 张 0 溢出）。
- **`contrast-legacy-*` 5 项**（仅对照）：legacy 11 对中 6 pass / 5 fail（不在当前用法）；当前实际用法 63/63。
- **KJ-R70-012**：CSP 仍为 `Content-Security-Policy-Report-Only`；本轮未改（延后）。
- **KJ-R70-013**：`share.html` 未采集生产截图（NOT_RUN，唯一看板 token 哈希不可取回）。
- **「短片生成中断」卡片在生产 AFTER 截图中为 0 张**：v0.37.4 启动 drain 在 2 分钟内把 895 条 interrupted 行全部重剪（recoverable 898→35 仅 `no_anchor`），AFTER 时生产已无 interrupted 行；文案由 `eventclip.js` 资源断言、`module.eventclip` probe、`eventclip_test.mjs` 6 用例与 LAB 卡片验证，不以此宣称生产截图覆盖该状态。
- **延后项（本轮未做）**：相机页告警条文案（KJ-R72-009）、设备页用词（KJ-R72-010）、事件页长列表虚拟化、移动事件筛选进一步收口、导出进度/取消、31 处硬编码颜色、实时墙悬浮控制条遮挡相邻分屏（既有设计）、VAAPI 驱动（KJ-R73-005）、活跃镜头重试上限（未做）。
- **未运行 / 未验证**：Integration workflow；Safari / Firefox 与真实移动设备渲染；屏幕阅读器朗读顺序；真实触摸手势；200% 缩放；CSP 强制模式（均 NOT_RUN）。

## 五、结论

Round 73 以三次发布交付了三条用户可见线：v0.37.3 把待机（`policy_idle`）镜头的自动重试收口到 3 次并给出「已停止」遮罩与 44 px「重连」按钮（生产 36.07 s 停止、点击生效、AFTER probe 与 8/8 截图可见）；v0.37.4 把事件短片重启/关机中断从「短片生成失败」改为「短片生成中断 · 原始可用」（`eventclip.js` + 6 用例 + LAB + 生产资源断言），并让中断短片在重启后自动限速重剪（recoverable 898→35、playable 27,441→28,014）；v0.37.5 无 UI 变化（音频时间线内部修复）。BEFORE（v0.37.2）108 张 vs AFTER（v0.37.5）108 张：74 变化 / 34 未变，AFTER 0 console / 0 pageerror / 0 HTTP / 0 overflow，对比度 63/63、触控 29/29（min hit 43）、390/320 溢出 0；开放项 KJ-R72-009/010、320 px 徽章裁切、KJ-R70-012/013 与 NOT_RUN 项如实沿用。
