# GitHub Review — Round 64（v0.36.87）

- 实时查询时间（UTC）：2026-12-24T04:44Z（`gh` CLI 实时查询；下方 run 结论来自 `gh run view`）
- 仓库：https://github.com/slowalker-uhi/kanjia ，分支 `main`
- main HEAD（产品提交）：`764c5a1cc01212e471157f4a1a1e94b4af197683`（tag `v0.36.87`）
- 文档提交：`7350f5bf743615d16c3123f414cc68fed4375f24`（CI `51512399126`）
- 对比：https://github.com/slowalker-uhi/kanjia/compare/v0.36.86...v0.36.87
- Release：https://github.com/slowalker-uhi/kanjia/releases/tag/v0.36.87 （published 2026-12-24T04:28:24Z，7 资产）

## 一、产品提交序列（v0.36.87）

| commit | 内容 | CI |
| --- | --- | --- |
| `ae7fd64a2b4cee7c3ee5db05f146c45f2a4e4230` | 产品：P0 删除状态机/卷身份/暂停屏障、housekeeping、同帧封面证据、原始录像状态、Rust 协议 3、Go 摘要校验、设置卡片、integration 扩展 | ci `51506040565` success（04:05:49→04:15:23Z） |
| `82944066293b6ae3bdd02e25c898b836656a4a27` | CI：raw playback h264 检查 | ci `51507297901` success（04:14:24→04:24:08Z） |
| `764c5a1cc01212e471157f4a1a1e94b4af197683` | 测试：删除状态机崩溃阶段恢复矩阵 8 项（tag v0.36.87） | ci `51507725745` success（04:17:19→04:25:09Z） |

## 二、Run 清单与结论

| 工作流 | run id | 触发 | commit | 结论 | 链接 |
| --- | --- | --- | --- | --- | --- |
| ci | 51506040565 | push | ae7fd64 | success | https://github.com/slowalker-uhi/kanjia/actions/runs/51506040565 |
| ci | 51507297901 | push | 8294406 | success | https://github.com/slowalker-uhi/kanjia/actions/runs/51507297901 |
| ci | 51507725745 | push | 764c5a1 | success（rust / coverage-parity / test / docker 全绿） | https://github.com/slowalker-uhi/kanjia/actions/runs/51507725745 |
| release | 51508843813 | tag v0.36.87 | 764c5a1 | success（linux-amd64、rust-helper、image 冒烟、publish 7 资产） | https://github.com/slowalker-uhi/kanjia/actions/runs/51508843813 |
| integration | 51506071638 | workflow_dispatch | ae7fd64 | failure（早期版本，补丁前的旧工作流） | https://github.com/slowalker-uhi/kanjia/actions/runs/51506071638 |
| integration | 51507340514 | workflow_dispatch | 8294406 | success（含新步骤 A2/B1/C2） | https://github.com/slowalker-uhi/kanjia/actions/runs/51507340514 |
| integration | 51508884780 | workflow_dispatch | 764c5a1 | success（04:25:21→04:30:28Z；新步骤 event cover acceptance、storage card acceptance 均 success） | https://github.com/slowalker-uhi/kanjia/actions/runs/51508884780 |

说明：integration `51506071638` 是本轮第一次 dispatch，在 `ae7fd64` 上失败（新加的验收步骤尚未修正），随后修正验收脚本与工作流，`51507340514` 与 `51508884780` 均成功。失败 run 保留在历史里，不作为验收依据。

## 三、实际 diff

- `v0.36.86 → v0.36.87`（产品，`CODE-REVIEW-PACK-ROUND-64.zip` 的 `diffs/` 与 `meta.json`）：39 个产品文件，+6571 / −1277。代码包快照对齐产品提交 `764c5a1`（`docs/audits` 不入快照；文档提交见文末）。
- 自 `v0.36.86` 起的全量（含文档/审计）：49 文件，+7594 / −2282。
- 主要路径：`internal/store/segment_delete.go`（新）、`internal/runtime/runtime.go`、`volume_identity.go`、`recorder.go`、`thumbs.go`、`motion.go`、`auto_cover.go`、`cover_candidates.go`、`internal/store/events.go`、`cameras.go`、`schema.sql`、`internal/httpapi/event_coverage.go`、`handlers_housekeeping.go`、`handlers_system.go`、`crates/kanjia-media-core/src/cover_score.rs`、`internal/web/dist/assets/js/views/events.js`、`settings.js`、`scripts/production_housekeeping.py`、`deploy_guard.py`、`scripts/testing/event_cover_accept.py`、`storage_card_accept.py`、`.github/workflows/integration.yml`。

## 四、发布资产与生产映射

| 项 | 值 |
| --- | --- |
| release tar | `kanjia-image-v0.36.87.tar` 215,000,064 B，sha256 `1471f7529329f57aa1efa093705e72b9323a7b41f25f2e2f2597eb28c6140691` |
| manifest commit | `764c5a1cc01212e471157f4a1a1e94b4af197683` |
| 镜像内二进制 sha256 | `dfc52ebc12499b8a2ead4cbe7918e5beb96a3398666c8ea0a6d674e36c05efdd` |
| 镜像内 Rust helper sha256 / 协议 | `da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` / 3 |
| 生产容器镜像 | `sha256:55e871cfcbc313662e1f62f97bfb7b676ec94555f5f7d6840cdd88bd0663f886`（docker load 后本地/远端 tar sha 一致） |
| 生产启动 | 2026-12-24T04:30:37Z，restarts 0，healthy |
| 生产版本 | `v0.36.87 (764c5a1)`，二进制 sha256 与发布资产一致（deploy_guard post 0 失败） |
| 回滚 | v0.36.86 `sha256:570506d14a61…`（保留在主机，hk `rollback_known=true`） |
| 部署前后计数 | cameras 5→5、persons 3→3、faces 32→32、labels 3→3、segments 5740、lenses recording、clip 24521/24521 校验通过 |

核对方法：`gh release view v0.36.87 --json assets`；`docker inspect kanjia`；容器内 `/opt/kanjia/kanjiad -version` 与 `sha256sum /opt/kanjia/kanjiad`；`GET /api/system/info`；`runs/r64/guard-post*.txt`。

## 五、本轮没有做的事（如实记录）

- 生产上未对真实事件执行封面「应用/撤销」（按设计只在 LAB/CI 做），未做删除/断电/磁盘满等故障注入。
- Rust 基准（加速比）NOT_MEASURED。
- 生产自然 `motion_confirmed` 同帧封面样本在观察窗口内为 0（NOT_PROD_VERIFIED）。

文档提交 CI：`51512399126`（commit `7350f5bf743615d16c3123f414cc68fed4375f24`）。
