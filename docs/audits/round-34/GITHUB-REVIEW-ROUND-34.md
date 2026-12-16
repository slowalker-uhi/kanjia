# GitHub 源码复审 · Round 34

采样时间（UTC）：2026-12-17T01:30Z 前后　复审对象：`slowalker-uhi/kanjia`　访问方式：**GITHUB_DIRECT_REVIEW（仓库公开）+ SOURCE_SNAPSHOT_REVIEW（本目录 `CODE-REVIEW-PACK-ROUND-34.zip`）**

---

## 一、远端与生产对账

| 项 | 值 |
|---|---|
| 仓库 | `slowalker-uhi/kanjia`，默认分支 `main`，public，`pushedAt` 2026-12-16T17:16:39Z，`diskUsage` 3703 KB |
| 远端 `main` HEAD | `ccf3676255b857ae76a05ac22550ec58c65c97d7`（与本地 HEAD 一致） |
| 比较基线（Round 34） | `fad311a..ccf3676`（1 commit，19 文件） |
| 比较基线（v0.36.42 之后） | `1a7a8a4..ccf3676`（4 commits，40 文件；含 Round 33 合并文档的提交） |
| 生产 | `v0.36.43`（`ccf3676`），镜像 `sha256:bf0a3483a57fd2217523ce923e2534a0776232993aa429db303554cca42e3756`，healthy，restarts=0，Started 2026-12-16T17:21:08Z |
| 上一版本 / 回滚 | `v0.36.42`（`1a7a8a4`），镜像 `sha256:52f9b50f695ac2b7a6f9e9c9e9d8438fa876d9c8e1742649d0aff96a6a059904`，保留 |
| 最新 Release | `v0.36.43`，published 2026-12-16T17:19:17Z，非草稿/非预发布，target `main` |
| 相关 CI/Release run | `49856958441`（ci main `ccf3676`）success；`49856970061`（release v0.36.43）success；`49816423921`（ci `fad311a`）success；`49805194114`（release v0.36.42）success；`49805185360`（ci `1a7a8a4`）success |

## 二、本轮提交（`fad311a..ccf3676`）

| commit | 说明 | 文件 |
|---|---|---|
| `ccf3676` | `feat(recording): AI target recording mode (ai_targets) with pre/post roll, fallback and UI` | `CHANGELOG.md`、`docs/release-notes-v0.36.43.md`（新）、`docs/ui-feature-map.md`、`internal/config/config.go`、`internal/config/ai_targets_test.go`（新）、`internal/httpapi/handlers_cameras.go`、`handlers_settings.go`、`lens_record_test.go`、`settings_patch_test.go`、`storage.go`、`internal/recorder/recorder.go`、`internal/recorder/ai_targets_test.go`（新）、`internal/runtime/ai.go`、`internal/runtime/runtime.go`、`internal/runtime/ai_targets_test.go`（新）、`internal/web/dist/assets/css/app.css`、`internal/web/dist/assets/js/views/{cameras,events,settings}.js` |

文件改动量（`fad311a..HEAD`）：19 文件，+1248 / -50。diff stat 与完整 patch 在包内 `diffs/round-34.stat`、`diffs/round-34.patch`、`diffs/since-v0.36.42.patch`。

## 三、复审包内容（`CODE-REVIEW-PACK-ROUND-34.zip`，2,159,832 B，32 条目）

| 路径 | 说明 |
|---|---|
| `README.md` | 包说明（采样、范围、如何校验） |
| `manifest.json` | 每个条目的 sha256/bytes（校验清单） |
| `meta/repo.json` | `gh repo view` 元数据 |
| `meta/release-v0.36.43.json` | Release 元数据（tag/commit/published/assets 名与大小/digest） |
| `meta/runs.json` | 最近 workflow run |
| `meta/tags.json` | tag 列表 |
| `meta/compare-round-34.json` / `meta/compare-since-v0.36.42.json` | 比较基线元数据 |
| `diffs/round-34.patch` / `.stat` | `git diff fad311a..ccf3676` 全量 patch 与 stat |
| `diffs/since-v0.36.42.patch` | `git diff 1a7a8a4..ccf3676` 全量 patch（不含 `docs/audits` 历史材料） |
| `source/…` | 改动与上下文文件原文（ccf3676），含配置、录像器、运行时、HTTP 处理器、前端三视图与文档 |
| `snapshot/kanjia-ccf3676-source.zip` | `git archive` tracked 源码快照（含 README、AGENTS.md、CHANGELOG、release notes、ui-feature-map、workflow 与测试；**排除 docs/audits 历史审计材料**），不含 `.git`、`runs/`、截图包、数据库、日志、配置或凭据 |

校验：包内 `manifest.json` 逐文件 sha256/bytes；ZIP CRC 测试通过；所有条目实际存在；包内文本扫描无真实 lens id、无 `t=` 令牌。

## 四、Release 资产（v0.36.43）

| 资产 | 大小 (B) | sha256 |
|---|---|---|
| `kanjia-image-v0.36.43.manifest.json` | 620 | `564eef0a1d731258d022057ce78b9cacdff68b0de419374512abea9789aa295e` |
| `kanjia-image-v0.36.43.tar` | 216,780,800 | `3438c854c582e626fd066d4ce3f0b0151f8715baf139b1d5a5972034874f0ec6` |
| `kanjia-image-v0.36.43.tar.sha256` | 83 | `1840a0a3de24758a5d1a3f9c9a7c6673e03f6161393474811af90c6fce9b5591` |
| `kanjiad-linux-amd64` | 21,159,600 | `8b3f75933fb31b2cd7f016f91d73a0de400b09e513dd6d60bbc574c24ac2cfba` |
| `kanjiad-linux-amd64.sha256` | 86 | `110cfec72d43291e5ee1e41567b4f6af425030977ae354d9f37f00be6e730604` |

manifest 内身份：`version kanjia v0.36.43 (ccf3676) linux/amd64 go1.26.12`；`in_image_binary` `1b27543d25567a5ef2ea23ca9b2b2717f30bd276b1664fbbde69121cd0079ea3`（与生产容器内二进制一致）；`runner_image_id` `sha256:11805fe3268df2361438f6bacf4f7f86a5cb28dc1c5ba9ef1e7a3e852cb98e67`。本地下载核对 `.sha256` 一致。

## 五、文档/发布说明变化

- `CHANGELOG.md`：新增 `## v0.36.43 — 2026-12-17` 一条。
- `docs/release-notes-v0.36.43.md`：新建（模式、预录/收尾、回退、界面、验证）。
- `docs/ui-feature-map.md`：版本更新为 v0.36.43，截图指向 `docs/audits/round-34/`；新增事件卡片时长/可回放行、相机页「每镜头录像模式」「录像状态与最近触发」行，扩展「录像与存储」设置行。

## 六、复审结论与后续

- 本轮改动集中在后端配置/录像器/运行时/HTTP 与原生 ES 模块前端三视图；`go.mod/go.sum` 未变，无新依赖，无打包器。
- 可确认（源码 + 单测 + LAB）：`ai_targets` 为一级录像模式（配置默认/校验/持久化/API/状态）；`motionLoop` 的像素运动只调用 `NoteMotion`，`ai_targets` 的布防只由 `recordAIEvent` 里经 2 次确认轨迹的 `targetKindOf` 调 `NoteTarget`；预录保留关键帧与参数集、从关键帧起写；收尾期间新目标重置计时；长活动按 600 秒关键帧轮换；AI 不健康时 `RecordModeState` 给出 `fallback` 并回退到 motion（可关闭），恢复后 5 秒巡检自动回到 `ai_targets`。
- 限制：AI 可用但无目标命中不视为故障；B 帧/未确认瞬态目标不触发（设计如此）；LAB 镜像无 ONNX 模型，真实 AI 触发只在生产观察窗口尝试，夜间窗口未出现目标（KJ-R34-003 OBSERVING）。
- 待关注（历史沿用）：KJ-UI-R33-006 概览提示合并 OPEN；KJ-UI-R33-009 冷启动 HEVC seek OBSERVING；KJ-AI-R29-002 B 帧 H.264 INVESTIGATING；KJ-R14-003 导出混合音轨 OPEN。
