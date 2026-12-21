# Round 53 GitHub 复审（GITHUB-REVIEW-ROUND-53）

采样时间：2026-12-21T08:45:22Z（开工/部署后）；代码提交后于 09:0xZ 复核 main 与发布。
仓库：`slowalker-uhi/kanjia`；默认分支 `main`。

## 一、开工基线（Round 53 开始时）

| 项目 | 值 |
|---|---|
| main | `c62238736dfc600194a94829e44c4a7b14d5b5c7`（Round 52 文档提交，工作树干净） |
| 最新 tag / Release | `v0.36.67` → `8916db9dbe2fcaa81e9e5c3fca7c2686530bb1e8`（2026-12-21T01:59:54Z，非草稿，5 个资产） |
| 更早 Release | v0.36.66（`3df2bbc`，5 资产）、v0.36.65（`930eea2`，5 资产） |
| CI（v0.36.67） | run `50710865293` success；release run `50710869617` success |
| Round 52 文档 CI | `50718559617`（21f2507）、`50719435633`（810f700）、`50720186400`（c622387）均 success |
| 定时 integration | run `50722857426` 在 `c622387` 上 **failure**（event=schedule，createdAt 2026-12-21T03:41:07Z；wall 作业 “page smoke (every route renders)” 失败，layout sweep 跳过，其余作业成功）——非本轮引入，记录在案，未在本轮修复 |
| v0.36.67 与 main 差异 | v0.36.67...main ahead 4 / behind 0（3 个 Round 52 文档提交 + 1 个 Round 53 代码提交） |
| 生产运行版本 | v0.36.67（镜像 `18727b999f41…`），回滚镜像 v0.36.66（`5625f89864aa…`） |

## 二、Round 53 代码提交与 CI/Release

| 项目 | 值 |
|---|---|
| 代码提交 | `9863e62738ed020e84aa2b37feb6dcd7a676f506` — `feat(events): dual-source snapshot recovery, explicit representative cover and Rust JPEG full-decode verification (v0.36.68)`（53 个产品文件 +2897/−331，含 Rust workspace 与 Docker/CI/release 集成） |
| tag | `v0.36.68`（annotated）→ `9863e62` |
| CI run | `50757459801` success（test / rust / docker 作业均通过） |
| Release run | `50757466685` success（linux-amd64、image、rust-helper、publish） |
| Release | `v0.36.68`，2026-12-21T08:13:04Z 发布，非草稿，target `main`，7 个资产（见下表），URL https://github.com/slowalker-uhi/kanjia/releases/tag/v0.36.68 |

### v0.36.68 发布资产（GitHub API digest）

| 资产 | 大小 (B) | sha256 |
|---|---:|---|
| `kanjia-image-v0.36.68.manifest.json` | 833 | `9172ef921a8d30ab3357617b58674c21110817b71f5a4a052e2603de399afe43` |
| `kanjia-image-v0.36.68.tar` | 214,729,216 | `cb111119635f7f14f74c7b6d5564aa8c153abe9aaf0398d428656771687f48e2` |
| `kanjia-image-v0.36.68.tar.sha256` | 83 | `7c30815e67689a8994e1c698975e93ff23e007c3efeb063ea487542f7c86ea5a` |
| `kanjia-media-core-linux-amd64` | 765,208 | `751a7d9ef28eeed9612943fd8ce481f7c3d961ca94c85fbc7cccdcfdf09c26f7` |
| `kanjia-media-core-linux-amd64.sha256` | 96 | `28f2c3bfe8433b051e006e46e4c41e650ca85a03d4ce6aa00493d2c03b1ad65c` |
| `kanjiad-linux-amd64` | 21,869,456 | `96026fc2668e5a267f4ec569b99bca624a79d7db59c7a9c63517cbd55745b3d7` |
| `kanjiad-linux-amd64.sha256` | 86 | `5058d7c28b6692753a943ed6e3e1a793893e697da7b5a2294630ec0fe7dff80b` |

- 发布 manifest（620/833 B）记录：`identity.version` = `kanjia v0.36.68 (9863e62) linux/amd64 go1.26.12`、`identity.in_image_binary` = `1dedbc697cd076e5771874bedd9682b1d386ed76fc78d12525cea96513f6aa56`、`identity.in_image_rust_helper` = `751a7d9ef28eeed9612943fd8ce481f7c3d961ca94c85fbc7cccdcfdf09c26f7`、`identity.rust_helper_version` = `kanjia-media-core 0.1.0 protocol=1`。
- 发布资产下载后校验：tar sha256 与远端一致（`cb111119…`），上传生产 tar 后远端 sha256 一致，`docker load` 后镜像 ID `sha256:6e3c64d4…`，容器内 `/opt/kanjia/kanjiad` sha256 与发布二进制一致（`1dedbc69…`），容器内 `/opt/kanjia/kanjia-media-core` sha256 与发布 helper 一致（`751a7d9e…`）。

## 三、产品差异与范围

口径（精确统计，见 `CODE-REVIEW-PACK-ROUND-53.zip` 的 `meta/scope.json`）：

| 口径 | 文件数 | 新增 | 删除 |
|---|---:|---:|---:|
| Round 53 产品子集（`c622387`→`9863e62`，排除 `docs/audits`） | 53 | 2897 | 331 |
| Round 53 全量（含审计文档，至文档提交前） | 53 | 2897 | 331 |
| v0.36.67 → `9863e62` 产品子集 | 53 | 2897 | 331 |
| v0.36.67 → `9863e62` 全量 | 63 | 7115 | 2540 |

- 提交数：Round 53 代码 1 个（`9863e62`）；v0.36.67 以来 4 个（3 个 Round 52 文档提交 + 1 个 Round 53 代码提交）。
- 产品变更范围：Go 后端（`internal/config`、`internal/store`、`internal/runtime`、`internal/httpapi`、新 `internal/thumbverify`）、前端 `internal/web/dist/assets/js/views/events.js` 与 `app.css`、Rust workspace（`Cargo.toml`、`Cargo.lock`、`rust-toolchain.toml`、`crates/kanjia-media-core/**`、`testdata/thumbverify/**`）、`Dockerfile`、`docker/Dockerfile`、`.github/workflows/ci.yml`、`.github/workflows/release.yml`、`scripts/check_rust_licenses.py`、`AGENTS.md`、`README.md`、`CHANGELOG.md`、`NOTICES.md`、`docs/architecture/rust-adoption.md`、`docs/release-notes-v0.36.68.md`、`docs/ui-feature-map.md`。
- 无删除真实数据/无破坏性迁移；仅增量列 `thumb_requested_mode`、`thumb_source_offset_ms`、`thumb_verify_engine`、`thumb_verify_ms`。
- 代码提交时 CI 记录：`50757459801` success（test、rust、docker 三作业）；`50757466685` release success。
- 文档提交：`53d3b75` — `docs(audit): round 53 dual-source snapshot recovery, representative cover and Rust JPEG verification report; remove round 52`（10 个文件：删除 round-52 的 5 个跟踪文件，新增 round-53 的 5 个跟踪文件——4 个 MD + 1 个 JSON；2 个 ZIP 按 .gitignore 不跟踪）；CI run `50769328404` success。
- 文档补充提交：`f808b0e` — `docs(audit): round 53 record docs commit and CI verification`（1 个文件：本复审文档补记文档提交与 CI）；CI run `50771098493` success。提交后 `main` = `f808b0e`（v0.36.68 代码提交 `9863e62` + Round 53 文档）。
- v0.36.67...main 全量差异（含文档）：代码提交 + 文档提交，无其它变更。

## 四、Round 53 文档与复审包

| 交付物 | 说明 |
|---|---|
| `ROUND-53-REPORT.md` | 主报告（用户成果表、基线、改动、LAB、发布部署、生产验收、清理、NOT_RUN、下一轮建议） |
| `AUDIT-ROUND-53.md` | 统一登记册（KJ-R53-001..006、R52 结论修正、历史状态表、巡检记录、NOT_RUN） |
| `UI-UX-ROUND-53.md` | UI/UX 审计（生产 BEFORE/AFTER 32+32、#2716 交互、LAB harness 106/106） |
| `GITHUB-REVIEW-ROUND-53.md` | 本文件 |
| `ui-event-snapshot-source-round-53.json` | 机器可读证据（基线/分层扫描/API/Rust/性能/截图索引/清理/NOT_RUN） |
| `KANJIA-UI-ROUND-53-v0.36.68.zip` | 生产脱敏截图（BEFORE 32 + AFTER 32）+ LAB 11 项 + 索引 75 条 + SHA256SUMS |
| `CODE-REVIEW-PACK-ROUND-53.zip` | 固定提交源码快照（含 Rust crate/lock/toolchain/fixtures/tests/workflows/docs）+ 差异 + manifest + SHA256；81 条目，快照 2,461,093 B，剔除 116 个 docs/audits 历史条目 |

## 五、复审结论

- 基线、代码提交、tag、Release、CI、镜像与生产运行版本五者可追溯一致：`9863e62` → CI `50757459801` → Release `50757466685` → 资产 sha256 → 镜像 `6e3c64d4…` → 生产容器（v0.36.68，`in_image_binary=1dedbc69…`，helper `751a7d9e…`）。
- 定时 integration run `50722857426` 的失败为历史遗留（`c622387`，Round 52 文档提交），不在本轮代码范围内，未修复，已登记。
- 文档提交 `53d3b75`、补充提交 `f808b0e` 后 `main` 指向 `f808b0e`；CI `50769328404` 与 `50771098493` 均 success；本地 `docs/audits/` 仅保留 round-53（7 个文件）+ README + MEDIA-PIPELINE-BASELINE，上一轮 round-52 已从工作区移除。
