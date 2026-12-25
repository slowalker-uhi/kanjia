# 审计登记册 — Round 69

- 生成时间：2026-12-25（Asia/Shanghai）
- 产品版本：v0.36.94（产品 commit `eb85c31d896723fdd850d2eba2eae8594c8395d8`，tag `v0.36.94`）；基线 v0.36.93（`e499b0a`）
- 说明：沿用 R53–R68 历史登记册；本轮只把有代码/测试/运行证据的条目升级为 FIXED；生产上线后的证据另标。未验证的写 NOT_RUN / NOT_PROD_VERIFIED / PARTIAL。
- 证据：`ui-playback-tail-event-coverage-read-consistency-round-69.json`（脱敏后 72,285 B）

## 一、历史问题状态（沿用并更新）

| ID | 标题 | 状态 | 本轮说明 |
| --- | --- | --- | --- |
| KJ-R53-006 | AI_TARGET 录像前录/覆盖缺口 | FIXED_CODE（R65-004 根因） | 沿用 |
| KJ-R54-001..006 | R54 发现 | FIXED | 沿用 |
| KJ-R55-001..006 / KJ-R56-001..005 / KJ-R57-001..005 | R55–R57 发现 | FIXED | 沿用 |
| KJ-R58-005 | 原始录像状态入口 | FIXED（R64-007）+ R65-008 增强 | 沿用；本轮事件详情补写入中/未知/终态（KJ-R69-008） |
| KJ-R58-006 | 证据窗口 | FIXED_PARTIAL | 沿用 |
| KJ-R59-001..007 | R59 发现 | 已修/部分修 | 沿用 |
| KJ-R60-001 | 自动封面不可见 | PARTIAL_PROD_EVIDENCE | 沿用 |
| KJ-R60-002..004 | 容量安全/证据/删除 | R61/R63/R64 + R65 生命周期门 | 沿用 |
| KJ-R60-005 / 006 | Rust 采用/UI 覆盖 | FIXED_PARTIAL | 沿用 |
| KJ-R61-001..004 | 自动封面延迟/采样/标签/任务生命周期 | 修 001/002/003；004 PARTIAL | 沿用 |
| KJ-R61-005 | R61 报告错误 | PARTIAL_PROD_EVIDENCE | 沿用 |
| KJ-R61-006 | UI ZIP 缺页 | FIXED | 沿用；R69 ZIP 46 张 PNG，覆盖 4 个视口 + 浅色 |
| KJ-R62-001 | 自动封面 2.5s 延迟 | FIXED（代码）+ PARTIAL（自然样本） | 沿用 |
| KJ-R62-002 / 003 | 候选 PTS / Rust 采用 | FIXED / FIXED+PROD_VERIFIED | 沿用 |
| KJ-R62-004 | 封面 job 目录/TTL/并发 | PARTIAL | 沿用 |
| KJ-R62-005 | 删除保护/竞争/unlink 不可恢复 | FIXED（R63/R64）+ R65 门 | 沿用 |
| KJ-R62-006 | 镜像/备份/临时 tar/日志无界 | FIXED + PROD_VERIFIED | 沿用；本轮生产删 v0.36.92 镜像与 /tmp tar，本机删 kanjia:lab 与 tar |
| KJ-R62-007 | housekeeping backup tag 校验 | FIXED | 沿用 |
| KJ-R62-008 | 设置维护卡过期/缺失 | FIXED（R64）+ R65 | 沿用 |
| KJ-R62-009 | 自动封面自然样本 0 | OBSERVING | 沿用 |
| KJ-R62-010 / 011 / 012 | UI harness / LAB 自动封面 / 云端 integration | FIXED | 沿用 |
| KJ-R64-001 | 删除 intent/quarantine/indexed 状态机 | FIXED（代码/测试） | 沿用 |
| KJ-R64-002 | 镜像 ID/恢复点/6GiB | FIXED（代码/测试） | 沿用 |
| KJ-R64-003 | apply 快照/锁/verify | FIXED（代码/测试） | 沿用 |
| KJ-R64-004 | runtime 恢复/卷身份/写屏障 | FIXED（代码/测试） | 沿用 |
| KJ-R64-005 | 同帧触发封面证据 | FIXED（代码/LAB） | 沿用 |
| KJ-R64-006 | 候选采样/统一决策 | FIXED（代码/测试） | 沿用 |
| KJ-R64-007 | raw 顶层字段/文案 | FIXED | 沿用 |
| KJ-R64-008 | write_summary/Go 字段/settings | FIXED | 沿用 |
| KJ-R64-009 | integration E2E | FIXED | 沿用 |
| KJ-R64-010 | 生产双摄像头离线 ~92 分钟 | CLOSED（根因：网络/路由器） | 沿用 |
| KJ-R65-001 | 删除 restore/unlink 未在同一 gate 再确认 | FIXED_CODE | 沿用 |
| KJ-R65-002 | 正常删除缺可信 roots/身份；恢复丢元数据 | FIXED_CODE | 沿用 |
| KJ-R65-003 | 离线/断流/策略闲置无法区分 | FIXED_CODE + FIXED_LAB；PROD 待观察 | 沿用 |
| KJ-R65-004 | AI_TARGET 前录漏录 | FIXED_CODE | 沿用 |
| KJ-R65-005 | trigger 证据与当前封面分离 | FIXED_CODE + PARTIAL | 沿用 |
| KJ-R65-006 | housekeeping 逻辑删除字节冒充物理释放 | FIXED_CODE | 沿用 |
| KJ-R65-007 | 备份 valid 不等于 restore-ready | FIXED_CODE | 沿用；本轮部署前 guard 备份 `bk-20261225-134111-v0.36.93` restore_ready，age_ms=2380，窗口 1,800,000 |
| KJ-R65-008 | 原始录像状态/cohort/PTS/证据契约 | FIXED_CODE + LAB PASS | 沿用 |
| KJ-R65-009 | 生产 `record_mode=ai_targets` 下段间空隙多数为策略闲置 | OBSERVED / 待所有者确认 | 沿用；未改录制策略 |
| KJ-R65-010 | LAB 断源后重连到流恢复需 ~60s | OBSERVING | 沿用 |
| KJ-R65-011 | 客户端取消请求时 `/api/persons` 返回 500 并打 ERROR | **FIXED**（d604062，v0.36.94） | 本轮根因修复：取消→499、deadline→504、busy/closing→503、真 DB 错→500（KJ-R69-004） |
| KJ-R65-012 | 事件刚创建时 raw 快照 none，段闭合后 partial | **FIXED**（aa0704e，v0.36.94） | 事件详情原始录像生命周期重做（KJ-R69-008）；自然样本 NOT_RUN |
| KJ-R65-013 | 事件详情「当前封面」图片 320px 溢出 2px | FIXED（v0.36.89） | 沿用；本轮 320px AFTER overflow 0 |
| KJ-R66-001 | 回放页头引用不存在的 `#wsHeadDay` | FIXED（e6e11ea） | 沿用 |
| KJ-R66-002 | 单镜头预览区高度塌陷 | FIXED（e6e11ea） | 沿用 |
| KJ-R66-003 | CI race：`recording_days_test.go` 写全局 `time.Local` | FIXED（46961fe） | 沿用；本轮 CI 全 success |
| KJ-R66-004 | `/api/recordings/days` 的 `limit` 越界是夹紧不是 400 | DOCUMENTED | 沿用 |
| KJ-R66-005 | `segment_count` 是与本地自然日有重叠的段数 | DOCUMENTED | 沿用 |
| KJ-R66-006 | 旧回放页日期条连续自然日/可选未来/无段数 | FIXED（v0.36.90） | 沿用 |
| KJ-R66-007 | 回放 UI 验收未接入 integration | FIXED（R67 7e3acc0） | 沿用 |
| KJ-R67-001 | `days` 单独传 lens 返回 scope=lenses | FIXED（4361dbf） | 沿用 |
| KJ-R67-002 | `days` 逐日 SQL 放大 | FIXED（4361dbf） | 沿用 |
| KJ-R67-003 | 回放 UI/事件跳转验收未接入 integration | FIXED（7e3acc0 + bcf6c96） | 沿用 |
| KJ-R67-004 | 前录跳转后事件上下文丢失 | FIXED（6623694） | 沿用 |
| KJ-R67-005 | 镜头名双重编码乱码 | FIXED（36e0212） | 沿用 |
| KJ-R67-006 | 浅色主题 pane 标题对比度 1.03；日期 API 失败清空日期条 | FIXED（8bad10e） | 沿用 |
| KJ-R67-007 | 生产偶发 `GET /api/events/{id}` 404 | OBSERVING（根因未定位） | 本轮加强 404 诊断（单次有界读快照 + 采样上限，KJ-R69-003），重试/失败态沿用 R68；生产真实 404 本轮未复现 |
| KJ-R67-008 | 回放游标晚于最后一段时显示「该镜头当天没有录像」 | FIXED（v0.36.92；v0.36.93 时间带秒） | 本轮进一步按日分状态（KJ-R69-001） |
| KJ-R67-009 | LAB ai_targets 下 events 实验 3 项失败 | 配置性，非产品缺陷 | 沿用 |
| KJ-R67-010 | 无 HEVC 解码器浏览器显示「读取失败」 | FIXED（v0.36.92）+ LAB 验证 / 生产 NOT_PROD_VERIFIED | 本轮改三态能力探测 + 每 pane 720p 转码（KJ-R69-009） |
| KJ-R68-001 | 事件详情 404 无诊断/无重试 | FIXED（v0.36.92 5b8ae04/16c4bc9）+ OBSERVING | 沿用；本轮诊断字段扩充与限流 |
| KJ-R68-002 | 回放 live tail 显示「该镜头当天没有录像」，无回到最后一段/刷新 | FIXED（v0.36.92/93） | 本轮按日分状态与刷新重做（KJ-R69-001/002） |
| KJ-R68-003 | HEVC pane 显示「读取失败」；直接打开回放页默认画质变 0 | FIXED（v0.36.92） | 沿用；本轮每 pane 转码 |
| KJ-R68-004 | 部署后 1 条 ERROR：`GET /api/persons` 500（即 KJ-R65-011） | **FIXED**（d604062） | 见 KJ-R69-004；本轮部署后 20 分钟观测 ERROR=0 |
| KJ-R68-005 | live tail 时段 HH:MM 显示成同分钟段不可读 | FIXED（v0.36.93 e499b0a） | 沿用 |
| KJ-R68-006 | live tail 验收脚本竞态 | 测试脚本缺陷 / 已修（aafc22b） | 沿用 |
| KJ-R68-007 | event_detail_retry_accept 把列表轮询计进详情请求数 | 测试脚本缺陷 / 已修（09dd8a3 + 5dbea7c） | 本轮 5dbea7c 容忍重试态 |
| KJ-R68-008 | 生产偶发事件详情 404 本轮未复现 | OBSERVING | 沿用；本轮仍未复现 |
| KJ-R68-009 | 生产告警评估读到过期的段结尾（21 条 WARN） | OBSERVING（P3，生产确认）[存疑] | 沿用；本轮 20 分钟观测未见同类告警 |

## 二、本轮新发现与修复（KJ-R69）

| ID | 标题 | 严重度 / 证据等级 | 根因与修复 | 验收 |
| --- | --- | --- | --- | --- |
| KJ-R69-001 | 回放尾部把历史日也写成「正在等待新录像」，刷新新段对历史日可见；跨午夜段使历史尾部不可达 | P2 / 生产 BEFORE 截图 + 源码 | `internal/web/dist/assets/js/views/playback.js` 按 `tailPhase(day, today)` 分今日/历史：历史日「已到该日最后一段录像（起–止）」，刷新新段隐藏；新增 `before_first`（「该日录像从 HH:MM:SS 开始」+「跳到首段」）；「下一录像日」只在有更晚已录像日（<今日）时出现；跨午夜段按日窗口裁切（`_effEnd`） | 生产 AFTER 截图 + flow；`playback_tail_accept` 生产 14/14、LAB 14/14 |
| KJ-R69-002 | 「刷新新段」无单飞/无结果反馈；自动轮询无节制；隐藏页仍在轮询 | P2 / 源码 + 生产 | `refreshTailSegments` 单飞（`tailBusy` + `tailSeq` + `AbortController`，切换日/镜头/模式即取消），手动一批（最多重试一次）；自动轮询只对今日尾部且 `document.visibilityState==='visible'`，10s 一次；`onVis` 隐藏时 `stopTailPoll` + `cancelTailRefresh`，回前台最多一次追赶；结果文案「暂无新段 / 已有新段 / 刷新失败（…），保留旧数据」+ 最近已索引/最近成功刷新 | `playback_tail_accept` 14/14（手动 1 批、自动 ≤1 批/10s）；生产实测 v0.36.94（evidence `polling_measurement`）：历史日尾部 120s 内 0 次 `/api/recordings`、今日尾部 30s 内 2 次（≤4）、模拟隐藏 25s 内 0 次、回前台 2.5s 内 1 次追赶（`runs/r69/prod-perf69.json`、`prod-perf69b.json`；隐藏态为 getter + visibilitychange 模拟） |
| KJ-R69-003 | 事件详情 404 诊断跨多条语句/多连接，字段不足且无采样上限 | P3 / 源码 | `internal/store/events_diag.go` `DiagnoseEventLookup` 改为单次有界读事务（≤800ms）读 MAX(id)/可见性，写连接只 `TryLock` 探测；去掉 COUNT；`internal/httpapi/handlers_event_get.go` 采样 30 次/60s，超限 `diag=rate_limited` | `events_diag_test.go` + handlers 测试；CI 51732903440 success |
| KJ-R69-004 | 客户端取消 `GET /api/persons` 返回 500 并打 ERROR（KJ-R65-011 / R68-004） | P3 / 生产确认（R68 ERROR=1） | `internal/httpapi/handlers_persons.go`：context.Canceled→499、DeadlineExceeded→504、busy/closing→503、真 DB 错误→500 | `handlers_persons_cancel_test.go`；v0.36.94 部署后 20 分钟观测 ERROR=0 |
| KJ-R69-005 | 审计证据/截图含内网地址、媒体 token、镜头 ID | P2 / 证据扫描 | 新增 `scripts/redact_evidence.py`（+ `scripts/test_redact_evidence.py`）统一脱敏；round-68 证据回填（05c012c）；本轮两个 ZIP 生成时再次 scrub 并扫描 | `redact_evidence.py --check` leaks {}；`scan_zips69.py`：UI ZIP 0 泄露，review pack 仅 7 条仓库既有公开测试夹具 |
| KJ-R69-006 | 非录像策略镜头仍反复拨号重连，cs2 中继失败刷 WARN（23 分钟 55 条） | P2 / 生产确认（日志） | 镜头（别名 camera-2#1）`/api/diagnostics/lens-states`：`state=policy_idle reason=record_off`，不在录像策略内且 `/api/recordings/days` 从无录像；runtime 仍按 30s 间隔重连并打 `dial: cs2: no cloud relay servers returned` / `no frames since connect, forcing reconnect`。无录像损失 | OBSERVING；本轮未改连接策略（需所有者确认），下轮评估 policy_idle 镜头不拨号 |
| KJ-R69-007 | README / CHANGELOG / Release 正文未覆盖本轮变更（新增/修复/升级备份/兼容/已知风险/回滚/完整变更链接） | P3 / 文档 | `dca1611` 更新 `README.md`、`CHANGELOG.md`、`docs/release-notes-v0.36.94.md`、`docs/ui-feature-map.md`；Release v0.36.94 正文按模板发布 | 7 资产 + 正文；`git show dca1611 --stat` |
| KJ-R69-008 | 事件详情「原始录像」状态在写入中/未知/终态之间跳变（none→partial） | P3 / LAB + 源码 | `internal/web/dist/assets/js/views/events.js`：`rawWriting` / `RAW_STATE_LABEL` / `rawLabel` 分「原始录像写入中，已保存 X / 目标窗口 Y」「原始录像状态未知（未验证）」「原始录像缺失」「原始录像部分保存」「原始录像已封存」；弹窗内 2.5s 有界轮询（60 次 / 300s，与列表 pending 轮询共享单飞）就地更新，不重置 video/封面/滚动；「刷新录像状态」常驻，失败保留上次可信结果并标「状态可能已过期」 | `event_coverage_live_accept.py` 生产 21/21（PROD_SIMULATED 路由拦截）、LAB 21/21；真实写入→终态自然样本 NOT_RUN |
| KJ-R69-009 | HEVC 能力判定为二态、整页共享 720p 转码开关；跨午夜段尾部不可达 | P3 / 源码 + LAB | `playback.js` 能力探测三态（支持 / 不支持 / 未知），只有当前 pane 选择 720p 转码，不影响其他 pane；`_effEnd(s)=min(end_ms, day end)` 裁切跨日段 | LAB `playback_ui_accept` 43/43、`playback_multi_accept` 通过；生产 Chrome 支持 HEVC，`unsupported` 态 NOT_PROD_VERIFIED |

## 三、本轮验证证据摘要

- **生产验收**（v0.36.94，镜像 `sha256:68a68986531b8f3e0aebbc24c3784d15fda278fe2bba3eaf134232fb3c39d14b`，started 2026-12-25T05:42:24Z）：`prod-ui-accept` 43/43（05:52:30Z）、`prod-tail-accept` 14/14（05:53:03Z）、`prod-coverage-live` 21/21 PROD_SIMULATED（05:53:45Z）、`prod-event-retry` 9/9（05:54:08Z）。
- **LAB**：`lab-ui-accept` 43/43、`lab-tail-accept` 14/14、`lab-coverage-live` 21/21。
- **生产 20 分钟观测**（06:05:23Z，部署后 23 分钟）：ERROR 0、panic 0、restarts 0、healthy、磁盘 9%；WARN 184 条已归因（见下）。
- **CI / Release / Integration**：CI 51724289883（05c012c）、51732903440（eb85c31）、51735514982（5dbea7c）success；Release 51732910077（eb85c31）success，7 资产；Integration 51733993239（eb85c31）success（wall 05:49:27Z、continuity 06:13:24Z）。
- **生产 WARN 归因**（`docker logs --since 05:42:24Z`）：55 条 `miss: lens disconnected`（同一非策略镜头，cs2 中继不可用，KJ-R69-006）；11 条 `upstream ended` + 11 条 `no frames since connect, forcing reconnect`（同镜头）；36 条 401（`/api/recordings` 等，来自本轮验收脚本的过期 token 重试）；5 条 404 `/api/events/27760` + 2 条 `/api/events/999999999` + 6 条 404（27768–27773）均来自本轮探针/验收；4 条 `store: count: context canceled`（客户端取消，KJ-R69-004 已分类为 499）；4 条 401 `/api/system/info`；3 条 `decode: dropped concealment frames` count=1。
- **未运行**：生产 Chrome 的 `unsupported` HEVC 态（NOT_PROD_VERIFIED）、生产真实事件详情 404 复现（未复现）、屏幕阅读器/触摸手势（NOT_RUN）、iOS/Safari（NOT_RUN）、新验收脚本接入 integration.yml（未接入，仅 LAB + 生产本地跑）。

## 四、清理与资源

- 本机：删除容器 kj-nvr / kj-pub1 / kj-pub2 / kj-rtsp，镜像 kanjia:lab（1c463eff5112，804 MB），`runs/r69/release94/kanjia-image-v0.36.94.tar`（215,092,224 B），`runs/r69/__pycache__`；保留 kanjia:r53root / r53test、fundana 等非本轮资源。清理后：Images 40 (7 active) 27.78 GB、Containers 9 (3 active)、Volumes 54 47.23 GB、Build Cache 134 14.34 GB、C: 剩余 48%。
- 生产：删除镜像 kanjia:v0.36.92（28753041da4e）与 `/tmp/kanjia-image-v0.36.94.tar`（215,092,224 B）；保留运行中 v0.36.94 与回滚 v0.36.93；未动 frigate/go2rtc/chromium 退出容器与数据卷。清理后：Images 12 (4 active) 14.13 GB、Containers 4 (1 active)、Volumes 2、Build Cache 875 10.19 GB、/vol5 已用 9%。
- 回滚版本：v0.36.93（镜像 `5f382f8b8396`）。