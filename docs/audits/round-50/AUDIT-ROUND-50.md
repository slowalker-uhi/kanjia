# Round 50 审计登记册（AUDIT-ROUND-50）

登记时间：2026-12-20（UTC+8）；基线：v0.36.63（`8f46dd7`）→ 交付 v0.36.64（`55f2bf4`）+ v0.36.65（`930eea2`）。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`REPRODUCED_LAB`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`NOT_RUN`。

## 一、本轮条目（KJ-R50-001、KJ-R50-002）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R50-001 | 回放工作台键盘快捷键在点击画面/空白处后失效（`keydown` 监听挂在视图根节点） | 生产流程 v0.36.64（32/39：←/→/Space/数字键 4 项失败）+ `runs/r50/kbd_probe.py` 生产探针 + 源码复核 | 生产 v0.36.64 / LAB | 2026-12-20T08:31Z 部署 v0.36.64 后至 09:15Z 修复发布前 | 每次点击画面或空白处后使用键盘 | 点击画面/空白后 Space/←/→/数字键仍生效；输入控件与打开的弹窗不响应快捷键 | `playback.js` 的 `keydown` 挂在 `root`（`#view.view`）；点击 `<figure>` 或空白后焦点落在 `body`，keydown 不冒泡到 root，快捷键不触发；`kbd_probe.py`：activeElement=BODY 时 keydown on body 不改变 clock，派发到 root 则 +10s | 键盘用户无法播放/暂停/快进/选镜 | P2 | PROD_CONFIRMED + REPRODUCED_LAB + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED | flow v0.36.64 键盘 4 项失败；`kbd_probe.py` 结果；v0.36.65 flow 39/39 键盘 4 项通过；LAB 夹具 `ws_keyboard_after_pane_click`、`ws_digit_selects_lens` 通过 | 事件监听作用域错误（挂在视图根而非 document） | FIXED（v0.36.65 `930eea2`）→ RELEASED → DEPLOYED（09:21:45Z 启动）→ PROD_VERIFIED | `keydown` 改挂 `document`，忽略输入控件与打开的弹窗、忽略 Ctrl/Meta/Alt，Space 始终 `preventDefault()` 并切换播放；新增 2 项夹具回归 | 点击画面/空白后 Space/←/→/数字键仍生效；输入框与弹窗内不误触发；生产流程键盘 4 项通过 |
| KJ-R50-002 | 回放工作台初始加载后 URL 未同步工作区状态（刷新/收藏恢复不到当前视图） | 生产流程 v0.36.64（「选择日期：工作台日期与 URL 一致」「改回今天」失败，URL 仍为 `#/playback`）+ 源码复核 | 生产 v0.36.64 / LAB | 同上 | 每次初始加载或日期切换后立即刷新/收藏 | URL 始终反映 day/lens/lenses/t/mode/layout，刷新与深链恢复当前视图 | `loadDay()` 末尾不写 URL；初始 URL 为 `#/playback`，日期切换仅靠 400ms 防抖的 `syncURLSoon`，首次加载后 URL 为空参数 | 刷新、收藏、分享恢复不到当前查看的日期/镜头/时刻 | P2 | PROD_CONFIRMED + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED | flow v0.36.64 两项 URL 检查失败；v0.36.65 `loadDay()` 末尾 `syncURLSoon()`，flow 39/39 日期切换与改回今天通过、深链恢复通过 | 初始加载路径遗漏 URL 同步 | FIXED（v0.36.65 `930eea2`）→ RELEASED → DEPLOYED → PROD_VERIFIED | `loadDay()` 末尾调用 `syncURLSoon()`；URL 带 day/lens/lenses/t/mode/layout；流程等待 URL 更新（400ms 防抖） | 初始加载、日期切换后 URL 与工作台状态一致；刷新/深链可恢复 day/lenses/t/layout |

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
| KJ-R47-001 | 相机级 stalled 被音频帧刷新：逐镜头视频停滞时相机看门狗不重连 | FIXED（v0.36.62）→ 状态 PROD_VERIFIED；自动恢复仅 LAB_VERIFIED | R49 |
| KJ-R48-001 | 回放/同步页缺少密度控制：单路舞台与控制条/时间轴争首屏，6 路同步网格在 1440×900 需滚动 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-002 | `DualVideo` 两个 `<video>` 初始都可见，首帧前出现无效黑色舞台 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-003 | 同步页切换布局/聚焦时重建分屏 DOM，重复请求同一段媒体 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-004 | 日期条在窄屏无法滚动、日期输入挤出页面 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-005 | `app.css` 中 `.pb-stage video` 与 `.pb-stage.fit-cover video` 两条规则被字面 `\n` 合并，`fit-cover` 规则失效 | CODE_FIXED（v0.36.60） | R48 |
| KJ-R48-006 | v0.36.60 聚焦密度在 ≤900px 隐藏侧栏，手机无法切换镜头/日期 | FIXED（v0.36.61）→ PROD_VERIFIED | R48 |
| KJ-R49-001 | 部署后 `deploy_guard post` 误报目标窗口缺段、启动日志固定 10 分钟窗口 | FIXED（`47bd8a9`）→ PROD_VERIFIED | R49 |
| KJ-R49-002 | 静止新目标首次确认前无静止帧复核：确认延迟 13.05s，目标窗口前段缺 6.8–8.0s | FIXED（v0.36.63）→ PROD_VERIFIED（守卫 post） | R49 |
| KJ-R50-001 | 回放工作台键盘快捷键在点击画面/空白处后失效（监听挂在视图根节点） | FIXED（v0.36.65）→ PROD_VERIFIED | R50 |
| KJ-R50-002 | 回放工作台初始加载后 URL 未同步工作区状态 | FIXED（v0.36.65）→ PROD_VERIFIED | R50 |

## 三、生产只读巡检记录（部署前后）

- 开工基线（2026-12-20T08:25:02Z 探测，`runs/r50/probe-before.json`）：生产 v0.36.63（`8f46dd7`，go1.26.12）；`record_mode=ai_targets`、`ai_enabled=true`、`event_clip_enabled=true`、`live=720/h264`、`recordings_dir` 不变；5 相机 6 镜头，3 个录像镜头当天有录像（camera-1/lens-1 66 段 07:12–16:21、camera-2/lens-1 38 段 07:16–16:18、camera-2/lens-2 24 段 09:02–16:20），其余 3 路当天无录像；BEFORE 截图 48 张（08:09:29Z）`overflow_px` 全 0。
- 第一次部署（v0.36.64，2026-12-20T08:31:11Z 启动，`restarts=0`）：守卫 pre 0 failures（备份 `kanjia-20261220-162943.db`，回滚镜像 v0.36.63 在位）；守卫 post 0 failures（版本 `kanjia v0.36.64 (55f2bf4) go1.26.12`，镜像内二进制与发布资产一致，相机 5、人物 3、人脸 28、标签 3，3 个 AI 目标镜头 PASS_IDLE（预缓冲约 10.5 秒），短片队列 pending=1 total=21213、hard=0 recoverable=224（WARN recoverable），短片文件 21213/21213 已核实、缺失 0，pipeline 6 镜头 7553 帧，无新 ERROR）。
- 生产流程 v0.36.64：32/39——键盘 4 项、URL 同步 2 项与筛选文案 1 项失败；`kbd_probe.py` 定位键盘根因（KJ-R50-001）→ v0.36.65 修复；同时补 `syncURLSoon()`（KJ-R50-002）；流程筛选检查改为匹配真实徽标「有录像」。
- 第二次部署（v0.36.65，2026-12-20T09:21:45Z 启动，`restarts=0`）：守卫 pre 0 failures（备份 `kanjia-20261220-171823.db`，回滚镜像 v0.36.64 在位）；守卫 post 0 failures（版本 `kanjia v0.36.65 (930eea2) go1.26.12`，镜像内二进制 `108a2d18…` 与发布资产一致，相机 5、人物 3、人脸 28、标签 3，3 个 AI 目标镜头 PASS_IDLE（预缓冲 10.4/12.8/11.3 秒），短片队列 pending=0 total=21284、hard=0 recoverable=224（WARN recoverable），短片文件 21284/21284 已核实、缺失 0，pipeline 6 镜头 14098 帧，无新 ERROR）。
- 部署后验收（09:24:11Z–09:32:45Z）：`probe-after.json` 版本 v0.36.65（`930eea2`），设置与镜头配置未变（3 个录像镜头当天 80/41/26 段）；AFTER 48 张截图 `overflow_px` 全 0；`flow-after.json` 39/39（控制台、镜头选择器、定位栏、3 路播放 + 1 路无录像提示、重复点击 0 新请求、聚焦/返回 0 新请求、布局切换 0 新请求、漂移 −37ms「已对齐」、键盘 4 项、日期切换与 URL、时间轴日期一致、深链恢复、m390/m320 溢出 0、无 JS 错误）。
- 清理后复查：生产仅保留 `kanjia:v0.36.65`（`ac39269532ea`，healthy，`restarts=0`）与回滚 `kanjia:v0.36.64`（`9c39753c8779`）；`/tmp/kanjia-image-*.tar` 0 个；磁盘可用 850 GB（932G 总量、79G 已用、9%）。

## 四、NOT_RUN / 未验证

- Safari / Firefox：NOT_RUN（验收使用真实 Chrome）。
- 6 路实时墙全可播：NOT_RUN（本轮窗口内 3 路录像镜头有录像，其余 3 路真实显示无录像）。
- 端到端帧 PTS 校准 / 性能 p95：NOT_RUN；漂移为客户端主时钟与真实 `currentTime` 的实测差值。
- 生产故障注入（断流、磁盘满、杀进程）：NOT_RUN。
- 输入法组合键（IME）与快捷键冲突：NOT_RUN。
- 本轮无后端/DB/API 改动，无迁移验证项；AI 目标 / Yard 配置 / 录像质量未改动（NOT_RUN）。
