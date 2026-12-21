# Round 54 报告 — AI 目标录像完整性、统一覆盖契约与 Rust 时间窗口

日期：2026-12-21（Asia/Shanghai）｜主交付：**AI_TARGET 预录在确认延迟下丢失的修复 + 事件详情/诊断/guard 统一覆盖契约 + Rust timeline 模块（Phase 0.5/1）**｜文档提交 `1262c91`（CI 50823174755 success）

## 1. 用户成果表

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| AI 目标事件「前录」缺失：637 条已结束目标事件中 114 条有前录缺口，p95 5000ms | v0.36.68：确认延迟下预录环形缓冲只保留 pre+5s 确认宽限，长确认延迟时早期预录被淘汰；列表页覆盖范围被最后一个事件窗口覆盖（v0.36.69 引入） | v0.36.70：确认延迟不再被重复扣减；预录保留按真实确认延迟扩展（`AITargetConfirm`）；事件详情/列表/guard 共用同一覆盖契约（`covcontract`）；缺口原因分 `pre_roll_missing`/`post_roll_missing`/`recording_gap`/`writing_tail`，写入尾不再掩盖已发生缺口 | v0.36.69 (0a670e4) → v0.36.70 (53a3042) 已发布并部署生产；生产镜像 `84f75684…`，restarts=0，回滚 v0.36.69（`26d42043…`） | 生产真实截图 BEFORE 32 张（v0.36.68）/ AFTER 32 张（v0.36.70），overflow 0；UI harness 109/109；详情页展示「本次录像范围/首次有效发现/首次确认/最后确认/前录满足或缺失/可用区间/缺口明细」 | 部署后暂无新的已结束 AI 目标事件（最新 person 19:00、pet 17:57、vehicle 17:33，均早于部署），**新自然事件生产验收 = NOT_RUN** |
| Rust helper 可经设置 API 改为任意可执行文件并触发执行 | v0.36.68：`PUT /api/settings` 可修改 `media_core_bin`，go 模式下 Stats 也会查询 helper 版本 | v0.36.69：API 拒绝修改（400 `read_only_setting`）；仅接受绝对路径、常规文件、非全局可写、realpath 校验；go 模式不执行 helper；计数拆分（go_primary/rust_attempts/reference/infra/timeouts）；有界读取（probeFrames 512KiB capBuffer、LimitReader） | 同上 | 单测 `TestTrustedHelperPathRejectsUntrusted`、`TestGoModeStatsDoesNotExecuteHelper`；Go/Rust/Python 门禁全过 | 仅 LAB 安全测试，未在 prod 做攻击性验证 |
| integration 定时验收失败（page smoke `#/playback` anchor 过期） | 2026-12-21T03:41:07Z run 50722857426 failure | v0.36.69：page_smoke `#/playback` anchor 加入 `#view #wsBar, #view #wsGridCard` | 触发 run 50811413485 **success** | workflow 实测通过 | — |
| 列表页覆盖状态全为 none（v0.36.69 引入） | v0.36.69 部署后 637 条事件中 620 条列表 coverage none，详情正常 | v0.36.70：按镜头覆盖范围取所有事件窗口的并集（`ranges[e.LensID] = r`），新增回归测试 `TestEventListCoverageRangeUnionsAllEvents` | v0.36.70 已部署 | httpapi 回归测试通过；生产列表/详情一致（同 637 条：full 506 / partial 131） | — |

## 2. 基线

- 仓库：`slowalker-uhi/kanjia`，main `0b66d07`（R53 审计文档），生产 v0.36.68（`9863e62`，镜像 `6e3c64d4…`）。
- 生产只读巡检：v0.36.68；`record_mode=ai_targets`、`ai_fps=2`、`ai_event_gap_sec=20`、`ai_target_pre_sec=5`、`ai_target_post_sec=10`、`ai_target_classes=person/vehicle/pet`、`thumb_verify_engine=rust`、`supplement_sec=0`。
- 生产扫描（只读 API，最近 6000 条事件中 637 条已结束 AI_TARGET 窗口）：full 506 / partial 131，pre_missing_any 114，pre_missing p50 0 / p95 5000 / max 5000 ms，confirm lag p50 2932 / p95 30534 / max 1205516 ms，raw full 629 / partial 8；按镜头：camera-1/lens-1 458（399/59，premiss 45）、camera-2/lens-1 90（57/33，32）、camera-2/lens-2 89（50/39，37）。

## 3. 变更（产品提交 2 个，35 文件 +2059/−294）

- `0a670e4` v0.36.69：
  - `internal/runtime/ai.go`：`targetFirstSeen` 只扣一次真实追踪延迟（上限 `aiConfirmLagMaxMS`），去掉采样周期与 1s 安全余量的二次扣减；`recordAIEvent` 在 extend 分支直接用当前帧 `f.At`，新建事件才计算 firstSeen。
  - `internal/recorder/recorder.go` / `runtime.go`：`Options.AITargetConfirm` 额外保留（supplement 秒数 + 1s + 2 帧周期，上限 5 分钟）；`trimHold`/`holdAudio` 预录窗口加上该保留量；新增回归测试 `TestAITargetsLongConfirmDelayKeepsPreRoll`（确认延迟 12s，首帧前 5s 起点被保留，`lastPreMS ≥ 5000`）。
  - 统一覆盖契约：新包 `internal/covcontract`（`Normalize`/`Compute`，半开区间并集、缺口分类、pending tail 规则、`pre_missing_ms`/`pre_ok`、状态 full/partial/none/pending/unknown；15 个共享 golden 用例 `testdata/coverage/cases.tsv`）。
  - `internal/httpapi/event_coverage.go`：改用 `covcontract`；按镜头隔离查询错误（不再一个镜头失败让全部 unknown）；填充 `gaps`、`pending_tail_ms`、`unrecoverable_ms`、`pre_missing_ms`、`pre_ok`、`first_seen_ms`、`last_confirm_ms`、`writing_tail`。
  - `scripts/deploy_guard.py`：Python 版 `coverage_normalize/coverage_compute` 与 Go/Rust 同契约；最近目标按镜头 `ROW_NUMBER` 取 50 条；先判已结束窗口缺口再看 open 段（开放写者不再掩盖缺口）；仅 closed 且无 error 的段计入；pending-only 窗口 WARN；新增 `coverage_rust_crosscheck`（`docker exec` 调用 helper `coverage-batch` 逐窗口比对，helper 不可用/无窗口分别 WARN UNKNOWN/NO_SAMPLE）。
  - Rust：`crates/kanjia-media-core/src/timeline.rs`（serde 结构 + normalize/compute）；CLI 新增 `coverage-batch`（≤50 窗口、每窗口 ≤256 段、输入 ≤1MiB、输出 ≤256KiB，`coverage_protocol=1`）；共享 TSV golden 与性质测试（置换不变、重复不重复计数、边界/INT64、截断保留分类）；`THIRD-PARTY.md` 与 license 门禁（12 个第三方包）。
  - 安全/IO：`thumbverify` 可信路径校验、go 模式不执行 helper、计数拆分；设置 API 拒绝 `media_core_bin` 修改；`thumbframe.go` 有界 stdout/stderr 与 `CheckFileFull` LimitReader。
  - `scripts/testing/page_smoke.py`：`#/playback` anchor 更新。
  - 前端 `events.js`：`coverageBlock` 重写为「本次录像范围」（首次有效发现/首次确认/最后确认/前录满足或缺失/可用区间/缺失/写入尾逐条 + 缺口原因），`eventChanged` 比较 coverage，`needsDetailPoll` 包含 `coverage.status === "pending"`。
- `53a3042` v0.36.70：修复事件列表覆盖范围被最后一个事件窗口覆盖（`ranges[e.LensID] = r`），新增回归测试。
- 文档：README、CHANGELOG、docs/release-notes-v0.36.69.md、docs/release-notes-v0.36.70.md、docs/ui-feature-map.md、docs/architecture/rust-adoption.md（Phase 0.5 记录）。

## 4. 门禁与验证

| 项 | 结果 |
|---|---|
| Go gate（docker golang:1.26-bookworm） | BUILD_OK / VET_OK / TEST_RC=0 / RACE_RC=0（race store 200.877s、runtime 54.075s、httpapi 117.088s） |
| Rust gate（rust:1.100.1-bookworm） | fmt/clippy -D warnings/test（2 unit + 7 fixture + 4 timeline）/build --release --locked OK；`kanjia-media-core 0.1.0 protocol=1 coverage_protocol=1` |
| Python guard tests | Ran 41 tests OK（含 CoverageContract 共享 TSV、open writer 不掩盖缺口、pending-only WARN） |
| Node tests | 97 / 97 pass |
| UI harness | 109 / 109，page_errors 0（含 214 partial 覆盖、215 纯 pending 两种详情） |
| 静态检查 | check_js_syntax 27/0、check_js_imports 26 files/161 exports/0、check_encoding 942/0、check_secrets 无发现 |
| integration workflow | run 50811413485 success（page smoke anchor 修复） |
| CI / release | v0.36.69 CI 50811261935 / release 50811339994 success；v0.36.70 CI 50815872742 / release 50815881557 success |

## 5. 发布与部署

- v0.36.69 发布 2026-12-21T13:32:01Z（7 资产：manifest 853B、镜像 tar 214,809,088B sha `4e42c7c9…`、helper 930,768B sha `c2440cfe…`、kanjiad 21,881,744B sha `64e81f2c…` 及各自 .sha256）；镜像 ID `26d42043…`，in-image binary `3f49a863…`，2026-12-21T13:37:23Z 启动，restarts=0。
- v0.36.70 发布 2026-12-21T13:57:20Z（镜像 tar sha `3aecaab0…`、kanjiad sha `6b0923da…`、helper 同 `c2440cfe…`）；镜像 ID `84f75684…`，in-image binary `180a60f7…`，2026-12-21T13:59:51Z 启动，restarts=0。
- guard pre（两次）0 failures；备份 `kanjia-20261221-213541.db`、`kanjia-20261221-215856.db`；guard post（v0.36.69 与 v0.36.70）0 failures：版本/二进制匹配发布资产、cameras 5、3 路目标录制 PASS_IDLE、clip queue pending=0 total=22321、failures hard=0 recoverable=395（WARN recoverable）、storage 24h 1762.5 MB total 9766.6 MB、files verified 22321/22321、pipeline 6 lenses 13530 frames stale=none、无新 ERROR。
- Rust coverage parity：guard 报 `NO_SAMPLE`（无最近目标窗口可比对，Rust coverage-batch 未在 prod 实际调用）。

## 6. 生产验收结论

- **已 PROD_VERIFIED**：v0.36.69/v0.36.70 部署与守卫；页面详情覆盖块（BEFORE/AFTER 真实截图 32+32，overflow 0）；列表/详情覆盖状态一致；集成 workflow 修复。
- **NOT_RUN**：部署后新的自然 AI_TARGET 事件录像验收——部署（13:37Z）后无新的已结束目标事件（最新 person 19:00 本地、pet 17:57、vehicle 17:33 均早于部署）；扫描 before/after 为同一批 637 条（full 506/partial 131）。Rust timeline 在 prod 的真实调用/parity 同样 NOT_RUN（NO_SAMPLE）。
- 生产 pre-roll 修复效果（新事件）需等待自然目标出现后复验；历史 114 条前录缺口为旧版本既有数据，不回填、不修改。

## 7. 清理

- 云：删除 R53 运行 50757459801、50757466685 的 5 个产物（442,772,755 B）；云产物 30 个 / 2,878,861,777 B → 25 个 / 2,436,089,022 B；保留 R54 运行与受保护历史（见 cloud-cleanup.json）。
- 生产：删除旧镜像 kanjia:v0.36.68（6e3c64d449a7）与 kanjia:v0.36.67（18727b999f41），删除 /tmp/kanjia-image-v0.36.69.tar 与 v0.36.70.tar（各 214,809,088 B）；保留运行中 v0.36.70（84f75684b7ce，healthy）与回滚 v0.36.69（26d42043ecb9）；/vol5 853G 可用。
- 本地：删除 docs/audits/round-53（11,624,331 B）、runs/r53（4,106,042 B）、runs/r54 的 release69/release70/shots-before/shots-after/lab/review（485,573,342 B 等），合计 500,503,435 B；保留 runs/r54 脚本/日志/JSON 与 docs/audits/round-54 的 7 个文件。详见 runs/r54/cleanup-manifest.json（已并入证据 JSON）。

## 8. NOT_RUN

- 部署后自然 AI_TARGET 事件的真实前录/收尾录像验收（无新事件）
- Rust timeline coverage-batch 在 prod 的真实调用与 parity（NO_SAMPLE）
- Safari/Firefox、生产故障注入/压力测试
- raw_anchor/clip_anchor 新恢复（非本轮范围）

## 9. 下一轮建议

等自然 AI_TARGET 目标出现后，先做一次只读复验：guard 的 `coverage_rust_crosscheck` 应在真实窗口上调用 Rust coverage-batch 并 PASS（记录事件 ID、窗口、Rust/Go 计数），同时打开对应事件详情确认「前录满足」；若仍出现真实缺口，按 KJ-R53-006 继续定位确认延迟/环形缓冲与容量。之后按真实证据从 motion/AI 质量基线或 395 条可恢复短片（clip）中选一个用户可见改进，继续 Rust 路线（Phase 1）。
