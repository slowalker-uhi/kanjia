# Round 25 云端 CI 与制品证据

仓库：`https://github.com/slowalker-uhi/kanjia`（GitHub-hosted runner，无 self-hosted）。所有数字来自真实运行的 run，按 run id 下载并本地复算。

## 一、运行一览

| 工作流 | run id | head | 事件 | 结论 | 用时 | 说明 |
|---|---|---|---|---|---|---|
| ci | 49188969893 | `0f383d4` | push | **success** | 3m0s | 候选提交：全量 `go test ./...`、vet、build、镜像构建 |
| integration | 49188979014 | `0f383d4` | workflow_dispatch | **success** | 3m49s | 合成媒体 + 真实 Chrome：六镜头墙与同页 API |
| release | 49189446363 | `2dbc1ef` | tag `v0.36.28` | **success** | 49s | 先跑测试再发布二进制 |
| image | 49189446421 | `2dbc1ef` | tag `v0.36.28` | **success** | 1m30s | BuildKit 直出 docker-archive，`export_seconds=62` |
| ci | 49189422746 | `2dbc1ef` | push | **success** | 4m4s | 发布后的文档提交 |

## 二、Integration 实际做了什么

`medialab.py up --streams 2`（MediaMTX + 2 路合成 RTSP + 候选镜像）→ `lab_lenses.py --count 6 --view-only 2`（6 摄像头 / 6 逻辑镜头 / 4 录制）→ `wall_accept.py` 逐个布局验收 → 上传 `integration-wall` artifact。

| 布局 | 瓦片 | 播放 | 同页 `/api/health` 最慢 | 超时 |
|---|---|---|---|---|
| 1 | 1 | 1 | 2.9 ms | 0 |
| 2 | 2 | 2 | 2.7 ms | 0 |
| 4 | 4 | 4 | 2.6 ms | 0 |
| 6 | 6 | 4 | 2.9 ms | 0 |
| 9 | 6 | 4 | 2.3 ms | 0 |
| 16 | 6 | 4 | 2.5 ms | 0 |

6/9/16 布局是"6 个瓦片、4 路在播、2 路等待资源"——这是**降级后的真实能力**，不是六路并发。artifact 已按 run id 下载到 `runs/r25/integration-artifacts/`，脱敏副本在 `docs/audits/round-25/evidence/integration-artifacts/`。

## 三、镜像：构建一次、原样部署

| 身份对象 | 值 |
|---|---|
| 运行者（containerd 存储）镜像 ID | `sha256:189250d7529bd5e45af2aa4b00917222d1825f86e4b301647633a7cfae9c3897` |
| 归档内 config 摘要 | `sha256:0717c7ba942e743e9fef2614645b0b19fcf28f9da1f59737d779f4ec499fe50d` |
| 生产 `.Image` | 同值 —— 说明部署的就是这份字节 |
| 归档 tar | 216,721,920 B，sha256 `00267b2f7eb96794f96230ab58206756e93876f169ba8084268e558ba9a7b442` |
| 镜像内 `/opt/kanjia/kanjiad` | `59fa828e0884968d7f564ff8630bfb16dbf7eed8cf9f7f4b43f8f330857d892f` |
| `-version` | `kanjia v0.36.28 (2dbc1ef) linux/amd64 go1.26.12` |
| rootfs diff_ids | 5 个，与归档 config 完全一致 |

- 构建方式：`docker buildx create --driver docker-container` + `docker buildx build --output type=docker,dest=dist/kanjia-image.tar`（不再 `docker save`）。Round 23 两次 `docker save` 都被超时取消，本轮 62 秒导出完成。
- 归档 216,721,920 B 已作为 Release 资产追加（`kanjia-image-v0.36.28.tar`、`.sha256`、`.manifest.json`），避免 7 天后 artifact 过期后生产跑着一份"取不回来"的镜像。
- 部署前在本机 `docker load` 过同一份归档并做冒烟（`-version` 与镜像内 sha256），部署后核对生产 `.Image` 与归档 config 摘要相同。

## 四、Release 资产

| 资产 | 大小 | GitHub digest |
|---|---|---|
| `kanjiad-linux-amd64` | 21,003,728 B | `sha256:1d99062aa8b8da71b8d2763d49a75c93301047a222ddea4886c8a929e748820f` |
| `kanjiad-linux-amd64.sha256` | 86 B | `sha256:21644c773015b6a434b9e51bae1d89a7718636a92f44bf75883745f7ec746117` |
| `kanjia-image-v0.36.28.tar` | 216,721,920 B | `sha256:00267b2f…` |
| `kanjia-image-v0.36.28.tar.sha256` | 92 B | — |
| `kanjia-image-v0.36.28.manifest.json` | 1,439 B | — |

## 五、CI 没有覆盖的部分

- 前端没有 npm 构建（`internal/web/dist` 是源码）：前端校验只有 `scripts/check_js_syntax.py`，**N/A** 而不是"通过"。
- Integration 不加载检测模型（实验室镜像没有 ONNX 权重），检测相关验证在本机 Linux 容器里做，证据见 `AI-DETECTION-ROUND-25.md`。
- axe / WCAG 自动检查未接入。
- 6 路并发是"6 个瓦片 4 路播放"的降级能力；9/16 只验证布局。
- `release` 工作流会重新跑测试再打包，而不是复用 ci 的 artifact（已知设计，报告里如实写明）。

## 六、遗留

- `image.yml` 仍只在 tag 推送或手动触发时运行；PR 不产出镜像（避免浪费额度）。
- 产物保留 7 天；长期保存依赖 Release 资产（本轮已做）。
