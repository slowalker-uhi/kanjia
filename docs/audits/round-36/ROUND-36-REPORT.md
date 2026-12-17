# Round 36 报告 — 每镜头 AI 目标录像规则（类别 / 前后秒数 / 回退）与生效状态闭环

> 版本：`v0.36.45`（commit `4ec6b600d5c65ae0470fa32f18245a8b29a182a3`）
> 发布：GitHub Release `v0.36.45`，2026-12-17T06:05:33Z 公开（release run `49988645344`；ci run `49988638783` success）
> 生产：`kanjia:v0.36.45`，镜像 `sha256:688fb93206cc15d86616544870701a00712a50249f9cd8d1f9ff543f4a4f18bb`，healthy，restarts=0，Started 2026-12-17T06:08:26Z
> 回滚：`kanjia:v0.36.44`（`d183cb3`，镜像 `sha256:2600ec51b62a7ec84ffbac7d106e8f1ced3434bea1b35325043a42b2abec9c87`）保留
> 基线：`v0.36.44`（`d183cb3`，R35 交付；Round 35 的 7 个问题已修并 LAB 真实模型验证）

---

## 一、用户成果表

| 项 | 内容 |
|---|---|
| 实际用户问题 | 每个镜头看的内容不同：门口只需要人，车位需要人和车，院子需要人和宠物；前后要留几秒也不同。此前只能所有镜头共用一套公共规则，不能按镜头覆盖；且全局默认连续录像时设置页的 AI 规则区被隐藏（KJ-R35-006 的残余设计问题），逐镜头用户被迫改全局默认 |
| 旧行为与版本 | `v0.36.44`：① 只有全局公共规则（`ai_target_classes`/`ai_target_pre_sec`/`ai_target_post_sec`/`ai_target_fallback`），没有每镜头覆盖（KJ-R36-006）；② 预录锚定 `targetFirstSeen` 用墙钟差反推、无采样/确认余量，LAB 实测主体出现前只有 3934.86/3935.86 ms（差约 1.06 秒）；③ 触发过期只在 `afterWrite` 检查、`ResetLens/Close` 对无段镜头不清空缓冲/参数/目标状态，迟到通知可能带入旧代媒体；④ 健康判断要求 AI 与移动计划同时允许（检测计划暂停会被误判），启动期直接返回健康，跳过帧不算推理进度；`RecordModeState` 读取会修改 `fallbackSince`；⑤ 前端相机页折叠行与展开行状态不一致、5 秒轮询不刷新折叠徽标/计数/健康；⑥ 事件覆盖用全局最小-最大范围逐镜头循环累加，重叠段重复计数可超过事件区间，`clip_path` 与 `clip_state` 筛选不一致 |
| 新行为及页面入口 | **相机页**（`#/cameras` → 展开一台相机 → 镜头卡片）：AI 目标录像镜头下方显示一行规则摘要「AI 规则：自定义 / 公共规则 · 人、车辆 · 前 8 秒 / 后 15 秒 · 回退开/关 · 调整规则」；点「调整规则」打开编辑弹窗：来源（跟随公共规则 / 自定义）、人/车辆/动物复选、前录 0–30 秒、后录 5–60 秒、回退开关；保存 `PUT /api/lenses/{id}/record-policy`（`{"policy": null}` 或 `{"classes":[...],"pre_sec":8,"post_sec":15,"fallback":true}`），取消不写入，恢复公共规则一键生效；规则保存在该镜头既有 `settings` JSON 的 `record_policy` 键，不覆盖 `exclude/motion/ai/rules` 等其它键；保存后立即应用到该镜头录像器窗口（无需重启）；切到连续/移动模式不清除已保存的自定义规则；切回 AI 目标录像沿用原规则。**设置 → 录像与存储**：公共规则区标题显示「当前 AI 目标镜头 N 路：公共规则 M 路，自定义 K 路」，并提示到相机页按镜头调整/恢复。**状态**：相机页与概览/运维使用同一套状态词（未录像、未启动、按计划暂停、预缓冲（可用秒数）、等待起始帧、目标触发录制、收尾中（剩余秒数）、故障回退·移动录像中/等待动静、检测不可用（原因）、AI 不可用、目标未录成（原因））；5 秒轮询刷新折叠徽标、计数、健康、状态框与规则摘要而不重建表单。**事件页**：原始录像状态按每镜头区间并集计算（`full` 仅当覆盖 ≥ 事件跨度，`partial`/`pending`/`none`/`unknown`），切片状态按文件真实可读性（`ready/missing/none`）；「有切片」筛选改用 `clip_state` |
| 正式版本与生产部署 | `v0.36.45` 已发布并部署生产；部署前 guard 0 失败（一致性备份 `kanjia-20261217-140714.db` 13,893,632 B，SQLite 头与 integrity ok，段 9126、事件 17274、相机 5、磁盘 828 GB、回滚 v0.36.44 存在），部署后 guard 0 失败（版本/镜像内二进制一致 `64149381…38db`、restarts=0、相机 5/人物 3/人脸 16/标签 3、段 9129、3 路录制推进、无新 ERROR） |
| 实际操作验证与截图 | 生产 BEFORE（v0.36.44）51 张 + 3 视口事件→回放流程；AFTER（v0.36.45）51 张 + 3 流程，全部 overflow=0；生产只读验收：`/api/cameras` 返回 6 路 `record_policies`（全部 `source=global`、`revision=1`、`applied_revision=1`），3 路录制镜头 `configured/effective/applied=continuous`、`ai_healthy=true`、`motion_ready=true`，设置未变（连续录像、段 300 秒、保留 10/30 天、AI 目标默认 5/10/回退开），开放告警 0。LAB 真实 ONNX 模型（生产同款 yolo11n.onnx + libonnxruntime.so 只读复制进隔离数据目录）两镜头隔离实验 47/47；LAB 浏览器 harness 84/84；新增单测与 race 全过 |
| 仍有限制 | ① **生产未做逐镜头规则保存/切换实测**：本轮没有切换任何镜头的录像模式（全部保持原有连续录像与全局规则），生产只验证了只读读取、展示与部署健康；**生产自定义规则保存、生产 AI 目标正触发均为 NOT_RUN**，证据为 LAB 真实模型 47/47（LAB_VERIFIED）；② 真实模型只在 LAB 用 CPU（2 线程、4 fps 采样）验证，素材为公开样例图派生的受控场景（人/宠物/车辆），不是长时真实场景统计；③ 预录受 GOP、码率与有界缓存限制，前录不足会在状态中显示「预缓冲可用 X 秒」；④ 超过 60 秒完全静止会收尾（界面写「最后一次确认目标后继续保留」）；⑤ 生产 26 个数据库备份为 root 所有，未做清理（不属于本轮授权范围） |

**开发中（不计入本轮完成）**：无。未改播放器/WS/主辅流/共享转码/人脸门槛；KJ-UI-R33-006（概览提示合并）仍 OPEN。

---

## 二、开发与发布

| 项 | 值 |
|---|---|
| 代码提交 | `4ec6b60` `feat(recording): per-lens AI target recording policy with editable rules, policy windows and accurate coverage (Round 36)`；24 文件 +1959 / -187 |
| 录像器（`internal/recorder`） | 新增 `policy.go`：`TargetPolicy{Classes, PreSec, PostSec, Fallback}`，`ValidateTargetPolicy`（类别非空、仅 person/vehicle/pet、去重后校验、前 0–30、后 5–60），`ParseLensPolicy` / `WithLensPolicy`（保留镜头 `settings` 其它键，`null` 删除）。`recorder.go`：`Manager` 增加每镜头窗口表 `windows` 与 `SetLensTargetWindow`；每个 `Recorder` 持有 `aiPreUS/aiPostUS`、`closed`、`targetFail`；`SetTargetWindow` 变更时清空缓冲/目标状态并以 `policy` 原因关闭当前段；`Write` 在 `seg==nil` 时检查目标过期（超时写 `target_fail=no_start_frame`），写失败写 `target_fail=write_error`；`takeForTarget` 返回实际预录秒数 `preMS`，仅在写入成功后计入 `PreMS`；`Close` 设置 `closed` 并彻底清理缓冲/参数/目标/音频，`Reset` 可复用；`RecorderStats` 增加 `target_fail` |
| 运行时（`internal/runtime`） | 新增 `record_policy.go`：`lensPolicyState`（自定义/公共、原始覆盖、revision、已应用 revision 与时间）、`RecordPolicyView`（lens_id、source、raw、resolved、applied、revision、applied_revision、applied_at_ms、global）、`SetLensRecordPolicy`（先校验再改状态，revision++，`SetLensTargetWindow` + `reconcileLensMode`）；`RecordPolicies()` 供接口返回。`runtime.go`：启动时从镜头 `settings` 解析 `record_policy`；`RecordModeState` 改为只读（不再改 `fallbackSince`），新增 `Applied/PolicySource/PolicyRevision/AppliedPolicyRevision/AppliedPolicyAtMS`；`reconcileLensMode` 内更新滞回时间；`aiTargetsHealth` 只要求 AI 计划允许（检测计划与录像计划独立）、启动期返回 `starting`、加入跳过进度 `lastSkipMS`（有 offers 但既无推理开始也无跳过进展 → `inference_stuck`）；`ai.go`：`targetKindOf(lensID,…)` 与 `targetFirstSeen(lensID,…)` 按镜头规则取类别并加采样/确认余量（`1000/fps*1000 + 1s + confirm lag`） |
| 告警（`alerts.go`、`handlers_alerts.go`） | 新增 `AlertTargetFail="target_fail"`（标签「目标录像未录成」）：目标已确认但 `target_fail` 非空且镜头在线时上报告警，恢复后按滞回解除；`schedule_paused` 镜头不按「应有录像」判断；按生效模式区分连续/移动/AI 目标 |
| 接口（`internal/httpapi`） | 新增 `handlers_record_policy.go`：`GET/PUT /api/lenses/{id}/record-policy`（校验→规范化类别→`WithLensPolicy`→`Store.UpdateLensSettings`→`Live.SetLensRecordPolicy`→审计 `lens.record_policy`；非法返回 400 `invalid_setting`，不改动其它字段）；`handleListCameras` 增加 `record_policies`；`router.go` 注册路由。`event_coverage.go` 重写：每镜头限定查询范围、`mergeIntervals` 合并重叠/相邻区间并裁剪到事件跨度、`readableFile`（常规文件、大小>0、可打开）、`pending` 仅在 10 分钟内且开放段有 60 秒内新视频写入且与事件区间重叠时成立、`full` 仅在覆盖 ≥ 跨度；`events.js` 的「有切片」筛选改用 `clip_state` |
| 前端（`internal/web/dist/assets/js`） | `cameras.js`：`policies` 状态、`policySummary/policyLineHTML`、`openPolicyEditor` 弹窗（来源、三类别、前后秒数、回退、校验、保存/取消/恢复公共规则）、`lensRecState` 委托统一 `lensState`、5 秒轮询改为 `Promise.all(/api/cameras, /api/cameras/health)` 并更新折叠徽标、计数、健康、状态框与规则行而不重建 DOM；`lensstate.js`：新增 `aiReasonText/targetFailText` 与统一状态（优先级：按计划暂停 → 故障回退 → 检测不可用/AI 不可用 → 目标未录成 → 目标录制中/收尾中 → 等待起始帧 → 预缓冲）；`settings.js`：公共规则区摘要显示 AI 目标镜头 N（公共 M / 自定义 K）与到相机页提示；`media_health.go`：`LensHealth` 增加 `configured/effective/applied/fallback/ai_healthy/ai_reason/schedule_paused/motion_ready/policy_source/policy_revision/target_fail` |
| 文档 | `CHANGELOG.md` 增加 `v0.36.45` 条目；新增 `docs/release-notes-v0.36.45.md`；`docs/ui-feature-map.md` 更新版本、Round 36 ZIP 名、相机页规则 API 与状态、设置页公共规则计数 |
| 测试 | 新增 `internal/recorder/policy_window_test.go`、`internal/httpapi/record_policy_test.go`、`internal/httpapi/event_coverage_test.go`、`internal/runtime/record_policy_test.go`；扩展 `internal/runtime/ai_targets_test.go`、`alerts_live_test.go`、`internal/recorder/ai_targets_test.go`、`recorder_test.go` |
| 本地门禁 | Docker `golang:1.26-bookworm`：`go build ./...`、`go vet ./...`、`go test -p 2 -count=1 ./...` 全部 ok（`go-full.log`）；`-race`：recorder 1.471s、runtime 32.208s、httpapi 90.781s、config 1.052s、store 155.263s、ai 1.216s，无 DATA RACE（`go-race.log`）；`check_js_syntax.py` 23 文件 0 问题；`check_encoding.py` 861 文件 0 问题；`check_secrets.py --staged` 无发现 |
| 发布资产（5） | manifest 620 B；tar 216,819,712 B `b3097a0e…fba7`；tar.sha256 83 B；`kanjiad-linux-amd64` 21,262,096 B `c27ccfbe…aee7`；binary.sha256 86 B；manifest 身份 `kanjia v0.36.45 (4ec6b60) linux/amd64 go1.26.12`，镜像内二进制 `64149381cb62bf0c4bc1029d17984bac6359106f821921d1a832201bec8038db` |
| 部署 | `runs/r36/deploy45.py`：本地/远端 tar sha256 校验、`docker load`、生产镜像 `688fb932…18bb`、`.env` 切 tag、`compose up -d --no-build`、`deploy_guard post` 0 失败 |

---

## 三、验证证据

### 3.1 单元测试（W1）
- 规则存储/校验：空类别、前 31 秒、后 4 秒、未知类别、重复类别均 400 拒绝且不改变已存规则；保存自定义（`["vehicle","person"]` 规范化为 `["person","vehicle"]`，8/15，`fallback=false`）后，`exclude/motion/ai` 与未知键保持不变；再次 `PUT /settings` 不丢 `record_policy`；镜头 B 仍继承公共规则；清除后恢复公共；两个镜头规则互相隔离。
- 录像器窗口/生命周期：`TestManagerTargetWindowDrivesPreAndPost`、`TestTargetWindowChangeClosesOpenSegmentAndClearsTrigger`（窗口变更关闭当前段、清空触发）、`TestTargetExpiresWithoutStartFrameReportsFail`（无起始帧过期写 `no_start_frame`）、`TestResetClearsIdleState`、`TestCloseClearsIdleStateAndRejectsWrites`；原有预录环/音频/等待起始帧/迟到通知测试继续通过。
- 运行时：`TestLensRecordPolicyIsolationAndInheritance`、`TestLensPolicyFallbackFlag`、`TestRecordModeStateDoesNotMutateFallback`、`TestAIHealthStartingState`、`TestAIHealthScheduleIndependence`（检测计划暂停不等于录像计划暂停）；`TestTargetConfirmedButNotRecordedPages`（`target_fail` 告警）、`TestSchedulePausedLensIsNotPaged`；`TestTargetFirstSeenMapsTrackLag` 更新为带采样/确认余量（fps 2、1500 ms 延迟 → −4500 ms）。
- 事件覆盖：`TestEventMediaCoverage` 覆盖 `full/partial/none`、`ready/missing/none`、列表与详情一致；本轮修复了单测发现的「每镜头范围更新未写回 map」缺陷（`ranges[e.LensID] = r`）。

### 3.2 LAB 浏览器 harness（真实前端 bundle + mock API，84/84）
- 设置页：全局连续时公共规则区显示「当前 AI 目标镜头 7 路：公共规则 5 路，自定义 2 路」；不自动保存；24 小时实际字节与「数据不足」区分。
- 相机页：规则摘要行显示自定义/公共与类别、前后秒数、回退；编辑器打开/保存/取消/恢复公共/客户端校验/服务端 400 错误展示；5 秒轮询更新规则摘要与状态而不重建 DOM；折叠徽标与展开状态一致。
- 概览/运维统一状态词；事件原始录像与切片分别显示；390/320 弹窗无横向溢出、可操作；1440/390/320 全部 overflow=0。
- 本轮 harness 发现并修复的前端缺陷：恢复公共规则按钮位于 modal footer 但用 `m.body` 查询导致 `onclick` 为 null（改 `m.foot.querySelector("#rpRestore")`）；相机页「目标录制中」与既有「目标触发录制」词不一致（映射统一）。

### 3.3 LAB 真实 ONNX 模型 + 合成 RTSP 媒体（W2，47/47）
模型与库：从生产只读复制 `yolo11n.onnx`（sha256 `634279b4…053b`，10,930,182 B）与 `libonnxruntime.so`（sha256 `6c1585d1…638f`，34,824,680 B）到隔离 LAB 数据目录；镜像 `kanjia:r36lab`（sha256 `add4580e…ede4`，基于 `4ec6b60` 工作树构建，VERSION `v0.36.44-lab` 仅用于 LAB）；素材为公开样例图（zidane/bus/cats 及派生车辆场景）合成受控视频，不含生产人脸、数据库或家庭画面。

| 场景 | 结果 | 关键测量（LAB，真实推理） |
|---|---|---|
| 镜头 A 自定义 人 8/15、回退开、运动门控开；镜头 B 自定义 车辆+动物 6/20、回退关、运动门控关 | 规则保存/校验/重启持久化/切连续保留自定义/切回 AI 目标 全部 PASS | A `resolved=applied=人 8/15`，B `车辆、动物 6/20`，`applied_revision=revision`；空类别/前 31/未知类别 400；公共设置保持默认（连续、三类、5/10、回退开） |
| A1 纯运动（真实像素运动 8 秒，无人/车/宠物） | PASS | 真实运动事件触发（score 0.105）、AI 推理经过运动门控（`infer_ok>0`）、无目标事件、录像器从未布防/打开、无新段 |
| A2 人像 6 秒（自定义 8/15） | PASS | 人事件 score 0.786；1 段 31,156 ms；主体在段内出现于 **8950.47 ms**（≥8 秒）；最后确认后 **14828 ms** 收尾；事件详情 `raw_status=full, raw_coverage_ms=15102, clip_state=ready`；ffprobe h264+opus，视频/音频解码 rc 0，468 包 |
| B1 宠物（6/20） | PASS | 宠物事件 score 0.892；1 段 34,209 ms；主体出现于 **6941.11 ms**（≥6 秒）；收尾 **19963 ms**；解码 rc 0 |
| B2 车辆（6/20） | PASS | 车辆事件 score 0.874；1 段 34,213 ms；主体出现于 **6940.30 ms**；收尾 **19958 ms**；解码 rc 0 |
| B3 禁用类别（B 规则为车+宠物，推人像） | PASS | 人事件仍被检测（score 0.843），但录像器从未打开、无新段（禁用类别不触发落盘） |
| A3 恢复公共规则（默认 5/10） | PASS | 人事件 score 0.786；1 段 23,202 ms；主体出现于 **5935.07 ms**（≥5 秒）；收尾 **9938 ms**；解码 rc 0 |
| 恢复连续录像 | PASS | A/B 两路 `record_mode=""` → `configured/effective/applied=continuous`，录像器打开并写入（frames 78 / 88）；公共设置未变 |

**说明**：本实验为受控两镜头隔离实验，验证每镜头规则隔离、真实类别触发、前/后录覆盖、禁用类别不落盘、纯运动不触发与恢复；不是长时真实场景统计。

### 3.4 生产验收（W4，只读）
- 生产 `v0.36.45` 升级后只读检查（2026-12-17T06:09Z 与 06:12Z）：
  - 版本 `v0.36.45 (4ec6b60)`，容器 healthy、restarts=0、Started 2026-12-17T06:08:26Z；生产镜像 `sha256:688fb932…18bb`；运行中二进制 `64149381cb62bf0c` 与 Release manifest `in_image_binary` 一致（`deploy_guard post` PASS）。
  - `/api/cameras` 新增 `record_policies`：6 路镜头全部 `source=global`、`revision=1`、`applied_revision=1`、`applied_policy_at_ms` 为启动时刻；3 路录制镜头 `configured/effective/applied=continuous`、`fallback=false`、`ai_healthy=true`、`motion_ready=true`；3 路非录制镜头 `detect_off`。
  - 设置未变：`record_mode=continuous`、`segment_sec=300`、`retain_days=10`、`event_retain_days=30`、`ai_target_classes=[person,vehicle,pet]`、前 5/后 10/回退开、`ai_enabled=true`、`ai_fps=2`。
  - 开放告警 0（告警标签已包含 `target_fail`「目标录像未录成」）。
  - 3 路录制镜头持续写段（guard post：最后段 0.4 分钟前，段 9126→9129）；相机 5、人物 3、人脸 16、标签 3 与部署前一致；数据库 integrity ok。
  - 旧镜像 `v0.36.43` 已移除；保留 `v0.36.45`（运行）与 `v0.36.44`（回滚）；26 个数据库备份（root 所有）未动。
- **PROD_VERIFIED**：升级、只读接口返回每镜头规则视图、状态字段、告警标签、连续录像继续、回滚版本保留。
- **NOT_RUN**：生产逐镜头自定义规则保存/切换（本轮没有切换任何镜头模式）、生产 AI 目标正触发（全部镜头保持连续录像，无授权切换）。正链路证据为 LAB 真实模型 47/47（LAB_VERIFIED）。

### 3.5 对 Round 35 证据的修正（§2 要求）
1. **预录时长**：R35 有限场景/静态场景实测主体出现前只有 3934.86 / 3935.86 ms，不足 5 秒；旧 harness 的 3500 ms 阈值过宽。本轮把 `targetFirstSeen` 改为按镜头规则取类别并加入采样/确认余量（`1000/fps*1000 + 1s + confirm lag`），R36 LAB 实测：自定义 8 秒 → 8950.47 ms；6 秒 → 6940–6941 ms；默认 5 秒 → 5935.07 ms，均 ≥ 配置前录。R35 循环场景的 4291/5669 ms 不作结论（段轮换边界）。
2. **Phase A/B 歧义**：R35 Phase A 的类别计数不能证明每类独立开段，Phase B 的「classes=[person] 仍有宠物事件」无法区分历史/新确认。本轮改为每类独立场景、独立检查：A1 纯运动无目标无段；A2 人 1 段；B1 宠物 1 段；B2 车辆 1 段；B3 禁用类别（推人像）有人事件但 0 段。R35 的 Phase B 条目保留为「已由 R36 独立实验取代，不再作为正/负结论」。
3. **生产试用表述**：R35 实际启用 03:20:47Z → 恢复 03:20:58Z（约 11 秒），不是「35 秒窗口」；`other_modes` 只记录 3 路，不能证明其余 5 路不变。R35 生产只证明模式切换/预缓冲/状态/恢复与短时写入推进。本轮生产不做任何模式切换，只读验收。
4. **版本对象对账**：三个对象分开报告——独立二进制 `kanjiad-linux-amd64` sha256 `c27ccfbe1555dc142b79bb9b06cc7aed324dc8c05170c3f67aea07f647cdaee7`；Release manifest `in_image_binary` `64149381cb62bf0c4bc1029d17984bac6359106f821921d1a832201bec8038db`；生产实测运行二进制 `64149381cb62bf0c`（与 manifest 一致）。R35 GITHUB-REVIEW 中「容器二进制等于 561fe90b」的说法以 manifest 为准修正为 `d79e54c4…`（见 R36 GITHUB-REVIEW 附录）。
5. **JSON 脱敏**：R35 证据 JSON 的正则脱敏把小数位（如 `0.xxxx`）误替换成 `0.camera-x` 并出现乱码；本轮 `build_evidence.py` 采用结构化脱敏（只替换字符串与键，数字保持原类型与数值），校验 `camera-x`/`lens-x` 计数 0、乱码 0。

### 3.6 生产巡检与截图
- BEFORE：`v0.36.44`（`d183cb3`），2026-12-17T06:01:33Z 采集 51 张 + 3 视口流程（desktop/m390/m320 全部 ok=True）。
- AFTER：`v0.36.45`（`4ec6b60`），2026-12-17T06:12:39Z 采集 51 张 + 3 流程（全部 ok=True），overflow 全部 0。
- 逐图索引：`KANJIA-UI-ROUND-36-v0.36.45.zip` 内 `screenshot-index.json`（118 条：BEFORE 51 / AFTER 51 / LAB 16），`SHA256SUMS` 覆盖除自身外全部成员；`laboratory/` 为 LAB mock（真实前端 bundle + 模拟 API，无真实数据），生产截图全部为真实生产。
- 生产巡检未发现新问题（无新 ERROR、无重启、3 路录制推进、开放告警 0）。

---

## 四、存储与保留

- 24 小时存储统计保持既有实现与文案（过去 24 小时实际录像 / 数据不足）；`record_policy` 只影响 AI 目标录像的触发类别与前后窗口，不改变连续/移动录像、保留天数、归档、水位或磁盘保护。
- 事件原始录像状态由真实索引覆盖并集计算（每镜头限定范围、区间合并、裁剪到事件跨度、可读文件校验、开放段新鲜写入检查），不再把 `clip_path` 当成原始录像可用性，也不把事件起止 ±1.5s/8s 当成配置前/后录。

---

## 五、清理附录

| 范围 | 清理内容 | 验证 |
|---|---|---|
| 本地 | 删除容器 `kj-pub1/kj-pub2/kj-nvr/kj-rtsp`、网络 `kj-lab`、镜像 `kanjia:r36lab`（810 MB）；删除 `runs/r36/{lab,model,media,release45,shots-before,shots-after,lab-ui,__pycache__}` 与上一轮 `runs/r35`；`git rm` 上一轮 `docs/audits/round-35`（报告在 git 历史，ZIP 已随所有者收到后删除） | `runs` 410.4 MB → 0.61 MB；`docs/audits` 仅 `round-36` + `README.md` + `MEDIA-PIPELINE-BASELINE.md`；`round-36` 7 个文件 |
| 生产 | `docker rmi kanjia:v0.36.43`（`bf0a3483…3756`）；删除 `/tmp/kanjia-image-v0.36.45.tar`（216,819,712 B）；保留 `v0.36.45`（运行）与 `v0.36.44`（回滚）；26 个数据库备份、真实录像/事件/人物/人脸/标签/配置未动 | `docker images` 仅 v0.36.45/v0.36.44；容器 healthy restarts=0；磁盘 828 GB 可用 |
| 云端 | 删除 R35 代码 CI/Release（runs 49965392452 / 49965398864）与 R35 文档 CI（49968592168）的 6 个 artifact，共 663,810,002 B；保留本轮 4 个 + 受保护 8 个（runs 49805194114 / 49805185360 / 49791043312 / 49791035629） | 剩余 12 个 artifact 1,330,338,365 B；Release 资产未动 |
| 保护 | `docs/audits/round-36/*`（4 份报告 + 证据 JSON + 2 个 ZIP）；运行镜像与回滚镜像；数据库备份与真实业务数据；受保护云端 artifact；官方 Release v0.36.45 资产 | 清理前后逐项核对，详见 `recording-policy-round-36.json` 的 `cleanup_manifest` |

---

## 六、结论

- **CODE_FIXED**：KJ-R36-001..006 全部修复并覆盖单测/race；新增的 3 个小缺陷（事件覆盖区间写回、规则弹窗恢复按钮查询、状态词映射）同步修复。
- **LAB_VERIFIED**：真实 ONNX 模型两镜头 47/47、浏览器 harness 84/84、单元与 race 全过。
- **RELEASED**：v0.36.45（CI 49988638783、release 49988645344，5 资产）。
- **DEPLOYED / PROD_VERIFIED（只读）**：生产 v0.36.45 healthy，`record_policies` 6 路可见，设置与 3 路录制连续写段未变，告警 0；BEFORE/AFTER 51+51 截图与 3+3 流程。
- **NOT_RUN**：生产逐镜头自定义规则保存/切换、生产 AI 目标正触发（全部镜头保持连续录像，未做未授权的模式切换）。
