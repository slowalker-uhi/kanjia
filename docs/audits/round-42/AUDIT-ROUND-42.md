# Round 42 审计登记册（AUDIT-ROUND-42）

登记时间：2026-12-18（UTC）；基线：v0.36.53（`c725805`）→ 交付 v0.36.54（`f53f1a3`）。证据等级：`SOURCE_CONFIRMED`（源码确认）、`LAB_REPRODUCED`（隔离复现）、`CODE_FIXED`、`LAB_VERIFIED`（mock 或真实媒体）、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`NOT_RUN`、`OPEN`。

## 一、本轮新发现（KJ-R42-001..010）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据 | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R42-001 | 事件短片后录时长被单位错误截断为约 4 秒 | 外部源码复审（Round 41 交付物） | 生产 v0.36.53 / 源码 | 2026-12-18 08:02–08:17Z | 每个新短片 | 后录 10s → 锚点后约 10s | `clipcapture.go:109` `time.Duration(s.postUS)` 把微秒当纳秒，10s→10ms+4s 墙钟；生产 18315–18319 `actual_to`=锚点+4.1–4.3s，partial | 关键画面缺失/短片标 partial | P1 | SOURCE_CONFIRMED + PROD_VERIFIED（修复后） | 源码 `internal/runtime/clipcapture.go` `clipPostWait`；生产事件 18315–18319 vs 18320+ | 微秒与纳秒混用 | FIXED | `clipPostWait(postUS)=time.Duration(postUS)*time.Microsecond+clipSessionMaxWall`；媒体时间到达终点才收尾；墙钟只做源卡死兜底 | 后录 5/10/30s 按配置；生产新事件 `actual_to≈anchor+10s`（18320：+10.017s） |
| KJ-R42-002 | 锚点不在片内也标 partial/ready；登记与喂帧竞态 | 外部源码复审 | 源码 / LAB | 2026-12-18 | 每次登记 | ready 要求真实文件 + 可解码首帧 + 同镜头连续媒体覆盖锚点 + 请求窗口容差内 | `process()` 只比较请求/实际窗口，不校验锚点；`register()` 快照→DB→登记三步非原子，可能丢触发后帧 | 可能保存不含触发画面的“ready”短片 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED | `clipcapture.go` `register()/process()/clipContinuity`；单测 `TestClipContinuityAnchorCoverage`、`TestCutClipFromSegmentsRefusesAnchorOutsideSource` | 缺少锚点覆盖与连续性校验、登记非原子 | FIXED | 持锁完成快照+登记；锚点必须在实际帧范围内且连续（gap≤1.5s，PTS 回退拒绝）否则 no_anchor；partial 仅当包含触发点 | 锚点外片段不产生 ready/partial；LAB 与单测通过 |
| KJ-R42-003 | 历史补齐 ffmpeg 输出 `.part` 扩展名导致封装无法识别；候选/源校验不足 | 外部源码复审 | 源码 / LAB 真实 ffmpeg | 2026-12-18 | 每次补齐 | 真实 MP4，可全量解码，源分段闭合可读 | `cutClipFromSegments` 输出 `final+".partN"/".part"` 且无 `-f mp4`；`clipSourceSegments` 只看 stat>0 | 历史补齐可能全部失败或产出不可播文件 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED | `internal/runtime/clips_backfill.go`；`TestRealMediaClipBackfillCutFromSegment`（0.54s，ffmpeg 全量解码 ERR=0） | 依赖扩展名推断 muxer | FIXED | 显式 `-f mp4`、唯一 `final.g<gen>.p<i>.mp4`/`final.g<gen>.part.mp4`、`ftyp` 校验、源分段 lens/路径/存在性检查 | 真实 ffmpeg 生成可解码 MP4；无 `.part/.g` 残留；raw 与旧好短片哈希不变 |
| KJ-R42-004 | 补齐 dry-run 推进共享游标；候选只找空 `clip_path`，旧事件/缺失文件饿死 | 外部源码复审 | 源码 / LAB | 2026-12-18 | 每次 dry-run | 预览零副作用、可重复；确认只执行同一范围；候选含 failed/recoverable/missing | `BackfillClips` 在 dryRun 时更新 `backfillCursor`，且在检查 ctx 前前进 lastID；`EventsMissingClips` 排除非空路径与 stuck 状态 | 预览改变实际补齐范围/跳过事件；旧可恢复事件长期无法补齐 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED | `TestBackfillDryRunDoesNotAdvanceCursor`、`TestClipPlanPreviewRepeatableAndConsumed` | 游标与预览共享状态；候选查询过窄 | FIXED | `CreateClipPlan/RunClipPlan`（plan id、10 分钟 TTL、同查询重校验）；dry-run 不碰游标；`EventsClipCandidates` 含 failed/recoverable/missing 且公平游标 | 预览两次不改变 DB/游标/文件；确认同一 plan_id 执行；过期返回 409 |
| KJ-R42-005 | 多路径并发覆盖/代际错乱；失败清空好短片路径 | 外部源码复审 | 源码 / LAB | 2026-12-18 | 并发重试/补齐/删除/重启时 | 好短片不被旧任务或失败覆盖；失败可恢复；取消真正停止 | 无代际字段，`UpdateEventClipMeta/SetEventClipStatus` 无条件更新，固定 `.part` 文件名，失败写空路径 | 可能丢失已可播短片或留下错状态 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED | store `events_clip_test.go`；runtime `clip_reliability_test.go` | 缺少代际租约与 CAS | FIXED | 新增 `clip_task_gen`；`BumpEventClipGen/UpdateEventClipMetaGen/SetEventClipStatusGen` 条件更新；唯一临时文件 + 原子改名；失败只清自身临时文件；队列 8、每镜头会话 16、会话 48 MiB 上限 | 并发/失败/重启后好短片与路径保留；旧代际写入被拒 |
| KJ-R42-006 | 关闭短片开关/关闭录像/隐私限制后仍可能自动补剪 | 外部源码复审 | 源码 / LAB | 2026-12-18 | 开关或录像状态变化时 | 关闭后不再产生新的自动短片；已有短片可访问；禁用镜头不写 | 权限只在登记入口检查；旧 `cutPending` 在分段闭合时仍补剪；关闭录像不结算进行中会话 | 违反隐私/开关语义，继续写盘 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED | `recorder/clip.go` `ClipRingDisabled`；`runtime.go` `dropLens/dropAll`；`motion.go` 旧自动路径停用 | 状态检查分散、无统一失效路径 | FIXED | 开关关闭禁用短片环与自动登记；record-off/配置重载调用 `dropLens/dropAll` 阻断会话；`cutClip/cutPending` 自动路径停用 | 关闭后无新短片写入；进行中会话被结算为 blocked；已有短片保留 |
| KJ-R42-007 | 旧短片显示 0 B；无真实文件清点/可播性统计 | 外部复审 + 生产截图 | 生产 v0.36.53 | 2026-12-18 08:02Z | 每次打开设置页 | 显示已核实占用与未核实数量，不用数据库聚合冒充真实大小 | 设置显示“共 17585 段 · 0 B（其中 17585 段旧短片未记录大小）”；无文件级清点 | 用户无法判断短片真实占用与完整性 | P1 | SOURCE_CONFIRMED + PROD_VERIFIED | `internal/runtime/clipinventory.go`；`GET /api/maintenance/clips/inventory`；生产 AFTER `verified 17633 / known_bytes 16,404,069,482 / missing 0 / unknown 0 / unverified 17` | 仅数据库聚合，无文件校验 | FIXED | 只读有界清点（分页、60s 缓存、根目录/符号链接/普通文件校验、按规范路径去重）；设置显示“已核实短片占用 X（N 个；仍有 M 条未核实）”+ 数据库记录副行 | 生产清点与文件一致；设置不再显示 0 B 为总占用；截断时告警 |
| KJ-R42-008 | 事件页重复 DOM id `evClip`；partial 被实时更新忽略；待生成轮询关闭重开弹窗 | 外部复审 + 源码 | 源码 / LAB | 2026-12-18 | 打开事件详情/等待生成时 | 唯一 id；ready/partial 均触发更新；原地更新不丢上下文 | 筛选芯片与详情视频同 id；`acceptLive` 仅 ready；状态变化 `m.close()+openDetail()` | 自动化/选择器歧义、焦点丢失、弹窗重开 | P2 | SOURCE_CONFIRMED + LAB_VERIFIED | `events.js`（`evClipFilter`/`evClipVideo`/`attachVideo`/串行轮询/`acceptLive`）；LAB harness 69/69 | 历史遗留命名与状态集合不一致 | FIXED | 改名并更新选择器；`acceptLive` 接受 ready/partial；串行轮询原地更新 `.ev-media`；关闭清除轮询 | 无重复 id；partial 状态触发更新；轮询不重开弹窗 |
| KJ-R42-009 | 无法区分“没有事件”与“分析/录像/短片管线停滞” | 外部复审 | 源码 / 生产 | 2026-12-18 08:17–08:53Z | 每次巡检 | 能判断采集→分析→事件→短片各阶段是否在前进 | 无帧/分析/短片计数，只能看日志与最新事件时间 | 可能把停滞误判为“自然无事件” | P1 | SOURCE_CONFIRMED + PROD_VERIFIED | `internal/runtime/pipeline_stats.go`；`/api/system/info` pipeline；生产 6 镜头 frames 86,784–97,563，3 路录像镜头 events/clips 前进；guard `pipeline heartbeat` PASS | 缺少可观测性 | FIXED | 每镜头 pipeline 计数（frames/motion_runs/ai_runs/events/clips + 最近时间戳）；guard 检查心跳（>30s 告警） | 生产 6 镜头心跳新鲜；停滞时可被 guard 标出 |
| KJ-R42-010 | 历史补齐一键写盘不可预期；320px 详情危险按钮；报告用词 | 外部复审 | 源码 / UI | 2026-12-18 | 每次点击补齐 | 先预览范围/影响，再确认同一范围；移动端操作安全 | `开始补齐` 直接执行；无计划概念 | 误触触发大批历史写盘 | P2 | SOURCE_CONFIRMED + LAB_VERIFIED | `settings.js` 补齐卡（#clPlan、#clGo 初始禁用、`plan_id`）；LAB harness | 交互缺少两步确认 | FIXED | 预览生成 plan_id 并展示范围；确认仅发送 plan_id；过期 409 重置；报告更正见下 | 未预览时确认按钮不可用；确认只执行已预览范围 |

## 二、本轮只读巡检（生产）

- **观察窗口**：2026-12-18T08:02:09Z（BEFORE，v0.36.53）、08:17:21Z（部署完成）、08:26:17Z 与 08:53Z（AFTER，v0.36.54，uptime 2170s）；只读 HTTP 探针 + SSH 只读 SQLite（`mode=ro`）。
- **容器**：`kanjia:v0.36.54` healthy，restarts=0；镜像内二进制 sha256 `b5ff7a3f…` 与 Release manifest 一致。
- **配置**：`record_mode=ai_targets`、segment_sec 300、retain 10/30、AI 类别 person/vehicle/pet、pre 5s/post 10s、fallback true、ai_fps 2、`event_clip_enabled=true`（5/10）均与部署前一致。
- **录像**：3 路录像镜头 PASS_IDLE（预缓冲 11.4/13.7/10.2s），另 3 路 `detect_off`；storage bytes 48.0 GB 级别、24h 约 3.1 GB（183 段）；磁盘剩余 850G（9% 已用）。
- **短片**：AFTER `clips.total 17633`、`bytes 32,359,585`（数据库口径）、`count_24h 30`、`pending 0`、`failed 0`、`unavailable 17`、`legacy 17585`；`clip_inventory` verified 17633、known_bytes 16,404,069,482、missing 0、unknown 0、unverified 17。
- **日志**：无新 ERROR；既有 decode concealment WARN（count=1）与过期 token 401 WARN。
- **部署后事件**：18320–18339 期间自然事件（motion/person/pet）全部 `clip_source=live_ring`、状态 ready；18320/18322–18324/18326–18330/18337–18339 为 motion 且 `raw_status=none`（独立短片，未产生原始录像分段）。
- **BEFORE 对照**：v0.36.53 上 18315–18319 的短片为 partial、`actual_to` 只到锚点后 4.1–4.3 s（KJ-R42-001 的生产证据）；BEFORE 设置页仍显示 0 B（KJ-R42-007）。

## 三、证据更正（Round 41 遗留）

- **旧短片 0 B**：R41 报告声称 v0.36.53 不再显示 0 B；实际设置页仍显示“共 17585 段 · 0 B（其中 17585 段旧短片未记录大小）”。v0.36.54 以真实清点替代（见 KJ-R42-007）。
- **生产自然正例**：R41 标记 NOT_RUN 的“ai_targets 下仅移动事件自动生成独立短片”在 v0.36.54 已由生产自然事件证实（18320 等）。
- **dry-run 游标副作用**：R41 `BackfillClips` dry-run 推进共享游标；v0.36.54 修复（KJ-R42-004）。
- **候选口径**：R41 仅以 `clip_path` 为空为候选；v0.36.54 扩展为 failed/recoverable/missing 并核对真实文件。
- **HTTP 200 不等于可播**：R41 以 HTTP 200/ffprobe 轨道存在为据；v0.36.54 对生产短片做完整解码（视频 331 帧 + 音频 15.28 s，ERR=0）与真实浏览器首帧/进度验证。

## 四、历史登记（沿用原 ID）

| ID | 标题 | 首次登记 | 当前状态 |
|---|---|---|---|
| KJ-R41-001 | 仅移动事件在 ai_targets 下没有原始录像分段，短片永不生成 | Round 41 | FIXED（v0.36.52；v0.36.54 生产正例已观察） |
| KJ-R41-002 | 短片生命周期/可播性无状态 | Round 41 | FIXED（v0.36.52；v0.36.54 加锚点/连续性校验与真实清点） |
| KJ-R41-003 | 历史补齐不公平/dry-run 假计数 | Round 41 | FIXED（v0.36.52；v0.36.54 计划预览与游标修复） |
| KJ-R41-004 | 事件卡片把原始录像与短片混成一句 | Round 41 | FIXED（v0.36.52） |
| KJ-R41-005 | 旧短片大小显示 0 B | Round 41 | FIXED（v0.36.54 真实清点） |
| KJ-R41-006 | 重复 DOM id `evClip` | Round 41 | FIXED（v0.36.54：`evClipFilter`/`evClipVideo`） |
| KJ-R41-007 | 部署守卫缺少短片队列/失败检查 | Round 41 | FIXED（v0.36.53；v0.36.54 增加短片文件与 pipeline 检查） |
| KJ-R40-001..013 | Round 40 登记项 | Round 40 | 保持原状态，本轮无新增回归 |
| KJ-UI-R33-006 | 概览设备/镜头计数口径 | Round 33 | OPEN（非本轮范围） |

## 五、未完成 / 未运行（如实记录）

- **生产历史批量补齐写入**：**NOT_RUN**（未获写入批准）；只读盘点与预览能力已交付并在生产验证；隔离真实媒体补齐通过。
- **真实浏览器 HEVC→H.264 兼容回退**：生产未用真实自然事件触发（18320 在 Chrome 直接解 HEVC 成功）；LAB mock harness 覆盖兼容回退路径；生产兼容接口 HTTP 200 已验证。
- **旧 v0.36.53 产生的 28 条 partial 短片**（18315–18319 等，含单位 bug 截断的尾部）：保留原样，不覆盖/不删除；若需补齐可经用户重试或后续历史补齐。
- **旧 17585 条 legacy 短片**：无数据库大小记录，现由文件清点给出真实占用（verified/known_bytes）；未回写旧元数据。
- **单次生产浏览器首帧采样**：每个视口一次（641/652/415 ms），非 P95；LAB 真实媒体与 mock harness 为补充。
- **所有本轮发现的新问题均已 FIXED 并 RELEASED/DEPLOYED**；无 OPEN 的新登记项。
