# 审计登记册 — Round 68

- 生成时间：2026-12-25（Asia/Shanghai）
- 产品版本：v0.36.93（产品 commit `e499b0ac1506f9ab114b052b7eb8653d64adb945`，tag `v0.36.93`）；本轮先发 v0.36.92（`61bfa0d`），再以 v0.36.93 修 live tail 时间范围显示
- 说明：沿用 R53–R67 历史登记册；本轮只把有代码/测试/运行证据的条目升级为 FIXED；生产上线后的证据另标。未验证的写 NOT_RUN / NOT_PROD_VERIFIED / PARTIAL。

## 一、历史问题状态（沿用并更新）

| ID | 标题 | 状态 | 本轮说明 |
| --- | --- | --- | --- |
| KJ-R53-006 | AI_TARGET 录像前录/覆盖缺口 | FIXED_CODE（R65-004 根因） | 沿用；本轮未改前录保留逻辑 |
| KJ-R54-001..006 | R54 发现 | FIXED | 沿用 |
| KJ-R55-001..006 / KJ-R56-001..005 / KJ-R57-001..005 | R55–R57 发现 | FIXED | 沿用 |
| KJ-R58-005 | 原始录像状态入口 | FIXED（R64-007）+ R65-008 增强 | 沿用 |
| KJ-R58-006 | 证据窗口 | FIXED_PARTIAL | 沿用 |
| KJ-R59-001..007 | R59 发现 | 已修/部分修 | 沿用 |
| KJ-R60-001 | 自动封面不可见 | PARTIAL_PROD_EVIDENCE | 沿用 |
| KJ-R60-002..004 | 容量安全/证据/删除 | R61/R63/R64 + R65 生命周期门 | 沿用 |
| KJ-R60-005 / 006 | Rust 采用/UI 覆盖 | FIXED_PARTIAL | 沿用 |
| KJ-R61-001..004 | 自动封面延迟/采样/标签/任务生命周期 | 修 001/002/003；004 PARTIAL | 沿用 |
| KJ-R61-005 | R61 报告错误 | PARTIAL_PROD_EVIDENCE | 沿用 |
| KJ-R61-006 | UI ZIP 缺页 | FIXED | 沿用；R68 ZIP 含事件详情/重试态、live tail、HEVC/H.264、1440/1024/390/320 |
| KJ-R62-001 | 自动封面 2.5s 延迟 | FIXED（代码）+ PARTIAL（自然样本） | 沿用 |
| KJ-R62-002 / 003 | 候选 PTS / Rust 采用 | FIXED / FIXED+PROD_VERIFIED | 沿用 |
| KJ-R62-004 | 封面 job 目录/TTL/并发 | PARTIAL | 沿用 |
| KJ-R62-005 | 删除保护/竞争/unlink 不可恢复 | FIXED（R63/R64）+ R65 门 | 沿用 |
| KJ-R62-006 | 镜像/备份/临时 tar/日志无界 | FIXED + PROD_VERIFIED | 沿用；本轮生产清掉 6 个旧镜像与 6 个 /tmp tar |
| KJ-R62-007 | housekeeping backup tag 校验 | FIXED | 沿用 |
| KJ-R62-008 | 设置维护卡过期/缺失 | FIXED（R64）+ R65 | 沿用 |
| KJ-R62-009 | 自动封面自然样本 0 | OBSERVING | 沿用 |
| KJ-R62-010 / 011 / 012 | UI harness / LAB 自动封面 / 云端 integration | FIXED | 沿用；R68 wall job 新增 event detail retry acceptance 步骤（accbff8） |
| KJ-R64-001 | 删除 intent/quarantine/indexed 状态机 | FIXED（代码/测试） | 沿用 |
| KJ-R64-002 | 镜像 ID/恢复点/6GiB | FIXED（代码/测试） | 沿用 |
| KJ-R64-003 | apply 快照/锁/verify | FIXED（代码/测试） | 沿用 |
| KJ-R64-004 | runtime 恢复/卷身份/写屏障 | FIXED（代码/测试） | 沿用 |
| KJ-R64-005 | 同帧触发封面证据 | FIXED（代码/LAB） | 沿用 |
| KJ-R64-006 | 候选采样/统一决策 | FIXED（代码/测试） | 沿用 |
| KJ-R64-007 | raw 顶层字段/文案 | FIXED | 沿用 |
| KJ-R64-008 | write_summary/Go 字段/settings | FIXED | 沿用 |
| KJ-R64-009 | integration E2E | FIXED | 沿用；R68 增 event retry 门禁（accbff8） |
| KJ-R64-010 | 生产双摄像头 06:58–08:30 CST 离线 ~92 分钟 | CLOSED（根因：网络/路由器） | 沿用 |
| KJ-R65-001 | 删除 restore/unlink 未在同一 gate 再确认；rename 可能覆盖隔离文件 | FIXED_CODE | 沿用 |
| KJ-R65-002 | 正常删除缺可信 roots/身份；恢复丢元数据；分页饥饿 | FIXED_CODE | 沿用 |
| KJ-R65-003 | 离线/断流/策略闲置无法区分；日志随重建丢失 | FIXED_CODE + FIXED_LAB；PROD 待观察 | 沿用 |
| KJ-R65-004 | AI_TARGET 前录漏录（保留窗口未覆盖确认锚点上界） | FIXED_CODE | 沿用 |
| KJ-R65-005 | trigger 证据与当前封面分离；工作台滚动/键盘 | FIXED_CODE + PARTIAL | 沿用 |
| KJ-R65-006 | housekeeping 逻辑删除字节冒充物理释放；next_run 为推算 | FIXED_CODE | 沿用 |
| KJ-R65-007 | 备份 valid 不等于 restore-ready / 本次发布新鲜 | FIXED_CODE | 沿用；本轮两次部署前 guard 都验了新鲜恢复点（v0.36.92 前 age_ms=8739、v0.36.93 前 age_ms=1609，窗口 1,800,000） |
| KJ-R65-008 | 原始录像状态/cohort/PTS/证据契约；integration 必须保持 | FIXED_CODE + LAB PASS | 沿用 |
| KJ-R65-009 | 生产 `record_mode=ai_targets` 下 30–100s 段间空隙多数为策略闲置 | OBSERVED / 待所有者确认 | 沿用；未改录制策略 |
| KJ-R65-010 | LAB 断源后重连到流恢复需 ~60s | OBSERVING | 沿用 |
| KJ-R65-011 | 客户端取消请求时 `/api/persons` 返回 500 并打 ERROR | OPEN（既有行为） | 沿用；本轮部署后观测窗口内 ERROR=1，就是这条（见 KJ-R68-004） |
| KJ-R65-012 | 事件刚创建时 raw 快照 none，段闭合后 partial | OPEN | 沿用 |
| KJ-R65-013 | 事件详情「当前封面」图片 320px 溢出 2px | FIXED（v0.36.89） | 沿用；本轮 320px AFTER overflow 0 |
| KJ-R66-001 | 回放页头引用不存在的 `#wsHeadDay` | FIXED（e6e11ea） | 沿用 |
| KJ-R66-002 | 单镜头预览区高度塌陷 | FIXED（e6e11ea） | 沿用 |
| KJ-R66-003 | CI race：`recording_days_test.go` 写全局 `time.Local` | FIXED（46961fe） | 沿用；本轮 CI 全 success |
| KJ-R66-004 | `/api/recordings/days` 的 `limit` 越界是夹紧不是 400 | DOCUMENTED | 沿用 |
| KJ-R66-005 | `segment_count` 是与本地自然日有重叠的段数 | DOCUMENTED | 沿用 |
| KJ-R66-006 | 旧回放页日期条连续自然日/可选未来/无段数 | FIXED（v0.36.90） | 沿用 |
| KJ-R66-007 | 回放 UI 验收未接入 integration | FIXED（R67 7e3acc0） | 沿用 |
| KJ-R66-008 | 查询失败时日期条可能伪装成「无录像」 | FIXED（e6e11ea） | 沿用 |
| KJ-R67-001 | `days` 单独传 lens 返回 scope=lenses | FIXED（4361dbf） | 沿用；本轮 after-probe 仍符合 |
| KJ-R67-002 | `days` 逐日 SQL 放大 | FIXED（4361dbf） | 沿用 |
| KJ-R67-003 | 回放 UI/事件跳转验收未接入 integration | FIXED（7e3acc0 + bcf6c96） | 沿用；本轮 CI 51618493331 起全绿；本轮再加 event retry 步骤（accbff8） |
| KJ-R67-004 | 前录跳转后事件上下文丢失 | FIXED（6623694） | 沿用 |
| KJ-R67-005 | 镜头名双重编码乱码 | FIXED（36e0212） | 沿用；生产镜头名正常 |
| KJ-R67-006 | 浅色主题 pane 标题对比度 1.03；日期 API 失败清空日期条 | FIXED（8bad10e） | 沿用 |
| KJ-R67-007 | 生产偶发 `GET /api/events/{id}` 404 | FIXED_PARTIAL（v0.36.92 5b8ae04/16c4bc9）+ OBSERVING（根因未定位） | 本轮加 `X-Request-Id`、404 诊断日志、前端 404 一次有界退避重试与可理解失败态；见 KJ-R68-001 与二节 |
| KJ-R67-008 | 回放游标晚于最后一段时显示「该镜头当天没有录像」 | FIXED（v0.36.92 3666395；v0.36.93 e499b0a 时间带秒） | 生产 AFTER `after_last` + 「已到录像末尾」+ 两按钮；见 KJ-R68-002 |
| KJ-R67-009 | LAB ai_targets 下 events 实验 3 项失败 | 配置性，非产品缺陷 | 沿用 |
| KJ-R67-010 | 无 HEVC 解码器浏览器显示「读取失败」 | FIXED（v0.36.92 3666395）+ LAB 验证 / 生产 NOT_PROD_VERIFIED（生产 Chrome 支持 HEVC） | 能力门 + `unsupported` 状态 + 改用 720p 转码按钮；见 KJ-R68-003 |

## 二、Round 68 新条目

| ID | 标题 | 严重度 / 证据等级 | 根因与修复 | 验收 |
| --- | --- | --- | --- | --- |
| KJ-R68-001 | 事件详情 404 无诊断信息、无重试，用户只看到服务端「not found」 | P2 / 生产观察（R67）+ 代码 | 根因未定位（R67 观察，本轮未复现）。最小保护（5b8ae04）：`internal/httpapi/request_id.go` 新增 `withRequestID` 中间件（保留合法传入 `X-Request-Id`，否则生成 16 位 hex），`router.go` chain 加在 recoverer 之后、logger 之前，logger 带 `rid`；`internal/store/events_diag.go` `DiagnoseEventLookup` 读/写连接分别查 MAX(id)、COUNT(*)、可见性；`handlers_event_get.go` 404 时打 WARN `event detail not found`（rid、event_id、max_id、events、visible_read/visible_write、read_err/write_err，不含敏感信息）。前端（16c4bc9）：`api.js` 把 `x-request-id` 挂到 `ApiError.requestId`；`events.js` 详情 404 时等 600ms 重试一次，关闭/离开即取消，仍失败显示「事件暂时不可用，请稍后重试」+「重试」按钮 +「已自动重试 N 次 · 请求 <rid>」 | 生产 after-probe：`/api/version` 带 `X-Request-Id: 8f14400215501fdf`；`GET /api/events/999999999` → 404 带 rid `1b3a01f6ebc881ae`，日志 `level=WARN msg="event detail not found" rid=1b3a01f6ebc881ae event_id=999999999 max_id=27463 events=27456 visible_read=false visible_write=false`；`event_detail` id 27463 → 200 带 rid。生产 `event_detail_retry_accept` 9/9（r68sim01 一次 404→200，retryCount 1，requests 2；r68sim02 持续 404→文案+按钮，requests 4 手动重试）；LAB 9/9；单测 `TestRequestIDMiddlewareSetsHeaderAndContext` / `TestEventDetailNotFoundLogsDiagnostics` 通过 |
| KJ-R68-002 | 回放 live tail：当天有录像、游标在最后已索引段之后却显示「该镜头当天没有录像」；无回到最后一段/刷新入口 | P2 / LAB 复现 + 生产 BEFORE 截图（v0.36.91） | `coordinator.js` 新增 `PANE.AFTER_LAST`，`plan()` 在无段时区分 GAP / AFTER_LAST / NO_RECORDING（`hasAny && !between && ms >= last.end_ms`）；`playback.js` STATE_TEXT 增「已到录像末尾」，offText 显示最后一段时段 +「正在等待新录像」，`.sw-tail`（回到最后一段）/`.sw-refresh`（刷新新段）按钮；`tick` 每 10s 检查 AFTER_LAST 并重读 `/api/recordings`；`updateConsole`/`locateCounts`/`driftInfo` 增 tail 计数与标签；`workspace.js` 同步。v0.36.93 把时段格式从 HH:MM 改为 HH:MM:SS（`fmtHMS`） | BEFORE（v0.36.91）`live_tail.pane.state=no_recording`、stateText「该镜头当天没有录像」、tail/refresh=false；AFTER（v0.36.93）state=`after_last`、stateText「已到录像末尾」、offText「当天录像已到已索引的最后一段（09:30:51–09:31:07），正在等待新录像」、tail=true refresh=true；生产 `playback_ui_accept` 41/41（点 .sw-tail 后重读段列表，落点在最后段内）；LAB 43/43；`coordinator_test.mjs` / `workspace_test.mjs` 37 pass |
| KJ-R68-003 | 无 HEVC 解码器浏览器里 HEVC pane 显示「读取失败」；直接打开回放页时默认画质变 0（原画） | P2 / LAB 复现（Playwright chromium）+ 源码 | 两处叠加：(a) `playback.js` `playHeight` 初始化 `Number(S.cfg && S.cfg.playback_height)` 在 `S.cfg=null`（直接打开 #/playback）时得到 `Number(null)=0`（原画）——改为 `S.cfg ? S.cfg.playback_height : undefined`，空值回退 720；(b) 建源前能力门：`transcoded && !playHeight && !supportsHEVC(p.video)` → `PANE.UNSUPPORTED`，文案「当前浏览器不支持 HEVC 编码，请换用支持 HEVC 的浏览器，或在画质中选择 720p 转码」，按钮「改用 720p 转码播放」（设 playHeight=720 + localStorage + wsQual + jumpTo）；`coordinator.js` 增 `PANE.UNSUPPORTED`。转码/网络/文件失败仍为 ERROR「读取失败/转码超时」 | LAB Playwright chromium：HEVC lens state=`unsupported`、文案含「当前浏览器不支持 HEVC 编码」、`.sw-hevc` 可见，点击后 ready 且 src 含 `codec=h264&h=720`；H.264 正常；`playback_multi_accept` 4 路/6 路：无解码器 HEVC pane 记 `undecodable_hevc`，其余 pane ready，工作区不整体失败（55/55）。生产 Chrome 支持 HEVC（hvc1/hev1 probably）：HEVC 原画直放 ready（NOT_PROD_VERIFIED：unsupported 状态只在 LAB 验） |
| KJ-R68-004 | 部署后观测窗口内 1 条 ERROR：`GET /api/persons` 500（`rid=6ed73d5bf11f8609`） | P3 / 生产确认（既有 KJ-R65-011） | 客户端取消请求被 `handleListPersons` 当作 500（`internal/httpapi/handlers_persons.go:25-31`）。本轮未改，沿用 KJ-R65-011 | 观测窗口 ERROR=1 即此条；直连 `/api/persons` 200（R65 已验证）；无数据影响 |
| KJ-R68-005 | live tail 时段文本用 HH:MM 显示成「（09:18–09:18）」，同分钟段不可读 | P3 / 生产 AFTER 截图（v0.36.92） | v0.36.92 用 `fmtHM`；v0.36.93（e499b0a）改 `fmtHMS`，`playback.js` 文案「（09:30:51–09:31:07）」 | 生产 AFTER 截图（v0.36.93）与 flow 中带秒；playback_ui_accept 41/41 |
| KJ-R68-006 | 生产 live tail 验收脚本竞态：点击「回到最后一段」后用点击前抓的段列表判断落点 | 测试脚本缺陷 / 生产首跑复现 | 生产上点击前新段已索引，旧段 `end_ms` 不含新 `t` → 误判 FAIL。修（aafc22b）：点击后重读 `/api/recordings` 再判定 | 复跑 41/41（`runs/r68/prod-ui-accept.json`） |
| KJ-R68-007 | `event_detail_retry_accept.py` 把事件列表轮询的 `/api/events/{id}` 计进详情请求数（requests=7，期望 4） | 测试脚本缺陷 / 生产首跑复现 | `events.js pollTick` 会为列表中待轮询事件各请求一次详情。修（09dd8a3）：只计目标事件 `/api/events/<ev_id>$`；integration 首跑（51704465864）又复现：列表 pollTick 每 2.5s 读同一事件详情 → 再修 0f6291d（列表回答置终态、不轮询） | 复跑 9/9（`runs/r68/prod-event-retry.json`）；integration 51706914651 |
| KJ-R68-008 | 生产偶发事件详情 404 本轮未复现 | P3 / 观察 | after-probe 详情 200、404 诊断日志字段齐备；无新 404 记录 | OBSERVING |
| KJ-R68-009 | 生产告警评估读到过期的段结尾：部署后 20 分钟 21 条 `alerts: segment end went backwards, ignoring the read`（3 路镜头 5/8/8） | P3 / 生产确认（日志）[存疑：与 404 的关系未证] | `internal/runtime/alerts.go:404-424` `settleSegmentEnd` 守卫：某路段的 `end` 小于上次见过的值且差距超过 `alertGapGrace` 时打 WARN 并沿用旧值。实测读到的段结尾比已见值旧 15–43 分钟（`read_age_ms` 918,517–2,604,836；`seen_age_ms` 64,858–694,466），说明连接池里某条连接仍在旧快照上回答。守卫已挡住（沿用旧值），未见由此产生的错报；与 KJ-R67-007 事件详情 404 的可能关联（同一旧快照机制）未证实 | 日志计数 21 条 / 20 分钟，`runs/r68/observe-20min.json` warn_sample；无 ERROR/panic 增加 |

## 三、本轮验证证据（摘要）

- 单测：`docker golang:1.26-bookworm go test ./...` → 36 ok / 0 FAIL（`runs/r68/gate-full.log`）；httpapi 目标测试（request id + 404 诊断）ok 0.814s；前端 `node --check`、`check_js_syntax.py` 27/0、`check_encoding.py` 1028/0、`node --test coordinator_test.mjs workspace_test.mjs` 37 pass。
- LAB（浏览器，v0.36.92-dev 镜像）：`playback_ui_accept.py` 43/43（`runs/r68/lab-ui-accept2.json`）；`event_detail_retry_accept.py` 9/9（`runs/r68/lab-event-retry.json`）；`playback_multi_accept.py` 55/55（沿用 R67 脚本，HEVC 容忍规则）。
- 生产 BEFORE：`runs/r68/shots-before/` 11 张（v0.36.91 `213f244`，全部 overflow 0）；生产 AFTER：`runs/r68/shots-after/` 11 张（v0.36.93 `e499b0a`，全部 overflow 0）；flow 见 evidence JSON `before.flow` / `after.flow`。
- 生产 UI 验收：`playback_ui_accept.py` 41/41（`runs/r68/prod-ui-accept.json`，首跑 1 FAIL 为 KJ-R68-006 脚本竞态，修脚本后复跑通过）；`event_detail_retry_accept.py` 9/9（`runs/r68/prod-event-retry.json`，首跑 1 FAIL 为 KJ-R68-007 计数缺陷，修脚本后复跑通过）。
- 生产只读探针 `runs/r68/after-probe.json`：版本 v0.36.93 / commit e499b0a；`X-Request-Id` 响应头；详情 200（rid `a5f851c6abfe5434`）；不存在事件 404 + 诊断日志（rid `1b3a01f6ebc881ae`，visible_read=false visible_write=false）；`/api/recordings/days` scope all 7 天、最新 2026-12-25 582 段；主机镜像/容器/磁盘/日志。
- 部署门禁：v0.36.92 与 v0.36.93 各两次 `guard.py pre/post` 0 failures；v0.36.92 前备份 `bk-20261225-092609-v0.36.91`（17,854,464 B，age_ms=8739）；v0.36.93 前备份 `bk-20261225-093609-v0.36.92`（17,899,520 B，age_ms=1609）；部署后无新增 ERROR。
- 观测：`runs/r68/observe-early.json`（01:46:33Z）与 `runs/r68/observe-20min.json`（01:57:48Z，部署后 ~20 分钟）：error 1（KJ-R68-004）、warn 118（其中 21 条为 KJ-R68-009 的 backwards 守卫）、panic 0、healthy、restarts 0、/vol5 9%。
- CI：51701037429（61bfa0d）success；51702234471（e499b0a）success；51702824396（accbff8）success；51703694512（aafc22b）success；51704161584（09dd8a3）success；Release 51701041838 / 51702239688 success（各 7 资产）；51706914672（0f6291d）success；integration 51704465864（09dd8a3）wall failure（列表轮询计数，见 KJ-R68-007），integration 51706914651（0f6291d）success（wall=success，continuity=success）。

## 四、遗留风险

- KJ-R67-007 / KJ-R68-008：事件详情偶发 404 根因仍未定位；本轮只加诊断与有界重试。若再次出现，可用响应头 `X-Request-Id` 与日志 `event detail not found` 对齐（visible_read/visible_write 可区分读连接/写连接可见性）。
- KJ-R65-011（客户端取消 → `/api/persons` 500 ERROR）仍在；观测窗口内 1 条 ERROR 即此条。
- KJ-R68-009：告警评估 20 分钟内 21 次读到过期段结尾（旧 15–43 分钟），守卫沿用旧值；若旧快照机制同样作用于事件详情读取，可能是 KJ-R67-007 的根因线索（未证）。
- KJ-R65-012（事件刚创建时 raw none → 段闭合后 partial）仍在。
- HEVC「编码不支持」状态只在 Playwright chromium（无 HEVC 解码器）验证；生产 Chrome 支持 HEVC，生产路径只验到「原画直放 ready」与「切 720p 转码 ready」，未在生产复现 unsupported 状态（NOT_PROD_VERIFIED）。
- 生产回放页默认画质来自 `/api/settings` 的 `playback_height=720`；直接打开 #/playback 时若 `S.cfg` 未加载，现在回退 720（原为 0=原画）——如果用户显式选了原画，仍以 localStorage 为准。
- 4/6 路 LAB 多镜头验收里 HEVC pane 的无解码器情形以 `undecodable_hevc` 容忍（脚本层），产品层为 `unsupported` 状态（本轮新增）；LAB 里 `lab-3..6` 仍是旧库行（镜头名乱码），仅 LAB。
- 生产仍运行 `record_mode=ai_targets`，段间 30–100s 空隙属策略闲置（KJ-R65-009，待所有者确认）。

## 五、下一轮建议

- 若再出现事件详情 404：用 `X-Request-Id` 找日志行，对比 visible_read / visible_write 与 max_id，判断是 SQLite 读快照还是写入时序。
- 修 KJ-R65-011（`handlers_persons.go:25-31` 把 `context canceled` 当 500）。
- 在生产非 Chrome 浏览器（Safari/Firefox）验证 HEVC 不支持状态的真实文案与按钮。
- 观察 live tail 每 10s 重读段列表在长时间挂机下的请求量。
