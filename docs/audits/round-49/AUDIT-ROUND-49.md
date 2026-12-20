# Round 49 审计登记册（AUDIT-ROUND-49）

登记时间：2026-12-20（UTC+8）；基线：v0.36.61（`692e89c`）→ 交付 v0.36.62（`d70e576`）+ v0.36.63（`8f46dd7`）+ `47bd8a9`（deploy_guard）。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`REPRODUCED_LAB`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`NOT_RUN`。

## 一、本轮条目（KJ-R47-001 更新、KJ-R49-001、KJ-R49-002）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R47-001 | 相机级 `stalled` 被音频帧刷新：逐镜头视频停滞时相机看门狗不重连，页面只显示在线/会话运行中 | R47 生产自然样本（auto camera-5 逐镜头 `last_frame_ms` 停滞 17–74s 而相机级 `stalled=false`）+ R49 源码复核 + LAB | 生产 v0.36.59→v0.36.61 / LAB | 2026-12-19T12:30Z 起至 2026-12-20 部署 v0.36.62 前 | 每次视频停滞而音频仍在到达 | 视频帧超过 `StallAfter` 未更新即判视频停滞，触发安全重连；页面显示视频画面停滞/正在恢复/恢复失败并在恢复后自动回到有画面/直播；音频帧不得刷新视频时间 | 旧 `hub`：`dispatch` 对每个帧（含音频）`lastFrame.Store(now)`；`Stats` 以 `lastFrame` 计算 `Stalled`；`pump` 以 `lastFrame` 判活；共享会话中单路视频停滞不会触发任何重连；前端只有 `cam.stalled` → 「画面停滞」，无恢复状态 | 视频停滞后不重连、直播画面冻结直到人工处理；页面误导为在线 | P1 | PROD_CONFIRMED（R47 自然样本）+ SOURCE_CONFIRMED + REPRODUCED_LAB + LAB_VERIFIED + CODE_FIXED + DEPLOYED；生产自动恢复 NOT_RUN | R47 自然样本（camera-5 逐镜头 last_frame 停滞 17–74s、相机级 stalled=false）；`internal/hub/video_stall_test.go` 5 项；`runs/r49/ui-harness.json` 62/62；`runs/r49/probe-after.json` 新字段；`flow-after.json` 概览 band 7 键（picture 3 / idle 3）与相机徽标 | 相机级/看门狗以含音频帧的 `lastFrame` 判活；共享会话无逐路停滞检测 | FIXED（v0.36.62 `d70e576`）→ DEPLOYED（生产 v0.36.62 03:06:04Z 启动，v0.36.63 04:23:39Z 启动）→ 状态语义 PROD_VERIFIED；自动恢复仅 LAB_VERIFIED | 视频/音频帧分开计时（`lastVideo`/`lastAudio`/`videoDelivered`）；视频停滞重连（单路 + 共享会话逐路，逐路尝试上限 3、冷却 `BackoffCap`，失败 `recovery_failed`）；`Stats`/`MediaHealth` 新字段并保持 `last_frame_ms`/`stalled` 视频语义；前端 7 态 band、实时瓦片覆盖层、相机徽标、运维媒体行；恢复后 5 秒轮询自动回「有画面/直播」 | 视频停滞在 `StallAfter`（10s）内触发重连；音频持续而视频停滞判 `video_stalled`；共享会话只重启需要的镜头且仅观看者时不重启；恢复首帧清状态并记 `recovered_at_ms`；页面无需刷新自动恢复；无生产自然样本时不得宣称生产自动恢复已验证 |
| KJ-R49-001 | 部署后 `deploy_guard post` 误报目标窗口缺段、启动日志固定 10 分钟窗口 | 部署 v0.36.62 后守卫 post 失败（1 FAIL）与 post2 失败（`face model loaded`）+ 源码复核 | 生产 v0.36.62 部署窗口 | 2026-12-20T03:06–03:50Z | 每次部署重启打断目标收尾窗口或启动日志早于 10 分钟 | 部署重启不应被当作产品录像缺口；启动日志从容器启动时刻读取 | 旧守卫固定 `docker logs --since 10m`；最近目标窗口（`first_seen−pre` 至 `last_confirm+post`）不区分容器启动，部署重启截断的目标窗口报 FAIL（`lens camera-1/lens-1 ... target confirmed 0.6 min ago: required window not fully covered (1 gap(s), first 9.6s)`）；失败消息 age 取 `mine[0]` 而非失败目标 | 每次部署都可能误报，掩盖真实缺段 | P2 | PROD_CONFIRMED + SOURCE_CONFIRMED + CODE_FIXED | 守卫 post 失败输出（`first 9.6s`、`face model loaded`）；部署时间线（旧容器停 03:06:01.439Z，新容器起 03:06:04.610Z，首段 03:06:40.502Z）；`runs/r49/guard-tests.log` 36 tests OK；v0.36.63 post 0 failures | 守卫未按容器启动时间界定目标窗口与日志范围 | FIXED（`47bd8a9`）→ 随 v0.36.63 发布/部署 → PROD_VERIFIED（post 0 failures） | `log_since_arg(StartedAt)`；`post` 读 `docker inspect StartedAt` 并用 `logs --since`；`recording_verdicts` 跳过窗口起点早于 `container_start_ms = now − uptime` 的目标窗口；失败信息用失败目标的确认时间；新增 3 项测试 | 部署重启后守卫不再因截断窗口误报；真实窗口内缺段仍 FAIL；容器启动后的目标窗口照常校验 |
| KJ-R49-002 | 静止新目标首次确认前无静止帧复核：确认延迟 13.05s 超过预缓冲 5s + 宽限 5s，目标窗口前段缺 6.8–8.0s | 守卫 post3/post4 FAIL（camera-2/lens-2 缺 8.0s、camera-2/lens-1 缺 6.8s）+ DB 目标窗口（first_seen 03:29:53.927Z、last_confirm 03:30:06.973Z）+ 源码复核 | 生产 v0.36.62 / LAB | 2026-12-20T03:29–03:50Z | 新目标静止且运动门控跳过推理时 | 新目标从首次出现起就获得静止帧复核，确认延迟不超过预缓冲+宽限（10s），目标窗口前段完整 | `presenceDue` 要求 `lastTargetMS > 0`（只有已确认目标才会设置），新出现的静止目标要等下一次运动帧才被推理；确认延迟 13.05s，`first_seen−pre` 早于首段开始 7.99s | 目标录像前段缺失 6.8–8.0s（可能漏掉出现瞬间） | P1 | PROD_CONFIRMED + REPRODUCED_LAB（单测）+ CODE_FIXED + DEPLOYED + PROD_VERIFIED（守卫 post） | DB 目标：`first_seen_ms 1797740993927`、`last_confirm_ms 1797741006973`（lag 13046ms）、window start `1797740988927`、segment start `1797740996920`（gap 7993ms）；`TestPresenceReconfirmStartsBeforeFirstTargetConfirm`；v0.36.63 守卫 post 0 failures、3 镜头 PASS_IDLE 预缓冲 12.4/11.2/11.4s | `presenceDue` 锚点依赖 `lastTargetMS`（已确认目标），而非最近真实运动 | FIXED（v0.36.63 `8f46dd7`）→ DEPLOYED（04:23:39Z 启动）→ PROD_VERIFIED（守卫 post 0 failures） | `presenceDue` 仅按 `lastMoveMS` 计时（60 秒窗口、每 5 秒一次，共用推理地板槽）；新测试；CHANGELOG/release notes/feature map 同步 | 新目标首次确认延迟不超过预缓冲+宽限；守卫最近目标窗口覆盖检查通过；不影响既有连续/移动/AI 目标录像 |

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
| KJ-R45-001 | Yard 双镜头 16:48 之后无可播录像（RECORD_POLICY_IDLE） | OBSERVING（已解释） | R45 |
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

## 三、生产只读巡检记录（部署前后）

- 部署前（2026-12-20T00:30:25Z 探测，`runs/r49/probe-before.json`）：生产 v0.36.61（`692e89c`，go1.26.12）；`record_mode=ai_targets`、`ai_enabled=true`、`event_clip_enabled=true`、`live=720/h264`；5 相机 6 镜头全部 online/running/stalled=false、帧计数 1.19M–2.57M、`last_frame_ms` 新鲜；camera-1/lens-1、camera-2/lens-1、camera-2/lens-2 为 AI 目标录像（record+detect），camera-3/4/5 为自动摄像头（不录像不检测）；alerts 0。BEFORE 截图 32 张（02:52:57Z）全部 `overflow_px=0`。
- 第一次部署（v0.36.62）：守卫 pre 0 failures（备份 `kanjia-20261220-110429.db`，digest `ba9eb3f550e5f8ff`）；镜像 `sha256:7f73b5010cf7…`，03:06:04Z 启动、`restarts=0`；守卫 post 1 FAIL（camera-1/lens-1 目标窗口被部署重启截断 9.6s，KJ-R49-001）；post2 1 FAIL（`face model loaded`，日志窗口固定 10 分钟）；修复守卫（`47bd8a9`）后 post3 1 FAIL（camera-2/lens-2 缺 8.0s，KJ-R49-002）、post4 1 FAIL（camera-2/lens-1 缺 6.8s，同 KJ-R49-002）。
- 第二次部署（v0.36.63）：守卫 pre 0 failures（备份 `kanjia-20261220-122213.db`，digest `6fc94db293e13d35`）；镜像 `sha256:593686c87fd3…`，04:23:39Z 启动、`restarts=0`；守卫 post **0 failures**：版本 `kanjia v0.36.63 (8f46dd7) go1.26.12`，镜像内二进制 `1cd40abc144c40cc` 匹配发布资产，相机 5→5、人物 3→3、人脸 28→28，3 个 AI 目标镜头 PASS_IDLE（预缓冲 12.4/11.2/11.4 秒），短片队列 pending=1 total=20730、`hard=0 recoverable=224`（WARN recoverable），pipeline 6 镜头 36125 帧，无新 ERROR。
- 部署后验收（04:27:24Z–04:28:49Z）：`runs/r49/probe-after.json` 版本 v0.36.63（`8f46dd7`），设置与镜头配置未变；健康接口含 `last_video_ms`/`last_audio_ms`/`video_age_ms`/`audio_age_ms`/`video_stalled`/`audio_active`/`lens_video_stalled`/`recovery_*`；5 相机 online/running/stalled=false，3 个录像镜头 `ai_targets`、`open=false`、`ai_healthy=true`，alerts 0。AFTER 32 张截图全部 `overflow_px=0`；`flow-after.json` 概览 band 7 键（有画面 3 / 等待目标（策略） 3，其余 0），镜头行显示「最后视频帧」「预缓冲 10.9 秒」，实时页瓦片正常，相机徽标「在线 · 最近有画面」，运维媒体行「在线 音频仍在到达 N 帧 · 刚刚」。
- 部署后守卫 post 在 v0.36.62 期间曾失败 4 次（重启截断 1 次、日志窗口 1 次、KJ-R49-002 2 次），均已在 v0.36.63 修复并复验 0 failures；详细命令输出见 `runs/r49/guard-post*.log`、`guard-pre*.log`、`guard-post63.log`。

## 四、NOT_RUN / 未验证

- 生产自然视频停滞与自动恢复：窗口内未出现视频帧停滞（无自然样本、未做生产故障注入）→ 自动重连、正在恢复画面、画面恢复失败、恢复后自动回直播仅 **LAB_VERIFIED**（hub 测试 5 项 + UI harness 62/62）；生产自动恢复 **NOT_RUN**。
- 共享会话逐路停滞的自动恢复：仅 LAB（hub 测试）；生产 CW500 双镜头当前正常，未做故障注入。
- 静止新目标确认延迟修复后的逐帧预窗口覆盖率：仅守卫 post 0 failures 与既有录像连续性证据，未单独做带时间标记的帧级测量。
- Safari / Firefox：NOT_RUN（验收使用真实 Chrome）。
- 生产故障注入（断流、磁盘满、杀进程）：NOT_RUN。
- 6 路实时墙同时可播回归：本轮窗口内 2 路录像镜头有画面、其余按真实状态显示，6 路全可播 NOT_RUN。
- 事件短片历史 `recoverable=224`（WARN）为历史 failed 行，`hard=0`，本轮未处理。
