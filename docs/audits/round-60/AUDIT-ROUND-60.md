# 审计登记册 — Round 60

**日期**：2026-12-23（UTC+8）
**生产版本**：v0.36.81（265e8cf），镜像 sha256:2d7cabf7…，启动 2026-12-23T04:24:14Z，restarts 0；回滚 v0.36.80
**巡检窗口**：2026-12-23T00:00Z–04:40Z（只读）

## 本轮新登记

| ID | 标题 | 严重度 | 证据等级 | 状态 | 根因 | 修复/说明 |
|---|---|---|---|---|---|---|
| KJ-R60-001 | 默认新事件封面未接入同帧证据择优（writeThumbResult 不调用 coverEvidenceOf；motion 延长不更新封面） | P1 | SOURCE_CONFIRMED | FIXED_PARTIAL | R60 只交付了「事件封面候选工作台」与 Rust cover-score，默认路径仍是旧 writeThumbResult | 候选工作台 + Rust 评分已上线并生产验证；默认路径接入留待下一轮 |
| KJ-R60-002 | 重选失败回滚后旧图元数据未恢复；旧图 pending 期间 425；UI 轮询可能误报「封面已更新」 | P1 | SOURCE_CONFIRMED | FIXED_PARTIAL | RevertEventThumbRepair 不恢复 source_offset_ms/verify_engine/verify_ms；doThumbReselect 只比较 updated_ms | R60 新增 job/apply/undo API（CAS + 旧图保留）与工作台 UI；Revert 元数据恢复仍未完成 |
| KJ-R60-003 | 归档源与短片代表封面候选仍不通、取帧时间不可信 | P1/P2 | SOURCE_CONFIRMED | FIXED_PARTIAL | resolveThumbSource/reselectThumb 只用 RecordingsDir；clip_representative MediaStartMS=0 | rawSegmentForAnchor 接受归档根 + closed/error 过滤；clip 候选用相对偏移；真实归档/短片样本 NOT_RUN |
| KJ-R60-004 | 回收容量安全：保护前缀 >4000 无法越过；容量不足只告警仍继续写 | P1 | SOURCE_CONFIRMED | FIXED_PARTIAL | enforceRetention 每 tick 从头扫；无硬暂停 | 跨 tick keyset 游标、只删录像卷、容量硬暂停/恢复与告警、手动删除保护；LAB 磁盘注入 NOT_RUN |
| KJ-R60-005 | 证据窗口与 API/抽查/指纹/录制器应用事实不一致 | P1 | SOURCE_CONFIRMED | FIXED_PARTIAL | evidenceWindow 用 intended policy；covinput 整页 union；coverage-input/mediaverify 忽略 evidence scope | 改用 Applied 策略、事件级 eligibility、evidence scope 支持；生产 UI/API 对照 NOT_RUN |
| KJ-R60-006 | 合并组卡只显示代表事件状态 | P2 | SOURCE_CONFIRMED | FIXED_PARTIAL | group() 只取代表行 | 组卡显示成员原始可用计数与展开状态；UI harness NOT_RUN |

## 上一轮遗留与勘误

- **KJ-R53-006**（OPEN/OBSERVING）：新自然 AI_TARGET 仍只有 index-only 证据；13 个 v0.36.78 目标样本与 728 个 v0.36.81 ended 目标均未做逐帧真实解码证明。
- **KJ-R58-005**（OPEN）：归档/代表短片候选真实样本仍未验证。
- **KJ-R58-006**（FIXED_PARTIAL）：组卡成员状态本轮有 UI 改动，未跑 harness。
- **KJ-R59-001..007**：R59 修复保留；R60 针对 004/005 等做了增量；LAB 磁盘注入与真实空镜人工核对 NOT_RUN。
- **R59 勘误**：R59 evidence JSON 的 screenshots.bytes/sha 元数据串位（实际是 CODE-REVIEW-PACK）；UI ZIP 实际 9,269,523 B / SHA ada960b4…；本轮每制品独立记录 name/bytes/sha。

## 生产巡检（只读）

- 版本/镜像/二进制/回滚与 guard pre/post 一致；5 相机 6 镜头；clip 队列 pending 0，total 23954，hard 0，recoverable 414；文件 23954/23954 可读；pipeline 6 镜头 11392 帧。
- 封面候选生产任务 25173：engine=rust、shadow=matched、5 候选、apply/undo 200。
- audit-after：728 ended AI_TARGET（full 605/partial 123），pre_missing_any 107，raw full 720/partial 8，anchor estimated 179，evidence index_only 728。
- 未发现新 ERROR / 录像中断 / 资源异常。

## NOT_RUN

UI harness 恢复与 Playwright 测试；LAB 模拟磁盘容量暂停/恢复与 TOCTOU；真实空镜→主体封面人工核对；真实归档/代表短片样本；新 AI_TARGET 前录逐帧解码证明；Python guard/node 测试重跑。
