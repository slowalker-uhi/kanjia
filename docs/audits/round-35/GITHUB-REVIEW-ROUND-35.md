# GitHub 源码复审 · Round 35

采样时间（UTC）：2026-12-17T03:22:23Z　复审对象：`slowalker-uhi/kanjia`　访问方式：**GITHUB_DIRECT_REVIEW（仓库公开，经 GitHub API 直接读取仓库、提交、Release、workflow run、tag 与 compare 元数据）+ SOURCE_SNAPSHOT_REVIEW（本目录 `CODE-REVIEW-PACK-ROUND-35.zip`，固定提交 `d183cb3` 源码快照）**

---

## 一、远端与生产对账

| 项 | 值 |
|---|---|
| 仓库 | `slowalker-uhi/kanjia`，默认分支 `main`，public，`pushedAt` 2026-12-17T03:10:36Z，`diskUsage` 3842 KB |
| 远端 `main` HEAD | `d183cb34407875514fe7ade3a11f5dd77be85e59`（与本地 HEAD、tag `v0.36.44` 一致） |
| 比较基线（Round 35） | `ccf3676..d183cb3`（1 commit，25 文件，+1666 / -187） |
| 比较基线（v0.36.43 之后） | `ccf3676..d183cb3`（2 commits，36 文件，+4613 / -2423；含 Round 34 合并文档提交 `d3880d9`） |
| 生产 | `v0.36.44`（`d183cb3`），镜像 `sha256:2600ec51b62a7ec84ffbac7d106e8f1ced3434bea1b35325043a42b2abec9c87`，healthy，restarts=0，Started 2026-12-17T03:15:49Z |
| 上一版本 / 回滚 | `v0.36.43`（`ccf3676`），镜像 `sha256:bf0a3483a57fd2217523ce923e2534a0776232993aa429db303554cca42e3756`，保留 |
| 最新 Release | `v0.36.44`，published 2026-12-17T03:13:22Z，非草稿/非预发布，target `main` |
| 相关 CI/Release run | `49965392452`（ci main `d183cb3`）success 2026-12-17T03:14:33Z；`49965398864`（release v0.36.44）success 2026-12-17T03:13:25Z；历史 `49863040230`（R34 docs ci）、`49856958441`（ci v0.36.43）、`49856970061`（release v0.36.43）success |

## 二、本轮提交（`ccf3676..d183cb3`）

| commit | 说明 | 文件 |
|---|---|---|
| `d183cb3` | `fix(recording): reliable AI target pre-roll, health/fallback, unified state and event media coverage (Round 35)` | 25 文件：`CHANGELOG.md`、`docs/release-notes-v0.36.44.md`（新）、`docs/ui-feature-map.md`、`internal/ai/detector.go`、`internal/httpapi/event_coverage.go`（新）、`event_coverage_test.go`（新）、`handlers_event_get.go`、`handlers_events.go`、`internal/recorder/{recorder.go,ai_targets_test.go,recorder_test.go,preroll_ring_test.go（新）}`、`internal/runtime/{ai.go,ai_supplement.go,ai_targets_test.go,alerts.go,alerts_live_test.go,media_health.go,motion.go,runtime.go}`、`internal/store/events.go`、`internal/web/dist/assets/js/{lensstate.js,views/cameras.js,views/events.js,views/settings.js}` |

文件改动量（`ccf3676..HEAD`）：25 文件，+1666 / -187。完整 patch 与 stat 在包内 `diffs/round-35.patch`、`diffs/round-35.stat`、`diffs/since-v0.36.43.patch`。

## 三、复审包内容（`CODE-REVIEW-PACK-ROUND-35.zip`，2,217,703 B，41 条目）

| 路径 | 说明 |
|---|---|
| `README.md` | 包说明（采样、范围、如何校验） |
| `manifest.json` | 每个条目的 sha256/bytes（校验清单） |
| `meta/repo.json`、`meta/tags.json` | 仓库与 tag 元数据 |
| `meta/release-v0.36.44.json`、`meta/release-manifest.json` | Release 元数据与发布资产 manifest 原件 |
| `meta/runs.json` | 最近 workflow run 元数据 |
| `meta/compare-round-35.json`、`meta/compare-since-v0.36.43.json` | 比较基线元数据（commit、文件、增删行） |
| `diffs/round-35.patch` / `.stat`、`diffs/since-v0.36.43.patch` / `.stat` | 本轮与 v0.36.43 之后的全量 diff（不含 `docs/audits` 历史材料） |
| `snapshot/kanjia-d183cb3-source.zip` | 固定提交源码白名单快照（含 README/AGENTS/CHANGELOG/release notes/ui-feature-map/workflows/测试），2,009,645 B |
| `source/` | 本轮涉及的关键源文件 25 个（recorder/runtime/httpapi/store/前端/文档） |
| 隐私扫描 | 构建时断言不含真实镜头 ID、访问令牌、内网地址、主机路径、审计历史目录；结果 0 命中 |

## 四、发布资产与生产对账

| 资产 | 大小 | sha256 |
|---|---|---|
| `kanjia-image-v0.36.44.manifest.json` | 620 B | `8a5a1f7d…9254` |
| `kanjia-image-v0.36.44.tar` | 216,799,744 B | `ca82ec5c665b4d8928d7c5795afa0b47b9df4d9cef55aab40fdca7ecd0ba2299` |
| `kanjia-image-v0.36.44.tar.sha256` | 83 B | `146d9c2c…1fe7` |
| `kanjiad-linux-amd64` | 21,196,464 B | `561fe90b0d74e6e7670c9e7a041478109b4bb55489de50ed271b5b51bcd57db7` |
| `kanjiad-linux-amd64.sha256` | 86 B | `e7574d30…7cc5` |

- manifest 身份：`kanjia v0.36.44 (d183cb3) linux/amd64 go1.26.12`；CI runner 镜像 `sha256:d3c3f500506bae5f81c7bc67cafc2b3f9d3156b8b34155e82ebdd954b8aa0ade`；镜像内二进制 `d79e54c4a5de15a5e84818b19b63853fa2d527aa76d12d45d365b7bd00927b60`。
- 生产对账：下载的 tar 本地/远端 sha256 与 Release digest 一致（`ca82ec5c…2299`）；`docker load` 后生产镜像 `2600ec51…9c87`；容器内 `/opt/kanjia/kanjiad` sha256 与发布二进制 `561fe90b…7db7` 经 `deploy_guard post` 校验一致；`-version` 输出 `v0.36.44 (d183cb3)`；部署前后 `deploy_guard pre/post` 均 0 失败；容器 healthy、restarts=0。
- 说明：本地 `docker image inspect .Id` 与生产 ID 不同属正常（镜像 ID 由守护进程本地配置对象计算哈希）；跨环境对账以 tar sha256 + 发布二进制 sha256 + 镜像内二进制 sha256 + 版本/提交字符串四件套为准。

## 五、源码复审结论

- **范围与结构**：改动集中在 `internal/recorder`（预录环、起始帧等待、首见锚定、预录音频）、`internal/runtime`（健康原因、回退滞回、在场复检、告警模式感知、媒体健康字段）、`internal/httpapi`（事件原始覆盖与切片状态）与前端四个视图；无新增依赖、无打包器、无数据库迁移、无鉴权/路由/权限改动。
- **与 Round 35 要求逐条对应**：KJ-R35-001..007 均有对应代码与测试（详见 `AUDIT-ROUND-35.md`）；KJ-R35-004 采用受控复检（5 秒间隔、60 秒上限、仅 AI 目标镜头、占用补充槽位并释放），未改全局补充/分块/阈值。
- **测试覆盖**：新增/扩展 6 个测试文件（`preroll_ring_test.go`、`event_coverage_test.go`、`ai_targets_test.go`（runtime）、`recorder_test.go`、`ai_targets_test.go`（recorder）、`alerts_live_test.go`）；本地 `go build/vet/test ./...` 全过，`-race` 无数据竞争；LAB 真实 ONNX 模型正链路 21/21 + 10/10 + 11/11；UI harness 55/55。
- **已知限制（诚实记录）**：生产真实目标触发为 NOT_RUN（夜间窗口无目标）；真实模型验证在 LAB 完成；静态在场复检超过 60 秒会收尾；B 帧/异常流未做专门验证；概览提示合并（KJ-UI-R33-006）仍 OPEN。
- **结论**：`d183cb3` 与已发布 `v0.36.44`、生产运行镜像一致；代码与测试足以支撑 LAB_VERIFIED 与生产配置/状态/界面/恢复 PROD_VERIFIED；生产正链路待真实目标出现后观察（KJ-R34-003 OBSERVING）。

## 六、工作流与工件

- CI `49965392452`（main `d183cb3`）：build/vet/test/race/frontend 语法与导入/govulncheck/候选构建均 success。
- Release `49965398864`（tag `v0.36.44`）：linux-amd64 构建 + 镜像构建 + 镜像内自检（版本、二进制 sha、页面冒烟）+ 发布 5 资产 success。
- 云端工件：保留本轮 2 次运行与 4 个受保护历史发布运行的工件；删除 R34 的 6 个已淘汰工件（详见 `ai-target-recording-round-35.json` 的 `cleanup_manifest`）；Release 资产未动。
