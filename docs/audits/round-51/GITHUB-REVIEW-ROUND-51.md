# GitHub 复核（GITHUB-REVIEW-ROUND-51）

复核方式：实时 GitHub API（`gh`），不是快照猜测。采样时间（UTC）：2026-12-20T12:35:47Z（开工基线，`runs/r51/gh-probe.json`）与 2026-12-20T15:27:07Z（发布后复核，`runs/r51/gh-probe-after.json`）。仓库 `slowalker-uhi/kanjia`。

## 一、开工基线（2026-12-20T12:35:47Z）

| 项 | 值 |
|---|---|
| 远端 `main` | `e6c088657e24bc08f870f4ed99f0e1e0733fd279`（Round 50 审计文档提交） |
| 本地 HEAD / 分支 | `e6c0886` / `main`，工作树干净 |
| 标签 | `v0.36.65` → `930eea25173d673d539ee1fcf13800d8c17a4189`；`v0.36.64` → `55f2bf42c5d748624b3c11af5d26eee86e3a9dd7`；`v0.36.63` → `8f46dd7ee17eb9546c0f4fb19b0dbef138ef471a`；`v0.36.62` → `d70e576d680b113df9ace134f775335209fc4681`；`v0.36.61` → `692e89c715d754afc70e7d3ed3e2744d84bec539`；`v0.36.60` → `833deaac…`；`v0.36.59` → `8101aaad…` |
| 发布 | `v0.36.65` 已发布（`draft=false`，2026-12-20T09:15:54Z，5 资产）；`v0.36.64` 08:25:41Z；`v0.36.63` 04:20:02Z；`v0.36.62` 03:01:25Z；`v0.36.61` 2026-12-19T15:31:19Z |
| 运行 | CI `50610426974` success（`e6c0886`）；release `50606147266` success（`930eea2`）；CI `50606097802` success；release `50601443496` success（`55f2bf4`）；CI `50601407993` success |

结论：开工基线一致，远端与本地无漂移；上一轮（Round 50）v0.36.65 发布物与生产基线版本（v0.36.65，`930eea2`）可追溯。生产基线探测（`runs/r51/probe-before.json`，12:49:22Z）确认运行版本 v0.36.65。

## 二、上一轮审计与用户反馈复核

- Round 50 审计登记册（`docs/audits/round-50/AUDIT-ROUND-50.md`）：
  - `KJ-R50-001`（键盘快捷键监听挂在视图根节点）与 `KJ-R50-002`（初始加载 URL 未同步）：均 FIXED（v0.36.65）→ PROD_VERIFIED，无 OPEN 条目。
  - 跨轮 OBSERVING：`KJ-R34-003`（生产实时 AI 目标触发未自然出现）、`KJ-R37-006`（record_mode 曾被改约 8 分钟，负责人确认本人操作）、`KJ-R44-001`（异地低带宽 WS/MSE 起播短暂缓冲中，P3）、`KJ-R45-001`（camera-2 16:48 之后无可播录像，RECORD_POLICY_IDLE 已解释）。本轮均无新证据，保持 OBSERVING。
  - Round 50 NOT_RUN：Safari/Firefox、6 路实时墙全可播、端到端帧 PTS 校准/性能 p95、生产故障注入、IME 组合键。本轮未扩大范围，继续保持 NOT_RUN。
- 本轮用户反馈（Round 51 任务书）：事件「偶尔无快照 / 刷新后才有封面 / 封面有了短片仍生成中或不能播 / 分不清原因」。已在生产只读探针中复核：
  - DB 探针（`runs/r51/db-before.json`）：22490 条事件中 `thumb_path` 为空 24 条（全部旧事件，近 24h 0 条；motion 18 / person 5 / pet 1）；近 48h 3651 条事件全部有缩略图文件、缺失文件 0 → 「偶尔无快照」的现行根因是 `writeThumb` 静默失败（空 RGB/遮挡/编码/写入失败均返回 `""` 且无状态字段/无重试）以及旧事件无原始素材，而不是近期文件缺失。
  - SSE 探针（`runs/r51/sse-probe.log`）：实时事件 22498/22499/22500 的 SSE 载荷只有原始存储字段（无 `clip_state`/`raw_status`/`thumb_state`），而详情 API 有 `clip_state`（ready/pending/pending）→ 实时到达的卡片状态缺失，刷新后才正确（「刷新后才有封面/状态」）。
  - 源码复核：`events.js` 卡片占位把短片状态当封面状态；详情无快照状态行；缩略图 URL 无版本参数；重试关闭并重开弹窗；缩略图端点对非 ready 一律 404 + 长缓存。

## 三、本轮提交与发布（发布后复核）

| 提交 | 内容 | 发布/CI |
|---|---|---|
| `3df2bbc9658e79ed8de3ec7028504acea1c687db` | v0.36.66：事件快照与短片独立生命周期（DB 只加 6 列 `thumb_state/thumb_error/thumb_updated_ms/thumb_frame_ms/thumb_source/thumb_attempt`；`writeThumbResult` 结果化 + 有界异步回溯；`ClaimEventThumb/UpdateEventThumb/ExpirePendingThumbs` CAS；HTTP 缩略图状态码 425/404/500 + no-store；SSE 轻量派生 `annotateEventLight`；`recordMotionEvent/recordAIEvent/recordRuleEvents` 先注册短片再发布事件；前端独立状态词表、卡片/详情状态、有界轮询、原位重试、缩略图版本参数；测试与文档） | 标签 `v0.36.66`（annotated，tag 对象已推送）；CI `50640599183` success；release `50640602130` success；Release `v0.36.66` 已发布 2026-12-20T15:00:47Z，`draft=false`，5 资产 |

发布资产（`runs/r51/gh-probe-after.json`）：

| 资产 | 大小（B） | digest |
|---|---|---|
| `kanjia-image-v0.36.66.manifest.json` | 620 | `sha256:4c99a6dc6e3b2c84ae6ad3d90249b67ea7f3538c1a24d3221521ab4bd7275f4e` |
| `kanjia-image-v0.36.66.tar` | 214,362,112 | `sha256:2c4ec7a9b6dcbd1cb972f550fa6375a82e4102a6a1488cd9612f0b12d5417da8` |
| `kanjia-image-v0.36.66.tar.sha256` | 83 | `sha256:8118e4c671d8949d1cde81fda7c3486bc6ef5530a002f6a42134266eedb75fba` |
| `kanjiad-linux-amd64` | 21,733,552 | `sha256:48120d18c544c8d2b807995eda69554de33812ab44242367550da6cbd51d9f18` |
| `kanjiad-linux-amd64.sha256` | 86 | `sha256:7b9285d9151143029164ff2f8093cf8ea906b0bfd4f71e1bbbdfe392821b4d5a` |

- 发布 manifest 身份：`version = kanjia v0.36.66 (3df2bbc) linux/amd64 go1.26.12`；`in_image_binary = b91515380f346167f0901ec6789093983116de478fd200e38b6ea8e776050723`；`runner_image_id = sha256:8a2c6626e69ba9f141319ec2ba8902d50f9e10589b2534771f4dfc7e3e7fe4cb`；`export_seconds=81`；发布 run `slowalker-uhi/kanjia/50640602130`。
- 生产部署（`runs/r51/deploy.log`、`guard-post.log`）：镜像 `kanjia:v0.36.66`，image id `sha256:5625f89864aa444ea15102e1aa231ab2efb6a5f09ba531d85d250a62fc8c40ea`，2026-12-20T15:07:52Z 启动，`restarts=0`；容器内二进制 sha `b9151538…` 与发布 manifest 一致；`guard post` 0 failures；回滚镜像 v0.36.65（`sha256:ac39269532ea`）保留。

## 四、比较与一致性

- `compare v0.36.65...main`：ahead 2 / behind 0（`e6c0886` Round 50 文档提交 + `3df2bbc` v0.36.66 代码提交）。
- `compare v0.36.66...main`（15:27:07Z）：identical，ahead 0 / behind 0。
- 文档提交 `7619063774dc36183f610337059bffa7269745e1`（删除 Round 50 审计目录、新增 Round 51 审计 5 个入库文件、不包含 gitignore 的 2 个 ZIP）；CI `50646328636` success。工作树干净，无生产数据、凭据或真实画面进入仓库。
- 复审包（`CODE-REVIEW-PACK-ROUND-51.zip`）按固定 commit `3df2bbc` 生成：源码快照（无 `docs/audits` 历史）、`meta/`（repo/release/runs/compare/scope）、`diffs/`（round-51 与 since-v0.36.65 的产品子集/全量）、`source/` 改动与上下文文件、`manifest.json`（逐文件 bytes/sha256）；不含凭据、真实画面或数据库。

## 五、结论

GitHub 状态与本地、生产三方一致：v0.36.66 发布物可追溯到唯一 commit `3df2bbc`，CI/Release 均 success，文档提交 `7619063` 的 CI `50646328636` success，生产运行镜像与发布 manifest 二进制一致；上一轮无 OPEN 问题，OBSERVING/NOT_RUN 已带入本轮登记册。
