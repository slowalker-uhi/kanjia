# 审计登记册 — Round 63

- 生成时间：2026-12-24（Asia/Shanghai）
- 产品版本：v0.36.86（commit `6d6b89b`）；脚本修复 `5a1abdb`
- 说明：本轮沿用上一轮登记册的历史状态表；新发现与状态变更逐条列出；未验证的写 NOT_RUN / NOT_PROD_VERIFIED / PARTIAL。

## 一、历史问题状态（沿用并更新）

| ID | 标题 | 状态 | 本轮说明 |
| --- | --- | --- | --- |
| KJ-R53-006 | AI_TARGET 录像前录/覆盖缺口 | OPEN / OBSERVING | 本轮只读审计 805 ended（673 full / 132 partial，pre_missing 109）；无足够新自然样本，未关闭 |
| KJ-R54-001..006 | R54 发现（firstSeen 双扣、覆盖判定、Rust 协议、helper 路径等） | 已在 R55–R57 逐项修复 | 无新回归证据 |
| KJ-R55-001..006 | R55 发现 | FIXED | 沿用 |
| KJ-R56-001..005 | R56 发现 | FIXED | 沿用 |
| KJ-R57-001..005 | R57 发现 | FIXED | 沿用 |
| KJ-R58-005 | 原始录像状态入口遗留 | OPEN | 本轮未处理 |
| KJ-R58-006 | 证据窗口 | FIXED_PARTIAL | 沿用 |
| KJ-R59-001..007 | R59 发现 | 已修/部分修 | 沿用 |
| KJ-R60-001 | 自动封面不可见 | PARTIAL_PROD_EVIDENCE | R61 实际 1/30（事件 25255）；R62/R63 自动候选自然命中 29/120（motion_nearby）；触发帧快路径待样本 |
| KJ-R60-002..004 | 容量安全/证据/删除 | 见 R61/R63 状态 | 删除安全在 R63 修复（KJ-R63-002） |
| KJ-R60-005 / 006 | Rust 采用/UI 覆盖 | FIXED_PARTIAL | Rust 真实采用（R62-003）；UI 覆盖仍缺 harness |
| KJ-R61-001..004 | 自动封面固定延迟、采样、标签、任务生命周期 | R62 修 001/002/003，R63 补触发帧快路径 | 004 部分 |
| KJ-R61-005 | R61 “30 事件全部 trigger_frame” 报告错误 | PARTIAL_PROD_EVIDENCE（已更正） | 实际 22 motion 中 1 个 auto_cover（25255） |
| KJ-R61-006 | UI ZIP 缺设置/多镜头/运维页 | FIXED_PARTIAL | R62/R63 UI ZIP 已含 settings-storage 与卡片截图；其余仍缺 |
| KJ-R62-001 | 自动封面固定 2.5s 延迟、无就绪回调、无持久结果 | FIXED（代码）+ PARTIAL（自然样本） | R63 保持 1.5s + ≤2 次 + clip ready 回调；自然 auto_cover 29/120 |
| KJ-R62-002 | 候选按请求时刻采样、clip 回退无 prev | FIXED（代码） | R62 采样窗口 ±2s、prev 0.5s；R63 未改 |
| KJ-R62-003 | Rust cover-score 结果只改标签未采用 | FIXED + PROD_VERIFIED | R62 整批替换；R63 事件 26009 仍 engine=rust shadow=matched |
| KJ-R62-004 | 封面 job 目录共享、TTL 清理、并发限制弱 | PARTIAL | job 目录按 job 隔离；并发/清理仍有限 |
| KJ-R62-005 | 删除保护 CASE 取其一；删除与新建竞争；unlink 失败不可恢复 | FIXED（单测） | R63：并集 UNION ALL + 事务内重校验 + `segment_deletes` 日志 + 启动/每小时恢复；无生产删除实测 |
| KJ-R62-006 | 生产镜像/备份/临时 tar/日志无界 | FIXED + PROD_VERIFIED | R63：housekeeping 重写（真实校验/回滚状态/计划重校验/锁）；生产删除 v0.36.84 镜像 594.5 MB，verify ok |
| KJ-R62-007 | housekeeping backup tag 校验不一致 | FIXED（77a5abb） | 沿用 |
| KJ-R62-008 | 设置页「项目占用与维护」依赖宿主摘要，过期/缺失状态 | PARTIAL | R63 卡片增加统计时间/状态；过期仅代码分支，未做生产过期实测 |
| KJ-R62-009 | 自动封面自然样本 0（R62） | OBSERVING | R63 自然 auto_cover 29/120（motion_nearby）；触发帧快路径 0 样本 |
| KJ-R62-010 | UI Playwright harness 连续多轮 NOT_RUN | OPEN | R63 仍未运行仓库内 harness（生产截图脚本已跑） |
| KJ-R62-011 | 真实媒体 LAB 自动封面 E2E 未做 | OPEN | R63 仍未做 |
| KJ-R62-012 | 云端 integration 未 dispatch | OPEN | R63 仍未 dispatch |

## 二、Round 63 新条目

| ID | 标题 | 严重度 | 证据等级 | 状态 | 说明 / 验收 |
| --- | --- | --- | --- | --- | --- |
| KJ-R63-001 | housekeeping 备份只验 manifest 字段、rollback 取 max(tag)、plan 只数数量、锁 30 分钟盲抢 | P0/P1 | 源码确认 + 生产复现 | FIXED（代码/测试）+ PROD_VERIFIED | 备份校验目录/文件/大小/真实 SHA-256/DB integrity/config sha256；回滚来自 `rollback.json`；plan 保护 newest/age/byte cap/pinned/当前回滚；apply 逐项重校验；锁 pid 存活；生产 verify ok、auto_sets=2、invalid=0 |
| KJ-R63-002 | 删除日志无身份/卷/引用；SegmentByPath 错误处理；HTTP 删除未完成日志；容量卷身份仅进程内；暂停与在写无屏障 | P0/P1 | 源码确认 | FIXED（代码/单测）；生产未实测 | `segment_deletes` 增加 segment/lens/时间/设备/reason；删除在单写事务内 unlink；非 ErrNotFound 失败闭合；持久化 `recording_volume.json` 卷身份；未做 SetPaused 在写屏障的并发注入测试 |
| KJ-R63-003 | 触发帧运动数据未进入封面；自动封面串行延迟；候选按请求时刻采样；clip 回退固定偏移；质量与推荐不一致 | P1 | 源码确认 | PARTIAL | 新增 `motion_confirmed` 触发帧快路径与标签；候选仍走采样（±2s/prev 0.5s）；`motion_confirmed` 无自然样本；质量门限与推荐规则未统一 |
| KJ-R63-004 | Go/Rust 质量/推荐决策不统一（Go ok/ratio vs Rust reason/score/present）；手动推荐 score≥3 旧规则 | P1 | 源码确认 | PARTIAL | Rust 行已整批采用（R62）；质量门限 `motion_nearby` 仍由 Go ok/ratio 判定；手动推荐规则未改 |
| KJ-R63-005 | UI harness 连续 5 轮 NOT_RUN；R62 截图未展示新存储卡；报告覆盖夸大 | P2 | 自述/复核 | FIXED_PARTIAL | R63 新增 4 张卡片截图（桌面/390/320）并纳入 UI ZIP；仓库内 UI harness 仍未运行 |
| KJ-R63-006 | R62 三个已复现危险场景（假有效 manifest、4 个看似有效备份、计划重校验失效） | P1 | 复现确认 | FIXED（测试） | 新增 7 项 Python 测试覆盖：manifest-only 无效、篡改 DB 无效、有效集通过、计划重校验拒绝新受保护备份、最新/pinned 保护、未知回滚保护全部镜像、回滚镜像保护 |
| KJ-R63-007 | R62-005/006 状态应为 FIXED_PARTIAL（R63 已补） | P0/P1 | 历史复核 | FIXED（R63 代码） | 见 R63-001/002 |
| KJ-R63-008 | R62 报告/证据与真实不符（自动封面 0 命中、截图未覆盖存储卡、Rust 基准 NOT_RUN） | P2 | 自述 | FIXED（文档更正） | R62 报告已更正（1/30 自动命中说明、NOT_RUN 列表）；R63 证据按真实数据生成 |
| KJ-R63-009 | 旧脚本用普通 sqlite 打开备份导致生成 `-wal/-shm` 旁文件，校验误报 invalid | P1 | 生产确认 | FIXED + PROD_VERIFIED | `_verify_backup_set` 用 `immutable=1`；容忍空旁文件；`bk-20261224-093851-v0.36.86` 校验通过 |
| KJ-R63-010 | 旧自动备份集 `bk-20261223-223535-v0.36.85` 仍为无效集（保留磁盘） | P3 | 生产确认 | OBSERVING | 不计入有效集/不删除；等待所有者决定 |
| KJ-R63-011 | 触发帧快路径 `motion_confirmed` 无自然样本 | P2 | 生产观察 | OBSERVING | 观察窗口内 `motion_confirmed_events=0`；需白天/真实运动样本 |
| KJ-R63-012 | 57 个 legacy `kanjia-*.db`（780,820,480 B）未纳入轮转 | P3 | 生产确认 | OPEN | 需所有者确认保留/清理策略 |
| KJ-R63-013 | 真实媒体 LAB 自动封面 E2E、Rust 基准、integration dispatch 未做 | P2 | 自述 | NOT_RUN | 见 ROUND-63-REPORT §六 |

## 三、遗留风险

- `motion_confirmed` 触发帧快路径与 `motion_nearby` 自动候选的自然命中率仍需更多样本；不降门限。
- 删除保护/容量暂停只在单测验证，生产未做破坏性注入。
- 57 个 legacy 备份与 1 个旧无效自动集保留在磁盘，需所有者确认清理策略。
- UI harness / LAB / integration 连续缺失，需补齐。

## 四、验收标准（下一轮）

1. 观察到真实 `confirmed_motion` 事件并验证 `motion_confirmed` 封面与 `motion_nearby` 自动候选；记录事件 ID、时间、quality/source、命中率。
2. 仓库内 Playwright UI harness 恢复并纳入 integration workflow（事件封面工作台 + 设置存储卡片）。
3. 真实媒体 LAB 自动封面 E2E（合成人物/车辆运动）通过。
4. 生产 verify/清理再跑一次确认幂等；确认 57 个 legacy 备份策略。
5. 不改录像质量/保留策略/删除真实数据；不降门限。
