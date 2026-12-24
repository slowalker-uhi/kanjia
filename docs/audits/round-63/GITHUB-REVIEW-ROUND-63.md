# GitHub 复核 — Round 63

- 复核时间（UTC）：2026-12-24（写报告时实时查询）
- 仓库：`https://github.com/slowalker-uhi/kanjia`（分支 `main`）

## 一、提交与发布

| 项 | 值 |
| --- | --- |
| 写报告时 main HEAD | `5a1abdb14beb7e649cb84d059474f0d20dd600a0` |
| 产品提交（tag `v0.36.86`） | `6d6b89bc77e0afdc44e237423501915c47df563c`（v0.36.86） |
| 上一产品提交（tag `v0.36.85`） | `4b7f17db026bc8b96ec1a12865eeccd0a1858d22` |
| 上一轮文档提交（round-62 收尾） | `97a94a794818e27300e286cde3fa13926b5f5cd7` |
| 本轮区间 `97a94a7...5a1abdb` | 2 个提交：`6d6b89b`（产品 v0.36.86）+ `5a1abdb`（housekeeping 校验修复） |
| 产品差异（`v0.36.85...v0.36.86` 排除 docs/audits） | 20 文件 +1039 / −250 |
| 完整差异（含文档） | 30 文件 +2055 / −1836（含 round-62 删除、round-63 新增） |
| Release `v0.36.86` | 已发布（非 draft），2026-12-24T01:23:02Z，7 个资产 |
| 资产 | `kanjia-image-v0.36.86.tar`（214,971,904 B，sha256 `c9056bdbef91e56a66e8394444279e205cb2e178eac05b9ae19dc355c8e2ee5f`）、`kanjiad-linux-amd64`（22,263,056 B）、`kanjia-media-core-linux-amd64`（1,022,808 B）、manifest（900 B）及各自 `.sha256` |
| 镜像身份 | manifest commit `6d6b89bc…`；`in_image_binary` sha256 `4a44725181b60c26ca234fc5fb5f61d3e57fd2ebc5ace6e4d7422c8a3de7663d`；Rust helper `7a370277…`；runner image `sha256:76eceec7…` |
| 生产部署 | v0.36.86 镜像 `sha256:570506d14a6133f0574013d03f1f9e9a26ae3553e80272df0c946bd420f6fb78`，启动 2026-12-24T01:33:19Z，restarts 0，healthy；容器内二进制与 manifest `4a447251…` 一致 |

## 二、CI / Release / Integration

| 工作流 | run id | 提交 | 结论 |
| --- | --- | --- | --- |
| ci | 51481358428 | `6d6b89b` | success |
| release | 51481368580 | `6d6b89b` | success（发布 v0.36.86） |
| ci | 51485730160 | `5a1abdb` | success |
| integration | — | — | **本轮未 dispatch**（NOT_RUN） |

上一轮参考：v0.36.85 ci 51350947512 / release 51350958958 success；`77a5abb` ci 51363342749 success；round-62 文档 ci 51366718949 / 51368803890 success。

## 三、与本地报告的一致性

- 报告/证据中的 run id、提交、镜像、helper、资产 sha256 均来自上述实时查询与 release manifest；本地 `runs/r63/review/meta.json` 保存了 GitHub API 原始返回。
- 产品差异统计由 `git diff --numstat` 计算，与 GitHub compare（`97a94a7...5a1abdb` 2 commits / 20 files）一致。
- 文档提交与 CI 结论：`f40e7561ac1f01fcacd6d996c37cfc96a2bedb1c` / `51490957072`。

## 四、未完成项

- integration workflow 本轮未运行（UI harness 与 LAB 自动封面 E2E 也 NOT_RUN）；见 AUDIT-ROUND-63.md。
- 生产 natural 样本：`motion_confirmed` 触发帧快路径无自然样本，`motion_nearby` 自动候选 29/120。
