# Round 48 GitHub 复核（GITHUB-REVIEW-ROUND-48）

- 仓库：`slowalker-uhi/kanjia`；复核时间：2026-12-19 21:51（UTC+8）/ 13:51Z 前后，使用实时 GitHub API（`gh api repos/slowalker-uhi/kanjia/...`）。
- 基线：生产 v0.36.59（`8101aaa`，镜像 `sha256:c7e89342…`）；本轮交付 v0.36.60（`833deaa`）+ 热修 v0.36.61（`692e89c`）。

## 一、实时远端状态（开工时）

| 项 | 值 |
|---|---|
| `main` HEAD | `7101047e1f5f86caa2e9f1e3ebd9c3372bee12d0`，2026-12-19T13:14:53Z（docs round 47） |
| 最近提交 | `7101047` docs round 47；`8101aaa` v0.36.59；`3ec770d` docs round 46；`13f57b5` v0.36.58 |
| tags | `v0.36.59` → `8101aaadfec26339a664a9b7093d3277e24ff60e`，`v0.36.58` → `13f57b5b666e…`，`v0.36.57` → `60a3bded19c8…`，`v0.36.56` → `dd024090c1a1…`，`v0.36.55` → `942fb9d7df92…`，`v0.36.54` → `f53f1a38658d…`，`v0.36.53` → `c725805cea70…`，`v0.36.52` → `c88f0694d717…` |
| releases | `v0.36.59` 发布于 2026-12-19T12:25:55Z（5 资产）；`v0.36.58` 07:51:33Z；`v0.36.57` 2026-12-18T18:03:47Z；`v0.36.56` 13:27:24Z；`v0.36.55` 10:45:46Z |
| CI / release runs | `50491828401` ci success `7101047`；`50486899118` ci success `8101aaa`；`50486898991` release success `8101aaa`；`50466935672` ci success `3ec770d` |
| compare `v0.36.59...main` | ahead 1 / behind 0，仅 `docs/audits/round-46` 删除与 `docs/audits/round-47` 新增（审计文档） |

结论：开工时工作区干净，`HEAD == origin/main == 7101047`；产品代码与生产 v0.36.59 一致，主分支仅多一轮审计文档。

## 二、源码复核结论（与 Round 48 任务边界）

- `internal/web/dist/assets/js/views/playback.js`（原 1565 行）：单路舞台无密度控制；`DualVideo` 首帧前两个视频元素都可见；`.pb-stage` 固定 `aspect-ratio`、`max-height: calc(100dvh - 340px)`；`#pbExport` 与播放控件平铺；`resolveJump`/`loadDay` 仍为 Round 45 的协调器结构（本轮未改定位逻辑）。→ 本轮新增密度分段 `#pbDensity`、`#pbStatFrame`、`applyDensity()`、`setStageFrame()`、`__pbState` 字段，舞台比例取真实 `videoWidth/videoHeight`。
- `internal/web/dist/assets/js/views/sync.js`（原 658 行）：`renderPanes()` 每次 `all.innerHTML = list.map(paneHTML)` 重建全部分屏并重设 `src` → 切布局/聚焦重复请求媒体；`.sw-n6` 固定 3 列 16:9 随页面流排布，6 路超出 1440×900 首屏。→ 本轮重写为 DOM 复用（`figure` 只建一次，在 `#syAll/#syFocus/#syStrip` 间移动），高度约束网格，`setFocus()`，`#syDensity/#syMode/#syToday`。
- `internal/web/dist/assets/js/player.js`（原 558 行）：`DualVideo` 构造函数未调用 `syncStyles()`，两个 `<video>` 初始可见；`play()` 首帧前切换 active。→ 本轮构造即 `syncStyles()`，`dataset.frame` 门控可见性（`loadeddata` 且 `videoWidth/Height>0` 置位，`emptied`/换 URL/`stop` 清除），同 URL 且已有帧时复用当前元素。
- `internal/web/dist/assets/css/app.css`（原 71,478 B）：`.daystrip` 为 7 列 grid，≤560px 仅 `overflow-x:auto` 子项无法收缩；`.pb-stage video` 与 `.pb-stage.fit-cover video` 之间是字面 `\n` 导致后一条规则失效（KJ-R48-005）。→ 本轮改 flex 日期条、高度约束网格、密度规则（v0.36.61 将聚焦隐藏侧栏限制在 `min-width:901px`）。
- 新增 `internal/web/dist/assets/js/workbench.js`（密度键 `kanjia_pb_density`）与 `scripts/testing/player_test.mjs`、`workbench_test.mjs`。
- 其他页面（事件页、概览页、实时墙、设置页）与录像策略、Yard 配置、原始画质未触碰；`hub` 看门狗 KJ-R47-001 未改。

## 三、本轮提交与 CI/Release（实时核对）

| 项 | v0.36.60 | v0.36.61（热修） |
|---|---|---|
| 产品提交 | `833deaac402a9f532414811bb58707ea17cd83e4`（`feat(playback): workbench density modes, 6-pane first-screen grid, source-ratio stage and frame-gated video visibility (v0.36.60)`），11 文件 +630/−90 | `692e89c715d754afc70e7d3ed3e2744d84bec539`（`fix(playback): keep lens/date sidebar in focus density on narrow screens (v0.36.61)`），3 文件（CSS + 发布说明 + feature map） |
| CI run | `50503338189` success | `50505014109` success |
| Release run | `50503343291` success，发布 2026-12-19T15:14:32Z，5 个资产 | `50505018616` success，发布 2026-12-19T15:31:19Z，5 个资产 |
| Release 资产 | tar 214,349,824 B（sha256 `c7582bd3d08817fed66f545f4fba43222a72981b851703554f88a50c7c033c32`）；binary 21,700,688 B（sha256 `64f7a4353992368636ab78d541185f97e8ba9394a0b5db19c0fbfee4bf09d337`）；manifest 620 B；两个 `.sha256` | tar 214,350,336 B（sha256 `670c906e971399458cd1bdcaa662f69ee08c7f23530563d3db7c07470f5290e0`）；binary 21,700,688 B（sha256 `c9c12f148f8bc73b9db175a72ea9ebcb6386fbcd7bf1031b0317361c1677f666`）；manifest 620 B；两个 `.sha256` |
| manifest | `commit 833deaac…`，run `50503343291`，`in_image_binary 95d5893d41007355bf61e6ad58d3e29061a8bad0d5f685f5b86564d0606799b9`，`version kanjia v0.36.60 (833deaa) linux/amd64 go1.26.12` | `commit 692e89c7…`，run `50505018616`，`in_image_binary 7080385f96c1c2d94fb988264043775906ae949adc1a8eaf5202f82bba6f6a04`，`version kanjia v0.36.61 (692e89c) linux/amd64 go1.26.12` |
| 生产部署 | 镜像 `kanjia:v0.36.60`（`sha256:55e662ca856dfaaa32759b4028c7e919c8575014103d6602aa8f092df498dc68`），2026-12-19T15:18:35Z 启动，`restarts=0` | 镜像 `kanjia:v0.36.61`（`sha256:1c89aceae2b915ad3d5f682f979846f9e70f271800135ee74ef2e891d18b2def`），2026-12-19T15:34:31Z 启动，`restarts=0` |
| 生产一致性 | 守卫 post：`running binary matches the release asset 95d5893d…`；版本 v0.36.60；`restarts=0`；相机 5→5、人物 3→3、人脸 26→26、标签 3→3；无新 ERROR | 守卫 post：`running binary matches the release asset 7080385f96c1c2d9`；版本 `kanjia v0.36.61 (692e89c) go1.26.12`；`restarts=0`；相机 5→5、人物 3→3、人脸 26→26、标签 3→3；无新 ERROR |

- compare `v0.36.59...692e89c`：3 个提交（`7101047` docs round 47、`833deaa`、`692e89c`）；全量 21 文件 +1985/−1767（含 docs 删除/新增），产品范围 11 文件 +630/−90。
- v0.36.61 的发布说明与 CHANGELOG 同步记录 v0.36.60 的回归修复。

## 四、结论

- 开工时的实时 GitHub 核对、Round 48 产品提交、CI、Release 与生产部署链路一致；生产运行镜像与发布资产逐项对得上（版本字符串 + 镜像内二进制 sha256 + 发布 tar sha256）。
- 本轮只改回放/同步工作台及其样式、`DualVideo` 与相关测试；未触碰事件页、概览页、实时墙、设置页、录像策略/配置。
- v0.36.60 在 AFTER 验收时暴露移动端聚焦隐藏侧栏问题（KJ-R48-006），以 v0.36.61 热修并重新走完守卫与生产验收。
- 生产验收结果与限制见 `ROUND-48-REPORT.md` 与 `ui-playback-round-48.json`；登记册见 `AUDIT-ROUND-48.md`。
