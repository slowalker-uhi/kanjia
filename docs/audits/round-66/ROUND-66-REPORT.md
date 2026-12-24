# Round 66 — 统一回放工作区、紧凑预览与录像日期聚合

- 日期：2026-12-24（Asia/Shanghai）
- 产品版本：**v0.36.90**（commit `29c8040e7825de1e03d152b8341a4fbe48596574`，tag `v0.36.90`）；测试修正 `46961fe`（只改测试与验收脚本）
- 生产镜像：`sha256:3622661e39f82c7d647e61e71df22875afe389c953f3c918adaf498b75a2fe5e`，启动 2026-12-24T11:47:18Z，restarts 0，healthy
- 回滚：v0.36.89（`sha256:a23ed32e…`）与 v0.36.88（`sha256:65ee3832…`）均在主机
- 备份：部署前 `deploy_guard pre --backup --require-fresh-backup --pre-backup-max-age-min 30` 通过，新建 `bk-20261224-194201-v0.36.89`（15,958,016 B，restore_ready=true，age_ms=1517，窗口 1,800,000 ms）
- CI：`51576463018`（29c8040）failure（仅 `test` job 的 race 步骤：测试直接写 `time.Local`）；修复 `46961fe` → `51580162325` success（4/4 jobs：test / rust / coverage-parity / docker）；Release：`51576475819` success（7 资产）；Integration：`51576526325`（29c8040）success（wall + continuity 两个 job 均通过）
- 文档提交：497dc9d18bded2302ddf3ebd04599952dc4ba477（CI 51582312315）

## 一、用户成果表

| 实际用户问题 | 旧行为（v0.36.89） | 新行为（v0.36.90） | 页面入口 | 生产验证 | 仍有限制 |
| --- | --- | --- | --- | --- | --- |
| 回放有两个入口（「回放工作台」和「多镜头」），旧 `#/sync` 链接还是另一套页面 | 导航 8 项含独立「多镜头」；`#/sync?day=…&mode=multi` 停留在 `#/sync` | 导航只剩一个「回放」；单镜头 / 多镜头在同一页面用模式切换，切换保留日期、时间与镜头；`#/sync` 规范化到 `#/playback?day=…&mode=multi&lens=…&lenses=…&t=…`；移动端「更多」菜单不再有「多镜头」 | 回放（旧 `#/sync` 深链接仍可用） | **PROD_VERIFIED**：生产 UI 验收 37 项 0 失败；AFTER 导航 `['概览','实时','回放','事件','相机','运维','设置']`；`#/sync` 实测规范化到 `#/playback`，1 个 grid、day/t 保留 | 多镜头 4 路布局未截图：生产只有 3 路录制镜头（2 路与 3 路已截） |
| 预览区占满首屏，时间轴要滚动才看得到 | 单镜头预览 767 px，时间轴 top 1091（900 视口外） | 单镜头桌面预览上限 `clamp(220px, 100dvh-400px, 500px)`；生产实测 preview 543 px、previewBottom 810、timelineTop 827（首屏内）、日期卡 123–186、工具条底 241 | 回放 | **PROD_VERIFIED**：AFTER 22 张截图全部 overflow 0；生产 UI 验收断言 preview/previewBottom/barBottom/daysBottom/timelineTop 全过 | 仅桌面（≥721px）限制最大高度；≤720px 用 16:9 aspect |
| 回放日期条是 7 个连续自然日，能选到未来或无录像日期，没有段数 | 日期条 2026-12-18..24 无段数；点下一天选中 2026-12-25（未来日）；`#wsDaysCard` 不存在 | 新增 `GET /api/recordings/days`；日期条只列 API 返回的真实有录像日期并显示段数（如 `170 段`）；上/下一天跳过空日期；`#wsDate` max=今天、输入明天夹到今天；「全部日期」弹层列出 13 个有录像日期（当前镜头 / 全部可回放镜头）；空态三种文案（未来日 / 无录像日 / 早于已加载范围）+ 跳最近录像日；`#/sync` 进入时也会加载日期 | 回放 → 日期条 / 全部日期 | **PROD_VERIFIED**：生产 13 个有录像日期（12-24 627 段/3 路、12-23 786、12-22 206…）；`future_days=[]`；日期条 7 天带段数；`limit=1` 分页 → 12-24 has_more，再取 12-23；交叉核对 12-24 全部 627 == 室内 170 + 院子#1 178 + 院子#2 279，室内 170 == `/api/recordings` 当日重叠段 170 | 段数按「与本地自然日有重叠的段」计，跨午夜段计入两天（KJ-R66-005）；`limit` 越界夹紧不是 400（KJ-R66-004） |
| 日期查询失败会被显示成「没有录像」；快速切换日期/镜头可能被旧响应覆盖 | 无日期 API，无从谈起 | `loadDays` 失败置 `daysError` 并保留旧列表（append 失败不清空），日期条显示错误态 + 重试按钮 `#wsDaysRetry`；`AbortController` + `daysSeq` 保证旧响应不覆盖新状态；`refreshDaysScope` 在镜头范围变化后重取 | 回放 → 日期条错误态 | **PARTIAL**：逻辑有单测与验收脚本覆盖；浏览器里未注入 API 失败路径 | 若 `/api/recordings/days` 长时间失败，页面停在今天并显示错误态（不伪装空） |
| 移动端日期/预览/导航是否还挤 | 390/320 下旧日期条与导航布局 | 390 与 320 无横向溢出；≤560 隐藏 `#wsDate` 与 `#wsDaysStatus`，日期条独立成行；移动端「更多」菜单无「多镜头」「回放」重复项 | 回放（390/320） | **PROD_VERIFIED**：AFTER 390/320 截图 overflow 0；生产 UI 验收移动端检查通过 | 320×568 单镜头截图日期条较紧（52px 最小按钮） |
| 回放改动是否弄坏 R65 的缺口带/相机最近中断/事件 raw | R65 功能 | 回放缺口带、键盘列表、缺口详情、上一段/下一段跳转保留；相机页最近中断行保留；事件详情 raw 与两个播放按钮保留 | 回放 / 相机 / 事件 | **PROD_VERIFIED**：AFTER gapButtons 27、cameras_gap_rows 3、事件详情文本与 raw 一致（60 事件 mismatch 0） | 事件详情「跳回放」按钮在生产验收中记 NOT_RUN（当日首事件无 coverage 按钮） |

## 二、实现要点

### 后端（只读 API）

- `internal/store/recording_days.go`（新增 174 行）：`SegmentDayCounts` 用 `SELECT lens_id, COUNT(*) FROM segments WHERE start_ms < ? AND end_ms > ? AND start_ms <= ? [AND lens_id IN (...)] GROUP BY lens_id ORDER BY lens_id` 一天一查；`(*Store).RecordingDays`（:93）从 `min(ToMS, NowMS)` 的本地日起逐日回退到 `FromMS` 所在日，满 `Limit` 再遇有录像日 → `HasMore=true`；`BeforeSet` 时从 `before` 的前一天开始；`localDayStart/prev/next` 用 `time.Date`（本地时区）。
- `internal/httpapi/recording_days.go`（新增 188 行）：`handleRecordingDays`；默认 `limit=30`（夹紧 1..366）、`from` 默认 `to-366d`、`lenses` 上限 64、`before` 解析为本地午夜并置 `BeforeSet`；响应 `{ok, timezone:"local", tz_offset_min, from_ms, to_ms, scope, lenses, days, has_more, next_before}`；`next_before` 为 `has_more` 时最早返回日，否则空串。
- `internal/httpapi/router.go:146`：`mux.HandleFunc("GET /api/recordings/days", s.requireAuth(s.handleRecordingDays))`。
- 兼容：只读查询，无 schema 变更，无新表/列。

### 前端（`internal/web/dist`，无构建步骤）

- `views/playback.js`（+277/−28）：页头紧凑（`pb-head`，`#wsHeadDay` 显示当前日期）；`todayKey()`（:1293）、`dayStripKeys()`（:1300，围绕当前日取 7 个有录像日期）、`renderDays()`（:1313，日期按钮 `span.sw-day-wd` + `b` M/D + `span.sw-day-count`，重绘前后保存/恢复日期条内焦点）、`updateDayControls()`（:1349，`#wsDate` min/max、prev/next disabled+title、`#wsDaysStatus`、scope tag）、`updateDayEmpty()`（:1387，三种空态 + `#wsDayEmptyJump`）、`loadDays({append,before})`（:1411，AbortController + `daysSeq`）、`refreshDaysScope()`（:1448）、`openDaysModal()`（:1452，`#wsDaysAll` 弹层，`data-days-scope=workspace|all` 存 `localStorage` `kanjia_days_scope`、`data-pick-day`、`#wsDaysMore` 加载更早）。首屏 `loadDays()` 后若未显式指定日期，跳到最近有录像日；`#/sync` 经 `views/sync.js:21` 调 `renderPlayback(root, {...query, mode:"multi"}, opts)`。
- `workspace.js`（+89）：`recordedDayKeys`（:284）、`dayStatsOf`（:296）、`pickRecordedDay`（:311）、`stepRecordedDay`（:319）、`nearestRecordedDay`（:335）、`normalizeDayInput`（:354，日历校验 + 未来夹到今天）。
- `api.js:204-217`：`recordingDays({lens,lenses,from,to,limit,before})` → `GET /api/recordings/days`。
- `router.js`（+5/−2）+ `main.js`（−1）+ `index.html`（−1）：移除独立「多镜头」导航项，`#/sync` 归入回放。
- `app.css`（+43，Round 66 块）：`.pb-head`、`.card.pb-days-card`（:1390）、`.sw-day-wd`/`.sw-day-count`（:1394-1395）、`.day-pick-list`/`.day-pick`、`.card.pb-day-empty`、单镜头预览上限 `@media(min-width:721px){ .view-pane[data-mode="single"] .sw-focus .sw-stage{max-height:clamp(220px,calc(100dvh - 400px),500px)} }`（:1424）、≤720/≤560 适配（≤560 隐藏 `#wsDate` 与 `#wsDaysStatus`）。

### 测试

- `internal/store/recording_days_test.go`、`internal/httpapi/recording_days_test.go`（limit 夹紧/400、from>to、before 非法、时区本地午夜、查询失败 500、lens/lenses 过滤、分页）。
- `scripts/testing/workspace_test.mjs` +7 个纯函数测试（共 22 pass 0 fail）。
- `scripts/testing/playback_ui_accept.py`（新增 391 行，Playwright 1440×900）：唯一回放入口、日期条只含 API 日期且带段数、默认日=最近有录像日、`#wsDate.max`=今天、单↔多镜头保留 day/t、上/下一个有录像日、未来日期夹到今天、`#/sync` 规范化、390「更多」菜单、四视口溢出、预览高度有界、时间轴首屏、日期按钮键盘可达且刷新后焦点保留、播放前进、相机「查看回放」链接。

## 三、日期聚合语义（文档）

- **时区**：日期边界为服务端本地时区午夜；响应带 `timezone:"local"` 与 `tz_offset_min`（生产为 480）。
- **一天**：`[dayStart, dayEnd)` 本地自然日；`to` 默认 `now`，`from` 默认 `to - 366d`；不返回晚于今天的日期。
- **段属于某天**：`start_ms < dayEnd && end_ms > dayStart && start_ms <= now`（与当天有重叠即计入）。**跨午夜段计入两天**，所以 `sum(segment_count)` 可能大于总段数；这是定义，不是重复计数 bug（KJ-R66-005）。
- **`segment_count` 是段数不是时长**；`lens_count` 是当天有段的镜头数；`lenses` 列出这些镜头。
- **范围**：`lens`（单镜头）或 `lenses`（多镜头，上限 64）；都不传 = 全部可回放镜头；`scope` 回显 `all | lens | lenses`。
- **分页**：`limit` 默认 30，夹紧 1..366；返回 newest-first；`has_more=true` 时 `next_before` = 最早返回日，下一次请求传 `before=next_before` 取更早日期。`before` 解析为本地午夜并置 `BeforeSet`。
- **错误语义**：`limit=abc` → 400「limit 不是有效数字」；`from>to` → 400「时间范围无效：结束时间必须晚于开始时间」；`before=2026-13-40` → 400「before 需为 YYYY-MM-DD」；`limit=0` → 200 夹紧到 1；`limit=9999` → 200 夹紧到 366；`lens=no-such` → 200 空列表（KJ-R66-004）。
- **前端不伪装空**：请求失败显示错误态 + 重试，不清空已有日期列表；`AbortController` + 序号防旧响应覆盖。

## 四、测试与验收

- **本地全量测试**：`docker golang:1.26-bookworm` 下 `go test -count=1 ./...` → 36 ok / 0 FAIL（`httpapi` 57.2 s、`runtime` 18.7 s、`store` 21.0 s）。修复 race 后 `go test -race -count=1 -run ^TestRecordingDaysAPI ./internal/httpapi` → ok 31.806 s（`runs/r66/race-check2.log`）。
- **前端检查**：`scripts/check_js_syntax.py` 27 文件 0 错；`scripts/check_encoding.py` 1019 文件 0 错；`node --test scripts/testing/workspace_test.mjs` 22 pass 0 fail。
- **LAB 浏览器验收**（`runs/r66/ui-accept.json`）：`playback_ui_accept: OK (36 checks, 0 failed)`；1 项 NOT_RUN（事件详情跳回放——LAB 连续录制模式事件无 coverage 按钮）。
- **生产浏览器验收**（`runs/r66/ui-accept-prod.json`）：`OK (37 checks, 0 failed)`；1 项 NOT_RUN（同上，当日首事件无 coverage 按钮）。要点：默认日 2026-12-24、`#wsDate.max`=2026-12-24、单→多保留 day/t、多→单保留 day、prev→2026-12-23、next→2026-12-24、未来日期夹到今天、`#/sync`→`#/playback?...&t=…` 1 grid、移动端更多菜单无多镜头/回放、四视口 overflow 0、preview 543 / previewBottom 810 / barBottom 241 / daysBottom 186 / timelineTop 827、播放前进（v0 t0 → v1 t2.4758 w2560）、日期按钮聚焦刷新后保留、Tab 离 `#wsPlay`→`wsBack`、相机 3 个「查看回放」链接均为 `#/playback?lens=…&day=…&t=…`、无 pageerror。
- **云端 integration `51576526325`（29c8040）success**：
  - `wall` job success（含 R65 的封面/存储卡片/布局验收，无回归）。
  - `continuity` job success：`continuity_accept.py` 27/27 checks、0 failed；`events_lab_accept.py` 27 个真实检测器事件、8/8 checks、`same_frame_confirmed=5`、`clip_partial_explained_by_gap=1`、`detector_blind_seconds=130.163`、`expected_passes_effective=26`、`events_per_expected_pass=0.9`、`reconnect_to_event_observed_ms=123787`、`NOT_PROD_VERIFIED=true`。
  - CI 工件 `integration-continuity` 已下载到 `runs/r66/ci-integ/`（continuity.json、events-lab.json、lab-lenses.json）。
  - continuity 关键耗时（CI 本轮）：`stop_to_no_source_frames_state_ms=35,444`、`start_to_first_flowing_state_ms=65,182`、`start_to_first_frame_ms=67,389`、`start_to_new_segment_indexed_observed_ms=128,625`、`restart_to_new_segment_indexed_observed_ms=76,887`、`start_to_ui_playable_ms=130,583`、`restart_to_ui_playable_ms=78,779`。
- **CI `51580162325`（46961fe）**：success（4/4 jobs：test / rust / coverage-parity / docker）（`test` job race 修复后复跑；`rust`/`docker`/`coverage-parity` 已 success）。

## 五、生产部署与回滚证据

- **部署前**（`runs/r66/deploy-baseline.json`，2026-12-24 19:42:05 CST）：prev v0.36.89 `sha256:a23ed32e…`，prev binary `1707a53d…`；备份 `bk-20261224-194201-v0.36.89`（15,958,016 B，restore_ready=true，age_ms=1517，窗口 1,800,000 ms）；计数 cameras 5 / lenses 6 / segments 5863 / events 26379 / persons 3 / faces 32 / labels 3；存储身份 root `/vol5/1000/kanjia/data/recordings`、fstype btrfs；guard pre 0 failures。
- **部署**（`runs/r66/deploy90.py`，2026-12-24T11:47:18Z）：上传 tar 到 `/tmp/kanjia-image-v0.36.90.tar`（215,064,576 B，40.8 s），远端 sha256 校验一致、`docker load`、`KANJIA_TAG=v0.36.90`、compose up；镜像 `sha256:3622661e…`；启动后 healthy。
- **部署后 guard post**（`runs/r66/guard.py post`）：0 failures；运行 v0.36.90（29c8040）linux/amd64 go1.26.12；restarts 0；cameras 5→5、persons 3→3、faces 32→32、labels 3→3、segments 5868；lenses PASS_IDLE（pre-buffer 15.9/15.4/15.4 s）；clip pending=0 total=24840；clip 文件核对 24840/24840、missing 0；coverage parity PASS（candidates=15 eligible=15 diverged=0）；运行中二进制匹配 `7b060fb7…`；no new ERROR。
- **回滚**：主机保留 v0.36.89 镜像（`sha256:a23ed32e…`）与 `KANJIA_TAG` 切换；部署前已有一致性备份（VACUUM INTO 走 housekeeping backup）。
- **数据安全**：本轮未删除任何真实录像/事件/人物/配置；57 个 legacy 备份未动；未做生产故障注入或删除注入。

## 六、截图证据（BEFORE → AFTER）

- BEFORE：20 张，v0.36.89（`c62466b`），2026-12-24T11:40:07Z；AFTER：22 张，v0.36.90（`29c8040`），2026-12-24T11:49:01Z；全部 `overflow_px=0`。
- 覆盖：1440×900 深/浅色（单镜头、多镜头 2 路、多镜头 3 路、`#/sync`、相机、事件、设置-录像、概览）、1024×768（单/多镜头、浅色）、390×844（单/多镜头、sync、相机）、320×568 与 320×720、日期弹层（桌面 + 390）。
- 截图索引字段：version、commit、route、viewport、theme、available_days、selected_day、segment_count、overflow_px、preview_height_px、navigation_labels（`runs/r66/shots-before|after/screenshot-index.json`）。
- AFTER 单镜头桌面：h2「回放 2026-12-24」、导航 7 项、日期条 7 天带段数（83/68/127/62/92/175/170）、preview_height_px 500、timeline_top_px 827。BEFORE：h2「回放工作台」、导航 8 项含多镜头、日期条无段数、preview 767、timeline 1091。
- ZIP：`KANJIA-UI-ROUND-66-v0.36.90.zip`（3,250,939 B，51 entries，42 张截图 + 索引 + laboratory JSON + README + SHA256SUMS）。

## 七、巡检发现（详见 AUDIT-ROUND-66.md）

- **KJ-R66-001（P1，FIXED e6e11ea）**：新页头模板漏了 `#wsHeadDay`，`updateConsole` 取 null 抛 TypeError，回放页空白；LAB 复现后补 span，LAB 36/36、生产 37/37。
- **KJ-R66-002（P2，FIXED e6e11ea）**：第一版单镜头预览用 `flex:1 1 auto` 塌成 43 px；改回只限 max-height（clamp 上限 500），生产 preview 543、timelineTop 827。
- **KJ-R66-003（P2，FIXED 46961fe）**：CI race——`recording_days_test.go:430/:468` 直接写全局 `time.Local` 与 httptest server goroutine 的 `time.Now()` 竞争；改为 TZ 子进程（`TZ=Asia/Shanghai`、`KJ_R66_TZ_CHILD=1`）。
- **KJ-R66-004（P3，DOCUMENTED）**：`limit` 越界夹紧不是 400（生产实测）。
- **KJ-R66-005（P3，DOCUMENTED）**：`segment_count` 是「与本地自然日有重叠的段数」，跨午夜段计入两天。
- **KJ-R66-006（P2，FIXED）**：旧日期条 7 个连续自然日可选未来、无段数、无全部日期；改为 API 日期 + 段数 + 空态 + 全部日期弹层。
- **KJ-R66-007（P2，FIXED 9ff06ac+46961fe）**：新增回放 UI 验收脚本（LAB 36/36、生产 37/37）；尚未接入 integration.yml（下一轮建议）。
- **KJ-R66-008（P2，FIXED e6e11ea）**：查询失败不伪装无录像 + AbortController/序号。
- 生产只读探针（`runs/r66/after-probe.json`）：`logs_error`（部署后 20 分钟窗口）= 0；KJ-R65-011 本轮窗口未复现；KJ-R65-009/011/012 仍 OPEN/OBSERVED。

## 八、已知限制与未验证

- **NOT_RUN**：生产/ LAB 的「事件详情 → 从事件本体播放 / 从已保存的前录播放」按钮跳转（当日首事件无 coverage 按钮）；浏览器内注入 `/api/recordings/days` 失败路径。
- **PARTIAL**：多镜头 4 路布局未截图（生产只有 3 路录制镜头，2 路与 3 路已截）；日期条失败态的浏览器实测未做（有单测与代码路径）。
- **NOT_PROD_VERIFIED**：`/api/recordings/days` 超过 30 天范围查询的耗时（生产 13 天正常）；`playback_ui_accept.py` 尚未接入 integration.yml（仅本地 LAB 与生产运行）。
- **遗留**：KJ-R65-009（ai_targets 策略闲置）、KJ-R65-011（context canceled → 500 日志噪声）、KJ-R65-012（事件刚创建时 raw 快照 none）；`/api/recordings/days` 逐日一查，最多 366 天。

## 九、交付物（docs/audits/round-66/，共 7 项）

1. `GITHUB-REVIEW-ROUND-66.md`
2. `ROUND-66-REPORT.md`（本文件，末尾唯一 `NEW SESSION HANDOFF`）
3. `ui-unified-playback-recorded-days-round-66.json`
4. `CODE-REVIEW-PACK-ROUND-66.zip`
5. `AUDIT-ROUND-66.md`
6. `KANJIA-UI-ROUND-66-v0.36.90.zip`
7. `UI-UX-ROUND-66.md`

## NEW SESSION HANDOFF

### 仓库与版本

- repo `https://github.com/slowalker-uhi/kanjia`，分支 `main`；产品 SHA `29c8040e7825de1e03d152b8341a4fbe48596574`（tag `v0.36.90`）；最新 main `46961fe`（测试与验收脚本修正，不改产品代码）。
- 本轮提交：`f95ffaf`（日期聚合 API）、`e6e11ea`（统一回放/紧凑预览/日期条）、`9ff06ac`（回放 UI 验收脚本）、`29c8040`（文档/版本 v0.36.90）、`46961fe`（TZ 子进程测试 + 验收脚本日期升序）、文档提交 497dc9d18bded2302ddf3ebd04599952dc4ba477。
- 未提交工作：无（提交后核对 `git status`）；未推送：无。

### 生产

- 实例：`http://192.168.50.20:8600/`（Docker 容器 `kanjia`，fnOS 主机，EasyTier 组网；ssh 22，用户 nick，口令从 `~/.kanjia/prod.env` 读）。
- 当前版本 v0.36.90，镜像 `sha256:3622661e39f82c7d647e61e71df22875afe389c953f3c918adaf498b75a2fe5e`，启动 2026-12-24T11:47:18Z，restarts 0，healthy；回滚 v0.36.89 `sha256:a23ed32e…` / v0.36.88 `sha256:65ee3832…`；数据 `/vol5/1000/kanjia`（recordings 29.96 GB、clips 30.97 GB、thumbs 2.86 GB、backups 0.81 GB、models 0.68 GB；/vol5 851 GB 可用）。
- 核对方法：`curl /api/version`、`docker inspect kanjia`、`docker logs --since <time> kanjia | grep ERROR`、`scripts/deploy_guard.py post --baseline <本机基线>`、`runs/r66/probe_after66.py`（只读）。

### CI / Release / Integration

- CI：`51576463018`（29c8040）failure（test job race，测试写 `time.Local`）；`51580162325`（46961fe）success（4/4 jobs：test / rust / coverage-parity / docker）；`51558205885`（7b298b3）success。
- Release：`51576475819` success，7 资产，published 2026-12-24T11:37:41Z；tar sha256 `63d1438a1d9d4393e683af84e397a1c8ed23a060af1af2c4b3523574ebaabcc1`；in-image binary `7b060fb7…`；helper `da464fcb…`。
- Integration：`51576526325`（29c8040）success（wall + continuity；continuity 27/27 checks；events 27 事件、8/8 checks、NOT_PROD_VERIFIED）；上一轮 `51551060522`（7493c68）success。
- 文档提交：497dc9d18bded2302ddf3ebd04599952dc4ba477（CI 51582312315）。

### 架构与数据流

- Go + SQLite + FFmpeg + ONNX；前端 `internal/web/dist` 原生 ES 模块无打包器；Rust `crates/kanjia-media-core` 可选 helper（cover_score 协议 3，本轮未改）。
- 新增只读 `GET /api/recordings/days`（`internal/store/recording_days.go` + `internal/httpapi/recording_days.go`，router.go:146）；前端 `views/playback.js` 日期条/日期弹层/空态、`workspace.js` 纯函数、`views/sync.js` 归入回放；`api.js` `recordingDays()`。
- 日期语义：本地时区自然日；段与日有重叠即计入（跨午夜计两天）；`limit` 默认 30 夹紧 1..366；`from` 默认 `to-366d`；`before` 本地午夜；错误语义见 §三。
- 兼容：无 schema 变更；只读 API；旧 `#/sync` 深链接仍可用（规范化到 `#/playback`）。

### 环境与约束

- 本机 Windows，`py -3` 3.12.10，Node v24.21.0，Docker Desktop；无本地 Go/Rust，Go 门禁走 `docker run --rm -v 'C:/Users/nick/Documents/micamera/kanjia:/src' -v 'C:/Users/nick/Documents/micamera/.gocache-r42:/gomodcache' -w /src -e GOCACHE=/gomodcache/build -e GOMODCACHE=/gomodcache/mod golang:1.26-bookworm sh -c '…'`（后台 >120s）。
- 云 CI 优先（GitHub-hosted runner）；不得注册 self-hosted runner；DNS fake-IP 阻断时用公共 DNS 覆盖，不 `-k`。
- 资源预算：CPU ≤4 核、内存 ≤6 GiB、容器 ≤6、测试录像 ≤5 GB、单次媒体实验 ≤30 分钟；`docker system prune -a` / `volume prune` 禁止。
- 凭据不得进仓库/日志/argv/报告；生产写入前需一致性备份（VACUUM INTO）与回滚方案。
- 测试经验：Playwright 需 `executable_path='C:/Program Files/Google/Chrome/Application/chrome.exe'`；`time.Local` 不能在并行测试里写（用 TZ 子进程）；`/api/recordings/days` 的 `limit` 越界是夹紧。

### 未决问题

- KJ-R65-009（ai_targets 策略闲置，待所有者确认是否要更连续录制）；KJ-R65-011（context canceled → 500 日志噪声）；KJ-R65-012（事件刚创建 raw 快照 none）；57 个 legacy 备份（780,820,480 B）待所有者决定；主机无自动维护定时器。
- 待观察：`/api/recordings/days` 长范围（>30 天）查询耗时；事件详情跳回放按钮在生产点通；`playback_ui_accept.py` 接入 integration.yml。

### 下一轮建议

- 把 `playback_ui_accept.py` 接入 `.github/workflows/integration.yml`（wall 或新 job），并在生产验收里取消事件跳转 NOT_RUN。
- 生产自然样本验证事件详情「从事件本体播放 / 从已保存的前录播放」；观察 days API 在 30 天以上范围的查询耗时与 `SegmentDayCounts` 索引使用。
- 与所有者确认 `record_mode` 是否从 `ai_targets` 改为连续录制（KJ-R65-009）；`/api/persons` context canceled 的 500 语义与日志降噪。

### 保护资产

- 真实录像 / 事件 / 人物库 / 人脸 / 人工标注 / 用户配置；57 个 legacy 备份；v0.36.89 回滚镜像；其他项目容器（fundana 等）未触碰。

### 新会话固定入口

1. 读 `AGENTS.md`、`docs/production-runbook.md`、`docs/audits/README.md`、本文件。
2. `git status` / `git log -3` / `git ls-remote origin main`；`gh release view v0.36.90`；`gh run list --limit 5`。
3. 生产只读基线：`curl /api/version`、`docker inspect kanjia`、`docker logs --since <部署时间> kanjia | grep -c ERROR`。
4. 读实际源码与 `runs/r66/` 证据；新轮次先读任务书再动手。
