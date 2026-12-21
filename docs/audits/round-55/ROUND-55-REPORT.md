# Round 55 报告 — AI_TARGET 录像真实锚点、覆盖汇总修复与 Rust 生产只读对照

时间：2026-12-21 UTC（UTC+8 2026-12-22 凌晨）；基线 **v0.36.70**（`53a3042`，生产 BEFORE）→ 交付 **v0.36.71**（`1588aba`，生产 AFTER）。

## 一、用户成果

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 事件详情里的「本次录像范围」把推断的首次观测当成真实媒体时刻，长确认延迟/小数 fps 下不可信 | v0.36.70：`first_seen` 由 tracker 的 wall-clock `First` 反推，lag 超过上限就回退到确认帧；`aiConfirmLagMaxMS` 用整数除法，0.1/0.5/0.99 fps 除零、1.5 fps 算错 | v0.36.71：tracker 记录 `FirstMediaMS/LastMediaMS`（帧 `f.At`），`targetFirstSeen` 只接受同源媒体锚点且受最大确认延迟约束；策略/episode 变更先判定再写 recorder，无策略旧行不再被静默延长。入口：事件详情「本次录像范围」、`/api/events` coverage、deploy_guard | 已发布 **v0.36.71**（`1588aba`），2026-12-21T17:37:30Z，7 资产；生产 image `720a38ce…`，17:42:41Z 启动，restarts=0，回滚 v0.36.70 | v0.36.70 自然新事件 23537/23538/23539（3 条 person）coverage=full、required=covered（17695/16018/21500ms）、pre_ok、无缺口、clip/thumb ready；v0.36.71 部署后新已结束 AI_TARGET = 0 → 自然验收 **NOT_RUN**；LAB：fps/锚点/策略单测 + recorder 回归 | 部署后尚未出现新的自然已结束 AI_TARGET 事件；历史 114/640 条 pre_missing 不做回填 |
| 缺口超过 16 个时覆盖汇总被截断：pre_missing/unrecoverable/pending_tail 少算，UI 与 guard 判断失真 | v0.36.70：Go/Python/Rust 先截断 `gaps` 到 16 条再求和 | v0.36.71：每个缺口都累计到 `pending_tail_ms/unrecoverable_ms/pre_missing_ms`，只截断展示明细；三语言同一契约与独立 oracle | 同上 | LAB：`TestManyGapsAggregateTotals`、`TestPendingTailBeyondGapDetailsStillCounted`（Go/Rust/Python 同套）；Python 45 测试 OK；生产 guard `rust coverage parity (historical)` PASS，9 个真实窗口三语言一致 | 仅历史只读窗口对照（9 个）；新自然窗口 parity NO_SAMPLE |
| 详情轮询在 `partial/none + pending_tail_ms>0` 时提前停止；覆盖刷新会重建 `<video>` 打断正在播放的短片 | v0.36.70：轮询只看 status==="pending"，partial+writing_tail 不再刷新；`paint()` 重建 modal 与 video | v0.36.71：`coveragePending` 独立判定 writing tail；`setTimeout` 退避轮询（最多 60 次/300s），超时显示「尚未完成，最后检查时间 + 刷新」；覆盖/缩略图/时间轴更新只原地替换 `[data-cov-wrap]`，保留 video 节点、currentTime、播放状态与焦点 | 同上 | UI harness **113/113**（301 播放中覆盖 partial+writing_tail→full，video 节点同一、currentTime 递增、GET 次数增加、不刷新页面）；生产 BEFORE/AFTER 各 32 张、overflow 0 | 真实生产未出现自然的 mixed pending 样本（LAB 验证） |
| 助手可执行文件信任边界（symlink / group-writable / 非可执行 / 可写父目录） | v0.36.70：只检查绝对路径、realpath 相等、普通文件、other-writable | v0.36.71：拒绝 symlink、group/other 可写、无执行位、父目录 group/other 可写；设置 API 仍拒绝修改 `media_core_bin`（400 read_only_setting）；go 模式不执行 helper | 同上 | LAB 安全测试：`TestTrustedHelperPathRejectsUntrusted` 扩充（0775/0644/symlink/可写父目录），`TestGoModeStatsDoesNotExecuteHelper` | 生产未做攻击性验证；部署侧只读目录/属主/镜像 manifest 校验仍需运维保证 |

## 二、开工基线（只读）

- 仓库：`main = 1c1f120`，产品 **v0.36.70**（`53a3042`），`v0.36.69` = `0a670e4`。
- 生产：v0.36.70，image `84f75684…`，镜像内二进制 `180a60f7…`，2026-12-21T13:59:51Z 启动，restarts=0；回滚 v0.36.69（image `26d42043…`）；5 相机 / 6 镜头 / 3 个 AI_TARGET 录制镜头。
- 配置（未改动）：`record_mode=ai_targets`、`ai_fps=2`、`ai_event_gap_sec=20`、`ai_target_pre_sec=5`、`ai_target_post_sec=10`、`ai_target_classes=person/vehicle/pet`、`ai_target_fallback=true`、`thumb_verify_engine=rust`、`supplement_sec=0`。
- 只读扫描（`runs/r55/audit-before.json`，2026-12-21T17:37:14Z）：扫描 6000 条事件，640 条已结束 AI_TARGET 窗口 —— full 509 / partial 131，pre_missing_any 114（17.81%），pre_missing p50 0 / p95 5000 / max 5000ms，confirm lag p50 2912 / p95 30534ms，raw full 632 / partial 8。
  - camera-1/lens-1：461（full 402 / partial 59，pre_missing 45）
  - camera-2/lens-1：90（full 57 / partial 33，pre_missing 32）
  - camera-2/lens-2：89（full 50 / partial 39，pre_missing 37）
- guard pre：0 failures，备份 `kanjia-20261222-014110.db`。

## 三、代码变更

产品提交 `1588aba`（v0.36.71，20 files +884/−210）：

- **KJ-R55-001**：`internal/runtime/ai.go` `aiConfirmLagMaxMS` 使用浮点周期与 `math.Ceil`，校验 fps（<=0/>10/NaN/Inf→2）；新增 `TestAIConfirmLagMaxMSFractionalFPS`、`TestTargetFirstSeenFractionalFPSNoPanic`。
- **KJ-R55-002**：`internal/track/tracker.go` `Det.AtMS`、`Track.FirstMediaMS/LastMediaMS`；`attachTracks/floorConfirm` 传 `f.At`；`recordAIEvent` 先算策略/episode（`eventPolHas` 为假时强制新行），同策略 extend 才用 `f.At` 作锚点，新行用 `targetFirstSeen` 媒体锚点（受最大延迟约束，否则退回 `f.At`）；新增 `TestTrackKeepsMediaFirstSeen`、`TestRecordAIEventStartsNewRowWhenOpenRowHasNoTargetPolicy`。
- **KJ-R55-003**：`internal/covcontract/contract.go`、`scripts/deploy_guard.py`、`crates/kanjia-media-core/src/timeline.rs` 全部改为对每个缺口累计总量后再截断明细；新增 many-gap / pending-tail 三语言测试。
- **KJ-R55-004**：`internal/web/dist/assets/js/views/events.js` 新增 `coveragePending`、`pollStopped`、`covWrapHTML`、`refreshCoverage`、`refreshJumpPre`、`refreshDetailNow`；`startPoll` 改 `setTimeout` 退避链（MAX_TRIES 60 / MAX_MS 300000），仅 clip 签名变化才 `paint()`，其余原地更新。
- **KJ-R55-005**：`scripts/deploy_guard.py` 新增 `historical_windows` 探针、`build_coverage_windows(cohort)`、严格 `coverage_rust_compare`（协议/覆盖协议/数量/唯一 ID/全字段比对）与双 cohort 交叉校验；工具提交 `4b1a576` 修 SFTP 上传 payload 与 helper 无尾换行导致的 rc 误判。
- **KJ-R55-006**：`internal/thumbverify/thumbverify.go` `trustedHelperPath` 拒绝 symlink、group/other 可写、非可执行、父目录可写；安全测试扩充。
- 文档：`docs/release-notes-v0.36.71.md`、CHANGELOG、README、`ui-feature-map`、`docs/architecture/rust-adoption.md`（Round 55 段）。

## 四、门禁与验证

| 门禁 | 结果 |
|---|---|
| Go gate（docker golang:1.26-bookworm） | BUILD_OK / VET_OK / TEST_RC=0 / RACE_RC=0（runtime 56.562s、httpapi 137.359s、store 203.940s） |
| Rust gate | fmt --check、clippy -D warnings、test --locked（含 4 个 timeline 测试）、build --release --locked 全过 |
| Python deploy_guard 测试 | 45 tests OK |
| Node 测试 | 97 pass / 0 fail |
| UI harness（Playwright + 真 Chrome，合成媒体） | **113/113**，page_errors=[] |
| CI / release / integration | ci 50859309937 success；release 50859315664 success；integration 50859390839 success（page smoke #/playback anchor 修复生效） |
| 工具提交 CI | 50864218876 success（4b1a576） |

## 五、发布与部署

- Release **v0.36.71**：2026-12-21T17:37:30Z 发布，7 资产；commit `1588abaa237e6dd38a1743c7dfbf6c3a990b31c1`。
  - 镜像 tar 214,810,112 B，sha256 `8619cfd851999f3c52cab197ae2051c6468abb365387d2223eea04f64237c2af`
  - 独立 kanjiad 21,885,840 B，sha256 `9ddd59536f5e6b82bbc855540976bde145d26058242f5d4cf3f18af443bae837`
  - Rust helper 930,832 B，sha256 `f58c89a4923a9542c7f8669b224d2f7f396e9e4bead8e50cf5b5f0366d421ebf`
  - manifest：runner image `sha256:803ba3ac…`，in-image binary `bed7910fe1aaa2ea…`，in-image helper `f58c89a4…`，`kanjia-media-core 0.1.0 protocol=1 coverage_protocol=1`
- 部署：image `sha256:720a38ceaed6905f4bee83f9a56186673ab23e237e1fa837a5d0850a5ae4bb34`，启动 2026-12-21T17:42:41Z，restarts=0；回滚 v0.36.70（`84f75684…`）。
- guard post：0 failures —— 版本 `kanjia v0.36.71 (1588aba)`；`rust coverage parity (historical)` **PASS matched on 9 window(s)**（coverage_protocol=1）；recent NO_SAMPLE；clip queue pending=0 total=22459；failures hard=0 recoverable=395（WARN）；pipeline 6 lenses frames=186296 stale none；binary matches release asset；无新 ERROR。

## 六、生产验收

- **v0.36.70 自然新队列**（2026-12-21 14:44–14:45Z，在 v0.36.70 部署之后、v0.36.71 部署之前，person，camera-1/lens-1）：
  - 23537：required [first_seen-5000, last_confirm+10000) = 17695ms，covered 17695ms，pre_ok，无 gaps，clip/thumb ready
  - 23538：16018ms = covered 16018ms，pre_ok，无 gaps
  - 23539：21500ms = covered 21500ms，pre_ok，无 gaps
- **v0.36.71 部署后**：`audit-after`（17:37Z 基准）与 `probe-after`（17:59Z）显示已结束 AI_TARGET 仍为同一批 640 条；最新事件 23537–23539 均早于部署（17:42:41Z）→ **新自然已结束目标事件录像验收 NOT_RUN**；`rust coverage parity (recent)` NO_SAMPLE → 新自然 parity NOT_RUN。
- 截图：BEFORE 32 张（v0.36.70，`53a3042`，overflow 0）；AFTER 32 张（v0.36.71，`1588aba`，overflow 0）；UI ZIP 9,787,831 B / 90 条目 / 64 张截图。

## 七、清理

- **本地**：删除 `docs/audits/round-54`（跟踪文件已 `git rm`）、`runs/r54`、`runs/r55` 的重型中间目录（`release71/`、`shots-before/`、`shots-after/`、`lab/`、`review/`、`__pycache__/`）与调试脚本；合计 **260,504,766 B**。保留 `runs/r55` 的脚本、日志与 JSON 证据；`docs/audits/` 仅剩 `round-55`（7 个文件）+ `README.md` + `MEDIA-PIPELINE-BASELINE.md`。
- **生产**：移除旧镜像 `kanjia:v0.36.69`（`26d42043ecb9`）与 `/tmp/kanjia-image-v0.36.71.tar`（214,810,112 B）；保留运行中的 `kanjia:v0.36.71`（`720a38ceaed6`，healthy）与回滚 `kanjia:v0.36.70`（`84f75684b7ce`）；`/vol5` 可用 853G（9% 已用）。
- **云端**：37 个 artifacts / 3,542,648,033 B → 删除 11 个 / 886,018,210 B（R54 的 5 个 run 的 artifacts）→ 26 个 / 2,656,629,823 B；保留 R55 及更早受保护证据。
- 清理后复核：生产容器 healthy、版本 v0.36.71（`1588aba`）、回滚镜像存在；未做全局 prune，未触碰真实录像/事件/配置/其他项目资源。

## 八、NOT_RUN

- v0.36.71 部署后新的自然已结束 AI_TARGET 事件录像验收（观察窗内无新事件）。
- v0.36.71 部署后自然队列 Rust parity（NO_SAMPLE）；仅历史 9 窗口 PASS。
- 生产故障注入/压力测试、Safari/Firefox、真实历史 pre_missing 回填（按设计不做）。

## 九、下一轮建议

继续只读观察 v0.36.71 的自然 AI_TARGET 事件（每镜头积累合格已结束样本，直到可信锚点 + 真实媒体首末帧 + coverage=full 均可复核）；出现真实缺口时按 KJ-R53-006 继续定位。待录像真实性稳定后，下一轮从「运动/AI 质量基线」或「可恢复事件短片（当前 395）」中选一个用户影响最大的主交付，Rust 仍按阶段路线只做有证据的纯计算模块。
