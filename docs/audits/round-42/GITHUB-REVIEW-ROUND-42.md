# Round 42 GitHub 复核（GITHUB-REVIEW-ROUND-42）

## 一、真实访问记录

| 项 | 值 |
|---|---|
| 仓库 | `slowalker-uhi/kanjia`（public，默认分支 `main`） |
| 开工时远端 HEAD | `cd9b3e021cb3561fe37332c199cbc800b5e0b5e5`（Round 41 文档提交） |
| 产品代码基线 | `c725805cea70d48dff8181a1fc4ac555b49ec609`（tag v0.36.53） |
| 本轮产品提交 | `f53f1a38658dbeedf7a3ed9f0b7bd0c9a50adade`（v0.36.54，2026-12-18T07:59:46Z） |
| 本轮产品 tag | `v0.36.54`（annotated tag object `c33cfdf6d2349c186420fb106ea5d9f96405aa18` → `f53f1a3`） |
| 远端查询方式 | `git ls-remote origin refs/heads/main refs/tags/v0.36.53 refs/tags/v0.36.54`、`git fetch origin`、`gh api repos/slowalker-uhi/kanjia/commits/main`、`gh release view v0.36.54 --json ...`、`gh run list`（2026-12-18T08:56Z 前后复核） |
| 远端 main 复核 | 写本文时 `refs/heads/main = f53f1a38658dbeedf7a3ed9f0b7bd0c9a50adade`（文档提交随后推送，见 CI 记录） |

## 二、正式发布与 CI

### v0.36.54 正式 Release（非草稿、非预发布）

- `publishedAt`：2026-12-18T08:15:12Z
- 5 个资产：

| 资产 | 字节 | SHA256 |
|---|---|---|
| `kanjia-image-v0.36.54.tar` | 216,925,184 | `40d48e9328b01f6a4170995f97eb0fb0f033f2db5652915da9242ed1154dc295` |
| `kanjia-image-v0.36.54.tar.sha256` | 83 | 内容与上一致（下载后核对） |
| `kanjiad-linux-amd64` | 21,549,008 | `10e52876555344b7edeb736ad2524fe1b3dff37f0a123a7fb8387504cf08c40b` |
| `kanjiad-linux-amd64.sha256` | 86 | 内容与上一致 |
| `kanjia-image-v0.36.54.manifest.json` | 620 | commit `f53f1a3…`，run `50252798653`，in-image binary `b5ff7a3f7d23b3a608f91c39f769a8246f111ff5841ef6d7ee2f411684a862db`，runner image id `sha256:70f64ee82aa0186ae3d3c77f199aafc8b448061fcafd6aa0bb32579aec8925e3` |

### 工作流运行

| run | 工作流 | 分支 | 结论 | 时间 |
|---|---|---|---|---|
| 50252798653 | release | v0.36.54 | **failure**（发布作业在 “Publish all five assets from a draft” 失败：`gh api releases?per_page=50` 未查到草稿，日志打印 `untagged-1e617771fec8c7550506`；实际草稿 `487565218` 已含 5 个资产） | 08:00:16Z–08:03:00Z |
| 50252749105 | ci | main | success | 07:59:54Z–08:04:57Z |
| 50236203112 | ci | main | success | 05:57:58Z–06:02:26Z |
| 50229210151 | release | v0.36.53 | success | 05:03:07Z–05:05:55Z |
| 50229203459 | ci | main | success | 05:03:04Z–05:08:29Z |
| 50226117967 | release | v0.36.52 | success | 04:38:02Z–04:40:43Z |
| 50226113176 | ci | main | success | 04:38:00Z–04:42:22Z |

处理：确认草稿 487565218 已含 5 资产且哈希与本地下载一致后，执行 `gh api -X PATCH repos/slowalker-uhi/kanjia/releases/487565218 -F draft=false` 正式发布（08:15:12Z），随后 `gh release view v0.36.54` 验证 `isDraft=false`、`isPrerelease=false`、5 资产齐全。未改动工作流、未重打 tag。

Integration 工作流：本轮无运行记录（12 条记录中无 Integration）；真实媒体验证在本地隔离 Docker + 真实 ffmpeg 完成（见验证章节）。

## 三、Diff 范围与统计

| 范围 | 文件 | 增 | 删 |
|---|---|---|---|
| 本轮产品（`c725805..f53f1a3`，排除 docs/audits） | 26 | +1714 | −238 |
| 本轮全量（`c725805..f53f1a3`） | 26 | +1714 | −238 |
| 自 v0.36.53 起全量（含 Round 41 文档提交 `cd9b3e0`） | 36 | +4372 | −5230 |
| 提交数 | 本轮 1 个（`f53f1a3`）；自 v0.36.53 起 2 个（`cd9b3e0` 文档、`f53f1a3` 产品） | | |

产品改动覆盖：`internal/runtime/{clipcapture.go, clips_backfill.go, clipinventory.go, pipeline_stats.go, motion.go, ai.go, runtime.go}`、`internal/store/{schema.sql, store.go, events.go}`、`internal/recorder/{recorder.go, clip.go}`、`internal/httpapi/{handlers_cameras.go, handlers_events.go, handlers_maintenance.go, handlers_system.go, router.go}`、`internal/web/dist/assets/js/views/{events.js, settings.js}`、`scripts/deploy_guard.py`、测试文件、`CHANGELOG.md`、`docs/release-notes-v0.36.54.md`、`docs/ui-feature-map.md`。

## 四、源码审阅结论

- 已按最终提交快照 `f53f1a3` 生成独立可读源码包（`CODE-REVIEW-PACK-ROUND-42.zip`，63 个成员，manifest 逐文件字节/哈希，CRC 与 SHA256 校验通过；排除 docs/audits 历史报告与真实数据）。
- 关键修复点：
  - `clipPostWait` 使用 `time.Duration(postUS)*time.Microsecond`（KJ-R42-001）；
  - 捕获登记在锁内完成 ring 快照与会话挂接，锚点用真实触发媒体时间，产出前校验锚点落在连续媒体内（KJ-R42-002）；
  - 历史切片 ffmpeg 显式 `-f mp4`、唯一 `.g<gen>.part.mp4` 临时文件、`mp4LooksValid` 后原子重命名（KJ-R42-003）；
  - 预览/确认计划（`CreateClipPlan`/`RunClipPlan`，10 分钟有效、同范围重跑、dry-run 不移动写游标）（KJ-R42-004）；
  - 每事件 `clip_task_gen` 代际 + CAS 状态更新，失败不覆盖已有可播短片（KJ-R42-005）；
  - 开关/录制关闭/配置变更时 `dropLens`/`dropAll` 与 ring 停用（KJ-R42-006）；
  - `clipinventory.go` 真实文件清点（缓存 60s、分页、限制目录、未知/缺失/未核实分类）（KJ-R42-007）；
  - 事件页 DOM id 去重、`partial` 纳入实时更新、串行原地轮询（KJ-R42-008）；
  - 每镜头管线心跳计数（帧/运动/AI/事件/短片）（KJ-R42-009）；
  - 维护页预览→确认流程与文案（KJ-R42-010）。
- 残余风险：旧短片（legacy 17585 条）无字节元数据，清点给真实字节但不回写；历史补齐写盘未在生产执行；浏览器 HEVC→H.264 兼容回退未由生产自然事件触发。

## 五、包与生产身份核对

- UI ZIP：50 个成员、44 张 PNG、索引 36 张（18 BEFORE_REF v0.36.53 + 18 AFTER v0.36.54）、LAB 8 张；SHA256SUMS 覆盖除自身外全部成员。
- 审查包：63 个成员、snapshot 2,153,878 字节、逐文件哈希校验通过；README 已核对版本与提交（v0.36.53 `c725805` → v0.36.54 `f53f1a3`）。
- 生产身份：容器镜像 `sha256:6dba4631d1435421092bc14fbf93a8f4caad02011c97df2bd35652a5c4590621`，容器内二进制哈希 `b5ff7a3f…` 与 Release manifest `in_image_binary` 一致；启动 2026-12-18T08:17:21Z，restarts=0；回滚镜像 v0.36.53 `ad7b46440b46` 保留。
- 未访问 GitHub 的限制：无（本轮真实访问成功）；外部复审方此前 BLOCKED_ACCESS 的说明保留在 Round 41 报告中。

## 六、证据等级

- 源码复核：`SOURCE_SNAPSHOT_REVIEW`（固定提交 `f53f1a3`）
- 远端/发布核对：`GITHUB_REVIEW`
- 隔离真实媒体：`LAB_VERIFIED`（真实 ffmpeg + 真实模型管线测试，见主报告验证表）
- 生产部署：`DEPLOYED` + `PROD_VERIFIED`（自然事件 18320 motion 无原始录像、独立短片 ready 且真实解码播放）
- 未执行项：历史批量补齐写盘 `NOT_RUN`（未获批准，仅只读预览）；生产自然 HEVC→H.264 兼容回退 `NOT_RUN`。
