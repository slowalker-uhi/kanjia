# Round 46 报告 — 事件页可播放事件收件箱（v0.36.58）

> 交付版本：**v0.36.58**（commit `13f57b5b666e65683cffd838f2e605a2736e3a15`，CI 50461754002，release 50461758066，发布于 2026-12-19T07:51:33Z）。
> 生产：镜像 `sha256:8907ca191f135371201db35e70a747908c0f4743ac770d15d7462cf1d69b2968`，启动于 2026-12-19T08:02:28Z，健康、restarts=0；回滚版本 v0.36.57（`60a3bde`，镜像 `b31866dc015f…`）；部署前备份 `kanjia-20261219-160059.db`（digest `7a1f7d7b9bbf2c27`）。
> 本轮不改动负责人的 AI 目标录像配置（`record_mode=ai_targets`、前 5s 后 10s、fallback true），不改变原始录像质量与实时墙；不删除任何事件、短片或历史失败记录。

## 一、用户成果表

| 用户问题 | 旧行为与版本 | 新行为与页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 不知道有多少事件短片可播、多少失败可恢复、多少无素材 | v0.36.57 事件页只有「仅有切片/无切片」二元筛选（`clip_path` 判定），没有状态汇总，API 无状态计数 | 事件页顶部新增**状态汇总条**（`#evBand`）：可播放 / 生成中 / 可恢复失败 / 无可用源素材或策略阻止 / 当前筛选命中，全部来自真实 API（`/api/events` 的 `clip_summary`）；点击任一项按该状态筛选（`clip_state` 参数，复用现有筛选并持久化），再点取消；不新增导航 | v0.36.58 已部署 | 生产 v0.36.58：汇总 `total 20190 / playable 19359 / generating 0 / recoverable 139 / unavailable 99 / none 593`；五个筛选列表总数与汇总逐项一致；非法 `clip_state` 返回 400 与可读消息（`ui-events-round-46.json`、`flow-after.json`） | 生产探测时 `generating` 自然为 0，非零生成态由 LAB 验证（2 条） |
| 卡片不知道能做什么、该点哪里 | v0.36.57 卡片在 `.ev-sub` 里用一行小字显示「短片可播放 / 生成中 / 生成失败，可重试…」，没有主操作 | 每张卡片**一个主状态 + 一个主操作**：可播放（实际时长）→ 播放短片；正在生成 → 查看进度（自动刷新不重开弹窗）；生成失败，可重试 → 重试此事件；当前无法恢复 → 查看原因（原始录像存在时另给「跳转原始录像」）；未生成短片 → 查看详情。短片、原始录像、策略原因分开展示 | v0.36.58 已部署 | 生产三视口（1440 / 390 / 320）`events-band-*`、`events-filter-*`、`event-playable-detail-*`、`event-unavailable-detail-*` 实拍；可播放事件 20207 实际播放（2560×1440 HEVC，实际时长 0:17，实际覆盖 16:11–16:11，click→ready 814 ms / 635 ms / 839 ms）；不可恢复事件 19506 详情无重试按钮 | Safari / Firefox 未测（NOT_RUN） |
| 重试短片会关闭并重开弹窗，可被重复点击，失败原因不可读 | v0.36.57 重试按钮 POST 后 `m.close(); openDetail(id)` 重开弹窗；pending 轮询只认 `clip_state==="pending"`；后端无在途去重，`unavailable/blocked` 重复调用仍返回 200 | 单事件重试原地进行：POST `/api/events/{id}/clip` 进行中按钮禁用并防重复（`retryBusy`），弹窗内每 2.5s 轮询并在状态变化时原地重绘（不关不重开）；失败时显示可读原因 + 「再次重试」，保留事件 ID、请求时间与后端状态；成功后原地切到播放器（实际时长/实际覆盖/编码兼容回退）。后端在途去重返回 409 `clip_retry_in_progress`，`blocked`→409 `clip_blocked`，`unavailable`→409 `clip_no_source`，裁剪失败→502 `clip_cut_failed` | v0.36.58 已部署 | 生产真实重试：19506（可恢复，无原始素材）→ 409 `clip_no_source` → 1.58s 后 `unavailable/no_source`；17556（可恢复，`no_anchor`，原始录像部分覆盖）→ 502 `clip_cut_failed` → `failed/cut_failed`。LAB：pending→ready 原地轮询不重开弹窗、双击只发 1 次 POST、失败显示原因并可再次重试 | **生产窗口内没有出现「pending→ready」成功重试**：可恢复事件均为无素材/无锚点，成功路径仅在 LAB 验证（LAB_VERIFIED）；未做批量回填，剩余 137 条可恢复事件保持原状 |
| 缩略图缺失时占位只有「无快照」 | v0.36.57 `.ev-shot-ph` 只显示「无快照」，看不出事件类型、镜头、时间与短片状态（KJ-UI-R21-001） | 占位改为三行：事件类型（颜色点 + 标签）+ 镜头名、时间（HH:MM）、短片状态（可播放/正在生成/生成失败/当前无法恢复/未生成短片），只用现有主题色与图标；暗/亮主题、390/320 可读，文字不压住状态徽标 | v0.36.58 已部署 | LAB 断言占位文本（32/32 通过）；生产 AFTER 截图 26 张含暗/亮与三视口，页面 overflow 0 | 占位仅在缩略图 404 时显示；无真实「无缩略图」生产样本（LAB 验证） |
| 部署守卫长期报 `event clip failures failed=138/139` WARN，掩盖真正的硬失败 | v0.36.57 `ClipUsage.Failed = failed + recoverable`，守卫把历史可恢复失败合计当硬失败 | `ClipUsage` 新增 `recoverable`（`clip_status='recoverable'`），`Failed` 仍是历史合计；守卫计算 `hard = failed − recoverable`：硬失败为 0 时 `event clip failures` PASS，并单列 `event clip recoverable` WARN；新增 2 个守卫测试（32 OK） | v0.36.58 已部署 | 生产部署后守卫：`PASS event clip failures hard=0 recoverable=139 total_failed=139`、`WARN event clip recoverable recoverable=139`，0 FAIL | 137 条可恢复事件未重试/未删除（按约束保留） |

## 二、实现与验证

### 后端
- `internal/store/events.go`：`EventFilter` 新增 `ClipState`（`playable|generating|recoverable|unavailable|none`）；新增 `EventClipSummary{Total,Playable,Generating,Recoverable,Unavailable,None}` 与 `Store.EventClipSummary(ctx, f)`（复用同一 `eventWhere` 过滤，只清 `ClipState`，其余筛选与旧 `has-clip` 语义一致）；`ClipUsage` 新增 `Recoverable`。
- `internal/httpapi/handlers_events.go`：`/api/events` 解析 `clip_state`（非法返回 400「clip_state 必须是 playable、generating、recoverable、unavailable 或 none」），响应新增 `clip_summary`；`handleEventClipRetry` 把哨兵错误映射为 409 `clip_retry_in_progress` / 409 `clip_blocked` / 409 `clip_no_source` / 502 `clip_cut_failed`，保留 404。
- `internal/runtime/clips_backfill.go`：`RetryEventClip` 增加在途去重（`Runtime.clipRetryMu/clipRetry`，第二个并发调用返回 `ErrClipRetryInProgress`）；`blocked`→`ErrClipBlocked`，`unavailable`→`ErrClipNoSource`；裁剪前置 `processing`；失败写入 `failed/cut_failed` 并返回 `ErrClipCutFailed`。
- `scripts/deploy_guard.py`：`clip_verdicts` 拆分硬失败与可恢复失败。

### 前端（`internal/web/dist/assets/js/views/events.js`、`app.css`、`evctx.js`）
- 状态汇总条 `#evBand`（真实计数 + 当前筛选命中；点击设置 `state.clipState` 并经 `clip_state` 重新加载；`evctx.js` 持久化并校验）。
- 卡片 `clipMain(e)` 映射：ready/partial → 可播放（实际时长）/ 播放短片；pending → 正在生成 / 查看进度；failed → 生成失败，可重试 / 重试此事件；missing/unavailable/blocked → 当前无法恢复 / 查看原因（+ 跳转原始录像）；none → 未生成短片 / 查看详情。
- 缩略图占位三行（类型/镜头、时间、短片状态）。
- `openDetail(id, opts)` 重写：原地 `paint(e)`、`startPoll`（2.5s ×20，状态变化才重绘，`busy` 守卫）、`doRetry()`（`retryBusy` 防重复、`retryAt` 请求时间、`retryMsg` 可读失败、成功后原地更新为播放器，失败保留弹窗与事件 ID）；`applyFresh` 同步列表与汇总；SSE `acceptLive`/`applyPending` 遵循 `clipState` 并更新汇总计数。

### 门禁与测试
| 门禁 | 结果 |
|---|---|
| gofmt / go build / go vet | 干净 / OK / OK（docker golang:1.26-bookworm，4 核 6 GiB） |
| `go test -p 2 -count=1 ./...` | `TEST_RC=0` |
| `go test -race`（httpapi/store/runtime） | `RACE_RC=0`（92.907s / 153.964s / 35.430s） |
| 真实媒体（recorder） | 6 项 PASS：AITargetsIdleNoWrite、AdjacentTargets、HighBitrateRing、HEVCAndHighBitrateBound、EventClipFromRing、EventClipHEVC |
| 节点测试 | 43 pass / 0 fail（coordinator 13、theme 5、lensstate 25） |
| 守卫测试 | 32 tests OK |
| JS 语法 / 导入 / 编码 | 25 文件 0 / 24 文件 109 导出 0 / 904 文件 0 |
| 凭据扫描（暂存） | 12 项，0 发现 |
| LAB UI harness（mock API + 真实 Chrome） | 32/32 通过，0 页面错误；页面级 overflow 在暗/亮 × 1440/390/320 全为 0；汇总条自身横向滚动仅在 390（197px）/320（267px） |

## 三、部署与生产验收

| 项 | 结果 |
|---|---|
| 部署前守卫 | 0 failures；`data_dir /vol5/1000/kanjia`；上一镜像 v0.36.57；DB 完整性 OK；相机 5；录像索引 7195；磁盘可用 850 GB；备份 `kanjia-20261219-160059.db` |
| 发布资产 | tar 214,345,216 B（sha256 `2f5edd33…`）、二进制 21,663,824 B（sha256 `ef2e92fa…`）、镜像内二进制 `1ec1417b…`、manifest 620 B；5 个资产 |
| 部署 | 上传 tar 39.6s，远端 sha 校验一致；`docker load` 镜像 `8907ca19…`；`.env` 备份后 `KANJIA_TAG=v0.36.58`；`compose up -d --no-build`；healthy、restarts=0、启动 08:02:28Z |
| 部署后守卫 | 0 FAIL / 1 WARN；版本 `kanjia v0.36.58 (13f57b5)`；二进制一致；相机 5→5、人物 3→3、人脸 25→25、标签 3→3；3 个 AI 镜头 PASS_IDLE（预缓冲 11.7/11.7/11.6s）；短片队列 pending=0 total=19359；`event clip failures hard=0 recoverable=139 total_failed=139`；存储 24h 3967.8 MB / total 3984.9 MB；短片文件核实 19359/19359（19560.7 MB，unverified 238，missing 0）；pipeline 6 镜头 7836 帧无 stale；无新 ERROR |
| 事件 API（08:05:09Z） | `clip_summary` total 20190 / playable 19359 / generating 0 / recoverable 139 / unavailable 99 / none 593；五个 `clip_state` 列表总数与汇总一致且汇总不随筛选变化；非法值 400 |
| 真实重试（生产） | 19506 → 409 `clip_no_source` → `unavailable/no_source`；17556 → 502 `clip_cut_failed` → `failed/cut_failed`；重试后汇总 `recoverable 138 / unavailable 100` |
| AFTER 截图与流程 | 26 张生产截图 + 3 条流程（desktop / m390 / m320）全部通过：汇总 DOM 与 API 一致；四个筛选点击后列表总数与汇总一致（8391/138/80/2）；可播放事件 20207 实际播放；不可恢复事件 19506 详情无重试按钮；所有截图 overflow 0 |
| 清理 | 见第五节 |

## 四、未完成 / 限制（NOT_RUN）

- **生产成功重试路径**（pending → ready）未在窗口内出现：可恢复事件均为 `no_source`/`no_anchor`；成功路径仅在 LAB（mock）验证，状态记为 LAB_VERIFIED，不写成 PROD_VERIFIED。
- 生产 `generating` 自然样本为 0；非零生成态的筛选与卡片由 LAB 验证。
- 批量回填历史短片、删除 138/137 条历史失败记录：按约束未做。
- 生产故障注入（断网、杀 ffmpeg、磁盘满）：NOT_RUN。
- Safari / Firefox：NOT_RUN（验收使用真实 Chrome）。
- 概览页（KJ-UI-R33-006）、设置页、实时墙、同步页：本轮未改，仅回归确认无影响。

## 五、清理附录

| 范围 | 内容 | 结果 |
|---|---|---|
| 本地审计目录 | `git rm` 上一轮 `docs/audits/round-45`（5 个入库文件）+ 删除 2 个被忽略的 ZIP | 已清除；`docs/audits/` 现仅 `round-46/`、`README.md`、`MEDIA-PIPELINE-BASELINE.md` |
| 本地中间产物 | 删除 `runs/r45/`；删除 `runs/r46/{release58,review,shots-before,shots-after,__pycache__}` | 共 247,580,058 B；`runs/` 当前 375,437 B |
| 生产 | 删除镜像 `kanjia:v0.36.56` 与 `/tmp/kanjia-image-v0.36.58.tar` | 保留运行中 v0.36.58（`8907ca19`）与回滚 v0.36.57（`b31866dc`）；`/vol5` 850 GB 可用 |
| 云端工件 | 删除 Round 45 的 6 个 Actions 工件（50355732047、50355740262、50367009109，664,718,093 B） | 剩余 12 个（1,328,274,113 B）：8 个受保护历史工件 + 本轮 4 个（CI 50461754002、release 50461758066） |

完整机器可读证据见 `ui-events-round-46.json`（38,321 B，隐私扫描 0 命中）。
