# Round 57 审计登记册（AUDIT-ROUND-57）

登记时间：2026-12-22（UTC+8）；基线 **v0.36.74**（`599db86`，生产 BEFORE）→ 交付 **v0.36.75**（`2b4defe`）→ **v0.36.76**（`c91fc31`，生产 AFTER）；工具提交 `83eaaf9`。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`DEFERRED`、`NOT_RUN`。

## 一、本轮新条目与旧条目更新

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R53-006 | AI_TARGET 预录在确认延迟下丢失（pre-roll） | R53 guard + R54–R57 只读扫描 | 生产（3 个目标录制镜头） | 2026-12-21 至 12-22 | v0.36.74 已结束 674 条 pre_missing_any 114；v0.36.76 647 条 pre_missing_any 106（同一历史队列，扫描窗口位移） | 用户 pre 秒从首次有效发现前保留，post 到末次确认后 | v0.36.75/.76 新自然事件 full + pre_state satisfied，但 anchor estimated、evidence index_only；历史 106 条不变；v0.36.76 部署后新已结束事件 1 条（24509，full satisfied） | 历史缺口仍存在；新事件需继续观察 | P1 | OPEN（PROD_CONFIRMED 历史 + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED media-check；自然新事件仅索引级） | audit-before/after；probe-after（23386 partial passed 4/4、24446 full passed 6/6，Rust shadow matched）；guard historical parity PASS 15 窗口 | 历史 wall-clock 反推 + 固定 5s 确认宽限 + 重复扣减（R54-001 已修）；R55-002 改为媒体锚点（解码输出时钟，非源 PTS） | OPEN | 保持只读观察；新缺口按 aiConfirmLagMaxMS/容量/锚点质量重新定位；帧级解码边界验证留待下一轮 | 新自然已结束目标事件 pre 段真实可播且 guard PASS |
| KJ-R57-001 | 事件详情无法确认原始录像是否真能解码，缺少受控抽查与可靠跳转 | R57 任务（R56 审查） | 生产只读 / LAB | 2026-12-22 | 每事件 | 一次点击按受控预算抽查原始录像 pre/事件/post 采样点，展示状态/样本/原因，可跳到已核实点；详情打开不自动跑 FFmpeg | v0.36.75 新增 `POST /api/events/{id}/media-check`（全局 1 并发、30s 冷却、5m TTL、≤6 点/≤3 段、20s 预算、固定 ffmpeg 参数、文件身份校验、Rust shadow 对比）；详情「核验原始录像」按钮与「查看此点」；状态 未核验/核验中/抽查通过/部分核验/发现异常/无法核验/已失效 | — | P1 | FIXED + DEPLOYED + PROD_VERIFIED（索引级采样解码） | probe-after.json：23386 passed plan 4 decoded 4；24446 passed plan 6 decoded 6；shadow matched；UI harness 122/122 | 新功能（原仅有索引可读性检查） | FIXED（v0.36.75，v0.36.76 采样点跳转） | 整窗连续帧验证 NOT_RUN | 生产真实事件核验通过并可跳转 |
| KJ-R57-002 | 前录跳转/覆盖区展示在缺失、待写入、未知、原始无录像时误导；刷新重建详情 | R57 任务（R56 UI 审查） | 源码 / LAB / 生产只读 | 2026-12-22 | 每次详情刷新 | 前录跳转基于已保存可用区间与 required 的真实交集；coverageBlock 覆盖 none/unknown/零前录矩阵；raw/jump 原地更新 | v0.36.75 preJumpInfo 使用 pre_saved_* ∩ [req_from, first_seen) 并回退 available_spans；estimated 标注「按推算时间」；partial 标注「从已保存的部分开始」；coverageBlock 重写；raw 行/jump 按钮原地 patch | — | P1 | FIXED + LAB_VERIFIED + DEPLOYED | UI harness 122/122；prod flow-after 33/33；screenshots BEFORE 32 / AFTER 33 overflow 0 | 旧 preStartOf 用 first_available 与 start_ms 比较，raw_status=none 返回 0；paint 才创建 raw/jump 行 | FIXED（v0.36.75） | 生产自然 mixed pending 未出现 | 缺失/待写入/未知/零前录下不显示错误前录跳转 |
| KJ-R57-003 | Go API 与诊断/guard 的 canonical 输入来源不一致（guard SQL 不含可读文件检查） | R57 任务（R56 审查） | 生产只读 / LAB | 2026-12-22 | 每次 parity | 同一份 canonical 输入（文件可读性、半开窗口、锚点、pre/post、同镜头、新鲜度、查询错误）供 API 与诊断使用 | v0.36.75 新增 `internal/covinput`（Eligibility/segments_*、PolicyWindow、PathWithinRoots、ReadableFile、Build、Fingerprint）与 `GET /api/events/{id}/coverage-input`（返回 canonical input/result/eligibility/coverage，不含路径）；guard parity 改为从该 API 取同一份输入 | — | P1 | FIXED + DEPLOYED + PROD_VERIFIED | guard post historical PASS 15 窗口 matched_impl_batches=17（Go API/CLI + Rust vs Python，diverged=0 infra=0）；coverage_input_test | guard 旧 SQL 只读 start/end/closed/error | FIXED（v0.36.75） | 无 | API 与三端计算使用同一 canonical 输入 |
| KJ-R57-004 | 三端协议校验不严（bool/float 相等、envelope 多余键、重复键、输出上限） | R57 任务（R56 审查） | 源码 / CI / 生产只读 | 2026-12-22 | 每次 parity | 严格 envelope 键、递归精确类型、重复/非法 ID 拒绝、输入域校验、硬限制、真实 CLI 在 CI 对比 | v0.36.75：Go/Rust/Python 严格输入与结果校验（deny_unknown_fields、重复键检测、类型精确、输出上限）；`scripts/coverage_cli_parity.py`（127 窗口 + 30 非法 envelope 被两端拒绝）；CI 新增 coverage-parity job；`_coverage_run` 改 pipefail+timeout 30+严格单 JSON | — | P1 | FIXED + DEPLOYED + PROD_VERIFIED | coverage CLI parity OK: 3 batches, 127 windows, 30 invalid cases rejected；guard 历史队列 PASS | Python `==` 把 bool/int/float 视为相等；envelope 无严格键集 | FIXED（v0.36.75） | 无 | 三语言严格一致且非法输入被拒绝 |
| KJ-R57-005 | 短片占用统计共享路径漏累计；guard inventory 只看 truncated | R56 报告对齐审查 | 源码 / 生产只读 | 2026-12-22 | 每轮 guard | 共享引用仍计入 Verified/Missing/Unknown（KnownBytes 按文件去重）；guard 对 missing/unknown/truncated 给出警示 | v0.36.75 clipinventory.go 改为 seen 保存文件状态，重复引用继续累计；guard clip_verdicts bad = truncated 或 missing>0 或 unknown>0 | — | P2 | FIXED + DEPLOYED + PROD_VERIFIED | clipinventory_test（共享文件 2 引用 → RefCount 3、Verified 2、Missing 1、KnownBytes 100）；guard post files 23288/23288 missing 0 unknown 0 | 旧代码 duplicate 后 continue 跳过累计 | FIXED（v0.36.75） | 无 | 引用与文件计数自洽 |
| KJ-R57-006 | guard 读取 eligibility 键名不一致 + Guard RC 后缀粘连 Rust JSON | R57 部署后 guard 实测 | 生产只读 | 2026-12-22 | 每次 parity | guard 正确读取 API eligibility 并解析 helper 输出 | 首次 post：键名 readable/not_closed/has_error 与 API segments_* 不符 → recent NO_SAMPLE；修复后 Rust JSON 后粘 `RC=0` 解析失败 → infra=2；修复后 historical PASS 15 窗口 | — | P2 | FIXED + DEPLOYED + PROD_VERIFIED（工具 83eaaf9） | guard-post.log；CoverageEligibilityKeys / GuardRCSuffix 测试；Python 59 tests OK | guard 自写解析逻辑与 API 键名漂移；Guard.sh 追加 `; echo RC=$?` | FIXED（工具 83eaaf9） | 无 | guard 历史队列 PASS 且不再粘连 |

## 二、上一轮结论修正（Round 56）

- KJ-R56-003 在 R56 只做到“严格字段对比 + protocol v2”，严格类型/envelope/重复键/硬限制并未完全修好；本轮由 KJ-R57-004 补齐并在 CI 用真实 Go/Rust CLI 对照（127 窗口 + 30 非法输入）。
- KJ-R56-004 的单控制器/原地刷新在 R56 已修，但前录跳转 preStartOf 仍用 first_available 与 start_ms 比较、raw_status=none 返回 0、coverageBlock 排除 none；本轮由 KJ-R57-002 修正。
- KJ-R56-005 的“报告数字对齐”只修到口径说明；短片占用共享路径漏累计、guard inventory 只看 truncated 由本轮 KJ-R57-005 修复。
- R56 的 FIXED 范围按上述更正，历史 ID 保持不变。

## 三、历史条目状态表

## 三、历史条目状态表（跨轮携带，沿用 R56）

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

- 开工（v0.36.74，2026-12-22T03:23:26Z）：扫描 5998，已结束 AI_TARGET 674（full 543 / partial 131），pre_missing_any 114（16.9%），pre_missing p50 0 / p95 5000 / max 5000，confirm lag p50 2852 / p95 29596 / max 1205516ms；raw full 666 / partial 8；pre_states satisfied 560 / missing 114；anchor estimated 3；evidence index_only 674；by lens camera-1/lens-1 475（416/59，pre 45）、camera-2/lens-1 99（66/33，pre 32）、camera-2/lens-2 100（61/39，pre 37）。
- 部署后（v0.36.76，2026-12-22T10:03:57Z）：扫描 5998，已结束 647（full 525 / partial 122），pre_missing_any 106（16.4%，历史队列位移），p50 0 / p95 5000 / max 5000，confirm lag p50 2732 / p95 30514 / max 1205516ms；raw full 639 / partial 8；pre_states satisfied 541 / missing 106；anchor estimated 66；evidence index_only 647；by lens camera-1/lens-1 433（381/52，pre 38）、camera-2/lens-1 118（85/33，pre 32）、camera-2/lens-2 96（59/37，pre 36）。
- 部署链：v0.36.75 image `241b9a5f…`（09:25:28Z 启动，restarts 0）→ v0.36.76 image `07b5d4f0…`（10:00:07Z 启动，restarts 0）；guard pre 0 failures（backup `kanjia-20261222-175907.db`）。
- guard post v0.36.76：0 failures；historical parity PASS（15 窗口，Go API/CLI + Rust helper vs Python，matched_impl_batches=17，diverged=0，infra=0）；recent parity NO_SAMPLE（15 候选均早于实例启动）；clip queue pending 2 / total 23288 / hard 0 / recoverable 415；files verified 23288/23288 missing 0 unknown 0；pipeline 6 lenses 20166 frames stale none；binary matches release asset（`f72b370c…`）。
- 新自然事件（v0.36.76 部署后）：24509（person，camera-1/lens-1，last_confirm 10:01:58Z）full、pre_state satisfied、pre_missing 0、anchor estimated/decode_output_clock、evidence index_only。
- 生产原始录像抽查（只读解码）：23386（partial，历史）→ 200 passed，plan 4 / decoded 4 / failed 0 / unknown 0，Rust shadow matched；24446（full）→ 200 passed，plan 6 / decoded 6 / failed 0 / unknown 0，Rust shadow matched。
- UI 实际流：BEFORE 32 张（v0.36.74）、AFTER 33 张（v0.36.76），overflow 0；flow-after media_check 显示「抽查通过 plan 6 decoded 6 failed 0 unknown 0 Rust 影子 一致」与「查看此点」。

## 五、NOT_RUN / 未验证

- 每镜头 30 条合格样本趋势（已结束 647，历史 pre_missing 106 不变）；
- 源 PTS 精确锚点映射（当前为 estimated/decode_output_clock）；
- 新自然事件的帧级解码边界验证（evidence 仍为 index_only）；
- 近期自然队列的 Rust media-verify shadow（recent parity NO_SAMPLE：候选均早于实例启动）；
- Rust 生产性能基准 / 帧级解码性能对比；
- 200% 缩放 / axe 自动化无障碍检查；
- 生产自然 mixed pending 状态与轮询转换（仅 LAB）。
