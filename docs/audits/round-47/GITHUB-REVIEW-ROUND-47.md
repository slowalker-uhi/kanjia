# Round 47 GitHub 复核（GITHUB-REVIEW-ROUND-47）

- 仓库：`slowalker-uhi/kanjia`；复核时间：2026-12-19 19:04Z（UTC）前后，使用实时 GitHub API（`gh api repos/slowalker-uhi/kanjia/...`）。
- 基线：生产 v0.36.58（`13f57b5`，镜像 `sha256:8907ca19…`）；本轮交付 v0.36.59（`8101aaa`）。

## 一、实时远端状态（开工时）

| 项 | 值 |
|---|---|
| `main` HEAD | `3ec770d3caa2089a17d88fae0a5c09ae14b12311`，2026-12-19T08:45:31Z（docs round 46） |
| 最近提交 | `3ec770d` docs round 46；`13f57b5` v0.36.58；`503f016` docs round 45 |
| tags | `v0.36.58` → `13f57b5b666e`，`v0.36.57` → `60a3bded19c8`，`v0.36.56` → `dd024090c1a1`，`v0.36.55` → `942fb9d7df92`，`v0.36.54` → `f53f1a38658d`，`v0.36.53` → `c725805cea70`，`v0.36.52` → `c88f0694d717`，`v0.36.51` → `38c5c5fb4dd8` |
| releases | `v0.36.58` 发布于 2026-12-19T07:51:33Z（5 资产）；`v0.36.57` 2026-12-18T18:03:47Z；`v0.36.56` 13:27:24Z；`v0.36.55` 10:45:46Z；`v0.36.54` 08:15:12Z |
| CI / release runs | `50466935672` ci success `3ec770d`；`50461758066` release success `13f57b5`；`50461754002` ci success `13f57b5` |
| compare `v0.36.58...main` | ahead 1 / behind 0，仅 `docs/audits/round-45` 删除与 `docs/audits/round-46` 新增（审计文档） |

结论：开工时工作区干净，`HEAD == origin/main == 3ec770d`；产品代码与生产 v0.36.58 一致，主分支仅多一轮审计文档。

## 二、源码复核结论（与 Round 47 任务边界）

- `internal/web/dist/assets/js/views/overview.js`：原实现用 `/api/system/info` 的 live 会话计数（`running && !stalled`）标为「路镜头」（KJ-UI-R33-006 根因）；横幅由磁盘、会话数、AI 错误、令牌、开放告警多路拼出，同一对象可被重复点名；无轮询、无 cleanup。→ 本轮改为单一 `/api/cameras/health` 快照驱动的五态汇总条 + 镜头行 + `overviewIssues` 去重横幅 + 10 秒轮询 + cleanup。
- `internal/web/dist/assets/js/lensstate.js`：`lensState`/`mediaState` 已有状态词表与 45s 停写阈值；本轮新增 `MEDIA_STALE_MS=15000`、`overviewState`/`overviewCounts`/`overviewAction`/`overviewIssues` 纯函数，便于单测。
- `internal/runtime/media_health.go` + `internal/hub/hub.go`：`MediaHealth` 原本已有相机级 `LastFrameMS/Stalled` 与镜头级录像字段，但没有逐镜头最后画面时间与相机最近在线时间；`hub.Stats().LensLastFrameMS` 已有逐镜头视频帧时间未暴露。→ 本轮只读增量暴露 `LensHealth.last_frame_ms` 与 `MediaHealth.last_online_ms`，不改采集、录制或策略。
- `internal/runtime/alerts.go` / `internal/store/alerts.go` / `internal/httpapi/handlers_alerts.go`：开放告警按 (kind, subject) 折叠（`RaiseAlert` 更新计数），`subject` 为相机 ID 或镜头 ID；`/api/alerts?open=1` 已足够供概览去重合并，无需改后端告警逻辑。
- 新发现（见 `AUDIT-ROUND-47.md` KJ-R47-001）：`hub` 的相机级 `lastFrame` 被任意帧（含音频）刷新，而逐镜头 `g.lastMS` 仅视频帧更新，`pump` 停滞看门狗同样用相机级 `lastFrame`。生产 AFTER 期间自然观察到仅预览的自动摄像头视频停滞 17–74 秒而相机级 `stalled=false`；概览用逐镜头 `last_frame_ms` 正确显示「画面停滞」。本轮不改看门狗（范围与风险），登记 OBSERVING。

## 三、本轮提交与 CI/Release（实时核对）

| 项 | 值 |
|---|---|
| 产品提交 | `8101aaadfec26339a664a9b7093d3277e24ff60e`（`feat(overview): trustworthy camera health home … (v0.36.59)`），11 文件 +891/−138 |
| CI run | `50486899118` success |
| Release run | `50486898991` success，发布 2026-12-19T12:25:55Z，5 个资产 |
| Release 资产 | `kanjia-image-v0.36.59.tar` 214,348,288 B（sha256 `01496621e66e5f61aa81d009e632d9a567995464e4c2695cfad81b7b22b320f1`）；`kanjiad-linux-amd64` 21,688,400 B（sha256 `751a17933a671b288b0ce17f2b9b550694d5bec81b2fbb94f2921719216e6226`）；manifest 620 B；两个 `.sha256` |
| manifest | `commit 8101aaad…`，run `50486898991`，`in_image_binary c4db55d5fd7aa8d89e328b97243d3cd3624e2edbea0dc9ad3890cfd865297ede`，`version kanjia v0.36.59 (8101aaa) linux/amd64 go1.26.12` |
| 生产部署 | 镜像 `kanjia:v0.36.59`（`sha256:c7e89342b377aaae30f9e349d2b7da427ca701a314dfe474c6f8a04f25a94981`），2026-12-19T12:30:12Z 启动，`restarts=0`，健康 |
| 生产一致性 | 守卫 post：`running binary matches the release asset c4db55d5fd7aa8d8`；版本 `v0.36.59 (8101aaa)`；`restarts=0`；相机 5→5、人物 3→3、人脸 26→26、标签 3→3；无新 ERROR |

## 四、结论

- 开工时的实时 GitHub 核对、Round 47 产品提交、CI、Release 与生产部署链路一致，生产运行镜像与发布资产逐项对得上（版本字符串 + 镜像内二进制 sha256 + 发布 tar sha256）。
- 本轮只改概览页及其只读支撑字段；未触碰事件页、实时墙、同步页、设置页、回放页与录像策略/配置。
- 生产验收结果与限制见 `ROUND-47-REPORT.md` 与 `ui-overview-round-47.json`；新观察 KJ-R47-001 与历史状态表见 `AUDIT-ROUND-47.md`。
