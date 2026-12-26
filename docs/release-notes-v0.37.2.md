# v0.37.2 — 对比度与触控达标，概览、实时与导出体验收口

发布日 2026-12-26。版本 `v0.37.2`，commit `af222f43550ee1597342ff4dc9e4388f1b879e85`。这一版全部是前端（`internal/web/dist` 嵌入资源）、前端测试与门禁：修复概览「最近事件」布局回归与口径不一致，实时预览给按策略待机的镜头补齐「按需连接」提示，导出抽屉写清请求范围与实际导出时长，并把 13 组对比度令牌与 25 类小于 44 px 的触控目标收口到无障碍基线。不改数据库 schema、后端接口与配置项；不新增页面或一级导航。

## 一、本版重点

- 概览「最近事件」恢复紧凑横排：桌面约 70 px 行高，缩略图在左、文字在右，去掉叠加的双色条（修复 v0.37.1 的竖排回归）。
- 概览 Hero、状态带与 KPI 副行统一为「有画面 / 等待目标 / 按策略待机」三段口径：待机镜头不再算进「有画面」。
- 对比度：13 组低于 4.5:1 的颜色令牌对修复，暗/亮双主题的文本对比度全部达到 WCAG AA（脚本实测 63/63 对通过）。
- 移动端触控热区：25 类小于 44 px 的控件收口到 ≥44×44（只在 `@media (hover:none)` 生效），390/320 宽度无横向溢出。
- 实时预览墙：按策略待机的镜头显示「按策略待机 · 正在按需连接，首次连接约需十几秒」与重试次数；默认选中活跃镜头优先（仍自动唤醒，不增加点击步骤），首帧到达后自动回到「直播」。
- 回放导出抽屉同时展示「请求范围」与「按整段对齐后实际导出时长」，有缺口时另行说明。
- 门禁：`scripts/check_frontend_assets.py` 与 6 份前端 Node 测试（131 用例）接入 `scripts/gate.sh` 与 CI；`theme_test.mjs` 的分块解析修复；`sw.js` 缓存版本升到 `r72-v1` 并预缓存 `share.css`。

## 二、新增与改进

### 概览

- 「最近事件」行（`.ov-recent-list .ov-ev-row`）固定为横向布局并清掉 `.ev-card` 的纵向覆盖与 `::before` 色条；状态带数字改用 `-ink` 令牌。
- 新增纯函数 `overviewHealthyCopy(counts, totalLenses)`（`lensstate.js`）：idle 不再并入「有画面」，摘要词表与状态带 / KPI 副行统一为「有画面 / 等待目标 / 按策略待机」。

### 实时预览

- `lensstate.js` 新增 `liveStandbyIDs`（只读 `/api/cameras/health` 的 `policy_idle`，失败回退空集）、`liveDefaultSelection`（活跃在前、待机在后，数量不变）、`liveTileConnectHint`（连接中 / 待机按需连接 / 重试第 N 次 的徽章与遮罩文案）。
- `views/live.js` 打开时拉一次 `/api/cameras/health`（5 s 超时、失败静默回退旧行为）；无已保存选择时默认顺序改为活跃优先（已保存选择与 `?lens=` 单人视图不重排）；待机镜头显示「按策略待机 · 正在按需连接，首次连接约需十几秒」遮罩与「按需连接」徽章，重试时显示次数，首帧到达自动恢复「直播」。

### 回放与导出

- 导出抽屉标签改为「实际导出时长」；脚注恒显「请求范围 HH:MM:SS–HH:MM:SS · 按整段对齐后实际导出 M:SS」，缺口 / 截断另起一行追加；不改变 plan 字段与下载逻辑。

### 对比度与触控（WCAG AA / 44 px）

- `tokens.css` 新增 `--accent-solid(-hover)`、`--ok-solid(-hover)`、`--danger-solid`、`--hud-ok-ink`、`--hud-err-ink`（深浅双主题）；调整亮色 `--ok` / `--ok-ink` / `--ok-hover`、`--faint`（暗 `#8896aa` / 亮 `#5a6675`）与 HUD 状态色，使 13 组失败对全部 ≥4.5:1（脚本实测 63/63 对通过）。
- `@media (hover:none)` 下把 `.btn` / `.chip-btn` / `.seg button` / `.pop-item` / `.set-nav` / `.sw` / `.chk` / `.select-sm` / 事件多选 / 回放日期条与缩放 / 设置导航 等 25 类控件的可点热区收口到 ≥44×44（用不占布局的 `::after` 扩展或 `min-height`，不改视觉密度）。

### 门禁与缓存

- `scripts/gate.sh` 常驻 `frontend-assets`，`WITH_NODE=1` 下跑 `frontend-tests`（缺 node 记 SKIP）；`.github/workflows/ci.yml` 增加 `frontend assets` 与 `frontend tests` 两步。
- `scripts/testing/theme_test.mjs`：`block()` 容忍选择器与 `{` 之间的空白并支持转义，新增 WCAG AA 令牌对断言；`lensstate_test.mjs` 新增 13 条断言（`overviewHealthyCopy` 5 条、待机/实时提示 8 条）。
- `internal/web/dist/sw.js`：`CACHE_REV = "r72-v1"`，`SHELL_ASSETS` 增加 `/assets/css/share.css`。

## 三、修复

| ID | 问题 | 处理 |
| --- | --- | --- |
| Round 72 §1.1A | 概览「最近事件」每行约 130 px：缩略图在上、文字在下居中，左侧留白，且出现两条色条 | `v-monitor.css` 对 `.ov-recent-list .ov-ev-row` 强制 `row` 并 `::before{display:none}`，恢复 96×54 缩略图在左的约 70 px 紧凑行 |
| Round 72 §1.1B | 概览 Hero 写「3 路镜头有画面」而状态带「0 有画面」：`idle` 被算进「有画面」 | `overviewHealthyCopy`：`idle` 不再并入「有画面」，Hero / 状态带 / KPI 副行统一三段口径 |
| Round 72 §1.2 | 按策略待机的镜头进入实时页后黑屏、无说明，默认还会一次性唤醒 3 台待机相机 | 待机镜头显示「按策略待机 · 正在按需连接」与重试次数，默认选中活跃优先，首帧到达恢复直播 |
| KJ-R70-007 | 移动端 25 类控件可点热区低于 44×44 | `@media (hover:none)` 统一收口到 ≥44×44（不占布局扩展 / `min-height`），390/320 无溢出 |
| KJ-R70-008 | 导出抽屉只写「有效时长」，有缺口时请求范围完全不显示 | 改为「实际导出时长」，脚注恒显请求范围与按整段对齐后的实际导出时长 |
| KJ-R70-009 | `check_frontend_assets.py` 与前端 Node 测试未接入 `gate.sh` 与 CI | 接入 `gate.sh`（常驻 `frontend-assets`、`WITH_NODE=1` 跑 `frontend-tests`）与 `ci.yml` |
| KJ-R71-005 | `theme_test.mjs` 的 `block()` 不容忍 `:root {` 的空白，4 pass / 1 fail | 修复 `block()` 空白容忍与转义，新增 WCAG AA 令牌对断言 |
| Round 72 §1.6A | 13 组颜色令牌对对比度低于 4.5:1（暗色主按钮 3.68、亮色 ok 徽章 4.10 等） | 新增 solid 令牌并调整 5 组令牌，`check_contrast.py` 实测 63/63 对通过（暗/亮主题 0 失败） |

## 四、兼容性与升级

- 数据库：无 schema 变更，无数据迁移。
- 接口：无后端改动；前端仍只读既有 `/api/cameras/health` 的 `policy_idle` 字段（v0.37.1 引入）。
- 前端：`sw.js` 缓存版本升到 `r72-v1`，旧 shell 在 activate 时清理；静态资源路径不变。
- 回滚：镜像回退到 `kanjia:v0.37.1` 即可，数据目录不用回退。

## 五、已知限制

- 本轮 Integration workflow **NOT RUN**；验证范围为前端静态检查、6 份 Node 测试（131 用例）、Go 测试（`internal/web`、`internal/httpapi`）、CI 门禁、LAB 浏览器验收与生产部署后观察。
- 生产 AFTER 截图与生产界面验收由本轮审计流程另行采集，不在本文件内。
- 已知旧问题沿用（与本次改动无关）：`GET /api/events/{id}` 偶发 404 诊断日志；`alerts: segment end went backwards` WARN（观察中）。
- 320 px 回放页无录像时 `#wsLocState` 徽章被 `.ws-stage-card{overflow:hidden}` 裁切（既有行为，未在本轮处理）。

## 六、下载与验证

| 资产 | 字节 | sha256 |
| --- | --- | --- |
| `kanjiad-linux-amd64` | 22801136 | `7fb3d7121be9c0ccf0b830b6df265fb7136551a058aa99cc6d2e5636706e5362` |
| `kanjiad-linux-amd64.sha256` | 86 | — |
| `kanjia-media-core-linux-amd64` | 1026336 | `da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| `kanjia-media-core-linux-amd64.sha256` | 96 | — |
| `kanjia-image-v0.37.2.tar` | 215137280 | `2ad8bcd0b3a895de5a8cfc6c2e8e37523a6bac4bd024dc8ad6359c4da0552dc4` |
| `kanjia-image-v0.37.2.tar.sha256` | 83 | — |
| `kanjia-image-v0.37.2.manifest.json` | 897 | `e1c050acb109a72ee3a9e12b633f21bfa89574dcd0c1ecd463740ea80e9370c1` |

验证：`sha256sum -c kanjiad-linux-amd64.sha256`，再运行 `./kanjiad -version`；镜像 `docker load -i kanjia-image-v0.37.2.tar` 后 `docker run --rm kanjia:v0.37.2 -version`。
