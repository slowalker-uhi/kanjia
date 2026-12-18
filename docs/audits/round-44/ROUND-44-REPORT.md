# Round 44 报告：实时墙多路复用 WebSocket——六路同屏，异地相机不再「等待资源」

**轮次**：Round 44　**日期**：2026-12-18（UTC+8）
**交付版本**：v0.36.56（commit `dd024090c1a1a797abec52dda5c9c5531565431a`）
**CI**：`50304370700`（ci，success）　**Release**：`50304376525`（success，2026-12-18T13:27:24Z 发布，非草稿非预发布，5 个资产）
**生产镜像**：`sha256:d7e96fb8a68517380b594263aad5d5951c5491655bb96acffaf0428d58b32a2a`，健康，restarts=0，启动于 2026-12-18T13:31:12.062536239Z
**回滚**：v0.36.55（`sha256:798cf09ca0db1059704d750c45c645f8d2ab0ca9bd29c77aa355e9243cc89fd9`）保留
**部署前备份**：`kanjia-20261218-212956.db`（digest `1908210f75e5c466`）

## 一、用户成果

| 用户问题 | 旧行为（v0.36.55） | 新行为（v0.36.56） | 页面/入口 | 验证 |
|---|---|---|---|---|
| 实时页选了 6 路（3 路本地 + 3 路异地/自动源相机），只有 1 台异地能看，另外 2 台一直「等待资源」，而米家 App 里它们都正常 | H.264 实时走 HTTP 渐进流，浏览器同源 HTTP/1.1 只有 6 个连接，实时墙预算 `MEDIA_BUDGET=4`（给 API+SSE 留余量）：3 路本地直播占 3 个，余下 1 个只够 1 台异地；另 2 台 tile 停在「等待资源」 | H.264 实时墙改走**一条** `/api/live/ws` WebSocket 多路复用（`MuxHub` + `MuxPlayer`，最多 16 路），每条镜头自己的 `<video>`+MediaSource 各吃一路下标；6 路全部直播。HEVC 或不支持 MSE 的浏览器仍走原 HTTP 4 路预算 | 实时页 `#/live`，6 格布局；布局/画质/静音等原控件不变 | 生产实测：1 条 WS、0 条 HTTP 直播请求、6/6 路在播（3×1280×720 + 3×480p 低带宽）；API 延迟 5.5–27.7ms；LAB 复现旧版 4/6→新版 6/6 |

**仍有限制 / 未直接验证**

- HEVC 画质选项与不支持 MediaSource 的浏览器仍走 HTTP 渐进流，维持 4 路预算（本轮只修 H.264 实时墙；`docs/ui-feature-map.md` 已注明）。
- 浏览器兼容性只在真实 Chrome（LAB 与生产采样脚本）上验证；Safari/Firefox 等未测（NOT_RUN）。
- 首次采样时 1 路 480p 异地镜头短暂显示「缓冲中」（`readyState=2`，帧数 90 仍在增长，随后直播）；登记为 KJ-R44-001（P3 OBSERVING），不影响 6 路可看。
- Mi Home App 同时观看沿用 Round 43 的单会话修复（负责人已确认可用），本轮未重新验证。

## 二、根因

- `internal/web/dist/assets/js/views/live.js:37` `const MEDIA_BUDGET = 4`：HTTP/1.1 同源 6 连接，4 路给直播留出 API+SSE 余量（KJ-UI-R19-002）。
- `syncStreams()`（`live.js:511-542`）把候选按 LIVE 优先稳定排序后 `cand.slice(0, MEDIA_BUDGET)` 授权：默认选 6 路（`loadSel = ids.slice(0,6)`）时，3 路本地占 3 个，3 路异地（`awayCamera`：非 rtsp 且无 host，走米家云）只能抢到第 4 个名额 → 另 2 路 tile 显示「等待资源」。
- 生产 hub/服务端并不缺流：部署前探针显示 5 台相机 6 个镜头 live 会话全部 `running=true`、帧计数新鲜；`live: session start` 日志每次正好 4 条（3 本地 + 1 异地 480p 低带宽），2 台异地从未起会话。
- 服务端早已有 `/api/live/ws` 多路复用原型（Round 29），但被 `stream.live_ws`（默认 false）与静态门（`/muxlab.html`、`/assets/js/livews.js`）挡住，且前端实时页未接入。

## 三、修复（v0.36.56）

- `internal/httpapi/handlers_live_ws.go`：移除 `stream.live_ws` 门（保留 `s.d.Live == nil` 检查）；`dropSub(sub *wsSub, state)` 改为按指针身份取消——修复同下标 unsub 后立刻 sub 时旧 `LiveMP4` 收尾误杀新订阅的问题；`unsub` 先查表再 `dropSub`。
- `internal/httpapi/router.go`：移除 `/muxlab.html`、`/assets/js/livews.js` 的静态门；`GET /api/live/ws` 路由保持。
- `internal/config/config.go`：删除 `Stream.LiveWS` 字段（生产 `config.yaml` 里遗留的 `live_ws: false` 被 yaml 非严格解析忽略，不需要改生产配置）。
- `internal/httpapi/handlers_live_ws_gate_test.go` 删除，新增 `handlers_live_ws_test.go`（5 个协议测试：无开关也可服务、坏 token 被拒、订阅一路收流并收 unsub 状态、释放 lease 取消流、同下标重新订阅保持新订阅；`wsTestLive` 假 Live 实现）。
- `internal/web/dist/assets/js/livews.js`：新增 `muxSupported()`、`MUX_MAX_SUBS=16`、共享连接层 `MuxHub`（单 WebSocket；首消息 `{type:"auth",token}`；每路 `sub{index,lens,codec:"h264",height,lease}`；文本控制消息、二进制帧 `[1][0][idxHi][idxLo]+fMP4`；重连退避 500ms→8s、重订阅、10s ping/25s pong 看门狗、lease 随 sub 传递）与 `MuxPlayer`（与 `LivePlayer` 同接口：`start/stop/stats/state/bytes/height`，自己的 `<video>`+MediaSource+SourceBuffer，`moof` 切帧、`drain/trim`、4s 卡死看门狗、`_recover` 重开并重订阅）；`MuxLive` 原型保持给 `muxlab.html` 用。
- `internal/web/dist/assets/js/streams.js`：`Pool.acquire` 在 `(opts.codec||"h264")==="h264" && muxSupported()` 时用 `MuxPlayer`（`entry.transport="ws"`），HEVC/无 MSE 用 `LivePlayer`（`"http"`）。
- `internal/web/dist/assets/js/views/live.js`：`mediaBudget()`——H.264 且可 MSE 时 16，否则 `MEDIA_BUDGET=4`；`syncStreams` 与 `paintIdleTile` 标题都用它。
- 文档：`CHANGELOG.md`（v0.36.56）、`docs/release-notes-v0.36.56.md`、`README.md`、`docs/production-runbook.md`、`docs/roadmap.md`、`docs/ui-feature-map.md` 同步。

## 四、验证

| 项 | 结果 |
|---|---|
| Go 门禁（docker golang:1.26-bookworm） | gofmt 改动文件干净；`go build ./...`、`go vet` OK；`go test -p 2 -count=1 ./...` 全 OK；`go test -race ./internal/httpapi ./internal/config` OK；real-media recorder 6 项 PASS（EventClipFromRing 2.34s、EventClipHEVC 2.65s）；`runs/r44/gate.log` GATE_DONE |
| JS / 编码 / 凭据 | `check_js_syntax.py` 23 文件 0 问题；`check_js_imports.py` 22 文件 90 导出 0 问题；`check_encoding.py` 897 文件 0 问题；`check_secrets.py --staged` 10 项 0 发现 |
| 部署守卫 pre | 0 FAIL（13 PASS）：备份、库完整性、存储、磁盘、上一镜像、业务计数 |
| 部署守卫 post | 0 FAIL（27 PASS）：版本 v0.36.56、二进制与发布一致、3 个 AI 镜头 PASS_IDLE 预缓冲 12.8–14.8s、短片队列 pending=0 total=18206、短片文件 18206/18206 verified、6 镜头管道心跳 frames=7957、无新增 ERROR |
| 生产实时墙实测（13:33:42Z） | `ws_connections=1`、`ws_frames_received=411`、`http_live_requests=0`、`playing=6/6`：3×1280×720 直播（frames 287/289/287）、2×864×480（90「缓冲中」/120「直播」）、1×848×480（205「直播」）；API 延迟 26.0/9.9/27.7/9.2/10.9/5.5 ms |
| LAB 复现 BEFORE（v0.36.55） | 6 镜头布局：4 路直播 + 2 路「等待资源」（`runs/r44/wall-accept-before-lab.json`，截图 `laboratory/lab-wall-before-6.png`） |
| LAB AFTER（v0.36.56） | 6 路全直播（`wall-accept.json` playing=6）；1 条 WS、ws_frames=348、`http_live_requests=0`（`ws-check.json`）；截图 `laboratory/lab-wall-after-6.png` |
| 生产 AFTER 截图 | 22 张（`live-desktop/tablet/m390/m320` 新增，6 路 tile 全部遮罩；其余与 Round 43 同视图集），3 视口事件短片流程通过（18922/18926 motion clip ready raw none，readyState 4，点击到可播 840/625/…ms），overflow 全 0 |
| BEFORE 参考 | R43 UI ZIP `production/after`（真实生产 v0.36.55，18 张，BEFORE_REF） |
| 生产配置 | 未改动：`ai_targets`（person/vehicle/pet，pre 5s、post 10s、fallback true）、segment_sec 300、retain 10/30、ai_fps 2、event_clip_enabled true（5/10）、5 相机/6 镜头/3 录像镜头 |

**部署异常与处置**：`v0.36.56` 的 release 工作流 `50304376525` 一次成功（image、linux-amd64、publish 全部 success），未发生 Round 42 的草稿发布失败。

## 五、清理附录

- 本地：删除上一轮 `docs/audits/round-43` 5 个入库文档 + 2 个被忽略 ZIP（5,901,479 B）；删除 `runs/r43`（297,184 B）；删除本轮重产物 release56 238,500,069 B、review、shots-before/after（共 243,042,612 B）；本轮交付 7 个文件；`runs/` 清理后约 0.5 MB。
- 生产：删除 `kanjia:v0.36.54`（572MB）与 `/tmp/kanjia-image-v0.36.56.tar`（216,929,792 B）及校验文件；保留运行中 v0.36.56 与回滚 v0.36.55；20 个数据库备份、磁盘 849G 可用（9%）。
- 云端：删除 Round 43 的 6 个 Actions 产物（runs 50278650454 / 50278656482 / 50283192374，共 664,567,834 B）；保留 8 个受保护历史产物 + 4 个 Round 44 产物（12 个，1,330,754,377 B）；Release 资产未动。
- 清单：`runs/r44/cleanup-manifest.json`，并并入证据 JSON 的 `cleanup_manifest`。

## 六、交付物（docs/audits/round-44/，7 个）

1. `ROUND-44-REPORT.md`（本文件）
2. `AUDIT-ROUND-44.md`（登记册；附录 A/B 含 Round 42、Round 43 完整审计结果）
3. `UI-UX-ROUND-44.md`
4. `GITHUB-REVIEW-ROUND-44.md`
5. `live-wall-round-44.json`（脱敏证据）
6. `KANJIA-UI-ROUND-44-v0.36.56.zip`（不入库）
7. `CODE-REVIEW-PACK-ROUND-44.zip`（不入库）
