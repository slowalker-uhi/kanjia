# UI/UX 审计 · Round 32（事件 → 准确回放 → 返回原处；窄屏回放可达性）

版本：`v0.36.39` → `v0.36.40`（`6f41fc0`）　时间：2026-12-16（Asia/Shanghai）
规范：`docs/ui-ux-guidelines.md`；功能清单：`docs/ui-feature-map.md`（4.3 回放、4.5 事件已更新）

---

## 一、本轮用户可见变化

| 页面/入口 | 旧（v0.36.39） | 新（v0.36.40） |
|---|---|---|
| 事件列表 `#/events` | 筛选/已加载/滚动只在内存；SSE 新事件直接插入并重绘列表 | 筛选（类型/镜头/时间范围/搜索/人物/已处理/切片）、已加载页数、滚动位置存入 per-tab sessionStorage（`kanjia.evlist`，有界、只存标识与数字）；SSE 新事件缓冲到「N 条新事件」chip，点击才插入首卡并保持原锚点 |
| 事件详情 → 跳转回放 | `t = start_ms - 5000`；回放页无来源提示、无返回按钮 | 跳转到事件发生时刻 `t = event.start_ms`；保存来源事件 `kanjia.evsource`（id/type/lens/start/end/clip，参数不匹配即失效）；回放页顶部来源条显示「来自事件：类型 · 镜头 · 日期时间」+「已定位到事件时间」+「← 返回事件」 |
| 回放页定位失败 | `startAt` 找不到段只 toast「该时间之后没有录像」 | `resolveJump()` 分类：命中段 → 定位并播放；gap → 说明并给「跳到最近一段 HH:MM:SS」；开放尾（30 分钟内）→ 提示索引开放尾；过期 → 提示已过保留期；该镜头无任何录像 / 当天无该镜头录像 / 加载失败 → 各自文案；`#pbEmpty` 不再被预加载画面误隐藏 |
| 回放时钟 | 只显示 `HH:MM:SS` | `fmtClockLabel()`：同一天显示 `HH:MM:SS`，跨天显示完整日期时间；`title` 始终完整 `2026/12/16 10:58:54` |
| 移动 320/390 回放 | 标题/提示/摘要占位多，时间轴靠下 | ≤560px 隐藏 `.pb-sub`、`.pb-tl-hint`、`.pb-summary-sec`，来源条压缩；「更多」面板展开时换行；弹窗底部按钮 `flex:1 1 auto`；来源条/返回按钮在首屏 |
| 深链/刷新 | 无来源也显示不了任何上下文（旧无来源条） | 直接进入回放且无来源：不显示来源条；有来源但参数不匹配：清除来源 |

---

## 二、实测结果（生产 + LAB）

### 2.1 生产（PRODUCTION，v0.36.39 BEFORE / v0.36.40 AFTER）

- 流程（三视口各一次）：`#/events` 选镜头+类型 → 滚动到事件卡 → 打开详情 → 「跳转回放」 → 「← 返回事件」。
  - BEFORE（v0.36.39，事件 16529 motion）：`cursor = start_ms - 5000`；来源条不可见、无返回按钮；浏览器返回后镜头/类型筛选为空，滚动 171→0（desktop）。
  - AFTER（v0.36.40，事件 16538 person）：`cursor == 1797389934260 == start_ms`（desktop/m390；m320 播放推进约 205ms）；视频 `864×480`、`readyState=4`、`currentTime 0.06/0.17/0.24`；来源条「来自事件：人 · camera-1 镜头1 · 2026/12/16 10:58:54」；`#pbBackEv` 返回后筛选/类型/卡片数 31/滚动 179/449/635 恢复（`scroll_delta 0`）。
- 视口/溢出：`overflow_px=0`（全部 30 张 AFTER 截图）；页面无横向滚动。
- 移动可达性（LAB 断言 + 生产截图对照）：来源条与 `#pbBackEv` 在 390/320 首屏内；播放按钮可见；`#pbMore` 展开面板在视口内；时间轴容器未被裁切（`#pbTl` 左≥0、右≤innerWidth、宽>60% 视口）；时间轴与播放控制条间距 0–60px（`.pctl` 底到 `.tl-wrap` 顶）。
- 生产截图：`KANJIA-UI-ROUND-32-v0.36.40.zip` → `production/after/{desktop,tablet,mobile}/…` 30 张，含 `events-filtered` / `event-detail` / `playback-from-event` / `events-returned`（desktop、m390、m320）。

### 2.2 LAB harness（非生产，`runs/r32/fe/fe_harness.py`，最终日志 `runs/r32/fe/harness-final.log`：ALL PASS）

- 事件筛选：类型 person + 状态 0 + 范围 all → 滚到底加载 100 卡 → 打开事件详情 → 跳转 → 返回：筛选/卡片数/滚动（1441→1441）恢复。
- 浏览器 `history.back()` 返回：筛选/滚动恢复。
- SSE：`emit('event', NEW_EV)` → 显示「1 条新事件」，列表不重绘、滚动不变；点击 chip 后新事件成为首卡（id 900）。
- 无来源深链：不显示来源条，直接定位到 `t`。
- 分类分支：gap（最近一段入口落点）、开放尾、过期（保留期）、无录像、当天无该镜头段、recordings API 500（加载失败）全部显示对应文案/按钮。
- 跨日：时钟标题含完整日期时间。
- 移动 390×844 / 320×640：无横向溢出；时间轴未裁切；低频区隐藏；返回后筛选/滚动恢复（±200px 容差）。
- 深链/刷新参数校验：来源条参数与当前 lens/day/t 不匹配 → 清除来源、不显示。

---

## 三、信息层级与防堆叠

- 复用现有「跳转回放」入口与事件详情弹窗，未新增页面/一级导航/卡片。
- 回放页只新增一条**来源条**（二级信息：来源事件 + 返回入口），位于标题下方、播放器上方；不与页面标题重复。
- 「已定位到事件时间」为瞬时状态提示（来源条内小字），不额外弹窗/不阻断播放。
- 无录像时用 `#pbEmpty` 区域内文案 + 一个「跳到最近一段」按钮，不新增 toast 堆叠。
- 窄屏只做折叠（隐藏副标题/时间轴提示/摘要），未删功能：倍速、逐帧、抓拍、导出、多镜头、逐段/检测索引仍保留在「更多」/下方区域。

---

## 四、状态与反馈一致性

- 回放时钟与 `title` 同源（`cursorMS` 由 `clockBase + currentTime*1000` 计算）；生产桌面/移动均验证 `10:58:54` 对应事件 `start_ms` 的绝对时间。
- 概览状态一致性：本轮未改 `overview.js`；生产 BEFORE（.39）概览出现两条重复提示（无有效画面 + 离线告警），AFTER 首轮采集因 live 统计未就绪缺媒体条（**KJ-UI-R32-001 OPEN**）。相机页 `.39/.40` 截图徽标为「媒体不可用」而非全绿（复核 DISPROVED）。建议下一轮按登记册合并/去重。
- 实时页/概览/相机页的 per-lens 媒体状态沿用 R31 实现，未回归。

---

## 五、无障碍 / 响应式核对（本轮范围）

| 项 | 结果 |
|---|---|
| 来源条返回按钮为 `<button>`，文本「← 返回事件」，可键盘聚焦 | 已实现（LAB 未做完整 Tab 顺序回归） |
| 移动触控目标：返回按钮实测高 ≥28px；弹窗底部按钮 `flex:1 1 auto`；`@hover:none` 下 `.btn/.seg button/.chip-btn` 维持 `--tap` 最小高度（既有规则） | 已测返回按钮；其余沿用既有规则，未逐个量测 |
| 320px 宽度检查（320×640） | 通过：无横向溢出、时间轴未裁切、返回后筛选恢复 |
| 200% 文字缩放 / axe / 键盘焦点顺序 | **NOT_RUN** |
| 颜色对比/语义 | 沿用既有 tokens；新增来源条使用 `--surface/--line` 与 `--warn` 状态字 |

---

## 六、截图与脱敏（UI 证据）

- `KANJIA-UI-ROUND-32-v0.36.40.zip`：60 张生产 PNG（BEFORE 30 + AFTER 30），覆盖 1440×900 / 1024×768 / 390×844 / 320×640；含 `screenshot-index.json`（phase/source/version/commit/tag/captured_utc/viewport/dpr/route/PNG 尺寸/bytes/sha256/overflow/scroll/masked_media/issue_ids）、`SHA256SUMS`、`README.md`。
- 脱敏：所有 video/img 用不透明 `#23232b` 遮罩 + 隐藏原元素（非模糊）；DOM 文本别名（camera-N / camera-N/lens-M / person-K）+ IPv4/MAC/宿主路径/长数字替换；未改布局与业务状态。已逐图抽查遮罩与文字（含 live/overview/playback 等）。
- 旧 R31 包（22px 模糊）撤回并本地清除；`KANJIA-UI-ROUND-31-v0.36.39-REDACTED.zip` 为同版本（v0.36.39 `f4c0982`）重新采集的 30 张不透明遮罩包。
- 未包含：LAB harness 截图（保留在 `runs/r32/fe/out`，不入生产包）；未做生产异常状态截图（避免制造真实数据）。

---

## 七、已知限制与后续

1. 概览提示条去重/就绪回退：KJ-UI-R32-001，OPEN。
2. 回放冷启动 HEVC 转码 seek 首帧 >25 秒：KJ-UI-R32-004，OPEN（非本轮引入）。
3. 回放「无录像分类」在生产未制造实例，只经 LAB mock 验证；生产只读确认了有录像路径。
4. 设置页仅采 `#/settings?sec=rec` 一个子页；其余 12 分区沿用 R31 已采集合，本轮未重采。
5. 200% 文字/焦点/axe 未做。
