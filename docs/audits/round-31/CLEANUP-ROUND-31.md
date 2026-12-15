# 清理与资源治理 · Round 31

版本：`v0.36.39`（`f4c0982`）　时间：2026-12-15（Asia/Shanghai）

## 一、本轮本地数据

- 开工实测（15:51 +08）：`runs/` = **744,698,647 B**（R30 收尾值，与开工一致）。
- 本轮新增：下载 v0.36.38 / v0.36.39 发布 tar 与清单（`runs/r31/release`、`runs/r31/release39`，各 216,761,535 B）；截图 before/after（~1.4 MB）；`runs/r31/*.json`。
- 清理前实测：`runs/` = **1,179,672,223 B**（含两个发布归档）。
- 已删除（可重新下载）：`runs/r31/release`、`runs/r31/release39`。
- 清理后实测：`runs/` = **746,149,153 B**（约 711.6 MiB，低于 1 GiB）。
- 另按轮次约定移除 `docs/audits/round-29`、`docs/audits/round-30`（报告/证据在 git 历史 317a952…1ca98e9；round-29 的 ZIP 为 R28 AFTER 副本，已在 R28/R29 交付）。

## 二、生产（只登记，未清理）

- 镜像：`kanjia:v0.36.39`（运行，`ab1965cebaa7`）、`.38`（回滚，`32473449a9d1`）、`.37`、`.36`、`.35`、`.32`、`.30`；另有若干 `<none>` 悬空镜像。
- 备份：9 份 DB 备份（最新 `kanjia-20261215-161302.db`，v0.36.39 pre）、`config-20261210.yaml`、9 份 `env-*.bak`、`index.json`。
- 生产磁盘：15:09 实测 932G total / 144G used / 785G avail；`/tmp` 144M。

## 三、云端

- 新增 Release v0.36.38、v0.36.39 各 5 资产（长期保留）；本轮 CI/Release 临时 artifacts 未逐项盘点（PARTIAL）。

## 四、保护集

- 生产镜像 `.39`（当前）/`.38`（回滚）/`.37`/`.36`/`.35`/`.32`/`.30`；9 份 DB 备份；Release v0.36.36–v0.36.39 五资产；`docs/audits/round-31/`（报告、evidence、ZIP）；`runs/r31/session-checkpoint.md`、`runs/r31/shots-*`。

## 五、未做 / 范围

- 未做生产/云端 `.38/.39` 后的完整逐项清理（CI artifacts、悬空镜像、旧备份轮转评估）—— PARTIAL。
- 未触碰真实录像、数据库、人物库、事件、告警、配置、卷与灾备备份；未删除来源不明的镜像/卷/缓存。