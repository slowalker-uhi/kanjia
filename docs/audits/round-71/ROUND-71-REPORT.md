# Round 71 报告 — 生产健康审查 + v0.37.1 修复、发布与飞牛生产部署

- 轮次：Round 71（2026-12-25/26，Asia/Shanghai）
- 性质：**只读生产健康审查（v0.37.0）→ 用户确认两项决策 → v0.37.1 修复、发布、飞牛生产部署 → 生产 BEFORE/AFTER 截图**。本轮有用户可见变更，属产品轮次。
- 产品版本：**v0.37.1**（tag `v0.37.1` → `64dadc1b24f0b83d8fc66b0f1e70162c12632364`；回填提交 `c794024200e6c73a6a46da43f052102f68a94508`；产品提交 `469292e` / `ad1be3f` / `c41d57e`）；基线/回滚 **v0.37.0**（tag `e2874e2` → `e2874e2425eb60856606b506dc5b4aa9b58734dd`；产品提交 `8e9336b`；镜像 `kanjia:v0.37.0` `sha256:c6022e7f24cc…`）
- 仓库：`slowalker-uhi/kanjia`；发布/部署时 `main` HEAD = `c794024`（tag `v0.37.1` 资产回填，= 部署时 `origin/main`）；本轮随后只新增 docs 提交（见第七节）；实际 HEAD 以 `git log -1` 为准，工作树干净
- 时间线（UTC）：12-25 14:43:55 部署 v0.37.0 → 15:14:06 计划内 scheduled refresh → 16:17:37 只读健康审查快照 → 12-26 04:12:30–04:17:26 BEFORE 生产截图（v0.37.0）→ 04:36–04:57 三个产品提交 → 05:14:45 release notes 提交 `64dadc1` → 05:28:00 Release v0.37.1 → 05:31:18 生产部署 v0.37.1 → 05:31:18–05:48:52 部署后观察（17.6 min）→ 05:51:17–05:56:14 AFTER 生产截图（v0.37.1）→ 06:00:07 截图 ZIP 构建
- 结论：v0.37.1 修复 **KJ-R69-006（P2）**、**KJ-R71-001（P3）**、**KJ-R71-003（P3）**，并连带把按策略待机的相机在总览/运维页显示为中性「按策略待机」；发布、部署、观察（ERROR 0 / WARN 4 良性 / 5xx 0 / open 告警 0）与 108 张 AFTER 截图均通过；新增 **KJ-R71-005（P3，预存 node 测试失败，未修）**。

## 一、生产可见变化（用户成果）

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
| --- | --- | --- | --- | --- | --- |
| 不录像、不开检测的「按策略待机」相机被当成故障：仍反复拨号重连、刷 WARN、留 `camera_offline` 告警，总览显示「正在故障」（**KJ-R69-006**） | v0.37.0（`e2874e2`）：3 台 `policy_idle` 相机（C3/C4/C5）仍按 record-grade 拨号；离线的 C4 每 ~30 s 重连，94 min 产生 294 条重连 WARN（`miss: lens disconnected` / `no frames since connect` / `upstream ended`）；open 告警 1 条 `camera_offline` camera-4（first 2026-12-24T09:56:12Z，count 5066）；总览 Hero「1 路镜头正在故障，请及时处理」，3 张卡为离线 | v0.37.1：`policy_idle` 相机**停止拨号**（只注册 opener；观看者打开实时/RTSP/WHEP 时按需启动，最后一个观看者离开即停）；不再 raise `camera_offline` 并 resolve 已有 open 告警；`GET /api/cameras/health` 新增 `policy_idle`。**页面入口**：总览（`#/overview`）Hero「全部健康」/「3 路镜头有画面，3 路按策略待机」、3 张镜头卡中性「按策略待机」、0 离线；设置 → 运维 → 媒体健康（`#/settings?sec=ops`）「3 台按策略待机（非故障）」+ 6 个「按策略待机」徽章、0 离线徽章；点击待机卡/徽章进入 `/live?lens=` | v0.37.1，Release run `51902619631`（publishedAt 2026-12-26T05:28:00Z）；2026-12-26T05:31:18Z 飞牛生产部署（`kanjia:v0.37.1`，running/healthy，RestartCount=0）；`/api/version` = v0.37.1 / 64dadc1 | AFTER 生产截图 108/108（`runs/r71/after-prod/`，05:51:17Z–05:56:14Z）0 异常；`compare-summary.json` 确认 overview 8/8、settings-ops 8/8 变化与 standby UI 一致；`/api/cameras/health`：C3/C4/C5 `policy_idle=true`、`online=false`、`running=false`、`reconnects=0`；`/api/alerts?open=1` = **0**（BEFORE 1）；部署后 17.6 min 观察 3 类重连 WARN 全部 0；截图包 `KANJIA-UI-ROUND-71-v0.37.1.zip` | 待机相机 `online=false`（不保持连接）；首次打开待机相机实时画面需等待按需连接（数秒）；录像/检测镜头（C1/C2，`ai_targets`）逻辑不变 |
| 观看端主动断开实时预览时 `live: ffmpeg output ... reason=client` 打 WARN，淹没真实错误（**KJ-R71-001**） | v0.37.0：`endReason=="client"` 也打 WARN（94 min 85 条，5 镜头 ×17） | v0.37.1：`liveOutputIsWarn()` 对 `endReason=="client"` 降为 DEBUG；其它原因（真实 ffmpeg 异常）仍 WARN；`live: session end` 仍为 INFO。无 UI 入口，日志可观察 | v0.37.1，同上部署 | 生产观察 `live: ffmpeg output reason=client` WARN 85 → **0**；现场只读拉流 `GET /api/live/camera-1/lens-1?codec=hevc`（读 458,752 B 后断开，8.05 s）：HTTP 200、首字节 2.05 s，`live: session start` INFO → `live: session end reason=client dur_ms=7524` INFO，无 WARN；Go 测试 `TestLiveOutputWarnsExceptOnClientDisconnect` | 无 |
| 客户端取消 `/api/system/info` 时 `counts err="store: count: context canceled"` 打 WARN（**KJ-R71-003**） | v0.37.0：`context.Canceled` 也打 WARN（94 min 1 条） | v0.37.1：错误为 `context.Canceled`（或请求 ctx 已取消）→ DEBUG；其它 DB 错误仍 WARN。无 UI 入口 | v0.37.1，同上部署 | 生产观察 `counts ... context canceled` WARN 1 → **0**（`counts_context_canceled_any=0`）；Go 测试 `TestSystemInfoCountsCanceledIsNotWarned` | 无 |

- 不产生用户可见变化、如实记录：**KJ-R71-002**（计划内重启/会话裁剪后旧令牌 401，符合设计）、**KJ-R71-004**（R70 验收探针 3 条 404，测试流量）状态不变；新增 **KJ-R71-005**（`scripts/testing/theme_test.mjs` 在当前树失败，v0.37.0 起即存在，开发侧测试问题，未修，不影响生产）。
- 未触及：数据库 schema、配置文件、录像/检测镜头（C1/C2）逻辑、`AlertRecordGap`。

## 二、发现：只读健康审查（v0.37.0，2026-12-25）

### 2.1 观察窗口与结论

- 部署首次启动 `2026-12-25T14:43:55Z` → 快照 `2026-12-25T16:17:37Z`（约 **1 h 34 min**，距计划内自重启约 1 h 03 min）；日志读取至 `16:19:10Z`；补充查询 `16:24:27Z`。
- 结论：**未发现新的真实错误**。**ERROR 0 / panic 0 / HTTP 5xx 0**；WARN 394 全部可归因；业务/DB/资源/CI 健康；本轮新登记 **KJ-R71-001..004（全部 P3）**。
- 证据文件：`runs/r71/audit-initial.md`、`runs/r71/audit-initial.json`（脱敏副本见本目录 `round-71-health-audit.json`），原始探针输出 `runs/r71/raw-probe.json`、`logs-deploy.txt`、`logs-restart.txt`、`extra*.json` 留在 `runs/r71/`（gitignored）。

### 2.2 巡检结果（摘要）

| 维度 | 结果 |
| --- | --- |
| 容器 / 运行态 | `running` / `healthy`；`RestartCount=1`（唯一一次是 15:14:06Z 计划内 `scheduled refresh`，`ExitCode=0`、`OOMKilled=false`、`gap_s=1`，非缺陷）；`kanjia:v0.37.0` 运行中 + `kanjia:v0.36.94` 回滚保留；无游离 kanjia 实例 |
| 日志聚合 | `docker logs --since 2026-12-25T14:43:55Z --timestamps kanjia`，1,009 行至 16:19:10Z：INFO 615 / **WARN 394** / **ERROR 0**；panic 0；HTTP 仅 401×3、404×3，**无 5xx**；关键词 `timeout/stuck/busy/corrupt/no space/broken pipe/reset by peer/refused/error` 全 0；重启后（15:14:07Z 起 588 行）INFO 342 / WARN 246 / ERROR 0 |
| 业务 / API | 16 个只读 API 全 200；静态资源 8 项全 200；health ok、uptime 3808 s、last_restart planned；5 相机 / 6 镜头，C1/C2/C3/C5 在线，**C4 离线**（open 告警 1 条 `camera_offline` C4，沿用）；录像 3 路持续推进（近 1 h 39 段 / 66.5 MB，近 24 h 1,368 段 / 2.99 GB，最新 6 段 ffprobe 全部可播）；人脸 persons 3 / faces 33 / usable 33；AI ready、`infer_fail=0`、延迟 35–54 ms |
| DB / 存储 | `quick_check=ok`、`journal_mode=wal`、`foreign_key_check=0`、27 表；**WAL 93,561,112 B 稳定无增长**（与 R70 基线一致）；counts cameras 5 / lenses 6 / segments 7,156 / events 28,321 / persons 3 / faces 33 / alerts 65 / users 1；0 error 段 / 0 open 段 / 0 负 bytes；clips recoverable 789（部署启动时 +36 = `RecoverPendingClips`，非缺陷）；磁盘 `/vol5` 9%、`/vol6` 74%、`/` 25% |
| 资源 | 内存 1.633 GiB / 15.35 GiB（10.64%）、PIDs 185、CPU 90.70%（单次采样）；`kanjiad` 1 + **`ffmpeg` 3** + `ffprobe` 0；宿主机 load 1.45/1.55/1.55、mem available 4,430 MB；无 OOM 记录 |
| CI / Release | 最近 10 条 run 全部 success（最新 ci `51810284995` `278b8ce`、`51810174617` `d1327d7`；release `51800824102` `e2874e2`）；最新 Release `v0.37.0`；无新失败 / 异常发布 |

### 2.3 WARN 归因（394 条 / 94 min）

| 指纹 | 条数 | 首 → 末（UTC） | 归因 |
| --- | ---: | --- | --- |
| `miss: lens disconnected lens=L5 err="dial: cs2: no cloud relay servers returned"` | 210 | 14:44:08 → 16:18:07 | 遗留 **KJ-R69-006**，仅离线相机 C4（L5） |
| `live: ffmpeg output lens=L* reason=client err="signal: killed"` | 85 | 15:03:57 → 15:35:48 | 新 **KJ-R71-001**（观看端断开收尾，5 镜头 ×17） |
| `no frames since connect, forcing reconnect camera=C4` | 42 | 14:44:36 → 16:18:09 | 遗留 **KJ-R69-006** |
| `upstream ended camera=C4 err="hub: upstream produced no frames"` | 42 | 14:44:36 → 16:18:09 | 遗留 **KJ-R69-006** |
| `auth: validate failed` + 对应 `http 401` | 3 + 3 | 15:14:10 → 15:33:00 | 新 **KJ-R71-002**（旧令牌被裁剪/重启，非缺陷） |
| `decode: dropped concealment frames count=1` | 5 | 14:44:15 → 15:14:22 | 良性（R70 基线 2 条） |
| `counts err="store: count: context canceled"` | 1 | 16:11:06 | 新 **KJ-R71-003**（客户端取消） |
| `http 404`：`/api/recordings/lenses`、`/api/share`、`/share/nope` | 3 | 14:47:24 → 15:02:07 | 新 **KJ-R71-004**（R70 验收探针，非生产流量） |

### 2.4 本轮新发现（KJ-R71-001..004，P3；001/003 已在 v0.37.1 修复）

| ID | 标题 | 严重度 | 证据等级 | 根因（文件:行） | 状态与建议 |
| --- | --- | --- | --- | --- | --- |
| KJ-R71-001 | 观看端断开时 `live: ffmpeg output` 打 WARN（`reason=client`、`err="signal: killed"`） | P3（噪声） | 生产确认 | `internal/runtime/live.go:238-244`：ffmpeg `Wait()` 返回错误或 stderr 非空即 `Warn` | **FIXED（v0.37.1，ad1be3f）**：`liveOutputIsWarn()` 对 `endReason=="client"` 降为 Debug，其它保持 Warn；测试 `TestLiveOutputWarnsExceptOnClientDisconnect`；生产观察 85→0 |
| KJ-R71-002 | 计划内重启 / 会话裁剪（`maxSessions=20`）后旧浏览器令牌 401（3 条 validate failed + 3 条 401） | P3（观察） | 生产确认 | `internal/auth/service.go:43,395-401`：令牌 DB 持久化跨重启有效；每次登录裁剪最旧会话；R70 采集脚本多次登录导致旧浏览器令牌失效；15:33:11Z 已重新登录 | OBSERVING（非缺陷，符合设计） |
| KJ-R71-003 | 客户端取消 `/api/system/info` 时 `counts err="store: count: context canceled"` 打 WARN | P3（噪声） | 生产确认 | `internal/httpapi/handlers_system.go:135-136` 未忽略 `context.Canceled` 即 `Warn("counts","err",err)` | **FIXED（v0.37.1，ad1be3f）**：`context.Canceled`（或请求 ctx 已取消）→ Debug，其它保持 Warn；测试 `TestSystemInfoCountsCanceledIsNotWarned`；生产观察 1→0 |
| KJ-R71-004 | 3 条 404 来自 R70 验收探针（`/api/recordings/lenses`、`/api/share`、`/share/nope`） | P3（测试流量） | 生产确认 | R70 验证脚本探测未知端点 | CLOSED（测试流量，非生产缺陷） |

- 初始只读阶段**未发现 P0/P1/P2 新缺陷**；`verdict.source_changes=[]`、`gates_run=NOT RUN (no source changes)`（指该只读阶段；随后按用户确认的决策做了 v0.37.1 修复，见第三节）。

### 2.5 历史遗留观测（只读阶段）

- **KJ-R69-006**（P2，当时 OBSERVING，生产确认）：只有离线相机 C4（L5）在重试 —— 210 条 disconnect + 42 条 no frames + 42 条 upstream ended / 94 min；`generation 27`、`reconnects 27`、`stalled true`、`frames 0`；open alert id 65（`camera_offline` C4，first `2026-12-24T09:56:12Z`，count 3,639）；另两路非录像镜头 C3/L4、C5/L6 已连上（cs2 p2p / relay）。→ 用户确认「policy_idle 镜头停止拨号」后已在 v0.37.1 修复。
- **KJ-R70-010**（OBSERVATION，非缺陷）：15:14:06Z `xiaomi: access token refreshed` → `restarting to apply changes reason="scheduled refresh"`；exit 0、oom false、restarts 1、gap_s 1，之后健康。
- **KJ-R67-007 / KJ-R68-008**（OBSERVING）：本轮日志无 `event detail not found` 诊断，未复现。
- **KJ-R68-009**（OBSERVING，P3 [存疑]）：本轮未见同类告警评估 WARN。
- **KJ-R65-009**（OBSERVED，待所有者确认）：`ai_targets` 段间空隙符合预期（0 error 段，最新 clip 全部 ready）。
- **KJ-R65-010**（OBSERVING，LAB 类）：本轮未复核。
- **KJ-R70-007 / 008 / 009**（P3 OPEN/DEFERRED）：仍开放。
- **KJ-R70-011 / 012 / 013**：文档/观察类（011 已在 v0.37.1 复核，见 4.1）。
- **KJ-R70-001..006**：FIXED（v0.37.0）；只读窗口无 ERROR/5xx，未见回归。

## 三、v0.37.1 修复与实现

### 3.1 用户确认的决策

1. **KJ-R69-006**：「policy_idle 镜头停止拨号」。
2. 只修两项日志降噪：**KJ-R71-001**（live 客户端断开不 Warn）、**KJ-R71-003**（counts 忽略 `context.Canceled`）。
3. 连带一致性修复（`c41d57e`）：停止拨号后，`policy_idle` 相机不能再被总览/运维页当作「离线故障」显示，改为中性「按策略待机」。

### 3.2 产品提交（均在 `main`）

| 提交 | 标题 | 说明 |
| --- | --- | --- |
| `469292e03e755b92f3def53bf95e1028ea5449ec` | `fix(runtime): stop dialing policy-idle cameras (KJ-R69-006)` | policy_idle 判定、idle run、告警跳过/恢复、媒体健康字段 |
| `ad1be3f9ec124b4e95428fb8a2c6b3f5e2c12f7a` | `fix(runtime,httpapi): quiet two noisy WARN lines (KJ-R71-001, KJ-R71-003)` | `liveOutputIsWarn`、counts `context.Canceled` → Debug |
| `c41d57ed8484653931a6dfec9368ca691077a793` | `feat(web): show policy-idle cameras as standby instead of offline` | 前端 standby 状态、总览/运维待机展示、`MediaHealth.PolicyIdle` |

### 3.3 实现要点

- **`internal/runtime/policy_idle.go`（新增）**：`lensDetectOn` / `lensActive` / `resolveLensActivity` / `cameraPolicyIdle`；`startCamera`、`Reload`、`SetLensDetection`、`checkAlerts` 共用同一判定（镜头无录像且未开任何检测/运动/AI → policy idle）。
- **`internal/runtime/runtime.go`**：`cameraRun` 支持 idle（`sub=nil`）；`Reload` 按 `cameraPolicyIdle` 与 `run.idle` 对比切换；idle 相机只 `hub.Register(opener)` 不 `Subscribe`（viewer 订阅时 hub 按需启动，最后一个 viewer 离开停止）；`stop` / `stopCamera` 加 nil 防护。
- **`internal/runtime/motion.go`**：`activateIdleRun`（镜头 PATCH 打开检测时就地激活）；`internal/httpapi/handlers_cameras.go:700`、`handlers_zones.go:201`：检测/运动/AI 开关变化后 `reload()`。
- **`internal/runtime/alerts.go`**：`checkAlerts` 对 `policy_idle` 相机跳过 `camera_offline` raise 并 resolve 已有 open 告警（生产 C4 告警 id 65 已恢复）；有录像/检测相机逻辑不变；`AlertRecordGap` 不变。
- **`internal/runtime/media_health.go`**：`MediaHealth.PolicyIdle bool` `json:"policy_idle"`（`cameraPolicyIdle` 计算；读取镜头失败保持 false，退回旧行为）。
- **`internal/runtime/live.go`**：`liveOutputIsWarn` —— `endReason=="client"` 降为 Debug，其它保持 Warn；`live: session end` Info 不变。
- **`internal/httpapi/handlers_system.go`**：counts 错误为 `context.Canceled`（或请求 ctx 已取消）→ Debug，其它保持 Warn。
- **前端**：`internal/web/dist/assets/js/lensstate.js` 新增 `OVERVIEW_STATE.STANDBY="standby"`（`OVERVIEW_KEYS`、`OVERVIEW_LABEL.standby="按策略待机"`、`overviewAction` → `/live?lens=`）；`views/overview.js` 对 Hero / KPI / 状态带 / 副行的 standby 中性处理（不计 err/warn/healthyLenses；`overviewIssues` 不生成 issue）；`views/settings/ops-maint.js` 媒体健康待机徽章与在线设备摘要。

### 3.4 测试

- 7 个 Go 行为回归：`internal/runtime/policy_idle_test.go`（`TestPolicyIdleCameraDoesNotDial`、`TestMixedCameraStillDials`、`TestPolicyIdleCameraStartsWhenDetectionTurnsOn`、`TestCheckAlertsSkipsPolicyIdleCamera`）；`internal/runtime/live_end_test.go`（`TestLiveOutputWarnsExceptOnClientDisconnect`）；`internal/httpapi/handlers_system_counts_test.go`（`TestSystemInfoCountsCanceledIsNotWarned`）；`internal/httpapi/lens_detect_reload_test.go`（`TestPatchLensDetectionTriggersReload`）。
- 字段测试：`internal/runtime/media_health_policy_idle_test.go`（`TestMediaHealthReportsPolicyIdle`）。
- Node：`scripts/testing/lensstate_test.mjs` 新增 5 条 standby 用例，共 **55 pass**。
- 观察项 **KJ-R71-005**：`scripts/testing/theme_test.mjs` 在当前树即失败（4 pass / 1 fail，`AssertionError: selector :root missing`；v0.37.0 重建 `tokens.css` 写 `:root {`，测试仍查 `:root{`）。不属本补丁，未修；node 测试未接入 CI。

### 3.5 门禁与 CI

- 本地：`go build ./...`、`go vet`、全量 `go test`、`go test -race`、`scripts/check_js_syntax.py`、`scripts/check_js_imports.py`、`scripts/check_frontend_assets.py`、`scripts/check_encoding.py`、`scripts/check_secrets.py --staged` 均通过。
- CI（GitHub Actions，`ci` 工作流）：

| 提交 | run id | 结果 |
| --- | --- | --- |
| `ad1be3f` | `51897688133` | success |
| `c41d57e` | `51899835490` | success |
| `64dadc1`（release notes 提交） | `51901620889` | success |
| `c794024`（release notes 资产表回填） | `51903698906` | success |

- 说明：`469292e` 没有单独的 ci run（与 `ad1be3f` 同一分钟推送，`51897688133` 的 headSha 为 `ad1be3f`，覆盖两者）。
- Integration workflow：**NOT RUN**（未跑合成媒体/真实米家集成验收）。

## 四、发布与部署

### 4.1 发布（GitHub Release v0.37.1）

- tag：annotated `v0.37.1` → `64dadc1b24f0b83d8fc66b0f1e70162c12632364`（`docs: round 71 release notes, changelog, readme and feature map`，含 `docs/release-notes-v0.37.1.md`、`CHANGELOG.md`、`README.md`、`docs/ui-feature-map.md`）；回填提交 `c794024200e6c73a6a46da43f052102f68a94508`（release notes 资产表）。
- Release workflow run `51902619631` success（05:24:25Z → 05:28:03Z），publishedAt `2026-12-26T05:28:00Z`；7 项资产；GitHub Release 正文与回填后的 release notes 同步。

| 资产 | 字节 | sha256 |
| --- | ---: | --- |
| `kanjiad-linux-amd64` | 22,780,656 | `a6e9d488d5a1ff6756c4a40d6b07aef84deb7f9d863c3917b671b7ab52b51141` |
| `kanjiad-linux-amd64.sha256` | 86 | — |
| `kanjia-media-core-linux-amd64` | 1,026,336 | `da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| `kanjia-media-core-linux-amd64.sha256` | 96 | — |
| `kanjia-image-v0.37.1.tar` | 215,130,624 | `4facbefeab218e70988161f621915ab0c7ebf80a7bd33be97ddd40576765ff23` |
| `kanjia-image-v0.37.1.tar.sha256` | 83 | — |
| `kanjia-image-v0.37.1.manifest.json` | 897 | `fdb999015e80572b1ebd5d6ab474947e5696ade215ffb941fa574c8de5ec53c1` |

- 身份校验：manifest `commit=64dadc1`（= tag commit）、`version=kanjia v0.37.1 (64dadc1) linux/amd64 go1.26.12`、`in_image_binary=d1b35c75a70a871508640b14d95508fbc0f1c6d93566c55937930d63ae7c6ea2`；生产 `/opt/kanjia/kanjiad` sha256 与 `-version` 均与 manifest 一致；rust helper `da464fcb…` 一致；镜像 tar 两端 sha256 一致 `4facbefe…`。
- 已知差异：runner image id `sha256:04f3dc02826de12ee66a0e69aee3524e36c2d51bca2c9eaf9203dd6b2384ba93` vs 生产 `sha256:fe1f42759e6d86bdf08b2e98e72ba7c68b927dd441a7ff6d9578c5978f1a2c12`（跨守护进程不同，已知）；独立发布二进制与镜像内二进制差 **4,288 B**（R70 为 192 B，同类已知差异；生产按 manifest `in_image_binary` 校验，见 KJ-R70-011）。

### 4.2 部署前（05:29:36Z 基线）

- 生产 v0.37.0（`kanjia:v0.37.0` `sha256:c6022e7f24cc…`，healthy，RestartCount=1，started 2026-12-25T15:14:07Z，`KANJIA_TAG=v0.37.0`）。
- open 告警 1（camera-4 `camera_offline`，count 5210）；C3/C4/C5 无 `policy_idle` 字段且 `online=true`；WARN 2512（自 12-25T15:14:07Z：`miss: lens disconnected` 1722、`no frames since connect` 344、`upstream ended` 344、`live: ffmpeg output reason=client` 85、`counts` 1 等）；ERROR 0；WAL 93,561,112 B；DB 19,447,808 B；counts cameras 5 / lenses 6 / segments 7483 / events 28931 / persons 3 / faces 34 / labels 3；disk 845 GB free。
- `deploy_guard.py pre`：**0 failures**；`--backup --require-fresh-backup` 生成 `bk-20261226-133005-v0.37.0`（`94e83b2f…`，20,471,808 B），`BACKUP_CREATED`、restore_ready、freshness OK（age_ms 5822 / window 1,800,000）；baseline 本机 `runs/r71/release-deploy/deploy-baseline.json`。

### 4.3 部署

- 镜像 tar 上传 `/tmp/kanjia-image-v0.37.1.tar`（215,130,624 B，39.7 s），两端 sha256 一致 → `docker load` → 生产 `kanjia:v0.37.1` `sha256:fe1f42759e6d86bdf08b2e98e72ba7c68b927dd441a7ff6d9578c5978f1a2c12`。
- 备份 `.env` 与 `docker-compose.yml`，写 `KANJIA_TAG=v0.37.1`，`docker compose up -d --no-build`。
- 启动 `2026-12-26T05:31:18.054978059Z`（13:31:18 +08:00）；`running/healthy`，`RestartCount=0`；`/api/version` = v0.37.1 / 64dadc1；前端实际提供 `lensstate.js` / `overview.js` / `settings/ops-maint.js` 含「按策略待机」，`/api/cameras/health` 相机项均带 `policy_idle`。
- `deploy_guard.py post --expect-version v0.37.1`：首次 05:33Z 与观察末 05:44Z 均 **0 failures**（running version、binary sha、DB integrity、cameras/persons/faces/labels 5/3/34/3 保留、无空库 bootstrap、无新 ERROR、3 路录像镜头 `PASS_IDLE`、coverage parity PASS、event clip queue pending=0）。

### 4.4 部署后观察（05:31:18Z → 05:48:52Z，17.6 分钟）

- 日志（`docker logs --since 2026-12-26T05:31:18Z`）：**68 行** —— INFO 64 / **WARN 4** / **ERROR 0**；panic 0；HTTP 5xx 0、4xx 0。

| 指纹 | 升级前（自 12-25T15:14:07Z，2512 条） | 升级后 17.6 分钟（4 条） |
| --- | ---: | ---: |
| `miss: lens disconnected` | 1722 | **0** |
| `no frames since connect, forcing reconnect` | 344 | **0** |
| `upstream ended ... produced no frames` | 344 | **0** |
| `live: ffmpeg output reason=client`（WARN） | 85 | **0**（DEBUG） |
| `counts ... context canceled`（WARN） | 1 | **0** |
| `decode: dropped concealment frames` | 3 | 3（良性） |
| `decode: queue full, waiting for a keyframe` | 2 | 1（良性） |

- 现场只读实时预览（`GET /api/live/camera-1/lens-1?codec=hevc`，读 458,752 B 后断开，8.05 s）：HTTP 200，首字节 2.05 s；日志 `live: session start`（INFO）→ `live: session end reason=client dur_ms=7524`（INFO），无 `live: ffmpeg output ... reason=client` WARN。
- 业务健康（05:43–05:48Z 快照）：`/api/version` = v0.37.1 / 64dadc1；`/api/health` ok；`/api/cameras/health` C1/C2 `online=true`、`policy_idle=false`、`running=true`、`record_subs=1`、`reconnects=0`；**C3/C4/C5 `policy_idle=true`、`online=false`、`running=false`、`record_subs=0`、`reconnects=0`**；`/api/alerts?open=1` = **0**（C4 `camera_offline` resolved，日志有 `alert resolved` INFO）；`lens-states` C3/C4/C5 = `policy_idle`/`record_off`，录像镜头 `stream_available`/`idle_by_mode`（`ai_targets`）；`/api/system/info` live C1/C2 running=true、C3/C4/C5 running=false。
- 录像：`camera-2/lens-1` 窗口内新增 9 段；最新 2 段/路 × 3 路共 6 段 ffprobe 全部可播（HEVC 2560×1440 + opus，15.6–20.1 s，1.44–2.94 MB）；段数 7482 → 7485 → 7484 为保留清理（2 条 `retention removed segments`）。
- 资源：WAL 93,561,112 B（未变）；DB 20,471,808 B（前 19,447,808）；磁盘 845 GB 可用（9%）；CPU 61.5%、内存 1.584 GiB；ffmpeg 3；RestartCount 0。
- 证据：`runs/r71/release-deploy/OBSERVATION-SUMMARY.md`、`observation-summary.json`、`final-state.json`、`logs-final.json`、`live-check.json`、`lens-states-after.json`。

### 4.5 回滚与清理

- 回滚：`KANJIA_TAG=v0.37.0 docker compose up -d --no-build`（`kanjia:v0.37.0` 仍在生产）；数据库无 schema 变更，不需回退。
- 生产清理：删除 `/tmp/kanjia-image-v0.37.1.tar`（215,130,624 B）与旧镜像 `kanjia:v0.36.94`；保留运行 `kanjia:v0.37.1` 与回滚 `kanjia:v0.37.0`；`docker system df` Images 12 / 14.13 GB（清理前 13 / 14.63 GB）；未使用任何 prune。

## 五、BEFORE / AFTER 生产截图与对比

### 5.1 采集

| 项 | BEFORE | AFTER |
| --- | --- | --- |
| 版本 | v0.37.0（`e2874e2`） | v0.37.1（`64dadc1`） |
| 时间（UTC） | 2026-12-26T04:12:30Z → 04:17:26Z（4m56s） | 2026-12-26T05:51:17Z → 05:56:14Z（4m57s） |
| 张数 | 108/108 | 108/108 |
| 视口/主题 | 4 视口（1440×900 / 1024×768 / 390×844 / 320×568）× dark/light × 15 页 | 同左 |
| 异常 | overflow 0 / body 0 / console 0 / pageerror 0 / HTTP 0 | overflow 0 / body 0 / console 0 / pageerror 0 / HTTP 0 |
| open 告警 | 1（camera-4 `camera_offline`，first 2026-12-24T09:56:12Z，count 5066 @04:17:38Z） | 0 |
| 目录 | `runs/r71/before-prod/` | `runs/r71/after-prod/` |

- AFTER PNG 校验通过（108 张、0 缺失/0 坏图），泄露扫描 0（`verify-after.json`：`leaks {summary:{},log:{},probe:{}}`、`problems []`）。

### 5.2 AFTER UI 变化确认（`runs/r71/after/compare-summary.json` → `ui_change_verification`）

- **总览**（`overview`）：`ov-hero tone-ok`，Hero 标题「3 路镜头有画面，3 路按策略待机」、徽章「全部健康」、摘要「2 路有画面 · 1 路按 AI 目标策略预缓冲等待（非故障） · 3 路按策略待机（未取流，非故障）」；镜头 KPI 3 / 6；3 张 standby 卡（「按策略待机」）、0 张离线卡；状态带「0 离线」「3 按策略待机」；`overviewIssues` 无 issue。
- **设置 → 运维 → 媒体健康**（`settings-ops`）：摘要「在线设备 2 / 5 · 3 台按策略待机（非故障）…」；6 个「按策略待机」徽章、0 离线徽章；`visible_errors []`。
- `/api/cameras/health`：5 相机，`policy_idle=true` 3 / `false` 2 / 缺失 0；C1/C2 `online=true`；C3/C4/C5 `policy_idle=true`、`online=false`、`running=false`。
- `/api/alerts?open=1` = 0（BEFORE 1）；浏览器 console/pageerror/http 全 0。

### 5.3 对比（`runs/r71/after/compare-summary.json`，生成 2026-12-26T05:57:32Z）

- 同名集合 108/108（与 R70 矩阵一致）；**83/108 sha256 变化，25 未变**。
- `overview` 8/8、`settings-ops` 8/8 为 v0.37.1 standby UI 变化；8 条 heading diff 全在 overview：「1 路镜头正在故障，请及时处理」→「3 路镜头有画面，3 路按策略待机」。其余变化为数据漂移 / 亚像素 / 会话时间差异（事件列表、图表、uptime、实时画面、回放时间轴、相机缩略图）。
- 配对图：`before-after/<viewport>-<theme>-<page>-before.png / -after.png`（83 对，166 张，字节级复制自生产 before/after 原图）。

### 5.4 截图 ZIP

| 项 | 值 |
| --- | --- |
| 文件 | `docs/audits/round-71/KANJIA-UI-ROUND-71-v0.37.1.zip` |
| 大小 / sha256 | 33,582,017 B / `6118e7c9418af6e5091c884be1f8245d8782f5e05c22b1814b019001d868137e` |
| 条目 / PNG | 392 entries / 382 PNG（108 BEFORE + 108 AFTER + 166 配对） |
| 结构 | `production/before/`（108）、`production/{desktop,mobile,tablet,mobile320}/`（108 AFTER）、`before-after/`（166）、`production/{before,after}-summary.json`、`alerts-open-before.json`、`compare-summary.json`、`pixel-diff-summary.json`、`probe-ui.json`、`laboratory/README.md`、`screenshot-index.json`（382 条）、`README.md`、`SHA256SUMS` |
| 校验 | `testzip None`、`sums_ok True`、`redacted_all True`、`blurred_total 288`、leak hits 0、`problems []` |
| 入库 | 不入库（`.gitignore`：`docs/audits/round-*/KANJIA-UI-*.zip`）；交付所有者，删后不可恢复 |

## 六、清理

- **生产**：见 4.5（删 tar 与 `kanjia:v0.36.94`；保留 `kanjia:v0.37.1`、`kanjia:v0.37.0`；未 prune）。
- **本机**：删除 `runs/r71/release-deploy/release/kanjia-image-v0.37.1.tar`（215,130,624 B）、4 个 `__pycache__` 目录、0 字节临时文件 `does-not-exist.db`；保留 `runs/r71/release-deploy/release/` 的发布二进制（22,780,656 B + 1,026,336 B）与全部证据 JSON/日志、`before-prod/`（9,396,032 B）、`after-prod/`（9,409,117 B）、`after/`（16,463,930 B，含 compare 与 ZIP 生成脚本）、ZIP 构建脚本。
- **审计目录**：`docs/audits/round-70/` 已在本轮初始阶段整体从本地移除（5 个入库文件在 git；截图 ZIP 被 `.gitignore` 忽略、所有者已收到）；保留 `docs/audits/MEDIA-PIPELINE-BASELINE.md` 与 `docs/audits/README.md`。`docs/audits/round-71/` 共 **6 个文件**（≤10，见第七节）。

## 七、交付物

| 文件 | 大小 | 入库 | 说明 |
| --- | --- | --- | --- |
| `docs/audits/round-71/ROUND-71-REPORT.md` | 本文件 | 是 | 主报告 + 唯一 `NEW SESSION HANDOFF` |
| `docs/audits/round-71/AUDIT-ROUND-71.md` | 31,654 B | 是 | 统一登记册（沿用 R53–R70 + 本轮 KJ-R71-001..005） |
| `docs/audits/round-71/UI-UX-ROUND-71.md` | 7,428 B | 是 | UI/UX 审计（v0.37.1 standby UI 变化 + BEFORE/AFTER + ZIP） |
| `docs/audits/round-71/round-71-health-audit.json` | 21,960 B | 是 | 只读健康审查脱敏快照（`redact_evidence.py check` leaks {}） |
| `docs/audits/round-71/round-71-v0.37.1-evidence.json` | 22,084 B | 是 | v0.37.1 修复/发布/部署/观察/截图/登记册变化脱敏证据（leaks {}） |
| `docs/audits/round-71/KANJIA-UI-ROUND-71-v0.37.1.zip` | 33,582,017 B | 否（gitignore） | BEFORE/AFTER 生产截图包（392 entries / 382 PNG） |

- 文档提交：`19719313f8de69ec41e6d90067d6705f258b3a5a`（`docs: update round 71 report for v0.37.1 fix, release and deploy`，CI `51907384965` success）→ `cb419587efc4f269df32271957d48f60b104c759`（`docs: record round 71 final docs commit and CI run`，CI `51908389347` success）→ 本次回填（见 `git log -1`；CI 见 Actions 最新 `ci` run）。
- 源码门禁：本地 build/vet/test/race 与 JS/encoding/secrets 检查均通过（见 3.5）；CI 见 3.5；Integration NOT RUN。
- 实际 HEAD 以 `git log -1` / `git status --short` 为准，工作树干净。

## NEW SESSION HANDOFF

### 1. 仓库与提交

- 仓库 `slowalker-uhi/kanjia`（GitHub），分支 `main`；发布/部署时 `main` HEAD = `c794024200e6c73a6a46da43f052102f68a94508`（`docs: backfill the v0.37.1 release notes asset table`）；Round 71 收尾 docs 提交见 `git log`（`docs: update round 71 report...`、`docs: record round 71 final docs commit and CI run` 及本次回填）；实际 HEAD = `git log -1`（= `origin/main`）；工作树干净，无未提交/未推送工作。
- 最新产品 tag **`v0.37.1`** → `64dadc1b24f0b83d8fc66b0f1e70162c12632364`（`docs: round 71 release notes, changelog, readme and feature map`）；回填提交 `c794024200e6c73a6a46da43f052102f68a94508`。
- v0.37.1 产品提交：`469292e03e755b92f3def53bf95e1028ea5449ec`（`fix(runtime): stop dialing policy-idle cameras (KJ-R69-006)`）、`ad1be3f9ec124b4e95428fb8a2c6b3f5e2c12f7a`（`fix(runtime,httpapi): quiet two noisy WARN lines (KJ-R71-001, KJ-R71-003)`）、`c41d57ed8484653931a6dfec9368ca691077a793`（`feat(web): show policy-idle cameras as standby instead of offline`）。
- 上一 tag **`v0.37.0`** → `e2874e2425eb60856606b506dc5b4aa9b58734dd`（产品提交 `8e9336bb1d4e72bbd573733017fdd1f134d5a3f0`）= 回滚基线。
- Round 71 docs 提交：初始只读归档 `4924f414d1f0c1131ec8cc3f04d7b1dd34dd4918`、`512d76abbf136daeb48d0e537a60d202a1c8cb96`；v0.37.1 收尾 `19719313f8de69ec41e6d90067d6705f258b3a5a`（`docs: update round 71 report for v0.37.1 fix, release and deploy`，ci `51907384965` success）+ 回填 `docs: record round 71 final docs commit and CI run`（见 `git log -1`）。

### 2. 生产

- 主机地址/SSH 凭据在 `~/.kanjia/prod.env`（`KANJIA_HOST/KANJIA_USER/KANJIA_SSH_PASS`，不入库）；Web 管理员口令在 `C:/Users/nick/Documents/micamera/kanjia-access.txt`（不入库）。
- 容器 `kanjia`，镜像 **`kanjia:v0.37.1`** `sha256:fe1f42759e6d86bdf08b2e98e72ba7c68b927dd441a7ff6d9578c5978f1a2c12`；started `2026-12-26T05:31:18.054978059Z`，**RestartCount=0**，`running/healthy`；`/api/version` = `v0.37.1` / `64dadc1`；`-version` = `kanjia v0.37.1 (64dadc1) linux/amd64 go1.26.12`；镜像内 `/opt/kanjia/kanjiad` sha256 `d1b35c75a70a871508640b14d95508fbc0f1c6d93566c55937930d63ae7c6ea2`（= manifest `in_image_binary`）。
- 回滚：`KANJIA_TAG=v0.37.0 docker compose up -d --no-build`；镜像 `kanjia:v0.37.0` `sha256:c6022e7f24cc30478598b479cfc6206bb7d4da685d75ca5ff3f1a0fe2df22fe0` 保留在生产；部署前 SQLite 备份 `bk-20261226-133005-v0.37.0`（`94e83b2f…`，20,471,808 B，restore_ready）；无 schema 变更；`/tmp/kanjia-image-*.tar` 已删。
- 观察结论（05:31:18Z → 05:48:52Z，17.6 min）：68 行日志 INFO 64 / **WARN 4** / **ERROR 0**；panic 0；HTTP 5xx 0 / 4xx 0；WARN 仅良性 decode（concealment 3、queue full 1）；重连类 WARN 全 0；**open 告警 0**（C4 `camera_offline` 已 resolve）；C1/C2 `online=true` `policy_idle=false` `running=true` `record_subs=1` `reconnects=0`；**C3/C4/C5 `policy_idle=true` `online=false` `running=false` `record_subs=0` `reconnects=0`**；`lens-states` C3/C4/C5 = `policy_idle`/`record_off`，录像镜头 `stream_available`/`idle_by_mode`；3 路录像推进（`camera-2/lens-1` 窗口 +9 段），最新 6 段 ffprobe 可播；只读实时预览 HTTP 200、首字节 2.05 s、无 WARN；**WAL 93,561,112 B 未变**；DB 20,471,808 B；磁盘 845 GB 可用（9%）；CPU 61.5%、内存 1.584 GiB；ffmpeg 3；RestartCount 0。
- 生产清理：删除 `/tmp/kanjia-image-v0.37.1.tar` 与旧镜像 `kanjia:v0.36.94`；保留 `kanjia:v0.37.1` + `kanjia:v0.37.0`；Images 12 / 14.13 GB（前 13 / 14.63 GB）。
- 核对：`docker inspect kanjia`、`GET /api/version`、`GET /api/health`、`GET /api/cameras/health`、`GET /api/alerts?open=1`、`GET /api/diagnostics/lens-states`、`docker logs --since 2026-12-26T05:31:18Z kanjia`、`docker images`。

### 3. CI / Release / Integration

- CI（v0.37.1）：`51897688133`（`ad1be3f`）success、`51899835490`（`c41d57e`）success、`51901620889`（`64dadc1`）success、`51903698906`（`c794024`）success；`469292e` 无单独 ci run（与 `ad1be3f` 同一分钟推送）。
- Release v0.37.1：run `51902619631` success，publishedAt `2026-12-26T05:28:00Z`，7 资产（见 4.1 表；manifest `commit=64dadc1`、`in_image_binary=d1b35c75…`）；GitHub Release 正文与回填后的 `docs/release-notes-v0.37.1.md` 同步。
- Round 71 初始 docs CI：`51815679836`（`4924f41`）、`51816612573`（`512d76a`）；v0.37.1 收尾 docs 提交 `1971931` CI `51907384965` success、`cb41958` CI `51908389347` success；本次回填 CI 见 `git log -1` / Actions 最新 `ci` run。
- Integration：**NOT RUN**（v0.37.1 与初始只读阶段均未触发）。

### 4. 本轮变更路径与兼容约束

- 源码：新增 `internal/runtime/policy_idle.go`；修改 `internal/runtime/{runtime.go,motion.go,alerts.go,media_health.go,live.go}`、`internal/httpapi/{handlers_cameras.go,handlers_zones.go,handlers_system.go}`、`internal/web/dist/assets/js/lensstate.js`、`internal/web/dist/assets/js/views/overview.js`、`internal/web/dist/assets/js/views/settings/ops-maint.js`；新增测试 `internal/runtime/{policy_idle_test.go,media_health_policy_idle_test.go,live_end_test.go}`、`internal/httpapi/{handlers_system_counts_test.go,lens_detect_reload_test.go}`、`scripts/testing/lensstate_test.mjs`（+5）。
- 文档：`docs/release-notes-v0.37.1.md`、`CHANGELOG.md`、`README.md`、`docs/ui-feature-map.md`（`64dadc1` + `c794024`）；`docs/audits/round-71/` 6 个文件（4 md + 2 json + 截图 ZIP；ZIP 不入库）。
- 兼容约束：**仅新增** `GET /api/cameras/health` 相机项 JSON 字段 `policy_idle`（旧客户端忽略即可；读取镜头失败保持 false = 旧行为）；无 DB schema 变更；无配置变更；无新依赖；录像/检测镜头逻辑不变；`AlertRecordGap` 不变；Go+SQLite+FFmpeg+ONNX 主栈、无打包器前端等长期约束沿用 `AGENTS.md`。
- 架构与数据流：米家（MIoT/MISS/CS2/TUTK）+ RTSP 相机 → `internal/runtime`（`cameraRun` → `internal/hub` → 订阅者：录像/观看者）→ SQLite + 录像分段 → 内嵌前端（`internal/web/dist`，`go:embed`）。v0.37.1 起 `policy_idle` 相机 `cameraRun.idle=true`、`sub=nil`，只 `hub.Register(opener)`，viewer 订阅时 hub 按需启动、最后一个 viewer 离开停止；`cameraPolicyIdle` 为唯一判定（startCamera / Reload / SetLensDetection / checkAlerts / MediaHealth 共用）。
- UI 入口：总览 `#/overview`（Hero/KPI/状态带/镜头卡，standby 中性）；设置 → 运维 → 媒体健康 `#/settings?sec=ops`（待机徽章 + 在线设备摘要）；待机卡/徽章点击 → `/live?lens=`。
- 架构债（已知，未变）：node 测试未接入 CI（KJ-R71-005）；`check_frontend_assets.py` 未接入 gate/CI（KJ-R70-009）；CSP 仍 Report-Only（KJ-R70-012）；独立发布二进制与镜像内二进制有 4,288 B 差（KJ-R70-011，按 manifest 校验）；integration 工作流未纳入发布门禁。
- 发布硬门禁：本地 `go build`/`vet`/全量 `test`/`race` + JS syntax/imports/frontend_assets + encoding + secrets；CI success；Release 资产可追溯（manifest commit = tag commit、`in_image_binary` = 生产 `/opt/kanjia/kanjiad` sha256、`-version` 含 tag+commit）；`deploy_guard.py pre`（备份 restore_ready）/ `post --expect-version` 0 failures；生产 AFTER 截图 0 异常。
- 授权与网络：沿用 `AGENTS.md` 长期授权（本仓库/既有远端/生产主机只读巡检、常规升级与已验证回滚）；修改生产 SSH 认证、网络、防火墙、TLS/暴露策略仍需单独确认；不改生产 TLS 校验与 DNS 配置；DNS/网络预检沿用 `docs/production-runbook.md`。
- 未提交/未推送工作：无（收尾后工作树干净，`main` = `origin/main`）。


### 5. 未决问题与证据等级

- **FIXED（v0.37.1）**：**KJ-R69-006**（P2，生产确认：policy_idle 相机停止拨号、`camera_offline` 跳过/恢复）；**KJ-R71-001**（P3，生产确认：live 客户端断开 WARN→DEBUG）；**KJ-R71-003**（P3，生产确认：counts `context.Canceled` WARN→DEBUG）。
- **新增 KJ-R71-005**（P3，OPEN/OBSERVING，本地复现）：`scripts/testing/theme_test.mjs` 在当前树失败（4 pass / 1 fail，`selector :root missing`；v0.37.0 重建 `tokens.css` 写 `:root {`，测试查 `:root{`）；不属 v0.37.1 补丁，未修；node 测试（`lensstate_test.mjs`、`theme_test.mjs`）未接入 CI。
- **P3 OBSERVING / CLOSED**：KJ-R71-002 旧令牌 401（非缺陷，符合设计）；KJ-R71-004 3 条 404（R70 验收探针，已解释）。
- **P3 OPEN / DEFERRED（沿用 R70）**：KJ-R70-007 移动端触控目标（<44×44 px）；KJ-R70-008 导出抽屉「跨度」文案；KJ-R70-009 `check_frontend_assets.py` 未接入 `gate.sh` / `ci.yml`。
- **OBSERVATION（沿用/更新）**：KJ-R70-010 计划内 `scheduled refresh` 自重启（15:14:06Z，exit 0、oom false、restarts 1、gap_s 1，非缺陷）；**KJ-R70-011 更新**：v0.37.1 独立发布二进制与镜像内二进制差 **4,288 B**（R70 为 192 B，同类已知差异；生产按 manifest `in_image_binary` 校验通过）；KJ-R70-012 CSP Report-Only；KJ-R70-013 `share.html` 未采集（NOT_RUN）。
- **历史 OBSERVING**：KJ-R67-007 / KJ-R68-008 事件详情偶发 404（未复现）；KJ-R68-009 告警评估读过期段结尾（未见）；KJ-R65-009 `ai_targets` 段间空隙（待所有者确认）；KJ-R65-010 LAB 断源重连 ~60 s（未复核）。
- **NOT_RUN**：Integration workflow；Safari / Firefox 与真实移动设备；CSP 强制模式；`share.html` 生产截图；node 测试在 CI 中运行。

### 6. 本机环境与资源

- Windows，工作目录 `C:\Users\nick\Documents\micamera\kanjia`；`git` 不在 PATH：`C:\Users\nick\AppData\Roaming\dsh-tauri\dependencies\git\cmd\git.exe`；`gh`：`C:\Program Files\GitHub CLI\gh.exe`（用前把这两个目录加进 `$env:Path`，否则 `gh` 报 `unable to find git executable in PATH`）；`py -3 -X utf8` 可用；`node` v26.15.1 可用（`node --test scripts/testing/lensstate_test.mjs` 55 pass；`theme_test.mjs` 4 pass / 1 fail）；本机无 Go/Rust，Go 门禁用 `docker run --rm --cpus=4 --memory=6g -v 'C:/Users/nick/Documents/micamera/kanjia:/src' -v 'C:/Users/nick/Documents/micamera/.gocache-r42:/gomodcache' -w /src -e GOCACHE=/gomodcache/build -e GOMODCACHE=/gomodcache/mod golang:1.26-bookworm sh -c '…'`。
- 浏览器：`C:/Program Files/Google/Chrome/Application/chrome.exe`（Playwright `executable_path`）；生产采集用本机 Chrome + 登录，不在 NAS 装浏览器。
- 资源预算：CPU ≤4 核、内存 ≤6 GiB、容器 ≤6、测试录像 ≤5 GB；云 CI 优先。本轮本机 `runs/r71/` 约 51 MB（含 23.7 MB 发布二进制、before-prod/after-prod 各 ~9.4 MB）；审计目录 `docs/audits/round-71/` 6 个文件（≤10）。
- 工具坑：PowerShell `>` 重定向产生 UTF-16（用 `Out-File -Encoding utf8` 或 python 写文件）；PowerShell 里 `gh --jq` 的引号与 `git rev-parse v0.37.1^{commit}` 的 `^` 需引号（或改用 `ConvertFrom-Json`）；`python` 不可用用 `py -3`；PowerShell `Get-Content` 会误显 UTF-8 中文（用 read 工具或 `py -3 -X utf8`）；`docker image inspect .Id` 不能跨守护进程比；审计证据中的宿主机卷路径写 `DATA/...`（`scripts/redact_evidence.py` 的 `volume-path` 规则会拦 `/volN/`）；`redact_evidence.py check` 的 `url-host` 规则会拦 JSON 里任何非 `HOST` 的 http(s) 链接（JSON 证据不要写 URL）；16 位十六进制串（含截断 sha）会被当 `hex-id`，JSON 里 sha 要写全或短于 16 位。

### 7. 下一步入口（新会话固定动作）

1. 读 `AGENTS.md`、`docs/production-runbook.md`、`docs/audits/README.md`、本报告 → 实际 `git status` / `git log -1` / 远端 / tag / Release / Actions 最新 run。
2. 核对用户最新要求；DNS 预检；生产只读基线（`/api/version`、`docker inspect`、`docker logs` ERROR 聚合、`/api/cameras/health`（看 `policy_idle`）、`/api/alerts?open=1`、`/api/diagnostics/lens-states`、`docker images`）。
3. 读实际源码与有界验证 → 云 CI / 发布 / 部署 → 生产截图 → 新一轮审计文件夹与 `NEW SESSION HANDOFF`。
4. **下一轮建议**：① **KJ-R71-005**：修 `scripts/testing/theme_test.mjs`（兼容 `:root {` 空白或统一格式），并把 `node --test scripts/testing/lensstate_test.mjs`、`theme_test.mjs` 接入 `scripts/gate.sh` 与 `ci.yml`；② KJ-R70-009：`check_frontend_assets.py` 接入 gate/CI；③ KJ-R70-007 移动端触控目标 ≥44 px（触控区扩展，不改视觉尺寸）；④ KJ-R70-008 导出抽屉「跨度」文案；⑤ 观察 v0.37.1 生产：`RestartCount`（当前 0）、WAL（93.56 MB 稳定）、`/api/alerts?open=1`（当前 0）、待机相机首次打开实时是否按需连接正常；⑥ 若需 `share.html` 验收，请所有者提供新的看板 token 或允许只读采集（KJ-R70-013）；⑦ 若在云端跑浏览器验收，考虑把 `verify_ui.py` / `capture_after.py` 接入 integration，并避开 scheduled-refresh 自重启窗口（KJ-R70-010）；⑧ 可评估把 integration 工作流纳入常规发布门禁（v0.37.1 未跑）。
5. **关键验证命令**：`git log -1 --format='%H %s'`；`git status --short`；`git tag -n1 v0.37.1`；`gh run view 51902619631 --json conclusion,publishedAt`；生产 `docker inspect kanjia --format '{{.State.Status}} {{.State.Health.Status}} {{.RestartCount}} {{.Config.Image}}'`；`curl -s /api/version`；`curl -s /api/cameras/health`（C3/C4/C5 `policy_idle:true`）；`curl -s '/api/alerts?open=1'`（应为 0）；`py -3 -X utf8 scripts/redact_evidence.py check docs/audits/round-71/round-71-v0.37.1-evidence.json`。
6. **不要删（do-not-delete）**：`docs/audits/round-71/KANJIA-UI-ROUND-71-v0.37.1.zip`（33,582,017 B，gitignored，删后不可恢复）；`docs/audits/round-71/` 全部文件；`runs/r71/before-prod/`、`runs/r71/after-prod/`、`runs/r71/after/compare-summary.json` 与 `zip-meta.json`、`runs/r71/release-deploy/{OBSERVATION-SUMMARY.md,observation-summary.json,final-state.json,release-evidence.json,deploy-baseline.json,logs-final.json,live-check.json}`、`runs/r71/release-deploy/release/kanjiad-linux-amd64` 与 `kanjia-media-core-linux-amd64`；生产镜像 `kanjia:v0.37.1`（运行）与 `kanjia:v0.37.0`（回滚）、备份 `bk-20261226-133005-v0.37.0`；真实录像/人物库/事件/配置。
