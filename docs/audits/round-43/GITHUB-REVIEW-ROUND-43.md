# GITHUB-REVIEW-ROUND-43 — 真实 GitHub 数据与源码复审

**采集时间**：2026-12-18T11:00Z 前后（UTC；本机 Asia/Shanghai +8）
**仓库**：`slowalker-uhi/kanjia`（public，默认分支 main）
**采集方式**：本机 `git ls-remote origin`、`git fetch`、`gh api repos/slowalker-uhi/kanjia/...`（compare / tags / runs / artifacts）、`gh release view`。

## 一、远端状态

| 项 | 值 |
|---|---|
| 远端 main（采集时） | `942fb9d7df920bb56a42e90c734ae89367dde51d`（v0.36.55 代码提交，其后为本轮审计文档提交） |
| 上一生产版本 | v0.36.54，commit `f53f1a38658dbeedf7a3ed9f0b7bd0c9a50adade` |
| Round 43 代码 tag | `v0.36.55`（annotated，tag object `d3d5d710a8acb9861f448b471856cd30b3dd8982` → commit `942fb9d`） |
| 上一个 tag | `v0.36.54` → `f53f1a3` |
| 前一个审计提交 | `7f421dbc1661a9222b3d962b3abe96624291d72a`（Round 42 文档收尾，main 在 Round 43 代码前的提交） |
| Release v0.36.55 | published 2026-12-18T10:45:46Z，非草稿、非预发布，5 个资产 |
| Release v0.36.54 | published 2026-12-18T08:15:12Z（publish job 失败后由 PATCH draft=false 发布） |

## 二、Release v0.36.55 资产

| 资产 | 字节 | sha256 |
|---|---|---|
| `kanjia-image-v0.36.55.tar` | 216,927,232 | `2e6b57fab03dcb64a0d1f7cc24b6c54cc6bfbb959800818c36fca97534b60f40` |
| `kanjiad-linux-amd64` | 21,557,200 | `89ccaa5dea832870ee7267ec2cfc0fda462c60a809de1d1463ea3ef6cbd3838c` |
| `kanjia-image-v0.36.55.manifest.json` | 620 | `c627aece…` |
| `.sha256` 两个 | 83 / 86 | — |

Manifest：commit `942fb9d`，run `slowalker-uhi/kanjia/50278656482`，`in_image_binary = 428c080de1ae4159dbae267d710f861aa755be498390859cec5a76a011336272`，`runner_image_id = sha256:b1f9f0013d911c77400dd6871366c0a11ae6d23fb4d1db1afc43df91172f84e9`。

## 三、CI / Release 运行

| run id | workflow | 结论 | head | 时间（UTC） |
|---|---|---|---|---|
| 50278656482 | release | success | 942fb9d | 10:43:24 → 10:45:49 |
| 50278650454 | ci | success | 942fb9d | 10:43:22 → 10:48:54 |
| 50261727128 | ci | success | 7f421db | 08:59:05 → 09:03:35 |
| 50252798653 | release | **failure**（v0.36.54 publish 步骤找不到自己的草稿；后经 PATCH draft=false 发布） | f53f1a3 | 08:00:16 → 08:03:00 |
| 50252749105 | ci | success | f53f1a3 | 07:59:54 → 08:04:57 |
| 50236203112 | ci | success | cd9b3e0 | 05:57:58 → 06:02:26 |
| 50229210151 | release | success | c725805 | 05:03:07 → 05:05:55 |
| 50229203459 | ci | success | c725805 | 05:03:04 → 05:08:29 |
| 50226117967 | release | success | c88f069 | 04:38:02 → 04:40:43 |
| 50226113176 | ci | success | c88f069 | 04:38:00 → 04:42:22 |

本轮无 Integration 工作流运行（与历轮相同）；真实媒体验证以 LAB 合成测试 + 生产日志/管道/短片证据为准。

## 四、Diff 范围与统计

| 口径 | 文件 | + | − |
|---|---|---|---|
| Round 43 产品子集（`7f421db..942fb9d`，排除 `docs/audits`） | 10 | 412 | 10 |
| Round 43 全量（`7f421db..942fb9d`） | 10 | 412 | 10 |
| v0.36.54 以来产品子集（`f53f1a3..942fb9d`） | 10 | 412 | 10 |
| v0.36.54 以来全量（含 Round 42 审计文档提交） | 20 | 3612 | 2668 |

提交：`942fb9d`（1 个代码提交），`7f421db` 为 Round 42 审计文档提交。口径明细见 `CODE-REVIEW-PACK-ROUND-43.zip` 的 `meta/scope.json`。

## 五、源码复审结论

- `internal/xiaomi/proto/miss/client.go`：`StartMedia` 新增 `"both"` 分支，`{"videoquality":Q,"videoquality2":Q,"enableaudio":a}`；`Lens2Flag = 0x1400000` 与 `LensOf(pkt)`；单通道分支未改。
- `internal/source/misssource/misssource.go`：`Run()` 在 `Channels>=2` 时走 `runShared`（单次拨号、一次 `StartMedia("both")`、`registerMotor`、按 `sharedLenses` 分发），通道 ≥3 仍 `runLens`；`sharedLenses` 对视频按 `LensOf` 映射 `#1/#2`，音频两路，其余忽略；重连退避沿用原逻辑。
- 风险与边界：假设双镜头为 `#1/#2`（标志位 0x1400000）；若未来出现通道 ≥3 的设备，第 3 路起仍逐镜头开会话；共享会话的音频同时投两路，两个镜头都会收到同一路音频（与 micam 修复一致）；未做多设备并发压力测试。
- 测试：miss 4 个单测、misssource 2 个单测；全量 Go 测试与 race 通过（见主报告）。
- 与旧版本对比：不改变录像/短片/AI 策略，不改 UI，不引入新依赖或数据库变更。

## 六、发布资产与生产一致性

- 发布 tar 下载到 `runs/r43/release55` 后 sha256 与 `.sha256`、manifest 核对一致（216,927,232 B / `2e6b57fa…`）。
- 生产镜像 `sha256:798cf09ca0db1059704d750c45c645f8d2ab0ca9bd29c77aa355e9243cc89fd9`（`docker inspect`），容器内 `/opt/kanjia/kanjiad` sha256 = `428c080d…` 与 manifest `in_image_binary` 一致（deploy_guard post 校验）。
- 运行版本 `/api/system/info`：`v0.36.55` / commit `942fb9d`，健康、restarts=0。
- 部署前基线镜像 v0.36.54（`6dba4631d143…`）保留作回滚；v0.36.53 已清理。

## 七、源码包

`CODE-REVIEW-PACK-ROUND-43.zip`：固定 commit `942fb9d` 的白名单源码快照（`snapshot/kanjia-942fb9d-source.zip`，tracked only，排除 `docs/audits` 历史）、Round 43 产品/全量 diff、meta（repo/release/compare/runs/tags/scope/manifest）、改动文件与上下文源码、`manifest.json`（逐文件 bytes/sha256）。`source/docs/` 与快照内 `docs/*.md` 中的十六进制镜头/相机 ID 已替换为 `lens-x` / `camera-x`（原仓库历史文档未改动）。不含生产配置、数据库、真实画面、人脸向量或历史审计报告。
