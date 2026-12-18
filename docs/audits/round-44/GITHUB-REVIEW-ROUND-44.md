# Round 44 GitHub 复核（GITHUB-REVIEW-ROUND-44）

**仓库**：`slowalker-uhi/kanjia`（公开，默认分支 `main`）
**本轮 GitHub 采样时间**：2026-12-18T13:`23Z`–`13:29Z`（review 元数据采集于发布后），复核于 2026-12-18T14:06:19Z（`gh api repos/.../commits/main`）
**交付版本**：tag `v0.36.56` → commit `dd024090c1a1a797abec52dda5c9c5531565431a`
**上一生产版本**：tag `v0.36.55` → commit `942fb9d7df920bb56a42e90c734ae89367dde51d`
**上一 main（Round 43 文档提交）**：`d65c7e75edbce58f82e4b46b85fa429341f018d4`
**remote main（复核时）**：`dd02409…`（文档提交将在本轮 CI 通过后追加，不改变代码 tag）

## Release / CI 事实

| 项 | 值 |
|---|---|
| Release `v0.36.56` | 2026-12-18T13:27:24Z 发布，非草稿、非预发布；URL `https://github.com/slowalker-uhi/kanjia/releases/tag/v0.36.56` |
| Release 资产（5） | `kanjia-image-v0.36.56.manifest.json` 620 B `sha256:f8f34ab7…`；`kanjia-image-v0.36.56.tar` 216,929,792 B `sha256:9a8a8a79…`；`kanjia-image-v0.36.56.tar.sha256` 83 B `sha256:fdc22542…`；`kanjiad-linux-amd64` 21,569,488 B `sha256:6f86cb48…`；`kanjiad-linux-amd64.sha256` 86 B `sha256:2af0f589…` |
| 镜像内身份 | manifest `run=slowalker-uhi/kanjia/50304376525`，`in_image_binary=8146ef7f3b9dea7ce6e4832777b09044f29a7810ae8250279d7eb5b531bbab73`，`version=kanjia v0.36.56 (dd02409) linux/amd64 go1.26.12`，runner image `sha256:61bcd589…` |
| 运行中的 CI / Release（`meta/runs.json`，12 条） | `50304376525` release success（dd02409，13:24:00Z→13:27:28Z）；`50304370700` ci success（dd02409，13:23:58Z→13:29:32Z）；`50283192374` ci success（d65c7e7）；`50278656482` release success（942fb9d）；`50278650454` ci success；`50261727128` ci success；`50252798653` release failure（f53f1a3，Round 42 草稿发布失败后人工 PATCH）；`50252749105` ci success；`50236203112` ci success；`50229210151` release；`50229203459` ci；`50226117967` release |
| Integration 工作流 | 本轮未触发（无真实媒体云端集成 run；real-media 在本地隔离容器完成）——NOT_RUN |

## 代码对比范围（`meta/scope.json`）

| 范围 | 文件 | +/− |
|---|---|---|
| `round44_product`（`git diff 942fb9d dd02409 -- . :(exclude)docs/audits`） | 14 | +875 / −96 |
| `round44_full` | 14 | +875 / −96（Round 44 只有 1 个代码提交，无独立文档提交混入） |
| `since_v03655_product` | 14 | +875 / −96 |
| `since_v03655_full`（含 R43 文档提交 d65c7e7） | 24 | +2263 / −3296 |
| 提交数 `round44_commits` / `since_v03655_commits` | 1 / 2 | — |

**scope 说明**：`round44_product` 即 `since_v03655_product` 都是 14 文件 +875/−96；`since_v03655_full` 多出的 10 文件来自 R43 审计文档提交 `d65c7e7`（docs/audits/round-43 等），不是产品代码。`CODE-REVIEW-PACK-ROUND-44.zip`（2,303,555 B，41 项，快照 2,166,826 B）按固定 SHA `dd02409` 打包白名单源码，快照排除历史 `docs/audits`，并对 docs 中的镜头/相机 ID 做了别名化。

## 源码复核（重点改动）

- `internal/httpapi/handlers_live_ws.go`：删除 `stream.live_ws` 开关门；保留 `s.d.Live == nil` 检查；`dropSub(sub *wsSub, state)` 改为指针身份比较（修复同一 index 先 unsub 再 sub 时旧 `LiveMP4` 收尾把新订阅状态标成 closed 的竞态）；`unsub` 先按 index 查表再调用 `dropSub`。WS 协议本身（auth 首消息、sub 0..15、wsMaxSubs=16、chunk 队列 32、连接队列 128、auth 超时 5s、单条消息 4096B）未变；鉴权仍走 `s.d.Auth.Validate`，必须改密账号被拒。
- `internal/httpapi/router.go`：`GET /api/live/ws` 路由不变；删除 `/muxlab.html` 与 `/assets/js/livews.js` 的静态门；注释更新。
- `internal/config/config.go`：删除 `Stream.LiveWS` 字段（`live_ws` 不再是配置项；遗留配置键被 yaml 非严格解析忽略）。
- `internal/httpapi/handlers_live_ws_gate_test.go` 删除；新增 `handlers_live_ws_test.go`：`TestLiveWSIsServedWithoutAFlag`、`TestLiveWSAuthRejectsBadToken`、`TestLiveWSSubscribeStreamsOneLensAndUnsub`、`TestLiveWSLeaseReleaseCancelsStream`、`TestLiveWSResubscribeSameIndexKeepsNewSub`（`wsTestLive` 假 Live 实现通过 `LiveMP4(ctx, lens, w, opt)` 写 `moofpayload` 并回调 OnAudio/OnLane；`wsTestLiveMulti` 计 `starts`）。
- `internal/web/dist/assets/js/livews.js`：新增 `muxSupported()`、`MUX_MAX_SUBS=16`、`MuxHub`（单 WS 连接，指数退避重连 500ms→8s，ready 后对每个玩家发 `sub`，10s ping / 25s pong 超时看门狗，auth 失败不重连，空列表 3s 后关连接）、`MuxPlayer`（`start/stop/stats/state/bytes/height` 与 `LivePlayer` 同形；每路独立 `<video>`+MediaSource+SourceBuffer，`moof` 切帧，`drain/trim`，4s 卡死看门狗，`_recover` 重开并重订阅）；`MuxLive`/`LensPipe` 保留给 `muxlab.html`。
- `internal/web/dist/assets/js/streams.js`：`Pool.acquire` 按 `(opts.codec||"h264")==="h264" && muxSupported()` 选 `MuxPlayer`（`entry.transport="ws"`）或 `LivePlayer`（`"http"`）；租约（10s 续期）与 `park/stopOne/stopAll` 生命周期不变。
- `internal/web/dist/assets/js/views/live.js`：`mediaBudget()` — H.264 且可 MSE 时 `MUX_MAX_SUBS`（16），否则 `MEDIA_BUDGET=4`；`syncStreams` 的 `granted` 与 `paintIdleTile` 的 title 都使用它。
- 风险与残余：无 MSE 或 HEVC 仍走 HTTP 4 路预算（已知限制）；WS 依赖会话 token 首消息（不放在 URL）；`MuxHub` 的全局单例按页面生命周期存在（与 `Pool` 相同）；`livews.js` 新代码量约 +500 行，逻辑集中在连接/重订阅/看门狗，已由 LAB 6 路 + 断线语义单测覆盖（断线注入未做，NOT_RUN）。

## 生产身份对账

- 生产运行镜像 `sha256:d7e96fb8a68517380b594263aad5d5951c5491655bb96acffaf0428d58b32a2a`（`deploy56.py` 部署，restarts=0，13:31:12Z 启动）；守卫 post 校验镜像内二进制 `8146ef7f…` 与 Release 资产一致，版本 `v0.36.56 (dd02409) linux/amd64 go1.26.12`；回滚镜像 `v0.36.55`（`798cf09c…`）保留；listener 实际回复的 `version`/`commit` 与 Release 一致。
- 生产实测（21:33:42+0800）：实时墙 1 条 WS、0 条 HTTP 直播请求、6/6 路在播（3×1280×720、2×864×480、1×848×480）；API 延迟 5.5–27.7 ms；LAB 与生产均复现「旧版 4/6 → 新版 6/6」。

## 证据等级

- 源码：`SOURCE_REVIEW`（固定 SHA `dd02409`，14 文件 +875/−96）。
- 本机 LAB 真实媒体/真实浏览器：`LAB_VERIFIED`（`wall-accept-before-lab.json`、`wall-accept.json`、`ws-check.json`、`lab-wall-before/after-6.png`）。
- 发布：`RELEASED`（v0.36.56，5 资产校验通过，CI/Release success）。
- 生产：`DEPLOYED`（镜像摘要/二进制/守卫/探针/日志）。
- 生产实时墙：`PROD_VERIFIED`（6/6 路直播、单 WS、0 HTTP 直播请求）。
- 生产故障注入、Safari/Firefox、HEVC 6 路：`NOT_RUN`。
