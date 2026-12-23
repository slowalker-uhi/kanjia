# ROUND 61 报告 — 自动运动主体封面、可信选帧与原始录像安全

**日期**：2026-12-23（UTC+8）
**产品版本**：v0.36.82（68e3cd1）→ v0.36.83（3069e81）→ **v0.36.84（bb98846）**
**生产镜像**：sha256:178bf8d10a96e4b7ac824d3427ad398a548cf7fdd08b8b28e0817cf131f7b710（启动 2026-12-23T08:22:48Z，restarts 0，healthy）
**回滚**：v0.36.83 镜像 b26deae73383…（sha256:b26deae73383911ed4628b164c2322c24ccf8592f58f82726cbc1a40e74b2594）
**报告生成**：2026-12-23T09:25:39Z

## 1. 用户成果表（真实生产页面可见/可操作）

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 新事件默认封面不可信，只有触发帧或普通代表帧（R60 KJ-R60-001） | v0.36.81：新事件封面始终 trigger_frame；候选择优只能手动点 | 新事件创建/延长后 2.5s 由有界自动任务评估同事件候选；只有「局部运动证据（启发式）+ 当前帧 + 分数 > 10」才自动置换，人工选择/撤销永不被覆盖；来源/质量/时间在事件详情可见。入口：事件 → 事件详情「寻找运动画面」/ 封面标签 | v0.36.82 起上线，v0.36.84 修复评分合同一致；生产 v0.36.84 运行中 | 代码 + 单测通过；生产部署后 30 条自然新事件仍全部为 trigger_frame/unverified（无候选达到自动门槛）→ 自动改善 **未获生产自然样本验证** | 自动改善仅在候选证据达标时发生；本轮生产自然事件未出现达标样本，不能声称列表已普遍改善 |
| 手动工作台评分结果不可信：Rust 缺参考帧时用伪造黑帧评分、分歧仍采用（KJ-R61-001） | v0.36.81：Go 造全零 prev 传 Rust，Rust 把伪造前帧当真实变化；shadow=diverged 仍覆盖 Go 结果 | Rust cover-score v2：`prev` 可为空，缺参考帧返回 `no_reference` 且不评分；Go 侧整批完整校验（ID 全集、有限值、范围、OK/present/reason/score/changed/region），只有 `shadow=matched` 才原子采用，否则保留 Go 结果；Go 参考原因码与 Rust 对齐（no_reference/no_change/global_change/localized_current/localized_previous/uncertain）。入口：事件详情 → 寻找运动画面 | v0.36.82/.83/.84 连续修复；生产 v0.36.84 任务 25251：engine=rust、shadow=matched、5 候选、apply/undo 200 | 截图 AFTER events-detail（工作台/候选/来源标签）；probe-after.json | 两帧对比仍是启发式，不等于 AI 目标识别；真实自动链路样本不足 |
| 原始录像可能被手动删除/批量删除/容量回收误删（KJ-R60-004 / KJ-R61-004，P0/P1 门禁） | v0.36.81：单删/bulk 直接 `DeleteSegment` + 删文件，无保护/closed 校验；容量不足只告警，仍继续写 | `DeleteSegmentSafe`：单条 SQL 内检查 closed=1、path 匹配、NOT EXISTS 活跃事件依赖（body / applied policy 窗口 / evidence 窗口）；单删 409 `segment_protected` / `segment_open`，bulk 返回 skipped[]，unlink 失败返回 500 `unlink_failed` 不再谎报成功；独立 `capacityLoop` 每 15s 检查硬安全余量（与 5 分钟回收解耦），未知卷状态保守暂停，恢复带滞回；retention 跳过未闭合段、失败返回 false 且用实际删除路径 | v0.36.82 起上线；v0.36.84 生产运行中 | Go 单测 `TestDeleteSegmentSafeRejectsProtectedAndOpen` 通过；生产 guard 0 failures；生产无删除操作（只读巡检） | 并发事件/归档/写入竞争的确定性 barrier 与 LAB 磁盘注入 **NOT_RUN**；暂停恢复故障态未在 LAB 模拟；生产保护状态仅只读确认 |
| 证据窗口与录制器应用时钟不一致（KJ-R60-005） | v0.36.81：`evidenceWindow` 的 to 用 `nowMS + post`，与录制器 `at + post` 时钟不同 | `evidenceWindow` 改为同一帧时钟 `at - pre` … `at + post`；保留事件级 eligibility 与 evidence scope | v0.36.82 起上线 | Go 测试通过；生产 UI/API 对照 **NOT_RUN** | 需在新自然事件上做 UI/API 一致性对照 |
| 封面来源/时间标签误导（KJ-R61-002） | v0.36.81：raw/archive/clip 来源判断与「相对事件 +7.2s」文字错误 | 事件详情标签改为按 `source_kind`/`root_alias` 判断 原始录像/归档录像/事件短片，偏移写「片段内 +x.xs」，时间推算/未证实明确标注；质量文案改为「局部运动证据（启发式）」「检测记录邻近（画面未验证）」「局部证据偏向当前帧/前一帧」 | v0.36.82 起上线；v0.36.84 生产运行中 | 生产 AFTER 事件详情截图（已脱敏） | 候选采样顺序/解码预算/旧 reselect 与 repair 生命周期仍未修（见登记册） |
| 封面工作台没有真实候选图/放大比较，组卡与详情不可信（KJ-R60-006 / KJ-R58-006） | v0.36.81：候选 API 与工作台已有但 UI 未跑 harness；组卡只显示代表状态 | 本轮无新增 UI 改动（仅标签文案修正）；组卡成员计数来自 R60 | — | **UI harness NOT_RUN（连续第 4 轮）**；integration 的 page_smoke/wall_accept/layout_sweep 通过 | 事件页真实浏览器 E2E 未恢复；组卡/候选交互截图未覆盖 |

## 2. 生产部署与验收

- **部署**：release v0.36.84（commit bb98846）→ 镜像 sha256:178bf8d10a96e4b7ac824d3427ad398a548cf7fdd08b8b28e0817cf131f7b710，启动 2026-12-23T08:22:48Z，restarts 0，healthy；回滚 v0.36.83 保留。
- **部署前 guard**：0 failures；备份 `kanjia-20261223-162152.db`；deploy-baseline：5 相机 / 6 镜头 / 5212 分段 / 25243 事件 / 3 人物 / 32 人脸 / 3 标签。
- **部署后 guard**：0 failures —— 版本 v0.36.84、镜像内 binary sha256 3d66c11c… 与发布 manifest 一致；历史覆盖 parity PASS 15 窗口（matched_impl_batches=17）；recent NO_SAMPLE；clip 队列 pending 0、total 24057、hard 0、recoverable 416 WARN、文件 24057/24057 可读（unverified 518）；pipeline 6 镜头 255712 帧；无新 ERROR。
- **生产 UI（真实浏览器，脱敏）**：BEFORE 33 张（v0.36.81 265e8cf，07:08Z）/ AFTER 33 张（v0.36.84 bb98846，08:25Z），1440×900 / 1024×768 / 390×844 / 320×720，overflow 0；覆盖 overview/live/playback/sync/cameras/events/settings 等。
- **生产功能探测**：
  - `probe-after.json`：事件 25251（motion），POST 候选任务 202 → job ready → engine=rust、shadow=matched、5 候选（0: localized_current score 10.729 present=current；1: localized_current 10.451；2: uncertain 0.747；3: localized_previous 0；4: uncertain 1.033），apply index 0 200（thumb_changed true，thumb_source=raw_anchor，offset 5783ms），undo 200 路径恢复（updated_ms 变化 → 严格比较 undo_restored=false）；capacity_paused=false。
  - `probe-auto61.json`：部署后最近 30 条自然新事件（25264–25283 等；含 person/pet/motion）全部 `thumb_source=trigger_frame`、`thumb_quality=unverified`（person/pet 为 target_present），`thumb_updated_ms≈created+2s`，clip ready → **自动封面未替换任何生产自然事件**。
  - 抽查：事件详情 `media_check` 通过（计划 3 点 / 尝试 3 / 解出 3 / 失败 0 / 未知 0 / Rust 影子一致），详见 flow-after.json。
- **覆盖审计（只读，AI_TARGET ended）**：
  - BEFORE（v0.36.81，04:28:14Z）：728 ended（full 605 / partial 123），pre_missing_any 107，raw full 720 / partial 8，anchor estimated 179，evidence index_only 728。
  - AFTER（v0.36.84，08:30:13Z）：744 ended（full 619 / partial 125），pre_missing_any 107（14.38%），pre_missing_ms p95 5000 max 5000，confirm_lag_ms p50 2528 / p95 23330 / max 1205516，gap_ms_max 1124046，raw full 735 / partial 9，pre_states satisfied 637 / missing 107，anchor_qualities estimated 195，evidence index_only 744。
  - 分镜头 AFTER：camera-1/lens-1 497（444/53，pre_missing 39，lag p95 15456）；camera-2/lens-1 138（103/35，pre_missing 32，lag p95 33454）；camera-2/lens-2 109（72/37，pre_missing 36，lag p95 33572）。
  - **KJ-R53-006 保持 OPEN/OBSERVING**：前录缺口仍存在；本轮只读审计，未做逐帧解码证明；不通过改口径消除问题。

## 3. 代码改动（v0.36.81 → v0.36.84，19 文件 +684/−67）

- **自动封面**：`internal/runtime/auto_cover.go`（新增，165 行）：有界队列 16、延迟 2500ms、超时 25s、最低分 10.0；仅对 `ThumbState=ready && ThumbSource=trigger_frame && quality ∉ {target_present,trigger_visible}` 的事件入队；`buildCoverCandidates` 复用工作台候选；仅 `ReasonCode=localized_current && Present=current && Quality=motion_nearby && Score>10` 才发布；`Source=auto_cover`、`Quality=motion_nearby`、`FrameMS` 仅 estimated 时写入；motion.go/ai.go/rules 事件创建后调用 `scheduleAutoCover`。
- **Rust cover-score v2**：`crates/kanjia-media-core/src/cover_score.rs`：`COVER_SCORE_PROTOCOL=2`；`Candidate.prev: Option<Vec<u8>>`；缺参考帧 → `no_reference`、`present=uncertain`、`score=0`、不评分；新增 `missing_reference_is_not_scored` 测试。
- **Go 评分合同**：`internal/runtime/cover_candidates.go`：`Prev *[]byte`（omitempty，长度不符才报错）、批次协议 envelope 1 + `cover_score_protocol 2`、整批校验（ID 全集不重复、长度/有限值/范围、OK/present/reason/score/changed/region 在容差内）、仅 matched 原子采用否则保留 Go 结果；新增 `coverReasonCode` 与 `cover_reason_test.go`；helper 信任路径检查父目录非组/其他可写。
- **原始录像安全**：`internal/store/cameras.go`：`ErrSegmentOpen` / `ErrSegmentProtected` / `DeleteSegmentSafe`（单 SQL 内 closed + path + NOT EXISTS 活跃事件依赖；归档移位重试一次；失败再查 EventProtection 返回原因）；`internal/store/delete_safe_test.go`；`internal/httpapi/handlers_cameras.go`：单删 409 `segment_protected`/`segment_open`、unlink 失败 500 `unlink_failed`；bulk 返回 `skipped[]`。
- **容量安全**：`internal/runtime/runtime.go`：`capacityLoop` 每 15s 独立 `capacitySafetyTick`（硬安全余量 `MinFreeGB`；未知卷状态暂停；恢复需 free ≥ minFree+hysteresis 且 used% < WaterPercent）；retention 跳过未闭合段；`removeSegment` 改用 `DeleteSegmentSafe` 并用返回路径、unlink 失败返回 false；`evidenceWindow` 改用帧时钟 `at-pre`…`at+post`。
- **前端**：`events.js`：封面来源/时间/质量文案修正（原始录像/归档录像/事件短片，片段内偏移，局部证据启发式，未验证标注）。
- **文档/版本**：CHANGELOG、README、`docs/release-notes-v0.36.82/83/84.md`、`docs/ui-feature-map.md`、`docs/architecture/rust-adoption.md`。

## 4. 门禁与测试

| 门禁 | 结果 |
|---|---|
| Go build / vet / test | 通过（`go test ./...` RC=0；runtime 35.8s / httpapi 90.2s 量级） |
| Go race | 通过（RC=0） |
| Rust `cargo fmt --check` / `clippy --locked -D warnings` / `test --locked` / `build --release --locked` | 通过；Rust 门禁版本 `kanjia-media-core 0.1.0 protocol=1 coverage_protocol=2 media_verify_protocol=1 cover_score_protocol=2` |
| Python guard 测试 | 通过（含新 clip/inventory 逻辑）；实际 guard pre/post 生产 0 failures |
| JS syntax / imports | `check_js_syntax.py` 27/0；`check_js_imports.py` 0 errors |
| encoding / secrets | `check_encoding.py` 976/0；`check_secrets.py --staged` 无发现 |
| Node 单测 | 97/97 通过（沿用既有套件） |
| GitHub CI / Release / Integration | v0.36.82：51273235692 / 51273245196 / 51273327758；v0.36.83：51278930022 / 51278938513 / 51279100680；v0.36.84：51284280467 / 51284291151 / 51284393836 —— 全部 success |
| UI harness（Playwright 事件页流程） | **NOT_RUN（连续第 4 轮）** —— 未恢复；integration 仅 page_smoke + wall_accept + layout sweep |
| LAB 磁盘注入 / 并发 barrier / 故障态 | **NOT_RUN** |
| Rust 性能基准（≥30 样本） | **NOT_RUN** |

## 5. Rust 真实采用（本轮）

- 实际接入点：`cover-score` 批次（手动工作台 + 新事件自动封面），Go 安全回退始终可用。
- 生产验证：任务 25251（手动 API）：`engine=rust`、`shadow=matched`，5 候选由 Rust 计算且整批校验通过；自动封面链路在自然事件上未达到门槛（无 `motion_nearby` 候选），因此自动路径的 Rust 真实采用 **未获生产验证**。
- 协议与版本：envelope protocol=1、`cover_score_protocol=2`（v0.36.83 修正）；镜像内 helper sha256 7a370277… 与发布 manifest 一致。
- 计数器/延迟/资源：本轮未做集中基准；probe JSON 只记录单次任务结果。**不宣称 Rust 更快**。

## 6. 清理记录

- **本地**：删除 `docs/audits/round-60`（tracked 4 文件 + ZIP 9,201,784 B）、遗留 `docs/audits/round-59` ZIP（12,000,703 B）、`runs/r60`（355,141 B）、`runs/r61/release82|83|84`（各 238,187,253 B）、`shots-before/after`（6,602,041 B）、`review`（44,654 B）、0 字节游离文件；合计 **742,766,082 B**。保留 `docs/audits/round-61`（7 项）、`runs/r61` 轻量证据与脚本。
- **生产**：删除镜像 v0.36.82 / v0.36.81 / v0.36.80 与 `/tmp/kanjia-image-v0.36.{82,83,84}.tar`；保留 v0.36.84（运行中，healthy）与 v0.36.83（回滚）；清理后 `/tmp` tar 0 个，`/vol5` 可用 853G（9% used）。
- **云端**：GitHub artifacts 70 → 6 个（6,203,168,638 → 443,564,318 B），删除 64 个 / **5,759,604,320 B**，失败 0；保留 v0.36.84 的 ci/release/integration 三个 run 的 6 个 artifact。
- 未删真实录像/事件/人物/配置/备份；未做全局 prune；未删 GitHub Release/tag。

## 7. 未完成 / NOT_RUN

- 自动封面自然样本：生产 30 条新事件无一达到自动门槛 → **自动改善 NOT_PROD_VERIFIED**。
- UI harness / 事件页浏览器 E2E：NOT_RUN；候选展开/应用/撤销、容量暂停/恢复故障态截图 NOT_RUN。
- LAB：磁盘注入容量暂停/恢复、并发删除 barrier、归档/短片候选真实样本、Rust 基准、真实高分辨率网格回归 NOT_RUN。
- KJ-R61-002 的采样顺序/解码预算、KJ-R61-003 的发布/撤销生命周期、旧 reselect/repair API 统一：未修（OPEN）。
- KJ-R53-006：前录缺口仍未闭合（OPEN/OBSERVING）。

## 8. 下一轮建议

1. 恢复事件页真实 Playwright E2E（候选择优 → 应用 → 撤销 → 组卡 → 容量横幅 LAB 态），结束连续 NOT_RUN。
2. 让自动封面候选达到可验证门槛：排查候选 `quality` 为何均为 unverified（候选帧证据/评分输入），并用受控 LAB 真实视频 + 少量自然样本验证自动置换与不覆盖人工选择。
3. 修 KJ-R61-003（job/published revision/CAS/撤销元数据）与旧 reselect/repair API 统一生命周期。
4. 对 KJ-R61-004 补 LAB 故障注入（磁盘满、保护查询失败、并发删除 barrier）后再谈 P0/P1 收口。
5. 继续 KJ-R53-006：在新自然事件上做真实解码抽查与 pre 边界验证，不改统计口径。

## 9. NEW SESSION HANDOFF（永久交接，Round 61 所有者新增）

### 9.1 现状与核对入口
- 仓库 `slowalker-uhi/kanjia`，分支 `main`；**产品 HEAD v0.36.84 = bb9884666bc1e33aef944b76fc7e87a693ddb83f**（tag `v0.36.84`）；main 上文档提交：`355c585ec60924dc258794765e53287508787153`（CI `51300909901`），`1def13b`（R60 文档）。工作树干净（文档提交后）。
- 生产：v0.36.84 镜像 sha256:178bf8d10a96e4b7ac824d3427ad398a548cf7fdd08b8b28e0817cf131f7b710，启动 2026-12-23T08:22:48Z，restarts 0，healthy；回滚 v0.36.83（b26deae7…）。核对方式：`docker inspect` 镜像 id / 启动时间 / restarts；容器内 `/opt/kanjia/kanjiad` sha256 与 release manifest 的 `in_image_binary` 3d66c11c… 对齐；`docker ps` healthy。
- CI/Release/Integration：v0.36.84 ci 51284280467、release 51284291151、integration 51284393836（success）；v0.36.83 ci 51278930022 / release 51278938513 / integration 51279100680；v0.36.82 ci 51273235692 / release 51273245196 / integration 51273327758。文档 CI：51300909901。
- 如何核对：`gh -R slowalker-uhi/kanjia run list`、`gh release view v0.36.84`、`git ls-remote origin refs/heads/main`、`git log --oneline -5`；生产只读用既有 `scripts/nas.py`/`runs/r61/nas60.py`（凭据在 `~/.kanjia/prod.env`，不入库）。

### 9.2 架构与关键数据流
- Go 单 daemon（`cmd/kanjiad`）+ SQLite WAL + FFmpeg + ONNX + 米家 SDK + RTSP；前端 `internal/web/dist` 原生 ES Modules（`go:embed`，无打包器）；Android Kotlin 保持 API 兼容；Rust 为可选可信 helper（`crates/kanjia-media-core`），Go 始终保留同语义回退。
- 录制：`internal/recorder` 按镜头 continuous / motion / ai_targets（含 fallback/计划）录 MP4，GOP 前录 + post-roll；首次发现/确认/最后确认可能是推算时钟（estimated），不等于媒体 PTS。
- 事件：`internal/runtime`（motion/ai/rules）→ `internal/store/events.go`（events 表）→ 短片 `clipcapture.go`（clip_* 列/状态）→ 封面 `thumbs.go`/`thumbframe.go`/`cover_candidates.go`/`auto_cover.go`（ThumbState ready/pending/failed、thumb_source trigger_frame/raw_anchor/auto_cover、thumb_quality unverified/motion_nearby/target_present/trigger_visible、cover candidates job/apply/undo）。
- 覆盖与抽查：`internal/covinput`（canonical 输入）+ `internal/covcontract`（Go/Python/Rust 共享合同）+ `internal/httpapi/event_coverage.go` + `internal/mediaverify`（ffmpeg 单帧抽查）+ `scripts/deploy_guard.py`（历史/近期 parity、clip/inventory/pipeline 检查）。
- 保留与容量：`internal/runtime/runtime.go` retentionLoop（keyset 游标）+ `capacityLoop`（15s 硬安全余量，暂停/恢复）+ `store.DeleteSegmentSafe`（保护/closed/path 单 SQL 校验）。
- 前端入口：`events.js`（事件列表/详情/候选工作台/覆盖块/抽查）、`settings.js`（存储/容量横幅/录像策略）、`playback.js`/`workbench.js`/`sync.js`、`overview.js`、`live.js`、`cameras.js`；`docs/ui-feature-map.md` 为功能↔API↔入口映射。
- 本轮新增/变更路径：`internal/runtime/auto_cover.go`、`internal/runtime/cover_candidates.go`、`internal/runtime/cover_reason_test.go`、`internal/runtime/runtime.go`、`internal/runtime/thumbs.go`、`internal/runtime/ai.go`、`internal/runtime/motion.go`、`internal/store/cameras.go`、`internal/store/delete_safe_test.go`、`internal/httpapi/handlers_cameras.go`、`crates/kanjia-media-core/src/cover_score.rs`、`internal/web/dist/assets/js/views/events.js`、CHANGELOG/README/release-notes/ui-feature-map/rust-adoption。
- 兼容约束：DB 迁移只加表/列/索引；旧客户端 `reselect`/`repair` API 仍存在（未统一生命周期，见 KJ-R61-003）；`cover_score_protocol=2` 需与 helper 版本一致（envelope protocol=1）；Go 无 Rust 时自动回退。
- 架构债：候选采样/解码预算（KJ-R61-002）、job/published 生命周期（KJ-R61-003）、保留删除并发 TOCTOU 与写入点暂停竞争（KJ-R61-004）、UI E2E 缺失（KJ-R61-006）、前录缺口（KJ-R53-006）。

### 9.3 环境与工具
- 本机 Windows，工作区 `C:\Users\nick\Documents\micamera\kanjia`；无本地 Go/ffmpeg，Go/Rust 门禁在 Docker（`golang:1.26-bookworm` / Rust 工具链镜像）；`py -3`（3.12）+ paramiko/playwright；Node 在 `C:\Users\nick\AppData\Local\deepseek-harness\bin\node.cmd`；PowerShell UTF-8 陷阱用 `read` 工具或 `py -3`。
- 云 CI 优先：GitHub-hosted runners；不自建 self-hosted；本地预算 4 核 / 6 GiB / ≤6 容器 / 单次媒体实验 ≤30 分钟 / 临时磁盘 ≤10 GB。
- 网络：本机 DNS 对 github 可能返回 fake IP，可用 public DNS override 路径（临时、任务后还原、不关 TLS 校验、不改生产网络）；每次开工先做 DNS 预检；若仍阻断，记录 NETWORK_BLOCKED 并转源码/云 CI，不谎称已实时访问 GitHub。
- 凭据：`~/.kanjia/prod.env`（生产 SSH/口令）与 `kanjia-access.txt`（生产 Web）；不入库、不进报告。

### 9.4 未决事项与证据等级
- KJ-R53-006（OPEN/OBSERVING，PROD_CONFIRMED）：AI_TARGET 前录缺口；744 ended 中 pre_missing_any 107；仅索引证据（index_only 744），无逐帧解码证明。
- KJ-R60-001（FIXED_PARTIAL）：自动封面已接默认路径（代码+单测），生产自然事件未达门槛（30 条仍 trigger_frame）。
- KJ-R60-002 / KJ-R61-003（OPEN）：发布/撤销元数据、revision/CAS、旧 reselect/repair API 生命周期。
- KJ-R60-003 / KJ-R58-005（OPEN）：归档/短片候选真实样本未验证。
- KJ-R60-004 / KJ-R61-004（FIXED_PARTIAL）：删除保护与容量安全代码已上线；LAB 故障注入/并发 barrier NOT_RUN。
- KJ-R60-005（FIXED_PARTIAL）：evidenceWindow 时钟已对齐；生产 UI/API 对照 NOT_RUN。
- KJ-R60-006 / KJ-R58-006（FIXED_PARTIAL）：组卡成员计数已改，UI harness 未跑。
- KJ-R61-001（FIXED / PROD_VERIFIED 手动 API）：Rust cover-score v2 + 整批校验 + 原因码一致；任务 25251 engine=rust shadow=matched。
- KJ-R61-002（FIXED_PARTIAL）：来源/时间/质量文案已修；采样顺序/解码预算未修。
- KJ-R61-005（OBSERVING，PROD_CONFIRMED）：自动封面未改善生产自然事件（候选均 unverified）。
- KJ-R61-006（OPEN）：UI harness 连续 4 轮 NOT_RUN；integration 仅 page_smoke/wall_accept/layout sweep。

### 9.5 复现与门禁
- Go：`docker run --rm -v <repo>:/src -w /src golang:1.26-bookworm bash -c "go build ./... && go vet ./... && go test ./..."`（`runs/r61/gate2.sh` 为记录模板）。
- Rust：`cargo fmt --check && cargo clippy --locked --all-targets -- -D warnings && cargo test --locked && cargo build --release --locked`（`runs/r61/rust-gate.sh`）。
- 静态：`py -3 scripts/check_js_syntax.py`、`check_js_imports.py`、`check_encoding.py`、`check_secrets.py --staged`。
- 生产 guard：`runs/r61/guard84.py pre/post`（复用 `scripts/deploy_guard.py`，凭据 `~/.kanjia/prod.env`）；发布流程：commit → push → tag → release workflow → 下载 tar/校验 → `runs/r61/deploy84.py` → guard post。
- 发布硬门禁：P0/P1 数据安全未过不部署；guard pre/post 0 failures；历史 parity 与 recent NO_SAMPLE 分开；Rust 分歧不得采用；无可靠回滚不升级。
- 已知 fixture：`testdata/coverage/cases.tsv`（覆盖合同共享用例）；`internal/runtime/cover_reason_test.go`、`internal/store/delete_safe_test.go`、Rust `missing_reference_is_not_scored`。

### 9.6 新会话固定入口
1. 读 `AGENTS.md`、`docs/production-runbook.md`、`docs/audits/README.md`、最新 `docs/audits/round-NN/ROUND-NN-REPORT.md`（含本节）。
2. `git status --short`、`git fetch --prune --tags origin`、`git log --oneline -8`、`git diff --stat <last product>..origin/main`、`gh run list`、`gh release view`。
3. DNS 预检 → 生产只读基线（容器/镜像/启动/健康/guard pre）→ 读实际源码与最新用户任务书。
4. 选一个主交付 → 先失败回归 → 实现/门禁 → 云 CI → 正式 release → 部署 → 生产验收（BEFORE/AFTER）→ 文档/清理 → 下一轮交接。
5. 所有结论绑定版本/commit/时间；未验证写 NOT_RUN；不把 LAB 当生产；不依赖旧 session 聊天。

### 9.7 下一轮待观察条件
- 生产新自然事件出现 `thumb_source=auto_cover`（至少 1 例）且人工选择未被覆盖；否则自动封面仍为未验证。
- 生产出现新的 pre_missing / coverage 缺口变化；KJ-R53-006 需 ≥30 条合格新自然样本且逐帧解码证明才可关闭。
- UI E2E 是否恢复；候选工作台生命周期修复后需生产单事件可逆验证。

---

**附**：证据 JSON `ui-auto-cover-raw-safety-round-61.json`；UI ZIP `KANJIA-UI-ROUND-61-v0.36.84.zip`（6,242,626 B，77 项，66 张生产截图）；源码包 `CODE-REVIEW-PACK-ROUND-61.zip`（2,762,163 B，1076 项，快照 1053，丢弃 7 个审计历史条目）。
