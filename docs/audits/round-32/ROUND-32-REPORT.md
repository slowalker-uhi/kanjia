# Round 32 主报告 · v0.36.40（事件 → 准确回放 → 返回事件列表原处）

时间：2026-12-16（Asia/Shanghai）　起点生产：`v0.36.39`（`f4c0982`）　终点生产：`v0.36.40`（`6f41fc0`）
仓库：`slowalker-uhi/kanjia`　本机：Windows / Docker Desktop　生产：飞牛 NAS 单机 compose（容器 `kanjia`）
状态：**PRODUCT_DELIVERED**

---

## 一、用户可感知成果表

| 实际用户问题 | 旧行为/版本 | 新行为及页面入口 | 正式版本及生产部署 | 实际操作验证/截图 | 仍有限制 |
|---|---|---|---|---|---|
| 在事件中心找到事件后想立刻看那一刻的录像，看完回到事件列表继续翻查：旧版跳转回放比事件发生时间早 5 秒、回放页没有来源提示也没有「返回事件」入口；用浏览器返回后事件列表的镜头/类型筛选和滚动位置丢失 | v0.36.39：事件详情「跳转回放」用 `start_ms - 5000`；回放页无来源条/返回按钮；事件页筛选与滚动只存在内存里；SSE 新事件直接 `unshift` 打断列表 | 事件详情「跳转回放」使用 `event.start_ms` 定位到事件发生时刻；回放页顶部显示来源条（类型·镜头·事件时间）与「← 返回事件」；返回事件页恢复类型/镜头/时间范围/搜索/人物/已处理/切片筛选、已加载页数与滚动位置；SSE 新事件先进入「N 条新事件」提示，不打断当前列表 | **v0.36.40（`6f41fc0`）**，已部署生产（容器 `kanjia` running，restarts=0） | 生产 Playwright 全流程（desktop/m390/m320，事件 16538）：回放落到 `segStart 1797389682159 ≥ cursor 1797389934260`，真实解码 864×480，`currentTime 0.06/0.17/0.24`，`readyState=4`；时钟 `10:58:54` 标题 `2026/12/16 10:58:54`；点「返回事件」后筛选/类型/卡片数 31/滚动 179-449-635 精确恢复。截图见 `KANJIA-UI-ROUND-32-v0.36.40.zip`（BEFORE+AFTER 60 张） | 生产只验证「同一镜头、有录像」路径；无录像/开放尾/保留期/当天无段/加载失败/跨日与 SSE 行为在 LAB harness 验证。冷启动 HEVC 转码 seek 首帧 >25 秒（既有延迟，本轮未改）。概览提示条合并未做（KJ-UI-R32-001 OPEN） |

**正常页面入口**：`#/events` → 事件卡片 → 详情 → 「跳转回放」 → 回放页顶部来源条「← 返回事件」→ 回到 `#/events`（筛选/滚动位置保持）。无需配置开关。

---

## 二、开发与发布过程

| 项 | 内容 |
|---|---|
| 代码 | `internal/web/dist/assets/js/evctx.js`（新建，83 行）：per-tab sessionStorage 有界状态 `kanjia.evlist` / `kanjia.evsource`，只存标识与数字，不写 URL/服务端/日志；`views/events.js`（+110/-31）：保存/恢复筛选、已加载页数与滚动位置，SSE 新事件缓冲为「N 条新事件」chip，openDetail 跳转时保存来源并带 `t=event.start_ms`，`pagehide` 持久化；`views/playback.js`（+130/-10）：来源条/返回按钮、`resolveJump()` 分类定位（命中/gap/开放尾/过期/无录像/当天无段/加载失败）、时钟日期感知、`window.scrollTo(0,0)`；`app.css`（+28）：来源条、窄屏折叠低频区域（`.pb-sub`/`.pb-tl-hint`/`.pb-summary-sec`）、`pctl-more.open` 换行、弹窗按钮触控宽度；`internal/decode/decode.go` / `write_test.go`：**`6bb4ebe` revert `8b2fd74`**（隔离未验证的 B 帧 keyframe gate，保留 f782b45 探针测试） |
| 测试 | 本地：`py -3 scripts/check_js_syntax.py` 23 文件 0 问题；`check_encoding.py` 856 文件 0 问题；`node --check evctx.js`；Docker `golang:1.26-bookworm`：`go build ./...`、`go vet ./internal/decode/... ./internal/web/... ./cmd/...`、`go test -p 2 -count=1 ./internal/decode ./internal/web ./internal/httpapi` 全 PASS；`go test -race -p 2 ./internal/decode ./internal/web` PASS。LAB：`runs/r32/fe/fe_harness.py`（Playwright 真 Chrome，模拟 API + 真实 mp4 640×360 20s，desktop 1440×900 / m390 390×844 / m320 320×640）→ `RESULT: ALL PASS`（见 `runs/r32/fe/harness-final.log`） |
| 提交 | `6bb4ebe revert(decode): isolate unverified B-frame keyframe gate` → `6f41fc0 feat(ui): event-to-playback round trip with accurate seek and return context`（7 文件 +390/-43）；比较基线 `38acc6e..6f41fc0` 共 9 文件 +399/-119 |
| v0.36.40 | tag `v0.36.40`（annotated object `b48b84d`，commit `6f41fc0`），release run **49703419337** 三 job（linux-amd64 / image / publish）全 success，2026-12-16T02:42:10Z 自动公开；5 资产：`kanjia-image-v0.36.40.tar` 216,764,928 B sha256 `0db9cce3…9a23`、`kanjiad-linux-amd64` 21,110,448 B sha256 `e221526d…3a67`、两 `.sha256`、`manifest.json` 620 B sha256 `d89797c4…9442`；镜像内二进制 sha256 `fd3d6ee6…bb21b`，`kanjia v0.36.40 (6f41fc0) linux/amd64 go1.26.12` |
| 部署 | 本机下载 5 资产并核对 `.sha256` → 上传 tar 到 `/tmp/kanjia-image-v0.36.40.tar`，NAS 上 sha256 严格比对 → `docker load`（`Loaded image: kanjia:v0.36.40`，镜像 ID `sha256:089bc31185f2906ccadf43d3d9b7535f768e9a181a56c77062b40dc72b2ab0c7`）→ 备份 `.env` 写 `KANJIA_TAG=v0.36.40` → `docker compose up -d --no-build`（一次计划内重建，容器 Started 2026-12-16T02:44:36Z）→ `deploy_guard.py post` 全 PASS：版本 `v0.36.40 (6f41fc0)`、healthy、restarts=0、相机 5→5、人物 3→3、人脸 15→15、标签 3→3、录像段 9278→9279、3 路录像在写、镜像内二进制 sha 匹配、无新增 ERROR 行。升级前 `deploy_guard.py pre`（含 `VACUUM INTO` 备份 `kanjia-20261216-104104.db`，sha256 前缀 `284417459788ef6a`）全 PASS |
| CI | `49703413226`（main `6f41fc0`）success；`49703419337`（tag v0.36.40）success；此前 `49694347700`（38acc6e）success |
| 最后复验（清理后） | 2026-12-16T03:11Z 只读：`kanjia:v0.36.40` running healthy、restarts=0、`kanjia v0.36.40 (6f41fc0)`、镜像 `sha256:089bc311…0c7`、`/api/health` ok（uptime 1624s）、磁盘 932G/127G used/802G free、DB 备份 10 份、生产仅保留 `.40`/`.39` 两个 kanjia 镜像、dangling=0 |

---

## 三、证据

- `event-playback-round-32.json`：用户任务、PRODUCTION BEFORE/AFTER 全流程遥测（事件 id、start/end、时钟、cursor、segStart、解码尺寸/`currentTime`/`readyState`、返回后筛选/滚动/卡片数）、7 项检查、LAB 覆盖项、限制。
- `live-product-round-32.json`：部署后只读巡检（版本/共 6 镜头索引计数/bytes/recent segments/recent 24h 事件数 1008）。
- `GITHUB-REVIEW-ROUND-32.md` + `CODE-REVIEW-PACK-ROUND-32.zip`：源码复审包（23 条目，2,040,884 B，见该报告与 manifest）。
- `KANJIA-UI-ROUND-32-v0.36.40.zip`：真实生产 BEFORE（v0.36.39）30 张 + AFTER（v0.36.40）30 张 = 60 PNG，含 `production/flow-before.json`、`production/flow-after.json`、`screenshot-index.json`、`SHA256SUMS`、`README.md`（每个 video/img 用不透明 `#23232b` 色块遮盖并隐藏原元素；文本别名/IP/MAC/宿主路径/长数字替换）。
- `KANJIA-UI-ROUND-31-v0.36.39-REDACTED.zip`：纠正旧 R31 隐私包的重新采集包（同一生产版本 v0.36.39，`f4c0982`，不透明遮罩，30 张）。
- `runs/r32/flow-before.json`、`flow-after.json`、`live-after.json`、`runs/r32/fe/harness-final.log`（本地保留，不入公开仓库）。
- `CI-ROUND-32.md`、`AI-DETECTION-ROUND-32.md`、`CLEANUP-ROUND-32.md` + `cleanup-manifest-round-32.json`、`AUDIT-ROUND-32.md`、`UI-UX-ROUND-32.md`。

---

## 四、用户任务实测（生产 BEFORE/AFTER）

| 视口 | BEFORE（v0.36.39） | AFTER（v0.36.40） |
|---|---|---|
| 1440×900 | 事件 16529（motion，camera-1 镜头1）：跳转后 `cursor = start_ms - 5000`；无来源条、无返回按钮；浏览器返回到事件页后镜头/类型筛选丢失（`lens ""`/`typeOn ""`），滚动 171→0 | 事件 16538（person，camera-1 镜头1）：来源条「来自事件：人 · camera-1 镜头1 · 2026/12/16 10:58:54」「已定位到事件时间」；视频 864×480、`rs=4`；点「← 返回事件」后筛选/类型/卡片数 31/滚动 179 恢复 |
| 390×844 | 跳转提前 5 秒；返回后筛选丢失、滚动 440→432 | 来源条+返回按钮在首屏；时间轴在控制条下方可见（`pctlGap ≤ 60`，未裁切）；返回后筛选恢复、滚动 449 |
| 320×640 | 跳转提前 5 秒；返回后筛选丢失 | 无横向溢出（`overflow_px=0`）；返回后筛选恢复、滚动 635；`cursor` 在 seek 落点后随播放推进约 205 ms |

**LAB harness 额外覆盖（非生产）**：当日 gap（给「跳到最近一段 HH:MM:SS」入口并落到可用段）、开放尾（30 分钟内提示索引开放尾）、过期（早于 `oldest_ms` 提示保留期）、完全没有录像、当天无该镜头录像、`/api/recordings` 500 加载失败、无来源深链不显示来源条、SSE 新事件提示「1 条新事件」不打断列表、点击后才插入首卡、跨日时钟显示完整日期时间、浏览器 `history.back()` 恢复筛选/滚动（桌面 100 卡滚动 1441→1441）。

---

## 五、R31 报告冲突复核与实时状态

- **相机页「全绿在线」**：v0.36.39（BEFORE）与 v0.36.40（AFTER）的生产 `#/cameras` 截图中，离线相机的镜头徽标显示「媒体不可用」（非绿色），与概览离线一致；R31 报告里的「全部绿色在线」在 .39/.40 上未复现。**DISPROVED（针对 .39/.40）**。
- **概览重复警示 / 状态来源**：v0.36.39 BEFORE 截图中概览同时出现两条黄色提示（「N 路镜头当前没有有效画面」+「N 个设备有未恢复的离线告警」）；两组提示来自不同数据源（`/api/system/info.live` 媒体统计 vs 开放告警），同一批离线设备会被重复提示。v0.36.40 AFTER 首轮采集（重启后早期）只显示离线告警条，因为 `overview.js:109-111` 的媒体条依赖 `info.live` 已就绪；稍后采集时相机状态变化又显示两条。**登记 KJ-UI-R32-001（OPEN，本轮未改 overview）**。
- **媒体语义**：本轮未改 R31 的 per-lens `mediaState` 路径；实时墙/概览/相机页状态来源保持 R31 实现。

---

## 六、AI / 解码

- 生产配置未变：AI 开启，`yolo11n.onnx` + `libonnxruntime.so`，`min_score 0.45`、`fps 2`、`concurrency 1`、23 类；`supplement_sec`/`ai.tiles` 未在配置中出现（沿用默认 0），未重做旧贴片实验。
- `8b2fd74` 已通过 `6bb4ebe` 回滚（不是发布前移动 tag，也未改写历史）；`f782b45` 的 B 帧探针测试保留。**v0.36.40 发布代码不包含未验证的 keyframe gate 修复**；KJ-AI-R29-002 仍为 INVESTIGATING（RTSP B 帧路径在 R31 中 15–20s 窗口 decoded=0，首帧约 18.6s）。本轮没有新的 B 帧假设，未重复实验。
- 本轮未重跑真模型 AI 回归（`ai-evaluation` NOT_RUN）；解码行为回到 v0.36.39 已验证状态。

---

## 七、NOT_RUN / 开发中

| 项 | 状态 |
|---|---|
| 概览重复警示合并（同设备两条提示） | NOT_RUN（KJ-UI-R32-001 OPEN；建议合并成一条并让媒体条在 `live` 未就绪时回退到 cameras/health 或显示「状态未知」，列入下一轮） |
| 隔离环境实时状态回归（离线→恢复计时、双镜头一坏一好、冷源/过期有界探测） | NOT_RUN（沿用 R31） |
| WS 接入 `#/live` | 未做；`stream.live_ws=false` 保持 |
| 真实 B 帧 RTSP 验证 | NOT_RUN（无新假设） |
| 真模型 AI 连续回归 | NOT_RUN（本轮无 AI 改动） |
| 200% 文字缩放 / 键盘焦点顺序 / axe 自动化 | NOT_RUN |
| 跨午夜、开放尾、保留期等分类的生产实例 | 仅 LAB harness 验证（不制造生产数据） |
| 冷启动转码 seek 首帧 | 既有延迟：首轮 AFTER 桌面 12s/25s 未出帧、35s 后成功；后续热态约 1s（见 KJ-UI-R32-004） |

---

## 八、三环境清理（摘要，详见 CLEANUP-ROUND-32.md）

- 本地：`runs/` 1,004,700,545 B → 4,796,700 B（删除 691 项旧运行目录/文件与发布归档、测试素材）；`docs/audits/round-31/` 整体删除（报告在 git 历史）；只保留 `docs/audits/round-32/`。
- 生产：删除 218 个悬空 kanjia 镜像、旧 kanjia 镜像 v0.36.30/.32/.35/.36/.37/.38、`/tmp/kanjia-image-v0.36.40.tar`；保留 `.40`（当前）+ `.39`（回滚）、10 份 DB 备份、真实录像/DB/人物库/事件/配置未触碰；dangling 0，磁盘 127G used / 802G free。
- 云端：GitHub Actions artifacts 60 个 → 删除 52 个（5,085,216,300 B），保留 8 个（886,703,820 B，对应 4 个受保护 run）；Release/v0.36.40 五资产保留。

---

## 九、交付文件（docs/audits/round-32/）

`ROUND-32-REPORT.md`、`AUDIT-ROUND-32.md`、`UI-UX-ROUND-32.md`、`GITHUB-REVIEW-ROUND-32.md`、`CODE-REVIEW-PACK-ROUND-32.zip`、`event-playback-round-32.json`、`live-product-round-32.json`、`KANJIA-UI-ROUND-32-v0.36.40.zip`、`KANJIA-UI-ROUND-31-v0.36.39-REDACTED.zip`、`AI-DETECTION-ROUND-32.md`、`CI-ROUND-32.md`、`CLEANUP-ROUND-32.md`、`cleanup-manifest-round-32.json`。
