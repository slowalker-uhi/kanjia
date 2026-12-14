# Round 26 云端 CI / Integration 证据

仓库：`https://github.com/slowalker-uhi/kanjia`。以下每个 run 都是真实运行，按 run id 可下载。

## 一、本轮全部运行

| 工作流 | run id | head | 结论 | 作业 |
|---|---|---|---|---|
| ci | 49206338020 | `35177e3` | success | docker success、test success |
| release | 49206343254 | `35177e3` | success | linux-amd64 success（发布 v0.36.29 二进制） |
| image | 49206343283 | `35177e3` | success | image success，导出 57 s |
| integration | 49206402471 | `35177e3` | success | wall success |
| ci | 49209429698 | `2f1133f` | success | docker success、test success |
| release | 49209434476 | `2f1133f` | success | linux-amd64 success（发布 v0.36.30 二进制） |
| image | 49209434474 | `2f1133f` | success | image success，导出 73 s |
| integration | 49209454642 | `2f1133f` | success | wall success |

`2f1133f` 是 v0.36.30 的候选提交，也是最终部署的提交：CI、Release、Image、Integration 四个工作流都跑在它上面，不存在「用上一个成功 run 顶替候选」的情况。

## 二、镜像产物（云端构建，原样部署）

| 项 | v0.36.29 | v0.36.30 |
|---|---|---|
| artifact | `kanjia-image-v0.36.29` | `kanjia-image-v0.36.30` |
| run id | 49206343283 | 49209434474 |
| tar | 216,725,504 B `d35913c5…` | 216,724,992 B `0397f3af…` |
| runner 镜像 ID | `sha256:eb12e26114dd…` | `sha256:177875b664de…` |
| `-version` | `kanjia v0.36.29 (35177e3)` | `kanjia v0.36.30 (2f1133f)` |
| 镜像内二进制 | `cd029be4bba0…` | `a17072fd5cef…` |
| 生产 `.Image` | `sha256:13403a87e19a…` | `sha256:1468ddb4f77d…` |

身份对账方式：`docker load` 后 `-version` 与镜像内 `/opt/kanjia/kanjiad` 的 sha256 与 artifact 内记录一致，生产 `.Image` 与归档 config digest 一致，tar 的 sha256 在传输两端一致。`docker image inspect .Id` 跨守护进程不可比，不作为证据。

v0.36.30 的镜像归档已追加到 Release（二进制资产未被替换）：

| 资产 | 大小 | digest |
|---|---|---|
| `kanjiad-linux-amd64` | 21,007,824 B | `sha256:5b5746198ee0…` |
| `kanjiad-linux-amd64.sha256` | 86 B | `sha256:c039d55d75d3…` |
| `kanjia-image-v0.36.30.tar` | 216,724,992 B | `sha256:0397f3af7a76…` |
| `kanjia-image-v0.36.30.tar.sha256` | 92 B | `sha256:11a75240f3ed…` |
| `kanjia-image-v0.36.30.manifest.json` | 858 B | `sha256:ebb3e957f1ee…` |

v0.36.29 同样 5 件 / 237,734,752 B。两个 Release 合计 475,468,604 B。

## 三、Integration 覆盖了什么

`wall` 作业（2 路合成 RTSP → 6 个逻辑镜头，4 个录制）：

| 布局 | 平铺数 | 出帧数 |
|---|---|---|
| 1 | 1 | 1 |
| 2 | 2 | 2 |
| 4 | 4 | 4 |
| 6 | 6 | 4 |
| 9 | 6 | 4 |
| 16 | 6 | 4 |

同页 `/api/health` 最大 2.3–2.9 ms，六个布局 **0 次超时**。

本轮新增：`page smoke (every route renders)` —— 真实 Chrome 打开七个路由，要求业务锚点、无 JS 错误、无错误横幅、无非预期 4xx/5xx。

## 四、Integration 没有覆盖什么

- 不加载 AI 模型（合成源 + 无标注，检测准确率不在 CI 里）。
- 不覆盖六路同时出帧（四路是产品上限）。
- 不覆盖人脸识别、RTSP B/C/D 同步、导出取消、共享转码。
- 前端没有 npm 构建，**N/A**；`check_js_syntax.py` 只是静态语法，抓不到本轮那种「调用了没导入」——所以才有页面冒烟。
- Release 工作流仍会重跑测试并重新构建二进制；它不重用 ci 的 artifact，这一点在发布说明里写明。

## 五、门禁分层

| 层 | 内容 | 结果 |
|---|---|---|
| PRE_DEPLOY | `ci` test+docker、`release` 构建、`image` 导出、`guard.py pre` 13 项 | 全过 |
| POST_DEPLOY | `guard.py post`（版本、业务计数、录像推进、ERROR 数）、`page_smoke` | 0 失败 |
| OPTIONAL | Integration 布局/接口、LAB 镜头状态、隔离回滚 | 通过 |
| ACCEPTED_RISK | 四路上限、`ai.tiles` 关闭、人脸旧特征只改文案 | 所有者长期方向内 |
| N/A | npm 构建、axe | 见上 |
