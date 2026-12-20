# GitHub 复核（GITHUB-REVIEW-ROUND-49）

复核方式：实时 GitHub API（`gh`），不是快照猜测。采样时间（UTC）：2026-12-20T00:29:02Z（开工基线）与 2026-12-20T04:4xZ（发布后复核，见下）。仓库 `slowalker-uhi/kanjia`。

## 一、开工基线（2026-12-20T00:29:02Z，`runs/r49/gh-probe.json`）

| 项 | 值 |
|---|---|
| 远端 `main` | `5bc3c8c8de5d273d549c41463909a88da2ca4904`（Round 48 文档提交） |
| 本地 HEAD / 分支 | `5bc3c8c` / `main`，工作树干净 |
| 标签 | `v0.36.61` → `692e89c715d754afc70e7d3ed3e2744d84bec539`；`v0.36.60` → `833deaa`；`v0.36.59` → `8101aaad…`；`v0.36.58` → `13f57b5`；`v0.36.57` → `60a3bde`；`v0.36.56` → `dd02409`；`v0.36.55` → `942fb9d`；`v0.36.54` → `f53f1a3`；`v0.36.53` → `c725805`；`v0.36.52` → `c88f069` |
| 发布 | `v0.36.61` 已发布（`draft=false`，2026-12-19T15:31:19Z，5 资产）；`v0.36.60` 15:14:32Z；`v0.36.59` 12:25:55Z |
| 比较 `v0.36.61...main` | ahead 1 / behind 0（仅 Round 47 删除 + Round 48 文档） |
| 运行 | CI `50512950090` success（`5bc3c8c`）；release `50505018616` success（`692e89c`）；CI `50505014109` success；release `50503343291` success（`833deaa`）；CI `50503338189` success |

结论：开工基线一致，远端与本地无漂移；上一轮发布物与生产回滚版本（v0.36.61）可追溯。

## 二、本轮提交与发布（发布后复核）

| 提交 | 内容 | 发布/CI |
|---|---|---|
| `d70e576d680b113df9ace134f775335209fc4681` | v0.36.62：视频帧停滞判定 + 安全看门狗恢复 + 前后端恢复状态（13 文件 +1112/−77） | 标签 `v0.36.62`；CI `50573117285` success；release `50573120169` success；Release `v0.36.62` 已发布 2026-12-20T03:01:25Z，5 资产 |
| `47bd8a9` | fix(guard)：启动日志从容器 StartedAt 读取 + 跳过被部署重启截断的目标窗口（守卫 + 测试） | 未单独触发 CI（仅守卫脚本改动）；随 v0.36.63 发布/部署验证 |
| `8f46dd7ee17eb9546c0f4fb19b0dbef138ef471a` | v0.36.63：静止新目标 presence 复核修复（`internal/runtime/ai.go`、测试、文档） | 标签 `v0.36.63`；CI `50579929835` success；release `50579933488` success；Release `v0.36.63` 已发布 2026-12-20T04:20:02Z，5 资产 |

- 本地 `main` == 远端 `main` == `8f46dd7`；标签 `v0.36.63` 为 annotated tag `e386edf` → `8f46dd7`。
- 比较 `692e89c...8f46dd7`：4 个提交（`5bc3c8c` Round 48 文档、`d70e576`、`47bd8a9`、`8f46dd7`）；产品代码 diff（排除 `docs/audits/`）18 文件 +1240/−96；含文档全量 28 文件 +2911/−1451。
- 没有为 `47bd8a9` 单独跑 CI（该提交只改 `scripts/deploy_guard.py` 与 `scripts/test_deploy_guard.py`，测试本地 36 项通过；后续 v0.36.63 的 CI 覆盖了同一工作树）。

## 三、发布资产与生产一致性

| 项 | v0.36.62 | v0.36.63 |
|---|---|---|
| 镜像 tar | `kanjia-image-v0.36.62.tar` 214,360,064 B，sha256 `643f7c540de9ecd24fee43ebb96a0fa866f144ff3cdd1b207f06f30017c3b39b` | `kanjia-image-v0.36.63.tar` 214,360,576 B，sha256 `fd4ead038f8e01fa8a68956361bcafacd2d8c245db60568ae16de87567363417` |
| 二进制 | `kanjiad-linux-amd64` 21,725,360 B，sha256 `e798b4d9c628fb957fafaba727dca0581eded0b7482606a3e969b54a0426695a` | 21,725,360 B，sha256 `412a8a3a8c410baf75923988ae6883ef78952e8b1530fec1ca4101e873dd09a9` |
| 发布清单 | `in_image_binary` `5b50f42d7280e66eb95d2bdc801f4f5d64a3d8f823bafa4afd1ae966601b0bac`；`runner_image_id` `sha256:1dd64f9ab27a1f0ace972b2db8020a64f10d1042d1e02e71657351a1fd2011fc`；版本 `kanjia v0.36.62 (d70e576) linux/amd64 go1.26.12` | `in_image_binary` `1cd40abc144c40cc83e572b3d9ec529f3bbea3ac40eca5e071b7c81b0b7a8ba7`；`runner_image_id` `sha256:d22c0b1e547f23393d40e7b6a45501456b2ccafe6b914e77d1d6354b9fc8a361`；版本 `kanjia v0.36.63 (8f46dd7) linux/amd64 go1.26.12` |
| 生产镜像 | `sha256:7f73b5010cf721aa332cfa39ee765cf2ca138ba71307eb8f3a47b8f675703911`，容器启动 2026-12-20T03:06:04.610603946Z，`restarts=0` | `sha256:593686c87fd3beca4b43ee0c91e77563c1016442cc2ea796449226a692521228`，容器启动 2026-12-20T04:23:39.100258918Z，`restarts=0` |
| 生产二进制校验 | 守卫 post 读 `/opt/kanjia/kanjiad` sha256 与发布 `in_image_binary` 一致 | 一致（`1cd40abc144c40cc`） |
| 回滚 | 保留 v0.36.61 镜像 | 保留 v0.36.62 镜像（`7f73b501…`） |

生产守卫 post（v0.36.63）：版本 `kanjia v0.36.63 (8f46dd7) go1.26.12`、镜像内二进制匹配、数据保留 5 相机 / 3 人物 / 28 人脸、3 个 AI 目标镜头 PASS_IDLE（预缓冲 12.4/11.2/11.4s）、短片 `pending=1 total=20730 hard=0 recoverable=224`（WARN recoverable）、pipeline 6 镜头 36125 帧、无新 ERROR，**0 failures**。

## 四、源码复核结论（对照 Round 49 要求）

1. **视频/音频分离**：`internal/hub/hub.go` 新增 `lastVideo`/`lastAudio` 原子时间与每代 `videoDelivered`；`Stats()` 的 `LastFrameMS`/`Stalled` 改为视频语义，新增 `LastVideoMS/LastAudioMS/VideoAgeMS/AudioAgeMS/VideoStalled/AudioActive/LensVideoStalled` 与 `Recovery*` 字段；`dispatch` 仅在 `!f.Audio` 时更新 `lastVideo`/`videoDelivered`/`g.lastMS`，音频帧不再刷新视频时间。
2. **看门狗恢复**：`pump()` 区分无帧宽限（3×`StallAfter`）、仅音频无视频（`video_stalled`）、视频停滞（`video_stalled`）、共享会话逐路停滞（`2×StallAfter`，仅对 `KindRecord` 订阅者需要的镜头、逐路尝试上限 3、冷却 `BackoffCap`）；`run()` 仅在本代真正收到视频帧时重置尝试次数；`recovery_failed` 后等待 `BackoffCap`，不快速无限重试；首帧视频清除恢复态并记 `recovered_at_ms`。原有 `stalled`/慢观看者/预算/`viewer` 测试保持通过。
3. **前后端状态**：`media_health.go` 把新字段映射到 `/api/cameras/health` 与 `/api/system/info`；`lensstate.js` 新增 `RECOVERING`/`RECOVERY_FAILED` 及 `recoveryReasonText/audioHint/recoveryOthers`，`overviewState`/`mediaState`/`overviewIssues`/`overviewAction` 使用视频语义并保留 `等待目标（策略）`；`overview.js`/`live.js`/`cameras.js`/`ops.js` 显示并自动恢复（5 秒/10 秒轮询，无需刷新）。
4. **静止目标 presence 修复**（KJ-R49-002，v0.36.63）：`internal/runtime/ai.go` 的 `presenceDue` 改为仅按 `lastMoveMS` 计时（60 秒窗口、5 秒间隔、共用推理地板槽），新目标在确认前就能获得静止帧复核；新增 `TestPresenceReconfirmStartsBeforeFirstTargetConfirm`。
5. **守卫修复**（KJ-R49-001，`47bd8a9`）：`scripts/deploy_guard.py` 新增 `log_since_arg()`，`post` 读容器 `StartedAt` 并以此作为 `docker logs --since`；`recording_verdicts` 以 `container_start_ms = now − uptime` 跳过被部署重启截断的最近目标窗口；失败信息使用失败目标的确认时间；`scripts/test_deploy_guard.py` 36 项测试通过。
6. **兼容性**：DB 无 schema 变更（本轮未改表）；旧字段 `last_frame_ms`/`stalled` 保留且改为视频语义；旧版本回滚（v0.36.62 / v0.36.61）不依赖新字段即可启动；`ai_targets` 配置未改动。

## 五、CI/门禁证据

- Go 门禁（docker `golang:1.26-bookworm`，`runs/r49/gate.log`、`gate63.log`）：gofmt 干净、`go build` OK、`go vet` OK、`go test -p2 ./...` RC=0、`-race` RC=0（hub 19.2s、runtime 36.3s、httpapi 92.4s）。
- 真实媒体集成：本轮为控制面/健康语义改动，未改媒体转封装/切片路径；Round 48 的 real_media 6 PASS 与 Go 全量测试回归通过；本轮新增 hub 真实帧流（HEVC 帧 + 音频帧）测试 5 项。
- 前端：`node --test scripts/testing/lensstate_test.mjs` 50 pass；`scripts/check_js_syntax.py` 26 文件 0 问题；`scripts/check_js_imports.py` 25 文件 / 129 名称 / 0 缺失；`scripts/check_encoding.py` 913 文件 0 问题；`scripts/check_secrets.py --staged` 0 发现。
- UI 夹具：`runs/r49/ui_harness.py` 62/62 通过、`errors=[]`、4 宽度溢出 0（深/浅 × 概览/实时/相机/运维）。
- 生产守卫：v0.36.63 pre 0 failures（备份 `kanjia-20261220-122213.db`，digest `6fc94db293e13d35`），post 0 failures（见上）。

## 六、未做 / 限制

- 生产自然视频停滞未出现，自动恢复仅 LAB 验证（`PROD_VERIFIED` 仅覆盖健康字段与正常态页面语义，不覆盖生产自动恢复）；未做生产故障注入。
- 6 路实时墙全部同时有画面未在本窗口复现（真实状态：2 路录像镜头有画面、其余按策略等待/未录像），仅确认 6 路瓦片状态与预算语义无回归。
- `47bd8a9` 无独立 CI run；`47bd8a9` 改动仅涉及守卫脚本，测试本地通过，随 v0.36.63 一并发布部署。
- Safari/Firefox、200% 缩放、axe 自动检查未做。
- 历史事件短片 `recoverable=224`（WARN）为历史行，`hard=0`，不在本轮范围。
