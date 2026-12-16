# 问题登记册 · Round 34

> 轮次：Round 34（AI 目标录像 `ai_targets`）　版本：`v0.36.43`（`ccf3676`）
> 说明：本册同时是本轮新问题与历史问题当前状态的统一登记；历史问题沿用原 ID 与原定义，只更新状态。

---

## 一、本轮新发现

### KJ-R34-001 — 设置页「AI 目标录像」子框的 `hidden` 被 `.set-grid{display:grid}` 覆盖，非目标模式也会显示
- 发现来源：Round 34 LAB 浏览器 harness（`ui_harness.py` 首轮 2 FAIL 之一）
- 环境：LAB（真实前端 bundle + mock API）；PROD `v0.36.43`
- 频次：确定性（Chrome，任意宽度）
- 预期：全局录像模式不是 `ai_targets` 时，`#sAITargetBox` 隐藏，只在选择 AI 目标录像（或保存后重新进入）时显示
- 实际（旧）：`<div id="sAITargetBox" class="set-grid" hidden>` 的 `hidden` 属性被 `app.css` 的 `.set-grid{display:grid}` 覆盖，子框始终显示；`recModeSel.onchange` 切换 `aiBox.hidden` 同样无效
- 业务影响：设置页在连续/移动模式下也展示 5 个 AI 目标字段，误导用户以为它们正在生效
- 严重度：P2
- 证据等级：LAB 复现（harness `ai box hidden unless ai_targets` / `ai box shows on change` 失败）+ 修复后 36/36
- 证据：`runs/r34/ui-harness.log`；`KANJIA-UI-ROUND-34-v0.36.43.zip` `laboratory/settings-rec-desktop.png`
- 根因：`hidden` 属性优先级低于作者样式表的 `display:grid`
- 状态：**FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**（v0.36.43 `ccf3676`）
- 修复：`internal/web/dist/assets/css/app.css` 增加 `[hidden]{display:none!important}`
- 验收标准：非 `ai_targets` 模式 `#sAITargetBox` 不显示；切换选择即时显示/隐藏；生产设置页保存后重进一致

### KJ-R34-002 — 相机页「故障回退」徽标不显示：回退后 effective 变 motion，判断分支进不去
- 发现来源：Round 34 LAB 浏览器 harness（`ui_harness.py` 首轮 2 FAIL 之二）
- 环境：LAB（mock `/api/cameras` 的 `record_modes` 返回 `configured=ai_targets, effective=motion, fallback=true, ai_healthy=false`）；PROD `v0.36.43`
- 频次：确定性
- 预期：镜头配置为 `ai_targets` 且 AI 不健康、回退开启时，卡片显示「故障回退」并说明已回退到移动录像
- 实际（旧）：`lensRecState` 先按 `eff === "ai_targets"` 分支判断，再在分支内看 `ms.fallback`；回退时后端给出 `effective = "motion"`，于是走 motion 分支显示「有动静时录像中」，用户看不到故障回退
- 业务影响：AI 失效时用户以为 AI 目标录像仍在工作，实际已回退为移动录像（漏录/多录无法感知）
- 严重度：P2
- 证据等级：LAB 复现 + 修复后 36/36
- 证据：`runs/r34/ui-harness.log`；`KANJIA-UI-ROUND-34-v0.36.43.zip` `laboratory/cameras-desktop.png`（回退徽标）
- 根因：前端状态判断顺序错误
- 状态：**FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**（v0.36.43 `ccf3676`）
- 修复：`cameras.js` `lensRecState` 在读取 `eff` 后先判 `ms.fallback` 返回「故障回退」（warn，title「AI 检测不可用，已回退到「有动静时」录像」），再判 AI 不可用与其它状态
- 验收标准：`fallback=true` 时无论 effective 为何都显示「故障回退」；回退关闭时显示「AI 不可用」；AI 恢复后显示预缓冲/目标触发录制

### KJ-R34-003 — 生产 `ai_targets` 实际目标触发录制未在观察窗口出现（夜间 540.7 秒无目标）
- 发现来源：Round 34 生产验收（`runs/r34/prod_verify.py`）
- 环境：PROD `v0.36.43`，镜头别名 `camera-1/lens-1`（录制中、AI healthy）
- 观察窗口：2026-12-16 17:26–17:36 UTC（本地 01:26–01:36），540.7 秒
- 频次：观察窗口内 0 次目标事件（AI 事件按小时统计为空）
- 预期：有启用类别目标（人/车辆/动物）出现时，`ai_targets` 触发写段：先预缓冲，目标活动期间录制，最后一个目标后 10 秒收尾
- 实际：窗口内没有 AI 目标命中（`events_in_window` 为空），录像器保持 `armed=false, open=false`，未落盘；普通像素运动没有误触发；模式切换/状态暴露/恢复连续录像均已验证
- 业务影响：无（未触发即未录像，符合设计）；但「真实 AI 目标触发」在生产仍未取得证据
- 严重度：P2（验证缺口，非功能缺陷证据）
- 证据等级：生产确认（未触发）/ 触发路径仅 LAB 单测与状态机验证
- 证据：`ai-target-recording-round-34.json`（`prod_verification` 节，脱敏）
- 根因：夜间窗口无目标经过；LAB 镜像无 ONNX 模型无法走真实推理触发
- 状态：**OBSERVING**（触发为 NOT_RUN；模式切换/状态/恢复为 PROD_VERIFIED）
- 修复或建议：白天或有人活动的窗口再做一次短时验证；或在 LAB 用真实 ONNX 模型 + 合成目标画面补一次端到端触发；不必为此改动录像逻辑
- 验收标准：生产日志/事件出现 `ai event` 且录像器 `target_kind` 非空、`open=true`，收尾后段可回放且首帧为关键帧

### KJ-R34-004 — 设置页「录像与存储」归档字段区多一个闭合 `</div>`（历史遗留），结构/布局不正确
- 发现来源：Round 34 修改 `settings.js` 时核对 DOM 结构
- 环境：源码 `internal/web/dist/assets/js/views/settings.js`（R34 之前版本）
- 频次：确定性
- 预期：归档目录/归档天数/归档后移动三个字段与前面字段处于独立的分组
- 实际（旧）：归档字段与录像模式字段混在同一 `.set-grid`，并多出一个 `</div>`，浏览器容错后布局与预期不一致
- 业务影响：设置页该卡片字段排列/间距异常（不阻断保存）
- 严重度：P3
- 证据等级：源码确认 + LAB 渲染
- 证据：`GITHUB-REVIEW-ROUND-34.md`；`runs/r34/review/diffs/round-34.patch`（settings.js 段）
- 根因：历史编辑残留
- 状态：**FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**（v0.36.43 `ccf3676`）
- 修复：归档字段单独包进 `<div class="set-grid">`，删除多余闭合标签
- 验收标准：`settings-rec` 页面无结构告警，归档字段与录像字段各自成组，桌面/390/320 无溢出

### KJ-R34-005 — 生产验证脚本 `restored` 判定假阴性（解析后 configured 与原始覆盖值比较）
- 发现来源：Round 34 生产验收脚本输出 `RESTORED False TRIGGERED False`
- 环境：`runs/r34/prod_verify.py`；PROD `v0.36.43`
- 频次：确定性
- 预期：恢复后应判定 restored=true
- 实际（旧）：镜头原始 `record_mode` 为 `""`（跟随全局），恢复后接口返回解析值 `configured="continuous"`；脚本比较 `"continuous" == ""` 得 False；实际状态 `configured/effective=continuous`、录像器 `mode=continuous, open=true`、后续探针 5 秒内 `frames 329→380`、`bytes 291341→337459`
- 业务影响：仅验证脚本误报，不影响产品；若不复核会误报恢复失败
- 严重度：P3（验证工具）
- 证据等级：生产确认（状态与探针）
- 证据：`ai-target-recording-round-34.json` `prod_verification.restore_verification` 节
- 根因：比较对象取错（原始覆盖值 vs 解析后的生效值）
- 状态：**FIXED**（证据包补充 `restore_verification` 说明，记录原始 flag 与直接探针）
- 修复或建议：脚本改与 `before_state.configured` 比较；本轮的修正已写入证据 JSON，不再重跑
- 验收标准：同类脚本比较解析后的 configured/effective 与恢复前快照

---

## 二、复核与历史条目状态（沿用原定义）

| ID | 原义 | 本轮状态 | 说明 |
|---|---|---|---|
| KJ-UI-R33-001 | 首帧竞争（strip/preload/旧请求） | **FIXED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.41） | 保持；本轮未改回放 |
| KJ-UI-R33-002 | 回放定位/无录像分类不准确 | **FIXED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.41） | 保持 |
| KJ-UI-R33-003 | 异步世代/取消/清理 | **FIXED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.41） | 保持 |
| KJ-UI-R33-004 | 事件列表分页/SSE/恢复/批量 | **FIXED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.41） | 保持 |
| KJ-UI-R33-005 | 事件上下文隐私 | **FIXED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.41） | 保持 |
| KJ-UI-R33-006 | 概览提示条重复 | **OPEN** | 本轮未改 `overview.js` |
| KJ-UI-R33-007 | 切镜头后点播放无反应 | **FIXED / RELEASED / DEPLOYED**（v0.36.42） | 保持；LAB 验证 |
| KJ-UI-R33-008 | R32 材料隐私残留与 ZIP 校验缺口 | **FIXED** | 保持；R34 材料重新脱敏与校验 |
| KJ-UI-R33-009 | 回放冷启动 HEVC seek >25s | **OBSERVING** | 本轮未复测 |
| KJ-UI-R32-001 | 概览提示依赖 live 统计、与离线告警重复 | **OPEN**（同 KJ-UI-R33-006） | 未改 |
| KJ-UI-R32-002 | 事件→回放定位/返回丢失 | **FIXED / RELEASED / DEPLOYED / PROD_VERIFIED** | 保持 |
| KJ-UI-R32-003 | 回放时钟无日期、失败未分类 | **FIXED / RELEASED / DEPLOYED / PROD_VERIFIED** | 保持 |
| KJ-UI-R32-004 | 回放冷启动 HEVC seek 首帧 >25s | **OBSERVING**（同 KJ-UI-R33-009） | 未复测 |
| KJ-UI-R32-005 | R31 截图 22px 模糊泄露 | **FIXED**（旧包撤回、重采） | 保持 |
| KJ-UI-R31-001 | 实时墙按相机级判断媒体可用 | **FIXED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.38/.39） | 保持 |
| KJ-AI-R31-001 | Extractor keyframe gate 竞态 | **REVERTED（6bb4ebe）/ 未发布** → 同 KJ-AI-R29-002 | 保持 |
| KJ-UI-R29-003 | WS 原型无服务端开关 | **FIXED / PROD_VERIFIED**（v0.36.37） | `stream.live_ws=false` 保持 |
| KJ-UI-R29-002 | 实时墙预算被离线相机占满 | **FIXED / PROD_VERIFIED**（v0.36.36） | 保持 |
| KJ-UI-R29-001 / KJ-UI-R19-002 | 六路同页 / H1 连接饥饿 | **PARTIAL** | 未动（WS 默认关） |
| KJ-AI-R29-001 | 补检同轨迹未收成一条事件 | **LAB_VERIFIED + RELEASED/DEPLOYED**（v0.36.38/.39） | 本轮未重跑（NOT_RUN） |
| KJ-AI-R29-002 | B 帧 H.264 offers=0 | **INVESTIGATING** | 无新假设、未实验 |
| KJ-R28-005 | 概览在线 vs 运维媒体不可达语义 | **FIXED**（R31 KJ-UI-R31-001） | 保持 |
| KJ-R28-001 | publish 草稿按 tag 查 404 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-R28-002 | AI 计数撕裂 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-R28-003 | 同一停留写两个事件 | **CODE_FIXED；真实未通过** → KJ-AI-R29-001 | 保持 |
| KJ-R28-004 | faces_quarantined 语义 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-AI-R27-002 | run.ais 重建映射 | **CODE_FIXED；回归 NOT_RUN** | 未做 |
| KJ-R27-005 | integration ffmpeg 403 | **FIXED** | 保持 |
| KJ-R21-003 | starved 重连发起方未知 | **OBSERVING** | 保持 |
| KJ-R14-003 | 导出混合音轨 | **OPEN（历史）** | 保持 |
| KJ-R18-004 | 备份轮转误删 | **FIXED / 保护中** | 备份 12 份（本轮未删任何备份） |
| KJ-R18-001 | （历史已验） | **LAB_VERIFIED + DEPLOYED** | 保持 |

---

## 三、本轮未跑 / 遗留

- 生产 AI 目标真实触发录制：NOT_RUN（夜间窗口无目标；KJ-R34-003 OBSERVING）。
- 真实模型 + 合成目标的端到端触发（含 600 秒长活动轮换、多目标共享段、收尾重置计时）在 LAB 走的是单测/状态机；无模型环境只能验证回退路径。
- 概览告警合并（KJ-UI-R33-006 / KJ-UI-R32-001）：OPEN，未改。
- 冷启动 HEVC seek 复测（KJ-UI-R33-009 / KJ-UI-R32-004）：NOT_RUN。
- B 帧真实 RTSP 实验、AI 回归、WS 接入、200% 缩放/焦点/axe：NOT_RUN。
