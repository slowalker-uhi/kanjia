# v0.37.4 — 事件短片中断自愈与重剪，实时页 sink.put 死锁修复

发布日 2026-12-27。版本 `v0.37.4`，commit `b681316424b838934ab35c6ada8b0bd5167a85f9`。这一版修复两类问题：事件短片在进程重启/关机/查询失败时被静默留在 `pending`、事件页把中断误报成「短片生成失败」；以及实时页 720p 镜头因 `sink.put` 阻塞导致的音频断流死锁（`livePutWait` 等待期间继续推送音频、put 上限 15 s → 2 s）。不改数据库 schema、不新增配置项与接口；录像、回放、导出与 AI 路径未改。

## 一、本版重点

- 事件短片「短片生成中断 · 原始可用」：`eventclip.js` 把 `restart` / `shutdown` / `stale_pending` 的失败行显示为「短片生成中断」，真失败仍是「短片生成失败」；错误标签补齐 `shutdown`、`stale_pending`、`publish_lookup_failed`。
- 短片任务不再静默丢失：`clipcapture.process()` 的关机路径写 `recoverable/shutdown`，发布查询失败写 `recoverable/publish_lookup_failed`（带 gen 保护）；`GetEvent` 读连接 `ErrNotFound` 时回退写连接（同时缓解事件详情偶发 404）。
- pending 自愈（5 min）：`RecoverStalePendingClips` 把超过 5 分钟的 `pending/collecting/processing/queued` 改为 `recoverable/stale_pending`（启动时与每小时 housekeeping）。
- 启动后自动限速重剪：启动 drain 分批（200/批、≤10 轮、10 分钟预算）优先处理中断行（`restart` / `shutdown` / `stale_pending`），等 settle 窗口（90 s + 20 s）后再排一次；每小时 backfill limit 8 → 30；每次真实扫描都打 `clip backfill` 日志。审计时 874 条失败桶中 566 条有可读原始段可重剪，308 条无可用源段。
- 实时页死锁修复：`livePutWait` 在等待 sink 位置时继续读 `sub.Events()` 推送音频（`feed.push`），视频按序进 120 帧有界缓冲（溢出跳到下一关键帧并记日志）；put 等待上限 15 s → 2 s（`livePutBound`），等待满 1 s 打一次 `live: sink full, waiting for room`。
- 可观测：`audiofeed: idle`（断流 2 s、5 s 限频）、`hub.Stats.ViewerSubDrops`（`/api/system/info` 的 `live[].viewer_sub_drops`）、`live: keyframe wait buffer full` / `live: keyframe wait restarted at a keyframe`。

## 二、新增与改进

### 事件短片

- 前端文案：新增 `internal/web/dist/assets/js/eventclip.js`（无 import，Node 可直接导入）：`CLIP_INTERRUPTED_ERRORS = ["restart", "shutdown", "stale_pending"]`、`clipInterrupted(e)`、`clipFailedWord(e)`（「短片生成中断」/「短片生成失败」）、`clipErrorText(e)`、`clipLabel(e)`、`clipStateText(e)`；`CLIP_ERROR_LABEL` 新增 `shutdown`、`stale_pending`、`publish_lookup_failed`。
- `views/events.js`：改为从 `eventclip.js` 导入（本地定义删除）；卡片 / 详情提示 / 标签 / 状态词统一走 `clipFailedWord(e)`（卡片「短片生成中断 · 原始可用」或「原始部分可用」）；`clip_state` 桶、`CLIP_STATES` 与 API 枚举不变（`recoverable` 仍在 failed 桶）。
- `clipcapture.go`：`process()` 的写 ctx 提前创建；`rt.Stopping()` → `SetEventClipStatusGen(..., "recoverable", "shutdown")` + 返回（原为静默 return）；发布查询 `GetEvent` 出错 → WARN `event clip publish lookup failed` + `SetEventClipStatusGen(..., "recoverable", "publish_lookup_failed")` + 删 part + 返回（原为静默）；`cur.ClipTaskGen != job.gen` 保持静默（新一代已接管）。
- `store/events.go`：`GetEvent` 读连接 `ErrNotFound` 时重查 `wdb`（与 `FindToken` 同模式）；`RecoverStalePendingClips(ctx, olderThanMS)` 只更新 `clip_status='recoverable'`、`clip_error='stale_pending'`、`clip_updated_ms`（无 schema 变更）；`ClipInterruptedErrors = ["restart", "shutdown", "stale_pending"]`（与 JS 保持同步）。
- `clips_backfill.go`：`BackfillClips` 每轮从 `afterID == 0` 开始时先选中断行（`ClipQuery.ClipErrors`，最多 `limit`），通用列表按 event id 去重后补满；中断优先轮保持通用游标为 0，通用轮才推进游标；`EventsClipCandidates` 排除 `unavailable`（无短片路径的行不再永久留在候选集）；每次真实扫描 `Scanned > 0` 都打 `clip backfill`（`scanned/interrupted/made/partial/failed/unavailable/pending/bytes/ms`）；`backfillRecent` limit 8 → 30；`ErrStorageBusy` 跳过从 Debug 提到 Info。
- `startupClipDrain`：启动后分批 drain 中断行（每批 200，最多 10 轮，10 分钟预算，受 ctx 约束）；之后等 `clipSettle + 20 s`（90 s settle + 6–8 s 事件尾部），若仍有中断候选再排一次（重启自身打断的短片约 2 分钟内重剪，而不是等每小时一轮）。
- `runtime.go`：启动时在 `RecoverPendingClips` 之后立即 `RecoverStalePendingClips`，每小时 housekeeping 也跑一次；`Start` 在 `startFaceWorker()` 之后启动 `go r.startupClipDrain()`。

### 实时页

- `internal/runtime/live_put.go`（新）：`livePutWait` 用 `context.WithTimeout(ctx, bound)` 同时等 `sink.in` 位置与 `sub.Events()`：等待期间音频直接 `feed.push`、视频按到达顺序进 `livePutBuffer`（`livePutQueueFrames = 120`，约 3 s @ 40 fps），put 成功后主循环按序重放；缓冲满或已处于跳过态时非关键帧触发一次 overflow（清空前缀、`skipping=true`、Info `live: keyframe wait buffer full, skipping to the next keyframe`），关键帧到来 restart（缓冲重置为 `[关键帧]`、Info `live: keyframe wait restarted at a keyframe`）；`Reset` → `reset`、`sub.Events()` 关闭 → `hub` / `starved`、ctx 取消或 encoder 停止 → `client`、超时 → `livePutTimeout`。
- 等待上限：`livePutBound = 2s`（原 `liveStallBound` 15 s 仍留给共享 lane 的 `copyBounded`）；`livePutWarnAfter = 1s`，等待满 1 s 打一次 Info `live: sink full, waiting for room`（`lens`、`wait_ms`）；超时打 WARN `live: viewer stalled, closing the stream`（`waited=2s`）+ `cancel()` + `endReason="starved"`。
- `internal/runtime/audiofeed.go`：`run()` 改为 `select`：收包重置 2 s idle 定时器；断流满 2 s 打 WARN `audiofeed: idle`（`lens`、`since_ms`），`liveAudioIdleWarnEvery = 5s` 限频（对 `lastWarn` 判断，burst 不重置限频）；channel 关闭 → `ogg.Close` + Info `audiofeed: closed`。
- `internal/hub/hub.go`：`Stats.ViewerSubDrops int64`（JSON `viewer_sub_drops`）——viewer 订阅者 `Drops()` 之和（不含 record 订阅者），经 `/api/system/info` 的 `live[]` 暴露。
- 删除 `videoSink.put`（不再有调用者；`live_stall_test.go` 改走 `livePutWait`）；`videoSink.try` / `close` 保留。

### 门禁与测试

- Go：新增 `internal/runtime/live_put_test.go`（音频继续流、120 帧有序缓冲、2 s 超时、client 取消、hub/starved/reset 结束原因、队列策略 8 例、溢出丢到下一关键帧、`livePutBound <= 2s`、等待满 1 s 只打一次 Info、`audiofeed: idle` 2 s 阈值与 burst 不误报）；`internal/hub/viewer_sub_drops_test.go`；`clips_backfill_r73_test.go`、`clip_r73_test.go`、`events_clip_r73_test.go`、`events_clip_candidates_r73_test.go` 等；`store` / `runtime` / `httpapi` / `hub` / `web` 全部通过，`-race` 通过。
- 前端：新增 `scripts/testing/eventclip_test.mjs`（6 用例）并接入 `.github/workflows/ci.yml` 与 `scripts/gate.sh`；7 套 Node 测试共 **144 用例** 全部通过。
- CI（repo `slowalker-uhi/kanjia`）：`51966513176`（`2202c6b`）、`51969859501`（`6f7e12f`）、`51973991306`（`b4542b6`）均 **success**；tag 提交的 `ci` 与 `release` run 见下方「下载与验证」。

## 三、修复

| 问题 | 处理 |
| --- | --- |
| 事件页把重启/关机中断的短片显示成「短片生成失败 · 原始可用」（874 条失败桶中 871 条是 `restart`/`shutdown` 中断，不是真失败） | `eventclip.js` 按 `clip_error` 区分「短片生成中断」与「短片生成失败」；`CLIP_ERROR_LABEL` 补齐 `shutdown`、`stale_pending`、`publish_lookup_failed` |
| 短片任务停在 `pending` 数小时直到下次重启（`Stopping()` 与发布查询失败两条静默 return 不回写状态） | 两条路径写 `recoverable/shutdown` / `recoverable/publish_lookup_failed`（gen 保护）+ WARN；`GetEvent` 读连接 `ErrNotFound` 回退写连接 |
| 重启后数百条 `recoverable` 不自动重剪；backfill 每小时只扫最旧 8 条，且只在产出短片时才打日志 | `RecoverStalePendingClips`（5 min，启动 + 每小时）；`startupClipDrain` 分批优先重剪中断行 + settle 后再排一次；每小时 limit 8 → 30；每次真实扫描都打 `clip backfill` 日志；`unavailable` 移出自动候选集；中断轮按 event id 去重 |
| 事件详情偶发 404（读连接池快照滞后） | `GetEvent` 在 `ErrNotFound` 时重查写连接（与 `FindToken` 同模式），两个句柄都 miss 才 404 |
| 实时页 720p 镜头每 ~28 s 反复重连：`sink.put` 阻塞主循环 → 不再读 `sub.Events()` → 音频断流 → ffmpeg `read(fd=3)` 阻塞 → sink 永不排空 | `livePutWait` 等待期间继续读事件并 `feed.push` 音频，视频进 120 帧有界缓冲按序重放；溢出跳到下一关键帧并记 Info |
| put 等待上限 15 s 长于客户端 12 s watchdog：客户端先放弃，服务端永远到不了 `starved` | `livePutBound = 2s`；等待满 1 s 打 Info `live: sink full, waiting for room`；超时 WARN `live: viewer stalled` + `endReason="starved"` |
| 实时管道缺少可观测性（不知道 sink 是否满、音频是否断流、viewer 是否被丢帧） | `audiofeed: idle`（2 s / 5 s 限频）、`hub.Stats.ViewerSubDrops`（`viewer_sub_drops`）、keyframe wait 缓冲日志 |

## 四、兼容性与升级

- 数据库：无 schema 变更，无数据迁移；只更新 `clip_status` / `clip_error` / `clip_updated_ms` 状态列（`recoverable` 仍属 failed 桶）。
- 接口：无新增或变更 API；`/api/system/info` 的 `live[]` 新增 `viewer_sub_drops` 字段；事件 `clip_error` 可能出现 `shutdown`、`stale_pending`、`publish_lookup_failed`。
- 配置：无新增配置项；`stream.live_codec` / `live_height` / `stream.shared_transcode` 语义不变。
- 前端：新增 `eventclip.js`；资源 URL 带 `?v=v0.37.4` 版本串；`sw.js` 未改（`CACHE_REV = "r72-v1"`），SW 缓存名 `r72-v1-v0.37.4`，旧缓存 activate 时清理。
- 回滚：镜像回退到 `kanjia:v0.37.3` 即可，数据目录不用回退。

## 五、已知限制

- 本轮 Integration workflow **NOT RUN**；验证范围为 Go 单测 + race、7 套前端 Node 测试（144 用例）、CI 门禁、LAB 合成源与生产部署后观察。
- 生产 28 s 循环未在 LAB 稳定复现（**NOT_REPRODUCED**）；2.0 核配额下改后仍会以 `starved`（2 s 兜底）快速重订，不是「5 路跑满 100 s」；生产效果以部署后观察为准。
- F3（`-r 15` / 降源档）未做，画质不动。
- 缓冲溢出路径（`keyframe wait buffer full` / `restarted`）只有单测覆盖，LAB 未触发。
- `audiofeed: idle` 的 2 s 阈值在 RTSP 源 1 s Ogg 页节奏下不误报（LAB 实测 0 条）；Xiaomi 平滑音频（生产 camera-1 ≤50 ms、camera-2 峰 482 ms）下也不会误报。
- `stale_pending` 兜底每小时一次：worker 在小时中间死掉时，该行最多保留「短片生成中」约 65 分钟（启动路径立即执行）。
- `startupClipDrain` 在 pass 期间持有磁盘锁（与每小时 backfill 相同）；若 pass 跨过 5 分钟 reconcile tick，reconcile 会记一次 `recordings reconcile failed`（busy）并在下一 tick 重试（LAB 未观察到）。
- settle 后的第二次 drain 若存在中断行，最多可从通用候选列表补满 200 个槽位（额外扫描最多约 200 条旧无短片行）。
- `CreateClipPlan` / `RunClipPlan`（手动预览/确认回填）仍走通用候选查询；单事件手动重试（`POST /api/events/{id}/clip`）未变。
- `backfillOne` 的 `Partial` 既有重复计数（`assessment` + 结果各加一次）未改。
- 已知旧问题沿用（与本次改动无关）：`alerts: segment end went backwards` WARN、`GET /api/events/{id}` 偶发 404（本版已加读连接回退，仍待观察）等。

## 六、下载与验证

| 资产 | 字节 | sha256 |
| --- | --- | --- |
| `kanjiad-linux-amd64` | 22842192 | `5e4c5bc11ad72c32525113cdce5e21529f9466d5cbdd52d1e483e7a3b1709343` |
| `kanjiad-linux-amd64.sha256` | 86 | — |
| `kanjia-media-core-linux-amd64` | 1026336 | `da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| `kanjia-media-core-linux-amd64.sha256` | 96 | — |
| `kanjia-image-v0.37.4.tar` | 215152128 | `16c607df020ec709b67ca3f4788f225b3cbd31de7255717d150a63369e8972c4` |
| `kanjia-image-v0.37.4.tar.sha256` | 83 | — |
| `kanjia-image-v0.37.4.manifest.json` | 897 | `f94a159d5543c553dc58d8719ca6c72a6d15f3881ccc628b1a245b823dd3b42f` |

验证：`sha256sum -c kanjiad-linux-amd64.sha256`，再运行 `./kanjiad -version`；镜像 `docker load -i kanjia-image-v0.37.4.tar` 后 `docker run --rm kanjia:v0.37.4 -version`。
