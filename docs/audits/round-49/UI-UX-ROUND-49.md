# Round 49 UI/UX 审计：视频画面停滞与恢复状态（v0.36.62 / v0.36.63）

范围：概览页 `#/overview`（状态带 + 镜头行 + 告警合并）、实时页 `#/live`（瓦片覆盖层与徽标）、相机页 `#/cameras`（设备徽标 + 镜头状态 chip）、运维页 `#/ops?tab=media`（媒体行）；其他页面未改，仅回归确认。设计规范：`docs/ui-ux-guidelines.md`（信息三层、状态词表、视觉一致性、无障碍、截图基线）。核心要求：区分「音频仍在到达」与「视频有帧」，区分单路停滞与整台相机停滞，区分 AI 目标策略等待（等待目标（策略））与视频链路停滞，历史回放无录像 ≠ 直播链路故障。

## 一、改造前（v0.36.61，BEFORE 32 张截图）

- **概览 band（5 键）**：`有画面 / 画面停滞 / 离线 / 状态未知 / 录像策略等待目标`。`画面停滞` 只在相机级 `cam.stalled` 为真时出现，而相机级 `stalled` 被音频帧刷新（KJ-R47-001），视频已停但音频在到达时仍显示「有画面」。没有「正在恢复画面 / 画面恢复失败」两个状态，用户无法区分“卡住不动”与“正在自动恢复”。
- **概览镜头行**：`有画面` 的明细只写「在线 · 最近有画面」，不显示最后视频帧时间；`等待目标（策略）` 显示最后画面与预缓冲。
- **实时页**：`lensMedia()` 使用 `live.stalled`（相机级、含音频）与 `lens_last_frame_ms`；`paintIdleTile()` 只有「离线 / 媒体不可用 / 等待资源」三种覆盖层，没有恢复中/恢复失败/视频停滞的明细行；`paintBadge()` 的「重连中 / 缓冲中 / 恢复中」只在本地播放器状态出现，不反映服务端看门狗。
- **相机页**：`camRow` 徽标用 `mediaState(firstLens.id, st, {now})`，但 5 秒轮询里旧逻辑用 `st.running` 把徽标覆盖成「在线」；`lensHealth()` 不识别 `video_stalled`，镜头 chip 无「视频画面停滞」。
- **运维页媒体表**：行徽标只用 `lensState`（预缓冲/目标录制中/…），不显示恢复状态，也不显示「音频仍在到达」。
- **问题编号**：KJ-R47-001（音频帧刷新相机级 stalled，视频停滞不重连）。

## 二、改造后（v0.36.62 主体，v0.36.63 静止目标 presence 修复不涉前端）

### 1. 概览页状态带（7 键）

| 键 | 文案 | 含义 | 语气 |
|---|---|---|---|
| `picture` | 有画面 | 最近有视频帧（明细含最后视频帧时间与录像状态） | ok |
| `stalled` | 视频画面停滞 | 相机级/镜头级视频超过 15s 未更新（音频可在到达，不算在线） | err |
| `recovering` | 正在恢复画面 | 看门狗已触发重连，等待首个视频帧 | warn |
| `recovery_failed` | 画面恢复失败 | 逐路尝试达上限/上游终止，等待冷却重连，显示原因、次数、最后视频帧 | err |
| `offline` | 离线 | 相机离线 | err |
| `unknown` | 状态未知 | 无健康报告/无帧/未取流 | 中性 |
| `idle` | 录像策略等待目标 | AI 目标模式健康等待目标（不是故障） | 中性 |

- `#ovBand` 按钮顺序按 `OVERVIEW_KEYS`：picture、stalled、recovering、recovery_failed、offline、unknown、idle；点击仍是筛选镜头行（`#ovLens`），不新增一级导航。
- 文案同时给出证据与恢复动作，例如：`恢复失败：video_stalled · 已尝试 3 次 · 最后视频帧 HH:MM:SS · 音频仍在到达 · 正在等待下一次重连`；`第 2 次恢复 · 开始 HH:MM:SS · 最后视频帧 HH:MM:SS · 音频仍在到达 · 同设备其他镜头也受影响（1 路）`；`已经 12 秒没有新视频帧（最后视频帧 HH:MM:SS） · 音频仍在到达 · 正在等待自动恢复`。
- `overviewState()` 分支顺序：`offline` → 恢复态（相机级或受影响镜头）→ `stalled/video_stalled` → `running=false` → 无帧 → 年龄>15s → 录像关闭 → AI 等待目标 → 有画面。
- `overviewIssues()` 把 `STALLED/RECOVERING/RECOVERY_FAILED` 合并到同一镜头条目（key `lens|<id>`），原因分别为「视频画面停滞 / 正在恢复画面 / 画面恢复失败」；`recovering` 为 warn，合并到 `record_gap`/`target_fail` 告警时升为 err 并追加原因「停录告警 / 目标未录成」。离线仍按设备去重（`offline|camID`），存储告警单列。

### 2. 实时页（瓦片覆盖层与徽标）

- `mediaState()` 改为视频语义：`recovery_failed` → 覆盖层主文案「画面恢复失败」（warn→err 语气，明细含原因/次数/最后视频帧/音频/等待重连）；`recovering` → 「正在恢复画面」（warn，明细含第 N 次/开始时间/最后视频帧/音频/是否影响其他镜头）；视频停滞 → 「视频画面停滞」（err，明细含已 X 没有新视频帧/最后视频帧/音频仍在到达/正在等待自动恢复）；`离线`、`未在取流`、`状态未知` 保持。
- `paintIdleTile()`：恢复中/恢复失败/视频停滞用 `.idle-main` + `.idle-detail` 两行显示（warn/err 徽标），不再只有「媒体不可用」；UNAVAILABLE 的镜头不占用观看预算（不浪费并发），恢复后由 2 秒 `statsTimer`/5 秒主轮询自动重新 `attachStream`，无需刷新。
- 瓦片直播徽标：`直播` 仅在 `readyState>=3` 且有帧推进时显示；`重连中 / 缓冲中 / 已收到数据，等待解码` 保持原语义。
- 概览、实时、相机、运维使用同一份 `/api/cameras/health`（或 `/api/system/info` 的同一 hub 快照）语义，避免同一时刻各页面说法不一致。

### 3. 相机页

- `lensHealth()`：`h.video_stalled` → 「视频画面停滞」（err，明细「这一路已经 X 没有新视频帧」），优先于其他镜头状态。
- `camRow` 设备徽标：`data-cam-state`，class 按 `ms.tone` 取 `ok/warn/err`，title 为 `ms.detail`；5 秒轮询用 `mediaState(firstLens.id, st, {now})` 重算徽标文本与标题（不再用 `st.running` 覆盖为「在线」），并用 `pollGen` 代际防止过期响应覆盖新状态。
- 镜头 chip 仍由 `lensState()` 渲染（预缓冲 / 目标触发录制 / 收尾中 / 未开录像等）；恢复中时 chip 仍为录像状态，媒体故障在设备徽标与概览/实时呈现。

### 4. 运维页（媒体表）

- 行徽标：`recovery_failed` → 「画面恢复失败」，`recovering` → 「正在恢复画面（第 N 次）」，`stalled/video_stalled` → 「视频画面停滞」（warn），并追加「音频仍在到达」提示；`online` 仍为「在线」。
- 运维页仍保留全部技术细节（帧数、关键帧年龄、丢帧、观看者、重连计数），符合信息三层：主状态在一级页面，诊断细节在运维页。

### 5. 主题、无障碍与截图基线

- 深/浅主题沿用既有 token（`--ok/--warn/--danger`、`--surface-*`、`--dim`）；新增 `.ov-band-item.warn b`、`.tile .idle .idle-main/.idle-detail` 使用 token，无硬编码颜色；状态同时用颜色与文字。
- 状态带按钮保留原生 `<button>` 可聚焦；覆盖层文本 `overflow-wrap:anywhere`、`max-width:34ch`，320px 下不撑宽页面；没有全局 `overflow:hidden` 裁剪。
- 截图矩阵：1440×900、1024×768、390×844、320×720 × 深/浅 × 概览/实时/相机/运维媒体；BEFORE 32 张（v0.36.61，02:52:57Z）与 AFTER 32 张（v0.36.63，04:27:24Z–04:28:07Z）全部 `overflow_px=0`。
- LAB 补充 2 张（mock 数据 + 真实 Chrome，仅异常态补充，不与生产混放）：`lab-overview-recovering-1440-dark.png`（概览「正在恢复画面」）、`lab-live-stalled-1440-dark.png`（实时页停滞/恢复覆盖层）。
- UI 夹具 `runs/r49/ui_harness.py`：62/62 通过、errors `[]`；覆盖状态带 7 键与筛选、恢复中/恢复失败/视频停滞/单路恢复不影响同设备另一路/自动恢复回「有画面」、实时瓦片覆盖层与预算、相机徽标与 chip、运维媒体行、暗亮 × 1440/1024/390/320 溢出 0。

## 三、截图索引

- BEFORE（v0.36.61，`692e89c`，2026-12-20T02:52:57Z，32 张）：`overview/live/cameras/ops-*` × desktop/tablet/m390/m320 × 暗/亮。
- AFTER（v0.36.63，`8f46dd7`，2026-12-20T04:27:24Z–04:28:07Z，32 张）：同一矩阵；概览 band 显示 7 键（有画面 3 / 等待目标（策略） 3），镜头行明细带「最后视频帧」，相机徽标「在线 · 最近有画面」，运维行「在线 音频仍在到达 N 帧 · 刚刚」。
- LAB 2 张：`lab-overview-recovering-1440-dark.png`、`lab-live-stalled-1440-dark.png`（mock 后端 + 真实 Chrome，仅异常态补充）。
- 全部截图与索引、README、SHA256SUMS 在 `KANJIA-UI-ROUND-49-v0.36.63.zip`。

## 四、遗留与限制

- 生产窗口内没有自然视频停滞 → 恢复中/恢复失败/视频停滞三个状态在生产只通过健康字段与正常态页面验证（PROD_VERIFIED 为字段/正常态语义），异常态的视觉与自动恢复为 **LAB_VERIFIED**；生产自动恢复 NOT_RUN（未做故障注入）。
- 生产 AFTER 截图基于 v0.36.63（前端与 v0.36.62 相同，v0.36.63 只改 `presenceDue` 运行时逻辑）。
- Safari / Firefox 未验证（验收使用真实 Chrome）。
- 实时页轮播（隐藏瓦片）的恢复状态只在瓦片可见时呈现；未对轮播切换时的状态刷新做额外测量。
- KJ-R49-002（静止新目标 presence 复核）为运行时修复，不涉及 UI 变更；修复后的守卫 post 0 failures。
