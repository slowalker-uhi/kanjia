# Round 48 UI/UX 审计：回放工作台（v0.36.60 / v0.36.61）

范围：`#/playback`（单镜头回放）与 `#/sync`（多镜头回放）统一为「回放工作台」；其他页面未改，仅回归确认。设计规范：`docs/ui-ux-guidelines.md`（信息三层、状态词表、视觉一致性、无障碍、截图基线）。

## 一、改造前（v0.36.59，BEFORE 16 张截图）

- **单路舞台**：`.pb-stage` 固定 `aspect-ratio: 16/9`、`max-height: calc(100dvh - 340px)`，页面无密度概念；1440×900 下状态栏 + 工具栏 + 时间轴 + 片段列表把时间轴挤到首屏之外；390/320 下舞台 `max-height:none`，时间轴在折叠区，控件排布拥挤。
- **无效黑块**：`DualVideo` 两个 `<video>`（pbA/pbB）在构造后默认都可见（未调用 `syncStyles()`），首帧到达前舞台显示黑色视频元素；`play()` 在首帧到达前就切换 active；舞台底色 `--black`，用户无法区分加载中、无录像、读取失败。
- **多路同步**：`#/sync` `.sw-all.sw-n6` 为固定 3 列 16:9 网格，随页面流排布；1440×900 下 6 路高度超出首屏，需滚动才能看到全部分屏；每个分屏是普通 `figure` 卡片，镜头名/静音/放大在 caption 中。
- **切布局/聚焦**：`renderPanes()` 每次 `all.innerHTML = list.map(paneHTML)` 重建全部分屏 DOM 并重新设置 `src`，切布局（6→4）、点分屏放大都会重新请求同一段媒体。
- **日期条**：`.daystrip` 为 7 列 `display:grid`，≤560px 只加 `overflow-x:auto`，子项无法按 flex 收缩，320/390 下日期条被裁；`#pbDate` 与前一天/后一天同排挤压。
- **工具栏**：`#pbExport` 与播放、速度、截图等按钮同排平铺，窄屏换行后仍占用首屏高度。

## 二、改造后（v0.36.60，v0.36.61 移动端修正）

### 1. 密度模式（`workbench.js` + `#pbDensity` / `#syDensity`）

| 密度 | 文案 | 行为 | 默认 |
|---|---|---|---|
| `focus` | 聚焦 | 单路：侧栏在 ≥901px 隐藏、舞台放大；多路：主分屏放大，其余镜头进入横向切换条 | ≤900px 默认 |
| `screen` | 同屏 | 多路 1/2/4/6 网格按视口高度约束，首屏可见 | >900px 默认 |
| `timeline` | 专注时间轴 | 舞台缩小，片段列表/时间轴进入首屏 | 手动 |

- 密度选择保存在 `localStorage`（`kanjia_pb_density`），深链中的镜头与日期不被本地偏好覆盖。
- v0.36.61：聚焦密度隐藏侧栏的规则只作用于 `@media (min-width: 901px)`；≤900px 聚焦仍保留镜头列表与日期条，390/320 可直接切换日期与镜头。

### 2. 舞台与首帧状态

- 首帧前：视频元素不可见（`visibility:hidden`），舞台使用 `--surface-2` 底色，中央显示明确提示（「选择时间轴上的位置开始播放」/「正在加载…」/空档/无录像/读取失败）；**不显示无效黑块**。
- 首帧后：`dataset.frame="1"`，视频元素可见；舞台底色切到 `--media-matte`（深色 `#0b0e13` / 浅色 `#1c2027`）；状态栏显示「已收到视频帧」；`--stage-ar` 取源视频真实 `videoWidth/videoHeight`（生产实测 `1280/720`），16:9、4:3 与异常比例都按原比例居中；「原比例 / 填满裁切」保持原行为（并修复了被字面 `\n` 合并的 `fit-cover` 规则）。
- 真实黑帧仍按视频帧处理：舞台显示「已收到视频帧」，不会误报读取失败。

### 3. 多镜头同屏网格

- `screen` 密度：`.sw-all` 高度 `clamp(280px, calc(100dvh - 332px), 820px)`，`grid-auto-rows: minmax(0,1fr)`；6 路 3×2、4 路 2×2、2 路 2×1。生产 1440×900 实测网格 `top=296 / bottom=898 / vh=900`，分屏 449×279，全部 6 路在首屏内完整可见。
- 每个分屏：镜头名（figcaption）、当前时钟（`.sw-clock`，随主时钟更新）、状态徽标（`.sw-state`：已加载/播放中/已暂停/加载中…/空档/当天无录像/读取失败）、主要动作（静音、放大；空档/错误时提供「重试此镜头」「跳到下一段」「查看诊断」）。
- 空档/无录像/读取失败用文字覆盖层（`.sw-off`）表达，**不用黑屏代替**；生产 16:54:16 实测 2 路 `ready` + 4 路 `no_recording` 覆盖层显示「该镜头当天没有录像」；07:34:12 实测 2 路 `gap`（「该时刻没有此镜头录像（空档约 1:48:44 / 2:01）」）+ 4 路 `no_recording`。
- 点击分屏（非按钮区域）进入聚焦，其它镜头进入底部切换条（`#syStrip`，5 个按钮），不重新请求媒体。
- 布局切换 1/2/4/6 与聚焦切换复用已有 `figure` 与 `<video>` DOM（`renderPanes` 只建一次，在 `#syAll/#syFocus/#syStrip` 之间移动），生产实测布局 6→4、点分屏聚焦、同一时间重点击均为 0 次新媒体请求。

### 4. 日期条与工具栏

- 日期条独立一行 `.pb-days-row`：`.daystrip` 改为 flex + `overflow-x:auto`，日期按钮 `flex:1 1 0; min-width:42px`，日期输入 `flex:0 1 136px`；前一天/后一天/回到今天在 320px 下不撑宽页面。
- 单路工具栏 `#pbExport` 移入 `#pbMorePanel`（与帧步进、上/下段、画质、循环、截图、保存同组）；多路工具栏新增「更多」按钮 `#syMoreBtn`（含下一事件、时间输入），窄屏可展开。
- 移动端保留播放/暂停、速度、±10 秒、时间输入与布局切换；多路在窄屏默认聚焦密度（主画面 + 切换条）。

### 5. 主题与无障碍

- 深/浅主题沿用既有 token（`--media-matte`、`--surface-2`、`--ok/--warn/--danger/--info`）；状态同时用颜色与文字。
- 分段控件使用 `role="group"` + `aria-pressed`（密度/布局/主题），按钮保留原生 `button` 可聚焦；截图与流程使用真实 Chrome 键盘/点击事件。
- 截图矩阵：1440×900、1024×768、390×844、320×720 × 深/浅；AFTER 30 张 `overflow_px` 全 0；BEFORE 16 张同矩阵对照。

## 三、截图索引

- BEFORE（v0.36.59，`8101aaa`，2026-12-19T15:02:38Z，16 张）：`playback-{desktop,tablet,m390,m320}`、`sync-{desktop,tablet,m390,m320}` 及各自 `-light-` 版本。
- AFTER（v0.36.61，`692e89c`，2026-12-19T16:20:03Z，30 张）：`playback-noframe-*`、`playback-playing-*`、`playback-density-timeline-desktop`、`sync-6-*`、`sync-focus-desktop`、`sync-gap-*`（* = desktop/m390/m320）以及静态矩阵 `playback-*` / `sync-*`（desktop/tablet/m390/m320 × 深/浅）。
- LAB 2 张：`lab-playback-390-light.png`、`lab-sync-1440-dark.png`（mock 后端 + 真实 Chrome + 真实 WebM 媒体，仅作异常/夹具补充，不与生产截图混放）。
- 全部截图与索引、README、SHA256SUMS 在 `KANJIA-UI-ROUND-48-v0.36.61.zip`。

## 四、遗留与限制

- 生产 6 路同时可播未出现（当天仅 2 路有录像，其余 4 路按真实状态显示 `no_recording`）→ 6 路全可播场景 NOT_RUN。
- 点击到首帧的精确毫秒耗时未做分布统计（流程记录 `readyState=4`、媒体请求 1 次）→ NOT_RUN。
- Safari / Firefox 未验证（验收使用真实 Chrome）。
- 生产 6 路分屏的镜头时钟来自主时钟（16:54:16），各分屏媒体实际播放进度以视频自身为准；未对 6 路同时播放的逐帧同步精度做额外测量。
- KJ-R47-001（hub 相机级 stalled 被音频刷新）仍 OBSERVING，不影响本轮回放工作台。
