# Round 51 审计登记册（AUDIT-ROUND-51）

登记时间：2026-12-20（UTC+8）；基线：v0.36.65（`930eea2`，生产 BEFORE）→ 交付 **v0.36.66**（`3df2bbc`）。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`REPRODUCED_LAB`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`DEFERRED`、`NOT_RUN`。

## 一、本轮条目（KJ-R51-001 … KJ-R51-006）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R51-001 | 事件缩略图生成静默失败：`writeThumb` 返回空字符串，不落状态/原因/重试，失败事件永久显示「无快照」 | 源码审计 `internal/runtime/motion.go:678` + 生产 DB 只读探针 `runs/r51/db-before.json`（24 条 `thumb_path=''`）+ 负责人反馈「偶尔无快照」 | 源码 / 生产只读 | 2026-12-20T12:49Z 探测 | 失败即永久（旧事件 24 条，近 24h 0 条） | 缩略图失败可区分原因；可回溯的从原始录像回溯；不可回溯的给出明确不可用原因；不无限重试 | `writeThumb` 在空 RGB、非法尺寸、遮挡画面（concealment）、JPEG 编码失败、目录创建失败、文件写入失败时全部 `return ""`；数据库无任何状态/原因字段；无重试/回溯 | 用户只看到「无快照」，分不清是遮挡、编码失败、文件缺失还是从未生成 | P1 | SOURCE_CONFIRMED + PROD_CONFIRMED + LAB_VERIFIED + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED | `db-before.json`：total 22490、thumb_empty 24（motion 18 / person 5 / pet 1，近 24h 0）、recent_total 1753、thumb_dir files 22512；`thumbs_test.go` 四类结果（no_rgb_frame / invalid_dimensions / concealment_frame / ready）；生产 22541 详情「快照可用」、2716 详情「事件快照 无可用画面（原始录像没有覆盖触发时刻）」 | 缩略图生成没有状态模型，所有失败被吞掉 | FIXED（v0.36.66 `3df2bbc`）→ RELEASED → DEPLOYED → PROD_VERIFIED | 新增 `thumb_state/thumb_error/thumb_updated_ms/thumb_frame_ms/thumb_source/thumb_attempt` 列（只加列）；`writeThumbResult` 返回 pending/failed/ready；`no_rgb_frame`/`concealment_frame` 进入有界异步回溯（最多 3 次，从原始录像 `nativeFrame` 取帧）；编码/目录/写入失败落 `failed` + 原因码；`ClaimEventThumb`/`UpdateEventThumb` CAS（`thumb_attempt`）；启动时过期 pending（>2 分钟）落 `unavailable/source_frame_expired` | 缩略图状态落库；失败有原因码；可回溯的自动变 ready（`raw_segment`）；不可回溯的终态 `unavailable`；不无限重试；旧事件按文件派生状态 |
| KJ-R51-002 | 快照与短片状态混用：卡片占位把短片生命周期当封面状态；SSE 实时事件缺少 `clip_state`/`raw_status`/`thumb_state` 等派生字段（刷新后才有正确状态） | SSE 探针 `runs/r51/sse_probe.py`（3 个实时事件 SSE 键 17 个，无 `clip_state`；详情 API 有）+ 源码 `events.js` card 占位显示 `main.state` | 生产 v0.36.65 | 2026-12-20T12:49Z 前后 | 每个实时事件 | 快照、短片、播放器是三个独立事实，各自显示状态；实时到达的卡片与刷新后一致 | SSE 只序列化原始 `store.Event`（无 `clip_state`/`raw_status`/`coverage`/`faces`/`thumb_state`）；卡片占位文字显示短片状态（如「可播放（0:18）」「正在生成」）；旧详情只有「短片可播放/当前无对应录像」，没有快照状态行；「封面有了但短片仍生成中/不能播」分不清 | 用户误以为封面=短片可用；刷新前卡片状态不可信 | P1 | PROD_CONFIRMED + REPRODUCED_LAB + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED | SSE keys `['clip_path','created_at','detections','end_ms','handled','handled_at','has_person','id','lens_id','level','motion_quality','motion_reason','score','start_ms','thumb_path','type','zones']`；v0.36.66 生产自然事件 22592 卡片 `{main: 正在生成, shot: 快照可用, videos: 0}`；详情同时出现「事件快照 快照可用」「事件短片 短片生成中」；BEFORE 卡片 `shot` 显示 `可播放（0:18）`（短片状态） | 缩略图没有独立状态模型；SSE 直接序列化存储行，不经过 HTTP 派生标注 | FIXED（v0.36.66）→ RELEASED → DEPLOYED → PROD_VERIFIED | 新增 `annotateThumb`/`thumbStateOf`（`event_thumb.go`），`annotateEventMedia` 与 SSE 均调用轻量 `annotateEventLight`（只派生 `clip_state` + `thumb_state`，不查库/不查录制器）；前端独立状态词表 `THUMB_LABEL`（快照可用/快照生成中/无可用画面/快照生成失败/快照文件缺失）；卡片占位显示快照状态+原因；详情新增「事件快照」行；短片仍用 `clipMain` 独立展示 | 实时事件不刷新即有派生状态；卡片占位显示快照状态而非短片状态；详情同时有「事件快照」「事件短片」两行；`eventChanged` 覆盖 thumb/clip/raw 字段 |
| KJ-R51-003 | 实时事件发布顺序竞态：`recordMotionEvent`/`recordAIEvent`/`recordRuleEvents` 先 `publishEvent` 后 `registerEventClip` → 实时 SSE 事件 `clip_state` 恒为 `none`，前端不启动短片轮询 | 源码复核（`motion.go`、`ai.go`）+ SSE 探针（live 事件 `clip_state` 缺失/应为 pending） | 源码 / 生产 | 同上 | 每个实时事件 | 实时 SSE 事件携带真实 `clip_state`（pending 等），前端据此轮询 | 发布时事件行尚未写入 clip 字段，`annotateEventLight` 派生 `none`，列表轮询 `needsPoll` 为假，卡片停在「未生成短片」直到刷新 | 新事件卡片/详情不自动更新，用户需刷新 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED | `handlers_events_stream.go` 调 `annotateEventLight`；修复后生产自然事件 22592：卡片「正在生成」→ 10.5 秒原位播放器；`flow-after-checks.json` `pending_card_full` 与 `pending_switch_seconds=10.52` | 发布顺序早于 `registerEventClip`（clip 字段为空） | FIXED（v0.36.66）→ RELEASED → DEPLOYED → PROD_VERIFIED | 改为先 `registerEventClip`，再 `r.st.GetEvent(ctx, id)` 取最新行，再 `publishEvent`/`notifyEvent`，最后 `afterEventThumb`（`motion.go` ~580、`ai.go` ~1200/1360） | 实时 SSE pending 事件 `clip_state=pending`；前端启动轮询；生成完成后原位切换播放器且页面不刷新 |
| KJ-R51-004 | 前端缺少快照/短片有界轮询与缩略图版本化：列表不刷新、详情需关闭重开、缩略图 URL 无版本参数（旧 404/占位被缓存）、重试会关闭并重开弹窗 | 源码 `events.js` + 生产流程（旧版重试按钮 `m.close(); openDetail(id)`） | v0.36.65 | 同上 | 每个 pending / 重试事件 | 待生成状态有界轮询原位更新，不刷新页面、不重开弹窗；封面生成后 URL 版本变化；重试保留事件 ID/时间/状态 | 旧版详情轮询只在 `clip_state==='pending'` 时启动；卡片 `img src` 无 `v=`；重试关闭重开弹窗；列表无轮询 | 封面/短片状态变化需手动刷新或重开弹窗；旧 404 缓存让新封面不显示 | P2 | SOURCE_CONFIRMED + LAB_VERIFIED + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED | UI 夹具 `ui_harness.py` 45/45（106/108 事件原位更新、缩略图版本 `v=`、重试不重开）；生产 `flow-after-checks.json` 19/19：22592 详情原位变播放器、列表卡片更新、页面未刷新（marker alive）、`pending_detail_open` 无 video、`pending_detail_play` video 2560 t=1.87 | 前端没有快照生命周期，轮询条件/缓存失效/重试交互都缺 | FIXED（v0.36.66）→ RELEASED → DEPLOYED → PROD_VERIFIED | 列表 `pollTries` 有界（2.5s×20，每 tick ≤4 事件，GET 详情，`applyFresh`，终态删除计数）；详情 `startPoll` 独立，`needsDetailPoll = clip pending || thumb pending`，`refreshThumb` 原位替换 `.ev-shot`；`thumbURL` 加 `v=thumb_updated_ms||thumb_attempt||1`；重试在详情内原位更新（`retryBusy/retryAt`，保留事件 #ID、请求时间、后端状态）；`cleanup` 清理定时器 | 原位更新无重开/无刷新；缩略图 URL 版本变化；轮询上限 20 次；重试显示事件 ID/时间/状态 |
| KJ-R51-005 | 缩略图接口对所有非 ready 状态一律 404 且 `Cache-Control: max-age=86400`，浏览器缓存失败响应；无法区分「生成中/没有可用画面/文件缺失/生成失败」 | 源码 `handlers_events.go` `handleEventThumb` | v0.36.65 | 同上 | 每个非 ready 缩略图请求 | pending 425、unavailable/missing 404 带不同 code、failed 500、非 ready `no-store`；ready 才长缓存 | 统一 404 + `private, max-age=86400`；浏览器把 404 缓存 24h；用户只看到「无快照」 | 封面生成后浏览器仍显示缓存 404；原因不可区分 | P2 | SOURCE_CONFIRMED + LAB_VERIFIED + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED | `event_thumb_test.go` 覆盖 ready 200 / pending 425 / unavailable 404 / failed 500 / missing 404 / corrupt 500；生产 2716 → 404 `{"error":"没有可用画面","code":"thumbnail_unavailable"}`，22541 → 200 jpeg 95,997 B `ffd8ff` | 缩略图端点没有状态分支，沿用旧缓存头 | FIXED（v0.36.66）→ RELEASED → DEPLOYED → PROD_VERIFIED | `thumbStateOf` 状态机 + `handleEventThumb` 按状态返回 425/404/500 + `Cache-Control: no-store`；`?w=` 解码失败 500 `thumbnail_unreadable`；ready 保持 `private, max-age=86400` | API 状态码/code 与 `thumb_state` 一致；非 ready 不缓存；ready 200 可解码 JPEG |
| KJ-R51-006 | 历史 24 条旧事件缩略图缺失且 `raw_status=none`（原始录像未覆盖触发时刻），无法回溯 | `db-before.json` + `old-nothumb.json`（ids 2716/2851/2873/2882/2965/3000 等，motion，clip ready）+ 生产 2716 | 生产历史数据 | 2026-12-20T12:49Z | 24 条历史事件 | 明确显示「无可用画面」+ 原因，不进入无限重试；不默认批量回填历史 | 旧版只显示「无快照」/「这次没有留下快照」，无原因；无法区分文件缺失还是从未生成 | 旧事件封面无法恢复（无原始素材）；用户至少能看到原因 | P3 | PROD_CONFIRMED + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED | 生产 2716 详情「事件快照 无可用画面（原始录像没有覆盖触发时刻）」且无重试按钮；`old-nothumb.json` 6 条样例 | 旧版 `thumb_path` 为空且无状态字段；原始录像未覆盖 | DEFERRED（历史文件无法恢复，原因可见；按需单事件回补留待下一轮；不做历史批量回填） | 旧版空路径按 `unavailable/source_frame_expired` 派生；卡片/详情显示原因，不显示重试；本轮不做历史批量补齐 | 旧事件显示原因且无重试循环；不批量改历史数据 |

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

## 三、生产只读巡检记录（开工 / 部署后）

- 开工基线（`runs/r51/probe-before.json`，2026-12-20T12:49:22Z）：生产 v0.36.65（`930eea2`，go1.26.12）；`record_mode=ai_targets`、`ai_enabled=true`、`event_clip_enabled=true`、`live=720/h264`、`recordings_dir` 不变；5 相机 6 镜头（3 个录像镜头 `record=true, record_mode=''`，跟随全局 `ai_targets`）；事件总数 22204：可播放 21286 / 生成中 1 / 可恢复失败 224 / 无可用源素材或策略阻止 100 / 无短片 593；列表 200 条全部有 `thumb_path`，无 `thumb_state` 字段（旧版无此字段）。
- 开工 DB 只读探针（`runs/r51/db-before.json`）：events 22490 行、41 列；`thumb_path` 空 24（motion 18 / person 5 / pet 1，近 24h 0，全部为旧事件）；`clip_status`：空 18178 / partial 97 / pending 159 / ready 3732 / recoverable 224 / unavailable 100；`motion_quality`：空 19857 / confirmed_motion 498 / environment_change 18 / low_area_noise 672 / needs_review 364 / static_suspect 1081；thumb 目录 22512 个文件；`raw_status=none` 是当前事件主态（AI 目标/移动策略下原始录像未保留）。
- 开工 SSE 探针（`runs/r51/sse-probe.log`）：实时事件 22498/22499/22500 的 SSE 键只有原始存储字段（无 `clip_state`/`raw_status`/`thumb_state`）；同 ID 详情 API 有 `clip_state`（ready/pending/pending）与 `raw_status=none` → 实时与刷新后不一致（KJ-R51-002）。
- 部署后（`runs/r51/probe-after.json`，2026-12-20T15:10:01Z）：生产 v0.36.66（`3df2bbc`）；事件总数 22577：可播放 21386 / 生成中 0 / 可恢复失败 395 / 无可用源素材或策略阻止 100 / 无短片 696；列表行带 `thumb_state` 字段（旧行 `thumb_updated_ms=null`，新行有值）；详情 2716：`thumb_state=unavailable, thumb_error=source_frame_expired, clip_state=ready, raw_status=none`；22541：`thumb_state=ready, clip_state=failed, clip_status=recoverable, clip_error=restart`；19506：`thumb_state=ready, clip_state=unavailable, clip_error=no_source`；缩略图端点 2716 → 404 `thumbnail_unavailable`，22541 → 200 jpeg 95,997 B `ffd8ff`；`generating=0`（自然 pending 采样见 NOT_RUN）。
- 部署守卫（`runs/r51/guard-pre.log` / `guard-post.log`）：pre 0 failures（备份 `kanjia-20261220-230620.db`，回滚镜像 v0.36.65 `sha256:ac39269532ea` 在位，磁盘可用 850 GB，录像索引 6341 段）；post 0 failures（版本 `kanjia v0.36.66 (3df2bbc) go1.26.12`，容器 `restarts=0`，相机 5→5、人物 3→3、人脸 28→28、标签 3→3，录像索引 6338 段，3 个 AI 目标镜头 PASS_IDLE 预缓冲 12.5/11.4/11.5 秒，短片队列 pending=0 total=21386、hard=0 recoverable=395（WARN recoverable），短片存储 24h 2524.7 MB / total 8092.8 MB，短片文件 verified 21386/21386、unverified 495、missing 0，pipeline 6 镜头 8355 帧 stale=none，镜像内二进制 `b9151538…` 与发布资产一致，无新 ERROR 行）。
- 本轮未新增与生产数据破坏、录像丢失、写入错误相关的 P0；历史 24 条无缩略图事件均为旧事件且 `raw_status=none`（KJ-R51-006）。

## 四、NOT_RUN / 未验证

- 生产自然 `thumb_state=pending` / `failed` / `unavailable` / `missing` 事件样本：NOT_RUN（`flow-after-checks.json` 的 `thumb_state_scan` 四个桶均为空；生产窗口内新事件缩略图均为即时 ready）。这些状态由 LAB 夹具验证（ui_harness 45/45、httpapi `event_thumb_test.go`、runtime `thumbs_test.go`），生产只验证了既有 ready / 历史 unavailable 与自然短片 pending→ready。
- 生产历史事件快照批量回填：NOT_RUN（本轮明确不做历史批量补齐，KJ-R51-006 DEFERRED）。
- 生产故障注入（删缩略图文件、写权限失败、断电）：NOT_RUN（不获授权）。
- 真实遮挡画面触发缩略图 pending→回溯：LAB_VERIFIED（`concealment_frame` 夹具），生产自然样本 NOT_RUN。
- Safari / Firefox、IME 快捷键、概览/实时墙/多路布局改动：NOT_RUN（不在本轮范围）。
