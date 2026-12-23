# GitHub 复核 — Round 62

- 复核时间：2026-12-23（Asia/Shanghai，写报告时）
- 仓库：`slowalker-uhi/kanjia`（public），分支 `main`

## 1. 提交与标签

| 项 | 值 |
| --- | --- |
| 产品 commit / tag | `4b7f17d` / `v0.36.85`（annotated tag） |
| 上一产品 tag | `v0.36.84` → `bb98846` |
| 写报告时 main | `77a5abb`（脚本修复：`scripts/production_housekeeping.py` backup tag 校验） |
| 本轮文档提交 | `87ff81815debb8e80bf817a756f37f4489446a89`（CI `51366718949`） |
| 文档提交前 main | `77a5abb` |

`git compare v0.36.84...v0.36.85`：1 个 commit，23 个文件，+1535 / −116。
`git compare v0.36.84...main`（写报告时）：5 个 commit（3 个 round-61 文档提交 + `4b7f17d` 产品 + `77a5abb` 脚本修复）。

## 2. CI / Release / 集成

| 工作流 | run id | commit | 结论 |
| --- | --- | --- | --- |
| ci | 51350947512 | `4b7f17d` | success |
| release | 51350958958 | `4b7f17d` | success |
| ci | 51363342749 | `77a5abb` | 写报告时 in_progress（下一轮先查） |
| integration | — | — | 本轮未 dispatch（NOT_RUN） |

## 3. Release

- `v0.36.85`：published 2026-12-23T14:06:31Z，`isDraft=false`，7 个资产：
  - `kanjia-image-v0.36.85.tar` 214,967,808 B（sha256 `40dbd61aee951f93b4ce54ec635d65a62433be380a40f063f1c2a9e4437aa8a5`）
  - `kanjia-image-v0.36.85.tar.sha256` 83 B
  - `kanjiad-linux-amd64` 22,254,864 B + `.sha256`
  - `kanjia-media-core-linux-amd64` 1,022,808 B + `.sha256`
  - `kanjia-image-v0.36.85.manifest.json` 900 B
- 部署使用同一 Release tar（下载后 sha256 校验一致）；生产镜像 `sha256:ad17f8fd…`，容器内二进制 `d6619b30…` 与 manifest 一致。

## 4. 生产对应关系

- 运行版本：`kanjia v0.36.85 (4b7f17d) linux/amd64 go1.26.12`。
- 回滚：v0.36.84（`178bf8d10a96`）保留；备份 `bk-20261223-223535-v0.36.85`。
- 生产比 main 落后 1 个脚本修复提交（`77a5abb` 仅改宿主清理脚本，不在产品镜像中）。

## 5. 与上轮对比

- 上轮（R61）文档提交：`25d3a67`、`355c585`、`044241a`（已合并入 main，本轮从本地清除 round-61 目录）。
- R61 报告勘误：见 `AUDIT-ROUND-62.md`（KJ-R61-005 → PARTIAL_PROD_EVIDENCE）。

## 6. 遗留

- `77a5abb` CI 结果待确认（写报告时 in_progress）。
- 本轮未跑 integration workflow；UI harness 与 LAB 自动封面 E2E 为 NOT_RUN。
- 文档提交占位符在提交后由脚本回填，并追加一次文档提交。
