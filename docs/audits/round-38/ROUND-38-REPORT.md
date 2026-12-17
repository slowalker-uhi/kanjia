# Round 38 报告：人脸录入修复与生产 AI 目标录像核验

- 版本：**v0.36.47**，commit `3b466d15b16df612f68552d999650a6fb9acfd24`，tag `v0.36.47`
- CI：`50060258717` 成功（13:08:43Z–13:12:47Z）；Release：`50060265902` 成功，2026-12-17T13:11:04Z 发布（5 个资产）
- 生产镜像：`sha256:0fb9bf23867864f7536a3e3e3f39cf4703699703ef665eb7098532c351564741`，healthy，restarts=0，启动于 2026-12-17T13:16:56Z
- 回滚：`v0.36.46`（`sha256:9c44c12ee11c39cb4aefd263811deaf6a6751d0ea9f216ce8ef35ae1e9f46587`）保留在生产主机
- 部署前备份：`kanjia-20261217-211546.db`（digest `761e3e5955e12a54`，SQLite 完整性 ok）
- 数据目录：`/vol5/1000/kanjia/data`（真实录像、事件、人物库、配置未改动）
- 本轮两件事都来自用户 2026-12-17 19:49（UTC+8）的现场反馈：人脸录入出现 `enroll_failed`；用户已把默认录像模式改为 AI 目标录像，要求检查是否运行正确。

## 一、先回答两个问题

### 1. 人脸录入为什么部分失败、为什么显示 `enroll_failed`

**根因（ROOT_CAUSE_CONFIRMED，有生产数据 + 真实模型复现）：**

1. **候选图是 112×112 对齐裁剪图**：`saveFaceThumbGen`（`internal/runtime/face.go:894`）用 `face.Align` 把人脸对齐到 112×112 后存为候选缩略图。生产近期 16 个候选（id 205–220）全部是 112×112 JPEG。
2. **录入时又拿 SCRFD 去检测这张紧裁剪图**：`EnrollFromCandidate`（`internal/runtime/face_calib.go`）为避免“旧向量被套上当前模型指纹”，每次都调用 `detectInCropCanvas` 重新检测并重算特征。SCRFD 把整图缩放进 640×640 检测框，112×112 的紧裁剪人脸放大 5.7 倍后常常检不出。生产只读诊断（`runs/r38/face_diag.log`，真实模型 + 生产候选图）：
   - 16/16 候选直接 `DetectAndEmbed` → 0 张脸；
   - pad 0.35 后检出 9/16（205,206,207,208,209,211,213,214,216）；
   - 剩下 7/16（210,212,215,217,218,219,220）仍为 0 张脸。
   - 而用户成功录入的 3 次（候选 211/213/216）恰好都在“能检出”的 9 个里；5 次失败请求的 400 响应体 84 字节，正是 `{"error":"enroll_failed","message":"这张图里再没找到人脸，换一张吧"}` + 换行。
3. **前端把机器码当成人话显示**：`internal/web/dist/assets/js/api.js:107` 原为 `data.error || data.message`。人脸接口返回的是 `{"error":"enroll_failed","message":"<人话>"}`，于是 toast 显示 `enroll_failed`，用户看不到真实原因。
4. **附带发现的数据一致性缺陷**：`BumpFaceCandidate` 在更高质量缩略图替换旧图时只更新 `thumb_path`，不更新 `vec/vec_hash`，导致部分候选的向量与缩略图不是同一张脸（生产诊断里 6 个候选的 cosine 只有 0.06–0.41）。

**修复（v0.36.47）：**

- `internal/face/engine.go`：新增 `Engine.EmbedAligned(aligned []byte)`，直接把 112×112 对齐图送入 ArcFace 识别器（`recognizer.Embed` 本来就要求 112×112×3 RGB）。
- `internal/runtime/face_calib.go`：新增 `enrollVectorFromCrop`：先按原逻辑 `detectInCropCanvas`；检不到且图恰为 112×112 时回退 `EmbedAligned`；否则保留原错误文案。`EnrollFromCandidate` 与 `RebuildFaces`（`internal/runtime/face_rebuild.go`）统一走这个函数。
- `internal/store/face_candidates.go` + `internal/runtime/face_store.go`：`BumpFaceCandidate` 增加 `vec/vec_hash` 的 CASE 更新；`storeCandidateID` 在高质量缩略图替换时一并更新向量。
- `internal/web/dist/assets/js/api.js`：优先显示 `data.message`，其次 `data.error`，兼容 `writeErr`（无 `message` 字段）的响应形状。
- `cmd/facediag/main.go`：诊断工具新增 `-aligned`、`-crop-detect`、`-vec`、`-min-score`，用于本轮复现与回归。

### 2. 默认录像模式改为 AI 目标录像后，运行是否正确

**结论：运行正确，生产已验证（PROD_VERIFIED）。**

- 用户通过设置页把全局 `record_mode` 从 `continuous` 改为 `ai_targets`（audit id 2819，2026-12-17T11:48:47Z，约 11:48:52Z 生效）。6 个逻辑镜头全部 configured/effective/applied = `ai_targets`，策略来源 global revision 1，解析为 `{person,vehicle,pet} / 前录 5s / 收尾 10s / 回退开`。
- 3 个录像镜头 `ai_healthy=true, motion_ready=true`；3 个未录像/未检测镜头 `detect_off`（预期）。空闲时录像器 `open=false, armed=false, frames=0`，预缓冲 `buf_ms` 10.4–12.4s——**没有目标就不写文件**，符合设计。
- 切换后到探针时刻共产生 **8 个 AI 事件（6 人 + 2 宠物，均在 prod-camera-1/lens-1）**，全部 `raw_status=full, clip_state=ready`；生成 **7 个目标录像段**（16608–16612 为部署前，16613 为部署后新触发），全部 HEVC 2560×1440 + Opus 48 kHz 单声道。
- 同一窗口里 56 个 motion 事件、其他两个录像镜头 49+ 个 motion 事件都没有产生任何段——**普通画面移动不会触发 AI 目标录像**，这正是该模式要的行为。
- 预录/收尾实测：新起段前录 8.6–9.1s（事件起点 = 首次确认 − 1.5s；5s 前录 + 确认宽限），收尾在最后一次确认后约 10s（段结束 ≈ 事件 EndMS + 2s，EndMS = 最后确认 + 8s）。多目标重叠（17563/17564/17566）合并进同一段 16611（38.1s）。
- `ffprobe` 6 段：时长 20.79 / 21.19 / 21.26 / 38.53 / 12.65 / 20.41 s，大小与数据库一致；`ffmpeg -f null` 解码 rc=0（`-f null` 的非单调 DTS 提示是已知的 muxer 误报，`-c copy` 复核仅 1 条无害提示）。
- 告警 `open=0`，切换后生产日志无 ERROR/panic（仅 5 条 WARN：两次镜头短暂断流、三条解码 concealment 帧）。uptime 918s 时探针仍显示 3 路录像器 armed=false、预缓冲 10.4–12.4s，AI 推理持续进行（14e5 两路分别 188/188、303/303 次推理成功）。

## 二、用户成果表

| 用户问题 | 旧行为与版本 | 新行为与页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 设置页录入人脸部分失败，只提示 `enroll_failed` | v0.36.46：对齐裁剪图重检测失败 → 400；toast 显示机器码 | 112×112 候选直接对齐嵌入；失败时显示人话原因 | v0.36.47 已发布并部署，healthy | 真实模型回归：3 张生产候选（检测均为 0 张脸）录入全部 PASS、512 维；生产接口错误形状检查返回 `{"error":"enroll_failed","message":"这张候选已经过期了"}`；部署后的 `api.js` 已确认 message 优先 | 已有 6 个候选的旧向量与缩略图不一致（历史数据），本轮只保证后续合并同步；生产录入成功路径未用真实人脸重复写入验证（只读原则） |
| 默认录像改为 AI 目标后是否正常 | v0.36.46：切换后无目标不写段，未见触发 | 目标确认 → 预缓冲 + 录制 + 收尾；相机页/设置页实时状态 | v0.36.47 部署后新触发 1 次（宠物 17607 → 段 16613，20.09s） | 8 个 AI 事件 → 7 段；ffprobe 6 段全部 HEVC 2560×1440 + Opus；预录 8.6–9.1s、收尾 ≈10s；motion 不触发；告警 0 | 观察窗口内无车辆目标（vehicle 生产未触发，仅前轮 LAB 验证）；预录在上一段刚关闭后会重新积累，紧邻的第二个目标前录可能不足 5s（实测 996ms）；`deploy_guard post` 不识别 ai_targets 空闲态，产生 4 条误报 FAIL（KJ-R38-005） |

**一句话结论**：人脸录入失败的原因是“对齐裁剪图被 SCRFD 二次检测检不出”，现已改为直接对齐嵌入并修复错误文案与候选向量/缩略图同步；用户改为默认 AI 目标录像后，生产已用真实人/宠物触发验证：有目标才录、预录+收尾完整、可解码、无告警、普通移动不误录。

## 三、开发与发布

| 项 | 内容 |
|---|---|
| 变更 | 15 个文件，+388 / −52（代码 12 + 文档 3） |
| 提交 | `3b466d1` `fix(face): enroll aligned candidate crops directly, human error messages, keep candidate vector with thumbnail (Round 38)` |
| CI | `50060258717` 成功（build/vet/全部 go test/race/JS 语法/JS 导入/编码/凭据） |
| Release | `50060265902` 成功；5 资产：镜像 tar 216,837,632 B（sha256 `b9e9c657…`）、`kanjiad-linux-amd64` 21,311,248 B（sha256 `35ee48dc…`）、manifest 620 B、两个 `.sha256` |
| 镜像内二进制 | `86a027741f8d45181b66f6d76a767250a676c9beb9ff285e41e1080f396bc7ce`（与 manifest 一致） |
| 部署 | `deploy_guard pre` 全 PASS；`deploy47` 上传/校验/load/compose up 成功；`post` 4 条 FAIL 均为模式不识别导致的误报（KJ-R38-005），其余 PASS（版本、二进制、业务计数、DB 完整性、无 ERROR） |

### 关键实现

1. **对齐图直接嵌入**：`Engine.EmbedAligned`（`internal/face/engine.go`）校验长度 ≥ 112×112×3 后交给 `recognizer.Embed`，并复用 `face.AlignSize` 常量（`internal/face/geometry.go`）。
2. **录入回退链**：`enrollVectorFromCrop`（`internal/runtime/face_calib.go`）：检测优先 → 112×112 直接嵌入 → 否则原错误。`RebuildFaces` 同步使用。
3. **候选向量与缩略图一致**：`BumpFaceCandidate`（`internal/store/face_candidates.go`）在质量升级替换缩略图时同时更新 `vec/vec_hash`；`storeCandidateID`（`internal/runtime/face_store.go`）传入新向量。
4. **前端错误文案**：`api.js` 的 `msg` 改为 `data.message || data.error`。
5. **诊断工具**：`cmd/facediag` 支持对齐嵌入、裁剪检测各步骤与余弦对比。

## 四、验证证据

### 4.1 单元测试与门禁

- 新增 `internal/face/engine_test.go`：`TestEmbedAlignedRejectsShortCrop`
- 新增 `internal/store/face_candidates_test.go`：`TestBumpFaceCandidateReplacesVectorWithThumb`
- 新增 `internal/runtime/face_store_test.go`：`TestStoreCandidateReplacesCropWithItsVector`
- 新增 `internal/runtime/face_enroll_real_test.go`（`//go:build linux`，由 `KJ_FACE_*` 环境变量门控）
- Docker `golang:1.26-bookworm`：`go build ./... && go vet ./... && go test -p 2 -count=1 ./...` 全部通过（runtime 10.9s、httpapi 20.3s、store 6.9s）
- race：face 1.1s、store 109.6s、runtime 26.9s、httpapi 65.3s、hub 10.9s，无 DATA RACE
- `check_js_syntax.py` 23 文件 0 问题；`check_js_imports.py` 22 文件 86 导出 0 问题；`check_encoding.py` 869 文件 0 问题；`check_secrets.py --staged` 894 项无发现

### 4.2 真实模型回归（LAB，NAS 上运行）

- 模型：`det_10g.onnx`（SCRFD 640, min_score 0.6）+ `w600k_r50.onnx`（ArcFace-R50，512 维，sha256 `4c06341c33c2…`）
- 样本：生产候选 c217 / c215 / c219 的 112×112 裁剪图（三者在本轮诊断中均为 0 张脸）
- 结果：`TestRealAlignedCropEnroll` 三次均 PASS（2.65s / 2.61s / 2.43s），`detect on aligned crop: faces=0`，`enrollVectorFromCrop` 返回 512 维向量，日志 `runs/r38/face_real.log`
- 诊断证据：`runs/r38/face_diag.log`（16 个生产候选的 plain / crop-detect / aligned / cosine 明细）

### 4.3 生产验收

- **部署前（v0.36.46）**：`probe-prod.json`、`probe2-prod.json`、`probe3.log` 记录切换后 AI 目标模式状态：6 镜头 ai_targets、3 录像镜头健康、预缓冲 10.4–12.4s、6 人 + 1 宠物事件、6 个目标段；`probe-pre-deploy.json`（13:18:44Z，v0.36.47）确认同样状态与 8 事件 7 段。
- **部署后（v0.36.47）**：`guard post` 版本/二进制/计数/DB 检查 PASS（4 条录像推进 FAIL 为模式误报，见 KJ-R38-005）；`probe5-prod.json`（13:32:16Z）记录新的宠物事件 17607（1797513811382–1797513820882）与新段 16613（1797513802789–1797513822876，1,762,969 B，20.09s，pre 8593ms，post 1994ms）；`ffprobe` 20.408521s、691,071 bps、解码 rc=0。
- 生产日志：自切换（11:48:50Z）至探针无 ERROR/panic；仅 5 条 WARN（镜头断流 ×2、concealment ×3）和 1 条我们自己的过期候选测试 400。
- 告警 `open=[]`；`record_quality` 3 路录像镜头 `verified_max 2560×1440 HEVC`；在写段/闭合段大小与索引一致。
- 生产接口错误形状：`POST /api/persons/28/faces {"candidate_id":999999999}` → `400 {"error":"enroll_failed","message":"这张候选已经过期了"}`；已部署 `/assets/js/api.js` 含 message 优先逻辑。

### 4.4 截图（生产）

- BEFORE：v0.36.46，67 张（桌面 31 / 平板 9 / 390 14 / 320 13）+ 3 视口流程（事件 17567 → 详情 → 跳转回放 → 返回），2026-12-17T13:06:45Z 起
- AFTER：v0.36.47，67 张 + 3 流程，2026-12-17T13:23:59Z 起
- 全部截图 `overflow_px=0`，唯一例外 `face-picker-m320.png` 39px——BEFORE 与 AFTER 完全相同，属既有问题（KJ-R38-004），本轮不修，已登记。

**状态**：`CODE_FIXED`（KJ-R38-001/002/003）、`LAB_VERIFIED`（单元 + 真实模型 3 样本 PASS）、`RELEASED`（v0.36.47）、`DEPLOYED`、`PROD_VERIFIED`（人脸错误形状 + 部署后 AI 目标新触发）；`OBSERVING`（KJ-R38-004、KJ-R38-005 为 OPEN/DEFERRED）。

**未完成 / 限制**：
- 生产录入成功路径未用真实人脸重复写入（遵守只读原则；真实模型回归在 NAS 临时目录跑的是候选图，不写生产库）。
- 6 个历史候选的向量/缩略图不一致未回填（本轮只修复后续合并路径）。
- 生产观察窗口内无车辆目标；vehicle 类生产触发本轮 `NOT_RUN`（此前 LAB 已验证）。
- 预录在上一段关闭后重新积累，紧邻目标的前录可能不足 5s（实测 996ms），属预期缓存边界。
- `deploy_guard post` 不识别 ai_targets 空闲态（KJ-R38-005），本轮未修改脚本。

## 五、生产巡检发现与处置

- **KJ-R38-001（P1，FIXED/DEPLOYED/PROD_VERIFIED）**：对齐裁剪图二次检测失败导致录入失败（见第一节）。
- **KJ-R38-002（P2，FIXED/DEPLOYED/PROD_VERIFIED）**：前端优先显示机器码 `enroll_failed`。
- **KJ-R38-003（P2，FIXED/LAB_VERIFIED/DEPLOYED）**：候选缩略图升级时未同步向量。
- **KJ-R38-004（P3，OPEN/DEFERRED）**：320px 下“录入人脸”弹窗横向溢出 39px（既有问题，BEFORE/AFTER 一致）。
- **KJ-R38-005（P3，OPEN/DEFERRED）**：`deploy_guard.py post` 的录像推进检查不区分录像模式，在 ai_targets 空闲时误报 4 条 FAIL。
- **KJ-R38-006（P3，OBSERVING）**：预录在段关闭后清空重建，紧邻前一段的短目标前录不足 5s（实测 996ms），页面状态已如实显示可用预缓冲。
- 生产未发现其他 ERROR/panic；3 个未录像镜头 `detect_off` 属用户配置；12 个 DB 备份未动；生产只保留 v0.36.47（运行）与 v0.36.46（回滚）。

## 六、清理与交付

**本地**：删除 `runs/r37`（424,511 B / 50 文件）、`runs/r38/{release47,shots-before,shots-after,facediag,review,face_real.test}`（273,219,524 B）；`git rm -r docs/audits/round-37`（5 个跟踪文件，git 历史保留）+ 删除 3 个被忽略 ZIP（23,694,058 B）。`runs` 总大小 274,052,161 → 408,126 B（本轮删除 273,644,035 B）；`docs/audits/round-37` 已从工作区移除，`docs/audits/` 下只剩 `round-38/`、`README.md`、`MEDIA-PIPELINE-BASELINE.md`。

**生产**：删除 `/tmp/kanjia-image-v0.36.47.tar`（216,837,632 B）与旧镜像 `kanjia:v0.36.45`（`688fb93206cc…`）；保留运行镜像 v0.36.47（`0fb9bf238678…`）与回滚镜像 v0.36.46（`9c44c12ee11c…`）；`/vol5` 剩余 894,295,248,896 B（使用 11%）；未动任何真实数据、无关容器/镜像，未做 prune。

**云端**：删除 6 个 Round 37 非保护 artifacts（runs 50012620425 / 50012613415 / 50026009084，共 664,038,515 B）；剩余 12 个（1,330,405,490 B）= Round 38 两个 run 的 4 个 + 8 个受保护历史 artifacts（runs 49791035629 / 49791043312 / 49805194114 / 49805185360）；Release 资产未动。

**交付物（docs/audits/round-38/，7 个文件）**：
- `ROUND-38-REPORT.md`（本文件）
- `AUDIT-ROUND-38.md`
- `UI-UX-ROUND-38.md`
- `GITHUB-REVIEW-ROUND-38.md`
- `face-enrollment-round-38.json`（含 cleanup_manifest）
- `KANJIA-UI-ROUND-38-v0.36.47.zip`（134 张生产截图：BEFORE 67 + AFTER 67；2 个 flow JSON；无 LAB）
- `CODE-REVIEW-PACK-ROUND-38.zip`（44 条目：meta / diffs / source / snapshot）
