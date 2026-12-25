# Round 68 报告 — 回放错误状态收口、事件详情 404 有界重试、HEVC 能力提示

- 轮次：Round 68（2026-12-25，Asia/Shanghai）
- 产品版本：**v0.36.93**（产品 commit `e499b0ac1506f9ab114b052b7eb8653d64adb945`，tag `v0.36.93`）；本轮先发 v0.36.92（`61bfa0d`）并部署，随后以 v0.36.93 修 live tail 时段显示（HH:MM→HH:MM:SS）
- 基线：v0.36.91（`213f244`），生产当时运行 v0.36.91
- 结论：**完成**。三个产品可见结果已上线生产（live tail 状态与操作、HEVC 编码不支持提示与转码按钮、事件详情 404 一次有界重试 + 诊断）；生产 BEFORE/AFTER 截图与 flow JSON 齐备；CI/Release/Integration 全绿；本机与生产清理有前后统计；未删生产数据/备份/回滚镜像。

## 一、生产可见变化（用户成果）

| # | 用户问题 | 旧行为与版本 | 新行为与页面入口 | 版本与部署 | 实际操作验证与截图 | 仍有限制 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 回放游标停在当天最后已索引段之后时，被说成「该镜头当天没有录像」，也没有回到录像/刷新入口 | v0.36.91：pane 状态 `no_recording`，文案「该镜头当天没有录像」，无按钮（BEFORE `playback-tail-desktop`） | 回放页 `#/playback`：状态「已到录像末尾」，副文案「当天录像已到已索引的最后一段（09:30:51–09:31:07），正在等待新录像」，按钮「回到最后一段」「刷新新段」；顶部汇总「已到录像末尾 N 路」；每 10s 自动重读段列表 | v0.36.92（3666395）→ v0.36.93（e499b0a）已部署生产 | 生产 AFTER `playback-tail-desktop/light/tablet/m390/m320` 五视口 + flow `after.flow.live_tail`（state=after_last）；生产 `playback_ui_accept` 41/41（点 .sw-tail 落回最后一段） | 只在当天有已索引段且游标 ≥ 最后段结尾时出现；未来日期仍不进日期选择器 |
| 2 | 浏览器没有 HEVC 解码器时 HEVC 镜头显示「读取失败」，与真实读取错误混在一起；直接打开回放页默认画质变成原画 | v0.36.91：pane `error`「读取失败」（LAB chromium）；`S.cfg=null` 时 `playHeight=0`（原画） | 回放页：建源前能力探测，不支持 HEVC 时 pane 状态「编码不支持」+「当前浏览器不支持 HEVC 编码，请换用支持 HEVC 的浏览器，或在画质中选择 720p 转码」+ 按钮「改用 720p 转码播放」；其他 pane 不受影响；H.264 正常；真实加载/转码失败仍为「读取失败/转码超时」 | v0.36.92（3666395）已部署生产 | 生产 Chrome 支持 HEVC：AFTER `playback-hevc-desktop` 走 720p 转码 ready（src 含 `codec=h264&h=720`）；LAB Playwright chromium：`unsupported` → 点 `.sw-hevc` → ready（`lab-ui-accept2.json`）；多镜头 4/6 路 55/55 | **NOT_PROD_VERIFIED**：生产 Chrome 支持 HEVC，「编码不支持」状态只在 LAB 触发 |
| 3 | 事件详情偶发 404 时只显示服务端「not found」，无重试、无诊断 | v0.36.91：`GET /api/events/{id}` 404 → 弹窗直接显示 not found；服务端无 request id、无 404 诊断（BEFORE `event-detail-desktop`） | 事件详情：首次 404 等 600ms 自动重试一次，仍失败显示「事件暂时不可用，请稍后重试」+「重试」按钮 +「已自动重试 1 次 · 请求 <rid>」；所有响应带 `X-Request-Id`，404 打 WARN `event detail not found`（rid、event_id、max_id、events、visible_read/visible_write） | v0.36.92（5b8ae04 + 16c4bc9）已部署生产 | 生产 `event_detail_retry_accept` 9/9（路由拦截模拟 404：一次 404→200，retryCount 1，requests 2；持续 404→文案+按钮+rid，手动重试 requests 4）；生产 after-probe：`/api/events/999999999` → 404 带 rid `1b3a01f6ebc881ae` + 诊断日志 | 404 根因仍未定位（OBSERVING）；生产真实 404 本轮未复现，重试用例用路由拦截模拟 |

补充（同轮修复，用户可感知）：v0.36.93 把 live tail 时段从「09:18–09:18」改为「09:30:51–09:31:07」（KJ-R68-005）。

## 二、实现要点（文件:行）

- **live tail 状态**：`internal/web/dist/assets/js/coordinator.js` PANE 新增 `AFTER_LAST`（`plan()` 在无段时区分 GAP / AFTER_LAST / NO_RECORDING：`hasAny && !between && ms >= last.end_ms`）；`internal/web/dist/assets/js/views/playback.js` STATE_TEXT 增「已到录像末尾」「编码不支持」；`applyAction` kind none 的 AFTER_LAST 分支；`refreshTailSegments()`；`tick` 每 10s 检查；`useTranscodeForHEVC()`；`playHeight` 初始化修 `Number(null)=0`；`internal/web/dist/assets/js/workspace.js` `locateCounts` 增 `tail`/`unsupported`、`driftInfo` 增两状态。
- **HEVC 能力门**：`playback.js` `applyAction` 内 `transcoded && !playHeight && !supportsHEVC(p.video)` → `PANE.UNSUPPORTED`（文案 + 「改用 720p 转码播放」按钮，设 playHeight=720 + localStorage + wsQual + jumpTo）。
- **事件详情 404 诊断**：`internal/httpapi/request_id.go`（新）`withRequestID` 中间件（保留合法传入 `X-Request-Id`，否则生成 16 位 hex；写响应头 + ctx）；`internal/httpapi/router.go` chain 加在 recoverer 之后、logger 之前；`internal/httpapi/middleware.go` logger 加 `rid`；`internal/store/events_diag.go`（新）`DiagnoseEventLookup`（读/写连接分别查 MAX(id)/COUNT(*)/可见性）；`internal/httpapi/handlers_event_get.go` 404 → `logEventDetailMiss` WARN。
- **事件详情 404 重试**：`internal/web/dist/assets/js/api.js` `ApiError.requestId`；`internal/web/dist/assets/js/views/events.js` `fetchDetailWithRetry()`（仅 404 重试一次、600ms 退避、closed 中止）、`noteDetailDiag`（`window.__evDetailDiag`）、「事件暂时不可用，请稍后重试」+「重试」按钮 +「已自动重试 N 次 · 请求 <rid>」。
- **测试/验收**：`internal/httpapi/request_id_test.go`（新）；`scripts/testing/coordinator_test.mjs`、`workspace_test.mjs`（37 pass）；`scripts/testing/playback_ui_accept.py` 第 13 节 live tail、第 14 节 HEVC；`scripts/testing/playback_multi_accept.py` HEVC 容忍（`undecodable_hevc`）；`scripts/testing/event_detail_retry_accept.py`（新，Playwright 路由拦截 404）；`.github/workflows/integration.yml` wall job 增 event detail retry acceptance 步骤（accbff8）。

## 三、真实 GitHub 审阅（2026-12-25，开工时）

- 仓库 `slowalker-uhi/kanjia`（public，default `main`）；开工时 `HEAD = origin/main = 55b7fbc`（R67 收尾 docs commit），工作树干净。
- 上一 tag `v0.36.91`（`213f244`，2026-12-24T14:19:57Z）；开工时生产 `/api/version` = `v0.36.91 / 213f244`，镜像 `sha256:f9ac31db…`，一致。
- 历史 run：CI 51626098055（55b7fbc）success；CI 51624349379（7edfec5）success；integration 51618493331（bcf6c96）success；release 51602852485（v0.36.91）success；CI 51611714405（6526b49）success；CI 51618469203（bcf6c96）success；integration 51611752336 failure（continuity coverage 缺失，R67 已修 bcf6c96）；51609582250 cancelled；51603612885 failure。
- 详见 `GITHUB-REVIEW-ROUND-68.md`（含本轮提交、compare、Release 资产、CI/integration、README/CHANGELOG 核对）。

## 四、Actions / CI / Release / Integration

| 项 | run | SHA | 结论 |
| --- | --- | --- | --- |
| CI（v0.36.92） | 51701037429 | 61bfa0d | success |
| Release v0.36.92 | 51701041838 | 61bfa0d | success（7 资产） |
| CI（v0.36.93） | 51702234471 | e499b0a | success |
| Release v0.36.93 | 51702239688 | e499b0a | success（7 资产） |
| CI（integration 步骤） | 51702824396 | accbff8 | success |
| CI（live tail 脚本修） | 51703694512 | aafc22b | success |
| CI（retry 计数修） | 51704161584 | 09dd8a3 | success |
| CI（retry 计数再修） | 51706914672 | 0f6291d | success |
| Integration | 51704465864 | 09dd8a3 | failure（wall：列表轮询被计入详情请求数） |
| Integration | 51706914651 | 0f6291d | success（wall=success，continuity=success） |

- 重型验证在 GitHub-hosted runner 完成：`go test ./...`、`-race`、Rust tests、JS syntax/encoding、Docker build、integration wall/continuity、Playwright LAB 验收；失败会让 job 失败。本地只做轻量静态检查、差异审阅、打包与生产只读截图。
- 本轮 `integration.yml` wall job 新增 event detail retry acceptance（Playwright 路由拦截 404）；continuity 沿用 R67 的 `coverage_prepare.py` 流程。
- LAB 证据（GitHub continuity job）：integration 51706914651（0f6291d）success：wall=success（playback_ui=True/42 checks、playback_fail=True/37 checks、playback_multi=True/55 checks、event_retry=True/9 checks），continuity=success（continuity=True/27 checks、events_lab=True（20 分钟、observed_events=27、expected_passes_effective=26、same_frame_confirmed=5）、event_jump=True/15 checks）

## 五、部署与回滚

- v0.36.92：guard pre 0 failures（备份 `bk-20261225-092609-v0.36.91` 17,854,464 B，age_ms=8739，窗口 1,800,000，restore_ready）；镜像 `sha256:28753041da4e01f94e88a195f55585199d1503ad2d58f4384927794e22faa24c`，started 2026-12-25T01:27:26Z；guard post 0 failures（restarts 0、segments 6614、clip 25726/25726、无新 ERROR）。
- v0.36.93：guard pre 0 failures（备份 `bk-20261225-093609-v0.36.92` 17,899,520 B，age_ms=1609）；镜像 `sha256:5f382f8b8396924e397ac9a3a8a55be5109cdebfda3faf24ea2155fe3a2df652`，started 2026-12-25T01:37:12Z；guard post 0 failures（restarts 0、segments 6620、binary 匹配 manifest `1e4ee025…`、无新 ERROR）。
- 回滚：`docker tag kanjia:v0.36.92` 镜像 `28753041da4e`（当前保留）→ 用同一 compose 文件切回 v0.36.92；部署前 SQLite 备份见上（`VACUUM INTO`）。
- 20 分钟观测（`runs/r68/observe-20min.json`，2026-12-25T01:57:48Z）：healthy、restarts 0；ERROR 1（`GET /api/persons` 500，`rid=6ed73d5bf11f8609`，KJ-R65-011 既有）；WARN 118（其中 21 条 `alerts: segment end went backwards`，KJ-R68-009）；panic 0；/vol5 9%。

## 六、生产截图对应

| 页面 / 状态 | BEFORE（v0.36.91 `213f244`） | AFTER（v0.36.93 `e499b0a`） | 视口 |
| --- | --- | --- | --- |
| 回放 live tail | `production/before/desktop/playback-tail-desktop.png`（no_recording「该镜头当天没有录像」） | `production/after/desktop/playback-tail-desktop.png`（after_last「已到录像末尾」+ 时段 + 两按钮） | 1440×900 dark |
| 回放 live tail（浅色） | `production/before/desktop-light/playback-tail-light-desktop.png` | `production/after/desktop-light/playback-tail-light-desktop.png` | 1440×900 light |
| 回放 live tail（平板/手机） | `production/before/tablet/…`、`mobile/…` | `production/after/tablet/…`、`mobile/…` | 1024×768、390×844、320×568 |
| HEVC 镜头回放 | `production/before/desktop/playback-hevc-desktop.png`（原画直放） | `production/after/desktop/playback-hevc-desktop.png`（720p 转码） | 1440×900 |
| 事件详情 | `production/before/desktop/event-detail-desktop.png`、`mobile/event-detail-m390.png` | `production/after/desktop/event-detail-desktop.png`、`mobile/event-detail-m390.png` | 1440×900、390×844 |
| 回放单/多镜头、事件列表 | 同路由 BEFORE | 同路由 AFTER | 1440×900 |
| 事件详情 404 重试（LAB 模拟） | — | `laboratory/event-retry/detail-retry-recovered.png`、`detail-unavailable.png`、`detail-normal.png` | 1440×900 |

- 全部生产截图 `overflow_px=0`（11 BEFORE + 11 AFTER）；索引含版本/commit/路由/视口/主题/时间/脱敏标记。
- 交付包：`runs/r68/deliverables/KANJIA-UI-ROUND-68-v0.36.93.zip`（5,172,477 B，42 entries，29 PNG）；`runs/r68/deliverables/CODE-REVIEW-PACK-ROUND-68.zip`（3,017,517 B，1117 entries）。按任务书 §10，两个 ZIP 作为外部交付包，不复制进审计目录。

## 七、验收汇总

| 验收 | 结果 | 证据 |
| --- | --- | --- |
| 本地全量 Go 测试 | 36 ok / 0 FAIL | `runs/r68/gate-full.log` |
| httpapi 目标测试（request id + 404 诊断） | ok 0.814s | `runs/r68/test_rid.log` |
| 前端语法/编码/单测 | check_js_syntax 27/0；check_encoding 1028/0；node --test 37 pass | — |
| LAB playback UI | 43/43 | `runs/r68/lab-ui-accept2.json` |
| LAB event detail retry | 9/9 | `runs/r68/lab-event-retry.json` |
| 生产 playback UI | 41/41（首跑 1 FAIL 为脚本竞态，修后复跑） | `runs/r68/prod-ui-accept.json` |
| 生产 event detail retry | 9/9（首跑 1 FAIL 为脚本计数，修后复跑） | `runs/r68/prod-event-retry.json` |
| 生产 after-probe | 版本/镜像/请求 id/诊断日志/days | `runs/r68/after-probe.json` |
| 部署门禁 | 两次 pre/post 0 failures | `runs/r68/guard-pre*.log`、`guard-post*.log` |

## 八、巡检发现与遗留

- 新登记：KJ-R68-001（事件详情 404 诊断+重试，FIXED_PARTIAL/OBSERVING）、KJ-R68-002（live tail，FIXED）、KJ-R68-003（HEVC 能力门 + playHeight 默认，FIXED）、KJ-R68-004（/api/persons 500，沿用 KJ-R65-011）、KJ-R68-005（HH:MM→HH:MM:SS，FIXED）、KJ-R68-006/007（验收脚本竞态/计数缺陷，FIXED）、KJ-R68-008（404 本轮未复现，OBSERVING）、KJ-R68-009（告警评估 20 分钟 21 次读到过期段结尾，P3 OBSERVING，可能关联 404 根因）。
- 未修：KJ-R65-011、KJ-R65-012、KJ-R67-007 根因；生产 `record_mode=ai_targets`（KJ-R65-009，待所有者确认）。
- NOT_PROD_VERIFIED：HEVC「编码不支持」状态（生产 Chrome 支持 HEVC）；生产真实 404 重试（用路由拦截模拟）。
- NOT_RUN：屏幕阅读器/触摸手势、iOS/Safari。

## 九、清理（本机与生产）

| 项 | 清理前 | 清理后 |
| --- | --- | --- |
| 本机 docker images | 41 个（27.81 GB） | 40 个（27.78 GB）；移除 `kanjia:lab`（c8935ae7839c，804 MB） |
| 本机容器 | 13 个（7 active） | 9 个（3 active）；移除 kj-nvr/kj-pub1/kj-pub2/kj-rtsp |
| 本机 C: 可用 | 553,011,712,000 B | 553,292,976,128 B |
| 本机临时文件 | release92/93 tar（2×206 MB）、shots-after-92、__pycache__ | 已删 |
| 生产镜像 | 18 个（17.09 GB，可回收 7.235 GB）；kanjia 8 个（v0.36.86..v0.36.93） | 12 个（14.13 GB，可回收 4.279 GB）；kanjia 2 个：v0.36.93（运行）+ v0.36.92（回滚） |
| 生产 /tmp tar | v0.36.88..v0.36.93 共 6 个 | 已删 |
| 生产 /vol5 已用 | 86,257,303,552 B | 86,259,564,544 B（9%） |

- 删除目标：本机 `kanjia:lab`、4 个 LAB 容器、2 个发布 tar、旧截图目录；生产 `kanjia:v0.36.86`..`v0.36.91` 6 个镜像、`/tmp/kanjia-image-v0.36.88..93.tar` 6 个。
- 保留目标：生产 `kanjia:v0.36.93`（当前）与 `kanjia:v0.36.92`（唯一回滚）；57 个 legacy 备份 + 自动备份集、录像/事件/人物/人脸/配置/卷；他人容器（frigate/go2rtc/chromium 已退出）与无关镜像（kanjia:r53root/r53test、fundana）；本机 `runs/r68` 证据与两个交付 ZIP。
- 未使用 `docker system prune -a` / `volume prune`。清理失败：无（生产命令均 rc 0；本机清理用 bash 执行，`cleanup.json` 中 python 子进程步骤的 rc=1 是 Windows 下 `cmd` 包装未找到命令的记账噪声，之后 after 状态已核对）。

## 十、交付物

- `docs/audits/round-68/GITHUB-REVIEW-ROUND-68.md`
- `docs/audits/round-68/ROUND-68-REPORT.md`（本文件，末尾唯一 NEW SESSION HANDOFF）
- `docs/audits/round-68/ui-playback-live-tail-event-retry-hevc-round-68.json`
- `docs/audits/round-68/AUDIT-ROUND-68.md`
- `docs/audits/round-68/UI-UX-ROUND-68.md`
- `runs/r68/deliverables/KANJIA-UI-ROUND-68-v0.36.93.zip`
- `runs/r68/deliverables/CODE-REVIEW-PACK-ROUND-68.zip`

文档提交：`d7878907083907d66ebc42e96ab43887894fdc30`；docs CI：`51711010782`。

## NEW SESSION HANDOFF

### 1. 仓库与提交

- 仓库 `https://github.com/slowalker-uhi/kanjia`，分支 `main`。
- 最新产品 tag `v0.36.93` → commit `e499b0ac1506f9ab114b052b7eb8653d64adb945`；上一 tag `v0.36.92` → `61bfa0d`；文档提交 `d7878907083907d66ebc42e96ab43887894fdc30`（CI `51711010782`）。
- 本轮提交（旧→新）：5b8ae04（request id + 404 诊断）、3666395（live tail + HEVC 能力门）、16c4bc9（事件详情 404 一次有界重试）、589e1b7（验收脚本）、61bfa0d（docs v0.36.92，tag）、e499b0a（live tail 时段带秒，tag v0.36.93）、accbff8（integration 增 event retry 步骤）、aafc22b（live tail 脚本重读段）、09dd8a3（retry 计数只算目标事件）、0f6291d（列表待轮询轮询不再计入详情请求数）。
- 开工基线：`55b7fbc`（R67 收尾 docs commit）。

### 2. 生产

- 主机 192.168.50.20（SSH 凭据在 `~/.kanjia/prod.env`：KANJIA_HOST/KANJIA_USER/KANJIA_SSH_PASS，不入库）；容器 `kanjia`，镜像 `kanjia:v0.36.93` `sha256:5f382f8b8396924e397ac9a3a8a55be5109cdebfda3faf24ea2155fe3a2df652`，started 2026-12-25T01:37:12Z，restarts 0，healthy；`/api/version` = v0.36.93 / e499b0a。
- 回滚：`kanjia:v0.36.92`（`sha256:28753041da4e01f94e88a195f55585199d1503ad2d58f4384927794e22faa24c`）在本地保留；部署前 SQLite 备份 `bk-20261225-093609-v0.36.92`（17,899,520 B，restore_ready）。
- 核对：`docker inspect kanjia`、`GET /api/version`、响应头 `X-Request-Id`、日志 `event detail not found`。
- 生产配置：`playback_height=720`、`live_height=720`、`live_codec=h264`；`record_mode=ai_targets`（KJ-R65-009）。

### 3. CI / Release / Integration

- Release v0.36.93：run 51702239688 success，publishedAt 2026-12-25T01:34:28Z，7 资产（tar `sha256:f5109ca64981ab85a05410fa0fae8597ff6a260ec161dd62a1e963e9ee34e912` 215,078,400 B；kanjiad `sha256:98447e6d0f983ac3fd48ca16f3e6c9d171c130b084a21a306fa53a55666f8670` 22,549,968 B；helper `sha256:da464fcb…e088f`；manifest identity `in_image_binary 1e4ee0255cc6dc0ba5720e009678f94e8ad137c0afddcd9d818bf8475ddae02b`）。
- Release v0.36.92：run 51701041838 success。
- CI：51701037429 / 51702234471 / 51702824396 / 51703694512 / 51704161584 / 51706914672 全部 success。
- Integration 51704465864（09dd8a3）：wall failure（`event detail retry acceptance` 计到 5 次详情请求，期望 4：事件列表 `pollTick` 每 2.5s 读待轮询事件详情，被同一计数）；修 0f6291d 后重跑。
- Integration 51706914651（0f6291d）：success（wall=success，continuity=success）。

### 4. 本轮变更路径与兼容约束

- 前端：`internal/web/dist/assets/js/{api.js,coordinator.js,workspace.js,views/playback.js,views/events.js}`；后端：`internal/httpapi/{request_id.go,request_id_test.go,handlers_event_get.go,middleware.go,router.go}`、`internal/store/events_diag.go`；测试：`scripts/testing/{playback_ui_accept.py,playback_multi_accept.py,event_detail_retry_accept.py,coordinator_test.mjs,workspace_test.mjs}`；workflow：`.github/workflows/integration.yml`。
- 无数据库 schema 变更；无新常驻服务；无 Rust 改动；`X-Request-Id` 为新增响应头（不影响旧客户端）；`after_last`/`unsupported` 为新增 pane 状态词（前端内部状态）。
- 兼容约束沿用 AGENTS.md：Go+SQLite+FFmpeg+ONNX 主栈、无打包器前端、Rust 可选、只加列/表、不删真实数据。

### 5. 未决问题与证据等级

- KJ-R67-007 / KJ-R68-008（事件详情偶发 404，OBSERVING）：根因未定位；本轮加 `X-Request-Id` + 404 诊断日志（`visible_read/visible_write`）+ 前端一次重试。**KJ-R68-009**（20 分钟 21 次 `alerts: segment end went backwards`，读到的段结尾旧 15–43 分钟）提示连接池旧快照机制，可能是 404 根因线索（未证）。
- KJ-R65-011（客户端取消 → `/api/persons` 500，OPEN，观测窗口 1 条 ERROR 即此条）。
- KJ-R65-012（事件刚创建 raw none → 段闭合后 partial，OPEN）。
- KJ-R65-009（`record_mode=ai_targets` 下 30–100s 空隙，OBSERVED，待所有者确认）。
- NOT_PROD_VERIFIED：HEVC「编码不支持」状态；生产真实 404 重试。NOT_RUN：屏幕阅读器/触摸、iOS/Safari。

### 6. 本机环境与资源

- Windows，工作目录 `C:\Users\nick\Documents\micamera`，仓库 `kanjia`；`py -3`（3.12）、Node 24、Docker Desktop；无本地 Go/Rust → Go 门禁用 `docker run --rm -v 'C:/Users/nick/Documents/micamera/kanjia:/src' -v 'C:/Users/nick/Documents/micamera/.gocache-r42:/gomodcache' -w /src -e GOCACHE=/gomodcache/build -e GOMODCACHE=/gomodcache/mod golang:1.26-bookworm sh -c '…'`。
- 浏览器截图用 `C:/Program Files/Google/Chrome/Application/chrome.exe`（Playwright `executable_path`）；生产 UI 验收脚本口令走 `KANJIA_ADMIN_PASS` env（`runs/r68/run_prod_ui.py`、`run_prod_retry.py` 从 `kanjia-access.txt` 读取，不入 argv）。
- 资源预算：CPU ≤4 核、内存 ≤6 GiB、容器 ≤6、测试录像 ≤5 GB；云 CI 优先。
- 工具坑：`_ssh.exec_sudo(client, password, cmd, *, sudo=True, timeout=300)` 的 timeout 是关键字参数；`run_code` 单次 ~120s；`gh run list` 新 run 需 ~30s 才出现；Windows bash 下 python subprocess 调 docker 可能 rc=1，用 bash 直接跑。

### 7. 下一步入口（新会话固定动作）

1. 读 `AGENTS.md`、`docs/production-runbook.md`、`docs/audits/README.md`、本报告 → `git status`/`git log`/远端/tag/release。
2. 核对用户最新要求与任务书；DNS 预检；生产只读基线（`/api/version`、`docker inspect`、日志 ERROR 聚合）。
3. 读实际源码与有界验证 → 云 CI/发布 → 部署 → 生产截图 → 新一轮交接。
4. 下一轮建议：定位 KJ-R67-007（用 `X-Request-Id` 对齐日志 + 查 `visible_read/visible_write`；查 SQLite 连接池旧快照/read transaction 生命周期，KJ-R68-009 是线索）；修 KJ-R65-011；在生产非 Chrome 浏览器验证 HEVC 不支持状态。
