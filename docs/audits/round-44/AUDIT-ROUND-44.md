# Round 44 统一登记册（AUDIT-ROUND-44）

**环境**：生产主机（脱敏 HOST，5 相机/6 镜头/3 录像镜头）、本机 LAB（medialab，6 合成镜头）
**观察窗口**：2026-12-18T13:27:59Z（部署前）— 2026-12-18T13:33:42Z（部署后）；LAB 21:16:28+08 / 21:42:34+08
**生产版本**：v0.36.55（942fb9d）→ v0.36.56（dd02409，生产镜像 sha256:d7e96fb8a685…）

## 本轮发现与修复

| ID | 标题 | 发现来源 | 环境 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复/建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-UI-R19-002 | 实时墙 H.264 直播受 HTTP/1.1 同源 6 连接预算限制（`MEDIA_BUDGET=4`），第 5/6 路永远「等待资源」 | 用户报告（m17483）+ 源码 + 生产日志 + LAB 复现 | 生产 + LAB | 必现（选 6 路时） | 实时页选中的 6 路都能直播 | 3 路本地占 3 个名额，3 路异地（auto/云源）只有 1 路拿到第 4 个名额，另 2 路 tile 显示「等待资源」 | 用户无法在实时墙同时看 3 台异地相机（米家 App 内正常） | P1 | 生产确认 + LAB 复现 + 源码确认 | 部署前 `live: session start` 每次 4 条（3 本地 + 1 异地 480p low_band=true），2 台异地从未起会话；`live.js:37` `MEDIA_BUDGET=4`、`syncStreams()` `cand.slice(0, MEDIA_BUDGET)`；LAB v0.36.55 `wall-accept-before-lab.json` playing=4、2 路 0×0「等待资源」 | 同源连接预算与「每路一条 HTTP 流」冲突；Round 29 的 WS 多路复用原型被 `stream.live_ws`（默认 false）门住未接入实时页 | FIXED（v0.36.56）→ DEPLOYED → PROD_VERIFIED | H.264 实时墙改走单条 `/api/live/ws` WS（`MuxHub`/`MuxPlayer`，最多 16 路），HEVC/无 MSE 保留 HTTP 4 路；移除 `stream.live_ws` 门与静态门；`dropSub` 按指针身份避免重订阅误杀；新增 5 个 WS 协议测试 | 生产 6/6 路直播、`ws_connections=1`、`http_live_requests=0`；LAB 6/6；守卫 post 0 FAIL |
| KJ-R44-001 | 异地低带宽镜头经 WS/MSE 起播首秒短暂显示「缓冲中」 | 生产实时墙采样（13:33:42Z） | 生产 | 1/6 路（首次采样） | 6 路都稳定显示「直播」 | 1 路 864×480 `readyState=2`、帧数 90 且在增长，徽标「缓冲中」；下一次 LAB 采样 6 路全部「直播」 | 无（画面已在推进，仅徽标滞后） | P3 | 生产确认（现象） | `live-wall-round-44.json` prod_wall tiles：`[864,480,2,90,"缓冲中"]`；LAB `ws-check.json` 6 路 ready 4 frames 120–142 直播 | `paintBadge` 在 `readyState<3` 时显示「缓冲中」，起播阶段正常滞后 | OBSERVING | 不改判定阈值（避免假「直播」）；观察是否稳定在 2s 内转直播 | 后续采样该路徽标在 2s 内变「直播」，帧数持续增长 |

## 只读巡检结论（本轮部署前后）

- 部署前探针（13:27:59Z，v0.36.55）：5 相机 6 镜头配置与负责人设定一致（`ai_targets`、segment 300s、retain 10/30、ai_fps 2、event_clip_enabled true/5/10、live_height 720、live_codec h264）；6 个镜头管道心跳全部新鲜（recording-lens-2/3 frames 381805/381801、motion_runs 14285、ai_runs 5460、events/clips 123）；hub live 会话 5 台相机全部 running、帧计数新鲜。
- 部署后守卫 post（27 PASS / 0 FAIL）：版本 v0.36.56、二进制与发布资产一致、3 个 AI 镜头 PASS_IDLE 预缓冲 12.8–14.8s、短片队列 pending=0 total=18206、短片文件 18206/18206 verified（known 16834.2 MB、unverified 17、missing 0、unknown 0）、6 镜头管道 frames=7957、无新增 ERROR。
- 部署后探针（13:32:40Z）：告警 0 条；负责人配置未变（仅 `stream.live_ws: false` 字段在配置文件中遗留，已被忽略且不再有该字段）。
- 部署前历史日志：`live: session start` 均为 4 条/次（与 KJ-UI-R19-002 吻合），无 ERROR。

## R41/R42 更正

- R41 报告“设置页不再显示 0 B”与截图不符：v0.36.53 设置页仍显示“共 17585 段 · 0 B（其中 17585 段旧短片未记录大小）”。已在 R42 以真实文件盘点（inventory）替换为“已核实短片占用 …；仍有 M 条未核实”的下界表述。
- R42 报告：`event_clip_enabled` 等配置与负责人设定一致；R42 的 prod 自然正例（motion、raw none、clip ready）本轮巡检仍在正常累积（post 时 total=18206）。

## 历史条目状态表（跨轮携带）

> 第 42 轮与第 43 轮的完整审计结果已作为**附录 A / 附录 B** 并入本登记册（自 git 历史 `7f421db`、`d65c7e7` 原样恢复）；下表为跨轮状态摘要，附录为完整证据与验收标准。

| ID | 标题 | 状态 | 最近轮次 |
|---|---|---|---|
| KJ-R41-001 | motion-only 事件不生成短片 | FIXED | R41 |
| KJ-R41-002 | 短片生命周期/可播状态缺失 | FIXED | R41 |
| KJ-R41-003 | 历史补齐不公平/dry-run 假计数 | FIXED | R41 |
| KJ-R41-004 | 事件卡片把原始录像与短片混为一谈 | FIXED | R41 |
| KJ-R41-005 | 旧短片大小显示 0 B | FIXED（v0.36.53） | R41 |
| KJ-R41-006 | 重复 DOM id `evClip` | FIXED（v0.36.54，evClipFilter/evClipVideo） | R42 |
| KJ-R41-007 | 部署守卫缺短片队列/失败检查 | FIXED | R41 |
| KJ-R42-001 | 短片收尾等待单位错误（µs 当 ns，10s→4.01s） | FIXED（v0.36.54） | R42 |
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
| KJ-UI-R19-002 | 实时墙 4 路 HTTP 连接预算导致第 5/6 路「等待资源」 | FIXED（v0.36.56）→ DEPLOYED → PROD_VERIFIED | R44 |
| KJ-UI-R33-006 | 概览在线口径/重复横幅 | OPEN（本轮未触碰） | R33 |
| KJ-R34-003 | 生产实时 AI 目标触发未在窗口内自然出现 | OBSERVING | R34 |
| KJ-R37-006 | 生产 record_mode 曾被改为 ai_targets 约 8 分钟（负责人确认本人操作） | OBSERVING（无新证据） | R37 |
| KJ-R44-001 | 异地低带宽镜头 WS/MSE 起播短暂「缓冲中」 | OBSERVING（P3） | R44 |

## NOT_RUN / 未验证

- 实时墙在 Safari/Firefox 等非 Chrome 浏览器上的表现：NOT_RUN（LAB 与生产采样均为真实 Chrome）。
- HEVC 实时画质选项在 6 路布局下的并发：仍走 HTTP 4 路预算，NOT_RUN（已知限制，已在 UI 功能图注明）。
- 生产故障注入（断开 WS、网络抖动重连）：NOT_RUN（仅在 LAB 通过代码路径与 `MuxHub` 重连逻辑覆盖，未在生产注入）。
- 生产实时墙超过 6 路（如 16 路上限）的验收：NOT_RUN（生产只有 6 个镜头）。

---

## 附录 A：Round 42 审计结果（v0.36.54，事件短片可靠性）

> 本节为 Round 42 统一登记册的完整内容，自 git 历史 `7f421db` 原样恢复并入本轮登记册，保证最新一轮审计报告包含第 42 轮结果。原路径 `docs/audits/round-42/AUDIT-ROUND-42.md`。

### Round 42 审计登记册（AUDIT-ROUND-42）

登记时间：2026-12-18（UTC）；基线：v0.36.53（`c725805`）→ 交付 v0.36.54（`f53f1a3`）。证据等级：`SOURCE_CONFIRMED`（源码确认）、`LAB_REPRODUCED`（隔离复现）、`CODE_FIXED`、`LAB_VERIFIED`（mock 或真实媒体）、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`NOT_RUN`、`OPEN`。

### 一、本轮新发现（KJ-R42-001..010）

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

### 二、本轮只读巡检（生产）

- **观察窗口**：2026-12-18T08:02:09Z（BEFORE，v0.36.53）、08:17:21Z（部署完成）、08:26:17Z 与 08:53Z（AFTER，v0.36.54，uptime 2170s）；只读 HTTP 探针 + SSH 只读 SQLite（`mode=ro`）。
- **容器**：`kanjia:v0.36.54` healthy，restarts=0；镜像内二进制 sha256 `b5ff7a3f…` 与 Release manifest 一致。
- **配置**：`record_mode=ai_targets`、segment_sec 300、retain 10/30、AI 类别 person/vehicle/pet、pre 5s/post 10s、fallback true、ai_fps 2、`event_clip_enabled=true`（5/10）均与部署前一致。
- **录像**：3 路录像镜头 PASS_IDLE（预缓冲 11.4/13.7/10.2s），另 3 路 `detect_off`；storage bytes 48.0 GB 级别、24h 约 3.1 GB（183 段）；磁盘剩余 850G（9% 已用）。
- **短片**：AFTER `clips.total 17633`、`bytes 32,359,585`（数据库口径）、`count_24h 30`、`pending 0`、`failed 0`、`unavailable 17`、`legacy 17585`；`clip_inventory` verified 17633、known_bytes 16,404,069,482、missing 0、unknown 0、unverified 17。
- **日志**：无新 ERROR；既有 decode concealment WARN（count=1）与过期 token 401 WARN。
- **部署后事件**：18320–18339 期间自然事件（motion/person/pet）全部 `clip_source=live_ring`、状态 ready；18320/18322–18324/18326–18330/18337–18339 为 motion 且 `raw_status=none`（独立短片，未产生原始录像分段）。
- **BEFORE 对照**：v0.36.53 上 18315–18319 的短片为 partial、`actual_to` 只到锚点后 4.1–4.3 s（KJ-R42-001 的生产证据）；BEFORE 设置页仍显示 0 B（KJ-R42-007）。

### 三、证据更正（Round 41 遗留）

- **旧短片 0 B**：R41 报告声称 v0.36.53 不再显示 0 B；实际设置页仍显示“共 17585 段 · 0 B（其中 17585 段旧短片未记录大小）”。v0.36.54 以真实清点替代（见 KJ-R42-007）。
- **生产自然正例**：R41 标记 NOT_RUN 的“ai_targets 下仅移动事件自动生成独立短片”在 v0.36.54 已由生产自然事件证实（18320 等）。
- **dry-run 游标副作用**：R41 `BackfillClips` dry-run 推进共享游标；v0.36.54 修复（KJ-R42-004）。
- **候选口径**：R41 仅以 `clip_path` 为空为候选；v0.36.54 扩展为 failed/recoverable/missing 并核对真实文件。
- **HTTP 200 不等于可播**：R41 以 HTTP 200/ffprobe 轨道存在为据；v0.36.54 对生产短片做完整解码（视频 331 帧 + 音频 15.28 s，ERR=0）与真实浏览器首帧/进度验证。

### 四、历史登记（沿用原 ID）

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

### 五、未完成 / 未运行（如实记录）

- **生产历史批量补齐写入**：**NOT_RUN**（未获写入批准）；只读盘点与预览能力已交付并在生产验证；隔离真实媒体补齐通过。
- **真实浏览器 HEVC→H.264 兼容回退**：生产未用真实自然事件触发（18320 在 Chrome 直接解 HEVC 成功）；LAB mock harness 覆盖兼容回退路径；生产兼容接口 HTTP 200 已验证。
- **旧 v0.36.53 产生的 28 条 partial 短片**（18315–18319 等，含单位 bug 截断的尾部）：保留原样，不覆盖/不删除；若需补齐可经用户重试或后续历史补齐。
- **旧 17585 条 legacy 短片**：无数据库大小记录，现由文件清点给出真实占用（verified/known_bytes）；未回写旧元数据。
- **单次生产浏览器首帧采样**：每个视口一次（641/652/415 ms），非 P95；LAB 真实媒体与 mock harness 为补充。
- **所有本轮发现的新问题均已 FIXED 并 RELEASED/DEPLOYED**；无 OPEN 的新登记项。

---

## 附录 B：Round 43 审计结果（v0.36.55，CW500 双摄单会话取流）

> 本节为 Round 43 统一登记册的完整内容，自 git 历史 `d65c7e7` 原样恢复并入本轮登记册，保证最新一轮审计报告包含第 43 轮结果。原路径 `docs/audits/round-43/AUDIT-ROUND-43.md`。

### AUDIT-ROUND-43 — 统一问题登记册

**轮次**：Round 43（2026-12-18 UTC+8）　**基线**：v0.36.54（`f53f1a3`）　**交付**：v0.36.55（`942fb9d`）
**巡检范围**：生产只读巡检（部署前 10:45:00Z、部署后 11:00:19Z）、部署守卫 pre/post、容器日志时间窗、SQLite 只读查询、`/api/system/info` 管道计数。

### 本轮新问题

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R43-001 | 双镜头米家摄像机每镜头各开一条 CS2/P2P 会话，占满设备 2 个客户端槽位，米家 App 报“设备超过最大同时连接数量”无法观看 | 用户报告（m16928）+ 源码定位 + 生产日志 | 生产 v0.36.54，双镜头 CW500（`isa.camera.hlmax`，channels=2），两镜头都开录像/检测 | 部署前日志 16:17:29–30+08（本次抓取 10:45:00Z） | 持续（每次启动/重连） | 一台双镜头摄像机只占 1 个客户端槽位，米家 App 可同时观看 | 两条 `miss: connected`（`#2 via cs2+tcp`、`#1 via cs2+p2p`）各一条会话 = 2/2 槽位 | 米家 App 黑屏不可用 | P1 | 生产确认 + 源码确认 | 部署前日志两条连接；部署后 18:48:47.476+08 一条 `lens=…#1+#2 … shared=true dial_ms=389`；两镜头各约 3290 帧、motion_runs 109、events 1/1、clips 1/1；go2rtc issue #2105、micam 共享会话修复 | `internal/source/misssource` `Run()` 按 Channels 逐镜头 `runLens` → `lensOnce` 各自 `miss.NewClient` + `StartMedia(ch, quality, audio)`，每镜头一条会话 | FIXED（CODE_FIXED → LAB_VERIFIED → RELEASED → DEPLOYED → PROD_VERIFIED） | v0.36.55：`StartMedia("both")` 单会话请求两路画质；`Lens2Flag=0x1400000` 分流；音频投两路；channels≥2 走 `runShared`，≥3 仍逐镜头 | 生产日志只有一条 `#1+#2 … shared=true` 连接；两镜头帧/运动/AI/事件/短片都推进；设备槽位 1/2 |

**证据等级说明**：生产确认 = 生产日志/接口/数据库实际观察；源码确认 = 定位到具体文件与函数；LAB_VERIFIED = 合成/单元测试；DEPLOYED/PROD_VERIFIED 见主报告。

**未直接验证项**：米家 App 客户端实际观看（本机无米家 App，不能直接操作）；以设备槽位释放（2/2 → 1/2）作为根因消除证据，已请用户确认。

### 历史登记表（沿用原 ID）

| ID | 标题 | 首次轮次 | 上轮状态 | 本轮状态 | 说明 |
|---|---|---|---|---|---|
| KJ-R41-001 | 纯移动/非选中 AI/规则事件从不生成短片 | R41 | FIXED（v0.36.52） | FIXED | 未回归；v0.36.55 新事件 18571/18572 等短片 ready |
| KJ-R41-002 | 短片生命周期/可播性无状态 | R41 | FIXED（v0.36.52） | FIXED | 同上 |
| KJ-R41-003 | 历史补齐不公平/干跑误报 | R41 | FIXED（v0.36.52） | FIXED | 未回归 |
| KJ-R41-004 | 事件卡片混淆原始录像与短片 | R41 | FIXED（v0.36.52） | FIXED | 未回归 |
| KJ-R41-005 | 旧短片大小显示 0 B | R41 | FIXED（v0.36.53） | FIXED | 未回归 |
| KJ-R41-006 | 事件页重复 DOM id `evClip` | R41 | OPEN | FIXED（v0.36.54） | v0.36.54 已改为 `evClipFilter` / `evClipVideo`，本轮复核无回归 |
| KJ-R41-007 | 部署守卫缺短片队列/失败检查 | R41 | FIXED（v0.36.53） | FIXED | guard post 25 PASS / 0 FAIL |
| KJ-R42-001 | 短片后录时长单位错误（µs 当 ns） | R42 | FIXED（v0.36.54） | FIXED | 未回归 |
| KJ-R42-002 | 锚点不在短片范围仍发布 partial | R42 | FIXED（v0.36.54） | FIXED | 未回归 |
| KJ-R42-003 | 历史补齐 ffmpeg `.part` 无 `-f mp4` | R42 | FIXED（v0.36.54） | FIXED | 未回归 |
| KJ-R42-004 | 预览/确认共用写游标（dry-run 也推进） | R42 | FIXED（v0.36.54） | FIXED | 未回归 |
| KJ-R42-005 | 多路径并发写同一文件、无代际保护 | R42 | FIXED（v0.36.54） | FIXED | 未回归 |
| KJ-R42-006 | 权限只在入口检查 | R42 | FIXED（v0.36.54） | FIXED | 未回归 |
| KJ-R42-007 | 旧短片大小 0 B 与真实占用缺失 | R42 | FIXED（v0.36.54） | FIXED | 未回归 |
| KJ-R42-008 | 事件页重复 DOM id、partial 被 SSE 排除、轮询重开弹窗 | R42 | FIXED（v0.36.54） | FIXED | 未回归 |
| KJ-R42-009 | 无分析/采集心跳 | R42 | FIXED（v0.36.54） | FIXED | 本轮 `/api/system/info` pipeline 6 镜头计数正常 |
| KJ-R42-010 | 维护补齐一键触发不可控 | R42 | FIXED（v0.36.54） | FIXED | 未回归 |
| KJ-UI-R33-006 | 概览媒体在线计数按会话而非逻辑镜头 | R33 | OPEN | OPEN（未处理） | 本轮为后端热修，未改概览 UI |
| KJ-R34-003 | 生产真实 AI 目标触发链未观察到 | R34 | OBSERVING | OBSERVING | R40 后已自然观察到 person/pet 目标；本轮新事件 person 18568 仍正常 |
| KJ-R37-006 | 生产录像模式被人工切换导致 8 分钟缺口 | R37 | OBSERVING | OBSERVING | 已由所有者确认是本人操作，无新增 |

### 巡检记录

- 部署前（v0.36.54，10:45:00Z）：5 相机/6 镜头，3 个录像镜头（indoor#1、yard#1、yard#2）均为 `ai_targets`；yard 两条连接；无 ERROR；磁盘 850G 可用。
- 部署后（v0.36.55，11:00:19Z）：版本 v0.36.55 `942fb9d`；6 镜头管道帧计数 3290–3708（yard#1/#2 约 3290，其他 3700 左右）；3 个录像镜头事件/短片 ready；yard 单条共享连接；无 ERROR。
- 配置未被本轮改动：`ai_targets`、pre5/post10、fallback true、segment 300、retain 10/30、ai_fps 2、clip true 5/10。

### 未运行项（NOT_RUN）

- 米家 App 客户端实际观看验证（本机无客户端）——待用户确认。
- 双镜头以上的多通道共享会话（无此设备）。
- 生产故障注入、强制断连重连压力（按约束不做）。
