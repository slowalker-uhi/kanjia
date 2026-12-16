# 清理与资源治理 · Round 31

版本：`v0.36.39`（`f4c0982`）；后续提交 `f782b45`、`8b2fd74`（未发布）　时间：2026-12-15 / 2026-12-16（Asia/Shanghai）

## 一、本轮本地数据（2026-12-16 追加实测）

- 2026-12-15 开工实测（15:51 +08）：`runs/` = **744,698,647 B**（R30 收尾值，与开工一致）。
- 2026-12-15 清理前：`runs/` = **1,179,672,223 B**（含 v0.36.38/39 两个发布归档，各 216,761,535 B）。已删除 `runs/r31/release`、`runs/r31/release39`；清理后 **746,149,153 B**（711.6 MiB）。
- 2026-12-16 追加：下载 v0.36.38 发布 tar（216,760,832 B）、模型 `yolo11n.onnx`（10,930,182 B）+ `libonnxruntime.so`（34,824,680 B）、受控片段/夹具（~15.8 MB）、测试二进制（~14.8 MB）、LAB 数据目录（`ai-lab`、`ai-lab-diag` 各 ~46 MB）、生产备份/配置副本（`restore38/` 13.4 MB DB + config）等；追加前实测 `runs/` = **1,164,131,044 B**。
- 2026-12-16 精确删除（已确认用途、可重新获取或已完成取证）：
  - `runs/r31/restore38/`（243,616,284 B：v0.36.38 发布 tar 已 `docker load` 并可重新下载；备份 DB 副本与 config 副本含生产数据，取证完成后删除）
  - `runs/r31/ai/`（45,754,862 B：模型与 ORT，生产 NAS 上原件不动）
  - `runs/r31/ai-lab/`、`runs/r31/ai-lab-diag/`（46,505,207 + 46,607,046 B：LAB 容器数据目录）
  - `runs/r31/bin/`（14,792,920 B：测试二进制）
  - `runs/r31/clip/`（15,782,140 B：受控片段/夹具/中间文件；源素材在 `runs/r24/licenced/`）
- 2026-12-16 删除后实测：`runs/` = **751,072,585 B**（716.3 MiB，低于 1 GiB）；`runs/r31/` = **6,312,678 B**（报告证据 JSON、shots-before/after/extra、integration artifact、checkpoint）。
- 本地 Docker：删除本次 `docker load` 的 `kanjia:v0.36.38`（10c92576370a）与 `kj-lab` 网络；`kj-pub`/`kj-rtsp`/`kj-ai38`/`kj-rb38`/`kj-rb38-relay`/`kj-diag*` 等 LAB 容器均已删除；原有 `kanjia:v0.36.32/30/28` 与其它项目镜像未动。
- 按轮次约定已移除 `docs/audits/round-29`、`docs/audits/round-30`（报告/证据在 git 历史 317a952…1ca98e9）。

## 二、生产（只登记，未清理）

- 运行：`kanjia`（`kanjia:v0.36.39`，`ab1965cebaa7`，healthy，Restarts=1 planned scheduled refresh）。
- 镜像（保留，回滚链）：`.39`（运行）、`.38`（直接回滚）、`.37`、`.36`、`.35`、`.32`、`.30`，各 572 MB。
- 悬空镜像：`docker images -f dangling=true` 共 **218** 个（多为非 kanjia 标签/来源未确认）；不逐一确认归属前不删除（AGENTS 规则：来源不明只登记）。
- 备份：`/vol5/1000/kanjia/backups` 共 20 个条目（9 份 DB 备份：`kanjia-20261215-161302.db` 最新 13,377,536 B、160300、151159、143755、091917、20261214-164031、120756、114227、20261213-003442；其余为 env-*.bak、index.json），目录合计 114 MB。
- 磁盘：`/vol5/1000` 932G total / 129G used / 800G avail（14%，2026-12-16 08:26 实测）。
- 未触碰真实录像、数据库、人物库、事件、告警、配置、卷与灾备备份。

## 三、云端（2026-12-16 盘点）

- Release 正式资产（长期保留）：v0.36.38、v0.36.39 各 5 资产（tar、tar.sha256、binary、binary.sha256、manifest）。
- GitHub Actions artifacts：共 52 个（`gh api repos/slowalker-uhi/kanjia/actions/artifacts`），其中本轮新增：`16951255749 kanjia-image` 211,596,233 B、`16949259530 kanjiad-linux-amd64` 8,632,676 B（8b2fd74 CI，2026-12-16T01:19/01:20Z）、`16947822003 integration-wall` 3,926 B（2026-12-16T00:33Z，7 天保留）；其余为本轮/前几轮 CI 候选工件（`kanjia-image` ~211 MB、`kanjiad-linux-amd64` ~8.6 MB、release-* 等），按仓库 retention 自动过期。
- 未删除云端 artifacts（候选工件可重现、非唯一证据；本轮未做云端逐项清理）—— PARTIAL。

## 四、保护集

- 生产镜像 `.39`（当前）/`.38`（回滚）/`.37`/`.36`/`.35`/`.32`/`.30`；9 份 DB 备份；Release v0.36.36–v0.36.39 五资产；`docs/audits/round-31/`（报告、evidence、ZIP）；`runs/r31/session-checkpoint.md`、`runs/r31/shots-*`、`runs/r31/integration`。

## 五、未做 / 范围

- 生产悬空镜像 218 个与云端 52 个 artifacts 的逐项清理 —— PARTIAL（来源/用途未逐一确认，按规则保留）。
- 未触碰真实录像、数据库、人物库、事件、告警、配置、卷与灾备备份；未删除来源不明的镜像/卷/缓存。
