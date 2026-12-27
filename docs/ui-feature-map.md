# Kanjia 功能地图（UI ↔ 后端）

> 这份清单回答一个问题：**已经做出来的能力，用户到底能不能在界面上用到。**
> 每轮开发后更新；截图编号对应 `runs/rNN/ui/` 下的实际截图（不入库，按需打包交付）。

- 维护方式：新增/修改功能时同时改这张表，不允许只改代码。
- 状态词表见 §1，验证等级见 §2，缺失与重复入口见 §9。
- 本版对应：`v0.37.7`（前端沿用 v0.37.0 的 6 项顶栏：概览 / 实时 / 回放 / 事件 / 设备 / 设置 + 分享页，运维并入 `#/settings?sec=ops`；事件详情媒体提示对可播短片标注早于事件结束的秒数一次、实际覆盖显示到秒，仅在原始录像 API 证明覆盖整个事件且既有跳转目标为事件起点时用「去回放此刻」引导；事件页运动质量筛选补齐小面积噪声 / 疑似静态/重复画面 / 待复核；事件卡片「回放」与事件详情「去回放此刻」共用默认定位并落到事件本体内首个已保存时刻（KJ-R74-007））；截图见 `docs/audits/round-70/`（生产 BEFORE/AFTER）、`docs/audits/round-71/`、`docs/audits/round-72/` 与 `docs/audits/round-73/`

## 1. 状态词表

| 状态 | 含义 |
| --- | --- |
| 可用 | 后端完整、界面有入口、本轮实际点通过 |
| 入口缺失 | 后端可用，但界面上找不到正常路径 |
| UI 不完整 | 有入口，但缺少必要状态（加载/失败/空/恢复）或关键操作 |
| 仅内部 | 自动机制，不需要用户操作 |
| 仅高级 | 只通过配置文件、环境变量或 API 使用，属设计选择 |
| 实验 | 代码存在、默认关闭，未达上线条件 |
| 未实现 | 后端也没有 |
| 待设计 | 需要产品决策，本轮不擅自加页面 |

## 2. 验证等级

| 等级 | 含义 |
| --- | --- |
| E2E | 本轮用真实 Chrome 实际点击并观察结果 |
| API | 本轮调用过接口并核对返回，界面未点 |
| 静态 | 只读了代码，未运行 |
| 未验证 | 没测 |

## 3. 导航与页面

| 一级导航 | 路由 | 页面职责 | 主要角色 |
| --- | --- | --- | --- |
| 概览 | `#/overview` | 今天的健康状态、存储余量、最近的动静 | 所有人 |
| 实时 | `#/live` | 低延迟直播，单画面/宫格/全屏 | 所有人 |
| 回放 | `#/playback` | 按日期与时间轴找录像、导出（含多镜头模式 `#/playback?mode=multi`，`#/sync` 自动规范化） | 所有人 |
| 事件 | `#/events` | 事件列表、切片、检测明细 | 所有人 |
| 设备 | `#/cameras` | 设备与镜头配置、PTZ、检测开关 | 管理员 |
| 设置 | `#/settings?sec=…` | 15 个分区（见 §5），含运维 `sec=ops`（旧 `#/ops` 自动跳转） | 管理员 |
| 分享页 | `/share.html?t=…` | 只读看板，无需登录 | 被分享者 |

手机（≤720 px）底栏 5 槽：概览 / 实时 / 回放 / 事件 / 更多；「更多」底部 Sheet 含 设备、设置、系统运维与诊断、外观主题切换、账号与安全、退出登录。

## 4. 逐页功能

### 4.1 概览 `#/overview`

| 功能 | 后端 | 状态 | 入口 | 验证 | 截图 |
| --- | --- | --- | --- | --- | --- |
| 健康统计卡片（相机/事件/占用/余量/时长） | `GET /api/stats`、`/api/system/disks` | 可用 | 卡片可点，跳到对应页 | E2E | `desktop/overview.png` |
| 24 小时活动柱状图 | `GET /api/events/stats` | 可用 | 卡片内 | E2E | 同上 |
| 存储面板（容量/已用/保留/每镜头占用） | `/api/system/disks`、`/api/recordings/lenses` | 可用 | 卡片内「调整」跳设置 | E2E | 同上 |
| 系统状态（小米凭据/AI/运动/RTSP/磁盘/会话） | `/api/status` | 可用 | 卡片内 | E2E | 同上 |
| 镜头状态表（在线/帧/丢帧/事件/录制） | `/api/cameras/health` | 可用 | 行可点进实时 | E2E | 同上 |
| 停录/离线横幅 | `/api/alerts?open=1` | 可用（本轮新增） | 横幅 → 设置→维护 | E2E | `desktop/overview-record-gap.png` |
| 最近事件 | `/api/events?limit=…` | 可用 | 点进事件详情 | E2E | `desktop/overview.png` |

### 4.2 实时 `#/live`

| 功能 | 后端 | 状态 | 入口 | 验证 | 截图 |
| --- | --- | --- | --- | --- | --- |
| 宫格/单画面切换 | `GET /api/live/{lens}` | 可用 | 卡片点击、键盘 1–9 | E2E | `desktop/live-grid.png` |
| 画质档位与低带宽通道 | 同上（`codec`/`rate` 参数） | 可用 | 播放器控制栏 | E2E | 同上 |
| 声音开关 | 同上 | 可用 | 控制栏 | E2E | 同上 |
| 全屏 | 浏览器全屏 API | 可用 | 控制栏 | E2E | — |
| 后台播放指示与「停止」 | `streams.js` 池 | 可用 | 顶部条 | E2E | `desktop/live-grid.png` |
| WebRTC 优先 | `GET /api/webrtc/…` | 可用 | 镜头设置里选择 | 静态 | — |
| 播放器状态文案（连接中/重连/无画面） | 客户端 | UI 不完整 | 控制栏上方 | E2E | `desktop/live-camera-reconnecting.png`（本轮补拍） |

### 4.3 回放 `#/playback`

| 功能 | 后端 | 状态 | 入口 | 验证 | 截图 |
| --- | --- | --- | --- | --- | --- |
| 选日期 + 镜头 | `GET /api/recordings/days`、`/segments` | 可用 | 左侧栏 | E2E | `desktop/playback.png` |
| 时间轴拖动定位、缺口显示 | 同上 | 可用 | 时间轴 | E2E | 同上 |
| 跨分段连续播放 | `GET /api/recordings/stream` | 可用 | 自动 | E2E | 同上 |
| 倍速（0.5–16×） | 客户端 | 可用 | 控制栏 | E2E | 同上 |
| 逐帧/±10 秒/上下一段 | 客户端 | 可用 | 控制栏 | E2E | 同上 |
| 截图 | 客户端 canvas | 可用 | 控制栏 | E2E | — |
| 导出计划 → 下载 | `POST /api/export/plan`、`GET /api/export` | 可用 | 控制栏「导出」 | E2E | `desktop/playback-export.png` |
| 导出进度/取消 | — | UI 不完整 | — | E2E | 见 KJ-UI-R12-018（未修） |
| 从事件进入回放（来源条 + 返回事件） | `GET /api/recordings`、`/api/recordings/stats`、`evctx.js` | 可用 | 事件详情「去回放此刻」→ 回放页顶部「返回事件」 | E2E（LAB 1440/390/320）+ 生产 BEFORE/AFTER | `AFTER/*/playback-from-event*.png` |
| 定位事件时刻与无录像说明 | 同上 | 可用 | 跳到事件发生时刻；不可定位时说明切片未生成/开放尾/保留期/无录像/无该日期段/加载失败，并给最近一段入口 | E2E | `AFTER/*/playback-from-event*.png` |
| 窄屏回放（390/320） | — | 可用 | 隐藏副标题/时间轴提示/当天汇总，来源条紧凑，控制条「更多」可展开 | E2E | `AFTER/*/playback*.png` |
| 先拿目标画面（target-first） | `GET /api/recordings`、`/media/{id}`、`/api/thumbs/strip` | 可用 | 事件/深链接进入时只取目标段；首帧后才补缩略图与下一段预载 | E2E（LAB）+ 真实媒体集成 | `AFTER/*/playback-from-event*.png` |
| 切换/离开取消旧请求 | 路由 `AbortController`、`loadDay` 代次、`DualVideo` epoch | 可用 | 切镜头/日期/时间/离开页面自动取消 | E2E（LAB）+ 真实媒体集成 | — |
| 定位状态与无录像说明（准确版） | `/api/recordings`、`/api/recordings/stats` | 可用 | 「正在定位→正在加载→已定位(首帧后)」；查询失败/无录像/早于最早/尚无该时刻/找不到镜头分别说明 | E2E（LAB 1440/390/320） | `AFTER/*/playback-from-event*.png` |
| 空日/空窗导航 | `GET /api/recordings/neighbors?lens=&t=` | 可用 | 「这一天没有录像」时显示最近已保存录像 / 前一个、后一个有录像的日期，并说明待命/暂停/回退/检测不可用；有录像时提供「最早 / 最近」 | E2E（LAB） | `LAB/playback-empty-day.png` |
| 已保存片段与智能跳段 | `GET /api/recordings`、`GET /api/events` | 可用 | 片段列表「事件」列；时间轴区分已保存/仅有事件未保存/查询失败；「自动跳过无录像」选项（默认关闭）；重叠前录不重复播放 | E2E（LAB） | `LAB/playback-segments.png` |
| 回放画质说明 | `GET /api/recordings`（分段 `codec/width/height/bytes`） | 可用 | 画质菜单「480p/720p/1080p 兼容转码」「原画（原始文件不转码）」；时间轴栏显示所选分段实际编码/分辨率/码率与播放方式 | E2E（LAB） | `LAB/playback-segments.png` |
| 外观主题（浅色/深色/跟随系统） | 前端 `theme.js`（`localStorage kanjia_theme`、`data-theme`、`theme-color`） | 可用 | 顶栏右侧主题按钮循环切换；设置 → 外观 三选一，立即生效并记住 | E2E（LAB）+ 生产 BEFORE/AFTER 双主题 | `production/after/*/theme-*.png` |
| 回放页状态条与片源比例 | `GET /api/timeline`（`index_newest_ms`、`last_frame_ms`、`open`、`mode`） | 可用 | 顶部状态条显示镜头/日期/索引最新到/正在写入到/最后收到视频帧；主播放区按片源真实比例显示，控制条「原比例 / 填满裁切」切换并记住 | E2E（LAB）+ 生产 | `production/after/desktop/playback*.png` |
| 回放页空档说明与策略结果说明 | `GET /api/timeline`（`spans`、`open`、`mode`） | 可用 | 空档显示空档时长 + 上一段/下一段按钮；AI 目标模式无目标时显示「策略结果，不是故障」；正在写入段提示尚未闭合进索引 | E2E（LAB）+ 生产 | `production/after/desktop/playback-gap*.png` |
| 移动事件分类与分组治理 | `GET /api/events`（`motion_quality`、`motion_reason`）、`GET /api/motion/diagnostics` | 可用 | 事件页分类徽标、分类筛选（全部运动/确认移动/疑似环境变化）、「仅有切片/无切片」选择、分组显示（组内次数/首末/最高分/代表缩略图，可展开）、页内最近 60 分钟移动诊断表 | 单测 + E2E（LAB）+ 生产 | `production/after/desktop/events*.png` |
| 每镜头移动检测参数覆盖 | `PUT /api/lenses/{id}/settings`（`motion.min_area` 1–64、`motion.env_luma` 1–120） | 可用 | 设置 → 相机 → 镜头设置弹窗 | 单测（httpapi/motion） | — |

### 4.4 多镜头 `#/sync`

| 功能 | 后端 | 状态 | 入口 | 验证 | 截图 |
| --- | --- | --- | --- | --- | --- |
| 多路同屏对时回看 | `GET /api/recordings`、`GET /api/events` | 可用 | 勾选镜头（最多 6）+ 时间；1/2/4/6 分屏、平板 2×N、手机聚焦主镜头 + 横向镜头条 | E2E（LAB）+ 生产 | `production/after/desktop/sync*.png` |
| 多镜头同步可靠性（PlaybackCoordinator） | `internal/web/dist/assets/js/coordinator.js` | 可用 | 每次跳转带请求代号，先 `loadedmetadata` 再 seek；同段点击只 seek 不重开 `src`；HEVC 转码流按 `from` 重载不重复 seek；主时钟对齐、只纠正漂移镜头；单镜头失败不阻塞其他镜头并显示「该时刻没有此镜头录像」+ 下一段；顶部同步播放/暂停、速度、±10 秒、下一个事件、时间输入 | 单测（coordinator 13 项）+ E2E（LAB）+ 生产 | `production/after/desktop/sync*.png` |

### 4.5 事件 `#/events`

| 功能 | 后端 | 状态 | 入口 | 验证 | 截图 |
| --- | --- | --- | --- | --- | --- |
| 列表/筛选（类型/镜头/时间） | `GET /api/events` | 可用 | 工具栏 | E2E | `desktop/events.png` |
| 事件详情（切片、检测框、关联录像） | `GET /api/events/{id}` | 可用 | 点卡片 | E2E | `desktop/events-detail.png` |
| 批量选择与删除 | `POST /api/events/bulk` | 可用 | 勾选 | API | — |
| 实时推送新事件 | `GET /api/events/stream`（SSE） | 可用 | 自动连接；新事件先提示「N 条新事件」，点击后合并到列表 | E2E | — |
| 事件→回放→返回原列表 | `evctx.js`（sessionStorage） | 可用 | 详情「去回放此刻」；返回用「返回事件」或浏览器返回 | E2E（LAB 1440/390/320）+ 生产 BEFORE/AFTER | `AFTER/*/events-returned*.png` |
| 返回后保留筛选、已加载页与滚动位置 | 同上 | 可用 | 返回时重取已加载页后按事件锚点恢复位置 | E2E + 生产 AFTER | 同上 |
| 快速筛选与 SSE 有界队列 | `GET /api/events`、`/api/events/stream` | 可用 | 最后一次筛选生效；新事件最多排队 50 条，遵循小时筛选 | E2E（LAB） | — |
| 返回上下文隐私边界 | `evctx.js`（sessionStorage，v2） | 可用 | 账号绑定、30 分钟有效；不持久保存搜索词与人物名；登出/401/切换账号清除 | E2E（LAB） | — |
| 事件短片自动生成（移动 / AI 目标 / 规则事件） | `internal/runtime/clipcapture.go`、`internal/recorder/clip.go`、`clip_status`/`clip_*` 字段 | 可用 | 事件发生即从同一镜头原始录像段或预缓冲环生成短片；空闲无事件不落盘，不改变原始录像规则与原生最高画质 | 单测 + 真实媒体 6 项 PASS + 生产验证 | `production/desktop/events*.png` |
| 事件卡片短片优先状态 | `GET /api/events`（`clip_state`、`clip_duration_ms`、`clip_status`） | 可用 | 卡片优先显示「短片可播放 · 0:15」，无原始录像时显示「原始录像未保留」；状态含生成中 / 可播放（节选）/ 失败可重试 / 无可用原始素材 / 未开启录像 / 文件缺失 | E2E（LAB 69/69）+ 生产 BEFORE/AFTER | `production/desktop/events*.png`、`LAB/event-clip-detail-desktop.png` |
| 点击事件卡片直接播放短片 | `GET /api/events/{id}/clip`（Range / `?codec=h264&h=720` 兼容转码） | 可用 | 事件详情直接显示短片播放器；浏览器不支持 HEVC/Opus 时按需转码 H.264 兼容播放，源短片与原始录像不变 | E2E（LAB）+ 生产验证 | `LAB/event-clip-detail-desktop.png` |
| 短片生成中自动刷新 / 失败重试 / 补齐短片 | `POST /api/events/{id}/clip`、`clip_status` | 可用 | 详情串行轮询直到可播放并原地替换为播放器（不关闭重开弹窗，KJ-R42-008）；失败可重试；历史事件按原始录像段重新生成（带 `.mp4` 临时文件与 `-f mp4`，KJ-R42-003） | 单测 + 真实 ffmpeg 回填（LAB）+ E2E | `LAB/event-clip-detail-desktop.png` |
| 事件页短片状态汇总条与 `clip_state` 过滤 | `GET /api/events`（`clip_summary`、`clip_state`） | 可用 | 顶部状态条：可播放 / 生成中 / 可恢复失败 / 无可用源素材或策略阻止 / 当前筛选命中总数；点击按状态过滤，再点取消；数字随现有筛选变化，窄屏单行横向滚动 | E2E（LAB 32/32）+ 生产 AFTER | `production/desktop/events*.png` |
| 卡片一状态一动作 | 同上（`clip_state`、`clip_duration_ms`、`raw_status`） | 可用 | 每卡只显示一个主状态与主动作：可播放/播放短片、正在生成/查看进度、生成失败可重试/重试此事件、当前无法恢复/查看原因（有原始录像时给「跳转原始录像」）、未生成短片/查看详情 | E2E（LAB）+ 生产 AFTER | `production/desktop/events*.png` |
| 缩略图缺失占位（KJ-UI-R21-001） | 前端占位 | 可用 | 无缩略图时显示事件类型、镜头名、时间、短片状态，深浅主题与 390/320 可读，不遮挡状态徽标 | E2E（LAB 1440/390/320） | `LAB/events-390-light.png` |
| 事件详情原地重试与防重复提交 | `POST /api/events/{id}/clip`（409 `clip_retry_in_progress`/`clip_blocked`/`clip_no_source`、502 `clip_cut_failed`） | 可用 | 重试不关闭不重开弹窗，按钮「正在重试…」防连点，串行轮询后原地替换为播放器；失败保留事件 ID、请求时间、后端状态与「再次重试」；无源给出说明 | E2E（LAB 32/32） | `LAB/events-*.png` |
| 事件分组展开成员与逐个播放 | `GET /api/events`（成员 ID、各自状态） | 可用 | 分组保持紧凑；头部显示已加载 N 条与可播放/生成中/部分计数；展开后每个成员独立入口、可逐个播放 | E2E（LAB） | `LAB/events-*.png` |
| 有切片 / 待补齐筛选（服务端完整分页） | `GET /api/events?clip=…` | 可用 | 「有切片」按真实可用短片状态过滤；新增「待补齐」；默认不隐藏任何事件 | E2E（LAB） | — |
| 事件短片存储统计与策略 | `/api/settings`（`event_clip_enabled/pre/post`）、`/api/storage`（`clips`）、`GET /api/maintenance/clips/inventory` | 可用 | 设置 → 录像与存储「事件短片」卡片：开关、前录 0–15 秒、收尾 5–30 秒；占用改为真实文件核实「已核实短片占用 X（N 个；仍有 M 条未核实）」，缺失/未知/生成中/失败/策略阻止分别列出（KJ-R42-007） | E2E（LAB） | `LAB/settings-storage-desktop.png` |
| 事件原始录像范围（raw_status / coverage） | `GET /api/events`（`raw_status`、`raw_coverage_ms`） | 可用 | 事件详情「原始录像（事件本体）」显示可用/部分/写入中/无；短片与原始录像分别显示 | E2E（LAB） | `LAB/events-*.png` |
| 本次录像范围（策略窗口 vs 实际覆盖） | `GET /api/events/{id}`（`coverage`、`first_seen_ms`、`last_confirm_ms`、`policy_pre_ms`、`policy_post_ms`） | 可用 | 事件详情「本次录像范围」：要求窗口、完整/部分/写入中/无/未知、缺失区间、段数、前录/收尾秒数；有已保存前录时提供「从已保存的前录开始」；历史事件显示「历史策略窗口未知」 | E2E（LAB） | `LAB/event-detail-desktop.png` |
| 可用区间与截断提示 | 同上（`coverage.first_available_ms`、`available_spans`、`missing_truncated`） | 可用 | 可用区间前 3 段；缺失区间最多显示前 8 处并注明截断；无对应录像时隐藏「去回放此刻」 | E2E（LAB） | `LAB/event-detail-desktop.png` |
| 事件默认回放定位（KJ-R74-007） | `GET /api/events`、`GET /api/events/{id}`（`coverage.available_spans`、`policy_pre_ms`、`pre_saved_*`、`pre_state`、`anchor_quality`；v0.37.5 已有字段，无接口变更）；`eventnav.js` `defaultReplayInfo` / `bodyJumpInfo` / `preJumpInfo` / `cardReplayAction` | 可用 | 卡片「回放」与详情「去回放此刻」落到事件本体内首个已保存时刻；仅前录时显式显示「前录回放」/「从已保存的前录播放」；无可用区间不跳转（卡片打开详情）；零时长事件在保存区间覆盖点位时保留入口 | LAB（合成；生产未验证） | — |
| 短片尾缺口标注与完整事件引导（v0.37.7） | `GET /api/events/{id}` 的 `clip_actual_from_ms` / `clip_actual_to_ms` / `end_ms` / `raw_status` / `raw_media_state` / `coverage.available_spans` / `coverage.status` / `coverage.required_*`（v0.37.6 已有字段，无接口变更）；`eventnav.js` `clipTailInfo` / `clipTailHint` / `clipTailSeconds` / `bodyCoverageProven`；`bodyJumpInfo` / `covPlayable` 保持 v0.37.6 | 可用 | 事件详情媒体提示显示一次「短片到 HH:MM:SS，比事件结束早 N 秒」（生产样本 3.33 秒）；短片信息行与「事件短片」行只保留秒级实际覆盖；仅在原始录像 API 证明覆盖整个事件且既有跳转目标为事件起点时提示：原始录像覆盖整个事件，点「去回放此刻」查看。写入中/未知/部分/缺失/未保留/过期或区间有空洞时不承诺完整也不说丢录像；不新增按钮 | 可用（本地候选；生产未验证） | Node `eventnav_test.mjs` 22/22 + 全量 166/166；静态门禁 0 问题；LAB/生产验收 NOT RUN | — |
| 运动质量筛选补全（v0.37.7） | `GET /api/events?motion_quality=…`（后端已支持任意 CSV，无接口变更）；`util.js` `MOTION_QUALITY_LABEL` | 可用 | 事件页「运动质量」筛选补齐小面积噪声（`low_area_noise`）、疑似静态/重复画面（`static_suspect`）、待复核（`needs_review`），复用现有标签 | 可用（本地候选；生产未验证） | 同上 | — |

### 4.6 相机 `#/cameras`

| 功能 | 后端 | 状态 | 入口 | 验证 | 截图 |
| --- | --- | --- | --- | --- | --- |
| 设备与镜头列表 | `GET /api/cameras` | 可用 | 页面 | E2E | `desktop/cameras.png` |
| 新增/编辑/删除 | `POST/PUT/DELETE /api/cameras` | 可用 | 卡片菜单 | E2E | `desktop/cameras-edit.png` |
| 每镜头检测/录像/画质覆盖 | `PUT /api/cameras/{id}` | 可用 | 编辑弹窗 | E2E | 同上 |
| PTZ（方向、预设、变焦） | `/api/ptz/*` | 可用 | 双镜头卡片 | E2E | — |
| 米家设备导入/扫码登录 | `/api/xiaomi/*` | 可用 | 添加设备 | E2E | `desktop/settings-xiaomi.png` |
| 摄像头内嵌预览 | `GET /api/live/{lens}` | 可用 | 卡片内 | E2E | `desktop/cameras.png` |
| 每镜头录像模式（跟随全局/连续/移动/AI 目标） | `PATCH /api/lenses/{id}`（`record_mode`）、`GET /api/cameras`（`record_modes`） | 可用 | 镜头卡片下拉框 | E2E（LAB）+ 生产 | `production/after/desktop/cameras.png` |
| 每镜头 AI 目标录像规则（公共/自定义：人/车辆/动物、前 0–30 秒、后 5–60 秒、回退开关、恢复公共规则） | `GET/PUT /api/lenses/{id}/record-policy`、`GET /api/cameras`（`record_policies`） | 可用 | 镜头卡片规则摘要行 +「调整规则」弹窗（继承/自定义、类别、前后秒数、回退、保存/取消/恢复公共） | E2E（LAB 84 项）+ 真实模型 LAB 47 项 | `LAB/cameras-policy-lines-desktop.png`、`LAB/policy-editor-*.png` |
| 录像状态与最近触发 | `GET /api/cameras`（`recorders`、`ai`、`record_modes`、`record_policies`）、`GET /api/cameras/health` | 可用 | 镜头卡片状态徽标（预缓冲/等待起始帧/目标触发录制/收尾中/故障回退/检测不可用/AI 不可用/按计划暂停/未录像/目标未录成）与最近确认类别/时间，每 5 秒刷新 | E2E（LAB）+ 真实模型 LAB | `LAB/cameras-*.png` |
| 每镜头录像画质状态（最高原始已验证 / 原始源（最高未验证） / 未达最高 / 未录制）与画质说明 | `GET /api/cameras`（`record_quality`、`recorders`）、`PATCH /api/cameras/{id}`（host/source）、`PATCH /api/lenses/{id}`（预览档位） | 可用 | 镜头卡片画质行（编码、分辨率、帧率、视频码率）+「画质说明」弹窗（请求档位/实际媒体/取流来源/原因；RTSP 相机提供「编辑 RTSP 地址」） | E2E（LAB 102 项）+ 真实 RTSP 媒体 LAB | `LAB/cameras-quality-*.png`、`LAB/quality-modal-*.png` |
| 当前原生源与最近实际录像 | `GET /api/cameras`（`recorders.src_*`、`record_quality.saved_*`） | 可用 | 镜头卡片画质行与「画质说明」：当前原生源（来自真实帧/预缓冲环的编码、分辨率、帧率、码率、最近观察时间）与最近实际录像（时长、分辨率、时间），本代尚未写段显示「尚无本次会话实际录像」 | E2E（LAB）+ 生产 | `production/after/desktop/cameras.png` |
| 原生源停止状态 | 同上（`src_last_ms` 超过 15 秒） | 可用 | 画质行显示「录像：原生源已停止」；「画质说明」显示最高原生能力与观察时间 | E2E（LAB） | `LAB/cameras-desktop.png` |
| 双镜头摄像机单会话取流（米家 App 可同时观看） | `internal/source/misssource`（`StartMedia("both")`：`videoquality`+`videoquality2`，按包头 `0x1400000` 分流；单会话） | 可用 | 自动（无需操作；Kanjia 只占 1 个会话槽位，释放给米家 App） | 单测 + 生产验收（v0.36.55） | — |

### 4.7 运维 `#/settings?sec=ops`（旧 `#/ops` 自动跳转）

> Round 70 起运维并入设置：`#/ops` 与 `#/settings?sec=ops` 打开同一个运维分区（媒体 / 磁盘 / 审计三个 Tab）。

| 功能 | 后端 | 状态 | 入口 | 验证 | 截图 |
| --- | --- | --- | --- | --- | --- |
| 审计日志 | `GET /api/audit` | 可用 | 标签页 | E2E | `desktop/ops-audit.png` |
| 磁盘与挂载 | `GET /api/system/disks` | 可用 | 标签页 | E2E | `desktop/ops-disks.png` |
| 媒体健康（每镜头写入/关键帧/观看者） | `GET /api/cameras/health` | 可用 | 运维→媒体 Tab | E2E（Round 70） | `runs/r70/verify/shots/*-settings-ops.png` |

### 4.8 设置 `#/settings`

| 分区 | 关键能力 | 后端 | 状态 | 验证 | 截图 |
| --- | --- | --- | --- | --- | --- |
| 录像与存储 | 分段时长、保留、存储路径、音频开关、录像模式（连续/移动/AI 目标）、公共 AI 目标规则（全局连续时也可展开编辑，显示当前已开启目标录像 N 路 + 已配置未开启 M 路、公共/自定义规则路数，按镜头调整到相机页）、AI 故障回退开关与状态；过去 24 小时已闭合录像（整文件字节 + 窗口内估计）、逐镜头有效覆盖/无保存时长/平均码率/写入中段/画质分布与质量徽标；空闲待命镜头显示「正常待命，暂无写入」，「到相机页」定位并展开对应镜头；查询失败显示统计失败 | `/api/settings`、`/api/storage`、`/api/ai/status`、`/api/cameras`（`record_quality`、`recorders`） | 可用 | E2E（LAB）+ 生产 | `desktop/settings-rec.png` |
| 存储解释面板 | `GET /api/storage`（`recording_enabled`、`estimate_continuous_24h_bytes`、`lenses[].mode_state/health/latest`） | 可用 | 镜头卡三层信息（当前原生源 / 最近实际录像 / 最近保留的录像索引）、健康状态、24 小时画质分布条、已开启/未开启录像分组、假设 24 小时连续录制估算（非实测）、「查看已保存录像」直达回放 | E2E（LAB） | `LAB/settings-storage-desktop.png` |
| 运动检测 | 灵敏度、排除区、实时分数 | `/api/motion/*` | 可用 | E2E | `desktop/settings-motion.png` |
| 计划与保留 | 时间段计划、动静模式 | `/api/schedules` | 可用 | E2E | `desktop/settings-plan.png` |
| AI 检测 | 模型、阈值、类别 | `/api/ai/*` | 可用 | E2E | `desktop/settings-ai.png` |
| 人脸识别 | 人物库、候选确认、回扫、模型身份、历史资料一致性只读检查（已检查/一致/需复核/来源未知计数，不自动修改） | `/api/faces/*`（含 `GET /api/faces/consistency`） | 可用 | E2E（LAB）+ 生产 | `desktop/settings-face.png` |
| 播放与码流 | 档位、WebRTC、共享转码（默认关） | `/api/config` | 可用 | E2E | `desktop/settings-stream.png` |
| RTSP 取流 | 对外 RTSP 端口与鉴权 | `/api/rtsp/*` | 可用 | E2E | `desktop/settings-rtsp.png` |
| 通知与 MQTT | ntfy/Telegram/MQTT、密钥 | `/api/hooks/*` | 可用 | E2E | `desktop/settings-hook.png` |
| 共享与接入 | 只读看板链接 | `/api/share/*` | 可用 | E2E | `desktop/settings-share.png` |
| 备份与诊断 | 备份/恢复/对账/切片补齐/巡检/**告警**/日志 | `/api/backup/*`、`/api/alerts`、`/api/logs` | 可用（本轮把告警提到首位并补历史） | E2E | `desktop/settings-maint.png` |
| 小米账号 | 登录态、设备同步 | `/api/xiaomi/*` | 可用 | E2E | `desktop/settings-xiaomi.png` |
| 账号与安全 | 改密码、API 密钥 | `/api/auth/*`、`/api/keys` | 可用 | E2E | `desktop/settings-acct.png` |
| 关于 | 版本、构建、更新检查 | `/api/version`、`/api/health` | 可用 | E2E | `desktop/settings-about.png` |

### 4.9 分享页 `/share.html`

| 功能 | 后端 | 状态 | 入口 | 验证 | 截图 |
| --- | --- | --- | --- | --- | --- |
| 只读看板（token 链接） | `GET /api/share/{token}` | 可用 | 设置→共享与接入生成 | API | — |

## 5. 已实现但界面上没有入口的接口

| 接口 | 能力 | 判断 | 处理 |
| --- | --- | --- | --- |
| `GET /api/cameras/health` | 每镜头写入/关键帧/观看者/掉线时长 | 运维需要，但概览只用了摘要 | 建议并入运维页做「媒体」标签（KJ-UI-R12-020，已修） |
| `GET /api/timeline` | 事件+录像合并时间线 | 回放页自己算，接口无人用 | 观察；重复实现，登记不删 |
| `GET /api/faces/clusters` | 未命名人脸聚类 | 人脸流程里有候选确认，聚类视图未做 | 待设计 |
| `GET /api/schedules/now` | 当前生效的计划 | 界面用整表推断 | 可并入相机详情 |
| `GET /api/events/stats` | 事件统计 | 概览已用（柱状图） | 已用，移出本表 |
| `GET /api/events/stream` | SSE 实时事件 | 事件页只有手动刷新 | 本轮接入（KJ-UI-R12-019，已修） |
| `GET /api/webrtc/viewers` | 当前 WebRTC 观看者 | 诊断用 | 并入运维媒体标签 |
| `POST /api/faces/files/reconcile` | 人脸文件与索引对账 | 维护动作 | 并入设置→备份与诊断 |
| `POST /api/faces/scan/pause\|resume\|cancel` | 回扫控制 | 界面用动态模板调用 | 已用，移出本表 |

## 6. 重复入口与冗余信息

| 现象 | 位置 | 建议 |
| --- | --- | --- |
| 同一镜头的「占用/段数/最新」在概览、设置→录像、设置→备份三处各画一遍 | 概览存储面板、`settings.js` 录像表、巡检表 | 保留概览 + 巡检，设置里的表改为「只读摘要 + 跳转」 |
| 「调整」按钮与侧栏导航都能进存储设置 | 概览存储面板 | 保留（就近入口合理） |
| 相机卡片内嵌实时画面，与实时页同源 | `cameras.js` | 保留（用于对焦/PTZ），但限制为单画面并按需加载 |
| 运维页只有审计与磁盘两个标签，媒体诊断散落在概览 | `ops.js` | 合并为「审计 / 磁盘 / 媒体」三标签 |

## 7. 移动端

| 页面 | 状态 | 说明 |
| --- | --- | --- |
| 概览 | 可用 | 首屏即录像健康表；320 px 仍有 12 px 溢出（KJ-UI-R13-014） |
| 实时 | 可用 | 单列宫格；徽标按解码状态 |
| 回放 | 可用 | 主控 + 「更多」；时间轴与播放键同屏 |
| 事件 | 可用（待收口） | 卡片列表；筛选仍占首屏（KJ-UI-R13-011） |
| 相机 | 可用 | 紧凑卡片；缩略图限高，不再默认起播放器 |
| 设置 | 可用 | 五组标题 + 分区列表；表格只在容器内横向滚动 |
| 运维 | 可用 | 三个标签：审计日志 / 媒体状态 / 磁盘 |
| 导航 | 5 + 更多 | 底部：概览/实时/回放/事件/更多；其余进「更多」面板 |

## 8. Round 13 实际修改

| 问题 | 修改 | 截图 |
| --- | --- | --- |
| KJ-UI-R13-001 手机 549 px 宽 | 表格最小宽度只作用于 `.table-wrap`，窄屏隐藏次要列 | `ui-production-after/mobile/settings.png` |
| KJ-UI-R13-002 浮层遮挡底部导航 | 浮层到底部右侧，手机上移到标签栏上方 | `ui-production-after/mobile/live-grid.png` |
| KJ-UI-R13-003 相机页一个播放器占满屏 | 缩略图 `max-height:200px`、`grid-3` 用 `auto-fill` | `ui-production-after/desktop/cameras.png` |
| KJ-UI-R13-004 关于页版本 `[object Object]` | 读 `version.Info` 的 `version`/`commit`；运行时长改小时+分 | `ui-production-after/desktop/settings-about.png` |
| KJ-UI-R13-005 控制栏挤掉时间轴 | 主控常驻 + 低频进「更多」；手机默认收起 | `ui-production-after/desktop/playback.png`、`ui-states/desktop/playback-more-open.png` |
| KJ-UI-R13-006 0×0 黑画面显示「直播」 | 徽标按 `videoWidth`/`readyState` 推导五种状态 | `ui-lab-after2/mobile/live-grid.png` |
| KJ-UI-R13-007 底部 8 个入口 | 5 个主入口 + 「更多」面板，路由不变 | `ui-production-after/mobile/overview.png`、`ui-states/mobile/more-sheet.png` |
| KJ-UI-R13-009 概览六张卡片 | 3 张卡片 + 录像健康表上移 + 系统状态下沉 | `ui-production-after/desktop/overview.png` |
| KJ-UI-R13-010 设置说「即时保存」 | 文案改成「点该区右下角保存」；13 分区按五组加标题 | `ui-production-after/desktop/settings-rec.png` |
| KJ-UI-R13-012 导出无进度无取消 | 弹窗写范围/段数/大小；导出中显示已接收并可取消 | `ui-states/desktop/export-plan.png`、`export-progress.png` |
| KJ-R12-003 空音轨 | `recorder.Options.AudioFor` 按来源决定是否声明音轨 | — |
| KJ-UI-R13-015 回放 320 px 溢出 | `.pb*{min-width:0}`、日期条自滚动（`2f49e11`，待发布） | `ui-lab-after2` + `runs/r13/narrow_check.py` |

## 9. 缺失与待设计

| 项 | 状态 | 说明 |
| --- | --- | --- |
| 事件页手机筛选收口 | 待设计（011） | 常用筛选留首屏，其余进统一入口并显示已选条件 |
| 相机管理紧凑化 | 已做（Round 17） | 设备行 + 按需详情；设备增删改的真实操作待 LAB 验证 |
| 多镜头并入回放模式 | 已做（Round 17） | 两页共用单镜头/多镜头切换；一级入口按“先立后破”暂留 |
| 概览/多镜头 320 px 12 px | OPEN（014） | 已定位到卡片宽度，根因未定 |
| RTSP 音频接入 | 未实现（KJ-R12-002） | 取流带 `-an`；设置页已注明只取画面 |
| 主辅码流 | 未实现 | 独立专项，下一轮以后 |
| 共享转码开关 | 实验（默认关） | 设置→播放与码流可见；共享音频端到端未验证 |
| 告警当前/历史 | 可用 | 概览摘要 + 运维待收口；设置→维护保留通知配置 |
| 31 处硬编码颜色 | OPEN（013） | 时间轴画布必要，其余随视觉收口增量处理 |
| 移动端原生手势 | 待设计 | 不擅自加 |

## 10. 截图索引

完整索引见 `runs/r12/ui/screenshot-index.json`；总览图见 `runs/r12/ui/overview-*.png`。
截图不入库，按需打包（`runs/r12/ui-<版本>.zip`），对外交付前统一脱敏。

## 本轮新增号码（与 AUDIT-ROUND-12 对齐）

| ID | 问题 | 状态 |
|---|---|---|
| KJ-UI-R12-014 | /api/preview 一直 401（缓存击穿参数与令牌同名） | 已修 |
| KJ-UI-R12-015 | 新账号首次登录后处处 403，没有改密表单 | 已修 |
| KJ-UI-R12-016 | 告警卡埋在维护页第 5 位 | 已修 |
| KJ-UI-R12-017 | 告警历史（已恢复）无入口 | 已修 |
| KJ-UI-R12-018 | 导出没有进度与取消 | 未修 |
| KJ-UI-R12-019 | 事件页只能手动刷新 | 已修（SSE） |
| KJ-UI-R12-020 | 媒体健康没有入口 | 已修（运维·媒体状态） |

## Round 14 变更（生产 v0.36.14）

| 页面 | 功能 | 变化 | 状态 |
|---|---|---|---|
| 概览 | 录像健康 | 提到首屏，作为唯一录像判断入口；采样帧/丢帧下沉到运维 | 可用（E2E） |
| 概览 | 系统状态 | 收进折叠区，附版本与运行时长 | 可用（E2E） |
| 事件 | 更多筛选 | 搜索/人物/镜头/状态折叠，摘要显示已设条件数 | 可用（E2E） |
| 事件 | 密度图 | 折叠，桌面默认展开 | 可用（E2E） |
| 多镜头 | 空态 | 无录像镜头显示「没有录像」 | 可用（E2E） |
| 回放 | 导出 | 浏览器原生下载，取消由下载栏接管 | 可用（API + LAB E2E） |
| 回放 | 窄屏布局 | 390/320 不再横向溢出，镜头条自身滚动 | 可用（生产实测 0 px） |
| 全局 | 后台播放提示条 | 预留高度，不再遮挡 | 可用（E2E） |
| 设置 | 音频开关 | 增加「RTSP 只取画面」说明；RTSP 音频已实现，说明改为能力相关 | 可用（LAB 验证） |

## Round 26 变更（v0.36.30）

| 功能 | 后端 | 前端入口 | 状态 | 截图 |
|---|---|---|---|---|
| 镜头录像状态 | `/api/cameras/health` 的 `report.cameras[].lenses[]` | 相机 / 概览 / 运维-媒体共用 `lensstate.js` | 可用（生产 E2E） | `production/*/cameras*.png`、`ops-media.png` |
| 旧人脸特征语义 | `/api/faces/status` 新增 `faces_usable` | 设置-人脸 `modelText()` | 可用（生产 E2E） | `production/desktop/settings-face.png` |
| 页面渲染冒烟 | 无（测试工具） | 无用户入口 | 仅内部 | `evidence/page-smoke-prod.json` |
| 概览事件总数 | `/api/events` 服务端 `total` | 概览卡片 | 可用（去掉「+」） | `production/desktop/overview.png` |
| 检测输入链路 | 解码 960 画布 → 模型 640 | 设置-AI 显示运行时与阈值 | 记录，默认不变 | `production/desktop/settings-ai.png` |
| 运动裁剪 | `ai.tiles`（默认 0） | 无用户入口 | 实验 | `laboratory/lab-cameras-lensstate.png` 说明 |

## Round 25 变更（v0.36.28）

| 功能 | 后端 | 前端入口 | 状态 | 截图 |
|---|---|---|---|---|
| 小目标二次检测 | `ai.tiles`、`detectTiledSecondLook` | 无（配置项，默认关） | 已实现，默认关闭 | — |
| 告警未处理数 | `/api/alerts` 的 `open`/`count` | 设置·维护·告警列表 | 已修正 | settings |

## Round 24 变更（v0.36.27）

| 功能 | 后端 | 前端入口 | 状态 |
|---|---|---|---|
| 概览人数统计 | `GET /api/events?type=person&limit=1`、`?lens=<id>` | 概览「今日事件」卡片、镜头表格 | 已发布 |
| 检测真实样本回归 | `internal/runtime/ai_detect_real_test.go` | 无（CI/本地测试） | 已合入 |
| 镜像云端构建 | `.github/workflows/image.yml`（BuildKit 导出器） | 无（发布流程） | 已合入 |

## Round 23 变更（v0.36.26）

| 功能 | 后端 | 前端入口 | 状态 |
|---|---|---|---|
| 切换页面即释放实时流 | 无（前端停止 + 服务端租约兜底） | `#/live` 卸载 | 已发布 |
| 观看租约（冻结/被杀/休眠标签页） | `POST/DELETE /api/live/lease`，媒体 `?lease=` | 自动续约，无界面 | 已发布 |
| 事件归因：一次出现一条事件 | `internal/runtime/ai.go` 合并规则 | 事件列表 | 已发布（回放验收 12 场景） |
| 事件页/设置页加载 | 无（连接预算释放后自然恢复） | 事件、设置 | 已发布 |


## Round 22 变更（v0.36.25）

| 功能 | 后端 | 前端入口 | 状态 | 截图 |
| --- | --- | --- | --- | --- |
| 离开实时页自动释放 | 无需新接口；`handlers_live.go` 既有 15 s 写超时兜底 | 实时页卸载时 `pool.park(30000)`；`streams.js` 到点 `stopOne` | 已发布（v0.36.25） | `interaction-states/*`、`laboratory/lab-pill-countdown.png` |
| 后台倒计时 | — | 全局胶囊 `后台 N 路 · S 秒后释放`，每秒刷新 | 已发布 | 同上 |
| 接口压力让位 | — | `api.js` 的 `pressure()` → 非实时页 `pool.stopAll()` | 已发布 | 无独立截图（行为型） |
| 事件归属按目标合并 | `internal/runtime/ai.go` 的 `extendOpen` / `eventTracks` | 无（事件列表语义） | 已发布 | 事件列表沿用上一轮 |
| 实时页文案 | — | 副标题改为「离开本页最多保留 30 秒后自动释放」 | 已发布 | `desktop/live-grid.png` |


## Round 21 变更（v0.36.24）

| 功能 | 后端 | 前端入口 | 状态 | 截图 |
| --- | --- | --- | --- | --- |
| 计划内重启可见 | `/api/health.last_restart`、系统信息 | 概览·已运行下方一行 | 已发布（v0.36.23/24） | `laboratory/lab-restart-note.png`（LAB） |
| 停机时长固定 | 启动时计算一次 | 同上 | 已发布（v0.36.24） | 同上 |
| 运维页真实标签截图 | 无（采集脚本修正） | 运维·审计/磁盘/媒体 | 已修正 | `desktop/ops-audit|disks|media.png` |
| 事件页缩略图占位 | 无改动 | 事件卡片 | OPEN（KJ-UI-R21-001） | `desktop/events.png`（not-ready） |
| 截图 ready 门禁 | 无（打包器） | — | 已应用 | 索引 `ready_gate` |
| 仓库与 CI | GitHub Actions | — | 迁移完成 | `docs/CI-ROUND-21.md` |

## Round 20 变更（v0.36.22）

| 功能 | 入口 | 前端入口 | 状态 | 截图 |
| --- | --- | --- | --- | --- |
| 实时墙多路同屏：H.264 走一条多路复用 WebSocket（最多 16 路），整页共用一条连接；HEVC/无 MSE 回退 HTTP 四路预算；离线（stalled）相机不占名额并显示「离线」 | `/live` 工具栏布局与选择器 | `views/live.js` `mediaBudget`、`syncStreams`；`streams.js` `MuxPlayer`；`livews.js` `MuxHub` | 已发布、已部署、生产确认（v0.36.56） | `production/after/desktop/live-grid.png` |
| 离开页面的镜头断开连接 | 切换布局/页签/单画面 | `views/live.js` `mountTiles` 清理非本页条目 | 已发布、已部署（单画面 `videos: 1`） | `production/after/desktop/live-grid.png` |
| 页内接口恢复可用 | 任意页面 | 同上（不再占满同源六条连接） | 已发布、已部署（60 s 超时 → 8.9–12.8 ms） | `production/after/desktop/overview.png` |
| 统一交付脱敏 | 交付包 | `scripts/tools/mask_shots.py` | 已用（50/53 行校验，`noop` 标注） | 全部 |

未变：布局 1/2/4/6/9/16、选择器、分页、相机紧凑列表、回放/同步切换、诊断开关。

## Round 19 变更（v0.36.21）

| 能力 | 后端 | 前端入口 | 状态 | 截图 |
| --- | --- | --- | --- | --- |
| 实时壁选择任意已启用镜头 | `/api/cameras`（含未录像镜头） | 实时页 → 选择镜头（按设备分组、双镜头分开、全选/清空、只看正在录像） | 可用 | after/desktop/live-grid、interaction-states/desktop-live-picker |
| 自动宫格 1/2/4/6/9/16 + 分页 | 无（纯前端布局） | 实时页 → 布局选择、页码箭头 | 可用 | after/desktop/live-6、interaction-states/desktop-live-page2 |
| 布局/已选镜头/页码记忆 | `localStorage: kanjia_live_layout|sel|page` | 刷新后自动恢复，丢弃已删除镜头 | 可用 | LAB wall-report.json |
| 每格状态说真话 | 帧进度与 `videoWidth` | 实时页标题（直播/缓冲/重连/离线） | 可用 | after/desktop/live-grid |
| 仪表数字收进诊断 | 同上 | 实时页 → 诊断开关 | 可用 | after/desktop/live-diag |
| 纯视频 RTSP 源能出画面 | `rtspsource.ffmpegArgs(codec, hasAudio)` | 无需用户操作 | 修复（KJ-R18-001） | LAB live-probe.json |
| 备份轮转不会删光 | `scripts/tools/rotate_backups.py` | 运维脚本，不进界面 | 修复（KJ-R18-004） | 16 条回归用例 |

已知未修（v0.36.56 已修）：6 路同时播放会占满页面同源 HTTP/1.1 连接（KJ-UI-R19-002），页面内 `fetch` 会等不到响应，服务端本身正常。修法是把 H.264 实时流改走一条多路复用 WebSocket（`/api/live/ws`，最多 16 路），见「实时墙多路同屏」一行；HEVC 与无 MSE 浏览器仍走 HTTP 四路预算。

## Round 18 变更（v0.36.20）

| 功能 | 后端 / API | 前端入口 | 状态 | 截图 |
|---|---|---|---|---|
| 相机列表只报一个录像状态 | `GET /api/cameras/health`（`last_video_ms`） | 相机页摘要 + 镜头 chip | 已发布 / 已部署 | `production/after/desktop/cameras.png` |
| 状态未知 | 同上（健康接口失败） | 相机页 | 已发布 | 索引 `state=health-unavailable` |
| 截图脱敏（工程能力） | — | 采集脚本 | 已修复 | 索引 `mask_verify` 字段 |
| B 层录制时间轴验收 | `internal/recorder` | — | 测试通过 | `runs/r18/blayer/` |

## Round 17 变更（v0.36.19）

本轮做减法与合流：相机页从大卡片改成紧凑设备行，实时页技术计数下沉，回放与多镜头共用一套模式切换。

| 功能 | 后端 | 界面入口 | 状态 | 等级 | 说明 |
| --- | --- | --- | --- | --- | --- |
| 紧凑设备行 | `GET /api/cameras`、`/api/cameras/health` | 相机页默认视图 | 可用 | E2E（LAB）+ 生产截图 | 每行：缩略图、名称+连接徽标、`型号 · N 镜头 · M 路在录像`、每路录像健康标签、启用/查看/编辑/展开/删除 |
| 设备详情按需展开 | 同上 | 行内「展开」 | 可用 | E2E（LAB 可见性判定） | 折叠时镜头开关不可见；展开后出现镜头级配置、相机级运动/AI、诊断折叠区 |
| 录像健康标签 | `/api/cameras/health` 的 `last_video_ms` | 每路镜头 chip | 可用 | E2E | 已停用 / 未录像 / 等待画面 / 录像中（≤45 s）/ 停写 |
| 缩略图懒加载 | `GET /api/preview?lens=…` | 行首 72×54（手机 56×42） | 可用 | 静态 | 取首个启用镜头；失败回退图标；不做多路实时转码 |
| 实时页诊断开关 | 无（前端） | 实时页工具栏「诊断」 | 可用 | E2E（LAB 开/关两态 + 生产截图） | 订阅/字节/丢帧/协议默认隐藏，`localStorage` 记忆，关闭时清空 |
| 回放/多镜头模式切换 | 无（前端路由） | 两页页头分段控件 | 可用 | E2E（LAB 双向跳转）+ 生产截图 | `#/playback?day=` ↔ `#/sync?day=`，深链接与书签不变 |
| 音轨锚点判定 | `internal/recorder` | 无（自动） | 仅内部 | 单测 | 5 s → 30 s 窗口；段末记录 `offset_ms`，只报告不修正 |
| 覆盖率逐镜头 | `cmd/kjcover` | 无（运维工具） | 仅高级 | API | 每镜头分别给出计入秒数、短空洞、部署重启、索引滞后 |
| 设备增删改真实操作 | 既有接口 | 相机页 | 待验证 | 未验证 | 生产只读；LAB 写入流程未走 |
| 事件详情抽屉 | 无新增 | 事件页 | 待设计 | 未验证 | 现为弹层，返回保留筛选/滚动未做 |
| 可访问性扫描 | 无 | 全站 | 未实现 | 未验证 | 本轮未装 axe |

## Round 16 变更（v0.36.18）

本轮只做“界面不再替系统说谎”这一类，减法与收拢登记为下轮。

| 功能 | 后端 | 界面入口 | 状态 | 等级 | 说明 |
| --- | --- | --- | --- | --- | --- |
| 实时徽标 | `getVideoPlaybackQuality` + `currentTime`（前端） | 实时页每格左上角 | 可用 | E2E | 必须有新帧或 `currentTime` 前进 >50 ms 才显示「直播」；否则「缓冲中」/「重连中」 |
| 实时页脚尺寸 | 同上 | 每格页脚 | 可用 | E2E | 尺寸与徽标读同一元素，不再出现「直播 + 0×0」 |
| 预览未就绪 | `GET /api/preview` 503 + `Retry-After: 1` + `preview_not_ready` | 设置 → 检测区域 / 规则预览 | 可用 | API | 前端有界重试 3 次（800/1600/2400 ms） |
| 预览镜头不存在 | 404 | 同上 | 可用 | API | 文案「这个镜头已经不存在，刷新页面再看」 |
| 预览登录过期 | 401 | 同上 | 可用 | API | 文案「登录已过期，请重新登录」，不重试 |
| 孤儿告警收尾 | `sweepOrphanAlerts`，`resolved_note=subject_deleted` | 概览横幅 / 告警页 | 可用 | API | 主体已删除的离线/断录告警在启动时自动结案，历史保留 |
| 录像覆盖判读 | `cmd/kjcover -snapshot-at / -restart-at` | 无（运维工具） | 仅高级 | API | 区分未知尾段、索引滞后、部署重启与真实空洞 |
| 音频落在画面时间轴 | `internal/recorder` 共享时钟判定 | 无（自动） | 仅内部 | E2E | 修复每段 1.3–2.5 s 固定偏移的成因 |
| 同步测试素材 | `medialab.py --sync` | 无（测试） | 仅内部 | E2E | 5 s 周期白角闪 + 2 kHz 短音，离线 1 ms |
| 相机管理减法 | 无新增 | 相机页 | 待设计 | 静态 | 巨卡与长滚动仍在，下轮做紧凑列表 + 按需详情 |
| 回放/多镜头合并 | 无新增 | `#/playback` 与 `#/sync` | 待设计 | 静态 | 保留独立页与深链接，模式选择下轮并入回放 |
| 事件详情抽屉 | 无新增 | 事件页 | 待设计 | 静态 | 现为弹层，返回保留筛选/滚动未做 |
| 可访问性扫描 | 无 | 全站 | 未实现 | 未验证 | 本轮未装 axe，未做 200% 缩放与触控目标实测 |

## Round 15 变更（生产 v0.36.15）

| 页面 | 功能 | 变化 | 状态 |
|---|---|---|---|
| 概览 | 镜头健康（手机 ≤560 px） | 5 列表格改为每路两行卡片：名称/摄像头；连接 + 录像；24 小时事件列在手机上隐藏 | 可用（生产 AFTER 截图，390 px） |
| 顶栏 | 后台播放胶囊 | 从页面底部固定条移到顶栏 `#pillHost`，不再压住控件、事件列表与相机卡片 | 可用（生产 AFTER + 命中测试：重叠 0 px²） |
| 顶栏（≤400 px） | 品牌与右侧信息 | 分两行，320 px 下整页不再横移 | 可用（实验室 8 个路由 `scrollWidth-clientWidth` 全为 0） |
| 设置 → 运动检测 | 预览 | 服务端 425（还没有帧）时 1.2 秒后重试两次，仍失败才提示「没有画面」 | 可用（单测三种语义 + 生产实测 200/404） |

后端配套（界面不新增入口，但改变界面显示的内容）：

| 能力 | 变化 | 界面体现 |
|---|---|---|
| RTSP 录像时间轴 | 每帧按实测间隔写时长，60 秒段不再变成 107 秒 | 回放时长、导出时长、覆盖统计恢复真实 |
| RTSP 音轨 | 声音缓冲 64 → 512 包、视频独立读取，丢包计数并告警 | 设置页音频说明与真实能力一致 |
| `/api/preview` | 区分「还没有帧」（425 + `Retry-After`）与「没有这一路」（404） | 设置页预览不再把空窗期当失败 |

## Round 27 变更（v0.36.32）

| 页面 | 变化 | 状态 | 证据 |
|---|---|---|---|
| 运维 → 媒体 | 未录像镜头显示「未开录像」，不再显示橙色「等待有效视频」；新增「帧 · 最近帧」上游列 | 可用 | 生产 AFTER `desktop/ops-media.png`，`states {off:3, writing:3, waiting:0}` |
| 摄像机 | 健康报表带 `record` 配置位，配置优先于报表 | 可用 | 生产 AFTER `desktop/cameras.png`，`chips_off:3 chips_not_written:0` |
| 设置 → AI | 置信度取 `#aSc`（0.45）、线程取 `#aThr`（2），不再把线程数当置信度 | 可用 | 生产 AFTER `desktop/settings-ai.png` |
| 设置 → 人脸 | 旧特征提示改为「15/15 张参与匹配 · 14 张旧特征未确认来源」，不再说「已隔离」 | 可用 | 生产 AFTER `desktop/settings-face.png` |
| 实时 → PTZ | 只在画面开始播放后才探测一次，失败按镜头缓存 5 分钟；无 PTZ 的镜头返回 `supported:false` 而不是 502 | 可用 | 生产 AFTER + 日志：部署后 2 小时 0 条 PTZ ERROR |
| 概览 | 「近 24 小时事件」去掉遗留的 `+`（数值已是服务端精确总数） | 可用 | 生产 AFTER `desktop/overview.png` |
| 运维 → 媒体 / 概览 / 摄像机 | 三页对「未录像」用同一套词 | 可用 | 同一时刻三页截图 |

后端配套（界面不新增入口，但改变界面显示的内容）：

| 能力 | 变化 | 界面体现 |
|---|---|---|
| `/api/cameras/health` | 每个镜头多一个 `record` 配置位 | 没有镜头配置的页面也能判断「未开录像」 |
| `/api/ai/status` | 新增独立计数器（提交/推理成功失败/兜底次数）与守恒校验；重建镜头后不再报已停检测器 | AI 设置页与排障时看到的是在跑的那个 |
| `ai.supplement_sec` | 低频兜底推理，两趟确认，**默认 0（关闭）** | 默认行为与之前一致 |
| `/api/ptz/{lens}` | 设备拒绝能力时返回 200 + `supported:false` | 不再每个页面访问写一条 ERROR |

## Round 47 变更（v0.36.59）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 概览 | 五态摘要带 | 有画面 / 画面停滞 / 离线 / 状态未知 / 录像策略等待目标，来自同一次 `/api/cameras/health` 快照，点击只筛选镜头列表 | 可用 | 生产 AFTER `desktop/overview-health-desktop.png` + `flow-after.json` |
| 概览 | 镜头列表 | 一镜头一行：一个主状态（含最后画面/最后在线时间与录像状态）+ 一个主要动作（实时画面 / 相机诊断 / 录像策略） | 可用 | 生产 AFTER 全视口截图 + flow |
| 概览 | 告警摘要去重 | 健康快照与 `/api/alerts?open=1` 按对象合并，同一镜头同一原因只出现一次；健康/等待目标镜头不出现在横幅 | 可用 | `overviewIssues` 单测 + LAB 夹具 + 生产 flow |
| 概览 | 10 秒原地刷新 | 轮询健康快照与告警，路由切换清理；失败显示「没有取得健康报告」 | 可用 | LAB 夹具轮询/失败用例 |
| 概览 | 手机与明暗主题 | 320/390 卡片布局，状态/最后画面/动作首屏可见；深浅主题 token | 可用 | LAB 夹具 + 生产截图 |
| API | `/api/cameras/health` 只读追加 | 镜头 `last_frame_ms`、相机 `last_online_ms` | 可用 | Go 测试 + 生产 API 核对 |


## Round 48 变更（v0.36.60）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 回放/多镜头 | 回放工作台密度 | 聚焦 / 同屏 / 专注时间轴三种密度，默认按视口，记住偏好，不覆盖深链镜头与日期 | 可用 | LAB 夹具 + 生产 AFTER 截图 |
| 回放 | 源比例舞台与状态卡 | 首帧前隐藏视频元素并显示提示；首帧后按 `videoWidth/videoHeight` 设置舞台比例，显示「已收到视频帧」，底色 `--media-matte` | 可用 | LAB 夹具 + 生产 flow |
| 多镜头 | 6 路同屏首屏可见 | 画面高度同时受宽度与视口约束（6→3×2、4→2×2、2→2×1），每分屏有镜头名/时间/状态/动作，空档与无录像用文字覆盖层 | 可用 | 生产 6 路 AFTER 截图 + flow |
| 多镜头 | 布局/聚焦复用 DOM | 切布局、点分屏聚焦、回同屏不重复请求媒体；同一时间点重复点击零新请求 | 可用 | LAB 夹具请求计数 + 生产 flow |
| 回放/多镜头 | 窄屏与明暗主题 | 日期条横向滚动、日期输入可压缩；320/390 无页面横向溢出；深浅主题 token | 可用 | LAB 夹具 + 生产截图 |
| 播放器 | DualVideo 可见性门控 | `dataset.frame` 门控可见性；同一 URL 复用当前元素；`stop()` 清理状态 | 可用 | `player_test.mjs` |

## Round 49 变更（v0.36.62）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 概览 | 视频帧七态摘要带 | 有画面 / 视频画面停滞 / 正在恢复画面 / 画面恢复失败 / 离线 / 状态未知 / 录像策略等待目标，来自同一次 `/api/cameras/health` 快照；音频活跃不再掩盖视频停滞 | 可用 | LAB 夹具 62/62 + 生产 AFTER 截图/flow |
| 概览 | 停滞与恢复行 | 行内显示最后视频帧、音频是否仍在到达、恢复次数/开始时间、共享会话影响范围；失败后给出原因与退避等待；恢复后自动回到等待目标（策略） | 可用 | `lensstate_test.mjs` + LAB 夹具 + 生产 flow |
| 实时墙 | 分屏状态覆盖层 | 视频画面停滞 / 正在恢复画面（warn）/ 画面恢复失败（err）显示在分屏内；恢复后自动回到连接/直播，无需刷新 | 可用 | LAB 夹具 + 生产 AFTER 截图 |
| 相机页 | 相机与镜头状态 | 相机徽标按视频帧显示 视频画面停滞 / 正在恢复画面；共享会话中单镜头停滞只标该镜头，不误标整台相机 | 可用 | LAB 夹具（lens_stalled）+ 生产 AFTER 截图 |
| 运维 | 媒体标签页 | 相机行徽标 视频画面停滞 / 正在恢复画面（第 N 次）/ 画面恢复失败，音频仍在到达以弱化文本提示 | 可用 | LAB 夹具 + 生产 AFTER 截图 |
| API | `/api/cameras/health` 只读追加 | 相机 `last_video_ms`/`last_audio_ms`/`video_age_ms`/`audio_age_ms`/`video_stalled`/`audio_active`/`lens_video_stalled`/恢复字段；镜头 `video_stalled`/`video_age_ms` | 可用 | Go 测试 + LAB 夹具 + 生产 API 核对 |
| 后端 | 视频帧看门狗与安全恢复 | 音频继续但视频停滞按 `video_stalled` 重连；首帧视频清除停滞；失败达上限 `recovery_failed` + 退避；共享会话按需重建上游 | 可用 | `internal/hub/video_stall_test.go` + 生产日志 |

## Round 49 补丁（v0.36.63）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 后端 | AI 目标静止新目标复检 | 最近 60 秒内有真实运动即可对静止画面按 5 秒节奏复检（此前要等已确认目标），确认延迟回落到 5 秒前摇 + 5 秒确认宽限内；共享推理预算、60 秒上限不变 | 可用 | `TestPresenceReconfirmStartsBeforeFirstTargetConfirm` + Go 全量/race 门禁 + 生产 guard |

## Round 50 变更（v0.36.64）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 回放/多镜头 | 统一工作区状态 | 单镜头与多镜头读写同一份状态（日期/主时间/镜头/模式/布局/密度/播放状态）；顶部切换保留日期、主时间与镜头选择；`#/sync` 进入同一工作区的多镜头模式；`day/lens/lenses/t/mode/layout` 深链接双向同步 | 可用 | `workspace_test.mjs`（16 项）+ LAB 夹具 39/39 + 生产 AFTER |
| 回放 | 播放控制台 | 首屏固定「正在查看 HH:MM:SS」、播放/暂停、±10 秒、定位状态、镜头选择入口（已选 N 路）、布局、聚焦；上一段/下一段/画质/速度/静音/抓拍/下载/导出/下一个事件/全屏/时间输入收进「更多」 | 可用 | LAB 夹具 + 生产 BEFORE/AFTER 截图 |
| 回放 | 镜头选择面板 | 每镜头显示名称、相机、当前时间是否有录像（有录像/空档/当天无录像/读取失败）；「全部镜头」「仅当前有录像」筛选与逐项勾选；不隐藏已选镜头状态；已加载同一段的镜头复用 DOM/媒体 | 可用 | `workspace_test.mjs` + LAB 夹具请求计数 |
| 回放 | 定位条 | 时间轴点击/拖动后显示主时间、正在加载/已就绪/空档无录像/失败 N 路，及「播放已就绪镜头」「查看所有状态」；重复点击同一时间只 seek 不重开 URL | 可用 | LAB 夹具请求计数 + 生产 flow |
| 回放/多镜头 | 分屏交互与聚焦 | 点画面只选择分屏不改布局；「聚焦」进入单 pane，底部镜头条保留其他分屏状态；「返回同屏」不重新请求媒体；分屏显示镜头名、主时间、实际 `currentTime`/状态与真实漂移 | 可用 | LAB 夹具 + 生产 flow |
| 回放/多镜头 | 状态词与隔离 | ready / playing / paused / gap / no_recording / error / stale 各自文案与覆盖层；单路失败不阻塞其他路；不把历史空档当直播错误 | 可用 | LAB 夹具 + 生产 AFTER |
| 回放/多镜头 | 键盘与移动端 | Space 播放/暂停、左右键 ±10 秒、上下/数字键切分屏焦点；手机默认主分屏 + 横向镜头条，主时间/播放/定位状态首屏可见；320/390 无溢出 | 可用 | LAB 夹具 4 宽度 + 生产截图 |
| 播放器 | 同步漂移可视化 | 由真实视频 `currentTime` 与分段起点计算墙钟漂移：已对齐 / 正在校正 / 已落后 X 秒 / 待首帧 / 无可播片段（不伪造 0 秒） | 可用 | `workspace_test.mjs` + `coordinator_test.mjs` |

## Round 50 修正（v0.36.65）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 回放/多镜头 | 键盘快捷键（点击画面后仍可用） | 快捷键监听从视图根节点改到 `document`：点击视频/空白处焦点回到 `<body>` 后 Space、←/→、数字键仍生效；输入框、下拉框、文本域、可编辑区域与弹窗打开时自动让路；Space 始终切换播放/暂停 | 可用 | UI 夹具 `ws_keyboard_after_pane_click`、`ws_digit_selects_lens`（41/41） |
| 回放 | URL 与工作区一致 | 初始加载完成即同步 `day/lens/lenses/t/mode/layout` 到地址栏（此前要等用户先操作一次），刷新/收藏可恢复同一视图 | 可用 | 生产 flow「选择日期：工作台日期与 URL 一致」「改回今天」 |

## Round 51 变更（v0.36.66）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 事件 | 快照/短片独立状态 | 卡片缩略图区显示快照状态（快照可用/快照生成中/无可用画面/快照生成失败/快照文件缺失），主状态只描述短片；两者各自有界轮询、独立到达终态 | 可用 | UI 夹具 45/45 + 生产 AFTER 截图 |
| 事件 | 封面自动更新 | 快照生成中按 2.5s×20 次轮询，就绪原位替换占位图；缩略图 URL 带 v=thumb_updated_ms 版本防缓存旧占位 | 可用 | UI 夹具 + 生产 API/页面 |
| 事件 | 详情弹窗 | 新增「事件快照」行（状态/原因/来源）；短片未就绪不渲染黑色 video；就绪原位切换播放器并显示首帧/转码/失败状态 | 可用 | UI 夹具 + 生产 AFTER 截图 |
| 事件 | 快照失败原因 | writeThumbResult 记录明确状态与原因码；触发帧不可用时单工作线程从原始录像有界回溯（3 次/128 队列/20s 超时），失败记 unavailable/failed | 可用 | Go 测试 + LAB 夹具 |
| API | /api/events 与 /thumb | 列表/详情新增 thumb_state/thumb_error/thumb_updated_ms/thumb_frame_ms/thumb_source；/thumb 非就绪返回 425/404/500 且 no-store；SSE 发布前补全 clip_state 与快照状态 | 可用 | Go 测试 + 生产 API 探测 |

## Round 52 变更（v0.36.67）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 事件详情 | 按需重新生成快照 | 终态快照且服务端确认有可读原始录像覆盖时，事件快照区域显示「重新生成快照」；pending 显示快照生成中/请求时间/第 N 次；ready 原位换新封面并显示从原始录像回溯；无源/写入中/索引不可查只给原因不给按钮 | 可用 | UI 夹具 81/81 + 生产 AFTER 截图 |
| 事件卡片 | 二级入口 | 服务端 `thumb_repair=true` 时卡片显示「打开详情重新生成快照」，点击只打开详情并聚焦修复按钮，不在列表直接提交；短片仍是主状态与主操作；无批量入口 | 可用 | UI 夹具 + 生产 AFTER 截图 |
| 快照修复接口 | `POST /api/events/{id}/thumb/retry` | 单事件；ready/pending 幂等 200；终态+覆盖 → 202；409 no_source/source_pending、429 冷却、503 队列满/索引未知；400 拒绝批量；CAS 防旧任务覆盖；冷却期间按钮禁用倒计时 | 可用 | Go 测试 + 生产 API 探测 |
| 独立生命周期 | 快照修复与短片/检测/人脸解耦 | 修复快照不重建短片 video、不改动 detections/motion_quality/face_status；失败不阻断短片播放 | 可用 | UI 夹具 + Go 测试 |
## Round 53 变更（v0.36.68）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 事件详情 | 双来源快照恢复 | 短片时间可信时显示「重新生成快照」（clip_anchor，事件时刻回补帧，帧时间来自解码 PTS）；原始录像严格覆盖时仍走 raw_anchor；不再把无原始录像等同于无可用来源 | 可用 | UI 夹具 106/106 + LAB 真实媒体 |
| 事件详情 | 显式代表封面 | 旧短片/时间不可信时显示「从事件短片生成代表封面」并说明不代表触发瞬间；POST {"mode":"representative"}；仅用户点击执行，默认不降级 | 可用 | UI 夹具 106/106 + LAB 真实媒体 |
| 事件详情/卡片 | 来源标记与原因 | 卡片与详情区分 快照可用（从原始录像回溯）/事件时刻回补帧/代表封面（非触发时刻）；新增 representative_required、clip_pending、no_clip_source、anchor_frame_gap、jpeg_verify_failed、task_timeout、task_cancelled、orphaned_task 等中文原因 | 可用 | UI 夹具 + Go 测试 |
| 事件详情 | 损坏/缺失快照修复 | 记录为 ready 但文件缺失/损坏时按实际文件状态显示，允许单事件修复，CAS 防旧任务覆盖；修复不打断短片播放 | 可用 | Go 测试 + LAB 真实媒体 |
| 后端/运维 | 完整 JPEG 校验与 Rust 可选引擎 | 发布前完整解码；`thumb_verify_engine` go/rust/auto（默认 go）+ `media_core_bin`；系统信息 `thumb_verify` 计数；Rust 基础设施错误回退 Go 并计数，无效判定不回退，分歧阻止切换 | 可用 | Rust/Go 共享黄金样例 + CI 门禁 |
| 发布/镜像 | Rust helper 资产 | 镜像内置 `/opt/kanjia/kanjia-media-core`；Release 7 个资产含 helper 与 sha256；manifest 记录 helper 版本与镜像内 sha256 | 可用 | release workflow + 生产校验 |

## Round 54 变更（v0.36.69）

| 模块 | 功能 | 用户可见变化 | 状态 | 验证 |
|---|---|---|---|---|
| 录像/AI 目标 | 目标前录完整性 | 首次有效发现前 pre 秒到末次确认后 post 秒可播放；首次发现只校正一次，跨事件续接不回填旧锚点 | 可用 | Go 单测 + LAB 合成媒体 + 生产观察 |
| 预录环 | 确认延迟保留 | AI 目标预录保留 pre+5s+确认余量（静止补充确认/帧周期/1s，上限 5 分钟），音频 hold 同基准 | 可用 | 单测 + LAB |
| 事件详情 | 本次录像范围 | 首次有效发现/首次确认/最后确认/要求窗口/前录是否满足/逐条缺口原因；写入尾与缺失同时显示 | 可用 | UI 夹具 + 生产截图 |
| 部署验收 | 覆盖契约 | 按镜头取样、闭合无错段、按镜头隔离查询错误、打开段不掩盖旧缺口、仅写入尾警告 | 可用 | Python 单测 + 生产 guard |
| Rust 时间窗口 | timeline / coverage-batch | 与 Go/Python 共享黄金样例；只读诊断批次对照，无样本报 NO_SAMPLE | 可用 | Rust/Go/Python 共享黄金 + 生产对照 |
| 安全/资源 | helper 路径与有界 IO | 设置接口禁止修改 media_core_bin；helper 路径信任校验；ffprobe/文件读取有界；计数拆分 | 可用 | Go 安全单测 + CI |
| 集成测试 | page smoke 恢复 | 回放页锚点改为统一工作台选择器 | 可用 | GitHub integration |

## Round 55 变更（v0.36.71）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 事件详情 | 本次录像范围 | 首次有效发现使用真实媒体时间；要求窗口/前录是否满足/逐条缺口（前录缺失、收尾缺失、录像中断、收尾写入中）与可用区间同时展示 | 可用 | Go 单测 + UI 夹具 113/113 + 生产截图 |
| 事件详情 | 写入尾原位刷新 | 短片/快照就绪但仍有写入尾时继续轮询；覆盖更新只替换范围区块与跳转按钮，不重建 `<video>`；超时显示最后检查时间与手动刷新 | 可用 | UI 夹具 113/113 |
| 事件详情 | 跳转前录 | 仅当可信可用起点存在时提供「从已保存前录开始」；缺失/历史未知不显示假精确时间 | 可用 | Go 单测 + UI 夹具 |
| 后端/验收 | 覆盖契约汇总 | 多缺口累计不丢；Go/Python/Rust 三端一致，明细截断仅影响展示 | 可用 | 共享黄金样例 + 属性测试 |
| Rust 对照 | 历史 + 近期只读队列 | 历史闭合窗口与近期自然窗口分开对照，严格协议/字段校验，分歧即失败 | 可用 | CI + 生产 guard |
| 安全 | helper 信任路径 | 拒绝符号链接、组/其他可写、不可执行、父目录可写 | 可用 | Go 安全单测 |

## Round 56 变更（v0.36.72）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 事件详情 | 本次录像范围 | 前录四态（满足/待写入/缺失/未知），待写入不显示为满足 | 可用 | Go/Python/Rust 黄金样例 + UI 夹具 117/117 |
| 事件详情 | 技术细节（折叠） | 锚点来源（解码输出时钟推算/旧记录/无可靠锚点）、证据等级（仅索引）、缺失与写入明细 | 可用 | UI 夹具 117/117 |
| 事件详情 | 单一控制器原位刷新 | 单定时器/单在途请求/AbortController/generation；覆盖与按钮原位更新，不重建弹窗或 `<video>` | 可用 | UI 夹具 117/117 |
| 事件详情 | 从已保存的前录开始 | 点击时读取最新覆盖状态；锚点不可用/前录未知时不显示 | 可用 | UI 夹具 + Go 单测 |
| 后端/验收 | 锚点来源字段 | anchor_quality / anchor_source / anchor_reason 新增列与 API 字段，旧事件兼容 | 可用 | Go 单测 + 生产 API |
| 后端/验收 | Rust 三端对照 v2 | coverage_protocol 2；Go coverage-reference 只读诊断；严格协议/ID/字段对照 | 可用 | CI + 生产 guard |
| 安全 | helper 信任路径 | 拒绝符号链接、组/其他可写、不可执行及可写父目录 | 可用 | Go 安全单测 |

## Round 57 变更（v0.36.75）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 事件详情 | 核验原始录像 | 按需低频抽查原始录像（≤6 采样点/≤3 段/20 秒，全局并发 1，30 秒冷却）；显示抽查通过/部分核验/发现异常/无法核验/已失效、采样点结果与 Rust 影子状态 | 可用 | Go 单测 + 真实媒体 LAB + UI 夹具 121/121 |
| 事件详情 | 从已保存的前录/部分开始 | 基于完整可读段与 `[required_from, first_seen)` 的交集；满足才给「从已保存的前录开始」，推算锚点标注「按推算时间」，不完整给「从已保存的部分开始（前录不完整）」 | 可用 | Go 单测 + UI 夹具 121/121 |
| 事件详情 | 覆盖区与原始录像状态原位刷新 | 覆盖区状态矩阵（满足/待写入/缺失/未知/不要求前录）；刷新不重建 `<video>`，原始录像状态与跳转按钮原位更新 | 可用 | UI 夹具 121/121 |
| 后端/验收 | 规范化输入诊断 | 只读 `GET /api/events/{id}/coverage-input`，与在线详情同源（covinput），不含本机路径 | 可用 | Go 单测 + 生产 guard 三端对照 |
| 后端/验收 | 三端严格对照 | `coverage_protocol 2` 严格类型/键集合/重复 ID/输入域；生产 API 规范化输入做 Go/Python/Rust 对照 | 可用 | CI coverage-parity + 生产 guard |
| 后端/运维 | 短片清点共享路径 | 重复引用仍累计 Verified/Missing/Unknown，字节按唯一文件计；guard 对 missing/unknown/truncated 告警 | 可用 | Go 单测 + Python 测试 |
| Rust | media-verify / 严格校验 | 新增 `media-verify` 子命令（`media_verify_protocol=1`）；`coverage-batch`/`timeline` 拒绝未知字段与非法输入 | 可用 | Rust gate + 生产 guard |

### Round 57 补充（v0.36.76）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 事件详情 | 采样点查看此点 | 核验后每个已解出采样点提供「查看此点」，跳转到回放页对应媒体时间 | 可用 | UI 夹具 122/122 + 生产 AFTER 截图 |

### Round 58（v0.36.77）

| 页面 | 功能 | 变化 | 状态 | 证据 |
|---|---|---|---|---|
| 事件列表/详情 | 原始录像状态原因 | 卡片/详情显示已保存/部分保存/写入中/缺失/关闭/过期/未知等状态与原因，不再把 none 一律写成未保留 | 可用 | Go 测试 + UI 夹具 |
| 事件详情 | 重新选择事件封面 | 封面已就绪时可按内容评分重选候选帧，CAS 替换，失败保留旧封面 | 可用 | Go 构建/测试 + 生产验证 |
| 录制 | AI 目标模式证据窗口 | 运动/规则/非目标 AI 事件申请有界原始录像证据窗口 | 可用 | TestAITargetsNoteEvidenceArmsBoundedWindow |
| 保留 | 事件原始录像保护 | 存活事件证据窗口内的录像段不被普通保留/容量回收删除 | 可用 | TestEventProtectionCoversPolicyAndEvidenceWindows |

## Round 59（v0.36.78）

| 功能 | 后端 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 事件原始录像状态说明（raw_media_state/raw_reason_code） | event_coverage.go / covinput 证据窗口 | 事件卡片与详情 | 可用 | API / CODE |
| 证据窗口保留保护与回收暂停告警 | runtime enforceRetention / EventProtection | 运维告警（disk_low） | 可用 | LAB 单元测试 |
| 封面重选局部运动证据 | runtime/thumbs.go coverEvidenceOf | 事件详情「重新选择事件封面」 | 可用 | 单元测试 / 生产待验证 |
| 详情「当前封面」小图与重选结果轮询 | events.js refreshThumb/doThumbReselect | 事件详情 | 可用 | 静态 / 生产待验证 |

## Round 59 修补（v0.36.79）

| 功能 | 后端 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 详情「当前封面」小图 | 无（前端 URL 修复） | 事件详情「当前封面」 | 可用 | 生产浏览器实测 |

## Round 60（v0.36.80）新增/更新

| 功能 | 后端 API | 前端入口 | 状态 | 验证 |
|---|---|---|---|---|
| 封面候选工作台 | `POST/GET /api/events/{id}/cover-candidates*`、`POST .../apply`、`POST .../undo` | 事件详情「当前封面」→「寻找运动画面」 | 可用 | 生产 E2E（见 round-60 报告） |
| 默认封面局部运动证据 | 新事件创建路径 `writeThumbResult` | 事件卡片/详情封面 | 可用 | LAB 合成媒体 + 单测 |
| Rust cover-score | helper `cover-score`（`cover_score_protocol=1`） | 候选工作台（低频任务） | 可用（失败回退 Go） | Rust 单测/门禁；v0.36.81 生产 engine=rust 样本见报告 |
| 容量安全暂停 | 保留清理 + 录制暂停 | 设置→录像与存储（容量不足提示） | 可用 | Go 单测（LAB 模拟） |
| 证据窗口一致 | `coverage-input` / media-check 范围 | 事件详情「本次录像范围」 | 可用 | Go 测试 |
| 组卡成员原始状态 | 事件列表字段 | 事件列表合并卡展开 | 可用 | 生产 E2E |

## Round 61（v0.36.82）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 说明 |
| --- | --- | --- | --- | --- |
| 新事件自动封面 | runtime auto_cover.go（队列 16、1 并发、每事件 ≤1 次，Rust cover-score v2 + Go 回退） | 事件列表/详情自动显示 | 可用（LAB/门禁） | 仅 trigger_frame 初始封面可被自动择优；人工选择不覆盖 |
| 封面候选工作台 | POST /api/events/{id}/cover-candidates、GET job/frames、POST apply/undo | 事件详情「当前封面 → 寻找运动画面」 | 可用 | 来源/片段内偏移/质量标签如实显示；需在事件详情点击触发 |
| 原始录像删除保护 | store.DeleteSegmentSafe；DELETE /api/recordings/{id}、bulk | 回放页保存列表删除 | 可用 | 保护中/写入中 409；批量返回 skipped |
| 容量安全暂停 | runtime capacityLoop/capacitySafetyTick + recorder.SetPaused | 设置→录像与存储（capacity_paused 横幅） | 可用 | 卷状态未知按不安全处理；恢复带滞后 |
| Round 61 热修复 | v0.36.83 | 封面候选 Rust 评分信封协议修正（protocol=1 / cover_score_protocol=2） | cover-score helper 真正生效 | 候选任务 engine=rust；自动封面 | 生产探针/guard | 可用 |
| Round 61 热修复 | v0.36.84 | 封面候选 Rust 评分原因码与 Go 参考对齐 | 候选任务 engine=rust / shadow=matched | 候选工作台、自动封面 | 生产探针/guard | 可用 |
| Round 62 | v0.36.85 | 事件自动封面真实改善（就绪触发/重试/Rust 采纳/手动优先）、删除保护并集与两阶段删除、生产空间有界治理与设置页“本项目占用与维护”只读卡片 | 设置→录像与存储；事件详情→封面候选；GET /api/maintenance/housekeeping | 自动封面、封面候选、设置存储 | 生产探针/guard/清理验证 | 可用 |
| Round 63 | v0.36.86 | 触发帧自动封面（同帧运动证据 motion_confirmed）、手动封面优先；录像删除事务化与日志闭环、卷身份持久化；housekeeping 备份/回滚/计划真实校验 | 事件列表/详情封面标签；设置→录像与存储 | GET /api/maintenance/housekeeping、/api/events | 生产探测/guard/清理验证 | 可用 |

## Round 64（v0.36.87）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 同帧触发封面证据 | events.thumb_evidence、runtime/thumbs.go triggerThumbQuality/motionThumbEvidence | 事件卡片「确认移动」、详情「触发时刻的已确认运动画面」 | 可用 | Go 单测 + integration A2 |
| 原始录像状态/原因 | 事件顶层 raw_media_state/raw_reason_code，event_coverage.go 统一状态机；camera_offline 缺口归因 | 事件卡片/详情原始录像标签与原因 | 可用 | Go 单测 + integration B1 |
| 设置存储卡完整性 | GET /api/maintenance/housekeeping（完整 schema，null=未知）、hkCardHTML | 设置→录像与存储「本项目占用与维护」 | 可用 | Go 测试 + integration C2 夹具 |
| 封面统一决策 | Rust cover_score 协议 3、auto_cover.go 统一选择、/api/system cover_score | 事件详情封面工作台/自动封面 | 可用 | Rust/Go 单测 + LAB |
| 删除状态机与启动恢复 | store/segment_delete.go、runtime.Start 恢复、RecoverSegmentDeletes | 回放页删除（保护/写入中 409） | 可用 | Go 单测 |
| 卷身份 fail-closed 与暂停屏障 | volume_identity.go 状态机、recorder.writeMu | 设置→录像与存储容量提示 | 可用 | Go 单测 |
| 真实媒体自动封面 E2E | integration.yml + scripts/testing/event_cover_accept.py、storage_card_accept.py | 事件列表/详情、回放页、设置存储卡 | 可用 | GitHub-hosted integration（见 round-64 报告 run id） |

## Round 65（v0.36.88）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 回放缺口标注与跳转 | GET /api/recordings/gaps（可播放段、≥30s 缺口、类型/证据/置信度、prev/next_playable_ms） | 回放页时间轴缺口色带 + #wsGapLegend + #wsGapList（键盘可达）→ 缺口详情面板 + 上一段/下一段可播放 | 可用 | Go 单测 + 生产复测 |
| 镜头状态转移证据 | lens_state_events 表 + GET /api/diagnostics/lens-states；仅状态变化落库（≤30 天 / 1 万行） | 运维/摄像头页「最近中断」行（最近 24h 缺口 + 最后有帧时间 + 查看回放） | 可用 | Go 单测 + 生产复测 |
| 事件原始录像与前录/后录分区 | raw_media_state/raw_reason_code 顶层 == coverage；「从已保存的前录播放」「从事件本体播放」仅在有真实覆盖时出现 | 事件卡片/详情 | 可用 | Go 单测 + LAB |
| 目标事件前录保留边界 | runtime.aiConfirmExtra() 使前录保留 ≥ 锚点确认上界（修复低帧率/大补充窗口下的前录丢失） | 无独立入口（事件详情前录可播放） | 可用 | Go 单测（TestAITargetPreRollCoversAnchorBound） |
| 当前封面来源可追溯 | events.thumb_hash / thumb_rev / thumb_cur_evidence；「触发同帧已确认」只在来源=trigger_frame 且质量=motion_confirmed 且 hash 一致时显示 | 事件卡片/详情封面标签 + 工作台 | 可用 | Go 单测 + event_cover_accept |
| 删除/归档/对账统一生命周期门 | store.segGate 协调删除、隔离、恢复、归档、事件写入与保护；不可覆盖隔离；全量元数据恢复；子进程崩溃恢复 | 回放页删除（409/503 类型化错误码） | 可用 | Go 单测（含子进程崩溃） |
| 备份可恢复点与新鲜度 | production_housekeeping.py restorable_sets/restore_ready/backup-check；deploy_guard.py --require-fresh-backup（≤30min） | 设置→录像与存储「本项目占用与维护」备份/维护卡 | 可用 | Python 单测 + 生产探针 |
| 调度器与空间口径 | 真实 scheduler 探测（systemd timer / cron 文件）；逻辑大小 vs 物理回收（未知显示未知） | 设置→录像与存储卡片 | 可用 | Python 单测 + 生产探针 |


## Round 66（v0.36.90）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 统一回放入口 | router.js / main.js 单一「回放」导航；views/sync.js 规范化到 #/playback?mode=multi | 导航「回放」；#/sync 旧链接 | 可用 | LAB 浏览器验收（playback_ui_accept 36 项） |
| 紧凑回放布局 | 单镜头预览高度上限、多镜头网格高度有界（v0.36.90 时在 app.css；v0.37.0 起在 v-playback.css） | 回放页页头/控制条/日期条/时间轴首屏 | 可用 | LAB 1440/1024/390/320 溢出 0，预览 543px |
| 有录像日期聚合 | GET /api/recordings/days（store/recording_days.go、httpapi/recording_days.go） | 回放页日期条 #wsDaysCard、全部日期弹层 | 可用 | Go 单测（store/httpapi）+ LAB |
| 日期跳转与空状态 | stepRecordedDay/nearestRecordedDay/normalizeDayInput | 日期条前后按钮、日期输入、无录像日空状态与跳转 | 可用 | node --test workspace_test.mjs（22 通过） |


## Round 67（v0.36.91）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 回放 UI 自动门禁 | integration.yml wall job：playback_ui_accept / playback_fail_accept / playback_multi_accept | CI artifact playback-ui.json / playback-fail.json / playback-multi.json + 截图目录 | 可用 | LAB 36 / 37 / 55 项 + GitHub integration 运行 |
| 日期 API 失败与重试 | playback.js loadDays 错误态保留旧列表、#wsDaysRetry、scope 标签常显 | 回放页日期条 #wsDaysCard | 可用 | LAB E1（playback_fail_accept） |
| 4/6 路多镜头网格 | playback.js 多镜头布局与 #wsLayout | 回放页多镜头模式 | 可用 | LAB E2 55 项 + 1440/1024/390/320 截图 |
| 事件详情 → 统一回放跳转 | events.js jumpRaw/bodyJumpInfo/preJumpInfo；event_jump_accept.py + event_jump_rules.py | 事件详情「从事件本体播放」「从已保存的前录播放」 | 可用 | LAB 15 项；生产部署后复验 |
| 日期 API scope 契约与性能 | parseRecordingDaysScope（all / lens / lenses）；store 31 天分块查询 | GET /api/recordings/days | 可用 | Go 单测 + 7/30/90/366 天实测 |
| 镜头名乱码修复 | handlers_cameras.go:410 格式串双重编码 | 相机 / 回放镜头名 | 可用 | Go 单测 TestCameraCRUD |

## Round 68（v0.36.92）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 回放 live tail 状态 | coordinator.js `PANE.AFTER_LAST`（游标晚于最后一段） | 回放页 pane「已到录像末尾」+ 回到最后一段 / 刷新新段 | 可用 | LAB 验收 + 生产截图 |
| HEVC 编码能力提示 | playback.js 建源前 `supportsHEVC()` 探测 + 720p 转码入口 | 回放页 pane「编码不支持」+ 改用 720p 转码播放 | 可用 | LAB（Chromium）+ 生产 Chrome |
| 事件详情 404 有界重试 | 一次 404 自动重试；`X-Request-Id` 响应头；`event detail not found` 诊断日志 | 事件详情「事件暂时不可用，请稍后重试」+ 重试按钮 | 可用 | LAB 路由拦截验收 + 生产 |

## Round 69（v0.36.94）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 历史日尾部「已到该日最后一段录像」+ 下一录像日 | coordinator.js `_effEnd` 按日界裁剪；workspace.js `tailPhase` / `segmentIndexDiff` | 回放页 pane 尾部文案 + 「下一录像日」按钮 | 可用 | LAB playback_tail_accept 14 项 + 生产截图 |
| 今日尾部「等待新录像索引」与证据分类 | workspace.js `classifyTailEvidence`（gaps / lens-states） | 回放页 pane：最近已索引 / 最近成功刷新 / 证据 | 可用 | LAB + 生产截图 |
| 当天首段之前「该日录像从 … 开始」 | coordinator.js `PANE.BEFORE_FIRST` | 回放页 pane + 「跳到首段」 | 可用 | LAB playback_tail_accept |
| 刷新新段：单飞 / 按镜头结果 / 今日 10 秒轮询 | playback.js `refreshTailSegments`（AbortController、段差异、可见性） | 回放页 pane「刷新中… / 已有新段 / 暂无新段 / 刷新失败」 | 可用 | LAB + 生产 |
| 事件详情原始录像写入中 / 未知 / 终态缺失 | events.js `rawWriting` / `covPhaseOf` / `covPlayable` | 事件详情「原始录像写入中，已保存 X / 目标窗口 Y」等 | 可用 | LAB event_coverage_live_accept（PROD_SIMULATED） |
| 事件详情写入完成后同弹窗更新 + 刷新录像状态 | events.js `refreshCoverage` / `refreshDetailNow` / `fetchEventShared` | 事件详情「刷新录像状态」+ 最近检查 / 状态可能已过期 | 可用 | LAB + 生产 |
| 请求取消不再记 500 | handlers_persons.go `writeErr` 分类（499/504/503） | 事件列表快速切换不闪「加载失败」 | 可用 | Go 单测 |
| 404 诊断日志单只读事务 + 限频 | store/events_diag.go `DiagnoseEventLookup`、`missSampleLimiter` | — | 可用 | Go 单测 |
| 证据脱敏工具 | scripts/redact_evidence.py（JSON/文本/ZIP） | — | 可用 | 15 条回归测试 |

## Round 70（v0.37.0）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 6 项顶栏与账号 Popover | `index.html` `#nav` 6 项；`main.js` 账号 Popover（账号与安全 / 系统运维与诊断 / 关于与版本 / 退出登录）；`router.js` `TAB_TITLE` | 桌面顶栏：概览 / 实时 / 回放 / 事件 / 设备 / 设置 | 可用 | 验收 `nav_tabs` / `acct_popover`；192 项页面审计 |
| 运维并入设置 + 旧链接兼容 | `router.js` `#/ops` → `#/settings?sec=ops`（保留 tab 参数）；`views/ops.js` 委托到设置壳 | 设置→运维与健康（媒体 / 磁盘 / 审计 3 Tab）；旧 `#/ops` | 可用 | 验收 `ops_redirect` / `ops_tab_*` |
| 手机底栏 5 槽「更多」Sheet | `main.js` `#navMore` → `drawer()` 底部 Sheet；`.more-item` | 手机底栏：概览 / 实时 / 回放 / 事件 / 更多（设备、设置、运维、主题、账号、退出） | 可用 | 验收 `mobile-390` / `mobile-320` 交互 |
| 8 个模块化样式表 + 令牌单一来源 | `tokens/base/layout/components/v-monitor/v-events/v-playback/v-admin.css`；`index.html` 顺序加载；`sw.js` 预缓存；`scripts/check_frontend_assets.py` | 全站外观；深浅主题 | 可用 | `check_frontend_assets` OK（179 tokens / 9 CSS） |
| 抽屉与锚定浮层原语 | `ui.js` `drawer()` / `popover()` / `statusBadge()` / `emptyState()` | 事件详情、导出、镜头配置、设置等抽屉 | 可用 | 验收 `drawer_open` / `more_popover` / `export_drawer` |
| 主题切换广播与画布重绘 | `theme.js` `kanjia:themechange`；`util.js` `getEventTypeColor()` / `themePalette().chart` | 顶栏主题按钮、账号 Popover、设置→外观 | 可用 | 验收 `theme_toggle.chart_changed` |
| 概览工作台重构 | `/api/cameras/health`、`/api/events/stats`、`/api/alerts?open=1` | 健康横幅、4 张 KPI、摄像头清单、24h 图、最近事件；告警可在横幅确认 | 可用 | 验收 `overview_alert` |
| 实时页统一控制条与媒体舞台 | `streams.js`（WS mux / MSE / HLS / WebRTC 保留） | 顶部宫格/筛选 + 全局画质 Popover；HUD、PTZ 摇杆、`.stream-pill` | 可用 | 192 项页面审计（live） |
| 回放上一 / 下一录像段 | `GET /api/recordings/neighbors?lens=&t=` | 回放控制条「上一录像段 / 下一录像段」 | 可用 | 验收 `playback.prev_disabled/next_disabled` |
| 回放导出抽屉与时间轴 Dock | `/api/export/plan`；`timeline.js` 重绘 | 「更多」Popover、导出抽屉、底部 Dock（时间轴/缺口/事件图例） | 可用 | 验收 `export_plan_requests` / `export_drawer` |
| 事件详情抽屉（3 Tab）+ 底部批量条 | `GET /api/events/{id}` 等 | 抽屉：事件总览 / 封面工作台 / 诊断；选中后底部浮动条 | 可用 | 验收 `events.drawer_open` / `detail_tabs` |
| 设备页镜头配置抽屉与预览占位 | `PUT/PATCH /api/cameras`、`/api/lenses/{id}`；`cameras.js` `placeholderHTML` | 设备卡 + 镜头抽屉；离线/停用/非录像镜头显示占位 | 可用 | 验收 `cameras.lens_drawer_open` / `onvif_pass_type` |
| 设置页 5 个领域子模块（15 分区） | `views/settings/{storage,intelligence,media-integration,account,ops-maint}.js` | `#/settings?sec=…` 全部分区 | 可用 | 192 项页面审计覆盖 15 个设置分区 |
| 分享页 / 离线页双主题 | `share.html` 预初始化 + `share.js` 读 `--ev-*`；`offline.html` 双主题 | `/share.html?t=…`、`offline.html` | 可用 | 192 项页面审计（share / offline） |
| 设置页改密字段修复 | `POST /api/auth/password` 期望 `{old,new}` | 设置→账号与安全「修改密码」 | 可用 | 验收 `password_change` 200「密码已更新」 |
| ONVIF 口令框类型修复 | `#fOnvifPass` `type="password" autocomplete="new-password"` | 设备→添加设备→RTSP/ONVIF | 可用 | 验收 `onvif_pass_type=password` |
| 短片占用 `#sClipInv` 异步加载位置修复 | `GET /api/maintenance/clips/inventory`（KJ-R42-007） | 设置→录像与存储「短片占用」 | 可用 | 验收 `settings_rec_clip_inv` 已回填 |
| 设置页开关 4 px 溢出修复 | `.field .sw input { width: 38px }` | 设置页各开关 | 可用 | `fix-check`：390/320 溢出 0，开关宽 38 |
| 相机页 503 预览破图占位 | `cameras.js` `placeholderHTML()` | 设备页离线/停用/非录像镜头预览 | 可用 | 验收 `cameras` 无破图 |
| 前端静态检查脚本 | `scripts/check_frontend_assets.py`；`scripts/_m8_check.py` 适配 | — | 可用 | 本地门禁 PASS |


## Round 71（v0.37.1）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 按策略待机的相机停止拨号、实时预览按需连接 | runtime `cameraPolicyIdle` / 按需 opener；`camera_offline` 跳过并 resolve（KJ-R69-006） | 概览、实时、设置→运维的媒体健康 | 可用 | Go 单测 + 生产部署观察 |
| 中性「按策略待机」状态 | `GET /api/cameras/health` 相机项新增 `policy_idle` | 概览健康横幅 / KPI / 摄像头清单；设置→运维媒体健康徽标「按策略待机」 | 可用 | `lensstate_test.mjs` + CI；生产 AFTER 截图另行采集 |
| 观看端断开 / 取消请求日志降噪 | `liveOutputIsWarn`（reason=client → DEBUG）；counts context.Canceled → DEBUG（KJ-R71-001 / KJ-R71-003） | — | 可用 | Go 单测 + 生产日志观察 |


## Round 72（v0.37.2）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 概览「最近事件」紧凑横排 | 纯 CSS（`v-monitor.css` `.ov-recent-list .ov-ev-row` 强制 row、`::before` 关闭） | 概览右侧「最近事件」列表 | 可用 | LAB 浏览器验收（桌面 70 px 行高、缩略图在左）+ 生产 AFTER 截图另行采集 |
| 概览 Hero / 状态带 / KPI 副行统一三段口径 | `overviewHealthyCopy(counts, totalLenses)`（`lensstate.js`） | 概览 Hero 标题、状态带、KPI 副行 | 可用 | `lensstate_test.mjs` 5 条断言 + LAB 构造 3 idle / 3 standby 页面验收 |
| 实时预览待机镜头按需连接提示与活跃优先排序 | 只读 `GET /api/cameras/health` 的 `policy_idle`；`liveStandbyIDs` / `liveDefaultSelection` / `liveTileConnectHint` | 实时页分屏徽章与遮罩、默认选中顺序 | 可用 | `lensstate_test.mjs` 8 条断言 + LAB 实时页验收 |
| 回放导出抽屉「请求范围」与「实际导出时长」 | `GET /api/export/plan` 既有字段（不改 plan） | 回放页导出抽屉脚注 | 可用 | LAB 无缺口 / 有缺口两种状态验收（KJ-R70-008） |
| WCAG AA 对比度令牌 | `tokens.css` 新 solid / HUD 令牌与 `--faint` 调整 | 全站（按钮、徽章、状态带、HUD） | 可用 | `check_contrast.py` 63/63 对通过；`theme_test.mjs` 令牌对断言 |
| 移动端 44 px 触控热区 | `@media (hover:none)` 热区扩展 / `min-height`（不占布局） | 全站 25 类控件（按钮、筛选、开关、选择框、日期条等） | 可用 | LAB 命中盒逐像素探测 390/320 全部 ≥44（KJ-R70-007） |
| 前端门禁接入 | `gate.sh` 常驻 `frontend-assets`、`WITH_NODE=1` 跑 `frontend-tests`；`ci.yml` 两步 | — | 可用 | CI 门禁 + 本地 `gate.sh`（KJ-R70-009） |
| PWA 缓存版本 | `sw.js` `CACHE_REV="r72-v1"`，`SHELL_ASSETS` 加 `share.css` | — | 可用 | 部署后 `/sw.js` 静态抽查 |


## Round 73（v0.37.3）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 待机（`policy_idle`）镜头 3 次重试上限 + 「重连」按钮 | `lensstate.js` `LIVE_STANDBY_MAX_RETRIES=3` / `liveStandbyRetry` / `liveStandbyAttempt` / `liveTileConnectHint(stopped)`；`views/live.js` `gaveUp`、`data-role="retry"`、`paintStoppedTile` | 实时页分屏遮罩「已重试 3 次，仍未连接」+「重连」按钮；活跃镜头不设上限 | 可用 | `lensstate_test.mjs` + LAB 32 项 0 失败（4 次订阅后停止、点击重连 4→8、390/320 命中盒 239×44） |
| 实时转码降载（live 专用 ultrafast） | `internal/runtime/encoder.go` `h264LiveArgs`；`live.go` / `live_shared.go` live 通道 | —（内部） | 可用 | Go 单测 + LAB 1.1 核配额 CPU 均值 112.7%→82.5%；1.25 核 skipped 47→0、重连 1→0、drops 49→0 |
| 跳过关键帧 3 秒收口 + 流自行结束立即 `ended` | `live.go` `liveSkipBound=3s` / `liveFrameStepFor` / `reason=skipped`；`handlers_live_ws.go` 自行结束补发 `ended`；`newVideoSink` 深度 24→48 | 实时页自动重订（无新 UI 文案） | 可用 | Go 单测 + LAB 1.1 核 1 次 `reason=skipped`、1.1 s 后重订 |
| 客户端重连退避 + `slow` 立即重订 | `livews.js` `recoverAttempt` / `_recover`（500–8000 ms + 抖动）/ `MUX_HUB.reconnects`；`onServerState("slow")` | —（内部） | 可用 | Node 单测 + LAB |
| WS 控制队列（pong/state 不丢） | `handlers_live_ws.go` `wsCtlQueue=32`、`wsLive.ctl`、`wsSub.slow`；客户端 ping 超时 45 s | —（内部） | 可用 | Go 单测（控制队列、慢消费者、ended） |

## Round 73（v0.37.4）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 事件短片「短片生成中断 · 原始可用」 | `eventclip.js` `CLIP_INTERRUPTED_ERRORS=["restart","shutdown","stale_pending"]` / `clipInterrupted` / `clipFailedWord`；`views/events.js` 改为导入；`CLIP_ERROR_LABEL` 补 `shutdown`/`stale_pending`/`publish_lookup_failed` | 事件页卡片「短片生成中断 · 原始可用」、事件详情提示与状态词「生成中断」；真失败仍为「短片生成失败」 | 可用 | `eventclip_test.mjs` 6 用例 + LAB 卡片显示「短片生成中断 · 原始部分可用」0 page error |
| 短片任务静默路径回写 + pending 自愈 | `clipcapture.go` `recoverable/shutdown`、`recoverable/publish_lookup_failed`；`store.RecoverStalePendingClips`（5 min，启动 + 每小时）；`GetEvent` 读连接 `ErrNotFound` 回退写连接 | —（内部，事件页状态随之变化） | 可用 | Go 单测（`TestRecoverStalePendingClips`、`TestGetEventFallsBackToWriteHandleOnReadMiss`、`TestClipProcessStoppingMarksShutdown`、`TestClipProcessPublishLookupFailureMarksRecoverable`） |
| 启动后自动限速重剪 + backfill 日志 | `clips_backfill.go` `startupClipDrain`（200/批、≤10 轮、10 分钟预算、settle 后再排一次）、中断行优先 + 去重、`clip backfill` 每次扫描都打日志、每小时 limit 8→30；`EventsClipCandidates` 排除 `unavailable` | —（内部；事件短片状态自动从「中断」变「可播放」/「无可用源素材」） | 可用 | Go 单测 + LAB：重启后 ~112 s 自动重剪为 partial，日志 `clip backfill scanned=1 interrupted=1` / `clip startup drain`，0 ERROR |
| 实时页 `sink.put` 死锁修复 | `live_put.go` `livePutWait` / `livePutBuffer` / `livePutQueueStepFor`；等待期间音频 `feed.push`、视频 120 帧有界缓冲；`livePutBound=2s`、`livePutWarnAfter=1s`；`videoSink.put` 删除 | —（内部；实时页不再因 put 阻塞进入「连接超时，正在重连…」） | 可用 | Go 单测（`live_put_test.go` 等）+ LAB 2.0 核：`viewer stalled` 均为 `waited=2s`、`audiofeed: idle` 0、hub drops 0、`viewer_sub_drops` 0 |
| 实时管道可观测 | `audiofeed.go` `audiofeed: idle`（2 s / 5 s 限频）；`hub.Stats.ViewerSubDrops`（`viewer_sub_drops`）；`live: sink full, waiting for room`；keyframe wait 缓冲日志 | —（内部；`/api/system/info` 的 `live[]` 新增 `viewer_sub_drops`） | 可用 | Go 单测（`TestAudioFeedLogsWhenIdle`、`TestAudioFeedBurstsDoNotLogIdle`、`TestStatsSumsViewerSubscriberDrops`、`TestLivePutWaitLogsOnceWhenWaitingForRoom`） |

## Round 73（v0.37.5）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 实时音频 Ogg 时间线保留真实空窗 | `audiofeed.go` `opusMaxGapSamples = 48000`（1 s），`opusSamples` 上界 4800 → 48000；超过 1 s 的异常停顿仍钳位 | —（内部；实时页 camera-2 两路不再每 ~15 s 因 `starved` 重连） | 可用 | Go 单测（`audiofeed_test.go` 500/560 ms 空窗、1 s 边界与上限、`TestOpusSamplesBoundCoversTheSourcePause`）+ LAB 3/3 + 生产部署后观察 |

## Round 74（v0.37.6）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 事件默认回放落到事件本体内首个已保存时刻（KJ-R74-007） | `GET /api/events`、`GET /api/events/{id}` 的 `coverage.available_spans` / `policy_pre_ms` / `pre_saved_*` / `pre_state` / `anchor_quality`（v0.37.5 已有字段，无接口变更）；`eventnav.js` `defaultReplayInfo` / `bodyJumpInfo` / `preJumpInfo` / `cardReplayAction` | 事件页卡片「回放」、事件详情「去回放此刻」；仅前录时显示「前录回放」/「从已保存的前录播放」；无可用区间时不跳转（卡片打开详情，详情无默认跳转）；零时长事件在保存区间覆盖点位时保留入口 | 可用（本地合成；生产未验证） | Node `eventnav_test.mjs` 12/12 + 全量 156/156；Python 镜像 7 夹具一致；本地合成 mock + Playwright `event_nav_after.py`（body/pre/none/crossday/writing/writing_empty/filter-return）全部通过；静态门禁 0 问题；同后端 Go 子集通过；PR #1 CI run `52068334399` success；生产部署后复验 NOT RUN |

## Round 75（v0.37.7）

| 功能 | 后端 API / 机制 | 前端入口 | 状态 | 验证 |
| --- | --- | --- | --- | --- |
| 短片尾缺口标注与秒级实际范围 | `GET /api/events/{id}` 的 `clip_actual_from_ms` / `clip_actual_to_ms` / `end_ms` / `raw_status` / `raw_media_state` / `coverage.available_spans` / `coverage.status` / `coverage.required_*`（v0.37.6 已有字段，无接口变更）；`eventnav.js` `clipTailInfo` / `clipTailHint` / `clipTailSeconds` / `bodyCoverageProven`；`bodyJumpInfo` / `covPlayable` 保持 v0.37.6 | 事件详情媒体提示显示一次「短片到 HH:MM:SS，比事件结束早 N 秒」（生产样本 3.33 秒）；短片信息行与「事件短片」行只保留秒级实际覆盖；仅在原始录像 API 证明覆盖整个事件且既有跳转目标为事件起点时提示：原始录像覆盖整个事件，点「去回放此刻」查看。写入中/未知/部分/缺失/未保留/过期或区间有空洞时不承诺完整也不说丢录像；不新增按钮 | 可用（本地候选；生产未验证） | Node `eventnav_test.mjs` 22/22 + `eventclip_test.mjs` 6/6 + 全量 166/166；`check_js_syntax.py` / `check_js_imports.py` / `check_frontend_assets.py` / `check_encoding.py` 0 问题；LAB/生产验收 NOT RUN |
| 运动质量筛选补全 | `GET /api/events?motion_quality=…`（后端已支持任意 CSV，无接口变更）；`util.js` `MOTION_QUALITY_LABEL` | 事件页「运动质量」筛选补齐 `low_area_noise`（小面积噪声）、`static_suspect`（疑似静态/重复画面）、`needs_review`（待复核），复用现有标签 | 可用（本地候选；生产未验证） | 同上 |
