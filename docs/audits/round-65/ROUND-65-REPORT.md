# Round 65 — 录像连续性、真实封面证据、删除生命周期与可恢复存储

- 日期：2026-12-24（Asia/Shanghai）
- 产品版本：**v0.36.89**（commit `c62466b061d13d4a6f4334239cdcfc3818c2ad0a`，tag `v0.36.89`）；同日先发 v0.36.88（`f116c7e`），v0.36.89 为 320px 封面图片溢出修复
- 生产镜像：`sha256:a23ed32e9c7dd5df8e2fe31238fe8236df31eb56e5f78c260d30b85ee832c998`，启动 2026-12-24T08:45:09Z，restarts 0，healthy
- 回滚：v0.36.88（`sha256:65ee3832…`）与 v0.36.87（`sha256:55e871cf…`）均在主机
- 备份：第二次部署前 `deploy_guard pre --backup --require-fresh-backup --pre-backup-max-age-min 30` 通过，新建 `bk-20261224-164401-v0.36.88`（15,486,976 B，restore_ready=true，age_ms=4867，窗口 1,800,000 ms）
- CI：`51551000326`（7493c68）success（4/4 jobs：test / rust / coverage-parity / docker）；`51549716017`（d35f1d1）success；`51547557073`（c62466b）**failure**（test / docker / coverage-parity success，`rust` job 拉取 `rust:1.100.1-bookworm` 时 Docker Hub oauth token 瞬时失败 exit 125）；Release：`51547557122` success（7 资产）；Integration：`51551060522`（7493c68）success（wall、continuity 两个 job 均通过）
- 文档提交：aa6e125f5ec503be0d923cdba4cb09a7e9800b51（CI `51556708327`）

## 一、用户成果表

| 实际用户问题 | 旧行为（v0.36.87） | 新行为（v0.36.88 → v0.36.89） | 页面入口 | 生产验证 | 仍有限制 |
| --- | --- | --- | --- | --- | --- |
| 断网/断流后不知道哪个镜头、哪段时间没录、为什么 | 没有镜头级状态证据；回放没有缺口标注；相机页没有最近中断行 | 新增 `lens_state_events`（30 天 / 10000 行有界）+ `GET /api/recordings/gaps` + `GET /api/diagnostics/lens-states`；回放时间轴画缺口带、键盘列表、点击看详情（开始/结束/持续/类型/证据/置信度/说明）并跳上一段/下一段可播放位置；相机页每个启用且录制的镜头一行「最近中断」；运维页显示镜头状态诊断 | 回放 / 相机 / 运维 | **PROD_VERIFIED（观察）**：部署后 24h 探针，室内 27 段（unknown 26、camera_offline_overlap 1）、院子#1 60 段（59/1）、院子#2 28 段（27/1）；lens-states `stream_available` reason `idle_by_mode` 与 `recording` 交替；AFTER 截图 gap_buttons=20、cameras_gap_rows=3、缺口详情文本完整；全部 0 溢出 | 归因以 `unknown` 为主（缺该窗口的镜头级无帧直接证据）；历史数据未补记；lens_state_events 只有部署后才有行 |
| 事件「原始录像状态未知」被显示成「录像已关闭」 | `rawState`/`rawReason` 依赖 coverage 子对象，缺失兜底「录像已关闭」 | 顶层 `raw_media_state`/`raw_reason_code` 与 coverage 镜像；未知显示「原始录像状态未知（未验证）」；事件详情把 事件本体 / 前录 / 后录 分段显示；只有真实覆盖区间存在时才出现「从已保存的前录播放」「从事件本体播放」两个按钮（跳到真实段）；HEVC 原始录像保留 | 事件 → 详情 | **PROD_VERIFIED**：部署后 60 事件顶层与 coverage 一致（available 59 / partial 1，mismatch 0）；详情截图显示「原始录像部分保存（覆盖约 2:06）；索引覆盖/文件可读，未逐段验证」「前录（按策略，要求前 5 秒）满足；已保存 0:05」；raw 播放跳转 opened=true，pane 已就绪 | 无覆盖时不给跳转按钮；`partial` 仍是 partial，不伪装完整 |
| AI_TARGET 前录偶尔缺 0–3 秒（KJ-R53-006） | 保留窗口 = supp×1s + 1s + 2000/fps（上限 5min），未覆盖 `aiConfirmLagMaxMS` 锚点上界（fps 0.1 / suppression 300s 等合法配置） | 新增 `aiConfirmExtra()`：`max(保留窗口, aiConfirmLagMaxMS)`，上限 max(5min, lag)；`preroll_retention_test.go` 5 例（2fps、0.5、0.1、0.1+300s、2+300s）先红后绿 | 无（后端保留窗口） | **单测**：修复前 `the requested pre-roll is outside the ring (retention 26s, anchor bound 32s)`，修复后通过；**生产自然样本 NOT_PROD_VERIFIED** | `PrerollMax` 16MB 上限仍会截断高码率；重连 `ResetLens` 清环但 AI tracker 未重置；解码时钟与到达 PTS 偏移 |
| 事件卡「确认移动」可能来自历史触发帧，而不是当前封面；工作台滚动/键盘不可达 | 封面证据只在触发时写 `thumb_evidence`，当前封面没有独立 provenance；`events.js` 用 `thumb_quality === motion_confirmed` 就写「当前封面为触发时刻的已确认运动画面」 | 新增 `events.thumb_hash` / `thumb_rev` / `thumb_cur_evidence`（ALTER 加列）；每次换封面写当前封面自己的 hash/source/time/kind/verify/quality/revision/manual；`thumb_evidence` 触发证据不可变；UI 仅在 `source==trigger_frame && quality==motion_confirmed && hash==thumb_evidence.hash` 时写「触发同帧已确认」，否则「未验证」；撤销恢复完整元数据（rev 递增）；工作台可滚动、390/320 键盘可达 | 事件 → 详情 / 寻找运动画面 工作台 | **单测**：`TestThumbCurrentCoverProvenance`、`TestUpdateEventThumbRecordsCurrentCover`、`TestCoverCandidateApplyUndoProvenance`；AFTER 截图：详情「当前封面 未验证」、工作台 6 候选「内容未验证（原始录像·片段内 +x s 时间推算）」 | 真实确认事件的自然样本仍靠生产观察；`event_cover_accept.py` 扩展了 PTS 匹配解码对照与 undo 全量元数据对比（见 §五） |
| 备份“valid”不等于可恢复；不知道上次自动备份是否成功、下次什么时候跑；逻辑字节冒充物理释放 | 只比字符串；`next_run_ms` 是推算；字节混用 | `production_housekeeping.py`：`annotate_restore_readiness`（restore_ready / image_compatible / age_ms / schema_match / config_match / reasons / warnings）、`restorable_sets`、`restore_points` ≤32、`minimum_restore_points`、`scheduler_installed` 探测（systemd timer / cron）、`last_scheduled_trigger_ms`、`last_attempt_result`、`next_run_estimated_ms`（诚实估算）；`backup-check --max-age-ms` 只读新鲜度检查；逻辑/物理字节拆分（`removed_item_logical_bytes` / `actual_physical_reclaim_bytes`，无同卷独占测量时为 null）；`deploy_guard.py` 30 分钟新鲜度（`PRE_BACKUP_STALE` / `PRE_BACKUP_NOT_RESTORABLE`） | 设置 → 录像与存储 → 本项目占用与维护；脚本 `backup-check` | **PROD_VERIFIED**：`restorable_sets=2`、`restore_points=3`（v0.36.85 image_missing 不算）、`valid_bytes=46,259,980`、`legacy_files=57`（780,820,480 B）原样未动、`scheduler_installed=false`（如实，无定时器）、`next_run_estimated_ms` 只作估算、`over_budget=false`；备份卡显示可恢复组数 | 主机没有安装自动维护定时器（只有手动/部署脚本触发）；57 个 legacy 备份需所有者决定 |
| 删除录像崩溃后可能丢文件或索引对不上；隔离文件可能被覆盖；恢复丢元数据 | intent+索引同事务、unlink 后崩溃无记录、恢复只在每小时 tick、老日志身份不足也删、卷身份 load 错误当缺失 | **P0 生命周期门**：所有删除/恢复/归档/移动/事件插入保护共用 `segGate`；`verifySegmentPath`（abs、严格位于 recordings/archive 根下、逐级 Lstat 拒绝 symlink）；`renameNoReplace`（Linux `RENAME_NOREPLACE`）；隔离目标已存在 → `ErrSegmentQuarantineExists`；`meta` 列保存完整段元数据，迟到保护事件可完整恢复段行；`RecoverSegmentDeletes` 分页 200/批、最多 2000；子进程崩溃矩阵（intent/quarantined/indexed 三阶段）；`DropMissingSegment`/`MarkSegmentArchivedSafe`/`MoveSegmentPathSafe` 全部在 gate 内做 path CAS；HTTP 409/503 typed code（`segment_roots_unknown`、`segment_path_untrusted`、`segment_quarantine_exists`、`segment_identity_changed`） | 相机 → 删除录像（409/503 时给出原因） | **单测**：`internal/store` 崩溃矩阵与生命周期测试全过；全量 `go test ./...` 36 ok；**生产未做删除注入** | 生产真实删除未实测（破坏性操作，红线）；Windows 分支走 Lstat+os.Rename 回退，只做单测 |
| Rust 统一封面决策 / 是否有新迁移 | R64 已统一 cover_score 协议 3 | 本轮**不迁移**网络/录制/SQLite/清理到 Rust；协议 3 保持；Go 端覆盖计算（gaps/interval 合并）留在 Go；`docs/architecture/rust-adoption.md` 记录决定 | — | **NOT_MEASURED**：Go-vs-Rust 同工作负载基准本轮未跑（预算/时间），如实记录 | 下一轮可做一次有限的 Go-vs-Rust 基准（序列化+IPC，warm/cold，p50/p95，输出一致性） |
| 云端没有真实源断流/重连和真实检测器事件的自动验收 | integration 只有 wall + 封面 + 存储卡片 | 新增 `continuity_accept.py`（2 路真实源：停 1 路另一路继续、重连新编码会话、首帧→IDR→段→索引→UI 播放、一次 app 重启；无固定 5s SLA）与 `events_lab_accept.py`（20 分钟检测器事件、每事件 JSON、显式分母）；integration 新增 `continuity` job | GitHub Actions integration | `51551060522`：wall + continuity 均 success（continuity 27 项检查全过；events LAB 27 事件、8/8 检查、NOT_PROD_VERIFIED） | 真实摄像头自然样本仍靠生产观察；小样本标 NOT_PROD_VERIFIED |

## 二、P0 门禁（KJ-R65-001、002、007 与 §8 生命周期）

- **统一 gate**：`internal/store/store.go` 的 `Store` 增加 `segGate sync.Mutex`；`DeleteSegmentSafe`、`RecoverSegmentDeletes`、`DropMissingSegment`、`MarkSegmentArchivedSafe`、`MoveSegmentPathSafe`、`InsertEvent`/`ExtendEvent`/`ExtendEventEvidence`/`ExtendEventConfirm` 全部在 gate 内；runtime 的 `reconcile.go`、`archive.go` 不再直接调未受控的删除/移动。
- **可信根与身份**：`SetSegmentRoots(recordings, archive)` 由 `runtime.Start()` 与测试 harness 设置；`verifySegmentPath` 要求绝对路径、严格位于根下、根与每一级父目录 `Lstat` 非 symlink；`inspectSegmentFile` 记录 dev/ino；`segmentDeleteIdentityKnown` 要求 state/dev/ino/lens/end>start/quarantine 齐全；不满足的旧 journal 只读保留（`ErrSegmentRootsUnknown` / `ErrSegmentUnsafePath`）。
- **不可覆盖隔离**：`segmentQuarantinePath(path,id)` = `path + ".kjdel-<id>"`；`renameNoReplace` 在 Linux 用 `unix.Renameat2(..., RENAME_NOREPLACE)`，目标已存在 → `ErrSegmentQuarantineExists`（409 `segment_quarantine_exists`）。
- **完整元数据恢复**：`segment_deletes.meta`（新增列，ALTER 加列兼容旧库）保存 keyframes/bytes/codec/width/height/created_at/error；`restoreSegmentRow` 用 meta 写回 13 列段行；`cameras.go` 的 `segmentCols` 增加 `COALESCE(error,'')`，`GetSegment` 填 `Error`。
- **迟到保护**：index 事务后再次 `segmentWindowProtected`；若此时被保护，`restoreSegmentRow` + `restore(ErrSegmentProtected)` 把隔离文件改名回去并清 journal（只有 rename 成功才清）。
- **子进程崩溃测试**：`TestSegmentDeleteSubprocessCrashRecovery` 以 `exec.Command(os.Args[0], "-test.run=^TestSegmentDeleteCrashHelper$")` 在 intent / quarantined / indexed 三阶段 `os.Exit(9)`，父进程重新 `Open` + `RecoverSegmentDeletes` 断言恢复结果；`TestSegmentDeleteRefusesQuarantineOverwrite`、`TestSegmentDeleteRefusesUntrustedPath`、`TestSegmentDeleteLegacyJournalKept`、`TestSegmentDeleteRestoresFullMetadataForLateEvent` 覆盖其余路径。
- **卷身份 fail closed**：`volumeState` 四态（missing / ok / corrupt / unreadable）；`saveExpectedVolume` 原子写（tmp+fsync+rename+dir fsync）；`volumeStatePath()` 在 `DataDir==""` 时返回空、`saveExpectedVolume` 返回错误（修掉了测试写 `internal/runtime/data/data/recording_volume.json` 的泄漏）。
- **暂停屏障**：`recorder.Manager` 增加 `writeMu sync.RWMutex`；`Write` 全程 `RLock` 且先查 `paused` 再拿 `m.mu`；`SetPaused` 先 `Lock` 再重置 recorder。
- **HTTP 语义**：`handlers_cameras.go` 把 `ErrSegmentRootsUnknown`→503 `segment_roots_unknown`、`ErrSegmentUnsafePath`→409 `segment_path_untrusted`、`ErrSegmentQuarantineExists`→409 `segment_quarantine_exists`、`ErrSegmentIdentityChanged`→409 `segment_identity_changed`；批量删除写进 skipped 明细。
- **P0 备份**：`deploy_guard pre` 新增 `--require-fresh-backup --pre-backup-max-age-min 30`，备份新鲜度不达标为 `PRE_DEPLOY` 失败（`PRE_BACKUP_STALE` / `PRE_BACKUP_NOT_RESTORABLE`）；部署前真实执行：`BACKUP_CREATED bk-20261224-154050-v0.36.87`，`age_ms=3442`。

## 三、真实新事件统计（生产，只读）

部署后只读探针 `runs/r65/after-probe.json`（2026-12-24T07:44:35Z，部署后约 2.5 分钟）与 31 分钟观测 `runs/r65/observe-20min.json`（08:14:10Z）：

- 事件（limit=60）：`raw_media_state` available 59 / partial 1，`raw_reason_code` ok 59 / partial 1；顶层与 coverage 不一致 0。
- 封面：AFTER 详情「当前封面 未验证」；工作台 6 候选全部「内容未验证（原始录像·片段内 +x s 时间推算）」。
- gaps 24h（v0.36.89 后）：室内 27 段（unknown 26 / camera_offline_overlap 1，最长 11,369 s）；院子#1 62 段（61 / 1，最长 5,757 s）；院子#2 30 段（29 / 1，最长 9,601 s）；3 个未录制镜头不参与。
- lens-states 24h（v0.36.89 后）：室内 30 条（stream_available 16 / recording 14）、院子#1 20 条（11 / 9）、院子#2 8 条（5 / 3）。
- housekeeping（v0.36.89 后刷新）：`restorable_sets=3`、`restore_points=4`（v0.36.85 image_missing 不算）、`valid_bytes` 约 46 MB、`invalid_sets=0`、`legacy_files=57`、`legacy_bytes=780,820,480`、`scheduler_installed=false`、`over_budget=false`。
- 容器：`kanjia:v0.36.89 sha256:a23ed32e… restarts=0 started=2026-12-24T08:45:09Z health=healthy`；`/vol5` 1000 GB 总量、81.7 GB 已用、914.4 GB 可用（9%）。
- 观测窗口（部署后 31 分钟）`docker logs --since 07:42:01Z`：ERROR 2 条（均为截图机切页导致的 `GET /api/persons 500`，见 KJ-R65-011）、WARN 165 条（绝大多数是切页取消请求的 `auth: validate failed ... context canceled` 与截图关闭实时流的 ffmpeg `reason=client`），panic 0。
- 真实检测器事件（LAB）：**LAB 通过（NOT_PROD_VERIFIED）**：20 分钟观察（1200.0 s），真实检测器 27 事件，8 项检查全过、0 failed、0 skipped；`expected_passes=30`、`expected_passes_effective=26`（检测器盲区 133.044 s：重连后首个 flowing state 之前）、`observed_events=27`、`events_per_expected_pass=0.9`、`events_finalized=27`；`same_frame_confirmed=3`（其余为 `motion_nearby`/`unverified`，产品按离散阈值决策，不伪造确认）、`clip_partial_explained_by_gap=1`；断源 6.724 s 内 0 事件、空场景 26.0 s 内 0 事件、重连后新目标 pass 产生新事件（`reconnect_to_event_observed_ms=124014`）；每事件 JSON 见 `runs/r65/events-lab.json`。

## 四、生产部署与回滚证据

- **部署前**（`runs/r65/deploy-baseline.json`，2026-12-24 15:40:58 CST）：prev v0.36.87 `sha256:55e871cf…`，prev binary `dfc52ebc…`；备份 `bk-20261224-154050-v0.36.87` restore_ready=true；计数 cameras 5 / lenses 6 / segments 5643 / events 26072 / persons 3 / faces 32 / labels 3；存储身份 root `/vol5/1000/kanjia/data/recordings`、fstype btrfs。
- **首次部署 v0.36.88**（`runs/r65/deploy88.py`，2026-12-24T07:42:01Z）：上传 tar 到 `/tmp/kanjia-image-v0.36.88.tar`，远端 sha256sum 校验、`docker load`、`KANJIA_TAG=v0.36.88`、compose up；镜像 `sha256:65ee3832…`。
- **第二次部署 v0.36.89**（`runs/r65/deploy89.py`，2026-12-24T08:45:09Z）：同一流程，tar sha256 `10ec43e614bb…`，镜像 `sha256:a23ed32e…`，in-image binary `1707a53d…`；部署前 guard pre 0 failures、新备份 `bk-20261224-164401-v0.36.88`（age_ms=4867）；部署后 guard post 0 failures（版本 v0.36.89 c62466b、restarts 0、cameras 5→5、persons 3→3、faces 32→32、labels 3→3、segments 5654、clip files 24557/24557 missing 0、coverage parity 一致、no new ERROR）。
- **v0.36.88 部署后 guard**（`runs/r65/guard.py post`）：0 failures；运行 v0.36.88（f116c7e）linux/amd64 go1.26.12；restarts 0；cameras 5→5、persons 3→3、faces 32→32、labels 3→3、segments 5643；lens PASS_IDLE（AI target idle，pre-buffer ~13.5–14.9 s）；clip pending=0 total=24531；clip 文件核对 24531/24531、missing 0；coverage parity PASS（candidates=15 eligible=15 matched_impl_batches=17 diverged=0）；无新 ERROR。
- **回滚**：主机保留 v0.36.87 镜像（`sha256:55e871cf…`）与 `KANJIA_TAG` 切换方式；回滚前已有部署前一致性备份（VACUUM INTO 走 housekeeping backup）。
- **数据安全**：本轮未删除任何真实录像/事件/人物/配置；57 个 legacy 备份未动；未做生产故障注入或删除注入。

## 五、本地 LAB 与集成验收

- **本地全量测试**：`docker golang:1.26-bookworm` 下 `go test -count=1 ./...` → 36 ok / 0 FAIL（`runs/r65/gate-full2.log`）；`test_production_housekeeping.py` 59 OK（3 skipped）、`test_deploy_guard.py` 72 OK；`check_js_syntax.py` 27 文件 0 错；`check_encoding.py` 1014 文件 0 错；`check_secrets.py --staged` 干净。
- **continuity LAB**（`runs/r65/continuity.json`，最终轮 16:02:55，27/27 checks，0 failed，0 skipped）：两路真实源，停 1 路另一路继续；`stop_to_no_source_frames_state_ms=35,948`、`start_to_first_flowing_state_ms=59,555`、`start_to_first_frame_ms=59,769`、`start_to_new_segment_indexed_observed_ms=120,958`、`restart_to_new_segment_indexed_observed_ms=70,427`、`start_to_ui_playable_ms=130,414`；UI 播放 currentTime≥1s、HTTP Range 206。
- **events LAB**（20 分钟，真实检测器）：**LAB 通过（NOT_PROD_VERIFIED）**：20 分钟观察（1200.0 s），真实检测器 27 事件，8 项检查全过、0 failed、0 skipped；`expected_passes=30`、`expected_passes_effective=26`（检测器盲区 133.044 s：重连后首个 flowing state 之前）、`observed_events=27`、`events_per_expected_pass=0.9`、`events_finalized=27`；`same_frame_confirmed=3`（其余为 `motion_nearby`/`unverified`，产品按离散阈值决策，不伪造确认）、`clip_partial_explained_by_gap=1`；断源 6.724 s 内 0 事件、空场景 26.0 s 内 0 事件、重连后新目标 pass 产生新事件（`reconnect_to_event_observed_ms=124014`）；每事件 JSON 见 `runs/r65/events-lab.json`。
- **封面验收扩展**（`scripts/testing/event_cover_accept.py`）：pre 元数据快照 + 字节 sha256；apply 后 `thumb_hash` 等于字节 sha256；undo 后全量元数据与字节哈希一致；独立 PTS 匹配的 ffmpeg 解码对照（含负对照）；390×844 / 320×568 滚动与 Tab 可达；可选 `--lab-shots`。
- **Rust**：无新迁移；cover_score 协议 3 保持；Go-vs-Rust 同工作负载基准 **NOT_MEASURED**。

## 六、生产巡检发现（详见 AUDIT-ROUND-65.md）

- **KJ-R65-009（P2，OBSERVED）**：生产 `record_mode=ai_targets`，30–100 s 段间空隙多数是策略闲置；部署后 gaps 归因以 unknown 为主（每镜头 1 段 `camera_offline_overlap`），lens-states 中 `stream_available` reason `idle_by_mode` 与 `recording` 交替，归因正确但历史未补记。
- **KJ-R65-010（P2，OBSERVING）**：LAB 断源后重连到流恢复约 60 s（首轮 86 s）；无固定 SLA。
- **KJ-R65-011（P3，OPEN）**：客户端中途取消请求时 `GET /api/persons` 返回 500 并打 ERROR（部署后 31 分钟仅此 2 条 ERROR）；`handleListPersons` 把 `context canceled` 当 500；无数据影响。
- 历史条目（R53–R64）沿用并更新，见登记册。

## 七、已知限制与未验证

- **NOT_PROD_VERIFIED**：AI_TARGET 前录修复的自然样本；封面「触发同帧已确认」自然样本；真实检测器事件 20 分钟 LAB 为小样本。
- **NOT_RUN**：生产删除注入、卷故障/换盘故障注入（红线）；Go-vs-Rust 同工作负载基准（NOT_MEASURED）。
- **PARTIAL**：lens state 历史数据未回填（只有部署后行）；`ListLensStateEvents` 窗口内 >1000 条时可能截断；`PrerollMax` 16 MB 仍截断高码率；重连清环但 AI tracker 未重置；解码时钟与到达 PTS 偏移。
- 主机无自动维护定时器（`scheduler_installed=false`），`next_run_estimated_ms` 仅为估算。

## 八、交付物（docs/audits/round-65/，共 7 项）

1. `GITHUB-REVIEW-ROUND-65.md`
2. `ROUND-65-REPORT.md`（本文件，末尾唯一 `NEW SESSION HANDOFF`）
3. `ui-recording-continuity-event-cover-storage-round-65.json`
4. `AUDIT-ROUND-65.md`
5. `UI-UX-ROUND-65.md`
6. `KANJIA-UI-ROUND-65-v0.36.89.zip`（BEFORE 28 张 + AFTER 29 张，生产 v0.36.87 → v0.36.89）
7. `CODE-REVIEW-PACK-ROUND-65.zip`

## NEW SESSION HANDOFF

### 仓库与版本

- repo `https://github.com/slowalker-uhi/kanjia`，分支 `main`；产品 SHA `c62466b061d13d4a6f4334239cdcfc3818c2ad0a`（tag `v0.36.89`）；本轮提交 `2873456`、`2abf285`、`6b2f952`、`7403371`、`46209a7`、`f116c7e`（v0.36.88）、`5bc9f8d`（集成脚本）、`db82006`（320px 封面图片修复）、`c62466b`（文档/变更记录）。
- 未提交工作：无（提交后核对 `git status`）；未推送：无。

### 生产

- 实例：`http://192.168.50.20:8600/`（Docker 容器 `kanjia`，fnOS 主机，EasyTier 组网；ssh 22，用户 nick，口令从 `~/.kanjia/prod.env` 读）。
- 当前版本 v0.36.89，镜像 `sha256:a23ed32e…`，启动 2026-12-24T08:45:09Z，restarts 0，healthy；回滚 v0.36.88 `sha256:65ee3832…` / v0.36.87 `sha256:55e871cf…`；数据 `/vol5/1000/kanjia`（recordings 29.96 GB、clips 30.97 GB、thumbs 2.86 GB、backups 0.81 GB、models 0.68 GB；/vol5 914 GB 可用）。
- 核对方法：`curl /api/version`、`docker inspect kanjia`、`docker logs --since <time> kanjia | grep ERROR`、`scripts/deploy_guard.py post --baseline <本机基线>`、`runs/r65/hk.py status`（上传 `scripts/production_housekeeping.py` 到 /tmp 运行 status）。

### CI / Release / Integration

- CI `51551000326` success（7493c68，4/4 jobs）；`51549716017` success（d35f1d1）；`51547557073` failure（c62466b，rust job Docker Hub oauth 瞬时失败）；Release `51547557122` success（7 资产）；上一版 CI `51535445128` / Release `51537316505`（f116c7e，v0.36.88）；Integration：`51551060522`（7493c68）success（wall + continuity；continuity 27/27、events LAB 8/8、NOT_PROD_VERIFIED）。
- 文档提交：aa6e125f5ec503be0d923cdba4cb09a7e9800b51（CI `51556708327`）。

### 架构与数据流

- Go + SQLite + FFmpeg + ONNX；前端 `internal/web/dist` 原生 ES 模块无打包器；Rust `crates/kanjia-media-core` 可选 helper（cover_score 协议 3，本轮未改）。
- 新增：`lens_state_events` 表（`internal/store/lens_state.go`）；runtime `lensStateTracker`（5s 采样，仅状态变化落库）；`GET /api/recordings/gaps`、`GET /api/diagnostics/lens-states`；`internal/web/dist/assets/js/lensstate.js`；回放缺口带/键盘列表/详情；相机页最近中断行；事件详情 raw 分段与两按钮；封面 provenance 列 `thumb_hash`/`thumb_rev`/`thumb_cur_evidence`。
- 存储生命周期：`internal/store/segment_lifecycle.go`（`DropMissingSegment`/`MarkSegmentArchivedSafe`/`MoveSegmentPathSafe`）+ `segment_delete_safety.go`（roots/verify）+ `segment_delete.go`（状态机 + 恢复）+ `segment_delete_rename_linux.go`；`Store.segGate` 统一 gate。
- 兼容：只加表/加列/加索引（`segment_deletes.meta`、`events.thumb_*`、`lens_state_events`）；旧库启动 ALTER 兼容；旧 journal 只读保留。

### 环境与约束

- 本机 Windows，`py -3` 3.12.10，Node v24.21.0，Docker Desktop；无本地 Go/Rust，Go 门禁走 `docker run --rm -v 'C:/Users/nick/Documents/micamera/kanjia:/src' -v 'C:/Users/nick/Documents/micamera/.gocache-r42:/gomodcache' -w /src -e GOCACHE=/gomodcache/build -e GOMODCACHE=/gomodcache/mod golang:1.26-bookworm sh /src/runs/r65/gate_full.sh`（后台 >120s）。
- 云 CI 优先（GitHub-hosted runner）；不得注册 self-hosted runner；DNS fake-IP 阻断时用公共 DNS 覆盖，不 `-k`。
- 资源预算：CPU ≤4 核、内存 ≤6 GiB、容器 ≤6、测试录像 ≤5 GB、单次媒体实验 ≤30 分钟；`docker system prune -a` / `volume prune` 禁止。
- 凭据不得进仓库/日志/argv/报告；生产写入前需一致性备份（VACUUM INTO）与回滚方案。

### 未决问题

- KJ-R65-009（ai_targets 策略闲置，待所有者确认是否要更连续录制）；KJ-R65-010（重连 ~60 s 退避）；KJ-R65-011（context canceled → 500 日志噪声）；57 个 legacy 备份（780,820,480 B）待所有者决定；主机无自动维护定时器。
- 待观察：前录修复自然样本、封面同帧确认自然样本、lens state 长窗口数据量（30 天/10000 行上限）。

### 下一轮建议

- 生产自然样本验证（AI_TARGET 前录、触发同帧封面）；如需要，安装真实 systemd timer/cron 跑 housekeeping；做一次有限的 Go-vs-Rust 同工作负载基准；`/api/persons` context canceled 的 500 语义与日志降噪；`ListLensStateEvents` 分页/索引优化。

### 保护资产

- 真实录像 / 事件 / 人物库 / 人脸 / 人工标注 / 用户配置；57 个 legacy 备份；v0.36.87 回滚镜像；其他项目容器（fundana 等）未触碰。

### 新会话固定入口

1. 读 `AGENTS.md`、`docs/production-runbook.md`、`docs/audits/README.md`、本文件。
2. `git status` / `git log -3` / `git ls-remote origin main`；`gh release view v0.36.89`；`gh run list --limit 5`。
3. 生产只读基线：`curl /api/version`、`docker inspect kanjia`、`docker logs --since <部署时间> kanjia | grep -c ERROR`。
4. 读实际源码与 `runs/r65/` 证据；新轮次先读任务书再动手。
