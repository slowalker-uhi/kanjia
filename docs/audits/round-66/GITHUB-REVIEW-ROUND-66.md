# GitHub Review — Round 66（v0.36.90）

- 真实访问时间：2026-12-24 19:5x CST（`gh` 已认证，仓库 `slowalker-uhi/kanjia`，public）
- 记录来源：`runs/r66/meta/gh-meta.json`（`gh repo view` / `gh release view` / `gh run list` / `gh api compare` / `gh api tags`）
- 独立 GitHub review 与生产证据分开：本文件只陈述 GitHub 上的真实状态与代码改动位置；生产验证见 `ROUND-66-REPORT.md`。

## 一、仓库与提交

| 项 | 值 |
| --- | --- |
| repo | https://github.com/slowalker-uhi/kanjia （default branch `main`） |
| 产品 SHA（tag `v0.36.90`） | `29c8040e7825de1e03d152b8341a4fbe48596574` |
| 上一产品 SHA（tag `v0.36.89`） | `c62466b061d13d4a6f4334239cdcfc3818c2ad0a` |
| R65 最终 main（文档） | `7b298b3` |
| R66 产品提交 | `f95ffaf` 有录像日期聚合 API；`e6e11ea` 统一回放入口/紧凑预览/日期条；`9ff06ac` 回放 UI 验收脚本；`29c8040` 文档/版本；`46961fe` 测试与验收脚本修正（TZ 子进程、日期升序） |
| compare `v0.36.89...v0.36.90` | ahead 9，29 文件（含 R65 收尾的文档/脚本提交；产品代码 16 文件 +2127/−45：internal 11 / scripts 4 / docs 1） |
| tags | v0.36.90 / v0.36.89 / v0.36.88 / v0.36.87 / v0.36.86 |

## 二、CI / Release / Integration（真实 run）

| 工作流 | run | SHA | 结论 | 链接 |
| --- | --- | --- | --- | --- |
| ci（v0.36.90 产品提交） | 51576463018 | 29c8040 | **failure**：仅 `test` job 的 race 步骤失败（`TestRecordingDaysAPILimitCap`、`TestRecordingDaysAPILocalTimezone`：`race detected during execution of test`，测试直接写 `time.Local` 与 httptest server 读 `time.Now()` 竞争）；rust / docker / coverage-parity success | https://github.com/slowalker-uhi/kanjia/actions/runs/51576463018 |
| ci（测试修正 46961fe） | 51580162325 | 46961fe | success（4/4 jobs：test / rust / coverage-parity / docker） | https://github.com/slowalker-uhi/kanjia/actions/runs/51580162325 |
| release | 51576475819 | 29c8040 | success（7 资产） | https://github.com/slowalker-uhi/kanjia/actions/runs/51576475819 |
| integration（v0.36.90） | 51576526325 | 29c8040 | success（wall + continuity；continuity 27/27 checks、events 27 事件 8/8 checks、NOT_PROD_VERIFIED） | https://github.com/slowalker-uhi/kanjia/actions/runs/51576526325 |
| 上一轮 integration | 51551060522 | 7493c68 | success（wall + continuity） | https://github.com/slowalker-uhi/kanjia/actions/runs/51551060522 |
| 上一轮 ci（v0.36.89） | 51551000326 | 7493c68 | success（4/4） | https://github.com/slowalker-uhi/kanjia/actions/runs/51551000326 |

**ci 失败原因（如实记录，是测试缺陷，不是产品缺陷）**：`internal/httpapi/recording_days_test.go` 在测试里写全局 `time.Local = time.FixedZone(...)`（`:430`、`:468`），与 httptest server goroutine 里的 `time.Now()` 构成 data race。修复 `46961fe`：`TestRecordingDaysAPILimitCap` 删除 time.Local 赋值；`TestRecordingDaysAPILocalTimezone` 改为子进程（`KJ_R66_TZ_CHILD=1` + `TZ=Asia/Shanghai`，输出含 `--- PASS: TestRecordingDaysAPILocalTimezone` 才算过）。本地 `go test -race -count=1 -run ^TestRecordingDaysAPI ./internal/httpapi` → ok 31.806s（`runs/r66/race-check2.log`）。

**integration（v0.36.90）**：wall + continuity 两个 job；continuity 里包含 R65 的 `continuity_accept.py` 与 `events_lab_accept.py`（20 分钟），本轮未改 integration.yml。

## 三、Release v0.36.90 资产（7 项，GitHub 实际 digest）

| 资产 | 大小 | sha256 |
| --- | --- | --- |
| `kanjia-image-v0.36.90.tar` | 215,064,576 B | `63d1438a1d9d4393e683af84e397a1c8ed23a060af1af2c4b3523574ebaabcc1` |
| `kanjia-image-v0.36.90.tar.sha256` | 83 B | — |
| `kanjia-image-v0.36.90.manifest.json` | 900 B | digest `81ca3c8aac46fcc5cab48fff5234837244414717debe66cf875bfc6ad2fb48b0` |
| `kanjiad-linux-amd64` | 22,517,200 B | `890ceb7330433e73c7737f5e6f2d504933f9cb20db5586bf97e6b4996a01b345` |
| `kanjiad-linux-amd64.sha256` | 86 B | — |
| `kanjia-media-core-linux-amd64` | 1,026,336 B | `da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| `kanjia-media-core-linux-amd64.sha256` | 96 B | — |

- 发布：`publishedAt 2026-12-24T11:37:41Z`；manifest commit `29c8040`；`in_image_binary` `7b060fb7fb688eec7cda46ee838a8ead7425d933619332c9e785caffd26334f0`；`in_image_rust_helper` `da464fcb…e088f`；版本串 `kanjia v0.36.90 (29c8040) linux/amd64 go1.26.12`。
- 生产镜像（`docker load` 后）：`sha256:3622661e39f82c7d647e61e71df22875afe389c953f3c918adaf498b75a2fe5e`，启动 2026-12-24T11:47:18Z，restarts 0，healthy。

## 四、关键代码变化（行号）

- `internal/store/recording_days.go`（新增 174 行）：`SegmentDayQuery`（:13）、`SegmentDayCounts`（一天一查，`SELECT lens_id, COUNT(*) FROM segments WHERE start_ms < ? AND end_ms > ? AND start_ms <= ? [AND lens_id IN (...)] GROUP BY lens_id`）、`RecordingDaysQuery`（:63）、`(*Store).RecordingDays`（:93，从 `min(ToMS, NowMS)` 的本地日起逐日回退，`BeforeSet` 时从 `before` 前一天开始，满 `Limit` 再遇有录像日 → `HasMore=true`）。
- `internal/httpapi/recording_days.go`（新增 188 行）：`handleRecordingDays`；`recordingDaysDefaultLimit=30`、`recordingDaysMaxLimit=366`、`recordingDaysMaxLenses=64`（:17-21）；响应 `{ok,timezone:"local",tz_offset_min,from_ms,to_ms,scope,lenses,days,has_more,next_before}`；`limit` 非数字 400、越界夹紧；`from>to` 400；`before` 非 `YYYY-MM-DD` 400。
- `internal/httpapi/router.go:146`：`mux.HandleFunc("GET /api/recordings/days", s.requireAuth(s.handleRecordingDays))`。
- `internal/web/dist/assets/js/views/playback.js`（+277/−28）：页头（:213，含 `#wsHeadDay`）、`todayKey()`（:1293）、`dayStripKeys()`（:1300）、`renderDays()`（:1313，日期按钮 `span.sw-day-wd` + `b` + `span.sw-day-count`，重绘前后保存/恢复焦点）、`updateDayControls()`（:1349，`#wsDate` min/max、prev/next disabled+title、`#wsDaysStatus`、scope tag）、`updateDayEmpty()`（:1387，未来日/无录像日/早于已加载范围 + `#wsDayEmptyJump`）、`loadDays({append,before})`（:1411，AbortController + `daysSeq`）、`refreshDaysScope()`（:1448）、`openDaysModal()`（:1452，`#wsDaysAll` 弹层，`data-days-scope`、`data-pick-day`、`#wsDaysMore`）。
- `internal/web/dist/assets/js/workspace.js`（+89）：`recordedDayKeys`（:284）、`dayStatsOf`（:296）、`pickRecordedDay`（:311）、`stepRecordedDay`（:319）、`nearestRecordedDay`（:335）、`normalizeDayInput`（:354，日历校验 + 未来夹到今天）。
- `internal/web/dist/assets/js/views/sync.js`（+15/−5）：`render(root, query, opts)` 调 `renderPlayback(root, { ...query, mode: "multi" }, opts)`（:21）；路由把 `/sync` 标题映射到「回放」。
- `internal/web/dist/assets/js/api.js:204-217`：`recordingDays({lens,lenses,from,to,limit,before})` → `GET /api/recordings/days`。
- `internal/web/dist/assets/js/router.js`（+5/−2）+ `main.js`（−1）+ `index.html`（−1）：移除独立「多镜头」导航项，`#/sync` 规范化到 `#/playback`。
- `internal/web/dist/assets/css/app.css`（+43）：Round 66 块 `.pb-head`、`.card.pb-days-card`（:1390）、`.sw-day-wd`/`.sw-day-count`（:1394-1395）、`.day-pick-list`、`.card.pb-day-empty`、单镜头预览上限 `@media(min-width:721px){ .view-pane[data-mode="single"] .sw-focus .sw-stage{max-height:clamp(220px,calc(100dvh - 400px),500px)} }`（:1424）、≤720/≤560 适配。
- `scripts/testing/playback_ui_accept.py`（新增 391 行）：Playwright 回放 UI 验收（唯一入口、日期条、单↔多镜头、日期跳转、未来日期夹紧、`#/sync` 规范化、390 更多菜单、4 视口溢出、预览高度、时间轴首屏、键盘焦点、播放前进）。
- `scripts/testing/workspace_test.mjs`（+57）：7 个纯函数测试（22 pass）。
- Rust：`crates/kanjia-media-core` 未改，协议 3 保持；本轮无 Rust 迁移。

## 五、与上一轮及文档提交的 compare

- `v0.36.89...v0.36.90`：9 commits，29 文件（见上）。
- 文档提交：497dc9d18bded2302ddf3ebd04599952dc4ba477（CI 51582312315）。
