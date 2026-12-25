# GitHub 审阅 — Round 68

- 审阅时间：2026-12-25（Asia/Shanghai）；开工基线 2026-12-25T00:37Z 前后
- 仓库：`https://github.com/slowalker-uhi/kanjia`（public，default branch `main`）
- 开工基线：`HEAD = origin/main = 55b7fbc`（`docs: record round 67 docs commit and CI run`）；上一 tag `v0.36.91`（`213f244`）；生产运行 `v0.36.91`（`213f244`，镜像 `sha256:f9ac31db…`），与 GitHub tag 一致。
- 收尾：产品 tag `v0.36.93` → `e499b0ac1506f9ab114b052b7eb8653d64adb945`；`HEAD = origin/main = 0f6291d`（文档提交 `d7878907083907d66ebc42e96ab43887894fdc30` 另计）；生产运行 v0.36.93（`e499b0a`）。

## 一、本轮提交（旧 → 新，均已 push）

| SHA | 类型 | 标题 |
| --- | --- | --- |
| 5b8ae04 | fix(product) | fix(events): request id and not-found diagnostics for the event detail API |
| 3666395 | feat(product) | feat(playback): live tail state and HEVC capability gate in the playback workspace |
| 16c4bc9 | fix(product) | fix(events): bounded one-time retry for event detail 404 with request id |
| 589e1b7 | test | test(ui): live tail, HEVC capability and event retry acceptance |
| 61bfa0d | docs（tag v0.36.92） | docs: round 68 changelog, readme version, feature map |
| e499b0a | fix(product)（tag v0.36.93） | fix(playback): show seconds in the live tail segment range |
| accbff8 | test/CI | test(integration): run the event detail retry acceptance in the wall job |
| aafc22b | test | test(ui): re-read the segment list after the live tail jump |
| 09dd8a3 | test | test(ui): count only the target event detail reads in the retry acceptance |
| 0f6291d | test | test(ui): keep the list pending poll out of the event retry request count |

- 全部使用 Conventional Commits；product / test / CI / docs 分开提交。
- `55b7fbc..HEAD`：20 文件，+885 / −28（`git diff --stat`）。
- integration 首跑 51704465864（09dd8a3）wall failure：`event detail retry acceptance` 的「重试 sends the read again」计到 5 次请求（期望 4）。原因是事件列表 `pollTick` 每 2.5s 读一次仍待轮询的同一事件详情 URL（`events.js:51 THUMB_POLL_MS`）。修（0f6291d）：验收运行时把列表回答里的 `thumb_state`/`clip_state` 置为终态，列表不再轮询，只计详情读取。

## 二、compare 与 tag

- `v0.36.91...v0.36.92`：见 `runs/r68/meta/gh-meta.json`（`compare_92_93` 为 `v0.36.92...v0.36.93`：ahead_by 1，CHANGELOG/README/playback.js，+4/−0、+1/−1、+1/−1）。
- `v0.36.91...v0.36.93`：32 文件，+5995 / −2544（含 v0.36.92 引入的整个 Round 68 前端/后端/脚本改动）。
- tags：`v0.36.93`（e499b0a）、`v0.36.92`（61bfa0d）、`v0.36.91`（213f244）…

## 三、Release 资产（v0.36.93，publishedAt 2026-12-25T01:34:28Z，7 资产）

| 资产 | 大小 | SHA256 |
| --- | --- | --- |
| kanjia-image-v0.36.93.manifest.json | 900 | `sha256:83a033f4c0f9338aadd15dd0513101704bb93d47f3011d9f1ac4eea171baca25` |
| kanjia-image-v0.36.93.tar | 215,078,400 | `sha256:f5109ca64981ab85a05410fa0fae8597ff6a260ec161dd62a1e963e9ee34e912` |
| kanjia-image-v0.36.93.tar.sha256 | 83 | `sha256:a45bdda3efc9ee5f293f56b221c581d2160024cbbabee83286df952792a603b2` |
| kanjia-media-core-linux-amd64 | 1,026,336 | `sha256:da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| kanjia-media-core-linux-amd64.sha256 | 96 | — |
| kanjiad-linux-amd64 | 22,549,968 | `sha256:98447e6d0f983ac3fd48ca16f3e6c9d171c130b084a21a306fa53a55666f8670` |
| kanjiad-linux-amd64.sha256 | 86 | `sha256:59cae2b7…` |

- manifest：`commit e499b0ac1506f9ab114b052b7eb8653d64adb945`，`identity.version "kanjia v0.36.93 (e499b0a) linux/amd64 go1.26.12"`，`in_image_binary 1e4ee0255cc6dc0ba5720e009678f94e8ad137c0afddcd9d818bf8475ddae02b`。
- 生产镜像 `sha256:5f382f8b8396924e397ac9a3a8a55be5109cdebfda3faf24ea2155fe3a2df652`（部署时 docker load 后 inspect）；部署后 guard 校验 `/opt/kanjia/kanjiad` 的 sha256 = `1e4ee025…`（与 manifest 的 in_image_binary 一致）。
- Release v0.36.92（61bfa0d，run 51701041838 success）：7 资产（tar 215,077,888 B `sha256:63daee8ced84cd4cf7595c0df01d66273368c335177c1756887a0d7ff3177b8a`；in_image_binary `a88b8825…c69d`）。

## 四、CI / Release / Integration

| 项 | run | SHA | 结论 |
| --- | --- | --- | --- |
| CI（v0.36.92） | 51701037429 | 61bfa0d | success |
| Release v0.36.92 | 51701041838 | 61bfa0d | success |
| CI（v0.36.93） | 51702234471 | e499b0a | success |
| Release v0.36.93 | 51702239688 | e499b0a | success |
| CI | 51702824396 | accbff8 | success |
| CI | 51703694512 | aafc22b | success |
| CI | 51704161584 | 09dd8a3 | success |
| CI | 51706914672 | 0f6291d | success |
| Integration | 51704465864 | 09dd8a3 | failure（wall：event detail retry acceptance requests=5≠4，列表待轮询事件读同一 URL 被计数；continuity cancelled） |
| Integration | 51706914651 | 0f6291d | success（wall=success，continuity=success） |

- 上一轮（R67）尾部：CI 51626098055（55b7fbc）success；integration 51618493331（bcf6c96）success。
- Actions 说明（任务书 §8）：`go test ./...`、`-race`、Rust tests、JS syntax/encoding、Docker build、integration wall/continuity、Playwright LAB 验收都在 GitHub-hosted runner 跑；`integration.yml` wall job 本轮新增 `event detail retry acceptance` 步骤（`scripts/testing/event_detail_retry_accept.py --base http://127.0.0.1:18780 --out event-retry.json --shots-dir event-retry-shots`），artifact `integration-wall` 增 `event-retry.json` 与 `event-retry-shots/`；continuity job 沿用 R67 的 `coverage_prepare.py`（临时切 ai_targets 造真实 coverage 事件，结束后恢复）与 events LAB 20 分钟。未新增 self-hosted runner；workflow 不含生产凭据。

## 五、文档与版本一致性核对

- `README.md:5` 当前版本 `v0.36.93`；README 回放说明已含单/多镜头共用页面、日期只显示有录像日期、段数、live tail 状态、HEVC 限制（R67/R68 更新）。
- `CHANGELOG.md` 顶部 `## v0.36.93`（live tail 时段带秒）与 `## v0.36.92`（新增 live tail / HEVC 提示 / 404 一次重试 / X-Request-Id；修复默认画质 0；变更状态词表与 undecodable_hevc）。
- `docs/ui-feature-map.md` 末尾 Round 68 表（3 行）。
- 版本号/commit/tag/镜像 digest：`/api/version`（生产）=`v0.36.93 / e499b0a`；镜像内 binary sha = manifest in_image_binary；tag `v0.36.93` → e499b0a。
- 部署文档沿用 `docs/production-runbook.md`（未改）。

## 六、用户可感知变化（Release notes 对应）

1. 回放「已到录像末尾」状态、最后一段时段（带秒）、「回到最后一段」「刷新新段」按钮。
2. HEVC 编码不支持提示与「改用 720p 转码播放」；直接打开回放页默认画质不再变成原画。
3. 事件详情 404 自动重试一次，仍失败显示「事件暂时不可用，请稍后重试」+「重试」+ 请求 id；响应带 `X-Request-Id`。

## 七、已知未解决

- 事件详情偶发 404 根因（KJ-R67-007 / KJ-R68-008，OBSERVING）。
- 客户端取消请求导致 `/api/persons` 500 ERROR（KJ-R65-011，OPEN）。
- 事件刚创建时 raw 快照 none（KJ-R65-012，OPEN）。
- HEVC「编码不支持」状态只在 LAB 验证（NOT_PROD_VERIFIED）。
- 生产 `record_mode=ai_targets` 下 30–100s 空隙（KJ-R65-009，待所有者确认）。

文档提交：`d7878907083907d66ebc42e96ab43887894fdc30`；docs CI：`51711010782`。
