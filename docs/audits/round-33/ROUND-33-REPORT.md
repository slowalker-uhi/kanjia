# Round 33 主报告 · v0.36.41 / v0.36.42（目标优先的回放定位、取消旧请求与如实的定位状态）

时间：2026-12-16（Asia/Shanghai）　起点生产：`v0.36.40`（`6f41fc0`）　终点生产：`v0.36.42`（`1a7a8a4`）
仓库：`slowalker-uhi/kanjia`　本机：Windows / Docker Desktop　生产：飞牛 NAS 单机 compose（容器 `kanjia`）
状态：**PRODUCT_DELIVERED**

---

## 一、用户可感知成果表

| 实际用户问题 | 旧行为/版本 | 新行为及页面入口 | 正式版本及生产部署 | 实际操作验证/截图 | 仍有限制 |
|---|---|---|---|---|---|
| 从事件中心点「跳转回放」看事件那一刻的录像：进入回放后先等很久才出画面，期间页面先拉缩略图带、预载当天第一段并预载下一段，目标录像和这些请求互相抢资源；页面在真正出画面前就显示「已定位到事件时间」，出错或没有录像时说明不准确；切换镜头/日期/时间或离开时旧请求和旧画面还在继续 | v0.36.40：`loadDay` 先预载首段+请求 `/api/thumbs/strip`，再 `resolveJump`；`startAt` 立即 `preloadNext()` 并马上显示「已定位到事件时间」；`DualVideo.play` 吞掉失败；`router.js` 不取消旧视图；显式镜头不存在时静默回退到第一个镜头；`stats.newest+30min` 直接猜「还在写入」 | 事件详情「跳转回放」/深链带 `t` 时只加载目标段：**目标首帧出来后才**补缩略图带（延迟 600ms）与下一段预载；状态按真实阶段显示「正在定位事件时间…」→「正在加载目标录像…」→ 首帧就绪才「已定位到事件时间」，12 秒未出帧提示「较慢，仍在等待」；定位失败分「索引查询失败 / 无任何录像 / 早于最早可用录像 / 当前索引尚无该时刻 / 当天无该镜头录像（附最新索引提示）/ 最近一段入口」；显式指定不存在的镜头明确提示不加载；快速切镜头/日期/时间/离开会取消旧请求与旧播放（`AbortController` + 世代 + epoch） | **v0.36.41（`3dadfcf`）**，已部署生产；**v0.36.42（`1a7a8a4`）** 修复切换镜头后点「播放」无反应并部署生产（容器 `kanjia` running healthy，restarts=0） | 生产三视口（desktop 1440×900 / m390 / m320）事件 17028：请求顺序 `/api/recordings` 84ms → `/media/15764` 131ms → `/api/thumbs/strip` 1228ms（首帧后）；首帧 642/361/340ms，点击到首帧 1579/1329/1310ms（BEFORE 461ms/734/727/700 但请求顺序为 recordings→strip→media 并发）；时钟 21:20:28、标题 2026/12/16 21:20:28；返回事件列表筛选/锚点恢复（40→40 卡）。截图见 `KANJIA-UI-ROUND-33-v0.36.42.zip`（BEFORE+AFTER 102 张） | 生产只验证「同一镜头、有录像」路径；无录像/开放尾/过期/权限/加载失败由 LAB harness + 单测验证。冷启动 HEVC 转码 seek 首帧 >25s（KJ-UI-R33-009 OBSERVING，本轮未改转码）。概览提示条合并未做（KJ-UI-R33-006 OPEN）。LAB 实测修复前「切镜头后点播放无效」（v0.36.40/.41），v0.36.42 已修（LAB 10/10） |

**正常页面入口**：`#/events` → 事件卡片 → 详情 → 「跳转回放」 → 回放页顶部来源条（事件类型·镜头·时间）+ 定位状态 + 「← 返回事件」→ 回到 `#/events`（筛选/已加载页/锚点保持）。直接进入 `#/playback` 无来源时不显示来源条。无需配置开关。

---

## 二、开发与发布过程

| 项 | 内容 |
|---|---|
| 代码（v0.36.41 `3dadfcf`） | `internal/web/dist/assets/js/views/playback.js`（+302/-82）：target-first、`loadDay` 取消/世代、`resolveJump` 半开区间与准确文案、`lensMissing`、`targetReady`、`cancelPlayback`/`releaseStrip`/`cleanup`、`dayBounds`、`limitHit`、`__pbState` 扩展；`views/events.js`（+150/-44）：`loadSeq` 最后一次生效、固定时间窗分页、SSE 上限 50 + 刷新 chip、hour 过滤、锚点恢复、批量失败计数、`pagehide` 持久化、清理监听器；`evctx.js`（+91/-30）：V2 账号绑定 + 30 分钟 TTL + 有界字段，搜索词/人物名仅内存；`main.js`（+4）：退出登录/401/账号变化 `clearEventCtx()`；`router.js`（+15/-1）：世代 + `AbortController` 取消旧视图；`player.js`（+23/-4）：epoch、`onPlayError`、`stop()` 清 `dataset.url/base`；`internal/httpapi/media.go`（+9）：转码前检查文件存在、`from` 非法归零；`internal/httpapi/media_test.go`（+31 新）：缺失文件返回 404 |
| 代码（v0.36.42 `1a7a8a4`） | `views/playback.js`：`pbPlay`/`seekBy`/`stepFrame` 改查 `v.getAttribute("src")`（修 LAB 实测的切镜头后点播放无反应：`currentSrc` 残留旧 URL） |
| 测试 | 本地：`check_js_syntax.py` 23 文件 0 问题；`check_encoding.py` 858 文件 0 问题；Docker `golang:1.26-bookworm`：`go build ./...`、`go vet ./internal/httpapi/... ./internal/runtime/... ./internal/web/...`、`go test -count=1 ./internal/httpapi/... ./internal/runtime/... ./internal/web/...` 全 PASS（httpapi 20.398s、runtime 10.625s、web 0.008s）；LAB：`runs/r32/fe/fe_harness.py`（Playwright，模拟 API + 真实 mp4，desktop/m390/m320）→ `RESULT: ALL PASS`（`runs/r33/harness-r33.log`）；`runs/r33/media_integration.py`（LAB 合成 HEVC/H264 + 音频，镜像 `kanjia:v0.36.42`）→ **10/10 PASS**（`playback-performance-round-33.json（lab_media_integration_evidence 节）`） |
| 提交 | `3dadfcf feat(playback): target-first loading, cancel stale requests, honest locate states` → `1a7a8a4 fix(playback): start playback after a lens switch when the element has no src attribute`；比较基线 `d7c41ad..1a7a8a4`（2 commits，12 文件） |
| v0.36.41 | tag `v0.36.41`（commit `3dadfcf`），release run **49791043312** success，2026-12-16T12:00:51Z 自动公开；5 资产（manifest 620B、tar 216,770,048B sha `33838276…`、tar.sha256、kanjiad 21,126,832B sha `ff206f25…`、binary.sha256）；`kanjia v0.36.41 (3dadfcf) linux/amd64 go1.26.12`，镜像 `sha256:b09f9ea4e89287ae1242e56c7d13551aaf7e82ca413bd283a32762c83840d6f3` |
| v0.36.42 | tag `v0.36.42`（commit `1a7a8a4`），release run **49805194114** success，2026-12-16T13:17:32Z 自动公开；5 资产：`kanjia-image-v0.36.42.tar` 216,769,536B sha `2e143fcc…1b79`、`kanjiad-linux-amd64` 21,126,832B sha `0981d005…1759`、两 `.sha256`、`manifest.json` 620B sha `c022b8b2…afa7`；镜像内二进制 sha `2b4e7bbb…2cf1`，`kanjia v0.36.42 (1a7a8a4) linux/amd64 go1.26.12` |
| 部署 | v0.36.41：guard pre（备份 `kanjia-20261216-200150.db`）→ 上传 tar + 远端 sha256 严格比对 → `docker load` → 写 `.env` `KANJIA_TAG=v0.36.41` → `docker compose up -d --no-build` → guard post 0 失败。v0.36.42：guard pre（备份 `kanjia-20261216-212031.db`）→ 上传 `/tmp/kanjia-image-v0.36.42.tar` 40.4s，远端 sha256 `2e143fcc…` 一致 → `docker load`（镜像 ID `sha256:52f9b50f695ac2b7a6f9e9c9e9d8438fa876d9c8e1742649d0aff96a6a059904`）→ compose up → 容器 Started 2026-12-16T13:21:48Z；guard post 0 失败（版本 v0.36.42、healthy、restarts=0、相机 5→5、人物 3、人脸 16、标签 3、录像段 9218、3 路录像在写、镜像内二进制匹配、无新增 ERROR） |
| CI | `49791035629`（ci main `3dadfcf`）success；`49791043312`（release v0.36.41）success；`49805185360`（ci main `1a7a8a4`）success；`49805194114`（release v0.36.42）success |
| 回滚资产与隔离验证 | 保留 `v0.36.41` 镜像 `b09f9ea4…`；`v0.36.39` 镜像在隔离网络验证：v0.36.39 + 备份 `kanjia-20261216-104104.db` 副本 → 启动成功、health 154ms、login OK、cameras 5、recordings 9278/100,575,155,342 B、events 16524、persons 3、DB 计数前后一致、无迁移、外网不可达（rc=7，内部网络）、验证后容器/网络/数据副本已删除（`playback-performance-round-33.json（rollback39_evidence 节）`） |
| 清理后复验 | 2026-12-16T14:0xZ：生产仅 `kanjia:v0.36.42`（`52f9b50f695a`）+ `v0.36.41`（`b09f9ea4e892`），dangling 0，无 `/tmp/kanjia-image-*.tar`；容器 running healthy、restarts=0、镜像 `52f9b50f…059904`、`/api/health` ok（uptime 1468s）、磁盘 932G/118G used/811G free（13%）、DB 备份 12 份、docker df 12 images 14.07GB（build cache 10.19GB 保留） |

---

## 三、证据

- `playback-performance-round-33.json`：BEFORE/AFTER 阶段时间（点击→请求→首帧→连续帧）、请求顺序、解码尺寸、取消与 ffmpeg 计数、LAB 断言、环境/版本/输入哈希。
- `event-playback-round-33.json`：事件→回放→返回全流程遥测（事件 id/start/end、来源条文本、cursor/clock/clockTitle/jumpState、返回后筛选/锚点/卡片数）。
- `event-playback-round-33.json（live_product 节）`：部署后只读巡检（版本 v0.36.42、6 镜头索引计数/bytes、3 路有录像 3 路 count 0、7 天事件 7944、1 条 camera_offline 告警 count 6159）。
- `GITHUB-REVIEW-ROUND-33.md` + `CODE-REVIEW-PACK-ROUND-33.zip`（2,114,468 B，34 条目；内嵌 `snapshot/kanjia-1a7a8a4-source.zip` 854 条目，不含 `docs/audits`）。
- `KANJIA-UI-ROUND-33-v0.36.42.zip`：真实生产 BEFORE（v0.36.40）51 张 + AFTER（v0.36.42）51 张 = 102 PNG，含 `production/flow-before.json`、`production/flow-after.json`、`screenshot-index.json`、`README.md`、`SHA256SUMS`（覆盖除自身外全部成员）；video/img/canvas 用不透明 `#23232b` 色块遮盖并隐藏原元素，文本/输入值/属性按别名表替换并做 IP/MAC/路径/长数字清洗。
- `PRIVACY-CORRECTIONS-ROUND-33.zip`（7,717,612 B，11 条目）：修正 R32 UI ZIP/JSON/清理清单/源码包与 R31 REDACTED ZIP 的隐私与校验缺口。
- `playback-performance-round-33.json（lab_media_integration_evidence 节）`、`playback-performance-round-33.json（rollback39_evidence 节）`；`runs/r33/harness-r33.log`、`runs/r33/go-checks.log`（本地保留，不入公开仓库）。
- `ROUND-33-REPORT.md 附录 A`、`ROUND-33-REPORT.md 附录 B`、`ROUND-33-REPORT.md 附录 C` + `event-playback-round-33.json（cleanup_manifest 节）`、`AUDIT-ROUND-33.md`、`UI-UX-ROUND-33.md`。

---

## 四、用户任务实测（生产 BEFORE/AFTER）

| 视口 | BEFORE（v0.36.40，`6f41fc0`，11:56Z） | AFTER（v0.36.42，`1a7a8a4`，13:25Z） |
|---|---|---|
| 1440×900 | 事件 16960（motion）：请求顺序 `/api/recordings` 122ms → `/api/thumbs/strip` 154ms → `/media/15704`+`/media/15707` 159ms（strip 与媒体并发）；首帧 461ms、点击到首帧 734ms | 事件 17028（motion，camera-2 镜头2）：`/api/recordings` 84ms → `/media/15764` 131ms → `/api/thumbs/strip` 1228ms（首帧后）；首帧 642ms、点击到首帧 1579ms；`clock 21:20:28`/`title 2026/12/16 21:20:28`；`jumpState 已定位到事件时间`；视频 640×360、`rs=4`、`paused=False`；返回筛选保持、`anchor 346→346`、`scroll_delta 0`、卡片 40→40 |
| 390×844 | 首帧 461ms、点击到首帧 727ms；请求顺序 recordings 96ms → strip 142ms → media 151ms；返回后原始 scrollY 613 | 首帧 361ms、点击到首帧 1329ms；recordings → `/media/15764` 129ms → strip 949ms；返回筛选保持、`anchor 345→345`、卡片 40→40；原始 scrollY 差值 -264（筛选面板返回时折叠，锚点恢复正确） |
| 320×640 | 首帧 461ms、点击到首帧 700ms；请求顺序 recordings 79ms → strip 119ms → media 126ms；返回 scrollY 770 | 首帧 340ms、点击到首帧 1310ms；recordings → media → strip 941ms；返回筛选保持、`anchor 252→252`、卡片 40→40；原始 scrollY 差值 -329（同上） |

**LAB 额外覆盖（非生产）**：gap（「跳到最近一段 HH:MM:SS」并落到可用段）、开放尾（「当前索引最新录像到 …，还没有 … 的录像（可能尚未生成或尚未写入索引）」）、早于最早可用录像、完全没有录像、当天无该镜头录像、加载失败、深链无来源、SSE 新事件 chip 与「刷新列表」上限、浏览器 `history.back()` 恢复、分类筛选/滚动保持、跨日时钟标题、target-first 无 strip 先于媒体、快速切换取消旧请求（`ERR_ABORTED`）、离开页面取消、跨段连续、关闭后无孤儿 ffmpeg（baseline 4 → 4）。

---

## 五、R32 / R31 结论复核与实时状态

- **R32 KJ-UI-R32-001（概览提示条重复）**：v0.36.42 AFTER 概览截图仍为 1 条无画面提示 + 1 条离线告警；`overview.js` 本轮未改。转记 **KJ-UI-R33-006 OPEN**。
- **R32 KJ-UI-R32-002/003**：保持 FIXED/PROD_VERIFIED；本轮 target-first 与准确文案升级为 KJ-UI-R33-001/002。
- **R32 KJ-UI-R32-004（冷启动 HEVC seek >25s）**：本轮未复测，状态改 **OBSERVING**（KJ-UI-R33-009）；本轮生产首帧为热态 642/361/340ms。
- **R32 KJ-UI-R32-005 / 隐私**：R32 自身残留（settings 截图宿主路径、JSON 真实 lens id、SHA256SUMS 缺 README/index、源码包含 R31 历史报告）由 `PRIVACY-CORRECTIONS-ROUND-33.zip` 纠正（KJ-UI-R33-008）。
- **R31「相机页全绿在线」表述更正**：R32 记为 DISPROVED（.39/.40 采样未见全绿）；按本轮任务书，不同采样不能否定 R31 原记录，更正为 **NOT_REPRODUCED / OBSERVING**，R31 原结论保持。
- **实时状态**：本轮未改 `overview.js`/`live.js`/`cameras.js`；per-lens `mediaState` 沿用 R31 实现（KJ-UI-R31-001）。

---

## 六、AI / 解码

- 生产配置未变：AI 开启，`yolo11n.onnx` + `libonnxruntime.so`，`min_score 0.45`、`fps 2`、`concurrency 1`、23 类，类别阈值 person .45 / pet .35 / vehicle .5，`event_gap_sec 20`；`supplement_sec`/`ai.tiles` 未出现（沿用默认 0），未重做旧贴片实验。
- `8b2fd74` 已在 R32 由 `6bb4ebe` 回滚；v0.36.41/.42 均不含该未验证修复；`f782b45` 的 B 帧探针测试保留。KJ-AI-R29-002 仍为 **INVESTIGATING**（RTSP B 帧路径未通过；本轮无新假设、未实验）。
- 本轮未重跑真模型 AI 回归（NOT_RUN）；生产 7 天事件 7944 条、3 路有录像镜头计数 3098/3061/3056。

---

## 七、NOT_RUN / 限制

- 生产无录像/开放尾/过期/权限/加载失败分类未实测（LAB + 单测覆盖）。
- 冷启动 HEVC 转码 seek 首帧复测 NOT_RUN。
- 概览提示条合并未做（OPEN）。
- 隔离环境「离线→恢复」自动播放计时、双镜头一坏一好、冷源/过期有界探测 NOT_RUN。
- B 帧真实 RTSP 实验、AI 回归、WS 接入、200% 缩放/焦点/axe、云 integration workflow NOT_RUN。
- 返回事件按钮高度 28px，未达 44px 推荐触控高度（后续改进）。
- `scripts/gate.sh` 全量（含 race/govulncheck）本轮未在本地跑（以 Docker go build/vet/test + 云端 CI 代替）；race 与 govulncheck 未跑。

---

## 八、清理与交付

- 本地：拆除 LAB（`kj-nvr`/`kj-pub*`/`kj-rtsp`/`kj-lab` 网络与数据）；删除本地 kanjia 镜像 v0.36.42/.41/.39/.32/.30/.28（保留 `golang:1.26-bookworm`）；删除 `runs/r32`、`runs/r33/{lab,release,release42,rollback39,privacy,__pycache__}`；`runs` 由约 1,484 MB 降至 8.8 MB（≤1 GiB）；`docs/audits/round-32` 本地整体删除（历史报告在 git 历史，ZIP 不可恢复；所有者已收到）。
- 生产：删除 `kanjia:v0.36.40`、`kanjia:v0.36.39` 与 `/tmp/kanjia-image-v0.36.41.tar`、`/tmp/kanjia-image-v0.36.42.tar`；保留 v0.36.42 + v0.36.41；12 份 DB 备份全部保留；dangling 0；build cache 10.19GB 未动。
- 云端：18 个 artifacts（1,993,691,747 B）→ 删除 10 个（1,106,940,558 B，0 失败），保留 8 个（886,751,189 B），保护 run `49805194114`、`49805185360`、`49791043312`、`49791035629`。
- 交付清单（`docs/audits/round-33/`，本轮按所有者要求把文件数控制在 10 个以内，共 9 个文件）：`ROUND-33-REPORT.md`（含附录 A CI/门禁、附录 B AI 检测、附录 C 三环境清理）、`AUDIT-ROUND-33.md`、`UI-UX-ROUND-33.md`、`GITHUB-REVIEW-ROUND-33.md`、`CODE-REVIEW-PACK-ROUND-33.zip`、`playback-performance-round-33.json`（含媒体集成与回滚验证完整证据）、`event-playback-round-33.json`（含 live_product 与 cleanup_manifest 节）、`KANJIA-UI-ROUND-33-v0.36.42.zip`、`PRIVACY-CORRECTIONS-ROUND-33.zip`。

---

## 附录 A：CI 与门禁（合并自 ROUND-33-REPORT.md 附录 A）

版本：`v0.36.40`（`6f41fc0`）→ `v0.36.42`（`1a7a8a4`）　时间：2026-12-16（Asia/Shanghai）

---

## 一、本地门禁（最终代码 `1a7a8a4`）

| 检查 | 结果 | 证据 |
|---|---|---|
| `py -3 scripts/check_js_syntax.py` | 23 文件，0 问题 | 本轮复跑输出 |
| `py -3 scripts/check_encoding.py` | 858 文件，0 问题 | 本轮复跑输出 |
| `node --check`（evctx/events/playback/player/router/main） | 通过 | 语法检查已覆盖 |
| `scripts/check_secrets.py --staged` | 通过（pre-commit） | 提交记录 |
| Docker `golang:1.26-bookworm`：`go build ./...`、`go vet ./internal/httpapi/... ./internal/runtime/... ./internal/web/...`、`go test -count=1 ./internal/httpapi/... ./internal/runtime/... ./internal/web/...` | 全部 PASS；`ok kanjia/internal/httpapi 20.398s`、`ok kanjia/internal/runtime 10.625s`、`ok kanjia/internal/web 0.008s` | `runs/r33/go-checks.log` |
| 新增后端测试 | `internal/httpapi/media_test.go` `TestTranscodeMissingFileIsNotFound`：h265 段文件不存在时 `GET /media/{id}?codec=h264&h=720&from=0` 返回 404 | 同上 |
| LAB 浏览器 harness（模拟 API + 真实 mp4 640×360 20s；desktop 1440×900 / m390 390×844 / m320 320×640） | `== RESULT: ALL PASS` | `runs/r33/harness-r33.log` |
| LAB 真实媒体集成（`scripts/testing/medialab.py`：2 路合成流 lab-1 h264、lab-2 hevc + 音频；镜像 `kanjia:v0.36.42`） | **10/10 PASS**（direct h264、HEVC→H264 转码、音频、浏览器首帧、target-first 无 strip 先于媒体、快速切换取消旧请求、新目标首帧、播放中离开取消、跨段连续、关闭后无孤儿 ffmpeg） | `docs/audits/round-33/playback-performance-round-33.json（lab_media_integration_evidence 节）` |
| 真实媒体集成细节 | lab-2 转码首字节 3540 ms、h264+aac 640×360；deep link 首帧 3781 ms；target_first 首媒体请求 315 ms、strip 请求 0；ffmpeg baseline 4 → after close 4 | 同上 |
| 回滚隔离验证 | `v0.36.39`（`f4c0982`）+ 备份 `kanjia-20261216-104104.db`：health 154 ms、隔离外联 rc=7、登录/相机 5/事件 16524/段 9278/人物 3、前后 DB 计数一致、schema 未迁移、日志无 ERROR、容器/网络/数据副本已清理 | `docs/audits/round-33/playback-performance-round-33.json（rollback39_evidence 节）` |

## 二、GitHub 云端

| run | 工作流 | 触发/提交 | 结果 |
|---|---|---|---|
| 49813411830 | ci | push main `aafed46`（Round 33 docs） | success |
| 49805194114 | release | push tag `v0.36.42`（`1a7a8a4`） | success（linux-amd64 / image / publish） |
| 49805185360 | ci | push main `1a7a8a4` | success |
| 49791043312 | release | push tag `v0.36.41`（`3dadfcf`） | success |
| 49791035629 | ci | push main `3dadfcf` | success |
| 49709136120 | ci | push main `d7c41ad`（Round 32 docs） | success |
| 49703419337 | release | tag `v0.36.40`（`6f41fc0`） | success |
| 49703413226 | ci | main `6f41fc0` | success |
| 49683831984 | integration | workflow_dispatch `f782b45` | success（4m22s，本轮未重跑 integration 工作流；真实媒体集成在本地 LAB 用最终镜像执行） |

- 本轮未新增或修改 workflow；发布仍由 tag 触发 `release.yml`：先跑测试再构建二进制/镜像 → 草稿 Release → 上传 5 资产 → 校验数量后公开。
- 云端 integration 工作流本轮 **NOT_RUN**（本地 LAB 媒体集成覆盖了等价路径，且使用最终发布镜像）。

## 三、发布资产（v0.36.42）

| 资产 | 大小 (B) | sha256 |
|---|---|---|
| `kanjia-image-v0.36.42.manifest.json` | 620 | `c022b8b25c9858f98ea2f6e70d4ab743c6ddf470e46a54f8df3a7ac4f0a7afa7` |
| `kanjia-image-v0.36.42.tar` | 216,769,536 | `2e143fcc3a87c35ab4cf57c26de53251f2caea29c524dbcc36fa52d53eda1b79` |
| `kanjia-image-v0.36.42.tar.sha256` | 83 | `3b0ad3aba30b01df2249bff8df3fba75550fa06fba294a564d480191713595ff` |
| `kanjiad-linux-amd64` | 21,126,832 | `0981d005c2ad1410e8443a696efa2e4f7bba3ad2e63942df24833dc7fd731759` |
| `kanjiad-linux-amd64.sha256` | 86 | `4eeb8fa4a865d97e553f28ed78b796bacf141eba134315fcc763181a5e7f9ce3` |

manifest 身份：runner image id `sha256:cc790191…`（本地 docker load 后 ID 不同属正常）；`version kanjia v0.36.42 (1a7a8a4) linux/amd64 go1.26.12`；`in_image_binary` `2b4e7bbb5ea526972747851af59622e888aa59a45019bd07b41ec1c0d89b2cf1`（与生产容器内二进制一致）。v0.36.41 资产：manifest `ca1a074f…`、tar `33838276…`（216,770,048 B）、kanjiad `ff206f25…`（21,126,832 B）。

## 四、部署

1. `deploy_guard.py pre`：0 失败；`VACUUM INTO` 备份 `kanjia-20261216-212031.db`。
2. 本机下载 v0.36.42 五资产核对 `.sha256` → 上传 tar → NAS 上严格比对 sha256 → `docker load`（生产镜像 ID `sha256:52f9b50f695ac2b7a6f9e9c9e9d8438fa876d9c8e1742649d0aff96a6a059904`）→ `.env` 写 `KANJIA_TAG=v0.36.42` → `docker compose up -d --no-build`（计划内一次重建，容器 Started 2026-12-16T13:21:48Z）。
3. `deploy_guard.py post`：0 失败（版本 `v0.36.42 (1a7a8a4)`、restarts=0、相机 5→5、人物 3→3、人脸 16→16、标签 3→3、录像段 9218→9218、3 路录像在写、镜像内二进制 sha 匹配、无新增 ERROR）。
4. 同日下午先部署过 `v0.36.41`（`3dadfcf`，12:03:24Z，healthy restarts=0），`v0.36.42` 是其上单提交修复（切镜头后点播放无效，`1a7a8a4`）。
5. 部署后生产巡检 `live-after.json`（13:37:56Z）：`v0.36.42`、uptime 967s、5 相机/6 镜头/9215 段/17028 事件/1 用户、7d 事件 7944、3 路活动镜头 count 3098/3061/3056、3 路 count 0、1 条 `camera_offline` 开放告警（count 6159，既有离线相机）。
6. 回滚：`.env` 改回 `v0.36.41` → `docker compose up -d --no-build`；v0.36.41 镜像已在生产保留。旧 `.39` 回滚路径已用隔离容器验证（见上）。

## 五、未运行 / 限制

- `scripts/gate.sh` 全量（race/govulncheck）本轮未跑；`go test -race` 本轮未跑（R32 跑过；本轮改动集中在 JS 与 media.go 小改）。
- 云端 integration 工作流未触发。
- 200%/键盘焦点/axe 未测。

---

## 附录 B：AI 检测（合并自 ROUND-33-REPORT.md 附录 B）

版本：`v0.36.42`（`1a7a8a4`）　时间：2026-12-16（Asia/Shanghai）

## 结论

- 本轮**未改动** AI 检测代码、模型、阈值或调度；`stream.live_ws=false`、`stream.shared_transcode=false` 保持；`supplement_sec` / `tiles` 未配置（默认 0），不重做旧贴片实验。
- 未验证的 B 帧 keyframe gate（`8b2fd74`）在 Round 32 已由 `6bb4ebe` revert，**不在 v0.36.41 / v0.36.42 中**；`f782b45` 探针测试保留。
- 本轮未运行 AI 回归（`runs/r33` 无 ai-regression 产物）→ **NOT_RUN**。

## 生产配置核对（只读）

| 项 | 值 |
|---|---|
| ai.enabled | true |
| model | `yolo11n.onnx` |
| runtime_lib | `libonnxruntime.so` |
| min_score | 0.45 |
| fps | 2 |
| concurrency | 1 |
| classes | 23 |
| 类别阈值 | person 0.45 / pet 0.35 / vehicle 0.5 |
| event_gap_sec | 20 |
| supplement_sec / tiles | 未配置 → 默认 0 |

## 生产只读状态（部署后巡检，13:37:56Z）

- 5 相机 / 6 镜头；3 路活动镜头录像索引在推进（count 3098/3061/3056，bytes 28,946,770,264 / 30,340,545,941 / 30,727,436,850）；3 路 count 0（2 台离线相机 + 相机 5 未开录像镜头），升级前后一致。
- 7 天事件总数 7944；告警 1 条开放 `camera_offline`（count 6159，既有离线相机），本轮未新增告警类型。
- 容器 healthy、restarts=0，日志无新增 ERROR 行。

## 未做 / 历史

- KJ-AI-R29-002（B 帧 H.264 offers=0）：**INVESTIGATING**；本轮无新假设、未实验。
- KJ-AI-R31-001（Extractor keyframe gate）：**REVERTED / 未发布** → 归入 KJ-AI-R29-002。
- KJ-AI-R29-001（补检同轨迹未收成一条事件）：LAB_VERIFIED + 已发布；本轮未重跑（NOT_RUN）。
- KJ-AI-R27-002（run.ais 重建映射）：CODE_FIXED；回归 NOT_RUN。

---

## 附录 C：三环境清理（合并自 ROUND-33-REPORT.md 附录 C）

时间：2026-12-16（Asia/Shanghai）　版本：`v0.36.42`（`1a7a8a4`）　证据：`event-playback-round-33.json（cleanup_manifest 节）`

原则：同轮同范围同口径；只删本轮回滚/实验/发布中已确认不再需要的项目自有资源；保留当前与上一回滚版本、正式 Release 五资产、全部 DB 备份与唯一证据；不全局 prune、不按通配符删生产资源、不碰其他项目容器。

---

## 一、本地（工作区 + 本地 Docker）

| 项 | 清理前 | 清理后 |
|---|---|---|
| `runs/` | 约 1,484.5 MB（`runs/r33` 1,478.2 MB + `runs/r32` 6.3 MB） | **8,821,328 B**（约 8.4 MB；保留 `runs/r33` 脚本、日志、流程/证据 JSON） |
| `runs/r33/lab` | 873,296,977 B（合成流 + LAB NVR 数据卷） | 已删 |
| `runs/r33/release`、`release42`、`rollback39` | 237,897,669 + 237,897,157 + 237,859,781 B（发布资产/回滚副本） | 已删（成品在 GitHub Release 与 `playback-performance-round-33.json`（rollback39_evidence 节）） |
| `runs/r33/privacy` | 7,753,738 B（隐私包构建中间目录） | 已删（成品 `PRIVACY-CORRECTIONS-ROUND-33.zip`） |
| `runs/r32`、`runs/r32_probe.py`、`runs/r32_shots.py` | Round 32 运行目录与脚本 | 已删（Round 32 报告在 git 历史） |
| `docs/audits/round-32/` | 7,684,586 B（12 文件，含 3 个 ZIP） | 已删（上一轮本地整体清除；报告在 git 历史，截图/源码包已按所有者要求清除，纠正版在 `PRIVACY-CORRECTIONS-ROUND-33.zip`） |
| 本地 Docker 镜像 | kanjia:v0.36.42/.41/.39/.32/.30/.28（6 × 810MB）+ golang:1.26-bookworm | 删除 6 个 kanjia 镜像；保留 `golang:1.26-bookworm`（构建工具镜像） |
| 本地 Docker 容器/网络 | kj-nvr、kj-pub1、kj-pub2、kj-rtsp、网络 kj-lab | 全部删除（medialab.py down + 手动删 kj-rtsp/kj-lab）；其他项目容器（fundana-*、exited 容器等）未触碰 |
| 审计目录 | `docs/audits/round-32/`、`round-33/` | 只保留 `docs/audits/round-33/` + `README.md` + `MEDIA-PIPELINE-BASELINE.md` |

## 二、生产（NAS，容器 `kanjia`）

| 项 | 清理前 | 清理后 |
|---|---|---|
| kanjia 镜像 | v0.36.42（`52f9b50f695a`）、v0.36.41（`b09f9ea4e892`）、v0.36.40（`089bc31185f2`）、v0.36.39（`ab1965cebaa7`），各 572MB | 删除 **v0.36.40、v0.36.39**；保留 **v0.36.42（当前）+ v0.36.41（回滚）** |
| 悬空镜像 | 0 | 0 |
| `/tmp` 发布 tar | `kanjia-image-v0.36.41.tar`（216,770,048 B）、`kanjia-image-v0.36.42.tar`（216,769,536 B） | 已删 |
| DB 备份 | 12 份（kanjia-20261213-003442.db … kanjia-20261216-212031.db）+ env 备份 + index.json | **全部保留 12 份**（自动部署前 `VACUUM INTO` 备份，约 160MB；161302/104104 被 R31/R33 隔离恢复证据引用，不做轮换删除） |
| 磁盘 /DATA | 932G 总 / 118G 用 / 811G 余 / 13% | 932G / 118G / 811G / 13% |
| docker system df | 14 images 15.06GB（reclaimable 5.202GB），build cache 10.19GB | 12 images 14.07GB（reclaimable 4.208GB），build cache 10.19GB（来源未逐项确认，保留未动） |
| 最终复验 | — | 容器 `kanjia kanjia:v0.36.42 Up (healthy)`，restarts=0，镜像 `sha256:52f9b50f…a059904`，`kanjia v0.36.42 (1a7a8a4) linux/amd64 go1.26.12`，`/api/health` ok（uptime 1468s），3 路录像在写、5 相机、12 备份 |

## 三、云端（GitHub Actions artifacts / Release）

| 项 | 清理前 | 清理后 |
|---|---|---|
| Actions artifacts | 18 个，1,993,691,747 B | **8 个，886,751,189 B**（受保护 run：49805194114、49805185360、49791043312、49791035629） |
| 删除 | 10 个 artifact，1,106,940,558 B（0 失败） | 属于 49709136120、49703413226、49703419337、49494253041、49494268065；对应 Release 资产仍在 GitHub Release，可重新下载 |
| Release | v0.36.42、v0.36.41 等 5 资产正式发布 | 全部保留 |

## 四、未做 / 保留

- 未删真实录像、数据库、人物库、事件、标注、告警、配置、卷或手动/灾难恢复备份。
- 未删 `golang:1.26-bookworm` 本地镜像、生产 build cache 10.19GB（来源未逐项确认）。
- 未对 12 份 DB 备份做轮换：没有可证明「冗余且可重复」的更强证据，本轮全部保留。
- 未触碰其他项目容器/网络/卷。
- `docs/audits/round-32/` 删除后，历史报告在 git 历史（提交 `d7c41ad`）；截图包与源码包（R32 原版）本地不可恢复，纠正内容在 `PRIVACY-CORRECTIONS-ROUND-33.zip`。
