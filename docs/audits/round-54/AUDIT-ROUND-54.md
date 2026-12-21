# Round 54 审计登记册（AUDIT-ROUND-54）

登记时间：2026-12-21（UTC+8）；基线：v0.36.68（`9863e62`，生产 BEFORE）→ 交付 **v0.36.69**（`0a670e4`）与 **v0.36.70**（`53a3042`，生产 AFTER）。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`DEFERRED`、`NOT_RUN`。

## 一、本轮新条目与旧条目更新（KJ-R53-006、KJ-R54-001 … KJ-R54-006）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R53-006 | AI_TARGET 录像窗口在确认延迟下丢失前录（真实缺录，非 guard 误报） | R53 部署后 guard recent-target 检查 + R54 生产只读扫描 | 生产（3 个目标录制镜头） | 2026-12-21 08:18Z–19:00Z | 637 条已结束目标窗口中 114 条 pre_missing（p95 5000ms，max 5000ms） | 用户配置的 pre 秒（默认 5s）应从首次有效发现之前开始保留，post 到末次确认之后 | v0.36.68：`targetFirstSeen` 两次扣减追踪延迟（再叠加采样周期与 1s 余量），且预录环形缓冲只保留 pre+5s 确认宽限（`trimHold`），长确认延迟时前段 GOP 被淘汰 | 事件前录缺失（如 6.6s、10.0s、22.8s 窗口缺口），用户回看事件开头缺画面 | P1 | PROD_CONFIRMED（旧版本 114 条）+ CODE_FIXED + RELEASED + DEPLOYED + LAB_VERIFIED（回归测试）；新自然事件 PROD 复验 NOT_RUN | 修复前 audit-before.json：637 条，full 506 / partial 131，pre_missing_any 114；修复后 audit-after.json 为同一批 637 条（部署后无新已结束目标事件）；LAB 回归 `TestAITargetsLongConfirmDelayKeepsPreRoll`（确认延迟 12s，firstSeen=base+5s，`lastPreMS ≥ 5000`） | `targetFirstSeen` 重复扣减 + `aiConfirmGrace` 固定 5s 未覆盖真实确认延迟（含 static supplement 复核） | OPEN（代码修复已上线，生产新事件待自然出现后复验） | `0a670e4`：单次扣减 + `aiConfirmLagMaxMS` 上限；`Options.AITargetConfirm` 扩展预录保留（supplement+1s+2 帧周期，上限 5 分钟）；详情/列表/guard 统一 `covcontract` | 部署后新的自然 AI_TARGET 事件 pre 段可播且 guard PASS；若仍缺口，按 `aiConfirmLagMaxMS`/容量重新定位 |
| KJ-R54-001 | `targetFirstSeen` 双重扣减追踪延迟 + 采样周期/安全余量叠加 | 源码 `internal/runtime/ai.go` + 旧测试期望 4500ms | 源码 / LAB | 2026-12-21 | 每次目标事件 | first_seen 只表示真实首次观测（单次扣减，受最大确认延迟约束） | 先 `us-(now-earliest)`，再 `marginUS += (now-earliest)` 并再次 `us -= marginUS`，外加 `1000/fps + 1s` | 事件 first_seen 偏早 4.5s+，预录要求超出缓冲保留 | P1 | SOURCE_CONFIRMED + CODE_FIXED + LAB_VERIFIED + RELEASED + DEPLOYED | 源码 `ai.go:1258-1305`；新单测 `TestTargetFirstSeenMapsTrackLag`（at-1500 / at / at / at）与 `record_policy_test.go` | 历史实现把“扣一次+余量再扣”写成双重扣减 | FIXED（`0a670e4`，v0.36.69） | 单次扣减，`lag <= aiConfirmLagMaxMS()` 才扣；无采样/余量叠加 | 旧测试更新并通过；事件 first_seen 与确认间隔符合配置与帧率 |
| KJ-R54-002 | 覆盖契约三处实现不一致（Go event_coverage / Python guard / 前端），开放写者掩盖缺口、全局查询错误扩散、LIMIT 50 | 源码 `event_coverage.go`、`deploy_guard.py`、`events.js` + 任务书 | 源码 / LAB / 生产只读 | 2026-12-21 | 每次覆盖计算 | 半开区间并集、缺口分类、pending tail 只用于尾部；per-lens 查询错误隔离；已结束窗口先判缺口 | v0.36.68：`gapPending` 任一 gap 末端>open start 即 pending（跨 open start 的缺口被隐藏）；单一 queryErr 使全镜头 unknown；`recent_targets LIMIT 50` 全局；前端只有粗略「部分覆盖」 | guard 误判/漏判、用户看不懂缺口原因 | P1 | SOURCE_CONFIRMED + CODE_FIXED + LAB_VERIFIED + RELEASED + DEPLOYED | 新包 `internal/covcontract` + 共享 golden `testdata/coverage/cases.tsv`（15 例）；Python 41 测试；Rust `timeline.rs` 共享 golden；UI harness 109/109（214/215） | 三处各自实现且规则不一致 | FIXED（`0a670e4`，v0.36.69） | 统一 `covcontract`/`coverage_compute`/`timeline.rs`；pending 仅当 open fresh、gap 到 requiredTo、gap.from ≥ openStart 且 ≤ openLastVideo+1500ms；per-lens 错误隔离；详情块展示首次有效发现/确认/前录/缺口原因 | 共享 golden 三语言一致；open writer 不掩盖前缀缺口；pending-only 窗口 WARN；详情显示具体缺口秒数与原因 |
| KJ-R54-003 | `media_core_bin` 可经设置 API 改为任意可执行文件并触发执行 | 任务书安全审计 + 源码 `handlers_settings.go`/`thumbverify.go` | 源码 / LAB | 2026-12-21 | 每次 PUT /api/settings 或 Stats | helper 路径只能由部署方配置，Web 用户不可改；go 模式不执行 helper | v0.36.68：`PUT /api/settings {"media_core_bin":"/tmp/x"}` 可改配置；`Validate` 只校验 engine；`NewVerifier` 只 `filepath.Clean`；`runRust`/`helperVersionString` 直接执行；go 模式 `Stats()` 也会执行 helper `version` | 普通 Web 账号可让服务执行任意程序 | P1 | SOURCE_CONFIRMED + CODE_FIXED + LAB_VERIFIED + RELEASED + DEPLOYED | `security_test.go`：`TestTrustedHelperPathRejectsUntrusted`、`TestGoModeStatsDoesNotExecuteHelper` | 设置接口把可执行路径当普通配置；未做可信路径校验 | FIXED（`0a670e4`，v0.36.69） | API 拒绝修改 `media_core_bin`（400 `read_only_setting`，空值或等于当前值放行）；配置校验绝对路径；`trustedHelperPath`（IsAbs/Clean/EvalSymlinks/regular/非全局可写）；go 模式不执行 helper；计数拆分 | 单测通过；`PUT` 改路径返回 400；go 模式 marker 文件不被创建 |
| KJ-R54-004 | `probeFrames`/`CheckFileFull` 非有界读取 | 任务书 + 源码 `thumbframe.go`/`thumbverify.go` | 源码 | 2026-12-21 | 每次回填/校验 | 读 stdout 与 JPEG 有硬上限 | `cmd.Output()` 读完再检查 512KiB；`os.ReadFile` 无上限 | 异常大输出/文件导致内存压力 | P2 | SOURCE_CONFIRMED + CODE_FIXED + RELEASED + DEPLOYED | `capBuffer{limit:512<<10}` + `io.LimitReader(MaxJPEGBytes+1)`；Go gate 通过 | 先读后判而非边读边限 | FIXED（`0a670e4`，v0.36.69） | 有界写入器 + LimitReader；stderr `io.Discard` | 超过上限返回 too_large，不再无界分配 |
| KJ-R54-005 | 定时 integration 失败：page smoke `#/playback` anchor 过期 | GitHub run 50722857426 / 50811413485 | CI（integration） | 2026-12-21T03:41:07Z | 每次定时运行 | 回放页有可用 anchor | page_smoke.py 仍用 `#view .pb-side, #view .timeline, #view .empty`，R50 起回放改为统一工作区（`#wsBar/#wsGridCard`）→ anchor=false，layout sweep skipped | 定时验收长期红 | P2 | PROD_CONFIRMED（CI 日志）+ CODE_FIXED + RELEASED | runs/r54_int_fail.log：fatal `{route:"#/playback", anchor:false}`；修复后 integration run 50811413485 success | 测试选择器未随 R50 UI 重构更新 | FIXED（`0a670e4`，v0.36.69） | anchor 扩展为 `#view #wsBar, #view #wsGridCard, #view .pb-side, #view .timeline, #view .empty` | integration 重新运行成功 |
| KJ-R54-006 | v0.36.69 列表页覆盖范围被最后一条事件窗口覆盖（620/637 条列表 raw none） | v0.36.69 部署后 audit-after 只读扫描 vs 详情 API | 生产只读 | 2026-12-21 13:37Z–13:57Z | 620/637 条列表行 | 列表与详情对同一事件给出一致覆盖状态 | `annotateEventMedia` 中 `ranges[e.LensID] = lensRange{from, to}` 用当前事件窗口覆盖了已合并的镜头范围（最后一个事件赢），详情单事件不受影响 | 事件列表显示「无可用录像」而详情正常 | P1 | PROD_CONFIRMED + CODE_FIXED + LAB_VERIFIED + RELEASED + DEPLOYED | audit-after（v0.36.69）列表 raw none 620；v0.36.70 同批 637 条 full 506 / partial 131；回归测试 `TestEventListCoverageRangeUnionsAllEvents` | 循环内把合并范围变量覆盖为当前事件范围 | FIXED（`53a3042`，v0.36.70） | `ranges[e.LensID] = r`；新增回归测试（两段相隔 120s、两事件各命中） | 列表/详情一致；回归测试通过 |

## 二、上一轮结论修正（Round 53）

- KJ-R53-006 由 R53 的「预录窗口与录制器策略不一致」进一步确认为**真实前录丢失**：修复前 637 条已结束目标窗口中 114 条 `pre_missing`（p95 5000ms），根因是 `targetFirstSeen` 双重扣减与环形缓冲只保留固定 5s 确认宽限；v0.36.69 已修复并 LAB 回归，生产新自然事件待复验（仍 OPEN）。
- R53 的 `coverageBlock` 仅显示 required/actual/missing/first seen/last confirm；R54 重写为「本次录像范围」并增加缺口原因与写入尾并列显示，不改变 R53 快照/短片语义。
- R53 的 Rust helper 仅用于 JPEG 校验（`verify-jpeg`），R54 新增 `coverage-batch` 纯时间窗口诊断子命令（`coverage_protocol=1`）；R53 的 helper 路径可由 API 修改问题（KJ-R54-003）已修复。

## 三、历史条目状态表（跨轮携带，沿用 R53）

## 三、历史条目状态表（跨轮携带）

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

- 开工（v0.36.68 `9863e62`）：settings `record_mode=ai_targets`、`ai_fps=2`、`ai_event_gap_sec=20`、`ai_target_pre_sec=5`、`ai_target_post_sec=10`、`ai_target_classes=person/vehicle/pet`、`thumb_verify_engine=rust`、`supplement_sec=0`；637 条已结束 AI_TARGET 窗口（full 506 / partial 131，pre_missing_any 114，pre_missing p95 5000ms，confirm lag p50 2932 / p95 30534ms，raw full 629 / partial 8）。
- 部署后（v0.36.69 `0a670e4`）：guard post 0 failures；audit-after 发现列表覆盖 bug（KJ-R54-006）；无新已结束目标事件。
- 部署后（v0.36.70 `53a3042`）：guard post 0 failures（clip queue pending=0 total=22321，hard=0 recoverable=395 WARN，storage 24h 1762.5 MB / total 9766.6 MB，files verified 22321/22321，pipeline 6 lenses 13530 frames stale none，无新 ERROR）；audit-after 与 before 同批 637 条（full 506 / partial 131，pre_missing_any 114）；最新 person 19:00 本地、pet 17:57、vehicle 17:33 均早于部署 → 新自然 AI_TARGET 录像验收 NOT_RUN；Rust coverage parity NO_SAMPLE（未在 prod 实际调用 coverage-batch）。

## 五、NOT_RUN / 未验证

- 部署后自然 AI_TARGET 事件的真实前录/收尾录像验收（无新事件）。
- Rust timeline `coverage-batch` 在 prod 的真实调用与 parity（NO_SAMPLE，仅 LAB/单测覆盖）。
- 生产故障注入、压力测试、Safari/Firefox 验证。
