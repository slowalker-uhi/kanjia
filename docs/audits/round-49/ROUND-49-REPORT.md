# Round 49 报告：视频帧停滞检测与安全恢复（v0.36.62 / v0.36.63）

- 正式版本：**v0.36.62**（`d70e576`）+ 后续修复 **v0.36.63**（`8f46dd7`）；辅助提交 `47bd8a9`（deploy_guard）
- CI：`50573117285`（ci，`d70e576`）、`50573120169`（release，`d70e576`）、`50579929835`（ci，`8f46dd7`）、`50579933488`（release，`8f46dd7`）
- 生产镜像：`kanjia:v0.36.63`，`sha256:593686c87fd3beca4b43ee0c91e77563c1016442cc2ea796449226a692521228`，2026-12-20T04:23:39Z 启动，`restarts=0`
- 回滚版本：v0.36.62（`d70e576`，镜像 `sha256:7f73b5010cf721aa332cfa39ee765cf2ca138ba71307eb8f3a47b8f675703911`）
- 基线：v0.36.61（`692e89c`，镜像 `sha256:1c89aceae2b9…`），GitHub `main` `5bc3c8c`（docs round 48）

## 一、用户成果表

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 摄像头音频帧仍在到达、视频帧已经停滞时，连接被当成健康，看门狗不重连；页面只显示「在线/会话运行中」 | v0.36.61：`hub` 的 `lastFrame` 对每个帧（含音频）刷新，相机级 `stalled` 与看门狗按它判活；单路视频停滞时相机不重连；前端无「视频画面停滞/正在恢复/恢复失败」状态 | 后端把视频帧与音频帧分开计时（`last_video_ms`/`last_audio_ms`/`video_delivered`）；视频停滞（单路或共享会话中某一路被录像订阅者需要时）触发安全重连，逐路尝试次数上限 3、冷却 `BackoffCap`，恢复成功记录 `recovered_at_ms` 并清状态，失败进入 `recovery_failed`；概览页 `#/overview` 状态带改为 7 键并新增「视频画面停滞 / 正在恢复画面 / 画面恢复失败」，详情显示第 N 次恢复、开始时间、最后视频帧、音频是否仍在到达、是否影响同设备其他镜头；实时页 `#/live` 瓦片覆盖层与相机页 `#/cameras` 徽标/镜头状态同步使用视频帧语义；恢复后页面 5 秒轮询自动回到「有画面/直播」，无需刷新 | v0.36.62，生产 v0.36.63（运行中） | LAB：`internal/hub/video_stall_test.go` 5 项（纯音频会话判停滞、音频持续而视频停滞触发重连、共享会话逐路停滞检测与恢复、仅观看者时不重启、恢复回合有界且被视频帧清除）通过；`runs/r49/ui_harness.py` 62/62（恢复中/恢复失败/单路恢复不影响另一路/自动恢复/窄屏溢出 0）；LAB 截图 `lab-overview-recovering-1440-dark.png`、`lab-live-stalled-1440-dark.png`。生产：BEFORE（v0.36.61）32 张、AFTER（v0.36.63）32 张，`overflow_px` 全 0；生产流程 `flow-after.json` 概览 band `picture 3 / idle 3 / stalled 0 / recovering 0 / recovery_failed 0`，相机页徽标「在线 · 最近有画面」，运维媒体行「在线 音频仍在到达 N 帧 · 刚刚」；健康接口含 `last_video_ms`/`last_audio_ms`/`video_age_ms`/`audio_age_ms`/`video_stalled`/`audio_active`/`lens_video_stalled`/`recovery_*` | 生产窗口内未出现自然视频停滞 → 自动恢复、恢复中/失败状态仅 **LAB_VERIFIED**，生产自动恢复 **NOT_RUN**（未做生产故障注入）；仅 Chrome 实测；Safari/Firefox NOT_RUN |
| 部署后 `deploy_guard post` 误报目标窗口缺段、且启动日志只看固定 10 分钟 | v0.36.61：守卫固定 `docker logs --since 10m`，最近目标窗口不区分部署重启截断 | `47bd8a9`：`log_since_arg(StartedAt)` 从容器启动时刻读日志；`recording_verdicts` 跳过窗口起点早于当前容器启动的目标窗口（`container_start_ms = now − uptime`），失败信息使用失败目标的确认时间 | 提交 `47bd8a9`，随 v0.36.63 发布 | `scripts/test_deploy_guard.py` 36 tests OK；v0.36.63 守卫 post 0 failures（修复前 v0.36.62 守卫 post 曾因重启截断、日志窗口各失败一次） | 仅对“部署重启截断”豁免；真实产品缺段仍 FAIL |
| 静止的新目标在首次确认前没有静止帧复核：确认延迟 13 秒，超过预缓冲 5 秒 + 宽限 5 秒，目标窗口前段缺 6.8–8.0 秒 | v0.36.62：`presenceDue` 要求 `lastTargetMS > 0`（只有已确认目标才会设置），新出现的静止目标要等下一次运动帧才被重新推理 | v0.36.63：`presenceDue` 只按最近真实运动 `lastMoveMS` 计时（60 秒内、每 5 秒一次，共用推理地板槽），新目标从第一个运动帧起就获得静止帧复核；新增测试 `TestPresenceReconfirmStartsBeforeFirstTargetConfirm` | v0.36.63，生产 v0.36.63 | 生产守卫 post 0 failures（v0.36.62 期间两次 FAIL：camera-2/lens-2 缺 8.0s、camera-2/lens-1 缺 6.8s，均为确认延迟 > 10s）；v0.36.63 部署后守卫 post 0 failures、3 个 AI 目标镜头 PASS_IDLE（预缓冲 12.4/11.2/11.4 秒）、pipeline 6 镜头 36125 帧 | 修复后仅以守卫 post 与既有录像连续性验证；静止新目标触发后的逐帧预窗口覆盖率未在生产单独测量（LAB/守卫窗口证据） |

## 二、本轮改动

v0.36.62（`d70e576`，产品改动 15 文件 +1004/−72）：

- `internal/hub/hub.go`：`source` 新增 `lastVideo`/`lastAudio`（`atomic.Int64`）、`videoDelivered`（每代重置）、`recoveryState{stage,reason,attempt,startMS,recoveredMS,shared,lens,affected}`、`lensRecAttempts`/`lensRecoverAt`。`pump()`：从未送达任何帧 3×`StallAfter` → `errNoFrames`；有音频无视频或视频超过 `StallAfter` 未更新 → `errVideoStalled` 重连；共享会话（≥2 镜头）中某路视频停滞超过 2×`StallAfter` 且该路有录像订阅者 → 仅该路触发重连（`lensStallError`），逐路尝试上限 3 次后进入冷却；关键帧饥饿 → `errNoKeyframe`。`run()`：只有打开成功且本代已送达视频帧才把 `attempt` 归零；`noteRecovery(err, attempt)` 记录 `recovering`/`recovery_failed` 及原因（`video_stalled`/`no_frames`/`no_keyframe_after_drop`/`lens_video_stalled`/`terminal`）；`recoveryFailed()` 时等待不小于 `BackoffCap`；退出清空恢复态。`dispatch()`：音频帧只刷新 `lastAudio`，视频帧刷新 `lastVideo`/`videoDelivered`；视频帧到达时清除受影响镜头（或相机级）的恢复态、记录 `recovered_at_ms` 并写日志 `video recovered`。`Stats()`：`last_frame_ms`/`stalled` 保持字段名但改为视频语义；新增 `last_video_ms`/`last_audio_ms`/`video_age_ms`/`audio_age_ms`/`video_stalled`/`audio_active`/`lens_video_stalled`/`recovery_stage`/`recovery_reason`/`recovery_attempt`/`recovery_start_ms`/`recovered_at_ms`/`recovery_shared`/`recovery_affected_lenses`。
- `internal/hub/video_stall_test.go`（新增，5 项）：纯音频会话判停滞；音频持续而视频停滞强制重连；共享会话逐路停滞检测与恢复；仅观看者时不重启；恢复回合有界且被首个视频帧清除。
- `internal/runtime/media_health.go`：`MediaHealth` 增加上述视频/音频与恢复字段（JSON snake_case），`LensHealth` 增加 `video_stalled`/`video_age_ms`；`mediaHubStats` 映射。
- `internal/web/dist/assets/js/lensstate.js`：新增 `recoveryReasonText()`、`audioHint()`、`recoveryOthers()`；`mediaState()` 与 `overviewState()` 改为视频语义：`recovery_failed` → 「画面恢复失败」（原因/已尝试次数/最后视频帧/音频/等待下一次重连），`recovering` → 「正在恢复画面」（第 N 次、开始时间、最后视频帧、音频、是否影响其他镜头），视频停滞 → 「视频画面停滞」；`OVERVIEW_STATE` 增加 `RECOVERING`/`RECOVERY_FAILED`，`OVERVIEW_KEYS` 7 键，`OVERVIEW_LABEL` 更新；`overviewIssues()` 把三态合并为镜头条目（warn 遇告警升为 err）；`overviewAction()` 新状态指向 `/cameras`；`PICTURE` 文案改为「有画面」并显示最后视频帧。
- `internal/web/dist/assets/js/views/overview.js`：`BAND_TONE` 增加 `recovering:"warn"`、`recovery_failed:"err"`；行 pill 支持 warn 语气。
- `internal/web/dist/assets/js/views/live.js`：`showIdle()` 支持标题 + 明细两行；`paintIdleTile()` 对恢复中/恢复失败/视频停滞使用 warn/err 徽标与对应文案。
- `internal/web/dist/assets/js/views/cameras.js`：`lensHealth()` 识别 `h.video_stalled` → 「视频画面停滞」；相机徽标加 `data-cam-state` 并按 `ms.tone` 更新 class 与标题；5 秒轮询用 `mediaState()` 重算徽标（不再用旧 `st.running` 覆盖为「在线」）。
- `internal/web/dist/assets/js/views/ops.js`：媒体表行徽标识别 `recovery_failed`（画面恢复失败）、`recovering`（正在恢复画面（第 N 次））、`stalled/video_stalled`（视频画面停滞），并显示音频仍在到达。
- `internal/web/dist/assets/css/app.css`：`.ov-band-item.warn b{color:var(--warn)}`；`.tile .idle .idle-main` / `.idle-detail` 排版。
- `scripts/testing/lensstate_test.mjs`：更新文案并新增 10 项（音频仍在到达不算在线、恢复中/失败明细、单路恢复只影响该路、恢复原因文案、概览恢复态、同设备一路恢复另一路仍有画面、合并告警升 err 等），50 项全过。

v0.36.63（`8f46dd7`，2 文件 +30/−13 产品改动）：

- `internal/runtime/ai.go`：`presenceDue(now, f)` 只以 `lastMoveMS` 为锚（`if moved <= 0 return false`，60 秒窗口、每 5 秒一次），不再要求 `lastTargetMS > 0`；新目标在首次确认前即可获得静止帧复核（KJ-R49-002）。
- `internal/runtime/ai_targets_test.go`：新增 `TestPresenceReconfirmStartsBeforeFirstTargetConfirm`。
- `CHANGELOG.md`、`docs/release-notes-v0.36.63.md`、`docs/ui-feature-map.md` 同步。

deploy_guard 修复（`47bd8a9`，2 文件 +28/−4 + 测试 +32/−1）：

- `scripts/deploy_guard.py`：新增 `log_since_arg(started_at)`；`post` 用 `docker inspect -f '{{.State.StartedAt}}'` 取启动时间并以 `logs --since <since> | head -400` 读启动日志；`recording_verdicts` 计算 `container_start_ms = now_ms − uptime_s*1000`，跳过窗口起点早于容器启动的目标窗口；失败信息使用失败目标的确认时间。
- `scripts/test_deploy_guard.py`：新增跨容器窗口跳过、容器启动后窗口仍失败、`LogSinceArg` 测试，36 tests OK。

## 三、验证表

| 门禁 | 结果 | 证据 |
|---|---|---|
| gofmt / go build / go vet | PASS（v0.36.62 与 v0.36.63） | `runs/r49/gate.log`、`runs/r49/gate63.log`：BUILD_OK、VET_OK |
| `go test -p 2 -count=1 ./...` | PASS（TEST_RC=0） | 同上 |
| `go test -race ./internal/runtime ./internal/httpapi`（含 hub） | PASS（RACE_RC=0；v0.36.62：hub 19.237s、runtime 35.376s、httpapi 91.880s；v0.36.63：runtime 36.285s、hub 19.232s、httpapi 92.370s） | 同上 |
| hub 视频停滞/恢复测试 | 5/5 PASS（`ok kanjia/internal/hub 18.224s`） | `internal/hub/video_stall_test.go` |
| 静止目标 presence 复核测试 | PASS | `internal/runtime/ai_targets_test.go` `TestPresenceReconfirmStartsBeforeFirstTargetConfirm` |
| Node 单测（`lensstate_test.mjs`） | 50 pass / 0 fail | `runs/r49/node-tests.log` |
| `scripts/test_deploy_guard.py` | 36 tests OK | `runs/r49/guard-tests.log` |
| `check_js_syntax.py` | 26 files / 0 problems | 本轮检查输出 |
| `check_js_imports.py` | 25 files / 129 exports / 0 problems | 本轮检查输出 |
| `check_encoding.py` | 913 files / 0 problems | 本轮检查输出 |
| `check_secrets.py --staged` | 无发现 | 提交前检查 |
| 浏览器 UI 夹具（LAB，mock API + 真实 Chrome） | 62/62，errors `[]`；恢复中/恢复失败/单路恢复/自动恢复/暗亮 × 1440/1024/390/320 溢出 0 | `runs/r49/ui-harness.json` |
| 真实媒体回归 | 由全量 `go test ./...` 覆盖（recorder 真实媒体测试在包内通过） | `gate.log` / `gate63.log` |

## 四、生产验收

- BEFORE（v0.36.61，`692e89c`）：`runs/r49/probe-before.json`（2026-12-20T00:30:25Z）5 相机 6 镜头全部 online/running/stalled=false，3 个录像镜头 `record_mode=ai_targets`、`ai_healthy=true`，alerts 0；BEFORE 截图 32 张（2026-12-20T02:52:57Z）全部 `overflow_px=0`。
- 部署 v0.36.62（2026-12-20T03:06:04Z 启动，`restarts=0`）：守卫 pre 0 failures（备份 `kanjia-20261220-110429.db`，digest `ba9eb3f550e5f8ff`）；守卫 post 首次 1 FAIL（camera-1/lens-1 目标窗口因部署重启被截断 9.6s，KJ-R49-001），第二次 FAIL（`face model loaded`，日志窗口固定 10 分钟错过启动行）→ 修复 `deploy_guard.py`（`47bd8a9`）；第三次/第四次 FAIL（camera-2/lens-2 缺 8.0s、camera-2/lens-1 缺 6.8s，KJ-R49-002 确认延迟 13s）→ 修复 `presenceDue`（v0.36.63）。
- 部署 v0.36.63（2026-12-20T04:23:39Z 启动，`restarts=0`）：守卫 pre 0 failures（备份 `kanjia-20261220-122213.db`，digest `6fc94db293e13d35`）；守卫 post **0 failures**：版本 `kanjia v0.36.63 (8f46dd7) go1.26.12`，镜像内二进制 `1cd40abc144c40cc` 与发布资产一致，相机 5→5、人物 3→3、人脸 28→28，3 个 AI 目标镜头 PASS_IDLE（预缓冲 12.4/11.2/11.4 秒），短片队列 pending=1 total=20730、`hard=0 recoverable=224`（WARN recoverable 224，历史 failed 行），pipeline 6 镜头 36125 帧，无新 ERROR；磁盘可用 850 GB。
- 部署后探测：`runs/r49/probe-after.json`（04:28:49Z）版本 v0.36.63（`8f46dd7`），设置未变（`record_mode=ai_targets`、`ai_enabled=true`、`event_clip_enabled=true`、`live=720/h264`）；健康接口含新增视频/音频/恢复字段，5 相机 online/running/stalled=false，3 个录像镜头 `ai_targets`、`open=false`、`ai_healthy=true`，alerts 0。
- AFTER 截图与流程（v0.36.63，`8f46dd7`，04:27:24Z–04:28:07Z）：32 张截图全部 `overflow_px=0`；`flow-after.json`（04:27:19Z）8 个状态：
  - 概览 band：有画面 3 / 视频画面停滞 0 / 正在恢复画面 0 / 画面恢复失败 0 / 离线 0 / 状态未知 0 / 录像策略等待目标 3；镜头行「等待目标（策略）」带最后视频帧与「预缓冲 10.9 秒」，「有画面」显示最后视频帧；
  - 实时页瓦片正常显示（轮播隐藏项标注 hidden）；相机页徽标「在线 · 最近有画面」、镜头 chip「预缓冲 / 未开录像」；运维媒体行「在线 音频仍在到达 N 帧 · 刚刚」「预缓冲 ai_targets」。
- 截图包：`KANJIA-UI-ROUND-49-v0.36.63.zip`（4,890,285 B，76 条目，66 张 PNG：BEFORE 32 + AFTER 32 + LAB 2；索引 71 条：64 截图 + 7 LAB 文件）。

## 五、未验证 / NOT_RUN

- 生产自然视频停滞与自动恢复：本轮窗口内未出现视频帧停滞（无自然样本、未做生产故障注入）→ 自动重连、正在恢复画面、画面恢复失败、恢复后自动回直播仅 **LAB_VERIFIED**（hub 测试 + UI harness 62/62），生产自动恢复 **NOT_RUN**；生产页面的状态字段/正常态语义已 PROD_VERIFIED。
- 共享会话逐路停滞的自动恢复仅 LAB（hub 测试 `TestSharedSessionLensStallIsDetectedAndRecovered` / `...DoesNotRestartForViewersOnly`）；生产 CW500 双镜头当前均为正常有画面，未做故障注入。
- 静止新目标确认延迟修复后的逐帧预窗口覆盖率：仅守卫 post（0 failures）与既有录像连续性证据，未单独做带时间标记的帧级预窗口测量。
- Safari / Firefox：NOT_RUN（验收使用真实 Chrome）。
- 生产故障注入（断流、磁盘满、杀进程）：NOT_RUN。
- 6 路实时墙同时可播回归：本轮窗口内 2 路录像镜头有画面、其余按真实状态显示（自动摄像头未开录像），6 路全可播 NOT_RUN。
- 事件短片历史 `recoverable=224`（WARN）为历史 failed 行，`hard=0`，本轮未处理。

## 六、清理附录

- 本地：删除 `docs/audits/round-48`（5 个入库文件 + 2 个被忽略 ZIP，5,347,947 B，`git rm` 后移除）、`runs/r48`（438,460 B）、`runs/r49/release62`（236,086,213 B）、`runs/r49/release63`（236,086,725 B，保留 manifest 为 `runs/r49/release-manifest-v0.36.62.json` / `.63.json`）、`runs/r49/shots-before`（2,501,414 B）、`runs/r49/shots-after`（2,528,034 B）、`runs/r49/__pycache__`（41,004 B），共释放 483,029,797 B；`docs/audits` 现仅 `round-49`、`MEDIA-PIPELINE-BASELINE.md`、`README.md`；`runs/r49` 保留脚本、日志、JSON、review 与 manifest。
- 生产：删除旧镜像 `kanjia:v0.36.61`（`1c89aceae2b9`）与 `kanjia:v0.36.60`（`55e662ca856d`），删除 `/tmp/kanjia-image-v0.36.62.tar`（214,360,064 B）与 `/tmp/kanjia-image-v0.36.63.tar`（214,360,576 B）；保留运行中 `kanjia:v0.36.63`（healthy，`restarts=0`）与回滚 `kanjia:v0.36.62`；无关镜像/容器（frigate、mosquitto、go2rtc、miloco、easytier、trim-chromium、debian:12-slim）与来源不明的 `/tmp/kanjia-backup-1281482084.db`、`/tmp/kanjia-deploy-baseline.json` 未动；磁盘可用 850 GB（932G 总量、79G 已用、9%）。
- 云端：删除 Round 48 的 10 个 CI/Release 工件（runs `50503338189`、`50503343291`、`50505014109`、`50505018616`、`50512950090`，1,103,801,073 B）；工件 26 个 / 2,873,767,546 B → 16 个 / 1,769,966,473 B；保留 R49 的 4 个 run 工件（`50573117285`、`50573120169`、`50579929835`、`50579933488`）与受保护旧工件（`49791035629`、`49791043312`、`49805185360`、`49805194114`）；Release 资产未动。
- 源码包：`CODE-REVIEW-PACK-ROUND-49.zip` 2,525,743 B，52 条目，snapshot 2,246,924 B，未包含 `docs/audits` 历史；范围 `round49_product` 18 文件 +1240/−96（`round49_full` 相同），`since_v03661_full` 28 文件 +2911/−1451、4 个提交。

## 七、机器可读证据

- `docs/audits/round-49/ui-video-health-round-49.json`（43,687 B，schema `kanjia-ui-video-health-round-49/1`）：releases（v0.36.61_before / v0.36.62 / v0.36.63 / guard_fix 47bd8a9）、probes（before_v03661 / after_v03662 / after_v03663）、prod_flow（before/after 8 状态）、verification（go_gate_v03662/v03663、node_tests、guard_tests、static_checks、ui_harness、deploy_guard pre/post 记录）、deployment、screenshots（before 32 / after 32 / lab 2）、findings（KJ-R47-001、KJ-R49-001、KJ-R49-002）、notes、cleanup_manifest、cloud_cleanup。
- 截图包 `KANJIA-UI-ROUND-49-v0.36.63.zip` 内含 `screenshot-index.json`、`README.md`、`SHA256SUMS`。
- 登记册 `AUDIT-ROUND-49.md`（KJ-R47-001 更新 + KJ-R49-001/002 + 历史状态表）、UI 审计 `UI-UX-ROUND-49.md`、GitHub 复核 `GITHUB-REVIEW-ROUND-49.md`。
