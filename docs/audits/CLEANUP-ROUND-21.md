# Round 21 清理报告

- 环境：本机开发目录 `C:\Users\nick\Documents\micamera\kanjia`（Docker Desktop，DockerRootDir `/vol6/docker`）与生产主机（录像卷 `/vol5/1000`）
- 机器可读记录：`docs/audits/cleanup-manifest-round-21.json`、`runs/r21/cleanup-host.json`、`runs/r21/prod_cleanup21.sh` 输出
- 结论：两侧都只删本轮自己创建、已确认可重建的对象；保护集（真实数据、当前与上一版可回滚镜像、受用途保护的备份）完整保留；没有 prune、没有通配符、没有触碰其他项目。

## 一、保护集

| 类别 | 内容 | 判定方式 |
| --- | --- | --- |
| 真实业务数据 | 录像、事件、人物库、标注、告警历史、`config.yaml`、卷 | 一律不删 |
| 生产镜像 | `kanjia:v0.36.24`（当前）、`kanjia:v0.36.23`（上一版） | 从 `docker images` 实际存在的标签计算，不写死 |
| 生产备份 | `kanjia-20261213-003442.db`、`-184622.db`、`-190751.db` | `rotate_backups.py` 保护「最新 + 每个版本最新 + 用途受保护」 |
| 交付物 | `runs/r21/KANJIA-UI-ROUND-21-v0.36.24.zip`、证据 JSON/脚本 | 不删 |
| 其他项目 | `fundana`、`mediadiscover` 等容器与卷 | 只登记不删 |

## 二、本机

| 阶段 | `runs/` 字节 |
| --- | --- |
| BEFORE | 3,682,106,479 |
| AFTER | **762,214,557** |
| 实测释放 | **2,919,891,922** |

逐项删除（合计 2,920,046,526 B）：

| 对象 | 字节 |
| --- | --- |
| `runs/lab`（合成媒体实验室数据） | 2,428,597,180 |
| `runs/r21/assets`（镜像 tar 与发布二进制副本） | 449,237,182 |
| `runs/r21/zip-stage` | 18,169,414 |
| `runs/r21/kanjia-r21.db`（生产库副本） | 12,750,848 |
| `runs/r21/ui-production-after` | 5,618,867 |
| `runs/r21/ui-production-before` | 5,585,014 |
| `runs/r21/lab-restart` | 75,146 |
| `runs/r21/build23.log` / `build24.log` | 6,180 / 6,596 |
| `runs/r21/last-restart-fixture.json` | 99 |

- 逐项合计比实测多 **154,604 B**：同一时间窗内新写入的脚本与重建后的索引，方向为正，说明**没有未登记就删除的文件**。
- 容器：`kj-nvr`、`kj-pub1`、`kj-pub2`、`kj-rtsp`、`friendly_gagarin`（一个遗留的 `ffmpeg -version` 容器，来源已确认是本轮自己的探测）全部移除；网络 `kj-lab` 移除。
- 镜像：删除 `kanjia:v0.36.22`、`kanjia:v0.36.21`，保留 `v0.36.24` + `v0.36.23`。
- 删除前先 `zipfile.testzip()` 校验交付包，并要求包内存在 `production/after/` 成员，否则拒绝删除截图目录。
- 本机 `C:` 空闲 **422.43 GB**。

## 三、生产

| 阶段 | 值 |
| --- | --- |
| BEFORE | 4 个镜像（v0.36.21–24）、5 份备份、`/tmp` 有部署脚本与 tar |
| AFTER | **2 个镜像（v0.36.24 + v0.36.23）、3 份备份**、`/tmp` 干净 |
| `df /vol5/1000` | 181 G 已用 / 748 G 可用（清理前后未变） |

- 备份：先 `rotate_backups.py` dry-run（打印候选与保护集），再 `--apply`；删除 `kanjia-20261213-012417.db`（12,431,360 B）与 `kanjia-20261213-152927.db`（12,693,504 B），保留三份——它们都带 `pre-upgrade` 用途保护，工具按 fail-closed 规则不会为了凑数量而删。
- 镜像：`docker rmi kanjia:v0.36.22`、`kanjia:v0.36.21`；当前与上一版保留，上一版 `-version` 仍可运行。
- `/tmp`：`deploy23.sh`、`deploy24.sh`、`rotate_backups.py`、`v03623.tar.gz`、`v03624.tar.gz` 逐个删除，无通配符。
- **逻辑删除不等于物理释放**：镜像层是共享的，录像卷仍在按 300 s 分段增长，因此 `df` 不变；报告不声称整盘收益。录像增长量本轮不估算（未知即 null）。

## 四、清理后验证

| 项 | 结果 |
| --- | --- |
| 生产版本 | `kanjia v0.36.24 (a18a71d)`，镜像内 `8105c41f…` |
| 健康 | `/api/health` `{"ok":true,"uptime_s":329}` |
| 录像 | 10 分钟内 12 个新 `.mp4`，3 路录制中 |
| 日志 | 窗口内 `ERROR=0`、`WARN=22`（实时会话建立/结束） |
| 告警 | 无未决告警 |
| 回滚资产 | 当前 v0.36.24、上一版 v0.36.23、3 份备份（均 `integrity ok`） |
| 数据库 | 13,393,920 B，未被清理触碰 |

## 五、没做的

- 生产上一版镜像的**隔离启动验证**（启动、读库、最小业务）本轮未做，只确认 `-version` 可运行；这是已知缺口，下一轮补。
- 云端产物（GitHub artifact）按 3–7 天自动过期，本轮没有额外清理；本地 CI 产物副本已随 `runs/r21/assets` 删除。
- R19 修正包仍在本机（`runs/r19/KANJIA-UI-ROUND-19-CORRECTED.zip`），未获外部复核，因此保留，不当作已交付。
