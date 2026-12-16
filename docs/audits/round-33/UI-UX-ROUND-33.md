# UI/UX 审计 · Round 33（目标优先的回放定位与取消；窄屏可达性）

版本：`v0.36.40` → `v0.36.41` → `v0.36.42`（`1a7a8a4`）　时间：2026-12-16（Asia/Shanghai）
规范：`docs/ui-ux-guidelines.md`；功能清单：`docs/ui-feature-map.md`（4.3 回放、4.5 事件已更新）

---

## 一、本轮用户可见变化

| 页面/入口 | 旧（v0.36.40） | 新（v0.36.42） |
|---|---|---|
| 事件详情 → 跳转回放 / 深链带 `t` | `loadDay` 先预加载当天第一段并请求缩略图带（`/api/thumbs/strip`），再 `resolveJump` 启动目标段；`startAt` 立即预载下一段；定位状态在 `startAt` 后马上显示「已定位到事件时间」 | **target-first**：有来源事件/显式 `t` 时只加载目标段，不先预载首段、不先请求缩略图带；目标首帧（当前 video `readyState≥2` 且 `videoWidth>0`）后才补 strip（延迟 600ms）与下一段预载；状态按真实阶段显示「正在定位事件时间…」→「正在加载目标录像…」→「已定位到事件时间」 |
| 回放定位失败 | `startAt` 找不到段只 toast；`resolveJump` 用 `stats.newest+30min` 猜「还在写入」；`stats` 失败时降级为无说明 | 明确区分：索引查询失败（单独文案）/ 无任何录像 / 早于最早可用录像 / 当前索引尚无该时刻（不臆断「正在写入」）/ 当天无该镜头段（附最新索引提示）/ 最近一段入口；查询失败不假装无录像 |
| 显式指定的镜头不存在/无权限 | `lens` 不在列表时静默回退到第一个镜头 | `lensMissing=true`：不加载、显示「找不到指定的镜头（可能已删除，或当前账号没有权限）」，不跳不相干视频；无 `lens` 参数的普通入口仍默认第一镜头 |
| 快速切换镜头/日期/时间、离开页面 | 旧请求/旧播放/旧缩略图继续；`router.js` 不校验世代，旧异步结果可覆盖新页面；`DualVideo.play` 吞掉 rejection；`stop` 不清 `dataset.url` | `router.js` 世代 + AbortController 取消旧视图并忽略过期 handler；`loadDay` 用 `AbortController` + 世代守卫；`cancelPlayback` 清定时器、`dual.stop`、释放 strip；`player.js` epoch 防过期 play rejection 回调；`loadDay` 查询失败/请求取消不覆盖当前状态 |
| 切换镜头后点「播放」 | 切换后 `dual.stop()` 移除 `src` 属性但 `currentSrc` 残留旧 URL，`pbPlay` 的 `if (!v.currentSrc)` 误判 → 点播放无反应（LAB 实测复现，v0.36.40/.41 均存在） | **v0.36.42（`1a7a8a4`）**：`pbPlay`/`seekBy`/`stepFrame` 改查 `src` 属性；切换镜头/日期后点播放从当天第一段开始正常出画面 |
| 事件列表 `#/events` | 快速切筛选时 `state.loading` 守卫会丢弃最后一次请求；SSE 事件 `unshift` 后 `offset` 不自增导致翻页重复/漏项；`acceptLive` 忽略 `hour` 筛选；待处理队列无上限；返回按原始 `scrollY` 恢复 | 请求序号守卫（最后一次筛选必生效，旧响应不覆盖）；固定时间窗（`windowFrom/windowTo`）分页；SSE 上限 50 条，超出显示「有新事件 · 点击刷新列表」；`acceptLive` 支持 `hour`/本地窗口过滤；按卡片锚点恢复（移动端筛选面板折叠也能回到同一卡片）；批量操作如实报告失败条数 |
| 事件上下文存储 `evctx.js` | 存 `q`（搜索词）与 `personName`，无 TTL/上限/账号绑定；退出登录/401 不清 | V=2：只存标识与数字（`q`/`personName` 仅内存，不落 sessionStorage）；账号绑定（`u`）+ 30 分钟 TTL + 字段上限；退出登录、401、账号切换时 `clearEventCtx()`；旧异步不能改写当前页面 |
| 回放错误反馈 | `error` 事件只在 `pbEmpty` 写「这段录像读取失败…」；转码失败在 `media.go` 已 Flush 200 后才报 | `error` 仅当前 video 处理，清定时器/预载标记，显示读取失败并释放 strip；12 秒无首帧显示「正在加载目标录像（较慢，仍在等待）…」；`media.go` 在转码前检查文件存在，缺失返回 404 |
| 窄屏 320/390 | 首屏包含来源条/返回按钮，时间轴在下；时间轴容器未裁切（R32 已核） | 保留：来源条、返回事件按钮、时间轴紧凑；本轮未改 CSS 布局；生产 AFTER 截图与 LAB 断言复核（无横向溢出、时间轴未被裁切、返回按钮在视口内且高度 ≥28px、播放按钮可见、「更多」面板展开在视口内） |

---

## 二、实测结果（生产 + LAB）

### 2.1 生产（PRODUCTION）

- 截图：`KANJIA-UI-ROUND-33-v0.36.42.zip` → BEFORE（v0.36.40，`6f41fc0`，11:56:26Z）51 张 + AFTER（v0.36.42，`1a7a8a4`，13:25:51Z）51 张，共 102 张；desktop 27 / tablet 5 / m390 11 / m320 8；覆盖 7 个路由、13 个设置子页（desktop）、ops 三个 tab、live 单/多镜头；`overflow_px=0`（全部）。
- 流程（三视口各一次：events 筛选 → 详情 → 跳转回放 → 返回事件）：
  - BEFORE（v0.36.40，事件 16960 motion）：点跳转后请求顺序 `/api/recordings` 122ms → `/api/thumbs/strip` 154ms → `/media/15704`+`/media/15707` 159ms（strip 与媒体并发）；首帧 461ms、点击到首帧 734/727/700ms；返回后筛选保持但滚动按原始像素。
  - AFTER（v0.36.42，事件 17028 motion，camera-2/lens-2）：`/api/recordings` 84ms → `/media/15764` 131ms → `/api/thumbs/strip` 1228ms（首帧后）；desktop 首帧 642ms、点击到首帧 1579ms；m390 首帧 361ms / c2ff 1329ms；m320 首帧 340ms / c2ff 1310ms；`cursor 1797427228699` 对应 `clockText 21:20:28` / `clockTitle 2026/12/16 21:20:28`，`jumpState 已定位到事件时间`；视频 `640×360`、`readyState=4`、`paused=False`。
  - 返回：三视口 `restored.filters=True`、`anchor_before_top == anchor_after_top`（346/345/252）、`cards 40→40`；desktop `scroll_delta 0`；m390/m320 原始 scrollY 差值 -264/-329，因移动端 `#evMore` 筛选面板返回时默认折叠（锚点卡片位置不变，属预期）。
- 来源条文本：`来自事件：移动 · camera-2 镜头2 · 2026/12/16 21:20:28（切片未生成）`（m320 事件 20:06:46 时显示「当前索引最新录像到 … 还没有 … 的录像（可能尚未生成或尚未写入索引）」）。
- 概览/相机页：本轮未改 `overview.js`；AFTER 截图仍可见概览 1 条无画面提示 + 1 条离线告警（**KJ-UI-R33-006 OPEN**）。相机页离线镜头徽标为「媒体不可用」非全绿（R31「全绿」表述按 NOT_REPRODUCED/OBSERVING 记录）。

### 2.2 LAB（非生产）

- 浏览器 harness（`runs/r32/fe/fe_harness.py` 适配 R33，最终日志 `runs/r33/harness-r33.log`：`== RESULT: ALL PASS`）：desktop 1440×900 + m390 390×844 + m320 320×640。
  - 事件筛选/滚动/锚点恢复、浏览器返回、SSE 新事件 chip、深链无来源、gap/开放尾/过期/无录像/当天无段/加载失败分类、跨日时钟标题、来源参数校验、窄屏无横向溢出/时间轴不裁切/返回按钮与播放按钮在视口/「更多」面板在视口。
- 真实媒体集成（`runs/r33/media_integration.py`，LAB 合成 HEVC/H264 + 音频，镜像 `kanjia:v0.36.42`）：**10/10 PASS** —— direct h264、HEVC→H264 转码、音频、浏览器首帧、target-first 无 strip 先于媒体、快速切换取消旧请求、新目标首帧、播放中离开取消、跨段连续、关闭后无孤儿 ffmpeg（baseline 4 → after close 4）。
- 证据：`docs/audits/round-33/playback-performance-round-33.json（lab_media_integration_evidence 节）`、`playback-performance-round-33.json`、`event-playback-round-33.json`。

---

## 三、信息层级与防堆叠

- 未新增页面、一级导航、卡片或弹窗；沿用事件详情「跳转回放」与回放页来源条/「← 返回事件」。
- 状态提示收在现有来源条 `#pbJumpState` 与 `#pbEmpty` 区域内，不新增 toast 堆叠；「较慢」提示只在 12 秒后出现。
- 窄屏只保留现有折叠策略，未删功能：倍速、逐帧、抓拍、导出、多镜头、逐段/检测索引仍可达。

## 四、状态与反馈一致性

- 定位状态只在目标首帧真正就绪后显示「已定位到事件时间」；加载中/等待中/查询失败/无录像各自文案（LAB 断言 + 生产 flow 证据）。
- 时钟与 `title` 同源（`cursorMS = clockBase + currentTime*1000`）；生产 AFTER `clockTitle 2026/12/16 21:20:28` 与事件 `start_ms` 一致（`cursor` 比事件时间多约 0.67s，属定位后播放推进）。
- 事件列表 SSE 不再直接改列表；新事件 chip 与「点击刷新列表」上限行为在 LAB 验证。
- 概览提示条合并未做（KJ-UI-R33-006 OPEN）；实时页/相机页媒体状态沿用 R31 实现未回归。

## 五、隐私与截图脱敏

- 每张生产截图：video/img/canvas 覆盖不透明 `#23232b` 色块（不覆盖固定顶栏/底栏），DOM 文本/输入值/选项/属性按别名表替换，IPv4/MAC/路径/长数字正则清洗；遮罩计数写入索引。
- `PRIVACY-CORRECTIONS-ROUND-33.zip`：修正 R32 UI ZIP（settings-desktop.png 宿主路径、flow-after 真实 lens id、SHA256SUMS 覆盖 README/index）、R32 JSON/清理清单路径、R32 源码包（去掉 R31 历史报告）、R31 REDACTED ZIP（SHA256SUMS 完整）。
- 已删除的 R32 原 ZIP/源码包不可恢复；纠正内容以该包为准。

## 六、可访问性与限制

- 返回事件按钮高度 28px（LAB 320 断言 `height 28`）；未达到 44px 触控推荐值 → 登记为后续改进（本轮未改尺寸）。
- 200% 缩放、键盘焦点顺序、axe 自动扫描：**NOT_RUN**。
- 生产只验证「同镜头、有录像」路径；无录像/开放尾/过期/权限/加载失败分类由 LAB harness + Go 单测覆盖。
- 冷启动 HEVC 转码 seek 首帧 >25 秒：既有问题（KJ-UI-R33-009 OBSERVING），本轮未改转码/seek。
