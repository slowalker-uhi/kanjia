# GitHub 复核 — Round 60

- 复核时间（UTC）：2026-12-23T04:40Z 左右
- 仓库：`slowalker-uhi/kanjia`
- 基线 main：`7430373`（docs round-59，CI 51218324179 success）
- 产品提交：`dc53668`（v0.36.80）、`265e8cf`（v0.36.81）
- 本轮范围：`7430373..265e8cf`，2 个产品 commit；`round60_product` 25 files +2051/−41；`since_v03679_full` 34 files +3377/−323

## 工作流

| 版本 | CI | Release | Integration |
|---|---|---|---|
| v0.36.80 (dc53668) | 51241590646 success | 51241596972 success | 51241704791 success |
| v0.36.81 (265e8cf) | 51245655851 success | 51245664007 success | 51245829097 success |

## 发布资产

- v0.36.81：7 资产；镜像 tar 214,946,304 B；manifest commit `265e8cfdc6532a57f26a1e0800146d1dd0a75dbb`；runner_image_id `sha256:e80cfae9…`；in_image_binary `96fbcacaebf8ca9f6aa6768e2e0b8a2b31ede9813f50bcf0626080bb84e2c4cc`；helper `11efc898…`；rust_helper_version `kanjia-media-core 0.1.0 protocol=1 coverage_protocol=2 media_verify_protocol=1 cover_score_protocol=1`。
- v0.36.80：manifest commit `dc53668daecd2915da012a58ae5d45522c54f9b1`；in_image_binary `fb69743826864d4ba385c9141fb1a3bec877b6297133435e3521a6ad345205d2`。

## 生产

- v0.36.81 镜像 `sha256:2d7cabf759512b0b3749f84343aef4c5b8fc353faefb5630500983b30285750c`，启动 2026-12-23T04:24:14.944710708Z，restarts 0；回滚 v0.36.80（55e780c2…）。
- guard pre/post 0 failures；历史 parity PASS 15 windows；recent NO_SAMPLE；binary matches。

## 文档提交

- 本轮审计文档提交：c315f87（docs round-60 + remove round-59），CI 51251111150 success。
- 产物：`CODE-REVIEW-PACK-ROUND-60.zip` 2,785,689 B / 1067 entries / snapshot 1047 / dropped 7；`KANJIA-UI-ROUND-60-v0.36.81.zip` 6,416,095 B / 76 entries / 66 shots。
