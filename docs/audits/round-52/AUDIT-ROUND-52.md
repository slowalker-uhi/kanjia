# Round 52 审计登记册（AUDIT-ROUND-52）

登记时间：2026-12-21（UTC+8）；基线：v0.36.66（`3df2bbc`，生产 BEFORE）→ 交付 **v0.36.67**（`8916db9`）。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`REPRODUCED_LAB`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`DEFERRED`、`NOT_RUN`。

## 一、本轮条目（KJ-R52-001 … KJ-R52-006）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R52-001 | 快照失败/缺失没有用户可控的单事件重新生成入口：R51 只靠写入时一次自动回溯，失败或缺失后无法再修复 | 任务书（Round 52）+ 源码 `internal/runtime/thumbs.go`（只有 `afterEventThumb`→`scheduleThumbBackfill`）+ 生产 22890 条事件扫描 | 源码 / 生产只读 | 2026-12-21T00:21:38Z 开工扫描、02:00:04Z BEFORE 探针 | 终态事件当前 24 条（全部 `raw_status=none`）；无 `pending/failed/missing` 自然样本 | 快照终态且原始录像确实覆盖触发时刻时，详情提供「重新生成快照」；无覆盖/策略阻止/源过期时明确原因、不给按钮 | R51 只有内部自动队列；无单事件 API；`ClaimEventThumb` 只接受 `pending`，终态不能重新入队；用户只能等或不可恢复 | 可恢复的快照失败无法自助修复，只能等下一次写入或放弃 | P1 | SOURCE_CONFIRMED + PROD_CONFIRMED（无源拒绝路径）+ LAB_VERIFIED（成功状态机）+ CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（安全路径） | 生产 2716：`POST /api/events/2716/thumb/retry` → 409 `thumb_no_source`，事件行 `thumb_attempt`/`thumb_requested_ms` 不变，详情 `thumb_repair=null`、`thumb_repair_reason=no_source`；`repair-api.json`；LAB `ui_harness.py` 81/81；`TestRealMediaThumbRepairBackfillFromRawSegment` 通过 | 快照生命周期没有对外受控状态迁移，只有写入时一次自动触发 | FIXED（v0.36.67 `8916db9`）→ RELEASED → DEPLOYED；**生产有源成功路径 NOT_RUN** | 新增 `POST /api/events/{id}/thumb/retry`（单事件、拒绝批量 query/body 400「快照重新生成只支持单个事件」）；服务端重读事件并判断 `thumb_repair`（`anchorReadable` 且终态）→ 调 `Runtime.RequestThumbRepair`：`ClaimEventThumbRepair` 终态→`pending` CAS + `thumb_attempt+1` + `thumb_requested_ms` + 3 秒冷却 → 入队 `manual_retry/requestedBy=ui` → 202；ready→200 `already_ready`；pending→200 `already_pending`；无覆盖→409 `thumb_no_source`；写中→409 `thumb_source_pending`；索引不可用→503 `thumb_coverage_unknown`；429/503 带 `retry_after_ms` | 生产无源事件 POST 被 409 拒绝且事件行零变化；批量 400；ready 幂等无写入；LAB 202→pending→ready 原位完成；真实 ffmpeg 原始段取帧得到正确 JPEG |
| KJ-R52-002 | 队列拥塞被写成「原始录像未覆盖」：`scheduleThumbBackfill` 入队失败时直接标 `unavailable/source_frame_expired`，用户看到错误原因且丧失后续重试资格 | 源码 `internal/runtime/thumbs.go` `scheduleThumbBackfill` + 任务书风险项 | 源码 | 2026-12-21 | 队列满时（容量 128） | 队列满应返回可解释的可重试错误，保留终态/原因，不伪装成语义终态 | `if !r.thumbs.enqueue(job)` → 标记 `unavailable/source_frame_expired`；队列拥塞与真实源过期不可区分 | 用户会被告知「没有可用原始画面」并失去重试，误判素材不存在 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED + CODE_FIXED + RELEASED + DEPLOYED | `TestRequestThumbRepairQueueFullRollsBack`：预填 128 → `ErrThumbQueueFull`，行回滚 `unavailable/file_missing`、`requested=0`、attempt 仍单调；`TestEventThumbRepairEndpointStates` 503 `thumb_queue_full` + `retry_after_ms` | 入队失败与源过期共用同一个终态写入路径；`enqueue` 无区分原因 | FIXED（v0.36.67） | `enqueueJob` 返回 `(bool, reason)`（`stopped`/`duplicate`/`queue_full`）；`scheduleThumbBackfill` 保留 `queue_full` 语义，不再写 `source_frame_expired`；`RequestThumbRepair` 入队失败 `RevertEventThumbRepair` 回滚原终态，`queue_full` 返回 `ErrThumbQueueFull`（503），冷却/限流返回 `ErrThumbRateLimited`（429）；原因码扩展 `queue_full/rate_limited/segment_open_timeout/no_source/already_ready/already_pending` | 队列满不写源过期；回滚保留原状态/原因/请求时间；503/429 带 `retry_after_ms`；生产暂无队列满自然证据（NOT_RUN）。 |
| KJ-R52-003 | 终态→pending 没有带尝试号的 CAS 和冷却：重复点击/并发会重复排队，旧任务迟到写回可能覆盖新结果 | 源码 `internal/store/events.go` `ClaimEventThumb`（只允许 pending）+ `UpdateEventThumb`（只比 attempt）+ 任务书并发要求 | 源码 / 生产幂等探测 | 2026-12-21T02:18:35Z | 每次用户点击 | 单事件同一时刻只允许一个修复任务；旧任务结果不得覆盖新尝试；终态→pending 必须 CAS；重复点击/短时间内单次请求受控 | 旧 `ClaimEventThumb` 只能在 `pending` 状态递增 attempt；终态无受控迁移；`thumb_requested_ms` 无记录；重复点击直接进队列 | 用户连点或网络重试会堆积同事件任务，旧任务可能慢于新任务回写，状态闪烁甚至错写 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（幂等） | `TestEventThumbRepairClaimAndRevert`（claim attempt 2→3、冷却 `rate_limited` 2000ms、`already_pending`/`already_ready`、`RevertEventThumbRepair` 仅同 attempt 回滚、过期 revert 无效）；生产 22900（ready）POST 前后 `thumb_path`/attempt 不变（200 `already_ready`）；UI 夹具双击同 tick 仅 1 次 POST | 没有终态专用的 CAS 迁移/冷却/单调 attempt 约束，旧任务只比较 attempt 但无法从终态受控重入 | FIXED（v0.36.67） | 新增 `ClaimEventThumbRepair(ctx,id,nowMS,cooldownMS)`（`writeMu` 内 SELECT + `UPDATE … WHERE id=? AND thumb_state=? AND thumb_attempt=? RETURNING thumb_attempt`；仅 `''/unavailable/missing/failed` 可迁 `pending`，`thumb_attempt+1`、`thumb_requested_ms=now`；`pending→already_pending`、`ready→already_ready`、冷却→`rate_limited`+`RetryAfterMS`、竞争失败→`state_changed`）与 `RevertEventThumbRepair`（只回滚同 attempt 的 pending）；`RequestThumbRepair` 按事件去重（入队重复时短等 50×20ms 后回滚 `task_busy`）；数据库仅加列 `thumb_requested_ms INTEGER NOT NULL DEFAULT 0` | 终态→pending 只有 CAS 成功才入队；同事件始终最多一个任务；旧 attempt 结果被 CAS 拒绝并删除文件；生产幂等路径已验证 |
| KJ-R52-004 | 详情缺少快照修复状态/原因/冷却的可读展示；旧式重试关闭并重开弹窗，打断正在播放的短片 | 源码 `events.js` + 任务书；LAB 夹具复现 | 生产 v0.36.66 / LAB | 2026-12-21 | 每次打开详情 | 详情内独立区块显示快照修复：有源终态才显示按钮，请求后保持弹窗打开、原位变「快照生成中」、完成后替换大图与卡片封面；失败/无源/冷却给出原因；短片播放/重试不受影响 | 旧详情只有「事件快照」状态行（R51），没有修复区块；`doRetry` 成功后 `m.close(); openDetail(id)` 重开弹窗，轮询/播放状态重建 | 用户看不到可行动作和原因，重试体验中断短片播放 | P2 | SOURCE_CONFIRMED + LAB_VERIFIED + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（无源原因展示） | 生产 AFTER 2716 详情 `detail-nothumb-desktop.png` 显示新边框区块「没有可回补的原始画面（原始录像没有覆盖触发时刻）」（无按钮，短片继续播）；生产 22541 显示「快照可用。短片生成失败…」；LAB 81/81：`#evThumbRetry` 聚焦、同弹窗 pending→ready、列表卡片封面原位更新且 `__loadMark` 未变、cooldown 倒计时禁用→启用、503/429/409 文案、双击单 POST、`<video>` 同节点同 `readyState=4` 持续播放 | 前端没有快照修复专属状态与局部刷新；快照状态和短片状态/弹窗生命周期耦合 | FIXED（v0.36.67） | `events.js`：`THUMB_REPAIR_REASON_LABEL`、`thumbRepairOffered`、`thumbRepairReasonText`；详情 `.ev-snap-act` 区块 `thumbRepairBlock`（pending 显示请求时间/第 N 次；ready 显示来源；终态+`thumb_repair` 显示 `#evThumbRetry`；冷却 `thumb_retry_after_ms` 倒计时；否则原因文案）；`doThumbRepair()` 不关弹窗、提交期间仅局部刷新、按 `eventChanged`/`clipSig` 决定局部刷新或整块重绘；`eventChanged` 增加 `thumb_attempt/thumb_requested_ms/thumb_retry_after_ms/thumb_repair/thumb_repair_reason`；卡片仅在 `thumbRepairOffered` 时有次级入口 `data-card-act="thumb"`（只开详情聚焦 `#evThumbRetry`，不在列表提交任务），短片主操作不变 | 生产页面显示原因区块且短片可播；LAB 全部修复状态原位切换；无批量按钮 |
| KJ-R52-005 | 快照回填写文件无唯一命名/解码校验，缺 CAS 失败清理；错误码无法区分 segment_open_timeout/no_source/queue_full | 源码 `internal/runtime/thumbs.go` `backfillThumb` | 源码 / LAB | 2026-12-21 | 每次回溯 | 同名文件不覆盖已有 ready；写入文件先验证 JPEG 可解码；CAS 失败清理临时文件；错误码区分源缺失、源过期、取帧超时、编码/目录/写入失败 | 旧命名固定 `<id>-b.jpg`，不校验 `jpeg.DecodeConfig`，CAS 失败不删文件；nativeFrame 所有 ffmpeg 错误统一归为 `source_frame_expired` | 旧任务或坏帧可能占位/覆盖，原因不精确 | P2 | SOURCE_CONFIRMED + LAB_VERIFIED + CODE_FIXED + RELEASED + DEPLOYED | `TestRealMediaThumbRepairBackfillFromRawSegment`（ffmpeg 320×240 12s H.264，事件在 5.5s，红块 5–6s：回填 ready/raw_segment，`jpeg.Decode` 320×240 且事件时刻中心像素为红；重复请求 `already_ready` attempt 不变）；`TestEventThumbRepairEndpointStates` 各错误码；生产 22541 缩略图 200 jpeg 95,997 B `ffd8ff` | 回填路径缺少文件唯一性/内容校验/CAS 清理和精细错误分类 | FIXED（v0.36.67） | 文件命名 `<eventID>-b<attempt>.jpg`（`O_WRONLY|O_CREATE|O_EXCL`），`jpeg.DecodeConfig` 校验尺寸（失败 `jpeg_encode_failed`）；CAS `ok=false` 删文件并记录 `attempt_superseded`；`nativeFrame` 错误分类 `errSegmentOpen`→`segment_open_timeout`、`no segment covers`→`source_frame_expired`、其他→`jpeg_encode_failed/thumb_dir_failed/thumb_write_failed`；成功日志带 `requested_by/source/attempt/duration/terminal` | 回填成功文件唯一且可解码；并发/迟到结果不覆盖；错误原因可读；真实原始录像取帧测试通过 |
| KJ-R52-006 | 生产历史 24 条 `thumb_state=unavailable` 事件全部 `raw_status=none`（原始录像未覆盖触发时刻），无法回补 | 生产全量扫描 `probe-before.json`（22890 条）/ `probe-after.json`（22892 条）+ `repair-api.json` | 生产只读 | 2026-12-21T00:21:38Z 与 02:11:17Z | 24 条旧事件 | 明确显示「没有可回补的原始画面」且不提供重试；不自动批量历史回填；不伪造成功 | 旧数据无原始覆盖；按策略不提供修复按钮；详情显示明确原因 | 这 24 条事件无法得到封面（无原始素材）；用户可见原因 | P3 | PROD_CONFIRMED + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（原因展示）+ DEFERRED（回补） | 生产 2716 详情 `thumb_state=unavailable, thumb_error=source_frame_expired, thumb_repair_reason=no_source, raw_status=none`；`repair_offered=[]`；24 条按类型 motion/person/pet，全部 `raw_status=none` | 历史事件写入时没有保留原始录像（`raw_status=none`），无回填素材 | DEFERRED（历史素材不可恢复；本轮不做批量补齐） | 保持 `no_source` 原因展示；不做历史批量回填/批量修复；无原始素材时不进入队列 | 旧事件显示原因且无按钮；批量参数 400；不写历史数据 |

## 二、历史条目状态表（跨轮携带）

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
| KJ-R47-001 | 相机级 stalled 被音频帧刷新：逐镜头视频停滞时相机看门狗不重连 | FIXED（v0.36.62）→ 状态 PROD_VERIFIED；自动恢复仅 LAB_VERIFIED | R49 |
| KJ-R48-001 | 回放/同步页缺少密度控制：单路舞台与控制条/时间轴争首屏，6 路同步网格在 1440×900 需滚动 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-002 | `DualVideo` 两个 `<video>` 初始都可见，首帧前出现无效黑色舞台 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-003 | 同步页切换布局/聚焦时重建分屏 DOM，重复请求同一段媒体 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-004 | 日期条在窄屏无法滚动、日期输入挤出页面 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-005 | `app.css` 中 `.pb-stage video` 与 `.pb-stage.fit-cover video` 两条规则被字面 `\n` 合并，`fit-cover` 规则失效 | CODE_FIXED（v0.36.60） | R48 |
| KJ-R48-006 | v0.36.60 聚焦密度在 ≤900px 隐藏侧栏，手机无法切换镜头/日期 | FIXED（v0.36.61）→ PROD_VERIFIED | R48 |
| KJ-R49-001 | 部署后 `deploy_guard post` 误报目标窗口缺段、启动日志固定 10 分钟窗口 | FIXED（`47bd8a9`）→ PROD_VERIFIED | R49 |
| KJ-R49-002 | 静止新目标首次确认前无静止帧复核：确认延迟 13.05s，目标窗口前段缺 6.8–8.0s | FIXED（v0.36.63）→ PROD_VERIFIED（守卫 post） | R49 |
| KJ-R50-001 | 回放工作台键盘快捷键在点击画面/空白处后失效（监听挂在视图根节点） | FIXED（v0.36.65）→ PROD_VERIFIED | R50 |
| KJ-R50-002 | 回放工作台初始加载后 URL 未同步工作区状态 | FIXED（v0.36.65）→ PROD_VERIFIED | R50 |
| KJ-R51-001 | 事件缩略图生成静默失败（`writeThumb` 返回空串，无状态/原因/重试） | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-002 | 快照与短片状态混用，SSE 实时事件缺派生状态 | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-003 | 实时事件发布早于 `registerEventClip` 导致 SSE `clip_state=none` | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-004 | 前端缺快照/短片有界轮询与缩略图版本化 | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-005 | 缩略图接口对所有非 ready 一律 404 + 长缓存 | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-006 | 历史 24 条旧事件缩略图缺失且 `raw_status=none` | DEFERRED（原因可见；不批量回填） | R51 |

## 三、生产只读巡检记录（开工 / 部署后）

- 开工基线（`runs/r52/probe-before.json`，2026-12-21T02:00:04Z）：生产 v0.36.66（`3df2bbc`，go1.26.12）；`record_mode=ai_targets`、`ai_enabled=true`、`event_clip_enabled=true`、`live=720/h264`、`recordings_dir` 不变；5 相机 6 镜头（3 个录像镜头，跟随全局 `ai_targets`）；事件总数 22890：可播放 21699 / 生成中 0 / 可恢复失败 395 / 无可用源素材或策略阻止 100 / 无短片 696；全量扫描（all events）桶：`ready 22866`、`terminal_unavailable 24`；按原始覆盖：`ready|none 14789`、`ready|full 7743`、`ready|partial 334`、`unavailable|none 24`；按类型：motion 19131 / person 2440 / pet 301 / vehicle 1017 / object 1；`repair_not_offered_reasons {none:24}`；无 `thumb_repair` 字段（旧版）。
- 开工 DB/FS 只读探针：24 条旧终态无缩略图（与 R51 一致，`raw_status=none`），近 48h 缩略图文件 0 缺失；无需修复的新故障。
- 部署后（`runs/r52/probe-after.json`，2026-12-21T02:11:17Z）：生产 v0.36.67（`8916db9`）；事件总数 22892：可播放 21701 / 生成中 0 / 可恢复失败 395 / 无可用源素材或策略阻止 100 / 无短片 696；全量扫描：`ready 22868`、`terminal_unavailable 24`；`ready|none 14791`；`repair_not_offered_reasons {no_source:24}`；`repair_offered []`（生产无「有原始覆盖但快照终态」的自然候选）；详情 2716：`thumb_state=unavailable, thumb_error=source_frame_expired, thumb_repair_reason=no_source, raw_status=none, clip_state=ready`；22541：`thumb_state=ready, clip_state=failed`。
- 生产 API 安全探测（`runs/r52/repair-api.json`，02:18:35Z）：2716 `POST /api/events/2716/thumb/retry {}` → 409 `{reason:no_source, code:thumb_no_source, error:"没有可回补的原始画面", source_coverage:{raw_status:none, span_ms:10000, available:false}}`，详情前后 `thumb_attempt/thumb_requested_ms` 均 null、`thumb_state` 仍 `unavailable`；批量 query `?all=1` 与 body `{"ids":[2716]}` → 400「快照重新生成只支持单个事件」；不存在 id → 404；ready 事件 22900 → 200 `already_ready` 且 `thumb_path`/attempt 不变；无凭据 → 401；`/api/system/info` pipeline entries 6，版本 v0.36.67。
- 部署守卫（`runs/r52/guard-pre.log` / `guard-post.log`）：pre 0 failures（备份 `kanjia-20261221-100807.db`，回滚镜像 v0.36.66 `sha256:5625f89864aa` 在位，磁盘可用 852 GB，录像索引 5968 段）；post 0 failures（运行 `kanjia v0.36.67 (8916db9) go1.26.12`，`restarts=0`，相机 5→5、人物 3→3、人脸 28→28、标签 3→3，录像索引 5968，3 个录像镜头 PASS_IDLE 预缓冲 11.5/13.3/13.2 秒，短片队列 pending=0 total=21701，短片失败硬 0 / 可恢复 395（WARN），短片存储 24h 2053.9 MB / 总 8612.4 MB，短片文件 21701/21701 验证、missing 0，pipeline 6 镜头 7876 帧无 stale，镜像内二进制 `6650fb78…` 与发布 manifest 一致，无新 ERROR）。
- 本轮未新增与生产数据破坏、录像丢失、写入错误相关的 P0；生产没有「有覆盖但快照终态」的候选（`repair_offered=[]`），有源成功路径的页面证明由 LAB 完成（`ui_harness.py` 81/81、`thumb_real_media_test.go`、`event_thumb_repair_test.go`），不把 LAB 当生产已验证。

## 四、NOT_RUN / 未验证

- 生产真实「有原始覆盖但快照不可用」事件的回补成功（202→pending→ready 原位替换）：NOT_RUN（全量 22892 条扫描，`repair_offered=[]`；24 条终态全部 `raw_status=none`）。不为了演示而伪造/注入生产数据。
- 生产自然 `thumb_state=pending/failed/missing` 样本与新修复按钮点击成功：NOT_RUN；由 LAB 状态机夹具（81/81）和真实 ffmpeg 回填测试（`TestRealMediaThumbRepairBackfillFromRawSegment`）验证。
- 生产队列满（503 `thumb_queue_full`）/429 冷却/409 `thumb_source_pending`/`thumb_coverage_unknown` 的自然触发：NOT_RUN（LAB 测试与夹具覆盖）。
- 生产故障注入（删除缩略图文件、权限破坏、磁盘满、断电）：NOT_RUN（未获授权；任务书禁止）。
- 批量/历史快照回填（24 条无源历史事件）：NOT_RUN（按任务书不做批量/历史回填；`KJ-R52-006` DEFERRED）。
- Safari / Firefox、真实 iPhone/Android 设备触摸、auto rerun 人脸识别、改动 AI/移动/人脸阈值、改动录像策略、回放工作台/概览/实时墙改造：NOT_RUN（不在本轮范围）。
