# GitHub Review — Round 56

- 仓库：`https://github.com/slowalker-uhi/kanjia`（`gh -R slowalker-uhi/kanjia`）
- 基线：`main = f2d25463868303b010d896ad6a7fcabbfed6e916`（R55 文档提交）；产品基线 **v0.36.71** = `1588abaa237e6dd38a1743c7dfbf6c3a990b31c1`（生产 BEFORE）。
- 本轮产品提交：`497d354`（v0.36.72）→ `3814eec`（v0.36.73）→ `599db86`（v0.36.74）；工具提交：`27f6851`（guard Go 路径）、`9607e11`（guard 分歧错误详情）。`main = 9607e11`。
- 对比范围：`v0.36.71..v0.36.74` 产品 23 文件 +1307/−422（`round56_product`）；`v0.36.71..HEAD`（含工具）32 文件 +2703/−1171（`since_v03671_full`）；见 `CODE-REVIEW-PACK-ROUND-56.zip` 的 `snapshot/manifest.json` 与 `SCOPE.txt`。

## CI / Release / Integration

| 工作流 | run id | commit | 结果 |
|---|---|---|---|
| ci | 50953984961 | 497d354 | success |
| release | 50953991358 | 497d354 | success |
| integration | 50954064037 | 497d354 | success |
| ci | 50958458740 | 3814eec | success |
| release | 50958465401 | 3814eec | success |
| ci | 50958532637 | 27f6851 | success |
| ci | 50960849243 | 599db86 | success |
| release | 50960856658 | 599db86 | success |
| ci | 50960927906 | 9607e11 | success |
| integration | 50967180529 | 9607e11（含 599db86） | success（2026-12-22T03:54:07Z 创建，03:58:34Z 完成） |

## Release（各 7 资产，draft=false）

| tag | commit | publishedAt (UTC) | manifest 身份（in_image_binary / helper） |
|---|---|---|---|
| v0.36.72 | 497d354 | 2026-12-22T02:30:06Z | `68a6d5b61c8d7358a5e63310ee94111fbf7deb6c29f6401f00e7f14847bdca1f` / `a5660eb4…` |
| v0.36.73 | 3814eec | 2026-12-22T02:58:41Z | `432787d6…` / `a5660eb4…` |
| v0.36.74 | 599db86 | 2026-12-22T03:15:29Z | `60a909db7febbdfd1c12c4ebb827c1a667170a7e9c3261cd5d2c706fb2c4147d` / `a5660eb4…` |

- 资产尺寸：v0.36.72 tar 214,820,352 / kanjiad 21,902,224 / helper 948,216 / manifest 853；v0.36.73–.74 tar 214,819,840 / kanjiad 21,902,224 / helper 948,216。

## 生产部署

- v0.36.72 → image `422392bd…`（02:35:17Z 启动）→ v0.36.73 → `ca3eaf61…`（03:02:12Z 启动）→ **v0.36.74** → `5b802b47c65e9b344833579fafe8e8cf3170796a541b33aebe22873d165b7644`（03:19:25Z 启动，healthy，restarts=0）；回滚 v0.36.73（`ca3eaf61beb9…`）；备份 `kanjia-20261222-111826.db`。
- 镜像内二进制 `60a909db…` 与发布 manifest 一致；helper `a5660eb4…`。
- guard pre 0 failures；guard post v0.36.74 0 failures：historical parity PASS（9 窗口，Go+Rust vs Python，matched_impl_batches=2，diverged=0，infra=0），recent parity NO_SAMPLE（34 候选均早于实例启动），clip queue pending 0 / total 22827 / hard 0 / recoverable 396，files 22827/22827，pipeline 6 lenses 8673 frames stale none。

## 文档

- 本目录（`docs/audits/round-56/`）：`ROUND-56-REPORT.md`、`AUDIT-ROUND-56.md`、`GITHUB-REVIEW-ROUND-56.md`、`UI-UX-ROUND-56.md`、`ui-ai-recording-provenance-round-56.json`、`CODE-REVIEW-PACK-ROUND-56.zip`、`KANJIA-UI-ROUND-56-v0.36.74.zip`（7 文件）。
- 文档提交：ca73e3d（docs 提交；CI 50969216810 success，2026-12-22T04:16:39Z 完成）。
