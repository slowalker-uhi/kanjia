# UI/UX 审计 — Round 65（v0.36.88）

- 生产基线 BEFORE：v0.36.87（`764c5a1`），2026-12-24 15:0x CST 采集，28 张
- 生产 AFTER：v0.36.88（`f116c7e`），2026-12-24 15:3x–16:0x CST 采集，29 张
- 截图包：`KANJIA-UI-ROUND-65-v0.36.88.zip`（`production/before`、`production/after`、`production/flow-before.json`、`production/flow-after.json`、`laboratory/`、`screenshot-index.json`、`SHA256SUMS`、`README.md`）
- 采集方式：本机 Chrome（headless，Playwright，`executable_path=C:/Program Files/Google/Chrome/Application/chrome.exe`）打开生产 Web UI，注入已登录令牌（不绕过认证）；所有截图 `overflow_px = 0`
- 采集脚本：`runs/r65/shots65.py`；索引：`runs/r65/shots-before/screenshot-index.json`、`runs/r65/shots-after/screenshot-index.json`

## 一、覆盖矩阵

| 路由 / 动作 | BEFORE（v0.36.87） | AFTER（v0.36.88） | 视口 / 主题 |
| --- | --- | --- | --- |
| `#/overview` | 有 | 有 | 1440x900 深/浅、390x844 |
| `#/live` | 有 | 有 | 1440x900 深/浅 |
| `#/playback`（含缺口带/图例/键盘列表/缺口详情） | 有（无缺口 UI：`gap_buttons=0`） | 有（`gap_buttons=20`，`gap-detail-desktop` 1 张） | 1440x900 深/浅、1024x768、390x844、320x720 |
| `#/events` | 有 | 有 | 1440x900 深/浅、1024x768 |
| `#/sync` | 有 | 有 | 1440x900 深/浅 |
| `#/cameras`（含「最近中断」行） | 有（无中断行） | 有（`cameras_gap_rows=3`） | 1440x900 深/浅、1024x768、390x844、320x720 |
| `#/ops` | 有 | 有 | 1440x900 深/浅 |
| `#/settings?sec=rec` | 有 | 有 | 1440x900 深/浅、390x844 |
| 事件详情（当前封面证据 / raw 状态 / 前录后录分段） | 有（旧文案） | 有（`当前封面 未验证`、`原始录像部分保存（覆盖约 2:06）；索引覆盖/文件可读，未逐段验证`、`前录 满足；已保存 0:05`） | 1440x900 深/浅、390x844 |
| 封面候选工作台 | 有（6 候选，均「内容未验证」） | 有（6 候选，均「内容未验证 · 主体位置不确定/局部证据偏向…」） | 1440x900 |
| 原始录像跳回放（`raw_jump`） | `opened=true`，pane 已就绪 | `opened=true`，pane 已就绪 | 1440x900 |

BEFORE 与 AFTER 采集同一脚本、同一流程；BEFORE 上缺口 UI 不存在是**功能尚未发布**（v0.36.87），不是采集失败。

## 二、本轮用户可见变化（与代码一致）

| 位置 | 旧行为（v0.36.87） | 新行为（v0.36.88） | 证据 |
| --- | --- | --- | --- |
| 回放时间轴缺口带 | 时间轴只有可播放段，中断无标注 | 缺口带（`.tl-gap-*`，浅/深双主题）+ 图例「录像中断 / 原因未知 / 摄像头离线（告警重叠）」；`gap_buttons=20` | `playback.js` 314 行增量；AFTER `playback-desktop`、`playback-light-desktop`、`gap-detail-desktop`；`flow-after.gap_detail_via_keyboard` |
| 缺口详情 | 无 | 点缺口（或键盘列表 `#wsGapList`）→ 开始/结束/持续/类型/证据/置信度/说明/上一段可播放/下一段可播放；证据未知时文案「缺少该镜头在此期间的直接证据，无法归因。」，不归因为摄像头离线 | `flow-after.gap_detail_via_keyboard.gapDetailText`：「开始 2026/12/24 00:00:00 结束 2026/12/24 00:52:06 持续 52:06 类型 未知 证据 未知 置信度 未知 …」 |
| 缺口跳转 | 无 | 「下一段可播放」→ `jumpTo(locate)`；无上一段时按钮不出现（`gap_jump_prev_button=false`） | `playback.js` `openGapDetail`；`flow-after` |
| 多镜头 | 只显示当前镜头 | 每个镜头独立 `gapsByLens`（`loadGaps` 带 `gapsSeq`+`AbortController`，失败静默）；切换镜头不串数据 | `playback.js`；LAB 两路源隔离见 `continuity.json` |
| 摄像头页「最近中断」 | 无 | 每个启用且录像的镜头一行：原因未知/告警重叠（相关）/已确认区分，开始时间、最后画面时间、恢复状态（`尚无恢复录像`）、`查看回放` 链接 `#/playback?lens&day&t`、`详情` | AFTER `flow-after.cameras_gap_text`：「indoor 镜头1 原因未知 开始 2026/12/24 15:43:42 最后画面 2026/12/24 15:43:36 尚无恢复录像 查看回放 详情」；`cameras.js` `loadRecentGaps`/`renderGapRows` |
| 事件详情 raw 状态 | 可能显示「录像已关闭」 | 顶层 `raw_media_state`/`raw_reason_code` 与 `coverage` 一致；未知显示「原始录像状态未知（未验证）」，不归因为关闭 | `events.js`；AFTER `detail-desktop` 文本；生产 60 事件 0 mismatch |
| 事件详情前录/后录 | 混在一起 | 事件本体 / 前录 / 后录分段，各自「满足/部分/缺失」与可用区间；只有真实覆盖时才给「从已保存的前录播放」「从事件本体播放」 | AFTER `detail-desktop`：「前录（按策略，要求前 5 秒） 满足；已保存 0:05」「后录（按策略，要求后 10 秒） … 覆盖约 0:10（满足）」 |
| 封面标签 | 只看 `thumb_quality` | 只有 `source=trigger_frame` + `quality=motion_confirmed` + 当前封面 hash == `thumb_evidence.hash` 才写「触发同帧已确认」；否则「未验证」 | `events.js` `coverInfoOf`/`coverTagHTML`；AFTER `当前封面 未验证` |
| 封面候选工作台（窄屏/键盘） | 窄屏候选区滚动受限 | 候选区可滚动、键盘可 Tab 到按钮；候选质量与推荐来自 Rust 协议 3 同一离散判定，未验证一律「内容未验证」 | `app.css` `.ev-cover-cell/.ev-cover-tag`；`event_cover_accept.py` 390x844/320x568 Tab 检查；AFTER `desktop_cover_wb` |
| 设置 → 录像与存储（维护卡片） | 备份/回收/计划字段不全，缺失当 0 | 「可恢复自动备份 N 套」「移除项目逻辑大小」「物理回收：未知（未做同卷独占测量）」「调度器未安装」「下次运行（估算）」；缺失显示「未知」 | `settings.js`；`hk-status-after.json`；生产 `/api/maintenance/housekeeping` |

## 三、状态与错误态

- 缺口证据未知：`unknown` 一律「原因未知 / 证据 未知 / 置信度 未知」，说明文案明确「缺少该镜头在此期间的直接证据，无法归因。」——不猜摄像头离线。
- 告警重叠（相关）：只标「摄像头离线（告警重叠）」，不写「已确认无帧」。
- 镜头级无帧证据（LAB）：`no_source_frames` 才标「已确认」。
- 事件 raw 未知：「原始录像状态未知（未验证）」。
- 封面未验证：「未验证 / 内容未验证」，不显示「确认移动」。
- 无数据态：摄像头页无中断行时不渲染（`camGap=0` 时不出现空行）；回放页无缺口时图例不出现。
- 页面 console 错误：AFTER 采集流程 0 个 page error（脚本记录）。

## 四、无障碍与交互（做了 / 没做）

- 已做：缺口键盘列表 `#wsGapList`（Enter 打开详情）；缺口详情用真实 `<button>`；深/浅双主题；窄屏 390/320 无横向溢出（`overflow_px=0`，实测 `scrollWidth - clientWidth`）；窄屏触摸目标 ≥32px（`.cam-gap-row` 等）；渲染按 HTML 变化才重绘（`renderGapRows` 不抢焦点）；封面工作台 390x844/320x568 Tab 可达（LAB 脚本 `event_cover_accept.py`）。
- NOT_RUN：屏幕阅读器；触屏手势；生产环境未做「设为封面→撤销」交互（只在 LAB/CI 做）；键盘焦点陷阱未逐项验证。

## 五、脱敏范围

- 截图：对页面内所有 `video/img/canvas` 与背景媒体覆盖不透明遮罩（真实摄像头画面不出现），文本层替换摄像头/镜头别名、IP、MAC、16 位十六进制 ID、`/volN/...` 与 `/home/...` 路径、长数字。
- 压缩包内 JSON：`scrub_text` 处理 IP、镜头 ID、路径、URL、`t=` 令牌；打包前 `LEAK` 正则扫描失败即中止。
- 未脱敏项：页面布局、按钮文案、数值（容量/计数/时间）保留，用于对照业务状态。

## 六、结论

- 本轮 4 个用户可见增量（回放缺口带+详情+跳转、摄像头页最近中断、事件 raw/前录后录分段与跳转、封面当前证据标签）都在真实生产 UI 的 AFTER 截图与 `flow-after.json` 中有对照证据，BEFORE 为 v0.36.87 同流程采集。
- 所有截图 `overflow_px=0`；AFTER 29 张、BEFORE 28 张，版本号与 commit 写进索引。
- 生产自然样本的「触发同帧已确认」在当前观察窗口为 0（`thumb_evidence` 仅 1/60 事件有值），该标签只在 LAB/CI 有实证——如实标 NOT_PROD_VERIFIED。
