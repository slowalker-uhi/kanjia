# Round 35 报告 — AI 目标录像的真实可靠性、状态与证据闭环

> 版本：`v0.36.44`（commit `d183cb34407875514fe7ade3a11f5dd77be85e59`）
> 发布：GitHub Release `v0.36.44`，2026-12-17T03:13:22Z 公开（release run `49965398864`；ci run `49965392452` success）
> 生产：`kanjia:v0.36.44`，镜像 `sha256:2600ec51b62a7ec84ffbac7d106e8f1ced3434bea1b35325043a42b2abec9c87`，healthy，restarts=0，Started 2026-12-17T03:15:49Z
> 回滚：`kanjia:v0.36.43`（`ccf3676`，镜像 `sha256:bf0a3483a57fd2217523ce923e2534a0776232993aa429db303554cca42e3756`）保留
> 基线：`v0.36.43`（`ccf3676`，R34 交付的 `ai_targets` 第一版；真实 AI 正链路 KJ-R34-003 为 OBSERVING/NOT_RUN）

---

## 一、用户成果表

| 项 | 内容 |
|---|---|
| 实际用户问题 | 选择「AI 目标录像」后，必须真的留下目标出现前几秒、目标活动全程、目标最后一次确认后约 10 秒的**可播放**录像；平时无目标不落盘；AI 不可用或卡住时不能假装健康、也不能把正常等待误报成「录像中断」；页面要能看懂每路镜头此刻在做什么 |
| 旧行为与版本 | `v0.36.43`：① 预缓冲在每次遇到带参数关键帧时被清空，只保留最后一个 GOP（5 秒设置常不足，甚至只剩 1 秒），且丢弃单个缓冲帧可能破坏 P/B 参考链（KJ-R35-001）；② `takeHold` 会在还没有可用起始帧时清掉 `armed/targetArmed`，短暂目标可能在新关键帧到来前丢布防（KJ-R35-002）；③ 健康判断只看配置、检测器、`failStreak`，零帧/解码卡死/推理停滞仍显示健康；回退只检查 `motionOn`（KJ-R35-003）；④ 运动门控跳过帧不更新 tracker，静止目标在 10 秒收尾后即停录（KJ-R35-004）；⑤ 告警把 `ai_targets` 健康等待当成 `record_gap`，折叠行显示「等待关键帧」而展开行显示「预缓冲」（KJ-R35-005）；⑥ 全局连续录像时设置页完全看不到 AI 规则，相机页状态不刷新（KJ-R35-006）；⑦ 事件卡只用 `clip_path` 区分「有切片/仅快照」，不区分原始录像覆盖（KJ-R35-007） |
| 新行为及页面入口 | **设置 → 录像与存储**：「AI 目标录像规则」改为可展开 `<details>`，全局默认连续时也可见可编辑；标题显示受影响镜头数（配置或生效为 `ai_targets` 的镜头），说明全局默认影响所有「跟随全局」镜头、不会自动开启、改动需重启；保存载荷不变。**相机页**：镜头下拉含 AI 目标；状态区分「预缓冲（含可用秒数/尚未建立）/ 目标触发录制（实际前摇秒数）/ 收尾中（剩余秒数）/ 等待起始帧 / 故障回退·移动录像中或等待动静 / 检测不可用（原因）/ 按计划暂停 / 未录像」；显示最近确认类别与时间；每 5 秒轮询刷新状态框而不重建表单、不丢输入/焦点。**概览/运维**：统一使用同一套镜头状态词（预缓冲、目标录制中、等待动静等），不再把健康等待算作录制中断。**事件页**：卡片与详情分别显示原始录像状态（可用/部分覆盖/写入中/当前无对应录像/未知）与事件切片状态（可回放/文件缺失/无事件切片），由后端按真实录像段覆盖与文件可读性计算（`raw_status`/`raw_coverage_ms`/`clip_state`） |
| 正式版本与生产部署 | `v0.36.44` 已发布并部署生产；部署前 guard 0 失败（一致性备份 `kanjia-20261217-111441.db` 13,869,056 B，SQLite 头与 integrity ok，段 9151、事件 17207、相机 5、磁盘 825 GB、回滚 v0.36.43 存在），部署后 guard 0 失败（版本/镜像内二进制一致、restarts=0、相机 5/人物 3/人脸 16/标签 3、3 路录制推进、无新 ERROR） |
| 实际操作验证与截图 | 生产 BEFORE（v0.36.43）51 张 + 3 视口事件→回放流程；AFTER（v0.36.44）51 张 + 3 流程，全部 overflow=0；另加生产专项 `prod-ai-targets-cameras.png`（临时把一路录制镜头切到 AI 目标：显示「AI 目标」「预缓冲」「预缓冲可用 3.2 秒」「尚无目标确认」，恢复后连续录像继续写段）。LAB 真实 ONNX 模型（生产同款 yolo11n.onnx + libonnxruntime.so 只读复制进隔离数据目录）合成媒体 E2E 21/21、有限场景 10/10、静态在场 11/11；LAB 浏览器 harness 55/55；新增单测与 race 全过 |
| 仍有限制 | ① **生产真实目标触发仍为 NOT_RUN**：35 秒夜间窗口内没有目标出现；本轮只做了模式切换、预缓冲建立、状态/界面与恢复的生产验证（PROD_VERIFIED），正链路由 LAB 真实模型证明（LAB_VERIFIED）；② 真实模型只在 LAB 用 CPU（2 线程）验证，B 帧/异常流按设计不触发，未做长时真实场景统计；③ 静态在场复检每 5 秒一次、最长 60 秒，超过 60 秒完全静止会收尾，再次活动/移动后重新确认（界面写「最后一次确认目标后继续保留」）；④ 预缓冲受 GOP 大小、码率与有界缓存限制，0 秒预录仍从关键帧起写；⑤ 生产未改动任何镜头配置（临时试切已还原原始覆盖值 `""`） |

**开发中（不计入本轮完成）**：无。未改回放播放器、WS/主辅流/共享转码、人脸识别门槛；KJ-UI-R33-006（概览提示合并）仍 OPEN。

---

## 二、开发与发布

| 项 | 值 |
|---|---|
| 代码提交 | `d183cb3` `fix(recording): reliable AI target pre-roll, health/fallback, unified state and event media coverage (Round 35)`；25 文件 +1666 / -187 |
| 录像器（`internal/recorder/recorder.go`） | 多 GOP 有界预录环（按关键帧/参数集开启新 GOP，按整 GOP 淘汰，`PreMS`/`BufMS` 可观测）；`NoteMotion/NoteTarget` 不再复活已禁用/已关闭镜头；`Write` 在缓冲环为空时先判空再取缓冲，不丢失 `armed/targetArmed`；新增「等待可解码起始帧」状态（`waiting_start`）；`targetFirstUS` 以首次看到目标的时刻锚定预录窗口（`aiConfirmGrace=5s` 额外保留），收尾仍以最后一次确认为准；预录音频按窗口暂存并在开段时只保留不早于起始帧的包；`RecorderStats` 新增 `buf_ms/pre_ms/post_remain_ms/waiting_start/target_active`；`Params` 类型修正为 `[][]byte` |
| 运行时（`internal/runtime`） | `ai.go`：`lensAI` 记录 `lastOfferMS/lastStartMS/lastOKMS`；`recordAIEvent` 传入 `targetFirstSeen`（由 `Detection.TrackFirstMS` 从 tracker 的 `First` 反推）；受控静态在场复检（每 5 秒一次、最长 60 秒、仅对配置为 AI 目标的镜头，占用补充槽位后正确释放）；`runtime.go`：`RecordModeState` 增加 `ai_reason/schedule_paused/motion_ready`，`aiTargetsHealth` 区分 `ai_disabled/ai_unavailable/detect_off/schedule_paused/no_frames/inference_error/inference_stuck` 并带启动宽限 15s、推理宽限 30s、回退最短保持 15s 滞回；回退仅在 AI 不健康、配置开启回退、移动管线真实可用且原因不是计划暂停/无帧/检测关闭时成立；`alerts.go`：按生效模式判断是否应有录像，健康等待不报 `record_gap`，开放段停写超过 45 秒才报；`media_health.go`：`LensHealth` 增加 `waiting_start/target_active/target_kind/buf_ms/pre_ms/post_remain_ms/target_ms`；`motion.go`：记录 `startedMS` 与 `lastFrameMS` 供健康判断 |
| 接口（`internal/httpapi`、`internal/store`） | `store.Event` 增加非列字段 `raw_status/raw_coverage_ms/clip_state`；新增 `event_coverage.go`：`annotateEventMedia` 用 `SegmentsBetween` 按镜头计算事件区间覆盖（整文件字节与重叠区间），结合开放段（`RecorderStats` 中 `Open && StartMS>0`）与 `os.Stat`（存在且大小>0）给出 `full/partial/pending/none/unknown` 与 `ready/missing/none`；`handleListEvents` 与 `handleGetEvent` 调用；新增 `event_coverage_test.go` |
| 前端（`internal/web/dist/assets/js`） | `settings.js`：`<details id="sAITargetBox">` 始终存在、按全局模式或受影响镜头数自动展开，标题显示受影响路数，说明全局默认影响范围/不自动开启/需重启；`cameras.js`：`lensRecState` 扩展新状态与原因说明，5 秒轮询只更新 `[data-lens-state]` 状态框并带 `pollGen` 防旧响应；`lensstate.js`：统一状态词并区分 AI 目标/移动/连续；`events.js`：`rawLabel`/`clipLabel` 展示原始录像与切片状态 |
| 文档 | `CHANGELOG.md` 增加 `v0.36.44` 条目；新增 `docs/release-notes-v0.36.44.md`；`docs/ui-feature-map.md` 更新版本、Round 35 ZIP 名、事件/相机/设置三行 |
| 测试 | 新增/扩展：`internal/recorder/preroll_ring_test.go`（多 GOP 预录、字节预算、等待起始帧、运动短暂触发、预录音频、迟到通知不复活禁用镜头）、`recorder_test.go`/`ai_targets_test.go`（多 GOP 断言、首见锚定、0 秒预录）、`internal/runtime/ai_targets_test.go`（健康原因、首见映射、在场复检边界）、`alerts_live_test.go`（空闲 AI 目标不告警、开放 AI/移动段停写告警、移动镜头不误报）、`internal/httpapi/event_coverage_test.go` |
| 本地门禁 | Docker `golang:1.26-bookworm`：`go build ./...`、`go vet ./...`、`go test -p 2 -count=1 ./...` 全部 ok（`go-full3.log`）；`-race`：ai 1.141s、config 1.045s、recorder 1.353s、runtime 26.840s、httpapi 73.761s、store 122.268s，无 DATA RACE（`go-race2.log`）；`check_js_syntax.py` 23 文件 0 问题；`check_encoding.py` 856 文件 0 问题；`check_secrets.py --staged` 21 项无发现 |
| 发布资产（5） | manifest 620 B；tar 216,799,744 B `ca82ec5c…2299`；tar.sha256 83 B；`kanjiad-linux-amd64` 21,196,464 B `561fe90b…7db7`；binary.sha256 86 B；manifest 身份 `kanjia v0.36.44 (d183cb3) linux/amd64 go1.26.12`，镜像内二进制 `d79e54c4…7b60` |
| 部署 | `runs/r35/deploy44.py`：本地/远端 tar sha256 校验、`docker load`、生产镜像 `2600ec51…9c87`、`.env` 切 tag、`compose up -d --no-build`、`deploy_guard post` 0 失败 |

---

## 三、验证证据

### 3.1 单元测试（W1）
- 预录环：3 个 GOP（0/2/4 秒）、5.5 秒预录 → `BufMS=5500`、`PreMS=5500`、13 帧；字节预算淘汰最旧整 GOP；目标到达时环内无可用起始帧保持 `armed`，直到下一个关键帧落盘；运动模式短暂触发先于关键帧也不丢 `armed`；预录音频只保留起始帧之后的包（`aFrames=2`、`audioDropped=1`）；已禁用镜头的迟到 `NoteTarget` 不创建录像器；0 秒预录保留起始关键帧所在完整 GOP（1 GOP 6 帧 + 触发帧 = 7 帧）；首见锚定（4 秒 GOP、18 帧、`PreMS=6000`）。
- 健康与回退：`TestAIHealthReasons` 覆盖安静健康、`no_frames`、`schedule_paused`、无 offers、`inference_stuck`、`inference_error`、`ai_disabled`；计划暂停不报回退；解码器死亡不回退（保持 `ai_targets` 并给出 `ai_reason=no_frames`）；回退最短保持 15 秒滞回；`TestTargetFirstSeenMapsTrackLag`；`TestPresenceReconfirmIsBounded`（首帧通过、同帧拒绝、2 秒过早拒绝、5 秒允许、超过 60 秒拒绝、移动模式镜头不启用）。
- 告警：空闲 AI 目标镜头不报；开放 AI 目标段停写超过 45 秒报；开放移动段停写报；移动镜头实时下界不误报。
- 事件覆盖：`TestEventMediaCoverage` 覆盖 `full/partial/none`、`ready/missing/none`、详情与列表一致。

### 3.2 LAB 浏览器 harness（真实前端 bundle + mock API，55/55）
- 设置页：全局连续录像时 `<details>` 规则区可见可展开，标题显示受影响 7 路；默认 5/10/回退勾选；保存载荷含新字段；折叠不丢编辑；24 小时真实字节与「数据不足」；无自动保存。
- 相机页：4 种录像模式；9 种状态（预缓冲 / 目标触发录制 / 收尾中 / 等待起始帧 / 故障回退·等待动静 / 检测不可用 / 按计划暂停 / 未录像 / 连续录像中）；最近确认（人/车辆）；预缓冲可用秒数；5 秒轮询更新状态而不重载、不丢表单状态；PATCH 载荷正确。
- 概览/运维：预缓冲、目标录制中、等待动静等统一词，不误标；事件：原始录像可用/部分覆盖/当前无对应录像 + 切片可回放/文件缺失/无事件切片，旧文案消失；390/320 无溢出、无页面错误。

### 3.3 LAB 真实 ONNX 模型 + 合成 RTSP 媒体（W2）
模型与库：从生产只读复制 `yolo11n.onnx`（sha256 `634279b4…053b`，10,930,182 B）与 `libonnxruntime.so`（sha256 `6c1585d1…638f`，34,824,680 B）到隔离 LAB 数据目录；测试素材为公开样例图（bus/zidane/dog/cats 及派生的车辆场景），不含生产人脸、数据库或家庭画面。

| 场景 | 结果 | 关键测量（LAB，真实推理） |
|---|---|---|
| 循环场景 E2E（`lab_e2e.py`） | **21/21 PASS** | Phase A：真实模型事件 person 3 / vehicle 4 / pet 2（共 9），`ai_targets` 录像器打开 52 次采样，索引段 3，预录 4291 ms（早于首次确认），收尾 5669 ms（段在轮换边界关闭）；事件带 `raw_status=full`；所有段 ffprobe/完整解码干净。Phase B：`ai_target_classes=["person"]` 重启后，宠物事件仍被 AI 检测（pet 2、person 1），但录像器不打开、无新段（禁用类别不落盘） |
| 有限场景（`lab_scene.py`，黑 15 s + 人像 6 s + 黑 25 s，一次性推流） | **10/10 PASS** | 首次确认 → 段起点 5730 ms；最后确认 → 段终点 10005 ms（≈10 秒收尾）；段长 21264 ms；主体在段内出现于 3934.86 ms（预录覆盖出现前约 3.9 秒）；确认延迟 1795 ms；视频 320 帧 = 320 包，rawvideo 解码 rc 0，音频解码 rc 0；段 369,482 B，h264+opus |
| 静态在场（`lab_presence.py`，3 秒移动叠层 + 27 秒静止人像 + 黑 20 s，运动门控开启） | **11/11 PASS** | 首次确认 1797476016051 → 段起点早 8.5 s；最后确认 → 段终点 9996 ms；段长 44738 ms；静止 12 秒后仍保持打开 19/19 次采样（帧 321→597）；主体出现在段内 3935.86 ms；段 1,392,832 B；视频/音频解码干净 |

**LAB 首轮失败与修复记录（均已在交付前修复并重测）**
- `lab_e2e.py` 首轮 11/18：合成场景的像素变化不足以频繁打开运动门控，推理被跳过；改为对 LAB 镜头关闭运动检测（`PUT /api/lenses/{id}/settings {"exclude":[],"motion":{"enabled":false},"ai":{"enabled":true}}`）后真实推理每帧运行，21/21 通过。这条本身验证了「像素运动不触发 `ai_targets`」的设计。
- 首轮 patched run 19/21：重建管线后前 ~9 秒无帧，健康状态报 `no_frames` → 增加启动宽限（15 秒）后通过。
- `lab_presence.py` 首轮 0 事件：静止画面首帧由单帧黑切图、被运动门控跳过；改为先推 3 秒移动叠层再静止。
- 第二轮 9/11：`presence_runs=1` 只有一次 —— 发现 `aiLoop` 在 presence 路径取了 `aiFloorSlot()` 但只在 `floor` 时释放（槽位泄漏，KJ-R35-009）；修复为 `if floor || presence { aiFloorRelease() }` 后 11/11。
- 帧时间戳诊断：有限场景首帧 1/2 间隔 11 µs（多 AU 同批到达时 `rtspsource` 以到达时间打戳、录像器时长钳到 1 tick），属既有取流行为，非预录环缺陷；媒体验证改用 rawvideo/framemd5 解码与包数对比，不用 null muxer 的合并时间戳警告。

### 3.4 生产验收（`runs/r35/prod_verify.py`，W4）
- 生产 `v0.36.44`，临时试切镜头别名 `prod-camera-1/lens-1`（原覆盖值 `""` 即跟随全局连续，录制中，AI ready/healthy），2026-12-17T03:20:47Z 开始，约 21 秒。
- 启用：`PATCH /api/lenses/{id} {"record_mode":"ai_targets"}` → 200；状态 `configured/effective=ai_targets, ai_healthy=true, ai_reason=null, fallback=false`；录像器 `mode=ai_targets, open=false, armed=false`；约 4.2 秒后 `buf_ms=2028`（预缓冲已建立），无目标不落盘；界面实测：徽标「预缓冲」、详情「预缓冲可用 3.2 秒」「尚无目标确认」（截图 `production/prod-ai-targets-cameras.png`，媒体已脱敏）。
- 告警：试用窗口内只有 1 条既有 `camera_offline`（与录像无关的离线摄像头），无 `record_gap` 误报。
- 恢复：`PATCH record_mode ""` → 200；`configured/effective=continuous, recorder mode=continuous, open=true`；恢复后 6 秒内 `frames 70→191`、`bytes 97,959→212,522`，录像持续写入；`raw_override_restored=true`；其余 5 路镜头前后均为 continuous。
- **PROD_VERIFIED**：升级、模式切换、预缓冲建立、状态/界面、告警不误报、恢复原状。
- **NOT_RUN**：生产真实目标触发录制（35 秒夜间窗口无目标出现）；正链路证据为 LAB 真实模型 21/21 + 10/10 + 11/11。

### 3.5 生产巡检与截图
- BEFORE（`v0.36.43`，2026-12-17T02:55:55Z 采集）：51 张 + 3 视口流程（desktop/m390/m320）全部成功，overflow 全 0；基线：相机 5、镜头 6、段 9151、事件 17207、人物 3、人脸 16、标签 3。
- AFTER（`v0.36.44`，2026-12-17T03:16:30Z 采集）：51 张 + 3 流程，m320 事件流程 `ok=True`（BEFORE 曾出现一次事件详情 404，重跑通过，KJ-R35-008 NOT_REPRODUCED），overflow 全 0。
- 截图范围：13 个设置分区、运维三标签、实时墙、回放、同步、事件、相机；桌面 1440×900 / 平板 1024×768 / 手机 390×844 / 320px。打包 `KANJIA-UI-ROUND-35-v0.36.44.zip`（121 条目，115 PNG：BEFORE 51 + AFTER 51 + 生产专项 1 + LAB 12；`screenshot-index.json` 115 条；`SHA256SUMS` 覆盖全部成员）。
- 巡检：生产镜像 v0.36.44 healthy、restarts=0；无新 ERROR；部署前后数据库完整性 ok；备份 `kanjia-20261217-111441.db` 13,869,056 B（SQLite 头、integrity ok、段 9151、事件 17207、相机 5）—— 说明：R34 报告的 41,075 B 备份并非完整库快照，本轮以真实全量备份为准，未发现数据损坏。

---

## 四、清理与交付

- 本地：移除 LAB 容器 `kj-nvr/kj-pub1/kj-rtsp`、网络 `kj-lab`、镜像 `kanjia:r35lab`；删除 `runs/r35/{lab,model,media,release44,shots-before,shots-after,shots-m320fix,lab-ui}`、`runs/r34`；`runs/` 336.9 MB → 0.7 MB。`git rm -r docs/audits/round-34`（报告在 git 历史中，ZIP 已由所有者收到后删除）。
- 生产：移除回滚之外的旧镜像 `kanjia:v0.36.42` 与 `/tmp` 发布 tar；保留运行中 `v0.36.44`（`2600ec51…9c87`）与回滚 `v0.36.43`（`bf0a3483…`）；25 份数据库备份未动。
- 云端：删除 6 个已淘汰工件（R34 的 CI/Release 与文档 CI 运行，共 663,701,637 B）；保留 12 个（1,330,254,972 B），含本轮 2 次运行与 4 个受保护的历史发布运行；Release 资产未动。
- 交付目录 `docs/audits/round-35/`（7 个文件）：`ROUND-35-REPORT.md`、`AUDIT-ROUND-35.md`、`UI-UX-ROUND-35.md`、`GITHUB-REVIEW-ROUND-35.md`、`ai-target-recording-round-35.json`、`KANJIA-UI-ROUND-35-v0.36.44.zip`（不入库）、`CODE-REVIEW-PACK-ROUND-35.zip`（不入库）。

---

## 五、交付状态汇总

| 能力 | 状态 |
|---|---|
| KJ-R35-001..007 代码修复 | CODE_FIXED |
| 单元/race/前端语法/编码/凭据门禁 | PASS |
| 真实 ONNX 模型 + 合成媒体正链路（LAB） | LAB_VERIFIED（21/21、10/10、11/11） |
| 浏览器 UI harness（LAB） | LAB_VERIFIED（55/55） |
| 正式版本 v0.36.44 与 5 个发布资产 | RELEASED |
| 生产部署与部署后验收 | DEPLOYED / PROD_VERIFIED（升级、状态、界面、恢复） |
| 生产真实目标触发录制 | **NOT_RUN**（夜间 35 秒窗口无目标；LAB 已证） |
