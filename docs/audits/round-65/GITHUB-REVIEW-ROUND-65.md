# GitHub Review — Round 65（v0.36.89）

- 真实访问时间：2026-12-24T16:1x CST（`gh` 已认证，仓库 `slowalker-uhi/kanjia`，public）
- 记录来源：`runs/r65/meta/gh-meta.json`（`gh repo view` / `gh release view` / `gh run list` / `gh api compare` / `gh api tags`）
- 独立 GitHub review 与生产证据分开：本文件只陈述 GitHub 上的真实状态与代码改动位置；生产验证见 `ROUND-65-REPORT.md`。

## 一、仓库与提交

| 项 | 值 |
| --- | --- |
| repo | https://github.com/slowalker-uhi/kanjia （default branch `main`） |
| 产品 SHA（tag `v0.36.89`） | `c62466b061d13d4a6f4334239cdcfc3818c2ad0a` |
| v0.36.88（同日先发） | `f116c7e2ae10e69cb4204f8b23b8c21f408ce18e` |
| 上一产品 SHA（tag `v0.36.87`） | `764c5a1cc01212e471157f4a1a1e94b4af197683` |
| R64 文档 SHA | `169dc50`（re-confirm single audit folder） |
| R65 产品提交 | `2873456` store 生命周期门；`2abf285` 连续性（lens state/gap API/UI/raw）；`6b2f952` housekeeping；`7403371` runtime 测试数据目录；`46209a7` 文档；`f116c7e` integration LAB；`5bc9f8d` medialab extra guard + 事件就绪判据；`db82006` 320px 封面图片适配；`c62466b` v0.36.89 文档；`d35f1d1` storage card 文案；`7493c68` storage card fixture |
| compare `v0.36.87...v0.36.88` | ahead 9，72 文件（internal 46 / docs 14 / scripts 8 / .github 1 / AGENTS.md 1 / README.md 1 / go.mod 1） |
| compare `v0.36.88...v0.36.89` | ahead 3（`5bc9f8d`/`db82006`/`c62466b`），6 文件 |
| tags | v0.36.89 / v0.36.88 / v0.36.87 / v0.36.86 / v0.36.85 / v0.36.84 |

## 二、CI / Release / Integration（真实 run）

| 工作流 | run | SHA | 结论 | 链接 |
| --- | --- | --- | --- | --- |
| ci（v0.36.89 产品提交） | 51547557073 | c62466b | **failure**：test / docker / coverage-parity success；`rust` job 拉取 `rust:1.100.1-bookworm` 时 Docker Hub oauth token 失败（exit 125，基础设施瞬时故障） | https://github.com/slowalker-uhi/kanjia/actions/runs/51547557073 |
| release | 51547557122 | c62466b | success（7 资产） | https://github.com/slowalker-uhi/kanjia/actions/runs/51547557122 |
| ci（测试脚本提交 d35f1d1） | 51549716017 | d35f1d1 | success（4/4 jobs） | https://github.com/slowalker-uhi/kanjia/actions/runs/51549716017 |
| integration（首次触发） | 51541471518 | f116c7e | wall **failure**（medialab.py extra UnboundLocalError）/ continuity cancelled | https://github.com/slowalker-uhi/kanjia/actions/runs/51541471518 |
| integration（修 medialab 后） | 51545824457 | 5bc9f8d | cancelled（被后续取代） | https://github.com/slowalker-uhi/kanjia/actions/runs/51545824457 |
| integration（v0.36.89） | 51548552837 | c62466b | wall **failure**（storage card 断言仍是 R64 旧措辞）/ continuity cancelled | https://github.com/slowalker-uhi/kanjia/actions/runs/51548552837 |
| integration（storage 措辞修复后） | 51549766848 | d35f1d1 | wall **failure**（fixture 缺 `restorable_sets`，卡片显示「未知」）/ continuity __CONT_D35__ | https://github.com/slowalker-uhi/kanjia/actions/runs/51549766848 |
| integration（最终） | 51551060522 | 7493c68 | success（wall + continuity） | https://github.com/slowalker-uhi/kanjia/actions/runs/51551060522 |
| 上一轮 integration | 51508884780 | 764c5a1 | success | https://github.com/slowalker-uhi/kanjia/actions/runs/51508884780 |

**wall 失败原因（如实记录，均为验收脚本自身，不是产品缺陷）**：

- 51541471518：`scripts/testing/medialab.py` 在 `publish()` 里把 `extra` 定义在 `if target:` 分支内，wall job 不带 `--target-fixture` 时 `UnboundLocalError`（`medialab.py:169`）；修复 `5bc9f8d`（`extra = []` 提前）。
- 51548552837：R65 改写了设置页存储卡片文案（「2 / 3 个恢复点」「最近已移除项目逻辑大小」「物理回收：未知（未做同卷独占测量）」），`storage_card_accept.py` 仍断言 R64 的旧文案；修复 `d35f1d1`。
- 51549766848：同一脚本的 `fixture_ok` 没有提供新的 `backups.restorable_sets`，卡片按真实实现显示「未知 / 3 个恢复点」；修复 `7493c68`（fixture 补 `restorable_sets: 2`、`removed_item_logical_bytes`、`actual_physical_reclaim_bytes: null`）。
- 51547557073 的 `rust` job 失败是 GitHub runner 拉取 Docker Hub 镜像的 oauth token 瞬时错误（`failed to fetch oauth token`，exit 125），同代码在 51549716017 上 `rust` job success。

## 三、Release v0.36.89 资产（7 项，GitHub 实际 digest）

| 资产 | 大小 | sha256 |
| --- | --- | --- |
| `kanjia-image-v0.36.89.tar` | 215,049,216 B | `10ec43e614bb09d7ce7423cfd8ea5df04a091fa2c9eb0b59b0e412966a9bae0b` |
| `kanjia-image-v0.36.89.tar.sha256` | 83 B | — |
| `kanjia-image-v0.36.89.manifest.json` | 900 B | digest `ad8b10ae…c230` |
| `kanjiad-linux-amd64` | 22,472,144 B | `d2fa99ceb9600a4c936a325e411c29ab1a68b605847a1545e5d78d2b5cb14aa1` |
| `kanjiad-linux-amd64.sha256` | 86 B | — |
| `kanjia-media-core-linux-amd64` | 1,026,336 B | `da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| `kanjia-media-core-linux-amd64.sha256` | 96 B | — |

- 发布：`publishedAt 2026-12-24T08:42:20Z`；manifest commit `c62466b`；`in_image_binary` `1707a53d81ee193e25ce38e601cefe6d47280fe8d976806124ff8870b2e52879`；`in_image_rust_helper` `da464fcb…e088f`；helper 版本串 `kanjia-media-core 0.1.0 protocol=1 coverage_protocol=2 media_verify_protocol=1 cover_score_protocol=3`。
- 生产镜像（`docker load` 后）：`sha256:a23ed32e9c7dd5df8e2fe31238fe8236df31eb56e5f78c260d30b85ee832c998`。
- v0.36.88（`f116c7e`）同日已发布并部署：tar sha256 `dddb7a40…6586`、镜像 `sha256:65ee3832…1374`；v0.36.89 仅含 320px 封面图片溢出修复（`db82006`）与文档。
## 四、关键代码变化（行号）

- `internal/store/segment_delete_safety.go`（新增 153 行）：`SetSegmentRoots`、`verifySegmentPath`（abs、严格位于 root 下、逐级 Lstat 拒绝 symlink）、`segmentFileIdentity`、`ErrSegmentRootsUnknown`/`ErrSegmentUnsafePath`/`ErrSegmentQuarantineExists`/`ErrSegmentIdentityChanged`。
- `internal/store/segment_delete_rename_linux.go`（新增 28 行）：`renameNoReplace` 用 `unix.Renameat2(..., RENAME_NOREPLACE)`；`segment_delete_rename_other.go`（26 行）为非 Linux 的 Lstat+os.Rename 回退。
- `internal/store/segment_delete.go`（+301/−161）：`DeleteSegmentSafe` 持 `segGate`，intent → `renameNoReplace` 隔离 → quarantined → 单写事务删索引（重查行身份/保护）→ 校验 dev/ino 后 unlink → `CompleteSegmentDelete`；`RecoverSegmentDeletes` 分页 200/批、最多 2000 条。
- `internal/store/segment_lifecycle.go`（新增 146 行）：`DropMissingSegment`、`MarkSegmentArchivedSafe`、`MoveSegmentPathSafe`（共享 `segGate` + path CAS + journal 检查）。
- `internal/store/lens_state.go`（新增 167 行）+ `internal/store/schema.sql`（`lens_state_events` 表 + `idx_lens_state_lens_at`）：`InsertLensStateEvent`、`ListLensStateEvents`、`PruneLensStateEvents`（30 天 / 10000 行）。
- `internal/runtime/lens_state.go`（新增 351 行）：5s 采样、仅状态变化落库、首态 unknown 不落、60s 日志去重。
- `internal/httpapi/recording_gaps.go`（新增 347 行）：`GET /api/recordings/gaps`（≥30s，证据优先级 `lens_no_frames` > `camera_offline_overlap` > policy/storage_guard > unknown，含 `prev_playable_ms`/`next_playable_ms`）、`GET /api/diagnostics/lens-states`。
- `internal/runtime/ai.go`：新增 `aiConfirmExtra()`（保留窗口公式与 `aiConfirmLagMaxMS` 取 max）；`internal/runtime/preroll_retention_test.go` 5 例。
- `internal/store/events.go`（+201/−35）：`thumb_hash`/`thumb_rev`/`thumb_cur_evidence` 列（ALTER 加列）；`EventThumbMeta.Hash/TimeQuality`；`InsertEvent`/`ExtendEvent`/`ExtendEventEvidence`/`ExtendEventConfirm` 持 `segGate`。
- `internal/web/dist/assets/js/views/playback.js`（+314）：缺口带 + 键盘列表 + 缺口详情 + 上一段/下一段跳转；`cameras.js`（+109）最近中断行；`events.js`（+160）raw 措辞/前录后录分段/当前封面证据；`lensstate.js`（新 47 行）标签表。
- `scripts/production_housekeeping.py`：`annotate_restore_readiness`、`restorable_sets`、`backup-check --max-age-ms`、`scheduler_installed` 探测、逻辑/物理字节拆分；`scripts/deploy_guard.py` 30 分钟新鲜度（`PRE_BACKUP_STALE`/`PRE_BACKUP_NOT_RESTORABLE`）。
- `scripts/testing/continuity_accept.py`（新增 876 行）、`events_lab_accept.py`（新增 553 行）、`.github/workflows/integration.yml`（+87，新 `continuity` job）。
- Rust：`crates/kanjia-media-core` 未改协议（cover_score 协议 3 保持），本轮无新 Rust 迁移。

## 五、与上一轮及文档提交的 compare

- `v0.36.87...v0.36.88`：9 commits，72 文件；`v0.36.88...v0.36.89`：3 commits，6 文件（见上）。
- 文档提交：PENDING（`docs: round 65 report, registry, UI audit, evidence and review`）→ CI PENDING。
