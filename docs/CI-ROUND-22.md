# CI-ROUND-22 — 云端 CI、Integration 与 Release 的真实运行记录

仓库：`https://github.com/slowalker-uhi/kanjia`（Round 21 迁移后的唯一日常目标）
记录时间：2026-12-13（Asia/Shanghai）
判读原则：只有**按 run id 查到的真实运行**才算数；本地通过不能替代云端，云端通过也不能替代生产验收。

## 一、本轮运行清单

| 用途 | run id | 事件 / 分支 | head SHA | 结论 | 时长 | 关键作业 |
| --- | --- | --- | --- | --- | --- | --- |
| CI（文档提交） | 49103911520 | push / main | `1598943` | success | 4m01s | test, docker |
| CI（自动释放） | 49112862224 | push / main | `83959a6` | success | — | test, docker |
| **Integration（真实运行）** | **49112364053** | workflow_dispatch / main | `fbaeaf7` | **success** | — | `wall`：起实验室 → 加逻辑镜头 → 六格验收 → 同页 API → 布局扫描 → 上传证据 → 拆除 |
| CI（发布前） | 49113481402 | push / main | `5cbdd59` | success | 4m00s（13:08:42Z→13:12:42Z） | test success, docker success |
| Release（发布） | 49113485339 | push tag v0.36.25 | `5cbdd59` | success | — | `linux-amd64` success |

失败与修复（本轮之前那一次真实失败也一并保留，便于追溯）：

| run id | 失败点 | 根因 | 修复 |
| --- | --- | --- | --- |
| 49109314751 | Integration 的 “start media lab” | 容器以自身用户写 `config.yaml`，runner uid 读不了 → `PermissionError` | `c67f02d`：`patch_config` 在 `PermissionError` 时改用 `docker exec … sed -i -E` |

## 二、Integration 到底验了什么

`integration.yml`（dispatch + 每周 cron，`contents: read`，45 分钟上限）在 GitHub-hosted Linux 上：

1. 构建 `kanjia:lab`，用 `scripts/testing/medialab.py up --streams 2` 起 MediaMTX + 两路合成 RTSP；
2. `lab_lenses.py --count 6 --view-only 2` 把 2 路合成源映射成 6 个逻辑镜头（4 路开录像、2 路只看）；
3. `wall_accept.py` 用真实 Chromium 打开六格，要求 `playing >= 4` 且同页 `/api/health` 不超时；
4. 再跑 1/2/4/6/9/16 布局扫描，逐格记录 tile 数与播放数；
5. 上传 `integration-wall` 证据，最后无论如何都拆实验室。

按 run id 下载的产物（`gh run download 49112364053 -R slowalker-uhi/kanjia -n integration-wall`）实测：

| 布局 | tile | playing | 同页 API |
| --- | --- | --- | --- |
| 1 | 1 | 1 | 1.9–6.8 ms，0 超时 |
| 2 | 2 | 2 | 同上 |
| 4 | 4 | 4 | 同上 |
| 6 | 6 | **4** | 同上 |
| 9 | 6 | 4 | 同上 |
| 16 | 6 | 4 | 同上 |

**这张表说明的是布局与预算行为，不是六路并发能力**：6 个逻辑镜头只来自 2 路真实输入，第六格起按四路上限排队。把它写成“六路已通过”是错的，报告与 README 都按此口径。

## 三、CI 覆盖与未覆盖

已覆盖（云端真实执行）：

- 全仓 `go build ./...`、`go vet ./...`、`go test ./...`（Go 1.26.12，`CGO_ENABLED=1`）；
- 镜像构建与启动健康检查（无摄像头也能起）；
- 候选二进制构建 + `sha256sum` + `go version -m` 记录，作为 artifact 保留 7 天；
- 镜像 `docker save | gzip` 与镜像 ID 记录。

未覆盖（本轮如实登记）：

- **前端没有 npm 构建**：`internal/web/dist` 是原生 ES 模块，云端只跑 `scripts/check_js_syntax.py` 这类静态校验，不伪装成前端构建；
- 检测/人脸精度不在 CI 里：需要带标签样本，且生产画面不得出网（见 `AI-DETECTION-ROUND-22.md`）；
- axe/无障碍扫描仍在本地手工清单里，未进 CI。

## 四、产物与发布的关系

- Release 作业自己重新构建并测试一次（`release.yml` 的 “test before publishing”），**不复用 CI 的 artifact**；因此“CI 绿了”不等于“发布的是同一份字节”，需要用资产 SHA 与镜像内二进制哈希三方对齐（见 `ROUND-22-REPORT.md` 的身份表）。
- 本轮 Release 资产 `kanjiad-linux-amd64` 20,970,896 B / `sha256:32e85cdb…`，下载后本地重算一致；镜像内 `/opt/kanjia/kanjiad` 为 `e5ced3ca…`，与本地构建同源。

## 五、结论

云端 CI 与 Integration 本轮都是**真实运行且通过**，并真的抓到一个只在 runner 上出现的权限缺陷（KJ-R22-001）。但 Integration 目前只覆盖“布局 + 同页 API + 播放数”，**不覆盖检测精度、六路并发、RTSP 音视频同步**——这些仍是 NOT_RUN，原因写在主报告的未完成清单里。
