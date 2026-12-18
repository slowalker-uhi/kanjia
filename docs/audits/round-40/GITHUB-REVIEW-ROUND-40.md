# Round 40 GitHub 复审说明（GITHUB-REVIEW-ROUND-40）

- 采样时间：2026-12-18T02:35Z（UTC；Asia/Shanghai 10:35）+ 2026-12-18T01:35–02:22Z（发布/部署/验收窗口）
- 仓库：`slowalker-uhi/kanjia`（public），默认分支 `main`
- 实时读取（`gh api` / `git ls-remote`，只读）：
  - `main` HEAD = `38c5c5fb4dd8dbad262f2694080b600032e3371e`（`v0.36.51`），提交时间 2026-12-18T02:10:36Z
  - `refs/tags/v0.36.50` → 附注标签对象 `8b59f11713d888523d722f36f0be7a9686f76c94` → commit `90c21ff5328bed9c4b40db27f9a0024331b36a79`（tagger 2026-12-18T01:35:52Z）
  - `refs/tags/v0.36.51` → 附注标签对象 `dc29448573f4097e77a3960c981af3ddd7fae235` → commit `38c5c5fb4dd8dbad262f2694080b600032e3371e`（tagger 2026-12-18T02:10:40Z）
  - 与本地 `main` 一致；工作树在收尾文档提交前为 `38c5c5f` + 未提交审计文档（`docs/audits/round-40/{ROUND-40-REPORT.md,AUDIT-ROUND-40.md,UI-UX-ROUND-40.md,GITHUB-REVIEW-ROUND-40.md}` 与更新后的 evidence JSON）

## 一、本轮的提交链（真实 GitHub Compare）

| 版本 | commit | 提交时间 (UTC) | 说明 |
|---|---|---|---|
| v0.36.49（BEFORE 基线） | `3c19d6095a4e6ae1369cf5cb93a5517d9ad2b49a` | 2026-12-17T17:19:09Z | R39 交付 |
| （审计文档） | `445e8f202b3b6480ec78ae9e9c08cd283cc0a2e2` | 2026-12-17T17:49Z | R39 报告，删除 R38 文档 |
| v0.36.50 | `90c21ff5328bed9c4b40db27f9a0024331b36a79` | 2026-12-18T01:35Z | R40 主体（回放空日/片段/跳段、事件覆盖、源新鲜度、存储解释面板、模式感知守卫） |
| v0.36.51（AFTER） | `38c5c5fb4dd8dbad262f2694080b600032e3371e` | 2026-12-18T02:10:36Z | 回放画质口径（转码/原画标签、分段真实信息）+ 删除 R39 文档 + 更新 R40 证据 JSON |

- `compare`（445e8f2→38c5c5f，GitHub API）：2 commits、**33 files、+4596 / −3323**（全量，含文档）。
- 产品口径（复审包 `meta/scope.json`）：
  - `round40_product`（445e8f2→90c21ff，排除 docs/audits 与 CHANGELOG/release notes/feature map 之外的产品文件）：**27 files、+1369 / −191**；
  - `v03650_to_v03651_product`（90c21ff→38c5c5f）：**4 files、+47 / −8**（`playback.js`、`ui_harness.py`、CHANGELOG、release notes）；
  - 复审包同时给出 `round40_full`（33 files、+4596/−3323）、`since_v03649_full`（33 files、+4596/−2488）与 `v03650_to_v03651_full`（10 files、+3274/−3140）三份全量/产品 diff 与 stat，不再出现两份补丁字节相同而无说明的情况。
- **更正（Round 39 遗留）**：
  - Round 39 复审包中 `diffs/round-39.patch` 与 `diffs/since-v0.36.47.patch` 字节相同（165,458 B，sha256 前缀 `27b459d0b59e`）是因为二者都是「产品代码、排除 docs/audits」的同一差异；Round 40 复审包用 `meta/scope.json` 显式标注每份补丁的范围与起止 commit。
  - v0.36.48 → v0.36.49 实际差异为 **4 files、+21 / −1**（`app.css` 1 处 + CHANGELOG + release-notes-v0.36.49 + ui-feature-map；Round 39 报告写 +6/−0，已在本文件更正）。

## 二、CI / Release（全部 success，GitHub-hosted runner）

| run | 工作流 | commit | 状态 | 时间（UTC） |
|---|---|---|---|---|
| 50207244180 | ci | 38c5c5f | success | 02:10:42–02:15:12 |
| 50207249217 | release | 38c5c5f | success | 02:10:44–02:13:37 |
| 50202466586 | ci | 90c21ff | success | 01:35:54–01:39:40 |
| 50202472495 | release | 90c21ff | success | 01:35:57–01:39:03 |

- Release `v0.36.50`：https://github.com/slowalker-uhi/kanjia/releases/tag/v0.36.50 ，published 2026-12-18T01:38:59Z，draft=false，prerelease=false，5 资产：
  - `kanjia-image-v0.36.50.manifest.json` 620 B `sha256:d422044da6637f879efe25ffd369e8cee2d0f3b582bfc6a351ca97c12fb37d92`
  - `kanjia-image-v0.36.50.tar` 216,866,816 B `sha256:fab84541816c403bf1c06f4b925377da2862d95acac30fad6e75bedae3704a2a`
  - `kanjia-image-v0.36.50.tar.sha256` 83 B `sha256:a1c289b6078352f21d8ce4c69ab9b109eb35b38deb3c05c901f56356555ca544`
  - `kanjiad-linux-amd64` 21,393,232 B `sha256:3acb53faaf2e3dbb8c22bfb937175a997a7fb79e9fa55c4617d002f3400829d6`
  - `kanjiad-linux-amd64.sha256` 86 B `sha256:0a75de01b64146990adb239e834557d003ae0f5e0f96ca817702a578e31a61c9`
  - manifest：commit `90c21ff…`，run `50202472495`，`in_image_binary 6f39a16bec546aa2e34e9c8ff806249af943aaabb677b5dde6d404fd1261b49e`，`version "kanjia v0.36.50 (90c21ff) linux/amd64 go1.26.12"`
- Release `v0.36.51`：https://github.com/slowalker-uhi/kanjia/releases/tag/v0.36.51 ，published 2026-12-18T02:13:34Z，draft=false，prerelease=false，5 资产：
  - `kanjia-image-v0.36.51.manifest.json` 620 B `sha256:78496018e93ea172a0811437044801a5576af5a889119e8ba5aedf516fbc1625`
  - `kanjia-image-v0.36.51.tar` 216,867,328 B `sha256:668205a4ca5dfe9d053f8b36c05117104dc734d1ce6f2b0ff17e7a8ede855a5a`
  - `kanjia-image-v0.36.51.tar.sha256` 83 B `sha256:e45c64ab5922ea25ca5c6c54090de1c3159e9773df22b43351a12ebb476181b2`
  - `kanjiad-linux-amd64` 21,393,232 B `sha256:6c698e3aba67dab1506fa7c6a204357a5ff70206828efef9115a0a4493dc0a6a`
  - `kanjiad-linux-amd64.sha256` 86 B `sha256:7b8bc42744a66f0adbec55efd7feec21cf2f2695d01599467958f828a9875611`
  - manifest：commit `38c5c5f…`，run `50207249217`，`in_image_binary 9d9f24aa62cdb9659ed4c50c65edd7db5e532b59c8b9ff8a609f823de9fa42af`，`version "kanjia v0.36.51 (38c5c5f) linux/amd64 go1.26.12"`

## 三、生产一致性（三件套核对）

| 版本 | Release tar sha256 | 生产镜像 ID | 镜像内二进制 sha256 | 部署后 guard post 核对 |
|---|---|---|---|---|
| v0.36.50 | `fab84541…` | `sha256:a10662b825b9ffe7d3a21207957ea381d604846952d892195ef4ca9f35ac9136` | `6f39a16bec546aa2e34e9c8ff806249af943aaabb677b5dde6d404fd1261b49e` | PASS（二进制匹配、版本 v0.36.50 (90c21ff)、restarts=0） |
| v0.36.51 | `668205a4…` | `sha256:ac2b822d28d11d1c3df99b33b5d1d5ad11ff908d92ba73ea30046f45892cb44f` | `9d9f24aa62cdb9659ed4c50c65edd7db5e532b59c8b9ff8a609f823de9fa42af` | PASS（二进制匹配 9d9f24aa…、版本 v0.36.51 (38c5c5f)、restarts=0） |

- 生产运行中为 v0.36.51；回滚镜像保留 v0.36.50；v0.36.48/v0.36.49 旧镜像与 `/tmp` 安装包已清理；未做任何 `docker prune`。
- 生产配置未改（ai_targets，segment_sec 300，retain 10/30，classes [person,vehicle,pet]，pre 5，post 10，fallback true，ai_fps 2）。

## 四、复审包内容（CODE-REVIEW-PACK-ROUND-40.zip）

- 大小 2,657,598 B，条目 68，快照 2,105,411 B；固定 commit `38c5c5f` 的 `git archive` 白名单快照（README/AGENTS/CHANGELOG/go.mod/go.sum/工作流/脚本/测试/源码/当前轮文档；剔除 `docs/audits` 历史与 `.git`/runs/真实数据）。
- `meta/`：`repo.json`、`release.json`（含 v0.36.50/v0.36.51 资产与 manifest）、`runs.json`、`compare.json`、`scope.json`（product/full 口径与起止 commit）、`tags.json`、`release-manifest.json`。
- `diffs/`：`round-40.patch/.stat`（product）、`since-v0.36.47.patch/.stat`、`round40_full.patch/.stat`、`v0.36.48-to-v0.36.51.patch/.stat`、`v0.36.50-to-v0.36.51.patch/.stat`、`v0.36.50-to-v0.36.51-full.patch/.stat`。
- `source/`：本轮变更文件 + 关键上下文文件（recorder/runtime/httpapi/store/face/web/scripts/tests）。
- `manifest.json`：逐文件 path/bytes/sha256；已校验 zip CRC 与清单哈希；未包含真实 lens ID、IP、路径、口令、Token、真实画面/人脸/向量。
- 包内不含 `docs/audits` 历史轮次、不含 `runs/`、不含生产配置/数据库/媒体。

## 五、云端工件清理

- 删除：Round 39 的 10 个 artifact（`50012613415`、`50012620425`、`50026009084`、`50060258717`、`50060265902`、`50069012217`、`50107000876`、`50107009480`、`50112195371`、`50112204834` 对应工件，合计 1,107,861,169 B）与 v0.36.50 的 4 个 artifact（`17185850611`、`17185311996`、`17184422158`、`17184138325`，443,754,271 B）。
- 保留：v0.36.51 的 4 个 artifact（`17187846734`、`17187376518`、`17186819150`、`17186373174`）＋ 8 个受保护历史 artifact，合计 12 个、1,330,519,720 B；官方 Release 资产未动。

## 六、结论

- 真实 GitHub 读取正常（无 BLOCKED_ACCESS）；提交链、tag、CI、Release、5 资产、生产镜像与二进制哈希可一一追溯。
- 两份产品提交（`90c21ff`、`38c5c5f`）与两份审计文档提交（`445e8f2` 与收尾提交）分离；本轮产品改动以 `v0.36.50` 为主、`v0.36.51` 为口径修正。
