# Round 52 报告：单个事件按需重新生成快照（v0.36.67）

- 正式版本：**v0.36.67**（`8916db9dbe2fcaa81e9e5c3fca7c2686530bb1e8`）；审计文档提交 `21f2507`（CI `50718559617` success）
- CI：`50710865293`（ci，`8916db9`）success；release `50710869617`（`8916db9`）success；Release 已发布 2026-12-21T01:59:54Z，`draft=false`，5 资产
- 生产镜像：`kanjia:v0.36.67`，`sha256:18727b999f415acf766e66536076cd583b7c04799527090b00d5401af8d59663`，2026-12-21T02:10:07Z 启动，`restarts=0`
- 回滚版本：v0.36.66（`3df2bbc`，镜像 `sha256:5625f89864aa444ea15102e1aa231ab2efb6a5f09ba531d85d250a62fc8c40ea`）；部署前备份 `kanjia-20261221-100807.db`
- 基线：v0.36.66（`3df2bbc`，生产 BEFORE，`runs/r52/probe-before.json` 02:00:04Z）；GitHub `main` 开工 `d63d692`（Round 51 文档），代码提交 `8916db9` 之后 `main=8916db9`；`compare v0.36.66...main` 领先 3（1 代码 + 2 审计文档提交）

## 一、用户成果表

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 快照缺失/失败/无可用画面时没有用户可触发的重新生成入口，只能等后台自动那次失败或永久停在终态 | v0.36.66：`thumbManager` 只有内部 `afterEventThumb` 自动入队；没有任何单事件重新生成 API/按钮；`ClaimEventThumb` 只接受 `pending`，终态无法再进队列；历史 24 条 `thumb_state=unavailable` 事件没有后续动作 | 事件详情 `#/events` 打开某事件时，在「事件快照」信息行下方出现独立「事件快照修复」区块（`.ev-snap-act`）：仅当服务端判定**有真实原始录像覆盖触发时刻**（`thumb_repair=true` + `source_coverage.available=true`）且快照处于 `unavailable/missing/failed` 终态时，显示「重新生成快照」按钮 `#evThumbRetry`；点击 `POST /api/events/{id}/thumb/retry`（单事件、无 body），弹窗保持打开、状态行就地变「快照生成中」，完成后原位替换大图与列表卡片封面（URL 带新 `v=thumb_updated_ms`），短片播放/短片重试不受影响；无原始覆盖、源过期或策略阻止时显示明确原因且不提供按钮 | v0.36.67，生产 v0.36.67（运行中） | **生产安全路径 PROD_VERIFIED**：生产 22892 条事件全量扫描，终态 `unavailable` 24 条全部 `raw_status=none`（无原始覆盖，`repair_offered=[]`）→ 详情 2716 新增提示区块「没有可回补的原始画面（原始录像没有覆盖触发时刻）」，无重试按钮；`POST /api/events/2716/thumb/retry` → 409 `thumb_no_source` 且事件行无变化（未写 `thumb_attempt/thumb_requested_ms`）；`?all=1` 与 `{"ids":[2716]}` → 400「快照重新生成只支持单个事件」；不存在事件 → 404；`ready` 事件 22900 → 200 `already_ready` 不改文件/attempt；未认证 → 401。截图 `shots-after/desktop/detail-nothumb-desktop.png`（`overflow_px=0`） | **生产真实回补成功路径 NOT_RUN**：生产没有自然「有原始覆盖但快照缺失」候选（详见 §四）；该路径由 LAB 真实媒体测试与 UI 夹具验证（`LAB_VERIFIED`），不冒充生产已验证 |
| 队列拥塞与源过期被混写；用户重复点击或并发请求时会重复排队，旧任务可能覆盖新结果 | v0.36.66：`scheduleThumbBackfill` 在入队被拒（队列满）时直接写 `unavailable/source_frame_expired`，把队列拥塞伪装成「原始录像未覆盖」；没有冷却；没有显式终态→`pending` 的受控状态迁移；文件/结果依赖 `thumb_attempt` CAS | 后端新增 `ClaimEventThumbRepair`（仅终态 `''/unavailable/missing/failed` 可 CAS 为 `pending`，`thumb_attempt+1`，记录 `thumb_requested_ms`，3000ms 冷却）与 `RevertEventThumbRepair`（入队失败回滚终态并保留原因）；`RequestThumbRepair` 按事件去重、入队重试、队列满返回 `ErrThumbQueueFull`（503，事件回滚原终态，不写 `source_frame_expired`）；新错误码 `queue_full / rate_limited / not_accepted` 与 `segment_open_timeout`；回溯成功前校验 JPEG 可解码尺寸，文件名含尝试号 `<id>-b<attempt>.jpg`，CAS 失败删文件不覆盖；已 `ready` 幂等返回 200、已有 `pending` 返回 200、冷却 429 带 `retry_after_ms` | v0.36.67，生产 v0.36.67 | 生产：2716 `POST` 被 409 拒绝后再次读取详情，`thumb_attempt` 仍为 null、`thumb_requested_ms` null、`thumb_state=unavailable`、`thumb_error=source_frame_expired`（无副作用）；22900 `ready` 请求前后 `thumb_path` 不变、`thumb_attempt` null（幂等）；`repair-api.json` 全部记录。LAB：`TestEventThumbRepairClaimAndRevert`（冷却 2000ms、并发/旧 rever 拒绝、终态→pending attempt+1）、`TestRequestThumbRepairQueueFullRollsBack`（128 队列满 → `ErrThumbQueueFull`、回滚 `unavailable/file_missing`、attempt 单调）、`TestEventThumbRepairEndpointStates`（202/200/409/429/503/404/400） | 生产队列当前 `pending=0`；真实 202→成功后 200 的生产路径 NOT_RUN；429 冷却与 503 入队失败只在 LAB 夹具触发 |
| 详情缺少快照修复状态/原因/冷却的可读展示；修复过程若整弹窗重绘会打断正在播放的短片 | v0.36.66：详情只有「事件快照」状态行，没有修复区块；旧 `doRetry` 会关闭并重开弹窗，且没有针对快照操作的局部刷新逻辑 | 前端 `events.js`：新增 `THUMB_REPAIR_REASON_LABEL`、`thumbRepairOffered(e)`、`thumbRepairReasonText(e)`；详情 `.ev-snap-act` 区块显示 pending 状态（含请求时间与第 N 次）、ready 提示「快照可用。（从原始录像回溯）」、可修复时按钮与冷却倒计时（`thumb_retry_after_ms` 到期自动恢复可点）、不可修复时原因；`doThumbRepair()` 不关闭弹窗，提交后只刷新快照区块/占位（`refreshThumb`），保持短片 `<video>` 节点与播放不受影响（`check` 只在短片签名变化时才 `paint`）；有界轮询 2.5s×20 原位更新；卡片仅当可修复时出现次级入口「打开详情重新生成快照」（`data-card-act="thumb"`），不在列表直接提交任务；详情点击按钮焦点落到 `#evThumbRetry` | v0.36.67，生产 v0.36.67 | 生产 BEFORE/AFTER 截图：`shots-before/desktop/detail-nothumb-desktop.png`（无新区块）→ `shots-after/desktop/detail-nothumb-desktop.png`（新增提示区块，短片仍「短片正在播放」）；`detail-failed` AFTER 新增「快照可用。」提示。LAB：`ui_harness.py` 81/81（真实 Chrome + 模拟后端 + 真实 6s WebM/JPEG）：同一弹窗 pending→ready 原位替换（`v=1797817189806`）、同 tick 双击只发 1 次 POST、冷却禁用→到期启用、503 时 `<video>` 节点同一且 `readyState=4` 仍播放、429/409 文案、卡片封面完成更新且 `window.__loadMark` 未变（无刷新） | 生产上没有可修复候选，因此生产页面中「重新生成快照」按钮/进行中/成功后原位替换均未出现（NOT_RUN）；LAB 覆盖 |

## 二、改动摘要（代码提交 8916db9，18 文件 +1392 / −30）

**数据库（只加列）**
- `events` 新增 `thumb_requested_ms INTEGER NOT NULL DEFAULT 0`（`internal/store/store.go` 增量迁移）；`Event` 新增 `ThumbRequestedMS` 与派生的 `thumb_repair`、`thumb_repair_reason`、`thumb_retry_after_ms`（HTTP 填充，不落库）。

**存储 CAS（`internal/store/events.go`）**
- `ClaimEventThumbRepair(ctx, id, nowMS, cooldownMS) (ThumbRepairClaim, error)`：`writeMu` 内读 `thumb_state/thumb_error/thumb_attempt/thumb_requested_ms`，仅终态可迁 `pending`（`thumb_attempt+1`、`thumb_requested_ms=now`、`thumb_updated_ms=now`，`WHERE id=? AND thumb_state=? AND thumb_attempt=? RETURNING thumb_attempt`）；`pending→already_pending`、`ready→already_ready`、冷却内→`rate_limited`+`RetryAfterMS`、竞争失败→`state_changed`。
- `RevertEventThumbRepair(ctx, id, attempt, origState, origError, prevRequestedMS)`：仅当本任务仍是该 attempt 的 `pending` 时回滚终态/原因/请求时间。
- 旧 `UpdateEventThumb`、`ClaimEventThumb`、`ExpirePendingThumbs` 保持不变并被回溯复用。

**运行时（`internal/runtime/thumbs.go`, `runtime.go`）**
- 单事件入口 `RequestThumbRepair(ctx, id) (ThumbRepairResult, error)`：读事件 → Claim（冷却/非终态直接返回）→ 入队 `manual_retry`（`requestedBy=ui`，去重，重复入队等待 50×20ms 后回滚 `task_busy`）→ 入队满则 `RevertEventThumbRepair` 并返回 `ErrThumbQueueFull`（原因 `queue_full`，非源过期）。
- 错误码扩展：`no_source`、`segment_open_timeout`、`queue_full`、`rate_limited`、`already_ready`、`already_pending`；`backfillThumb` 分类 `errSegmentOpen`、`no segment covers` 与其他 ffmpeg 失败；写文件前用 `jpeg.DecodeConfig` 验证尺寸，文件名 `<eventID>-b<attempt>.jpg`（`O_EXCL`），CAS 成功才发布；失败/被取代时清文件不覆盖现有 ready。
- 启动仍清理过期 `pending`（>2 分钟→`unavailable/source_frame_expired`）。

**HTTP（`internal/httpapi/event_thumb_retry.go`, `event_thumb.go`, `event_coverage.go`, `handlers_cameras.go`, `router.go`, `handlers_events_stream.go`）**
- 新路由 `POST /api/events/{id}/thumb/retry`（`requireAuth`）：拒绝批量参数/数组 body（400「快照重新生成只支持单个事件」）→ 重新读取并标注事件（`annotateEventMedia`：`raw_status`、`source_coverage`、`thumb_repair`）；按当前状态与覆盖判定返回 202（`accepted=true`、`thumb_state=pending`、`thumb_attempt`、`requested_at_ms`）或 200（`already_ready/already_pending`）或 409（`thumb_source_pending`/`thumb_coverage_unknown`/`thumb_no_source`/`thumb_repair_not_accepted`）或 429/503（带 `retry_after_ms`）/404；`accepted` 时写审计 `events.thumb_retry`。
- `annotateThumbRepair` 只在 `unavailable/missing/failed` 且 `anchorReadable`（事件起点落在可读录像段内）时给出 `thumb_repair=true`；否则原因 `source_pending/coverage_unknown/no_source`。
- SSE 仍用轻量 `annotateEventLight`（只派生 `clip_state` 与缩略图状态，不查库）。

**前端（`events.js`, `app.css`）**
- 如上；还扩展 `eventChanged` 比较 `thumb_attempt / thumb_requested_ms / thumb_retry_after_ms / thumb_repair / thumb_repair_reason`，列表 2.5s×20 有界轮询与详情轮询沿用并只在字段变化时更新；卡片占位与详情大图对 `ready` 用带版本 `v=` URL，loading/error 时显示占位状态。
- `.ev-snap-act` 区块样式（flex 换行、`overflow-wrap:anywhere`、按钮 `flex:0 0 auto`），390/320 无横向溢出。

**测试**
- `internal/store/events_thumb_test.go`：`TestEventThumbRepairClaimAndRevert`（claim/cooldown/already_*/revert/竞争/缺行）+ 旧迁移检查更新。
- `internal/runtime/thumbs_test.go`：`TestRequestThumbRepairClaimCooldownAndIdempotency`、`TestRequestThumbRepairQueueFullRollsBack`。
- `internal/runtime/thumb_real_media_test.go`：`TestRealMediaThumbRepairBackfillFromRawSegment`（ffmpeg 生成 320×240 H.264 12s 带红块 5–6s 的原始段；事件在 5.5s；`RequestThumbRepair` 被接受 → 轮询为 `ready/raw_segment`；JPEG 可解码 320×240 且事件时刻中心像素为红，证明从原始录像取到触发帧；重复请求 `already_ready` 且 attempt 不变）。在 `golang:1.26-bookworm` 容器内临时 `apt-get install ffmpeg` 运行通过（0.31s）。
- `internal/httpapi/event_thumb_repair_test.go`：`TestEventThumbRepairEndpointStates`（权限/批量拒绝/ready 幂等/pending/no_source/source_pending/rate limit 429/queue full 503/conflict/404/存储失败码），扩展 `clipTestLive` 支持 `RequestThumbRepair`。
- 测试与门禁见 §三。

## 三、验证（本地/云端/生产）

| 项目 | 结果 | 证据 |
|---|---|---|
| Go 全量门禁（docker golang:1.26-bookworm，4 核 6GiB） | BUILD_OK / VET_OK / `go test -p 2 -count=1 ./...` RC=0 / `go test -race store/runtime/httpapi` RC=0 / GATE_DONE | `runs/r52/gate.log`（runtime 50.146s、httpapi 111.462s、store 190.080s race） |
| 新增 Go 测试 | store / runtime / httpapi 全部通过（含 4 组修复状态机测试、真实 ffmpeg 取帧、SSE 标注） | `runs/r52/check3.log`、`gate.log`、`runs/r52/node-tests.log` |
| Node 单元测试（workspace/coordinator/lensstate/player/theme/workbench） | 97 tests / 97 pass / 0 fail | `runs/r52/node-tests.log` |
| UI 夹具（真实 Chrome headless + 模拟后端 + 真实 WebM/JPEG，81 项） | 81/81，page_errors 0，overflow 0（dark/light × 1440/1024/390/320） | `runs/r52/ui-harness.json`、`ui-harness.log` |
| 静态门禁 | `check_js_syntax` 27 文件 0 问题；`check_js_imports` 26 文件/161 导出/0 问题；`check_encoding` 925 文件 0 问题 | 各 `check_*.py` 输出（`runs/r52` 日志） |
| 部署守卫 pre | 0 failures；备份 `kanjia-20261221-100807.db`；回滚镜像 v0.36.66（5625f89864aa）在位；磁盘可用 852 GB | `runs/r52/guard-pre.log` |
| 部署守卫 post | 0 failures；running `kanjia v0.36.67 (8916db9) go1.26.12`，`restarts=0`；相机 5、人物 3、人脸 28、标签 3、录像索引 5968 不变；3 录像镜头 PASS_IDLE 预缓冲 11.5/13.3/13.2s；短片队列 `pending=0 total=21701`，硬失败 0、可恢复 395（WARN）；短片存储 24h 2053.9 MB / 总 8612.4 MB，文件校验 21701/21701、missing=0；pipeline 6 镜头 7876 帧无 stale；镜像内二进制 sha 与 Release 资产一致 `6650fb78…`；无新 ERROR | `runs/r52/guard-post.log` |
| 生产 API 安全检查 | 409 `thumb_no_source`（2716，无副作用）、400 批量（query/body）、404 not_found、200 `already_ready`（22900 不变）、401；`source_coverage.raw_status=none, span_ms=10000` | `runs/r52/repair-api.json`、`repair-api.log` |
| 生产全量只读扫描（部署前后） | 前后 22890→22892 条；`ready` 22866→22868，`terminal_unavailable` 24（不变）；24 条原因全部 `no_source`；可修复候选 `repair_offered=[]` | `runs/r52/probe-before.json`、`probe-after.json` |
| 生产流程状态（BEFORE/AFTER 真实 Chrome） | 2716 详情：BEFORE 无新区块；AFTER 出现「没有可回补的原始画面（原始录像没有覆盖触发时刻）」，短片视频仍在播、`repair=false`；22541 详情：BEFORE 只有「快照可用」行；AFTER 多出「快照可用。」提示；390/320 无溢出 | `runs/r52/flow-before.json`、`flow-after.json`、`shots-*/screenshot-index.json` |
| 生产截图 | BEFORE 24/24（v0.36.66，3df2bbc，01:50:19Z）、AFTER 24/24（v0.36.67，8916db9，02:19:27Z）；所有 `overflow_px=0`；截图包 68 条目（48 生产 + 11 LAB 资产 + README/index/SHA256SUMS） | `docs/audits/round-52/KANJIA-UI-ROUND-52-v0.36.67.zip` |

## 四、生产环境结论（真实看到什么）

- **部署后生产 v0.36.67**：容器 healthy、`restarts=0`，版本/二进制/镜像摘要与 Release 一致；摄影头/人物/人脸/标签/录像索引均保留，3 个 AI 目标录像镜头 idle 预缓冲正常，短片队列空，无新 ERROR。
- **真实用户在事件页能看到的变化**：打开一个旧的无缩略图事件（如 `camera-2/lens-1` 的 2716）时，详情里「事件快照」行下方出现带边框的说明「没有可回补的原始画面（原始录像没有覆盖触发时刻）」；打开「快照可用但短片失败」的事件（22541）时，快照行下方出现「快照可用。」提示，同时保留短片失败原因与「再次重试」按钮。短片播放/重试和原有布局未受影响。
- **没有看到「重新生成快照」按钮或真实 pending→ready**：生产当前全部 24 条终态事件的 `raw_status=none`（原始录像没有覆盖触发时刻），按设计不提供按钮、不排队；因此生产页面上修复按钮、`快照生成中`、完成后原位换图、冷却倒计时均 **NOT_RUN**，由 LAB 夹具（81/81）和真实 ffmpeg 媒体测试验证。
- **根因（本轮问题）**：Round 51 的快照生命周期只能由写入时的 `writeThumbResult` 触发一次，失败/缺失后没有受控的单事件重试入口；后台 `scheduleThumbBackfill` 在队列满时把拥塞写成 `source_frame_expired`；CAS 只允许 `pending`，终态无法再进入任务；前端没有独立的快照修复区块，且旧式整弹窗重建会打断短片播放。生产现状中历史无缩略图事件全部是真无原始覆盖（`raw_status=none`），不是新故障。
- **PAT 路径**：`flow-after.json`（02:19:24Z）与 `repair-api.json`（02:18:35Z）均为部署后真实生产页面/API 证据；`shots-after/desktop/detail-nothumb-desktop.png` 为真实生产截图（真实画面已用不透明蒙版遮挡）。

## 五、本地与服务清理（完成后数字）

清理清单：`runs/r52/cleanup-manifest.json`。

- 本地移除：`docs/audits/round-51`（9,915,475 B，含被 git 跟踪的 4 个 MD + 1 个 JSON，以及被忽略的 2 个 ZIP；已 `git rm` 以便下一提交记录删除）、`runs/r51`（366,801 B）、`runs/r52/{release67(236,152,229),shots-before(2,440,145),shots-after(2,433,877),lab(2,487,893),review(36,067)}`；合计 **253,832,487 B**。
- 生产清理：删除旧镜像 `kanjia:v0.36.65`（`ac39269532ea`）与 `/tmp/kanjia-image-v0.36.67.tar`（214,376,448 B）；保留运行中 `kanjia:v0.36.67`（`18727b999f41`）与回滚 `kanjia:v0.36.66`（`5625f89864aa`）；磁盘可用 852 GB。
- 云端产物清理：删除 Round 51 的 4 个 workflow run（`50640599183`、`50640602130`、`50646328636`、`50647314531`）的 8 个 artifacts，共 **882,964,731 B**（20→12 artifacts；1,328,426,469 B 剩余，保留 R52 两次运行与更早受保护产物）。
- 审计目录：`docs/audits/` 仅 `round-52/`（7 个文件）+ `README.md` + `MEDIA-PIPELINE-BASELINE.md`；历史报告与截图 ZIP 仅在 git 历史中（截图 ZIP 被 `.gitignore` 忽略，删除后本地不可恢复，已确认交付）。

## 六、NOT_RUN / 未验证 / 限制

- **NOT_RUN：生产真实成功回补**（202 接受 → `pending` → `ready` 原位换图）。原因：生产无自然「有原始覆盖但快照缺失」事件（22892 条中 24 条终态全部 `raw_status=none`）；不为了演示而伪造/注入生产数据，也不做历史批量回填。
- **NOT_RUN：生产自然 `thumb_state=pending/failed/missing` 样本**（本轮期间新事件快照均即时 ready）；状态机由 LAB 76+ 项 UI 夹具和 Go 单元测试覆盖。
- **NOT_RUN：生产故障注入**（删除文件/破坏权限/制造队列满/磁盘满）；相关分支仅在 LAB 与单元测试验证（503 queue full、429 限流、409 no_source/source_pending、404 missing）。
- **NOT_RUN：历史 24 条无原始素材事件的回补**（按任务书不做批量/历史补齐；页面给出明确原因；KJ-R52-006 DEFERRED）。
- **NOT_RUN：Safari/Firefox、自动重跑人脸识别、改动检测/录像策略、回放工作台改动**（不在本轮范围）。
- 已知限制：生产当前没有任何可点击「重新生成快照」的用户事件，要等某事件的原始录像索引覆盖其触发时刻而快照处于终态；此时单事件路径才会在真实环境走通（LAB 已验证）。

## 七、给下一轮的单点建议

**下一轮主交付建议（单点）**：在事件详情/列表做「快照回溯来源可解释性 + 有覆盖但暂不可用的自然回流监测」——先只读盘点生产「原始录像有覆盖但快照不可用」的真实边界（包括录像段写入中的 `source_pending`、`coverage_unknown`、开段闭合后自动转可修复），用只读巡检与有界状态显示确认是否能在不写生产的情况下等到第一个真实可修复事件；或按负责人优先级转向回放端到端首帧准确度与性能测量。不要在本轮基础上做批量历史回补。
