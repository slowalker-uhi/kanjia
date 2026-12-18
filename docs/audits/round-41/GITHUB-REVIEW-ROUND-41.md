# GitHub 复审（GITHUB-REVIEW-ROUND-41）

- 采样时间：2026-12-18T05:38:01Z（`runs/r41/review/meta.json` `collected_utc`；本地时间 13:38:01 +08:00）
- 访问方式：真实 GitHub API / git（`git ls-remote`、`git fetch`、`gh api repos/slowalker-uhi/kanjia/...`），不是快照推测
- 仓库：`https://github.com/slowalker-uhi/kanjia`（public，默认分支 `main`）
- 结论：Round 41 两个正式版本（v0.36.52、v0.36.53）已推送到 `main`、tag 与 Release 均已发布，Release 资产完整（各 5 个），CI/Release 运行成功；生产运行 v0.36.53，镜像内二进制与 Release 资产一致。

## 一、远端 HEAD、提交与 tag

| 引用 | 值 |
|---|---|
| `refs/heads/main` | `c725805cea70d48dff8181a1fc4ac555b49ec609` |
| tag `v0.36.53` | 轻量/附注 tag 对象 `445a500e2b3700348bee8b6984439813a0185588` → commit `c725805cea70d48dff8181a1fc4ac555b49ec609` |
| tag `v0.36.52` | tag 对象 `34cfa3f5fc4630d6a0edfd829800c5995ce2d5c3` → commit `c88f0694d71790a5fa77382f1bab009e05e13b31` |
| 基线 `v0.36.51`（Round 40 生产版本） | `38c5c5fb4dd8dbad262f2694080b600032e3371e` |
| Round 40 审计文档提交 | `15f26b6ccfbd18afe228b507f662a34bec520856` |
| Round 41 文档提交 | 本轮收尾提交（见报告末尾与 git 历史） |

Round 41 产品提交（2 个）：

| commit | 时间（UTC） | 说明 |
|---|---|---|
| `c88f069` | 2026-12-18T04:37:53Z | `feat(clips): automatic playable event clips for every normal video event (motion-only, AI targets, rules), direct event clip player with H.264 compat fallback, fair historical backfill, clip policy and storage usage (Round 41)` → v0.36.52 |
| `c725805` | 2026-12-18T05:02:46Z | `fix(clips): label legacy clip size as unknown instead of 0 B; deploy guard clip queue/failure checks (v0.36.53)` → v0.36.53 |

## 二、Release 与资产（真实 API 返回）

### v0.36.52
- 名称：`v0.36.52 事件短片：每个正常视频事件自动生成可播放短片，事件页直接播放`
- 发布：2026-12-18T04:40:39Z，`isDraft=false`、`isPrerelease=false`，`targetCommitish=main`，`https://github.com/slowalker-uhi/kanjia/releases/tag/v0.36.52`
- 5 个资产：`kanjia-image-v0.36.52.manifest.json`、`kanjia-image-v0.36.52.tar`（216,905,728 B，sha256 `85948812e6b433df022a5ae05ef5dbe3c8caf40c14e101e940c33d7bc70cd3cf`）、`kanjia-image-v0.36.52.tar.sha256`、`kanjiad-linux-amd64`（21,499,824 B，sha256 `069080388d252a26bd52ec1b8b947096167cf2ce058fed5b21af67df5cff87d9`）、`kanjiad-linux-amd64.sha256`
- manifest：commit `c88f069…`、run `50226117967`、in_image_binary `cc9f7a3f5a9dc24831479c36b2e6e40f3259cd2ec2f673ffd5c8c3f8e173309e`；下载后本地/生产校验通过（v0.36.52 部署镜像 `sha256:1bf8bf531e4ea31df66533d3a9893db4b5159354a81ecca3d5905fc1a9d0086c`，二进制内 sha 与 manifest 一致）

### v0.36.53
- 名称：`v0.36.53 事件短片占用显示：旧短片未记录大小不再显示为 0 B`
- 发布：2026-12-18T05:05:52Z，`isDraft=false`、`isPrerelease=false`，`targetCommitish=main`，`https://github.com/slowalker-uhi/kanjia/releases/tag/v0.36.53`
- 5 个资产：`kanjia-image-v0.36.53.manifest.json`（620 B，sha256 `9597069ad94d511bd5e8a9f666bced7728411e9f01a8ca0e258532b672713cd9`）、`kanjia-image-v0.36.53.tar`（216,905,728 B，sha256 `b0b5abd2345f727fc3b2fcb113d27c29ef50a12959cef019289107b817557f6d`）、`kanjia-image-v0.36.53.tar.sha256`（83 B，sha256 `5fff7a72d711e43481d70b1648d1f68655a1ed6df28c3509f670161ac1de4f3b`）、`kanjiad-linux-amd64`（21,499,824 B，sha256 `f0c9b8b1a22e3ef071594f8d54fa65d9b70de2b123da289a9580e36823fcf7ed`）、`kanjiad-linux-amd64.sha256`
- manifest：commit `c725805…`、run `50229210151`、in_image_binary `dd16d46f719452ab1ba834ae6bbba65effe4dff6faef365ed41e0b5265f714e1`；生产部署镜像 `kanjia:v0.36.53` id `sha256:ad7b46440b46648008d5bbf2cad480d3f4bdf50bd79a893455a2adc4f7e28d7f`，镜像内 `/opt/kanjia/kanjiad` sha256 与发布二进制一致

## 三、Actions 运行（12 条，API 返回）

| run | workflow | 分支/事件 | headSha | 结果 | 时间（UTC） |
|---|---|---|---|---|---|
| 50229210151 | release | `v0.36.53` push | `c725805` | success | 05:03:07 → 05:05:55 |
| 50229203459 | ci | `main` push | `c725805` | success | 05:03:04 → 05:08:29 |
| 50226117967 | release | `v0.36.52` push | `c88f069` | success | 04:38:02 → 04:40:43 |
| 50226113176 | ci | `main` push | `c88f069` | success | 04:38:00 → 04:42:22 |
| 50210783727 | ci | `main` push | `15f26b6` | success | 02:36:55 → 02:41:38 |
| 50207249217 | release | `v0.36.51` push | `38c5c5f` | success | 02:10:44 → 02:13:37 |
| 50207244180 | ci | `main` push | `38c5c5f` | success | 02:10:42 → 02:15:12 |
| 50202472495 | release | `v0.36.50` push | `90c21ff` | success | 01:35:57 → 01:39:03 |
| 50202466586 | ci | `main` push | `90c21ff` | success | 01:35:54 → 01:39:40 |
| 50118343845 | ci | `main` push | `445e8f2` | success | 12-17 17:49:05 → 17:52:23 |
| 50112204834 | release | `v0.36.49` push | `3c19d60` | success | 12-17 17:19:20 → 17:22:21 |
| 50112195371 | ci | `main` push | `3c19d60` | success | 12-17 17:19:17 → 17:24:05 |

说明：列表里没有 Round 41 的 `integration` 运行（最近一次 integration 为 12-16 的手动运行，非本轮代码）；本轮真实媒体验证在本地隔离容器（`real_media` 6/6 PASS）与 mock UI harness（69/69 PASS）完成，与 Round 40 做法一致；没有把未运行的云端 Integration 写成已运行。

## 四、差异范围（compare 元数据）

| 范围 | 提交数 | 文件 | +/− |
|---|---|---|---|
| `15f26b6 → c725805`（Round 41 全量，含 Round 40 文档提交） | 3 | 39 | +7328 / −3276 |
| 同上，产品（排除 `docs/audits`） | 2 | 34 | +2384 / −97 |
| `38c5c5f → c725805`（v0.36.51 → v0.36.53）产品 | 2 | 34 | +2384 / −97 |
| `c88f069 → c725805`（v0.36.52 → v0.36.53） | 1 | 7 | +84 / −6 |

`meta/scope.json` 显式区分 product-only（排除 `docs/audits`）与 full；Round 40 报告中把 `round40_product` 标成 `445e8f2→90c21ff` 的口径问题已在本轮 AUDIT-ROUND-41.md 第三节更正（v0.36.51 另有 4 文件 +47/−8）。

## 五、源码审查要点（真实差异，非仅提交数）

- 短片采集：`internal/recorder/clip.go` 有界压缩 GOP 环（`SnapshotClipRing` 非消费式快照、`WriteClip`、`ClipPre`/`ClipMax`）；`internal/runtime/clipcapture.go` 单 worker（队列 32、会话墙钟 4s、6000 视频帧/4000 音频帧、写超时 60s），motion/AI/rule 入口统一 `registerEventClip`；未改原始录像模式与 AI 目标规则。
- 生命周期：`clip_status` 等新增列（只加列，向后兼容）；`RecoverPendingClips` 重启恢复；`.part` 写入后校验真实视频轨/时长/首帧再原子改名；`clipStateOf` 区分 ready/partial/pending/failed/unavailable/blocked/missing，旧行按可读性判 ready/missing。
- 历史补齐：`clips_backfill.go` 重写（`BackfillReport`、dry-run 零写入、公平游标、多分段拼接与部分覆盖判定）；`POST /api/maintenance/clips` 默认 dry-run。
- 播放：`GET /api/events/{id}/clip`（原片，Range/鉴权）与 `?codec=h264&h=720` 兼容转码（`StreamClipPlayback`，信号量 2）；`POST /api/events/{id}/clip` 重试。
- 前端：`events.js` 短片优先状态、详情内嵌 `<video>`、失败一次回退兼容、生成中轮询、组内成员展开；`settings.js` 事件短片卡与补齐卡；v0.36.53 旧短片未记录大小标注。
- 残余风险：`events.js` 重复 DOM id `evClip`（KJ-R41-006 OPEN，P3）；生产自然仅移动事件新管线短片未观测（NOT_RUN）；HEVC 源在真实生产浏览器触发兼容回退未遇到（LAB 覆盖）。

## 六、复审包与生产身份对账

- `CODE-REVIEW-PACK-ROUND-41.zip`：74 成员，manifest 73 文件逐项 sha256 校验一致，源码快照 `snapshot/kanjia-c725805-source.zip`（2,133,943 B，`git archive` 排除 `docs/audits`），含真实 diff/stat/scope/release/run 元数据；已修正 README 中 v0.36.53 commit 笔误并重算 manifest。
- `KANJIA-UI-ROUND-41-v0.36.53.zip`：49 成员、43 PNG、CRC 可读、`SHA256SUMS` 48 行覆盖除自身外全部成员；17 张 BEFORE 参考（v0.36.51）+ 18 张 AFTER（v0.36.53）+ 8 张 LAB + 2 个 flow JSON。
- 生产运行 `kanjia:v0.36.53`（`sha256:ad7b4644…`，healthy，restarts=0），守卫 post 25 PASS/0 FAIL，二进制 sha 与 Release `dd16d46f…` 一致；`event-clips-round-41.json` 已脱敏并做泄漏扫描（0 命中）。

## 七、限制

- 外部复审者此前遇到 BLOCKED_ACCESS；本轮通过真实 GitHub API 完成上述采样，元数据打包在复审包 `meta/` 内。
- 无云端 Integration 运行；真实媒体端到端在本地隔离容器完成（合成源），与 Round 40 相同。
- 生产没有自然新事件，仅验证既有短片播放与状态口径；新环捕获短片的生产自然正向为 NOT_RUN。
