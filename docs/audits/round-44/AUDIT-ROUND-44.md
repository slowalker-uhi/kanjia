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
