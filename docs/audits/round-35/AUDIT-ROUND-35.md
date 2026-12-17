# 问题登记册 · Round 35

> 轮次：Round 35（AI 目标录像可靠性、状态与证据闭环）　版本：`v0.36.44`（`d183cb3`）
> 说明：本册是本轮新问题与历史问题当前状态的统一登记；历史问题沿用原 ID 与原定义，只更新状态。Round 34 登记册在 git 历史（`d3880d9:docs/audits/round-34/AUDIT-ROUND-34.md`），Round 33 及更早条目同样在 git 历史中。

---

## 一、本轮问题（KJ-R35-NNN）

### KJ-R35-001 — 预缓冲只保留最后一个 GOP，5–30 秒预录无法保证；丢弃单帧可能破坏参考链
- 发现来源：外部复审 Round 34 报告 + 源码核查（`internal/recorder/recorder.go:689–719`）
- 环境：源码 `v0.36.43`（`ccf3676`）
- 频次：确定性（每次遇到带参数关键帧即发生）
- 预期：AI 目标触发时保留目标首次出现前 5 秒（可配置 0–30 秒）的可解码录像，包含完整参考链与参数集
- 实际（旧）：`buffer()` 在遇到带参数关键帧时执行 `r.hold = append(r.hold[:0], f)`，只保留最新 GOP；`len > 2` 条件下从 `hold[1]` 开始裁剪，可能丢掉 P/B 帧依赖；字节预算只在 `len > 2` 时生效，可超出上限
- 业务影响：5 秒预录常只覆盖 1–2 秒；高 GOP 间隔的摄像头几乎无预录；被裁剪的参考链可能导致解码花屏或失败
- 严重度：P1
- 证据等级：源码确认（`SOURCE_FINDING`）→ 修复后单元/媒体复现确认
- 证据（脱敏）：`preroll_ring_test.go`（3 GOP / 12 帧 / `BufMS=5500` / `PreMS=5500`）；`lab_scene.json` 有限场景预录覆盖主体出现前 3934.86 ms、段起点早于首次确认 5730 ms
- 根因：单 GOP 环形缓冲设计，未按整 GOP 保留可解码起点
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：多 GOP 有界环（`gops []gop`），带参数关键帧（或同编码缓存参数）开启新 GOP，`trimHold()` 按整 GOP 淘汰至 `AITargetPre` 窗口，超字节预算逐 GOP 淘汰、极端单 GOP 过大时清空；`open()` 支持缓存参数集；`Params` 类型为 `[][]byte`；预录窗口以首次看到目标（`targetFirstUS`）锚定，额外保留 `aiConfirmGrace=5s`；预录音频暂存并在开段时只写不早于起始帧的包
- 验收标准：多个 GOP 覆盖完整预录窗口；解码无错误；`PreMS`/`BufMS` 可观测；0 秒预录从关键帧起写

### KJ-R35-002 — `takeHold` 在无可用起始帧时清除布防，短暂目标可能丢失触发
- 发现来源：外部复审 + 源码核查（`internal/recorder/recorder.go:508–525`）
- 环境：源码 `v0.36.43`
- 频次：取决于目标出现与关键帧相位（长 GOP 时更明显）
- 预期：目标确认后即使当前帧不是可解码起始关键帧，也在有效触发窗口内保持待写状态，直到下一个关键帧写入、超时或被取消
- 实际（旧）：`NoteMotion()` 调用 `takeHold()` 会清 `armed/targetArmed`；缓冲为空或当前帧非关键帧时目标触发被丢弃；`Manager.NoteTarget/NoteMotion` 可在已禁用镜头上重建录像器
- 业务影响：目标只被确认一两次且恰在 GOP 中间时可能完全没有录像；迟到通知可能复活已停用镜头
- 严重度：P1
- 证据等级：源码确认 → 单测复现确认
- 证据：`TestAITargetsWaitForDecodableStartFrameKeepsArmed`、`TestMotionBriefTriggerBeforeKeyframeStaysArmed`、`TestManagerLateTargetDoesNotReviveDisabledLens`、`TestManagerRoutesAITargets`
- 根因：触发状态与缓冲内容耦合在 `takeHold` 中，缺少「等待起始帧」状态
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`Write()` 在 `seg==nil` 时先判 `len(gops)==0` 直接返回（不取缓冲、不清布防）；有环才 `takeHold()/takeForTarget()`；新增 `WaitingStart` 统计与 `waiting_start` 字段；`Manager.NoteMotion/NoteTarget` 仅在 `!closed && !enabled[lens]` 且模式匹配时创建录像器
- 验收标准：目标确认于非关键帧相位仍能在下一关键帧落盘；`armed` 在落盘前保持；已禁用镜头不被迟到通知复活

### KJ-R35-003 — AI 健康判断只看配置与失败计数：零帧/解码停滞/无推理/计划暂停仍报健康，回退条件不真实
- 发现来源：外部复审 + 源码核查（`internal/runtime/runtime.go:999–1016`）
- 环境：源码 `v0.36.43`
- 频次：在取流断开、解码管线启动慢、推理停滞、计划暂停时确定性发生
- 预期：健康状态基于每镜头每代的真实输入/解码/推理进度；区分健康静默、启动缓冲、计划暂停、无有效帧、推理错误、推理停滞；回退仅在移动管线真实可用时声明；恢复有滞回
- 实际（旧）：`aiTargetsHealthy` 只检查 `cfg.AI.Enabled && aiDet!=nil && aiErr=="" && lensAI!=nil && failStreak<5`；`motionAvailable` 只检查 `motionOn`；回退没有原因说明
- 业务影响：AI 已停摆但界面仍显示健康；`ai_targets` 静默不录；计划暂停被当作故障回退；告警与页面状态失真
- 严重度：P1
- 证据等级：源码确认 → 单测/LAB 复现
- 证据：`TestAIHealthReasons`（安静健康、`no_frames`、`schedule_paused`、无 offers、`inference_stuck`、`inference_error`、`ai_disabled`）、`TestRecordModeStateFallsBackAndRecovers`（15 秒滞回）；LAB 真实模型首轮 19/21 的 `no_frames` 启动宽限修复
- 根因：健康状态缺少进度心跳与分代/宽限/滞回
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`lensAI` 增加 `lastOfferMS/lastStartMS/lastOKMS`，`lensMotion` 增加 `lastFrameMS/startedMS`；`aiTargetsHealth` 返回 `(healthy, reason)`，原因集合 `ai_disabled/ai_unavailable/detect_off/schedule_paused/no_frames/inference_error/inference_stuck`；启动宽限 15 秒、推理宽限 30 秒；回退仅在 `configured==ai_targets && !healthy && AITargetFallback && motionReady && reason ∉ {schedule_paused, no_frames, detect_off}` 成立；`fallbackSince` 实现 15 秒最短保持；`RecordModeState` 增加 `ai_reason/schedule_paused/motion_ready`；`motionAvailable` 要求 `motionOn && planAllows(planMotion) && 最近帧新鲜`
- 验收标准：无帧/停滞/暂停等各自显示正确原因；回退只在真实可用时声明；恢复后经滞回回到 `ai_targets`

### KJ-R35-004 — 运动门控跳过推理导致静止目标收尾过早
- 发现来源：外部复审 + 源码核查（`motionLoop`/`skipInference`）
- 环境：源码 `v0.36.43`
- 频次：目标静止、慢速移动、遮挡、低像素变化时发生
- 预期：保留有意义的已确认目标活动（短时驻足、慢走、车辆进出、动物活动）；不因几秒停顿剪掉关键画面；也不让停放车辆/静止物体/树影永久保持录像
- 实际（旧）：`skipInference(f)` 在门控未移动时跳过推理且不更新 tracker；`targetUS` 只随新确认刷新，静止目标 10 秒后收尾停录
- 业务影响：人站在画面里不动超过 10 秒即停止录像；后续离开/活动不在片内
- 严重度：P1
- 证据等级：源码确认 → 单测/LAB 复现
- 证据：`TestPresenceReconfirmIsBounded`；`lab_presence.json`（3 秒移动叠层 + 27 秒静止人像：段长 44738 ms，静止 12 秒后仍保持打开 19/19 次采样，最后确认后 9996 ms 收尾）
- 根因：门控跳过帧不更新 tracker，没有受控的存在复检
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`lensAI` 增加 `lastMoveMS/lastTargetMS`；`offer()` 在 `moved.Any()` 时记录 `lastMoveMS`，`recordAIEvent` 记录 `lastTargetMS`；`presenceDue()` 仅对配置为 `ai_targets` 的镜头、在最近 60 秒有移动/目标且距上次复检 ≥5 秒时允许一次强制推理（`presenceRuns` 可观测）；复检使用 `gateMoved(..., false)` 与 `attachTracks`，占用补充槽位后立即释放（见 KJ-R35-009）
- 验收标准：静止目标在 60 秒内保持录像；超过 60 秒无移动无确认则收尾；移动镜头与连续模式不受影响

### KJ-R35-005 — 告警与页面把健康等待误判为录像中断；折叠/展开状态不一致
- 发现来源：外部复审 + 源码核查（`internal/runtime/alerts.go:257–266`、`lensstate.js`）
- 环境：源码 `v0.36.43`
- 频次：`ai_targets`/`motion` 镜头健康等待超过约 15 分钟确定性触发；折叠行在空闲时显示「等待关键帧」
- 预期：按生效模式与「是否应有录像」判断异常；健康无目标等待不报 `record_gap`；折叠行与展开卡片共享同一状态词
- 实际（旧）：告警先按 `online && !writing && end>0 && now-end>alertGapGrace` 判断，未区分非连续模式；`lensstate.js` 优先判断 `waiting_keyframe`（空闲录像器为 true）返回「等待关键帧」
- 业务影响：用户被误导以为录像中断；折叠行「等待关键帧」与展开「预缓冲」矛盾
- 严重度：P1
- 证据等级：源码确认 → 单测/UI harness 复现
- 证据：`TestIdleAITargetLensIsNotPaged`、`TestOpenAITargetSegmentStallIsPaged`、`TestOpenMotionSegmentStallIsPaged`、`TestMotionLensIsNotPagedByTheLiveBound`；UI harness「概览统一状态词」通过
- 根因：告警逻辑按连续录像假设写死；前端状态词分散且优先级错误
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`checkAlerts` 中 `expect` 按模式计算（连续=true；`motion/ai_targets` = 有录像器且 `Open || Armed`；`SchedulePaused` → false）；索引缺口仅在 `online && expect && !writing && end>0 && now-end>alertGapGrace` 时报；非连续模式开放段停写超过 45 秒仍报；`lensstate.js` 重写为按模式分支（AI 目标：目标录制中/收尾中/等待起始帧/预缓冲；移动：等待动静/有动静时录像中/停写；连续沿用关键帧逻辑），`media_health.go` 增加 `waiting_start/target_active/target_kind/buf_ms/pre_ms/post_remain_ms/target_ms`
- 验收标准：空闲 AI 目标镜头超过阈值不报 `record_gap`；真正停写/应录未录仍报；折叠与展开状态一致

### KJ-R35-006 — 全局连续录像时设置页看不到 AI 规则；相机页状态不刷新
- 发现来源：外部复审（prod 截图）+ 源码核查（`settings.js:180–318`、`cameras.js:209–330,642+`）
- 环境：生产 `v0.36.43` 截图与源码
- 频次：确定性
- 预期：即使全局默认连续，逐镜头使用 AI 目标时也能直接找到并编辑共用规则，并显示受影响镜头数；相机页状态随轮询实时更新且不破坏正在编辑的表单
- 实际（旧）：`#sAITargetBox` 只在全局 `record_mode==="ai_targets"` 时显示，逐镜头覆盖 AI 目标时被迫改全局默认（会影响所有跟随全局的镜头）；相机页 5 秒轮询只更新部分状态，`record_modes/recorders/AI` 状态不刷新，触发时间与回退徽标过期
- 业务影响：配置路径不合理、易误改全局；页面状态过期，用户无法信任
- 严重度：P1
- 证据等级：生产截图确认 + UI harness 复现
- 证据：UI harness 55/55（`details` 在全局连续下可见可展开、受影响 7 路、5 秒刷新不重载且保留表单状态）
- 根因：R34 把「全局连续时隐藏规则」当作需求，实际是信息架构缺陷
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`settings.js` 把 `#sAITargetBox` 改为始终存在的 `<details>`，全局为 `ai_targets` 或有镜头使用 AI 目标时默认展开，标题含受影响路数，说明全局默认影响范围与重启提示；`cameras.js` 轮询每 5 秒刷新 `record_modes/recorders/ai` 并只更新 `[data-lens-state]` 状态框，`pollGen` 丢弃过期响应；新增 `lensRecState` 状态与原因说明
- 验收标准：全局连续下无需改全局即可查看/编辑 AI 规则并看到受影响路数；相机页状态在 5 秒内自动更新且不丢输入

### KJ-R35-007 — 事件卡片把「无切片」等同于「无录像」：原始录像与事件切片未区分
- 发现来源：外部复审（390px 截图）+ 源码核查（`events.js:365`）
- 环境：生产 `v0.36.43` 截图与源码
- 频次：确定性
- 预期：分别呈现原始录像覆盖与事件切片可用性，依据真实索引/文件可读性，不凭 `clip_path` 非空猜测
- 实际（旧）：卡片与详情只用 `e.clip_path` 显示「有切片可回放 / 仅快照，无切片」；无切片可能仍有原始录像，非空字段也可能文件已缺失
- 业务影响：用户误以为事件没有录像而放弃回放；或点击后发现切片缺失
- 严重度：P2
- 证据等级：源码确认 → 单测/UI harness 复现
- 证据：`TestEventMediaCoverage`；UI harness 事件原始/切片状态通过
- 根因：前端没有后端覆盖数据，只按单字段推断
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`store.Event` 增加 `raw_status/raw_coverage_ms/clip_state`（非列 JSON）；新增 `internal/httpapi/event_coverage.go` `annotateEventMedia`：按镜头用 `SegmentsBetween` 计算事件区间覆盖，结合开放段与 `os.Stat`（存在且大小>0），输出 `full/partial/pending/none/unknown` 与 `ready/missing/none`；列表与详情接口调用；`events.js` 分别渲染原始录像状态与切片状态
- 验收标准：无切片但原始录像可用的卡片显示「原始录像可用 · 无事件切片」；切片文件缺失显示「事件切片文件缺失」；不凭事件时间猜测过期

---

## 二、本轮新登记（非外部复审项）

### KJ-R35-008 — BEFORE 截图 m320 事件流程一次 404（事件详情）
- 发现来源：Round 35 BEFORE 截图脚本（`shots.py before`）
- 环境：生产 `v0.36.43`，320px 视口事件→详情流程
- 频次：1 次（事件 ID 17213 的详情请求返回 404）；随后直接请求同一事件返回 200，重跑 m320 流程 `ok=True`
- 预期：事件详情接口对存在的记录返回 200
- 实际：一次瞬时 404，未复现
- 业务影响：无（重跑通过；不影响数据）
- 严重度：P3
- 证据等级：可疑现象 / NOT_REPRODUCED
- 证据：`flow-before.json` 原始记录与 `flow-m320fix.json`（`ok=True restored filters True anchor_ok True`）
- 根因：未定位（可能为瞬时服务/连接抖动）
- 状态：**NOT_REPRODUCED / OBSERVING**
- 修复或建议：如再出现，记录服务端日志时间窗与请求 ID 再定位
- 验收标准：多视口事件流程连续 2 轮无 404

### KJ-R35-009 — 在场复检路径占用补充推理槽位后未释放（LAB 发现并修复）
- 发现来源：`runs/r35/lab_presence.py` 第二轮 9/11（`presence_runs=1`，第二次复检被跳过）
- 环境：LAB 真实模型（`kanjia:r35lab`）
- 频次：确定性（只要 presence 路径成功执行一次，槽位不归还）
- 预期：复检占用槽位后立即释放，后续每 5 秒可再复检
- 实际（旧）：`aiLoop` 中 `if floor { a.r.aiFloorRelease() }` 只在 floor 路径释放，presence 路径泄漏槽位
- 业务影响：静止目标只延长一次 10 秒收尾，随后仍会过早停录
- 严重度：P2（功能缺陷，LAB 发现）
- 证据等级：LAB 复现确认
- 证据：`lab-presence.log` 首轮 `presence_runs=1`；修复后 `lab_presence.json` 11/11、段长 44.7 秒、静止 12 秒后仍保持打开 19/19 次采样
- 根因：新增 presence 分支未同步槽位释放条件
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`internal/runtime/ai.go` 改为 `if floor || presence { a.r.aiFloorRelease() }`
- 验收标准：静止场景 presence_runs 持续增长；录像器保持打开直到 60 秒上限或目标离开

### KJ-R35-010 — 录像器参数集字段类型错误（编译期发现）
- 发现来源：Round 35 编译 `internal/recorder/recorder.go`
- 环境：源码开发过程
- 频次：确定性（仅开发中）
- 预期：`media.ParamSets` 返回 `[][]byte` 正确存储
- 实际：字段曾声明为 `[]byte`，`append` 报错
- 业务影响：无（未进入提交）
- 严重度：P3
- 证据等级：编译错误
- 状态：**FIXED**（提交前）
- 修复：字段改为 `params [][]byte`

---

## 三、历史问题状态表（沿用原 ID）

| ID | 标题 | 旧状态 | 本轮状态 | 说明 |
|---|---|---|---|---|
| KJ-R34-001 | 设置页 AI 子框 hidden 被 `.set-grid` 覆盖 | FIXED/LAB_VERIFIED/RELEASED/DEPLOYED | 保持 | 本轮改为 `<details>`，无 `hidden` 覆盖问题 |
| KJ-R34-002 | 相机页故障回退徽标分支顺序 | FIXED/LAB_VERIFIED/RELEASED/DEPLOYED | 保持 | 本轮 `lensRecState` 重写，回退判断仍在最前 |
| KJ-R34-003 | 生产 ai_targets 真实触发未出现（夜间 540.7 秒） | OBSERVING / NOT_RUN | **OBSERVING / 部分 PROD_VERIFIED** | 生产模式切换/预缓冲/状态/恢复已 PROD_VERIFIED；35 秒夜间窗口仍无目标，正链路改由 LAB 真实模型 21/21 + 10/10 + 11/11 证明（LAB_VERIFIED）；生产真实触发仍 NOT_RUN |
| KJ-R34-004 | 设置页归档字段多闭合 `</div>` | FIXED | 保持 | — |
| KJ-R34-005 | 生产恢复脚本 restored 假阴性 | FIXED | 保持 | 本轮 `prod_verify.py` 直接比较原始覆盖值，`raw_override_restored=true` |
| KJ-UI-R33-001 | 首帧竞争（预载/跳转同时发起） | FIXED/DEPLOYED | 保持 | 未触碰播放器 |
| KJ-UI-R33-002 | 回放镜头回退/时间线真实性 | FIXED/DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-003 | 回放/路由异步生命周期 | FIXED/DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-004 | 事件筛选/分页/SSE 竞态 | FIXED/DEPLOYED | 保持 | 本轮只增覆盖状态，不改筛选逻辑 |
| KJ-UI-R33-005 | 事件上下文隐私 | FIXED/DEPLOYED | 保持 | 未触碰 evctx |
| KJ-UI-R33-006 | 概览提示重复/合并 | OPEN | **OPEN** | 本轮只统一镜头状态词，未合并重复提示 |
| KJ-UI-R33-007..009 | （见 git 历史 Round 33 登记册） | FIXED/OBSERVING | 保持 | 未触碰相关模块 |

---

## 四、本轮未做 / 限制

- 生产真实目标触发（正链路）仍 NOT_RUN；不把模式切换、状态显示或 LAB 证据冒充生产触发。
- 真实模型验证只在 LAB（CPU 2 线程）完成；未做 B 帧、异常流、长时真实场景统计；B 帧按设计可能不触发，需按需登记。
- 生产未开启任何镜头的 AI 目标录像；仅临时试切一路并恢复原始覆盖值 `""`。
- 未重做 WS/主辅流/共享转码、人脸识别门槛、概览提示合并（KJ-UI-R33-006）。
