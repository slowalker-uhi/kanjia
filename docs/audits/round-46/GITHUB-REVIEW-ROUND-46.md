# Round 46 GitHub 复核（GITHUB-REVIEW-ROUND-46）

- 仓库：`https://github.com/slowalker-uhi/kanjia`（public，默认分支 `main`）
- 采样时间：2026-12-19T07:55Z–08:10Z（UTC，部署与验收后再次读取）；复核包元数据固化于 `CODE-REVIEW-PACK-ROUND-46.zip` 的 `meta/` 与 `manifest.json`
- 采集方式：`gh api repos/slowalker-uhi/kanjia/...`（commits/main、tags、releases、actions/runs、compare）与本地 `git fetch` / `git diff`

## 一、远端与本地状态

| 项 | 值 |
|---|---|
| 远端 main（复核时） | `13f57b5b666e65683cffd838f2e605a2736e3a15`（v0.36.58 产品提交） |
| 本地 HEAD（复核时） | 同上（本轮文档提交随后以 `docs(audit)` 追加到 main）；工作树仅有本轮 `docs/audits/round-46/` |
| 基线（上一版生产） | v0.36.57 `60a3bded19c8fcf286f70a4902813383fae40b1e` |
| 上一轮审计提交 | `503f016`（R45 文档 + 清理 round-44） |
| 标签 | `v0.36.58` → `13f57b5`；`v0.36.57` → `60a3bde`；`v0.36.56` → `dd02409`；`v0.36.55` → `942fb9d` |
| 本轮提交数（产品） | 1（`13f57b5`） |

## 二、正式 Release 与 Actions

| 项 | 值 |
|---|---|
| Release | `v0.36.58`，published 2026-12-19T07:51:33Z，非 draft、非 prerelease，5 个资产 |
| 资产 | `kanjia-image-v0.36.58.manifest.json` 620 B（sha256 `823cea39a49b94ff1c675760777692f373495359337dabc70b9a4839682e6de9`）；`kanjia-image-v0.36.58.tar` 214,345,216 B（sha256 `2f5edd3346f4f9b16f7b8d3f809e4116030096bf95c95fe1efb7675f7a2cd20a`）；`.tar.sha256` 83 B；`kanjiad-linux-amd64` 21,663,824 B（sha256 `ef2e92fa21f6bec60772bcc2a1b877288b1b3e515f3260e728abced3c5c3d8fb`）；`.sha256` 86 B |
| 清单 | commit `13f57b5b666e65683cffd838f2e605a2736e3a15`，run `50461758066`，`in_image_binary 1ec1417be98eae0153bd598bea697c60fa3acf08af19eb1b396101110d6fd5c4` |

| Run | 工作流 | 结论 | 头提交 | 时间（UTC） |
|---|---|---|---|---|
| 50461758066 | release | success | 13f57b5 | 07:48:55–07:51:36 |
| 50461754002 | ci | success | 13f57b5 | 07:48:53–07:54:53 |
| 50367009109 | ci | success | 503f016 | 上一轮文档 |
| 50355740262 | release | success | 60a3bde | 上一版 v0.36.57 |
| 50355732047 | ci | success | 60a3bde | 上一版 v0.36.57 |

本轮未触发 Integration 工作流（无合成媒体改动；真实媒体门禁在本地 docker + ffmpeg 跑完，6 项 PASS）。

## 三、差异范围

| 范围 | 文件数 | 增/删 |
|---|---|---|
| 本轮产品（`503f016..13f57b5`，含 CHANGELOG/release notes/feature map） | 15 | +880 / −109 |
| 自 v0.36.57 全量（`v0.36.57..13f57b5`，含 R45 文档提交 `503f016`） | 25 | +3024 / −1678 |

产品改动：`internal/store/events.go`（`ClipState` 过滤、`EventClipSummary`、`ClipUsage.Recoverable`）、`internal/httpapi/handlers_events.go`（`clip_state` 参数与 400 校验、`clip_summary`、重试错误映射 409/502）、`internal/runtime/clips_backfill.go`（在途去重、哨兵错误、`processing` 前置、终态 `failed/cut_failed`）、`internal/runtime/runtime.go`（`clipRetryMu/clipRetry`）、前端 `views/events.js`（汇总条、一卡一状态一动作、占位三行、原地重试/轮询）、`assets/css/app.css`、`js/evctx.js`（`clipState` 持久化与校验）、`scripts/deploy_guard.py`（硬失败/可恢复失败拆分），以及对应测试（`store/events_clip_test.go`、`httpapi/event_clip_test.go`、`runtime/clips_backfill_test.go`、`scripts/test_deploy_guard.py`）。

## 四、源码复核结论

- 数据层：`EventClipSummary` 与列表共用 `eventWhere`，只清 `ClipState`，其余筛选（lens/type/handled/from/to/person/has-clip/query）保持一致；`ClipUsage.Failed` 语义未变（历史合计），新增 `Recoverable` 不破坏旧客户端。
- API：`clip_state` 非法值返回 400 与可读消息；旧 `clip=1/0` 与 `q` 短语解析保持不变；响应新增字段为向后兼容的追加字段。
- 重试语义：`RetryEventClip` 在途去重、`blocked`/`unavailable` 直接拒绝并返回哨兵错误、裁剪前置 `processing`、失败落 `failed/cut_failed`；无素材且未过稳定期的年轻事件仍返回 `pending`（沿用 v0.36.54 行为）。
- 前端：`openDetail(id, opts)` 原地更新，不关闭重开弹窗；`retryBusy` 防双击；轮询只在状态变化时重绘；`applyFresh` 同步列表与汇总；SSE `acceptLive` 遵循 `clipState`；`evctx` 持久化校验 `clipState` 白名单。
- 守卫：硬失败 = `failed − recoverable`，可恢复项单列 WARN；硬失败 >0 时仍 WARN（单测覆盖）。
- 未发现新的密钥、真实内网地址、主机路径或真实画面进入源码/报告/复核包（隐私扫描 0 命中；`LEAK?` 行为 sha256 十六进制误报，已人工核对）。

## 五、生产与发布一致性

- 发布二进制 sha256 `ef2e92fa…`、镜像内二进制 `1ec1417b…`、生产部署后 `-version` 输出 `kanjia v0.36.58 (13f57b5) linux/amd64 go1.26.12` 与镜像内二进制一致；生产镜像 `sha256:8907ca19…`，restarts=0，启动于 2026-12-19T08:02:28Z。
- 回滚版本 v0.36.57（`60a3bde`，镜像 `b31866dc015f…`）保留在生产；部署前备份 `kanjia-20261219-160059.db` 保留。
- 生产事件 API 复核（08:05:09Z）：`clip_summary` 与五个 `clip_state` 筛选列表总数逐项一致；非法值 400；真实重试 19506（409 `clip_no_source`）与 17556（502 `clip_cut_failed`）结果与代码路径一致。

## 六、未验证 / NOT_RUN

- 生产成功重试路径（pending → ready）：窗口内无可成功重试的事件（均为 `no_source`/`no_anchor`），仅 LAB 验证。
- 生产 `generating` 自然样本为 0；非零生成态仅 LAB 验证。
- Safari / Firefox、生产故障注入：NOT_RUN。
- 批量回填历史短片、删除历史失败记录：按约束未做。
