# GitHub 源码复审 · Round 33

采样时间（UTC）：2026-12-16T13:41:44Z　复审对象：`slowalker-uhi/kanjia`　访问方式：**GITHUB_DIRECT_REVIEW（仓库公开）+ SOURCE_SNAPSHOT_REVIEW（本目录 `CODE-REVIEW-PACK-ROUND-33.zip`）**

---

## 一、远端与生产对账

| 项 | 值 |
|---|---|
| 仓库 | `slowalker-uhi/kanjia`，默认分支 `main`，public，`pushedAt` 2026-12-16T13:14:35Z，`diskUsage` 3585 KB |
| 远端 `main` HEAD | `1a7a8a45ea8ee800a3e3877182a23e7f94eab9bd`（与本地 HEAD 一致） |
| 比较基线（Round 33） | `d7c41ad..1a7a8a4`（2 commits，11 文件） |
| 比较基线（v0.36.40 之后） | `6f41fc0..1a7a8a4`（3 commits） |
| 生产 | `v0.36.42`（`1a7a8a4`），镜像 `sha256:52f9b50f695ac2b7a6f9e9c9e9d8438fa876d9c8e1742649d0aff96a6a059904`，`kanjia v0.36.42 (1a7a8a4) linux/amd64 go1.26.12`，healthy，restarts=0，Started 2026-12-16T13:21:48Z |
| 上一版本 / 回滚 | `v0.36.41`（`3dadfcf`），镜像 `sha256:b09f9ea4e89287ae1242e56c7d13551aaf7e82ca413bd283a32762c83840d6f3`，保留 |
| 最新 Release | `v0.36.42`，published 2026-12-16T13:17:32Z，非草稿/非预发布，target `main`；`v0.36.41` published 2026-12-16T12:00:51Z |
| 相关 CI/Release run | `49805185360`（ci main 1a7a8a4）success；`49805194114`（release v0.36.42）success；`49791035629`（ci 3dadfcf）success；`49791043312`（release v0.36.41）success；`49709136120`（ci d7c41ad）success；`49703419337`（release v0.36.40）success |

## 二、本轮提交（`d7c41ad..1a7a8a4`）

| commit | 说明 | 文件 |
|---|---|---|
| `3dadfcf` | `feat(playback): target-first loading, cancel stale requests, honest locate states` | `CHANGELOG.md`、`docs/release-notes-v0.36.41.md`、`docs/ui-feature-map.md`、`internal/httpapi/media.go`、`internal/httpapi/media_test.go`（新）、`internal/web/dist/assets/js/evctx.js`、`main.js`、`player.js`、`router.js`、`views/events.js`、`views/playback.js` |
| `1a7a8a4` | `fix(playback): start playback after a lens switch when the element has no src attribute` | `CHANGELOG.md`、`docs/release-notes-v0.36.42.md`（新）、`docs/ui-feature-map.md`、`views/playback.js` |

文件改动量（`d7c41ad..HEAD`）：`CHANGELOG.md` +19、`docs/release-notes-v0.36.41.md` +29、`docs/release-notes-v0.36.42.md` +13、`docs/ui-feature-map.md` +7/-2、`internal/httpapi/media.go` +9、`internal/httpapi/media_test.go` +31（新）、`internal/web/dist/assets/js/evctx.js` +91/-30、`main.js` +4、`player.js` +23/-4、`router.js` +15/-1、`views/events.js` +150/-44、`views/playback.js` +302/-82。

diff stat 与完整 patch 在包内 `diffs/round-33.stat`、`diffs/round-33.patch`、`diffs/since-v0.36.40.patch`。

## 三、复审包内容（`CODE-REVIEW-PACK-ROUND-33.zip`，2,114,468 B，34 条目）

| 路径 | 说明 |
|---|---|
| `README.md` | 包说明（采样、范围、如何校验） |
| `manifest.json` | 每个条目的 sha256/bytes（校验清单） |
| `meta/repo.json` | `gh repo view` 元数据 |
| `meta/release-v0.36.42.json` | Release 元数据（tag/commit/published/assets 名与大小/digest/body） |
| `meta/runs.json` | 最近 workflow run（id/name/event/headSha/conclusion） |
| `meta/tags.json` | tag 列表 |
| `meta/compare-round-33.json` / `meta/compare-since-v0.36.40.json` | 比较基线元数据 |
| `diffs/round-33.patch` / `.stat` | `git diff d7c41ad..1a7a8a4` 全量 patch 与 stat |
| `diffs/since-v0.36.40.patch` | `git diff 6f41fc0..1a7a8a4` 全量 patch（不含 `docs/audits` 历史材料） |
| `source/…` | 改动与上下文文件原文（1a7a8a4）：`internal/httpapi/media.go`、`media_test.go`、`internal/runtime/strips.go`、`transcode.go`、前端 `api.js`、`evctx.js`、`lensstate.js`、`main.js`、`player.js`、`router.js`、`ui.js`、`views/{cameras,events,live,ops,overview,playback,settings}.js`、`CHANGELOG.md`、`docs/release-notes-v0.36.41.md`、`docs/release-notes-v0.36.42.md`、`docs/ui-feature-map.md` |
| `snapshot/kanjia-1a7a8a4-source.zip` | `git archive` tracked 源码快照（cmd/internal/scripts/docs 等，含 README、AGENTS.md、CHANGELOG、release notes、ui-feature-map、5 个 workflow 与 207 个测试文件；**排除 docs/audits 历史审计材料**，共 854 条目），不含 `.git`、`runs/`、截图包、数据库、日志、配置或凭据 |

校验：包内 `manifest.json` 逐文件 sha256/bytes；ZIP CRC 测试通过；所有条目实际存在；包内文本扫描无真实 lens id、无 `t=` 令牌。上一轮（R32）快照缺 README/AGENTS/CHANGELOG/release notes/workflows/tests 且含 R31 历史报告，本轮已修正。

## 四、Release 资产（v0.36.42）

| 资产 | 大小 (B) | sha256 |
|---|---|---|
| `kanjia-image-v0.36.42.manifest.json` | 620 | `c022b8b25c9858f98ea2f6e70d4ab743c6ddf470e46a54f8df3a7ac4f0a7afa7` |
| `kanjia-image-v0.36.42.tar` | 216,769,536 | `2e143fcc3a87c35ab4cf57c26de53251f2caea29c524dbcc36fa52d53eda1b79` |
| `kanjia-image-v0.36.42.tar.sha256` | 83 | `3b0ad3aba30b01df2249bff8df3fba75550fa06fba294a564d480191713595ff` |
| `kanjiad-linux-amd64` | 21,126,832 | `0981d005c2ad1410e8443a696efa2e4f7bba3ad2e63942df24833dc7fd731759` |
| `kanjiad-linux-amd64.sha256` | 86 | `4eeb8fa4a865d97e553f28ed78b796bacf141eba134315fcc763181a5e7f9ce3` |

manifest 内身份：`version kanjia v0.36.42 (1a7a8a4) linux/amd64 go1.26.12`；`in_image_binary` `2b4e7bbb5ea526972747851af59622e888aa59a45019bd07b41ec1c0d89b2cf1`（与生产容器内二进制一致）；本地下载核对 `.sha256` 一致。v0.36.41 资产：manifest `ca1a074f…`、tar `33838276…`（216,770,048 B）、kanjiad `ff206f25…`（21,126,832 B）。

## 五、文档/发布说明变化

- `CHANGELOG.md`：新增 `## v0.36.41 — 2026-12-16` 与 `## v0.36.42 — 2026-12-16` 两条。
- `docs/release-notes-v0.36.41.md`、`docs/release-notes-v0.36.42.md`：新建。
- `docs/ui-feature-map.md`：版本更新为 v0.36.42；4.3 回放新增 target-first、定位状态与无录像说明（准确版）、窄屏回放等行；4.5 事件更新 SSE/锚点/上下文行。

## 六、复审结论与后续

- 本轮改动集中在原生 ES 模块前端（无打包器、无新依赖）与 `media.go` 一处存在性检查；`go.mod/go.sum` 未变。
- 可确认：目标优先（有来源事件时不先预加载首段、不先请求缩略图带；目标首帧后 600 ms 才补 strip 与下一段预载）；`router.js` 世代/AbortController 取消旧视图；`player.js` epoch 防过期 play rejection 回调；`evctx.js` 账号绑定 + 30 分钟 TTL + 有界字段；事件列表固定时间窗、SSE 上限、锚点恢复；`media.go` 转码前检查文件存在。
- 待关注：概览提示合并（KJ-UI-R33-006 OPEN）；冷启动 HEVC 转码 seek 首帧 >25s（KJ-UI-R33-009 OBSERVING）；R31「相机页全绿在线」表述按 R33 复核记录为 NOT_REPRODUCED/OBSERVING（R32 为 DISPROVED）；权限/无录像分类在生产未实测（LAB + 单测）。
