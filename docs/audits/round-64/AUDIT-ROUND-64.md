# 审计登记册 — Round 64

- 生成时间：2026-12-24（Asia/Shanghai）
- 产品版本：v0.36.87（commit `764c5a1`）；任务书 §9 要求七个交付物
- 说明：沿用 R53–R63 历史登记册；R63 里标 FIXED 但证据不足的条目在本轮按实际证据改回 FIXED_PARTIAL / OPEN，并给出本轮修复与验收。未验证的写 NOT_RUN / NOT_PROD_VERIFIED / PARTIAL。

## 一、历史问题状态（沿用并更新）

| ID | 标题 | 状态 | 本轮说明 |
| --- | --- | --- | --- |
| KJ-R53-006 | AI_TARGET 录像前录/覆盖缺口 | OPEN / OBSERVING | 本轮只读审计 806 ended（674 full / 132 partial，pre_missing 109，pre_missing_ms p95 5000）；R64-007 把真实缺口原因逐事件展示（事件 25963 `pre_roll_missing` 3388 ms），结构性前录缺口未消除 |
| KJ-R54-001..006 | R54 发现 | 已在 R55–R57 逐项修复 | 无新回归证据 |
| KJ-R55-001..006 | R55 发现 | FIXED | 沿用 |
| KJ-R56-001..005 | R56 发现 | FIXED | 沿用 |
| KJ-R57-001..005 | R57 发现 | FIXED | 沿用 |
| KJ-R58-005 | 原始录像状态入口遗留 | FIXED（R64-007，代码/测试/生产样本） | 顶层 `raw_media_state`/`raw_reason_code` 与 coverage 镜像；UI 不再用 `录像已关闭` 兜底未知原因；真实样本 25963 + 生产 300 事件 294 available / 6 partial |
| KJ-R58-006 | 证据窗口 | FIXED_PARTIAL | 沿用 |
| KJ-R59-001..007 | R59 发现 | 已修/部分修 | 沿用 |
| KJ-R60-001 | 自动封面不可见 | PARTIAL_PROD_EVIDENCE | R61 1/30；R62/R63 自动候选自然命中 29/120；R64-005 同帧 `motion_confirmed` 触发帧快路径（LAB 与集成通过），生产自然样本数见 §七 |
| KJ-R60-002..004 | 容量安全/证据/删除 | 见 R61/R63 状态 | R63 删除安全（KJ-R63-002）；R64-001/004 把删除改成 intent→quarantine→indexed 持久状态机 + 启动恢复 |
| KJ-R60-005 / 006 | Rust 采用/UI 覆盖 | FIXED_PARTIAL | R64-006 统一 Rust/Go 封面评分决策（protocol 3）；UI harness 见 R64-009 |
| KJ-R61-001..004 | 自动封面固定延迟、采样、标签、任务生命周期 | R62 修 001/002/003，R63 补触发帧快路径 | 004 部分 |
| KJ-R61-005 | R61 “30 事件全部 trigger_frame” 报告错误 | PARTIAL_PROD_EVIDENCE（已更正） | 沿用 |
| KJ-R61-006 | UI ZIP 缺设置/多镜头/运维页 | FIXED_PARTIAL | R62/R63/R64 已含设置存储卡；其余仍缺 |
| KJ-R62-001 | 自动封面固定 2.5s 延迟、无就绪回调、无持久结果 | FIXED（代码）+ PARTIAL（自然样本） | R64-005 同帧证据在 InsertEvent 一次写入 |
| KJ-R62-002 | 候选按请求时刻采样、clip 回退无 prev | FIXED（代码） | R64-006：raw 行按真实 PTS / 显式 estimated，clip 采样含 prev |
| KJ-R62-003 | Rust cover-score 结果只改标签未采用 | FIXED + PROD_VERIFIED | 沿用 |
| KJ-R62-004 | 封面 job 目录共享、TTL 清理、并发限制弱 | PARTIAL | 沿用 |
| KJ-R62-005 | 删除保护 CASE 取其一；删除与新建竞争；unlink 失败不可恢复 | FIXED（R63 单测；R64 崩溃窗口单测） | R64-001：8 个崩溃阶段恢复测试（intent/quarantined/indexed/legacy/outside-root/inode 不匹配） |
| KJ-R62-006 | 生产镜像/备份/临时 tar/日志无界 | FIXED + PROD_VERIFIED | 沿用；R64-008 补 over_budget/恢复点/计划估算与实测释放分离 |
| KJ-R62-007 | housekeeping backup tag 校验不一致 | FIXED | 沿用 |
| KJ-R62-008 | 设置页「项目占用与维护」依赖宿主摘要，过期/缺失状态 | FIXED（R64-008，代码/测试/本地 LAB） | 新卡片区分计划估算可清理 vs 最近实测释放、回滚未知、恢复点不足、保护集超预算、无效集、摘要错误、过期；生产验收见 §七 |
| KJ-R62-009 | 自动封面自然样本 0（R62） | OBSERVING | 沿用 |
| KJ-R62-010 | UI Playwright harness 连续多轮 NOT_RUN | FIXED（R64-009） | `scripts/testing/event_cover_accept.py` / `storage_card_accept.py` 已纳入 integration workflow 并真实运行成功 |
| KJ-R62-011 | 真实媒体 LAB 自动封面 E2E 未做 | FIXED（R64-009） | integration 51508884780（764c5a1）通过 A2/B1/apply-undo |
| KJ-R62-012 | 云端 integration 未 dispatch | FIXED（R64-009） | integration 51508884780（764c5a1）success；51507340514（8294406）success |

## 二、Round 64 新条目

| ID | 标题 | 严重度 | 证据等级 | 状态 | 说明 / 验收 |
| --- | --- | --- | --- | --- | --- |
| KJ-R64-001 | 删除 journal / 隔离 / 索引 DELETE 全在同一未提交事务；unlink 后崩溃无记录 | P0 | 源码确认 + 单测 | FIXED（代码/测试）；生产未做删除注入 | `internal/store/segment_delete.go:174` DeleteSegmentSafe：commit intent → os.Rename 到 `.kjdel-<id>` 隔离 → 标记 quarantined → 单写事务删 segments 行 + 标记 indexed → 删隔离文件 → Complete；`:371` RecoverSegmentDeletes 启动恢复（intent/quarantined/indexed 三态）；`:331` 身份不足的老日志只读保留；测试 `segment_delete_recovery_test.go` 8 项 + `delete_safe_test.go` |
| KJ-R64-002 | housekeeping 镜像 ID 混用、只保 newest、近期三套保护挤占 6 GiB、无 over_budget | P0 | 源码确认 + 单测 | FIXED（代码/测试） | `scripts/production_housekeeping.py`：`image_hex`/`canonical_image_id`/`same_image` 统一完整 ID；`backup_protection` 保护至少 2 套完整恢复点 + newest + pinned + rollback；`over_budget`/`over_budget_reason` 超 6 GiB 显式标记不删；测试 50 项 OK |
| KJ-R64-003 | apply 复用一次快照、O_EXCL+PID 锁竞态、record-deploy 无锁、verify 只比字符串 | P0/P1 | 源码确认 + 单测 | FIXED（代码/测试） | `production_housekeeping.py:1037` `_try_lock_fd`（OS flock）、`:1100` take_lock、`:1264` cmd_apply 每项重查身份/引用/保护集、`:1628` cmd_record_deploy 持锁、`:1668` cmd_verify 严格 inventory/备份校验；`deploy_guard.py` 共用备份入口；test_deploy_guard 66 项 OK |
| KJ-R64-004 | runtime 恢复只在 tick%12、启动无调用；老日志身份弱仍删；卷身份 load 错误=缺失、save 静默；Write 与 SetPaused 无屏障 | P0/P1 | 源码确认 + 单测 | FIXED（代码/测试）；生产未做故障注入 | `internal/runtime/runtime.go:1863` recoverPendingSegmentDeletes（`Start` 调用）、`:1883` storageReadyForCleanup、`:1725` capacitySafetyTick 对 volumeMissing/volumeOK/其他三态 fail closed；`volume_identity.go:53` loadExpectedVolume、`:71` saveExpectedVolume 原子写；`recorder.go:242` writeMu、`:248` SetPaused 独占、`:457` Write 共享锁；`segment_delete.go:331` 身份校验、`:344` root 校验 |
| KJ-R64-005 | 同帧触发封面未一次性形成证据；候选发布清空 verify 字段；重复通知 | P1 | 源码确认 + 单测 + LAB | FIXED（代码/测试/LAB）；生产自然样本见 §七 | `internal/runtime/thumbs.go:202` triggerThumbQuality、`:234` motionThumbEvidence（grid/frame_ms/frame_seq/sha256）；`motion.go` recordMotionEvent 在 InsertEvent 写入 `thumb_evidence`；`events.go:393/422` 仅在显式 verify 时覆盖 verify 字段；`thumbs_evidence_test.go` 2 项 |
| KJ-R64-006 | 候选按请求 ms 采样、clip 无 prev、Go/Rust 质量与推荐不统一、0.01 容差跨界 | P1 | 源码确认 + Rust/Go 测试 | FIXED（代码/测试） | `crates/kanjia-media-core/src/cover_score.rs:44` COVER_SCORE_PROTOCOL=3、`:188` decide；`cover_candidates.go` raw 行带真实 PTS/estimated；`auto_cover.go:222` 统一 `Eligible && ScoreHundredths`；Rust cover_score 11 项 + Go Cover 18 项 |
| KJ-R64-007 | 原始录像状态依赖 coverage 子对象；blocked 默认「录像已关闭」；真实 raw fail 无逐事件证据 | P1 | 生产确认 + 单测 | FIXED（代码/测试/生产样本） | `store/events.go` 顶层 `raw_media_state`/`raw_reason_code`；`event_coverage.go:55` annotateEventMedia、`:205` annotateOutageGaps（摄像头离线归因）；`events.js` rawStateOf/rawReasonOf/rawKeptOf 不再以「录像已关闭」兜底未知；事件 25963 证据；生产 300 事件 294 available / 6 partial |
| KJ-R64-008 | write_summary 状态宽松、Go struct 丢字段、settings.js `|| 0`、plan 无轮转、freed 估算冒充真实、无周期 schedule | P1/P2 | 源码确认 + 单测 + 本地 LAB | FIXED（代码/测试）；生产卡片见 §七 | `production_housekeeping.py:882` write_summary（schema 1、null=未知、freshness/schedule/freed_delta）；`handlers_housekeeping.go:152` validate、`:240` read、`:278` handler；`settings.js` hkCardHTML；`housekeeping_test.go` 3 组 |
| KJ-R64-009 | integration 缺真实自动封面 E2E / housekeeping UI；多轮 NOT_RUN | P1/P2 | CI 运行确认 | FIXED | `.github/workflows/integration.yml` + `scripts/testing/event_cover_accept.py` + `storage_card_accept.py`；integration 51508884780（764c5a1）success，51507340514（8294406）success |
| KJ-R64-010 | 生产两台摄像头 06:58–08:30 CST 同时离线 1h33m，录像缺口约 96–104 分钟 | P1 | 生产确认 | OPEN / OBSERVING | `alerts` id63/64 camera_offline（06:58:11–08:30:11 CST，状态码 2，count 185）；室内段 18736 结束 06:46:18 → 18739 开始 08:30:18（缺口 104 分钟）；院子段 18738 结束 06:54:34 → 18740 开始 08:30:31（缺口 96 分钟）；窗口内 events 0；容器 09:33:19 重建，当时日志已不可得，根因未知 |

## 三、遗留风险

- 删除安全状态机只在单测覆盖崩溃阶段，生产未做删除注入。
- `motion_confirmed` 同帧封面路径已有 LAB 与集成通过，生产自然样本需观察。
- 生产 06:58–08:30 双摄像头同时离线 1h33m，根因未定位（容器日志随重建丢失）。
- 57 个 legacy `kanjia-*.db` 与旧无效自动备份集仍保留，等待所有者决定。

## 四、验收标准（下一轮）

1. 观察部署后新事件：`raw_media_state`/`raw_reason_code` 顶层字段、`thumb_evidence`、`motion_confirmed` 命中率与封面哈希。
2. 生产 housekeeping 卡片真实渲染（回滚/恢复点/预算/计划估算 vs 实测释放），并跑一次 verify。
3. 排查 KJ-R64-010 离线根因：核对网络/AP/主机日志与摄像头状态，补长期监控。
4. 生产执行一次授权候选清理并记录实测释放，或说明无可清理候选。
5. 不改录像质量/保留策略/删除真实数据；不降门限。
