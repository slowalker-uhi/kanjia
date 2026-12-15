# 清理与资源治理 · Round 28

版本：`v0.36.35`（`7a54ef3`）　时间：2026-12-15（Asia/Shanghai）
机器可读清单：`cleanup-manifest-round-28.json`
口径：本地 `runs/` 与 `deliverables/` 为同机同单位（字节）；生产为 NAS `/tmp`（`du` 报告）与备份/镜像目录；云端为 GitHub Actions artifacts（API 字节数）。

---

## 一、本机（开发机）

| 阶段 | `runs/` 字节 | 说明 |
|---|---|---|
| 开工实测（10:15 前） | 1,707,531,754 | 含 R28 实验目录（838,130,637）与历史轮次目录（R25 217,107,392 等） |
| 删除本轮中间产物 | −967,548,371 | 逐项见下表；其中 `runs/r28` 836,977,304 + `runs/lab` 130,571,067 |
| 删除后实测 | 740,553,677 | 与预期 739,983,383 的差 570,294 = 基线之后新写的证据文件（`release-49436242611-image.log` 570,072 + 222） |
| 收尾实测 | 740,577,089 | 再新增 23,412 B 的清理/评估脚本与结果（`cloud_cleanup28.py`、`make_ai_eval28.py`、`make_cleanup_manifest28.py` 等） |

逐项删除（`runs/r28`，实测字节）：

| 项 | 字节 | 理由 |
|---|---|---|
| `ui-production-after-partial` | 3,249,107 | 25 行失败（ERR_CONNECTION_TIMED_OUT）的半成品 AFTER |
| `zip-stage` | 23,972,734 | ZIP 打包临时目录（包已校验） |
| `clips` | 58,629,384 | 3 段 Wikimedia 许可片段（来源/许可/sha 保留在 `evidence/clips-manifest.json`） |
| `ai` | 45,754,862 | `yolo11n.onnx` + `libonnxruntime.so` 副本（可用 `stage_ai28.sh` 从生产容器只读重取） |
| `img35` | 216,737,363 | `.35` tar 副本（长期 Release 资产，sha 已核对 5033a14b…） |
| `img30` | 216,725,084 | `.30` tar 副本（长期 Release 资产，sha 已核对） |
| `artcheck` | 216,738,261 | `.34` 失败候选的镜像工件 tar（小证据已复制到 `evidence/`） |
| `restore30` | 26,425,140 | `.30` 隔离回滚工作目录（副本库 + 数据） |
| `prod-raw` | 45,709 | 生产只读探针原始载荷（脱敏摘要已进 `evidence/`） |
| `ui-production-before` / `ui-production-after` | 7,234,705 + 7,228,061 | 采集目录；图片与索引都在已校验的 ZIP 里 |
| `kanjia-r28.db` / `-shm` / `-wal` | 13,991,936 + 32,768 + 0 | 覆盖分析用的生产库副本（敏感，删除） |
| `releases.json`、`shots-after-full.log` | 200,780 + 11,410 | 编码错误的临时列表、采集日志 |

LAB（本轮 00:41Z 创建）：容器 `kj-nvr`、`kj-rtsp`、`kj-pub1` 已移除；镜像 `kanjia:r28`（57367c21a4fc，810 MB）已移除；`runs/lab`（130,571,067 B：测试库、日志、测试录像、模型/库副本）已删除。**没有**动其他项目的容器/卷（fundana 等）与本轮之前创建的本地镜像（`kanjia:v0.36.32/.30/.28`）。

`deliverables/screenshots/` 当时保留 19 个历史 ZIP（含本轮 `KANJIA-UI-ROUND-28-v0.36.35.zip`，21,696,249 B，`sha256:a6e438ff…`）与 `deliverables/README.md`，共 20 文件 421,897,987 B。**随后按所有者 2026-12-15 的新要求（见第六节）**：本轮 ZIP 移入 `docs/audits/round-28/`，18 个旧轮次 ZIP（400,200,287 B）与 `deliverables/screenshots/` 目录从本地清除。

---

## 二、生产（NAS，只读检查后精确删除）

- `/tmp` 本轮文件 12 个，共 **58,930,336 B** 已删：`r28-yolo11n.onnx`（10,930,182）、`r28-libonnxruntime.so`（34,824,680）、`r28-restore30.db`（13,168,640）、`r28-restore30-config.yaml`（2,627）、`restore30_stage.sh`（327）、`remote_deploy.sh`（498）、`stage_ai28.sh`（543）、`probe_id35.sh`（539）、`probe_now.sh`（766）、`probe_cleanup.sh`（795）、`probe_cleanup2.sh`（558）、`probe_idx.sh`（181）。`du /tmp` 143 M → 87 M。
- 保留：`/tmp` 中旧轮次文件（`r27-restore-*`、`stage_ai26.sh`、`deploy*.sh` 等）不属本轮，未动；生产镜像 `kanjia:v0.36.35`（01991fbad184）、`v0.36.32`（9ec314cb358f）、`v0.36.30`（1468ddb4f77d）；备份目录 65,240,608 B（5 个库副本：20261213-003442、20261214-114227、20261214-120756、20261214-164031、**20261215-091917**（本轮部署前新增 13,336,576 B））；`config-20261210.yaml`、`env-*.bak`、`index.json`。
- 未触碰：真实录像、业务库、人物库/特征、事件、标注、告警历史、配置、日志、docker 网络；本轮未做备份轮转。
- 磁盘：`/vol5/1000` 932 G，148 G 已用 / 781 G 可用（16 %）。

---

## 三、云端（GitHub Actions artifacts）

- 清理前：**113 个工件，12,503,442,754 B**（11,924.2 MiB），0 过期。
- 清理后：**6 个工件，451,851,832 B**（430.9 MiB）；删除 **107 个，释放 12,051,590,922 B**（11,493.3 MiB），0 错误。
- 保留的 6 个：run `49436242611`（`.35` 正式发布）的 `release-image`（214,456,598 B，含同一镜像烟测证据）与 `release-binary`（8,606,293）；run `49437030099`（HEAD `6fd0772` 的 CI）的 `kanjia-image`（211,575,139）与 `kanjiad-linux-amd64`（8,608,665）；run `49244963205`（`.32` 发布）的 `release-binary`（8,604,147）与 `release-page-smoke`（990）。
- 删除的类别：ci/integration 的构建工件（`kanjia-image` 46、`kanjiad-linux-amd64` 43、`integration-wall` 6）；单 tag 镜像工件 `kanjia-image-v0.36.27..v0.36.32`（与长期 Release 资产重复，或属于未发布的 `.31`）；失败候选 `.33/.34` 的 `release-image`/`release-binary`（失败日志已保存在 `runs/r28/`，tag 保留）。
- 未触碰：所有 Release 资产（`.27`–`.35`，正式资产各 5 个，`.35` 为 `kanjia-image-v0.36.35.tar` 216,737,280 B 等）、tag、Release 说明。
- 说明：云端工件只是可重跑的中间产物；正式恢复资产在 Release 长期保存。清理不改变任何 tag 或 Release。

---

## 四、保护集（未删除）

- 生产：容器 `kanjia`（`.35`）；镜像 `.35/.32/.30`；5 个备份库副本（含本轮新增的部署前恢复点）；业务库/录像/人物库/事件/标注/告警/配置/日志。
- 发布：`v0.36.35` 的 5 资产、`v0.36.32`/`v0.36.30`/`v0.36.28` 等历史 Release（含长期镜像归档）；所有 tag。
- 本机：`docs/audits/round-28/` 的全部报告、`evidence/` 与截图 ZIP `KANJIA-UI-ROUND-28-v0.36.35.zip`（与报告同一文件夹）；`runs/r28` 的小体积证据/日志/脚本（1.37 MB）；本轮之前的本地镜像与其他项目资源。
- 审计：`docs/audits/round-28/`（报告、登记册、AI 评估、清理清单、`evidence/`）。

---

## 五、复验

- ZIP：`patch_zip28.py` 重建后复验 CRC、159 行索引逐项在包内、sha 一致、PNG 尺寸一致、`SHA256SUMS.txt` 覆盖全部成员，`problems []`；21,696,249 B `sha256:a6e438ff7ec1387e8fcaf43bddc55e16c6226aca9c8b91f6006a425a941761b0`。
- 本机 `runs/` 收尾 740,577,089 B（< 1 GiB）；`runs/r28` 约 1.4 MB。
- 生产 health 200、`/api/version` = `v0.36.35 / 7a54ef3`、`restarts=0`（部署后未再重启）。
- 云端：`gh api .../actions/artifacts` 复核 6 个工件、451,851,832 B。
- 本轮没有清理错误；未出现删除失败或需要回滚的清理操作。

---

## 六、后续：截图包与报告整合、旧轮次本地清除（2026-12-15 所有者要求）

所有者要求：后续每轮的审计报告文件与截图压缩包整合在一个文件夹中输出，并本地清除之前的审计报告。本轮据此执行：

- `KANJIA-UI-ROUND-28-v0.36.35.zip` 从 `deliverables/screenshots/` 移入 `docs/audits/round-28/`，与本轮全部报告、`evidence/` 同处一个文件夹；`.gitignore` 增加 `docs/audits/round-*/KANJIA-UI-*.zip`（ZIP 不入库，同目录报告照常入库），并移除 `deliverables/screenshots/` 规则。
- 本地清除 18 个旧轮次截图 ZIP（R13–R27，共 **400,200,287 B**）与 `deliverables/screenshots/` 目录；`deliverables/` 只保留更新后的 `README.md`（指向新约定）。
- 本地清除旧轮次的审计类文档 `docs/CI-ROUND-21.md`、`docs/CI-ROUND-22.md`、`docs/CI-ROUND-23.md`、`docs/CI-ROUND-24.md`（历史在 git）；`docs/audits/round-27/` 已在第 5 节所述提交中移除。
- 更新 `AGENTS.md`（审计目录约定、每轮截图两段）、`docs/audits/README.md`、`deliverables/README.md` 与本轮报告中的交付路径；`build_zip28.py` 的 `OUT` 改为 `docs/audits/round-28/`。
- 保留：`docs/audits/round-28/` 全部内容（含 ZIP）、`docs/audits/MEDIA-PIPELINE-BASELINE.md`、`docs/audits/README.md`、`docs/GITHUB-MIGRATION-ROUND-21.md` 与 `docs/migration-manifest-round-21.json`（迁移记录，不是审计报告）；生产、云端、Release 资产未变。
- 复验：ZIP 仍在原路径的 SHA256 不变（`a6e438ff…`，21,696,249 B）；`git check-ignore` 命中 `docs/audits/round-28/KANJIA-UI-ROUND-28-v0.36.35.zip`；`deliverables/screenshots/` 不存在。
