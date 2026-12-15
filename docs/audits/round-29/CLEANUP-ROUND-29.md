# 清理与资源治理 · Round 29

版本：`v0.36.35`（`7a54ef3`）　时间：2026-12-15（Asia/Shanghai）
机器可读清单：`cleanup-manifest-round-29.json`

---

## 一、口径与实测

- **跨轮基线（仅对照）**：R28 最终 `runs/` = **740,577,089 B**（R28 CLEANUP §1/§5）。本轮**真实开工时点**（上一 Session 11:20 接管）没有留下字节实测，不能冒称开工值；下表是**本轮接管后 / 清理前**实测与清理后的同一范围实测。
- **清理前（2026-12-15 13:34 +08，`runs/` 总计）**：**1,665,578,142 B**。
  - `runs/r29` = 850,926,803 B（其中 `gomod` 524,150,682、`clip` 114,466,314、`ai` 45,754,862、`labw2-*` 139,707,079、`restore32` 26,760,950、小文件 186,916）
  - `runs/lab` = 72,964,608 B（本轮 LAB 数据）
- **已删除（本轮 LAB 资源，逐项见 manifest）**：**923,695,885 B**
  - `runs/lab` 72,964,608 B
  - `runs/r29/ai` 45,754,862 B；`runs/r29/clip` 114,466,314 B
  - `runs/r29/gomod` 合计 524,142,072 B（首次删除在只读缓存文件处中断，已删 97,602,166 B；重试删除 426,539,906 B）
  - `runs/r29/labw2-0` 46,556,802 B；`labw2-10` 46,540,671 B；`labw2-debug` 46,509,606 B
  - `runs/r29/restore32` 26,760,950 B（含隔离恢复用生产备份副本 13,336,576 B 与工作目录）
  - 删除前逐一校验路径（只允许 `runs/lab` 或 `runs/r29/*`）；首次 `rmtree` 遇 Go module cache 只读文件 `PermissionError`，改 `chmod` 后重试成功，manifest 已把两次删除对账到差值。
- **清理后（`runs/` 总计）**：**741,882,257 B**（`runs/r29` 195,526 B，保留小证据 JSON 与脚本）。
  - 相对 R28 最终基线 +1,305,168 B（约 +0.18%），相对本轮清理前 −923,695,885 B。
  - 清单对账：`before − after = 923,695,885` = 逐项 `removed` 之和（manifest `reconciliation`）。
- **磁盘**：清理后 C: 可用 **335,821,168,640 B**（清理前未取同口径快照，不做差值声称）；Docker 逻辑体积与磁盘物理释放分开，不宣称 `du`/镜像占用等于磁盘释放。
- **收尾复测（2026-12-15 14:15 +08，同一范围）**：`runs/` = **741,920,393 B**（相对清理后 +38,136 B，为 14:11 只读生产探针刷新 `evidence/prod-r29-redacted.json`、报告校订与 checkpoint 等小文件；无新增删除，清理结论不变）。

## 二、容器 / 镜像 / 网络

- 删除本轮 LAB 容器（`docker rm -f`，rc=0）：`kj-pubclip`、`kj-nvr`、`kj-pub1`、`kj-pub2`、`kj-rtsp`。
- 删除本轮 LAB 网络：`kj-lab`（2026-12-15T00:41:35Z 创建，rc=0）。
- 删除本轮镜像：`kanjia:r29`（`Untagged` + `Deleted sha256:3af4bce12ae05424a65ab0c0f06654d3e0c53b309e6ed8ffea4311a701f95915`）。
- 清理后复核：`docker ps -a --filter name=kj-` 为空；本地 `kanjia` 镜像剩 `v0.36.32`、`v0.36.30`、`v0.36.28`（回滚/历史用）；`golang:1.26-bookworm` 保留（构建用）；共享卷 `kj-gomod`、`kanjia-*` 与本轮无关/不确定归属，未删。
- 未运行全局 `docker system prune` / volume prune / 任何无界清理。

## 三、报告目录

- `docs/audits/round-28/` 实测 21,809,214 B：R28 的 ZIP（21,696,249 B）已原样复制为 `docs/audits/round-29/KANJIA-UI-ROUND-29-v0.36.35.zip`（SHA-256 `a6e438ff…a941761b0` 前后一致，见 `KANJIA-UI-ROUND-29-v0.36.35-PROVENANCE.md`）；其余报告/evidence 在 git 历史 `fe0863a`。旧目录整体移除：净减少 112,965 B；ZIP 是移动/复制不是空间释放，不重复计入 `runs` 清理。
- `docs/audits/round-29/` 保留本轮全部报告、`evidence/`、AI 评估 JSON/CSV、`cleanup-manifest-round-29.json` 与两个 ZIP 相关文件（ZIP 本身被 `.gitignore` 忽略、不入库）。

## 四、保护集（未动）

- 生产：镜像 `.35 / .32 / .30`；5 个备份（65,240,608 B，含 `kanjia-20261215-091917.db` 13,336,576 B）；真实录像、业务库、人物库、事件、告警、配置、卷。
- 云端：R28 保留的 6 个 artifacts（451,851,832 B）；全部 Release 资产与 tag。本轮未新增/删除云端 artifact。
- 本地：`kanjia:v0.36.32/.30/.28`、R28/R29 小证据与 checkpoint、`docs/audits/MEDIA-PIPELINE-BASELINE.md`。

## 五、未做 / 范围

- 未清理生产任何文件/镜像/备份（本轮未部署、未重启）；未清理云端 artifacts/Release。
- 未改任何真实录像、数据库、人物库、告警或生产配置。
- 未删除来源不明的容器/卷/缓存（含 43 GB Docker build cache 与 `fundana-*` 等其他项目容器）。
- `runs/r28` 小脚本/小证据继续保留（实测 1,394,729 B，未计入上述清理）。
