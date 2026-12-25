# GitHub 审阅 — Round 70

- 审阅时间：2026-12-25（Asia/Shanghai）
- 仓库：`https://github.com/slowalker-uhi/kanjia`（public，default branch `main`）
- 开工基线：`HEAD = origin/main = 9cb58b1`（`docs: keep the round 69 handoff robust to the trailing docs commits`）；上一 tag `v0.36.94` → `eb85c31d896723fdd850d2eba2eae8594c8395d8`；开工生产运行 v0.36.94（`eb85c31`，镜像 `sha256:68a68986…`），与 GitHub tag 一致。
- 收尾：产品 tag `v0.37.0` → `e2874e2425eb60856606b506dc5b4aa9b58734dd`；产品 commit `8e9336bb1d4e72bbd573733017fdd1f134d5a3f0`；发布后回填 `3c1fda24fd1d8a23b92d05ddbc34429437ac5122`；docs 提交 `39de182`（docs CI `51808983409`）；生产运行 v0.37.0（`e2874e2`，镜像 `sha256:c6022e7f…2fe0`）。
- 数据来源：`gh release view v0.37.0`、`gh api .../compare/v0.36.94...v0.37.0`、`gh run list`（2026-12-25 抓取，见 `runs/r70/gh/` 与 `runs/r70/release-evidence.json`）。

## 一、本轮提交（旧 → 新，均已 push）

| SHA | 类型 | 标题 |
| --- | --- | --- |
| 8e9336b | feat(product) | feat(web): rebuild the app shell and views on a modular design system |
| e2874e2 | docs（tag `v0.37.0`） | docs: round 70 release notes, changelog, readme and feature map |
| 3c1fda2 | docs | docs: backfill the v0.37.0 release notes asset table |
| 39de182 | docs | docs: record round 70 reports, evidence and screenshot pack（含删除 `docs/audits/round-69/`） |
| d1327d7 | docs | docs: record round 70 docs commit and CI run（回填 `docs_commit` / `docs_ci`） |
| 收尾修正（`git log -1`） | docs | docs: fix the round 70 evidence JSON size in the deliverable table |

- 全部使用 Conventional Commits；product / docs 分开提交。
- 产品提交正文说明：8 模块样式与单一令牌、6 项顶栏与手机「更多」Sheet、运维并入设置、设置拆 5 子模块、各视图重写、改密载荷与 ONVIF 口令框修复、短片占用异步位置、开关宽度修复、非录像镜头预览门控。
- `9cb58b1..v0.37.0`（本轮产品+发布文档）：43 文件，+15,303 / −7,584（`git diff --shortstat`）。
- `v0.36.94..v0.37.0`：54 文件，+17,749 / −9,464（含 Round 69 的 5 个 docs 尾部提交 5dbea7c…9cb58b1 与 Round 70 的 3 个提交）。

## 二、compare 与 tag

- `v0.36.94...v0.37.0`：`ahead_by 8`、`total_commits 8`（5dbea7c、7e2fd38、824f0dc、b32e8be、b7f0357、9cb58b1、8e9336b、e2874e2）。
- `v0.36.94...3c1fda2`：`ahead_by 9`（+ 3c1fda2）。
- tags（最近 8 个）：`v0.37.0`（e2874e2）、`v0.36.94`（eb85c31）、`v0.36.93`、`v0.36.92`、`v0.36.91`、`v0.36.90`、`v0.36.89`、`v0.36.88`。

## 三、Release 资产（v0.37.0，publishedAt 2026-12-25T14:40:38Z，7 资产）

| 资产 | 大小 | SHA256 |
| --- | --- | --- |
| kanjia-image-v0.37.0.manifest.json | 897 | `sha256:b5da5750749095a719afa3da64701b912ea2b090410081fbdeb6a5453d76285e` |
| kanjia-image-v0.37.0.tar | 215,126,528 | `sha256:6e59e9d5c1ad1719dd5659e64e62382c24a88411bcf6a1416fcbc6c310479ab5` |
| kanjia-image-v0.37.0.tar.sha256 | 83 | `sha256:d891c84e3ac7c2db933999ed1c74bc39825a63c7c3893b5267413228c173c056` |
| kanjia-media-core-linux-amd64 | 1,026,336 | `sha256:da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| kanjia-media-core-linux-amd64.sha256 | 96 | `sha256:0b43e2dcc2e9e75e8d603fdd173784914a7ca2703f31cc3bafb66478b0a80438` |
| kanjiad-linux-amd64 | 22,768,368 | `sha256:daa3fb6b12a19c303ab56acb0f96641664ea83448db90a9dc6cf43741156fc27` |
| kanjiad-linux-amd64.sha256 | 86 | `sha256:495f437f9275c3590be967db9be9a0ad042e0cf45ca8ac1112a71166986fd8cd` |

- Release 正文与 `docs/release-notes-v0.37.0.md` 一致（`release_body_updated_from_docs=true`），含本轮变更、兼容性与升级、已知限制、下载与验证。
- manifest 身份：`version "kanjia v0.37.0 (e2874e2) linux/amd64 go1.26.12"`；`runner_image_id sha256:3caf831c…`；`in_image_binary 3f24b9fe7cee…3487`（22,768,176 B）；`in_image_rust_helper da464fcb…e088f`；`export_seconds=91`。

## 四、CI / Release / Integration

| 工作流 | run | commit | 结果 |
| --- | --- | --- | --- |
| ci | 51799703763 | e2874e2 | success（14:28:10Z → 14:36:38Z） |
| release | 51800824102 | e2874e2 | success（7 资产；14:37:09Z → 14:40:41Z） |
| ci | 51801948923 | 3c1fda2 | success（14:46:24Z → 14:53:40Z） |
| ci（docs） | 51808983409 | 39de182 | success（15:43:06Z → 15:51:10Z） |
| integration | — | — | NOT RUN（本轮仅前端改动，未触发） |

- 部署：镜像 `sha256:c6022e7f24cc30478598b479cfc6206bb7d4da685d75ca5ff3f1a0fe2df22fe0`（`kanjia:v0.37.0`），首次 started `2026-12-25T14:43:55.849600359Z`，healthy；15:14:06Z 计划内 scheduled-refresh 自重启（restarts=1，非缺陷）；`deploy_guard` pre/post 0 failures；部署前一致性备份 `bk-20261225-224246-v0.36.94` restore-ready。
- 回滚：`kanjia:v0.36.94`（`sha256:68a68986…`）保留在生产；`kanjia:v0.36.93` 在清理中删除。

## 五、文档与版本一致性核对

- `README.md:5` 当前版本 v0.37.0；`README.md:97` 示例镜像 `kanjia:v0.37.0`；`CHANGELOG.md:3` `## v0.37.0`；`docs/release-notes-v0.37.0.md` 存在且与 Release 正文一致；`docs/ui-feature-map.md:713` `## Round 70（v0.37.0）`；`docs/design-notes.md`、`docs/ui-ux-guidelines.md` 随发布更新。
- tag `v0.37.0` → `e2874e2`；manifest 的 commit/identity 与 tag 一致；生产 `/api/version` = `v0.37.0 / e2874e2 / go1.26.12`；生产镜像内二进制 sha `3f24b9fe…` 与 manifest `in_image_binary` 一致，Rust helper `da464fcb…` 与 Release 资产 `kanjia-media-core-linux-amd64` 一致；Release 独立构建的 `kanjiad-linux-amd64`（`daa3fb6b…`，22,768,368 B）比镜像内二进制大 192 B（KJ-R70-011，observation，非阻塞）。
- 审计目录 `docs/audits/round-70/` 5 个入库文件 + 1 个 gitignored 截图 ZIP（共 6 个，≤10）；`docs/audits/round-69/` 已从工作区移除（历史在 git）。

## 六、用户可感知变化（Release notes 对应）

- 桌面顶栏收敛为 6 个入口（概览 / 实时 / 回放 / 事件 / 设备 / 设置），运维并入设置（`#/ops` 自动跳到 `#/settings?sec=ops`）；手机 5 槽底栏 +「更多」Sheet 直达设备、设置、运维、主题、账号与退出。
- 8 个模块化样式表替代单体 `app.css`，深浅主题在页面、图表、时间轴与分享页保持一致；统一抽屉/浮层交互。
- 概览、实时、回放、事件、设备、设置重做：回放新增上一/下一录像段（`GET /api/recordings/neighbors`），事件详情与导出改为抽屉，事件列表双行筛选 + 浅色密度图 + 底部批处理条，设备页镜头配置抽屉与状态门控预览。
- 修复：设置页改密字段名（`{old,new}`）、ONVIF 口令框类型（`type="password"`）、短片占用异步位置、设置页 390/320 的 4 px 溢出、非录像镜头预览 503 破图。
- 兼容：无后端接口、数据库 schema 与配置项改动；旧链接 `#/ops`、`#/sync` 仍可用；`sw.js` 预缓存清单同步更新。

## 七、已知未解决

- KJ-R70-007（P3）：移动端部分触控目标 28–32 px、开关 38×22 px，低于指南 44 px；OPEN/DEFERRED。
- KJ-R70-008（P3）：回放导出抽屉「跨度」请求窗口与有效时长（整段对齐）口径不同，文案未说明；OPEN/DEFERRED。
- KJ-R70-009（P3）：`scripts/check_frontend_assets.py` 未接入 `scripts/gate.sh` / `ci.yml`；OPEN。
- KJ-R69-006（P2，OBSERVING）：非录像策略镜头（`policy_idle`）仍按 30 s 拨号重连，cs2 中继失败刷 WARN；无录像损失；本轮未改连接策略。
- KJ-R67-007 / KJ-R68-008（OBSERVING）：生产偶发事件详情 404 本轮未复现（开工前 17 条诊断：15 条 `visible_read=false visible_write=true`、2 条 `visible_write=false`）。
- KJ-R68-009（P3，[存疑]）、KJ-R65-009（待所有者确认）、KJ-R65-010（OBSERVING）沿用。
- 观察：KJ-R70-010 planned self-restart；KJ-R70-011 192 B 二进制差异；KJ-R70-012 CSP Report-Only；KJ-R70-013 `share.html` 未采集（NOT_RUN）。
- 未验证：Safari / Firefox 与真实移动设备、屏幕阅读器/触摸手势、自动对比度采样、integration 工作流（NOT_RUN）、CSP 强制模式。
