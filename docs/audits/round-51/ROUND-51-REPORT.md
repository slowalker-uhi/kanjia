# Round 51 报告：事件快照与短片独立生命周期（v0.36.66）

- 正式版本：**v0.36.66**（`3df2bbc9658e79ed8de3ec7028504acea1c687db`）
- CI：`50640599183`（ci，`3df2bbc`）success；release `50640602130`（`3df2bbc`）success；Release 已发布 2026-12-20T15:00:47Z，`draft=false`，5 资产
- 生产镜像：`kanjia:v0.36.66`，`sha256:5625f89864aa444ea15102e1aa231ab2efb6a5f09ba531d85d250a62fc8c40ea`，2026-12-20T15:07:52Z 启动，`restarts=0`
- 回滚版本：v0.36.65（`930eea2`，镜像 `sha256:ac39269532eaa0e3d863dd240863d841fd507fa1e02c7c0a9eca06267a2d4424`）
- 基线：v0.36.65（`930eea2`，生产 BEFORE，`runs/r51/probe-before.json` 12:49:22Z）；GitHub `main` `3df2bbc`（发布后，`compare v0.36.66...main` identical）；审计文档提交 `7619063`（删除 Round 50 审计目录、新增 Round 51），CI `50646328636` success

## 一、用户成果表

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 「偶尔无快照」：事件卡片/详情只显示「无快照」，不知道是遮挡、编码失败、文件缺失还是没生成 | v0.36.65：`writeThumb` 任何失败都 `return ""`；DB 无快照状态字段；卡片只加 `.missing` 类显示「无快照」；详情无快照状态行 | 事件页 `#/events` 卡片占位与详情「事件快照」行显示快照状态与原因：`快照可用 / 快照生成中 / 无可用画面 / 快照生成失败 / 快照文件缺失`，原因中文化（如「原始录像没有覆盖触发时刻」「触发帧是遮挡画面」）；触发帧不可用（空 RGB/遮挡）时后台有界回溯原始录像（最多 3 次），成功变 `raw_segment` 可用，失败/过期落明确终态 | v0.36.66，生产 v0.36.66（运行中） | 生产 API `probe-after.json`：详情 2716 `thumb_state=unavailable, thumb_error=source_frame_expired`，22541 `thumb_state=ready`；`thumb` 端点 2716 → 404 `thumbnail_unavailable`、22541 → 200 jpeg 95,997 B；生产流程 `flow-after-checks.json` 19/19：详情 2716 显示「事件快照 无可用画面（原始录像没有覆盖触发时刻）」；详情 22541 显示「事件快照 快照可用」；截图 `shots-after/`（24 张）与 `extra-detail-2716-state.png`、`extra-detail-failed` | 历史 24 条旧事件无原始素材（`raw_status=none`）无法回溯，只显示原因（KJ-R51-006 DEFERRED）；生产自然快照 pending/failed 样本本轮未出现（LAB 验证，NOT_RUN） |
| 「刷新后才有封面/状态」：实时到达的新事件卡片状态不对，要刷新页面或重开详情 | v0.36.65：SSE 只发原始 `store.Event`，没有 `clip_state`/`raw_status`/`thumb_state`；`publishEvent` 早于 `registerEventClip`，实时事件 `clip_state` 恒为 `none`，前端轮询不启动；列表无轮询；详情轮询只在短片 pending 时启动 | 事件页实时到达的卡片直接带派生状态（SSE 轻量标注 `annotateEventLight`，不查库）；发布顺序改为先注册短片再取最新事件行再发布；列表有界轮询（2.5s×20，每 tick ≤4 事件），详情独立轮询快照与短片，原位更新卡片/详情，不刷新、不重开弹窗；缩略图 URL 带版本 `v=`，非 ready 响应 `no-store`，不缓存旧 404 | v0.36.66，生产 v0.36.66 | 生产流程自然事件 22592：卡片 `{main: 正在生成, shot: 快照可用, videos: 0}`；详情打开即显示「事件快照 快照可用」「事件短片 短片生成中」且无 `<video>`；10.5 秒后同一详情原位出现播放器（video 2560 宽、currentTime 1.87s、「短片正在播放」），页面未刷新（marker alive）；关闭后列表卡片更新为「可播放（0:16）」；截图 `extra-detail-pending.png`、`extra-detail-ready.png` | 生产自然快照 pending 原位替换为 LAB 验证（ui_harness 45/45）；短片 pending→ready 已生产验证 |
| 「封面有了，短片仍生成中或不能播，分不清原因」：快照与短片混成一个状态 | v0.36.65：卡片占位显示短片状态（如「可播放（0:18）」）；详情没有独立快照行；快照失败/短片失败/无原始素材文案混在一起 | 卡片主状态=短片生命周期（可播放（实际时长）/正在生成/生成失败可重试/当前无法恢复/未生成短片）；占位=快照状态；详情媒体区短片不可播时显示快照大图+短片状态与原因，不渲染黑色 `<video>`；详情信息行同时有「事件快照」「事件短片」「原始录像（事件本体）」；快照失败不阻塞短片播放 | v0.36.66，生产 v0.36.66 | 生产流程 22541：`video=false`、`imgW=960`、快照行「快照可用」+ 短片行「短片生成失败，可重试（服务重启导致生成中断）」+「事件 #22541 · 后端状态：生成失败（服务重启导致生成中断）」；2716：`video=true`（2560 宽，t=2.31）、快照行「无可用画面（原始录像没有覆盖触发时刻）」；BEFORE/AFTER 24+24 张生产截图对照（v0.36.65 → v0.36.66，`overflow_px` 全 0） | 浏览器不支持的短片编码转码兜底沿用现有路径；Safari/Firefox NOT_RUN |
| 重试短片会关闭并重开弹窗、状态闪烁 | v0.36.65：`doRetry` 后 `m.close(); openDetail(id)`；轮询重启 | 详情内原位重试：显示「事件 #ID · 后端状态：…」与「再次重试」，保留事件 ID、请求时间、后端状态；重试/轮询不关闭弹窗；无原始素材的事件不显示重试入口，不无限重试 | v0.36.66，生产 v0.36.66 | LAB `ui_harness.py` 45/45（原位重试/轮询/不重开/防重复）；生产 2716 无重试按钮、22541 有重试按钮且快照/短片独立；生产流程 19/19 | 生产实际点击「再次重试」成功生成短片的样本本轮未出现（既有 395 条 recoverable 未批量重试，按策略不批量操作） |

## 二、「偶尔无快照 / 刷新后才有 / 封面有了短片仍生成中」的真实根因

1. **缩略图生成没有结果模型（KJ-R51-001）**：`internal/runtime/motion.go:678` 的 `writeThumb(lens, f, dets) string` 在空 RGB、非法尺寸、遮挡画面（`decode.IsConcealment`）、JPEG 编码失败、目录创建失败、文件写入失败时全部静默 `return ""`；事件行只有 `thumb_path`，没有任何状态/原因/更新时间/来源/尝试次数字段，也没有重试或从原始录像回溯。生产 DB 探针（`runs/r51/db-before.json`）显示 22490 条事件中 `thumb_path` 为空 24 条（全部旧事件，近 24h 0 条；motion 18 / person 5 / pet 1），近 48h 3651 条事件缩略图文件全部存在、缺失 0 → 现行「偶尔无快照」不是近期文件丢失，而是生成失败被吞掉 + 旧事件无原始素材。
2. **实时事件缺少派生状态（KJ-R51-002）**：SSE 流（`handlers_events_stream.go`）直接序列化原始 `store.Event`；探针 `runs/r51/sse_probe.py` 捕获的 3 个实时事件 SSE 键 17 个，只有 `clip_path`/`thumb_path` 等存储字段，没有 `clip_state`/`raw_status`/`thumb_state`；同 ID 详情 API 有 `clip_state`（ready/pending/pending）与 `raw_status=none`。前端卡片占位显示短片状态（`main.state`），不是快照状态；旧版缩略图 URL 无版本参数，非 ready 一律 404 且 `Cache-Control: max-age=86400`，浏览器缓存旧 404 → 刷新后/重开后状态才变。
3. **实时事件发布顺序竞态（KJ-R51-003）**：`recordMotionEvent`/`recordAIEvent`/`recordRuleEvents` 先 `publishEvent` 后 `registerEventClip`，发布时事件行还没有 clip 字段，`annotateEventLight` 派生 `clip_state=none`，前端 `needsPoll` 为假不启动短片轮询；卡片停在初始状态直到刷新。
4. **前端没有快照生命周期（KJ-R51-004）**：列表无轮询；详情轮询只在 `clip_state==='pending'` 启动；重试 `m.close(); openDetail(id)` 重开弹窗；没有「事件快照」状态行；快照失败与短片失败文案混用。
5. **历史旧事件无原始素材（KJ-R51-006）**：24 条旧事件 `thumb_path=''` 且 `raw_status=none`（原始录像未覆盖触发时刻），无法回溯；新版明确显示「无可用画面（原始录像没有覆盖触发时刻）」，不显示重试。

## 三、交付内容（代码）

- **DB（只加列，兼容旧库）** `internal/store/events.go`、`internal/store/store.go`：`events` 新增 `thumb_state`、`thumb_error`、`thumb_updated_ms`、`thumb_frame_ms`、`thumb_source`、`thumb_attempt`（`ALTER TABLE ... ADD COLUMN`）；`InsertEvent`/`eventColumns`/`scanEvent` 同步；新增 `EventThumbMeta`、`UpdateEventThumb(ctx, id, attempt, path, meta) (bool, error)`（CAS `WHERE id=? AND thumb_attempt=?`）、`ClaimEventThumb(ctx, id) (int, bool, error)`（`RETURNING thumb_attempt`）、`ExpirePendingThumbs(ctx, beforeMS) (int64, error)`。
- **运行时缩略图** 新增 `internal/runtime/thumbs.go`：`writeThumbResult(lens, f, dets) thumbOutcome`（`pending/no_rgb_frame`、`failed/invalid_dimensions`、`pending/concealment_frame`、`failed/jpeg_encode_failed|thumb_dir_failed|thumb_write_failed`、`ready/trigger_frame`）；`thumbManager`（单 worker、队列上限 128、按事件去重、关闭等待 ≤5s）；`afterEventThumb` 仅对 pending 入队；`backfillThumb` 最多 3 次从原始录像 `nativeFrame` 取帧（2s/4s 退避），成功写 `<eventID>-b.jpg` 并 CAS 落 `ready/raw_segment`，终态 `failed`（编码/目录/写入）或 `unavailable`（`source_frame_expired` 等）；`Runtime.Start` 启动时把 >2 分钟的 pending 过期；`motion.go`/`ai.go` 三个事件创建点改用 `writeThumbResult` 并在事件行写入 `Thumb*` 字段；发布顺序改为 `registerEventClip` → `GetEvent` 取最新行 → `publishEvent`/`notifyEvent` → `afterEventThumb`。
- **HTTP**：新增 `internal/httpapi/event_thumb.go`（`checkThumbFile` 校验 JPEG 魔数、`thumbStateOf` 状态机、`annotateThumb`）；`event_coverage.go` 增加 `annotateEventLight(e)`（只派生 `clip_state` + `thumb_state`，不查库/不查录制器），`annotateEventMedia` 与 SSE 流均调用；`handlers_events.go` `handleEventThumb` 按状态返回：pending → 425 `thumbnail_pending`「快照生成中」+ `no-store`；unavailable → 404 `thumbnail_unavailable`「没有可用画面」；missing → 404 `thumbnail_missing`「快照文件缺失」；failed → 500 `thumbnail_failed`「快照生成失败：…」；`?w=` 解码失败 500 `thumbnail_unreadable`；ready 保留 `private, max-age=86400` 与缩放。列表/详情响应自动带 `thumb_state`/`thumb_error`（由 `annotateEventMedia` 填充）。
- **前端** `internal/web/dist/assets/js/views/events.js`、`app.css`：独立状态词表 `THUMB_LABEL`/`THUMB_CLS`/`THUMB_ERROR_LABEL`；`thumbStateOf`（旧行兼容）、`thumbURL(e,w)` 带 `v=thumb_updated_ms||thumb_attempt||1`；`snapBlock`/`cardShot` 卡片占位显示快照状态与原因、`noimg` 占位；`eventChanged` 比较 thumb_*/clip_*/raw_status；列表有界轮询（`pollTries` 20 次 × 2.5s，每 tick ≤4 事件，`applyFresh` 终态清理）；详情 `needsDetailPoll = clip pending || thumb pending`、`refreshThumb` 原位替换 `.ev-shot` 与 `[data-thumb-info]`、短片就绪时 `paint(fresh)` 原位切播放器；`#evClipPlayState`（aria-live）显示首帧/已收到数据/正在播放/兼容转码/无法播放；详情新增「事件快照」行；重试原位更新（保留事件 #ID、请求时间、后端状态）。
- **测试**：`internal/runtime/thumbs_test.go`（结果分类 + 队列边界/去重）、`internal/store/events_thumb_test.go`（CAS/过期/迁移兼容）、`internal/httpapi/event_thumb_test.go`（状态码矩阵 + SSE 标注）、`runs/r51/ui_harness.py`（45 项 UI 检查）。
- **文档**：`CHANGELOG.md`（v0.36.66）、`docs/release-notes-v0.36.66.md`、`docs/ui-feature-map.md`（Round 51 变更表）。

## 四、生产验证

- **开工基线**（`probe-before.json`，12:49:22Z，v0.36.65 `930eea2`）：`record_mode=ai_targets`、`ai_enabled=true`、`event_clip_enabled=true`、`live=720/h264`；5 相机 6 镜头；事件 22204：可播放 21286 / 生成中 1 / 可恢复失败 224 / 无可用源素材或策略阻止 100 / 无短片 593；列表 200 条 `thumb_path` 全有、无 `thumb_state` 字段（旧版）。
- **BEFORE 截图**：24 张，生产 v0.36.65，2026-12-20T15:01:52Z 起，`overflow_px` 全 0；BEFORE 流程证据 `flow-before.json`（卡片 `shot` 显示短片状态 `可播放（0:18）`；详情 2716 无快照行；详情 22541 仅失败文案）。
- **部署**（`runs/r51/deploy.log`、`guard-post.log`）：`guard pre` 0 failures（备份 `kanjia-20261220-230620.db`，回滚镜像 v0.36.65 在位，磁盘可用 850 GB）；镜像 tar sha256 `2c4ec7a9…` 本地/远端一致，上传 39.7s，加载为 `kanjia:v0.36.66`，容器 `healthy`，`restarts=0`，启动 2026-12-20T15:07:52Z；`guard post` 0 failures（版本 `kanjia v0.36.66 (3df2bbc) go1.26.12`，镜像内二进制 `b9151538…` 与发布 manifest 一致，相机 5→5、人物 3→3、人脸 28→28、标签 3→3，录像索引 6338 段，3 个 AI 目标镜头 PASS_IDLE 预缓冲 12.5/11.4/11.5 秒，短片队列 pending=0 total=21386、hard=0 recoverable=395（WARN），短片文件 verified 21386/21386、missing 0，pipeline 6 镜头 8355 帧 stale=none，无新 ERROR）。
- **部署后只读探针**（`probe-after.json`，15:10:01Z，v0.36.66 `3df2bbc`）：事件 22577：可播放 21386 / 生成中 0 / 可恢复失败 395 / 无可用源素材或策略阻止 100 / 无短片 696；列表行带 `thumb_state`（旧行 `thumb_updated_ms=null`）；详情 2716 `thumb_state=unavailable, thumb_error=source_frame_expired, clip_state=ready`；22541 `thumb_state=ready, clip_state=failed, clip_status=recoverable, clip_error=restart`；19506 `thumb_state=ready, clip_state=unavailable, clip_error=no_source`；`thumb` 2716 → 404 `thumbnail_unavailable`，22541 → 200 jpeg 95,997 B `ffd8ff`。
- **AFTER 截图**：24 张，生产 v0.36.66，2026-12-20T15:09:00Z 起，`overflow_px` 全 0；另 3 张生产交互补图（详情 2716 状态、详情 pending、详情 ready）。
- **生产流程**（`runs/r51/flow.py`，真实 Chrome，v0.36.66）：**19/19**（`flow-after-checks.json`，15:19:18Z）：
  - 详情 2716：快照状态行「事件快照 无可用画面（原始录像没有覆盖触发时刻）」+ 短片可播放（video 2560 宽、t=2.31）；不再出现旧文案「这次没有留下快照」。
  - 详情 22541：快照可用（img 960 宽）+「短片生成失败，可重试（服务重启导致生成中断）」+ 无黑色 `<video>` + 事件 #22541 后端状态。
  - 自然新事件 22592：卡片「正在生成」+ 占位「快照可用」+ 无 `<video>`；详情打开显示「事件快照 快照可用」「事件短片 短片生成中」且无 `<video>`；10.5 秒后同一详情原位出现播放器（video 2560 宽、t=1.87、「短片正在播放」），页面未刷新；关闭后列表卡片更新为「可播放（0:16）」；页面 JS 错误 0。
- **清理后复查**：生产保留 `kanjia:v0.36.66`（运行中）与回滚 `kanjia:v0.36.65`；`/tmp/kanjia-image-v0.36.66.tar` 删除；旧镜像 v0.36.64 删除；磁盘可用约 850 GB。

## 五、LAB 验证（非生产）

- Go 门禁（`golang:1.26-bookworm`，`runs/r51/gate.log`）：`gofmt` 修正后 `BUILD_OK`、`VET_OK`、`TEST_RC=0`（`go test -p2 -count=1 ./...`）、`RACE_RC=0`（store 188.815s / runtime 47.595s / httpapi 111.023s）。
- Node 测试：`node --test` 97/97 通过（workspace/coordinator/lensstate/player/theme/workbench）。
- UI 夹具（`runs/r51/ui_harness.py`，mock API + 真实 Chrome）：**45/45**，页面错误 0；覆盖 11 个事件状态矩阵（ready+pending、pending+ready、unavailable+pending、failed+ready、missing+unavailable、pending+pending→ready+ready、ready+ready 真实 WebM 播放、15s/22s 原位替换、unavailable+blocked、旧行无 thumb_* 字段、API ready 但端点 404 → onerror 占位）、列表轮询、详情原位轮询、重试不重开、缩略图版本参数、暗/亮 × 1440/1024/390/320 溢出 0。
- 静态检查：`check_js_syntax` 27 文件 0 问题；`check_js_imports` 26 文件 161 导出 0 问题；`check_encoding` 921 文件 0 问题。
- 真实媒体：缩略图生成测试用真实 `decode.Frame`（渐变 64×48 生成 JPEG FFD8FF 落盘；遮挡/空帧/非法尺寸分类）；短片播放用 6s 合成 WebM（`gen_media.py`）。

## 六、清理（本地 / 生产 / 云端）

- 本地：删除 `docs/audits/round-50/`（已交付的 Round 50 报告与截图 ZIP，9,563,688 B，历史在 git 历史中）；删除 `runs/r50/`（Round 50 脚本与日志，693,791 B）；删除 `runs/r51/` 下 `release66/`（236,096,453 B）、`shots-before/`、`shots-after/`、`lab/`、`review/` 等中间产物（ZIP 已生成并校验）；合计释放 254,483,632 B。保留 `docs/audits/round-51/` 7 个交付文件与 `docs/audits/README.md`、`MEDIA-PIPELINE-BASELINE.md`。
- 生产：删除旧镜像 `kanjia:v0.36.64`（`9c39753c8779`）；删除 `/tmp/kanjia-image-v0.36.66.tar`（214,362,112 B）；保留运行中 `kanjia:v0.36.66`（`5625f89864aa`，healthy）与回滚 `kanjia:v0.36.65`（`ac39269532ea`）；磁盘可用 850 GB；未触碰真实录像、事件、人物库、配置与数据库备份。
- 云端：删除 Round 50 运行（`50601407993`、`50601443496`、`50606097802`、`50606147266`、`50610426974`）的 10 个 GitHub Actions 工件（1,103,759,843 B），工件总数 22 → 12（2,432,123,000 → 1,328,363,157 B）；保留 Round 51 运行（`50640599183`、`50640602130`）与受保护的更早工件；保留所有正式 Release 与标签。

## 七、NOT_RUN / 未验证

- 生产自然 `thumb_state=pending` / `failed` / `unavailable` / `missing` 事件样本：NOT_RUN（`flow-after-checks.json` `thumb_state_scan` 四桶均为空；生产窗口内新事件缩略图均即时 ready）。状态机由 LAB 夹具与 Go 测试覆盖。
- 生产历史事件快照批量回填：NOT_RUN（按任务书不做历史批量补齐；24 条旧事件 `raw_status=none`，KJ-R51-006 DEFERRED）。
- 生产故障注入（删除缩略图文件、写权限失败、断电、磁盘满）：NOT_RUN。
- 真实遮挡画面触发缩略图 pending→回溯：LAB_VERIFIED；生产自然样本 NOT_RUN。
- 生产实际点击「再次重试」并成功生成短片的样本：NOT_RUN（未对 395 条 recoverable 做批量重试）。
- Safari / Firefox、IME 快捷键、概览/实时墙/多路布局/回放工作台改动：NOT_RUN（不在本轮范围）。

## 八、下一轮建议

- **单一建议主线**：事件快照的「按需单事件回补」——对旧的无缩略图事件（`thumb_path=''`，有原始录像覆盖的）提供与短片重试同风格的单事件「重新生成快照」入口（复用本轮 `thumbManager`/`nativeFrame`/CAS 状态机，默认不批量、不无限重试），并观测生产自然 pending/failed 快照样本完成端到端验收。本轮已把状态机、CAS 与回溯路径做好，但默认不触发历史回填；下一轮可把入口和观测补齐，使历史事件封面也能按需恢复。

## 附：交付物（docs/audits/round-51/）

- `ROUND-51-REPORT.md`（本文件）
- `AUDIT-ROUND-51.md`（KJ-R51-001…006 + 历史条目状态表 + 生产巡检 + NOT_RUN）
- `UI-UX-ROUND-51.md`（快照/短片独立状态、占位与详情对照、无障碍、移动端）
- `GITHUB-REVIEW-ROUND-51.md`（开工基线、发布/CI/资产、compare、复审包）
- `ui-event-snapshot-round-51.json`（脱敏证据包：版本/资产、探针、流程、守卫、截图索引、问题）
- `CODE-REVIEW-PACK-ROUND-51.zip`（固定 commit 源码快照 + meta/diffs/source/manifest）
- `KANJIA-UI-ROUND-51-v0.36.66.zip`（BEFORE 24 + AFTER 24 生产截图 + 交互补图 + LAB 夹具与日志 + 索引/README/SHA256SUMS）
