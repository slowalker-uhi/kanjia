# 问题登记册 · Round 31

版本：`v0.36.37` → `v0.36.39`（`f4c0982`）　时间：2026-12-15（Asia/Shanghai）
状态词：OPEN / INVESTIGATING / FIXED / OBSERVING / DEFERRED / DISPROVED，加环境前缀（CODE / LAB / PROD）；验证等级 LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED / NOT_RUN / BLOCKED。

---

## 一、本轮新登记

### KJ-UI-R31-001 — 实时墙按相机级判断媒体可用、预算被启动中的坏镜头占用、概览把媒体不可用显示成在线
- 发现来源：Round 31 §5.2 代码核对 + 生产部署后观察
- 环境：PROD `v0.36.37` → `v0.36.38`/`v0.36.39`
- 观察窗口：2026-12-15 15:55–16:25 +08
- 频次：确定性
- 预期：按逻辑镜头判断媒体是否可用；只有确认不可用的镜头释放名额；启动中/未知状态不挤掉已出帧的镜头；概览/相机页的「在线」表示最近有画面而不是「会话在跑」
- 实际（旧）：`live.js` `cameraStalled()` 只读相机级 `live.stalled`；hub 的 `stalled` 只在 `Running && LastFrameMS > 0 && age > 10s` 才为 true，会话刚启动的 10 秒内为 false，离线相机因此短暂被当作 LIVE 占名额；同设备一个通道坏掉时相机级 `stalled` 不会反映；`overview.js` 连接列用 `liveStats(cam.id).running` 判在线；`cameras.js` 用 `running/subs`
- 业务影响：离线/启动中的镜头挤占四路预算，健康镜头（尤其异网非录像镜头）显示「等待资源」；概览绿色在线误导（KJ-R28-005 同类）
- 严重度：P1（可用性 + 状态可信）
- 证据等级：生产确认（部署后观察 + Playwright 复验）
- 证据：`live-product-round-31.json`、`evidence/shots-index-before.json` / `shots-index-after.json`
- 根因：媒体可用性没有 per-lens 数据（`gopState` 无时间戳），前端用相机级 `stalled` 与 `running` 代替「最近有画面」
- 状态：**FIXED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.38 `deb83a3` + v0.36.39 `f4c0982`）
- 修复：`hub.Stats.LensLastFrameMS`；`lensstate.js` `MEDIA_STATE`/`mediaState()`；`live.js` 两段预算（LIVE 优先，UNKNOWN 次之，UNAVAILABLE 不参与）+「恢复中」徽标 + 2 秒同步；`overview.js`/`cameras.js` 改用 `mediaState()` 与 `mediaOnline`
- 验收标准：生产默认 6 路 4 路直播 + 2 台断电相机「媒体不可用」；概览「媒体在线 3/5」+ 2 路「离线」；相机页 2 台「媒体不可用」；`node --test lensstate_test.mjs` 25 项通过
- 遗留：隔离环境「离线→恢复」自动播放计时、双镜头一坏一好、冷源/过期有界探测 NOT_RUN

## 二、历史条目状态（沿用原定义，不改写）

| ID | 原义 | 本轮状态 | 说明 |
|---|---|---|---|
| KJ-UI-R29-003 | WS 原型无服务端开关 | **FIXED / PROD_VERIFIED**（v0.36.37） | `stream.live_ws` 默认 false；三处 404 |
| KJ-UI-R29-002 | 实时墙预算被离线相机占满 | **FIXED / PROD_VERIFIED**（v0.36.36） | 本轮升级为 per-lens（KJ-UI-R31-001） |
| KJ-UI-R29-001 / KJ-UI-R19-002 | 六路同页 / H1 连接饥饿 | **PARTIAL**（WS 默认关，未接入实时页） | 本轮未动 |
| KJ-AI-R29-001 | 补检同轨迹续写未收成一条事件 | **CODE_FIXED（单测）b54bbdb；LAB/真模型 NOT_RUN；未发布** | 本轮未做真实回归 |
| KJ-AI-R29-002 | B 帧 H.264 offers=0（P1） | **OPEN（本轮受控夹具未复现）** | 本轮用 x264 bf=2 的 720p/15fps H.264 经生产 ffmpeg 5.1 的 Extractor 与 rtspsource→Extractor 两条路径实测均正常解码（decoded 8/7）；R29 的夹具/发布条件未复现（其 raw .h264 循环发布会让 ffmpeg 报 Timestamps are unset 并退出，接收端 0 帧）。见 `evidence/decode-bframes-round-31.json` |
| KJ-R28-005 | 概览在线 vs 运维媒体不可达语义 | **FIXED（本轮，KJ-UI-R31-001）** | 概览/相机改用媒体语义 |
| KJ-R28-001 | publish 草稿按 tag 查 404 | **FIXED / PROD_VERIFIED** | v0.36.38/v0.36.39 自动公开 5 资产 |
| KJ-R28-002 | AI 计数撕裂 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-R28-003 | 同一停留写两个事件 | **CODE_FIXED；真实未通过** → KJ-AI-R29-001 | 保持 |
| KJ-R28-004 | faces_quarantined 语义 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-AI-R27-002 | run.ais 重建映射 | **CODE_FIXED；回归 NOT_RUN** | 未做 |
| KJ-R27-005 | integration ffmpeg 403 | **FIXED / 已实测** | 保持 |
| KJ-R21-003 | starved 重连发起方未知 | **OBSERVING** | 两台断电相机仍重连（offline+stalled） |
| KJ-R14-003 | 导出混合音轨 | **OPEN（历史）** | 保持 |
| KJ-R18-004 | 备份轮转误删 | **FIXED / 保护中** | 本轮新增 2 份 pre 备份（160300、161302） |
| KJ-R18-001 | 纯视频 Theora/Ogg | **LAB_VERIFIED + DEPLOYED** | 保持 |

## 三、对历史登记表的更正

- KJ-AI-R24-002（远景小目标）与 KJ-AI-R22-002 / KJ-AI-R23-001 / KJ-AI-R24-001（匿名事件归属）继续作为两个独立条目，R30 已纠正，本轮保持。
- KJ-R28-001 自动发布在 v0.36.38、v0.36.39 再次验证（release 49492791396、49494268065 均自动公开 5 资产）。

## 四、未验证 / 未做（NOT_RUN）

| 项 | 原因 |
|---|---|
| 隔离环境离线→恢复自动播放计时、双镜头一坏一好、冷源/过期有界探测（§5.2–5.3） | 本轮只做代码与生产自然状态验证 |
| WS 接入真实 `#/live`（§5.4） | 未做 |
| AI 连续性 b54bbdb 真模型回归（§6.1） | NOT_RUN |
| B 帧 P1 定位与修复（§6.2） | NOT_RUN |
| 真实动态素材/标注/资源（§6.3） | NOT_RUN |
| `.39` 逐镜头覆盖、`.38+161302` 隔离恢复、最终候选 Integration（§7） | NOT_RUN |
| 平板 1024×768、设置全部分区、事件/回放/交互截图（§8） | NOT_RUN |
| 生产/云端 `.38/.39` 后完整清理（§8.2） | PARTIAL |

## 五、证据索引（`evidence/`）

| 文件 | 内容 |
|---|---|
| `shots-index-before.json` | v0.36.37 生产截图索引（5 张，视口、overflow、tile 状态） |
| `shots-index-after.json` | v0.36.39 生产截图索引 |
| `live-product-round-31.json` | 新旧用户任务、同窗 API 每镜头字段、Playwright 结果 |