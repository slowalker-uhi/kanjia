# Round 71 报告 — 生产日常运转健康审查（只读）

- 轮次：Round 71（2026-12-25/26，Asia/Shanghai）
- 性质：**只读生产日常运转健康审查**。无源码改动、无发版、无生产写入、**无用户可见变更**（不是产品轮次）。
- 生产版本：**v0.37.0**（tag `e2874e2` → `e2874e2425eb60856606b506dc5b4aa9b58734dd`；产品 commit `8e9336bb1d4e72bbd573733017fdd1f134d5a3f0`；镜像 `kanjia:v0.37.0` `sha256:c6022e7f24cc…`）
- 仓库：`slowalker-uhi/kanjia`，`main` HEAD（开工）`278b8ce`（R70 docs 收尾），工作树干净；本轮只新增 docs 提交（见第十节）
- 观察窗口（真实）：部署首次启动 `2026-12-25T14:43:55Z` → 快照 `2026-12-25T16:17:37Z`（约 **1 h 34 min**，距计划内自重启约 1 h 03 min）；日志读取至 `16:19:10Z`；补充查询 `16:24:27Z`
- 结论：**未发现新的真实错误**。**ERROR 0 / panic 0 / HTTP 5xx 0**；WARN 394 全部可归因（KJ-R69-006 离线相机 C4 重连 294 条、live 观看端收尾 85 条、concealment 5 条、401 3 条、counts 1 条）；业务/DB/资源/CI 健康；本轮新登记 **KJ-R71-001..004（全部 P3）**；未改源码、未跑代码门禁（无改动）、未发版。

## 一、本轮性质与结论

- 本轮**不是产品轮次**：没有代码改动、没有发布、没有生产写入，因此按 `AGENTS.md` 第十二节，不宣称「用户可感知的产品更新」。本轮交付的是**生产日常运转健康审查的证据、登记册与交接**。
- 审查方式：只读（`docker inspect/stats/logs`、`docker ps/images`、`/api/*` 只读查询、SQLite 只读查询、`/proc`、`df`、`gh run list`）。
- 结论：观察窗口内无 ERROR、无 panic、无 5xx、无 DB/存储/录像缺陷；唯一持续刷屏的 WARN 是已知遗留 **KJ-R69-006**（仅离线相机 C4/L5 在重连）。本轮新发现 4 条全部是 P3（日志噪声 / 观察 / 测试流量），**不需要发版 v0.37.1**。
- 证据文件：`runs/r71/audit-initial.md`、`runs/r71/audit-initial.json`（脱敏副本见本目录 `round-71-health-audit.json`），原始探针输出 `raw-probe.json`、`logs-deploy.txt`、`logs-restart.txt`、`extra*.json` 留在 `runs/r71/`（gitignored）。

## 二、巡检范围与结果

| 维度 | 检查内容 | 结果 |
| --- | --- | --- |
| 容器 / 运行态 | `docker inspect kanjia`、`docker ps -a`、`docker images`、docker events | `running` / `healthy`；`RestartCount=1`（唯一一次是 15:14:06Z 计划内 `scheduled refresh`，`ExitCode=0`、`OOMKilled=false`、`gap_s=1`，非缺陷）；`kanjia:v0.37.0` 运行中 + `kanjia:v0.36.94` 回滚保留；无游离 kanjia 实例；3 个旧退出容器（frigate / go2rtc / chromium）非本轮资源 |
| 日志聚合 | `docker logs --since 2026-12-25T14:43:55Z --timestamps kanjia`（同容器跨重启保留），1,009 行至 16:19:10Z | INFO 615 / **WARN 394** / **ERROR 0** / DEBUG 0；panic 0；HTTP 仅 401×3、404×3，**无 5xx**；关键词 `timeout/stuck/busy/corrupt/no space/broken pipe/reset by peer/refused/error` 全 0；重启后（15:14:07Z 起 588 行）INFO 342 / WARN 246 / ERROR 0 |
| 业务 / API | 16 个只读 API + 静态资源；`/api/health`、`/api/version`、`/api/cameras`、`/api/storage`、`/api/faces/status`、`/api/ai/status`、`/api/diagnostics/lens-states` 等 | 16 个 API 全 200；静态资源 8 项全 200；health ok、uptime 3808 s、last_restart planned；5 相机 / 6 镜头，C1/C2/C3/C5 在线，**C4 离线**（open 告警 1 条 `camera_offline` C4，沿用）；录像 3 路持续推进（近 1 h 39 段 / 66.5 MB，近 24 h 1,368 段 / 2.99 GB，最新 6 段 ffprobe 全部可播）；人脸 persons 3 / faces 33 / usable 33；AI ready、`infer_fail=0`、延迟 35–54 ms |
| DB / 存储 | SQLite 只读 `quick_check`、WAL 大小、计数、分段完整性、`storage_identity`、磁盘 | `quick_check=ok`、`journal_mode=wal`、`foreign_key_check=0`、27 表；**WAL 93,561,112 B 稳定无增长**（与 R70 基线一致）；counts cameras 5 / lenses 6 / segments 7,156 / events 28,321 / persons 3 / faces 33 / alerts 65 / users 1；0 error 段 / 0 open 段 / 0 负 bytes；clips recoverable 789（部署启动时 +36 = `RecoverPendingClips`，非缺陷）；磁盘 `/vol5` 9%、`/vol6` 74%、`/` 25% |
| 资源 | `docker stats`、容器 `/proc`（第一 argv 精确统计）、宿主机 load/mem、dmesg | 内存 1.633 GiB / 15.35 GiB（10.64%）、PIDs 185、CPU 90.70%（单次采样）；`kanjiad` 1 + **`ffmpeg` 3** + `ffprobe` 0；宿主机 load 1.45/1.55/1.55、mem available 4,430 MB；无 OOM 记录 |
| CI / Release | `gh run list --limit 10`、`gh release list` | 最近 10 条 run **全部 success**（最新 ci `51810284995` `278b8ce`、`51810174617` `d1327d7`；release `51800824102` `e2874e2`）；最新 Release `v0.37.0`；无新失败 / 异常发布 |
| UI | 是否有 UI 变更 / 部署 | 无；生产 UI 沿用 v0.37.0 Round 70 AFTER 基线（108 张 + 交互 28 张，已交付）；本轮未新增截图（详见 `UI-UX-ROUND-71.md`） |

### WARN 归因（394 条 / 94 min）

| 指纹 | 条数 | 首 → 末（UTC） | 归因 |
| --- | ---: | --- | --- |
| `miss: lens disconnected lens=L5 err="dial: cs2: no cloud relay servers returned"` | 210 | 14:44:08 → 16:18:07 | 遗留 **KJ-R69-006**，仅离线相机 C4（L5） |
| `live: ffmpeg output lens=L* reason=client err="signal: killed"` | 85 | 15:03:57 → 15:35:48 | 新 **KJ-R71-001**（观看端断开收尾，5 镜头 ×17） |
| `no frames since connect, forcing reconnect camera=C4` | 42 | 14:44:36 → 16:18:09 | 遗留 **KJ-R69-006** |
| `upstream ended camera=C4 err="hub: upstream produced no frames"` | 42 | 14:44:36 → 16:18:09 | 遗留 **KJ-R69-006** |
| `auth: validate failed` + 对应 `http 401` | 3 + 3 | 15:14:10 → 15:33:00 | 新 **KJ-R71-002**（旧令牌被裁剪/重启，非缺陷） |
| `decode: dropped concealment frames count=1` | 5 | 14:44:15 → 15:14:22 | 良性（R70 基线 2 条） |
| `counts err="store: count: context canceled"` | 1 | 16:11:06 | 新 **KJ-R71-003**（客户端取消） |
| `http 404`：`/api/recordings/lenses`、`/api/share`、`/share/nope` | 3 | 14:47:24 → 15:02:07 | 新 **KJ-R71-004**（R70 验收探针，非生产流量） |

## 三、本轮新发现（KJ-R71-001..004，全部 P3，无代码修改）

| ID | 标题 | 严重度 | 证据等级 | 根因（文件:行） | 状态与建议 |
| --- | --- | --- | --- | --- | --- |
| KJ-R71-001 | 观看端断开时 `live: ffmpeg output` 打 WARN（`reason=client`、`err="signal: killed"`；msg 空或 HEVC POC 行） | P3（噪声） | 生产确认 | `internal/runtime/live.go:238-244`：ffmpeg `Wait()` 返回错误或 stderr 非空即 `Warn` | OPEN（观察）；后续可选：`endReason=="client"` 时降级/抑制；需回归测试 |
| KJ-R71-002 | 计划内重启 / 会话裁剪（`maxSessions=20`）后旧浏览器令牌 401（3 条 validate failed + 3 条 401） | P3（观察） | 生产确认 | `internal/auth/service.go:43,395-401`：令牌 DB 持久化跨重启有效；每次登录裁剪最旧会话；R70 采集脚本多次登录导致旧浏览器令牌失效；15:33:11Z 已重新登录 | OBSERVING（非缺陷，符合设计） |
| KJ-R71-003 | 客户端取消 `/api/system/info` 时 `counts err="store: count: context canceled"` 打 WARN | P3（噪声） | 生产确认 | `internal/httpapi/handlers_system.go:135-136` 未忽略 `context.Canceled` 即 `Warn("counts","err",err)` | OPEN（观察）；后续可选：`errors.Is(err, context.Canceled)` 时跳过/降级 |
| KJ-R71-004 | 3 条 404 来自 R70 验收探针（`/api/recordings/lenses`、`/api/share`、`/share/nope`） | P3（测试流量） | 生产确认 | R70 验证脚本探测未知端点 | CLOSED（测试流量，非生产缺陷） |

- 本轮**未发现 P0/P1/P2 新缺陷**；`verdict.source_changes=[]`、`gates_run=NOT RUN (no source changes)`。
- 建议（不紧急）：KJ-R71-001 与 KJ-R71-003 都是「正常客户端行为被记为 WARN」的日志降噪点，改动很小，放到下一个常规产品轮次与测试一起做即可。

## 四、历史遗留观测

- **KJ-R69-006**（P2，OBSERVING，生产确认）：**只有离线相机 C4（L5）** 在重试 —— 210 条 disconnect + 42 条 no frames + 42 条 upstream ended / 94 min；`generation 27`、`reconnects 27`、`stalled true`、`frames 0`；open alert id 65（`camera_offline` C4，first `2026-12-24T09:56:12Z`，count 3,639，未确认未恢复）。另两路非录像镜头 C3/L4、C5/L6 已连上（cs2 p2p / relay），不重试。**未改连接策略（需所有者确认是否调整 `policy_idle` 镜头的拨号/退避）**。
- **KJ-R70-010**（OBSERVATION，非缺陷）：15:14:06Z `xiaomi: access token refreshed` → `restarting to apply changes reason="scheduled refresh"`；exit 0、oom false、restarts 1、gap_s 1，之后健康；与 R70 观察到的是同一次。
- **KJ-R67-007 / KJ-R68-008**（OBSERVING）：本轮日志无 `event detail not found` 诊断，未复现。
- **KJ-R68-009**（OBSERVING，P3 [存疑]）：本轮未见同类告警评估 WARN。
- **KJ-R65-009**（OBSERVED，待所有者确认）：`ai_targets` 段间空隙符合预期（0 error 段，最新 clip 全部 ready）。
- **KJ-R65-010**（OBSERVING，LAB 类）：本轮未复核。
- **KJ-R70-007 / 008 / 009**（P3 OPEN/DEFERRED）：仍开放，本轮无 UI 变更未处理。
- **KJ-R70-011 / 012 / 013**：文档/观察类，本轮未复核（未变）。
- **KJ-R70-001..006**：FIXED（v0.37.0）；本轮窗口无 ERROR/5xx，未见回归。

## 五、清理

- **生产**：本轮无生产写入、无生产清理；未改容器 / 镜像 / 配置 / 数据 / 备份；运行镜像 `kanjia:v0.37.0` 与回滚镜像 `kanjia:v0.36.94` 均在；`docker system df` 与 R70 收尾一致（Images 12 / 4 active / 14.13 GB、Containers 4 / 1 active、Volumes 2、Build Cache 875 / 10.19 GB）；`/vol5` 9%、`/vol6` 74%。
- **本机**：`runs/r71/` 为只读探针产物（`audit-initial.md`、`audit-initial.json`、`raw-probe.json` 200,419 B、`extra*.json`、`logs-deploy.txt`、`logs-restart.txt`、`summary.txt` 等，均 gitignored），保留证据摘要，未删除；本轮未拉取 release 资产或镜像 tar，无新增临时大文件。
- **审计目录**：本地 `docs/audits/round-70/` 整体移除（5 个入库文件在 git：`39de182`、`d1327d7`、`278b8ce` 等；截图 ZIP `KANJIA-UI-ROUND-70-v0.37.0.zip` 25,240,502 B 被 `.gitignore` 忽略、所有者已收到，按约定随文件夹移除）；保留 `docs/audits/MEDIA-PIPELINE-BASELINE.md` 与 `docs/audits/README.md`。`docs/audits/round-71/` 共 4 个文件（≤10），**不生成截图 ZIP**（无 UI 变更、无部署，不重复采集）。

## 六、交付物

| 文件 | 大小 | 说明 |
| --- | --- | --- |
| `docs/audits/round-71/ROUND-71-REPORT.md` | 本文件 | 主报告 + 唯一 `NEW SESSION HANDOFF` |
| `docs/audits/round-71/AUDIT-ROUND-71.md` | 22,452 B | 统一登记册（沿用 R53–R70 历史 + 本轮 KJ-R71-001..004） |
| `docs/audits/round-71/UI-UX-ROUND-71.md` | 4,692 B | UI/UX 审计（无 UI 变更；沿用 R70 AFTER 基线；开放 UI P3） |
| `docs/audits/round-71/round-71-health-audit.json` | 22,069 B | 脱敏证据（由 `runs/r71/audit-initial.json` 生成；`redact_evidence.py check` leaks {}） |

- 本轮**无截图 ZIP**（无 UI 变更、无部署）。
- 文档提交：`4924f414d1f0c1131ec8cc3f04d7b1dd34dd4918`（`docs: record round 71 health audit and registry`）；docs CI：`51815679836`（success）。回填提交：见 `git log -1`（`docs: record round 71 docs commit and CI run`）；回填提交的 CI 见 Actions 最新 `ci` run。实际 HEAD 以 `git log -1` / `git status` 为准，工作树干净。
- 源码门禁：**NOT RUN**（本轮无源码改动）。

## NEW SESSION HANDOFF

### 1. 仓库与提交

- 仓库 `https://github.com/slowalker-uhi/kanjia`，分支 `main`。
- 最新产品 tag `v0.37.0` → `e2874e2425eb60856606b506dc5b4aa9b58734dd`；产品提交 `8e9336bb1d4e72bbd573733017fdd1f134d5a3f0`（feat(web): rebuild the app shell and views on a modular design system）；上一 tag `v0.36.94` → `eb85c31d896723fdd850d2eba2eae8594c8395d8`（回滚基线）。
- Round 71 开工 main HEAD = `278b8ce`（`docs: fix the round 70 evidence JSON size in the deliverable table`，R70 docs 收尾）；本轮**无源码/产品提交**，只有两个 docs 提交：`4924f414d1f0c1131ec8cc3f04d7b1dd34dd4918`（round-71 报告 + 删除 round-70 目录）与回填提交（见 `git log -1`，`docs: record round 71 docs commit and CI run`）。
- 工作树应干净（`git status --short` 为空）；实际 HEAD 以 `git log -1` 为准。

### 2. 生产

- 主机地址/SSH 凭据在 `~/.kanjia/prod.env`（`KANJIA_HOST/KANJIA_USER/KANJIA_SSH_PASS`，不入库）；Web 管理员口令在 `C:/Users/nick/Documents/micamera/kanjia-access.txt`（不入库）。
- 容器 `kanjia`，镜像 `kanjia:v0.37.0` `sha256:c6022e7f24cc30478598b479cfc6206bb7d4da685d75ca5ff3f1a0fe2df22fe0`；首次 started `2026-12-25T14:43:55.849600359Z`，因计划内 `scheduled refresh` 当前 started `2026-12-25T15:14:07.492971948Z`，`RestartCount=1`，healthy；`/api/version` = v0.37.0 / e2874e2。
- 回滚：`kanjia:v0.36.94`（`sha256:68a68986531b8f3e0aebbc24c3784d15fda278fe2bba3eaf134232fb3c39d14b`）保留在生产；部署前 SQLite 备份 `bk-20261225-224246-v0.36.94`（restore-ready）；`/tmp` 无 `kanjia-image-*.tar`。生产配置未变（`record_mode=ai_targets`、`live_codec=h264` 等）；容器 `net=host`，compose 目录 `DATA/docker`，数据目录 `DATA`（具体路径见 prod.env 或生产主机）。
- 本轮只读快照（16:17:37Z）：5 相机 / 6 镜头（C4 离线，其余在线）；录像 3 路推进；segments 7,156；WAL 93,561,112 B；`/vol5` 9%；open 告警 1 条 = `camera_offline` C4。
- 核对：`docker inspect kanjia`、`GET /api/version`、`GET /api/health`、`GET /api/diagnostics/lens-states`、`docker logs --since 2026-12-25T14:43:55Z kanjia`、`docker images`。

### 3. CI / Release / Integration

- Release v0.37.0：run `51800824102` success，publishedAt `2026-12-25T14:40:38Z`，7 资产（同 R70 报告）。
- CI（R70 收尾）：`51810284995`（`278b8ce`）success、`51810174617`（`d1327d7`）success、`51808983409`（`39de182`）success、`51801948923`（`3c1fda2`）success、`51799703763`（`e2874e2`）success。
- Round 71 docs CI：`51815679836`（`4924f414d1f0c1131ec8cc3f04d7b1dd34dd4918`）success；回填提交的 CI 见 Actions 最新 `ci` run。
- Integration：**NOT RUN**（本轮只读审查，未触发）。

### 4. 本轮变更路径与兼容约束

- **无源码、无配置、无数据库 schema、无前端资源改动**。
- 文档：新增 `docs/audits/round-71/{ROUND-71-REPORT.md,AUDIT-ROUND-71.md,UI-UX-ROUND-71.md,round-71-health-audit.json}`；删除 `docs/audits/round-70/`（5 个入库文件；截图 ZIP 为 gitignored，随文件夹移除）。
- 兼容约束沿用 `AGENTS.md`：Go+SQLite+FFmpeg+ONNX 主栈、无打包器前端、Rust 可选、只加列/表、不删真实数据、凭据不入库、报告脱敏。

### 5. 未决问题与证据等级

- **待所有者确认**：KJ-R69-006（P2，OBSERVING，生产确认）——仅离线相机 C4/L5 在重连（294 条 WARN / 94 min），是否调整 `policy_idle` 镜头的连接策略（停止拨号 / 退避）需所有者决定；本轮未擅自改策略。
- **P3 OPEN（观察，可选日志降噪）**：KJ-R71-001 `internal/runtime/live.go:238-244`（`endReason=="client"` 时降级/抑制 WARN）；KJ-R71-003 `internal/httpapi/handlers_system.go:135-136`（忽略 `context.Canceled`）。
- **P3 OBSERVING / CLOSED**：KJ-R71-002 旧令牌 401（非缺陷，符合设计）；KJ-R71-004 3 条 404（R70 验收探针，已解释）。
- **P3 OPEN / DEFERRED（沿用 R70）**：KJ-R70-007 移动端触控目标（<44×44 px）；KJ-R70-008 导出抽屉「跨度」文案；KJ-R70-009 `check_frontend_assets.py` 未接入 `gate.sh` / `ci.yml`。
- **OBSERVATION（沿用）**：KJ-R70-010 计划内 `scheduled refresh` 自重启（15:14:06Z，exit 0、oom false、restarts 1、gap_s 1，非缺陷）；KJ-R70-011 Release 独立二进制比镜像内大 192 B；KJ-R70-012 CSP Report-Only；KJ-R70-013 `share.html` 未采集（NOT_RUN）。
- **历史 OBSERVING**：KJ-R67-007 / KJ-R68-008 事件详情偶发 404（本轮未复现）；KJ-R68-009 告警评估读过期段结尾（本轮未见）；KJ-R65-009 `ai_targets` 段间空隙（待所有者确认）；KJ-R65-010 LAB 断源重连 ~60 s（未复核）。
- **NOT_RUN**：源码门禁（无改动）；integration 工作流；Safari / Firefox 与真实移动设备；CSP 强制模式；`share.html` 生产截图。

### 6. 本机环境与资源

- Windows，工作目录 `C:\Users\nick\Documents\micamera\kanjia`（仓库 `kanjia`）；`git` 不在 PATH：`C:\Users\nick\AppData\Roaming\dsh-tauri\dependencies\git\cmd\git.exe`；`gh`：`C:\Program Files\GitHub CLI\gh.exe`（用前把这两个目录加进 `$env:Path`）；`py -3 -X utf8` 可用；本机无 Go/Rust，Go 门禁用 `docker run --rm --cpus=4 --memory=6g -v 'C:/Users/nick/Documents/micamera/kanjia:/src' -v 'C:/Users/nick/Documents/micamera/.gocache-r42:/gomodcache' -w /src -e GOCACHE=/gomodcache/build -e GOMODCACHE=/gomodcache/mod golang:1.26-bookworm sh -c '…'`。
- 浏览器：`C:/Program Files/Google/Chrome/Application/chrome.exe`（Playwright `executable_path`）；生产采集用本机 Chrome + 登录，不在 NAS 装浏览器。
- 资源预算：CPU ≤4 核、内存 ≤6 GiB、容器 ≤6、测试录像 ≤5 GB；云 CI 优先。本轮无构建/容器/截图，资源零增量；审计目录 `docs/audits/round-71/` 4 个文件（≤10），`docs/audits/round-70/` 已从本地移除。
- 工具坑：PowerShell `>` 重定向产生 UTF-16（用 `Out-File -Encoding utf8` 或 python 写文件）；PowerShell 里 `gh --jq` 的引号与 `git rev-parse v0.37.0^{commit}` 的 `^` 需引号；`python` 不可用用 `py -3`；PowerShell `Get-Content` 会误显 UTF-8 中文（用 read 工具或 `py -3 -X utf8`）；`docker image inspect .Id` 不能跨守护进程比；审计证据中的宿主机卷路径写 `DATA/...`（`scripts/redact_evidence.py` 的 `volume-path` 规则会拦 `/volN/`）。

### 7. 下一步入口（新会话固定动作）

1. 读 `AGENTS.md`、`docs/production-runbook.md`、`docs/audits/README.md`、本报告 → 实际 `git status` / `git log -1` / 远端 / tag / Release / Actions 最新 run。
2. 核对用户最新要求；DNS 预检；生产只读基线（`/api/version`、`docker inspect`、`docker logs` ERROR 聚合、`/api/diagnostics/lens-states`、`docker images`）。
3. 读实际源码与有界验证 → 云 CI / 发布 / 部署 → 生产截图 → 新一轮审计文件夹与 `NEW SESSION HANDOFF`。
4. **下一轮建议**：① **KJ-R69-006**：请所有者确认 `policy_idle`（record=false/detect=false）镜头的连接策略（不拨号 / 退避）——它是当前最大的 WARN 来源（294 条 / 94 min，仅离线相机 C4）；② 可选 P3 日志降噪（KJ-R71-001 `live.go:238-244`、KJ-R71-003 `handlers_system.go:135-136`），放入下一个常规产品轮次并补测试；③ KJ-R70-007 移动端触控目标 ≥44 px（触控区扩展，不改视觉尺寸）；④ KJ-R70-008 导出抽屉「跨度」文案；⑤ KJ-R70-009 把 `check_frontend_assets.py` 接入 `scripts/gate.sh` 与 `ci.yml`；⑥ 观察 `RestartCount`（当前 1，计划内自重启后应保持）、WAL 大小（93.56 MB 稳定）、`/vol6` 74%（容器 overlay，与 kanjia 数据无关的容量压力）；⑦ 若需 `share.html` 验收，请所有者提供新的看板 token 或允许只读采集（KJ-R70-013）；⑧ 若在云端跑浏览器验收，考虑把 `verify_ui.py` / `capture_after.py` 接入 integration，并避开 scheduled-refresh 自重启窗口（KJ-R70-010）。
