# GitHub 复核 — Round 61

**查询时间**：2026-12-23T2026-12-23T09:25:39ZZ（UTC，实时 `gh api` / `gh run list` / `gh release view`）

## 1. 仓库与提交

- 仓库：`slowalker-uhi/kanjia`，默认分支 `main`
- 产品 HEAD：`bb9884666bc1e33aef944b76fc7e87a693ddb83f`（v0.36.84）；前序产品提交 `68e3cd1`（v0.36.82）、`3069e81`（v0.36.83）；R60 产品 `265e8cf`（v0.36.81）
- main 文档提交：`355c585ec60924dc258794765e53287508787153`（CI `51300909901`）；R60 文档 `1def13b`、`c315f87`
- tag：`v0.36.84`、`v0.36.83`、`v0.36.82`、`v0.36.81`

## 2. Diff 范围

- `v0.36.81...v0.36.84`：19 产品文件 +684/−67（`round61_product`）；含文档 29 文件 +2682/−1475（`since_v03681_full`）
- `1def13b...bb98846`：3 产品提交 / 5 总提交
- 主要文件：auto_cover.go（+165）、cover_candidates.go（+98 变更）、runtime.go（+104 变更）、store/cameras.go（+68）、handlers_cameras.go（+35）、cover_score.rs（+39 变更）、events.js（+14 变更）、thumbs.go（1 行）

## 3. CI / Release / Integration

| 版本 | ci | release | integration |
|---|---|---|---|
| v0.36.82（68e3cd1） | 51273235692 success | 51273245196 success | 51273327758 success |
| v0.36.83（3069e81） | 51278930022 success | 51278938513 success | 51279100680 success |
| v0.36.84（bb98846） | 51284280467 success | 51284291151 success | 51284393836 success |
| docs（355c585） | 51300909901 success | — | — |

## 4. Release 资产与镜像身份

- v0.36.84 release 已发布（非 draft），2026-12-23T08:17:48Z，7 个上传资产 + 2 源码。
- manifest identity：runner_image_id sha256:a125a37e…；version `kanjia v0.36.84 (bb98846) linux/amd64 go1.26.12`；in_image_binary 3d66c11cf24e426a51b7117470f234a6bcddd91ff76e389420804dcc69f4c584；in_image_rust_helper 7a37027714bc27bb92669c0cb614f89378a696c4be0741a006219ec427488986；helper version `kanjia-media-core 0.1.0 protocol=1 coverage_protocol=2 media_verify_protocol=1 cover_score_protocol=2`。
- v0.36.82：runner 99aaed06…，in-image binary 37a6be71…；v0.36.83：runner 45738f0e…，in-image binary bf11d28a…；helper 均为 7a370277…。
- 独立二进制资产与镜像内二进制分别校验；runner image id 与 NAS 镜像 id 不同属预期（不同守护进程）。

## 5. 生产实际与回滚

- 运行：kanjia:v0.36.84，镜像 sha256:178bf8d1…，启动 2026-12-23T08:22:48Z，restarts 0，healthy。
- 回滚：kanjia:v0.36.83（b26deae7…）保留；`/tmp` tar 已清理；`/vol5` 可用 853G。
- guard pre/post 0 failures；历史覆盖 parity PASS 15 窗口；recent NO_SAMPLE；clip total 24057、hard 0、recoverable 416 WARN；pipeline 6 镜头 255712 帧。

## 6. 后续文档与限制

- 本轮文档提交：`355c585ec60924dc258794765e53287508787153`（CI `51300909901`）；文档仅审计记录，不是新产品版本。
- 自动封面自然样本未达门槛（30 条新事件仍 trigger_frame）；KJ-R53-006 保持 OPEN/OBSERVING。
- 本复核未重跑全量云端测试，仅按 run id/commit 查询结果；UI harness 仍 NOT_RUN。
