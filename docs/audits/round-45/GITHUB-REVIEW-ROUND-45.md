# Round 45 GitHub 复核（GITHUB-REVIEW-ROUND-45）

- 仓库：`https://github.com/slowalker-uhi/kanjia`（public，默认分支 `main`）
- 采样时间：2026-12-18T18:01Z–18:15Z（UTC）；复核包元数据采集于 `runs/r45/review/meta/`（已随清理删除，数据固化于 `CODE-REVIEW-PACK-ROUND-45.zip` 的 `meta/`）
- 采集方式：`gh api repos/slowalker-uhi/kanjia/...`（commits/main、tags、releases、actions/runs、compare）与本地 `git fetch`/`git diff`

## 一、远端与本地状态

| 项 | 值 |
|---|---|
| 远端 main（复核时） | `60a3bded19c8fcf286f70a4902813383fae40b1e`（v0.36.57） |
| 本地 HEAD（复核时） | 同上；工作树干净 |
| 基线（上一版生产） | v0.36.56 `dd024090c1a1a797abec52dda5c9c5531565431a` |
| 上一轮审计提交 | `da7ba03`（R44 文档 + R42/R43 附录） |
| 标签 | `v0.36.57` → `60a3bde`；`v0.36.56` → `dd02409`；`v0.36.55` → `942fb9d`；`v0.36.54` → `f53f1a3` |
| 本轮提交数（产品） | 1（`60a3bde`）；自 v0.36.56 起共 3 个（含 `da7ba03` 文档） |

## 二、正式 Release 与 Actions

| 项 | 值 |
|---|---|
| Release | `v0.36.57`，published 2026-12-18T18:03:47Z，非 draft、非 prerelease，5 个资产 |
| 资产 | `kanjia-image-v0.36.57.manifest.json` 620 B（sha256:e151564f…）；`kanjia-image-v0.36.57.tar` 216,954,880 B（sha256:68e798b8…）；`.tar.sha256` 83 B；`kanjiad-linux-amd64` 21,647,312 B（sha256:e80cd3b2…）；`.sha256` 86 B |
| 清单 | commit `60a3bde`，run `50355740262`，`in_image_binary ab7397570f…`，`version "kanjia v0.36.57 (60a3bde) linux/amd64 go1.26.12"` |

| Run | 工作流 | 结论 | 头提交 | 时间（UTC） |
|---|---|---|---|---|
| 50355740262 | release | success | 60a3bde | 18:01:08–18:03:50 |
| 50355732047 | ci | success | 60a3bde | 18:01:05–18:08:17 |
| 50316453560 | ci | success | da7ba03 | 14:33:00–14:38:52 |
| 50312025525 | ci | success | a1f5f97 | 14:08:45–14:15:14 |
| 50304376525 | release | success | dd02409 | 13:24:00–13:27:28 |
| 50304370700 | ci | success | dd02409 | 13:23:58–13:29:32 |

本轮未触发 Integration 工作流（无合成媒体改动；真实媒体门禁在本地 docker + ffmpeg 跑完，6 项 PASS）。

## 三、差异范围

| 范围 | 文件数 | 增/删 |
|---|---|---|
| 本轮产品（`dd02409..60a3bde`，排除 `docs/audits`） | 30 | +2570 / −361 |
| 自 v0.36.56 全量（含文档） | 40 | +4139 / −1749 |
| 本轮提交 | 1 | — |

产品改动：`internal/motion/motion.go`、`internal/runtime/motion.go`、`internal/store/{events.go,schema.sql,store.go}`、`internal/httpapi/{handlers_cameras.go,handlers_events.go,handlers_motion.go,handlers_zones.go,router.go}`、`internal/web/dist/{index.html,assets/css/app.css,assets/css/tokens.css,assets/js/main.js,assets/js/timeline.js,assets/js/util.js,assets/js/theme.js(新),assets/js/coordinator.js(新),assets/js/views/events.js,playback.js,settings.js,sync.js}`、测试与脚本、`CHANGELOG.md`、`docs/release-notes-v0.36.57.md`、`docs/ui-feature-map.md`、`docs/roadmap.md`。

## 四、源码审查要点

- **主题**：`index.html` 在样式表之前内联设置 `data-theme`/`theme-color`，避免首屏闪白；`tokens.css` 提供 `:root` 与 `:root[data-theme="light"]` 两套变量；`util.js themePalette()` 通过 `getComputedStyle` 读 CSS 变量并缓存，主题切换时失效；`timeline.js`/`sync.js` 不再含颜色字面量（节点测试 `theme_test.mjs` 强制）。
- **回放**：`playback.js` 并行请求 `/api/recordings`、`/api/events`、`/api/timeline`；`paintDayMeta()` 展示三时间；`idleReason()` 区分开放段、AI 目标策略空闲、计划暂停、无新帧、无录像；`syncStageAR()` 在 `loadedmetadata` 时按 `videoWidth/videoHeight` 更新 `--stage-ar`；`gapAround()` 给空档时长与前后段；服务端 `parseRecordingRange` 拒绝负值、倒置、>26h 跨度。
- **同步**：`coordinator.js` 为纯逻辑（可 Node 单测）：`plan(ms)` 递增 generation，同段且已 ready/playing/paused/loading 时返回 `kind:"seek"`（不重载 `src`），否则 `kind:"load"`；无段时返回 `gap` 或 `no_recording`；`planDrift()` 只针对漂移镜头；`apply()` 拒绝过期 generation。`sync.js` 在 `loadedmetadata` 后再设置 `currentTime`；转码流（非 H.264）用 `from=` 重新加载，不在转码后流上二次 seek；`srcKey` 去重；12s/40s 超时守卫 → `error`；`markLoaded/markPlaying` 只在当前 generation 生效。
- **移动治理**：`motion.Classify` 基于连通域、亮度突跳保持（3 帧）、8×8 哈希重复；`runtime/motion.go` 把 `motion_quality/motion_reason` 写入事件（只加列，旧库兼容，回滚安全）；`MinArea` 默认 4、`EnvLuma` 默认 20，可按镜头覆盖并在 `handlers_zones.go` 校验（1..64 / 1..120）；`writeErr` 改用值类型 `apiError` 修正 400→500。
- **无回归**：未触碰 `recorder` 短片管线、WS 实时墙传输（`livews.js` 本轮无改动）、AI 目标录像策略与生产配置。

## 五、打包与身份对账

- `CODE-REVIEW-PACK-ROUND-45.zip`：57 条目，内嵌快照 2,200,930 B（固定 `60a3bde` 的 `git archive`，排除 `docs/audits`）；`meta/` 含 repo、release、runs、tags、compare、scope、release-manifest；`manifest.json` 逐文件字节与 sha256；已剔除 76 个历史审计文件。
- 生产身份：发布二进制 sha256 `e80cd3b2…`；清单 `in_image_binary ab7397570f…`；生产运行镜像 `b31866dc…` 内 `/opt/kanjia/kanjiad` 校验与清单一致（guard post 输出）；部署前备份 `kanjia-20261219-021007.db` digest `8ed80142dd295856`。
- 门禁：Go build/vet/`go test -p 2 ./...`/race 全部通过；真实媒体 6 项 PASS；JS 语法 25/0、导入 24/109/0、编码 903/0；节点单测 43/43；提交前凭据扫描 18 项 0 发现。

## 六、残余风险

- `WARN event clip failures failed=138`（历史遗留失败汇总，队列 pending=0，新短片正常）未在本轮清理。
- 移动分类阈值仍为默认值（`MinArea=4`、`EnvLuma=20`），需按现场继续观察（KJ-R45-005 OBSERVING）。
- 6 路同步生产未验收；Safari/Firefox 未测。
