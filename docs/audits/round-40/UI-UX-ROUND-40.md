# Round 40 UI/UX 审计（UI-UX-ROUND-40）

- 主题：回放空日/空窗导航、已保存片段浏览与自动跳段、事件「本次录像范围」、存储解释面板、相机状态与画质口径
- 版本：BEFORE v0.36.49（3c19d60）；v0.36.50（90c21ff）；v0.36.51（38c5c5f，含回放画质口径修正）
- 截图：真实生产 BEFORE 67 张 + AFTER 67 张（`KANJIA-UI-ROUND-40-v0.36.51.zip` → `production/before/`、`production/after/`），LAB 5+2 张（`laboratory/`）；全部 `overflow_px=0`（含 320px）。
- 规范依据：`docs/ui-ux-guidelines.md`（信息三层、状态词表、视觉一致性、无障碍检查表、截图基线）

## 一、复用与入口（八问）

| 新增/改动 | 复用了什么 | 是否新增一级导航 | 说明 |
|---|---|---|---|
| 回放空日状态与「最近已保存 / 前后有录像的日期」 | 现有回放页 `#pbEmpty`、`#pbSummary`、`loadDay`、`renderDays` | 否 | 空态文案替换原「这一天没有录像」，按钮复用现有 `.btn` 与 `startAt` 流程；仅在空日/空窗显示 |
| 回放「自动跳过无录像」开关 | 现有播放控制条 `.pctl` 与 `localStorage` 偏好模式（如 `kanjia_play_height`） | 否 | 默认关闭，不改变原有播放行为；开启后跳段提示「已跳过未保存的 X」 |
| 回放列表「事件」列 | 现有列表表格与 `/api/events` 已返回的数据 | 否 | 无新请求；列表列宽在 390/320 下自适应（表格在 `.table-wrap` 内滚动） |
| 时间轴三态提示 | 现有 `timeline.js` 的 `setData`/`showTip` | 否 | 仅新增 `queryFailed` 与事件标记层；不改变时间轴交互 |
| 事件详情「本次录像范围」 | 现有事件详情弹窗与 `coverageBlock` 区块 | 否 | 区块替换原「原始录像」说明，字段在 `.kv` 内折行；移动端单列 |
| 存储设置页镜头卡三层信息与分组 | 现有 `storageLensCard`、`#sRecMode` 区域、现有 `.card`/`.stat` 组件 | 否 | 信息分三层：原生源（一级）→ 最近实际录像（二级）→ 24h 分布/估算（三级）；「查看已保存录像」深链 `#/playback?lens=…&day=…&t=…` |
| 相机页状态与画质行 | 现有 `lensstate.js` 状态机与 `qualityLineHTML` | 否 | 复用同一 `lensState` 与 `recordQualityLabel`；`source_stale` 为新增状态词，中文「录像：原生源已停止」 |
| 回放画质菜单文案 + `#pbSegInfo` | 现有 `#pbQual` 与时间轴标题栏 | 否 | 不改选项值（480/720/1080/0），只改标签与说明；`#pbSegInfo` 为一行说明，不新增按钮 |

结论：未新增一级导航、未新增页面、未新增弹窗；所有入口都在既有「回放 / 事件 / 设置→录像与存储 / 相机」内。

## 二、BEFORE → AFTER 对照

| 页面/状态 | BEFORE（v0.36.49） | AFTER（v0.36.51） | 对应问题 |
|---|---|---|---|
| 回放·空日 | 仅「这一天没有录像」，无任何下一步 | 显示镜头状态（正在写入 / AI 目标待命·预录可用 N 秒 / 按计划暂停 / 故障回退 / 检测不可用）与「最近已保存」「前一个有录像的日期」「后一个有录像的日期」按钮 | KJ-R40-008 |
| 回放·时间轴空白 | 空白无法区分「未保存」「只有事件」「查询失败」 | 空白灰轨；有事件无录像画琥珀色细条；索引查询失败整条灰轨 + 提示「索引查询失败：录像状态未知」 | KJ-R40-009 |
| 回放·片段列表 | 仅时间/时长/操作列 | 新增「事件」列（人/车/宠数量），保留下载/删除操作；窄屏在 `.table-wrap` 内横向滚动 | — |
| 回放·跨段播放 | 相邻目标段重叠前录会重复播放 | 下一段从上一段结束位置起播；完全被覆盖的下一段直接跳过；自动跳过默认关，开启后提示「已跳过未保存的 X」 | KJ-R40-010 |
| 回放·画质菜单 | 「480p / 720p 默认 / 1080p / 原画」，无存储画质信息 | 「480p 兼容转码 / 720p 兼容转码（默认）/ 1080p 兼容转码 / 原画（原始文件不转码）」；时间轴标题旁 `#pbSegInfo`：「分段 HEVC 2560×1440 · 1280×720? · 789 kbps · 播放 720p 兼容转码（H.264）」 | KJ-R40-011 |
| 事件详情 | 原始录像状态 + 切片状态；未知覆盖显示 0/x；前录按钮无服务端依据 | 「本次录像范围」：要求窗口、实际覆盖（未知显示「—」）、可用区间、缺失区间（超过 8 处注明截断）、分段数；「从已保存的前录开始」仅在服务端确认存在早于事件开始的可读区间时出现；历史事件显示「历史策略窗口未知」 | KJ-R40-001/002/003/013 |
| 设置→录像与存储 | 空闲镜头显示「正在写入：0 B · 0 帧」；无健康/分组；单位 GB 标注 1024 换算 | 24h 卡片「已开启录像 3 路 / 共 6 路」+「假设连续录制约 20.97 GB/天（按当前原生码率估算，非实测）」；卡片分组「已开启录像 / 未开启录像」；每镜头三层：当前原生源（2560×1440 HEVC · 15 fps · 837 kbps · 最高能力）/ 最近实际录像（或「尚无本次会话实际录像」）/ 最近保留录像；健康状态（待命中·预录可用 N 秒 / 写入停滞 / 故障回退 / 目标未录成 / 检测不可用 / 按计划暂停 / 未开启录像）；24h 画质分布条；「查看已保存录像」深链 | KJ-R40-006/012 |
| 相机页·镜头卡 | 粗粒度「预缓冲 / 目标录制中」；画质行只显示闭合段 | 统一状态词（预缓冲·预录可用 N 秒 / 目标录制中 / 收尾中 / 等待起始帧 / 故障回退·移动录像中 / 检测不可用 / 目标未录成 / 按计划暂停 / 未开启录像）；画质行显示当前原生源 + 最近实际录像 + 观察时间；`source_stale` 显示「录像：原生源已停止」黄色徽标；`#/cameras?lens=…` 直达展开 | KJ-R40-005 |
| 320px / 390px | 320px 全 0 溢出（R39 已修） | 320px 全 0 溢出；新增空态按钮、列表事件列、`#pbSegInfo`、存储卡片在 320/390 下不溢出（67 张 AFTER 全 0） | — |

## 三、状态词表一致性

- 统一来源：`internal/web/dist/assets/js/lensstate.js`（`LENS_STATE`）与 `recordQualityLabel`；设置页 `storageHealthText` 使用相同状态映射，不再自造「正常待命」。
- 新增词：
  - `source_stale` → 画质徽标「录像：原生源已停止」（warn），提示「原生源已停止：最后观察到画面是 N 秒前；最近实际录像仍按上次闭合分段显示」。
  - 空态按钮文案：`最近已保存`、`前一个有录像的日期`、`后一个有录像的日期`（仅在 `neighbors` 返回对应字段时显示）。
  - 存储健康：`待命中 · 预录可用 N 秒`（`PASS_IDLE`）、`目标录制中`、`写入停滞`、`故障回退`、`目标未录成`、`检测不可用`、`按计划暂停`、`未开启录像`。
- 禁止出现的误导文案已核查：空闲录像镜头不再显示「正在写入」；`alerts=0` 时健康显示「待命中」而非「正常录像中」；`saved_*` 为空时显示「尚无本次会话实际录像」而不是伪造最近录像。

## 四、无障碍与交互检查（新增控件）

- 空态按钮为原生 `<button class="btn">`，可键盘聚焦，Enter/Space 触发；最小高度 28px（既有 `.btn`），符合项目规范（≥28px）。
- `#pbSkip` 复选框有可见 label「自动跳过无录像」，`aria` 由原生 label 关联；默认未勾选。
- `#pbSegInfo` 为纯文本说明（`aria-live="polite"` 通过父容器），不抢焦点。
- 事件详情 `coverageBlock` 使用 `<dl class="kv">` 语义（键/值），缺失区间用文本区间而非颜色唯一编码。
- 320px：`.chips select{min-width:0;max-width:100%}`（R39 已修）保留；新增内容在 320 下实测 `overflow_px=0`；存储分布条使用 `flex` + `min-width:0`。
- 200% 缩放与 axe 自动扫描：NOT_RUN（项目无 axe 依赖；以 320/390/1440 实测溢出 + 键盘路径覆盖）。

## 五、LAB 与生产截图索引（节选）

- `production/before/playback-*.png`（v0.36.49）↔ `production/after/playback-*.png`（v0.36.51）
- `production/after/settings-storage-desktop.png`、`settings-storage-m390.png`、`settings-storage-m320.png`
- `production/after/cameras-desktop.png`
- `production/after/events-desktop.png` + 事件详情（含「本次录像范围」）
- `production/flow-before.json` / `production/flow-after.json`（事件→回放→返回）
- `laboratory/`：`settings-storage-desktop.png`、`cameras-desktop.png`、`event-detail-desktop.png`、`playback-desktop.png`、`face-picker-320.png`、`face-picker-390.png`、`playback-quality-desktop.png`（LAB 状态补充，不与生产混放）
- `screenshot-index.json` 含每张：phase/source/version/commit/tag/captured_utc/viewport/dpr/png bytes+dims/sha256/overflow/scroll/title/route/issue_ids/redaction。

## 六、遗留

- KJ-UI-R33-006（概览提示合并）保持 OPEN（不在本轮范围）。
- 事件详情中 `raw_status` 与 `coverage.status` 两个维度已在文案中区分（「事件本体录像」与「前录/收尾要求窗口」），但事件卡片列表仍只显示 `raw_status` 徽标——列表级简化显示，详情给全量信息。
- 回放列表「事件」列只显示人/车/宠计数（来自 `/api/events` 当前页），不显示事件类型明细；详情仍以事件弹窗为准。
