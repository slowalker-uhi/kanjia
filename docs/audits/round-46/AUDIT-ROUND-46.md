# Round 46 审计登记册（AUDIT-ROUND-46）

登记时间：2026-12-19（UTC+8）；基线：v0.36.57（`60a3bde`）→ 交付 v0.36.58（`13f57b5`）。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`NOT_RUN`。

## 一、本轮新发现（KJ-R46-001..004）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R46-001 | 事件页缺少短片状态汇总与按状态筛选 | 负责人需求 + 源码审查 | 源码/生产 v0.36.57 | — | 每页 | 顶部显示真实的可播放 / 生成中 / 可恢复失败 / 无可用源素材或策略阻止数量，可点击筛选 | v0.36.57 仅有「仅有切片/无切片」二元筛选（`clip_path` 判定），无汇总条，`/api/events` 无状态计数与 `clip_state` 参数 | 用户不知道有多少短片可播、多少可恢复失败、多少无素材，无法直达 | P2 | SOURCE_CONFIRMED → CODE_FIXED → LAB_VERIFIED → RELEASED → DEPLOYED → PROD_VERIFIED | `store/events.go` EventFilter/EventClipSummary；`handlers_events.go` `clip_state`/`clip_summary`；生产 `ui-events-round-46.json` `prod_events_api`（total 20190 / playable 19359 / generating 0 / recoverable 139 / unavailable 99 / none 593，五桶列表与汇总一致，非法值 400） | 事件列表只有 `has_clip` 二值过滤，前端无状态汇总层 | FIXED（v0.36.58，生产已验证） | `EventFilter.ClipState` + `EventClipSummary`（同一 `eventWhere`，仅清 `ClipState`）；`handleListEvents` 解析 `clip_state` 并返回 `clip_summary`；`events.js` `#evBand` 汇总条（点击复用筛选、再点取消、持久化）；SSE/`applyPending` 同步更新汇总 | 生产汇总与五个筛选列表总数逐项一致；非法 `clip_state` 返回 400 与可读消息；窄屏汇总条横向滚动且页面 overflow 0 |
| KJ-R46-002 | 事件短片重试/轮询不在原地、无防重复、失败原因不可读 | 源码审查 + 负责人需求 | 源码 v0.36.57 | — | 每次重试 | 单事件重试原地刷新，不关闭重开弹窗；进行中防重复；失败给可读原因 + 再次重试，保留事件 ID / 请求时间 / 后端状态；无素材不无限重试 | `openDetail` 重试 `onclick` POST 后 `m.close(); openDetail(id)` 重开弹窗；pending 轮询只认 `clip_state==="pending"`（不含 collecting/processing/queued）；后端 `RetryEventClip` 无在途去重，`unavailable/blocked` 重复调用仍返回 200；错误仅 404/500，无结构化 code | 弹窗闪烁、可并发重复裁剪、失败原因不可读 | P2 | SOURCE_CONFIRMED → CODE_FIXED → LAB_VERIFIED → RELEASED → DEPLOYED → PROD_VERIFIED（错误路径） | `runtime/clips_backfill.go` 哨兵错误与 `clipRetry` 在途表；`handlers_events.go` 409/502 映射；生产 `prod_events_api` 重试 19506（409 `clip_no_source` → `unavailable/no_source`）、`prod_retry_no_anchor` 17556（502 `clip_cut_failed` → `failed/cut_failed`）；LAB harness 32/32（双击仅 1 次 POST、pending→ready 原地轮询不重开弹窗、失败显示原因并可再次重试） | 重试流程缺少服务端幂等与前端原地状态机 | FIXED（v0.36.58，错误路径生产已验证；成功路径仅 LAB） | `ErrClipRetryInProgress/ErrClipBlocked/ErrClipNoSource/ErrClipCutFailed`；`RetryEventClip` 在途去重、拒绝 blocked/unavailable、裁剪前置 `processing`、失败落 `failed/cut_failed`；`handleEventClipRetry` 映射 409/502；`openDetail(id, opts)` 重写（`paint`/`startPoll`/`doRetry`、`retryBusy`、`retryAt`、`retryMsg`、成功后原地播放器）；`applyFresh` 同步列表与汇总 | LAB 32/32；生产真实重试返回 409/502 与可读消息并落终态；生产 `clip_summary` 随重试正确变化（recoverable 139→138，unavailable 99→100） |
| KJ-R46-003 | 事件缩略图占位只有「无快照」，缺事件上下文（关闭 KJ-UI-R21-001） | 历史登记 + 源码审查 | 源码 v0.36.57 | — | 无缩略图时 | 无缩略图时显示事件类型、镜头名、时间、短片状态 | `.ev-shot-ph` 仅文本「无快照」 | 无法从占位分辨卡片内容与短片状态 | P3 | SOURCE_CONFIRMED → CODE_FIXED → LAB_VERIFIED → RELEASED → DEPLOYED → PROD_VERIFIED | `events.js` `card()` 占位三行；`app.css` `.ev-shot-ph-type/time/state`；LAB harness 断言占位文本；生产 AFTER 26 张截图 | 旧占位只有单一文本节点 | FIXED（v0.36.58）；KJ-UI-R21-001 → FIXED | 占位改为类型点+标签+镜头名、时间、短片状态（`clipMain().state` 与颜色类），只用现有主题变量与图标 | LAB 断言占位三行内容；暗/亮 × 390/320 可读且不压住状态徽标；页面 overflow 0 |
| KJ-R46-004 | 部署守卫把历史 failed+recoverable 合计当硬失败，长期 WARN | R45 巡检 WARN + 源码审查 | 生产 v0.36.57 | 部署前后 | 每次部署 | 区分历史可恢复失败与当前硬失败 | `ClipUsage.Failed = failed + recoverable`；`clip_verdicts` 在 `failed != 0` 时 WARN（failed=138/139），掩盖真正硬失败 | 守卫告警疲劳，硬失败可能被忽略 | P3 | SOURCE_CONFIRMED → CODE_FIXED → LAB_VERIFIED → RELEASED → DEPLOYED → PROD_VERIFIED | `store/events.go` `ClipUsage.Recoverable`；`scripts/deploy_guard.py` `clip_verdicts`；`scripts/test_deploy_guard.py` 新增 2 项（32 OK）；生产 guard post：`PASS event clip failures hard=0 recoverable=139 total_failed=139`、`WARN event clip recoverable recoverable=139` | 失败计数把可恢复项混入硬失败 | FIXED（v0.36.58，生产已验证） | `ClipUsage` 新增 `recoverable`；守卫计算 `hard = failed − recoverable`，硬失败为 0 时 failures PASS，单列 `event clip recoverable` WARN；新增测试 `test_historical_recoverable_failures_are_split_from_hard`、`test_hard_failure_still_warns` | 生产 guard post 显示 hard=0 / recoverable=139；硬失败 >0 时仍 WARN（单测） |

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
| KJ-UI-R21-001 | 事件缩略图占位仅「无快照」 | FIXED（v0.36.58，见 KJ-R46-003） | R46 |
| KJ-UI-R33-006 | 概览在线口径/重复横幅 | OPEN（本轮未触碰，回归确认无改动） | R33 |
| KJ-R34-003 | 生产实时 AI 目标触发未在窗口内自然出现 | OBSERVING | R34 |
| KJ-R37-006 | 生产 record_mode 曾被改为 ai_targets 约 8 分钟（负责人确认本人操作） | OBSERVING（无新证据） | R37 |
| KJ-R44-001 | 异地低带宽镜头 WS/MSE 起播短暂「缓冲中」 | OBSERVING（P3） | R44 |
| KJ-R45-001 | Yard 双镜头 16:48 之后无可播录像（RECORD_POLICY_IDLE） | OBSERVING（已解释） | R45 |
| KJ-R45-002 | 回放页固定 16:9 黑底舞台、无状态栏/空档面板/原因解释 | FIXED（v0.36.57） | R45 |
| KJ-R45-003 | 多路同步页点击后各镜头不能正确播放 | FIXED（v0.36.57） | R45 |
| KJ-R45-004 | 仅深色主题；时间轴/同步 canvas 硬编码颜色 | FIXED（v0.36.57） | R45 |
| KJ-R45-005 | 移动事件缺少可解释分类与治理参数 | FIXED（v0.36.57） | R45 |
| KJ-R45-006 | 镜头设置接口 `writeErr(&apiError{…})` 指针错误使 400 变 500 | FIXED（v0.36.57） | R45 |
| KJ-R45-007 | 录像/时间轴查询缺少时间范围校验 | FIXED（v0.36.57） | R45 |

## 三、生产只读巡检记录（部署前后）

- 部署前（2026-12-19T05:21Z 只读 DB 探测 + 08:00Z 守卫）：生产 v0.36.57（`60a3bde`，镜像 `b31866dc015f…`）；`record_mode=ai_targets`、`ai_enabled=true`、`event_clip_enabled=true`、`live_codec=h264`、`live_height=720`；5 相机 6 镜头（3 个录制镜头继承全局 AI 目标模式，3 个 auto 镜头不录不检）。
- 事件短片分布（部署前 DB）：`clip_status` 空 18194、ready 1685、recoverable 139、unavailable 83、partial 35；可恢复错误 `restart` 134 / `no_anchor` 5；合计 20136（可播 19305、生成中 0、可恢复 139、不可恢复 83）。139 条可恢复项均为 motion 事件（`clip_path` 为空、`restart`），来自容器重启。
- 守卫 pre：0 failures；备份 `kanjia-20261219-160059.db`（digest `7a1f7d7b9bbf2c27`）；相机 5；录像索引 7195；磁盘可用 850 GB。
- 部署后（08:02:28Z 启动 v0.36.58）：守卫 post 0 FAIL / 1 WARN；版本 `kanjia v0.36.58 (13f57b5)`；镜像内二进制 `1ec1417b…` 与发布资产一致；restarts=0；相机 5→5、人物 3→3、人脸 25→25、标签 3→3；3 个 AI 镜头 PASS_IDLE（预缓冲 11.7/11.7/11.6s）；短片队列 pending=0 total=19359；`event clip failures hard=0 recoverable=139 total_failed=139`；存储 24h 3967.8 MB / total 3984.9 MB；短片文件核实 19359/19359（19560.7 MB，unverified 238，missing 0，unknown 0）；pipeline 6 镜头 7836 帧无 stale；无新 ERROR。
- 事件 API 只读探测（08:05:09Z）：`clip_summary` total 20190 / playable 19359 / generating 0 / recoverable 139 / unavailable 99 / none 593；五个 `clip_state` 列表总数与汇总一致且汇总不随筛选变化；非法 `clip_state` 返回 400；可恢复样本 19506/19504/19503/19501/19500（motion，`clip_status=recoverable`，`clip_error=restart`，`raw_status=none`）。
- 生产真实重试（验收动作，负责人授权范围内）：19506 → 409 `clip_no_source` → 1.58s 后 `unavailable/no_source`；17556（`no_anchor`，原始录像部分覆盖 971ms）→ 502 `clip_cut_failed` → `failed/cut_failed`。重试后汇总 `recoverable 138 / unavailable 100`；剩余可恢复 137 条保持原状（未批量回填、未删除）。
- 验收后只读复测（08:23:58Z）：AFTER 26 张截图 + 3 条流程（desktop/m390/m320）全部通过，详见 `flow-after.json` 与 `ui-events-round-46.json`。

## 四、NOT_RUN / 未验证

- 生产成功重试路径（pending → ready）：窗口内可恢复事件均为 `no_source`/`no_anchor`，无成功样本；成功路径仅 LAB（mock）验证 → LAB_VERIFIED，不写成 PROD_VERIFIED。
- 生产 `generating` 自然样本：0（探测时刻）；非零生成态仅 LAB 验证。
- 生产故障注入（断网、杀 ffmpeg、磁盘满）：NOT_RUN。
- Safari / Firefox：NOT_RUN（验收使用真实 Chrome）。
- 批量回填历史短片 / 删除历史失败记录：按约束未做。
- 概览页（KJ-UI-R33-006）、设置页、实时墙、同步页：本轮未改，仅回归确认。
