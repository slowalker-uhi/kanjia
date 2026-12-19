# Round 47 审计登记册（AUDIT-ROUND-47）

登记时间：2026-12-19（UTC+8）；基线：v0.36.58（`13f57b5`）→ 交付 v0.36.59（`8101aaa`）。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`NOT_RUN`。

## 一、本轮新发现（KJ-R47-001）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R47-001 | 相机级 stalled 被音频帧刷新：逐镜头视频停滞时相机看门狗不重连 | 生产 AFTER 验收期间自然出现 + 源码审查 | 生产 v0.36.59 | 2026-12-19T12:32–12:34Z | 自动摄像头 camera-5/lens-1（小米云台，仅预览）间歇出现 2 次，约 17–74 秒后自愈 | 视频停滞超过 `StallAfter`（默认 10s）时 hub 判 stalled 并触发重连/恢复；概览能显示该镜头画面停滞 | `hub.Stats().Stalled` 用相机级 `s.lastFrame`（`dispatch` 对每个帧写入，包含音频帧），而逐镜头 `g.lastMS`（`lens_last_frame_ms`）只在视频帧更新；`pump` 停滞看门狗同样用相机级 `lastFrame`。结果是音频持续而视频停滞时相机级 `stalled=false`，看门狗不重连；概览用逐镜头 `last_frame_ms` 正确显示了「画面停滞」 | 预览镜头视频短时停滞时不自动重连，恢复依赖上游/客户端；本次在约 2 分钟后自愈，无录像损失（该镜头不录像） | P3 | PROD_CONFIRMED（概览显示与恢复）+ SOURCE_CONFIRMED（代码路径） | 生产 flow-after：桌面 12:32:28Z 最后画面 12:31:14Z（74s），m390 12:32:54Z 已恢复（有画面 3、停滞 0），m320 12:33:11Z 停滞 17s；12:34:02Z 健康报告全部 `online/running/stalled=false`、`alerts=0`；`stall-logs*.txt` 显示该相机 20:30:18Z 连接（cs2+p2p wan，dial 4531ms，首个关键帧 4531ms），无 stall/reconnect 日志；`internal/hub/hub.go` dispatch 对所有帧写 `s.lastFrame`，逐镜头 `g.lastMS` 仅 `!f.Audio`；`misssource` 音频帧 `Audio:true` 仍带 Lens；`internal/config/config.go` `Storage.Audio` 默认 true | 相机级在线/停滞以「任意帧」为活跃信号，未区分视频帧 | OBSERVING（本轮仅登记，未改 hub 看门狗；概览已用逐镜头视频帧时间正确显示） | 后续轮次评估：看门狗/停滞判定改用逐镜头视频帧时间，或区分音频/视频活跃；需评估对现有重连、录制与多镜头共享会话的影响 | 音频持续、视频停滞超过阈值时，相机级 `stalled` 能反映视频停滞并触发重连；正常音频不影响判定 |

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
| KJ-UI-R33-006 | 概览在线口径/重复横幅 | **FIXED（v0.36.59）→ PROD_VERIFIED**：五态汇总条与镜头表来自同一 `/api/cameras/health` 快照；在线不再用会话数冒充「路镜头」；告警按对象+原因合并为一份；健康/等待目标镜头不进横幅 | R47 |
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

## 三、生产只读巡检记录（部署前后）

- 部署前（2026-12-19T19:06Z 探测 + 20:28Z 守卫）：生产 v0.36.58（`13f57b5`，镜像 `8907ca19…`）；`record_mode=ai_targets`、`ai_enabled=true`、`event_clip_enabled=true`、`live=720/h264`；5 相机 6 镜头：camera-1（1 镜头，录像+检测）、camera-2（2 镜头，录像+检测）、camera-3/4/5（自动摄像头，仅预览，不录像不检测）。
- 部署前健康快照（19:20Z）：5 相机全部 `online=true running=true stalled=false`，帧计数推进；3 个 AI 目标镜头 `mode=ai_targets`、`configured=effective=applied=ai_targets`、`ai_healthy=true`、预缓冲 5.1–11.4s；3 个自动镜头 `record=false`、`ai_reason=detect_off`；`alerts?open=1` 为 0。
- 守卫 pre：0 failures；备份 `kanjia-20261219-202853.db`（digest `c8ff8e7cac953df6`）；上一镜像 `v0.36.58` 可回滚；数据库完整性 ok；相机 5；录像索引 7099；磁盘可用 850 GB。
- 部署（12:30:12Z 启动 v0.36.59）：加载镜像 `kanjia:v0.36.59`（`sha256:c7e89342…`），容器重建，`restarts=0`。
- 守卫 post：0 failures / 1 WARN（`event clip recoverable=208`，历史可恢复失败；`hard=0`）；版本 `kanjia v0.36.59 (8101aaa) go1.26.12`；镜像内二进制 `c4db55d5…` 与发布资产一致；相机 5→5、人物 3→3、人脸 26→26、标签 3→3；3 个 AI 镜头 PASS_IDLE（预缓冲 14.2/11.8/10.9s）；短片队列 `pending=1 total=19785`；存储 24h 4052.9 MB / total 5013.6 MB；短片文件核实 19785/19785（20589.4 MB，unverified 309，missing 0，unknown 0）；pipeline 6 镜头 9344 帧无 stale；无新 ERROR。
- 部署后探测（12:32:04Z）：版本 v0.36.59（`8101aaa`）；设置与镜头配置未变（`record_mode=ai_targets`、`ai_enabled=true`、`event_clip_enabled=true`、`live=720/h264`）；5 相机 6 镜头。
- 概览验收（12:32–12:34Z）：AFTER 14 张截图 + 3 条流程全部通过；汇总条 有画面 2 / 画面停滞 1 / 离线 0 / 状态未知 0 / 录像策略等待目标 3 与同刻健康快照一致；筛选只改表格不改 hash；主操作跳转正确；横幅 1 条且只点名真实停滞镜头；3 个等待目标镜头不进横幅；页面 overflow 全 0。
- 验收后只读复测（12:34:02Z 健康快照 + 12:38:58–12:39:58Z 60 秒轮询）：5 相机全部 `online/running/stalled=false`，逐镜头 `last_frame_ms` 年龄多在 300ms 内（camera-5 最大 1296ms），帧计数约 24 帧/秒推进；`alerts?open=1` 为 0 → 自然停滞已自愈。

## 四、NOT_RUN / 未验证

- 生产自然「离线」「状态未知」样本：窗口内未出现 → 仅 LAB 验证（`LAB_VERIFIED`）。
- 生产真实 AI 目标触发（等待目标镜头进入录制）：未出现，属既有 KJ-R34-003 OBSERVING；本轮只验证「等待目标（策略）」显示与不误报。
- 生产故障注入（断网、杀 ffmpeg、磁盘满、拔盘）：NOT_RUN。
- Safari / Firefox：NOT_RUN（验收使用真实 Chrome）。
- 概览以外的页面（事件页、实时墙、同步页、设置页、回放页）未改，仅回归确认。
