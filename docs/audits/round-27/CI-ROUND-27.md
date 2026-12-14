# 云端 CI 与发布 · Round 27

时间：2026-12-14（Asia/Shanghai）　仓库：`slowalker-uhi/kanjia`
所有数字来自 GitHub Actions 的真实 run，按 run id 可查；没有跑的不写成跑过。

---

## 一、本轮的 run

| run id | 工作流 | 事件 | head | 结论 | 说明 |
|---|---|---|---|---|---|
| 49213516060 | ci | push | `671039a` | success | 上一轮文档提交的基础门禁 |
| **49213362319** | integration | schedule | `6b0f2c7` | **failure** | 失败在 `wall` job 的 **install ffmpeg** 步骤，是 runner 装包问题，不是代码；同一提交的本地与生产验证均已通过 |
| **49210550242** | ci | push | `6b0f2c7` | **failure** | 失败在 `test` job 的 **race (core packages)** 步骤；下一个提交 `671039a` 只改文档，同一 race 步骤通过 → 记为一次不稳定的 race 结果，登记 KJ-R27-004（OPEN，未定性） |
| 49243560602 | ci | push | `d1c041f` | success | v0.36.31 候选（发布文档提交） |
| **49243567007** | release | push | `d1c041f` | **failure** | `linux-amd64` 成功、`pagesmoke` 失败、`publish` 被跳过 → **没有创建 Release** |
| 49243567020 | image | push | `d1c041f` | success | 生成了 .31 的镜像工件，但因为没有 Release，该工件未长期保存 |
| 49244955001 | ci | push | `a6c24f5` | success | 最终候选 |
| **49244963201** | image | push | `a6c24f5` | **success** | `export_seconds=64`，BuildKit 导出 → 工件 `kanjia-image-v0.36.32` |
| **49244963205** | release | push | `a6c24f5` | **success** | 三个 job 全绿：`linux-amd64` 08:31:39→08:32:32、`pagesmoke` 08:31:40→08:32:34、`publish` 08:32:36→08:32:44 |

### v0.36.31 为什么没有 Release

`pagesmoke` job 起了一个全新数据目录的实例：首启后 `/api/auth/status` 返回 `must_change_password: true`，`middleware.go:215` 除状态与改密外一律 403，于是七个路由全部渲染成登录页——锚点全 false、没有 JS 报错。门禁按设计判失败，Release 因此没有创建。

修复：workflow 在烟测前先完成首次运行（`POST /api/auth/password {"old","new"}`）。本地用同一路径在全新实例上验证通过（`runs/r27/page-smoke-fresh.json`，`ok true`，七路由锚点全 true），随后 `a6c24f5` 的 release run 三 job 全绿。

标签 `v0.36.31` 按仓库规则保留在原位，未移动、未删除；其说明记在 `docs/release-notes-v0.36.32.md` 第九节。

---

## 二、门禁分层（本轮的变化）

| 层级 | 内容 | 位置 |
|---|---|---|
| PRE_DEPLOY | 编码 / 凭据 / 构建 / vet / 测试 / race / govulncheck（`scripts/gate.sh`） | ci |
| PRE_DEPLOY | **前端 imports 静态检查**（本轮新增 `scripts/check_js_imports.py`） | ci + `gate.sh`（`WITH_NODE=1`） |
| PRE_DEPLOY | **真实浏览器页面烟测**（七个路由必须渲染出业务锚点、无 JS 报错、无 4xx/5xx） | release 的 `pagesmoke` job，`publish` 依赖它 |
| POST_DEPLOY | 部署后健康、版本、业务计数、录像推进、ERROR 计数 | `scripts/deploy_guard.py post` |
| OPTIONAL | 六路并发、9/16 宫格、axe | 未纳入门禁 |

为什么把烟测放进 **release** 而不是只放 ci：v0.36.29 的事故正是「模块能解析、运行时抛错」，静态检查全绿也没拦住。release 是本轮唯一会把同一份二进制推到生产之前的最后一道门。

为什么 `check_js_imports.py` 需要单独存在：它抓的是「用了没导入的导出符号」。用 `runs/r27/import_proof.py` 把 `views/overview.js` 的 `import { lensState } from "../lensstate.js";` 删掉，检查器精确报出 `uses lensState but never imports it`（1 处，退出码 1）——v0.36.29 的缺陷可以用静态方式复现。

---

## 三、镜像身份与长期保存

| 项 | 值 |
|---|---|
| 工件 | `kanjia-image-v0.36.32`（run 49244963201 下载） |
| tar | 216,733,696 B，`sha256 2cccdbbeba28e8945411bbf77d2b1275fd1d1696dc27034c606252902db6f2b1` |
| runner（containerd）镜像 id | `sha256:5aa7318b2557b545f091d654fe1abe34584dcd54afc2bc016010cf54f8e45e33` |
| `-version` | `kanjia v0.36.32 (a6c24f5) linux/amd64 go1.26.12` |
| 镜像内 `/opt/kanjia/kanjiad` | `288f925b8857e023b9f55211d853a78b19f64fdcb7fabc7c65085d5e2ca42f78` |
| 生产 `docker image inspect` id | `sha256:9ec314cb358f063dce97ed81cb45f09eab708e6e1beb298604adbac8434446ab` |
| 生产 rootfs diff_ids | `606229031e76a82c…`、`ac4b89b96ee04207…`、`396097c377730cb7…`、`04fa8d084aea028e…`、`5f70bf18a0860070…` |
| 部署方式 | 下载同一 tar → 校验 sha256 → `docker load` → `docker compose up -d --no-build`，**未重建、未改标签内容** |

身份说明：生产用的是 classic store，`.Image` 报的是镜像配置对象摘要；runner 用 containerd store，报的是另一套 id。**同一个 tar 在两个 store 下必然不同 id**，所以身份只用三件事证明：tar 的 sha256、`-version` 打出的版本+commit、镜像内二进制 sha。三者都与云端工件一致。

长期资产：`.32`、`.31`（无 Release，仅工件）、`.30`、`.29`、`.28`、`.27` 的镜像 tar 与清单都在 Release 上，7 天 artifact 过期不影响。

---

## 四、本轮 CI **没有**覆盖的东西

| 项 | 状态 | 原因 |
|---|---|---|
| 真模型推理（A/B 对照） | NOT_RUN | CI 不加载 AI 权重；本轮 A/B 在本机实验室跑（真实权重、真实 ONNX Runtime） |
| 六路并发、9/16 宫格真实并发 | NOT_RUN | integration 用 2 路合成源映射 6 个逻辑镜头，最多同时播 4 路 |
| 前端打包 | N/A | 前端是无构建步骤的 ES 模块，`go:embed` 直接打进二进制 |
| JS 语法以外的运行时行为 | 部分 | 语法检查是静态的；运行时靠 `pagesmoke` 与 `integration` |
| 数据库迁移兼容 | NOT_RUN | 需要旧版本库做对照；本轮无 schema 变更 |
| `race` 结果的稳定性 | 待观察 | 见 KJ-R27-004：同一代码一次失败一次通过 |

---

## 五、遗留

- KJ-R27-004（race 门禁单次失败）：保持 OPEN，没有改动 `-race` 的目标范围。下次失败需要先留日志再判断。
- 49213362319 的 `install ffmpeg` 失败属于 runner 环境，未做重试；下一轮集成需确认该步骤稳定。
- `v0.36.31` 的镜像工件已过期，若日后需要可从 tag 重新构建；Release 缺失是有意保留的失败痕迹。
