# 清理与资源治理 · Round 30

版本：`v0.36.37`（`2fa4f98`）　时间：2026-12-15（Asia/Shanghai）

---

## 一、本轮数据

- 开工实测（15:09 +08，`runs/`）：**982,536,032 B**（含 `runs/r30/release` v0.36.36 下载与 `runs/r30/release37` v0.36.37 下载）。
- 中途实测（15:22 +08）：**1,220,404,811 B**（两版发布 tar + 二进制共约 475 MB 在 `runs/r30/release*`）。
- 已删除（可重新下载的发布资产，已确认 Release 页面可取）：`runs/r30/release`（237,852,613 B）、`runs/r30/release37`（237,853,551 B）。
- 最终同范围实测（15:24 +08，`runs/`）：**744,698,647 B**（≈710.2 MiB，低于 1 GiB）。
- 相对 R29 收尾 741,920,393 B 增加 2,778,254 B（`runs/r30/` 的 baseline、探针 JSON、checkpoint 与小脚本，及 `runs/r29` checkpoint 更新）。
- 生产磁盘：932G total / 144G used / 785G avail（15:09 实测，单位 GiB 由 `df -h` 输出取整）；`/tmp` 144M；内存 15716M total / 7859M used。

## 二、生产与云端新增（只登记，未清理）

- 生产新增镜像 `kanjia:v0.36.36`（`sha256:aebf24a7…`，回滚目标）与 `kanjia:v0.36.37`（运行中，`sha256:b9e149b0…`）；旧 `.35/.32/.30` 与多个 `<none>` 悬空镜像保留。
- 生产新增备份：`kanjia-20261215-143755.db`（v0.36.36 pre）、`kanjia-20261215-151159.db`（v0.36.37 pre）。共 8 个 DB 备份 + 3 个 `.env` 备份 + `index.json`。
- 云端新增：Release v0.36.37 五资产（长期保留）；v0.36.36 五资产；CI/Release 运行产生的临时 artifacts 未逐项盘点（PARTIAL）。
- `runs/r30/release*` 对应的 tar 可从 Release 重新下载，已删；`runs/r30/*.json` 小证据保留。

## 三、保护集

- 生产镜像 `.37`（当前）/`.36`（回滚）/`.35`/.32`/`.30`；8 份 DB 备份；Release v0.36.36 与 v0.36.37 五资产；`docs/audits/round-29/`（报告、evidence、ZIP）与 `docs/audits/round-30/`；`runs/r30/session-checkpoint.md`。

## 四、未做 / 范围

- 未做生产/云端 `.37` 后的完整逐项盘点与清理（CI artifacts、悬空镜像、旧备份轮转评估）——PARTIAL；本轮仅删除本地可重下载的发布归档。
- 未触碰真实录像、数据库、人物库、事件、告警、配置、卷与灾备备份。
- 未删除来源不明的镜像/卷/缓存（含他项目 Docker cache）。