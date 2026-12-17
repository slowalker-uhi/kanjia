# 问题登记册 · Round 36

> 轮次：Round 36（每镜头 AI 目标录像规则、策略窗口、健康/回退与覆盖）　版本：`v0.36.45`（`4ec6b60`）
> 说明：本册是本轮新问题与历史问题当前状态的统一登记；历史问题沿用原 ID 与原定义，只更新状态。Round 35 登记册在 git 历史（`3706150:docs/audits/round-35/AUDIT-ROUND-35.md`），Round 34 及更早条目同样在 git 历史中。

---

## 一、本轮问题（KJ-R36-NNN）

### KJ-R36-001 — 预录锚定与余量不足：主体出现前实测 3934.86 ms < 5 秒；无采样/确认余量
- 发现来源：Round 35 外部复审 + Round 35 证据复核（`lab-scene.json`、`lab-presence.json`）
- 环境：源码 `v0.36.44`（`d183cb3`），LAB 真实模型（CPU 2 线程、4 fps 采样、1500 ms 事件起算）
- 频次：确定性（锚定用墙钟差反推首见时刻，未计采样周期与 2 帧确认延迟）
- 预期：按镜头配置的前录秒数，在主体真实出现前保留 ≥ 配置秒数的可解码录像
- 实际（旧）：`targetFirstSeen` 以 `now - TrackFirstMS` 墙钟差反推，且无采样/确认余量；LAB 实测主体出现前仅 3934.86 / 3935.86 ms（差约 1.06 秒）；旧 harness 阈值 3500 ms 过宽
- 业务影响：用户设置「前 8 秒」可能只有约 7 秒，关键动作发生在目标出现瞬间时可能缺失
- 严重度：P1
- 证据等级：LAB 复现确认（旧）→ LAB 复测确认（新）
- 证据（脱敏）：R36 LAB `lab-policy.json`：A2 人（8/15）主体出现于段内 8950.47 ms；B1 宠物（6/20）6941.11 ms；B2 车辆（6/20）6940.30 ms；A3 公共默认（5/10）5935.07 ms
- 根因：预录锚点缺少采样/确认余量，且预录秒数只来自全局配置
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**（生产正触发 NOT_RUN）
- 修复：`internal/runtime/ai.go` 的 `targetFirstSeen(lensID, dets, now, at)` 按镜头规则取类别并减去采样/确认余量（`1000/fps*1000 + 1s + confirm lag`）；`recordAIEvent` 使用 `targetKindOf(a.lens, dets)` 与按镜头策略的 `NoteTarget`；`internal/recorder/recorder.go` 预录窗口由每镜头 `SetLensTargetWindow` 驱动（`aiPreUS`）
- 验收标准：受控稳定源下，配置 N 秒前录时主体出现前实测 ≥ N 秒；不足时状态显示「预缓冲可用 X 秒」

### KJ-R36-002 — 触发过期/重置/关闭/写失败边界：过期只在写后检查，Reset/Close 不清空空闲状态
- 发现来源：外部复审 + 源码核查（`internal/recorder/recorder.go`）
- 环境：源码 `v0.36.44`
- 频次：取决于目标出现与关键帧相位；重置/关闭/切换/写失败时确定性出现
- 预期：目标确认后若在有效窗口内没有可解码起始帧，超时应给出明确原因；重置、关闭、窗口变更、禁用、检测重建、切换模式必须清理旧缓冲/参数/触发状态；写入失败不能报告已录成
- 实际（旧）：`targetExpired` 只在 `afterWrite` 写后检查；`ResetLens/Close` 在 `seg==nil` 时直接返回，未清理空闲缓存、参数集与 `targetArmed`；`takeForTarget` 在真正写入成功前就清空缓冲并设置 `lastPreMS`；写失败/无起始帧没有可观测失败状态
- 业务影响：旧触发可能在很久之后误开段；重置后旧代媒体可能混入新段；失败被静默，界面显示正常预缓冲
- 严重度：P1
- 证据等级：源码确认 → 单测复现确认
- 证据：`internal/recorder/policy_window_test.go`（`TestTargetWindowChangeClosesOpenSegmentAndClearsTrigger`、`TestTargetExpiresWithoutStartFrameReportsFail`、`TestResetClearsIdleState`、`TestCloseClearsIdleStateAndRejectsWrites`、`TestManagerTargetWindowDrivesPreAndPost`）；`internal/runtime/alerts_live_test.go`（`TestTargetConfirmedButNotRecordedPages`）
- 根因：触发状态、缓冲与段生命周期的清理不完整，缺少失败原因字段
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`Recorder` 增加 `closed/targetFail/aiPreUS/aiPostUS`；`Write` 在 `seg==nil` 时先检查过期（超时 `target_fail=no_start_frame`），写失败 `target_fail=write_error`；`takeForTarget` 返回 `preMS`，仅在写入成功后计入 `PreMS`；`SetTargetWindow` 变更时清空缓冲/目标并以 `policy` 原因关闭当前段；`Close` 设置 `closed` 并彻底清理，`Reset` 可复用；`Manager.Reset/ResetLens` 改为调用 `Reset`；新增 `target_fail` 告警（`AlertTargetFail`「目标录像未录成」）与前端状态「目标未录成」
- 验收标准：窗口变更/重置/关闭/写失败后无旧状态残留；无起始帧超时与写失败可见并可恢复

### KJ-R36-003 — 健康/回退/计划/告警：检测计划暂停误判、启动期误报健康、跳过不算进度、读取器有副作用
- 发现来源：外部复审 + 源码核查（`internal/runtime/runtime.go`、`alerts.go`）
- 环境：源码 `v0.36.44`
- 频次：计划暂停、启动期、运动门控大量跳过、死 worker 时确定性出现
- 预期：AI 健康只要求 AI 推理路径真实可用（检测计划与录像计划独立）；启动期显示 `starting` 而非健康；有 offers 但无推理进展（含跳过）判为停滞；`RecordModeState` 读取无副作用；回退仅在移动管线真实可用且滞回条件满足时成立；目标已确认未录成要告警；计划暂停的镜头不按「应有录像」告警
- 实际（旧）：`aiTargetsHealth` 要求 `planAllows(planAI) && planAllows(planMotion)`；启动期无帧直接返回 `true,""`；只检查 `lastStart>lastOK`，跳过不计进度；`RecordModeState` 读取时修改 `fallbackSince`；`fallback` 滞回未要求 `motionReady`；无 `target_fail` 告警；`expect` 按录像器模式判断
- 业务影响：检测计划暂停被显示为录像计划暂停或错误回退；启动期显示健康；死 worker 显示正常；读取接口改变回退状态
- 严重度：P1
- 证据等级：源码确认 → 单测确认
- 证据：`internal/runtime/record_policy_test.go`（`TestRecordModeStateDoesNotMutateFallback`、`TestAIHealthStartingState`、`TestAIHealthScheduleIndependence`）、`internal/runtime/alerts_live_test.go`（`TestTargetConfirmedButNotRecordedPages`、`TestSchedulePausedLensIsNotPaged`）、`internal/runtime/ai_targets_test.go`（`TestAIHealthReasons` 中 `starting`/`inference_stuck`）
- 根因：健康状态机未区分计划与推理进度，读取与更新耦合
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`aiTargetsHealth` 只要求 `planAllows(planAI)`；启动宽限返回 `starting`；新增 `lastSkipMS`，`progress=max(lastStart,lastSkip)` 落后于 `lastOffer` 超过 `aiInferGrace` → `inference_stuck`；`RecordModeState` 只读，`updateFallbackSince` 在 `reconcileLensMode` 中执行；回退滞回要求 `motionReady`；`alerts.go` 新增 `target_fail` 告警与 `schedule_paused` 不告警
- 验收标准：检测计划暂停 ≠ 录像计划暂停；启动/停滞/错误原因可区分；读取状态不改变状态；目标确认未录成会上报告警

### KJ-R36-004 — 每镜头状态前后端不一致：折叠行/展开行/概览词表不统一，轮询不刷新折叠徽标与健康
- 发现来源：外部复审 + 源码核查（`media_health.go`、`lensstate.js`、`cameras.js`）
- 环境：源码 `v0.36.44`
- 频次：状态变化后 5 秒内必然出现；折叠/展开不一致
- 预期：相机页折叠行、展开卡、概览、运维、告警使用同一套每镜头业务状态（优先级：停用/未开录像 → 存储/媒体故障 → 计划/检测不可用 → 回退及实际写入 → 预缓冲/目标/收尾/等待起始帧 → 连续/移动 → 陈旧/未知）；轮询更新摘要与展开区而不重建表单
- 实际（旧）：`LensHealth` 缺少 configured/effective/fallback/ai_reason/schedule_paused/motion_ready/target_fail 等字段；`lensstate.js` 的 AI 模式无目标一律返回「预缓冲」，不检查健康/回退/写失败；`cameras.js` 展开卡自行判断状态且不检查 `last_video_ms` 新鲜度；5 秒轮询只更新 `[data-lens-state]` 不刷新折叠徽标/计数/健康，空 catch，存在竞态
- 业务影响：同一镜头折叠显示「等待关键帧」而展开显示「预缓冲」；AI 故障/回退/写失败时仍显示正常；旧轮询响应覆盖新状态
- 严重度：P1
- 证据等级：源码确认 → LAB 浏览器 harness 确认
- 证据：`runs/r36/lab-ui/results.json`（84/84：状态词、5 秒刷新更新摘要、折叠/展开一致、390/320 无溢出）；`internal/runtime/media_health.go` 新增字段
- 根因：状态判定分散在多个前端函数与后端字段，轮询只覆盖部分 DOM
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`LensHealth` 增加 `configured/effective/applied/fallback/ai_healthy/ai_reason/schedule_paused/motion_ready/policy_source/policy_revision/target_fail`；`lensstate.js` 重写 AI/移动/连续分支并导出 `aiReasonText/targetFailText`；`cameras.js` 的 `lensRecState` 委托统一 `lensState`；5 秒轮询改为 `Promise.all(/api/cameras, /api/cameras/health)` 并更新折叠徽标、计数、健康、状态框与规则行（不重建 DOM）
- 验收标准：折叠/展开/概览/运维同一状态；5 秒轮询后摘要与展开区一致；离开页面后旧响应不覆盖

### KJ-R36-005 — 事件原始录像覆盖不可信：全局范围逐镜头累加重复计数、90% 即 full、`clip_path` 与 `clip_state` 筛选不一致
- 发现来源：外部复审 + 源码核查（`internal/httpapi/event_coverage.go`、`events.js`）
- 环境：源码 `v0.36.44`
- 频次：重叠段、开放段、旧文件、大分页时确定性出现
- 预期：每镜头限定查询范围，区间合并（不重复计数、不超事件跨度）；`full` 仅当覆盖 ≥ 事件跨度；`pending` 需开放段有新鲜视频写入且与事件区间重叠；切片状态按文件真实可读性；「有切片」筛选与 `clip_state` 一致
- 实际（旧）：查询用全局最小-最大范围并逐事件循环所有镜头；覆盖直接相加（重叠段可超过跨度）；覆盖 ≥90% 即 `full`；`pending` 仅检查开放段起点 ≤ 事件结束且事件在 10 分钟内，未验证新鲜写入；`os.Stat` 大小>0 不等于可读；`events.js` 的「有切片」筛选仍用 `clip_path`
- 业务影响：事件显示「原始录像可用」但关键帧缺失；开放段未写入被当作写入中；切片存在但不可读仍可点
- 严重度：P2
- 证据等级：源码确认 → 单测确认
- 证据：`internal/httpapi/event_coverage_test.go`（`TestEventMediaCoverage`）；`events.js` 筛选改为 `clip_state`；`lab-policy.json` 事件详情 `raw_status=full, raw_coverage_ms=15102, clip_state=ready`
- 根因：覆盖计算未做区间并集与范围限定；切片状态判断只看路径
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`event_coverage.go` 按每镜头限定范围查询、`mergeIntervals` 合并重叠/相邻区间并裁剪到事件跨度、`readableFile`（常规文件、大小>0、可打开）、`pending` 需 10 分钟内且开放段 60 秒内新视频写入且重叠、`full` 需覆盖 ≥ 跨度；`events.js` 筛选优先用 `clip_state`
- 验收标准：重叠段不超跨度；部分覆盖不显示 full；切片缺失/不可读显示 missing；筛选与状态一致

### KJ-R36-006 — 缺少每镜头 AI 目标规则：全局连续录像时设置页规则区被隐藏、不能按镜头覆盖
- 发现来源：Round 35 外部复审（设置页全局连续隐藏规则区；相机页无规则入口）+ Round 36 需求
- 环境：源码 `v0.36.44`，生产 `v0.36.44`
- 频次：确定性（每镜头用户必须改全局默认）
- 预期：全局默认 + 每镜头完整规则覆盖（类别、前录 0–30、后录 5–60、回退），模式继承与规则继承独立；保存/取消/恢复公共规则，持久化并立即生效；不覆盖镜头其它设置
- 实际（旧）：只有全局公共规则；设置页 `<details>` 只在全局为 `ai_targets` 或有受影响镜头时展开（R35 已改可见），但无每镜头规则存储/接口/编辑入口
- 业务影响：门口只需要人、车位需要人+车、院子需要人+宠物无法分别设置；前后秒数只能全局统一
- 严重度：P1（产品功能）
- 证据等级：源码确认 → LAB 真实模型 + LAB UI harness 确认
- 证据：`runs/r36/lab-policy.json` 47/47（A 人 8/15、B 车辆+宠物 6/20，规则隔离/重启持久化/切连续保留/恢复公共/非法 400）；`runs/r36/lab-ui/results.json` 84/84（规则行、编辑器、保存/取消/恢复、校验错误、5 秒刷新、设置页计数）
- 根因：规则只存在全局配置，无每镜头覆盖模型与 UI
- 状态：**CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**（生产保存/切换 NOT_RUN）
- 修复：`internal/recorder/policy.go`（`TargetPolicy`、校验、`ParseLensPolicy/WithLensPolicy` 存于镜头 `settings.record_policy`）；`internal/runtime/record_policy.go`（`lensPolicyState`、`RecordPolicyView`、`SetLensRecordPolicy`、`RecordPolicies`）；`internal/httpapi/handlers_record_policy.go`（`GET/PUT /api/lenses/{id}/record-policy`）；`cameras.js` 规则摘要行 + 编辑弹窗；`settings.js` 公共规则计数摘要；`/api/cameras` 返回 `record_policies`
- 验收标准：A/B 规则互不影响；切连续不丢自定义；恢复公共后按全局默认；非法规则 400 且不改其它字段

### KJ-R36-007 — 事件覆盖按镜头范围更新未写回 map（单测发现）
- 发现来源：`internal/httpapi/event_coverage_test.go` 首次运行（事件 `raw_status=none`）
- 环境：开发中（`internal/httpapi/event_coverage.go`）
- 频次：确定性（同镜头多个事件时后续事件范围丢失）
- 预期：同一镜头的事件范围取所有事件最小-最大
- 实际：`ranges[e.LensID]` 更新了 map 值副本，未写回 `ranges`（值类型为 struct）
- 业务影响：仅开发中；修复后单测通过
- 严重度：P3
- 证据等级：单测复现确认
- 状态：**FIXED**（提交前）
- 修复：`ranges[e.LensID] = r`
- 验收标准：`TestEventMediaCoverage` 通过

### KJ-R36-008 — 规则弹窗「恢复公共规则」按钮在 footer，却用 `m.body` 查询导致 `onclick` 为 null（UI harness 发现）
- 发现来源：`runs/r36/ui_harness.py` 首轮 20 项失败
- 环境：LAB 浏览器 harness（真实前端 bundle + mock API）
- 频次：确定性（打开规则弹窗即报错）
- 预期：恢复按钮绑定点击事件
- 实际：`$("#rpRestore")` 在 modal body 内查找，但按钮位于 footer
- 业务影响：修复前无法恢复公共规则
- 严重度：P2（LAB 发现）
- 证据等级：LAB 复现确认
- 状态：**FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`cameras.js` 改为 `m.foot.querySelector("#rpRestore")`
- 验收标准：UI harness 恢复公共规则检查通过

### KJ-R36-009 — 相机页状态词「目标录制中」与折叠/概览「目标触发录制」不一致（UI harness 发现）
- 发现来源：`runs/r36/ui_harness.py` 首轮
- 环境：LAB 浏览器 harness
- 频次：确定性
- 预期：折叠/展开/概览使用同一词
- 实际：`lensState` 返回「目标录制中」，相机页测试期待「目标触发录制」
- 业务影响：仅文案不一致
- 严重度：P3
- 证据等级：LAB 复现确认
- 状态：**FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**
- 修复：`cameras.js` 的 `lensRecState` 将 `目标录制中` 映射为 `目标触发录制`
- 验收标准：UI harness 84/84

### KJ-R36-010 — 生产逐镜头规则保存与生产 AI 目标正触发未执行（NOT_RUN）
- 发现来源：本轮验收边界
- 环境：生产 `v0.36.45`
- 频次：未执行
- 预期：如获授权，可在生产某一录制镜头保存自定义规则并观察真实目标触发
- 实际：本轮没有切换任何镜头的录像模式（全部保持连续录像与公共规则），仅做只读验收；生产自定义规则保存、生产正触发均未执行
- 业务影响：无（未改变生产策略）
- 严重度：P2（验证缺口）
- 证据等级：NOT_RUN
- 状态：**NOT_RUN**
- 建议：下次获得明确授权后，在单一录制镜头保存自定义规则 → 等待真实目标 → 核对前/后录与事件覆盖 → 恢复公共规则与连续录像
- 验收标准：生产真实目标确认并产出可解码前/后录段，页面状态与事件覆盖一致

---

## 二、历史问题状态表（沿用原 ID）

| ID | 标题 | 旧状态 | 本轮状态 | 说明 |
|---|---|---|---|---|
| KJ-R35-001 | 多 GOP 预录环 / 首见锚定 | CODE_FIXED/LAB_VERIFIED/DEPLOYED | 保持 + **本轮增强** | R36 增加按镜头规则的前录与采样/确认余量；LAB 实测 ≥ 配置前录（8950/6941/5935 ms） |
| KJ-R35-002 | 等待起始帧不丢布防、迟到通知不复活 | CODE_FIXED/LAB_VERIFIED/DEPLOYED | 保持 | 本轮增加 `target_fail` 与 `Reset/Close` 清理 |
| KJ-R35-003 | AI 健康原因/回退滞回 | CODE_FIXED/LAB_VERIFIED/DEPLOYED | 保持 + **本轮修正** | 检测计划与录像计划独立；启动 `starting`；跳过计入进度；读取无副作用 |
| KJ-R35-004 | 运动门控静态在场复检 | CODE_FIXED/LAB_VERIFIED/DEPLOYED | 保持 | 未改 5s/60s 默认；A2 运动门控开启下 8 秒前录 + 15 秒收尾通过 |
| KJ-R35-005 | 模式感知告警 / 统一状态词 | CODE_FIXED/LAB_VERIFIED/DEPLOYED | 保持 + **本轮增强** | 新增 `target_fail` 告警；计划暂停不告警；前端统一状态 |
| KJ-R35-006 | 设置页规则可见/相机页刷新 | CODE_FIXED/LAB_VERIFIED/DEPLOYED | 保持 + **本轮升级** | 每镜头规则 + 5 秒轮询刷新折叠徽标/健康/规则行 |
| KJ-R35-007 | 事件原始录像与切片状态 | CODE_FIXED/LAB_VERIFIED/DEPLOYED | 保持 + **本轮修正** | 区间并集、可读性、新鲜开放段、`clip_state` 筛选 |
| KJ-R35-008 | BEFORE m320 事件详情瞬时 404 | NOT_REPRODUCED/OBSERVING | **NOT_REPRODUCED/OBSERVING** | R36 BEFORE/AFTER 3 视口流程均 ok，未复现 |
| KJ-R35-009 | 在场复检槽位泄漏 | CODE_FIXED/LAB_VERIFIED/DEPLOYED | 保持 | 未触碰 |
| KJ-R35-010 | 录像器参数集字段类型 | FIXED | 保持 | — |
| KJ-R34-001 | 设置页 AI 子框 hidden 被覆盖 | FIXED/DEPLOYED | 保持 | — |
| KJ-R34-002 | 相机页故障回退徽标分支 | FIXED/DEPLOYED | 保持 | — |
| KJ-R34-003 | 生产 ai_targets 真实触发未出现 | OBSERVING/NOT_RUN | **OBSERVING / NOT_RUN** | R36 生产全部保持连续录像，正触发仍未执行；正链路证据为 LAB 真实模型 47/47 |
| KJ-R34-004 | 设置页归档字段多闭合 `</div>` | FIXED | 保持 | — |
| KJ-R34-005 | 生产恢复脚本 restored 假阴性 | FIXED | 保持 | — |
| KJ-UI-R33-001 | 首帧竞争 | FIXED/DEPLOYED | 保持 | 未触碰播放器 |
| KJ-UI-R33-002 | 回放镜头回退/时间线真实性 | FIXED/DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-003 | 回放/路由异步生命周期 | FIXED/DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-004 | 事件筛选/分页/SSE 竞态 | FIXED/DEPLOYED | 保持 | 只改「有切片」筛选使用 `clip_state` |
| KJ-UI-R33-005 | 事件上下文隐私 | FIXED/DEPLOYED | 保持 | 未触碰 evctx |
| KJ-UI-R33-006 | 概览提示重复/合并 | OPEN | **OPEN** | 本轮只统一镜头状态词，未合并重复提示 |
| KJ-UI-R33-007..009 | （见 git 历史 Round 33 登记册） | FIXED/OBSERVING | 保持 | 未触碰相关模块 |

---

## 三、本轮未做 / 限制

- 生产逐镜头自定义规则保存/切换与生产 AI 目标正触发均 NOT_RUN（没有切换任何镜头模式）。
- 真实模型验证只在 LAB（CPU 2 线程、4 fps 采样）完成；素材为公开样例图派生的受控场景（人/宠物/车辆/纯运动/禁用类别），不是长时真实场景统计。
- 生产 26 个数据库备份（root 所有）未清理（非本轮授权范围）。
- 未重做 WS/主辅流/共享转码、B 帧、人脸识别门槛、概览提示合并（KJ-UI-R33-006）。
