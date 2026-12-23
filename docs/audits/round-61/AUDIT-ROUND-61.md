# 审计登记册 — Round 61

**日期**：2026-12-23（UTC+8）
**生产版本**：v0.36.84（bb98846），镜像 sha256:178bf8d1…，启动 2026-12-23T08:22:48Z，restarts 0；回滚 v0.36.83（b26deae7…）
**巡检窗口**：2026-12-23T08:22Z–08:35Z（部署后只读）；BEFORE 参照 v0.36.81（04:24Z 启动，04:28Z 审计）

## 本轮新登记（含外审 R61 子项）

| ID | 标题 | 严重度 | 证据等级 | 状态 | 根因（源码） | 修复/验证 | 验收标准 |
|---|---|---|---|---|---|---|---|
| KJ-R61-001 | Rust cover-score 缺参考帧时伪造全零前帧；分歧仍逐行覆盖 Go 结果；原因码与 Go 不一致 | P1 | SOURCE_CONFIRMED（修复后 PROD_VERIFIED 手动 API） | FIXED | cover_score.rs `prev: Vec<u8>`；coverScoreBatchOf 造全零 prev；采用逻辑未校验完整 batch；Go reason 为 uncertain | v0.36.82：Rust v2 `prev: Option<Vec<u8>>` → `no_reference` 不评分；Go 整批校验 ID 全集/有限值/范围/字段一致，仅 `shadow=matched` 原子采用，否则保留 Go；v0.36.83 envelope protocol=1 + cover_score_protocol=2；v0.36.84 Go `coverReasonCode` 与 Rust 对齐；新增 `cover_reason_test.go`、Rust `missing_reference_is_not_scored`。生产任务 25251：engine=rust shadow=matched、5 候选、apply/undo 200 | 真实高分辨率/缺 prev/分歧/超时/坏 ID 回归；自动路径自然样本 |
| KJ-R61-002 | 工作台候选采样/时间/来源误导：采样不按 PTS 排序去重、历史 Detections 邻近即称 target_present、来源与偏移文案错、解码预算无上限 | P1/P2 | SOURCE_CONFIRMED | FIXED_PARTIAL | cover_candidates.go 采样顺序与 decode 预算未改；events.js source_kind/root_alias 与「相对事件」文案错 | 已修文案：`coverTimeText` 按 source_kind/root_alias 区分 原始录像/归档录像/事件短片，偏移改「片段内 +x.xs」；`coverQualityText` 改为启发式/未验证标注（v0.36.82）。采样顺序/解码总预算/旧 reselect 与 repair 路径未改 | 候选按真实 PTS 排序去重、总解码字节/时长预算、旧 API 统一 |
| KJ-R61-003 | 发布/撤销/生命周期：旧 reselect/repair 清 ready 元数据、Revert 不恢复元数据、CAS 仅毫秒 revision、job/undo TTL 不一致、sweep 只部分触发 | P1 | SOURCE_CONFIRMED | OPEN | 沿用 R60 的 job/published 状态机；本轮未改 job 生命周期 | 未修（登记） | 修订/CAS/撤销恢复全部 metadata；旧 API 兼容统一；job/published 生命周期收敛 |
| KJ-R61-004 | 原始录像保护与容量停写：单删/bulk 无保护校验、retention TOCTOU、容量不足仍写、暂停与写入竞争 | P0/P1（功能风险，未证实真实丢失） | SOURCE_CONFIRMED（代码已改；LAB NOT_RUN） | FIXED_PARTIAL | 见 R60-004；本轮：DeleteSegmentSafe 单 SQL（closed=1 + path 匹配 + NOT EXISTS 事件依赖），单删 409、bulk skipped、unlink 失败 500；capacityLoop 15s 硬余量 + 未知状态暂停 + 滞回；retention 跳过未闭合段、removeSegment 用实际路径且 unlink 失败 false；evidenceWindow 改帧时钟 | 单测 `TestDeleteSegmentSafeRejectsProtectedAndOpen` 通过；生产 guard 0 failures；LAB 磁盘注入/并发 barrier/写入点暂停竞争 **NOT_RUN** | LAB：保护前缀 >4000 公平、保护查询失败+低盘、stat 未知、并发 barrier、in-flight 停写与恢复可播 |
| KJ-R61-005 | 自动封面生产自然样本未改善：部署后 30 条新事件全部 trigger_frame/unverified，候选无 motion_nearby | P1 | PROD_CONFIRMED（只读 probe） | OBSERVING | 自动门槛要求候选 `Quality=motion_nearby && ReasonCode=localized_current && Score>10`；自然候选均为 unverified | 代码 + 单测通过；生产 probe-auto61：30 条自然事件均未置换；自动路径未达门槛，非代码回退 | 至少 1 条自然新事件 `thumb_source=auto_cover`，且人工选择不被覆盖 |
| KJ-R61-006 | UI 真实 E2E / harness 连续第 4 轮 NOT_RUN；事件页候选/容量交互无浏览器验收 | P2 | SOURCE_CONFIRMED（流程缺失） | OPEN | integration 仅 page_smoke/wall_accept/layout sweep；无 events UI E2E | 未修（登记）；本轮 UI ZIP 为生产页面截图 + 单事件 API probe，非浏览器 E2E | 恢复 Playwright 事件页流程并接入 integration |

## 继承历史状态（按新证据更新）

- **KJ-R53-006**（OPEN / OBSERVING，PROD_CONFIRMED）：AI_TARGET 前录缺口；v0.36.84 ended 744，pre_missing_any 107（14.38%），evidence 全部 index_only；本轮无逐帧解码证明、无新自然合格样本；不通过改统计口径消除。
- **KJ-R60-001**（FIXED_PARTIAL）：自动封面已接入默认路径（auto_cover.go + hooks，v0.36.82）；生产自然事件未达门槛（30 条仍 trigger_frame/unverified）→ 见 KJ-R61-005。
- **KJ-R60-002**（OPEN）：发布/撤销元数据恢复问题未修 → 合并进 KJ-R61-003。
- **KJ-R60-003**（FIXED_PARTIAL / OPEN 样本）：归档/短片代表封面候选真实样本仍未验证（R58-005 延续）。
- **KJ-R60-004**（FIXED_PARTIAL）：本轮 DeleteSegmentSafe + capacityLoop 已修；LAB 故障注入 NOT_RUN → 见 KJ-R61-004。
- **KJ-R60-005**（FIXED_PARTIAL）：evidenceWindow 帧时钟已对齐（at-pre…at+post）；生产 UI/API 对照 NOT_RUN。
- **KJ-R60-006**（FIXED_PARTIAL）：组卡成员计数来自 R60；本轮无 UI 改动、harness 未跑。
- **KJ-R58-005**（OPEN）：归档/代表短片候选真实样本未验证。
- **KJ-R58-006**（FIXED_PARTIAL）：组卡成员状态；harness 未跑。
- **KJ-R59-001..007**：R59 修复保留；本轮未回归。
- **R59 勘误**：证据 JSON 的截图 bytes/sha 串位已在 R60 纠正；本轮每制品独立记录 name/bytes/sha。

## 生产巡检（只读）

- 版本/镜像/二进制/回滚与 guard pre/post 一致；5 相机 6 镜头；clip 队列 pending 0、total 24057、hard 0、recoverable 416 WARN、文件 24057/24057（unverified 518）；pipeline 6 镜头 255712 帧；无新 ERROR。
- 封面候选生产任务 25251：engine=rust、shadow=matched、5 候选、apply/undo 200（undo 后 updated_ms 变化）。
- 自动封面：部署后 30 条自然新事件全部 trigger_frame/unverified（probe-auto61）。
- 覆盖审计 AFTER：744 ended（full 619/partial 125），pre_missing_any 107，pre_missing_ms p95 5000，confirm_lag p95 23330 max 1205516，raw full 735/partial 9，anchor estimated 195，index_only 744。
- 未发现新 ERROR / 录像中断 / 资源异常（观察窗口约 13 分钟）。

## NOT_RUN

LAB 磁盘注入容量暂停/恢复、并发删除 barrier、写入点暂停竞争；归档/短片候选真实样本；Rust 基准（≥30 样本）；真实高分辨率网格回归；UI harness/事件页浏览器 E2E；生产 UI/API 证据窗口对照；自动封面自然达标样本。
