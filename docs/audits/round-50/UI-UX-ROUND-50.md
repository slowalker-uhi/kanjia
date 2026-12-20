# Round 50 UI/UX 审计：回放与多镜头交互工作流（v0.36.64 / v0.36.65）

范围：回放页 `#/playback`、多路同步页 `#/sync`（委托同一工作台）、顶部控制台、镜头选择器弹窗、定位栏、每路状态与漂移、聚焦/返回同屏、底部镜头条、更多菜单、移动端 390/320；其他页面仅回归确认（events/overview/live/cameras 截图 48 张对比未出现溢出）。设计规范：`docs/ui-ux-guidelines.md`（信息三层、状态词表、视觉一致性、无障碍、截图基线）。核心要求：一个工作区完成「选日期 → 找时间 → 选镜头 → 开始播放 → 看每路状态 → 聚焦某路再返回 → 回到时间轴」，单路/多路共享同一状态对象与 URL，不新增一级导航，不破坏 Round 48 密度/日期条/DualVideo DOM 复用与 Round 49 视频停滞/恢复状态。

## 一、改造前（v0.36.63，BEFORE 48 张截图）

- **回放页 `#/playback` 与同步页 `#/sync` 是两套页面**：回放页单路为主、右侧/下方有镜头与日期、时间轴；同步页另有布局与聚焦；两者各自维护日期、时间、镜头与播放状态，切换要重新找时间。
- **没有统一控制台**：看不到「已选镜头数量」「正在查看 HH:MM:SS」「布局与聚焦」集中位置；镜头、日期、时间分散在侧栏与舞台下方。
- **没有镜头选择器**：镜头列表只能点击切换，不显示每个镜头当天的可用性（有录像/空档/当天无录像/读取失败），也没有「仅当前有录像」筛选。
- **没有定位栏**：点时间轴只触发加载，没有「正在加载 N 路 · 已就绪 N 路 · 空档/无录像 N 路 · 失败 N 路」与「播放已就绪镜头」入口。
- **没有逐路状态徽标与漂移**：多路模式下某路空档/无录像/失败与其他路的播放状态混在一起，用户不知道哪一路可用；没有真实 `currentTime` 与主时钟的漂移显示。
- **聚焦/布局切换**：v0.36.60/61 已有密度与 DOM 复用，但聚焦后其他镜头状态不可见，没有底部条；键盘快捷键没有。
- **URL**：初始加载后 URL 不反映工作台状态（KJ-R50-002）；键盘快捷键点击画面后失效（KJ-R50-001，v0.36.64 才出现）。

## 二、改造后（v0.36.64 主体，v0.36.65 修复）

### 1. 信息架构与固定控制台

- 顶部固定控制台 `#wsBar`（`pb` 视图内）：`#wsDate` 日期输入与 `#wsPrevDay/#wsNextDay/#wsToday`；`#wsNow` 当前查看时间（「正在查看 HH:MM:SS」）；`#wsLenses` + `#wsLensCount` 已选镜头数量入口；`#wsPlay` 播放/暂停；`#wsBack/#wsFwd` ±10s；`#wsLocState` 定位状态；`#wsLayout` 布局（1/2/4/6）；`#wsFocus` 聚焦/返回同屏；`#wsMoreBtn` 更多。
- 「更多」`#wsMorePanel` 收纳低频操作：下一段/上一段、画质、速度、静音、抓拍、保存、导出、全屏、时间输入、下一事件——功能不删除，只是从一级控制条移入。
- 信息三层：一级=日期/当前时间/镜头数/播放/±10s/定位/布局/聚焦/更多；二级=镜头选择器、定位栏、底部镜头条；三级=更多菜单内的画质/导出/抓拍/下一事件/全屏。

### 2. 镜头选择器（复用现有 modal 组件）

- `#wsLenses` 打开弹窗：顶部 `#wsPickFilter`（全部 / 仅当前有录像）与「全选当前列表」`#wsPickAll`，列表 `#wsPickList` 每行 checkbox（`data-lens`）+ 镜头名 + 相机名 + 可用性徽标（`有录像` / `空档` / `当天无录像` / `读取失败`，来自 `lensAvailability` 与 `AVAIL_LABEL`）；底部 `#wsPickOk` 应用。
- 不隐藏无录像镜头：无录像/空档的镜头仍列出并标注原因；筛选只改变列表，不改变已选。
- 应用选择只更新目标集合（`wsSetLenses` → `coord.setLenses/setSegments` → `renderPanes` → `jumpTo(clock,{commit:false})` → `commit`），不重新加载整天，不重建已有 `<video>`。

### 3. 定位栏与逐路状态

- 点时间轴（点击或拖动）或输入时间/改日期后出现定位栏 `#wsLocBar`（5 秒后自动收起，可点 `#wsLocStates` 再看）：主时间 `#wsLocTime`；计数 `#wsLocCounts`「正在加载 N 路 · 已就绪 N 路 · 空档/无录像 N 路 · 失败 N 路」（来自 `locateCounts`）；按钮 `#wsLocPlay`「播放已就绪镜头」（无就绪时禁用）与 `#wsLocStates`「查看所有状态」。
- 每路 `figure.sync-pane`：状态徽标 `data-role="state"`（`ready/playing/paused/gap/no_recording/error/stale` 词表）、镜头名、主时间、真实 `currentTime`（`data-role="actual"`）与漂移 `data-role="drift"`；漂移文案来自 `driftInfo`（阈值 2000ms）：`已对齐` / `正在校正` / `已落后 X.X 秒` / `待首帧` / `无可播片段`（不显示假的 0 秒）。
- 空档/无录像显示覆盖层文案（例如「该镜头当天没有录像」），移除 `src`；单路失败不影响其他路。
- 点击画面只选中该路（`selectPane`），不强制切聚焦；点「聚焦」或 `.sw-zoom` 才进入单路聚焦；底部 `#wsStrip` 镜头条保留其他镜头按钮与状态（`sw-strip-state`），「返回同屏」`#wsFocus` 回网格。

### 4. 媒体复用与请求

- 同一段、已转码播放中（`DRIFT_MS 2000` 内）不重新请求；`renderPanes` 移动既有节点而非重建；重复点击同一时间只 seek；聚焦/返回同屏、布局切换媒体请求不增加（生产实测 25→25）；`srcKey` 变化才 `openMedia`，转码有 `TRANSCODE_WAIT_MS 40000` 守卫。
- 保持 Round 48 的 `DualVideo` 首帧后才显示、原比例/填满、日期条、移动端侧栏；保持 Round 49 的 `recovering/recovery_failed/video_stalled` 状态词。

### 5. 键盘与 URL（v0.36.65）

- `document` 级 `keydown`：Space 播放/暂停（始终 `preventDefault()`）、←/→ ±10s、数字 1–9 选镜、↑/↓ 循环主镜头、`f` 全屏；忽略输入控件（input/select/textarea/contenteditable）、打开的弹窗与 Ctrl/Meta/Alt 组合。
- 初始 `loadDay()` 末尾 `syncURLSoon()`：URL 带 `day/lens/lenses/t/mode/layout`；刷新/收藏/深链恢复当前视图；400ms 防抖。

### 6. 主题、无障碍与截图基线

- 深/浅主题沿用 token（`--surface-*`、`--dim`、`--ok/--warn/--danger`、`--tl-*`），无硬编码颜色；状态同时用文字与颜色。
- 控件为原生 `button/select/input/checkbox`，可聚焦；`aria-label`/`title` 保留；弹窗沿用 `ui.js` 的 `modal()` 焦点与关闭；底部条与定位栏窄屏可换行/滚动。
- 截图矩阵：1440×900、1024×768、390×844、320×720 × 深/浅 × events / playback / sync / overview / live / cameras；BEFORE 48 张（v0.36.63，08:09:29Z）与 AFTER 48 张（v0.36.65，09:24:11Z）`overflow_px` 全 0；索引 102 条（96 张生产 + 3 LAB + 3 文本/流程）。
- LAB 补充 3 张（mock API + 真实 Chrome，仅异常/边界补充，不与生产混放）：`lab-workspace-1440-dark.png`（4 路网格：ready/gap/no_recording/ready）、`lab-workspace-390-dark.png`（移动单主画面 + 底部条）、`lab-workspace-focus-1440-dark.png`（聚焦模式）。
- UI 夹具 `runs/r50/ui_harness.py` 41/41、errors `[]`：控制台/选择器/定位栏/聚焦往返/布局复用/键盘点击后回归/数字选镜/暗亮 × 1440/1024/390/320 溢出 0；Node 单测 97/97（含 `workspace_test.mjs` 16 项）。

## 三、截图索引（摘要）

| 阶段 | 版本 | 张数 | 视口 | 结果 |
|---|---|---|---|---|
| BEFORE | v0.36.63（`8f46dd7`） | 48 | 1440×900 / 1024×768 / 390×844 / 320×720 × 深/浅 | 全 0 溢出 |
| AFTER | v0.36.65（`930eea2`） | 48 | 同上 | 全 0 溢出 |
| LAB | v0.36.65 | 3 | 1440 / 390 | 异常/边界补充 |
| 流程 | AFTER | `flow-after.json` 39/39 | 桌面 + m390 + m320 | 无 JS 错误 |

- 生产截图包：`KANJIA-UI-ROUND-50-v0.36.65.zip`（6,929,502 B，107 条目，99 PNG，`screenshot-index.json` 102 条，`SHA256SUMS` 覆盖全部成员）。
- BEFORE/AFTER 均来自真实生产主机（本机 Chrome 合法登录，不绕过认证）；生产画面与凭据已按规则脱敏（不透明遮罩、别名替换）。

## 四、仍有限制 / NOT_RUN

- 仅真实 Chrome 实测；Safari / Firefox NOT_RUN。
- 键盘可达性只做了快捷键与原生控件焦点；屏幕阅读器/axe/200% 缩放 NOT_RUN。
- 漂移为客户端主时钟与真实 `currentTime` 的实测差值，不是端到端帧 PTS；p95 性能 NOT_RUN。
- 6 路全可播 NOT_RUN（本轮生产窗口 3 路录像镜头有录像，其余真实显示无录像）。
- 输入法组合键（IME）与快捷键冲突 NOT_RUN。
