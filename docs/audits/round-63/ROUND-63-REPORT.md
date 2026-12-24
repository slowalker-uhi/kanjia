# Round 63 — 触发帧封面、删除安全与生产存储治理

- 日期：2026-12-24（Asia/Shanghai）
- 产品版本：**v0.36.86**（commit `6d6b89b`，tag `v0.36.86`）
- 部署镜像：`sha256:570506d14a6133f0574013d03f1f9e9a26ae3553e80272df0c946bd420f6fb78`，启动 2026-12-24T01:33:19Z，restarts 0
- 回滚：v0.36.85（镜像 `ad17f8fd3cf8`，commit `4b7f17d`）
- 生产备份：`kanjia-20261224-093157.db`（guard pre）；自动备份集 `bk-20261224-093851-v0.36.86`（manifest/DB sha256/config sha256/integrity 均校验通过）
- 文档更新：`5a1abdb`（housekeeping 校验修复：sqlite immutable 打开、容忍空 wal/shm 旁文件；产品二进制不变）
- CI：`51481368580` 成功；Release：`51481358428` 成功（v0.36.86，7 资产）；`5a1abdb` CI `51485730160` 成功

## 一、用户成果表

| 实际用户问题 | 旧行为（v0.36.85） | 新行为（v0.36.86） | 页面入口 | 生产验证 | 仍有限制 |
| --- | --- | --- | --- | --- | --- |
| 自动封面仍以“事后找帧”为主，触发帧本身没有质量语义 | 自动封面只依赖候选采样；触发帧一律 `unverified` 或 `target_present`；`motion_confirmed` 无标签 | 同帧运动确认（`motion_confirmed`）直接快速发布触发帧（不等待候选解码）；自动/手动候选继续走 Rust 评分；标签区分“已确认运动（触发帧）”/“局部运动证据（启发式）” | 事件列表 → 详情 → 当前封面 / 寻找运动画面 | 自动候选自然命中 **PROD_VERIFIED**：近 120 条事件 `auto_cover` 29 / `trigger_frame` 91（`motion_nearby` 29）；手动工作台 Rust 采用 **PROD_VERIFIED**（事件 26009：`engine=rust`、`shadow=matched`、6 候选、应用/撤销 200、`thumb_manual=true`） | 触发帧快路径 **NOT_PROD_VERIFIED**：观察窗口内无 `confirmed_motion` 自然事件（`motion_confirmed_events=0`），需要真实白天活动样本 |
| 生产清理脚本的备份“看起来有效”其实未校验；回滚靠 tag 字符串最大值；计划不重校验 | `backup_sets()` 只查 manifest 字段；rollback 取 `max(tag)`；plan 只数数量；锁 30 分钟可盲抢 | 备份校验目录/文件/大小/真实 SHA-256/DB integrity_check/config sha256；回滚来自 `maintenance/housekeeping/rollback.json`（`record-deploy`）；计划保护 newest/age/byte cap/pinned/当前与回滚；应用前逐项重校验；锁带 pid 存活检查；sqlite 以 `immutable=1` 校验 | 运维脚本 `scripts/production_housekeeping.py`（inventory/plan/apply/verify/backup） | **PROD_VERIFIED**：旧 `bk-20261223-223535-v0.36.85` 因 DB 旁文件被判无效并修复（空 wal/shm 容忍）；新备份 `bk-20261224-093851-v0.36.86` 校验通过；`verify` status=ok、auto_sets=2、invalid=0、rollback_known=true；应用清理删除 v0.36.84 镜像释放 594,542,592 B（567.0 MiB） | 57 个 legacy `kanjia-*.db`（780,820,480 B）按规则保留未动；无真实故障注入 |
| 删除保护与事件竞态（R62-005 遗留） | 保护窗口为 CASE 取其一；删除与新建事件可竞争；unlink 失败无日志 | 保护窗口 = 事件本体 ∪ 策略窗口 ∪ 证据窗口；单写事务内重读+并集校验+`segment_deletes` 日志+同事务 unlink+提交；启动/每小时恢复未完成删除；卷设备/挂载点身份持久化，冷启动缺失或变化即暂停新录像 | 相机 → 删除录像（受保护 409） | 单测 + 完整 Go 测试通过；生产 guard 0 失败（未做生产破坏性删除） | 仅 LAB/单测验证，无生产真实删除实测 |
| 设置页看不到项目真实占用与维护状态 | 仅显示文件系统容量与录像索引大小 | 「本项目占用与维护」卡片：本项目已知占用分类（录像/短片/缩略图/数据库/缓存/备份/模型/日志/Docker/其他）、Kanjia 镜像数（当前/回滚）、自动备份组数与上限、最近一次安全清理（释放/删镜像/删备份/临时包）、统计时间与状态 | 设置 → 录像与存储 →「本项目占用与维护」 | **PROD_VERIFIED**：截图显示 61.2 GiB、2 个镜像（当前 v0.36.86 / 回滚 v0.36.85）、自动备份 2/3 组、最近清理 2026/12/24 09:39:29 ok 释放 567.0 MiB 删镜像 1；桌面/390/320 溢出 0 | 摘要依赖宿主脚本生成（每轮部署后由维护流程刷新），页面只读 |

## 二、A：触发帧优先的自动封面

- `internal/runtime/auto_cover.go`：
  - 新增触发帧快路径：事件 `motion_quality == "confirmed_motion"` 且触发帧文件存在可读时，直接以 `PublishEventThumbCandidate` 发布（`Source=trigger_frame`、`Quality="motion_confirmed"`、`FrameMS` 取事件触发帧时间），随后 `publishEvent`/`notifyEvent`，不等待候选解码。
  - 已 `motion_confirmed` 的封面不再被后续流程覆盖；`thumb_manual` 仍跳过。
  - 自动候选仍走：延迟 1500ms、最多 2 次尝试（重试 20s）、25s 超时；选 `localized_current + present=current + motion_nearby + score>10`；短片 ready 时由 `clipcapture.go` 重置尝试并重新调度。
- `internal/web/dist/assets/js/views/events.js`：`coverQualityText` 增加 `motion_confirmed → 已确认运动（触发帧）`；详情提示补充 `motion_confirmed` 说明。
- 生产观察（`runs/r63/probe-after.json`，2026-12-24T01:43:31Z，v0.36.86）：
  - 近 120 事件：`thumb_source` `trigger_frame` 91 / `auto_cover` 29；`thumb_quality` `target_present` 18 / `motion_nearby` 29 / `unverified` 73；`motion_quality` `confirmed_motion` 20（但无对应 `motion_confirmed` 封面）→ 快路径在观察窗口内未命中，`motion_confirmed_events=0`，**NOT_PROD_VERIFIED**。
  - 事件 26009（motion，`static_suspect`，封面 `auto_cover`/`motion_nearby`）封面候选任务：创建 202 → ready；`engine=rust`、`shadow=matched`、6 候选；推荐 index 1（`motion_nearby`、score 11.37、present=current）；应用 200（`thumb_changed=true`、`thumb_manual=true`）；撤销 200（恢复自动封面路径；`updated_ms` 变化导致严格 `undo_restored=false`）。

## 三、B：删除安全与容量保护

- 保护并集（`internal/store/cameras.go`）：`protectionUnionSQL` 用 `UNION ALL` 合并 事件本体 `start_ms..end_ms`、策略窗口 `first_seen_ms-policy_pre_ms .. last_confirm_ms+policy_post_ms`、证据窗口 `evidence_from_ms..evidence_to_ms`；`EventProtection` 与删除校验共用同一 SQL。
- 删除事务：`DeleteSegmentSafe` 在单写事务内重读 segment、并集校验（命中 → `ErrSegmentProtected`）、写入 `segment_deletes` 日志（path/segment_id/lens_id/start_ms/end_ms/dev/reason/created_ms）、同事务 unlink 文件、删除行、清除日志、提交；`ErrSegmentOpen` 拒绝未闭合段。
- 崩溃恢复：`PendingSegmentDeletes` + `CompleteSegmentDelete`；`runtime.recoverPendingSegmentDeletes` 在启动后与每小时执行，重校验根路径、段存在性（非 ErrNotFound 失败闭合）、保护并集、设备一致后再 unlink；`removeSegment` 改为仅调 `DeleteSegmentSafe`。
- 卷身份：`internal/runtime/volume_identity.go` 将 `{Dev, Mount}` 持久化到 `data_dir/data/recording_volume.json`；`capacitySafetyTick` 用持久化身份比较（设备/挂载点未知、不匹配 → 暂停新录像并告警；首次观测保存身份）；`disk_linux.go` 增加 `/proc/self/mountinfo` 最长前缀解析，`disk_other.go` 提供非 Linux 桩。
- 测试：`internal/store/delete_safe_test.go`（真实临时文件、待处理日志恢复、保护并集拒绝、事务日志写入）、`event_protection_test.go`（5 个并集窗口）；完整 `go test -count=1 -p 2 ./...` 全部通过（`runs/r63/fulltest.log`：BUILD_OK / VET_OK / ALL_DONE）。

## 四、C：生产空间治理与设置页卡片

- `scripts/production_housekeeping.py`（本轮重写）：
  - `inventory`：fail-closed（Docker/卷/目录错误置 `complete=false` 并记录 errors）；统计 `project_usage` 分类（recordings/clips/thumbs/database（含 WAL/SHM）/cache/backups/models/logs/docker/other）、Kanjia 镜像（当前/回滚/其他）、自动备份集（有效/无效/legacy）、临时 tar。
  - `backup`：持锁 → 临时目录 → 复制 DB + config + manifest → 校验（大小、真实 SHA-256、`sqlite3 immutable=1` 的 integrity_check、config SHA-256、无多余文件）→ 原子 rename；manifest 含 `auto/pinned/tag/image_id/created_at`。
  - `record-deploy`：写入 `maintenance/housekeeping/rollback.json`（当前/回滚镜像、tag、时间）；`plan` 依据它保护回滚镜像，未知回滚时保护全部 Kanjia 镜像。
  - `plan`：保护最新 `AUTO_BACKUP_MAX` 个有效自动集、30 天、字节上限、pinned、当前/回滚镜像及其备份集；计划 TTL 10 分钟。
  - `apply`：锁（pid 存活检查）→ 逐项重校验（`validate_item` 重新计算最新计划并要求仍可清理）→ 精确镜像 ID 删除（不 force）→ 记录 `last_cleanup`。
  - `verify`：重新 inventory + 校验摘要（status ok/partial、errors、rollback_known、valid/invalid 集、safe_cleanable_bytes）。
  - 修复：`_verify_backup_set` 用 `sqlite3 immutable=1` 打开，避免在备份集内生成 `-wal/-shm`；清理后容忍空 `-wal/-shm` 旁文件（非空 wal 仍判无效）。
- Go 侧：`internal/httpapi/handlers_housekeeping.go`（`GET /api/maintenance/housekeeping`，严格读取宿主摘要 JSON：Lstat 非符号链接、普通文件、≤64KiB、schema_version=1、status 枚举、数值非负、parts≤16、过期判定 >1h；不暴露路径/凭据）；`internal/httpapi/housekeeping_test.go` 5 项测试通过。
- 前端：`settings.js` 新增 `hkCardHTML`（「本项目占用与维护」卡片），展示本项目已知占用（GiB + 各分类）、Kanjia 镜像数（当前/回滚 + 总大小）、自动备份（组数/上限/大小/legacy）、最近一次安全清理（时间/结果/释放/删镜像/删备份/删临时包）、统计时间与状态；未知/过期时显示“暂无宿主统计”/“数据过期”而不伪造 0。
- 生产执行（v0.36.86）：
  - `record-deploy`：当前 `570506d1…`，回滚 `ad17f8fd…`（v0.36.85），rollback_known=true。
  - `backup`：`bk-20261224-093851-v0.36.86`（DB sha256 `c0b2616a…`、15,486,976 B、config sha256 `155a420a…`、integrity ok）。
  - `plan` `hk-1798076338356`：1 项 — 镜像 v0.36.84 `178bf8d10a96`（594,542,592 B）。
  - `apply`：ok，释放 594,542,592 B，removed_images=1；`verify`：status ok，auto_sets=2、invalid_sets=0、images=2（v0.36.86 + v0.36.85，1,189,085,184 B）、legacy 57 个 780,820,480 B、项目占用 65,699,817,640 B（complete=true）、卷 1,000,047,902,720 B 总量 / 913,523,666,944 B 可用。
  - 生产截图（`runs/r63/shots-after/` 的 4 张 storage-card 截图）：卡片数值与摘要一致（61.2 GiB、2 镜像、2/3 备份、最近清理 09:39:29 ok 释放 567.0 MiB 删镜像 1）。

## 五、Rust 状态

- 本轮未改 Rust 代码；cover-score（`cover_score_protocol=2`）在手动工作台仍为真实采用：事件 26009 候选任务 `engine=rust`、`shadow=matched`（`probe-after.json`）。
- Rust 基准/媒体判定对照本轮 **NOT_RUN**；`docs/architecture/rust-adoption.md` 记录本轮状态。

## 六、门禁与测试

| 门禁 | 结果 |
| --- | --- |
| Go build / vet | 通过 |
| Go 完整测试 `go test -count=1 -p 2 ./...` | ALL_DONE（`runs/r63/fulltest.log`） |
| Python housekeeping 测试 `scripts/test_production_housekeeping.py` | 7 项通过（manifest-only 无效、篡改 DB 无效、有效集通过、计划重校验拒绝新受保护备份、最新/pinned 保护、未知回滚保护全部镜像、回滚镜像保护） |
| 静态检查 | check_encoding 988/0；check_js_syntax 27/0；check_js_imports 26/161/0 |
| CI | 51481358428 成功（v0.36.86）；51485730160 成功（5a1abdb） |
| Release | 51481368580 成功；v0.36.86 已发布 7 资产 |
| UI Playwright harness（仓库内） | **NOT_RUN**（本轮生产截图由本地 Playwright 脚本采集：BEFORE 35 + AFTER 35 + 4 张卡片截图） |
| integration workflow | **NOT_RUN**（本轮未 dispatch） |
| 真实媒体 LAB 自动封面 E2E | **NOT_RUN** |

## 七、生产验收

- guard pre（`runs/r63/guard.py`）：0 failures；备份 `kanjia-20261224-093157.db`。
- 部署：镜像 `sha256:570506d1…`，启动 2026-12-24T01:33:19Z，restarts 0，healthy。
- guard post（`runs/r63/guard-post86.txt`）：0 failures；版本 v0.36.86；coverage parity historical PASS 15 windows（matched 16，diverged 0）；recent NO_SAMPLE；clip 队列 pending 0 total 24477；hard 0 / recoverable 495；clip files 24477/24477；pipeline 6 lenses 10125 frames；二进制与发布一致；无新 ERROR。
- 生产审计（`runs/r63/audit-after.json`）：ended AI_TARGET 805（full 673 / partial 132），pre_missing_any 109，pre_missing_ms p95 5000，confirm_lag p50 2510 / p95 22782 / max 1205516，gap_max 1124046，raw full 791 / partial 9，pre_states missing 109 / satisfied 696，anchor estimated 256，evidence index_only 805。对比 BEFORE（v0.36.85，`runs/r63/audit-before.json`）：775（650/125），pre_missing 107。
- 生产截图：BEFORE 35/35（v0.36.85 `4b7f17d`）、AFTER 35/35（v0.36.86 `6d6b89b`）、卡片 4/4，全部 overflow 0。
- 生产空间清理：`apply` 删除 v0.36.84 镜像（594,542,592 B）；`verify` status ok；`/tmp` 无遗留 tar（见清理章节）。

## 八、清理

- 本地删除（共 256,835,421 B）：docs/audits/round-62（10,012,701 B，含旧报告与 ZIP）、
uns/r62（291,113 B）、
uns/r63/release86（238,258,933 B，已部署的发布资产）、
uns/r63/shots-before（3,932,138 B）、
uns/r63/shots-after（4,302,877 B）、
uns/r63/review（37,659 B）。
- 生产：删除 /tmp/kanjia-image-v0.36.86.tar（214,971,904 B）；镜像仅保留 v0.36.86（运行中 570506d14a61）与 v0.36.85（回滚 d17f8fd3cf8）；v0.36.84 已由 housekeeping apply 删除（594,542,592 B）。清理后容器 healthy、restarts 0。
- 云端产物：18 个 / 1,773,146,608 B → 删除 6 个 / 664,423,951 B（R62 文档与脚本修复 run 51368803890、51366718949、51363342749）→ 保留 12 个 / 1,108,722,657 B（本轮 3 个 run + 回滚 v0.36.85 的 2 个 run）。
- 保留：真实录像/短片/缩略图/数据库/人物/人脸/配置；57 个 legacy 备份（780,820,480 B）；自动备份集 k-20261224-093851-v0.36.86 与旧无效集 k-20261223-223535-v0.36.85；round-63 审计文件与 ZIP。清单见 
uns/r63/cleanup-manifest.json。

## 九、仍有限制与未验证项

- 触发帧快路径（`motion_confirmed`）在观察窗口内无自然样本：`motion_confirmed_events=0`，**NOT_PROD_VERIFIED**。
- 删除保护/容量暂停仅在单测验证；生产未做破坏性注入。
- 57 个 legacy `kanjia-*.db`（780,820,480 B）保留未动，需所有者确认清理策略。
- UI harness（仓库内 Playwright）与 integration 本轮未运行；LAB 自动封面 E2E 未运行；Rust 基准未运行。
- `bk-20261223-223535-v0.36.85` 因旧脚本生成的 DB 旁文件被修正为无效（保留在磁盘但不再计入有效集）；已由新备份替代。

## NEW SESSION HANDOFF（Round 63 → 下一轮）

### 仓库与版本

- repo `https://github.com/slowalker-uhi/kanjia`，分支 `main`。
- 写报告时 HEAD == origin/main == `5a1abdb`；产品代码最后提交 `6d6b89b`（tag `v0.36.86`）。
- 文档提交：见文末 `f40e7561ac1f01fcacd6d996c37cfc96a2bedb1c`（CI `51490957072`）。
- 上一轮文档（round-62）已从本地删除（git 历史可查）。
- 运行目录：`runs/r63/`（脚本、probe-after.json、verify86.json、plan86.json、apply86.json、backup86.json、audit-after.json、guard-post86.txt、shots-before/after 等）。

### 生产

- 容器 `kanjia` 运行 v0.36.86，镜像 `sha256:570506d14a6133f0574013d03f1f9e9a26ae3553e80272df0c946bd420f6fb78`，启动 2026-12-24T01:33:19Z，restarts 0，healthy。
- 回滚镜像：v0.36.85 `ad17f8fd3cf8`（保留）。
- 卷：`/vol5/1000`，931G 总量，851G 可用；项目占用 ~61.2 GiB（recordings 28.2 GiB、clips 28.8 GiB、thumbs 2.65 GiB、backups 0.77 GiB、models 0.65 GiB 等）。
- 备份：自动集 `bk-20261224-093851-v0.36.86`（有效）；`bk-20261223-223535-v0.36.85`（旧脚本生成，含 DB 旁文件，当前被判无效但保留）；57 个 legacy `kanjia-*.db` 保留。
- 封面：生产自动候选已自然命中 29/120 事件（`auto_cover`/`motion_nearby`）；手动工作台 Rust 采用已验证（事件 26009）；`motion_confirmed` 触发帧快路径无自然样本。
- 访问：`~/.kanjia/prod.env` + `runs/r63/nas.py`（SSH 封装）；Web 凭据在 `kanjia-access.txt`（不入库）。
- 清理：`scripts/production_housekeeping.py`（宿主 `/tmp` 上传执行，`runs/r63/hk.py`）；摘要 JSON 由 Go 读取展示于设置页。

### CI / Release / 集成

- v0.36.86：CI 51481358428 成功；release 51481368580 成功；Release 已发布 7 资产（tar sha256 `c9056bdb…`）。
- `5a1abdb`：CI 51485730160 成功。
- 本轮未 dispatch integration workflow；UI harness NOT_RUN；LAB 自动封面 E2E NOT_RUN。

### 未决问题（详见 AUDIT-ROUND-63.md）

- KJ-R53-006 OPEN/OBSERVING（805 个 ended AI_TARGET：673 full / 132 partial，109 pre_missing）。
- KJ-R62-005/006 已修（并集删除+日志、housekeeping 校验）；R62-001/002/003 部分修（见登记册）。
- KJ-R63-001..008：housekeeping/delete/capacity/封面/UI 状态/真实媒体 LAB/UI harness 等本轮处置见 AUDIT-ROUND-63.md。
- 遗留：R58-005 OPEN；R61-005 PARTIAL_PROD_EVIDENCE；legacy 备份策略待所有者确认。

### 下一轮建议

1. 观察 v0.36.86 自然 `confirmed_motion` 事件，验证触发帧快路径（`motion_confirmed` 封面）与 `motion_nearby` 自动候选命中率；用真实样本，不降门限。
2. 补仓库内 UI Playwright harness / integration workflow（含事件封面工作台与设置存储卡片）与真实媒体 LAB 自动封面 E2E。
3. 备份治理：57 个 legacy `.db` 保留/清理策略需所有者确认（当前只台账不删）。
4. 打开下一轮前先读 `AGENTS.md` §13 与 `docs/audits/README.md`，按固定入口核对 git/prod/CI。

### 保护资产

- 真实录像、短片、缩略图、数据库、人物库、人脸、事件、配置、历史备份（legacy 与自动集）。
- 当前镜像 v0.36.86 + 回滚镜像 v0.36.85。
- round-63 审计文件与 UI ZIP（所有者已收到前不删）。
