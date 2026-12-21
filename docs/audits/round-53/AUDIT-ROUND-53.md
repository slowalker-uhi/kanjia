# Round 53 审计登记册（AUDIT-ROUND-53）

登记时间：2026-12-21（UTC+8）；基线：v0.36.67（`8916db9`，生产 BEFORE）→ 交付 **v0.36.68**（`9863e62`）。
证据等级：`SOURCE_CONFIRMED`、`PROD_CONFIRMED`、`LAB_VERIFIED`、`CODE_FIXED`、`RELEASED`、`DEPLOYED`、`PROD_VERIFIED`、`OBSERVING`、`DEFERRED`、`NOT_RUN`。

## 一、本轮新条目（KJ-R53-001 … KJ-R53-006）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复或建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R53-001 | 快照恢复只认原始录像单来源：短片可播但 `raw_status=none` 的事件被判「没有可回补的原始画面」，无法从短片生成代表封面 | 任务书 Round 53 + 生产全量只读扫描（24 条终态）+ 源码 `event_thumb.go`/`event_thumb_retry.go`/`thumbs.go` | 生产只读 + 源码 | 2026-12-21 05:38Z–08:30Z | 生产 24 条（全为旧短片记录，无元数据） | 原始录像覆盖锚点→原始录像回补；短片可播且时间可信→事件时刻回补；旧短片无元数据→用户显式「从事件短片生成代表封面（非触发时刻）」；都没有才明确 no_source | v0.36.67 仅 `anchorReadable`（原始段覆盖）判断可修复；`backfillThumb` 只调 `nativeFrame`；短片可播的 #2716 重试返回 409 `thumb_no_source`，界面显示「无可用画面（原始录像没有覆盖触发时刻）」且无恢复入口 | 短片明明能播却无法得到封面；旧事件永远无快照 | P1 | PROD_CONFIRMED（2716）+ SOURCE_CONFIRMED + CODE_FIXED + RELEASED + DEPLOYED + PROD_VERIFIED（代表封面路径）+ LAB_VERIFIED（原始/短片锚点路径） | 生产 2716：v0.36.67 `POST /thumb/retry` 409 `thumb_no_source`；v0.36.68 部署后 `source_capability=clip_representative`、`thumb_representative_offered=true`；`{"mode":"representative"}` → 202 → pending → ready（2.8s），`thumb_source=event_clip_representative`、`thumb_source_offset_ms=2513`、`thumb_frame_ms=null`、`frame_time_quality=representative_not_trigger_time`、`thumb_verify_engine=rust` | 恢复语义只有原始录像单来源，且 `annotateThumbRepair` 把 raw 不可用等同于全部媒体不可用；短片时间可信度未建模 | FIXED（v0.36.68）→ RELEASED → DEPLOYED → PROD_VERIFIED（代表封面）/ LAB_VERIFIED（锚点回补） | 规范锚点（clip_anchor_ms→first_seen_ms→start_ms）；`resolveThumbSource` 双来源 + 代表封面；`POST /thumb/retry` 空体/`{}`=锚点模式、仅 `{"mode":"representative"}` 走代表封面；`source_capability/source_reason/thumb_source_type/frame_time_quality/thumb_representative` 贯通列表/详情/SSE；代表封面明确标注非触发时刻；禁止跨事件/跨镜头/历史/实时替代与批量/自动回填 | 生产代表封面 202→pending→ready 原位完成且标注准确；LAB 可信短片锚点按 PTS 选帧（±120ms、像素校验）与原始锚点回补通过；短片/检测/人脸不被改动 |
| KJ-R53-002 | 持久化 `ready` 与派生状态不一致：文件缺失/损坏时 API 提示可重新生成，但 `ClaimEventThumbRepair` 对持久化 ready 一律返回 `already_ready`，无法进入 pending | 源码 `thumbStateOf`（派生 missing/failed）vs `ClaimEventThumbRepair`（持久化 ready→already_ready）+ 任务书 | 源码 / LAB | 2026-12-21 | 文件缺失或损坏时必现 | 仅当真实文件无效且原状态/attempt/路径身份匹配时受控 CAS 进入 pending；健康 ready 保持已就绪不被覆盖 | 派生状态允许修复，但 CAS 拒绝 ready 行；用户永远修不了损坏快照 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED + CODE_FIXED + RELEASED + DEPLOYED | `TestRealMediaThumbRepairClipSources` C：持久化 ready + 文件缺失 + 可用原始段 → 202 接受 → ready attempt 6；D：健康 ready 有效文件 → `already_ready` 不变；Go store 测试 `ClaimEventThumbRepairEx`（allowInvalidReady + expectPath + state/attempt/path WHERE） | 派生状态与持久化状态没有统一的受控迁移路径 | FIXED（v0.36.68） | `RequestThumbRepairMode` 对 ready 行先用完整解码校验文件：健康→`already_ready`；无效→`allowInvalidReady=true` 走 `ClaimEventThumbRepairEx(..., ev.ThumbPath, mode)`，UPDATE 同时校验 `thumb_state`、`thumb_attempt`、`thumb_path`；发布写库要求 `thumb_state='pending' AND thumb_attempt=?`；旧文件不被覆盖，失败只清理自己的临时文件 | 损坏文件可修复且 attempt 单调；健康文件字节/路径不变；并发旧任务不能覆盖新结果 |
| KJ-R53-003 | JPEG 校验不足：只检查 3 字节头（`FF D8 FF`）和 `jpeg.DecodeConfig` 尺寸，未证明整图可解码 | 任务书 + 源码 `checkThumbFile`/`backfillThumb` | 源码 | 2026-12-21 | 每次校验 | 发布前完整解码并验证像素尺寸；可选用独立 Rust 实现，但 Go 保留同语义回退 | 截断/损坏但头正常的文件可能被当作可用快照；R52 报告「完整解码」表述过强 | P2 | SOURCE_CONFIRMED + LAB_VERIFIED + CODE_FIXED + RELEASED + DEPLOYED | 共享 fixtures：`header_only.jpg` 3B、`truncated.jpg` 7654B、`garbage.bin`、`oversize_dims_5000x64.jpg`、`pixel_bomb_4096x4096.jpg`；Go/Rust 同结果；生产 2716 `thumb_verify_engine=rust`、`thumb_verify_ms=40` | 校验只到头部/配置级，未做全量解码 | FIXED（v0.36.68）；R52 结论更正：R52-005 中“可解码校验”仅指 `DecodeConfig`，R53 起改为完整解码（Go 或 Rust） | `internal/thumbverify`（Go 完整解码 + Rust CLI 协议 1，≤16MiB/≤4096×4096/≤16MP/结果≤4KiB/2s 截止）；发布前 `Verify`，无效→`jpeg_verify_failed`/`verifier_divergence`；Rust 仅低频单事件手动路径，列表/SSE/实时不调用 | 头部正常但截断的文件被拒绝；Rust 与 Go 对 golden fixtures 判定一致；生产实际走 Rust 并记录引擎/耗时 |
| KJ-R53-004 | 任务可能永久 pending 或晚到覆盖：取消/超时直接返回留下 pending；启动只清 >2 分钟旧行；发布只比 attempt 不比 pending；手动+自动双重 claim 递增 | 源码 `backfillThumb`/`ExpirePendingThumbs`/`UpdateEventThumb`/`RequestThumbRepair` + 任务书 | 源码 / LAB | 2026-12-21 | 超时/取消/重启/队列边界 | 有界时间内所有路径收敛到明确终态；旧任务不能覆盖新结果；手动与自动不重复递增 | ctx 取消直接 return；进程重启前 2 分钟内的 pending 永不清理；旧 worker 可写回已换手的行；attempt 被多算 | P1 | SOURCE_CONFIRMED + LAB_VERIFIED + CODE_FIXED + RELEASED + DEPLOYED | Go 测试：超时/取消 3s 独立收尾 ctx、启动 `ExpireAllPendingThumbs("orphaned_restart")`、运行期 15s 回收 >45s 无主 pending（跳过活跃 id）、`UpdateEventThumb WHERE pending AND attempt`、`RevertEventThumbRepair` 回滚原状态/模式；任务 token=claim attempt | 生命周期缺终态收尾与所有权约束 | FIXED（v0.36.68） | token 绑定 attempt；自动任务 claim 一次、手动用 claim attempt；超时/取消/孤儿分别落 `task_timeout`/`task_cancelled`/`orphaned_task`；失败终态按类型区分 failed/unavailable；协调幂等、有界、无历史回填 | LAB：取消/超时/孤儿在界内到达终态且不残留 pending；晚到 worker 写库失败并删除自己的文件；健康文件/新结果不被覆盖 |
| KJ-R53-005 | 时间语义不真实：`nativeFrame` 对 >0.2s 偏移减 0.2s、段定位有 5s 宽限并回退更早段；回填写 `FrameMS=请求时刻` | 任务书 + 源码 `face_native.go`/`thumbs.go` | 源码 / LAB | 2026-12-21 | 每次回填 | 用真实覆盖与实际帧 PTS 得到帧墙钟时间，误差在帧率容差内；无时间元数据的旧短片只做显式代表封面并标记 `frame_ms` 未知 | 帧时间可能不等于所选帧真实时间，且可能把请求时刻当作触发帧时间展示/持久化 | P1 | SOURCE_CONFIRMED（静态）+ LAB_VERIFIED + CODE_FIXED + RELEASED + DEPLOYED | 真实媒体：A 可信短片锚点 FrameMS 在锚点 ±120ms 内且中心像素红色；B 代表封面 FrameMS=0、偏移约 5.5s；原始段回填用例 FrameMS 容差 ±120ms | 新路径沿用旧 `nativeFrame` 的近似偏移与宽松段匹配 | FIXED（v0.36.68）；`face_native.go` 语义未改动（只用于人脸扫描） | 新 `thumbframe.go`：安全路径/身份复核、ffprobe 实际帧 PTS、ffmpeg 抽帧；原始严格 `start<=anchor<end`；短片锚点要求元数据完整且锚点在实际区间内，按 PTS 选帧并容差 `max(100ms, 1.5×帧间隔)`；代表封面记录媒体内偏移、`thumb_frame_ms=0`；`FrameTimeQuality` 透出 | LAB 真实合成媒体验证帧时间与像素；生产代表封面 `frame_ms=null`、`frame_time_quality=representative_not_trigger_time`；人脸扫描行为无回归 |
| KJ-R53-006 | 部署后 `deploy_guard post` 的 recent-target 覆盖窗口检查与录制器实际策略不一致：按 `[first_seen-pre, last_confirm+post]` 要求覆盖，而目标录制从确认时刻起录，产生 `(confirm-first_seen)+pre` 的缺口 | 部署后守卫（guard-post / guard-post-final / guard-post-final2）+ `inspect_gap.py` 核对 | 生产只读 | 2026-12-21 08:18Z–08:50Z | 连续 4 次守卫 1–2 条失败 | 守卫覆盖窗口与录制器实际起录策略一致，或录制器从 `first_seen-pre` 起录；稳定期不误报 | 事件 #23148（宠物，缺口 22.8s）、#23145（6.6s）、#23137（10.0s）、#23124（0.9s）；缺口起点均为 `first_seen`，终点为确认起录时刻 | 部署后守卫无法给出 0 失败，干扰“部署健康”判定 | P1 | PROD_CONFIRMED + SOURCE_CONFIRMED | `runs/r53/inspect_gap.py`：event 23148 fs 08:41:39 lc 08:42:12 要求 08:41:34–08:42:22，实际段从 08:41:57 起（缺口 22.8s）；23145 缺口 6.6s；23124 缺口 0.9s（重启后首目标） | 守卫期望窗口锚点（first_seen）与 AI 目标录制起录锚点（确认/首次目标帧）不同；R53 未改动录制/AI 目标时序 | OPEN / OBSERVING（下一轮优先） | 下一轮二选一并回归：a) 让目标录制从 `first_seen-pre` 起录（需评估预缓冲与 confirm 延迟）；b) 调整 `scripts/deploy_guard.py` recent-target 期望窗口与录制器策略一致，并补单元测试 | 守卫与录制策略对同一事件给出同一覆盖判定；稳定期 post 0 失败；真实缺口仍能被检出 |

## 二、上一轮结论修正（Round 52）

| ID | R52 原结论 | Round 53 修正 | 依据 |
|---|---|---|---|
| KJ-R52-003 | 终态→pending 有 CAS/冷却；旧任务不覆盖新结果 | 能力已交付，但 Round 53 发现并修复两个边界：持久化 ready 且文件无效时无法进入 pending（见 KJ-R53-002）；发布只比 attempt 不比 pending、取消/超时留 pending（见 KJ-R53-004） | 源码 + LAB |
| KJ-R52-005 | 回填有“解码校验” | 原实现只做 `jpeg.DecodeConfig` 尺寸检查，不是完整解码；R53 起改为 Go 完整解码 + 可选 Rust CLI 完整解码（KJ-R53-003） | 源码 + fixtures |
| KJ-R52-006 | 生产 24 条 `unavailable` 事件 `raw_status=none`，无法回补 | 仍无法按原始录像回补，但短片 `clip_state=ready` 可播，Round 53 提供显式「从事件短片生成代表封面（非触发时刻）」；不能声称触发时刻回补 | 生产全量扫描 |
| KJ-R52-001 | 无源事件显示「没有可回补的原始画面」并拒绝 | 结论仍成立（提示保留），但 R53 对有可播短片的旧事件改为提供代表封面入口；无短片/无源事件仍无按钮并明确原因 | 生产 2716 |

## 三、历史条目状态表（跨轮携带）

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

## 四、生产只读巡检记录（开工 / 部署后）

- 开工 GitHub：main `c622387`（v0.36.67 之后的 3 个文档提交）；v0.36.67 非草稿发布 5 资产；定时 integration run `50722857426` 在 `c622387` 失败（wall 作业 page smoke every route renders 失败，layout sweep 跳过），CI/release 其余成功；非本轮引入，记录于 GITHUB-REVIEW-ROUND-53.md。
- 开工生产（`runs/r53/probe-before.json`，05:38:51Z）：v0.36.67（`8916db9`）；事件 23049：可播放 21858 / 生成中 0 / 可恢复失败 395 / 无可用源素材或策略阻止 100 / 无短片 696；终态 `unavailable/source_frame_expired` 24 条，全部为旧短片记录（`clip_state=ready`、`clip_path` 存在、`clip_*` 元数据全空、`raw_status=none`、无 first_seen/confirm）；`source_capability` 字段尚不存在。
- 部署后 Go 兼容模式（`probe-after-go.json`，08:24:17Z）：v0.36.68（`9863e62`），事件 23124：可播放 21933 / 生成中 0 / 可恢复失败 395 / 无可用源素材或策略阻止 100 / 无短片 696；24 条旧短片记录 `source_capability=clip_representative`、`source_reason=representative_required`、`thumb_representative_offered=true`；`thumb_verify` engine=go、calls=0、helper_version `kanjia-media-core 0.1.0 protocol=1`。
- 切 Rust 并完成真实回补后（`probe-after.json`，08:30:53Z）：事件 23129：可播放 21936 / 生成中 2 / 可恢复失败 395 / 无可用源素材或策略阻止 100 / 无短片 696；终态 23（2716 已 ready）；`thumb_verify` engine=rust、calls=1、rust_calls=1、go_calls=0、fallbacks=0、divergences=0、errors=0、rust_invalid=0、last_engine=rust；settings `thumb_verify_engine=rust`、`media_core_bin=/opt/kanjia/kanjia-media-core`。
- 事件 #2716 生产操作（`runs/r53/flow-after-evidence.json`）：202 → pending → ready 2.8s 原位完成；`thumb_source=event_clip_representative`、`thumb_source_offset_ms=2513`、`thumb_frame_ms=null`、`thumb_verify_engine=rust`、`thumb_verify_ms=40`、`frame_time_quality=representative_not_trigger_time`、`thumb_representative=true`；弹窗节点与短片视频节点不变，播放从 1.19s 前进到 4.30s，未暂停；页面错误 0；事件不在当前列表窗口（旧事件），卡片刷新由 LAB harness 验证。
- 部署后守卫（`guard-post-final2.log`）：版本/二进制/摄像头/人物/人脸/标签/录制镜头/短片队列/存储/管线/ERROR 全部 PASS；仅 2 条 recent-target 覆盖窗口 FAIL（见 KJ-R53-006，守卫窗口与录制策略不一致，非 R53 回归）。部署后重启 1 次为显式切换 `thumb_verify_engine=rust` 所致（`restart_needed=true`）。

## 五、NOT_RUN / 未验证

- 生产「原始录像锚点回补」与「可信短片锚点回补」成功路径：NOT_RUN（24 条旧短片记录均无元数据/无原始覆盖）；由 LAB 真实媒体（`TestRealMediaThumbRepairClipSources`、`TestRealMediaThumbRepairBackfillFromRawSegment`）验证。
- 生产损坏 ready 文件修复、健康 ready 幂等回归：NOT_RUN（无自然样本）；Go/LAB 验证。
- 生产 Go 回退（helper 缺失/崩溃/超时/协议错误）：NOT_RUN；Go/LAB 验证；生产实际走 Rust。
- 生产卡片原地刷新：NOT_RUN（#2716 不在当前列表窗口）；LAB UI harness 106/106 验证。
- Safari/Firefox、非 linux/amd64 架构、真实多样化 JPEG 压测：NOT_RUN。
- 批量/历史快照回填、自动人脸重扫、改动 AI/录像/人脸阈值或录像策略：不做 / NOT_RUN（任务书禁止）。
- 生产故障注入（删除缩略图文件、权限破坏、磁盘满、断电）：NOT_RUN（任务书禁止）。
