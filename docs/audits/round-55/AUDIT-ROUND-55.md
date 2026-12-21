# Round 55 审计登记册（AUDIT-ROUND-55）

登记时间：2026-12-21/22（UTC+8）；基线 **v0.36.70**（`53a3042`，生产 BEFORE）→ 交付 **v0.36.71**（`1588aba`，生产 AFTER）+ 工具提交 `4b1a576`。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`DEFERRED`、`NOT_RUN`。

## 一、本轮新条目与旧条目更新

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R53-006 | AI_TARGET 预录在确认延迟下丢失（pre-roll） | R53 guard + R54/R55 只读扫描 | 生产（3 个目标录制镜头） | 2026-12-21 至 12-22 | v0.36.70 历史 640 条已结束窗口 pre_missing_any 114（17.81%），p95 5000ms | 用户 pre 秒从首次有效发现前保留，post 到末次确认后 | v0.36.70 起用媒体锚点 + 扩展确认保留，v0.36.70 部署后自然新事件 23537–23539 全部 full；v0.36.71 部署后尚无新已结束事件 | 历史缺口仍存在；新事件需继续观察 | P1 | OPEN（PROD_CONFIRMED 历史 + CODE_FIXED + RELEASED + DEPLOYED + LAB_VERIFIED；v0.36.70 自然新 3/3 full；v0.36.71 新自然 NOT_RUN） | audit-before/after 同批 640；cohort-after.json 23537/23538/23539 required=covered、pre_ok、无缺口；guard historical parity PASS 9 窗口 | 历史 wall-clock 反推 + 固定 5s 确认宽限 + 重复扣减（R54-001 已修） | OPEN | 保持只读观察；出现新缺口按 `aiConfirmLagMaxMS`/容量/锚点质量重新定位 | 新自然已结束目标事件 pre 段真实可播且 guard PASS |
| KJ-R54-001 | targetFirstSeen 双重扣减 lag 与采样/余量 | R54 源码 | 源码/LAB | 2026-12-21 | 每事件 | 单次扣减 | R54 已改单次扣减 + 上限 | — | P1 | FIXED（v0.36.69） | R54 测试 | — | FIXED | 本轮 R55-002 进一步改为媒体锚点 | 旧测试通过 |
| KJ-R54-002 | 统一覆盖契约 Go/Python/UI + pending tail 不掩盖缺口 | R54 源码 | 源码/LAB | 2026-12-21 | 每事件 | 三语言一致 | 已统一 | — | P1 | FIXED（v0.36.69） | 15 例 golden | — | FIXED；本轮 R55-003 修其聚合截断缺陷 | 见 R55-003 | 三语言一致 |
| KJ-R54-003 | MediaCoreBin 可经设置 API 修改并执行 | R54 审计 | 源码/LAB | 2026-12-21 | 每次 PUT/Stats | 部署方配置、Web 不可改 | 已拒绝（400 read_only_setting）+ 可信路径 | — | P1 | FIXED（v0.36.69）；本轮 R55-006 继续硬化 | 安全测试 | — | FIXED | 见 R55-006 | API 拒绝 + go 模式不执行 |
| KJ-R54-004 | probeFrames/CheckFileFull 读取未真正有界 | R54 审计 | 源码/LAB | 2026-12-21 | 每次探测 | 有界读取 | capBuffer + LimitReader | — | P2 | FIXED（v0.36.69） | 单测 | — | FIXED | — | 单测 |
| KJ-R54-005 | integration page smoke #/playback anchor 过期 | R54 CI 失败 | CI | 2026-12-21 | 每次 integration | 页面可渲染 | 已修 anchor；本轮 integration 50859390839 success | — | P2 | FIXED（v0.36.69）；本轮最终版本再次验证 | run 50859390839 | 选择器过期 | FIXED | 无 | integration 全绿 |
| KJ-R54-006 | 事件列表覆盖范围按镜头被最后一个事件窗口覆盖 | R54 部署后 audit | 生产 | 2026-12-21 | 每页 | 列表并集范围 | v0.36.70 修复 + 回归测试 | — | P1 | FIXED + DEPLOYED + PROD_VERIFIED | 列表 status 与详情一致 | 范围 map 覆盖 | FIXED | 无 | 列表/详情一致 |
| KJ-R55-001 | aiConfirmLagMaxMS 整数除法：小数 fps 除零/错算 | R55 任务书 + 源码 ai.go | 源码/LAB | 2026-12-21 | 每次目标事件 | 任意合法 fps 0.1–10 安全且精确 | v0.36.70 `int64(1000)/int64(fps)`：0.1/0.5/0.99 → 0（除零 panic），1.5 → 1000ms 而非 ~666.7ms | 合法配置下进程崩溃/窗口错算 | P1（生产可达时 P0） | SOURCE_CONFIRMED + CODE_FIXED + LAB_VERIFIED + RELEASED + DEPLOYED | `aiConfirmLagMaxMS` 浮点周期 `math.Ceil` + 校验；`TestAIConfirmLagMaxMSFractionalFPS`（0.1→32000 … 10→2300，非法→3500）；`TestTargetFirstSeenFractionalFPSNoPanic` | 整数除法截断 | FIXED（`1588aba`） | 浮点周期 + fps 合法性；生产当前 fps=2 未受影响 | 小数 fps 单测全过 |
| KJ-R55-002 | first_seen 真实媒体锚点与 episode/策略变更顺序 | R55 任务书 + 源码 ai.go/tracker.go | 源码/LAB | 2026-12-21 | 每事件 | first_seen 来自真实候选帧媒体时刻，不把确认帧当首次；无策略旧行不被静默延长 | v0.36.70 用 tracker wall-clock `First` 反推，超限回退确认帧；`recordAIEvent` 先 NoteTarget 再判 polSame，`eventPolHas=false` 时仍走 ExtendEventConfirm | 前录要求被缩短/旧事件被误延长 | P1 | SOURCE_CONFIRMED + CODE_FIXED + LAB_VERIFIED + RELEASED + DEPLOYED | tracker `FirstMediaMS/LastMediaMS`（`Det.AtMS` 来自 `f.At`）；`TestTrackKeepsMediaFirstSeen`；`TestRecordAIEventStartsNewRowWhenOpenRowHasNoTargetPolicy`；`TestTargetFirstSeenMapsTrackLag` | wall-clock 与媒体时钟混用 + 顺序错误 | FIXED（`1588aba`） | 媒体锚点 + 最大延迟约束；策略/episode 先判定后写入 | LAB 测试通过；生产自然新 23537–23539 full |
| KJ-R55-003 | Go/Python/Rust 截断 Gaps 后再汇总 pre_missing/pending/unrecoverable | R55 任务书 + 三语言源码 | 源码/LAB | 2026-12-21 | 缺口>16 时 | 总量基于全部缺口，明细才截断 | 三处均在截断后的数组上求和，17+ 缺口少算（oracle 700ms 只算 160ms） | 覆盖判断/轮询/guard 失真 | P1 | SOURCE_CONFIRMED + CODE_FIXED + LAB_VERIFIED + RELEASED + DEPLOYED | 三语言 `addMissing` 全量累计；`TestManyGapsAggregateTotals`、`TestPendingTailBeyondGapDetailsStillCounted`；Python 45 OK；Rust timeline 测试；生产 historical parity PASS 9 窗口 | 实现把“展示上限”当“统计上限” | FIXED（`1588aba`） | 全量累计 + 独立 oracle 测试；生产 guard 三语言对照通过 | 三语言 many-gap 测试一致 |
| KJ-R55-004 | 覆盖轮询在 partial/none + pending_tail 时停止/重建播放器 | R55 任务书 + events.js | 源码/LAB | 2026-12-21 | 详情打开期间 | pending_tail>0 持续有界轮询，覆盖更新不打断播放 | v0.36.70 只看 status==="pending"；`paint()` 重建 modal/video | 状态停在旧值；播放中短片被重建 | P1/P2 | SOURCE_CONFIRMED + CODE_FIXED + LAB_VERIFIED + RELEASED + DEPLOYED | `coveragePending` 独立判定；`setTimeout` 退避轮询 60 次/300s；超时提示 + 手动刷新；`[data-cov-wrap]` 原地替换；UI harness 113/113（video 元素同一、currentTime 递增、请求数增加） | 状态条件不全 + 整块重绘 | FIXED（`1588aba`） | 原地 patch + 退避轮询；保留 R50/R53 行为 | UI harness 113/113 |
| KJ-R55-005 | Rust timeline 生产对照无样本/协议校验不完整/批次限制 | R55 任务书 + deploy_guard.py | 源码/生产只读 | 2026-12-21 | 每次 guard | 真实历史窗口可对照、严格协议、per-lens 公平 | v0.36.70 只查最近+容器启动后，历史常 NO_SAMPLE；只比对少数指标；LIMIT 50 全局 | Rust 阶段无真实生产证据 | P1/P2 | CODE_FIXED + LAB_VERIFIED + RELEASED + DEPLOYED + PROD_VERIFIED（historical） | 新增 `historical_windows` 探针、严格 `coverage_rust_compare`（16 字段、ID 集合、重复/缺失拒绝）、双 cohort；`4b1a576` 修 SFTP/换行；生产 guard `rust coverage parity (historical) PASS matched 9 window(s)`；recent NO_SAMPLE | 采样范围与协议校验不足 | FIXED（`1588aba` + `4b1a576`）；recent 自然仍 NO_SAMPLE | 历史只读 9 窗口 PASS；新自然窗口待出现 | guard 真实 PASS |
| KJ-R55-006 | helper 可信路径硬化 | R55 任务书 | 源码/LAB | 2026-12-21 | 每次加载/执行 | 拒绝 symlink/可写/非可执行/可写父目录 | v0.36.70 只查绝对路径、realpath 相等、普通文件、other-writable | 信任边界不完整 | P2 | SOURCE_CONFIRMED + CODE_FIXED + LAB_VERIFIED + RELEASED + DEPLOYED | `trustedHelperPath` 新规则；安全测试扩充；设置 API 仍 400 | 检查项不全 | FIXED（`1588aba`） | 只读部署路径由容器/属主保证 | 安全测试通过 |

## 二、上一轮结论修正（Round 54）

- KJ-R54-005「integration 已修」在本轮最终版本再次验证：integration 50859390839 success。
- R54 的「637 条已结束目标」在本轮基线为 640 条：新增 23537–23539 是 v0.36.70 部署后的自然新事件（3 条 person，full），非 R54 部署后样本；R54 报告结论保持不变（其观察窗内无新事件）。
- R54 的 Rust parity 仅 LAB；本轮首次在生产 guard 中完成真实历史窗口对照（9 个，PASS），新自然窗口仍 NO_SAMPLE。

## 三、历史条目状态表（跨轮携带，沿用 R54）

## 三、历史条目状态表（跨轮携带，沿用 R54）

| ID | 标题 | 状态 | 最近轮次 |
|---|---|---|---|
| KJ-R41-001 | motion-only 事件不生成短片 | FIXED | R41 |
| KJ-R41-002 | 短片生命周期/可播状态缺失 | FIXED | R41 |
| KJ-R41-003 | 历史补齐不公平/dry-run 假计数 | FIXED | R41 |
| KJ-R41-004 | 事件卡片把原始录像与短片混为一谈 | FIXED | R41 |
| KJ-R41-005 | 旧短片大小显示 0 B | FIXED（v0.36.53） | R41 |
| KJ-R41-006 | 重复 DOM id `evClip` | FIXED（v0.36.54） | R42 |
| KJ-R41-007 | 部署守卫缺短片队列/失败检查 | FIXED | R41 |
| KJ-R42-001 | 短片收尾等待单位错误（µs 当 ns） | FIXED（v0.36.54） | R42 |
| KJ-R42-002 | 锚点校验/注册竞态/无锚点仍 partial | FIXED（v0.36.54） | R42 |
| KJ-R42-003 | ffmpeg 输出 `.part` 无 `-f mp4`、回填选段不严 | FIXED（v0.36.54） | R42 |
| KJ-R42-004 | dry-run 推进共享游标、预览/确认无计划 | FIXED（v0.36.54） | R42 |
| KJ-R42-005 | 多路径写同一文件、无 generation/CAS | FIXED（v0.36.54） | R42 |
| KJ-R42-006 | 权限只在入口检查、切换开关后仍自动裁剪 | FIXED（v0.36.54） | R42 |
| KJ-R42-007 | ClipUsage 只按路径/字节、旧短片显示 0 B | FIXED（v0.36.54） | R42 |
| KJ-R42-008 | 前端重复 id、partial 被 SSE 过滤、轮询重开弹窗 | FIXED（v0.36.54） | R42 |
| KJ-R42-009 | 无分析进度计数，无法区分“无事件”与“卡住” | FIXED（v0.36.54） | R42 |
| KJ-R42-010 | 维护页一键触发不可预测历史写入、320px 布局 | FIXED（v0.36.54） | R42 |
| KJ-R43-001 | CW500 双摄双会话占满米家 App 连接槽位 | FIXED → PROD_VERIFIED（v0.36.55） | R43 |
| KJ-UI-R19-002 | 实时墙 4 路 HTTP 连接预算导致第 5/6 路「等待资源」 | FIXED（v0.36.56）→ PROD_VERIFIED | R44 |
| KJ-UI-R21-001 | 事件缩略图占位仅「无快照」 | FIXED（v0.36.58） | R46 |
| KJ-UI-R33-006 | 概览在线口径/重复横幅 | FIXED（v0.36.59）→ PROD_VERIFIED | R47 |
| KJ-R34-003 | 生产实时 AI 目标触发未在窗口内自然出现 | OBSERVING（无新证据） | R34 |
| KJ-R37-006 | 生产 record_mode 曾被改为 ai_targets 约 8 分钟（负责人确认本人操作） | OBSERVING（无新证据） | R37 |
| KJ-R44-001 | 异地低带宽镜头 WS/MSE 起播短暂「缓冲中」 | OBSERVING（P3） | R44 |
| KJ-R45-001 | camera-2 双镜头 16:48 之后无可播录像（RECORD_POLICY_IDLE） | OBSERVING（已解释） | R45 |
| KJ-R45-002 | 回放页固定 16:9 黑底舞台、无状态栏/空档面板/原因解释 | FIXED（v0.36.57） | R45 |
| KJ-R45-003 | 多路同步页点击后各镜头不能正确播放 | FIXED（v0.36.57） | R45 |
| KJ-R45-004 | 仅深色主题；时间轴/同步 canvas 硬编码颜色 | FIXED（v0.36.57） | R45 |
| KJ-R45-005 | 移动事件缺少可解释分类与治理参数 | FIXED（v0.36.57） | R45 |
| KJ-R45-006 | 镜头设置接口 `writeErr(&apiError{…})` 指针错误使 400 变 500 | FIXED（v0.36.57） | R45 |
| KJ-R45-007 | 录像/时间轴查询缺少时间范围校验 | FIXED（v0.36.57） | R45 |
| KJ-R46-001 | 事件页缺少短片状态汇总与按状态筛选 | FIXED（v0.36.58）→ PROD_VERIFIED | R46 |
| KJ-R46-002 | 事件短片重试/轮询不在原地、无防重复、失败原因不可读 | FIXED（v0.36.58）；成功路径仅 LAB | R46 |
| KJ-R46-003 | 事件缩略图占位只有「无快照」，缺事件上下文 | FIXED（v0.36.58） | R46 |
| KJ-R46-004 | 部署守卫把历史 failed+recoverable 合计当硬失败，长期 WARN | FIXED（v0.36.58） | R46 |
| KJ-R47-001 | 相机级 stalled 被音频帧刷新：逐镜头视频停滞时相机看门狗不重连 | FIXED（v0.36.62）→ PROD_VERIFIED；自动恢复仅 LAB_VERIFIED | R49 |
| KJ-R48-001 | 回放/同步页缺少密度控制 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-002 | `DualVideo` 两个 `<video>` 初始都可见，首帧前出现无效黑色舞台 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-003 | 同步页切换布局/聚焦时重建分屏 DOM，重复请求同一段媒体 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-004 | 日期条在窄屏无法滚动、日期输入挤出页面 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-005 | `.pb-stage video` 与 `.fit-cover` 规则被字面 `\n` 合并 | CODE_FIXED（v0.36.60） | R48 |
| KJ-R48-006 | v0.36.60 聚焦密度在 ≤900px 隐藏侧栏 | FIXED（v0.36.61）→ PROD_VERIFIED | R48 |
| KJ-R49-001 | 部署后 `deploy_guard post` 误报目标窗口缺段、启动日志固定 10 分钟窗口 | FIXED（`47bd8a9`）→ PROD_VERIFIED | R49 |
| KJ-R49-002 | 静止新目标首次确认前无静止帧复核 | FIXED（v0.36.63）→ PROD_VERIFIED | R49 |
| KJ-R50-001 | 回放工作台键盘快捷键在点击画面/空白处后失效 | FIXED（v0.36.65）→ PROD_VERIFIED | R50 |
| KJ-R50-002 | 回放工作台初始加载后 URL 未同步工作区状态 | FIXED（v0.36.65）→ PROD_VERIFIED | R50 |
| KJ-R51-001 | 事件缩略图生成静默失败 | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-002 | 快照与短片状态混用，SSE 实时事件缺派生状态 | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-003 | 实时事件发布早于 `registerEventClip` 导致 SSE `clip_state=none` | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-004 | 前端缺快照/短片有界轮询与缩略图版本化 | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-005 | 缩略图接口对所有非 ready 一律 404 + 长缓存 | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-006 | 历史 24 条旧事件缩略图缺失且 `raw_status=none` | DEFERRED → R53 起提供显式代表封面入口（KJ-R53-001）；不批量回填 | R53 |
| KJ-R52-001 | 快照失败/缺失没有用户可控的单事件重新生成入口 | FIXED（v0.36.67）→ PROD_VERIFIED（安全路径）；R53 扩展双来源 | R53 |
| KJ-R52-002 | 队列拥塞被写成「原始录像未覆盖」 | FIXED（v0.36.67） | R52 |
| KJ-R52-003 | 终态→pending 没有带尝试号的 CAS 和冷却 | FIXED（v0.36.67）；R53 补齐边界（KJ-R53-002/004） | R53 |
| KJ-R52-004 | 详情缺少快照修复状态/原因/冷却的可读展示 | FIXED（v0.36.67）→ PROD_VERIFIED | R52 |
| KJ-R52-005 | 快照回填写文件无唯一命名/解码校验、错误码不全 | FIXED（v0.36.67）；R53 更正“解码校验”为完整解码（KJ-R53-003） | R53 |
| KJ-R52-006 | 生产历史 24 条 unavailable 事件全部 raw_status=none | 结论维持；R53 提供代表封面（非触发时刻）路径，PROD_VERIFIED 1 条 | R53 |

## 四、生产只读巡检记录（开工 / 部署后）

- 开工（v0.36.70 `53a3042`）：settings `record_mode=ai_targets`、`ai_fps=2`、`ai_event_gap_sec=20`、`ai_target_pre_sec=5`、`ai_target_post_sec=10`、`ai_target_classes=person/vehicle/pet`、`ai_target_fallback=true`、`thumb_verify_engine=rust`、`supplement_sec=0`；640 条已结束 AI_TARGET（full 509 / partial 131，pre_missing_any 114，p95 5000ms，confirm lag p95 30534ms，raw full 632 / partial 8）。
- 部署后（v0.36.71 `1588aba`）：guard post 0 failures；`rust coverage parity (historical)` PASS 9 windows，recent NO_SAMPLE；clip queue pending=0 total=22459；hard=0 recoverable=395 WARN；pipeline 6 lenses 186296 frames stale none；无新 ERROR。
- audit-after（17:37Z 基准）与 probe-after（17:59Z）/cohort probe（18:14Z）：已结束窗口仍 640 条，最新 23537–23539 在部署前 → 新自然验收 NOT_RUN；cohort-after 三条 full、pre_ok、无 gaps。

## 五、NOT_RUN / 未验证

- v0.36.71 部署后新的自然已结束 AI_TARGET 录像验收（观察窗内无新事件）。
- v0.36.71 自然队列 Rust parity（NO_SAMPLE）。
- 生产故障注入/压力测试、Safari/Firefox、历史 pre_missing 回填（按设计不做）。
