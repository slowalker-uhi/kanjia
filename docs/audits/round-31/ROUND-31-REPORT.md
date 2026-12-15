# Round 31 主报告 · v0.36.39（每镜头可信状态与自动恢复）

时间：2026-12-15（Asia/Shanghai）　起点生产：`v0.36.37`（`2fa4f98`）　终点生产：`v0.36.39`（`f4c0982`）
仓库：`slowalker-uhi/kanjia`　本机：Windows / Docker Desktop　生产：飞牛 NAS 单机 compose（容器 `kanjia`）

---

## 一、用户可感知成果表（首节）

| 实际用户问题 | 旧行为/版本 | 新行为及页面入口 | 正式版本及生产部署 | 实际操作验证/截图 | 仍有限制 |
|---|---|---|---|---|---|
| 实时墙一个离线/坏镜头或同设备坏通道占住四路预算，健康镜头（尤其异网非录像镜头）被挤成「连接中/等待资源」；概览把「会话在跑但没画面」显示成绿色在线 | v0.36.37：`cameraStalled()` 只看相机级 `stalled`；离线相机 10 秒宽限期内 `stalled=false` 会占名额；概览「连接」列用 `running` 判在线；相机页徽标用 `running/subs` | 实时墙按**逻辑镜头**判断媒体可用：`hub` 新增每镜头最近出帧 `lens_last_frame_ms`；`mediaState()` 统一输出 `在线 / 媒体不可用 / 离线 / 连接中 / 状态未知`；四路预算先给已出帧（LIVE）的镜头，再给启动中的镜头，UNAVAILABLE 不参与；恢复出帧后 2 秒内自动重新取流并显示「恢复中 → 直播」，无需刷新；概览「连接」列与「媒体在线」计数、相机页徽标改用同一套语义 | **v0.36.38（`dd4e006`）+ v0.36.39（`f4c0982`）**，已部署生产，容器 `kanjia` running `restarts=0` | 生产 Playwright 实测（v0.36.39）：实时墙 4 路直播（indoor 864×480、yard#1/#2 640×360、前台异网 848×480，`readyState=4`、`currentTime` 递增）+ 2 台断电相机「媒体不可用 / 这一路没有画面」；概览 3 路「在线」+ 2 路「离线」，「媒体在线 3/5」；相机页 2 台断电相机徽标「媒体不可用」。BEFORE/AFTER 截图见 `KANJIA-UI-ROUND-31-v0.36.39.zip`（桌面 1440、手机 390、320 实时墙，概览/相机桌面） | 仅 4 路 HTTP/1.1 预算（WS 仍默认关）；真实「离线→恢复」自动播放未在生产制造，仅代码路径与隔离前验证（见第五节）；截图集未覆盖平板/设置分区/事件/回放；真实 .38/.39 逐镜头覆盖与隔离恢复 NOT_RUN |

**正常页面入口**：`#/live`（实时墙徽标/等待区）、`#/overview`（连接列、媒体在线、提示条）、`#/cameras`（相机徽标）。无需任何配置开关。

---

## 二、开发与发布过程

| 项 | 内容 |
|---|---|
| 代码 | `internal/hub/hub.go`（`gopState.lastMS`、`Stats.LensLastFrameMS`）；`internal/web/dist/assets/js/store.js`（`S.infoAt`）；`lensstate.js`（`MEDIA_STATE`、`mediaState`）；`views/live.js`（`lensMedia`、`paintIdleTile(ms)`、`recovering` 集合、「恢复中」、两段预算分配）；`views/overview.js`（`healthCam`、`mediaState` 连接列、`mediaOnline` 计数/提示条/卡片）；`views/cameras.js`（`camRow` 徽标） |
| 测试 | `node --test scripts/testing/lensstate_test.mjs` 25 项全过（新增 6 个 mediaState 用例：stalled、per-lens 新鲜、双镜头坏一路、unknown/过期不排除、online=false 离线、刚启动连接中）；`go test ./internal/hub` 通过；`go build ./...`；`check_js_syntax` 22/0；`check_encoding` 868/0；`check_secrets --staged` 0 |
| v0.36.38 | `deb83a3` 代码 + `dd4e006` 发布文档，tag `v0.36.38`，release run `49492791396` 成功自动公开 5 资产（published 08:01:17Z；tar sha `a77b65b3…`；in-image binary `2693dba8…`）；部署后 `deploy_guard post` 全 PASS，容器镜像 `sha256:32473449…`，备份 `kanjia-20261215-160300.db` |
| 部署后观察 | 容器重启后约 10 秒内离线相机会话 `stalled=false`（会话起点 `last_frame_ms` 被当作刚出帧）→ 被当作 LIVE 占走名额，前台镜头短暂显示「等待资源」。修复：`mediaState` 增加「刚启动/无本代画面 → 连接中（UNKNOWN）」；`syncStreams` 两段分配（LIVE 优先，再 UNKNOWN） |
| v0.36.39 | `f4c0982` 代码+发布文档，tag `v0.36.39`，release run `49494268065` 成功（published 08:09:58Z；tar sha `f9335ff6…` 216,760,832 B；bin sha `66aba687…`；in-image binary `75a09d06…`）；部署：pre guard 全 PASS（备份 `kanjia-20261215-161302.db`）→ 远端 sha256 严格比对 → `docker load` → `.env KANJIA_TAG=v0.36.39` → `compose up -d --no-build` → post guard 全 PASS（版本 `v0.36.39 (f4c0982)`、restarts 0、计数保持、3 路录像在写、二进制 sha 匹配、无新 ERROR）；容器镜像 `sha256:ab1965cebaa7bf866079a7be306259661954e6e09476add98c72ebb6e2aa02c7` |
| CI | `49492726032`（deb83a3）、`49492784988`（dd4e006）、`49494253041`（f4c0982）均 success |

---

## 三、证据

- `live-product-round-31.json`：新旧用户任务、同窗 `/api/system/info.live`（每镜头 `lens_last_frame_ms`）、实时墙/概览/相机 Playwright 结果（BEFORE v0.36.37 / AFTER v0.36.39）。
- `evidence/shots-index-before.json`、`evidence/shots-index-after.json`：截图索引（版本、视口、overflow、tile 状态）。
- `KANJIA-UI-ROUND-31-v0.36.39.zip`：真实生产 BEFORE（v0.36.37）/AFTER（v0.36.39）截图、索引、README、SHA256SUMS（video 模糊、相机名替换为别名）。

---

## 四、NOT_RUN / 开发中

| 项 | 状态 |
|---|---|
| WS 多路复用接入 `#/live`（§5.4） | 未做；`stream.live_ws` 保持默认关闭 |
| 隔离环境「离线→恢复」自动播放计时、双镜头一坏一好、冷源/过期有界探测 | NOT_RUN（仅代码路径与生产自然状态验证） |
| 真实 `.39` 逐镜头覆盖（kjcover 新窗口） | NOT_RUN |
| `.38+161302` 隔离恢复 | NOT_RUN |
| 最终候选 Integration（含本轮改动） | NOT_RUN |
| AI 连续性 `b54bbdb` 真模型回归（KJ-AI-R29-001） | NOT_RUN（CODE_FIXED，未发布） |
| B 帧 P1（KJ-AI-R29-002） | NOT_RUN |
| 平板 1024×768、设置全部分区、事件/回放/交互截图 | NOT_RUN（ZIP 仅含 5 页 × 2 视口 + 320 实时） |
| 生产/云端 `.38/.39` 后完整清理逐项盘点 | PARTIAL（见 CLEANUP） |
| B 帧 P1 定位（§6.2） | 受控夹具（x264 bf=2）在 Extractor 与 rtspsource→Extractor 两条路径均正常解码，**未复现** R29 的 offers=0；根因仍 OPEN，R29 夹具/发布条件需原样重建（`evidence/decode-bframes-round-31.json`） |
| `.38/.39` 窗口逐镜头覆盖（kjcover） | 已跑：3 个录像镜头 16:00–16:49 窗口 indexed 95.61–96.04%，`deploy_restart` 2.9–3.6 s，`unexplained` 2.6–5.8 s（各 1 处，.38 重启后），`index_lag` 111–124 s（开放尾段），short 8 处 <0.2 s；`evidence/coverage-round-31.json` |