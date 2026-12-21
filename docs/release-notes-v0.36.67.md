# v0.36.67 单个事件按需重新生成快照

## 用户能看到的变化

- **详情里可以按需重新生成快照**：当事件快照是「无可用画面 / 快照文件缺失 / 快照生成失败」，且服务端确认该事件的触发时刻确实被可读的原始录像覆盖时，详情弹窗的「事件快照」区域会出现「重新生成快照」按钮。没有原始素材、原始录像仍在写入、或录像索引暂时不可查询时，不显示按钮，只显示明确的原因文字。
- **点击后不关弹窗、不刷新页面**：按钮立即变为「正在请求…」，请求被接受后显示「快照生成中」、请求时间与第几次尝试；完成后同一弹窗内原位换上带新版本号（`v=thumb_updated_ms`）的快照，按钮消失、显示「快照可用（从原始录像回溯）」。列表卡片在后台同步更新封面，不需要刷新页面。
- **快照修复不影响短片**：短片播放器、短片重试、「跳转回放」等与快照完全独立；打开快照修复时正在播放的短片 `<video>` 不会被替换或重载。修复快照不会改动检测结果、移动分类、人脸状态或事件短片的任何字段。
- **单事件、防重复、有冷却**：只允许单事件请求（接口拒绝批量参数/批量请求体），不做「全部重新生成」；同一时刻双击或重复点击只产生一个 POST；服务端按事件做 CAS 状态迁移并有 3 秒冷却（冷却中返回 429 并给出 `retry_after_ms`），队列满返回 503 后恢复原终态，不会把事件误写成「原始素材过期」，也不会无限自动重试。
- **失败原因可读**：请求过于频繁、队列已满、没有可回补的原始画面、任务已被其他请求接管等都有中文原因；冷却结束按钮自动恢复可用，可手动再次尝试。列表卡片只增加一个「打开详情重新生成快照」二级入口（点击只打开详情并聚焦修复按钮，不会直接从列表提交任务），短片状态仍是卡片主状态。

## 接口

- 新增 `POST /api/events/{id}/thumb/retry`（需登录，单事件 ID；查询参数或请求体里出现 `ids`/`all`/`batch`/`from`/`to` 等批量参数直接 400「快照重新生成只支持单个事件」）。
- 语义：
  - 快照已 `ready` → `200` `{accepted:false, reason:"already_ready"}`，不改文件、不重跑；
  - 已有任务 `pending` → `200` `{accepted:false, reason:"already_pending"}`，不重复入队；
  - 终态（`unavailable`/`missing`/`failed`）且服务端确认触发时刻有可读原始录像 → CAS 置 `pending`、`thumb_attempt+1`、记录 `thumb_requested_ms`，入队一次 → `202`（`event_id`、`thumb_state`、`thumb_attempt`、`requested_at_ms`、`accepted`、`source_coverage`，不含本机绝对路径）；
  - 冷却中 → `429 thumb_rate_limited`（`retry_after_ms`）；队列满 → `503 thumb_queue_full`（`retry_after_ms`，事件恢复原终态）；
  - 无可用原始画面 → `409 thumb_no_source`；原始录像仍在写入 → `409 thumb_source_pending`；索引暂不可查 → `503 thumb_coverage_unknown`；事件不存在 → `404 not_found`。
- 事件列表/详情/SSE 增加只读字段 `thumb_requested_ms`、`thumb_repair`、`thumb_repair_reason`、`thumb_retry_after_ms`，由服务端按真实原始录像覆盖情况派生，前端不自行猜测。

## 后端实现

- **数据库（仅追加列）**：`events.thumb_requested_ms INTEGER NOT NULL DEFAULT 0`，旧事件照常显示。
- **存储方法**：`ClaimEventThumbRepair`（在写锁内按当前 `thumb_state`/`thumb_attempt` 做 CAS：终态 → `pending`；`pending` → `already_pending`；`ready` → `already_ready`；3 秒冷却 → `rate_limited` 并给出剩余毫秒；状态竞争 → `state_changed`）与 `RevertEventThumbRepair`（入队失败时按尝试号恢复原状态/原因/请求时间）。
- **运行时**：`Runtime.RequestThumbRepair` 在确认事件存在后认领并入队，手动任务 `source=manual_retry / requested_by=ui`；工作线程复用单线程快照队列（去重、20 秒单任务超时、最多 3 次读帧）；从事件触发时刻的原始录像取帧，校验 JPEG 魔数与可解码尺寸后才用 CAS 发布，文件名 `<eventID>-b<attempt>.jpg` 独占创建（不覆盖已就绪文件）；旧任务因尝试号不匹配无法覆盖新结果。
- **失败分类**：`no_source`、`source_frame_expired`、`segment_open_timeout`、`jpeg_encode_failed`、`thumb_dir_failed`、`thumb_write_failed`、`queue_full`、`rate_limited` 各自落库/返回，不混写。
- **前端**：事件详情新增 `.ev-snap-act` 快照操作区；卡片仅在服务端 `thumb_repair=true` 时显示二级入口；保留 2.5 秒×20 次有界轮询；快照状态变化位图替换不重建短片播放器。

## 测试与验证

- 新增 Go 测试：存储层 CAS/冷却/回滚/迁移（`TestEventThumbRepairClaimAndRevert` 等）；运行时认领/冷却/幂等/队列满回滚（`TestRequestThumbRepairClaimCooldownAndIdempotency`、`TestRequestThumbRepairQueueFullRollsBack`）；真实 ffmpeg 合成录像的真实媒体测试（`TestRealMediaThumbRepairBackfillFromRawSegment`：从 320×240 合成录像在事件触发时刻（红色画面标记）取帧，JPEG 可解码、颜色中心为红、来源 `raw_segment`、二次请求幂等 `already_ready`）；HTTP 接口状态矩阵测试（202/200/409/429/503/404/400 批量拒绝、SSE 注记）。
- 前端 UI 夹具 81/81 通过（无页面错误）：卡片二级入口只打开详情不发 POST；双击只提交一次；pending 显示「快照生成中」+ 第 N 次 + 请求时间且无 `<video>`；原地 pending→ready 同一模态框换上新版本封面；列表卡片原地获得封面且修复入口消失、无整页刷新；无源/写入中不显示按钮且有原因；冷却禁用→自动可用；短片播放中快照修复返回 503 时同一 `<video>` 继续播放；429/409/幂等已生成中均单次提交；1440/1024/390/320 × 深/浅色溢出 0。
- 静态门禁：`check_js_syntax` 27 文件 0 问题；`check_js_imports` 26 文件 161 导出 0 问题；`check_encoding` 925 文件 0 问题；node 单测 97/97；Go 全量/竞态门禁结果见当轮报告。
