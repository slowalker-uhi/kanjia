# v0.36.66 事件快照与短片：两条独立、可解释的生命周期

## 用户能看到的变化

- **事件卡片不再把“快照”和“短片”混成一个状态**：卡片缩略图区单独显示快照状态（快照可用 / 快照生成中 / 无可用画面 / 快照生成失败 / 快照文件缺失）；主状态区只描述短片（可播放（实际时长）/ 正在生成 / 生成失败，可重试 / 当前无法恢复 / 未生成短片）。两者独立变化、各自轮询，快照就绪不会卡住短片播放，短片失败也不会遮住封面。
- **封面会自己出现，不用刷新页面**：事件列表与详情弹窗对「快照生成中」的事件按 2.5 秒节奏有界轮询（最多 20 次），到达终态即停；快照就绪后原位替换占位图。缩略图 URL 带上 `v=thumb_updated_ms`（或尝试次数）版本号，避免浏览器把之前的 404/占位图缓存住。
- **详情弹窗的“事件快照”单独一行**：显示快照状态、原因与来源（触发帧 / 从原始录像回溯）。短片还在生成时不再渲染一个看似可播放的黑色 `<video>`，而是显示占位封面与「短片生成中」；短片就绪后在原弹窗内切换成播放器，并单独显示播放器状态（等待首帧 / 正在播放 / 正在转码兼容播放 / 无法播放）。
- **不再静默丢快照**：触发帧为空、尺寸非法、遮挡画面、JPEG 编码失败、目录/写盘失败都落成明确状态与原因码；触发帧不可用（无 RGB 或遮挡帧）时由单工作线程从事件时刻附近的原始录像做有界回溯（最多 3 次尝试，队列 128，20 秒超时），成功则 `thumb_source=raw_segment`，失败则 `unavailable`/`failed` + 原因，不再无限重试。
- **旧事件兼容**：新增列全部带默认值（`thumb_state`、`thumb_error`、`thumb_updated_ms`、`thumb_frame_ms`、`thumb_source`、`thumb_attempt`），旧行照常显示；没有 `thumb_path` 的历史事件派生为「无可用画面（原始录像没有覆盖触发时刻）」，不会伪造封面。

## 后端与 API

- 数据库仅追加列（`internal/store/store.go` 迁移列表），`InsertEvent`/`eventColumns`/`scanEvent` 同步新列；新增 `UpdateEventThumb`（`thumb_attempt` CAS）、`ClaimEventThumb`、`ExpirePendingThumbs`（启动时把超过 2 分钟仍 pending 的行收尾为 `unavailable` + `source_frame_expired`）。
- 运行时新增 `internal/runtime/thumbs.go`：`writeThumbResult` 返回可解释结果；`thumbManager` 有界回溯；`motion`/`ai`（人/车/宠物、规则事件）统一接入；事件发布改为在短片请求登记之后重新读取行再推送，SSE 实时事件与列表 API 的 `clip_state`/`thumb_state` 一致。
- HTTP：`GET /api/events` 与详情带 `thumb_state`、`thumb_error`、`thumb_updated_ms`、`thumb_frame_ms`、`thumb_source`；`GET /api/events/{id}/thumb` 对 pending 返回 425（`thumbnail_pending`，no-store）、unavailable 404、missing 404、failed 500、解码失败 500（`thumbnail_unreadable`），就绪路径保持原有缓存与 `?w=` 缩放。

## 测试与验证

- Go 新增测试：`internal/store/events_thumb_test.go`（CAS/迁移/过期）、`internal/httpapi/event_thumb_test.go`（五种快照状态与 API 码、SSE 注记）、`internal/runtime/thumbs_test.go`（写缩略图结果、队列边界与去重）。
- Go 门禁（Docker golang:1.26-bookworm）：gofmt/build/vet/go test -p2 ./.../race 全部通过（store/runtime/httpapi race 均 ok）。
- 前端 UI 夹具 45/45 通过（覆盖快照与短片状态矩阵、列表/详情有界轮询、原位替换封面与播放器、终态停止轮询、页面零错误）；`check_js_syntax` 27 文件 0 问题、`check_js_imports` 0 问题、`check_encoding` 921 文件 0 问题。
- 生产 BEFORE/AFTER 截图、API 与状态迁移证据见 `docs/audits/round-51/`。
