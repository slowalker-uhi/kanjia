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

| 项 | 状态（2026-12-16 更新） |
|---|---|
| WS 多路复用接入 `#/live`（§5.4） | 未做；`stream.live_ws` 保持默认关闭 |
| 隔离环境「离线→恢复」自动播放计时、双镜头一坏一好、冷源/过期有界探测 | NOT_RUN（仅代码路径与生产自然状态验证） |
| 真实 `.39` 逐镜头覆盖（kjcover 新窗口） | 已跑（见下） |
| `.38+161302` 隔离恢复 | **PASS**：`evidence/restore-evidence-38.json`（v0.36.38 `dd4e006`，release tar sha 校验一致，`--internal` 网络无出站，health 200@1131 ms，login ok，DB 计数不变、无迁移、0 ERROR，page_smoke 7 路由全 ok） |
| 最终候选 Integration（含本轮改动） | **success**：run `49683831984`（head `f782b45`，2026-12-16T00:29:24Z→00:33:46Z）；wall-6 四路直播 + 两路等待资源，API 2.4–5.5 ms / 0 超时，page-smoke 7 路由 ok，布局 1/2/4/9/16 全过；`evidence/integration-round-31.json` |
| AI 连续性 `b54bbdb` 真模型回归（KJ-AI-R29-001） | **已跑**（v0.36.38 LAB，`person-still-nobf.mp4`，supplement 10 s，90 s 窗）：offers 181、infer_ok 36、floor_runs 7、floor_confirmed 5、floor_events 5，person 事件 2 条（7.29–16.80 s、42.80–53.79 s）＋ motion 1 条；`b54bbdb` 已随 v0.36.38 发布部署（更正此前“未发布”）；`evidence/ai-regression-round-31.json` |
| B 帧 P1（KJ-AI-R29-002） | **已复现 + 根因定位**：受控 B 帧片段经 RTSP→v0.36.38 LAB 出现 camera frames 增长但 offers=0；根因 `internal/decode/decode.go` Extractor `skipping` 竞态（`New()` 未置位，`Write(AU0)` 与 `run()` 竞态导致 AU1..249 被丢，B 帧 + `-fflags nobuffer` + `-err_detect explode` 下 ffmpeg 报 drain 错误中止）。修复 `8b2fd74`（未发布）：单测 + `TestBFrameProbe` 3/3 frames=83 + 镜像内 decode 测试 PASS；RTSP 路径 B 帧首帧延迟（~18.6 s / 15–20 s 窗口 0 帧）仍 OPEN，需继续定位 |
| 平板 1024×768、设置 13 分区、事件/回放/交互截图 | **已补**：35 张生产截图（v0.36.39，全 overflow=0、0 JS 错误），ZIP 重建为 48 条目 / 45 条索引；`evidence/shots-index-extra.json` |
| 生产/云端 `.38/.39` 后完整清理逐项盘点 | PARTIAL（见 CLEANUP） |
| `.38/.39` 窗口逐镜头覆盖（kjcover） | 已跑：3 个录像镜头 16:00–16:49 窗口 indexed 95.61–96.04%，`deploy_restart` 2.9–3.6 s，`unexplained` 2.6–5.8 s（各 1 处，.38 重启后），`index_lag` 111–124 s（开放尾段），short 8 处 <0.2 s；`evidence/coverage-round-31.json` |

---

## 五、2026-12-16 补验记录（同一 Round 31）

- 只读巡检生产：`v0.36.39 (f4c0982)` healthy，Restarts=1（planned scheduled refresh，gap 1 s），uptime 38483 s，镜像 `.39/.38/.37/.36/.35/.32/.30` 在，备份 9 份，磁盘 932G/129G/800G。
- Integration `49683831984` success；隔离恢复 `v0.36.38 + 161302` PASS；35 张生产截图（桌面/平板/手机）补采并并入 ZIP。
- AI：b54bbdb 真模型回归完成（LAB，v0.36.38）；B 帧 KJ-AI-R29-002 复现并定位根因（decode.go 竞态），修复 `8b2fd74` 已提交（单测/探针通过、CI 运行中），**未发布**（RTSP 路径 B 帧首帧延迟仍 OPEN）。
- 仍 NOT_RUN：WS 接入、隔离「离线→恢复」自动播放计时/双镜头/冷源、真实精度评测、`run.ais` 重建、200% 文字/键盘焦点/axe。
- 交付物更新：`CI-ROUND-31.md`、`UI-UX-ROUND-31.md`、`AI-DETECTION-ROUND-31.md`、`ROUND-31-REPORT.md`、`evidence/{integration-round-31,restore-evidence-38,ai-regression-round-31,decode-bframes-round-31,shots-index-extra}.json`、`KANJIA-UI-ROUND-31-v0.36.39.zip`。