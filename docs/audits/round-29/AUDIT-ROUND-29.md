# 问题登记册 · Round 29

版本：`v0.36.35`（`7a54ef3`）　时间：2026-12-15（Asia/Shanghai）
字段固定：ID / 标题 / 发现来源 / 环境 / 观察窗口 / 频次 / 预期 / 实际 / 业务影响 / 严重度 / 证据等级 / 证据 / 根因 / 状态 / 修复 / 验收标准。
状态词：OPEN / INVESTIGATING / FIXED / OBSERVING / DEFERRED / DISPROVED，加环境前缀（CODE / LAB / PROD）；另用 LAB_VERIFIED / DEPLOYED / PROD_VERIFIED / NOT_RUN / BLOCKED 说明验证等级。

---

## 一、本轮新登记

### KJ-AI-R29-001 — b908aff 的同轨迹续写没有把持续静止存在收成一条事件
- 发现来源：本轮受控静止片段回归（R27 片段，90 s）
- 环境：LAB（kanjia:v0.36.32 vs kanjia:r29，supp 10/0）
- 观察窗口：2026-12-15 11:50–11:58（各 90 s）
- 频次：确定性复现
- 预期：一个持续静止存在只产生 1 条人形事件（或按 120 s 最大跨度分段但同一活动可关联）
- 实际：旧 v0.36.32 supp 10 → 5 条 person 事件（7.32/23.3/38.81/53.31/83.3 s 起）；新 kanjia:r29（含 b908aff）supp 10 → 4 条（6.85/37.28/52.85/67.26 s 起）；基线 supp 0 → 3 条运动边沿事件。floor_runs 8、floor_confirmed 5（旧）/6（新）证明补检真实触发；事件行 `track_ids=null`。
- 业务影响：同一停留仍可能多次告警/多条事件
- 严重度：P1
- 证据等级：LAB 复现确认（受控贴片）
- 证据：`evidence/still-old-10.json`、`still-new-10.json`、`still-new-0.json`
- 根因（代码级定位）：normal 轨迹在静止期每 0.5 s 的跳过帧被 `ai.go:678` `tracker.Update(nil, now)` 老化，`tracker.go:79` `maxMisses=5` → 约 2.5 s 丢弃；floor 确认的检测来自 `stillTracker`（`ai_supplement.go:34` `supplementIDBase=1<<40`），与普通 tracker id 不交集；`extendOpen`（`ai.go:310`）在 gap 之后只认 `sharesTrack` 交集。故 b908aff 续写在 normal→floor 处必然失效；需统一匿名 ID 或静止期重绑轨迹，不能只放大时间窗
- 状态：**OPEN**（LAB 复现）
- 下一步：读 `attachTracks`/`stillTracker`/`supplementIDBase`，让 normal→floor→normal 共用同一匿名轨迹键；补单测与受控回归；真实许可静止视频 + 独立标注 NOT_RUN

### KJ-AI-R29-002 — 带 B 帧的 H.264 流让解码管线 0 offers（motion/AI 静默）
- 发现来源：本轮静止片段首次运行（两个镜像均 offers 0，camera frames 增长）
- 环境：LAB（kanjia:v0.36.32 与 kanjia:r29 均复现）
- 观察窗口：2026-12-15 11:45–11:50
- 频次：确定性（该片段）
- 预期：H.264（含 B 帧）流应进入解码/运动/AI
- 实际：camera online、frames 18→394、last_key_ms 正常、两个 ffmpeg 均在跑，但 offers=0；改用 `-bf 0` 重编码后 offers 181。合成 testsrc2（无 B 帧）正常。
- 业务影响：若真实摄像头输出 B 帧流，运动/AI 会静默失效（录像不受影响）
- 严重度：P2
- 证据等级：LAB 复现确认
- 证据：`evidence/still-clip.json`；过程见 `runs/r29/still_ab.py` 历史输出
- 根因（推断）：`internal/source/rtspsource` 的 access-unit 切分或 `media.Classify` 关键帧判定对 B 帧流把 Keyframe 判为 false，`decode.Extractor.Write` 在 `skipping=true` 时丢弃全部非关键帧，`first()` 永不返回 → 不启动 ffmpeg 解码（注：实测解码 ffmpeg 进程存在，与推断不完全一致，需进一步定位）
- 状态：**OPEN**（LAB 复现，根因未最终定位）
- 下一步：用 B 帧片段单独复现并打印 `media.Classify` 结果与 extractor 状态

### KJ-UI-R29-001 — 六路同页需要多路复用传输（KJ-UI-R19-002 / KJ-R28-006 的回应）
- 发现来源：R28 登记 KJ-R28-006（六路 NOT_RUN）
- 环境：LAB（kanjia:r29，2 源→6 逻辑镜头）
- 观察窗口：2026-12-15 11:30–11:38
- 预期：6 路同页持续解码且 API/SSE 不被饿死
- 实际：WS 复用 6 路：每镜头帧增量 358–411/30 s、API p95 72.7 ms（0 超时）；同页 6 条 HTTP `/api/live` 并发对照 p95 897.6 ms、6 超时
- 业务影响：六路实时墙在 HTTP/1.1 下会饿死页面请求
- 严重度：P1（历史）
- 证据等级：LAB_VERIFIED（原型）
- 证据：`media-transport-round-29.json`、`evidence/mux-*.json`
- 状态：**LAB_VERIFIED**（原型，默认关，未接入生产实时页）
- 下一步：接入实时页（开关/实验标记）、慢消费者冻结测试、音频/权限/背压完整验证、真实六路源

---

### KJ-UI-R29-002 — 实时墙的媒体预算被离线相机占满，在线异网镜头永远不取流
- 发现来源：用户报告（生产主机异网摄像头无法播放；3 台异网相机中 2 台为电源离线）
- 环境：PROD v0.36.35（7a54ef3），默认实时墙 6 路选中
- 观察窗口：2026-12-15 14:25–14:45（Asia/Shanghai）
- 频次：确定性复现
- 预期：6 路选中时 4 路媒体预算分配给能出帧的镜头；离线相机不占名额，未取流的格子有明确状态
- 实际：`views/live.js` 的 `syncStreams()` 按选择顺序把 4 个名额分给前 4 路；离线相机 2-1（`stalled=true`）占住第 4 个名额等待关键帧，在线的前台异网相机排第 6 位，从未发起 `/api/live` 请求，徽标永远「连接中」。单镜头 `#/live?lens=…` 与 `GET /api/live/<lens>` 实测正常（readyState 4、848×480、moof/mdat 持续；服务端 HEVC→H.264 480p 转码 + AAC）。
- 业务影响：离线/无画面相机挤占媒体名额，能播的异网镜头不播放；用户看到「异网摄像头无法播放」
- 严重度：P1（可用性）
- 证据等级：生产确认（Playwright 复现；修复后生产复验）
- 证据：`evidence/live-budget-before-after.json`（镜头/相机已别名）
- 根因：`internal/web/dist/assets/js/views/live.js:36` `MEDIA_BUDGET = 4`；`syncStreams()` 未过滤 `liveStats(cam.id).stalled` 的相机；`else if (!want && have)` 只在已有 entry 时更新 idle，从未取流的 tile 保持模板徽标「连接中」且 idle 隐藏
- 状态：**FIXED / RELEASED / PROD_VERIFIED**（v0.36.36，2026-12-15 发布并部署）
- 修复：`cameraStalled()` 读取 hub 快照 `stalled` 并排除出预算分配；`paintIdleTile()` 为未取流格子显示「离线 / 相机离线，取不到画面」或「等待资源」；2 s 统计定时器重新调用 `syncStreams()`，相机掉线释放名额、恢复后自动接上
- 验收标准：默认 6 路下 4 路持续直播（3 路录像镜头 + 在线前台异网镜头），两台断电相机显示「离线」且不占名额；`check_js_syntax` / `check_encoding` 通过；生产复验通过
## 二、历史条目状态（沿用原定义，不改写）

| ID | 原始定义 | 本轮状态 | 说明 |
|---|---|---|---|
| KJ-AI-R27-001 | 运动门限把静止整段跳过；低频补检（默认关） | **LAB_VERIFIED**；事件连续性见 KJ-AI-R29-001 | 本轮补检真实触发（floor_runs 8、floor_confirmed 5–6） |
| KJ-AI-R27-002 | 重建镜头后 `/api/ai/status` 报冻结旧检测器 | **CODE_FIXED**；回归 **NOT_RUN** | 本轮未做开关/重连回归 |
| KJ-R27-003 | 部署远端 sha 校验 | **FIXED / PROD_VERIFIED（R28）** | 本轮无部署 |
| KJ-R27-004 | race 测试 viewer_wait_ms | **FIXED（R28）** | 保持 |
| KJ-R27-005 | integration install ffmpeg 403 | **FIXED / 已实测** | run 49459766913 integration success（6bba6f0 后首次） |
| KJ-R27-006 | v0.36.31 被页面烟测拦下 | **FIXED（历史）** | 保持 |
| KJ-R27-008 | Release 资产补齐 | **FIXED / PROD_VERIFIED（R28）** | 5 资产；6fd0772 按 id 发布待新 tag 验证 |
| KJ-R28-001 | publish 草稿按 tag 查 404 | **CODE_FIXED（6fd0772）**；新 tag 运行 **NOT_RUN** | 本轮未发版 |
| KJ-R28-002 | AI 计数撕裂 | **FIXED / PROD_VERIFIED** | 本轮生产 3 镜头 conservation balanced=true |
| KJ-R28-003 | 同一停留写两个事件 | **CODE_FIXED（单测）**；真实视频 **未验证**；本轮受控回归 **仍拆多条**（KJ-AI-R29-001） | |
| KJ-R28-004 | faces_quarantined 语义 | **FIXED / PROD_VERIFIED** | 本轮 faces_eligibility 15/15/14/0/0/true |
| KJ-R28-005 | 在线 vs 媒体可达语义 | **PARTIAL / OBSERVING** | 本轮同窗：2 离线非录像相机（online=false, stalled=true）对应 2 条 camera_offline 告警；3 录 3 不录；未改 UI |
| KJ-R28-006 | 六路/主辅流原型 NOT_RUN | **六路 LAB_VERIFIED（原型）**；主辅流 NOT_RUN | 见 KJ-UI-R29-001 |
| KJ-UI-R19-002 | H1 多路媒体连接饥饿 | **LAB_VERIFIED（WS 复用原型）**；生产未接入 | HTTP 基线 p95 897.6 ms vs WS 72.7 ms |
| KJ-UI-R26-001 | 三页录像状态说法 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-AI-R24-002（= KJ-AI-R22-002 = KJ-AI-R23-001） | 远景小目标 / 事件归属 | **DEFERRED / PARTIAL** | 本轮未做 |
| KJ-R09-002 | 孤儿 camera_offline 告警（已解决） | **CLOSED（历史）** | 保持 |
| KJ-R14-003 | 导出音轨混合错误 | **OPEN（历史）** | 未触碰 |
| KJ-R21-003 | starved 重连发起方未知 | **OBSERVING** | 生产离线相机重连 123 次（14:11 探针，upstream produced no frames），发起方仍未定位 |
| KJ-R18-004 | 自动备份轮转误删 | **FIXED / 保护中** | 本轮未轮转；5 个备份保留 |
| KJ-R18-001 | 视频-only RTSP Theora/Ogg | **LAB_VERIFIED + DEPLOYED** | 保持 |

---

## 三、对 R28 报告的更正 / 补充

| # | 更正 |
|---|---|
| C1 | R28 报告把 `/api/system/info.recordings.total_bytes`（1,000,047,902,720 B）写成「已用」；实际是卷总量（932 GiB），`free_bytes` 837,522,112,512（780 GiB），已用 ≈ 151 GiB，与 df 148G used 一致 |
| C2 | R28 A/B 的「补检未触发」是因为片段连续运动；本轮换受控静止片段，补检真实触发（floor_runs 8） |
| C3 | R28 `KJ-R28-003` 的修复在受控静止片段上仍产生 4 条 person 事件（旧版 5 条），未收成一条（KJ-AI-R29-001） |
| C4 | R28 的「每镜头匿名 ID 唯一」问题（AI JSON 两个 lens-2）本轮证据已改用 lens 别名映射（camera-N/lens-N），但未改 R28 文件 |

---

## 四、未验证 / 未做（NOT_RUN）

| 项 | 原因 |
|---|---|
| 真实许可静止视频 A/B、独立标注 TP/FP/FN | 未做 |
| run.ais 重建回归（KJ-AI-R27-002） | 未做 |
| 资源测量（CPU/RSS/p50/p95/队列） | 未做 |
| 新 .35 逐镜头覆盖 | 未做 |
| 隐藏页 30 s、冻结客户端、多用户租约 | 未做 |
| 主辅流原型 | 未做 |
| 新 tag 发版验证 6fd0772 | 本轮无发版 |
| 生产实时页接入 WS | 未做（默认关） |
| 慢消费者故意冻结测试 | 未做 |

---

## 五、证据索引（`evidence/`）

| 文件 | 内容 |
|---|---|
| `media-transport-round-29.json` | 六路 WS 协议、0/4/6 组、HTTP 基线、extra checks、结论与限制 |
| `mux-0.json` / `mux-4.json` / `mux-6.json` / `mux-6-http.json` / `mux-extra.json` | 原始探测数据 |
| `still-old-10.json` / `still-new-10.json` / `still-new-0.json` / `still-clip.json` | 静止片段三臂原始数据与片段说明 |
| `prod-r29-redacted.json` | 生产同窗只读探针（相机/镜头已别名） |
| `restore-evidence-32.json` / `page-smoke-restore32.json` | `.32` + `091917` 隔离恢复与七路由烟测 |
| `integration-run-49459766913.json` | integration 触发与结果 |
