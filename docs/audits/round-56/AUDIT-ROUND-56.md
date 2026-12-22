# Round 56 审计登记册（AUDIT-ROUND-56）

登记时间：2026-12-22（UTC+8）；基线 **v0.36.71**（`1588aba`，生产 BEFORE）→ 交付 **v0.36.72**（`497d354`）→ **v0.36.73**（`3814eec`）→ **v0.36.74**（`599db86`，生产 AFTER）；工具提交 `27f6851`、`9607e11`。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`DEFERRED`、`NOT_RUN`。

## 一、本轮新条目与旧条目更新

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R53-006 | AI_TARGET 预录在确认延迟下丢失（pre-roll） | R53 guard + R54–R56 只读扫描 | 生产（3 个目标录制镜头） | 2026-12-21 至 12-22 | v0.36.74 历史 674 条已结束窗口 pre_missing_any 114（17%） | 用户 pre 秒从首次有效发现前保留，post 到末次确认后 | v0.36.71-.74 新自然事件（24032/24033/24038）full + pre_state satisfied，但证据为 index_only、锚点 estimated；历史 114 条不变；v0.36.74 部署后无新已结束事件 | 历史缺口仍存在；新事件需继续观察 | P1 | OPEN（PROD_CONFIRMED 历史 + CODE_FIXED + RELEASED + DEPLOYED + LAB_VERIFIED；v0.36.72 自然新 3/3 full；v0.36.74 新自然 NOT_RUN） | audit-before/after 674；cohort-after.json 24032/24033/24038 required=covered、pre_state=satisfied、anchor estimated；guard historical parity PASS 9 窗口 | 历史 wall-clock 反推 + 固定 5s 确认宽限 + 重复扣减（R54-001 已修）；R55-002 改为媒体锚点（解码输出时钟，非源 PTS） | OPEN | 保持只读观察；新缺口按 aiConfirmLagMaxMS/容量/锚点质量重新定位；帧级解码验证留待下一轮 | 新自然已结束目标事件 pre 段真实可播且 guard PASS |
| KJ-R55-001 | aiConfirmLagMaxMS 整数除法：小数 fps 除零/错算 | R54 源码审查 | 源码/LAB | 2026-12-21 | 每个事件 | 0.1–10 fps 均正确且不 panic | v0.36.71 改为 float periodMS + math.Ceil + 校验 fps（非法→2） | — | P1 | FIXED + DEPLOYED + PROD_VERIFIED（生产 ai_fps=2 无 panic） | TestAIConfirmLagMaxMSFractionalFPS（0.1→32000/0.5→8000/0.99→5031/1→5000/1.5→4000/2→3500/4→2750/10→2300）+ TestTargetFirstSeenFractionalFPSNoPanic | 整数除法截断 | FIXED（v0.36.71） | 无 | 测试通过 |
| KJ-R55-002 | first_seen 真实锚点/策略与 episode 顺序 | R54 源码 + R55 审计 | 源码/LAB/生产只读 | 2026-12-21/22 | 每事件 | 首次有效观测来自同源媒体帧；策略变更不静默延长旧行 | v0.36.71 tracker 记录 FirstMediaMS/LastMediaMS（f.At）；recordAIEvent 先判 extend/policy 再 NoteTarget；R56 新增 anchor_quality=estimated/decode_output_clock 明确非源 PTS | — | P1 | FIXED + DEPLOYED + PROD_VERIFIED（透明化） | TestTrackKeepsMediaFirstSeen；TestRecordAIEventStartsNewRowWhenOpenRowHasNoTargetPolicy；生产 3 条新事件 anchor estimated | tracker First 为 wall-clock；extend 先于策略检查 | FIXED（v0.36.71，v0.36.72 补充来源标注） | 精确源 PTS 映射 NOT_RUN | 新事件带真实来源字段 |
| KJ-R55-003 | Go/Python/Rust 覆盖汇总先截断 gaps 再求和 | R55 审查 | 源码/LAB | 2026-12-21 | 缺口>16 时 | 所有缺口计入 pre_missing/pending/unrecoverable，仅明细截断 | v0.36.71 改为全量累计后截断；三语言同契约 | — | P1 | FIXED + DEPLOYED + PROD_VERIFIED（historical parity） | TestManyGapsAggregateTotals；TestPendingTailBeyondGapDetailsStillCounted（Go/Rust/Python）；oracle [0,700) 30 段 → covered 300/unrecoverable 400/pre_missing 400 | 截断后求和 | FIXED（v0.36.71） | 无 | 三语言一致 |
| KJ-R55-004 | 详情轮询在 partial/none+pending_tail_ms>0 时停止；刷新重建 video | R54/R55 审查 | 源码/LAB | 2026-12-21/22 | 每次覆盖刷新 | 持续刷新且不打断播放 | v0.36.71 coveragePending 独立判定；R56 单控制器 + 原地 patch + pre_state pending/unknown 显示 | — | P1 | FIXED + DEPLOYED + LAB_VERIFIED | UI harness 113/113（R55）→ 117/117（R56）；生产截图 AFTER 32 张 | paint 重建 innerHTML；轮询条件过窄 | FIXED（v0.36.71，v0.36.72 单控制器） | 生产自然 mixed pending 未出现 | LAB 播放中覆盖更新不重建 video |
| KJ-R55-005 | Rust 生产对照覆盖不足/协议校验不严 | R55 审查 | 生产只读 | 2026-12-21/22 | guard 每次 post | 三语言同输入全字段一致；历史与自然队列分开 | v0.36.71 历史 9 窗口 PASS；R56 protocol v2 + Go coverage-reference + 严格 envelope/ID/类型/全字段 + 公平分批；guard post 历史 PASS（Go+Rust vs Python，matched_impl_batches=2）、自然队列 NO_SAMPLE（34 候选均早于实例启动） | 近期自然队列无样本；性能基准未测 | P1 | FIXED + DEPLOYED + PROD_VERIFIED（历史队列）；自然队列 NOT_RUN | guard post coverage_report；coverage_compare strict；test_rust_compare_accepts_matching_output_and_rejects_bad_envelopes | 窗口过滤与字段校验不足 | FIXED（v0.36.71/v0.36.72） | 继续积累自然窗口；benchmark 下一轮 | 三语言一致且无静默丢弃 |
| KJ-R55-006 | helper 可信路径边界（symlink/group-write/非可执行/可写父目录） | R54/R55 安全审查 | 源码/LAB | 2026-12-21/22 | 每次 helper 调用 | 只信任部署方固定路径 | v0.36.71 拒绝 symlink/group/other 可写/无执行位/父目录可写；R56 保持设置 API 拒绝修改 MediaCoreBin（400 read_only_setting）与 go 模式不执行 | 生产未做攻击性测试 | P2 | FIXED + DEPLOYED + LAB_VERIFIED | TestTrustedHelperPathRejectsUntrusted（扩充）；TestGoModeStatsDoesNotExecuteHelper | 信任检查不足 | FIXED（v0.36.71） | 部署目录属主/只读由运维保证 | 安全测试通过 |
| KJ-R56-001 | 录像时钟来源不透明：索引时间/解码输出时钟/源 PTS 未区分 | R55 审查 | 生产只读/LAB | 2026-12-22 | 每事件 | 明确锚点质量与来源，不把估算说成真实帧时间 | v0.36.72 新目标行 anchor_quality=estimated、anchor_source=decode_output_clock、anchor_reason 说明为解码输出读取时间经跟踪器回推；旧行 legacy/unavailable；UI 显示「锚点推算」；源 PTS 精确映射未实现（解码器输入无 PTS，Frame.At=time.Now()） | 用户不再被误导；精确源时间仍为估算 | P1 | FIXED + DEPLOYED + PROD_VERIFIED（透明化）；源 PTS 映射 NOT_RUN | 生产 24032/24033/24038 anchor_quality=estimated/anchor_source=decode_output_clock；internal/decode/decode.go:356 `f := Frame{... At: time.Now()}`；internal/media/frame.go PTS 为到达 UTC µs | 解码器输入为原始 Annex-B 字节流，无 PTS；tracker.First 为 wall-clock | FIXED（v0.36.72） | 若需源 PTS 需解码器传播帧身份/时间戳（下一轮候选） | API/UI 明确 estimated/decode_output_clock |
| KJ-R56-002 | 前录只有二态，未闭合/错误片段被当已覆盖；证据层级未区分 | R55 审查 | 源码/LAB/生产只读 | 2026-12-22 | 每事件 | 前录满足/待写入/缺失/未知四态；仅计已闭合且无错误片段；证据层级明确 | v0.36.72 PreState 四态 + PrePendingMS（PreOK 仅 satisfied）；HTTP API 过滤 sg.Closed && sg.Error==""；evidence=index_only；生产 674 条 satisfied 560/missing 114；新自然 3 条 satisfied | 帧级解码证据仍缺（index_only） | P1 | FIXED + DEPLOYED + PROD_VERIFIED（索引级）；帧级 NOT_RUN | audit-after.json；cohort-after.json；TestPendingTailNeverHidesPrefixGap；cases.tsv 17 例（含 pre-pending、pre-missing-and-pending-tail） | 旧实现只算 pre_missing；未过滤 closed/error | FIXED（v0.36.72） | 帧级解码验证留待下一轮 | 前录 pending 不再显示满足 |
| KJ-R56-003 | Go/Python/Rust 生产三语言对照未在同一规范输入上全字段比较 | R55 审查 + R56 guard 调试 | 生产只读/CI | 2026-12-22 | guard 每次 post | 同输入同结果、协议版本严格、按镜头公平分批 | v0.36.72 protocol v2（pre_pending_ms/pre_state）+ Go coverage-reference CLI + 严格比较；v0.36.73/74 修 Go spans 对象→数组对、空数组 null→[]；guard post 历史 PASS（9 窗口，Go+Rust vs Python，matched_impl_batches=2，diverged=0，infra=0）；自然 NO_SAMPLE | 自然窗口无样本；性能基准未测 | P1 | FIXED + DEPLOYED + PROD_VERIFIED（历史队列）；自然队列/基准 NOT_RUN | guard coverage_report；TestSpansMarshalAsPairs；test_rust_compare_accepts_matching_output_and_rejects_bad_envelopes；test_historical_coverage_windows_ignore_container_start | Go 默认 JSON 编码与 Rust/Python 不一致；nil slice→null；guard 取错 Go 二进制路径 | FIXED（v0.36.72–.74） | 继续跑自然队列 | 三语言同输入全字段一致 |
| KJ-R56-004 | 详情多个定时器/重建 video；preStart 捕获过期 | R56 审查 | 源码/LAB | 2026-12-22 | 每次详情刷新 | 单控制器、原地更新、不打断播放、跳转用最新时间 | v0.36.72 单控制器 ctl（单 timer/AbortController/in-flight/generation），退避轮询 2.5s→10s 最多 60 次/300s，超时「尚未完成…+刷新」，覆盖/缩略图/重试/底部原地 patch，refreshJumpPre 点击时取最新 preStart，技术细节可折叠 | — | P1 | FIXED + DEPLOYED + LAB_VERIFIED | UI harness 117/117（301 播放中 partial+pending→satisfied video 同节点、currentTime 递增、GET 次数增加；302 pre_state pending；303 unknown/无前录跳转）；node 97/97 | 多定时器、paint 重建 DOM、过期闭包 | FIXED（v0.36.72） | 生产自然 mixed pending 未出现 | UI harness 全绿 |
| KJ-R56-005 | 证据时序/发布身份字段一致性 | R55 文档审查 | 流程 | 2026-12-21/22 | 每轮 | BEFORE 在部署前、AFTER 在部署后；release identity 取真实 manifest | 本轮 BEFORE v0.36.71（32 张）→部署→AFTER v0.36.74（32 张）；evidence 记录时间/版本/commit；identity 取自 manifest | — | P2 | FIXED（流程） | evidence JSON；shots index 时间戳 | 文档流程 | FIXED | — | 时间顺序正确 |
| KJ-R56-006 | guard 生产 Go 对照路径错误（/usr/local/bin/kanjiad） | R56 guard post | 生产只读 | 2026-12-22 | 每次 guard post | 使用容器实际 Go 二进制路径 | v0.36.72 首次 post 报 UNKNOWN infra=1；改为 /opt/kanjia/kanjiad（提交 27f6851）后正常 | 对照曾显示 UNKNOWN | P2 | FIXED（工具提交 27f6851） | guard 日志 OCI exec stat 错误；dbg_cov.py rust/go rc=0 | 路径常量错误 | FIXED | 无 | guard post 三语言对照执行 |
| KJ-R56-007 | Go coverage-reference JSON 与 Rust/Python 不一致（spans 对象、空数组 null） | R56 guard post | 生产只读 | 2026-12-22 | 每次对照 | 三语言同构 JSON | v0.36.73 改 spans 为 [[from,to]]；v0.36.74 初始化空切片避免 null；guard post PASS | 对照曾 FAIL divergence | P1 | FIXED + DEPLOYED + PROD_VERIFIED（历史队列） | TestSpansMarshalAsPairs；guard post matched_impl_batches=2 diverged=0 | Go 结构体默认 JSON 形状与 nil slice | FIXED（v0.36.73/.74） | 无 | 三语言全字段一致 |

## 二、上一轮结论修正（Round 55）

- R55 报告的「pre_ok / 前录满足」当时只有缺失二态，未区分前录正在写入（pending）；R56 增加 `pre_state` 四态与 `pre_pending_ms`，并只统计 `closed && error==""` 的片段。
- R55 将 `FirstMediaMS`（`f.At`，解码输出读取时间）称为「媒体锚点」；R56 明确其为解码输出时钟并标注 `anchor_quality=estimated / anchor_source=decode_output_clock`，不再暗示源 PTS。
- R55 的 Rust 对照协议为 coverage_protocol=1，仅校验部分字段；R56 升为 2（新增 pre_pending_ms/pre_state），严格校验 envelope/ID/类型/全字段；旧协议 helper 被拒绝。
- R55 guard 曾取 `/usr/local/bin/kanjiad`，生产容器实际为 `/opt/kanjia/kanjiad`；R56 修正并验证。

## 三、历史条目状态表（跨轮携带，沿用 R55）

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

- 开工（v0.36.71，2026-12-22T00:20:31Z）：扫描 5998，已结束 AI_TARGET 661（full 530 / partial 131），pre_missing_any 114，pre_missing p50 0 / p95 5000 / max 5000，confirm lag p50 2872 / p95 30514 / max 1205516ms；raw full 653 / partial 8；by lens camera-1/lens-1 469（410/59，pre 45，lag p95 19530）、camera-2/lens-1 97（64/33，pre 32，lag p95 65482）、camera-2/lens-2 95（56/39，pre 37，lag p95 33572）；较 R55 640 新增 21 条 full（8/7/6）。
- 部署后（v0.36.74，2026-12-22T03:23:26Z）：扫描 5999，已结束 674（full 543 / partial 131），pre_missing_any 114（历史不变），pre_state satisfied 560 / missing 114，anchor estimated 3 / legacy 671，evidence index_only 674；raw full 666 / partial 8；by lens camera-1/lens-1 475（416/59，pre 45，lag p95 17504）、camera-2/lens-1 99（66/33，pre 32，lag p95 65482）、camera-2/lens-2 100（61/39，pre 37，lag p95 33572）。
- 部署链：v0.36.72 image `422392bd…`（02:35:17Z 启动）→ v0.36.73 image `ca3eaf61…`（03:02:12Z 启动）→ v0.36.74 image `5b802b47…`（03:19:25Z 启动，restarts=0）；guard pre 0 failures（backup `kanjia-20261222-111826.db`）。
- guard post v0.36.74：0 failures；historical parity PASS（9 窗口，Go+Rust vs Python，matched_impl_batches=2，diverged=0，infra=0）；recent parity NO_SAMPLE（34 候选均早于实例启动）；clip pending 0 / total 22827 / hard 0 / recoverable 396；files verified 22827/22827；pipeline 6 lenses 8673 frames stale none；binary matches release asset。
- 新自然事件（v0.36.72 部署后、v0.36.74 部署前）：24032/24033/24038（person，camera-1/lens-1，last_confirm 02:41:04Z/02:41:05Z/02:44:11Z）full、pre_state satisfied、pre_ok、anchor estimated/decode_output_clock、evidence index_only、clip/thumb ready、raw full；required=covered 16008/15468/15935ms。v0.36.74 部署后无新已结束 AI_TARGET 事件。

## 五、NOT_RUN / 未验证

- v0.36.74 部署后的自然已结束 AI_TARGET 事件验收（观察窗口内无样本）；
- 近期自然队列 Rust parity（34 候选均在当前实例启动前）；
- 新自然事件的帧级解码边界验证（当前 evidence=index_only）；
- 源 PTS 精确锚点映射（当前为 estimated/decode_output_clock）；
- Rust timeline 生产性能基准、帧级解码性能对比；
- 每镜头 30 条合格样本趋势（已结束样本 475/99/100，历史 pre_missing 114 不变）；
- 生产环境恶意 helper 攻击测试（仅 LAB 安全测试）。
