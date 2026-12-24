# GitHub Review — Round 67（v0.36.91）

- 真实访问时间：2026-12-24 22:1x CST（`gh` 已认证，仓库 `slowalker-uhi/kanjia`，public）
- 记录来源：`runs/r67/meta/gh-meta.json`（`gh repo view` / `gh release view` / `gh run list` / `gh api compare` / `gh api tags`）
- 独立 GitHub review 与生产证据分开：本文件只陈述 GitHub 上的真实状态与代码改动位置；生产验证见 `ROUND-67-REPORT.md`。

## 一、仓库与提交

| 项 | 值 |
| --- | --- |
| repo | https://github.com/slowalker-uhi/kanjia （default branch `main`） |
| 产品 SHA（tag `v0.36.91`） | `213f2447972c30ab696276d1b3bc12e9b4e7d558` |
| 上一产品 SHA（tag `v0.36.90`） | `29c8040e7825de1e03d152b8341a4fbe48596574` |
| R66 最终 main（文档） | `a194829` |
| R67 产品提交 | `4361dbf` scope 契约与分块查询；`36e0212` 镜头名乱码；`8bad10e` 日期失败保留/浅色对比度；`6623694` 前录跳转保留事件上下文；`7e3acc0` integration 回放/事件跳转门禁；`213f244` 文档/版本 |
| R67 之后（只改验收脚本） | `5cbfdcc` 回放验收选可播放 h264 镜头、事件跳转失败细节；`6526b49` 多镜头验收 HEVC 容忍与聚焦 hash |
| compare `v0.36.90...v0.36.91` | ahead 9，29 文件（含 R66 收尾文档/脚本提交）；本轮自 `a194829` 起 19 文件 +3282/−96（产品 9 文件 + 测试脚本 6 + workflow 1 + 文档 3） |
| tags | v0.36.91 / v0.36.90 / v0.36.89 / v0.36.88 / v0.36.87 / v0.36.86 |

## 二、CI / Release / Integration（真实 run）

| 工作流 | run | SHA | 结论 | 链接 |
| --- | --- | --- | --- | --- |
| ci（v0.36.91 产品提交） | 51602844353 | 213f244 | success（4/4 jobs：test / rust / coverage-parity / docker） | https://github.com/slowalker-uhi/kanjia/actions/runs/51602844353 |
| ci（验收脚本 5cbfdcc） | 51609550238 | 5cbfdcc | success | https://github.com/slowalker-uhi/kanjia/actions/runs/51609550238 |
| ci（验收脚本 6526b49） | 51611714405 | 6526b49 | success | https://github.com/slowalker-uhi/kanjia/actions/runs/51611714405 |
| release | 51602852485 | 213f244 | success（7 资产） | https://github.com/slowalker-uhi/kanjia/actions/runs/51602852485 |
| integration（v0.36.91） | 51603612885 | 213f244 | **failure**：wall job 的 playback UI acceptance（Playwright chromium 无 HEVC 解码器 → 选中 HEVC 镜头 readyState 0） | https://github.com/slowalker-uhi/kanjia/actions/runs/51603612885 |
| integration（验收脚本 5cbfdcc） | 51609582250 | 5cbfdcc | cancelled：wall 在多镜头验收失败（HEVC pane 读取失败 + 聚焦后 hash 竞态）；continuity 未等完即取消 | https://github.com/slowalker-uhi/kanjia/actions/runs/51609582250 |
| integration（验收脚本 6526b49） | 51611752336 | 6526b49 | wall success；continuity **failure**：event detail jump acceptance 找不到 coverage 事件（LAB 默认 continuous 录制，motion 事件无 coverage 窗口） | https://github.com/slowalker-uhi/kanjia/actions/runs/51611752336 |
| integration（验收脚本 bcf6c96） | 51618493331 | bcf6c96 | success（wall=success，continuity=success） | https://github.com/slowalker-uhi/kanjia/actions/runs/51618493331 |
| 上一轮 integration | 51576526325 | 29c8040 | success（wall + continuity） | https://github.com/slowalker-uhi/kanjia/actions/runs/51576526325 |

**两次 wall 失败原因（如实记录，均为验收脚本假设问题，不是产品缺陷）**：

1. `51603612885`：`playback_ui_accept.py` 按日期 API 返回顺序取第一个镜头，CI 的 LAB 第一个是 HEVC 镜头；Playwright 自带 chromium 无 HEVC 解码器 → `video.readyState=0`，`playback advances` 判失败（`runs/r67/integ-wall-art/art.zip` 的 `playback-ui.json`：36 checks，唯一 FAIL，`v0:{t:0,rs:0}`）。修复 `5cbfdcc`：选第一个最新段 codec ∈ (h264, avc1, avc) 的镜头，`extra.lens_codec`。
2. `51609582250`：`playback_multi_accept.py` 的 4/6 路验收要求所有已录制 pane ready（HEVC pane 无解码器必 error），且 `focus via pane` 在 400ms `syncURLSoon` 防抖前读到旧 hash（旧 run 是竞态通过）。修复 `6526b49`：探测 `canPlayType` 得 `hevc_supported`，把无解码器的 HEVC pane 记为 `undecodable_hevc` 并允许其 error；聚焦检查等待 6s 并要求 `lens==target`、day/t/lenses 保持。

3. `51611752336`（continuity）：wall 已 success，continuity 的 `event_jump_accept.py --require-coverage` 失败——LAB 默认 `continuous` 录制，motion 事件没有 coverage 窗口（`event-jump.json`：`coverage: 0 / events: 216`）。修复 `bcf6c96`：新增 `scripts/testing/coverage_prepare.py`，在事件跳转验收前把一路已录制 H.264 镜头临时切到 `ai_targets` 并下发目标策略，等真实检测事件带 coverage，验收后用 `--restore` 恢复（`if: always()`）。本地 LAB 验证：prepare 5 次轮询（~25s）拿到 coverage 事件，`event_jump_accept.py --require-coverage` 15/15 通过，恢复成功。

本地复现：`docker build --build-arg VERSION=v0.36.91 --build-arg COMMIT=213f244 -t kanjia:lab .` 重建 LAB 镜像后，bundled chromium 跑 `playback_multi_accept.py` 55/55（`runs/r67/lab-playback-multi3.json`）、`playback_fail_accept.py` 37/37（`lab-playback-fail2.json`）、`playback_ui_accept.py` 36/36（`repro-ui2.json`）。

## 三、Release v0.36.91 资产（7 项，GitHub 实际 digest）

| 资产 | 大小 | sha256 |
| --- | --- | --- |
| `kanjia-image-v0.36.91.tar` | 215,071,232 B | `bc1a19c98edb9a21a35862f0ca30ccee9be2baf663c4c69998e7d74e1d96c739` |
| `kanjia-image-v0.36.91.tar.sha256` | 83 B | — |
| `kanjia-image-v0.36.91.manifest.json` | 900 B | digest `fca926d5…` |
| `kanjiad-linux-amd64` | 22,533,584 B | `50b23d0f99e9cc289f32ae38bed006734a8bc29ebd6684df5e3c0874bc37a2f0` |
| `kanjiad-linux-amd64.sha256` | 86 B | — |
| `kanjia-media-core-linux-amd64` | 1,026,336 B | `da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| `kanjia-media-core-linux-amd64.sha256` | 96 B | — |

- 发布：`publishedAt 2026-12-24T14:19:57Z`；manifest commit `213f244`；`in_image_binary` `aaee655d39bf283535255aab1531d68ceb444f78d5885cfcbc93b5d32303bb75`；`in_image_rust_helper` `da464fcb…e088f`；版本串 `kanjia v0.36.91 (213f244) linux/amd64 go1.26.12`。
- 生产镜像（`docker load` 后）：`sha256:f9ac31db8ee363ac2d2ffa0c5b2070ddef32559b1a4694d4aca97cec57be6820`，启动 2026-12-24T14:23:07Z，restarts 0，healthy。

## 四、关键代码变化（行号）

- `internal/httpapi/recording_days.go:114` `parseRecordingDaysScope(lensS, lensesS string) (string, []string, error)`：`lens` → `scope=lens`、`lenses=[lens]`；`lenses=` 去重保序；`lens`+`lenses` → `lenses` 优先；空串 → `all`；`:126` `len(lenses) > recordingDaysMaxLenses(64)` → 400。
- `internal/store/recording_days.go:101` `recordingDaysChunkDays = 31`、`:105` `recordingDaysChunkRowCap = 50000`、`:184` `func (s *Store) RecordingDays(ctx, q)`：31 天一块有界 span 查询（`LIMIT cap+1`），Go 侧按本地午夜切天；`:164` 块内超 cap 回退逐日 `SegmentDayCounts`。
- `internal/httpapi/handlers_cameras.go:410` `Name: fmt.Sprintf("%s 镜头%d", p.Name, ch)`（原为双重编码的 `"%s 闀滃ご%d"`）。
- `internal/web/dist/assets/js/views/playback.js:1300` `daysScopeLabel()`（当前镜头/已选镜头/全部可回放镜头）；`:1334` 错误态 `#wsDaysRetry`；`:1330/:1362-1368` `daysFocusPending` 焦点恢复；`:1436` `loadDays({append, before})` 保留旧日期条。
- `internal/web/dist/assets/js/views/events.js:1149` `jumpRaw(e, at)`，`:1155` `const anchor = at > 0 ? at : e.start_ms;` 存档来源用锚点。
- `internal/web/dist/assets/css/app.css:1430` `.daystrip #wsDaysRetry`；`:1434` `:root[data-theme="light"] .sync-pane figcaption{background:var(--surface-2);color:var(--dim)}`（对比度 1.03→15.37）。
- `scripts/testing/playback_ui_accept.py`（改 194 行）：`--state`/`--shots-dir`/`diag`；选 h264 镜头；第 6 步用已索引段 `start+5s`；第 11 节有 coverage 事件则真跳转。
- `scripts/testing/playback_fail_accept.py`（新 433 行）：拦截 `/api/recordings/days` 500 → 错误态+重试 → 恢复；浅色对比度；1440/390/320 截图。
- `scripts/testing/playback_multi_accept.py`（新 697 行）：4/6 路网格、聚焦、密度、单/多、1440/1024/390/320、overflow、`canPlayType` HEVC 探测与 `undecodable_hevc`、聚焦后 hash `lens==target`。
- `scripts/testing/event_jump_accept.py`（新）+ `event_jump_rules.py`（新）：body/pre 跳转、无 coverage 不显示按钮、快速开关不残留、直接 URL 清空来源；`scripts/testing/events_lab_accept.py` 增 `jump` 候选块。
- `.github/workflows/integration.yml`：wall 增加 playback UI（`playback_ui_accept.py`）、日期失败（`playback_fail_accept.py`）、多镜头（`playback_multi_accept.py`）三步与对应 artifact；continuity 在 events 后增加 `event_jump_accept.py --require-coverage`。
- Rust：`crates/kanjia-media-core` 未改，协议 3 保持；本轮无 Rust 迁移。

## 五、与上一轮及文档提交的 compare

- `v0.36.90...v0.36.91`：ahead 9，29 文件（GitHub compare 实际返回）。
- 自 R66 文档提交 `a194829` 起：19 文件 +3282/−96（产品代码/前端 9 文件，测试/验收脚本 6，workflow 1，文档 3）。
- 文档提交：7edfec52c7f3e47fc9ddeee138ba3bcaf924af8d（CI 51624349379）。