# Round 69 报告 — 回放尾部按日分状态、事件原始录像生命周期、请求取消与 404 诊断

- 轮次：Round 69（2026-12-25，Asia/Shanghai）
- 产品版本：**v0.36.94**（产品 commit `eb85c31d896723fdd850d2eba2eae8594c8395d8`，tag `v0.36.94`）
- 基线：v0.36.93（`e499b0a`），生产开工时运行 v0.36.93
- 结论：**完成**。4 个用户可见结果已上线生产（回放历史日/今日尾部状态与刷新、事件原始录像生命周期、请求取消 499 分类、404 诊断有界化）；生产 BEFORE 15 张 / AFTER 16 张 + flow JSON；CI / Release / Integration 全绿；本机与生产清理有前后统计；未删生产数据、备份与回滚镜像。

## 一、生产可见变化（用户成果）

| # | 用户问题 | 旧行为与版本 | 新行为与页面入口 | 版本与部署 | 实际操作验证与截图 | 仍有限制 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 回放停在历史日最后一段之后仍说「正在等待新录像」；首段之前只说「该日没有录像」；跨午夜段让历史尾部不可达 | v0.36.93：历史日尾部「当天录像已到已索引的最后一段，正在等待新录像」+ 刷新新段按钮（BEFORE `playback-hist-tail-desktop`） | 回放页 `#/playback` 历史日尾部：「已到该日最后一段录像（起–止）」+「回到最后一段」，隐藏「刷新新段」；有更晚录像日时出现「下一录像日」并跳到该日首段（同镜头、保留事件来源）；首段之前「该日录像从 HH:MM:SS 开始」+「跳到首段」 | v0.36.94（b7e99c7）已部署生产 | 生产 AFTER `playback-hist-tail-desktop/light/tablet/m390/m320`、`playback-hist-nextday-desktop`；flow `after.flow.hist_tail` / `hist_nextday`；生产 `playback_tail_accept` 14/14 | 仅在当天存在已索引段时进入尾部状态；更晚录像日只列有录像的日期 |
| 2 | 今日尾部刷新无反馈、无节制；隐藏标签页仍在轮询 | v0.36.93：按钮点击后无结果文案，10s 轮询无可见性判断 | 今日尾部：「今日录像已到已索引的最后一段 … · 等待新录像索引」+ 最近已索引 / 最近成功刷新 + 有证据才写缺口/镜头原因（无证据「暂未发现新录像」）；「刷新新段」同一时间只跑一个请求，按镜头显示 刷新中… / 已有新段 / 暂无新段 / 刷新失败（…），保留旧数据；自动轮询仅「今日 + 页面可见」每 10s，隐藏停止，回前台一次追赶 | v0.36.94（b7e99c7）已部署生产 | 生产 AFTER `playback-today-tail-desktop/light/tablet/m390/m320`；flow `after.flow.today_tail`（手动刷新后「暂无新段」+ 最近成功刷新时间）；生产 `playback_tail_accept` 14/14；生产实测（v0.36.94）：历史日 120s 内 0 次 `/api/recordings`、今日 30s 内 2 次、模拟隐藏 25s 内 0 次、回前台 2.5s 内 1 次追赶 | 隐藏态为 getter + visibilitychange 模拟（Playwright 不产生真实后台标签）；跨午夜段按日窗口裁切，不改变段本身 |
| 3 | 事件详情刚创建时原始录像显示「缺失」，段闭合后又变「部分保存」 | v0.36.93：raw 快照 none 即显示缺失（BEFORE `event-detail-desktop`） | 事件详情弹窗：原始录像分「写入中（已保存 X / 目标窗口 Y + 最近检查）」「状态未知（未验证）」「缺失」「部分保存」「已封存」；写入完成后同一弹窗就地更新覆盖率与播放按钮，不重置片段、封面、已处理状态与滚动；「刷新录像状态」常驻，失败保留上次可信结果并标「状态可能已过期」 | v0.36.94（aa0704e）已部署生产 | 生产 AFTER `event-detail-desktop`、`event-detail-m390`；`coverage-live` 四态截图（writing/unknown/stale/full）；生产 `event_coverage_live_accept` 21/21（PROD_SIMULATED 路由拦截） | 「写入中 → 终态」真实自然样本 NOT_RUN（生产用路由拦截模拟）；只对可信可播区间显示播放按钮 |
| 4 | 浏览器取消 `/api/persons` 时服务端 500 + ERROR；事件 404 诊断跨语句、无采样上限 | v0.36.93：取消 → 500（R68 观测 1 条 ERROR）；诊断读/写连接分别查 MAX(id)/COUNT/可见性 | `GET /api/persons` 取消 → 499 `canceled`、超时 → 504、busy/closing → 503、真 DB 错误仍 500；事件 404 诊断改为单次有界读事务（≤800ms），写连接只 `TryLock` 探测，去掉 COUNT，采样 30 次/60s（超限 `diag=rate_limited`） | v0.36.94（d604062、eb85c31）已部署生产 | 部署后 20 分钟观测 ERROR=0、panic=0；`handlers_persons_cancel_test.go`、`events_diag_test.go`；生产 404 诊断日志字段（`visible_read/visible_write/write_checked/read_tx/read_err/write_err`） | 生产偶发 404 根因仍未定位（KJ-R67-007 OBSERVING）；本轮未复现 |
| 5 | 无 HEVC 解码器浏览器整页被迫转码；每 pane 能力判定二态 | v0.36.93：页面级 720p 转码开关 | 能力探测三态（支持 / 不支持 / 未知），720p 转码只影响当前 pane，不影响其他镜头 | v0.36.94（b7e99c7）已部署生产 | LAB `playback_ui_accept` 43/43、`playback_multi_accept` 通过 | 生产 Chrome 支持 HEVC，`unsupported` 态 NOT_PROD_VERIFIED（仅 LAB） |

## 二、实现要点（文件:行）

- **回放尾部按日分状态**：`internal/web/dist/assets/js/views/playback.js` 的 `tailPhase(day, today)` 分今日/历史；`tailTextFor` 文案（今日「今日录像已到已索引的最后一段 … · 等待新录像索引」+ 最近已索引/最近成功刷新；历史「已到该日最后一段录像（起–止）」）；`uncoveredText` 增 BEFORE_FIRST「该日录像从 HH:MM:SS 开始」；`_effEnd(s)=min(end_ms, day end)` 裁切跨午夜段；「下一录像日」只在存在更晚已录像日（< 今日）时出现。
- **刷新单飞与轮询节制**：`playback.js:798` `TAIL_POLL_MS=10000`；`:863` `if (document.visibilityState !== "visible") return false;`（`tailNeedsPoll`）；`:1004` 同类 guard（`refreshTailSegments`）；`:2354-2366` `onVis`：`document.hidden` → `stopTailPoll()` + `cancelTailRefresh()` + `setPlaying(false)`，回前台一次追赶；`refreshTailSegments` 用 `tailBusy` + `tailSeq` + `AbortController` 单飞，切换日/镜头/模式即取消，检测 `end_ms` 变化与增删段，按镜头报结果。
- **HEVC 三态与每 pane 转码**：`playback.js` 能力探测三态；只有当前 pane 选择 720p（`codec=h264&h=720`），不影响其他 pane。
- **事件原始录像生命周期**：`internal/web/dist/assets/js/views/events.js` `rawWriting` / `RAW_STATE_LABEL` / `rawLabel`；`THUMB_POLL_MS=2500`、`THUMB_POLL_MAX=20`、`ctl.pollLimit=60`、`pollMaxMS=300000`；弹窗内轮询与列表 pending 轮询共享单飞 `fetchEventShared`，关闭/换 id/终态停止；写入完成就地更新不重置 clip/cover/scroll；「刷新录像状态」常驻 + 失败保留上次可信结果。
- **取消请求分类**：`internal/httpapi/handlers_persons.go`（context.Canceled→499、DeadlineExceeded→504、busy/closing→503、其他→500）；`handlers_persons_cancel_test.go`。
- **404 诊断有界化**：`internal/store/events_diag.go` `DiagnoseEventLookup`（单读事务 ≤800ms、写连接只 `TryLock`、去掉 COUNT）；`internal/httpapi/handlers_event_get.go` `missSampleLimiter`（30 次/60s，超限 `diag=rate_limited`）；`events_diag_test.go`。
- **脱敏**：`scripts/redact_evidence.py`（+ `scripts/test_redact_evidence.py`），统一清洗内网地址、媒体 token、镜头 ID；`05c012c` 回填 round-68 证据。
- **测试/验收**：`scripts/testing/{playback_tail_accept.py,event_coverage_live_accept.py,event_detail_retry_accept.py,playback_ui_accept.py,coordinator_test.mjs,workspace_test.mjs}`；`5dbea7c` 让事件详情验收容忍有界重试态；`.github/workflows/integration.yml` +11 行（覆盖率准备脚本 `scripts/testing/coverage_prepare.py` 接入）。

## 三、真实 GitHub 审阅（2026-12-25，开工时）

- 仓库 `slowalker-uhi/kanjia`（public，default `main`）；开工 `HEAD = origin/main = bb6962c`（R68 收尾 docs commit），工作树干净。
- 上一 tag `v0.36.93`（`e499b0a`，2026-12-25T01:34:28Z）；开工生产 `/api/version` = `v0.36.93 / e499b0a`，镜像 `sha256:5f382f8b…`，与 GitHub tag 一致。
- 开工前历史 run：CI 51712518904（bb6962c）success；Release 51702239688（v0.36.93）success；Integration 51706914651（0f6291d）success。

## 四、Actions / CI / Release / Integration

| 工作流 | run | commit | 结果 |
| --- | --- | --- | --- |
| ci | 51724289883 | 05c012c | success |
| ci | 51732903440 | eb85c31 | success（4/4 jobs） |
| release | 51732910077 | eb85c31 | success（7 资产，publishedAt 2026-12-25T05:38:38Z） |
| integration | 51733993239 | eb85c31 | success（wall 05:43:57→05:49:27Z；continuity 05:43:57→06:13:24Z） |
| ci | 51735514982 | 5dbea7c | success（05:56:08Z） |

- Release 资产（v0.36.94，7 项）：tar `sha256:471d7f78236922e8f50c72f9efa8f7f0bfad71b33c4153fdbebcb409d6d55061`（215,092,224 B）；`kanjiad-linux-amd64` `sha256:b3c488e1c9a64c44a58d7357db3492b62ba9570f13886023160b00d3eb768b7d`（22,595,024 B）；`kanjia-media-core-linux-amd64` `sha256:da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f`（1,026,336 B）；manifest `sha256:fa5436c9…bb53f`（900 B）；3 个 `.sha256` 文件。
- Integration 51733993239 的 wall job 覆盖：构建、Go 测试、前端测试、Playwright 回放 UI / 日期失败 / 多镜头 / 事件跳转 / 事件重试验收；continuity job 覆盖真实检测事件验收与连续性。
- 新验收脚本（`playback_tail_accept.py`、`event_coverage_live_accept.py`）**未**接入 `integration.yml`（本轮只在 LAB + 生产运行），已记入 `not_run`。

## 五、部署与回滚

- 部署：生产 `kanjia` 容器 v0.36.94，镜像 `sha256:68a68986531b8f3e0aebbc24c3784d15fda278fe2bba3eaf134232fb3c39d14b`，started 2026-12-25T05:42:24Z，restarts 0，healthy；`/api/version` = v0.36.94 / eb85c31。
- 部署前：`deploy_guard.py pre` 0 failures；一致性备份 `bk-20261225-134111-v0.36.93` restore-ready（age 2,380 ms，窗口 1,800,000 ms）；`post` 0 failures。
- 回滚：生产保留 `kanjia:v0.36.93`（`sha256:5f382f8b8396924e397ac9a3a8a55be5109cdebfda3faf24ea2155fe3a2df652`）。
- 生产配置未变：`playback_height=720`、`live_height=720`、`live_codec=h264`、`record_mode=ai_targets`。

## 六、生产截图对应

- BEFORE（v0.36.93）：15 张，`production/before/`（playback today/hist tail × desktop/light/tablet/m390/m320、playback-single/multi、events、event-detail × desktop/m390）。
- AFTER（v0.36.94）：16 张，`production/after/`（同上 + `playback-hist-nextday-desktop`）。
- 验收状态截图：`production/tail-accept/`、`production/ui-accept/`、`production/coverage-live/`（writing/unknown/stale/full）、`production/event-retry/`；LAB 对应 `laboratory/`。
- 截图包：`KANJIA-UI-ROUND-69-v0.36.94.zip`，61 条目 / 46 PNG，含 `screenshot-index.json`、`SHA256SUMS`、`README.md`；索引字段含 phase/source/version/commit/name/theme/viewport/route/file。

## 七、验收汇总

| 验收 | 生产（v0.36.94） | LAB |
| --- | --- | --- |
| playback UI | 43/43（05:52:30Z） | 43/43 |
| playback tail | 14/14（05:53:03Z） | 14/14 |
| coverage live | 21/21 PROD_SIMULATED（05:53:45Z） | 21/21 |
| event detail retry | 9/9（05:54:08Z） | — |
| 轮询测量 | 历史日 120s 0 次；今日 30s 2 次；模拟隐藏 25s 0 次；回前台 2.5s 1 次 | — |

- 生产 20 分钟观测（06:05:23Z，部署后 23 分钟）：ERROR 0、panic 0、restarts 0、healthy、磁盘 9%；WARN 184 条已归因（见 `AUDIT-ROUND-69.md` 第三节）。
- 未运行：生产 Chrome 的 HEVC `unsupported` 态（NOT_PROD_VERIFIED）、生产真实 404 复现（未复现）、真实「写入中 → 终态」自然样本（NOT_RUN）、屏幕阅读器/触摸（NOT_RUN）、iOS/Safari（NOT_RUN）。

## 八、巡检发现与遗留

- **新登记 KJ-R69-006（P2，生产确认，OBSERVING）**：非录像策略镜头（`state=policy_idle reason=record_off`）仍每 30s 拨号重连，cs2 中继失败刷 WARN（23 分钟 55 条 `miss: lens disconnected`、11 条 `upstream ended`、11 条 `no frames since connect`）；该镜头从无录像，无录像损失。本轮未改连接策略（需所有者确认）。
- KJ-R67-007 / KJ-R68-008（事件详情偶发 404）：本轮仍未复现，诊断字段扩充 + 采样限流 + 有界重试已上线，OBSERVING。
- KJ-R68-009（告警评估读过期段结尾，P3，生产确认）[存疑]：本轮 20 分钟观测未见同类告警，OBSERVING。
- KJ-R65-009（`record_mode=ai_targets` 下段间空隙多为策略闲置）：OBSERVED，待所有者确认，未改录制策略。
- 其余历史条目见 `AUDIT-ROUND-69.md` 登记册（KJ-R69-001..009 为本轮新条目）。

## 九、清理（本机与生产）

- 本机：删容器 kj-nvr / kj-pub1 / kj-pub2 / kj-rtsp，镜像 `kanjia:lab`（`1c463eff5112`，804 MB），`runs/r69/release94/kanjia-image-v0.36.94.tar`（215,092,224 B），`runs/r69/__pycache__`；保留 `kanjia:r53root` / `kanjia:r53test` / `fundana` 等非本轮资源。清理后：Images 40 (7 active) 27.78 GB、Containers 9 (3 active)、Volumes 54 47.23 GB、Build Cache 134 14.34 GB、C: 剩余 48%。
- 生产：删镜像 `kanjia:v0.36.92`（`28753041da4e`）与 `/tmp/kanjia-image-v0.36.94.tar`；保留运行中 v0.36.94 与回滚 v0.36.93；未动 frigate/go2rtc/chromium（已退出）与数据卷。清理后：Images 12 (4 active) 14.13 GB、Containers 4 (1 active)、Volumes 2、Build Cache 875 10.19 GB、`/vol5` 已用 9%。
- 未使用 `docker system prune -a` / `docker volume prune`；清理命令均 rc 0，清理后状态已核对。
- 审计目录：`docs/audits/round-69/` 7 个文件；`docs/audits/round-68/` 已从工作区移除（历史在 git）。

## 十、交付物

| 文件 | 大小 | 说明 |
| --- | --- | --- |
| `docs/audits/round-69/ROUND-69-REPORT.md` | 本文件 | 主报告 + 唯一 NEW SESSION HANDOFF |
| `docs/audits/round-69/AUDIT-ROUND-69.md` | 15,868 B | 登记册（沿用 R53–R68 + KJ-R69-001..009） |
| `docs/audits/round-69/UI-UX-ROUND-69.md` | 8,227 B | UI/UX 审计（覆盖矩阵、状态词表、信息层级、无障碍、脱敏） |
| `docs/audits/round-69/GITHUB-REVIEW-ROUND-69.md` | 6,790 B | GitHub 审阅（提交、Release 资产、CI、一致性） |
| `docs/audits/round-69/ui-playback-tail-event-coverage-read-consistency-round-69.json` | 73,028 B | 证据 JSON（脱敏；含 `polling_measurement`） |
| `docs/audits/round-69/KANJIA-UI-ROUND-69-v0.36.94.zip` | 7,005,475 B | 截图包，sha256 `6f176df7d08dd1f5575d494855d2f07f5164b988c3350009c05af2efa14c7370`（不入库） |
| `docs/audits/round-69/CODE-REVIEW-PACK-ROUND-69.zip` | 395,344 B | 代码审阅包，sha256 `54f9b9f0eb2935f954c2d25c6ee6fcc6a05289d96928f0ea316254c1a1a11527`（不入库） |

文档提交：`7e2fd386073a8a9d38347c7d953bc98e8678ee7f`；docs CI：`51740215043`（success）。

## NEW SESSION HANDOFF

### 1. 仓库与提交

- 仓库 `https://HOST/slowalker-uhi/kanjia`，分支 `main`。
- 最新产品 tag `v0.36.94` → commit `eb85c31d896723fdd850d2eba2eae8594c8395d8`；上一 tag `v0.36.93` → `e499b0a`；产品最后提交 `5dbea7c`；docs 收尾提交 `7e2fd38` → `824f0dc` → `b32e8be` → `b7f0357`（表格字节数修正）；实际 `HEAD` 以 `git log -1` / `git status` 为准。
- 本轮提交（旧→新）：05c012c（证据脱敏）、b7e99c7（回放尾部按日分状态 + 刷新重做 + codec 三态）、aa0704e（事件原始录像生命周期）、dca1611（docs v0.36.94）、d604062（persons 取消 499）、eb85c31（404 诊断有界读快照，tag v0.36.94）、5dbea7c（事件详情验收容忍重试态）。
- 开工基线：`bb6962c`（R68 收尾 docs commit）。
- 本轮 docs 提交：`7e2fd38`（5 个入库文件，CI `51740215043` success）、`824f0dc`（回填 `docs_commit`/`docs_ci` 并删除 `docs/audits/round-68/`，CI `51741462168` success）、`b32e8be`（交接指向 main，CI `51742959868` success）、`b7f0357`（表格字节数修正，CI `51744200262`）；工作树干净。

### 2. 生产

- 主机地址/SSH 凭据在 `~/.kanjia/prod.env`（KANJIA_HOST/KANJIA_USER/KANJIA_SSH_PASS，不入库）；容器 `kanjia`，镜像 `kanjia:v0.36.94` `sha256:68a68986531b8f3e0aebbc24c3784d15fda278fe2bba3eaf134232fb3c39d14b`，started 2026-12-25T05:42:24Z，restarts 0，healthy；`/api/version` = v0.36.94 / eb85c31。
- 回滚：`kanjia:v0.36.93`（`sha256:5f382f8b8396924e397ac9a3a8a55be5109cdebfda3faf24ea2155fe3a2df652`）保留在生产；部署前 SQLite 备份 `bk-20261225-134111-v0.36.93`（restore_ready）。
- 生产配置：`playback_height=720`、`live_height=720`、`live_codec=h264`；`record_mode=ai_targets`（KJ-R65-009）。
- 核对：`docker inspect kanjia`、`GET /api/version`、`GET /api/diagnostics/lens-states`、`GET /api/recordings/days?scope=lens&lens=…`、日志聚合（`docker logs --since 05:42:24Z`）。

### 3. CI / Release / Integration

- Release v0.36.94：run 51732910077 success，publishedAt 2026-12-25T05:38:38Z，7 资产（tar `sha256:471d7f78…55061` 215,092,224 B；kanjiad `sha256:b3c488e1…68b7d` 22,595,024 B；helper `sha256:da464fcb…e088f`；manifest `sha256:fa5436c9…bb53f`）。
- CI：51724289883（05c012c）、51732903440（eb85c31）、51735514982（5dbea7c）均 success。
- Integration 51733993239（eb85c31）：success（wall 05:49:27Z，continuity 06:13:24Z）。
- 待办：docs 提交后的 CI run 需要回填到证据 JSON 的 `docs_commit` / `docs_ci` 占位。

### 4. 本轮变更路径与兼容约束

- 前端：`internal/web/dist/assets/js/{coordinator.js,player.js,workspace.js,views/playback.js,views/events.js}`、`assets/css/app.css`。
- 后端：`internal/httpapi/{handlers_event_get.go,handlers_persons.go,handlers_persons_cancel_test.go,router.go}`、`internal/store/{events_diag.go,events_diag_test.go}`。
- 测试/脚本：`scripts/testing/{playback_tail_accept.py,event_coverage_live_accept.py,event_detail_retry_accept.py,playback_ui_accept.py,coordinator_test.mjs,workspace_test.mjs}`、`scripts/redact_evidence.py`、`scripts/test_redact_evidence.py`；`.github/workflows/integration.yml`。
- 文档：`README.md`、`CHANGELOG.md`、`docs/release-notes-v0.36.94.md`、`docs/ui-feature-map.md`。
- 无数据库 schema 变更；无新常驻服务；无 Rust 改动；无新 HTTP 端点；响应语义变化：`/api/persons` 取消 499 / 超时 504 / busy 503；404 诊断日志字段扩充 + 限流；前端内部状态新增 `before_first` 等。
- 兼容约束沿用 AGENTS.md：Go+SQLite+FFmpeg+ONNX 主栈、无打包器前端、Rust 可选、只加列/表、不删真实数据。

### 5. 未决问题与证据等级

- KJ-R67-007 / KJ-R68-008（事件详情偶发 404，OBSERVING）：根因未定位；本轮加强诊断（单读事务 ≤800ms、写连接 TryLock、采样 30/60s）与既有有界重试；生产真实 404 本轮未复现。
- KJ-R69-006（P2，生产确认，OBSERVING）：非录像策略镜头（policy_idle / record_off）仍每 30s 拨号重连，cs2 中继失败刷 WARN；无录像损失；下轮评估「policy_idle 镜头不拨号」。
- KJ-R68-009（P3，生产确认）[存疑]：告警评估读过期段结尾，本轮未复现。
- KJ-R65-009（record_mode=ai_targets 段间空隙，OBSERVED，待所有者确认）。
- KJ-R65-010（LAB 断源后重连 ~60s，OBSERVING）。
- NOT_PROD_VERIFIED：HEVC「编码不支持」状态（生产 Chrome 支持 HEVC）。NOT_RUN：真实「写入中→终态」自然样本、屏幕阅读器/触摸、iOS/Safari、新验收脚本接入 integration.yml。

### 6. 本机环境与资源

- Windows，工作目录 `C:\Users\nick\Documents\micamera`，仓库 `kanjia`；`py -3`（3.12）、Node、Docker Desktop；无本地 Go/Rust → Go 门禁用 `docker run --rm -v 'C:/Users/nick/Documents/micamera/kanjia:/src' -v 'C:/Users/nick/Documents/micamera/.gocache-r42:/gomodcache' -w /src -e GOCACHE=/gomodcache/build -e GOMODCACHE=/gomodcache/mod golang:1.26-bookworm sh -c '…'`。
- 浏览器截图/验收用 `C:/Program Files/Google/Chrome/Application/chrome.exe`（Playwright `executable_path`）；生产口令走 `KANJIA_ADMIN_PASS` env（`runs/r69/run_prod.py` 从 `kanjia-access.txt` 读取，不入 argv）。
- 资源预算：CPU ≤4 核、内存 ≤6 GiB、容器 ≤6、测试录像 ≤5 GB；云 CI 优先。
- 工具坑：`python` 在 Windows 不可用，用 `py -3`；`run_code` 单次 ~120s（长等待用 `ops_bash` 后台）；Playwright 自带 chromium 不能解 HEVC（验收选 h264 镜头）；`docker image inspect .Id` 不能跨守护进程比。

### 7. 下一步入口（新会话固定动作）

1. 读 `AGENTS.md`、`docs/production-runbook.md`、`docs/audits/README.md`、本报告 → `git status`/`git log`/远端/tag/release。
2. 核对用户最新要求与任务书；DNS 预检；生产只读基线（`/api/version`、`docker inspect`、日志 ERROR 聚合、`/api/diagnostics/lens-states`）。
3. 读实际源码与有界验证 → 云 CI/发布 → 部署 → 生产截图 → 新一轮交接。
4. 下一轮建议：评估 KJ-R69-006（policy_idle 镜头不拨号，需所有者确认连接策略）；继续观察 KJ-R67-007（用 `X-Request-Id` + 404 诊断字段对齐日志）；把 `playback_tail_accept.py` / `event_coverage_live_accept.py` 接入 integration.yml；在非 Chrome 浏览器验证 HEVC `unsupported` 态。