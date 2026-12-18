# AUDIT-ROUND-43 — 统一问题登记册

**轮次**：Round 43（2026-12-18 UTC+8）　**基线**：v0.36.54（`f53f1a3`）　**交付**：v0.36.55（`942fb9d`）
**巡检范围**：生产只读巡检（部署前 10:45:00Z、部署后 11:00:19Z）、部署守卫 pre/post、容器日志时间窗、SQLite 只读查询、`/api/system/info` 管道计数。

## 本轮新问题

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R43-001 | 双镜头米家摄像机每镜头各开一条 CS2/P2P 会话，占满设备 2 个客户端槽位，米家 App 报“设备超过最大同时连接数量”无法观看 | 用户报告（m16928）+ 源码定位 + 生产日志 | 生产 v0.36.54，双镜头 CW500（`isa.camera.hlmax`，channels=2），两镜头都开录像/检测 | 部署前日志 16:17:29–30+08（本次抓取 10:45:00Z） | 持续（每次启动/重连） | 一台双镜头摄像机只占 1 个客户端槽位，米家 App 可同时观看 | 两条 `miss: connected`（`#2 via cs2+tcp`、`#1 via cs2+p2p`）各一条会话 = 2/2 槽位 | 米家 App 黑屏不可用 | P1 | 生产确认 + 源码确认 | 部署前日志两条连接；部署后 18:48:47.476+08 一条 `lens=…#1+#2 … shared=true dial_ms=389`；两镜头各约 3290 帧、motion_runs 109、events 1/1、clips 1/1；go2rtc issue #2105、micam 共享会话修复 | `internal/source/misssource` `Run()` 按 Channels 逐镜头 `runLens` → `lensOnce` 各自 `miss.NewClient` + `StartMedia(ch, quality, audio)`，每镜头一条会话 | FIXED（CODE_FIXED → LAB_VERIFIED → RELEASED → DEPLOYED → PROD_VERIFIED） | v0.36.55：`StartMedia("both")` 单会话请求两路画质；`Lens2Flag=0x1400000` 分流；音频投两路；channels≥2 走 `runShared`，≥3 仍逐镜头 | 生产日志只有一条 `#1+#2 … shared=true` 连接；两镜头帧/运动/AI/事件/短片都推进；设备槽位 1/2 |

**证据等级说明**：生产确认 = 生产日志/接口/数据库实际观察；源码确认 = 定位到具体文件与函数；LAB_VERIFIED = 合成/单元测试；DEPLOYED/PROD_VERIFIED 见主报告。

**未直接验证项**：米家 App 客户端实际观看（本机无米家 App，不能直接操作）；以设备槽位释放（2/2 → 1/2）作为根因消除证据，已请用户确认。

## 历史登记表（沿用原 ID）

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

## 巡检记录

- 部署前（v0.36.54，10:45:00Z）：5 相机/6 镜头，3 个录像镜头（indoor#1、yard#1、yard#2）均为 `ai_targets`；yard 两条连接；无 ERROR；磁盘 850G 可用。
- 部署后（v0.36.55，11:00:19Z）：版本 v0.36.55 `942fb9d`；6 镜头管道帧计数 3290–3708（yard#1/#2 约 3290，其他 3700 左右）；3 个录像镜头事件/短片 ready；yard 单条共享连接；无 ERROR。
- 配置未被本轮改动：`ai_targets`、pre5/post10、fallback true、segment 300、retain 10/30、ai_fps 2、clip true 5/10。

## 未运行项（NOT_RUN）

- 米家 App 客户端实际观看验证（本机无客户端）——待用户确认。
- 双镜头以上的多通道共享会话（无此设备）。
- 生产故障注入、强制断连重连压力（按约束不做）。
