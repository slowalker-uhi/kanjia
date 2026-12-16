# 三环境清理 · Round 32

时间：2026-12-16（Asia/Shanghai）　清理前基线来自 `runs/r32/` 的逐项清单；机器可读清单见 [cleanup-manifest-round-32.json](cleanup-manifest-round-32.json)。

## 一、保护集（先定交集，再逐项删）

- 生产当前镜像 `kanjia:v0.36.40`（`sha256:089bc311…0c7`）与唯一回滚镜像 `kanjia:v0.36.39`（`sha256:ab1965ce…02c7`）。
- 生产数据库备份 9 份（清理前）→ 10 份（清理前另做一份部署前备份 `kanjia-20261216-104104.db`），全部保留。
- 真实录像、事件、人物库、人脸、人工标注、告警、用户配置、卷：**未触碰**。
- 正式 Release `v0.36.36`–`v0.36.40` 的资产：未删除任何 Release / tag。
- 云端 CI / Release 运行产物保护 run：`49703419337`（v0.36.40 release）、`49703413226`（main 6f41fc0 CI）、`49494268065`（v0.36.39 release）、`49494253041`（v0.36.39 关联 CI）→ 保留 8 个 artifact。
- 本轮审计目录 `docs/audits/round-32/` 与 `runs/r32/` 下的脚本、流程 JSON、LAB 日志。

## 二、本机（Windows 工作区）

| 项目 | 清理前 | 清理后（清理当时） | 现在 |
|---|---|---|---|
| `runs/` 体积 | 1,004,700,545 B | 4,796,700 B | 4,866,630 B（清理后补写了少量脚本/证据；门限 ≤1GiB） |
| `runs/` 条目 | — | 删除 691 项 | — |
| `docs/audits/round-31/` | 17 个文件 + 旧 ZIP（6,057,317 B） | 整个文件夹删除 | 不存在 |

- 删除内容：历史 `runs/rNN/` 运行目录与根目录下旧脚本/截图采集产物、`runs/r32/release/` 下的镜像 tar（216 MB）与二进制（21 MB）、LAB 测试视频（4.6 MB）、R31 截图解包目录；`docs/audits/round-31/` 全部 17 个文件（6 份报告/清单、10 份 evidence JSON、旧 R31 ZIP）。
- 保留：`runs/r32/`（脚本、before/after 截图采集、flow JSON、probe JSON、清理日志）、`runs/r32_shots.py`、`runs/r32_probe.py`、`runs/r32/release/` 的校验文件（sha256/manifest，小文件）。
- R31 旧 ZIP 说明：旧包（22px 模糊，`KANJIA-UI-ROUND-31-v0.36.39.zip`）随 round-31 文件夹整体删除，不再分发；替代包 `KANJIA-UI-ROUND-31-v0.36.39-REDACTED.zip` 已在本轮目录（用 R32 开工时同一生产 v0.36.39 `f4c0982` 的 BEFORE 采集重做，不透明遮罩），无法从旧包素材二次脱敏。
- 历史报告可从 git 历史取回（`git show <commit>:docs/audits/round-31/…`）；截图包不入库，旧包删除后不可恢复，所有者已在本轮前收到。

## 三、生产（HOST）

| 项目 | 清理前 | 动作 | 清理后 |
|---|---|---|---|
| kanjia 镜像 tag | 8 个：.40/.39/.38/.37/.36/.35/.32/.30 | `docker rmi` 旧 6 个（.38/.37/.36/.35/.32/.30，每个 572 MB） | 2 个：.40（当前）、.39（回滚） |
| 悬空镜像 | 218 个（全部 kanjia：1 个 entrypoint `kanjiad` + 217 个 `/opt/kanjia/entrypoint.sh`） | 逐项 `docker rmi` | 0 |
| `/tmp` 部署 tar | `/tmp/kanjia-image-v0.36.40.tar`（216,764,928 B） | 删除 | 不存在 |
| DB 备份 | 9 份 | 新增部署前备份 1 份，全部保留 | 10 份 |
| 磁盘 `/vol5/1000` | 932G / 127G used / 802G free | — | 932G / 127G / 802G（14%） |
| Docker df | — | — | 12 images / 14.07 GB；build cache 10.19 GB 保留 |

- 未做 `docker system prune -a` / `docker volume prune`；build cache 归属不明且不影响容量下限，未动。
- 清理脚本 `runs/r32/clean-remote.sh`，日志 `runs/r32/cleanup-remote.log`；逐项失败计数 0。

## 四、GitHub 云端 artifacts

- 清理前：60 个 artifact，共 5,971,920,120 B（逐项 id / run / bytes / 过期时间在 `runs/r32/artifacts.json` 与 manifest 的 `github_artifacts.deleted/kept`）。
- 删除：52 个（5,085,216,300 B），全部成功；保留保护 run 下 8 个（886,703,820 B）。
- 工具：`gh api` 逐项删除（`runs/r32/clean_artifacts.py`），结果 `runs/r32/artifacts-cleanup.json`；未触碰 Release 资产。

## 五、清理后最终复验（2026-12-16T03:11Z，只读）

- 容器：`kanjia` `kanjia:v0.36.40`，running / healthy，Restarts=0，Started 2026-12-16T02:44:36Z。
- 版本：`kanjia v0.36.40 (6f41fc0) linux/amd64 go1.26.12`，镜像内二进制 sha256 与发布一致（`fd3d6ee6…bb21b`）。
- `/api/health` → `ok:true`，uptime 1624s；相机 5、镜头 6、3 路有录像段推进、7 天事件 7871、人物 3、人脸 15。
- 回滚资产在位：`kanjia:v0.36.39` 镜像 + Release `v0.36.39` + 10 份 DB 备份。
- 未发现新增 ERROR 行；两路离线相机告警为历史既有状态（`KJ-UI-R32-001` 相关）。

## 六、未清理 / 保留项与原因

- Docker build cache 10.19 GB：来源与复用价值未逐项确认，容量充足（余 802 GB），不做全局 prune。
- 本地 `kanjia:v0.36.32/.30/.28` 与 `golang:1.26-bookworm`：本机开发/构建依赖或来源需再确认，未删。
- 保护 run 的 8 个 artifact：本轮发布/验收证据链需要，保留至过期。
- R31 历史报告：本地已清，git 历史保留（按约定）。
