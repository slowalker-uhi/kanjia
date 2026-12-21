# GitHub 复核（GITHUB-REVIEW-ROUND-52）

复核方式：实时 GitHub API（`gh`），非快照猜测。采样时间（UTC）：2026-12-21T00:20:33Z（开工基线，`runs/r52/gh-probe.json`）与 2026-12-21T02:28:40Z（发布/部署后复核，`runs/r52/gh-probe-after.json`）。仓库 `slowalker-uhi/kanjia`。

## 一、开工基线（2026-12-21T00:20:33Z）

| 项 | 值 |
|---|---|
| 远端 `main` | `d63d692ee0614043ce3dd5f8af755955d762a713`（Round 51 文档提交） |
| 本地 HEAD / 分支 | `d63d692` / `main`，工作树干净 |
| 标签 | `v0.36.66` → `3df2bbc`；`v0.36.65` → `930eea2`；`v0.36.64` → `55f2bf4`；`v0.36.63` → `8f46dd7`；`v0.36.62` → `d70e576`；`v0.36.61` → `692e89c`；`v0.36.60` → `833deaa`；`v0.36.59` → `8101aaa` |
| 发布 | `v0.36.66` 已发布（`draft=false`，2026-12-20T15:00:47Z，5 资产）；`v0.36.65` 09:15:54Z；`v0.36.64` 08:25:41Z；`v0.36.63` 04:20:02Z；`v0.36.62` 03:01:25Z |
| 运行 | release `50640602130` success（`3df2bbc`）；CI `50640599183` success（`3df2bbc`）；releases/CI `50606147266`/`50606097802` success（`930eea2`）；`50601443496`/`50601407993` success（`55f2bf4`） |
| 比较 | `compare v0.36.66...main`：ahead 2 / behind 0（`7619063` 删除 Round 50 审计 + `d63d692` 新增 Round 51 审计），仅 `docs/audits/**` 文档改动 |

结论：开工基线一致，远端与本地无漂移；上一轮（Round 51）v0.36.66 发布物可追溯到 `3df2bbc`，生产基线版本 v0.36.66（`runs/r52/probe-before.json` 02:00:04Z 确认）。生产开工只读扫描 22890 条事件：24 条终态 `unavailable` 全部 `raw_status=none`；无自然「有原始覆盖但快照缺失」候选。

## 二、上一轮审计与用户反馈复核

- Round 51 审计登记册（`docs/audits/round-51/AUDIT-ROUND-51.md`，现仅存 git 历史）：
  - `KJ-R51-001..005`（缩略图静默失败、快照/短片状态混用、SSE 发布顺序、前端有界轮询与版本化、缩略图接口非 ready 缓存）均 **FIXED（v0.36.66）→ PROD_VERIFIED**；`KJ-R51-006`（历史 24 条无源旧事件）**DEFERRED**（原因可见、不批量回填）。无 OPEN。
  - 跨轮 **OBSERVING**：`KJ-R34-003`（生产实时 AI 目标触发未自然出现）、`KJ-R37-006`（record_mode 曾被改约 8 分钟，负责人确认本人操作）、`KJ-R44-001`（异地低带宽 WS/MSE 短暂缓冲中，P3）、`KJ-R45-001`（camera-2 16:48 后 RECORD_POLICY_IDLE）。本轮无新证据，保持 OBSERVING。
  - Round 51 **NOT_RUN**：生产自然 `thumb_state=pending/failed/unavailable/missing` 样本；生产真实缩略图历史批量回填；生产故障注入（删文件/权限/断电）；真实遮挡画面 pending→raw_segment；Safari/Firefox、IME 快捷键、概览/实时墙/多路布局改动。本轮未扩大范围，除「真实遮挡」仍 NOT_RUN 外，其余仍 NOT_RUN 或按 R52 边界继续 NOT_RUN（历史批量回填明确不做）。
- 本轮用户反馈（Round 52 任务书）：把 R51 的快照生命周期/`thumbManager` 变成用户可见、受保护的单事件「重新生成快照」流程。已在生产只读探针与源码复核：
  - `runs/r52/probe-before.json` / `probe-after.json`：22892 条事件全量扫描，终态 `unavailable` 24 条全部 `raw_status=none` → 无自然可修复候选；`KJ-R52-006` 记录。
  - `runs/r52/repair-api.json`：无源事件 2716 被 409 `thumb_no_source` 拒绝且事件行零变化；批量参数/数组 body 被 400 拒绝；ready 22900 幂等 200 不改文件；不存在 404；未认证 401。
  - 源码：`thumbManager` 原来只有 `afterEventThumb` 自动入队；`scheduleThumbBackfill` 队列满时误写 `source_frame_expired`；`ClaimEventThumb` 只接受 `pending`；前端详情无快照修复区块，旧重试会 `close(); openDetail()` 重开弹窗。均已在本轮按任务书修正（`KJ-R52-001..005`），未改 AI/移动/人脸阈值、录像策略或回放工作台。

## 三、本轮提交与发布（发布后复核）

| 提交 | 内容 | 发布/CI |
|---|---|---|
| `8916db9dbe2fcaa81e9e5c3fca7c2686530bb1e8` | v0.36.67：单事件按需重新生成快照（`POST /api/events/{id}/thumb/retry`，单事件、拒绝批量；`ClaimEventThumbRepair` 终态→pending CAS + `thumb_attempt+1` + `thumb_requested_ms` + 3 秒冷却；`RevertEventThumbRepair` 队列满回滚；`RequestThumbRepair` 去重/队列满 503/限流 429；`queue_full`/`rate_limited`/`segment_open_timeout` 等错误码；回填文件 `<id>-b<attempt>.jpg` + JPEG 尺寸校验 + CAS 失败清理；`annotateThumbRepair` 派生 `thumb_repair/thumb_repair_reason/thumb_retry_after_ms/source_coverage`；前端 `.ev-snap-act` 修复区块、`#evThumbRetry`、原位 pending→ready、冷却倒计时、卡片次级入口只开详情；Go/JS/UI 测试与文档） | 标签 `v0.36.67`（annotated，已推送）；CI `50710865293` success；release `50710869617` success；Release `v0.36.67` 已发布 2026-12-21T01:59:54Z，`draft=false`，5 资产 |

发布资产（`runs/r52/gh-probe-after.json`）：

| 资产 | 大小（B） | digest |
|---|---|---|
| `kanjia-image-v0.36.67.manifest.json` | 620 | `sha256:5c8c53fa9d8e8fd0a359fbd6ca93209a006935ff65ed146728efa3b82e6e9e4b` |
| `kanjia-image-v0.36.67.tar` | 214,376,448 | `sha256:8c4bad311cd5ddd7440ea0083d8ca7c8fdf8113575b4d6119993591ea25a3825` |
| `kanjia-image-v0.36.67.tar.sha256` | 83 | `sha256:581ebc8bbab60969b1d7cf29f5814d19d5ca6087574ce618f7273c5b6263f863` |
| `kanjiad-linux-amd64` | 21,774,992 | `sha256:7390e663260ef1c5b809372303e76afd1a61a32fae624ba1fe8a15d889b59e72` |
| `kanjiad-linux-amd64.sha256` | 86 | `sha256:a0f62a52964d099c7983cfaeeb91303012c424fdc5c77d4518d0c1e304edeb18` |

- 发布 manifest 身份：`version = kanjia v0.36.67 (8916db9) linux/amd64 go1.26.12`；`in_image_binary = 6650fb781ee187e1672068eb5c66a837672b4edd5354e089388174b4742674c3`；发布 run `slowalker-uhi/kanjia/50710869617`。
- 生产部署（`runs/r52/deploy.log`、`guard-post.log`）：镜像 `kanjia:v0.36.67`，image id `sha256:18727b999f415acf766e66536076cd583b7c04799527090b00d5401af8d59663`，2026-12-21T02:10:07Z 启动，`restarts=0`；容器内二进制 sha `6650fb78…` 与发布 manifest 一致；`guard post` 0 failures；回滚镜像 v0.36.66（`sha256:5625f89864aa`）保留。
- 发布前守卫：`guard pre` 0 failures，数据库备份 `kanjia-20261221-100807.db`（数据目录 `backups/`），磁盘可用 852 GB。

## 四、比较与一致性

- `compare v0.36.66...main`（02:28:40Z）：ahead 3 / behind 0（`7619063` 删除 Round 50 审计、`d63d692` 新增 Round 51 审计、`8916db9` v0.36.67 代码与文档）。
- 本地 `main = 8916db9`，发布 tag `v0.36.67` 指向 `8916db9`；生产 `v0.36.67 (8916db9)` 与镜像/二进制/manifest 一致。
- 云端产物：清理前 20 个 artifacts / 2,211,391,200 B（含 R52 两次 run、R51 四次旧 run 与受保护历史产物）；删除 R51 四个 run 的 8 个 artifacts（882,964,731 B），保留 R52 两次 run 与受保护旧产物，剩余 12 个 / 1,328,426,469 B（`runs/r52/cloud-cleanup.json`）。
- 复审包（`CODE-REVIEW-PACK-ROUND-52.zip`）按固定 commit `8916db9` 生成：`round52_product` 18 文件 +1392/−30；`since_v03666_full` 28 文件 +3601/−1812；源码快照不含 `docs/audits` 历史（丢弃 76 个审计条目）；`meta/`、`diffs/`、`source/`、`manifest.json` 完整；不含凭据、真实画面或数据库。

## 五、文档提交与 CI

- 文档提交 `21f2507203429cb28d0e9d3fbcbcd05ea874771f`（`docs(audit): round 52 single-event snapshot repair report, evidence and cleanup; remove round 51`，10 文件改动：删除 Round 51 审计目录的 5 个入库文件、新增 Round 52 的 4 个 MD + 1 个 JSON；两个 ZIP 被 `.gitignore` 忽略、不入库），CI `50718559617` success。
- 复审包 `CODE-REVIEW-PACK-ROUND-52.zip` 按固定 commit `8916db9` 生成（不含文档提交，与以往一致）；文档/证据包在 `docs/audits/round-52/` 一并交付。
- 补充记录提交 `810f700bf334a296eb8f784ad9e460de06242967`（记录文档提交 SHA 与 CI 结果）；CI `50719435633` success。
- 结论：v0.36.67 可追溯到唯一 commit `8916db9`，CI `50710865293` / release `50710869617` 均 success；文档提交 `21f2507` 的 CI `50718559617` success；生产镜像 `18727b999f41` 与发布 manifest 二进制 `6650fb78…` 一致；上一轮无 OPEN，OBSERVING/DEFERRED/NOT_RUN 均已带入本轮登记册。
