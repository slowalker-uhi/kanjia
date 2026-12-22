# Round 58 审计登记册（AUDIT-ROUND-58）

登记时间：2026-12-22（UTC+8）；基线 **v0.36.76**（`c91fc31`，生产 BEFORE）→ 交付 **v0.36.77**（`b52f0c5`，生产 AFTER）。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`DEFERRED`、`NOT_RUN`。

## 一、本轮新条目与旧条目更新

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R58-001 | AI 目标模式下普通事件（运动/规则/非目标 AI）没有原始录像证据 | R57 用户反馈 + R58 只读探测 | 生产（3 个 ai_targets 镜头） | 2026-12-22 12:29Z 探测（v0.36.76） | 24510/24508/24507/24506/24505/24504/24503 均为 motion，raw_status none、policy None、clip 多数 ready；24509 person 为 raw full | 允许录像的镜头里，所有可见有效事件都应有对应原始录像证据 | v0.36.77：motion/rule/未启用目标类的 AI 事件在创建时向录制器申请有界证据窗口（沿用镜头已应用 pre/post）；新自然运动事件 24810/24811 raw_status full、raw_media_state available、recording_intent evidence、clip ready、thumb_quality motion_nearby | 修复前普通事件仅短片无原始录像；修复后新事件有原始录像 | P1 | CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（新自然运动事件索引级；真实文件解码未做） | probe-events.json（24510 等 raw none/policy None）；probe-after2.json（24810/24811 full/available/evidence）；TestAITargetsNoteEvidenceArmsBoundedWindow | 录制器 ai_targets 只在 NoteTarget 时 arm；NoteMotion 不 arm；运动/规则事件未申请证据窗口 | FIXED（v0.36.77） | 继续观察新事件；证据窗口受 16MiB ring/GOP 与已应用 pre/post 限制，超限时按真实缺口报告 | 新自然运动/规则事件 raw 证据可播 |
| KJ-R58-002 | 事件保留与原始录像清理互相独立（事件存活期内原始录像可能被保留策略删除） | R58 源码审计 | 源码 / 生产只读 | 2026-12-22 | 每次保留清理 | 存活事件证据窗口覆盖的录像段不被普通保留/容量回收删除；事件过期/删除后释放；共享段按最大截止时间 | v0.36.77 新增 store.EventProtection（policy 事件 first_seen-pre..last_confirm+post，非 policy 事件 start-5s..end+10s），enforceRetention 跳过受保护段，全部受保护时停止回收 | — | P1 | CODE_FIXED + RELEASED + DEPLOYED（生产保护逻辑未单独注入验证） | TestEventProtectionCoversPolicyAndEvidenceWindows；httpapi/recorder/store 测试；guard post 0 failures | enforceRetention 只按 RetainDays 与 watermark 删段，不看事件依赖 | FIXED（v0.36.77） | 容量紧急回收/手动清理路径的优先级预算未在 LAB 注入验证（NOT_RUN） | 存活事件窗口内段不被普通清理删除 |
| KJ-R58-003 | raw_status=none 被一律显示为「原始录像未保留」，不能解释真实原因 | R57 用户反馈 + R58 源码审计 | 生产只读 | 2026-12-22 | 卡片 7/8 显示「原始录像未保留」 | 区分写入中/文件缺失/录像关闭/计划未允许/已过期/状态未知等原因 | v0.36.77 新增 raw_media_state/raw_reason_code/raw_evidence_level/recording_intent/event_anchor_ms 字段与 rawMediaContract；卡片 rawText=rawLabel，rawIndexText 展示状态+原因 | — | P1 | CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（接口字段；生产新事件 available/ok、旧事件 unknown） | probe-after2.json（24810/24811 coverage raw_media_state available/ok/evidence）；audit-after.json（200 条：available 56、unknown 141、partial 3）；events.js 语法/导入检查 | card 直接按 raw_status==="none" 写文案；API 无原因字段 | FIXED（v0.36.77） | 历史无原因事件保持 unknown（诚实） | 新事件与旧事件均显示可解释状态 |
| KJ-R58-004 | 封面不保证含触发目标；已就绪空封面无法重选；文件名同毫秒冲突 | R58 源码审计 + R57 反馈 | 源码 / 生产只读 | 2026-12-22 | 每事件 | 封面优先真实触发内容；支持已就绪封面单事件重选，失败保留旧封面；文件名唯一 | v0.36.77：thumb_quality（motion_nearby/target_present 等）；文件名 `%d-%d.jpg` 唯一序号 O_EXCL；`POST /api/events/{id}/thumb/reselect`（6 候选、内容评分、JPEG 校验、CAS、失败恢复旧状态/旧路径）；生产 24811 reselect 202 → thumb_path 变为 24811-r1.jpg、thumb_quality motion_nearby | 修复前空封面无法重选；修复后可单事件重选并保留旧图 | P1 | CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（重选接口与 CAS 替换；空封面→含目标的内容改善未验证） | probe-after2.json（202 accepted；after thumb_path 24811-r1.jpg）；httpapi/runtime 测试；events.js reselect 按钮 | 旧逻辑仅 unavailable/missing/failed 允许修复；extractRepresentativeFrame 取 50/25/75% 首个可解码帧；文件名 lens/date/UnixMilli.jpg | FIXED（v0.36.77） | 内容评分为启发式（平均亮度梯度），不识别具体目标；新封面标 motion_nearby | 已就绪空封面可重选且失败保留旧图 |
| KJ-R58-005 | 回填/封面候选的来源根目录与 R57 canonical 不一致 | R58 源码审计 | 源码 | 2026-12-22 | — | API/worker/来源根目录/原因/文件身份统一 | 本轮 reselect 通过 resolveThumbSource 复用既有 raw/clip 来源；未全面统一 thumbs.go/thumbframe.go 的 RecordingsDir-only 限制（archive 目录支持仍缺） | — | P2 | SOURCE_CONFIRMED（未修复） | 源码（thumbs.go rawSegmentForAnchor 只接受 RecordingsDir；thumbframe extractAnchorFrame 只接受 RecordingsDir） | 旧代码仅支持 RecordingsDir | OPEN（DEFERRED） | 后续轮次统一 archive 根目录与 closed/error/readable 过滤 | archive 录像可作为封面候选来源 |
| KJ-R58-006 | 合并卡片媒体状态只取代表行 | R58 源码审计 | 源码 | 2026-12-22 | — | 合并卡片展示成员可播数量/各自状态 | 未修改 events.js group() 逻辑（仍取代表行） | — | P2 | SOURCE_CONFIRMED（未修复） | 源码 | group 复制最新行 | OPEN（DEFERRED） | 下一轮补成员状态聚合与展开 | 合并卡片不误导成员状态 |
| KJ-R53-006 | AI_TARGET 预录在确认延迟下丢失（pre-roll） | R53–R57 | 生产 | 2026-12-22 | 历史 106 条 pre_missing 未回填 | 新自然目标事件 pre 段真实可播 | 本轮未改动目标录制 pre-roll 逻辑；未做新自然 AI_TARGET 事件帧级验证（NOT_RUN） | 历史缺口仍在 | P1 | OPEN（OBSERVING） | R57 审计数据；本轮仅运动/规则证据验证 | R54-001 修重复扣减；R55-002 改媒体锚点（estimated） | OPEN | 继续只读观察新自然 AI_TARGET 事件 | 新自然目标事件 pre 真实可播 |

## 二、上一轮结论修正（Round 57）

- R57 的「新自然事件验收」基于 v0.36.72 部署后 3 条 person 事件（24032/24033/24038），均为索引级 full/pre_state satisfied，anchor estimated、evidence index_only；帧级解码与浏览器实际播放未验证。
- R57 的 UI harness 122/122 与 BEFORE/AFTER 截图（v0.36.74/v0.36.76）保留；R58 BEFORE 截图直接取自 R57 AFTER（同版本 v0.36.76），未重新采集。
- R57 的 Rust 三端 parity 为只读历史队列 15 窗口（Go API/CLI + Rust vs Python），不代表全部事件或实时路径。

## 三、历史条目状态表（跨轮携带，沿用 R57）

| ID | 标题 | 状态 | 最近轮次 |
|---|---|---|---|
| KJ-R57-001 | 事件原始录像受控抽查与采样点跳转 | FIXED（v0.36.75/.76） | R57 |
| KJ-R57-002 | 前录跳转/覆盖区展示误导、刷新重建详情 | FIXED（v0.36.75） | R57 |
| KJ-R57-003 | canonical 输入来源不一致（API vs guard） | FIXED（v0.36.75） | R57 |
| KJ-R57-004 | 三端协议校验不严 | FIXED（v0.36.75） | R57 |
| KJ-R57-005 | 短片占用共享路径漏累计、guard inventory | FIXED（v0.36.75） | R57 |
| KJ-R57-006 | guard eligibility 键名/RC 后缀粘连 | FIXED（工具 83eaaf9） | R57 |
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
| KJ-R45-001 | camera-2 双镜头 16:48 之后无可播录像（RECORD_POLICY_IDLE） | OBSERVING（已解释） | R45 |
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
| KJ-R47-001 | 相机级 stalled 被音频帧刷新：逐镜头视频停滞时相机看门狗不重连 | FIXED（v0.36.62）→ PROD_VERIFIED；自动恢复仅 LAB_VERIFIED | R49 |
| KJ-R48-001 | 回放/同步页缺少密度控制 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-002 | `DualVideo` 两个 `<video>` 初始都可见，首帧前出现无效黑色舞台 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-003 | 同步页切换布局/聚焦时重建分屏 DOM，重复请求同一段媒体 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-004 | 日期条在窄屏无法滚动、日期输入挤出页面 | FIXED（v0.36.60）→ PROD_VERIFIED | R48 |
| KJ-R48-005 | `.pb-stage video` 与 `.fit-cover` 规则被字面 `\n` 合并 | CODE_FIXED（v0.36.60） | R48 |
| KJ-R48-006 | v0.36.60 聚焦密度在 ≤900px 隐藏侧栏 | FIXED（v0.36.61）→ PROD_VERIFIED | R48 |
| KJ-R49-001 | 部署后 `deploy_guard post` 误报目标窗口缺段、启动日志固定 10 分钟窗口 | FIXED（`47bd8a9`）→ PROD_VERIFIED | R49 |
| KJ-R49-002 | 静止新目标首次确认前无静止帧复核 | FIXED（v0.36.63）→ PROD_VERIFIED | R49 |
| KJ-R50-001 | 回放工作台键盘快捷键在点击画面/空白处后失效 | FIXED（v0.36.65）→ PROD_VERIFIED | R50 |
| KJ-R50-002 | 回放工作台初始加载后 URL 未同步工作区状态 | FIXED（v0.36.65）→ PROD_VERIFIED | R50 |
| KJ-R51-001 | 事件缩略图生成静默失败 | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-002 | 快照与短片状态混用，SSE 实时事件缺派生状态 | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-003 | 实时事件发布早于 `registerEventClip` 导致 SSE `clip_state=none` | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-004 | 前端缺快照/短片有界轮询与缩略图版本化 | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-005 | 缩略图接口对所有非 ready 一律 404 + 长缓存 | FIXED（v0.36.66）→ PROD_VERIFIED | R51 |
| KJ-R51-006 | 历史 24 条旧事件缩略图缺失且 `raw_status=none` | DEFERRED → R53 起提供显式代表封面入口（KJ-R53-001）；不批量回填 | R53 |
| KJ-R52-001 | 快照失败/缺失没有用户可控的单事件重新生成入口 | FIXED（v0.36.67）→ PROD_VERIFIED（安全路径）；R53 扩展双来源 | R53 |
| KJ-R52-002 | 队列拥塞被写成「原始录像未覆盖」 | FIXED（v0.36.67） | R52 |
| KJ-R52-003 | 终态→pending 没有带尝试号的 CAS 和冷却 | FIXED（v0.36.67）；R53 补齐边界（KJ-R53-002/004） | R53 |
| KJ-R52-004 | 详情缺少快照修复状态/原因/冷却的可读展示 | FIXED（v0.36.67）→ PROD_VERIFIED | R52 |
| KJ-R52-005 | 快照回填写文件无唯一命名/解码校验、错误码不全 | FIXED（v0.36.67）；R53 更正“解码校验”为完整解码（KJ-R53-003） | R53 |
| KJ-R52-006 | 生产历史 24 条 unavailable 事件全部 raw_status=none | 结论维持；R53 提供代表封面（非触发时刻）路径，PROD_VERIFIED 1 条 | R53 |

## 四、生产巡检记录（Round 58）

- 2026-12-22 11:29Z（v0.36.76）只读探测：settings record_mode ai_targets；3 个录制镜头（camera-1/lens-1、camera-2/lens-1、camera-2/lens-2），recorders idle，pre_ms 约 6.5–7.9s；事件 24510/24508/24507/24506/24505/24504/24503 为 motion、raw none、policy None、clip 多数 ready；24509 person raw full。
- 2026-12-22 12:32Z 部署 v0.36.77（镜像 9ddaf1e6…，in-image binary 8bd4f150…，restarts 0）。
- 12:35–12:42Z 只读探测：新运动事件 24810/24811（camera-1/lens-1）raw_status full、raw_media_state available、raw_reason_code ok、recording_intent evidence、clip ready、thumb_quality motion_nearby；24809（部署前 12:31:58Z）unknown；POST /api/events/24811/thumb/reselect → 202 accepted，thumb_path 更新为 24811-r1.jpg、thumb_quality motion_nearby。
- 12:42Z 事件审计（最近 200 条）：motion 164 / person 36；raw_media_state available 56、unknown 141、partial 3；recording_intent evidence 10、target 3、none 187；clip ready 199、failed 1；thumb_quality motion_nearby 10、target_present 3、none 187。
- guard post：0 failures；historical parity PASS 15 窗口 matched_impl_batches=17；recent parity NO_SAMPLE（15 条均 before_instance_start）；clip queue pending 0 total 23603；hard failed 0、recoverable 416（WARN）；clip files verified 23603/23603、unverified 516、missing 0、unknown 0；pipeline 6 lenses 158471 frames；running binary matches。

## 五、NOT_RUN / 限制

- Rust `cover-score` 模块本轮未实现（NOT_RUN）；现有 verify-jpeg / timeline / media-verify 行为未改。
- UI harness 本轮未运行（NOT_RUN）；仅 JS 语法/导入/编码检查与生产真实截图（33+33）。
- LAB 合成媒体测试（LAB_VERIFIED）本轮未做；证据为生产只读探测与 Go 单元测试。
- 「空封面 → 含目标封面」的真实前后对比未验证；重选接口在真实已就绪封面（24811）上验证了 202 → CAS 替换。
- 事件证据窗口上限依赖 16MiB ring/GOP 与已应用 pre/post；本轮未做容量压力注入。
- 归档目录封面候选、合并卡片状态（KJ-R58-005/006）留待后续轮次。
