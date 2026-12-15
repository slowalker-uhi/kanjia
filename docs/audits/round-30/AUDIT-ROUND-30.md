# 问题登记册 · Round 30

版本：`v0.36.36` → `v0.36.37`（`2fa4f98`）　时间：2026-12-15（Asia/Shanghai）
状态词：OPEN / INVESTIGATING / FIXED / OBSERVING / DEFERRED / DISPROVED，加环境前缀（CODE / LAB / PROD）；验证等级 LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED / NOT_RUN / BLOCKED。

---

## 一、本轮新登记

### KJ-UI-R29-003 — 实验性 WebSocket 实时传输原型在正式镜像中无服务端开关
- 发现来源：Round 30 §5.1 实际启用边界核实（代码 + 生产探针）
- 环境：PROD `v0.36.36`（`9d740be`）
- 观察窗口：2026-12-15 15:08–15:18 +08
- 频次：确定性
- 预期：未通过安全门禁的实验传输默认关闭；禁用时不允许建立媒体消费者，LAB 页不可访问
- 实际：`router.go:216` `mux.HandleFunc("GET /api/live/ws", s.handleLiveWS)` 无 `requireAuth`、无 feature gate；`web.go` `//go:embed dist` 服务整棵静态树。生产实测 `GET /muxlab.html` 200、`/assets/js/livews.js` 200；同源 WebSocket 用有效会话 token 首消息 `auth` 后返回 `{"type":"ready"}`，`sub` index0 后返回 `subscribed`/`lane`/`audio`
- 业务影响：知道会话 token 的客户端可建立 WS 媒体消费者（受 hub 订阅与 ffmpeg 转码影响），而该原型的权限/lease/背压门禁未验证
- 严重度：P1（安全边界）
- 证据等级：生产确认
- 证据：`evidence/ws-gate-prod.json`
- 根因：Round 29 原型只以「实时墙未调用、只挂 LAB 页」当作默认关，服务端未实现开关，静态树原样发布
- 状态：**FIXED / RELEASED / DEPLOYED / PROD_VERIFIED**（`ad1561d` → v0.36.37）
- 修复：`stream.live_ws`（默认 false）；关闭时 `/api/live/ws` 升级前 404 `live ws is disabled`，`/muxlab.html` 与 `/assets/js/livews.js` 404；打开后进入原型原流程。测试 `TestLiveWSPrototypeIsOffByDefault` / `TestLiveWSFlagOpensThePrototype`
- 验收标准：默认配置下三处 404、WS 握手被拒；打开开关后页面可访问且 handler 越过 gate；实时墙 4 路直播不受影响。已全部生产复验
- 遗留：开关打开后的协议安全加固（Origin 空值、首消息认证并发上限、镜头权限、lease 绑定用户/会话、字节级内存上限、写 deadline、代次/竞态）NOT_RUN，生产保持关闭

## 二、历史条目状态（沿用原定义，不改写）

| ID | 原义 | 本轮状态 | 说明 |
|---|---|---|---|
| KJ-AI-R29-001 | 补检同轨迹续写未收成一条事件 | **CODE_FIXED（单测）；LAB_VERIFIED NOT_RUN；未发布** | 根因：`ai.go:678` 跳过帧 `tracker.Update(nil,now)` + `tracker.go:79` maxMisses=5 → 约 2.5 s 丢轨；`stillTracker` id 从 `1<<40` 与普通 id 不交集。修复：跳过帧不再老化 tracker（未推理≠负证据）；floor 分支 `floorConfirm()` 先把检测交给普通 tracker 复用 id，再由 still 两遍规则确认；`stillTracker.confirm` 保留传入的 TrackID。测试 `TestFloorConfirmationKeepsTheMotionTrackID`、`TestStillConfirmKeepsAProvidedTrackID`；`go test ./internal/runtime` 通过。真实模型/受控片段/真实素材与资源 NOT_RUN |
| KJ-AI-R29-002 | 带 B 帧 H.264 流 offers=0（AI 静默） | **OPEN**（本轮未处理） | `decode.go` `Extractor`：`fflags nobuffer`、`-err_detect explode`、`first()` 等关键帧；需按 §6.1 分层定位 |
| KJ-UI-R29-001 | 六路同页需要多路复用传输 | **LAB_VERIFIED**（原型，现默认关） | 本轮加 `stream.live_ws` 开关；未接入实时墙 |
| KJ-UI-R29-002 | 实时墙媒体预算被离线相机占满 | **FIXED / RELEASED / PROD_VERIFIED**（v0.36.36） | 本轮复验：4 路直播（含异网前台）+ 2 离线不占名额；自动恢复边界（同设备多镜头、冷源、过期）NOT_RUN |
| KJ-UI-R19-002 | H1 多路媒体连接饥饿 | **PARTIAL** | 四路安全降级保持；WS 产品化未完成 |
| KJ-R28-005 | 概览在线 vs 运维媒体不可达语义 | **PARTIAL / OBSERVING**（本轮未处理） | 本轮只读：health 同窗 online/stalled 一致；UI 语义未修 |
| KJ-R28-001 | publish 草稿按 tag 查 404 | **FIXED / PROD_VERIFIED** | v0.36.36（draft id 482780980）与 v0.36.37（publish 自动公开 5 资产，07:14:41Z）已闭环 |
| KJ-R28-002 | AI 计数撕裂 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-R28-003 | 同一停留写两个事件 | **CODE_FIXED；真实未通过** → KJ-AI-R29-001 | 保持 |
| KJ-R28-004 | faces_quarantined 语义 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-AI-R27-002 | run.ais 重建映射 | **CODE_FIXED；回归 NOT_RUN** | 本轮未做 |
| KJ-R27-005 | integration ffmpeg 403 | **FIXED / 已实测** | 保持 |
| KJ-R21-003 | starved 重连发起方未知 | **OBSERVING** | 本轮 health：两台离线相机 reconnects 8（新窗口），offline+stalled；未定位发起方 |
| KJ-R14-003 | 导出混合音轨 | **OPEN（历史，未触碰）** | 保持 |
| KJ-R18-004 | 备份轮转误删 | **FIXED / 保护中** | 本轮 6 份 DB 备份 + backup guard 保持；`--backup` 新增 143755、151159 |
| KJ-R18-001 | 纯视频 Theora/Ogg | **LAB_VERIFIED + DEPLOYED** | 保持 |

## 三、对历史登记表的更正（§8.4 要求）

- `KJ-AI-R24-002`（远景小目标）与 `KJ-AI-R22-002 / KJ-AI-R23-001 / KJ-AI-R24-001`（匿名事件归属）不是同一问题：R29 登记表把两者混为一项，恢复为两个独立条目，小目标为独立 DEFERRED/OPEN 项。
- `KJ-R28-001` 已在 v0.36.36/v0.36.37 的真实 tag 自动发布中验证，不再列为未验证。
- `KJ-UI-R29-002` 的四路热修复已生产验证；其自动恢复边界（`cam.id` 级 `stalled`、冷源无消费者、状态过期）仍是待验项，单列不并入已修结论。

## 四、未验证 / 未做（NOT_RUN）

| 项 | 原因 |
|---|---|
| WS 协议安全加固与测试（§5.2） | 本轮到点，仅完成启用边界 gate |
| WS 接入真实 `#/live`（§5.3） | NOT_RUN |
| WS 性能/故障/音频/租约验收（§5.4） | NOT_RUN |
| 预算自动恢复边界（§5.5） | NOT_RUN |
| B 帧 offers=0 根因/修复（§6.1） | NOT_RUN |
| 事件连续性 normal→floor→normal（§6.2） | 代码修复+单测（CODE_FIXED）；受控真模型回归/LAB/真实素材 NOT_RUN；未发布 |
| 真实动态素材/标注/资源/run.ais（§6.3） | NOT_RUN |
| `.37` 逐镜头覆盖（§7.1） | NOT_RUN |
| `.35+143755` 隔离恢复（§7.2） | NOT_RUN |
| 最终候选 Integration（§7.3） | NOT_RUN |
| 真实 `.37` 生产截图 ZIP（§8.2） | NOT_RUN |
| 生产/云端 `.37` 后完整清理（§8.3） | PARTIAL |

## 五、证据索引（`evidence/`）

| 文件 | 内容 |
|---|---|
| `ws-gate-prod.json` | .36 vs .37 的 `/muxlab.html`、`/assets/js/livews.js`、`/api/live/ws` 实测 |
| `livewall-v0.36.37.json` | v0.36.37 默认 6 路实时墙 9 个采样（别名镜头、badge/idle/video 状态） |