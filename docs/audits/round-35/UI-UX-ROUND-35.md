# UI/UX 审计 · Round 35

> 版本：`v0.36.44`（`d183cb3`）　基线：`v0.36.43`（`ccf3676`）
> 范围：设置 → 录像与存储（AI 目标规则）、相机页（每路镜头状态与最近确认）、概览/运维统一状态词、事件页（原始录像与切片状态）；桌面 1440×900 / 平板 1024×768 / 手机 390×844 / 320px
> 证据：`KANJIA-UI-ROUND-35-v0.36.44.zip`（生产 BEFORE 51 张 + AFTER 51 张 + 生产专项 `prod-ai-targets-cameras.png` 1 张 + LAB 12 张 = 115 PNG；`screenshot-index.json` 115 条；`SHA256SUMS` 覆盖全部成员）

## 一、设计取舍（八问）

| 问题 | 结论 |
|---|---|
| 能否复用现有入口 | 能。规则区复用设置页「录像与存储」卡片内已有子框，只是改为 `<details>` 可展开；相机页复用每路镜头已有下拉与状态行；事件页复用已有卡片副标题；不新增导航、不新增页面 |
| 能否并入现有组件 | 能。`<details id="sAITargetBox">` 直接放在模式下拉下方；相机页状态徽标与「最近确认」并入现有 `[data-lens-state]` 状态框；事件卡片在 `ev-sub` 行内替换旧「有切片/仅快照」文案 |
| 是否与别处重复展示 | 设置页只显示全局规则与受影响路数；相机页显示每路生效模式、原因、最近确认与预缓冲可用秒数；概览/运维复用同一套状态词，不重复展示秒数 |
| 是否普通用户高频需求 | 录像模式与镜头状态是高频；规则区在全局连续且无镜头使用 AI 目标时折叠，不干扰普通用户；有镜头使用时默认展开 |
| 是否该进高级设置 | 类别/前后秒数/回退开关保留在规则区内，不额外加深层级；技术原因（`ai_reason`）只放在状态徽标 title 里 |
| 是否增加操作步骤 | 不增加。原保存按钮统一提交，`restart_needed` 沿用既有提示；全局默认改动会说明影响范围 |
| 是否破坏原有视觉层级 | 未改导航/卡片层级；规则区折叠不改变布局；概览/相机/运维统一词后不再出现「等待关键帧 vs 预缓冲」矛盾 |
| 是否适配移动端 | 是。390/320 实测 `scrollWidth - clientWidth = 0`，无页面错误；下拉/状态行换行显示；触控目标沿用既有控件尺寸 |

## 二、界面核对（BEFORE → AFTER）

### 2.1 设置 → 录像与存储（`#/settings?sec=rec`）
- **BEFORE（v0.36.43）**：全局默认连续录像时，AI 目标子框被隐藏（见 R34 设计），逐镜头使用 AI 目标的用户无法在设置页看到/修改共用规则；必须临时把全局模式改成 `ai_targets`，可能影响所有「跟随全局」的镜头。
- **AFTER（v0.36.44）**：`<details id="sAITargetBox">` 始终存在；全局为 `ai_targets` 或受影响路数 > 0 时自动展开；标题「AI 目标录像规则（所有使用 AI 目标录像的镜头共用；当前 N 路，可在「相机」页按镜头覆盖）」；说明全局默认影响所有跟随全局的已有镜头、不会自动开启、改动需重启；状态行显示受影响路数与回退路数；保存载荷不变。
- 默认值：人/车辆/动物全选、前 5 秒（0–30）、后 10 秒（5–60）、回退开启；磁盘卡片「过去 24 小时实际录像」有样本显示真实字节与段数，无样本显示「数据不足」。
- 截图：`production/settings-rec-desktop.png`、`settings-rec-m390.png`、`settings-rec-m320.png`（BEFORE/AFTER 对照）。

### 2.2 相机页（`#/cameras`）
- **BEFORE**：状态仅「预缓冲 / 目标触发录制 / 收尾中 / 故障回退 / AI 不可用 / 未录像」等粗粒度；5 秒轮询不刷新 `record_modes/recorders/AI`，触发时间与回退徽标会过期；折叠摘要与展开状态不一致。
- **AFTER**：状态细化并给出原因：
  - 未录像 / 未启动 / 按计划暂停；
  - 故障回退·移动录像中 / 故障回退·等待动静（title 带 AI 原因）；
  - 检测不可用（`no_frames/detect_off/ai_disabled`，提示可切连续录像）或 AI 不可用；
  - 目标触发录制（title 实际前摇秒数）、收尾中（title「最后一次确认目标后继续保留 约 N 秒」）、等待起始帧、预缓冲（「预缓冲可用 X 秒」或「缓冲尚未建立」）；
  - 有动静时录像中 / 等待动静；连续录像中 / 准备中。
  - 配置为 AI 目标时状态行显示「最近确认：人/车辆/宠物 · 时间」或「尚无目标确认」；5 秒轮询只更新 `[data-lens-state]` 状态框，不重建 DOM、不丢输入与焦点、用 `pollGen` 丢弃过期响应。
- 截图：`production/cameras-desktop.png`、`cameras-m390.png`；LAB `laboratory/cameras-states-desktop.png`（9 种状态）、`laboratory/cameras-m390.png`。
- 生产专项：`production/prod-ai-targets-cameras.png`（临时切一路到 AI 目标：显示「AI 目标」「预缓冲」「预缓冲可用 3.2 秒」「尚无目标确认」，媒体已脱敏）。

### 2.3 概览与运维（`#/overview`、`#/ops?tab=media`）
- 统一使用 `lensstate.js` 同一套状态词：AI 目标镜头空闲显示「预缓冲」（而非「等待关键帧」/「等待事件」），目标录制中显示「目标录制中」，移动模式空闲显示「等待动静」；健康等待不再被当成录像中断。概览提示合并（KJ-UI-R33-006）未做，仍 OPEN。
- 截图：`production/overview-desktop.png`、`ops-media-desktop.png`、`overview-m390.png`、`overview-m320.png`。

### 2.4 事件页（`#/events`）与事件→回放流程
- **BEFORE**：卡片与详情只用「有切片可回放 / 仅快照，无切片」表达可回放性。
- **AFTER**：卡片副标题为「原始录像状态 · 事件切片状态」：
  - 原始录像：可用 / 部分覆盖 / 写入中 / 当前无对应录像 / 原始录像状态未知；
  - 事件切片：事件切片可回放 / 事件切片文件缺失 / 无事件切片；
  - 详情弹窗视频区只在 `clip_state=ready` 时可播放/下载，并列出「原始录像」「事件切片」两行与诚实提示；保存事件来源只在可回放时使用切片。
- 事件 → 详情 → 跳转回放 → 返回事件流程未改（R32/R33 修复保留）：三视口 BEFORE/AFTER 流程全部 `ok=True`、筛选与滚动位置恢复、无 404（BEFORE m320 一次瞬时 404，重跑通过，KJ-R35-008 NOT_REPRODUCED）。
- 截图：`production/events-desktop.png`、`events-m390.png`、`events-m320.png`、`interaction-states/event-detail-desktop.png`、`playback-from-event-desktop.png`、`events-returned-desktop.png`。

## 三、移动端与可访问性
- 390×844 / 320×640：所有主页面 `overflow=0`、`scrollWidth - clientWidth = 0`，无页面错误；相机页状态行与下拉不溢出；设置页规则区可展开可折叠。
- 键盘/焦点/触控目标/200% 缩放：新控件复用既有 `<details>`、checkbox、number input、select，未引入新交互模式；未做 axe 自动扫描（NOT_RUN），沿用既有表单焦点样式。
- 文本节点、输入框、链接、图片已由截图脚本脱敏；真实镜头 ID/IP 不出现在报告与 ZIP 中。

## 四、本轮 UI 问题与状态

| ID | 问题 | 状态 |
|---|---|---|
| KJ-R35-006（UI 部分） | 全局连续录像时设置页看不到 AI 规则；相机页状态不刷新 | FIXED / LAB_VERIFIED / RELEASED / DEPLOYED |
| KJ-R35-005（UI 部分） | 折叠摘要「等待关键帧」与展开「预缓冲」不一致；概览把健康等待误标 | FIXED / LAB_VERIFIED / RELEASED / DEPLOYED |
| KJ-R35-007（UI 部分） | 事件卡片把「无切片」等同于「无录像」 | FIXED / LAB_VERIFIED / RELEASED / DEPLOYED |
| KJ-UI-R33-006 | 概览重复提示合并 | OPEN（本轮未做） |
| KJ-UI-R35-001 | 生产 BEFORE 截图 m320 事件详情一次瞬时 404 | NOT_REPRODUCED / OBSERVING（KJ-R35-008） |

## 五、截图清单与校验
- 生产 BEFORE（v0.36.43，`ccf3676`，2026-12-17T02:55:55Z 采集）：51 张 + 3 视口流程；
- 生产 AFTER（v0.36.44，`d183cb3`，2026-12-17T03:16:30Z 采集）：51 张 + 3 视口流程；
- 生产专项 1 张（`prod-ai-targets-cameras.png`）；LAB 12 张（真实模型/异常状态/窄屏，均标注 LAB）；
- 索引 `screenshot-index.json` 115 条与 PNG 一一对应；`SHA256SUMS` 覆盖除自身外全部成员（README/index/PNG），构建时已校验 CRC 与 PNG 可读。
