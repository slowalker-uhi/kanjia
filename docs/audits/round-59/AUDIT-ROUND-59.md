# Round 59 审计登记册（AUDIT-ROUND-59）

登记时间：2026-12-23（UTC+8）；基线 **v0.36.77**（`b52f0c5`，生产 BEFORE）→ 交付 **v0.36.78**（`750ea4c`）+ **v0.36.79**（`b89f652`，生产 AFTER）。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`DEFERRED`、`NOT_RUN`。

## 一、本轮新条目与旧条目更新

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R59-001 | 受保护录像段卡住保留清理头部（容量回收饥饿 / 查询失败空保护 / TOCTOU） | R59 源码审计（提示词 P1） | 源码 + 单元测试 | 2026-12-22 | 每次清理 | 跳过受保护段继续推进；保护查询失败时不删除受保护录像；删除前再次校验；无法回收时给出明确告警 | v0.36.78：enforceRetention 改为键集分页（SegmentsBeforeAfter/OldestSegmentsAfter，最多 200 页），跳过受保护段继续推进；EventProtection 查询失败 → 记录告警并跳过原始录像保留清理；每段删除前再查 EventProtection（TOCTOU）；removeSegment 返回 bool 仅统计真正删除；仍超水位时 raiseAlert disk_low subject retention「容量回收暂停」并在恢复后 resolve | 旧实现分页头受保护即提前 return，可能永久无法回收或误删；修复后可越过受保护段回收旧段，无法回收时有告警 | P1 | CODE_FIXED + RELEASED + DEPLOYED + LAB_VERIFIED（单元测试；真实磁盘压力注入 NOT_RUN） | internal/runtime/retention59_test.go（500 受保护 + 1 尾部被删；告警触发）；internal/store/event_protection_test.go（键集遍历）；quick/gate 测试 | enforceRetention 旧循环 removed==0 即 return；EventProtection 错误只日志继续；删除与保护检查非原子 | FIXED（v0.36.78） | 真实低磁盘/水位场景仍建议后续 LAB 注入验证；告警 detail 不含私密路径 | 受保护段不阻塞回收；无法回收时磁盘告警出现 |
| KJ-R59-002 | 非目标证据保护窗口使用固定 ±5s/10s 而非实际申请窗口；规则事件未进清理类型表 | R59 源码审计 | 源码 + 单元测试 | 2026-12-22 | 每事件 | 保护窗口按实际申请的证据窗口；清理扫描覆盖所有规则事件类型 | v0.36.78：motion/AI 非目标/规则事件创建或延长时持久化 evidence_from_ms/evidence_to_ms（由已应用 pre/post 计算）；EventProtection 优先使用 evidence 列；eventTypeOrder 加入 rules.KindInclude/KindLine/KindDwell；ExtendEventEvidence 只扩不缩 | 旧实现证据事件保护窗口可能与实际申请不一致、规则事件可能永不清理；修复后一致 | P1 | CODE_FIXED + RELEASED + DEPLOYED + LAB_VERIFIED（store 单元测试） | TestEventProtectionCoversPolicyAndEvidenceWindows；TestExtendEventEvidenceGrowsWindow；TestRetentionWalksPastProtectedPage | store.EventProtection 仅 policy/start-end 固定 padding；eventTypeOrder 缺规则类型 | FIXED（v0.36.78） | 旧事件无 evidence 列回退旧窗口（兼容） | 证据窗口与实际申请一致；规则事件可被清理 |
| KJ-R59-003 | 封面评分用单帧纹理梯度，静态纹理背景胜过真实运动；旧好封面可能被覆盖 | R59 源码审计（提示词 P1） | 源码 + 单元测试 + 生产重选 | 2026-12-22/23 | 每事件 | 封面优先局部真实运动/目标帧；更优旧封面保留；无更优候选保留旧图并提示 | v0.36.78：新增 coverEvidenceOf（8px 亮度网格相邻帧差分、最大 4-连通变化区域、全局变化>0.5 判为曝光变化 Score=0）；reselectThumb 取 5 个候选 + 前一帧，要求 0.01≤ChangedRatio≤0.5、RegionRatio≥0.02、Luma 12..248，评分 = 区域分数 + 距离小加成；已标记 trigger_visible/target_present 不自动覆盖；无候选回退旧封面并返回 no_better_frame | 旧单帧梯度偏好纹理背景；修复后真实运动区域胜出 | P1 | CODE_FIXED + RELEASED + DEPLOYED + LAB_VERIFIED（单元测试）+ PROD_VERIFIED（25088 重选 202→ready，quality motion_nearby） | internal/runtime/cover59_test.go（纹理静态 35 分 vs 局部运动 5.83 → 全局判 0）；probe-after.json reselect | contentScore 单帧平均梯度；reselect 不比较旧封面/相邻帧 | FIXED（v0.36.78） | 内容质量标记为 motion_nearby（启发式），非目标识别；目标级验证仍靠同帧检测 | 纹理背景不再胜出；旧好封面不被覆盖 |
| KJ-R59-004 | 重选封面来源只用 RecordingsDir、未校验 closed/error；旧封面删除无根目录约束 | R59 源码审计 | 源码 | 2026-12-22 | 每次重选 | 候选来源与在线接口一致的根目录与闭合/无错误/可读校验；旧封面删除限制在封面根目录 | v0.36.78：rawSegmentForAnchor 接受 RecordingsDir+ArchiveDir 并要求 Closed && Error==""；reselect 旧图删除改为 safeMediaFile(ThumbsDir, path) 限定 | 旧实现归档段不可用/可能选未闭合段；修复后一致 | P1 | CODE_FIXED + RELEASED + DEPLOYED + LAB_VERIFIED（代码路径 + 25088 生产重选） | thumbs.go rawSegmentForAnchor/reselectThumb；probe-after.json | 旧代码只查 RecordingsDir 与 os.Remove 旧路径 | FIXED（v0.36.78） | archive 候选在生产未单独构造样本（KJ-R58-005 仍 OPEN） | 归档/闭合校验生效；删除限制根目录 |
| KJ-R59-005 | 证据窗口事件在覆盖/原因链上缺字段或误报（raw_media_state/record_disabled/expired） | R59 源码审计 | 源码 + 单元测试 | 2026-12-22 | 每事件 | 证据窗口事件纳入 canonical 输入与覆盖计算；raw 状态原因可解释 | v0.36.78：covinput 增加 HasEvidence/EvidenceInput/EvidenceResult；event_coverage 对 evidence 事件也计算覆盖；rawMediaContract 重写（uncovered 原因 record_disabled/unknown/writing/expired/file_missing/no_overlap/not_recorded）；lensErr 条件含 HasPolicy||HasEvidence | 旧实现证据事件覆盖为空、原因误报；修复后可解释 | P1 | CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（200 新事件 available/ok） | probe-after.json（200/200 available、ok）；covinput/httpapi 测试 | event_coverage 只对 hasPolicy 计算覆盖；rawMediaContract 分支不全 | FIXED（v0.36.78） | 历史事件保持 unknown（诚实） | 证据事件覆盖与原因正确 |
| KJ-R59-006 | 合并卡片仅代表行状态；详情当前封面不可见/重选结果不刷新 | R59 源码审计（提示词 P2） | 源码 + 生产页面 | 2026-12-22/23 | — | 成员状态独立；详情显示当前封面并在重选后原地刷新 | v0.36.78：详情新增「当前封面」小图（thumb 播放时也显示），重选改为有界轮询并在原地刷新、失败保留旧图；合并卡片 group() 成员状态未改（KJ-R58-006 仍 OPEN） | 部分修复 | P2 | CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（封面小图加载；重选结果刷新） | flow-after.json；dbg_cover.py（naturalWidth 2560） | events.js group 复制代表行；详情缺当前封面 | PARTIAL（v0.36.78/.79） | 合并卡片成员展开留待后续（KJ-R58-006） | 详情当前封面与重选结果可见 |
| KJ-R59-007 | 详情「当前封面」小图 URL 重复拼接查询参数导致 401、显示「封面文件缺失」 | R59 生产 UI 复核（v0.36.78 AFTER flow） | 生产 v0.36.78 | 2026-12-23 00:13–00:40Z | 所有事件详情 | 当前封面小图正常加载 | v0.36.78 coverCellHTML 在 thumbURL 已带 `&t=` 后再拼 `?v=`，令牌被截断 → 401 → onerror 替换为「封面文件缺失」；v0.36.79 改为直接使用 thumbURL(e,0)；生产 v0.36.79 实测 24811 封面 complete=true naturalWidth=2560、thumb HTTP 200 | 小图无法显示，误导为封面缺失 | P2 | CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED | dbg_cover.py 输出；flow-after.json 无「封面文件缺失」；CI 51209987267 / release 51209995114 / integration 51210087511 | URL 拼接顺序错误 | FIXED（v0.36.79） | 无 | 封面小图加载 200 且宽度>0 |

## 二、旧条目更新与延续

| ID | 现状 | 说明 |
|---|---|---|
| KJ-R53-006 | OPEN / OBSERVING | AI_TARGET 历史 pre 缺失 107（v0.36.79 审计口径 714 ended，full 591/partial 123）；本轮无新自然 AI_TARGET 前置窗口的逐帧解码证明；不关闭 |
| KJ-R58-005 | OPEN（DEFERRED） | 归档目录封面候选未单独在生产验证（本轮 rawSegmentForAnchor 已支持 archive，但未构造归档样本） |
| KJ-R58-006 | OPEN（DEFERRED） | 合并卡片成员状态仍未实现（KJ-R59-006 仅完成详情当前封面/重选结果） |
| KJ-R59-006 | PARTIAL | 详情部分已交付；合并卡片成员部分仍 OPEN |

## 三、R58 审计文字勘误（不改历史文件，仅补充）

- R58 审计记录中的 R57 生产探测时间存在 12:29Z 与 11:29Z 两种写法：实际只读探测脚本记录为 **2026-12-22T11:29:30Z**；12:29Z 为笔误。
- R58 审计中描述 R57 样本（24510/24508/24507/24506/24505/24504/24503 + 24509）来自 v0.36.76 生产；v0.36.77 尚未部署（R57 交付 v0.36.75/.76），版本归属以 R57 报告为准。
- R59 未回改 R58 文件内容；两处勘误以本节为准。

## 四、历史条目状态表（跨轮携带，原样保留）

| ID | 标题 | 状态 | 轮次 |
|---|---|---|---|
| KJ-R58-001 | AI 目标模式下普通事件（运动/规则/非目标 AI）没有原始录像证据 | R57 用户反馈 + R58 只读探测 | 生产（3 个 ai_targets 镜头） | 2026-12-22 12:29Z 探测（v0.36.76） | 24510/24508/24507/24506/24505/24504/24503 均为 motion，raw_status none、policy None、clip 多数 ready；24509 person 为 raw full | 允许录像的镜头里，所有可见有效事件都应有对应原始录像证据 | v0.36.77：motion/rule/未启用目标类的 AI 事件在创建时向录制器申请有界证据窗口（沿用镜头已应用 pre/post）；新自然运动事件 24810/24811 raw_status full、raw_media_state available、recording_intent evidence、clip ready、thumb_quality motion_nearby | 修复前普通事件仅短片无原始录像；修复后新事件有原始录像 | P1 | CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（新自然运动事件索引级；真实文件解码未做） | probe-events.json（24510 等 raw none/policy None）；probe-after2.json（24810/24811 full/available/evidence）；TestAITargetsNoteEvidenceArmsBoundedWindow | 录制器 ai_targets 只在 NoteTarget 时 arm；NoteMotion 不 arm；运动/规则事件未申请证据窗口 | FIXED（v0.36.77） | 继续观察新事件；证据窗口受 16MiB ring/GOP 与已应用 pre/post 限制，超限时按真实缺口报告 | 新自然运动/规则事件 raw 证据可播 |
| KJ-R58-002 | 事件保留与原始录像清理互相独立（事件存活期内原始录像可能被保留策略删除） | R58 源码审计 | 源码 / 生产只读 | 2026-12-22 | 每次保留清理 | 存活事件证据窗口覆盖的录像段不被普通保留/容量回收删除；事件过期/删除后释放；共享段按最大截止时间 | v0.36.77 新增 store.EventProtection（policy 事件 first_seen-pre..last_confirm+post，非 policy 事件 start-5s..end+10s），enforceRetention 跳过受保护段，全部受保护时停止回收 | — | P1 | CODE_FIXED + RELEASED + DEPLOYED（生产保护逻辑未单独注入验证） | TestEventProtectionCoversPolicyAndEvidenceWindows；httpapi/recorder/store 测试；guard post 0 failures | enforceRetention 只按 RetainDays 与 watermark 删段，不看事件依赖 | FIXED（v0.36.77） | 容量紧急回收/手动清理路径的优先级预算未在 LAB 注入验证（NOT_RUN） | 存活事件窗口内段不被普通清理删除 |
| KJ-R58-003 | raw_status=none 被一律显示为「原始录像未保留」，不能解释真实原因 | R57 用户反馈 + R58 源码审计 | 生产只读 | 2026-12-22 | 卡片 7/8 显示「原始录像未保留」 | 区分写入中/文件缺失/录像关闭/计划未允许/已过期/状态未知等原因 | v0.36.77 新增 raw_media_state/raw_reason_code/raw_evidence_level/recording_intent/event_anchor_ms 字段与 rawMediaContract；卡片 rawText=rawLabel，rawIndexText 展示状态+原因 | — | P1 | CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（接口字段；生产新事件 available/ok、旧事件 unknown） | probe-after2.json（24810/24811 coverage raw_media_state available/ok/evidence）；audit-after.json（200 条：available 56、unknown 141、partial 3）；events.js 语法/导入检查 | card 直接按 raw_status==="none" 写文案；API 无原因字段 | FIXED（v0.36.77） | 历史无原因事件保持 unknown（诚实） | 新事件与旧事件均显示可解释状态 |
| KJ-R58-004 | 封面不保证含触发目标；已就绪空封面无法重选；文件名同毫秒冲突 | R58 源码审计 + R57 反馈 | 源码 / 生产只读 | 2026-12-22 | 每事件 | 封面优先真实触发内容；支持已就绪封面单事件重选，失败保留旧封面；文件名唯一 | v0.36.77：thumb_quality（motion_nearby/target_present 等）；文件名 `%d-%d.jpg` 唯一序号 O_EXCL；`POST /api/events/{id}/thumb/reselect`（6 候选、内容评分、JPEG 校验、CAS、失败恢复旧状态/旧路径）；生产 24811 reselect 202 → thumb_path 变为 24811-r1.jpg、thumb_quality motion_nearby | 修复前空封面无法重选；修复后可单事件重选并保留旧图 | P1 | CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（重选接口与 CAS 替换；空封面→含目标的内容改善未验证） | probe-after2.json（202 accepted；after thumb_path 24811-r1.jpg）；httpapi/runtime 测试；events.js reselect 按钮 | 旧逻辑仅 unavailable/missing/failed 允许修复；extractRepresentativeFrame 取 50/25/75% 首个可解码帧；文件名 lens/date/UnixMilli.jpg | FIXED（v0.36.77） | 内容评分为启发式（平均亮度梯度），不识别具体目标；新封面标 motion_nearby | 已就绪空封面可重选且失败保留旧图 |
| KJ-R58-005 | 回填/封面候选的来源根目录与 R57 canonical 不一致 | R58 源码审计 | 源码 | 2026-12-22 | — | API/worker/来源根目录/原因/文件身份统一 | 本轮 reselect 通过 resolveThumbSource 复用既有 raw/clip 来源；未全面统一 thumbs.go/thumbframe.go 的 RecordingsDir-only 限制（archive 目录支持仍缺） | — | P2 | SOURCE_CONFIRMED（未修复） | 源码（thumbs.go rawSegmentForAnchor 只接受 RecordingsDir；thumbframe extractAnchorFrame 只接受 RecordingsDir） | 旧代码仅支持 RecordingsDir | OPEN（DEFERRED） | 后续轮次统一 archive 根目录与 closed/error/readable 过滤 | archive 录像可作为封面候选来源 |
| KJ-R58-006 | 合并卡片媒体状态只取代表行 | R58 源码审计 | 源码 | 2026-12-22 | — | 合并卡片展示成员可播数量/各自状态 | 未修改 events.js group() 逻辑（仍取代表行） | — | P2 | SOURCE_CONFIRMED（未修复） | 源码 | group 复制最新行 | OPEN（DEFERRED） | 下一轮补成员状态聚合与展开 | 合并卡片不误导成员状态 |
| KJ-R53-006 | AI_TARGET 预录在确认延迟下丢失（pre-roll） | R53–R57 | 生产 | 2026-12-22 | 历史 106 条 pre_missing 未回填 | 新自然目标事件 pre 段真实可播 | 本轮未改动目标录制 pre-roll 逻辑；未做新自然 AI_TARGET 事件帧级验证（NOT_RUN） | 历史缺口仍在 | P1 | OPEN（OBSERVING） | R57 审计数据；本轮仅运动/规则证据验证 | R54-001 修重复扣减；R55-002 改媒体锚点（estimated） | OPEN | 继续只读观察新自然 AI_TARGET 事件 | 新自然目标事件 pre 真实可播 |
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

## 五、生产巡检记录

- 生产 v0.36.79（`b89f652`，image `46223e3f26e9…`）2026-12-23T00:47:11Z 启动，restarts=0；回滚镜像 v0.36.78（`528951affa8a`）。
- guard pre：0 failures（备份 kanjia-20261223-084536.db）；guard post：0 failures；历史 3-way 覆盖 parity PASS（15 windows，matched_impl_batches=17）；recent parity NO_SAMPLE（15 条 before_instance_start）；clip queue pending=0 total=23887；hard failed=0 recoverable=414（WARN）；文件核实 23887/23887、unverified=516、missing=0、unknown=0；pipeline 6 lenses 10517 frames；无新增 ERROR。
- 审计口径（列表 API 扫描 6000）：v0.36.77 BEFORE 697 ended（full 575/partial 122，pre_missing_any 106，raw full 689/partial 8，anchor estimated 143）；v0.36.79 AFTER 714 ended（full 591/partial 123，pre_missing_any 107，p95 5000ms，raw full 706/partial 8，anchor estimated 165，evidence index_only 714）。
- 新自然队列（v0.36.78 实例 uptime 29409s 内 200 条）：motion 187/person 8/vehicle 5；raw_media_state available 200、raw_reason ok 200；intent evidence 187/target 13；clip ready 199/partial 1；thumb_quality motion_nearby 187/target_present 13。
- 封面重选：event 25088（motion）POST → 202 → 最终 ready、`3/25088-r1.jpg`、quality motion_nearby、source raw_segment、attempt 1、requested_mode reselect。
- v0.36.79 生产实测：event 24811 详情当前封面图片 naturalWidth=2560，thumb HTTP 200；flow-after 无「封面文件缺失」。

## 六、未运行 / 限制

- Rust `cover-score` 模块：NOT_RUN（本轮未实现；Go 侧局部运动证据已落地）。
- UI harness / LAB 合成媒体：NOT_RUN（本轮未更新/未运行 harness）。
- 真实磁盘压力/容量回收注入：仅单元测试（LAB_VERIFIED 单元级）；生产未做故障注入。
- 归档封面候选生产样本（KJ-R58-005）：未验证。
- 合并卡片成员状态（KJ-R58-006）：未实现。
- 新自然 AI_TARGET 前录逐帧解码证明：本轮无合格新样本，KJ-R53-006 保持 OPEN。
