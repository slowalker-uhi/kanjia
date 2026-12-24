# Round 67 — 回放日期范围契约、有界分页查询、事件详情跳转与回放验收门禁

- 日期：2026-12-24（Asia/Shanghai）
- 产品版本：**v0.36.91**（commit `213f2447972c30ab696276d1b3bc12e9b4e7d558`，tag `v0.36.91`）；之后两个提交只改测试/验收脚本（`5cbfdcc`、`6526b49`）
- 生产镜像：`sha256:f9ac31db8ee363ac2d2ffa0c5b2070ddef32559b1a4694d4aca97cec57be6820`，启动 2026-12-24T14:23:07Z，restarts 0，healthy
- 回滚：v0.36.90（`sha256:3622661e…`）与 v0.36.89（`sha256:a23ed32e…`）均在主机
- 备份：部署前 `deploy_guard pre --backup --require-fresh-backup --pre-backup-max-age-min 30` 通过，新建 `bk-20261224-222158-v0.36.90`（16,584,704 B，restore_ready=true，age_ms=5941，窗口 1,800,000 ms）
- CI：`51602844353`（213f244）success 4/4；`51609550238`（5cbfdcc）success；`51611714405`（6526b49）success；Release `51602852485` success（7 资产）
- Integration：`51603612885`（213f244）failure（wall：Playwright chromium 无 HEVC 解码器）；`51609582250`（5cbfdcc）cancelled；`51611752336`（6526b49）wall success、continuity failure（无 coverage 事件）；`51618493331`（bcf6c96）success（wall=success，continuity=success）
- 文档提交：7edfec52c7f3e47fc9ddeee138ba3bcaf924af8d（CI 51624349379）

## 一、用户成果表

| 实际用户问题 | 旧行为（v0.36.90） | 新行为（v0.36.91） | 页面入口 | 生产验证 | 仍有限制 |
| --- | --- | --- | --- | --- | --- |
| 回放日期查询在长范围下逐日打 SQL（366 天 367 次），日期列表变慢 | 7/30/90/366 天 = 8/31/91/367 条 SQL | 31 天一块的有界 span 查询，7/30/90/366 天 = 1/1/3/12 条 SQL；日期语义不变（跨午夜/未来段/lens/before/limit 16 组等价对照） | 回放 → 日期条 | **PROD_VERIFIED**：生产 7d all p50 44.01→19.6 ms、p95 81.26→69.1 ms；30d all 31.67→27.7/61.8；90d all 33.84→37.8/52.9；366d all 49.98→34.5/46.0；12-24 all 941 == 206+307+430 | `scope=all` 块查询走 `SCAN segments`；单块 >50000 行回退逐日查询；收益随数据量增长有限（p95 波动） |
| 单镜头查日期时服务端回 `scope=lenses`，语义不对 | `lens=` 也归一到 `lenses` 列表 | `lens=` → `scope=lens`、`lenses=[lens]`；`lenses=` 去重保序；`lens`+`lenses` 同传 → `lenses` 优先；空串 → `all`；>64 个 → 400 | 回放（API 契约） | **PROD_VERIFIED**：生产 after-probe `scope_contract` 7 种输入全部符合；`too_many` → 400 `lenses 最多 64 个` | `limit` 越界仍是夹紧不是 400（KJ-R66-004） |
| 日期请求失败时旧日期条被清空，用户失去已证实的日期 | 失败即替换为错误文案 | 保留旧日期条 + 内联 `#wsDaysRetry` + 焦点移到重试；`AbortController`+序号防旧响应覆盖；范围标签 `#wsDaysScopeTag` 常显（当前镜头/已选镜头/全部可回放镜头） | 回放 → 日期条错误态 | **LAB_VERIFIED**：`playback_fail_accept.py` 拦截 `/api/recordings/days` 500 → 错误态+重试 → 恢复，37/37；生产未注入故障（不伪造） | 生产故障路径未注入（NOT_PROD_VERIFIED） |
| 浅色主题下多镜头 pane 标题几乎不可读 | 对比度 1.03 | `app.css` 浅色 `.sync-pane figcaption` 用 `--surface-2`/`--dim`，对比度 15.37 | 回放 → 多镜头（浅色） | **LAB_VERIFIED**（浏览器实测对比度）；生产浅色截图已重拍 | 无 |
| 事件详情「从已保存的前录播放」跳转后事件来源条消失，用户丢失事件上下文 | 跳转后 `evsource` 被清空 | `events.js jumpRaw()` 用跳转锚点存档，来源条保留（`evsource.id` 仍是原事件） | 事件详情 → 从已保存的前录播放 | **PROD_VERIFIED**：生产 `event_jump_accept.py` 20/20（event 26402 `pre_saved_ms=5000`，jump-pre 后 `sourceVisible=true`、`evsource.id=26402`、pane ready）；首跑 19/20（见 KJ-R67-007） | 来源条时间文本显示锚点时间而非事件开始时间（`playback.js:1711`，未改） |
| 经 API 新增的相机镜头名乱码 | 「indoor 闀滃ご1」 | 「indoor 镜头1」 | 相机 / 回放镜头标题 | **PROD_VERIFIED**：生产 AFTER 镜头名 `indoor 镜头1`、`yard 镜头1`、`yard 镜头2` | 已有旧数据库行不回填（LAB 旧库行仍乱码） |
| 回放 UI 验收只在手工运行，回归无门禁 | 仅本地脚本 | integration.yml wall 增加回放 UI 验收（36 项）、日期失败（37 项）、多镜头 4/6 路（55 项）三步；continuity 增加事件跳转验收（`--require-coverage`，15 项） | CI integration | integration 51618493331（bcf6c96）success：wall=success（playback_ui=True/36 checks、playback_fail=True/37 checks、playback_multi=True/55 checks），continuity=success（continuity=True、events=True、event_jump=True） | 4/6 路网格与失败路径只在 LAB（NOT_PROD_VERIFIED）；Playwright chromium 无 HEVC，HEVC pane 记为 undecodable |

## 二、实现要点

### 后端

- `internal/httpapi/recording_days.go`：`parseRecordingDaysScope` 新契约（all→[]；lens→"lens"；lenses→去重保序；lens+非空 lenses→lenses 优先；空串视为未传；>64→400）；响应 `scope`/`lenses` 一致。
- `internal/store/recording_days.go`：`RecordingDays` 改为 31 天一块的有界 span 查询（`SELECT lens_id,start_ms,end_ms ... WHERE start_ms < chunkEnd AND end_ms > chunkStart AND start_ms <= now [AND lens_id IN] LIMIT cap+1`），Go 侧按本地午夜 `time.Date` 切天；块内 >50000 行回退逐日 `SegmentDayCounts`；保留 `recordingDaysByDay` 作等价对照。
- `internal/httpapi/handlers_cameras.go:410`：镜头名格式串双重编码 `"%s 闀滃ご%d"` → `"%s 镜头%d"`。
- 只读查询，无 schema 变更。

### 前端（`internal/web/dist`，无构建步骤）

- `views/playback.js`：`loadDays` 失败保留旧列表 + `daysError` + `#wsDaysRetry`，`daysFocusPending` 焦点恢复；`daysScopeLabel()` 当前镜头/已选镜头/全部可回放镜头，`#wsDaysScopeTag` 常显；单镜头缺省也加载日期。
- `views/events.js`：`jumpRaw` 保存锚点 `anchor = at > 0 ? at : e.start_ms`，来源存档 `start` 用锚点，跳转后来源条保留。
- `assets/css/app.css` 末尾追加 3 条（日期条错误态 `#wsDaysRetry`、浅色 `.sync-pane figcaption` 对比度）。

### 测试 / 门禁

- `scripts/testing/playback_ui_accept.py`：新增 `--state`（从 state.json 读口令，不进 argv）、`--shots-dir`、`diag`（console/page errors、final hash）；第 6 步用已索引段的 `start+5s` 作播放时间；选第一个 h264 镜头；第 11 节事件跳转有 coverage 则真跳，无则 not applicable。
- `scripts/testing/playback_fail_accept.py`（新，433 行）：拦截 `/api/recordings/days` 500 → 错误态+重试 → 恢复，浅色对比度，1440/390/320 截图。
- `scripts/testing/playback_multi_accept.py`（新，658 行）：4/6 路网格、聚焦、密度、单/多模式、1440/1024/390/320、overflow、HEVC 探测（`canPlayType`）与 `undecodable_hevc` 记录、聚焦后 hash `lens==target`。
- `scripts/testing/event_jump_accept.py` + `event_jump_rules.py`（新）：真实浏览器 body 跳转、pre 跳转、无 coverage 不显示按钮、快速开关不残留、直接回放 URL 清空来源；`events_lab_accept.py` 增 `jump` 候选块。
- `internal/store/recording_days_test.go`：等价对照 16 组 + DST（America/New_York 2026-03-08 / 11-01）+ SQL 次数 + cap 回退 + EXPLAIN + 生产快照回放。
- `internal/httpapi/recording_days_test.go`：scope 契约测试。

## 三、日期范围契约（文档）

- `scope=all`：`lens` 与 `lenses` 都为空（或空串）。`scope=lens`：只传 `lens`，`lenses` 只含该镜头。`scope=lenses`：`lenses` 去重后 ≥1（若同时传 `lens`，以 `lenses` 为准）。
- `lenses` 超过 64 个 → 400 `lenses 最多 64 个`；`limit` 默认 30、夹紧 1..366（越界夹紧，不 400）；`limit=abc` → 400 `limit 不是有效数字`；`before` 非 `YYYY-MM-DD` → 400；`from > to` → 400。
- `days[]` 为 newest-first，`segment_count` 是与本地自然日有重叠的段数（跨午夜段计入两天）。

## 四、测试与验收

| 项 | 结果 |
| --- | --- |
| `go test ./...`（docker golang:1.26-bookworm） | 36 ok，0 FAIL（`runs/r67/gate-go-full2.log`） |
| `go test -race` 相关包 | 通过 |
| `check_js_syntax.py` / `check_encoding.py` | 27/0；1024/0 |
| `node --test scripts/testing/workspace_test.mjs` | 22 pass 0 fail |
| 生产 UI 验收 `playback_ui_accept.py` | 37/37（首跑 1 次超时，见 KJ-R67-007） |
| 生产事件跳转 `event_jump_accept.py` | 20/20（首跑 19/20，见 KJ-R67-007） |
| LAB 回放 UI 回归（v0.36.91 镜像） | 36/36（`repro-ui2.json`） |
| LAB 日期失败路径 | 37/37（`lab-playback-fail2.json`） |
| LAB 4/6 路多镜头 | 55/55（`lab-playback-multi3.json`；HEVC undecodable 记录） |
| LAB 事件跳转 | 15/15（`lab-event-jump.json`；jump-pre 不适用） |
| 生产性能 7/30/90/366 天 | `perf_prod_before.json` / `perf_prod_after.json`；本地 store 快照 `perf/SUMMARY.md` |
| integration（`bcf6c96`） | success（wall=success，continuity=success） |
| 20 分钟观测 | `observe-20min.json`：ERROR 0，WARN 153，panic 0，restarts 0，healthy |

## 五、生产部署与回滚证据

- 部署脚本 `runs/r67/deploy91.py`：上传 tar 215,071,232 B（sha256 `bc1a19c9…`），远端校验一致，`docker load` → 镜像 `sha256:f9ac31db…`，compose up 后 healthy，started 2026-12-24T14:23:07Z，restarts 0。
- `guard pre`（`runs/r67/guard-pre.log`）：0 failures；备份 `bk-20261224-222158-v0.36.90` 16,584,704 B，age_ms=5941，窗口 1,800,000；基线计数 cameras 5 / lenses 6 / segments 6148 / events 26696 / persons 3 / faces 32 / labels 3；磁盘剩余 850 GB。
- `guard post`（`runs/r67/guard-post.log`）：0 failures；版本 `kanjia v0.36.91 (213f244)`；restarts=0；计数 cameras 5→5、persons 3→3、faces 32→32、labels 3→3、segments 6150；三路 PASS_IDLE（前录 15.5/15.6/15.7s）；coverage parity 15/15 diverged 0；clip pending 0、total 25150、recoverable 514、文件校验 25150/25150 missing 0；pipeline heartbeat 5 镜头 10620 帧无 stale；无新增 ERROR。
- 回滚：`docker compose` 把 `KANJIA_TAG` 改回 `v0.36.90`（镜像 `sha256:3622661e…` 在主机）→ up；再上一版 `v0.36.89`。

## 六、截图证据（BEFORE → AFTER）

- BEFORE：v0.36.90（`29c8040`），23 张，`runs/r67/shots-before/`，全部 overflow 0。
- AFTER：v0.36.91（`213f244`），23 张，`runs/r67/shots-after/`，全部 overflow 0。
- 覆盖：1440x900 深/浅（回放单镜头、多镜头 2/3 路、日期弹层、`#/sync` 兼容、事件详情跳转、相机、事件、设置-录制、概览）、1024x768、390x844、320x568/720。
- 补充（LAB）：4/6 路网格 13 张、日期失败重试 5 张、事件跳转 3 张；生产事件跳转 4 张。
- UI 包：`KANJIA-UI-ROUND-67-v0.36.91.zip`（7,399,484 B，86 entries，71 张截图 + flow JSON + 验收 JSON + README + SHA256SUMS）。

## 七、巡检发现（详见 AUDIT-ROUND-67.md）

- 新条目 KJ-R67-001..010：scope 契约、分页查询、CI 门禁接线、事件跳转来源条、镜头名乱码、浅色对比度+日期失败保留、生产偶发事件详情 404（OBSERVING）、live tail 文案（OPEN）、LAB ai_targets events 配置性失败、HEVC 无解码器显示读取失败（OPEN）。
- 历史条目：KJ-R66-007 本轮闭环（回放 UI 验收接入 integration）；KJ-R65-011 观测窗口 ERROR 0；KJ-R65-009/010 沿用。
- 未修：KJ-R67-007（404 根因）、KJ-R67-008（live tail 文案）、KJ-R67-010（HEVC 无解码器提示）；历史 KJ-R65-011/012。

## 八、已知限制与未验证

- 4/6 路网格、日期失败重试、事件跳转的 jump-pre 只在 LAB 验证（NOT_PROD_VERIFIED）；生产 3 路录制镜头。
- Playwright 自带 chromium 无 HEVC 解码器；CI 的 4/6 路验收把 HEVC pane 记为 `undecodable_hevc`，只要求 h264 pane ready。
- 生产未注入日期 API 故障（不伪造）；失败路径证据来自 LAB 浏览器拦截。
- 屏幕阅读器、触屏手势、iOS/Safari 未测（NOT_RUN）。
- `scope=all` 块查询为 `SCAN segments`；单块 >50000 行回退逐日查询。
- 20 分钟 events 证据以 integration continuity job 为准；本地 ai_targets 配置实验已作废。

## 九、交付物（docs/audits/round-67/，共 7 项）

1. `GITHUB-REVIEW-ROUND-67.md`
2. `ROUND-67-REPORT.md`（本文件，末尾唯一 NEW SESSION HANDOFF）
3. `ui-playback-ci-event-jump-days-performance-round-67.json`
4. `CODE-REVIEW-PACK-ROUND-67.zip`
5. `AUDIT-ROUND-67.md`
6. `KANJIA-UI-ROUND-67-v0.36.91.zip`
7. `UI-UX-ROUND-67.md`

## NEW SESSION HANDOFF

### 仓库与版本

- 仓库 `https://github.com/slowalker-uhi/kanjia`，约定分支 `main`；产品 SHA `213f2447972c30ab696276d1b3bc12e9b4e7d558`（tag `v0.36.91`），其后 `5cbfdcc`、`6526b49` 只改验收脚本；文档提交 7edfec52c7f3e47fc9ddeee138ba3bcaf924af8d。
- 工作树：`C:/Users/nick/Documents/micamera/kanjia`（无未提交代码；`runs/` 已 gitignore）。
- 历史：R66 报告在 `git show 497dc9d:docs/audits/round-66/ROUND-66-REPORT.md`；R65 及更早在各自 tag/commit。

### 生产

- 主机 192.168.50.20（ssh 22，用户 nick，口令在 `~/.kanjia/prod.env`，不入库）；Web `http://192.168.50.20:8600`，admin 口令在 `kanjia-access.txt`。
- 运行 `kanjia:v0.36.91`，镜像 `sha256:f9ac31db8ee363ac2d2ffa0c5b2070ddef32559b1a4694d4aca97cec57be6820`，started 2026-12-24T14:23:07Z，restarts 0，healthy。
- 回滚：`v0.36.90`（`sha256:3622661e…`）、`v0.36.89`（`sha256:a23ed32e…`）在主机；`/vol5/1000/kanjia/docker/.env` 的 `KANJIA_TAG`。
- 部署前备份 `bk-20261224-222158-v0.36.90`（16,584,704 B，restore_ready）；数据 `/vol5/1000/kanjia/data`，recordings_dir `/vol5/1000/kanjia/data/recordings`；磁盘约 850 GB 剩余。

### CI / Release / Integration

- CI：51602844353（213f244）success；51609550238（5cbfdcc）success；51611714405（6526b49）success。
- Release `v0.36.91`：run 51602852485 success，published 2026-12-24T14:19:57Z，7 资产；tar 215,071,232 B sha256 `bc1a19c98edb9a21a35862f0ca30ccee9be2baf663c4c69998e7d74e1d96c739`；kanjiad 22,533,584 B sha256 `50b23d0f…`；helper 1,026,336 B sha256 `da464fcb…`。
- Integration：51603612885（213f244）failure（HEVC 解码器）；51609582250（5cbfdcc）cancelled；51618493331（bcf6c96）success（wall=success，continuity=success）。

### 架构与数据流

- 回放日期：`GET /api/recordings/days?lens=|lenses=&from=&to=&limit=&before=` → `store.RecordingDays`（31 天块 span 查询，Go 切本地日）→ `{days:[{day,segment_count,lens_count,lenses}]}` newest-first；前端 `playback.js loadDays` 渲染日期条/弹层。
- 回放 UI：`#/playback` 单/多模式共用 `workspace.js` 状态；`#/sync` 规范化到 `#/playback?mode=multi`。
- 事件跳转：`events.js jumpRaw` 存锚点 → `playback.js` 挂载校验 `|clock - source.start| <= 1000` → 来源条保留。
- 本轮改动路径：`internal/store/recording_days.go`、`internal/httpapi/recording_days.go`、`internal/httpapi/handlers_cameras.go`、`internal/web/dist/assets/js/views/{playback,events}.js`、`internal/web/dist/assets/css/app.css`、`scripts/testing/{playback_ui_accept,playback_fail_accept,playback_multi_accept,event_jump_accept,event_jump_rules,events_lab_accept}.py`、`.github/workflows/integration.yml`。
- 兼容约束：只读 API、无 schema 变更；`limit` 越界夹紧；`segment_count` 按本地自然日重叠。

### 环境与约束

- 本机 Windows 11 + `py -3` 3.12；无本地 go/rust：Go 用 `docker run --rm -v 'C:/Users/nick/Documents/micamera/kanjia:/src' -v 'C:/Users/nick/Documents/micamera/.gocache-r42:/gomodcache' -w /src -e GOCACHE=/gomodcache/build -e GOMODCACHE=/gomodcache/mod golang:1.26-bookworm sh -c '…'`；生产截图用本机 Chrome（`executable_path=C:/Program Files/Google/Chrome/Application/chrome.exe`），LAB 用 Playwright 自带 chromium（无 HEVC）。
- 资源预算：CPU ≤4 核、内存 ≤6 GiB、容器 ≤6、测试录像 ≤5 GB、单次媒体实验 ≤30 分钟；禁止 `docker system prune -a` / `volume prune`。
- 凭据不进仓库/日志/argv/报告；生产写前必须新鲜备份（≤30 分钟）；`check_js_syntax.py`、`check_encoding.py`、`check_secrets.py --staged` 每次提交前跑。

### 用户最新要求与决策

- 每轮审计文件与截图 ZIP 只放一个文件夹 `docs/audits/round-NN/`（≤10 个文件）；上一轮文件夹在所有者收到后从本地删除。
- 每轮必须有用户可感知的产品改进（生产前端可验证）；未验证写 NOT_RUN / NOT_PROD_VERIFIED。
- 生产 `record_mode=ai_targets`（KJ-R65-009，待所有者确认是否改连续录制）。

### 未决问题

- KJ-R67-007：生产偶发 `GET /api/events/{id}` 404（OBSERVING，根因未定位，[存疑]）。
- KJ-R67-008：live tail 文案「该镜头当天没有录像」（OPEN）。
- KJ-R67-010：浏览器无 HEVC 解码器时 pane 显示「读取失败」（OPEN）。
- KJ-R65-011（客户端取消 → /api/persons 500）、KJ-R65-012（事件刚创建 raw none）。

### 下一轮建议

- 定位 KJ-R67-007（404）：为 `/api/events/{id}` 404 记录请求时间与事件写入时序，或前端 404 自动重试一次。
- 修 KJ-R67-008（live tail 文案）、KJ-R67-010（HEVC 无解码器提示）。
- 观察 `scope=all` 的 `SCAN segments` 在更大数据量下的耗时，必要时加 `segments(start_ms)` 索引。
- 4/6 路不同源负载（LAB 目前有重复流）与 `ai_targets` 策略确认。

### 保护资产

- 生产真实录像/事件/人物/人脸/配置、57 个 legacy 备份（780,820,480 B）、`docs/audits/round-67/` 的 7 个交付物（UI ZIP 与 CODE-REVIEW-PACK 不入库）。

### 新会话固定入口

1. 读 `AGENTS.md`、`docs/production-runbook.md`、`docs/audits/README.md`、本文件 NEW SESSION HANDOFF。
2. `git status` / `git log -5` / `gh run list` / `gh release view v0.36.91` 核对。
3. 生产只读基线（`/api/version`、`docker inspect`、`docker logs --since`、`/api/recordings/days`）。
4. 读实际源码与有界验证 → 云 CI / 发布 / 部署 → 新一轮交接。