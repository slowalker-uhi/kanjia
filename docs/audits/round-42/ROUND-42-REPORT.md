# Round 42 报告：事件短片可靠性 —— 真实前后段、可恢复历史、可信占用

- 交付版本：**v0.36.54**（commit `f53f1a38658dbeedf7a3ed9f0b7bd0c9a50adade`，tag `v0.36.54`）
- CI：`50252749105`（成功）；Release：`50252798653`（镜像与二进制作业成功；发布作业的 `gh api releases?per_page=50` 草稿查询未命中而退出 1，已有草稿 `487565218` 的 5 个资产与哈希核对无误后以 `PATCH draft=false` 发布，发布时间 2026-12-18T08:15:12Z，非草稿、非预发布）
- 发布资产：`kanjia-image-v0.36.54.tar` 216,925,184 B（sha256 `40d48e9328b01f6a4170995f97eb0fb0f033f2db5652915da9242ed1154dc295`）；`kanjiad-linux-amd64` 21,549,008 B（sha256 `10e52876555344b7edeb736ad2524fe1b3dff37f0a123a7fb8387504cf08c40b`）；manifest `in_image_binary b5ff7a3f7d23b3a608f91c39f769a8246f111ff5841ef6d7ee2f411684a862db`
- 生产镜像（运行中）：`kanjia:v0.36.54` `sha256:6dba4631d1435421092bc14fbf93a8f4caad02011c97df2bd35652a5c4590621`，healthy，restarts=0，启动于 2026-12-18T08:17:21Z
- 回滚镜像保留：`kanjia:v0.36.53` `sha256:ad7b46440b46648008d5bbf2cad480d3f4bdf50bd79a893455a2adc4f7e28d7f`
- 部署前备份：`kanjia-20261218-161611.db`（digest `f38f55a001518174`）；生产备份 20 份保留
- 观察窗口（UTC，Asia/Shanghai = UTC+8）：BEFORE 探针 2026-12-18T08:02:09Z（v0.36.53）；AFTER 探针 08:26:17Z，08:53Z 刷新（v0.36.54，uptime 2170s）；事件盘点 `at_ms 1797583029083`（08:37:09Z）；AFTER 截图约 08:2xZ
- 所有者配置：生产 `record_mode=ai_targets`（person/vehicle/pet，前录 5s、收尾 10s、fallback true）、`segment_sec=300`、`retain 10/30`、`ai_fps=2`、`event_clip_enabled=true`（5/10）均**未被本轮改动**；3 路录像镜头 configured/effective/applied 仍为 `ai_targets`，另 3 路仍 `detect_off`。本轮未删除/改写真实录像、事件、人物库、人脸、配置或 Release 资产。

## 一、用户成果表

| 用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 事件短片后录只有约 4 秒（配置后录 10 秒，实际锚点后仅约 4.1–4.3 秒） | v0.36.53 `clipcapture.go:109` 把微秒数 `postUS` 直接转成纳秒 Duration，10 秒后录变成约 10 ms + 4 s 墙钟超时；生产 18315–18319 的 `actual_to` 只到锚点后约 4.1–4.3 s | `clipPostWait(postUS)=time.Duration(postUS)*time.Microsecond+4s`；媒体时间到达请求终点才收尾，墙钟只用于源卡死兜底；post 5/10/30 秒均按配置 | v0.36.54 已发布并部署 | 生产 v0.36.54 自然新事件（18320 起）：motion 18320 `clip_duration_ms=16521`，`actual_from=锚点−6.5s`、`actual_to=锚点+10.017s`，状态 ready；LAB 真实媒体 `TestRealMediaEventClipFromRing` 2.18s、`…HEVC` 2.33s PASS | 前录长度取决于压缩 GOP 环容量（`ClipPre` 默认 5s、`ClipMax` 12 MiB）；高码率/长 GOP 时如实标记 partial |
| 锚点不在片内也标 partial/ready；登记与喂帧存在竞态 | v0.36.53 `process()` 只按请求/实际窗口差判 partial，未检查锚点是否在帧内；`register()` 先快照后写 DB 再加入会话，可能漏掉触发后的帧 | 锚点必须是真实触发媒体时间；`register()` 在同一把锁内完成快照与会话登记；`process()` 要求锚点在实际帧范围内且连续（间隙 >1.5 s 或 PTS 回退即拒绝，no_anchor），partial 只在“包含触发点但窗口不足或有内部间隙”时给出 | v0.36.54 已部署 | 单测 `TestClipContinuityAnchorCoverage`、`TestClipCoverageWithAnchor`、`TestCutClipFromSegmentsRefusesAnchorOutsideSource`（锚点落在分段外 → 报错且不推进代际）；LAB 真实媒体通过；生产 18320–18339 全部 ready | 无锚点/源不连续的历史事件会明确失败为 `no_anchor`/可重试，不伪造 ready |
| 历史短片补齐把 `.part` 交给 ffmpeg，封装格式无法识别；dry-run 推进写游标、旧事件饿死 | v0.36.53 `cutClipFromSegments` 输出 `final+".partN"/".part"` 且无 `-f mp4`；`BackfillClips` 在 dryRun 时也改共享游标，且在检查取消前就前进 `lastID`；候选只看 `clip_path` 为空 | 显式 `-f mp4` + 唯一 `final.g<gen>.p<i>.mp4` / `final.g<gen>.part.mp4`，写入前 `ftyp` 校验；预览计划（`POST /api/maintenance/clips` 不带 plan_id 返回 plan_id，10 分钟 TTL，dry-run 不写游标/不改数据），确认用 `plan_id` 执行同一查询范围；候选包含 failed/recoverable/missing 且校验真实分段文件；公平游标 | v0.36.54 已部署 | LAB 真实媒体 `TestRealMediaClipBackfillCutFromSegment`（12s H.264 分段 → `cutClipFromSegments` → ready + 全量 ffmpeg 解码 0 错误 + 无 `.part/.g` 残留）PASS；单测 `TestBackfillDryRunDoesNotAdvanceCursor`、`TestClipPlanPreviewRepeatableAndConsumed` | 生产批量补齐写入未执行（仅只读盘点/预览能力）；历史无源事件（旧版仅移动、从未保存）无法恢复 |
| 多个生成路径并发覆盖、旧任务覆盖好短片、失败清空路径 | v0.36.53 无代际控制：`UpdateEventClipMeta`/`SetEventClipStatus` 无条件按 id 更新，固定 `.part` 文件名，失败会写空路径 | `clip_task_gen` 代际租约：`BumpEventClipGen` → `UpdateEventClipMetaGen`/`SetEventClipStatusGen` 条件更新；唯一临时文件 + 原子改名；失败只清自己生成的临时文件，不清旧好短片；队列满/关闭/禁用走代际守卫状态写入；单 worker、队列 8、每镜头会话上限 16、每会话 48 MiB | v0.36.54 已部署 | 单测覆盖 dry-run、锚点、代际（store `events_clip_test.go`、runtime `clip_reliability_test.go`）；Go 门禁全过 | 真实并发压测未在生产做（隔离单测覆盖）；旧 `cutClip/cutPending` 自动路径已停用 |
| 关闭短片开关、关闭录像或隐私限制后，旧路径仍会从原始分段自动补剪 | v0.36.53 权限只在登记入口检查；`cutClip` 在开关关闭时直接返回但 `cutPending` 仍会在分段闭合时补剪；关闭录像不清理进行中的会话 | `EventClipEnabled=false` 时短片环禁用、自动登记与旧自动路径停用；`SetLensRecording(false)` 与配置重载调用 `clips.dropLens/dropAll` 阻断并结算进行中会话；手动重试仍受开关与录像状态约束 | v0.36.54 已部署 | 代码审查 + 单测（`TestClipPlanPreviewRepeatableAndConsumed` 等）；LAB harness 覆盖开关卡片 | 切换开关后已存在的短片不删除；关闭开关不会自动清理已写短片 |
| 设置页仍显示“共 17585 段 · 0 B（旧短片未记录大小）”，看不到真实短片占用 | v0.36.53 只有数据库聚合，旧短片 `clip_bytes=0` | 新增只读文件清点 `GET /api/maintenance/clips/inventory`（有界、缓存 60s、根目录/符号链接/普通文件校验、按规范路径去重）；设置 → 录像与存储 显示“已核实短片占用 X（N 个；仍有 M 条未核实）”+ 数据库记录副行 | v0.36.54 已部署 | 生产 AFTER：`verified 17633 / ref 17633`，`known_bytes 16,404,069,482`（约 15.28 GiB），`missing 0`、`unknown 0`、`unverified 17`（unavailable）；截图 `settings-rec-*` | 清点结果 60 秒缓存；17 条 unavailable（无源）计入未核实；截图在深色主题下展示 |
| 事件页筛选芯片与详情视频共用 `id="evClip"`；partial 短片不触发实时更新；待生成轮询会关闭并重开弹窗 | v0.36.53 两个 DOM id 相同；`acceptLive` 只接受 `ready`；状态变化时 `m.close()+openDetail(id)` 丢焦点/重开 | 筛选芯片 `evClipFilter`、详情视频 `evClipVideo`；`acceptLive` 接受 `ready` 与 `partial`；串行轮询（busy 标志）在状态变化时原地替换 `.ev-media`，不关弹窗；关闭详情清除轮询 | v0.36.54 已部署 | LAB harness 69/69（含事件详情、原地更新、兼容回退、移动端 320/390）；生产 AFTER 三视口点击事件 18320 播放短片成功 | 无自动播放策略绕过：仍遵守浏览器自动播放策略，失败显示播放按钮 |
| 无法区分“确实没有事件”与“分析/录像/短片管线停滞” | v0.36.53 没有帧/分析/短片计数 | `/api/system/info` 新增 `pipeline`（每镜头 frames/motion_runs/ai_runs/events/clips 及最近时间戳）；`deploy_guard.py` 新增 `pipeline heartbeat` 与 `event clip files` 检查 | v0.36.54 已部署 | 生产 AFTER：6 镜头 frames 86,784–97,563，3 路录像镜头 motion/AI/events/clips 均前进；guard post 25 PASS/0 FAIL | 计数为进程内累计（重启清零）；不持久化历史趋势 |
| 历史补齐一键执行不可预期 | v0.36.53 `开始补齐` 直接写盘 | 先 `看看缺多少` 生成计划（只读、不写游标），确认按钮在计划存在时才可用；确认发送 `plan_id` 执行同一范围；计划过期/不存在返回 409 并重置 | v0.36.54 已部署 | LAB harness 覆盖预览→确认流程；生产只读盘点完成 | 生产真实历史批量写入 **NOT_RUN**（未获写入批准，仅只读预览能力） |

## 二、实现摘要

- **配置**（`internal/config/config.go`）：沿用 v0.36.52 的 `EventClipEnabled/PreSec/PostSec`；本轮未改默认值（true / 5 / 10，范围 0–15、5–30）。
- **短片环**（`internal/recorder/clip.go`、`recorder.go`）：`Options` 新增 `ClipRingDisabled`（开关关闭时不喂短片环）；`feedClipRing/feedClipAudio/SnapshotClipRing` 在禁用时直接返回；压缩 GOP 环逻辑保持有界（`ClipPre`+3s、`ClipMax` 12 MiB）。
- **短片任务**（`internal/runtime/clipcapture.go` 重写）：`clipQueueSize=8`、`clipSessionMaxBytes=48 MiB`、`clipMaxSessionsPerLens=16`、`clipPTSGapUS=1.5s`；`clipPostWait(postUS)=time.Duration(postUS)*time.Microsecond+4s`；`register()` 持锁完成快照+登记，`dropLens/dropAll` 结算进行中会话；`process()` 校验开关、录像启用、锚点覆盖与连续性；唯一 `final.g<gen>.part` + 代际 CAS 发布；`statusWriter` 单 goroutine 写状态。
- **存储**（`internal/store`）：events 仅新增 `clip_task_gen INTEGER NOT NULL DEFAULT 0`（`ensureColumn` 迁移）；新增 `BumpEventClipGen`、`UpdateEventClipMetaGen`、`SetEventClipStatusGen`、`ClipRows`、`EventsClipCandidates`（`ClipQuery` 支持窗口/镜头/类型/游标）；`Event.ClipTaskGen`。
- **历史补齐**（`internal/runtime/clips_backfill.go` 重写）：`CreateClipPlan` / `RunClipPlan`（计划 TTL 10 分钟、最多 8 个、确认前重校验源/权限/磁盘）；`BackfillClips` dry-run 不推进游标；`clipSourceSegments` 使用保存的 `clip_requested_from/to_ms` 或事件边界并校验分段真实存在；`clipWindowAssessment` 检查锚点；`cutClipFromSegments` 显式 `-f mp4`、`mp4LooksValid`（`ftyp`）、代际更新。
- **文件清点**（`internal/runtime/clipinventory.go` 新增）：`ClipInventory`（scanned/truncated/ref_count/verified/known_bytes/missing/unknown/pending/failed/unavailable/blocked/no_ref/unverified/sampled_ms），60s 缓存，分页扫描 `ClipRows`，根目录校验 + 普通文件 + 非零字节；`GET /api/maintenance/clips/inventory`。
- **管道心跳**（`internal/runtime/pipeline_stats.go` 新增）：每镜头 frames/motion_runs/ai_runs/events/clips 及最近时间戳；`/api/system/info` 的 `pipeline`。
- **HTTP API**：`Live` 接口新增 `CreateClipPlan/RunClipPlan/ClipInventory/PipelineStats`；`POST /api/maintenance/clips` 支持 `{dry_run, limit, plan_id, lens, types, since_hours}`；`GET /api/maintenance/clips/inventory`；`/api/events/{id}/clip` 原短片直出 + `?codec=h264&h=720` 按需兼容。
- **前端**：`events.js`（DOM id 分离、`acceptLive` 接受 partial、串行轮询原地更新、`attachVideo` 兼容回退）；`settings.js`（事件短片卡片增加真实清点行与数据库记录副行；补齐卡片改为预览计划 → 确认同一范围）。
- **守卫**：`scripts/deploy_guard.py` 的 `check_recording` 追加调用 `/api/maintenance/clips/inventory` 与 `/api/system/info`，新增 `clip_verdicts(clips, inventory, pipeline, uptime_s)`（pending≤100、failed==0、清点截断告警、pipeline 心跳 30s 告警）；`scripts/test_deploy_guard.py` 新增 `ClipChecks` 3 条（30 tests OK）。
- **文档**：`CHANGELOG.md` v0.36.54、`docs/release-notes-v0.36.54.md`、`docs/ui-feature-map.md` 已更新。

## 三、验证与门禁

| 项目 | 结果 | 说明 |
|---|---|---|
| Go 门禁 | 通过 | docker `golang:1.26-bookworm`：`go build ./...`、`go vet ./...`、`go test -p 2 -count=1 ./...` 全 ok、race `recorder/runtime/store/httpapi` 全 ok；`gofmt -l` 仅列 9 个本轮未改动的既有文件（非本轮文件） |
| 真实媒体 LAB | 7/7 PASS | recorder：`TestRealMediaAITargetsIdleNoWrite`、`…AdjacentTargets`、`…HighBitrateRing`、`…HEVCAndHighBitrateBound`、`TestRealMediaEventClipFromRing`（2.18s）、`TestRealMediaEventClipHEVC`（2.33s）；runtime：`TestRealMediaClipBackfillCutFromSegment`（0.54s，ffmpeg 真实编码+全量解码校验） |
| Mock UI harness | 69/69 PASS | 事件短片卡片/详情/兼容回退/待生成/重试/组成员、短片设置卡（数据库记录 + 真实清点行）、补齐预览→确认流程、320/390 无溢出 |
| 守卫单测 | 30 tests OK | 含 `ClipChecks` 3 条（pending/failed/存储）与新增清点/心跳检查 |
| 静态门禁 | 通过 | `check_encoding` 894 文件 0 问题；`check_js_syntax` 23 文件 0 问题；`check_secrets --staged` 无发现 |
| 部署守卫 | pre 13 PASS/0 FAIL；post 25 PASS/0 FAIL | post 含录像模式/预缓冲/短片队列/短片文件/pipeline heartbeat/二进制身份；restarts=0，无新 ERROR |
| 生产只读盘点 | 完成 | 见下节与 evidence JSON |

## 四、生产证据（只读）

- **配置未变**：6 镜头 configured/effective/applied 均 `ai_targets`（global 策略 rev 1/1）；3 路录像镜头 `ai_healthy=true`、`motion_ready=true`、`fallback=false`，预缓冲 10.2–13.7s（guard post），open=false；3 路 `detect_off`；`alerts=0`。
- **事件盘点（08:37:09Z，只读 SQLite）**：

| 窗口 | 总数 | motion | person | vehicle | pet | object | legacy_with_path | none | partial | ready | unavailable |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 24h | 990 | 904 | 61 | 1 | 24 | 0 | 281 | 675 | 28 | 6 | 0 |
| 7d | 8014 | 7407 | 532 | 1 | 74 | 0 | 7301 | 679 | 28 | 6 | 0 |
| 全部留存 | 18318 | 15019 | 2077 | 972 | 249 | 1 | 17585 | 682 | 28 | 6 | 17 |

- **部署后新事件（v0.36.54，锚点时间 ≥ 08:17:21Z）**：18320 motion ready（1,117,515 B，16.5s，raw none）、18321 person ready（1,330,047 B，17.5s，raw full）、18322 motion ready（1,710,188 B，18.7s，raw none）、18323 motion ready（1,923,910 B，16.1s，raw none）、18324 motion ready（1,994,150 B，18.1s，raw none）、18325 pet ready（1,912,554 B，16.6s，raw full）；08:53Z 刷新时已到 18339（motion ready，raw none），全部 `clip_source=live_ring`、2560×1440 HEVC。部署前 18315–18319 的 partial（锚点 08:12–08:15Z，旧 v0.36.53 单位 bug）保留未改写。
- **短片文件实测**：`ffprobe` 事件 18320 短片 = hevc 2560×1440 + opus，时长 17.720166 s、大小 1,117,515 B（与 `clip_bytes` 一致）；全量视频解码 762,624 字节（331 帧）、音频解码 244,480 字节（15.28 s），ERR=0。
- **浏览器实测**：事件页 → 事件 18320（motion，clip_state ready，raw_status none）在桌面 1440×900、390×844、320×640 点击卡片 → 详情内视频真实解码（2560×1440 HEVC，`t` 0.20/0.13/0.08，`readyState=4`，`click_to_clip_ready_ms` 641/652/415 ms，无兼容回退）；`/api/events/18320/clip` Range 206、`?codec=h264&h=720` 200 `video/mp4`（`ftyp`）。
- **短片清点**：`clip_inventory`（08:53Z）= scanned 18332、ref_count 17633、verified 17633、known_bytes 16,404,069,482、missing 0、unknown 0、unverified 17（unavailable）、truncated false；`storage.clips` = total 17633、bytes 32,359,585（数据库口径，旧 17585 条 legacy 无字节）、count_24h 30、pending 0、failed 0、unavailable 17。
- **管道心跳**：6 镜头 frames 86,784–97,563；3 路录像镜头 motion_runs 3,240–4,318、ai_runs 63–379、events/clips 3–10，均前进；deploy_guard post `pipeline heartbeat lenses=6 frames=9490 stale=none`（部署早期采样）。
- **日志**：部署后无新 ERROR；仅有既有的 decode concealment WARN（count=1）与过期 token 401 WARN。

## 五、更正（Round 41 遗留）

- **旧短片 0 B**：R41 报告写 v0.36.53 起不再显示 0 B，但设置页实际仍渲染“共 17585 段 · 0 B（其中 17585 段旧短片未记录大小）”。v0.36.54 改为真实文件清点：“已核实短片占用 X（N 个；仍有 M 条未核实）”+ 数据库记录副行；旧记录大小未入库的问题由清点补足。
- **生产自然正例**：R41 标记 NOT_RUN 的“新管线在 ai_targets 下为仅移动事件自动生成短片”，在 v0.36.54 上已观察到：事件 18320、18322–18324、18326–18330、18337–18339 等（motion，raw_status none，clip_state ready，clip_source live_ring）。
- **补齐游标**：R41 `BackfillClips` 在 dry-run 时推进共享游标；v0.36.54 已改为 dry-run 不触碰游标，预览计划可重复、确认只执行同一计划。
- **候选口径**：R41 `EventsMissingClips` 只考虑 `clip_path` 为空的事件；v0.36.54 候选包含 failed/recoverable/missing，并由清点核对真实文件。
- **HTTP 200 不等于可播**：R41 用 HTTP 200/ffprobe 轨道存在证明可播；v0.36.54 对生产短片做了完整 ffmpeg 解码（视频 331 帧 + 音频 15.28 s，ERR=0）与真实浏览器首帧/进度验证（415–652 ms）。

## 六、清理附录

- **本地**：`git rm` round-41 审计文档 5 个（105,096 B）并删除 2 个不入库 ZIP（6,886,823 B）；删除 `runs/r41`（394,807 B）；删除 `runs/r42` 重中间产物 release54/lab-ui/review/shots-before/shots-after/__pycache__（243,060,869 B）；合计 **250,447,595 B**；清理后 `runs/` 463,661 B；`docs/audits/` 只保留 `round-42`、`README.md`、`MEDIA-PIPELINE-BASELINE.md`；round-42 交付物 6,944,565 B（7 个文件）。
- **生产**：删除旧镜像 `kanjia:v0.36.52`（`1bf8bf531e4e`，572 MB）与 `/tmp/kanjia-image-v0.36.54.tar`（216,925,184 B）；保留运行中 `v0.36.54` 与回滚 `v0.36.53`，容器 healthy、restarts=0，20 份备份保留，`/vol5` 剩余 850G（9% 已用）；未触碰任何录像、事件、短片文件或数据库。
- **云端**：删除 Round 41 的 10 个 CI/Release 工件（运行 50236203112、50229203459、50229210151、50226113176、50226117967，共 1,108,370,414 B）；剩余 12 个工件 1,330,745,014 B（8 个受保护历史工件 + 4 个 Round 42 工件）；Release 资产未动。
- 详见 `event-clips-round-42.json` 的 `cleanup_manifest`。
