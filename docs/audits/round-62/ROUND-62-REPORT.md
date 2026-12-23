# Round 62 — 事件封面可见改善、生产空间有界治理与 Rust 可信采用

- 日期：2026-12-23（Asia/Shanghai）
- 产品版本：**v0.36.85**（commit `4b7f17d`，tag `v0.36.85`）
- 部署镜像：`sha256:ad17f8fd3cf82f3f27d0ad54fcc89dce7f7b5261c0d7047adfebdff7b678ca27`，启动 2026-12-23T14:33:35Z，restarts 0
- 回滚：v0.36.84（镜像 `178bf8d10a96`）
- 生产备份：`kanjia-20261223-223212.db`（guard pre）；自动备份集 `bk-20261223-223535-v0.36.85`（manifest 校验通过，integrity ok）
- 文档更新：`77a5abb`（生产清理脚本 backup tag 校验修复，产品二进制不变）

## 一、用户成果表

| 实际用户问题 | 旧行为（v0.36.84） | 新行为（v0.36.85） | 页面入口 | 生产验证 | 仍有限制 |
| --- | --- | --- | --- | --- | --- |
| 自动封面形同虚设（R61 只在 1/30 事件命中，且 Rust 结果只改标签） | 固定 2.5s 延迟；未等录像/clip 就绪；无重试；封面候选按请求时刻而非解码 PTS 采样；Rust 结果只改 `engine` 标签 | 事件/录像/短片就绪后才尝试；最多 2 次（间隔 20s）；采样基于解码帧时间；Rust cover-score 真实采用（校验后整批替换 Go 行）；人工封面持久保护（`thumb_manual`） | 事件 → 详情 → 当前封面 / 寻找运动画面 | 手动工作台 PROD_VERIFIED（事件 25647：engine=rust、shadow=matched、6 候选、应用/撤销成功、thumb_manual=true）；自然自动命中 **NOT_PROD_VERIFIED**（近期 120 事件均为 trigger_frame，未达到 motion_nearby 门限） | 自动封面仍需真实运动画面样本；夜间静态/疑似静态事件保持触发帧 |
| 删除录像与事件保护竞态（R61-004 / R62-005） | 单条 SQL 用 CASE 取“策略或证据或事件本体”之一，非并集；删除与新建事件可竞争；unlink 失败无恢复记录 | 保护窗口 = 事件本体 ∪ 策略窗口 ∪ 证据窗口；事务内重新校验 + 删除日志（`segment_deletes`），重启后恢复未完成删除；卷设备变化即暂停录像 | 相机 → 删除录像（受保护返回 409） | 单测 + 完整 Go 测试通过；生产 guard 0 失败（未做生产破坏性注入） | 仅 LAB 单测验证，无生产删除实测 |
| 生产镜像/备份/临时文件无界增长 | 旧镜像与 /tmp tar 靠手工清理；备份无 manifest 台账 | 新增 `scripts/production_housekeeping.py`（inventory / plan / apply / verify / backup）：白名单、计划 TTL 10 分钟、重新校验、锁；自动备份集上限 3 份/30 天；旧镜像只清“非当前/非回滚”；设置页展示项目占用与维护状态 | 设置 → 录像与存储 →「本项目占用与维护」 | **PROD_VERIFIED**：移除 v0.36.83 镜像 594,542,592 B；verify 显示 2 镜像（v0.36.85 当前 + v0.36.84 回滚）、备份集 1、项目占用 65.48 GB（完整）、卷剩余 913.75 GB | 旧 56 个历史 kanjia-*.db 备份保留未动；docker 日志当前已是 20m×5 有界配置（未重建容器） |

## 二、A：自动封面与封面工作台

- `internal/runtime/auto_cover.go`：队列 16、延迟 1500ms、单事件最多 2 次尝试（重试 20s）、25s 超时；跳过 `thumb_manual`；要求 `ThumbState=ready`、`ThumbSource=trigger_frame`、非 `target_present`；选 `localized_current + present=current + motion_nearby + score>10`；写入 `thumbs/<lens>/<date>/<id>-auto-<ms>.jpg`，通过 `PublishEventThumbCandidate` 以 CAS 发布（`Source=auto_cover`、`Quality=motion_nearby`）。
- `internal/runtime/clipcapture.go`：事件短片 ready 时重置尝试次数并重新调度自动封面（解决“短片晚于事件就绪”）。
- `internal/runtime/cover_candidates.go`：
  - 候选目录改为按 job 隔离（`candidates/<eventID>/<jobID>`）；
  - 采样窗口扩到事件窗口 ±2s；点集 `a / a±500ms / a±1000ms / mid`；前一帧取 `off-0.5s`；
  - Rust cover-score 返回校验通过后，**整批采用** Rust 的 ok/changed/region/present/score/reason（不再是仅改标签）；
  - 人工应用/撤销设置 `Manual=true`；撤销恢复 `prevMeta` 并保留 `Manual=true`，使自动流程不再覆盖。
- `internal/store/events.go`：新增 `thumb_manual` 列；`PublishEventThumbCandidate` 在非人工发布时加 `AND thumb_manual = 0` 守卫。
- 生产实测（`runs/r62/probe-after.json`）：事件 25647（motion，camera-2 镜头2）：
  - 创建 202 → job `25647-1798036685090` → ready；
  - `engine=rust`，`shadow=matched`，6 候选，推荐 index 4（`localized_current`，score 11.0677，present=current）；
  - 应用 200（`thumb_changed=true`、`thumb_manual=true`、source=raw_anchor、offset 9025ms）；撤销 200（路径恢复，updated_ms 变化）；
  - `housekeeping` available=true、stale=false。
- 自然自动封面：近期 120 个事件 `thumb_source` 全部 `trigger_frame`，`auto_cover_events=[]`。原因：自动门限要求候选质量 `motion_nearby`（区域比 ≥0.005），当前夜间运动事件候选均为 `unverified`（`no_change` / `localized_previous` / `localized_current`）。**结论：代码路径已具备、手动工作台生产验证通过；自然自动改善 NOT_PROD_VERIFIED。**

### R61 勘误（重要）

R61 报告曾写“30 个新事件全部 trigger_frame”。复核修正：

| 类型 | 数量 | 封面来源 |
| --- | --- | --- |
| motion | 22 | **1 个自动封面**（事件 25255，`auto_cover` / `motion_nearby`，offset 20200ms）+ 21 个 trigger_frame/unverified |
| person | 6 | trigger_frame / target_present |
| pet | 2 | trigger_frame / target_present |

即自动封面命中 **1/30**。R61-005 / R60-001 的“全部仍为 trigger_frame”表述作废，登记为 **PARTIAL_PROD_EVIDENCE**。

## 三、B：保护窗口并集与删除安全

- `internal/store/cameras.go`：新增 `protectionUnionSQL`，把事件本体、策略窗口（`first_seen_ms - policy_pre_ms` 到 `last_confirm_ms + policy_post_ms`，仅当 `policy_mode` 非空且时间有效）、证据窗口三者 UNION ALL；`DeleteSegmentSafe` 改为事务内：
  1. 读取段并确认已闭合；
  2. 事务内重读 path/closed/start/end；
  3. 统计与保护并集重叠 → 返回 `ErrSegmentProtected`；
  4. 写入 `segment_deletes` 日志；
  5. 删除段行；
  6. 提交后由调用方 unlink，成功则 `CompleteSegmentDelete`。
- 新增 `SegmentByPath`、`PendingSegmentDeletes`、`CompleteSegmentDelete`；`runtime.recoverPendingSegmentDeletes` 每小时/启动后补删遗留日志（越界或仍存在段行则仅清日志）。
- `internal/store/schema.sql`：新增 `segment_deletes(path TEXT PRIMARY KEY, created_ms INTEGER)`。
- `internal/runtime/disk_linux.go` / `disk_other.go`：`diskDevice(path)` 读取 `st_dev`；`capacitySafetyTick` 检测录像卷设备变化 → 暂停录像并告警“恢复原卷后自动继续”。
- 测试：`event_protection_test.go` 改为 5 个并集窗口；`delete_safe_test.go` 新增“事件本体在策略窗口之外仍保护”“删除日志写入与恢复”用例。

## 四、C：生产存储治理与设置页

- 新脚本 `scripts/production_housekeeping.py`：
  - `inventory`：卷、项目占用（recordings/clips/thumbs/database/cache/backups/models/logs/docker/other）、kanjia 镜像、备份（manifest 集 + legacy）、/tmp tar、容器信息；
  - `plan`：只产出白名单计划（旧镜像、超限自动备份集、过期临时 tar），TTL 10 分钟；
  - `apply`：重新校验计划、加锁、逐项执行（不 force、不 prune、按镜像 ID 精确删除）；
  - `verify`：复核当前/回滚镜像、业务计数、摘要 JSON；
  - `backup`：一致性 SQLite 备份（`src.backup()`）+ `PRAGMA integrity_check` + config 副本 + manifest（sha256、镜像 ID、tag、创建时间、restore 说明），权限 0700/0600。
- 新 API `GET /api/maintenance/housekeeping`：严格读取摘要 JSON（Lstat 非符号链接、常规文件、≤64KiB、schema_version=1、枚举/非负数值校验、过期判定）。
- 设置页：`settings.js` 在「磁盘状态」下方新增「本项目占用与维护」卡片，显示卷容量/剩余、项目占用分项、当前/回滚镜像数、自动备份集数量/上限/字节、最近清理结果与时间；数据缺失显示“暂无宿主统计”，不显示假 0。
- 生产执行结果：
  - 备份集 `bk-20261223-223535-v0.36.85`：db_sha256 `af394465…69b4`、db_bytes 15,241,216、config_sha256 `155a420a…f047`、integrity ok；
  - 计划 `hk-1798036568788`：1 项（镜像 v0.36.83 `b26deae73383`，594,542,592 B）→ apply 成功，释放 594,542,592 B；
  - verify：当前 v0.36.85 + 回滚 v0.36.84（2 个镜像，1,189,085,184 B）；备份集 1（修复后）、legacy 56 个 766,435,328 B；项目占用 65,481,261,137 B（完整）；卷 1,000,047,902,720 B，剩余 913,750,151,168 B；
  - 修复 bug：`backup_sets()` 原先只认 `v` 前缀的 tag，而 manifest 写的是 `kanjia:v0.36.85`，导致 `auto_sets=0` 且轮转不识别。修复后重新 verify，`auto_sets=1`。

## 五、Rust

- 本轮不改 Rust 代码；修复的是 Go 侧“仅改标签不采用结果”的 KJ-R62-003：现在校验 Rust 结果（ID、有限数、范围、present、reason、score 误差 ≤0.01）后整批采用。
- 协议：信封 `protocol=1`，`cover_score_protocol=2`（保持 v0.36.84 约定）。
- 本轮未做 Rust 基准/新模块；`docs/architecture/rust-adoption.md` 已记录本轮状态。

## 六、门禁与测试

| 项目 | 结果 |
| --- | --- |
| Go build / vet | OK |
| Go 单测（store / runtime / httpapi + 全量 internal） | EXIT=0 |
| 新增 housekeeping handler 测试 | 5/5 通过 |
| 删除保护/并集/日志测试 | 通过 |
| check_encoding | 983/0 |
| check_js_syntax | 27/0 |
| check_js_imports | 26/161/0 |
| UI Playwright harness | **NOT_RUN** |
| 真实媒体 LAB 自动封面 E2E | **NOT_RUN** |
| 云端 integration workflow | 本轮未单独 dispatch（仅 ci + release） |
| 生产 guard pre / post | 0 失败 / 0 失败 |

生产 guard post 摘要：版本 v0.36.85 (4b7f17d)；coverage 历史一致性 PASS 15 窗口（matched_impl_batches=17）；近期 NO_SAMPLE（15 候选均 before_instance_start）；clip 队列 pending 0、total 24432、hard 0、recoverable 418（WARN）、files 24432/24432、unverified 520；pipeline 6 镜头 261831 帧；二进制匹配；无新 ERROR。

## 七、录制覆盖审计（只读）

| 指标 | BEFORE v0.36.84（08:30Z） | AFTER v0.36.85（14:49Z） |
| --- | --- | --- |
| 已结束 AI_TARGET 事件 | 744 | 775 |
| full / partial | 619 / 125 | 650 / 125 |
| pre_missing_any | 107 | 107 |
| pre_missing p95 | 5000 ms | 5000 ms |
| confirm_lag p50/p95/max | 2528 / 23330 / 1205516 ms | 2520 / 22864 / 1205516 ms |
| raw full / partial | 735 / 9 | 766 / 9 |
| anchor estimated | 195 | 227 |

KJ-R53-006 保持 OPEN/OBSERVING：无足够新的自然样本，未关闭。

## 八、清理记录

- 云端 artifacts：18 个 / 1,763,945,685 B → 6 个 / 656,053,008 B；删除 12 个 / 1,107,892,677 B；保留当前轮 CI 51350947512、release 51350958958、`77a5abb` CI 51363342749。
- 本地：`git rm` round-61 5 个入库文件（67,793 B）+ 删除 round-61 两个 ZIP（9,004,789 B）+ `runs/r61`、`runs/r62/release85`、`runs/r62/shots-before`、`runs/r62/shots-after` 中间目录。
- 生产：删除 `/tmp/kanjia-image-v0.36.85.tar`（214,967,808 B）；保留运行镜像 v0.36.85 与回滚镜像 v0.36.84。
- 未动：56 个历史 kanjia-*.db 备份、真实录像/短片/缩略图/数据库、其他项目镜像。

## 九、发布与部署

- tag `v0.36.85` → commit `4b7f17d`；Release 已发布（2026-12-23T14:06:31Z，非草稿），7 个资产：
  - `kanjia-image-v0.36.85.tar` 214,967,808 B，sha256 `40dbd61aee951f93b4ce54ec635d65a62433be380a40f063f1c2a9e4437aa8a5`
  - `kanjiad-linux-amd64` 22,254,864 B；`kanjia-media-core-linux-amd64` 1,022,808 B；manifest 900 B；各 `.sha256`。
- CI 51350947512 成功；release 51350958958 成功。
- 部署：guard pre 0 失败 → 加载 tar → compose up -d --no-build → 容器 healthy、restarts 0 → guard post 0 失败。
- 部署后 `77a5abb` 仅修改宿主清理脚本（`scripts/production_housekeeping.py`），不改产品二进制；CI 51363342749 在写报告时进行中。

## 十、NOT_RUN / 未验证

- 自然事件的自动封面可见改善：NOT_PROD_VERIFIED（120 个近期事件无合格 `motion_nearby` 候选）。
- 真实媒体 LAB 自动封面 E2E：NOT_RUN。
- UI Playwright harness：NOT_RUN（连续多轮未跑，见 UI-UX-ROUND-62.md）。
- 云端 integration workflow：本轮未 dispatch。
- Rust 基准测试：NOT_RUN。
- 生产删除保护/容量暂停的真实触发：未做破坏性注入（仅单测 + 只读巡检）。

---

## NEW SESSION HANDOFF（Round 62 → 下一轮）

### 仓库与版本

- repo `https://github.com/slowalker-uhi/kanjia`，分支 `main`。
- 写报告时 HEAD == origin/main == `77a5abb`（housekeeping 脚本修复）；产品代码最后提交 `4b7f17d`，tag `v0.36.85`。
- 文档提交：round-62 的 5 个入库文件提交后见下方 `87ff81815debb8e80bf817a756f37f4489446a89`（CI `51366718949`）。
- 上一轮文档（round-61）已从本地删除（git 历史可查）。
- 运行目录：`runs/r62/`（脚本、audit-after.json、probe-after.json、hk-verify2.json、cleanup-manifest.json、guard-post85.txt、shots-after/ 等）。

### 生产

- 容器 `kanjia` 运行 v0.36.85，镜像 `sha256:ad17f8fd3cf82f3f27d0ad54fcc89dce7f7b5261c0d7047adfebdff7b678ca27`，启动 2026-12-23T14:33:35Z，restarts 0，healthy。
- 回滚镜像：v0.36.84 `178bf8d10a96`（已保留）。
- 卷：`/vol5/1000`，931G 总量，851G 可用；项目占用 ~65.5 GB（recordings 30.3G、clips 30.8G、thumbs 2.8G、backups 0.78G、models 0.68G）。
- 备份：自动集 `bk-20261223-223535-v0.36.85`（manifest 校验通过）；56 个 legacy `kanjia-*.db` 保留。
- 自动封面：生产已有 1 个自然命中（事件 25255，v0.36.84 期间），v0.36.85 后近期 120 事件暂无；手动工作台已验证 Rust 采用（事件 25647）。
- 访问：`~/.kanjia/prod.env` + `runs/r62/nas.py`（SSH 封装）；Web 凭据在 `kanjia-access.txt`（不入库）。
- 清理：`scripts/production_housekeeping.py`（宿主 `/tmp` 上传执行，`runs/r62/hk.py`）；摘要 JSON 由 Go 读取展示于设置页。

### CI / Release / 集成

- v0.36.85：CI 51350947512 成功；release 51350958958 成功；Release 已发布 7 资产。
- `77a5abb` CI 51363342749（写报告时进行中，下一轮先查结论）。
- 本轮未 dispatch integration workflow；UI harness NOT_RUN；LAB 自动封面 E2E NOT_RUN。

### 未决问题（详见 AUDIT-ROUND-62.md）

- KJ-R53-006 OPEN/OBSERVING（775 个 ended AI_TARGET：650 full / 125 partial，107 pre_missing）。
- KJ-R62-001..007：见审计登记册（自动封面自然样本不足、候选质量门限、UI harness 缺失、Rust 基准缺失、保护仅单测、旧备份治理未做等）。
- 遗留：R58-005 OPEN；R61-005 / R60-001 修正为 PARTIAL_PROD_EVIDENCE。

### 下一轮建议

1. 先查 `77a5abb` CI 51363342749 结论并修正文档占位符。
2. 观察 v0.36.85 自然自动封面（≥20–30 分钟自然活动，记录 cohort：事件类型、候选 quality/reason、auto_cover 命中数）；若仍 0，分析 `motion_nearby` 区域比门限是否对真实夜间画面过严（用真实候选数据，不降门限糊弄）。
3. 补 UI Playwright harness（连续 5 轮 NOT_RUN）与真实媒体 LAB 自动封面 E2E。
4. 备份治理：legacy 56 个 .db 的保留/清理策略需所有者确认（当前仅台账，不删）。
5. 打开下一轮前先读 `AGENTS.md` §13 与 `docs/audits/README.md`，按固定入口核对 git/prod/CI。

### 保护资产

- 真实录像、短片、缩略图、数据库、人物库、人脸、事件、配置、历史备份（legacy 与自动集）。
- 当前镜像 v0.36.85 + 回滚镜像 v0.36.84。
- round-62 审计文件与 UI ZIP（所有者已收到前不删）。
