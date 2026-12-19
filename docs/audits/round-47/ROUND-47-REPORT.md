# Round 47 交付报告：概览页 → 可信的相机与录像健康首页（v0.36.59）

- 正式版本：**v0.36.59**（commit `8101aaa`，`feat(overview): trustworthy camera health home with five-state band, one-state lens rows and deduplicated alerts`）
- CI：run `50486899118` success；Release：run `50486898991` success，发布 2026-12-19T12:25:55Z，5 个资产
- 生产镜像：`sha256:c7e89342b377aaae30f9e349d2b7da427ca701a314dfe474c6f8a04f25a94981`（`kanjia:v0.36.59`），容器启动 2026-12-19T12:30:12Z，`restarts=0`
- 回滚版本：v0.36.58（`13f57b5`，镜像 `sha256:8907ca19…`）；部署前备份 `kanjia-20261219-202853.db`（digest `c8ff8e7cac953df6`）
- 基线：v0.36.58（`13f57b5`）→ 交付 v0.36.59（`8101aaa`），11 个文件 +891/−138

## 一、用户成果表

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 概览页用「媒体在线 2/6」这种会话数冒充「路镜头」，离线/卡住/等待目标混在一起，横幅与告警各说各话 | v0.36.58：`/api/system/info` 的 live 会话计数（`running && !stalled`）标为「路镜头」；无逐镜头最后画面时间；横幅由独立数据拼出 | `#/overview` 顶部五态汇总条（有画面 / 画面停滞 / 离线 / 状态未知 / 录像策略等待目标），全部来自**同一份** `/api/cameras/health` 快照；点击只筛选下方镜头表，不改路由；每行一个主状态 + 一个主操作（查看实时画面 / 查看相机 / 查看相机诊断 / 查看诊断 / 查看录像策略）；横幅合并为一份告警摘要，同一对象同一原因只出现一次 | v0.36.59，已部署生产，容器健康 `restarts=0` | 生产 AFTER 14 张截图（暗/亮 × 1440/1024/390/320）+ 3 条流程：汇总条 有画面 2 / 画面停滞 1 / 离线 0 / 状态未知 0 / 录像策略等待目标 3，与同刻 `/api/cameras/health` 一致；点击筛选只留下对应状态行且 hash 不变；横幅仅 1 条（自然画面停滞的自动摄像头），3 个等待目标的 AI 镜头与 2 个有画面镜头都不出现在横幅里 | 生产窗口内没有自然「离线」「状态未知」样本（这两态仅 LAB 验证）；等待目标镜头没有真实目标触发（策略语义）；Safari/Firefox 未测 |
| 三个 AI 目标录像镜头明明在正常预缓冲，旧页面却和「没在录」混着显示；健康镜头也可能被「没有有效画面」横幅点名 | v0.36.58：镜头表「录像」列只显示 lensState 文本；横幅用 `live.length - mediaOnline` 一条笼统提示 | 五态中「录像策略等待目标」单列（不当作故障）；健康/空闲镜头不出现在横幅；真实停滞横幅带镜头名、时长、最后画面时间与入口（「查看」→ 相机诊断） | v0.36.59，已部署生产 | 生产实测：3 个 AI 镜头显示「等待目标（策略）」且不进横幅；`alerts?open=1` 为 0；AFTER 流程 `healthy_named: []` | — |
| 逐镜头最后画面时间与最近在线时间没有只读接口字段，概览无法回答「这一路最近一次画面是什么时候」 | v0.36.58：`/api/cameras/health` 的镜头级只有录像/检测字段，没有 `last_frame_ms`；相机级没有 `last_online_ms` | 只读增量字段：镜头 `last_frame_ms`（来自 hub 逐镜头视频帧时间）、相机 `last_online_ms`（来自 runtime 状态变化记录）；不改数据库、不改策略、不改配置，旧客户端兼容 | v0.36.59，已部署生产 | 生产 `/api/cameras/health` 返回 6 个镜头 `last_frame_ms`；Go 单测（runtime + httpapi）与生产 AFTER 流程断言 | — |
| 概览只在进入时加载一次，画面停滞/恢复后页面不更新 | v0.36.58：`overview.js` 只 `render` 时取数，无轮询、无清理 | 10 秒轮询 `/api/cameras/health` + `/api/alerts?open=1`；签名不变不重绘；离开路由清理定时器、监听与图表观察器 | v0.36.59，已部署生产 | LAB harness 48/48（含轮询更新汇总、保留筛选、横幅不重复、采样时间前移、离开清理）；生产 AFTER 流程期间自然观察到一次画面停滞并恢复（见下） | — |

## 二、本轮改动（11 文件，+891/−138）

- `internal/runtime/media_health.go`：`LensHealth.LastFrameMS`（json `last_frame_ms`）来自 hub `Stats.LensLastFrameMS`；`MediaHealth.LastOnlineMS`（json `last_online_ms`）来自 `Runtime.camLastOnline`。
- `internal/runtime/runtime.go`：`camLastOnline map[string]int64`，`setCameraStatus` 在状态 4（在线）时在 `r.mu` 下记录时间。
- `internal/runtime/media_health_overview_test.go`（新）：hub 真实上游帧 → `MediaHealth` 在线、`LastOnlineMS`、镜头 `LastFrameMS` 断言；离线后 `LastOnlineMS` 保留。
- `internal/httpapi/media_health_test.go`：JSON 字段 `last_online_ms` / `last_frame_ms` 断言。
- `internal/web/dist/assets/js/lensstate.js`（+226）：`MEDIA_STALE_MS=15000`、`OVERVIEW_STATE`（picture/stalled/offline/unknown/idle）、`OVERVIEW_LABEL`（有画面/画面停滞/离线/状态未知/录像策略等待目标）、`overviewState`、`overviewCounts`、`overviewAction`、`overviewIssues`（健康条目与开放告警按对象+原因合并）、`clockText`、`elapsedText`。
- `internal/web/dist/assets/js/views/overview.js`（+345/−）：单一健康快照驱动五态汇总条（`#ovBand`，可点击筛选镜头表）、镜头行（主状态徽标 + 详情 + 主操作按钮）、`#ovAlerts` 告警摘要、10 秒轮询、委托点击、离开清理、图表 dispose。
- `internal/web/dist/assets/css/app.css`（+39）：`.ov-band`、`.ov-band-item`、`.ov-lens`、`.ov-lens-act`、`.ov-alerts` 及 ≤560px 规则（汇总条组件内横向滚动、镜头单列、按钮 36px）。
- `scripts/testing/lensstate_test.mjs`（+188）：新增 `overviewState` / `overviewCounts` / `overviewAction` / `overviewIssues` 测试，node tests 59 pass / 0 fail。
- `CHANGELOG.md`、`docs/release-notes-v0.36.59.md`、`docs/ui-feature-map.md`：版本记录、功能清单与截图路径。

## 三、验证

| 项 | 结果 | 证据 |
|---|---|---|
| Go gate（docker golang:1.26-bookworm，4 核 / 6 GiB / 512 pids） | gofmt clean、BUILD_OK、VET_OK、`go test -p 2 -count=1 ./...` RC=0、race RC=0（runtime 34.999s，httpapi 89.092s）、GATE_DONE | `runs/r47/gate.log` |
| Node 测试 | 59 pass / 0 fail | `runs/r47/node-tests.log` |
| 部署守卫测试 | 32 tests OK | `runs/r47/guard-tests.log` |
| 静态检查 | check_js_syntax 25/0；check_js_imports 24 files / 119 exports / 0；check_encoding 905/0；check_secrets --staged 8 items no findings | 各脚本输出 |
| UI harness（mock + 真实 Chrome headless，暗/亮 × 1440/1024/390/320） | 48/48，errors 0；五态映射、汇总条筛选、轮询更新不重复、横幅去重、健康静默、失败降级为状态未知、离开/返回、动作跳转、页面 overflow 0 | `runs/r47/ui-harness.json` |
| BEFORE 生产截图（v0.36.58） | 8 张（概览 暗/亮 × 1440/1024/390/320），overflow 全 0 | `runs/r47/shots-before-index.json`，已入 UI ZIP |
| AFTER 生产截图（v0.36.59） | 14 张（含 3 个视口的健康状态、筛选等待目标、暗/亮），overflow 全 0；3 条流程 ok=True | `runs/r47/shots-after-index.json`、`flow-after.json`，已入 UI ZIP |

## 四、生产验收（7 项）

1. **汇总条 == 同刻 `/api/cameras/health`**：AFTER 流程 `api_at_ms=1797683548496`，有画面 2 / 画面停滞 1 / 离线 0 / 状态未知 0 / 录像策略等待目标 3，6 个镜头 6 行，`sum=6`。
2. **5 相机 6 镜头状态唯一且可解释**：camera-1、camera-2 的 3 个 AI 目标镜头为「等待目标（策略）」（有预缓冲）；camera-3、camera-4 为「有画面」；camera-5（自动小米云台，仅预览）当时为「画面停滞」，详情给出无新画面时长、最后画面时间与「录像：未开启（只预览）」。
3. **健康/等待目标不误报**：`alerts?open=1` 为 0；横幅只有 1 条且只点名真实停滞的 camera-5；`healthy_named: []`。
4. **真实告警去重**：自然停滞出现时横幅仅 1 条「录像异常：camera-5/lens-1（画面停滞） — 已经 1 分钟没有新画面（最后画面 20:31:14） · 录像：未开启（只预览） · 查看」；LAB harness 另外验证同镜头 画面停滞 + 停录告警合并为 1 条、离线 + 多镜头合并且不重复。
5. **点击行为**：汇总条点击只筛选镜头表（`hash_same: true`），再点取消；主操作「查看实时画面」→ `#/live?lens=camera-3/lens-1`；「查看录像策略」→ `#/cameras` 并聚焦对应镜头卡。
6. **窄屏与主题**：BEFORE 8 张、AFTER 14 张，1440/1024/390/320 × 暗/亮，页面 `scrollWidth - clientWidth = 0`，无页面错误；汇总条在 390/320 为组件内横向滚动（band 104/174 px），镜头行为单列卡片布局，状态、最后画面与主操作在首屏内。
7. **前后对照**：BEFORE 为生产 v0.36.58（2026-12-19T12:20:24Z），AFTER 为生产 v0.36.59（2026-12-19T12:33:25Z），同一账号、同一 5 相机 6 镜头配置。

部署守卫：pre 0 failures（备份 `kanjia-20261219-202853.db`，digest `c8ff8e7cac953df6`，相机 5，索引 7099，磁盘可用 850 GB）；post 0 failures / 1 WARN（`event clip recoverable=208`，历史可恢复失败，硬失败 `hard=0`）；版本 `kanjia v0.36.59 (8101aaa)`；镜像内二进制 `c4db55d5…` 与发布资产一致；相机 5→5、人物 3→3、人脸 26→26、标签 3→3；3 个 AI 镜头 PASS_IDLE（预缓冲 14.2/11.8/10.9s）；pipeline 6 镜头 9344 帧无 stale；无新 ERROR。

**AFTER 期间的自然画面停滞（非注入）**：camera-5（自动小米云台，仅预览）在 12:32:28Z 的桌面截图时最后画面停在 12:31:14Z（74s），12:32:54Z 的 390 截图已恢复（有画面 3、画面停滞 0），12:33:11Z 的 320 截图再次停滞 17s；12:34:02Z 的健康报告所有相机在线、running、stalled=false、last_frame 全部新鲜，告警 0。概览用逐镜头 `last_frame_ms` 抓到了它，而相机级 `stalled` 当时仍为 false —— 原因是 hub 的相机级 `lastFrame` 被音频帧刷新（`dispatch` 对所有帧写入），而逐镜头 `g.lastMS` 只在视频帧更新；`pump` 的停滞看门狗同样用相机级 `lastFrame`，所以音频持续时视频停滞不会触发重连。本轮不改看门狗（风险与范围），登记为 **KJ-R47-001（OBSERVING，P3）**。

## 五、未验证 / NOT_RUN

- 生产自然「离线」「状态未知」样本：窗口内未出现 → 这两态仅 LAB 验证（`LAB_VERIFIED`），不写成生产已验证。
- 生产真实 AI 目标触发（等待目标镜头进入录制）：未在本轮窗口出现，属既有 KJ-R34-003 OBSERVING；本轮只验证策略等待态的显示与不误报。
- 生产故障注入（断网、杀 ffmpeg、磁盘满）：NOT_RUN。
- Safari / Firefox：NOT_RUN（验收使用真实 Chrome）。
- 概览以外的页面（事件页、实时墙、同步页、设置页、回放页）未改，仅回归确认。

## 六、清理附录

- 本地：移除 `docs/audits/round-46`（5 个跟踪文件 + 2 个被忽略 ZIP，已交付负责人）；移除 `runs/r46`；移除 `runs/r47` 重目录 `release59`、`review`、`shots-before`、`shots-after`、`__pycache__`；共清理 **243,750,587 B**，清理后 `runs/` 合计 1,105,877 B；保留 `docs/audits/round-47` 7 个交付物（清理时 4,682,581 B，含 2 个 ZIP 与证据 JSON）。
- 生产：删除旧镜像 `kanjia:v0.36.57`（`b31866dc…`）与 `/tmp/kanjia-image-v0.36.59.tar`（及 sha256/manifest）；保留运行中 `v0.36.59` 与回滚 `v0.36.58`；容器健康 `restarts=0`；磁盘可用 850 GB。
- 云端：删除 Round 46 的 6 个 CI 产物（runs `50461754002`、`50461758066`、`50466935672`），产物 18 个 / 1,990,447,347 B → 12 个 / 1,328,287,833 B；保留 R47 runs `50486899118`、`50486898991` 与受保护的旧 runs；Release 资产未动。
- 受保护项：生产当前镜像 v0.36.59 + 回滚 v0.36.58；数据库备份（仅按既定轮换）；官方 Release 资产；`docs/audits/round-47` 交付物；`runs/r47` 小脚本/日志/证据 JSON。

## 七、机器可读证据

`docs/audits/round-47/ui-overview-round-47.json`（schema `kanjia-ui-overview-round-47/1`）：发布与镜像元数据、部署前后健康快照摘要、生产流程步骤、自然停滞观察、验证结果、部署与回滚、截图索引、已知限制、清理与云端清理对账。截图包：`docs/audits/round-47/KANJIA-UI-ROUND-47-v0.36.59.zip`（33 条目，24 张 PNG）；源码复核包：`docs/audits/round-47/CODE-REVIEW-PACK-ROUND-47.zip`（46 条目，快照 2,222,925 B）。
