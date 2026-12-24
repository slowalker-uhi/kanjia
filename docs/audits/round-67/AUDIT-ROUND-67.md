# 审计登记册 — Round 67

- 生成时间：2026-12-24（Asia/Shanghai）
- 产品版本：v0.36.91（产品 commit `213f2447972c30ab696276d1b3bc12e9b4e7d558`，tag `v0.36.91`）
- 说明：沿用 R53–R66 历史登记册；本轮只把有代码/测试/运行证据的条目升级为 FIXED；生产上线后的证据另标。未验证的写 NOT_RUN / NOT_PROD_VERIFIED / PARTIAL。

## 一、历史问题状态（沿用并更新）

| ID | 标题 | 状态 | 本轮说明 |
| --- | --- | --- | --- |
| KJ-R53-006 | AI_TARGET 录像前录/覆盖缺口 | FIXED_CODE（R65-004 根因） | 沿用；本轮未改前录保留逻辑 |
| KJ-R54-001..006 | R54 发现 | FIXED | 沿用 |
| KJ-R55-001..006 / KJ-R56-001..005 / KJ-R57-001..005 | R55–R57 发现 | FIXED | 沿用 |
| KJ-R58-005 | 原始录像状态入口 | FIXED（R64-007）+ R65-008 增强 | 沿用；本轮回放跳转保留事件上下文，未改 raw 字段 |
| KJ-R58-006 | 证据窗口 | FIXED_PARTIAL | 沿用 |
| KJ-R59-001..007 | R59 发现 | 已修/部分修 | 沿用 |
| KJ-R60-001 | 自动封面不可见 | PARTIAL_PROD_EVIDENCE | 沿用 |
| KJ-R60-002..004 | 容量安全/证据/删除 | R61/R63/R64 + R65 生命周期门 | 沿用；本轮未改删除路径 |
| KJ-R60-005 / 006 | Rust 采用/UI 覆盖 | FIXED_PARTIAL | 沿用；本轮无 Rust 改动 |
| KJ-R61-001..004 | 自动封面延迟/采样/标签/任务生命周期 | 修 001/002/003；004 PARTIAL | 沿用 |
| KJ-R61-005 | R61 报告错误 | PARTIAL_PROD_EVIDENCE | 沿用 |
| KJ-R61-006 | UI ZIP 缺页 | FIXED | R67 ZIP 含回放单/多镜头、4/6 路 LAB 网格、日期弹层、日期失败重试、事件跳转、#/sync 兼容；见 UI-UX-ROUND-67.md |
| KJ-R62-001 | 自动封面 2.5s 延迟 | FIXED（代码）+ PARTIAL（自然样本） | 沿用 |
| KJ-R62-002 / 003 | 候选 PTS / Rust 采用 | FIXED / FIXED+PROD_VERIFIED | 沿用 |
| KJ-R62-004 | 封面 job 目录/TTL/并发 | PARTIAL | 沿用 |
| KJ-R62-005 | 删除保护/竞争/unlink 不可恢复 | FIXED（R63/R64）+ R65 门 | 沿用 |
| KJ-R62-006 | 镜像/备份/临时 tar/日志无界 | FIXED + PROD_VERIFIED | 沿用 |
| KJ-R62-007 | housekeeping backup tag 校验 | FIXED | 沿用 |
| KJ-R62-008 | 设置维护卡过期/缺失 | FIXED（R64）+ R65 | 沿用 |
| KJ-R62-009 | 自动封面自然样本 0 | OBSERVING | 沿用 |
| KJ-R62-010 / 011 / 012 | UI harness / LAB 自动封面 / 云端 integration | FIXED | 沿用；R67 把回放 UI 验收与事件跳转接入 integration（KJ-R67-003） |
| KJ-R64-001 | 删除 intent/quarantine/indexed 状态机 | FIXED（代码/测试） | 沿用 |
| KJ-R64-002 | 镜像 ID/恢复点/6GiB | FIXED（代码/测试） | 沿用 |
| KJ-R64-003 | apply 快照/锁/verify | FIXED（代码/测试） | 沿用 |
| KJ-R64-004 | runtime 恢复/卷身份/写屏障 | FIXED（代码/测试） | 沿用 |
| KJ-R64-005 | 同帧触发封面证据 | FIXED（代码/LAB） | 沿用 |
| KJ-R64-006 | 候选采样/统一决策 | FIXED（代码/测试） | 沿用 |
| KJ-R64-007 | raw 顶层字段/文案 | FIXED | 沿用 |
| KJ-R64-008 | write_summary/Go 字段/settings | FIXED | 沿用 |
| KJ-R64-009 | integration E2E | FIXED | 沿用；R67 增加回放 UI/日期失败/多镜头/事件跳转门禁（KJ-R67-003） |
| KJ-R64-010 | 生产双摄像头 06:58–08:30 CST 离线 ~92 分钟 | CLOSED（根因：网络/路由器） | 沿用 |
| KJ-R65-001 | 删除 restore/unlink 未在同一 gate 再确认；rename 可能覆盖隔离文件 | FIXED_CODE | 沿用 |
| KJ-R65-002 | 正常删除缺可信 roots/身份；恢复丢元数据；分页饥饿 | FIXED_CODE | 沿用 |
| KJ-R65-003 | 离线/断流/策略闲置无法区分；日志随重建丢失 | FIXED_CODE + FIXED_LAB；PROD 待观察 | 沿用；本轮回放缺口带仍可见（AFTER gapButtons 27） |
| KJ-R65-004 | AI_TARGET 前录漏录（保留窗口未覆盖确认锚点上界） | FIXED_CODE | 沿用 |
| KJ-R65-005 | trigger 证据与当前封面分离；工作台滚动/键盘 | FIXED_CODE + PARTIAL | 沿用 |
| KJ-R65-006 | housekeeping 逻辑删除字节冒充物理释放；next_run 为推算 | FIXED_CODE | 沿用 |
| KJ-R65-007 | 备份 valid 不等于 restore-ready / 本次发布新鲜 | FIXED_CODE | 沿用；本轮部署前 guard 再验 `bk-20261224-222158-v0.36.90`（age_ms=5941，窗口 1,800,000） |
| KJ-R65-008 | 原始录像状态/cohort/PTS/证据契约；integration 必须保持 | FIXED_CODE + LAB PASS | 沿用 |
| KJ-R65-009 | 生产 `record_mode=ai_targets` 下 30–100s 段间空隙多数为策略闲置 | OBSERVED / 待所有者确认 | 沿用；未改录制策略 |
| KJ-R65-010 | LAB 断源后重连到流恢复需 ~60s | OBSERVING | 沿用 |
| KJ-R65-011 | 客户端取消请求时 `/api/persons` 返回 500 并打 ERROR | OPEN（既有行为） | 沿用；本轮部署后观测窗口内 ERROR=0 |
| KJ-R65-012 | 事件刚创建时 raw 快照 none，段闭合后 partial | OPEN | 沿用 |
| KJ-R65-013 | 事件详情「当前封面」图片 320px 溢出 2px | FIXED（v0.36.89） | 沿用；本轮 AFTER 320px 截图 overflow 0 |
| KJ-R66-001 | 回放页头引用不存在的 `#wsHeadDay` | FIXED（e6e11ea） | 沿用；本轮回放页正常渲染 |
| KJ-R66-002 | 单镜头预览区高度塌陷 | FIXED（e6e11ea） | 沿用；生产 1440×900 preview 500px、timelineTop 827 |
| KJ-R66-003 | CI race：`recording_days_test.go` 写全局 `time.Local` | FIXED（46961fe） | 沿用；本轮 CI 51602844353 4/4 success |
| KJ-R66-004 | `/api/recordings/days` 的 `limit` 越界是夹紧不是 400 | DOCUMENTED | 沿用；本轮 after-probe 再次确认 |
| KJ-R66-005 | `segment_count` 是与本地自然日有重叠的段数 | DOCUMENTED | 沿用；本轮交叉核对 12-24 all 941 == 206+307+430 |
| KJ-R66-006 | 旧回放页日期条连续自然日/可选未来/无段数 | FIXED（v0.36.90） | 沿用；本轮 AFTER 日期条带段数、无未来日 |
| KJ-R66-007 | 回放 UI 验收未接入 integration | FIXED（R67 7e3acc0）；integration 51618493331（bcf6c96）success | 见 KJ-R67-003 |
| KJ-R66-008 | 查询失败时日期条可能伪装成「无录像」 | FIXED（e6e11ea） | 沿用；本轮 LAB 浏览器失败路径验证见 KJ-R67-006 |

## 二、Round 67 新条目

| ID | 标题 | 严重度 / 证据等级 | 根因与修复 | 验收 |
| --- | --- | --- | --- | --- |
| KJ-R67-001 | `GET /api/recordings/days` 单独传 `lens=` 时返回 `scope="lenses"`，与文档的 `all | lens | lenses` 语义不一致 | P2 / 生产确认（R66 after-probe）+ 代码 | `parseRecordingDaysScope()` 把 lens 也归一成 lenses 列表。修复（4361dbf）：`lens` → `scope=lens`、`lenses=[lens]`；`lenses=` 去重保序 → `scope=lenses`；`lens` 与非空 `lenses` 同传 → `lenses` 优先；空串视为未传 → `all`；`>64` 个 lens → 400 `lenses 最多 64 个`。契约测试 `TestRecordingDaysAPIScopeContract` / `TestParseRecordingDaysScopeContract` | 生产 after-probe `scope_contract`：all→'all' lenses []；lens→'lens' [L1]；lenses(3)→'lenses' 3 个；lens+lenses→'lenses'；empty_lens→'all'；dup→去重 1 个；65 个→400 |
| KJ-R67-002 | `/api/recordings/days` 逐日一条 SQL 放大（7/30/90/366 天 = 8/31/91/367 次查询） | P2 / 生产确认（R66 before 实测） | `store.RecordingDays` 对每一天调用 `SegmentDayCounts`。修复（4361dbf）：改为 31 天一块的有界 span 查询（`SELECT lens_id,start_ms,end_ms ... WHERE start_ms < chunkEnd AND end_ms > chunkStart AND start_ms <= now [AND lens_id IN] LIMIT cap+1`），Go 侧按本地午夜 `time.Date` 切天；块内超过 50000 行回退逐日 `SegmentDayCounts`。保留 `recordingDaysByDay` 等价路径做测试对照 | 等价对照 16 组（跨午夜/未来段/lens 过滤/before/limit/空库）+ DST America/New_York 2026-03-08 与 11-01；SQL 次数 7d 8→1、30d 31→1、90d 91→3、366d 367→12；生产 before 7d all p50 44.01/p95 81.26ms，after 7d all 19.6/69.1ms、30d all 27.7/61.8、90d all 37.8/52.9、366d all 34.5/46.0（`runs/r67/perf_prod_*.json`）；EXPLAIN：chunk lens/lenses 走 `idx_segments_lens_start`，all scope 为 `SCAN segments` |
| KJ-R67-003 | 回放 UI 验收只在手工运行，未接入 integration；事件跳转从未在 CI 验收 | P2 / 代码 + CI 确认 | integration.yml wall job 增加 3 步：`playback_ui_accept.py`（--state 读 LAB 口令，不上命令行）、`playback_fail_accept.py`（日期 API 500→重试）、`playback_multi_accept.py`（4/6 路网格）；continuity job 在 events 后增加 `event_jump_accept.py --require-coverage`；artifact 上传对应 JSON 与截图目录。失败必须让 job 失败 | 本地 LAB（v0.36.91 镜像）：playback_ui 36/36、fail 37/37、multi 55/55、event_jump 15/15；CI 首次接线后 wall 两次失败暴露脚本对 HEVC 解码器与聚焦 hash 的假设（5cbfdcc、6526b49 修复），integration 51611752336：wall success（回放 UI True、日期失败 True、多镜头 True），continuity 因 LAB 默认 continuous 录制、motion 事件无 coverage 窗口而失败；修复 bcf6c96 新增 `scripts/testing/coverage_prepare.py`（临时把一路已录制 H.264 镜头切到 ai_targets + 目标策略，等真实检测事件带 coverage，结束后恢复）；最终 integration 51618493331（bcf6c96）wall success、continuity success（event_jump 15/15）|
| KJ-R67-004 | 事件详情「从已保存的前录播放」跳转后事件来源条消失（事件上下文丢失）；生产事件跳转在 R66 两次都 NOT_RUN | P1 / LAB 复现 + 生产复现（预览补丁） | 根因：`events.js jumpRaw()` 把 `saveEventSource({... start: e.start_ms ...})` 存档，而 playback.js:201 挂载校验要求 `|clock - source.start| <= 1000`；前录跳转的 anchor 是 `start - 5000`，挂载时 `clearEventSource()`。修复（6623694）：`const anchor = at > 0 ? at : e.start_ms;`，来源存档 start 用跳转锚点。新增 `scripts/testing/event_jump_rules.py`（与 events.js 1:1 的按钮/规则镜像）与 `scripts/testing/event_jump_accept.py`（真实浏览器：body 跳转、pre 跳转、无 coverage 事件不显示按钮、快速开关不残留、直接回放 URL 清空来源） | 生产只读验收（v0.36.90 先失败 1 项，用路由替换 events.js 预览修复后 20/20；v0.36.91 复跑 20/20：event 26402 `pre_saved_ms=5000`，`jump-pre` 后 `sourceVisible=true`、`evsource.id=26402`、pane ready）；LAB 15/15 |
| KJ-R67-005 | 经 API 新增的相机镜头名乱码（如 `indoor 闀滃ご1`） | P2 / LAB 复现 + 源码确认 | `internal/httpapi/handlers_cameras.go:410`（原）源码字面量实际是双重编码字节 `"%s 闀滃ご%d"`。修复（36e0212）：`fmt.Sprintf("%s 镜头%d", ...)`；`handlers_cameras_test.go TestCameraCRUD` 增加断言 `lens[0]["name"] == "yard 镜头1"`。已有数据库行不回填，生产经 `config.yaml` 配置的镜头名一直正常 | 生产 AFTER：`indoor 镜头1` / `yard 镜头1` / `yard 镜头2`；LAB 截图（`shots-lab`、`shots-fail`）为修复前镜像，镜头标题仍显示乱码，已在 UI-UX-ROUND-67 与截图 README 标注 |
| KJ-R67-006 | 浅色主题下多镜头 pane 标题对比度 1.03（几乎不可读）；日期 API 失败时旧日期条被清空/无重试 | P2 / LAB 复现（浏览器实测对比度） | 8bad10e：`app.css` 给浅色主题 `.sync-pane figcaption` 用 `--surface-2`/`--dim`（对比度 1.03→15.37）；`loadDays` 失败保留旧日期条 + 内联 `#wsDaysRetry` 错误态 + 焦点保持（`daysFocusPending`）；`#wsDaysScopeTag` 常显（当前镜头/已选镜头/全部可回放镜头）。验收：`playback_fail_accept.py` 拦截 `/api/recordings/days` 500 → 错误态+重试 → 恢复；`playback_multi_accept.py` 4/6 路 1440/1024/390/320 overflow 0 | LAB：`lab-playback-multi3.json` 55/55；`repro-ui2.json` 36/36；`lab-playback-fail2.json` 37/37（旧 LAB 镜像 34/37 的 3 条 scope=lens 断言已在重建后转绿） |
| KJ-R67-007 | 生产偶发 `GET /api/events/{id}` 404：一个刚刚在列表里出现的事件打不开详情 | P3 / 生产观察（未定位根因）[存疑] | 两次生产 UI 验收首跑失败：22:26 playback_ui_accept 等 `#modalHost .modal-card .modal-foot [data-act="handled"]` 超时；22:30 event_jump_accept `b3 second event` 中 `open_card(26722)` 未打开。`runs/r67/dbg_second.py` 深链 `#/events?id=26722&range=7d` 抓到 `GET /api/events/26722 -> 404`、弹窗显示「not found」无页脚；同一轮多个 thumb 404（26724/26722/26720/26719/26718）。随后同一 id `GET /api/events/26722 -> 200`，列表含 26722；`dbg_new_event.py` 40s 观察新事件详情均 200。代码中唯一自动删除路径是 retention（`retention_events.go:66`）与手工删除，解释不了新建事件 404。重跑 `event_jump_accept` 20/20、`playback_ui_accept` 37/37 通过。待查：SQLite 读连接快照/WAL、事件写入时序或详情与列表的可见性差异 | 复跑通过；`event_jump_accept.py` 失败分支已补 `via/reason/second_id` 便于下次定位 |
| KJ-R67-008 | 回放游标晚于当天最后一段结尾（live tail）时显示「该镜头当天没有录像」，与事实（当天有录像且正在录）不符 | P3 / LAB 观察 | `coordinator.plan` 对超出当天最后分段 end 的游标返回 `NO_RECORDING`，文案沿用「该镜头当天没有录像」。本轮未修，已登记 | OPEN |
| KJ-R67-009 | LAB 用 `record_mode=ai_targets` 跑 20 分钟 events 实验时，`events_lab_accept` 3 项失败（clip partial 无头尾、observed 24 不在期望 [28,31]） | 配置性 / LAB 确认，非产品缺陷 | ai_targets 只录 evidence 窗口，事件短片没有连续的头尾录像，`clip_partial_explained_by_gap` 判据找不到对应的无帧证据；`reconnect_to_event_observed_ms=125157`。LAB 已恢复 `continuous`（`runs/r67/lab-config-restored.json`） | 20 分钟 events 证据改用 GitHub integration continuity job；本地这份只作配置实验记录 |
| KJ-R67-010 | 浏览器没有 HEVC 解码器时，HEVC 回放 pane 显示「读取失败」，未与真正的读取错误区分 | P3 / LAB 复现（CI 的 Playwright chromium 即此情形） | `playback.js` 的 pane 状态由 `<video>` 的 error 事件驱动，没有 `MediaSource.isTypeSupported` / `canPlayType` 探测；HEVC 镜头在无解码器浏览器里必然 `error`。验收脚本 `playback_ui_accept.py` 改选 h264 镜头，`playback_multi_accept.py` 探测 `canPlayType` 并把无解码器的 HEVC pane 记为 `undecodable_hevc`；产品侧本轮未改，已登记 | LAB：`lab-playback-multi3.json` `hevc_supported=false`、`codecs={067d…:h264, 3f75…:hevc, 6853…:h264, c268…:hevc}`、4 路 states `['ready','error','ready','error']`；生产 Chrome 支持 HEVC，未复现 |

## 三、本轮验证证据（摘要）

- 单测：`docker golang:1.26-bookworm go test ./...` → 36 ok / 0 FAIL（`runs/r67/gate-go-full2.log`）；`go test -race` 目标测试通过（store/httpapi 相关）。
- 前端：`check_js_syntax.py` 27/0；`check_encoding.py` 1024/0；`node --test scripts/testing/workspace_test.mjs` 0 fail。
- LAB（浏览器，v0.36.91 镜像）：`playback_ui_accept.py` 36/36（`repro-ui2.json`）；`playback_multi_accept.py` 55/55（`lab-playback-multi3.json`，4 路/6 路，1440/1024/390/320，overflow 0，HEVC 无解码器 pane 记为 undecodable）；`playback_fail_accept.py` 37/37（`lab-playback-fail2.json`）；`event_jump_accept.py` 15/15（`lab-event-jump.json`，jump-pre 不适用）。
- 生产：BEFORE 23 张（v0.36.90 `29c8040`）+ AFTER 23 张（v0.36.91 `213f244`），全部 `overflow_px=0`。
- 生产 UI 验收（`runs/r67/prod-ui-accept.json`）37/37（首跑 1 次超时，见 KJ-R67-007）；生产事件跳转（`runs/r67/prod-event-jump.json`）20/20（首跑 19/20，见 KJ-R67-007）。
- 生产只读探针 `runs/r67/after-probe.json`：版本/镜像/健康、`/api/recordings/days` scope 契约、分页、错误语义、段数交叉核对、事件 raw/thumb 字段、磁盘与镜像列表。
- 性能：`runs/r67/perf_prod_before.json`（v0.36.90 生产）与 `perf_prod_after.json`（v0.36.91 生产）；本地 store 快照回放 `runs/r67/perf/SUMMARY.md`、`query_plan.json`。
- 部署门禁：`runs/r67/guard-pre.log` 与 `guard-post.log` 均 0 failures；备份 `bk-20261224-222158-v0.36.90`（16,584,704 B，age_ms=5941，restore_ready）；部署后无新增 ERROR。
- CI：51602844353（213f244）success 4/4；51609550238（5cbfdcc）success；51611714405（6526b49）success；Release 51602852485 success（7 资产）；integration 51603612885（213f244）failure（HEVC 解码器），51609582250（5cbfdcc）cancelled，51618493331（bcf6c96）success（wall=success，continuity=success）。

## 四、遗留风险

- KJ-R67-007（事件详情偶发 404）根因未定位，生产仍可能偶发「事件详情打不开」；需要后续抓请求与日志对齐复现。
- LAB 已用 v0.36.91 重建（`lab-playback-multi3`、`lab-playback-fail2`）；`lab-3..6` 是旧库行，镜头名仍显示修复前乱码（新库行已正常），LAB 截图已注记。
- 4/6 路 LAB 里 `lab-3`/`lab-4` 是同一逻辑流的重复（4 路时 4 个 pane 就绪），未验证 6 路不同源的解码负载。
- 本地 `events-lab.json` 的 20 分钟 events 证据是 ai_targets 配置实验，已作废；以 GitHub integration 结果为准。
- 生产 `ai_targets` 策略导致段间 30–100s 空隙（KJ-R65-009），`/api/recordings/days` 的段数只反映已索引段。
- `days` API 的 `scope=all` 块查询走 `SCAN segments`；单块 >50000 行回退逐日查询，超大数据量时延可能回到旧行为。
- 事件跳转后来源条时间文本显示锚点时间（`playback.js:1711`），不是事件开始时间；本轮未改。
- KJ-R65-011（客户端取消 → 500）、KJ-R65-012（事件刚创建 raw none）、KJ-R67-008（live tail 文案）仍未修。

## 五、下一轮建议

- 定位 KJ-R67-007：为 `/api/events/{id}` 404 增加请求 id 与写入时序日志，或在详情 404 时前端自动重试一次。
- 用 v0.36.91 重建 LAB 镜像，重跑 `playback_fail_accept.py` 让 3 条 scope 断言转绿。
- 修复 live tail 文案（KJ-R67-008），把「当天没有录像」与「游标已超出已索引范围」分开。
- 观察 `scope=all` 的 `SCAN segments` 在大数据量下的耗时，必要时加 `segments(start_ms)` 索引。
- 继续核实生产 `ai_targets` 策略空隙是否需要改为连续录制（KJ-R65-009，待所有者确认）。