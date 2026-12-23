# 审计登记册 — Round 62

- 生成时间：2026-12-23（Asia/Shanghai）
- 产品版本：v0.36.85（commit `4b7f17d`）；脚本修复 `77a5abb`
- 说明：本轮沿用上一轮登记册的历史状态表；新发现与状态变更逐条列出；未验证的写 NOT_RUN / NOT_PROD_VERIFIED。

## 一、历史问题状态（沿用并更新）

| ID | 标题 | 状态 | 本轮说明 |
| --- | --- | --- | --- |
| KJ-R53-006 | AI_TARGET 录像前录/覆盖缺口 | OPEN / OBSERVING | 本轮只读审计 775 ended（650 full / 125 partial，pre_missing 107）；无足够新自然样本，未关闭 |
| KJ-R54-001..006 | R54 发现（firstSeen 双扣、覆盖判定、Rust 协议、helper 路径等） | 已在 R55–R57 逐项修复 | 无新回归证据 |
| KJ-R55-001..006 | R55 发现 | FIXED | 沿用 |
| KJ-R56-001..005 | R56 发现 | FIXED | 沿用 |
| KJ-R57-001..005 | R57 发现（媒体抽查、安全跳转、canonical input、协议、库存） | FIXED | 本轮 UI 抽查流程在 AFTER 截图 flow 中通过（3/3，Rust 影子一致） |
| KJ-R58-005 | 原始录像状态/入口遗留 | OPEN | 本轮未处理 |
| KJ-R58-006 | 证据窗口 | FIXED_PARTIAL | 沿用 |
| KJ-R59-001..007 | R59 发现 | 已修/部分修 | 沿用 |
| KJ-R60-001 | 自动封面不可见 | PARTIAL_PROD_EVIDENCE | **修正**：R61 实际 1/30 自动命中（事件 25255）；R62 修复代码并生产验证手动工作台 Rust 采用，但自然自动命中 0（近期 120 事件） |
| KJ-R60-002..004 | 容量安全/证据/删除 | 见 R61 状态 | 沿用 |
| KJ-R60-005 / 006 | Rust 采用/UI 覆盖 | FIXED_PARTIAL | R62 已实现 Rust 真实采用（KJ-R62-003 修复） |
| KJ-R61-001..004 | 自动封面固定延迟、采样、标签、任务生命周期 | 本轮修复 001/002/003（见 R62 新条目）；004 部分 | 见下 |
| KJ-R61-005 | R61 “30 事件全部 trigger_frame” 报告错误 | **PARTIAL_PROD_EVIDENCE（已更正）** | 实际 22 motion 中 1 个 auto_cover（25255）+ 21 trigger_frame；6 person + 2 pet trigger_frame |
| KJ-R61-006 | UI ZIP 缺设置/多镜头/运维页 | OPEN | 本轮 UI ZIP 已含 settings-storage 截图；其余仍缺（见 UI-UX-ROUND-62） |
| KJ-R53-006 | 见首行 | OPEN / OBSERVING | 同上 |

## 二、Round 62 新条目

| ID | 标题 | 严重度 | 证据等级 | 状态 | 说明 / 验收 |
| --- | --- | --- | --- | --- | --- |
| KJ-R62-001 | 自动封面固定 2.5s 延迟、无就绪回调、无持久结果 | P1 | 源码确认 | FIXED（代码）+ PARTIAL（自然样本） | 改为 1.5s 延迟 + 最多 2 次（20s 重试）+ clip ready 触发；需自然样本验证命中率 |
| KJ-R62-002 | 候选采样按请求时刻，非解码 PTS；clip 回退无 prev | P1 | 源码确认 | FIXED（代码） | 采样窗口 ±2s、点集 a/a±500/a±1000/mid、prev 取 0.5s；候选仍受 `motion_nearby` 门限约束 |
| KJ-R62-003 | Rust cover-score 结果只改 `engine` 标签，未采用 | P1 | 源码确认 + 生产 probe | FIXED + PROD_VERIFIED | 校验后整批替换 Go 行；事件 25647 engine=rust shadow=matched |
| KJ-R62-004 | 封面 job 目录共享、TTL 清理不完整、并发限制弱 | P2 | 源码确认 | PARTIAL | 目录按 job 隔离；共享事件目录仍存在（并发上限 2 保留）；撤销/临时文件清理未全覆盖 |
| KJ-R62-005 | 删除保护为 CASE 取其一而非并集；删除与新建竞争；unlink 失败不可恢复 | P0/P1 | 源码确认 | FIXED（单测） | 并集 SQL + 事务内重校验 + `segment_deletes` 日志 + 启动/每小时恢复 + 卷设备变化暂停；无生产删除实测 |
| KJ-R62-006 | 生产镜像/备份/临时 tar/日志无界治理 | P1 | 生产确认 | FIXED + PROD_VERIFIED | housekeeping 脚本 + 备份集 manifest + 设置页摘要；移除 1 旧镜像 594.5 MB；备份集 1；56 legacy 备份保留未动 |
| KJ-R62-007 | 生产清理脚本 `backup_sets()` tag 校验与 manifest 不一致（`kanjia:v` 前缀） | P1 | 生产确认 | FIXED（`77a5abb`） | 修复后 verify `auto_sets=1` |
| KJ-R62-008 | 设置页「项目占用与维护」数据依赖宿主摘要，摘要过期/缺失时的状态 | P3 | 代码审查 | PARTIAL | 有 stale/不可用分支；无生产过期场景实测 |
| KJ-R62-009 | 自动封面自然样本为 0（120 近期事件均 trigger_frame，候选质量 unverified） | P1 | 生产观察 | OBSERVING | 需下一轮观察/分析 `motion_nearby` 门限与真实候选；不得以降门限冒充改善 |
| KJ-R62-010 | UI Playwright harness 连续多轮 NOT_RUN；本轮未补 | P2 | 自述 | OPEN | 本轮 UI 验证靠生产截图脚本（35×2 张、overflow 0）；无 harness 覆盖 |
| KJ-R62-011 | 真实媒体 LAB 自动封面 E2E 未做；本轮仅 Go 单测 + 生产手动工作台 | P2 | 自述 | OPEN | 需补 LAB |
| KJ-R62-012 | 云端 integration workflow 未在本轮 dispatch | P3 | 自述 | OPEN | ci + release 通过；integration 未跑 |

## 三、遗留风险

- 自动封面自然命中率未验证：生产近期 120 个事件无 `motion_nearby` 候选；若下一轮仍为 0，需分析是采样/门限问题还是真实画面无局部运动，不得直接降低门限。
- 删除保护/容量暂停仅单测，无生产故障注入（按规则不做）。
- 56 个 legacy 备份占 766 MB，未纳入轮转；需所有者确认清理策略。
- UI harness 与 LAB E2E 连续缺失，需补齐。
- Rust 基准本轮 NOT_RUN；Rust cover-score 已在生产被采用（手动工作台路径）。

## 四、验收标准（下一轮）

1. 至少 20–30 分钟自然活动，记录自动封面 cohort（事件类型、候选 quality/reason、命中数）；有命中则记录真实截图与事件 ID。
2. UI harness 恢复（真实 Playwright，覆盖事件封面工作台与设置页存储卡片）。
3. 真实媒体 LAB 自动封面 E2E 通过（合成 H.264/HEVC 人物/车辆运动）。
4. 确认 `77a5abb` CI 结论；如失败修复。
5. 不改变用户录像质量、保留策略或删除真实数据。
