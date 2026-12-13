# 清理记录 — Round 23

三阶段、同一把尺子、两个环境。数字全部来自本轮实测；逻辑删除与物理回收分开写。

## 一、主机（开发机）

| 阶段 | `runs/` | 说明 |
|---|---|---|
| START | 762,238,538 B | Round 22 结束 |
| PRE_CLEANUP | 3,298,330,021 B | 本轮两套截图、LAB 目录、镜像 tar、发布二进制都在 |
| AFTER_CLEANUP | **815,560,334 B** | 释放 2,482,769,687 B |

逐项合计 2,482,969,209 B，比实测差值多 199,522 B——清理窗口内新写入的文件（`cleanup-host.json`、重建的索引）。这个差额不是估算，是两个数相减。

删除对象（精确路径）：`runs/r23/ui-production-before`、`ui-production-after`、`lab-23`、`assets`、`runs/r22/assets/v0.36.26.tar.gz`、`runs/lab`、运行记录 JSON、镜像 `kanjia:r23`、容器 `kj-nvr/kj-pub1/kj-pub2/kj-rtsp`、网络 `kj-lab`。

保护集（动态核对，不写死 tag）：本机镜像 `kanjia:v0.36.26` 与 `kanjia:v0.36.25` 必须存在，缺一即中止；ZIP 必须通过 `zipfile.testzip()` 且同时含 BEFORE/AFTER 成员，否则不删任何截图。本轮两项均满足。

保留：`runs/r23/KANJIA-UI-ROUND-23-v0.36.26.zip`（唯一截图证据）、`lease-evidence.json`、`event-attribution.json`、`integration/`（云端工件副本）。

## 二、生产（NAS）

| 阶段 | 镜像 | 备份 | 磁盘 |
|---|---|---|---|
| START | v0.36.25、v0.36.24 | 3 | 179 G 已用 / 750 G 可用 |
| PRE_CLEANUP | v0.36.26、v0.36.25、v0.36.24 | 3 | 178 G / 752 G |
| AFTER_CLEANUP | **v0.36.26、v0.36.25** | **3** | 178 G / 752 G |

- 备份轮转：`rotate_backups.py --keep 2 --min-valid 2 --apply` 的结果是 **3 份全保留**，因为三份都是 `pre-upgrade` 用途、属于保护集。没有为了凑 2 份删掉唯一恢复点。
- 删除：镜像 `kanjia:v0.36.24`（4 层）、`/tmp` 上传物（tarball、部署脚本、轮转工具）。
- `df` 未下降：删标签与备份是逻辑删除，录像仍在增长，层还有共享。不宣称物理空间回收；录像增长量未单独测量，记为 `null`。

## 三、云端

- 工件：`integration-wall`（运行 49123622041，7 个 JSON）已下载留档；发布资产 `kanjiad-linux-amd64` 与 `.sha256` 保留在 Release。
- 本轮**没有**产生镜像工件（KJ-R23-001），也没有删除任何云端对象。

## 四、清理后复验

- 生产：`kanjia v0.36.26 (03e402b)`、`running`、`restarts=0`、三路录像在 0.3 分钟前写入、`/api/health` 200。
- 本机：`runs/` 815,560,334 B；C: 371.89 GB 可用；镜像 `v0.36.26` + `v0.36.25`。
- 未验证：回滚镜像 `v0.36.25` 的隔离启动（`-version` 只能证明二进制能跑）。这一项仍待下一轮用隔离副本验证 DB 兼容与最小业务。
