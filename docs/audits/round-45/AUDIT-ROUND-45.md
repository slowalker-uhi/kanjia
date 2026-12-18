# Round 45 审计登记册（AUDIT-ROUND-45）

登记时间：2026-12-19（UTC+8）；基线：v0.36.56（`dd02409`）→ 交付 v0.36.57（`60a3bde`）。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`NOT_RUN`。

## 一、本轮新发现（KJ-R45-001..007）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R45-001 | Yard 双镜头 16:48 之后无可播录像 | 负责人反馈 | 生产 v0.36.56 | 16:18–次日 00:13 本地 | 持续约 7.4h | 有目标时落盘；纯移动按策略不落盘 | 最后闭合段 16:48:16（镜头 1）/ 16:48:24（镜头 2）；最后一次确认目标 16:47:53 / 16:48:09；之后只有移动事件（339 / 352 条），无 person/vehicle/pet；pipeline 帧、motion、AI、事件、短片均在推进；recorder ai_targets open=false armed=false | 回放页看起来“没有录像” | P2 | PROD_CONFIRMED（RECORD_POLICY_IDLE） | `/api/timeline`、`/api/recordings`、`/api/events`、`/api/system/info`（pipeline/recorders）、`/api/cameras/health`；`yard_gap` 字段在 `ui-playback-round-45.json` | 负责人选择的 AI 目标录像策略：无确认目标不写原始录像 | OBSERVING（已解释） | 回放页按真实原因显示“AI 目标录像模式下没有确认的人/车/宠物目标，属于策略结果，不是故障”（v0.36.57）；不改 Yard 配置；不声称恢复录像 | 回放页在 16:48 之后显示策略说明；索引最新 / 正在写入至 / 最后收到视频帧 三个时间正确；原始配置未改 |
| KJ-R45-002 | 回放页固定 16:9 黑底舞台、无状态栏/空档面板/原因解释 | 外部需求 + 源码审查 | 源码 v0.36.56 | — | 每页 | 源比例舞台、状态卡、空档可导航、原因可解释 | `app.css:465-467` `.pb-stage{aspect-ratio:16/9;background:var(--black)}`；空档直接跳最近段无提示；无“为什么没录像” | 4:3/竖屏素材黑边大；用户不知道是策略还是故障 | P2 | SOURCE_CONFIRMED | `app.css`、`playback.js`、`handlers_cameras.go` | 旧版布局未考虑源比例与状态分层 | FIXED（v0.36.57） | 状态栏 `paintDayMeta`（索引最新 / 写入至 / 最后帧）；`syncStageAR` + 原比例/填满裁切（持久化）；状态卡与空档面板（`gapAround`、上一段/下一段）；`idleReason()` 分原因文案；`/api/timeline` 日摘要；`parseRecordingRange` 服务端范围校验 | 生产回放 Yard 16:48 播放段 16657（1280×720，rs=4）；10:00 空档文案与下一段按钮正确；暗/亮两主题 overflow 0 |
| KJ-R45-003 | 多路同步页点击后各镜头不能正确播放（无元数据等待、无 generation/取消、重开所有 src、固定 86400e3、无错误/无录像状态） | 负责人反馈 + 源码审查 | 源码 v0.36.56 / 生产复测 | — | 每次点击 | 点击时间轴后每路进入 playing 或明确 gap/no_recording/error；同段点击只 seek；旧回调不覆盖新状态 | `sync.js` 设 `src` 后立刻 `currentTime`；每点击重置全部 pane；漂移纠正重开所有；固定 `DAY_MS=86400e3`；无 abort/错误态 | 多路同步基本不可用 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED + PROD_VERIFIED | `sync.js`（v0.36.56）；`coordinator.js`；`coordinator_test.mjs` 13 项；生产点击序列见 `verify-after.json` | 旧实现缺少媒体加载生命周期管理 | FIXED（v0.36.57） | 新增 `coordinator.js`（PANE 状态、generation、同段仅 seek、漂移只纠漂移镜头、gap/no_recording 判定）；重写 `sync.js`（`loadedmetadata` 后 seek、转码 `from=` 重载不二次 seek、`srcKey` 去重、12s/40s 超时守卫、单镜头错误隔离、1/2/4/6 布局与手机聚焦、时间轴行覆盖率） | 生产 4 镜头：空档→段点击产生恰好 2 个媒体请求并两路 ready 1280×720→播放→同段再点无新请求→空档再显示；节点单测 13/13 |
| KJ-R45-004 | 仅深色主题；时间轴/同步 canvas 硬编码颜色 | 外部需求 + 源码审查 | 源码 v0.36.56 | — | 全站 | 浅色/深色/跟随系统；所有页面与 canvas 跟随 | `tokens.css` 只有 `:root`；`timeline.js` 与 `sync.js` 内写死 `#141a23/#2f81f7/#e7edf5/#161d27` 等 | 无法在明亮环境使用 | P2 | SOURCE_CONFIRMED | `tokens.css`、`timeline.js`、`sync.js`、`index.html` | 未建立主题变量层 | FIXED（v0.36.57） | `:root[data-theme="light"]` 全套变量；`theme.js`；`index.html` 预置脚本（无 FOUC）；顶栏 `#themeBtn`；设置→外观；`util.js themePalette()` 读 CSS 变量；`timeline.js`/`sync.js` 全走调色板并监听 `kanjia:theme` | 生产暗/亮两主题：meta theme-color 与背景一致、overflow 0；节点测试 5 项（变量完整、无硬编码、预置顺序、主题助手契约）通过 |
| KJ-R45-005 | 移动事件无质量分类，Yard 历史大量 static_suspect/needs_review 干扰 | 负责人反馈 + 生产统计 | 生产 v0.36.56 | 近 100 条移动事件 + 60 分钟诊断 | 高 | 区分确认移动、环境变化、静态重复、小面积噪声；可筛选、可解释、不删除原始事件 | 所有移动事件同型，无法分辨；误报干扰浏览 | P2 | PROD_CONFIRMED + LAB_VERIFIED + PROD_VERIFIED（界面） | 近 100 条移动：static 27 / low_area 12 / needs_review 9 / confirmed 2 / unclassified 50；60 分钟 Yard1：事件 23（static 18、needs 4、low_area 1） | 检测器只有阈值/确认帧/冷却，无分类与诊断 | FIXED（v0.36.57）；阈值调优 OBSERVING | `motion.Classify`（connected_region / luma_jump / isolated_cells / ambiguous_area）；`motion_quality/motion_reason` 加列迁移；`MinArea`（默认 4）/`EnvLuma`（默认 20）按镜头覆盖（1..64 / 1..120）；`GET /api/motion/diagnostics`；事件页筛选、分组不跨分类、诊断面板、详情说明；原事件保留、无自动删除 | 生产事件页出现筛选 chips 与“仅有切片/无切片”下拉；60 分钟诊断面板有分类计数；事件详情显示分类；原事件条数不减少 |
| KJ-R45-006 | 镜头设置接口 `writeErr(&apiError{…})` 指针错误使 400 变 500 | 本轮新增校验测试 | 源码 | — | 非法参数请求 | 非法 `threshold/cooldown/min_area/env_luma` 返回 400 与可读消息 | `writeErr` 用 `errors.As(err, &ae)` 匹配值类型 `apiError`，传入指针不匹配 → 500 | 客户端无法区分参数错误与服务故障 | P2 | SOURCE_CONFIRMED + LAB_VERIFIED | `handlers_zones.go` 5 处；`motion_round45_test.go` 断言 400 | 值/指针类型不一致 | FIXED（v0.36.57） | 改为值类型 `apiError{…}`；新增 400 断言测试 | 非法 `min_area=0/65`、`env_luma=0/121` 返回 400；被拒 PUT 不改已存 blob |
| KJ-R45-007 | 录像/时间轴查询缺少时间范围校验（跨日/超长/倒置区间未拒绝） | 外部需求 + 源码审查 | 源码 | — | 任意非法 from/to | 服务端拒绝负值、结束≤开始、跨度 >26h | 旧接口直接按传入范围查询 | 超大范围可拖慢索引查询；跨日语义不清 | P2 | SOURCE_CONFIRMED + LAB_VERIFIED | `handlers_cameras.go` `parseRecordingRange`；`motion_round45_test.go` TestRecordingRangeValidation | 参数校验缺失 | FIXED（v0.36.57） | 新增 `maxRecordingQuerySpanMS=26h` 与 `parseRecordingRange`，`/api/recordings` 与 `/api/timeline` 共用；非法返回 400 中文消息 | 24h 合法 200；结束≤开始 400；27h 400；负值 400；开放上界 200 |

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
| KJ-UI-R33-006 | 概览在线口径/重复横幅 | OPEN（本轮未触碰） | R33 |
| KJ-R34-003 | 生产实时 AI 目标触发未在窗口内自然出现 | OBSERVING | R34 |
| KJ-R37-006 | 生产 record_mode 曾被改为 ai_targets 约 8 分钟（负责人确认本人操作） | OBSERVING（无新证据） | R37 |
| KJ-R44-001 | 异地低带宽镜头 WS/MSE 起播短暂「缓冲中」 | OBSERVING（P3） | R44 |

## 三、生产只读巡检记录（部署前后）

- 部署前（2026-12-18T18:06Z，v0.36.56）：settings `record_mode=ai_targets`、`ai_enabled=true`、`ai_target_classes=[person,vehicle,pet]`、`ai_target_pre_sec=5`、`ai_target_post_sec=10`、`ai_target_fallback=true`、`event_clip_enabled=true`、`live_codec=h264`、`live_height=720`；5 相机 6 镜头（indoor + Yard 双镜头 + 3 台异地 auto 镜头）。
- 部署后（18:12Z，v0.36.57）：配置读回一致；guard post 0 FAIL；pipeline 6 镜头帧推进；短片队列 pending=0 total=18669；3 个 AI 镜头 PASS_IDLE。
- 巡检窗口内 `WARN event clip failures failed=138` 为历史遗留失败项的汇总（队列 pending=0、新短片仍 ready），已记录待下一轮清理；本轮未删除任何失败记录。
- 验收后（18:39Z）只读复测：主题、回放、同步、事件与诊断见 `verify-after.json`。

## 四、NOT_RUN / 未验证

- 生产故障注入（断网、杀 ffmpeg、磁盘满）：NOT_RUN（未在负责人未批准的情况下对生产做破坏性故障注入）。
- Safari / Firefox 下的主题、同步与回放：NOT_RUN（验收使用真实 Chrome）。
- Yard 移动事件 ≥30 分钟现场观察：NOT_RUN（改用真实历史窗口：近 24 小时事件 + 60 分钟诊断计数）。
- 生产窗口内 `environment_change` 自然正例：NOT_RUN（当前为 0 条；由单测 `TestClassifyEnvironmentChangeOnLumaJump` 覆盖）。
- 6 路同步生产验收：NOT_RUN（生产只做了 4 路同步点击序列；6 路仅节点单测与布局检查）。
- 生产历史短片回填写入：NOT_RUN（未获得对历史批量写入的批准，仅保留只读预览能力）。
- 录像未闭合文件的只读回放：未实现（当前只显示“正在写入，尚未闭合”状态）。
