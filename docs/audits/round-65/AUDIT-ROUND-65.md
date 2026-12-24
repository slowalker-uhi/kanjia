# 审计登记册 — Round 65

- 生成时间：2026-12-24（Asia/Shanghai）
- 产品版本：v0.36.89（产品 commit c62466b；同日先发 v0.36.88，v0.36.89 为 320px 封面图片溢出修复）；任务书 §3 / §11
- 说明：沿用 R53–R64 历史登记册；本轮只把有代码/测试/运行证据的条目升级为 FIXED；生产上线后证据另标。未验证的写 NOT_RUN / NOT_PROD_VERIFIED / PARTIAL。

## 一、历史问题状态（沿用并更新）

| ID | 标题 | 状态 | 本轮说明 |
| --- | --- | --- | --- |
| KJ-R53-006 | AI_TARGET 录像前录/覆盖缺口 | FIXED_CODE（R65-004 根因） | 本轮定位到可复现前录漏录根因：`internal/runtime/runtime.go` 的保留窗口公式没有覆盖 `internal/runtime/ai.go` 的 `aiConfirmLagMaxMS` 锚点上界（fps 0.1 / suppression 300s 等合法配置下 retention 26s < anchor bound 32s）。新增 `aiConfirmExtra()`，`preroll_retention_test.go` 5 例先红后绿。历史 109/808 缺口未补回，生产自然样本待观察。 |
| KJ-R54-001..006 | R54 发现 | FIXED | 沿用，无回归证据 |
| KJ-R55-001..006 / KJ-R56-001..005 / KJ-R57-001..005 | R55–R57 发现 | FIXED | 沿用 |
| KJ-R58-005 | 原始录像状态入口 | FIXED（R64-007）+ R65-008 增强 | 顶层 `raw_media_state`/`raw_reason_code` 与 coverage 镜像继续保留；本轮新增事件详情 raw 状态措辞与真实 coverage 跳转按钮，未知显示「未知（未验证）」。 |
| KJ-R58-006 | 证据窗口 | FIXED_PARTIAL | 沿用 |
| KJ-R59-001..007 | R59 发现 | 已修/部分修 | 沿用 |
| KJ-R60-001 | 自动封面不可见 | PARTIAL_PROD_EVIDENCE | 沿用；R65 增加当前封面 provenance（thumb_hash/rev/cur_evidence），不再把历史触发证据当当前确认。 |
| KJ-R60-002..004 | 容量安全/证据/删除 | R61/R63/R64 状态 + R65 生命周期门 | `segment_lifecycle.go` 统一 gate；见 KJ-R65-001/002 |
| KJ-R60-005 / 006 | Rust 采用/UI 覆盖 | FIXED_PARTIAL | R65 未迁移新模块，协议 3 保持；见 KJ-R65-008 |
| KJ-R61-001..004 | 自动封面延迟/采样/标签/任务生命周期 | 修 001/002/003；004 PARTIAL | 沿用 |
| KJ-R61-005 | R61 报告错误 | PARTIAL_PROD_EVIDENCE | 沿用 |
| KJ-R61-006 | UI ZIP 缺页 | FIXED | R65 ZIP 含概览/实时/回放/多镜头/事件/相机/运维/设置；见 UI-UX-ROUND-65.md |
| KJ-R62-001 | 自动封面 2.5s 延迟 | FIXED（代码）+ PARTIAL（自然样本） | 沿用 |
| KJ-R62-002 / 003 | 候选 PTS / Rust 采用 | FIXED / FIXED+PROD_VERIFIED | 沿用 |
| KJ-R62-004 | 封面 job 目录/TTL/并发 | PARTIAL | 沿用 |
| KJ-R62-005 | 删除保护/竞争/unlink 不可恢复 | FIXED（R63/R64）+ R65 门 | 本轮 `segGate` + `renameNoReplace` + 崩溃子进程测试 |
| KJ-R62-006 | 镜像/备份/临时 tar/日志无界 | FIXED + PROD_VERIFIED | 沿用；R65 区分配逻辑删除与物理回收 |
| KJ-R62-007 | housekeeping backup tag 校验 | FIXED | 沿用 |
| KJ-R62-008 | 设置维护卡过期/缺失 | FIXED（R64）+ R65 | 新卡显示逻辑/物理分离、恢复点可恢复性、真实调度器 |
| KJ-R62-009 | 自动封面自然样本 0 | OBSERVING | 沿用 |
| KJ-R62-010 / 011 / 012 | UI harness / LAB 自动封面 / 云端 integration | FIXED | R65 增加 continuity 与 events LAB 门禁；见 KJ-R65-008 |
| KJ-R64-001 | 删除 intent/quarantine/indexed 状态机 | FIXED（代码/测试） | 本轮补齐 001 剩下的 230–237 unlink 与 rename 覆盖问题，见 KJ-R65-001 |
| KJ-R64-002 | 镜像 ID/恢复点/6GiB | FIXED（代码/测试） | 沿用；本轮补 restorable_sets 可恢复性 |
| KJ-R64-003 | apply 快照/锁/verify | FIXED（代码/测试） | 沿用 |
| KJ-R64-004 | runtime 恢复/卷身份/写屏障 | FIXED（代码/测试） | 本轮再修 `volume_identity.go` DataDir 为空时不再落盘；见 KJ-R65-002 |
| KJ-R64-005 | 同帧触发封面证据 | FIXED（代码/LAB） | 本轮加当前封面 provenance（KJ-R65-005） |
| KJ-R64-006 | 候选采样/统一决策 | FIXED（代码/测试） | 沿用 |
| KJ-R64-007 | raw 顶层字段/文案 | FIXED | 沿用 |
| KJ-R64-008 | write_summary/Go 字段/settings | FIXED | 本轮拆物理/逻辑字节与真实调度器（KJ-R65-006/007） |
| KJ-R64-009 | integration E2E | FIXED | 沿用；R65 再扩 continuity/events |
| KJ-R64-010 | 生产双摄像头 06:58–08:30 CST 离线 ~92 分钟 | CLOSED（根因确认：网络/路由器） | 所有者 2026-12-24 确认当时为网络离线，路由器重启后恢复；非 Kanjia 缺陷。A1 只读复核：室内 18736→18739 gap ≈104 分钟、院子 18738→18740 gap ≈96 分钟，与告警一致；容器 09:33:19 重建，历史日志不可得。 |

## 二、Round 65 新条目

| ID | 标题 | 严重度 | 证据等级 | 状态 | 说明 / 验收 |
| --- | --- | --- | --- | --- | --- |
| KJ-R65-001 | 删除 restore/unlink 未在同一 gate 再确认；rename 可能覆盖隔离文件；ErrNotExist 后继续 | P0 | 源码 + 单测 + 子进程崩溃 | FIXED_CODE | `internal/store/segment_delete.go` DeleteSegmentSafe 持 `segGate`；`segment_delete_rename_linux.go` `renameNoReplace`(RENAME_NOREPLACE)；index 提交后再次校验行身份/保护，late event 则恢复段行并撤回隔离；unlink 前再 Lstat 验证 dev/ino 与 intent 一致；`segment_delete_r65_test.go` 覆盖意图/隔离/索引三阶段崩溃子进程（os.Exit 9）与恢复；拒绝覆盖已有隔离文件（ErrSegmentQuarantineExists）；缺文件走独立删行分支不做隔离 |
| KJ-R65-002 | 正常删除缺可信 roots/身份；恢复 Identity 缺 Ino；词法前缀与父级 symlink；恢复丢元数据；oldest 200 饥饿 | P0 | 源码 + 单测 | FIXED_CODE | `internal/store/segment_delete_safety.go`：`SetSegmentRoots`、`verifySegmentPath`（abs、严格位于 root 下、逐级 Lstat 拒绝 symlink、root 必须目录）、`segmentFileIdentity`；`segment_delete.go` intent 写完整 meta（keyframes/bytes/codec/width/height/created_at/error），恢复用 meta 重建段行；identity 要求 Dev/Ino/LensID/End>Start/Quarantine；`PendingSegmentDeletes` 按 (created_ms,path) 分页；`RecoverSegmentDeletes` 分页上限 2000；`handlers_cameras.go` 映射 503 `segment_roots_unknown` / 409 `segment_path_untrusted` / 409 `segment_quarantine_exists` / 409 `segment_identity_changed`（fail closed）；runtime 启动先 `SetSegmentRoots` 再恢复 |
| KJ-R65-003 | 双 camera 离线 92min 与段间 96–104min 无法区分策略闲置/离线/断流；日志随重建丢失 | P1 | 生产确认 + 代码/测试 + LAB | FIXED_CODE + FIXED_LAB；PROD 待观察 | `internal/store/lens_state.go` + `schema.sql` `lens_state_events`（lens_id,state,reason,at_ms,last_frame_ms,gen,evidence,mode,detail + 索引）；`internal/runtime/lens_state.go` 5s 采样、仅状态变化落库、首态 unknown 不落、30 天 / 10000 行裁剪；`internal/httpapi/recording_gaps.go` `GET /api/recordings/gaps`（≥30s，证据优先级 lens_no_frames > camera_offline_overlap > policy/storage_guard > unknown，prev/next_playable_ms）与 `/api/diagnostics/lens-states`；前端回放时间轴 gap 带 + 点击详情/上一段下一段跳转、相机页最近中断行、运维页状态；LAB 两源停一路另一路继续已通过（见 §三） |
| KJ-R65-004 | AI_TARGET 前录漏录：保留窗口公式未覆盖确认锚点上界 | P1 | 源码推断 + 单测 | FIXED_CODE | 根因 `internal/runtime/runtime.go` 保留窗口 = supp×1s + 1s + 2000/fps（上限 5min），而 `ai.go:1364` `aiConfirmLagMaxMS()` = max(ceil(3×1000/fps)+2000, supp×1000+ceil(2×1000/fps)+2000)。fps=0.1,supp=0 时 31s < 32s；supp=300,fps=0.1 时 300/310s < 322s。修复 `internal/runtime/ai.go` `aiConfirmExtra()`（公式后与 lag 取 max，上限 max(5min,lag)），`runtime.go` 使用；`preroll_retention_test.go` 5 例先红后绿。残余：`PrerollMax` 16MB 对高码率截断；重连 ResetLens 清 ring 但 AI tracker 未重置；解码时钟 vs 到达 PTS 偏移。NOT_PROD_VERIFIED |
| KJ-R65-005 | trigger 证据与当前封面分离；UI 可能把历史 confirmed 当当前；Undo 元数据未全验证；工作台滚动/键盘 | P1 | 代码 + 测试 | FIXED_CODE + PARTIAL | 新增 events.thumb_hash/thumb_rev/thumb_cur_evidence（ALTER 加列，schema 同步），`EventThumbMeta.Hash/TimeQuality`，`PublishEventThumbCandidate`/`UpdateEventThumb` 记录当前封面来源与哈希，`thumb_evidence` 保持不变；`events.js` coverInfoOf/coverTagHTML 只有 source==trigger_frame && quality==motion_confirmed && hash==thumb_evidence.hash 才写「触发同帧已确认」；`event_cover_accept.py` 校验 apply/undo 全元数据 + 字节 sha256 + 独立 PTS 解码比对 + 390/320 键盘可达；生产自然 confirmed 样本仍 NOT_PROD_VERIFIED |
| KJ-R65-006 | housekeeping 逻辑删除字节冒充物理释放；next_run_ms 为推算 | P1 | 代码 + 单测 | FIXED_CODE | `scripts/production_housekeeping.py`：`removed_item_logical_bytes` 与 `actual_physical_reclaim_bytes`（无同卷独占测量为 null）/ `actual_freed_bytes` 仅在 physical 存在时；`space_accounting_basis`；`scheduler_installed`/`scheduler_kind`/`scheduler_evidence`/`last_scheduled_trigger_ms`/`last_success_ms`/`next_run_estimated_ms`（旧 next_run_ms 恒 null）；`settings.js` 显示「已移除项目逻辑大小」「物理回收：未知（未做同卷独占测量）」与真实调度器状态；tests 59 OK |
| KJ-R65-007 | 备份 valid 不等于 restore-ready / 本次发布新鲜 | P0/P1 | 代码 + 单测 | FIXED_CODE | `production_housekeeping.py`：`annotate_restore_readiness`（restore_ready/image_compatible/age_ms/schema_match/config_match/reasons）、`restorable_sets`、`restore_points` ≤32、`minimum_restore_points`；`cmd_backup --max-age-ms` 只在 valid+restore_ready+同镜像+同 schema/config 时 skip；新增只读 `backup-check --max-age-ms`（OK/PRE_BACKUP_UNVERIFIED/MISSING/SCHEMA_UNKNOWN/SCHEMA_MISMATCH/CONFIG_UNKNOWN/CONFIG_CHANGED/STALE，exit 12）；`deploy_guard.py` 默认 30 分钟新鲜度（`PRE_BACKUP_STALE` / `PRE_BACKUP_NOT_RESTORABLE`，`--require-fresh-backup`）；`handlers_housekeeping.go` 暴露 restorable_sets/restore_points；tests 72 OK |
| KJ-R65-008 | 原始录像状态/cohort/PTS/证据契约；integration 必须保持 | P1/P2 | 代码 + 测试 | FIXED_CODE + LAB PASS | 事件详情 raw 顶层与 coverage 一致（A3 实测，见 ROUND-65-REPORT）；`event_cover_accept.py` 增加独立 PTS 解码；integration workflow 新增 continuity/events 作业（LAB）；审计 JSON 分离历史/新鲜 cohort |
| KJ-R65-009 | 生产 `record_mode=ai_targets` 下 30–100s 段间空隙多数为策略闲置，不是断网 | P2 | 生产确认 | OBSERVED / 待所有者确认 | A1：/api/settings record_mode=ai_targets；per-lens mode configured/effective/applied 均为 ai_targets，ai_healthy=true，motion_ready=true；无 plans；4f83d53103567a43#1 4 小时内 37 个 ≥30s gap 合计 24.05M ms（除 104min 离线），14e50f073c83a0d2#1 66 个（除 96min），最大非离线 gap 60–100s。部署后 24h 只读探针（after-probe.json）：gaps 归因 unknown 为主（室内 26/27、院子 59/60、院子#2 27/28），每个镜头 1 段 `camera_offline_overlap`；lens-states 里 `stream_available` reason `idle_by_mode`（ai_targets 空闲）与 `recording` 交替出现——归因正确但不把 idle 说成断流。历史数据未补记；lens_state_events 仅本轮部署后才有行。 |
| KJ-R65-010 | LAB 断源后重连到流恢复需 ~60s（source_reconnecting 退避；首轮 86s） | P2 | LAB 复现 | OBSERVING | 最终 continuity 轮（27 项全过）：`start_to_first_flowing_state_ms=59555`、`start_to_first_frame_ms=59769`、`start_to_new_segment_indexed_observed_ms=120958`、`stop_to_no_source_frames_state_ms=35948`；app restart 后 `restart_to_new_segment_indexed_observed_ms=70427`。无固定 SLA 承诺；待评估退避是否合理。 |
| KJ-R65-011 | 客户端中途取消请求时 `/api/persons` 返回 500 并打 ERROR 日志 | P3 | 生产确认 | OPEN（既有行为，非本轮引入） | 部署后 31 分钟观测（runs/r65/observe-20min.json）：`docker logs --since 07:42:01Z` 仅 2 条 ERROR，均为 15:49:24 / 15:50:14 `GET /api/persons status=500 bytes=82 ms=124/114`，来源 IP 为截图机；同窗口大量 `auth: validate failed ... context canceled`（截图脚本切页时中断在途请求）。`handleListPersons` 把 `ListPersons(ctx)` 的 `context canceled` 当作 500 返回（`internal/httpapi/handlers_persons.go:25-31`）。无数据影响；属日志噪声与错误语义不精确。 |
| KJ-R65-012 | 事件刚创建时（录像段未闭合）raw 快照显示 none/missing/not_recorded，段闭合后同一事件变为 partial | P3 | LAB 复现（events LAB id=22） | OPEN | events_lab_accept 在事件出现当下取快照：event 22（重连后首个事件）`raw_status=none`、`raw_media_state=missing`、`raw_reason_code=not_recorded`、`raw_coverage_ms=null`；同一 DB 事后 `GET /api/events/22` 已是 `raw_status=partial`、`raw_media_state=partial`、`raw_reason_code=partial`、`raw_coverage_ms=9963`（head 缺 3.0s，2 条 no_source_frames/lens_no_frames 行）。原因是 annotate 只按已索引段算覆盖；段在事件后 ~15s 才闭合。属短时快照现象，无数据损坏；前端在段闭合前可能短暂显示「原始录像未保留」类措辞。 |
| KJ-R65-013 | 事件详情「当前封面」图片在 320px 宽度溢出 2px | P3 | CI 复现（integration wall 51548552837） | FIXED（v0.36.89） | 新增 320px 封面验收检查报 `no horizontal overflow at 320x568` 失败：事件详情「当前封面」img 内联 max-width 140px 超出约 116px 的信息格；改 `max-width:100%` 并加 `.ev-cover-cell img{max-width:100%;height:auto}`（db82006）；生产只读 DOM 复测溢出 2px→0px；v0.36.89 部署后 AFTER 截图 29 张 overflow 全 0。 |

## 三、本轮验证证据（摘要）

- 单测：`docker golang:1.26-bookworm go test -count=1 ./...` → 36 ok / 0 FAIL（runs/r65/gate-full2.log）；Python tests 59 + 72 OK。
- LAB：continuity 两源停一路、另一路继续、重启后恢复（27/27 checks，见 ROUND-65-REPORT.md）；events LAB 20 分钟 27 事件 8 项检查全过（expected_passes 30、effective 26、observed 27、same_frame_confirmed 3、clip_partial_explained_by_gap 1，NOT_PROD_VERIFIED）。
- 生产：BEFORE 28 张（v0.36.87），AFTER 见报告；部署后只读探针 runs/r65/after-probe.json。

## 四、遗留风险

- 删除安全状态机崩溃测试为单测子进程，生产未做故障注入。
- KJ-R65-004 残余：高码率 `PrerollMax` 截断；重连后 AI tracker 未重置；PTS 偏移。
- 生产自然 `motion_confirmed` 样本仍不足（LAB 27 事件中 same_frame_confirmed 3）；`motion_quality` 24/27 为 `static_suspect`（h264 镜头既有现象，hevc 镜头 confirmed_motion）。
- KJ-R65-012：段未闭合时 raw 快照为 none，闭合后 partial（短时快照现象）。
- legacy 57 个备份集（780,820,480 B）未删未增，等待所有者决定。
- continuity LAB 重连 60s（首轮 86s）退避是否合理待观察。

## 五、下一轮建议

- 观察部署后 24h 的 `lens_state_events` 行数与 gaps 归因分布，确认生产上 policy_idle 与真实断流的分离。
- 生产自然事件中 thumb_hash == thumb_evidence.hash 的比例（fresh cohort）。
- 复核 `PrerollMax` 16MB 与实际码率。
