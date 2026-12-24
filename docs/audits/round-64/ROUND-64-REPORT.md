# Round 64 — 同帧触发封面、原始录像状态、删除恢复与有界存储治理

- 日期：2026-12-24（Asia/Shanghai）
- 产品版本：**v0.36.87**（commit `764c5a1cc01212e471157f4a1a1e94b4af197683`，tag `v0.36.87`）
- 生产镜像：`sha256:55e871cfcbc313662e1f62f97bfb7b676ec94555f5f7d6840cdd88bd0663f886`，启动 2026-12-24T04:30:37Z，restarts 0
- 回滚：v0.36.86（`sha256:570506d14a6133f0574013d03f1f9e9a26ae3553e80272df0c946bd420f6fb78`，主机保留）
- 备份：部署前 `deploy_guard pre --backup` 通过；已验证自动备份集 `bk-20261224-093851-v0.36.86` 在 30 天内，按规则跳过新备份（不是失败）
- CI：`51507725745` success（764c5a1）；Release：`51508843813` success（7 资产）；Integration：`51508884780` success（764c5a1）
- 文档提交：`7350f5bf743615d16c3123f414cc68fed4375f24`（CI `51512399126`）

## 一、用户成果表

| 实际用户问题 | 旧行为（v0.36.86） | 新行为（v0.36.87） | 页面入口 | 生产验证 | 仍有限制 |
| --- | --- | --- | --- | --- | --- |
| 事件封面不是「发生那一刻」的画面，确认运动的事件也要等事后找帧 | 触发帧只写缩略图、无质量语义；自动封面等候选解码，`motion_confirmed` 没有封面标签 | 确认运动事件在创建事件时一次写入同帧证据：`thumb_quality=motion_confirmed`、`thumb_source=trigger_frame`、`thumb_evidence`（质量、来源帧号/时间、JPEG sha256、grid、changed/connected）；候选发布不再清空 verify 字段 | 事件列表卡片徽标「确认移动」→ 详情「当前封面为触发时刻的已确认运动画面。」 | **LAB/CI 通过**（event 203：哈希与录像帧一致；integration 新步骤 success）；**生产 NOT_PROD_VERIFIED**：部署后 5 个新事件里无 `confirmed_motion` 自然样本（现有 3 个 `motion_confirmed` 是部署前事件，`thumb_evidence` 为空） | 自然样本需白天活动观察；不降门限伪造命中 |
| 原始录像状态与原因说不清：缺字段时一律显示「录像已关闭」 | `rawState`/`rawReason` 依赖 `coverage` 子对象；`blocked` 无原因时兜底「录像已关闭」 | 顶层 `raw_media_state`/`raw_reason_code` 与 `coverage` 镜像；`blocked`+原因未知显示「原始录像未保留（原因未知）」，`unknown` 显示「原始录像状态未知」；摄像头离线窗口内缺口归因 `camera_offline`「摄像头离线期间没有画面」 | 事件卡片/详情原始录像标签与缺口原因 | **PROD_VERIFIED**：生产 300 事件顶层与 coverage 一致（294 available / 6 partial，全部带原因 `ok`/`partial`）；事件 25963 真实缺口 `pre_roll_missing` 3388 ms 逐事件可读；离线告警 63/64 对应窗口 | 结构性前录缺口（KJ-R53-006）未消除：只解释、不伪造 |
| 删除录像怕崩溃后丢文件或索引对不上 | 删除日志与索引 DELETE 同事务，unlink 后崩溃无记录；恢复只在每小时 tick | 持久状态机 intent → 原子改名隔离 `.kjdel-<id>` → 事务删索引 → 删隔离文件；启动即恢复未完成删除（`Start` 内 30s 超时）；身份不足的老日志只读保留；保护/未闭合/不存在回滚 | 相机 → 删除录像（受保护 409） | **单测**：崩溃阶段矩阵 8 项 + 旧测试全过；生产未做删除注入 | 生产真实删除未实测；属破坏性操作 |
| 录像卷身份读失败被当成「首次见到」，暂停屏障不严 | `load` 错误等同缺失、`save` 静默；`Write` 先查 paused 再拿锁，与 `SetPaused` 竞争 | 卷身份四态（missing/ok/corrupt/unreadable）fail closed：缺失保存失败、损坏/不可读都暂停+告警；`recorder.writeMu` 读写锁 + 暂停前独占，暂停后不落盘 | 设置 → 录像与存储容量提示；告警 | **单测**（store/runtime/recorder 全量通过） | 生产未做换盘/故障注入 |
| 设置页「本项目占用与维护」字段缺、缺失当 0、计划估算冒充已释放 | Go struct 丢 `rollback_known`/`invalid_sets`/`valid_bytes`/`max_age_days`/`safe_cleanable_bytes`；`settings.js` 用 `|| 0`；无计划轮转、无周期 schedule | 宿主摘要 schema 1 完整字段 + 严格校验（类型/范围/未来时间/长度），缺失一律 `null`→「未知」；卡片新增回滚状态、可恢复自动备份 N/3、有效/无效/旧格式、最近有效备份、保护与预算、计划估算 vs 最近实测释放、维护计划与新鲜度；Docker 显示大小 ≠ 实际回收写明 | 设置 → 录像与存储 →「本项目占用与维护」 | **PROD_VERIFIED**：生产摘要 ok、回滚已确认、2/3 组、计划估算 594,542,592 B → apply 实测 594,542,592 B、delta 0；4 张卡片截图 0 溢出；LAB 5 状态夹具 | 卷 `data-volume` 可用空间 apply 后反而 −225,280 B（DockerRootDir 不在该卷）→ 页面只写「逻辑项字节/实测释放」，不宣称物理回收 |
| 清理脚本可能删错镜像/备份，锁不硬 | 镜像 ID 混 sha256:/全量/短 ID；只保最新；近期 3 套挤占 6 GiB；O_EXCL+PID 锁有竞态；verify 只比字符串 | 统一完整 ID 比较；保护 ≥2 套完整恢复点 + 最新 + pinned + 回滚；超 6 GiB 标 `over_budget` 不删；真实 `flock`；apply 逐项重查；严格备份校验；计划文件轮转；`deploy_guard` 共用备份入口 | 运维脚本 `scripts/production_housekeeping.py` | **PROD_VERIFIED**：plan 仅 1 项（v0.36.85 镜像）→ apply 删除 1 镜像 594,542,592 B → verify ok、auto_sets 2、invalid 0、rollback_known true | 57 个 legacy `kanjia-*.db`（780,820,480 B）按规则保留，需所有者决定 |
| 自动封面/手动候选质量判定不一致 | Go 侧独立阈值 + Rust 0.01 容差跨边界；候选按请求 ms 采样，clip 无 prev | Rust cover_score 协议 3：离散阈值（changed≥10、region≥5、score_hundredths>1000），输出 quality/eligible/abstain；自动与手动共用同一规则；候选 raw 行带真实 PTS/estimated，clip 采样含 prev；`/api/system` 暴露 `cover_score` 统计 | 事件详情 → 寻找运动画面 → 设为事件封面 / 撤销更换 | **LAB/CI**：6 候选、apply 改封面（`thumb_manual=true`、`thumb_source=raw_anchor`）、undo 恢复（`thumb_source=trigger_frame`）；生产 counters：protocol 3、adopted 4、diverged 0、fallback 0、last_shadow matched | Rust 加速比 NOT_MEASURED |
| 云端没有真实媒体的自动封面 E2E 与存储卡片验收 | integration 只有墙/布局/页面冒烟 | 新增 `event_cover_accept.py`（A2 真实检测→同帧封面→短片/原始录像→UI；B1 raw 状态与回放；apply/undo）与 `storage_card_accept.py`（C2 卡片 5 状态） | GitHub Actions integration | **CI 运行确认**：51508884780 success，两步骤均 success | 真实摄像头自然样本仍靠生产观察 |

## 二、P0 门禁（KJ-R64-001..004、008）

- 001 删除状态机：`internal/store/segment_delete.go` 新增 581 行；`DeleteSegmentSafe` 顺序 commit intent → `os.Rename` 隔离 → `quarantined` → 单写事务（重查 closed/保护、DELETE segments、`indexed`）→ `os.Remove(quarantine)` → `CompleteSegmentDelete`；拒绝路径（`ErrSegmentProtected`/`ErrNotFound`/`ErrSegmentOpen`）走 restore。启动恢复 `RecoverSegmentDeletes(ctx, roots)` 处理 intent/quarantined/indexed 三态；`segmentDeleteIdentityKnown` 要求 state/dev/lens/end>start/quarantine 齐全，老日志只读保留；路径必须落在 recordings/archive 根内。
- 002 housekeeping 保护：`production_housekeeping.py` 统一完整镜像 ID（`image_hex`/`canonical_image_id`/`same_image`），`backup_protection` 保护最新两套完整恢复点 + newest + pinned + 回滚镜像；超 `AUTO_BACKUP_MAX_BYTES`（6 GiB）置 `over_budget=true` + reason，不删除。
- 003 并发与校验：`_try_lock_fd`/`take_lock` 使用 OS flock；`cmd_apply` 每项重查身份/引用/保护集；`cmd_record_deploy` 持锁；`cmd_verify` 严格校验 inventory 与备份集；`deploy_guard.py` 改为上传并调用同一 `backup` 命令。
- 004 运行时：`runtime.Start()` 在 `storageReadyForCleanup()` 时调用恢复（30s 超时）；`capacitySafetyTick` 按卷状态三态处理（缺失保存失败/成功、损坏或不可读暂停+告警）；`volume_identity.go` 原子写（tmp+fsync+rename+dir fsync）；`recorder.Manager.writeMu` 读写锁，`SetPaused` 独占。
- 008 摘要契约：`handlers_housekeeping.go` 重写为指针字段 + `validateHousekeepingSummary`（schema=1、时间不晚于 now+1h、状态枚举、字节非负、parts≤16、字符串长度与换行限制、`freed_delta_bytes` 可为负）；前端 `settings.js` `hkCardHTML` 重写（未知显示「未知」）。

## 三、真实新事件统计（生产，只读）

探测时间 2026-12-24T04:44:28Z（部署后约 14 分钟），窗口 `since_ms=1798086637948`：

- 近 300 事件：`raw_status` full 293 / partial 7；顶层 `raw_media_state` available 293 / partial 7、`raw_reason_code` ok 293 / partial 7（与 `coverage` 完全一致）；`record_intent` evidence 270 / target 30。
- 封面：`thumb_quality` unverified 201 / target_present 30 / motion_nearby 66 / motion_confirmed 3（3 个均为部署前，`thumb_evidence` 为空）；`thumb_source` trigger_frame 234 / auto_cover 66；`thumb_verify_engine` go 231 / rust 66 / empty 3；`thumb_evidence` present 3 / empty 297。
- 部署后新事件 5 个（26072、26071、26070、26069、26068）：全部 `raw available/ok`、clip ready。26072（motion、`low_area_noise`、trigger_frame、go）`thumb_evidence` 哈希与当前封面一致；26070/26068 的 `auto_cover` 已替换封面，`thumb_evidence` 哈希与当前封面不一致（预期：证据记录的是触发帧，不是后来选的封面）；26071/26069 是 person 事件，无 `thumb_evidence`。
- `cover_score`：protocol 3、batches 4、rows 24、adopted 4、eligible 2、diverged 0、fallback 0、last_engine rust、last_shadow matched、abstains low_change 7 / previous_frame 14 / uncertain_present 1、latency_avg_us 2280。
- 只读覆盖审计（6000 事件扫描）：808 个 ended AI_TARGET 目标窗口，676 full / 132 partial，pre_missing 109，pre_missing_ms p95 5000 / max 5000，confirm_lag p50 2510 / p95 22782，raw full 794 / partial 14（部署前 806：674/132、raw 792/14）。

## 四、生产部署与回滚证据

- 前置：`deploy_guard.py pre --baseline runs/r64/deploy-baseline.json --backup` → 0 失败（data_dir、库完整性、存储身份、磁盘 852 GB 可用、cameras 5、segments 5739、上一镜像 `570506d14a61`）。
- 发布：release `51508843813` 成功；本地/远端 tar sha256 一致（`1471f752…0691`）；`docker load` 后镜像 `55e871cf…f886`；`.env` 备份后 `compose up -d`；容器 04:30:37Z 启动。
- 后置：`deploy_guard.py post` 0 失败；`-version` 输出 `v0.36.87 (764c5a1)`；二进制 sha256 与发布资产一致；cameras 5、persons 3、faces 32、labels 3；segments 5740；lenses 6 心跳；clip 24521/24521 存在；无新增 ERROR。
- 回滚：主机保留 v0.36.86 镜像 `570506d1…`；`hk record-deploy --current-id 55e871cf… --rollback-id 570506d1… --rollback-tag v0.36.86` 成功（`rollback_known=true`）。
- 存储清理（授权候选）：`hk plan` 1 项（v0.36.85 镜像，594,542,592 B，理由 current/rollback/unreferenced）→ `hk apply` ok、removed_images=1 → `hk verify` ok（actual_freed=planned、delta 0、safe_cleanable 0、auto_sets 2、invalid 0）。
- 清理后 `hk status`：images 2（v0.36.87 + v0.36.86，1,189,085,184 B）；backups auto_sets 2、valid_bytes 30,768,474、legacy 57 / 780,820,480 B、protected 2 / 30,768,474 B、over_budget false；project_usage 65,432,006,380 B（recordings 29.96 GB、clips 30.97 GB、thumbs 2.86 GB、backups 0.81 GB、models 0.68 GB…）；volume free 913,794,539,520 B（apply 前 913,794,764,800 B，−225,280 B：DockerRootDir 不在 data-volume，说明 freed_bytes 是逻辑项字节，不是物理回收）。
- 清理：本机 4 个 LAB 容器 + `kanjia:r64local` 镜像 + `runs/lab`（1.8 GB 合成数据）+ 本地 release tar（215 MB）；生产 `/tmp/kanjia-image-v0.36.87.tar` 与 `/tmp/production_housekeeping.py`；`docs/audits/round-63/` 本地移除（git 记录删除）。详见证据 JSON `cleanup`。

## 五、本地 LAB 与集成验收

- 本地 LAB（真实 ffmpeg 源 + 真实检测器，`kanjia:r64local`）：`event_cover_accept.py` ok=true，18 项全过（事件 203：`motion_confirmed`、`thumb_evidence` 哈希 = 封面文件哈希、卡片/详情文案、短片播放、6 候选、apply/undo、原始录像回放「已就绪」、无页面错误）；`storage_card_accept.py` ok=true（missing/ok/degraded/stale/old_schema 5 例）；`page_smoke.py` 7 路由 0 错误。
- 云端 integration `51508884780`（764c5a1）：六逻辑镜头墙验收、页面冒烟、布局扫描、新增 `event cover acceptance (A2 + B1 + apply/undo)` 与 `storage card acceptance (C2)` 均 success。
- Rust：`cargo test` lib 17 / cover_score 11 / fixtures 7 / mediaverify 5 / timeline 6 通过；Go Cover 18 + 全量 runtime 通过。
- 本地门禁：`go build ./...`、`go vet`（store/runtime/recorder/httpapi）、`go test -count=1 -p 2 ./...` 全过；`scripts/check_js_syntax.py` 27 文件 0 问题；`scripts/check_encoding.py` 996 文件 0 问题；`scripts/check_secrets.py --staged` 无发现。

## 六、生产巡检发现（详见 AUDIT-ROUND-64.md）

- **KJ-R64-010（P1，生产确认，OPEN/OBSERVING）**：两台摄像头 06:58:11–08:30:11 CST 同时离线（`camera_offline` 告警 id 63/64，状态码 2，count 185），室内段缺口 104 分钟（18736 结束 06:46:18 → 18739 开始 08:30:18），院子缺口 96 分钟（18738 → 18740）；窗口内 0 事件。容器 09:33:19 重建后旧容器日志不可得，根因未知。
- 其他历史条目状态更新见登记册（R58-005 → FIXED；R62-008/010/011/012 → FIXED；R63-004 → FIXED）。

## 七、已知限制与未验证

- 生产自然 `motion_confirmed` 同帧封面样本为 0（NOT_PROD_VERIFIED），需后续观察窗口。
- 生产上未对真实事件做封面 apply/undo（按设计只在 LAB/CI 做）；未做删除/换盘/断电故障注入。
- Rust 加速比 NOT_MEASURED；57 个 legacy 备份未清理（需所有者决定）。
- 部署后 `cover_score` 只有 4 批 24 行样本，`diverged 0` 只代表当前样本。
- 截图包中 BEFORE 缺 `cover-workbench-desktop`（采集脚本问题）与存储卡片特写；已在 UI 报告与 ZIP README 写明。
- 本地 LAB 证据里 `event-cover-local2.json` 有一处中文标签因采集脚本控制台编码变成乱码（`镜头`），已在源 JSON 与证据 JSON 中按页面实际文本修正并复跑构建。

## 八、交付物（docs/audits/round-64/，7 项）

1. `GITHUB-REVIEW-ROUND-64.md`
2. `ROUND-64-REPORT.md`（本文件）
3. `UI-UX-ROUND-64.md`
4. `AUDIT-ROUND-64.md`
5. `ui-event-cover-raw-recovery-storage-round-64.json`
6. `KANJIA-UI-ROUND-64-v0.36.87.zip`（不入库）
7. `CODE-REVIEW-PACK-ROUND-64.zip`

## NEW SESSION HANDOFF（Round 64 → 下一轮）

### 仓库与版本

- repo `https://github.com/slowalker-uhi/kanjia`，分支 `main`。
- 产品提交 `764c5a1cc01212e471157f4a1a1e94b4af197683`（tag `v0.36.87`）；写报告时 main == 该提交；文档提交 `7350f5bf743615d16c3123f414cc68fed4375f24`（CI `51512399126`）。
- 上一轮 `docs/audits/round-63/` 已从本地删除（git 历史可查）；本轮 `docs/audits/round-64/` 7 文件。
- 运行目录 `runs/r64/`（脚本、probe-after.json、audit-after.json、hk-*.json、deploy-baseline.json、shots-before/after、release87 的 manifest 与 sha）。

### 生产

- 容器 `kanjia` 运行 v0.36.87，镜像 `sha256:55e871cf…f886`，启动 2026-12-24T04:30:37Z，restarts 0。
- 回滚镜像：v0.36.86 `sha256:570506d1…fb78`（主机保留）；hk `record-deploy` 已写入当前/回滚。
- 数据卷：总 1,000,047,902,720 B、可用 913,794,539,520 B；项目占用约 65.4 GB（recordings 29.96 / clips 30.97 / thumbs 2.86 / backups 0.81 / models 0.68 GB）。
- 备份：自动集 2 套（`bk-20261223-223535-v0.36.85`、`bk-20261224-093851-v0.36.86`，valid_bytes 30,768,474），57 个 legacy `kanjia-*.db`（780,820,480 B）保留未动；`safe_cleanable_bytes=0`。
- 维护脚本：`scripts/production_housekeeping.py` 上传到宿主 `/tmp` 执行（`runs/r64/hk.py`），部署前后用 `scripts/deploy_guard.py`；`runs/r64/guard.py` 封装。
- 访问：`~/.kanjia/prod.env`（`KANJIA_HOST`/`KANJIA_USER`/`KANJIA_SSH_PASS`）+ `runs/r63/nas.py`（`_ssh` 封装）；Web 凭据在 `kanjia-access.txt`（不入库）。
- 观察项：KJ-R64-010 双摄像头离线（根因未知）；生产自然 `motion_confirmed` 样本。

### CI / Release / 集成

- v0.36.87：CI `51507725745` success；release `51508843813` success（7 资产：tar 215,000,064 B sha256 `1471f752…0691`、manifest、kanjiad、helper 及 sha）；integration `51508884780` success（764c5a1）；`51507340514`（8294406）success；`51506071638`（ae7fd64）早期失败。
- 文档提交 CI：`51512399126`。

### 架构与数据流（本轮相关）

- 事件创建：检测器 → `motion.go` `recordMotionEvent` → `writeThumbResult` → `triggerThumbQuality`/`motionThumbEvidence` → `InsertEvent`（含 `thumb_evidence`）→ `PublishEventThumbCandidate`（不再清 verify 字段）。
- 原始录像状态：`internal/httpapi/event_coverage.go` `annotateEventMedia` → `covinput.Build` → `rawMediaContract`（写 `coverage` 与顶层 `raw_media_state`/`raw_reason_code`）→ `annotateOutageGaps`（查 `alerts` `camera_offline` 窗口归因）。
- 删除：`internal/store/segment_delete.go` 状态机 + `runtime.Start` 恢复 + `capacitySafetyTick` 卷身份 fail-closed + `recorder.writeMu`。
- 存储治理：宿主 `production_housekeeping.py`（inventory/plan/apply/verify/backup/record-deploy/status，flock，schema 1 摘要）→ `GET /api/maintenance/housekeeping`（Go 严格校验）→ `settings.js` `hkCardHTML`。
- Rust：`crates/kanjia-media-core` `cover_score` 协议 3（`COVER_SCORE_PROTOCOL=3`，离散阈值）；Go `cover_candidates.go`/`auto_cover.go` 统一 `Eligible && ScoreHundredths`；Rust 仍为可选加速层，Go 保留同语义回退。
- 兼容：`events` 只加列 `thumb_evidence`（默认空串）与 `segment_deletes` 新列，旧库自动 ALTER；旧摘要缺字段在 Go 输出 `null`，UI 显示「未知」。

### 环境与约束

- 本机 Windows；`py -3` 3.12、node v24、Docker Desktop；无本地 Go/Rust，用 `docker run golang:1.26-bookworm` / `rust:1.100.1-bookworm`。
- 资源预算：≤4 核 / ≤6 GiB / ≤6 容器 / 测试录像 ≤5 GB / 本轮新增磁盘 ≤10 GB / 临时 worktree ≤1。
- 生产写入需一致备份（`VACUUM INTO` 或本轮 `backup` 校验集）+ 回滚；禁止删除真实录像/事件/人脸/配置；凭据不入仓库/日志/报告；报告不写内网地址/口令（用 `HOST`/`TARGET`/`REDACTED`）。
- 本机 DNS 假 IP 需用公共 DNS；TLS 不跳过校验。

### 未决问题（详见 AUDIT-ROUND-64.md）

- KJ-R64-010（P1，生产确认，OPEN/OBSERVING）：双摄像头离线 1h33m，录像缺口 96–104 分钟，根因未知。
- KJ-R53-006（OPEN/OBSERVING）：前录缺口结构性存在（109 pre_missing / 808 目标窗口）。
- KJ-R64-005 生产自然样本 NOT_PROD_VERIFIED；KJ-R64-006 Rust 基准 NOT_MEASURED。
- 57 个 legacy 备份清理待所有者决定；KJ-R62-004（封面 job 目录/TTL/并发）仍 PARTIAL。

### 下一轮建议

1. 观察 v0.36.87 自然 `confirmed_motion` 事件：验证 `thumb_evidence` 与 `motion_confirmed` 封面命中，以及 `raw_media_state`/`raw_reason_code` 与 `camera_offline` 归因。
2. 查 KJ-R64-010 根因：摄像头/网络/供电侧（只读，不做破坏性注入），补离线告警与恢复证据。
3. 若需要：为 legacy 备份给出所有者确认后的清理流程（当前仅台账）。
4. 打开下一轮前先读 `AGENTS.md` §13 与 `docs/audits/README.md`，按固定入口核对 git/prod/CI。

### 保护资产

- 真实录像、短片、缩略图、数据库、人物库、人脸、事件、配置、历史备份（legacy 与自动集）。
- 当前镜像 v0.36.87 + 回滚镜像 v0.36.86。
- round-64 审计文件与 UI ZIP（所有者收到前不删）。
