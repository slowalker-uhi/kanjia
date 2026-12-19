# Round 48 审计登记册（AUDIT-ROUND-48）

登记时间：2026-12-20（UTC+8）；基线：v0.36.59（`8101aaa`）→ 交付 v0.36.60（`833deaa`）+ v0.36.61（`692e89c`）。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`NOT_RUN`。

## 一、本轮新发现（KJ-R48-001 … KJ-R48-006）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R48-001 | 回放/同步页缺少密度控制：单路舞台与控制条/时间轴争首屏，6 路同步网格在 1440×900 需滚动 | Round 48 任务描述 + 源码复核 + 生产 BEFORE 截图 | 生产 v0.36.59（BEFORE 截图）/ 源码 | 2026-12-19T15:02Z | 每次进入页面 | 单路回放舞台首屏可见、控制条/时间轴可用；6 路同步在 1440×900 一屏可见；窄屏日期/控件不撑宽 | `#/playback` 无密度模式，舞台 `max-height: calc(100dvh - 340px)` 且状态栏/工具栏/时间轴固定高度，小视口下时间轴被挤出；`#/sync` `.sw-n6` 为固定 3 列 16:9 网格随页面流排布，1440×900 下 6 路超出首屏；`.daystrip` 为 7 列 grid，≤560px 仅 `overflow-x:auto` 无法滚动；工具栏按钮平铺 | 用户无法在一屏内同时看到 6 路画面与状态；单路首屏看不到时间轴 | P1 | PROD_CONFIRMED（BEFORE 截图）+ SOURCE_CONFIRMED | BEFORE `playback-desktop` / `sync-desktop` 1440×900；`app.css` `.pb-stage` / `.sw-n6` / `.daystrip` 规则；`sync.js` 原 `renderPanes` 用 `innerHTML=paneHTML` | 页面布局未按视口高度与密度设计 | FIXED（v0.36.60）→ PROD_VERIFIED（v0.36.61） | 新增 `workbench.js` 密度（聚焦/同屏/专注时间轴）；多路网格高度受视口约束（6→3×2、4→2×2、2→2×1）；日期条改 flex 内部滚动；工具栏收拢到「更多」 | 生产 1440×900 同步 6 路 `top=296 / bottom=898 / vh=900`；密度切换生效；AFTER 30 张截图 overflow 0 |
| KJ-R48-002 | `DualVideo` 两个 `<video>` 初始都可见，首帧前出现无效黑色舞台 | 源码复核 + LAB harness + 生产 AFTER | 生产 v0.36.60/v0.36.61 / LAB | 2026-12-19T15:18–16:20Z | 每次开始播放前 | 首帧到达前不显示黑色视频元素，只显示明确状态提示；首帧到达后按源比例显示 | `player.js` 构造函数未调用 `syncStyles()`，两个视频元素默认可见；`play()` 在首帧到达前就切换 active；舞台背景为 `var(--black)` 或主题媒体底色，造成无意义的黑块 | 首帧前用户看到黑块，无法区分加载中/无录像/读取失败 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED + PROD_VERIFIED | `player.js` 原构造函数无 `syncStyles`；AFTER 流程 `playback_first_frame`：`hasFrame=true`、`visA=hidden`、`visB=visible`、`stageAr=1280/720`、`readyState=4`；`player_test.mjs` 7 项 | 可见性未由首帧状态门控 | FIXED（v0.36.60）→ PROD_VERIFIED | `DualVideo` 构造即 `syncStyles()`；`dataset.frame` 仅在 `loadeddata` 且 `videoWidth/Height>0` 置 `"1"`，`emptied`/换 URL/`stop` 清除；舞台 `.has-frame` 才用 `--media-matte`；状态栏显示「已收到视频帧」 | 首帧前两视频隐藏且无黑块；首帧后可见且比例正确 |
| KJ-R48-003 | 同步页切换布局/聚焦时重建分屏 DOM，重复请求同一段媒体 | 源码复核 + LAB harness | 源码 / LAB / 生产 AFTER | 2026-12-19T15:18–16:20Z | 每次切换布局或聚焦 | 切换布局、点分屏聚焦不应重新请求同一段媒体 | 原 `sync.js` `renderPanes()` 每次 `all.innerHTML = list.map(paneHTML)` 后重新设置 `src`，切布局/聚焦会重新加载媒体 | 切布局时多路重新拉流，增加服务端负载与等待 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED + PROD_VERIFIED | `sync.js` 原 `renderPanes`；AFTER 流程 `sync_layout4 new_media_requests=0`、`sync_focus new_media_requests=0`、`sync_same_time new_media_requests=0`；`player.js` 同 URL 复用 | 分屏 DOM 与视频元素随布局重建 | FIXED（v0.36.60）→ PROD_VERIFIED | `renderPanes` 只建一次 `figure` 并在容器间移动；`DualVideo.play` 同 URL 且已有帧时复用当前元素 | 同一时间重点击、布局 6→4、点分屏聚焦均 0 次新媒体请求 |
| KJ-R48-004 | 日期条在窄屏无法滚动、日期输入挤出页面 | 源码复核 + 生产 AFTER | 源码 / 生产 v0.36.61 | 2026-12-19T16:20Z | 390/320 宽度进入回放/同步 | 窄屏日期条可横向滚动、日期输入可压缩、页面不横向溢出 | `.daystrip` 为 `display:grid` 7 列，≤560px 仅加 `overflow-x:auto`，grid 子项无法按 flex 收缩；`#pbDate` 固定宽度 | 320/390 下日期控件被裁或撑宽页面 | P2 | SOURCE_CONFIRMED + PROD_VERIFIED | `app.css` `.daystrip` 规则；AFTER 30 张截图 `overflow_px` 全 0；m390/m320 流程 `ok=true` | 日期条布局模型与滚动方式不匹配 | FIXED（v0.36.60） | `.daystrip` 改 flex + `overflow-x:auto`、按钮 `flex:1 1 0; min-width:42px`；日期输入 `flex:0 1 136px`；日期条独立一行 `pb-days-row` | 320/390 页面 `scrollWidth==clientWidth`，日期可切换 |
| KJ-R48-005 | `app.css` 中 `.pb-stage video` 与 `.pb-stage.fit-cover video` 两条规则被字面 `\n` 合并，`fit-cover` 规则失效 | 源码复核（Round 48 源码阅读） | 源码 | 2026-12-19 | 每次进入回放 | 「填满裁切」模式视频 `object-fit: cover` 生效 | 两规则之间为字面 `\n` 而非换行，后一条选择器未成为独立规则，填满裁切依赖其它规则兜底 | 「原比例 / 填满裁切」切换在部分浏览器可能无效 | P2 | SOURCE_CONFIRMED | `app.css` 原第 467 行附近 | 文本合并错误 | CODE_FIXED（v0.36.60） | 拆分为独立规则并随 v0.36.60 发布 | 规则独立存在；LAB/生产切「填满裁切」视频裁切生效 |
| KJ-R48-006 | v0.36.60 聚焦密度在 ≤900px 隐藏侧栏，手机无法切换镜头/日期 | 生产 AFTER 验收（v0.36.60 截图流程失败） | 生产 v0.36.60 | 2026-12-19T15:18–15:31Z | 390/320 进入回放/同步 | 窄屏聚焦密度仍可切换镜头与日期 | 聚焦密度 `.pb-side{display:none}` 等规则未限制宽度，≤900px 手机默认聚焦时侧栏被隐藏，`#pbDays` 不可见 | 手机端回放/同步无法切换日期与镜头 | P1 | PROD_CONFIRMED（截图流程）+ CODE_FIXED → PROD_VERIFIED（v0.36.61） | v0.36.60 AFTER 截图 m390/m320 等待 `#pbDays [data-day]` 超时；`fix_mobile_focus.py` 将 3 条规则包进 `@media (min-width:901px)`；v0.36.61 AFTER 流程 m390/m320 `focus side=flex`、30 张截图 overflow 0 | 隐藏侧栏规则缺少宽度媒体查询 | FIXED（v0.36.61）→ PROD_VERIFIED | 聚焦密度隐藏侧栏仅 ≥901px；≤900px 保留镜头列表与日期条 | 390/320 聚焦密度 `side=flex`、日期条可见可操作 |

## 二、历史条目状态表（跨轮携带）

| ID | 标题 | 状态 | 最近轮次 |
|---|---|---|---|
| KJ-R41-001 | motion-only 事件不生成短片 | FIXED | R41 |
| KJ-R41-002 | 短片生命周期/可播状态缺失 | FIXED | R41 |
| KJ-R41-003 | 历史补齐不公平/dry-run 假计数 | FIXED | R41 |
| KJ-R41-004 | 事件卡片把原始录像与短片混为一谈 | FIXED | R41 |
| KJ-R41-005 | 旧短片大小显示 0 B | FIXED（v0.36.53） | R41 |
| KJ-R41-006 | 重复 DOM id `evClip` | FIXED（v0.36.54） | R42 |
| KJ-R41-007 | 部署守卫缺短片队列/失败检查 | FIXED | R41 |
| KJ-R42-001 | 短片收尾等待单位错误（µs 当 ns） | FIXED（v0.36.54） | R42 |
| KJ-R42-002 | 锚点校验/注册竞态/无锚点仍 partial | FIXED（v0.36.54） | R42 |
| KJ-R42-003 | ffmpeg 输出 `.part` 无 `-f mp4`、回填选段不严 | FIXED（v0.36.54） | R42 |
| KJ-R42-004 | dry-run 推进共享游标、预览/确认无计划 | FIXED（v0.36.54） | R42 |
| KJ-R42-005 | 多路径写同一文件、无 generation/CAS | FIXED（v0.36.54） | R42 |
| KJ-R42-006 | 权限只在入口检查、切换开关后仍自动裁剪 | FIXED（v0.36.54） | R42 |
| KJ-R42-007 | ClipUsage 只按路径/字节、旧短片显示 0 B | FIXED（v0.36.54） | R42 |
| KJ-R42-008 | 前端重复 id、partial 被 SSE 过滤、轮询重开弹窗 | FIXED（v0.36.54） | R42 |
| KJ-R42-009 | 无分析进度计数，无法区分“无事件”与“卡住” | FIXED（v0.36.54） | R42 |
| KJ-R42-010 | 维护页一键触发不可预测历史写入、320px 布局 | FIXED（v0.36.54） | R42 |
| KJ-R43-001 | CW500 双摄双会话占满米家 App 连接槽位 | FIXED → PROD_VERIFIED（v0.36.55） | R43 |
| KJ-UI-R19-002 | 实时墙 4 路 HTTP 连接预算导致第 5/6 路「等待资源」 | FIXED（v0.36.56）→ PROD_VERIFIED | R44 |
| KJ-UI-R21-001 | 事件缩略图占位仅「无快照」 | FIXED（v0.36.58） | R46 |
| KJ-UI-R33-006 | 概览在线口径/重复横幅 | FIXED（v0.36.59）→ PROD_VERIFIED | R47 |
| KJ-R34-003 | 生产实时 AI 目标触发未在窗口内自然出现 | OBSERVING（无新证据） | R34 |
| KJ-R37-006 | 生产 record_mode 曾被改为 ai_targets 约 8 分钟（负责人确认本人操作） | OBSERVING（无新证据） | R37 |
| KJ-R44-001 | 异地低带宽镜头 WS/MSE 起播短暂「缓冲中」 | OBSERVING（P3） | R44 |
| KJ-R45-001 | Yard 双镜头 16:48 之后无可播录像（RECORD_POLICY_IDLE） | OBSERVING（已解释） | R45 |
| KJ-R45-002 | 回放页固定 16:9 黑底舞台、无状态栏/空档面板/原因解释 | FIXED（v0.36.57） | R45 |
| KJ-R45-003 | 多路同步页点击后各镜头不能正确播放 | FIXED（v0.36.57） | R45 |
| KJ-R45-004 | 仅深色主题；时间轴/同步 canvas 硬编码颜色 | FIXED（v0.36.57） | R45 |
| KJ-R45-005 | 移动事件缺少可解释分类与治理参数 | FIXED（v0.36.57） | R45 |
| KJ-R45-006 | 镜头设置接口 `writeErr(&apiError{…})` 指针错误使 400 变 500 | FIXED（v0.36.57） | R45 |
| KJ-R45-007 | 录像/时间轴查询缺少时间范围校验 | FIXED（v0.36.57） | R45 |
| KJ-R46-001 | 事件页缺少短片状态汇总与按状态筛选 | FIXED（v0.36.58）→ PROD_VERIFIED | R46 |
| KJ-R46-002 | 事件短片重试/轮询不在原地、无防重复、失败原因不可读 | FIXED（v0.36.58）；成功路径仅 LAB | R46 |
| KJ-R46-003 | 事件缩略图占位只有「无快照」，缺事件上下文 | FIXED（v0.36.58） | R46 |
| KJ-R46-004 | 部署守卫把历史 failed+recoverable 合计当硬失败，长期 WARN | FIXED（v0.36.58） | R46 |
| KJ-R47-001 | 相机级 stalled 被音频帧刷新：逐镜头视频停滞时相机看门狗不重连 | OBSERVING（本轮未触碰 hub 看门狗） | R47 |

## 三、生产只读巡检记录（部署前后）

- 部署前（2026-12-19T14:59:44Z 探测）：生产 v0.36.59（`8101aaa`）；`record_mode=ai_targets`、`ai_enabled=true`、`event_clip_enabled=true`、`live=720/h264`；5 相机 6 镜头：camera-1（1 镜头，录像+检测）、camera-2（2 镜头，录像+检测）、camera-3/4/5（自动摄像头，仅预览，不录像不检测）；当天录像 camera-1 68 段、camera-2/lens-1 6 段，其余 0 段（HEVC 2560×1440）。BEFORE 截图 16 张（15:02:38Z）全部 overflow 0。
- 第一次部署（v0.36.60）：守卫 pre 0 failures（备份 `kanjia-20261219-231709.db` digest `aa19c4f6af3d657a`）；镜像 `sha256:55e662ca856d`，15:18:35Z 启动、`restarts=0`；守卫 post 0 failures（WARN `event clip recoverable=209`，`hard=0`；短片队列 pending=0 total=20099；二进制 `95d5893d…` 匹配）；15:19:46Z 探测版本 v0.36.60。AFTER 截图在 m390/m320 失败（`#pbDays` 不可见）→ 定位 KJ-R48-006。
- 热修部署（v0.36.61）：守卫 pre 0 failures（备份 `kanjia-20261219-233318.db` digest `5c5d51f888315866`）；镜像 `sha256:1c89aceae2b9`，15:34:31Z 启动、`restarts=0`；守卫 post 0 failures：版本 `kanjia v0.36.61 (692e89c) go1.26.12`，镜像内二进制 `7080385f96c1c2d9` 匹配，相机 5→5、人物 3→3、人脸 26→26、标签 3→3，录像索引 6992，3 个 AI 镜头 PASS_IDLE，短片队列 pending=0 total=20133，`hard=0 recoverable=209`（WARN recoverable 209），存储 24h 3817.7 MB / total 5668.6 MB，短片文件核实 20133/20133（21244.4 MB，unverified 309，missing 0，unknown 0），pipeline 6 镜头 10516 帧 stale=none，无新 ERROR；15:35:22Z 探测版本 v0.36.61。
- 部署后验收（16:20:03Z）：AFTER 30 张截图 overflow 全 0；桌面/m390/m320 三条流程 `ok=true`（9 步）；6 路同步 2 路 `ready` + 4 路 `no_recording` 明确显示，网格 `top=296 / bottom=898 / vh=900`；同一时间重点击、布局 6→4、点分屏聚焦均 0 次新媒体请求；空档时刻 2 路 `gap` + 4 路 `no_recording`。

## 四、NOT_RUN / 未验证

- 生产 6 路同时可播：当天仅 2 路有录像，其余 4 路按真实状态显示 `no_recording` → 6 路全可播 NOT_RUN。
- 点击到首帧的精确耗时分布（p95）：NOT_RUN（仅记录 `readyState=4` 与媒体请求次数）。
- 生产故障注入（断流、磁盘满、杀 ffmpeg）：NOT_RUN。
- Safari / Firefox：NOT_RUN（验收使用真实 Chrome）。
- KJ-R47-001（hub 相机级 stalled 使用音频刷新的 `lastFrame`）：本轮未改，仍 OBSERVING。
