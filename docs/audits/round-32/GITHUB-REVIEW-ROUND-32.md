# GitHub 源码复审 · Round 32

采样时间（UTC）：2026-12-16T02:58:41Z　复审对象：`slowalker-uhi/kanjia`　访问方式：**GITHUB_DIRECT_REVIEW（仓库公开）+ SOURCE_SNAPSHOT_REVIEW（本目录 `CODE-REVIEW-PACK-ROUND-32.zip`）**

---

## 一、远端与生产对账

| 项 | 值 |
|---|---|
| 仓库 | `slowalker-uhi/kanjia`，默认分支 `main`，public，`pushedAt` 2026-12-16T02:39:29Z，`diskUsage` 3455 KB |
| 远端 `main` HEAD | `6f41fc09a7e18d314d98765f1e8ab5402bfa21c4`（与本地 HEAD 一致；文档提交在复审采样之后） |
| 比较基线 | `38acc6e6a277fa0e4dab7943cd8eb4133975566a..6f41fc0`（2 commits，9 files，+399/-119） |
| 生产 | `v0.36.40`（`6f41fc0`），容器镜像 `sha256:089bc31185f2906ccadf43d3d9b7535f768e9a181a56c77062b40dc72b2ab0c7`，`kanjia v0.36.40 (6f41fc0) linux/amd64 go1.26.12`，healthy，restarts=0 |
| 上一版本 | `v0.36.39`（`f4c0982`），镜像 `sha256:ab1965ce…02c7`，保留用于回滚 |
| 最新 Release | `v0.36.40`，published 2026-12-16T02:42:10Z，非草稿/非预发布，target `main` |
| 相关 CI/Release run | `49703413226`（ci，main `6f41fc0`）success；`49703419337`（release，tag `v0.36.40`，linux-amd64/image/publish 三 job）success；`49694347700`（ci，38acc6e）success；`49691410485`（ci，8b2fd74）success；`49683831984`（integration，f782b45）success |

## 二、本轮提交（base → head）

| commit | 说明 | 文件 |
|---|---|---|
| `6bb4ebe` | `revert(decode): isolate unverified B-frame keyframe gate` | `internal/decode/decode.go`（+8/-29）、`internal/decode/write_test.go`（+1/-47）；恢复 `8b2fd74` 之前行为，保留 `f782b45` 探针测试 |
| `6f41fc0` | `feat(ui): event-to-playback round trip with accurate seek and return context` | `CHANGELOG.md` +12、`docs/release-notes-v0.36.40.md` +20、`docs/ui-feature-map.md` +7/-2、`internal/web/dist/assets/css/app.css` +28、`internal/web/dist/assets/js/evctx.js` +83（新）、`views/events.js` +110/-31、`views/playback.js` +130/-10 |

diff stat 与完整 patch 在包内 `diffs/round-32.stat`、`diffs/round-32.patch`（40,106 B）。

## 三、复审包内容（`CODE-REVIEW-PACK-ROUND-32.zip`，2,040,884 B，23 条目）

| 路径 | 说明 |
|---|---|
| `README.md` | 包说明（采样、范围、如何校验） |
| `manifest.json` | 每个条目的 sha256/bytes（校验清单） |
| `meta/repo.json` | `gh repo view` 元数据（脱敏后） |
| `meta/release-v0.36.40.json` | Release 元数据（tag/commit/published/assets 名与大小/digest） |
| `meta/runs.json` | 最近 12 次 workflow run（id/name/event/headSha/conclusion） |
| `meta/commits.json` | 2 个 commit 元数据 + 9 个文件 patch（含 diff） |
| `diffs/round-32.patch` / `.stat` | `git diff 38acc6e..6f41fc0` 全量 patch 与 stat |
| `source/…` | 关键文件原文（6f41fc0）：`internal/web/dist/assets/js/views/playback.js`、`events.js`、`evctx.js`、`ui.js`、`router.js`、`api.js`、`player.js`、`timeline.js`、`store.js`、`internal/decode/decode.go`、`internal/decode/write_test.go`、`internal/web/dist/assets/css/app.css`、`CHANGELOG.md`、`docs/ui-feature-map.md` |
| `snapshot/kanjia-6f41fc0-source.zip` | `git archive` 的 tracked 源码快照（`cmd internal scripts docs AGENTS.md CHANGELOG.md go.mod go.sum Dockerfile docker-compose.yml .github`），不含 `.git`、`runs/`、截图包、数据库、日志、配置或凭据 |

校验：包内 `manifest.json` 逐文件 sha256/bytes；ZIP CRC 测试通过；所有条目实际存在。复审包不含真实人脸/画面/Token/口令/内网地址/宿主名；Release 与 run 元数据来自 GitHub API，仓库本身公开。

## 四、Release 资产（v0.36.40）

| 资产 | 大小 (B) | sha256 |
|---|---|---|
| `kanjia-image-v0.36.40.manifest.json` | 620 | `d89797c42ceca994b9223874717a83a43b4ce5325e0d4efd25282bc852699442` |
| `kanjia-image-v0.36.40.tar` | 216,764,928 | `0db9cce3714e452cfa9ddadcf2a1b944089b2174e0139130ac5b6999d03a9a23` |
| `kanjia-image-v0.36.40.tar.sha256` | 83 | `f658d3749f556e1654f74a78af1b817876dac4638ef4e04cffb2e4dd5c409f8b` |
| `kanjiad-linux-amd64` | 21,110,448 | `e221526d8a1cc79711c213d25d51361905ff592c488a6897ab1914e9a01c3a67` |
| `kanjiad-linux-amd64.sha256` | 86 | `38b72b286871ca1a27e50a060d292dc84db0c21e6c230ad74c58173bdb18625e` |

manifest 内身份：runner image id `sha256:b934a207b3b8b0f6d3e066e4f09eb51a50b5bf4c3a76e9bdb7ab69e9ae6592f5`；`version kanjia v0.36.40 (6f41fc0) linux/amd64 go1.26.12`；`in_image_binary` `fd3d6ee6b618b3ea057f3a316b6a2d49bee787793f7c07a88b8256a2d97bb21b`（与生产容器内 `/opt/kanjia/kanjiad` 一致）；本地下载核对 `.sha256` 一致。

## 五、文档/发布说明变化

- `CHANGELOG.md`：新增 `## v0.36.40 — 2026-12-16`（12 行）。
- `docs/release-notes-v0.36.40.md`：新建（20 行），标题「v0.36.40 — 从事件跳到事件发生那一刻的录像，返回时列表还在原处」。
- `docs/ui-feature-map.md`：头部版本更新为 v0.36.40；4.3 回放新增 3 行（事件进入回放/定位事件时刻与无录像说明/窄屏回放）；4.5 事件更新 SSE 与新事件提示、事件→回放→返回、返回后保留筛选/已加载页/滚动位置（+7/-2）。

## 六、复审结论与后续

- 本轮产品代码改动集中在原生 ES 模块前端（无打包器、无新依赖），后端仅回滚一处未验证解码门控；`go.mod/go.sum` 未变。
- 复审可确认：回放定位用 `event.start_ms`；返回上下文仅存在 per-tab sessionStorage（有界、只存标识与数字，不写 URL/服务端/日志，参数不匹配即失效）；SSE 新事件不直接改列表；B 帧修复不随 v0.36.40 发布。
- 待外部审查关注点：概览提示条数据源/去重（KJ-UI-R32-001，OPEN）；冷启动转码 seek 延迟（KJ-UI-R32-004，OPEN）；无录像分类依赖 stats/当日段推断，非服务端权威错误码。
