# Round 34 报告 — AI 目标录像（`ai_targets`）

> 版本：`v0.36.43`（commit `ccf3676255b857ae76a05ac22550ec58c65c97d7`）
> 发布：GitHub Release `v0.36.43`，2026-12-16T17:19:17Z 公开（release run `49856970061`；ci run `49856958441`）
> 生产：`kanjia:v0.36.43`，镜像 `sha256:bf0a3483a57fd2217523ce923e2534a0776232993aa429db303554cca42e3756`，healthy，restarts=0，Started 2026-12-16T17:21:08Z
> 回滚：`kanjia:v0.36.42`（`1a7a8a4`，镜像 `sha256:52f9b50f695ac2b7a6f9e9c9e9d8438fa876d9c8e1742649d0aff96a6a059904`）保留

---

## 一、用户成果表

| 项 | 内容 |
|---|---|
| 实际用户问题 | 录像盘只想留给「有人、车、动物出现前后」的片段，又不想丢掉目标出现前的几秒；AI 不可用时需要明确知道并可选回退，而不是静默停录 |
| 旧行为与版本 | `v0.36.42` 只有「连续录制」与「仅在有动静时」两种模式（像素运动触发，无目标类别、无目标预录/收尾、无 AI 回退状态）；事件卡片不显示时长与是否可回放 |
| 新行为及页面入口 | 设置 → 录像与存储：录像模式新增「AI 目标录像（只保留目标片段）」，展开目标类别（人/车辆/动物）、目标出现前保留（0–30 秒，默认 5）、目标消失后继续录（5–60 秒，默认 10）、AI 不可用时回退（默认开）与当前状态说明；磁盘卡片新增「过去 24 小时实际录像」（无样本显示「数据不足」）。相机页：每路镜头录像模式新增「AI 目标」，卡片显示状态（预缓冲 / 目标触发录制 / 收尾中 / 故障回退 / AI 不可用 / 未录像）与最近触发类别/时间。事件卡片：显示时长与「有切片可回放 / 仅快照，无切片」。全局默认仍是连续录像，逐路自愿开启 |
| 正式版本与生产部署 | `v0.36.43` 已发布并部署生产；部署前 guard 0 失败（数据库备份 `kanjia-20261217-012007.db`、integrity ok、索引 9203、5 相机），部署后 guard 0 失败（版本/二进制一致、restarts=0、3 路录制、录像推进、无新 ERROR） |
| 实际操作验证与截图 | 生产 BEFORE/AFTER 各 51 张 + 3 视口事件→回放流程（overflow 全 0）；生产专项截图把 `camera-1/lens-1` 临时切到「AI 目标」：相机页显示「AI 目标」「预缓冲」「尚无目标触发」，随后恢复「连续」并验证录像推进；LAB 浏览器 harness 36/36；LAB 真实合成 RTSP 媒体 23/23；新增单测与 race 全过 |
| 仍有限制 | ① 生产 AI 目标真实触发录制在 540.7 秒夜间窗口内未出现目标（0 个 AI 事件），触发路径仅由单测/状态机覆盖，标 **NOT_RUN / OBSERVING**（KJ-R34-003）；② LAB 镜像无 ONNX 模型，只验证了回退与关闭回退后的不落盘，未做真实推理触发；③ 人脸识别不是录像门槛；④ 未确认瞬态目标、B 帧/异常流按设计不触发；⑤ 回放/概览/其它页面未改 |

**开发中（不计入本轮完成）**：无。未改回放、概览告警合并（KJ-UI-R33-006 仍 OPEN）。

---

## 二、开发与发布

| 项 | 值 |
|---|---|
| 代码提交 | `ccf3676` `feat(recording): AI target recording mode (ai_targets) with pre/post roll, fallback and UI`；19 文件 +1248 / -50 |
| 后端 | `internal/config/config.go`（`ai_target_classes`/`ai_target_pre_sec`/`ai_target_post_sec`/`ai_target_fallback` 默认值、归一化、校验，`record_mode` 接受 `ai_targets`）；`internal/recorder/recorder.go`（`ModeAITargets`、`NoteTarget`、关键帧预录缓冲、收尾超时、600 秒轮换、`Armed/TargetMS/TargetKind/TargetActive` 统计）；`internal/runtime/runtime.go`（`NoteTarget`、`RecordModeState` 回退/恢复、5 秒巡检、`recordModeLoop`）；`internal/runtime/ai.go`（确认轨迹后按启用类别 `NoteTarget`，`failStreak`）；`internal/httpapi/handlers_settings.go`、`handlers_cameras.go`、`storage.go`（字段读写、PATCH 校验、`/api/cameras` 返回 `record_modes`/`recorders`/`ai`/`default_record_mode`/`ai_target_fallback`、24 小时实际字节） |
| 前端 | `settings.js`（模式选项、AI 目标子框、状态说明、24 小时卡与镜头表、保留说明、保存载荷）；`cameras.js`（镜头模式下拉、状态徽标、最近触发、回退说明）；`events.js`（卡片时长与可回放文本）；`app.css`（`[hidden]{display:none!important}`） |
| 测试 | 新增 `internal/config/ai_targets_test.go`（112 行）、`internal/recorder/ai_targets_test.go`（290 行）、`internal/runtime/ai_targets_test.go`（151 行）；`settings_patch_test.go`、`lens_record_test.go` 各增用例 |
| 本地门禁 | Docker `golang:1.26-bookworm`：`go build ./...` OK；`go vet` OK；目标包 `go test -count=1` OK（config 0.040s、recorder 0.292s、runtime 10.491s、httpapi 18.828s）；全量 `go test ./...` 全部 ok；`-race`：config 1.055s、recorder 1.346s、runtime 26.193s、httpapi 65.146s、store 113.879s，无 DATA RACE；`check_js_syntax.py` 23 文件 0 问题；`check_encoding.py` 853 文件 0 问题；`check_secrets.py --staged` 15 项无发现 |
| 发布资产（5） | manifest 620 B `564eef0a…295e`；tar 216,780,800 B `3438c854…0ec6`；tar.sha256 83 B `1840a0a3…5591`；`kanjiad-linux-amd64` 21,159,600 B `8b3f7593…cfba`；binary.sha256 86 B `110cfec7…0604`；manifest 身份 `kanjia v0.36.43 (ccf3676) linux/amd64 go1.26.12`，镜像内二进制 `1b27543d…9ea3` |
| 部署 | `runs/r34/deploy43.py`：本地/远端 tar sha256 校验、`docker load`、生产镜像 `bf0a3483…3756`、`.env` 切 tag、`compose up -d --no-build`、`deploy_guard post` 0 失败 |

---

## 三、验证证据

### 3.1 单元测试（新增）
- 配置：默认值（类别 person/vehicle/pet、pre 5、post 10、fallback true）；`record_mode` 接受 `ai_targets`；非法类别、pre 0–30、post 5–60 越界拒绝；加载时归一化/夹紧；空类别在 PUT 路径被拒。
- 录像器：像素运动不触发 `ai_targets`；预录保留关键帧并从关键帧起写；收尾期间新目标重置计时；600 秒轮换；0 秒预录；`Manager.NoteTarget` 仅在 `ai_targets` 模式创建录像器；`SetMode` 清空目标布防与缓冲。
- 运行时：`targetKindOf` 类别优先级（person > vehicle > pet）与类别过滤；`RecordModeState` 在 AI 不健康时给出 `fallback` 并在恢复后回到 `ai_targets`；`NoteTarget` 能到达录像器。
- HTTP：`TestAITargetSettingsPatchAndPayload`（GET/PUT 新字段）；`TestLensRecordModeAITargets`（PATCH 镜头 `record_mode=ai_targets` 后持久化可读）。

### 3.2 LAB 浏览器 harness（真实前端 bundle + mock API）
- 36/36 通过：设置页模式选项、AI 子框按模式显示/隐藏、默认值 5/10/回退勾选、状态文案（AI 可用/不可用/回退路数）、24 小时无样本「数据不足」与有样本真实字节、PUT 载荷、无页面错误；相机页下拉含 `ai_targets`、8 种状态徽标、最近触发（人/车辆）、回退说明、PATCH 载荷、无页面错误；事件卡片时长/可回放文本/宠物标签；390 与 320 宽度无溢出。
- 首轮 2 项失败即 KJ-R34-001（`hidden` 被 `.set-grid` 覆盖）与 KJ-R34-002（回退徽标分支顺序），修复后全过。

### 3.3 LAB 真实合成媒体（合成 RTSP + 音频，无 ONNX 模型）
- 23/23 通过：默认连续；非法值 400；PATCH 镜头 `ai_targets` 200；无模型时 `configured=ai_targets, effective=motion, fallback=true, ai_healthy=false`，回退移动录像继续写段；关闭回退后重启，`configured=ai_targets, effective=ai_targets, fallback=false, ai_healthy=false`，20 秒内持续像素运动下统计段数不变、录像器 `armed=false, open=false`（普通运动不触发）；恢复连续后继续写段；录像段存在、ffprobe 可读、首帧为关键帧、ffmpeg 解码无错误。
- 说明：LAB 只覆盖回退/关闭回退路径；真实推理触发由单测与生产观察覆盖。

### 3.4 生产验收（`runs/r34/prod_verify.py`）
- 镜头：`camera-1/lens-1`（录制中、AI healthy），原 `record_mode=""`（跟随全局连续）。
- 启用 `ai_targets`：PATCH 200；状态 `configured/effective=ai_targets, fallback=false, ai_healthy=true`；录像器 `mode=ai_targets, open=false, armed=false, waiting_keyframe=true, idle_frames` 增长。
- 观察 540.7 秒（2026-12-16 17:26–17:36 UTC，本地 01:26–01:36）：无 AI 目标事件，`triggered=false`，`events_in_window` 为空；像素运动未触发落盘。
- 恢复：PATCH `record_mode=""` 200 → `configured/effective=continuous, recorder mode=continuous, open=true`；后续探针 5 秒内 `frames 329→380`、`bytes 291341→337459`、`last_write_ms` 推进；其余 5 路镜头前后均为 continuous。
- 脚本 `restored` 字段为 False 属假阴性：脚本把解析后的 `configured="continuous"` 与原始覆盖值 `""` 比较；证据 JSON 的 `prod_verification.restore_verification` 记录了原始 flag、原因、恢复后状态与直接探针，结论 **RESTORE_VERIFIED**（KJ-R34-005）。

### 3.5 生产巡检与截图
- BEFORE（`v0.36.42`，2026-12-16T16:50Z 探针）：healthy，uptime 12498s；5 相机 / 6 镜头，3 路录制；AI `enabled/ready=true`，3 路镜头 AI 统计 frames 约 12k–18k；`record_mode=continuous`、`retain_days=10`、`event_retain_days=30`、`segment_sec=300`。
- AFTER（`v0.36.43`）：guard post 0 失败（版本/二进制一致、restarts=0、相机 5、人物 3、人脸 16、标签 3、段 9206、录像推进、无新 ERROR）；观察窗口内段数 3096→3095 为旧段保留/闭合变化，不是错误。
- 截图：BEFORE 51 张、AFTER 51 张（桌面 1440×900 / 平板 1024×768 / 手机 390×844 / 320px；13 个设置分区、运维三标签、实时墙、回放、同步、事件、相机），另加生产专项 `prod-ai-targets-cameras.png`；LAB 10 张（异常/回退状态）。全部打包在 `KANJIA-UI-ROUND-34-v0.36.43.zip`（119 条目，113 PNG，索引 113 条，SHA256SUMS 覆盖全部成员）。

---

## 四、生产巡检发现

- 本轮部署前后巡检未发现新的 P0/P1 运行故障；历史问题状态见 `AUDIT-ROUND-34.md`。
- 观察：夜间 540 秒内 `camera-1/lens-1` 无 AI 目标事件（无人物/车辆/宠物），`ai_targets` 未产生录像；这是验证缺口 KJ-R34-003（OBSERVING），不是停录故障（恢复后连续录像正常推进）。
- 数据完整性：部署前备份 `kanjia-20261217-012007.db`（41,075 B，integrity ok）；未删除任何真实录像、人物库、事件或配置；本轮未做数据库结构变更。

---

## 五、清理记录（详见 `ai-target-recording-round-34.json` 的 `cleanup_manifest`）

| 范围 | 清理内容 | 结果 |
|---|---|---|
| 本地审计目录 | `docs/audits/round-33/`（9 文件，含报告与截图 ZIP）整体移除（`git rm -r` + 残留目录），只保留当前轮 `docs/audits/round-34/`（6 文件）、`README.md`、`MEDIA-PIPELINE-BASELINE.md` | 完成 |
| 本地 runs | 删除 `runs/r33`、`runs/r34/lab`（1,432.6 MB）、`runs/r34/release43`（226.9 MB）、`shots-before/after`、`lab-ui`；runs 由 1,678.5 MB 降至 0.4 MB | 完成 |
| 本地 Docker | 删除本轮实验室容器 `kj-nvr`、`kj-pub1`、`kj-rtsp`，镜像 `kanjia:r34lab`（810 MB），网络 `kj-lab`；未动其它项目资源 | 完成 |
| 生产 | 删除 `kanjia:v0.36.41`（旧回滚）与 `/tmp/kanjia-image-v0.36.43.tar`（216,780,800 B）；保留 `v0.36.43`（运行中）与 `v0.36.42`（回滚）；12 份数据库备份、数据目录、其它项目镜像与构建缓存未动 | 完成 |
| 云端 | 删除 Round 33 文档 CI 的 6 个未保护 artifacts（660,760,267 B，0 失败）；保留 12 个（1,330,176,192 B）：本轮 2 个 run 的 4 个 + 4 个受保护 run 的 8 个；GitHub Release 资产全部保留 | 完成 |

---

## 六、交付状态与未跑项

| 状态 | 内容 |
|---|---|
| CODE_FIXED | `ai_targets` 模式、配置/校验/持久化、录像器状态机、运行时回退/恢复、HTTP/前端全部完成并提交 `ccf3676` |
| LAB_VERIFIED | 单测与 race 全过；LAB UI harness 36/36；LAB 真实合成媒体 23/23（回退、关闭回退不落盘、恢复连续、关键帧/解码） |
| RELEASED | `v0.36.43`，release run `49856970061` success，5 资产已发布 |
| DEPLOYED | 生产 `v0.36.43` healthy，restarts=0；guard pre/post 0 失败 |
| PROD_VERIFIED | 生产单镜头模式切换/状态暴露/像素运动不触发/恢复连续录像推进；BEFORE/AFTER 截图与流程 |
| OBSERVING / NOT_RUN | 生产真实 AI 目标触发录制（KJ-R34-003）；真实模型 + 合成目标端到端触发；600 秒长活动轮换、多目标共享段、收尾重置计时仅单测/状态机覆盖；概览告警合并（KJ-UI-R33-006 OPEN）；冷启动 HEVC seek 复测；B 帧 RTSP 实验；200% 缩放/键盘/axe |

### 交付物（`docs/audits/round-34/`，6 文件）
| 文件 | 说明 |
|---|---|
| `ROUND-34-REPORT.md` | 本报告 |
| `AUDIT-ROUND-34.md` | 问题登记册（KJ-R34-001..005 + 历史状态表） |
| `UI-UX-ROUND-34.md` | UI/UX 审计 |
| `GITHUB-REVIEW-ROUND-34.md` | GitHub 复审与发布对账 |
| `ai-target-recording-round-34.json` | 脱敏证据包（本地门禁、单测、LAB UI/媒体、生产探针与验收、发布、清理清单） |
| `CODE-REVIEW-PACK-ROUND-34.zip` | 源码复审包（快照 + diff + manifest，不入库） |
| `KANJIA-UI-ROUND-34-v0.36.43.zip` | 生产 BEFORE/AFTER + LAB 截图包（不入库） |
