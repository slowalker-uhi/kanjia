# 三环境清理记录 · Round 33

时间：2026-12-16（Asia/Shanghai）　版本：`v0.36.42`（`1a7a8a4`）　证据：`cleanup-manifest-round-33.json`

原则：同轮同范围同口径；只删本轮回滚/实验/发布中已确认不再需要的项目自有资源；保留当前与上一回滚版本、正式 Release 五资产、全部 DB 备份与唯一证据；不全局 prune、不按通配符删生产资源、不碰其他项目容器。

---

## 一、本地（工作区 + 本地 Docker）

| 项 | 清理前 | 清理后 |
|---|---|---|
| `runs/` | 约 1,484.5 MB（`runs/r33` 1,478.2 MB + `runs/r32` 6.3 MB） | **8,821,328 B**（约 8.4 MB；保留 `runs/r33` 脚本、日志、流程/证据 JSON） |
| `runs/r33/lab` | 873,296,977 B（合成流 + LAB NVR 数据卷） | 已删 |
| `runs/r33/release`、`release42`、`rollback39` | 237,897,669 + 237,897,157 + 237,859,781 B（发布资产/回滚副本） | 已删（成品在 GitHub Release 与 `docs/audits/round-33/evidence/`） |
| `runs/r33/privacy` | 7,753,738 B（隐私包构建中间目录） | 已删（成品 `PRIVACY-CORRECTIONS-ROUND-33.zip`） |
| `runs/r32`、`runs/r32_probe.py`、`runs/r32_shots.py` | Round 32 运行目录与脚本 | 已删（Round 32 报告在 git 历史） |
| `docs/audits/round-32/` | 7,684,586 B（12 文件，含 3 个 ZIP） | 已删（上一轮本地整体清除；报告在 git 历史，截图/源码包已按所有者要求清除，纠正版在 `PRIVACY-CORRECTIONS-ROUND-33.zip`） |
| 本地 Docker 镜像 | kanjia:v0.36.42/.41/.39/.32/.30/.28（6 × 810MB）+ golang:1.26-bookworm | 删除 6 个 kanjia 镜像；保留 `golang:1.26-bookworm`（构建工具镜像） |
| 本地 Docker 容器/网络 | kj-nvr、kj-pub1、kj-pub2、kj-rtsp、网络 kj-lab | 全部删除（medialab.py down + 手动删 kj-rtsp/kj-lab）；其他项目容器（fundana-*、exited 容器等）未触碰 |
| 审计目录 | `docs/audits/round-32/`、`round-33/` | 只保留 `docs/audits/round-33/` + `README.md` + `MEDIA-PIPELINE-BASELINE.md` |

## 二、生产（NAS，容器 `kanjia`）

| 项 | 清理前 | 清理后 |
|---|---|---|
| kanjia 镜像 | v0.36.42（`52f9b50f695a`）、v0.36.41（`b09f9ea4e892`）、v0.36.40（`089bc31185f2`）、v0.36.39（`ab1965cebaa7`），各 572MB | 删除 **v0.36.40、v0.36.39**；保留 **v0.36.42（当前）+ v0.36.41（回滚）** |
| 悬空镜像 | 0 | 0 |
| `/tmp` 发布 tar | `kanjia-image-v0.36.41.tar`（216,770,048 B）、`kanjia-image-v0.36.42.tar`（216,769,536 B） | 已删 |
| DB 备份 | 12 份（kanjia-20261213-003442.db … kanjia-20261216-212031.db）+ env 备份 + index.json | **全部保留 12 份**（自动部署前 `VACUUM INTO` 备份，约 160MB；161302/104104 被 R31/R33 隔离恢复证据引用，不做轮换删除） |
| 磁盘 /DATA | 932G 总 / 118G 用 / 811G 余 / 13% | 932G / 118G / 811G / 13% |
| docker system df | 14 images 15.06GB（reclaimable 5.202GB），build cache 10.19GB | 12 images 14.07GB（reclaimable 4.208GB），build cache 10.19GB（来源未逐项确认，保留未动） |
| 最终复验 | — | 容器 `kanjia kanjia:v0.36.42 Up (healthy)`，restarts=0，镜像 `sha256:52f9b50f…a059904`，`kanjia v0.36.42 (1a7a8a4) linux/amd64 go1.26.12`，`/api/health` ok（uptime 1468s），3 路录像在写、5 相机、12 备份 |

## 三、云端（GitHub Actions artifacts / Release）

| 项 | 清理前 | 清理后 |
|---|---|---|
| Actions artifacts | 18 个，1,993,691,747 B | **8 个，886,751,189 B**（受保护 run：49805194114、49805185360、49791043312、49791035629） |
| 删除 | 10 个 artifact，1,106,940,558 B（0 失败） | 属于 49709136120、49703413226、49703419337、49494253041、49494268065；对应 Release 资产仍在 GitHub Release，可重新下载 |
| Release | v0.36.42、v0.36.41 等 5 资产正式发布 | 全部保留 |

## 四、未做 / 保留

- 未删真实录像、数据库、人物库、事件、标注、告警、配置、卷或手动/灾难恢复备份。
- 未删 `golang:1.26-bookworm` 本地镜像、生产 build cache 10.19GB（来源未逐项确认）。
- 未对 12 份 DB 备份做轮换：没有可证明「冗余且可重复」的更强证据，本轮全部保留。
- 未触碰其他项目容器/网络/卷。
- `docs/audits/round-32/` 删除后，历史报告在 git 历史（提交 `d7c41ad`）；截图包与源码包（R32 原版）本地不可恢复，纠正内容在 `PRIVACY-CORRECTIONS-ROUND-33.zip`。
