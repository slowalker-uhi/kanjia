# 审计登记册 — Round 66

- 生成时间：2026-12-24（Asia/Shanghai）
- 产品版本：v0.36.90（产品 commit `29c8040e7825de1e03d152b8341a4fbe48596574`，tag `v0.36.90`）；后续测试提交 `46961fe` 只改测试与验收脚本，不改产品代码
- 说明：沿用 R53–R65 历史登记册；本轮只把有代码/测试/运行证据的条目升级为 FIXED；生产上线后证据另标。未验证的写 NOT_RUN / NOT_PROD_VERIFIED / PARTIAL。

## 一、历史问题状态（沿用并更新）

| ID | 标题 | 状态 | 本轮说明 |
| --- | --- | --- | --- |
| KJ-R53-006 | AI_TARGET 录像前录/覆盖缺口 | FIXED_CODE（R65-004 根因） | 沿用；本轮未改保留窗口逻辑 |
| KJ-R54-001..006 | R54 发现 | FIXED | 沿用，无回归证据 |
| KJ-R55-001..006 / KJ-R56-001..005 / KJ-R57-001..005 | R55–R57 发现 | FIXED | 沿用 |
| KJ-R58-005 | 原始录像状态入口 | FIXED（R64-007）+ R65-008 增强 | 沿用；本轮回放日期切换未改事件详情 raw 字段 |
| KJ-R58-006 | 证据窗口 | FIXED_PARTIAL | 沿用 |
| KJ-R59-001..007 | R59 发现 | 已修/部分修 | 沿用 |
| KJ-R60-001 | 自动封面不可见 | PARTIAL_PROD_EVIDENCE | 沿用；R65 的当前封面 provenance 列保留 |
| KJ-R60-002..004 | 容量安全/证据/删除 | R61/R63/R64 状态 + R65 生命周期门 | 沿用；本轮未改删除路径 |
| KJ-R60-005 / 006 | Rust 采用/UI 覆盖 | FIXED_PARTIAL | 沿用；本轮无 Rust 改动 |
| KJ-R61-001..004 | 自动封面延迟/采样/标签/任务生命周期 | 修 001/002/003；004 PARTIAL | 沿用 |
| KJ-R61-005 | R61 报告错误 | PARTIAL_PROD_EVIDENCE | 沿用 |
| KJ-R61-006 | UI ZIP 缺页 | FIXED | R66 ZIP 含回放单/多镜头/日期弹层/同步/事件/相机/运维/设置；见 UI-UX-ROUND-66.md |
| KJ-R62-001 | 自动封面 2.5s 延迟 | FIXED（代码）+ PARTIAL（自然样本） | 沿用 |
| KJ-R62-002 / 003 | 候选 PTS / Rust 采用 | FIXED / FIXED+PROD_VERIFIED | 沿用 |
| KJ-R62-004 | 封面 job 目录/TTL/并发 | PARTIAL | 沿用 |
| KJ-R62-005 | 删除保护/竞争/unlink 不可恢复 | FIXED（R63/R64）+ R65 门 | 沿用 |
| KJ-R62-006 | 镜像/备份/临时 tar/日志无界 | FIXED + PROD_VERIFIED | 沿用 |
| KJ-R62-007 | housekeeping backup tag 校验 | FIXED | 沿用 |
| KJ-R62-008 | 设置维护卡过期/缺失 | FIXED（R64）+ R65 | 沿用 |
| KJ-R62-009 | 自动封面自然样本 0 | OBSERVING | 沿用 |
| KJ-R62-010 / 011 / 012 | UI harness / LAB 自动封面 / 云端 integration | FIXED | 沿用；R66 新增 playback_ui_accept.py（本地 LAB 与生产运行，尚未接入 integration.yml，见 KJ-R66-007） |
| KJ-R64-001 | 删除 intent/quarantine/indexed 状态机 | FIXED（代码/测试） | 沿用 |
| KJ-R64-002 | 镜像 ID/恢复点/6GiB | FIXED（代码/测试） | 沿用 |
| KJ-R64-003 | apply 快照/锁/verify | FIXED（代码/测试） | 沿用 |
| KJ-R64-004 | runtime 恢复/卷身份/写屏障 | FIXED（代码/测试） | 沿用 |
| KJ-R64-005 | 同帧触发封面证据 | FIXED（代码/LAB） | 沿用 |
| KJ-R64-006 | 候选采样/统一决策 | FIXED（代码/测试） | 沿用 |
| KJ-R64-007 | raw 顶层字段/文案 | FIXED | 沿用 |
| KJ-R64-008 | write_summary/Go 字段/settings | FIXED | 沿用 |
| KJ-R64-009 | integration E2E | FIXED | 沿用；R66 增加回放 UI 验收（KJ-R66-007） |
| KJ-R64-010 | 生产双摄像头 06:58–08:30 CST 离线 ~92 分钟 | CLOSED（根因确认：网络/路由器） | 沿用 |
| KJ-R65-001 | 删除 restore/unlink 未在同一 gate 再确认；rename 可能覆盖隔离文件 | FIXED_CODE | 沿用 |
| KJ-R65-002 | 正常删除缺可信 roots/身份；恢复丢元数据；分页饥饿 | FIXED_CODE | 沿用 |
| KJ-R65-003 | 离线/断流/策略闲置无法区分；日志随重建丢失 | FIXED_CODE + FIXED_LAB；PROD 待观察 | 沿用；本轮回放缺口带在统一回放工作区仍可见（AFTER gapButtons 27） |
| KJ-R65-004 | AI_TARGET 前录漏录（保留窗口未覆盖确认锚点上界） | FIXED_CODE | 沿用 |
| KJ-R65-005 | trigger 证据与当前封面分离；工作台滚动/键盘 | FIXED_CODE + PARTIAL | 沿用 |
| KJ-R65-006 | housekeeping 逻辑删除字节冒充物理释放；next_run 为推算 | FIXED_CODE | 沿用 |
| KJ-R65-007 | 备份 valid 不等于 restore-ready / 本次发布新鲜 | FIXED_CODE | 沿用；本轮部署前 guard 再验 `bk-20261224-194201-v0.36.89`（age_ms=1517，窗口 1,800,000） |
| KJ-R65-008 | 原始录像状态/cohort/PTS/证据契约；integration 必须保持 | FIXED_CODE + LAB PASS | 沿用 |
| KJ-R65-009 | 生产 `record_mode=ai_targets` 下 30–100s 段间空隙多数为策略闲置 | OBSERVED / 待所有者确认 | 沿用；本轮未改录制策略；`/api/recordings/days` 的段数只反映已索引段 |
| KJ-R65-010 | LAB 断源后重连到流恢复需 ~60s | OBSERVING | 沿用 |
| KJ-R65-011 | 客户端取消请求时 `/api/persons` 返回 500 并打 ERROR | OPEN（既有行为） | 沿用；本轮部署后 20 分钟窗口 ERROR=0（本轮观测窗口内未复现） |
| KJ-R65-012 | 事件刚创建时 raw 快照 none，段闭合后 partial | OPEN | 沿用 |
| KJ-R65-013 | 事件详情「当前封面」图片 320px 溢出 2px | FIXED（v0.36.89） | 沿用；本轮 AFTER 320px 截图 overflow 0 |

## 二、Round 66 新条目

| ID | 标题 | 严重度 | 证据等级 | 状态 | 说明 / 验收 |
| --- | --- | --- | --- | --- | --- |
| KJ-R66-001 | 回放页头引用了不存在的 `#wsHeadDay`，整页渲染抛 TypeError | P1 | LAB 复现（runs/r66/ui_debug.py、idscan.py） | FIXED（e6e11ea） | 新页头模板漏了 `#wsHeadDay`，`updateConsole` 取 null 后 `.textContent` 抛错，回放页空白。修复：h2 内加 `<span class="badge mono" id="wsHeadDay" title="当前查看的日期">`。验收：LAB `playback_ui_accept.py` 36 项全过；生产 37 项全过（runs/r66/ui-accept-prod.json） |
| KJ-R66-002 | 单镜头预览区高度塌陷到 ~43px | P2 | LAB 复现（截图 + 实测） | FIXED（e6e11ea） | 第一版用 `flex:1 1 auto` + `aspect-ratio:auto` 让 stage 被 caption 挤扁；改回只限最大高度：`@media(min-width:721px){.view-pane[data-mode="single"] .sw-focus .sw-stage{max-height:clamp(220px,calc(100dvh - 400px),500px)}}`。验收：生产 1440×900 preview 543px、previewBottom 810、timelineTop 827（< 900，时间轴首屏可见） |
| KJ-R66-003 | CI race：`recording_days_test.go` 直接写全局 `time.Local` | P2 | CI 复现（51576463018） | FIXED（46961fe） | `race detected during execution of test`：Write 在 `internal/httpapi/recording_days_test.go:430 / :468`（`time.Local = time.FixedZone(...)`），Previous read 在 `net/http.(*conn).setState → time.Now()`（httptest server goroutine）。修复：`TestRecordingDaysAPILimitCap` 删除 time.Local 赋值；`TestRecordingDaysAPILocalTimezone` 改为子进程（`KJ_R66_TZ_CHILD=1` + `TZ=Asia/Shanghai`，输出含 `--- PASS: TestRecordingDaysAPILocalTimezone` 才算过，子进程断言 `time.Now().Zone()` offset == 8*3600）。本地 `go test -race -run ^TestRecordingDaysAPI ./internal/httpapi` ok 31.806s |
| KJ-R66-004 | `/api/recordings/days` 的 `limit` 越界是夹紧不是 400 | P3 | 生产确认（after-probe.json） | DOCUMENTED（设计如此） | `limit=abc` → 400「limit 不是有效数字」；`from>to` → 400「时间范围无效：结束时间必须晚于开始时间」；`before=2026-13-40` → 400「before 需为 YYYY-MM-DD」；`limit=0` → 200 夹紧到 1；`limit=9999` → 200 夹紧到 366；`lens=no-such` → 200 空列表。语义写进 ROUND-66-REPORT 与 `docs/ui-feature-map.md` |
| KJ-R66-005 | `segment_count` 是「与本地自然日有重叠的段数」，跨午夜段计入两天 | P3 | 生产确认 | DOCUMENTED（设计如此） | 定义：`SELECT lens_id, COUNT(*) FROM segments WHERE start_ms < dayEnd AND end_ms > dayStart AND start_ms <= now`。生产交叉核对 2026-12-24：all 627 == 室内 170 + 院子#1 178 + 院子#2 279；室内 170 == `/api/recordings` 当日重叠段 170；`/api/recordings/days` 返回 `timezone: local`、`tz_offset_min: 480`，日期边界为本地午夜 |
| KJ-R66-006 | 旧回放页日期条是 7 个连续自然日，可选到未来日期、无段数、无「全部日期」 | P2 | 生产 BEFORE（v0.36.89 截图 + 探针） | FIXED（v0.36.90） | BEFORE：日期条 2026-12-18..12-24 无段数，点下一天选中 2026-12-25（未来日）；`#wsDaysCard` 不存在；`/api/recordings/days` 404。AFTER：日期条只列有录像的日期并带段数（83/68/127/62/92/175/170），`#wsDate` max=today，输入明天夹到今天，未来日/无录像日/早于已加载范围三种空态文案 + 跳转；`#wsDaysAll` 弹层列出 13 个有录像日期（当前镜头/全部可回放镜头两种范围）。验收：生产 UI 验收 37 项 + AFTER 截图 22 张 |
| KJ-R66-007 | 回放 UI 验收只有单元测试，缺真实浏览器验收 | P2 | 代码 + LAB + 生产 | FIXED（9ff06ac + 46961fe） | 新增 `scripts/testing/playback_ui_accept.py`（Playwright 1440×900）：导航唯一回放入口、日期条只含 API 日期且带段数、默认日=最近有录像日、`#wsDate.max`=今天、单↔多镜头保留 day/t、上/下一个有录像日跳转、未来日期夹到今天、`#/sync` 规范化到 `#/playback` 且保留 day/t、390 宽「更多」菜单无多镜头/回放、1440/1024/390/320 无溢出、预览高度有界、时间轴首屏可见、日期按钮键盘可达、播放前进。LAB 36/36、生产 37/37（生产额外 1 项：相机「查看回放」链接指向 `#/playback`）。本轮在本地 LAB 与生产运行；尚未接入 `.github/workflows/integration.yml`（integration 仍是 R65 的 wall + continuity 两项，下一轮建议加入） |
| KJ-R66-008 | 查询失败时日期条可能伪装成「无录像」 | P2 | 代码 + 单测/验收 | FIXED（e6e11ea） | `loadDays` 失败时 `daysError` 置位并保留旧列表（append 失败不清空），日期条显示错误态 + 重试按钮 `#wsDaysRetry`；`AbortController` + `daysSeq` 防止快速切换时旧响应覆盖新状态；`refreshDaysScope` 在 scope 变化后重取。验收：`workspace_test.mjs` 22 项（recordedDayKeys/dayStatsOf/pickRecordedDay/stepRecordedDay/nearestRecordedDay/normalizeDayInput 等）全过 |

## 三、本轮验证证据（摘要）

- 单测：`docker golang:1.26-bookworm go test ./...` → 36 ok / 0 FAIL（修复 race 前的全量；之后 `-race -run ^TestRecordingDaysAPI ./internal/httpapi` ok 31.806s）。
- 前端：`check_js_syntax.py` 27/0；`check_encoding.py` 1019/0；`node --test scripts/testing/workspace_test.mjs` 22 pass 0 fail。
- LAB：`playback_ui_accept.py` 36 项 0 失败（`runs/r66/ui-accept.json`）。
- 生产：BEFORE 20 张（v0.36.89 `c62466b`）+ AFTER 22 张（v0.36.90 `29c8040`），全部 `overflow_px=0`；生产 UI 验收 37 项 0 失败（`runs/r66/ui-accept-prod.json`）。
- 生产只读探针 `runs/r66/after-probe.json`：13 个有录像日期；分页 `limit=1` → `['2026-12-24']` `has_more=true` `next_before=2026-12-24`，再取 → `['2026-12-23']`；错误语义见 KJ-R66-004。

## 四、遗留风险

- 事件详情「跳回放」按钮在生产的两次 UI 验收都记 NOT_RUN（当日首事件无 coverage 按钮），未在生产点通；LAB 同理。
- 日期条默认跳「最近有录像日」只在有 days 时生效；若 `/api/recordings/days` 长时间失败，页面停在今天并显示错误态（不伪装空）。
- `/api/recordings/days` 逐日一查（最多 366 天），大范围查询在慢盘上可能慢；本轮生产 13 天查询正常。
- KJ-R65-009（ai_targets 策略闲置）、KJ-R65-011、KJ-R65-012 仍未修。

## 五、下一轮建议

- 生产点通「事件详情 → 从事件本体播放 / 从已保存的前录播放」并在验收脚本里取消 NOT_RUN。
- 观察 `/api/recordings/days` 在 30 天以上的查询耗时与 `SegmentDayCounts` 索引使用情况。
- 如需更连续的录像，与所有者确认 `record_mode` 是否从 `ai_targets` 改为连续录制（KJ-R65-009）。
