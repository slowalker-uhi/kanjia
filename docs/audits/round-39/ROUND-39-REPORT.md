# Round 39 报告：录像可靠性、真实状态与事件证据

- 交付版本：**v0.36.48**（commit `de342dfdef664fac6543db63ed06f2699a54a86a`，tag `v0.36.48`）＋ **v0.36.49**（commit `3c19d6095a4e6ae1369cf5cb93a5517d9ad2b49a`，tag `v0.36.49`，320px 下拉框修正）
- CI：`50107000876`（v0.36.48，成功）、`50112195371`（v0.36.49，成功）；Release：`50107009480`（v0.36.48，成功，5 资产）、`50112204834`（v0.36.49，成功，5 资产）
- 生产镜像（运行中）：`kanjia:v0.36.49` `sha256:0a079602e7da4109425964e0fbeea81c79e0f7d45b78dfdc32f5ebda86d9b40a`，healthy，restarts=0，启动于 2026-12-17T17:25:26Z
- 回滚镜像保留：`kanjia:v0.36.48` `sha256:4b5d7193dea288f6ed9209eb741ae00a042ee9b8f1bd4c5a0b6a536d8efae728`
- 部署前备份：`kanjia-20261218-012420.db`（digest `1a4a2c1f051b96cc`，SQLite 完整性 ok）；`/vol5` 剩余 898,889,015,296 B（10% 使用）
- 生产观察：BEFORE 2026-12-17T14:49:43Z（v0.36.47）；AFTER 2026-12-17T17:26:11Z（v0.36.49）；时区 UTC（Asia/Shanghai = UTC+8）
- 所有者决策：生产 `record_mode=ai_targets` 是用户本人在设置页选择（audit id 2819）；本轮**未改**录像模式、类别、前/收尾、回退、计划、镜头开关、保留策略，未动真实录像/事件/人物库/人脸/配置。

## 一、先回答五个问题

**1) 智能录像空闲是否正常？**
正常。部署后探针（17:26:11Z，v0.36.49）显示 6 个镜头全部 configured/effective/applied = `ai_targets`；3 路录像镜头 `ai_healthy=true`、`motion_ready=true`、`fallback=false`，录像器 `open=false`、`armed=false`、`frames=0`，预缓冲 `buf_ms` = 12,868 / 14,693 / 13,793 ms；3 路未开启录像镜头 `ai_healthy=false`（理由 detect_off，符合配置）；告警 `open=0`；`/api/alerts` 无录像类告警。**没有目标时不写文件**，同时原生视频帧仍在进入预缓冲。

**2) 是否最高原生？**
是，且现在**每个镜头都能独立看到原生源**。3 路录像镜头的 `record_quality.status=verified_max`，`observed_codec=hevc`、`observed 2560×1440`、`observed_fps` 15.67 / 14.93 / 8.65、`observed_video_kbps` 496 / 590 / 483（同一秒级滑动窗口）。这是从真实入站帧参数集与帧计数观察到的，不再依赖“上次闭合分段”或计划值。部署前（v0.36.47）另两路空闲镜头显示 `starting`（尚无录像媒体）——本轮修复（KJ-R39-001）。`saved_*` 字段为 null，因为部署后 44s 内本会话尚无闭合分段；设置页与相机页如实显示“尚无本次会话实际录像”，不伪造。

**3) 紧邻目标前录是否补齐？**
代码层面已修（KJ-R38-006）：AI 目标段正常收尾（`idle` / `rotate` / `cap`）时保留已校验的尾部 GOP 环（整 GOP 淘汰、受 `PrerollMax` 约束），下一目标可取得跨段前录；`gap` / 模式切换 / 策略变化 / reset 仍清空。**验证等级**：单元测试（`TestAITargetsAdjacentTargetGetsPreRollFromClosedTail` 等）与真实 ffmpeg 合成媒体测试（`TestRealMediaAITargetsAdjacentTargets`：相邻目标 0.5s 后出现，第二段起点 ≤ 第一目标前 5s 锚点）通过；**生产上相邻目标正例 NOT_RUN**（观察窗口内只有单次自然触发/历史事件，未出现相邻两次目标）。不把 LAB 结果说成生产实测。

**4) 事件依据是什么？**
事件详情新增“本次录像范围”（`KJ-R38-006` / §3.3）。新事件落库时写入最小元数据：`first_seen_ms`（首次命中回推）、`confirm_ms`（确认时刻）、`last_confirm_ms`（最后确认）、`policy_pre_ms`（当时生效前录）、`policy_post_ms`（当时生效收尾）、`policy_mode`、`policy_rev`（策略修订）；`extendOpen` 同步刷新 `last_confirm_ms`。`/api/events/{id}` 返回 `coverage`：`required_from_ms`、`required_to_ms`（要求窗口）、`covered_ms` / `required_ms`、`missing` 缺口区间、`segments` 数、`status`（full/partial/pending/none/unknown）、`historical` 与 `reason`。历史事件（无锚点/策略）保留 `raw_status`/`clip_state` 并显示“历史策略窗口未知”，不以今天的设置推断。接口查询失败标 `unknown`，不伪装 0/完整；`raw_status` 只在要求的窗口被真实可读分段覆盖时才是 `full`。前端事件卡片/详情显示原始录像与切片各自的真实状态，事件→回放→返回流程保持 R32/33 行为。

**5) 当前真实生产改动与 320px 实际可用性？**
- 生产改动：v0.36.47 → v0.36.48 → v0.36.49，两次升级都以 `deploy_guard.py pre/post` 校验（0 FAIL）；`pre` 留了备份与基线，`post` 校验版本、镜像内二进制哈希、业务计数（5 相机 / 3 人物 / 22 人脸 / 3 标签）、DB 完整性、无新 ERROR。v0.36.49 是唯一一处 CSS 修正（`.chips select{min-width:0;max-width:100%}`）。
- 320px：BEFORE（v0.36.47）`face-picker-m320` 文档横向溢出 39px，来源是设置→人脸页“试一张照片”的镜头下拉 `#ftLens`（长选项把 select 撑到 330px），不是弹窗卡片本身；v0.36.48 已把弹窗卡片在 ≤420px 收缩为 `padding:6px`、卡片 308px、底部按钮完整可见（实测 `modalCard x=6 w=308 right=314 bottom=625`，候选两列 137px×137px）。v0.36.49 修正 `#ftLens` 后，320px 设置→人脸页与弹窗均无横向溢出（`check_320.py`：doc=320、`#ftLens w=126 right=155`；生产 AFTER 67 张截图全部 `overflow_px=0`）。候选选择/录入按钮可达，取消/ESC 关闭，键盘焦点归还。

## 二、用户成果表

| 用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| AI 目标模式空闲时，设置/相机页看着像在“等媒体/正在写入 0 B”，不知道原生源是否最高 | v0.36.47：空闲镜头 quality=starting、`storage.lenses[].open` 为对象（0 字节 0 帧） | 相机页/设置存储卡分开展示「当前原生源 HEVC 2560×1440」「最近实际录像」或「尚无本次会话实际录像」；空闲显示「正常待命，暂无写入」；`open` 严格为空；AI 镜头计数区分“已开启/已配置未开启” | v0.36.48 / v0.36.49 已部署，healthy | 生产探针 3 路 `verified_max` observed hevc 2560×1440（fps 15.67/14.93/8.65，496/590/483 kbps），`open=null`；AFTER 截图 settings-storage / cameras | 无录像/未检测镜头的 `detect_off` 属既定配置，不显示最高档 |
| 上一目标段刚关闭后的紧邻目标，前录不足 5s（R38 实测 996ms） | v0.36.47：`closeLocked` 清空预缓冲 | 段正常收尾保留尾部 GOP 环，相邻目标可得到跨段真实前录；`gap`/模式/策略/reset 仍清空 | v0.36.48 部署 | 单测 + 真实 ffmpeg 合成媒体 `TestRealMediaAITargetsAdjacentTargets` PASS（4/4 real-media tests）；**生产相邻正例 NOT_RUN** | 旧 `gap` 或人工/网断开造成的真实空档不补；生产自然相邻触发未观察到 |
| 事件卡片/详情只知“有切片/仅快照”，无法判断前录收尾是否覆盖 | v0.36.47：`raw_status` 只按事件 Start..End 交集算 full | 详情「本次录像范围」：要求窗口、实际覆盖、缺失区间、段数、状态；历史事件标“历史策略窗口未知”；保留回放跳转 | v0.36.48 / v0.36.49 部署 | 事件详情 LAB harness 32/32 通过；生产历史宠物事件 17653 显示 `unknown` + `历史策略窗口未知` | 历史事件无锚点/策略元数据，无法回溯补齐；已过保留期不可恢复 |
| `deploy_guard post` 在 ai_targets 空闲时误报 4 条 FAIL | v0.36.47 脚本仅看最后段 < 15 分钟 | 模式感知：PASS_IDLE / PASS（真实写入）/ FAIL（应写未写、停滞、disk/告警）/ FALLBACK / NOT_APPLICABLE / UNKNOWN（API 不可达）；`Guard.sh` 缺 RC 行不再默认 0 | v0.36.48 部署 | 20 个 `unittest` 通过；两次生产 `post` 均 0 FAIL、3 路 PASS_IDLE（预缓冲 10.4/12.8/12.7s、14.7/13.8/12.8s） | 脚本无法读取 API 时标 UNKNOWN，不猜 PASS |
| 320px 手机设置→人脸页横向溢出 39px（R38 登记 KJ-R38-004） | v0.36.47：`#ftLens` select 330px 宽 | 弹窗 ≤420px 收敛；`.chips select` 限制 `min-width:0;max-width:100%` | v0.36.49 部署 | 本地 `check_320.py` 与生产 AFTER `face-picker-m320 overflow_px=0`；全部 67 张 AFTER 截图 overflow=0 | 未做 200% 缩放/axe 全量可达性审计 |
| 人脸录入修复后的健壮性追问（R38 遗留） | v0.36.47：112×112 都可直接嵌入；候选缩略图/向量分别更新；候选→人脸三步非事务 | 只有带 `-a` 来源标记的对齐候选直接嵌入；`EmbedAligned` 严格长度；`EnrollCandidateFace` 事务 + 哈希/归属幂等校验；`BumpFaceCandidate` 原子更新；只读一致性报告 `GET /api/faces/consistency` 与设置页提示 | v0.36.48 部署 | Go 单测通过；生产只读报告：checked 22 / consistent 12 / suspect 1 / unsupported 9 / unknown_model 14 / needs_review 10（threshold 0.5） | 历史 14 条旧模型/未知来源人脸与 1 条疑似不一致**只报告、未自动修改**，需所有者确认后另做修复 |

**一句话结论**：本轮把 AI 目标录像的“待命状态、原生画质、相邻前录、事件覆盖依据、部署验收”从各自为政变成同一套可核验的事实，并在生产上验证了空闲健康与最高原生源；相邻目标前录在生产自然场景上的正例尚未出现（LAB 已验证）。

## 三、R38 证据与数字修正

- `ai-target-recording-round-38.json` 的“9 段窗口”实际包含 3 个切换前起始的旧连续段（16605–16607），真正由目标触发的新段是 **6 个（16608–16613）**；对应 **8 个 AI 目标事件**（6 人 + 2 宠物；其中部署前 7 个、部署后 17607 1 个）。“7 个目标段”的旧表述不准确。
- 6 个新目标段合计 **11,718,163 B**；数据库起止合计 **132,226 ms**；ffprobe 媒体时长合计 **134.823584 s**（约 695 kbps 容器码率）；差异约 2.6 s 是墙钟/索引与媒体时间戳口径不同，不是丢帧。
- 16613：1,762,969 B、20.408521 s、约 691 kbps；其中视频载荷 1,639,187 B / 20.087 s = 约 652.4 kbps、约 20.06 fps。
- 段时间戳：16611 结束 1797509421600、16612 开始 1797509422648 → 空档 **1048 ms**；事件 17567 相对段 16612 的“前录”只有 **996 ms**。因此 R38 报告中“前录 + 收尾完整”的表述过宽，已在本轮按“要求窗口 vs 实际可读覆盖”重做事件覆盖模型（KJ-R38-006 重新打开并本轮的尾部 GOP 环修复）。
- 切换后 56 个 motion 事件没有独立新段（保持 R38 结论）。
- 三次生产的正确标注：12:00:07Z 为 v0.36.46（**不是** v0.36.47）；13:18:44Z 与 13:32:16Z 为 v0.36.47（7 个 AI 事件、5 个新段；13:32 新增 17607 对应 5 个中的 16613，合计仍 5 个新段）。R38 JSON 中把 13:18:44Z 写成 v0.36.47 的 `probe-pre-deploy` 命名有误导，本轮更正。
- R38 `record_quality` 全为 `starting`（除 4f83 一路有上次闭合段）与 `prod_verified` 缺 `record_quality` 记录，已在本轮记录并修复。
- R38 `round-38.patch` 与 `since-v0.36.46.patch` 字节相同：因为 c08957c→3b466d1 非审计改动与 3c36ea0→3b466d1 恰好相同（中间只有 R37 文档提交）。本轮复审包给出三段可区分 diff（round-39 / since-v0.36.47 / v0.36.48→v0.36.49），其 stat 互不相同。
- R38 验证：“预缓冲”截图与“录像：等待媒体”矛盾（KJ-R39-001/002 修复）；`deploy_guard post` 4 FAIL（KJ-R39-003 修复）；320px 溢出（KJ-R39-004 修复）。

## 四、开发与发布

| 项 | 内容 |
|---|---|
| 代码提交 | `de342df`（v0.36.48，30 文件，核心 +567/−75 于 15 个文件 + 新测试/脚本）、`3c19d60`（v0.36.49，4 文件，+21/−1） |
| 门禁 | Docker `golang:1.26-bookworm`：`go build`、`go vet`、`go test -p 2 -count=1 ./...`、`-race`（store 120.8s、runtime 27.7s、httpapi 67.6s、face 1.1s、hub 10.9s）全部通过；`check_js_syntax` 23/0、`check_js_imports` 22/86/0、`check_encoding` 876/0、`check_secrets --staged` 30 项 0 发现 |
| 真实媒体 | `internal/recorder/real_media_test.go` 用 ffmpeg 5.1.9 生成 H264/HEVC 合成源：空闲不落盘（0.84s）、相邻目标真实前录（3.08s）、10Mbps 高码率环上限（1.31s；frames 300/输入 19,290,256 B/环 14,072,156 B/gops 11/上限 16,777,216 B/`buf_ms` 10,950/源 10,363 kbps）、HEVC 观测（2.09s）全部 PASS |
| UI harness | 本地 mock（非生产数据）32/32：存储卡、相机页 `?lens=` 定位、事件“本次录像范围”、320/390 人脸弹窗生命周期/失败提示/双提交/ESC/旧响应、一致性提示 |
| 部署守卫测试 | `scripts/test_deploy_guard.py` 20 个用例通过（continuous 停录 FAIL、ai_targets 空闲 PASS_IDLE、目标应写未写 FAIL、fallback、motion、策略/告警） |
| 发布 | 每次 5 资产（镜像 tar 216,854,016 B、`kanjiad-linux-amd64` 21,356,368 B、manifest、两个 `.sha256`）；v0.36.48 tar sha256 `3a5a61c6…`、二进制 `ba49c973…`、镜像内二进制 `ef8f73df…`；v0.36.49 tar `7b6fd7f2…`、二进制 `a0da0f0a…`、镜像内 `97468ba9…`；本地 tar sha 与 manifest 一致 |
| 生产部署 | v0.36.48：17:02:27Z 启动（image `4b5d7193dea2`）；v0.36.49：17:25:26Z 启动（image `0a079602e7da`）；两次 `guard pre/post` 0 FAIL、healthy、restarts=0、计数保持（5 相机 / 3 人物 / 22 人脸 / 3 标签） |

### 关键实现

1. **原生源观测**（`internal/recorder/recorder.go`）：`observeSource(f)` 从入站帧更新 `src_codec/src_width/src_height/src_fps/src_video_kbps/src_last_ms/src_key_ms`（5 秒滑动窗口，不依赖分段文件）；`Stats()` 暴露 `src_*`。`record_quality.go` 分离“当前原生源（observed）”与“最近实际保存（saved）”，无分段时不再谎称 has-media。`SetLensRecording` 调 `refreshLensQualityPlan`：开关变化会重算取流计划（需要时走现有重启路径），不再让预览低流设备继续用低档录像。
2. **存储统计**（`internal/httpapi/storage.go`）：`row.Open` 只在 `st.Open` 为真时给出（KJ-R39-002 根因：有录像器即给指针）；settings.js 区分待命/写入/未开启/统计失败，并把“已保留时长/无保存”与索引覆盖口径写清楚；AI 镜头数区分已开启与已配置未开启；“到相机页”链接带 `?lens=` 定位并展开。
3. **相邻目标前录**（`recorder.go`）：AI 目标段打开期间也持续喂环形缓存（`Write` 中段打开时 `buffer(f)`）；`writeAudio` 在 ai_targets 下继续保留音频小环；`closeLocked` 仅对 `idle/rotate/cap` 保留尾部 GOP 环，`gap/mode/policy/reset` 清空；`takeForTarget` 以 `targetFirstUS` 锚定整 GOP 起点。`preroll` 仍受 `PrerollMax` 与整 GOP 淘汰约束。
4. **事件覆盖**（`store/events.go`、`runtime/ai.go`、`httpapi/event_coverage.go`）：新增 7 个可加列（schema.sql + 增量 ALTER），`ExtendEventConfirm` 同时刷新 `end_ms/last_confirm_ms`；覆盖模型以“首见锚点 − 前录”到“最后确认 + 收尾”为要求窗口，读取真实可读分段区间并集，给出缺口；历史事件标 unknown/historical。
5. **模式感知守卫**（`scripts/deploy_guard.py`）：`recording_verdicts()` 纯函数 + 运行期 API（token 经 SFTP 0600 配置文件传入 curl，不进 argv，用完删除）；`Guard.sh` 缺 RC 视为失败；保持 DB/二进制/版本/磁盘/回滚门禁不放松。
6. **人脸健壮性**（`internal/face/engine.go`、`runtime/face.go`、`face_calib.go`、`face_rebuild.go`、`store/face_candidates.go`）：只有保存时用 `face.Align` 成功（文件名 `-a`）的候选才直接对齐嵌入，裁剪图（`-c`）或未知来源仍走检测；`EmbedAligned` 仅接受 112×112×3；`EnrollCandidateFace` 在单事务中校验 `vec_hash`/归属/人名并写 faces + 事件标签，重复提交幂等，冲突返回明确错误；`BumpFaceCandidate` 同时更新 thumb/vec/vec_hash；`FaceConsistency` 只读检查并返回匿名计数（threshold 0.5）。
7. **前端状态与 320px**（`settings.js`、`cameras.js`、`events.js`、`ui.js`、`app.css`）：存储卡与相机页显示当前原生源/最近实际录像/待命状态；事件详情“本次录像范围”；modal 统一关闭清理（keydown 监听、焦点、OnClose）与 `AbortController`/代际号/URL 释放/双击保护；320px 弹窗内边距/宽度收敛 + `.chips select` 宽度约束。

## 五、验证证据

### 5.1 单元/门禁（全部 PASS）

- 新增/修改测试：`internal/recorder/tail_ring_test.go`（相邻目标尾部前录、gap 清空、空闲源观测、reset 清理）、`real_media_test.go`（4 个 ffmpeg 测试）、`record_quality_test.go`（空闲 starting、观测后 verified_max、saved 字段、not_max、rtsp、未知基线）、`httpapi/event_coverage_test.go`（要求窗口两处缺口、全量覆盖、历史 unknown）、`httpapi/face_consistency_test.go`（匿名计数键、无人物/向量泄露）、`store/face_candidates_test.go`（原子升级 + 事务/幂等/冲突）、`scripts/test_deploy_guard.py`（20 用例）。
- 全量 `go test -p 2 -count=1 ./...` 与 race 全部通过（日志 `runs/r39/gate.log`，`GATE_DONE`）；gofmt 仅既有历史文件未格式化（本轮新文件干净）。

### 5.2 真实模型/真实媒体（LAB）

- 合成 H264/HEVC（无真实家庭画面）4 项测试通过（见第四节），日志 `runs/r39/real_media.log`；高码率环明细：输入 19,290,256 B → 缓存环 14,072,156 B（≤ 2×16 MiB 上限），11 个 GOP。
- UI harness（本地 mock）32/32；截图保存于 UI ZIP 的 `laboratory/`，与生产截图分开标注。

### 5.3 生产验收（只读，未改所有者模式）

- 部署前（v0.36.47，14:49:43Z）：6 镜头 ai_targets；两路空闲镜头 `record_quality.status=starting`、`storage.lenses[].open` 为 0 字节对象（KJ-R39-001/002 现场证据）；4f83 路 `verified_max hevc 2560×1440 20.06fps 652kbps`；告警 0。
- 部署后（v0.36.49，17:26:11Z）：见第一节；`recorders` 3 路 `open=false`、`buf_ms` 12,868 / 14,693 / 13,793、`src_codec=hevc 2560×1440`；`storage.lenses[].open` 全为 `null`；`storage.bytes=61,330,941,954`、`bytes_24h=5,893,532,536`（675 段）、`bytes_24h_estimate=5,880,210,839`、磁盘剩余 898,655,354,880 B；`alerts.open=0`。
- 两次 `guard post`：0 FAIL；3 路 PASS_IDLE（预缓冲 10.4/12.8/12.7s 与 14.7/13.8/12.8s）；版本/镜像内二进制/业务计数（5 相机、3 人物、22 人脸、3 标签、8924 段）保持；DB 完整性 ok；无新 ERROR；容器 healthy restarts=0。
- 人脸一致性只读报告：`checked 22 / consistent 12 / suspect 1 / missing 0 / unsupported 9 / unknown_model 14 / other_model 0 / needs_review 10 / threshold 0.5`；未改写任何历史数据。
- 日志：部署以来仅 3 条 `decode: dropped concealment frames` WARN（每条 count=1）；无 ERROR/panic。
- **生产相邻目标正例 NOT_RUN**（观察窗口内无相邻两次自然目标）；生产上自然触发的目标录制由 R38 已核验（8 事件 6 新段 + 17607），本轮不自称新增生产正例。

### 5.4 截图（生产）

- BEFORE：v0.36.47，67 张（桌面 31 / 平板 9 / 390 14 / 320 13）+ 3 视口流程；唯一溢出 `face-picker-m320=39px`（KJ-R39-004）。
- AFTER：v0.36.49，67 张 + 3 流程；**全部 67 张 `overflow_px=0`**（`face-picker-m320=0`）。
- 截图包：`KANJIA-UI-ROUND-39-v0.36.49.zip`（145 条目：生产 134 张 + LAB 5 张 + results.json + 2 个 flow JSON + README + index + SHA256SUMS；CRC/哈希校验通过，文本泄漏扫描无真实镜头 ID/IP/宿主路径；未入库）。
- 320px 实测（`runs/r39/check_320.py`）：face 页面 `doc=320`、`#ftLens` 宽 126 右边界 155；弹窗 `card x=6 w=308 right=314 bottom=625`、两列 137px、`padding=6px`；ESC 关闭后 `modalGone=true`、`doc=320`。

## 六、生产巡检与遗留

- 部署前/后只读巡检未见 ERROR/panic、无告警、无写盘错误、无资源异常；数据目录、备份、镜像标签、Compose `.env` 未发生非预期变化。
- 生产运行镜像 v0.36.49 + 回滚镜像 v0.36.48 保留；已删除 `/tmp/kanjia-image-v0.36.48.tar`、`/tmp/kanjia-image-v0.36.49.tar`（433,708,032 B）与旧镜像 `kanjia:v0.36.46`、`kanjia:v0.36.47`（未 prune，未动无关资源）。
- `KJ-UI-R33-006`（概览提示重复合并）仍未在概览页改（本轮未触碰概览）；`KJ-R39-005`（R38 复审包两 diff 相同的证据质量项）已在本轮复审包以三段 diff 修复。
- 历史 14 条旧模型/未知来源人脸与 1 条候选向量/缩略图疑似不一致：仅只读报告，未自动修改；按所有者明确授权才另行修复。
- 生产自然相邻目标前录、车辆类生产自然触发仍为 NOT_RUN；真实媒体 LAB 验证不替代生产正例。

## 七、清理与交付

**本地**：`runs/` 489,985,962 → 960,839 B（删除 489,025,123 B：`runs/r38` 412,350、`runs/r39/{release48,release49}` 各 238,211,173、`review` 29,645、`shots-before` 6,170,699、`shots-after` 5,951,280、`__pycache__` 38,803）；`git rm -r docs/audits/round-38`（5 个跟踪文件，历史保留）并删除其被忽略的 ZIP（13,444,713 B）；`docs/audits/` 现只剩 `round-39/`、`README.md`、`MEDIA-PIPELINE-BASELINE.md`。

**生产**：删除两个 `/tmp` 镜像 tar（433,708,032 B）与旧镜像 v0.36.46、v0.36.47；保留运行中 v0.36.49 与回滚 v0.36.48；`/vol5` 剩余 898,889,015,296 B（10%）；备份目录未删改；未做 prune，未动真实数据与无关容器。

**云端**：删除 6 个 R38 artifacts（`17124038923`、`17122439206`、`17120980040`、`17119826627`、`17119732421`、`17119018946`，runs 50069012217 / 50060265902 / 50060258717，共 664,038,318 B）；剩余 16 个（1,774,192,398 B）= Round 39 的 8 个（runs 50107000876 / 50107009480 / 50112195371 / 50112204834）+ 8 个受保护历史 artifacts（runs 49805194114 / 49805185360 / 49791043312 / 49791035629）；Release 资产未动。

**交付物（`docs/audits/round-39/`，7 个文件）**：
- `ROUND-39-REPORT.md`（本文件）
- `AUDIT-ROUND-39.md`
- `UI-UX-ROUND-39.md`
- `GITHUB-REVIEW-ROUND-39.md`
- `recording-reliability-round-39.json`（含 `cleanup_manifest`）
- `KANJIA-UI-ROUND-39-v0.36.49.zip`（未入库）
- `CODE-REVIEW-PACK-ROUND-39.zip`（未入库）
