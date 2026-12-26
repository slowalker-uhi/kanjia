# Round 72 报告 — 前端体验收口（v0.37.2）：对比度与触控达标、概览/实时/导出体验 + 生产健康审查与部署

- 轮次：Round 72（2026-12-26，Asia/Shanghai）
- 性质：**只读生产健康审查（v0.37.1）→ UI/UX 深度审查与优化 → 用户确认 D1（选项 A）→ v0.37.2 发布、飞牛生产部署 → 生产 BEFORE/AFTER 截图**。本轮有用户可见变更，属产品轮次；全部为前端（`internal/web/dist`）、前端测试与门禁，不改后端 Go 代码/API、DB schema 或配置。
- 产品版本：**v0.37.2**（tag `v0.37.2` → `af222f43550ee1597342ff4dc9e4388f1b879e85`；回填提交 `8be8b8af25220d34408dd96581416aa4c2097b33`；产品提交 `864bd41` / `aa06d49` / `1668fc9`）；基线/回滚 **v0.37.1**（tag → `64dadc1b24f0b83d8fc66b0f1e70162c12632364`；产品提交 `c41d57e`；镜像 `kanjia:v0.37.1` `sha256:fe1f42759e6d…`）
- 仓库：`slowalker-uhi/kanjia`；发布/部署时 `main` HEAD = `8be8b8a`（`docs: backfill the v0.37.2 release notes asset table`）；本轮收尾 docs 提交见 `git log -1`；实际 HEAD 以 `git log -1` 为准，工作树干净
- 时间线（UTC）：12-26 07:33:09 只读健康基线（v0.37.1，观察 121.9 min）→ 07:36:37–07:41:29 BEFORE 108 张 → 09:26:45–09:27:05 产品提交（`864bd41` / `aa06d49` / `1668fc9`）→ 09:47:25 release notes 提交 `af222f4` → 09:58:39 Release v0.37.2 → 09:59:54 资产表回填 `8be8b8a` → 10:02:36 生产部署 v0.37.2 → 10:02:36–10:19:23 部署后观察（16.78 min）→ 10:28:54–10:33:53 AFTER 108 张 → 10:37:19 截图 ZIP 构建
- 结论：v0.37.2 修复 **KJ-R70-007**（移动端 44 px 触控）、**KJ-R70-008**（导出抽屉口径）、**KJ-R70-009**（前端门禁接入）、**KJ-R71-005**（`theme_test.mjs` 失败），并修复本轮 UI 审查发现的 **KJ-R72-004..008**（概览「最近事件」布局回归、Hero/状态带口径、实时待机按需连接提示、13 组对比度令牌、PWA 缓存修订号）；发布、部署、观察（ERROR 0 / WARN 5 / 5xx 0 / open 告警 0）与 108 张 AFTER 截图均通过；新增生产观察 **KJ-R72-001..003**（P3/P2/P3，OPEN）与 UI 待定位 **KJ-R72-009..010**（P3 OPEN/DEFERRED）。

## 一、生产可见变化（用户成果）

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
| --- | --- | --- | --- | --- | --- |
| 概览「最近事件」每行被挤成竖排：缩略图在上、文字在下、行高约 130 px、左侧大片留白、双色条（**KJ-R72-004**） | v0.37.1（`64dadc1`）：`.ev-card{flex-direction:column}` 后加载覆盖 `.ov-ev-row`，`.ev-card::before` 与 `.ov-ev-bar` 叠加双色条；BEFORE 概览 8/8 可见 | v0.37.2：`.ov-recent-list .ov-ev-row` 强制横排、`::before{display:none}`；桌面行高约 70 px，96×54 缩略图在左、文字在右，单条 3 px 色条。**入口**：概览（`#/overview`）右侧「最近事件」 | v0.37.2，Release run `51931146125`（publishedAt 2026-12-26T09:58:39Z）；2026-12-26T10:02:36Z 飞牛生产部署（`kanjia:v0.37.2`，running/healthy，RestartCount=0）；`/api/version` = v0.37.2 / af222f4 | 生产 AFTER probe：1440 双主题 height 70 / flex row / thumb 96×54 / thumbRight 956 < bodyLeft 968 / `::before` none / bar 3 px；390 62 px、320 58 px；AFTER 概览 8/8 变化、0 溢出；`compare-summary.json` 104/108 变化 | 无 |
| 概览 Hero 写「3 路镜头有画面」而下方状态带「0 有画面」：待机/idle 镜头被算进「有画面」（**KJ-R72-005**） | v0.37.1：`overview.js` 用 `picture + idle` 拼 Hero；状态带只统计 picture；同一批镜头两处数字矛盾 | v0.37.2：`overviewHealthyCopy()`，idle 不再并入「有画面」；Hero / 状态带 / KPI 副行统一为「有画面 / 等待目标 / 按策略待机」。**入口**：概览 Hero 标题、状态带、KPI 副行 | v0.37.2，同上部署 | 生产 AFTER probe：Hero「3 路等待目标，3 路按策略待机」、徽章「全部健康」、KPI 副行「0 路有画面 · 3 路等待目标 · 3 路按策略待机」、状态带 picture 0 / idle 3 / standby 3；hero_band_consistency match true（双主题）；LAB 混合 2 picture + 1 idle + 3 standby →「2 路有画面，1 路等待目标，3 路按策略待机」；`lensstate_test.mjs` 5 条断言 | 无 |
| 实时墙待机镜头纯黑 + 角标「连接中」无任何说明；默认进 `/live` 把 3 路待机镜头一起按需拨号（**KJ-R72-006**） | v0.37.1：`/live` 默认选全部 6 路（含 3 路 `policy_idle`）；待机 tile 无按需说明，6 s 首帧超时只表现为「连接中 ↔ 重连中」闪烁；BEFORE live 8/8 待机 3 路非直播 | v0.37.2（决策 D1 = 选项 A）：待机 tile 徽章「按需连接」+ 遮罩「按策略待机 · 正在按需连接，首次连接约需十几秒」；超时「连接超时，正在重试（第 N 次）」；首帧到达自动回「直播」；默认选中**活跃优先**（活跃 3 在前、待机 3 在后；已保存选择与 `?lens=` 不重排）。**入口**：实时页（`#/live`）分屏徽章/遮罩与默认选中顺序 | v0.37.2，同上部署 | 生产 AFTER probe：default order active-first true，standby_hint_titles 3、standby_badge_warn 3、standby_err 0；6 s 后 retry 1 条；已保存选择顺序不变且仍有提示；solo `?lens=` 待机镜头有提示；AFTER live 8/8 standby badges [3,3,2,3,2,3,2,3]、hint titles 全 3；LAB 连接中/重试/首帧回直播通过 | 待机相机首次打开实时仍需按需连接十几秒（云端握手固有）；`KJ-R72-001` 观看窗口内失败拨号 WARN 仍在 |
| 回放导出抽屉只写「有效时长」，有缺口时请求范围完全不显示，口径不清（**KJ-R70-008**） | v0.37.1：三格「录像段数 / 预计大小 / 有效时长」；有缺口/截断时脚注被 notes 整句替换，请求范围消失 | v0.37.2：标签改「实际导出时长」；脚注恒显「请求范围 HH:MM:SS–HH:MM:SS · 按整段对齐后实际导出 M:SS」，缺口另起一行「含 N 处录像缺口，已自动跳过无录像区间」。**入口**：回放页（`#/playback`）导出抽屉 | v0.37.2，同上部署 | 生产 AFTER probe：`录像段数 2 段 预计大小 3.49 MiB 实际导出时长 1:19 请求范围 18:32:36–18:37:36 · 按整段对齐后实际导出 1:19 含 1 处录像缺口，已自动跳过无录像区间`（has_actual_label / has_range_footnote / has_aligned_duration / has_gap_note 全 true、has_old_label false、导出按钮 enabled）；LAB 无缺口/有缺口两态通过 | 导出下载逻辑与 `plan` 字段未动 |
| 13 组颜色令牌对对比度低于 WCAG AA 4.5:1（**KJ-R72-007**） | v0.37.1：暗色主按钮白字 3.68、白字 on `--ok` 2.28/3.30、白字 on `--danger` 3.76、浅色 ok 徽章 4.10、浅色 HUD「直播」4.06、`--faint`/surface-3 4.37/4.09、浅色状态带数字 3.30；脚本 46/63 对通过 | v0.37.2：新增 `--accent-solid(-hover)` / `--ok-solid(-hover)` / `--danger-solid` / `--hud-ok-ink` / `--hud-err-ink`，调 `--faint`、亮 `--ok`/`--ok-ink`/`--ok-hover`、HUD 色；使用点改令牌。**入口**：全站按钮、徽章、状态带、HUD | v0.37.2，同上部署 | 生产 AFTER probe 读生产 `tokens.css`：**63/63 PASS**、theme failures dark 0 / light 0、min pair dot ok/surface 7.95/5.02、`tokens_sha256_local_match=true`；`theme_test.mjs` WCAG AA 断言在 CI 运行 | `contrast-legacy-*` 5 项仅对照（不在当前用法） |
| 移动端 25 类控件可点热区小于 44×44（**KJ-R70-007**） | v0.37.1：`.btn.sm` 34、`.btn.icon` 36、`.seg button`/`.chip-btn` 40、`.sw` 38×22、checkbox 16×16、`.select-sm` 30、`.acct-btn` 34、`.ov-band-item` 34、回放日期条 36 等 | v0.37.2：`@media (hover:none)` 下用不占布局的居中 `::after` 扩展或 `min-height:44` 收口到 ≥44×44，视觉密度不变。**入口**：全站移动端控件（顶栏、状态带、实时分屏、回放控制条/日期条、事件多选、设置开关/导航、抽屉关闭等） | v0.37.2，同上部署 | 生产 AFTER probe 390/320 各 28 项全部命中（below_44 []、center_miss []、min hit 43）；LAB 29 项 × 2 视口 ≥43×43；390/320 `scrollWidth-clientWidth=0`；AFTER 108 张 overflow 0 | 少量 8 px 圆点、日历格、表格内 checkbox 未纳入（见 UI 报告） |
| `check_frontend_assets.py` 与 6 份前端 Node 测试未接入 gate/CI；`theme_test.mjs` 在当前树失败（**KJ-R70-009**、**KJ-R71-005**） | v0.37.1：`theme_test.mjs` 4 pass / 1 fail（`selector :root missing`）；node 测试与资产检查未进 `gate.sh` / `ci.yml` | v0.37.2：`block()` 空白容忍 + WCAG AA 断言；`gate.sh` 常驻 `frontend-assets`、`WITH_NODE=1` 跑 `frontend-tests`（缺 node 记 SKIP）；`ci.yml` 增加 `frontend assets` 与 `frontend tests`。**入口**：CI / 本地门禁（无 UI 入口） | v0.37.2，同上部署 | `theme_test.mjs` 6/6 pass；6 套件 **131 pass / 0 fail**；CI run `51930356328`（tag 提交）success；`gate.sh` / `ci.yml` 实际调用 | `gate.sh` 需 `WITH_NODE=1` 才跑 node 测试；本机无 Go/Rust |

- 不产生用户可见变化、如实记录：**KJ-R72-001**（P3，policy_idle 离线相机仅观看窗口按需拨号 WARN）、**KJ-R72-002**（P2，事件详情 404 生产复现，`KJ-R67-007 / KJ-R68-008`）、**KJ-R72-003**（P3，`alerts: segment end went backwards` ×2 复现，`KJ-R68-009`）、**KJ-R72-009 / KJ-R72-010**（P3 UI 文案/语义待定位，OPEN/DEFERRED）、**KJ-R71-002** 旧令牌 401 复现 4 次。
- 未触及：数据库 schema、后端 Go 代码与 API、配置文件、录像/检测逻辑、新页面或一级导航。

## 二、本轮范围与决策

- 范围：① 开工前只读生产健康巡检（v0.37.1）+ BEFORE 108 张生产截图；② UI/UX 深度审查（`runs/r72/ui-optimization-plan.md`）→ 用户确认决策 → 前端 + 门禁实现（`runs/r72/ui-impl-batch1-notes.md`）；③ LAB 隔离容器验收（176 页）；④ 发布 v0.37.2 → 生产部署 → 观察 16.78 min；⑤ AFTER 108 张 + 对比 + 截图 ZIP；⑥ 审计文档归档。
- **决策 D1（用户确认）= 选项 A**：实时墙保留自动按需唤醒，默认选中活跃镜头优先、待机镜头排后，待机分屏明确显示「按策略待机 · 正在按需连接，首次连接约需十几秒」；不改为点击占位（选项 B）。
- 延后不做：CSP 强制（KJ-R70-012）、`share.html` 生产截图（KJ-R70-013）、相机页告警条文案（KJ-R72-009）、设备页「异地」用词（KJ-R72-010）、事件页长列表虚拟化、导出进度/取消、integration 工作流。

## 三、发现：只读健康审查（v0.37.1，2026-12-26）

### 3.1 观察窗口与结论

- 部署启动 `2026-12-26T05:31:18Z` → 快照 `2026-12-26T07:33:09Z`（**121.9 min**）；日志读取至 `07:33:04Z`；BEFORE 采集窗口补充观察 `07:33:09Z → 07:41:31Z`。
- 结论：**未发现 P0/P1 新问题**。**ERROR 0 / panic 0 / HTTP 5xx 0**；WARN 32 全部可归因；业务/DB/资源/CI 健康；本轮登记 **KJ-R72-001（P3）、KJ-R72-002（P2）、KJ-R72-003（P3）**。
- 证据：`runs/r72/prod-baseline.md` / `prod-baseline.json`、`runs/r72/before/verify-before.json`、`runs/r72/before-prod/`；脱敏副本见本目录 `round-72-health-audit.json`。

### 3.2 巡检结果（摘要）

| 维度 | 结果 |
| --- | --- |
| 容器 / 运行态 | `running` / `healthy`；`RestartCount=0`；OOMKilled=false；`kanjia:v0.37.1`（`sha256:fe1f42759e6d…`）运行；回滚 `kanjia:v0.37.0` 在；`docker ps -a` 另有 3 个历史无关容器（未触碰） |
| 日志聚合 | `docker logs --since 2026-12-26T05:31:18Z --timestamps kanjia`，615 行：INFO 583 / **WARN 32** / **ERROR 0** / DEBUG 0；panic 0；HTTP 仅 401×2，**无 404、无 5xx**；关键词 timeout/stuck/busy/corrupt/no space/broken pipe/context canceled/refused/reset by peer/panic/not found 全 0 |
| 业务 / API | 11 个只读 GET 全 200；`/api/health` ok=true、uptime 7308 s、last_restart planned（12-25 23:14 v0.37.0，非本轮）；`/api/version` v0.37.1 / 64dadc1；C1/C2 `online=true` `policy_idle=false` `running=true` `record_subs=1` `reconnects=0`；**C3/C4/C5 `policy_idle=true` `online=false` `running=false` `record_subs=0` `reconnects=0`**；open 告警 0；lens-states C3/C4/C5 `policy_idle`/`record_off`；AI ready（infer_ok 5524 / infer_fail 0，latency 66 ms）；faces persons 3 / faces 34 / queue pending 0；4 块盘 health passed、reallocated 0、pending_sectors 0 |
| DB / 存储 | `quick_check=ok`、`journal_mode=wal`、`foreign_key_check=0`、27 表；DB 20,598,784 B / **WAL 131,872 B**（R71 部署后 93.56 MB，本轮重启已 checkpoint 到低位）/ shm 163,840 B；counts cameras 5 / lenses 6 / segments 7512 / events 29023 / persons 3 / faces 34 / face_labels 3 / alerts 65 / users 1；`/api/storage` recordings writable、free 907 GB（90.7%）、days_left 408、capacity_paused=false；clips pending 0 / failed 789（recoverable 789） |
| 录像 | 近 1 h **41 段 / 96,050,478 B**；0 error 段 / 0 open 段；最新 3 路 × 2 段 ffprobe **6/6 可播**（HEVC 2560×1440 + opus，15.5–23.1 s，1.27–3.86 MB） |
| 资源 | CPU 129.93% → 118.49% → 111.42%（3 次采样）；mem 1.49–1.56 GiB / 15.35 GiB；PIDs 187；容器进程 kanjiad 1 + **ffmpeg 3** + ffprobe 0；宿主机 load 0.82/1.30/1.54、mem available 4,525–4,603 MB、uptime 27 天；`/vol5` 9%；无 OOM |
| CI / Release | 最近 5 条 run 全部 success（最新 ci `51909362398` `71cef84`，06:29:19Z→06:37:55Z）；最新 Release `v0.37.1`；无新失败 |

### 3.3 WARN 归因（32 条 / 121.9 min）

| 指纹 | 条数 | 首 → 末（UTC） | 归因 |
| --- | ---: | --- | --- |
| `miss: lens disconnected lens=camera-4/lens-1 err="dial: cs2: no cloud relay servers returned"` | 22 | 05:51:39.925 → 07:13:03.963 | **KJ-R72-001**：policy_idle 离线 C4 仅在观看窗口内按需拨号（05:51–05:55 8 条 = 8 个 AFTER 截图 live 上下文，~35 s 间隔；07:12:19–07:13:03 14 条 / 42 s，一次实时页观看，attempt 1/2 交替 ~3 s）；无观看者 0 条 → 非 KJ-R69-006 回归 |
| `decode: dropped concealment frames` | 3 | 05:31:35 → 05:31:38 | 良性（启动解码） |
| `decode: queue full, waiting for a keyframe` | 3 | 05:35:15 → 06:05:46 | 良性（解码队列） |
| `auth: validate failed path=/api/system/info` | 2 | 07:12:12.211 → 07:12:12.223 | KJ-R71-002 模式：旧/过期令牌 401（与下条同毫秒）；7 s 后一次实时页观看 |
| `http method=GET path=/api/system/info status=401 err="invalid or expired token"` | 2 | 07:12:12.211 → 07:12:12.223 | 同上 |

### 3.4 本轮新发现（KJ-R72-001..003）与历史复现

| ID | 标题 | 严重度 | 证据等级 | 状态与说明 |
| --- | --- | --- | --- | --- |
| KJ-R72-001 | policy_idle 离线相机（camera-4）观看窗口内按需拨号，~3 s 重试并打 WARN（42 s 内 14 条；无观看者 0 条） | P3 | 生产确认 | OPEN（观察）；非 KJ-R69-006 回归；建议日志限频/降级或实时页不对不可达待机相机自动拨号 |
| KJ-R72-002 | 事件详情 404 复现（event_id=29033，max_id=29032，visible_read=false visible_write=true） | P2（草拟 P2/P3，待 lead 裁决） | 生产确认 | OPEN（复现 KJ-R67-007 / KJ-R68-008）；根因候选：详情读连接快照落后于写句柄（`s.db` 连接池 4 vs `wdb` 单连接），未修 |
| KJ-R72-003 | 告警评估读到过期段结尾 `alerts: segment end went backwards` ×2 | P3 | 生产确认 | OPEN（复现 KJ-R68-009）；`internal/runtime/alerts.go:409-433`；`settleSegmentEnd` 拒绝过期读，未误 raise 告警 |
| KJ-R71-002 复现 | 旧令牌 401 | P3 | 生产确认 | OBSERVING（非缺陷）；R72 共 4 次：07:12:12Z×2、07:37:07Z×1、10:02:42Z×1 |

- **KJ-R72-002 证据**：07:38:20.401Z WARN `event detail not found event_id=29033 max_id=29032 visible_read=false visible_write=true write_checked=true read_tx=true read_err="" write_err=""`；同毫秒 `GET /api/events/29033 404 err="store: not found"`；event 29033 创建 07:38:12.330Z（motion，camera-2/lens-2），clip 07:38:23.256Z ready，DB 行存在（clip_status=ready）；源码 `internal/httpapi/handlers_event_get.go:80-101`（logEventDetailMiss）、`internal/store/events_diag.go:34-82`（DiagnoseEventLookup）、`internal/store/events.go:913`（GetEvent）、`internal/store/store.go`（db.SetMaxOpenConns(4) / wdb）。采集副作用：3 条非预期 404（`/api/events/29033`、2×`/clip`）+ 4 条已知 thumb 404 + 6 条 console error，0 pageerror、0 overflow。
- **KJ-R72-003 证据**：07:39:58.009Z 与 07:41:27.990Z 两条 WARN（camera-2/lens-2），`read_end_ms=1798269215462`（~26 min 前）vs `seen_end_ms=1798270702372`；`internal/runtime/alerts.go:409-433`（WARN 在 426 行，条件 `end < prev && nowMS-end > alertGapGrace`）。

### 3.5 BEFORE 采集窗口异常（07:33:09Z–07:41:31Z）

- 301 行：INFO 281 / WARN 20；HTTP 401×1、404×7。
- WARN：按需拨号 8（KJ-R72-001）、thumb 404 4（已知）、`alerts: segment end went backwards` 2（KJ-R72-003）、clip 404 2、`auth: validate failed` 1、clip 401 1、`event detail not found` 1、event 404 1（KJ-R72-002）。
- BEFORE 108/108 采集成功：overflow 0 / body 0 / pageerror 0 / console 6 / HTTP 非预期 3（+ 预期 thumb 404 3）；全部由 event 29033 404 引起，0 数据丢失。

## 四、改动清单（v0.37.2）

### 4.1 决策

- **D1 = 选项 A**：实时墙保留自动按需唤醒；默认选中活跃镜头优先、待机镜头排后（数量不变）；待机分屏显示按需连接说明与重试次数；已保存选择与 `?lens=` 不重排。

### 4.2 产品提交（均在 `main`）

| 提交 | 标题 | 文件 / 行数 | 要点 |
| --- | --- | --- | --- |
| `864bd41c421449be24f614802d3408df3b5a43e7` | `feat(web): WCAG AA contrast tokens, overview row fix and 44px touch targets` | 8 文件，+241 / −45 | `tokens.css` 新令牌与调整；`components.css` / `layout.css` / `share.css` / `v-admin.css` / `v-events.css` / `v-monitor.css` / `v-playback.css` 使用点与 `@media (hover:none)` 热区；概览行 `.ov-recent-list .ov-ev-row` 强制 row + `::before{display:none}` |
| `aa06d4977f67912f5bf5766236ea4d5361061d60` | `feat(web): live standby on-demand hints, active-first default selection and unified overview/export copy` | 5 文件，+289 / −47 | `lensstate.js` 新增 `overviewHealthyCopy` / `liveStandbyIDs` / `liveDefaultSelection` / `liveTileConnectHint`；`views/live.js`、`views/overview.js`、`views/playback.js`；`sw.js` `CACHE_REV=r72-v1` + `share.css` |
| `1668fc9b7e55d6173ab90a789177404c80a177d3` | `test(web): fix theme block parser, add contrast/standby tests and wire frontend gates` | 4 文件，+275 / −4 | `theme_test.mjs` `block()` 空白容忍 + WCAG AA 断言；`lensstate_test.mjs` +13 断言；`gate.sh` 常驻 `frontend-assets`、`WITH_NODE=1` 跑 `frontend-tests`；`ci.yml` 两步 |

### 4.3 实现要点

- **概览**：`.ov-recent-list .ov-ev-row` 强制 `flex-direction: row` 并清 `.ev-card::before`；状态带数字改 `-ink` 令牌；`overviewHealthyCopy(counts, totalLenses)` 统一 Hero / 状态带 / KPI 副行词表（有画面 / 等待目标 / 按策略待机）。
- **实时**：`liveStandbyIDs(healthBody, lensCams)` 只读 `/api/cameras/health` 的 `policy_idle`（失败→空集）；`liveDefaultSelection(ids, standbyIDs, limit)` 活跃在前、待机在后；`liveTileConnectHint(t)` 产出徽章+遮罩文案（connecting / live+bytes=0 →「正在连接画面…」；standby →「按策略待机 · 正在按需连接，首次连接约需十几秒」+ 徽章「按需连接」warn；reconnecting →「连接超时，正在重试（第 N 次）」）；`views/live.js` 一次性拉 health（5 s 超时、cleanup abort、失败静默回退），`tileHTML` 增加 `.offline-t` / `.offline-d`，首帧到达自动恢复「直播」。
- **回放导出**：标签「实际导出时长」；脚注恒显「请求范围 HH:MM:SS–HH:MM:SS · 按整段对齐后实际导出 M:SS」；缺口/截断另起一行追加；不改 `plan` 字段与下载逻辑。
- **对比度**：`tokens.css` 新增 `--accent-solid(-hover)`、`--ok-solid(-hover)`、`--danger-solid`、`--hud-ok-ink`、`--hud-err-ink`；`--faint` 暗 `#8896aa` / 亮 `#5a6675`；亮 `--ok` `#15803d`、`--ok-ink` `#166534`、`--ok-hover` `#166534`；HUD `--media-hud-ok/warn/info` 加深（按白画面最坏情况）。
- **触控**：`@media (hover:none)` 下 `.btn` / `.chip-btn` / `.pw-eye` / `.acct-btn` / `.ov-band-item` / `.ev-tab-btn` / `.cam-gap-more>summary` 用居中 `::after{max(100%, var(--tap))}` 扩展；`.seg button`、`.pop-item`、`.set-nav`、`.sw`（label 行）、`.chk`（label）、`.field.inline`、`.select-sm`、`.tile .ctl .btn`（胶囊内 44）、`.daystrip button`、`.ev-type-seg .chip-btn`、`.ev-band-item`、`.ev-pick-wrap`（44×44）、`.ws-topbar .seg button`、`.ws-tl-zoom button`、`.lv-bar .seg button` 用布局 min-height/min-width；`.tile .ctl` 胶囊 50 px + 内部横向滚动。
- **门禁**：`theme_test.mjs` `block()` 容忍选择器与 `{` 之间空白并支持转义，新增 WCAG AA 令牌对断言；`lensstate_test.mjs` 新增 `overviewHealthyCopy` 5 条 + 待机/实时提示 8 条；`gate.sh` 第 52 行常驻 `frontend-assets`、第 66 行 `WITH_NODE=1` 跑 `frontend-tests`（缺 node 记 SKIP）；`ci.yml` 增加 `frontend assets`（L92）与 `frontend tests`（L98）。
- **PWA**：`sw.js` `CACHE_REV="r72-v1"`；`SHELL_ASSETS` 加 `/assets/css/share.css`。

### 4.4 测试

- **Node**：6 套件 **131 pass / 0 fail**（lensstate 68 / player 7 / coordinator 17 / workbench 6 / workspace 27 / theme 6；修复前 116 pass / 1 fail）。
- **对比度脚本**：当前实际用法 63 对，修复前 46/63 pass（17 FAIL）→ 修复后 **63/63 PASS**、theme-pair failures dark 0 / light 0；legacy 11 对仅对照（6 pass / 5 fail，5 项不在当前用法）。
- **静态**：`check_js_syntax` 32 files 0 problems；`check_js_imports` 31 files / 211 exported 0 problems；`check_frontend_assets` OK（186 CSS tokens, 9 stylesheets）；`check_encoding` 1043 files 0 problems。
- **Go**（Docker `golang:1.26-bookworm`，GOMODCACHE 挂载）：`go build ./...`、`go vet ./...`、`go test -count=1 -p 2 ./internal/web/... ./internal/httpapi/...` 全部 ok。
- **LAB 浏览器验收**（隔离容器 `kj-r72-lab`，合成数据，已清理；`runs/r72/verify-local/summary.md`）：4 视口 × dark/light × 21 页（含登录）= 8 组合 / **176 页面访问**，0 失败，175.4 s；`documentElement/body scrollWidth-clientWidth=0` 全过；console 错误 0、pageerror 0、意外 HTTP≥400 0、hard-clipped 0；预期 lab-only 失败请求 16；触控 29 项 × 2 视口 ≥43×43（`settings small select` 该页无此控件）。

### 4.5 门禁与 CI

- 本地：`check_js_syntax.py`、`check_js_imports.py`、`check_frontend_assets.py`、`check_encoding.py`、对比度脚本 63/63、6 份 node 测试 131/0、Go build/vet/test、`check_secrets.py --staged` 均通过。
- CI（GitHub Actions `ci` 工作流）：

| 提交 | run id | 结果 |
| --- | --- | --- |
| `af222f4`（tag 提交） | `51930356328` | success（09:48:03Z → 09:55:10Z） |
| `8be8b8a`（资产表回填，docs-only） | `51931611340` | success（10:23:03Z；首次 docker job 因 Docker Hub 502 失败，`gh run rerun --failed` 后通过） |

- Integration workflow：**NOT RUN**。

## 五、验证汇总（静态 / Node / Go / LAB）

见 4.4：静态 5 项通过（含编码 1043 文件 0 问题）、对比度 63/63、Node 131/0、Go build/vet/test ok、LAB 176 页 0 失败、CI `51930356328` success。生产验证见第六、七节。

## 六、发布与部署

### 6.1 发布（GitHub Release v0.37.2）

- tag：annotated `v0.37.2` → `af222f43550ee1597342ff4dc9e4388f1b879e85`（`docs: round 72 release notes, changelog, readme and feature map`，含 `docs/release-notes-v0.37.2.md`、`CHANGELOG.md`、`README.md`、`docs/ui-feature-map.md`）；回填提交 `8be8b8af25220d34408dd96581416aa4c2097b33`（release notes 资产表）。
- Release workflow run `51931146125` success（09:55:31Z → 09:58:43Z），publishedAt `2026-12-26T09:58:39Z`；7 项资产；GitHub Release 正文与 `docs/release-notes-v0.37.2.md` 逐字节一致（经 REST API 回填并验证）。

| 资产 | 字节 | sha256 |
| --- | ---: | --- |
| `kanjiad-linux-amd64` | 22,801,136 | `7fb3d7121be9c0ccf0b830b6df265fb7136551a058aa99cc6d2e5636706e5362` |
| `kanjiad-linux-amd64.sha256` | 86 | — |
| `kanjia-media-core-linux-amd64` | 1,026,336 | `da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| `kanjia-media-core-linux-amd64.sha256` | 96 | — |
| `kanjia-image-v0.37.2.tar` | 215,137,280 | `2ad8bcd0b3a895de5a8cfc6c2e8e37523a6bac4bd024dc8ad6359c4da0552dc4` |
| `kanjia-image-v0.37.2.tar.sha256` | 83 | — |
| `kanjia-image-v0.37.2.manifest.json` | 897 | `e1c050acb109a72ee3a9e12b633f21bfa89574dcd0c1ecd463740ea80e9370c1` |

- 身份校验（三件套）：manifest `commit=af222f4`（= tag commit）、`version=kanjia v0.37.2 (af222f4) linux/amd64 go1.26.12`、`in_image_binary=14d07fe415d52fb628e1cd79706c7af0e680318489bb6f935d0df402cac03226`；生产镜像内 `/opt/kanjia/kanjiad` sha256 与 `-version` 均与 manifest 一致；rust helper `da464fcb…` 一致；镜像 tar 两端 sha256 一致 `2ad8bcd0…`。
- 已知差异：runner image id `sha256:53d27e8bbfb8b9e8be59d4054b5f083ee30f6106c3c4eacb3c03707e9ca89a05` vs 生产 `sha256:7dccb6ec7d37e775a9cd71b242e5714ebf419c75c1c9bcff3db0a0cb46414c71`（跨守护进程不同，已知）；独立发布二进制 22,801,136 B vs 镜像内 22,796,848 B 差 **4,288 B**（同 R71，同类已知，生产按 manifest `in_image_binary` 校验）。

### 6.2 部署前

- 生产 v0.37.1（`kanjia:v0.37.1` `sha256:fe1f42759e6d…`，healthy，RestartCount=0，`KANJIA_TAG=v0.37.1`）。
- 只读基线（09:45:34Z）：5 相机 6 镜头；C1/C2 online/running/record_subs=1；C3/C4/C5 `policy_idle=true` online=false running=false reconnects=0；open 告警 0；WARN 363（自 05:31:18Z：`alerts: segment end went backwards` 313、`miss: lens disconnected` 30、`http` 10、`decode: dropped concealment` 3、`decode: queue full` 3、`auth: validate failed` 3、`event detail not found` 1）；ERROR 0；WAL 16,990,912 B；DB 20,598,784 B；segments 7643 / events 29198。
- `deploy_guard.py pre`：**0 failures**；`--backup --require-fresh-backup` 生成 `bk-20261226-180117-v0.37.1`（20,971,520 B，restore_ready，freshness OK age_ms 4116）；baseline `runs/r72/release-deploy/deploy-baseline.json`（counts cameras 5 / lenses 6 / segments 7667 / events 29222 / persons 3 / faces 34 / labels 3）。

### 6.3 部署

- 镜像 tar 上传 `/tmp/kanjia-image-v0.37.2.tar`（215,137,280 B，39.7 s），远端 sha256 一致 → `docker load` → 生产 `kanjia:v0.37.2` `sha256:7dccb6ec7d37…`。
- 备份 `.env` 与 `docker-compose.yml`，写 `KANJIA_TAG=v0.37.2`，`docker compose up -d --no-build`。
- 启动 `2026-12-26T10:02:36.662084974Z`（18:02:36 +08:00）；running/healthy，RestartCount=0；`/api/version` = v0.37.2 / af222f4；前端实际提供 `tokens.css`（`--accent-solid` / `--hud-ok-ink`）、`lensstate.js`（`liveTileConnectHint` / `liveStandbyIDs` / `overviewHealthyCopy`）、`sw.js`（`CACHE_REV = "r72-v1"`、`share.css`）、`playback.js`（「实际导出时长」）；`/api/cameras/health` 相机项均带 `policy_idle`（3 台 true）。
- `deploy_guard.py post --expect-version v0.37.2`：10:03Z 首次与 10:19Z 观察末各一次，均 **0 failures**（running version、binary sha、DB integrity、cameras/persons/faces/labels 5/3/34/3 保留、无空库 bootstrap、无新 ERROR、3 路录像镜头 PASS_IDLE、coverage parity PASS、event clip queue pending=0）。

### 6.4 部署后观察（10:02:36Z → 10:19:23Z，16.78 分钟）

- 日志（`docker logs --since 2026-12-26T10:02:36Z`，119 行）：**INFO 114 / WARN 5 / ERROR 0**；panic 0；HTTP 5xx 0、4xx 1。

| 指纹 | 升级前（自 05:31:18Z，4h14m，363 条） | 升级后 16.8 分钟（5 条） | 归因 |
| --- | ---: | ---: | --- |
| `alerts: segment end went backwards` | 313 | **0** | 已知 KJ-R68-009（R72 已登记 KJ-R72-003） |
| `miss: lens disconnected` | 30 | **0** | 观看窗口内按需拨号（KJ-R72-001；窗口内无观看者） |
| `http`（4xx） | 10 | **1** | 10:02:42Z `GET /api/events/stream` 401 `invalid or expired token`（重启后旧令牌 SSE 重连，KJ-R71-002 模式） |
| `auth: validate failed` | 3 | **1** | 同上，同一次请求 |
| `decode: dropped concealment frames` | 3 | **3** | 良性（重启后首帧） |
| `decode: queue full, waiting for a keyframe` | 3 | **0** | — |
| `event detail not found` | 1 | **0** | 已知 KJ-R68-008 模式，窗口内未复现 |

- 现场只读拉流 `GET /api/live/camera-1/lens-1?codec=hevc`：读 393,216 B 后断开，HTTP 200，首字节 1.64 s，7.23 s；`live: session start` 2 条 / `session end` 1 条；`live: ffmpeg output` WARN 0；`counts ... context canceled` WARN 0；无 `first administrator created`、无 panic。
- 业务健康（10:19:09Z）：`/api/version` v0.37.2 / af222f4；`/api/health` ok=true（uptime 994 s）；C1/C2 online=true/policy_idle=false/running=true/record_subs=1/reconnects=0；**C3/C4/C5 policy_idle=true、online=false、running=false、record_subs=0、reconnects=0**；`/api/alerts?open=1` **0**；lens-states C3/C4/C5 `policy_idle`/`record_off`，录像镜头 `stream_available`/`idle_by_mode`（`ai_targets`）；live C1/C2 running=true，C3/C4/C5 running=false；pipeline 3 路有帧（stale=none）。
- 录像：部署后新增 **27 段**（camera-1/lens-1 19、camera-2/lens-1 3、camera-2/lens-2 5）；近 60 分钟 67 / 15 / 22 段全部 closed；最新已关闭 6/6 ffprobe 可播（HEVC 2560×1440 + opus，16.2–29.1 s，1.81–3.50 MB）。
- AI / 人脸：`/api/ai/status` enabled/ready/model_ready=true，runtime 1.32.0，provider cpu；`/api/faces/status` enabled/ready=true，persons 3、faces 34、queue pending 0。
- DB：`quick_check` ok；segments 7697（baseline 7667）、events 29257（29222）、cameras 5、lenses 6、persons 3、faces 34、face_labels 3（无减少）；WAL 19,508,232 B（基线 16,990,912）、DB 20,983,808 B（基线 20,598,784）、shm 65,536。
- 资源：CPU 99.60%（单次采样）、内存 1.679 GiB / 15.35 GiB（10.94%）、PIDs 185；ffmpeg 3；load 1.47/2.00/1.87；RestartCount 0；磁盘 `/vol5` 845 GB 可用（10%）。

### 6.5 回滚与清理

- 回滚：`KANJIA_TAG=v0.37.1 docker compose up -d --no-build`（`kanjia:v0.37.1` 仍在生产）；`kanjia:v0.37.0` 更旧回滚保留；无 schema 变更，数据目录不用回退。
- 生产清理：删除 `/tmp/kanjia-image-v0.37.2.tar`（215,137,280 B）；**未删任何旧镜像**（保留 `kanjia:v0.37.2` / `kanjia:v0.37.1` / `kanjia:v0.37.0`）；`docker system df` Images 13 / 14.63 GB、Build Cache 875 / 10.19 GB（未清理）；未用任何 prune。
- 本机清理：删除 `runs/r72/release-deploy/release/kanjia-image-v0.37.2.tar`（215,137,280 B）与 `__pycache__`；LAB 容器 `kj-r72-lab` 与 `runs/r72/verify-local/data`、`bin` 已删；保留 `runs/r72/` 证据与发布二进制（22,801,136 B + 1,026,336 B），均 gitignored。

## 七、BEFORE / AFTER 生产截图与对比

### 7.1 采集

| 项 | BEFORE | AFTER |
| --- | --- | --- |
| 版本 | v0.37.1（`64dadc1`） | v0.37.2（`af222f4`） |
| 时间（UTC） | 2026-12-26T07:36:37Z → 07:41:29Z（4m52s） | 2026-12-26T10:28:54Z → 10:33:53Z（4m59s） |
| 张数 | 108/108 | 108/108 |
| 视口/主题 | 4 视口（1440×900 / 1024×768 / 390×844 / 320×568）× dark/light × 15 页 | 同左 |
| 异常 | overflow 0 / body 0 / pageerror 0 / console 6 / HTTP 非预期 3（+ 预期 thumb 404 3） | overflow 0 / body 0 / console 0 / pageerror 0 / HTTP 0 / expected 0 |
| open 告警 | 0 | 0 |
| 目录 | `runs/r72/before-prod/`（9,430,437 B） | `runs/r72/after-prod/`（9,287,502 B） |

- AFTER PNG 校验通过（108 张、0 缺失/0 坏图/0 孤儿）；泄露扫描 0（`verify-after.json`：`leaks {summary:{}, log:{}, probe:{}}`、`problems []`）；UI 版本徽章 `v0.37.2`。
- BEFORE 异常全部来自 event 29033 404（KJ-R72-002）+ 4 条已知 thumb 404；部署后窗口未复现。

### 7.2 AFTER UI 变化确认（`runs/r72/after/probe-ui.json`）

- **概览**：`ov-hero tone-ok`；Hero「3 路等待目标，3 路按策略待机」/ 徽章「全部健康」/ 摘要「3 路等待目标（按策略预缓冲，非故障） · 3 路按策略待机（未取流，非故障）」；KPI 副行「0 路有画面 · 3 路等待目标 · 3 路按策略待机」；状态带 all 6 / picture 0 / idle 3 / standby 3 / offline 0；镜头卡 3 idle（等待目标（策略））+ 3 standby（按策略待机）；recent row 1440 双主题 70 px / row / 96×54 / `::before` none / bar 3 px，390 62 px、320 58 px；hero_band_consistency match true（双主题）。
- **实时**：默认顺序活跃 3 在前、待机 3 在后（active_first true）；standby_hint_titles 3、standby_badge_warn 3、standby_err 0；6 s 后 retry 1；已保存选择顺序不变；solo `?lens=` 待机镜头有提示；AFTER live 8/8 standby badges [3,3,2,3,2,3,2,3]、hint titles 全 3。
- **导出**：`录像段数 2 段 预计大小 3.49 MiB 实际导出时长 1:19 请求范围 18:32:36–18:37:36 · 按整段对齐后实际导出 1:19 含 1 处录像缺口，已自动跳过无录像区间`。
- **对比度**：63/63 PASS；min pair dot ok/surface 7.95/5.02；生产 tokens.css sha256 与本地一致。
- **触控 / 溢出**：390 与 320 各 28 项全部命中（min hit 43、below_44 []）；overview/live/playback/events/settings-rec 的 doc/body 溢出均 0。
- **浏览器事件**：console 0 / pageerror 0 / http 0。
- `/api/cameras/health`：5 相机，`policy_idle` true 3 / false 2 / 缺失 0；C1/C2 online=true；C3/C4/C5 policy_idle=true、online=false、running=false。`/api/alerts?open=1` = 0。

### 7.3 对比（`runs/r72/after/compare-summary.json`，生成 2026-12-26T10:36:38Z）

- 同名集合 108/108；`matrix_identical_to_r71=true`；**104/108 sha256 变化，4 未变**（offline 4 张）。
- `by_page`：除 offline 0/4 外全部 8/8（event-detail 4/4、login 4/4）变化；8 条 heading diff 全在 overview（Hero 文案由「3 路镜头有画面，3 路按策略待机」→「N 路有画面，M 路等待目标，3 路按策略待机」/「3 路等待目标，3 路按策略待机」）；field diffs 117。
- 配对图：`before-after/<viewport>-<theme>-<page>-before.png / -after.png`（104 对，208 张，字节级复制自生产 before/after 原图）；像素差异 104 张（阈值 8/通道）。
- 变化归因：v0.37.2 UI 改动（概览行与 Hero/状态带文案、实时待机提示与活跃优先、导出抽屉文案、对比度令牌、44 px 触控）+ 常规数据漂移（事件列表、图表、uptime、实时帧、回放时间轴、相机缩略图）。

### 7.4 截图 ZIP

| 项 | 值 |
| --- | --- |
| 文件 | `docs/audits/round-72/KANJIA-UI-ROUND-72-v0.37.2.zip` |
| 大小 / sha256 | 35,804,947 B / `72aa815ea1e48844013a280b8e9d41da57a3e81f07ec08ea797d68d57bf6ecea` |
| 条目 / PNG | 434 entries / 424 PNG（108 BEFORE + 108 AFTER + 208 配对副本 / 104 对） |
| 结构 | `production/before/`（108）、`production/{desktop,mobile,tablet,mobile320}/`（108 AFTER）、`before-after/`（208）、`production/{before,after}-summary.json`、`alerts-open-before.json`、`compare-summary.json`、`pixel-diff-summary.json`、`probe-ui.json`、`laboratory/README.md`、`screenshot-index.json`（424 条）、`README.md`、`SHA256SUMS`（433 成员） |
| 校验 | `testzip ok`、`sums_ok True`、`redacted_all True`、`blurred_total 293`、leak hits 0、`problems []`；构建 10:37:19Z |
| 入库 | 不入库（`.gitignore`：`docs/audits/round-*/KANJIA-UI-*.zip`）；交付所有者，删后不可恢复 |

## 八、登记册摘要

- 新增 **KJ-R72-001..010**：生产观察 3 条（KJ-R72-001 P3 OPEN、KJ-R72-002 P2 OPEN、KJ-R72-003 P3 OPEN）；UI/工程 5 条已在 v0.37.2 修复（KJ-R72-004 概览行、KJ-R72-005 Hero 口径、KJ-R72-006 实时待机、KJ-R72-007 对比度、KJ-R72-008 PWA 缓存）；UI 待定位 2 条（KJ-R72-009 相机页告警条、KJ-R72-010 设备页「异地」用词，P3 OPEN/DEFERRED）。
- 更新既有：**FIXED（v0.37.2）** KJ-R70-007、KJ-R70-008、KJ-R70-009、KJ-R71-005；**复现更新** KJ-R67-007 / KJ-R68-008（→ KJ-R72-002）、KJ-R68-009（→ KJ-R72-003）、KJ-R71-002（4 次）；数据回填 KJ-R61-006、KJ-R62-006、KJ-R65-007、KJ-R65-009、KJ-R66-003、KJ-R67-006、KJ-R69-005、KJ-R69-006、KJ-R69-007、KJ-R70-010、KJ-R70-011、KJ-R71-001、KJ-R71-003、KJ-R71-004。
- 历史条目 R53–R71 全部沿用（见 `AUDIT-ROUND-72.md` 第一节）。

## 九、残余风险与未做项（NOT_RUN）

- **KJ-R72-002（P2）**：事件详情 404 仍可复现（根因候选：读快照落后写句柄）；用户可见首条事件详情 404。建议下一轮优先修（含 Go 测试），并同时关闭 KJ-R67-007 / KJ-R68-008。
- **KJ-R72-003（P3）**：`alerts: segment end went backwards` 仍可复现；未造成错误告警；建议与 KJ-R72-002 一起查读一致性。
- **KJ-R72-001（P3）**：观看窗口内不可达待机相机按需拨号失败 WARN 仍会刷（~3 s/条）；仅日志噪声；可限频/降级。
- **KJ-R72-009 / KJ-R72-010（P3）**：相机页告警条文案（可能涉及真实录像缺口判定）与设备页「异地」用词待定位。
- **320 px 回放页 `#wsLocState` 徽章裁切**：既有行为，未处理（doc/body 溢出仍 0）。
- **架构债**：integration 工作流未纳入发布门禁；CSP 仍 Report-Only（KJ-R70-012）；`share.html` 未采集（KJ-R70-013）；`gate.sh` 的 node 测试需 `WITH_NODE=1`；本机无 Go/Rust（Go 门禁用 Docker）。
- **NOT_RUN**：Integration workflow；Safari / Firefox 与真实移动设备；屏幕阅读器；真实触摸手势；200% 缩放；CSP 强制模式；`share.html` 生产截图。

## 十、清理记录

- **生产（只读阶段）**：无生产写入、无生产清理。
- **生产（v0.37.2 部署后）**：删 `/tmp/kanjia-image-v0.37.2.tar`；未删旧镜像（保留 v0.37.2 / v0.37.1 / v0.37.0）；`docker system df` Images 13 / 14.63 GB、Build Cache 875 / 10.19 GB 未变；未 prune；`/vol5` 10%。
- **本机**：删 `runs/r72/release-deploy/release/kanjia-image-v0.37.2.tar`（215,137,280 B）、`__pycache__`、LAB 容器 `kj-r72-lab` 与 `runs/r72/verify-local/{data,bin}`；保留 `runs/r72/` 全部证据（gitignored）。
- **审计目录**：`docs/audits/round-71/` 已在本轮收尾阶段整体从本地移除（5 个入库文件在 git；截图 ZIP 被 `.gitignore` 忽略、所有者已收到）；保留 `docs/audits/MEDIA-PIPELINE-BASELINE.md` 与 `docs/audits/README.md`；`docs/audits/round-72/` 共 **6 个文件**（≤10，见第十一节）。

## 十一、交付物

| 文件 | 大小 | 入库 | 说明 |
| --- | ---: | --- | --- |
| `docs/audits/round-72/ROUND-72-REPORT.md` | 本文件 | 是 | 主报告 + 唯一 `NEW SESSION HANDOFF` |
| `docs/audits/round-72/AUDIT-ROUND-72.md` | — | 是 | 统一登记册（沿用 R53–R71 + 本轮 KJ-R72-001..010） |
| `docs/audits/round-72/UI-UX-ROUND-72.md` | — | 是 | UI/UX 审计（R72 发现/修复/对比度 63/63/触控 44px/概览 70px/Hero/待机/导出/BEFORE-AFTER/残留） |
| `docs/audits/round-72/round-72-health-audit.json` | 17,146 B | 是 | 开工前 v0.37.1 只读基线 + 部署后 v0.37.2 观察关键数字（脱敏） |
| `docs/audits/round-72/round-72-v0.37.2-evidence.json` | 60,831 B | 是 | v0.37.2 修复/发布/部署/BEFORE-AFTER/ZIP 摘要（脱敏） |
| `docs/audits/round-72/KANJIA-UI-ROUND-72-v0.37.2.zip` | 35,804,947 B | 否（gitignore） | BEFORE/AFTER 生产截图包（434 entries / 424 PNG） |

- 文档提交：本次收尾提交（`docs: round 72 audit report, registry and UI/UX review`，见 `git log -1`）；CI：本提交触发的 `ci` workflow（push 后自动运行）。
- 源码门禁：本地静态/Node 131/对比度 63/63/Go/LAB 176 页与 CI `51930356328` 均通过（见 4.4/4.5）；Integration NOT RUN。
- 实际 HEAD 以 `git log -1` / `git status --short` 为准，工作树干净。

## NEW SESSION HANDOFF

### 1. 仓库与提交

- 仓库 `slowalker-uhi/kanjia`（GitHub），分支 `main`；发布/部署时 `main` HEAD = `8be8b8af25220d34408dd96581416aa4c2097b33`（`docs: backfill the v0.37.2 release notes asset table`）；Round 72 收尾 docs 提交见 `git log -1`（= `origin/main`）；工作树干净，无未提交/未推送工作。
- 最新产品 tag **`v0.37.2`** → `af222f43550ee1597342ff4dc9e4388f1b879e85`（`docs: round 72 release notes, changelog, readme and feature map`）；回填提交 `8be8b8af25220d34408dd96581416aa4c2097b33`。
- v0.37.2 产品提交：`864bd41c421449be24f614802d3408df3b5a43e7`（`feat(web): WCAG AA contrast tokens, overview row fix and 44px touch targets`）、`aa06d4977f67912f5bf5766236ea4d5361061d60`（`feat(web): live standby on-demand hints, active-first default selection and unified overview/export copy`）、`1668fc9b7e55d6173ab90a789177404c80a177d3`（`test(web): fix theme block parser, add contrast/standby tests and wire frontend gates`）。
- 上一 tag **`v0.37.1`** → `64dadc1b24f0b83d8fc66b0f1e70162c12632364`（产品提交 `c41d57e`）= 回滚基线；更旧 `v0.37.0`（`e2874e2`）。
- Round 72 docs 提交：初始只读归档见 `git log --grep 'round 72'`；收尾 `docs: round 72 audit report, registry and UI/UX review`（见 `git log -1`）；不另做 run id 回填提交。

### 2. 生产

- 主机地址/SSH 凭据在 `~/.kanjia/prod.env`（`KANJIA_HOST/KANJIA_USER/KANJIA_SSH_PASS`，不入库）；Web 管理员口令在 `C:/Users/nick/Documents/micamera/kanjia-access.txt`（不入库）。
- 容器 `kanjia`，镜像 **`kanjia:v0.37.2`** `sha256:7dccb6ec7d37e775a9cd71b242e5714ebf419c75c1c9bcff3db0a0cb46414c71`；started `2026-12-26T10:02:36.662084974Z`，**RestartCount=0**，`running/healthy`；`/api/version` = `v0.37.2` / `af222f4`；`-version` = `kanjia v0.37.2 (af222f4) linux/amd64 go1.26.12`；镜像内 `/opt/kanjia/kanjiad` sha256 `14d07fe415d52fb628e1cd79706c7af0e680318489bb6f935d0df402cac03226`（= manifest `in_image_binary`）。
- 回滚：`KANJIA_TAG=v0.37.1 docker compose up -d --no-build`；镜像 `kanjia:v0.37.1` `sha256:fe1f42759e6d86bdf08b2e98e72ba7c68b927dd441a7ff6d9578c5978f1a2c12` 保留在生产；更旧 `kanjia:v0.37.0` 也在；部署前 SQLite 备份 `bk-20261226-180117-v0.37.1`（20,971,520 B，restore_ready）；无 schema 变更；`/tmp/kanjia-image-*.tar` 已删。
- 观察结论（10:02:36Z → 10:19:23Z，16.78 min）：119 行日志 INFO 114 / **WARN 5** / **ERROR 0**；panic 0；HTTP 5xx 0 / 4xx 1（旧令牌 SSE 401）；WARN 仅 decode concealment 3 + auth/http 401 1+1；`alerts: segment end went backwards` 0、`miss: lens disconnected` 0、`live: ffmpeg output` WARN 0、`counts ... context canceled` 0；**open 告警 0**；C1/C2 online=true policy_idle=false running=true record_subs=1 reconnects=0；**C3/C4/C5 policy_idle=true online=false running=false record_subs=0 reconnects=0**；segments 7697（baseline 7667）、events 29257（29222）；部署后新增 27 段；最新已关闭 6/6 ffprobe 可播；只读拉流 HTTP 200、首字节 1.64 s、7.23 s、WARN 0；WAL 19,508,232 B（基线 16,990,912）；DB 20,983,808 B；磁盘 845 GB 可用（10%）；CPU 99.60%、内存 1.679 GiB、PIDs 185、ffmpeg 3；RestartCount 0。
- 生产清理：删 `/tmp/kanjia-image-v0.37.2.tar`；**未删旧镜像**（保留 v0.37.2 + v0.37.1 + v0.37.0）；`docker system df` Images 13 / 14.63 GB（未变）；未 prune。
- 核对：`docker inspect kanjia`、`GET /api/version`、`GET /api/health`、`GET /api/cameras/health`、`GET /api/alerts?open=1`、`GET /api/diagnostics/lens-states`、`docker logs --since 2026-12-26T10:02:36Z kanjia`、`docker images`。

### 3. CI / Release / Integration

- CI（v0.37.2）：`51930356328`（`af222f4`）success、`51931611340`（`8be8b8a`，docs-only）success（首次 docker job 因 Docker Hub 502 失败，`gh run rerun --failed` 后通过）。
- Release v0.37.2：run `51931146125` success，publishedAt `2026-12-26T09:58:39Z`，7 资产（见 6.1 表；manifest `commit=af222f4`、`in_image_binary=14d07fe4…`）；GitHub Release 正文与 `docs/release-notes-v0.37.2.md` 逐字节一致。
- Round 72 收尾 docs 提交的 CI：本提交触发的 `ci` workflow（push 后自动运行）。
- Integration：**NOT RUN**（v0.37.2 未触发）。

### 4. 本轮变更路径、兼容约束与 UI 入口

- 源码（全部前端 + 门禁）：`internal/web/dist/assets/css/{tokens.css,components.css,layout.css,share.css,v-monitor.css,v-events.css,v-playback.css,v-admin.css}`、`internal/web/dist/assets/js/lensstate.js`、`internal/web/dist/assets/js/views/{live.js,overview.js,playback.js}`、`internal/web/dist/sw.js`、`scripts/testing/{theme_test.mjs,lensstate_test.mjs}`、`scripts/gate.sh`、`.github/workflows/ci.yml`。
- 文档：`docs/release-notes-v0.37.2.md`、`CHANGELOG.md`、`README.md`、`docs/ui-feature-map.md`（`af222f4` + `8be8b8a`）；`docs/audits/round-72/` 6 个文件（3 md + 2 json + 截图 ZIP；ZIP 不入库）；`docs/ui-ux-guidelines.md` 最小补充（对比度/令牌与触控门禁指针）。
- 兼容约束：无 DB schema 变更；无后端 Go 代码/API 变更；无配置变更；前端只读既有 `GET /api/cameras/health` 的 `policy_idle` 字段（v0.37.1 引入）；无新依赖；无新页面/一级导航；Go+SQLite+FFmpeg+ONNX 主栈、零打包器前端等长期约束沿用 `AGENTS.md`。
- 架构与数据流：米家（MIoT/MISS/CS2/TUTK）+ RTSP 相机 → `internal/runtime`（`cameraRun` → `internal/hub` → 订阅者：录像/观看者）→ SQLite + 录像分段 → 内嵌前端（`internal/web/dist`，`go:embed`）。v0.37.2 只改前端：实时页读 `/api/cameras/health` 的 `policy_idle` 排序与提示；概览用 `overviewHealthyCopy`；导出抽屉只改文案。
- UI 入口：概览 `#/overview`（Hero/状态带/KPI 副行/最近事件行）；实时 `#/live`（待机 tile 徽章/遮罩、默认顺序）；回放 `#/playback`（导出抽屉脚注）；全站移动端触控；设置→运维无新增项。
- 架构债（已知，未变/新增）：KJ-R72-002 事件详情读快照滞后（P2）；KJ-R72-003 告警段结尾过期读；KJ-R72-001 按需拨号 WARN；KJ-R72-009/010 文案待定位；320 px 回放 `#wsLocState` 徽章裁切；KJ-R70-012 CSP Report-Only；KJ-R70-013 `share.html` NOT_RUN；integration 未纳入发布门禁；`gate.sh` node 测试需 `WITH_NODE=1`；独立发布二进制与镜像内二进制差 4,288 B（按 manifest 校验）。
- 发布硬门禁：本地静态（JS syntax/imports/frontend_assets/encoding）+ 对比度 63/63 + 6 份 node 测试 131/0 + Go build/vet/test + `check_secrets.py --staged`；CI success；Release 资产可追溯（manifest commit = tag commit、`in_image_binary` = 生产 `/opt/kanjia/kanjiad` sha256、`-version` 含 tag+commit）；`deploy_guard.py pre`（备份 restore_ready）/ `post --expect-version` 0 failures；生产 AFTER 截图 0 异常。
- 授权与网络：沿用 `AGENTS.md` 长期授权（本仓库/既有远端/生产主机只读巡检、常规升级与已验证回滚）；修改生产 SSH 认证、网络、防火墙、TLS/暴露策略仍需单独确认；不改生产 TLS 校验与 DNS 配置；DNS/网络预检沿用 `docs/production-runbook.md`。
- 未提交/未推送工作：无（收尾后工作树干净，`main` = `origin/main`）。

### 5. 未决问题与证据等级

- **OPEN（生产确认）**：**KJ-R72-002**（P2，事件详情 404 复现；复现 KJ-R67-007 / KJ-R68-008；根因候选：读快照落后写句柄；建议下一轮优先修）；**KJ-R72-003**（P3，告警过期段结尾 ×2；复现 KJ-R68-009）；**KJ-R72-001**（P3，policy_idle C4 观看窗口按需拨号 WARN 22 条 / 121.9 min，无观看者 0 条）。
- **OPEN / DEFERRED（P3，生产截图）**：**KJ-R72-009** 相机页活跃镜头黄色告警条「原因未知 / 尚无恢复录像」（需查后端 gap/recovery 语义，不排除真实缺口）；**KJ-R72-010** 设备页待机镜头「未在取流 + 异地」用词不统一。
- **FIXED（v0.37.2）**：KJ-R70-007（44 px 触控）、KJ-R70-008（导出抽屉）、KJ-R70-009（前端门禁）、KJ-R71-005（theme_test）、KJ-R72-004（概览行）、KJ-R72-005（Hero 口径）、KJ-R72-006（实时待机）、KJ-R72-007（对比度）、KJ-R72-008（PWA 缓存）。
- **OBSERVING**：KJ-R71-002 旧令牌 401（R72 共 4 次；非缺陷）；KJ-R70-010 计划内自重启（R72 升级启动 RestartCount=0，last_restart 仍为 12-25 v0.37.0）；KJ-R70-011 二进制差 4,288 B（按 manifest 校验）；KJ-R70-012 CSP Report-Only；KJ-R70-013 `share.html` NOT_RUN。
- **历史**：KJ-R65-009（`ai_targets` 段间空隙，待所有者确认）；KJ-R65-010（LAB 类，未复核）；KJ-R69-006 / KJ-R71-001 / KJ-R71-003 FIXED（v0.37.1）观察无回归。
- **NOT_RUN**：Integration workflow；Safari / Firefox 与真实移动设备；屏幕阅读器；真实触摸手势；200% 缩放；CSP 强制模式；`share.html` 生产截图。

### 6. 本机环境与资源

- Windows，工作目录 `C:\Users\nick\Documents\micamera\kanjia`；`git` 不在 PATH：`C:\Users\nick\AppData\Roaming\dsh-tauri\dependencies\git\cmd\git.exe`；`gh`：`C:\Program Files\GitHub CLI\gh.exe`（用前把这两个目录加进 `$env:Path`，否则 `gh` 报 `unable to find git executable in PATH`）；`py -3 -X utf8` 可用；`node` v26.15.1 可用（`node --test scripts/testing/*_test.mjs` 6 套件 131 pass）；本机无 Go/Rust，Go 门禁用 `docker run --rm --cpus=4 --memory=6g -v 'C:/Users/nick/Documents/micamera/kanjia:/src' -v 'C:/Users/nick/Documents/micamera/.gocache-r42:/gomodcache' -w /src -e GOCACHE=/gomodcache/build -e GOMODCACHE=/gomodcache/mod golang:1.26-bookworm sh -c '…'`。
- 浏览器：`C:/Program Files/Google/Chrome/Application/chrome.exe`（Playwright `executable_path`）；生产采集用本机 Chrome + 登录，不在 NAS 装浏览器。
- 资源预算：CPU ≤4 核、内存 ≤6 GiB、容器 ≤6、测试录像 ≤5 GB；云 CI 优先。本轮本机 `runs/r72/` 约 80 MB（含 23.8 MB 发布二进制、before-prod/after-prod 各 ~9.3 MB）；审计目录 `docs/audits/round-72/` 6 个文件（≤10）。
- 工具坑：PowerShell `>` 重定向产生 UTF-16（用 `Out-File -Encoding utf8` 或 python 写文件）；PowerShell 里 `gh --jq` 的引号与 `git rev-parse v0.37.2^{commit}` 的 `^` 需引号（或改用 `ConvertFrom-Json`）；`python` 不可用用 `py -3`；PowerShell `Get-Content` 会误显 UTF-8 中文（用 read 工具或 `py -3 -X utf8`）；`docker image inspect .Id` 不能跨守护进程比；审计证据中的宿主机卷路径写 `DATA/...`（`scripts/redact_evidence.py` 的 `volume-path` 规则会拦 `/volN/`）；`redact_evidence.py check` 的 `url-host` 规则会拦 JSON 里任何非 `HOST` 的 http(s) 链接（JSON 证据不要写 URL）；16 位十六进制串（含截断 sha）会被当 `hex-id`，JSON 里 sha 要写全或短于 16 位；`runs/r72/contrast-*.txt` / `node-tests-after.txt` 可能是 UTF-16 或旧快照（当前 HEAD 复跑 node 为 131/0）。

### 7. 下一步入口（新会话固定动作）

1. 读 `AGENTS.md`、`docs/production-runbook.md`、`docs/audits/README.md`、本报告 → 实际 `git status` / `git log -1` / 远端 / tag / Release / Actions 最新 run。
2. 核对用户最新要求；DNS 预检；生产只读基线（`/api/version`、`docker inspect`、`docker logs` ERROR 聚合、`/api/cameras/health`（看 `policy_idle`）、`/api/alerts?open=1`、`/api/diagnostics/lens-states`、`docker images`）。
3. 读实际源码与有界验证 → 云 CI / 发布 / 部署 → 生产截图 → 新一轮审计文件夹与 `NEW SESSION HANDOFF`。
4. **下一轮建议**：① **KJ-R72-002（P2）**：修事件详情偶发 404（读快照落后写句柄：刚创建事件短重试或一致读；补 Go 测试），同时关闭 KJ-R67-007 / KJ-R68-008；② **KJ-R72-003**：与 ① 一起查读一致性（告警评估段结尾过期读）；③ **KJ-R72-001**：policy_idle 按需拨号失败 WARN 限频/降级；④ **KJ-R72-009**：查相机页「原因未知 / 尚无恢复录像」告警条的后端 gap/recovery 语义（确认是否真实缺口）；⑤ **KJ-R72-010**：设备页待机镜头用词统一；⑥ 320 px 回放 `#wsLocState` 徽章裁切；⑦ 观察 v0.37.2 生产：`RestartCount`（当前 0）、WAL（19.5 MB）、`/api/alerts?open=1`（当前 0）、待机相机按需连接、`event detail not found`；⑧ 若需 `share.html` 验收，请所有者提供新的看板 token 或允许只读采集（KJ-R70-013）；⑨ 评估把 integration 工作流纳入常规发布门禁（v0.37.2 未跑）。
5. **关键验证命令**：`git log -1 --format='%H %s'`；`git status --short`；`git tag -n1 v0.37.2`；`gh run view 51931146125 --json conclusion,publishedAt`；生产 `docker inspect kanjia --format '{{.State.Status}} {{.State.Health.Status}} {{.RestartCount}} {{.Config.Image}}'`；`curl -s /api/version`；`curl -s /api/cameras/health`（C3/C4/C5 `policy_idle:true`）；`curl -s '/api/alerts?open=1'`（应为 0）；`py -3 -X utf8 scripts/redact_evidence.py check docs/audits/round-72/round-72-v0.37.2-evidence.json`；`node --test scripts/testing/*_test.mjs`（应为 131 pass）。
6. **不要删（do-not-delete）**：`docs/audits/round-72/KANJIA-UI-ROUND-72-v0.37.2.zip`（35,804,947 B，gitignored，删后不可恢复）；`docs/audits/round-72/` 全部文件；`runs/r72/before-prod/`、`runs/r72/after-prod/`、`runs/r72/after/compare-summary.json` 与 `zip-meta.json`、`runs/r72/release-deploy/{OBSERVATION-SUMMARY.md,observation-summary.json,final-state.json,release-evidence.json,deploy-baseline.json,identity-after.json,guard-pre.log,guard-post.log}`、`runs/r72/release-deploy/release/kanjiad-linux-amd64` 与 `kanjia-media-core-linux-amd64`；生产镜像 `kanjia:v0.37.2`（运行）、`kanjia:v0.37.1`（回滚）、`kanjia:v0.37.0`；备份 `bk-20261226-180117-v0.37.1`；真实录像/人物库/事件/配置。
