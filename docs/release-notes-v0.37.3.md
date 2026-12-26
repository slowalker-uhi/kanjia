# v0.37.3 — 实时预览更稳：转码降载与重连退避，待机镜头重试有上限

发布日 2026-12-26。版本 `v0.37.3`，commit `dc267a310deb7049cb101541f483347931586c64`。这一版修复实时页 720p 镜头反复黑屏重连：live 通道转码降载、普通通道 `videoSink` 加深、跳过关键帧 3 秒明确收口、客户端重连退避与立即重订、WS pong 不再丢；同时给按策略待机的镜头 3 次重试上限与手动「重连」按钮。不改数据库 schema、不新增配置项与接口；录像、回放、导出与 AI 路径未改。

## 一、本版重点

- 实时转码降载：live 通道 H.264 编码改用 `-preset ultrafast`（回放/导出/WebRTC 保持 `veryfast`），普通通道 `videoSink` 深度 24 → 48；LAB 1.1 核配额下容器 CPU 均值 112.7% → 82.5%（约 −27%），1.25 核配额下 skipped 47 帧 → 0、重连 1 → 0、hub drops 49 → 0。
- 跳过关键帧 3 秒收口：会话在 3 秒内等不到关键帧即主动结束（`reason=skipped`），不再等客户端 12 秒 watchdog；流自行结束时服务端立即下发 `ended`，客户端约 1 秒内重订（LAB 实测 1.1 s）。
- 客户端重连退避：`_recover` 由固定 500 ms 改为指数退避 500–8000 ms（带抖动），累计 `MUX_HUB.reconnects`；收到服务端 `slow` 状态立即重订。
- WS 控制消息不丢：pong/state 走独立控制队列（容量 32），128 项二进制队列满时不再丢 pong；客户端 ping 超时 25 s → 45 s。
- 待机（`policy_idle`）镜头重试上限 3 次：初连 + 3 次重试（第 4 次进入重连）后停止，显示「已重试 3 次，仍未连接」与「重连」按钮；活跃镜头不受限。

## 二、新增与改进

### 实时预览

- 待机镜头重试上限：`lensstate.js` 新增 `LIVE_STANDBY_MAX_RETRIES = 3`、`liveStandbyRetry`（进入 `reconnecting` 的跳变计数）、`liveStandbyAttempt`（`UNAVAILABLE` 停止路径计数）；`liveTileConnectHint` 新增 `stopped` 分支（徽章「已停止」warn、遮罩「已重试 3 次，仍未连接」+「按策略待机 · 自动重连已停止，点「重连」再试」、`action:"retry"`）。
- `views/live.js`：新增 `gaveUp` 集合、`paintStoppedTile` 与分屏内 `data-role="retry"`「重连」按钮；点击后清零重试额度重新发起订阅。活跃镜头不设上限；`?lens=` 单人视图与已保存选择顺序不变。
- `v-monitor.css`：`@media (hover:none)` 下待机重连按钮 ≥44 px 触控热区（390/320 实测 239×44，无横向溢出）。
- 服务端 live 转码：`internal/runtime/encoder.go` 新增 `h264LiveArgs`（`-preset ultrafast`，仅 live 通道；VAAPI 分支不变）；`live.go` / `live_shared.go` 的 live 通道改用它。
- 服务端跳过收口：`internal/runtime/live.go` 新增 `liveSkipBound = 3s` 与 `liveFrameStepFor`；等不到关键帧时结束会话并记 `reason=skipped`（`liveOutputIsWarn` 归 DEBUG，不刷 WARN）；`newVideoSink` 普通通道深度 24 → 48。
- WS 控制队列：`internal/httpapi/handlers_live_ws.go` 新增 `wsCtlQueue = 32` 与 `wsLive.ctl`，单一 writer 先排空控制队列（pong/state）；`wsSub.slow` 标记让 `state:"slow"` 真正下发；`LiveMP4` 正常自行结束时补发 `{"type":"ended","error":"stream ended"}`。
- 客户端 `livews.js`：`recoverAttempt`、`_recover` 指数退避 `min(8000, 500*2^attempt)` + 抖动、`MUX_HUB.reconnects++`；`onServerState("slow")` 立即重订；ping 超时 25000 → 45000 ms。

### 门禁与测试

- Go：新增 `internal/runtime/live_skip_test.go`（`liveFrameStepFor` 10 例、skip bound 小于 stall bound 与客户端 watchdog、sink 深度 48/90）；`encoder_test.go`（`h264LiveArgs` ultrafast、`h264Args` 保持 veryfast、VAAPI 不变）、`live_end_test.go`（`skipped` 结束原因）、`handlers_live_ws_test.go`（控制队列在二进制队列满时仍能发 pong、`wsChunkWriter` 标记慢消费者、自行结束发 `ended`）。
- 前端：`lensstate_test.mjs` 新增重试上限、活跃不设限、非跳变不计数、手动复位、stopped 文案、`liveStandbyAttempt` 等断言；6 套 Node 测试共 138 用例全部通过。
- CI：`fa242f0` 的 `ci` run `51954254289` success（编码、凭据扫描、build/vet/test/race、前端语法/导入/资源检查、前端测试、govulncheck）。

## 三、修复

| ID | 问题 | 处理 |
| --- | --- | --- |
| KJ-R73-002 | 实时页 camera-2 两路 720p 每 26–40 s 黑屏重连：会话前出现 `live: skipped frames`（1–4 帧）、`reason=client`、hub drops 919→1043 | live 通道 `-preset ultrafast` 降载、`videoSink` 24→48、跳过关键帧 3 s 收口 `reason=skipped`、流自行结束即发 `ended`；LAB 1.25 核配额下 skipped 0 / 重连 0 / drops 0 |
| KJ-R73-001 | 待机（`policy_idle`）镜头按需拨号无重试上限（观看窗口 127 s 内 56 条 WARN，每 ~3.2 s 一次） | 前端 3 次重试上限 + 「已重试 3 次，仍未连接」遮罩 + 「重连」按钮；活跃镜头不设上限；`liveStandbyAttempt` 覆盖 `UNAVAILABLE` 停止路径（`fa242f0`） |
| KJ-R73-004 | 客户端 `onServerState("slow")` 不立即重订、WS `sendText` 满队列丢 pong（25 s 误断）、`MUX_HUB.reconnects` 不递增 | `_recover` 退避 500–8000 ms + 抖动 + `reconnects` 计数；`slow` 立即重订；pong 独立控制队列；ping 超时 45 s |

## 四、兼容性与升级

- 数据库：无 schema 变更，无数据迁移。
- 接口：无新增或变更 API；`/api/live/ws` 既有的 `state:"slow"` 消息现在会真正下发，流自行结束时补发既有的 `ended` 消息。
- 配置：无新增配置项；`stream.live_codec` / `live_height` / `stream.shared_transcode` 语义不变。
- 前端：`sw.js` 未改（`CACHE_REV = "r72-v1"`）；资源 URL 带 `?v=v0.37.3` 版本串，SW 缓存名 `r72-v1-v0.37.3`，旧缓存 activate 时清理。
- 回滚：镜像回退到 `kanjia:v0.37.2` 即可，数据目录不用回退。

## 五、已知限制

- 本轮 Integration workflow **NOT RUN**；验证范围为 Go 单测、6 套前端 Node 测试（138 用例）、CI 门禁、LAB 合成源对比与生产部署后观察。
- LAB 合成源 keyint=50（约 2 s），未复现 MISS 相机「每会话 1 个 IDR」；3 s 收口在 1.1 核配额 run 命中 1 次（`reason=skipped`，dur 13.9 s），1.25 核配额 run 未命中。
- 1.1 核配额下 after 仍有 1 次 skip（3 帧 vs before 39 帧）；0-skip 只在 1.25 核配额达到。
- 活跃镜头不设重试上限（本轮只加退避）；活跃失败镜头在 LAB 走既有「画面恢复失败」状态，未演示越过 3 次重连。
- 未做：VAAPI 驱动（`encoder.vaapi=false` 仍全 CPU，KJ-R73-005 OPEN）；活跃镜头重试上限（P3）。
- 已知旧问题沿用（与本次改动无关）：`alerts: segment end went backwards` WARN、`GET /api/events/{id}` 偶发 404 等。

## 六、下载与验证

| 资产 | 字节 | sha256 |
| --- | --- | --- |
| `kanjiad-linux-amd64` | 22809328 | `ce650b7332855a048eb25c98ef782583081c788d62d9419dd6d16e704e60bb20` |
| `kanjiad-linux-amd64.sha256` | 86 | — |
| `kanjia-media-core-linux-amd64` | 1026336 | `da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| `kanjia-media-core-linux-amd64.sha256` | 96 | — |
| `kanjia-image-v0.37.3.tar` | 215141376 | `336f24c0e9109e271706fef433509c5f46e917ac35b7294b4e2e40ce5ea448e3` |
| `kanjia-image-v0.37.3.tar.sha256` | 83 | — |
| `kanjia-image-v0.37.3.manifest.json` | 897 | `1716a167cb2584e46898b7b6732cfa7d458b9f44f8017b6d1a8ce0571b3ce7a6` |

验证：`sha256sum -c kanjiad-linux-amd64.sha256`，再运行 `./kanjiad -version`；镜像 `docker load -i kanjia-image-v0.37.3.tar` 后 `docker run --rm kanjia:v0.37.3 -version`。
