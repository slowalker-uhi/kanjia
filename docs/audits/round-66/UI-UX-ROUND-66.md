# UI/UX 审计 — Round 66（v0.36.90）

- 生产基线 BEFORE：v0.36.89（`c62466b`），2026-12-24 19:40 CST 采集，20 张
- 生产 AFTER：v0.36.90（`29c8040`），2026-12-24 19:49 CST 采集，22 张
- 截图包：`KANJIA-UI-ROUND-66-v0.36.90.zip`（`production/before`、`production/after`、`production/flow-before.json`、`production/flow-after.json`、`production/ui-accept-prod.json`、`laboratory/`、`screenshot-index.json`、`SHA256SUMS`、`README.md`）
- 采集方式：本机 Chrome（headless，Playwright，`executable_path=C:/Program Files/Google/Chrome/Application/chrome.exe`）打开生产 Web UI，注入已登录令牌（不绕过认证）；所有截图 `overflow_px = 0`
- 采集脚本：`runs/r66/shots66.py`；索引：`runs/r66/shots-before/screenshot-index.json`、`runs/r66/shots-after/screenshot-index.json`

## 一、覆盖矩阵

| 路由 / 动作 | BEFORE（v0.36.89） | AFTER（v0.36.90） | 视口 / 主题 |
| --- | --- | --- | --- |
| `#/playback` 单镜头（日期条 + 预览 + 时间轴） | 有（日期条 7 个连续自然日无段数，预览 767px，时间轴 1091px 在首屏外） | 有（日期条带段数，预览 500px，时间轴 827px < 900） | 1440x900 深/浅、1024x768、390x844、320x568/720 |
| `#/playback?mode=multi`（2 路 / 3 路） | 有 | 有 | 1440x900 深/浅、1024x768、390x844、320x568/720 |
| 全部日期弹层 `#wsDaysAll` | 无（BEFORE 无此入口） | 有（13 个有录像日期，当前镜头/全部可回放镜头两种范围） | 1440x900、390x844 |
| `#/sync` 兼容深链接 | 有（停留在 `#/sync?…`） | 有（规范化到 `#/playback?…&mode=multi`，保留 day/t/lens/lenses/layout） | 1440x900、390x844 |
| `#/cameras`（含「查看回放」链接） | 有 | 有（链接指向 `#/playback?lens&day&t`） | 1440x900、390x844 |
| `#/events` / 事件详情 | 有 | 有（未改） | 1440x900 |
| `#/overview` / `#/settings?sec=rec` | 有 | 有（未改） | 1440x900 |
| 键盘：日期按钮 → 日期条焦点保留 → Tab 离开播放键 | — | 有（生产验收项） | 1440x900 |

BEFORE 与 AFTER 采集同一脚本、同一流程。BEFORE 上不存在日期弹层、段数与规范化是**功能尚未发布**（v0.36.89），不是采集失败。

## 二、本轮用户可见变化（与代码一致）

| 位置 | 旧行为（v0.36.89） | 新行为（v0.36.90） | 证据 |
| --- | --- | --- | --- |
| 导航（桌面 + 移动端「更多」） | 有独立「多镜头」入口（8 项导航） | 只有「回放」（7 项导航）；移动端「更多」sheet 无「多镜头」/「回放」 | AFTER `flow.desktop_playback_state.navLabels` = 概览/实时/回放/事件/相机/运维/设置；`playback_ui_accept.py` mobile-more 检查 |
| `#/sync` 兼容入口 | 停在 `#/sync?day=…&mode=multi…` | 规范化到 `#/playback?day=2026-12-23&mode=multi&lens=…&lenses=…&t=…&layout=2`，只渲染 1 个网格 | AFTER `flow.sync_normalized.hash`；生产验收项 |
| 回放页头 | `回放工作台` + 模式切换 + 镜头选择 | `回放 2026-12-24`（日期徽标）+ 模式切换 + 镜头选择 + 密度切换 | AFTER `h2` = 「回放 2026-12-24」 |
| 日期条 | 7 个连续自然日，无段数，可点到未来日期（点下一天 → 2026-12-25） | 只列有录像的日期，按钮显示 `周X M/D` + `N 段`（可带 `· L 路`）；`#wsDate` max=today，输入明天夹到今天；`#wsDaysStatus` = 「共 13 个有录像日期」 | AFTER `day_texts` = 「周五12/18 83 段 … 周四12/24 170 段」；BEFORE `day_texts` = 「五12/18 … 四12/24」 |
| 上/下一日期 | 上一天/下一天自然日 | 上一个/下一个**有录像**的日期（跳过空日期；今天为最新时 `next` disabled） | AFTER `prevDisabled=false nextDisabled=true`；生产验收项 prev→2026-12-23、next→2026-12-24 |
| 「回到今天」 | 回到今天（可能空） | 「回到最近录像」（今天有录像选今天，否则最近不晚于今天的录像日） | 生产验收项 |
| 日期弹层 | 无 | 「全部日期」弹层：13 个有录像日期，可切换「当前镜头 / 全部可回放镜头」范围 | AFTER `days-modal-desktop`、`days-modal-m390` |
| 空状态 | 无 | `#wsDayEmpty`：未来日 / 无录像日 / 早于已加载范围 三种文案 + `#wsDayEmptyJump` 跳到最近录像日期 | 代码 `updateDayEmpty()`；生产验收项「未来日期夹到今天」 |
| 预览高度 | 单镜头 767px，占满首屏 | 桌面单镜头 `max-height: clamp(220px, calc(100dvh - 400px), 500px)` → 实测 500px（previewBottom 810），时间轴 top 827 < 900；移动 390 实测 186px | AFTER `preview_height_px` 500 / `timeline_top_px` 827；生产验收项 preview 543（带控制条时） |
| 查询失败 | — | `#wsDaysRetry` 错误态 + 保留旧列表；`AbortController` + `daysSeq` 防旧响应覆盖 | 代码 `loadDays()`；`workspace_test.mjs` 22 项 |

## 三、状态与错误态

- 日期加载中/失败/空：失败显示错误态 + 重试按钮，不伪装成「无录像」；空列表显示空态文案。
- 无录像日深链接：`#wsDayEmpty` 说明 + 跳转按钮；未来日期输入被夹到今天并 toast。
- 段数缺失（`lens_count`/`segment_count` 为 0）：不显示该日期（API 只返回有段的日期）。
- 页面 console 错误：AFTER 采集流程 0 个 page error（脚本记录）；BEFORE 同样 0。
- 生产 `#/playback?mode=multi` 三路布局：`layout=3` 截图存在（`playback-multi3-desktop`）。

## 四、无障碍与交互（做了 / 没做）

- 已做：日期条按钮可聚焦，刷新日期条后焦点保留在日期条（`#wsDays button.on`）；Tab 从 `#wsPlay` 离开到 `wsBack`；日期弹层为按钮列表；深/浅双主题；1440/1024/390/320 全部 `overflow_px=0`；320px 触摸目标 ≥32px；日期条重绘前后保存/恢复焦点（`renderDays`）；`updateDayControls` 在按钮 disabled 时把焦点转给 `on`。
- 已做：`node --test scripts/testing/workspace_test.mjs` 22 项通过（`recordedDayKeys`/`dayStatsOf`/`pickRecordedDay`/`stepRecordedDay`/`nearestRecordedDay`/`normalizeDayInput` 等纯函数）。
- NOT_RUN：屏幕阅读器；触屏手势；Safari/iOS；事件详情「跳回放」按钮（生产当日首事件无 coverage 按钮，验收脚本记 NOT_RUN）。

## 五、脱敏范围

- 截图：对页面内所有 `video/img/canvas` 与背景媒体覆盖不透明遮罩（真实摄像头画面不出现），文本层替换摄像头/镜头别名、IP、MAC、16 位十六进制 ID、`/volN/...` 与 `/home/...` 路径、长数字。
- 压缩包内 JSON：`scrub_text` 处理 IP、镜头 ID、路径、URL、`t=` 令牌；打包前 `LEAK` 正则扫描失败即中止。
- 未脱敏项：页面布局、按钮文案、数值（段数/计数/时间）保留，用于对照业务状态。

## 六、结论

- 本轮 4 个用户可见变化（统一回放入口与 `#/sync` 规范化、紧凑预览、只显示真实录像日期+段数、全部日期弹层与空态）都在真实生产 UI 的 AFTER 截图与 `flow-after.json` 有对照证据，BEFORE 为 v0.36.89 同流程采集。
- 生产 UI 验收 `scripts/testing/playback_ui_accept.py` 37 项 0 失败（`runs/r66/ui-accept-prod.json`），LAB 36 项 0 失败；BEFORE/AFTER 各 20/22 张，`overflow_px=0`，版本号与 commit 写进索引。
- 未在生产点通「事件详情 → 跳回放」按钮，记 NOT_RUN；日期条在数据量大（366 天上限）时的性能未测。
