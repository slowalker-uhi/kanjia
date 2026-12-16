# 问题登记册 · Round 33

版本：`v0.36.40`（`6f41fc0`）→ `v0.36.41`（`3dadfcf`）→ `v0.36.42`（`1a7a8a4`）　时间：2026-12-16（Asia/Shanghai）
状态词：OPEN / INVESTIGATING / FIXED / OBSERVING / DEFERRED / DISPROVED；验证等级 CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED / NOT_RUN / BLOCKED。
说明：本轮本地已按约定清除 Round 32 文件夹；下列历史条目原义与 ID 沿用，仅更新本轮状态。本轮新登记条目与 Round 33 任务书 §1 外部复审编号对应（001–006）。

---

## 一、本轮新登记

### KJ-UI-R33-001 — 回放定位「首帧竞争」：先预载首段、先拉缩略图带、目标段启动即报「已定位」
- 发现来源：Round 33 任务书 §1 外部独立复审 + 本轮生产 BEFORE 实测（`flow-before.json`）
- 环境：PROD `v0.36.40` → `v0.36.41`/`v0.36.42`；LAB `v0.36.42`
- 观察窗口：2026-12-16 11:56Z（BEFORE）/ 13:25Z（AFTER）
- 频次：确定性（有 `t` 的每次加载）
- 预期：从事件/深链/显式时间进入时只请求目标段；目标首帧稳定后再加载缩略图带与下一段预载；只有目标首帧就绪才显示「已定位到事件时间」
- 实际（旧 `playback.js`）：`loadDay` 先 `dual.preload(segURL(first,0))`、`loadStrip(from,to)`，再 `resolveJump`；`startAt` 内立即 `preloadNext()` 且立刻 `setJumpState("已定位到事件时间")`；`DualVideo.play` 吞掉 `play()` rejection；`strips.go` 全局 `stripMu` 串行 12 帧采样；`media.go` 先 `Flush` 200 再转码（HTTP 200/首字节不等于首帧）。BEFORE 生产请求顺序 `/api/recordings` 122ms → `/api/thumbs/strip` 154ms → `/media/15704`+`/media/15707` 159ms
- 业务影响：冷启动时目标录像与首段/缩略图带争抢 ffmpeg/CPU，首帧变慢；状态提前报成功，失败/等待不可区分
- 严重度：P1
- 证据等级：生产确认（BEFORE）+ 复现确认（LAB）
- 证据：`playback-performance-round-33.json`、`event-playback-round-33.json`；`KANJIA-UI-ROUND-33-v0.36.42.zip` 中 `playback-from-event-*`（BEFORE/AFTER）；`playback-performance-round-33.json（lab_media_integration_evidence 节）`
- 根因：`playback.js` 载入流程顺序（预载/缩略图带在定位之前）+ `startAt` 立即标记成功 + `DualVideo.play` 静默失败
- 状态：**FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.41 `3dadfcf`；v0.36.42 延续）
- 修复：target-first（有 `seekMS && source` 时 `loadDay` 不预载首段、不请求 strip，`stripAfterTarget` 600ms 延迟）；`targetReady()` 仅在当前 video `readyState≥2 && videoWidth>0` 时确认「已定位到事件时间」并触发 strip/下一段预载；12s 慢加载提示；`preloadNext` 仅在 `autoNext` 且目标就绪后；`media.go` 转码前 `os.Stat(seg.Path)` 缺失返回 404（`media_test.go` 覆盖）
- 验收标准：生产 AFTER 三视口请求顺序 `/api/recordings` → `/media/…` → `/api/thumbs/strip`；首帧 640×360、`readyState=4`、`paused=False`；`jumpState` 在首帧后才为「已定位到事件时间」；LAB media 10/10（含 `target_first_no_strip_before_media`、`fast_switch_cancelled_old`、`leave_cancelled_old`、`no_orphan_ffmpeg_after_close`）

### KJ-UI-R33-002 — 定位正确性：非法镜头静默回退、段边界与状态语义不严谨、当天边界固定 86400e3
- 发现来源：Round 33 任务书 §1 外部复审 + 源码核对
- 环境：PROD `v0.36.40` → `v0.36.41`/`v0.36.42`；LAB
- 频次：确定性（条件触发）
- 预期：显式指定的镜头不存在/无权限时明确告知，不跳不相干视频；段命中用半开区间且处理「事件开始 == 上一段结束」；「还在写入」「已过保留期」只在有证据时说明；`stats` 失败不降级为「无录像」；日边界 DST 安全；索引 2000 段上限有提示
- 实际（旧）：`lens` 不在列表时回退 `lenses[0].id`；`findIndex`/`resolveJump` 用闭区间 `<=`；`stats.newest + 30min` 直接声称「还在写入」；`evEnd < oldest` 直接说「已过保留期」；`stats` 失败静默；`to = from + 86400e3`；`limit=2000` 无提示
- 业务影响：参数错误/权限问题被静默替换为其它镜头；边界/失败场景给出错误解释
- 严重度：P1（静默错误镜头）；其余 P2
- 证据等级：源码推断 + LAB 复现（harness 分类场景）
- 证据：`runs/r33/harness-r33.log`（`gap day explained`、`open tail`、`retention`、`no recordings`、`load failure`、深链无来源）；`event-playback-round-33.json`
- 根因：参数校验与状态分类缺失
- 状态：**FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**（v0.36.41 `3dadfcf`；生产已部署，失败分类路径为 LAB 验证）
- 修复：`lensMissing`（不加载、显示「找不到指定的镜头（可能已删除，或当前账号没有权限）」）；`findIndex`/`resolveJump` 半开区间（最后一段含 `end_ms`），`segments.find(s => s.start_ms <= evEnd && s.end_ms > evStart)` 回退到段首并注明；`stats` 查询失败单独文案；`ahead` 改为「当前索引最新录像到 …，还没有 … 的录像（可能尚未生成或尚未写入索引）」；早于最早改为「事件时间早于最早可用录像（最早 …）」；`dayBounds()` 用 `setDate(+1)`；`limitHit` 提示「索引已达 2000 段上限，较早的录像未列出」；`query.lens` 显式值校验
- 验收标准：LAB 分类场景全部通过；生产正常路径无回归

### KJ-UI-R33-003 — 异步生命周期：旧 handler/旧请求/旧播放/旧缩略图可覆盖新页面，监听器与定时器泄漏
- 发现来源：Round 33 任务书 §1 外部复审 + 源码核对 + LAB 复现
- 环境：PROD `v0.36.40` → `v0.36.41`/`v0.36.42`；LAB
- 频次：确定性（快速切换/离开时）
- 预期：路由切换时旧 handler 的异步结果不能提交 dispose/title/route 事件；快速切镜头/日期/时间取消旧目标请求、旧转码/旧缩略图；旧响应/事件不覆盖新状态/时钟/错误；离开页面释放所有资源；监听器/定时器清理
- 实际（旧）：`router.js` 等待 handler 无世代检查；`playback.js` `loadDay` 无取消/世代；`DualVideo.stop()` 不清 `dataset.url/base`，旧元素 1.5s 后才清；`events.js` `restoreList` 异步无取消；resize 监听（行 605）与 qTimer（行 629）未清理；`player.js` `play().catch(()=>{})` 吞错
- 业务影响：快速操作后页面显示旧数据/旧错误/旧时钟，媒体请求与 ffmpeg 残留占用资源
- 严重度：P1
- 证据等级：LAB 复现（`media_integration.py` 修复后 10/10）+ 源码
- 证据：`playback-performance-round-33.json（lab_media_integration_evidence 节）`（`fast_switch_cancelled_old`、`leave_cancelled_old`、`no_orphan_ffmpeg_after_close`：baseline 4 → after close 4）；`runs/r33/harness-r33.log`
- 根因：缺少世代/取消令牌与所有权
- 状态：**FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**（v0.36.41 `3dadfcf`；v0.36.42 延续）
- 修复：`router.js` 世代 + `AbortController`（旧 handler 返回后只调用自身 cleanup，不提交）；`playback.js` `gen`/`loadAbort`/`targetToken`/`targetTimer`/`stripTimer`/`stripAfterTarget`/`disposed`，`loadDay` 传 signal、await 后校验世代，`cancelPlayback()`，`releaseStrip()` 延迟且带世代校验，`cleanup()` 在 await 前注册并在 `routeSignal` abort 时执行；`DualVideo` epoch + `onPlayError` + `stop()` 清 `dataset.url/base`；`events.js` `loadSeq` 丢弃过期响应，`disposed` 守卫，清理 resize/pagehide/IO/SSE
- 验收标准：LAB `media_integration.py` 10/10；快速切换后旧 `/media` 请求 `ERR_ABORTED`；关闭页面后 ffmpeg 数回落 baseline

### KJ-UI-R33-004 — 事件列表：最后一次筛选被丢弃、SSE 破坏分页/忽略 hour、无上限队列、原始 scrollY 恢复与批量静默失败
- 发现来源：Round 33 任务书 §1 外部复审 + 源码核对
- 环境：PROD `v0.36.40` → `v0.36.41`/`v0.36.42`；LAB
- 频次：确定性（条件触发）
- 预期：最后一次筛选请求生效且旧响应不覆盖；SSE 不改变已加载列表与分页一致性；SSE 过滤遵循 `hour`/本地窗口；待处理队列有界并可显式刷新；返回列表恢复到同一事件锚点；批量操作失败如实报告
- 实际（旧）：`state.loading` 守卫丢弃最后一次请求；`applyPending` `unshift` 未同步 `offset` 导致下一页重复/漏项；`acceptLive` 忽略 `hour`；`pendingLive` 无上限线性去重；返回按原始 `scrollY` 恢复（移动端筛选面板折叠后错位）；批量 `evMark`/`evDel` 静默吞失败
- 业务影响：筛选结果错乱、翻页重复、返回位置错位、失败操作显示成功
- 严重度：P2
- 证据等级：LAB 复现（harness）+ 生产 AFTER 锚点验证
- 证据：`runs/r33/harness-r33.log`；`event-playback-round-33.json`；`KANJIA-UI-ROUND-33-v0.36.42.zip` AFTER `events-returned-*`
- 根因：`events.js` 请求/分页/恢复状态机与 SSE 处理耦合
- 状态：**FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.41 `3dadfcf`）
- 修复：`loadSeq` 最后一次生效；固定时间窗 `windowFrom/windowTo`；`MAX_PENDING=50` + `pendingIds` 去重 + 超限「有新事件 · 点击刷新列表」；`acceptLive` 支持 `hour` 与窗口；锚点卡片恢复（`anchorId/anchorTop`，兼容 `scrollY` 兜底）；批量 toast `已处理 N 条，M 条失败`；`q`/`personName` 不持久化
- 验收标准：LAB 全部通过；生产三视口 `anchor_before_top == anchor_after_top`、`cards 40→40`、筛选保持

### KJ-UI-R33-005 — 事件上下文 `evctx.js` 持久化搜索词/人物名，无 TTL/账号绑定/上限，退出登录不清
- 发现来源：Round 33 任务书 §1 外部复审（隐私）
- 环境：PROD `v0.36.40` → `v0.36.41`/`v0.36.42`；LAB
- 频次：确定性
- 预期：只保存最小会话上下文（类型/镜头/状态/时间范围/数量/锚点/滚动）；不把敏感自由文本写入 sessionStorage；账号/会话变化、退出登录、401 时清除；字段有类型/数值/上限；无 token/URL/私人姓名；旧异步不能重写
- 实际（旧）：`evctx.js` `saveEventList` 持久化 `q`（最多 120 字）与 `personName`（80 字）；`read` 只校验 `v`；`loaded/scrollY` 只有下限；`main.js` 退出登录/401 只清 token
- 业务影响：共享浏览器/退出登录后同标签页可能残留上次搜索词/人物名等敏感上下文
- 严重度：P1（隐私）
- 证据等级：源码确认 + LAB 验证（V2 逻辑）
- 证据：`internal/web/dist/assets/js/evctx.js`（V2）、`main.js`；`GITHUB-REVIEW-ROUND-33.md`
- 根因：上下文存储设计未做最小化与生命周期绑定
- 状态：**FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**（v0.36.41 `3dadfcf`）
- 修复：`V=2`；`q`/`personName` 仅模块内存（同标签同账号切换事件页仍可用，刷新/新标签不落盘）；`u` 账号绑定 + 30 分钟 TTL（未来时间 >60s 拒绝）+ `MAX_LOADED=2000`/`MAX_SCROLL=1e7`/`RANGES`/`BUCKETS` 白名单；`saveEventSource(e,user)`/`readEventSource(user)`；`clearEventCtx()` 在 `setUnauthorizedHandler`、退出登录、账号变化时调用
- 验收标准：sessionStorage 中无 `q`/`personName`；账号不匹配/TTL 过期读取为 null；退出登录/401 后 keys 清空

### KJ-UI-R33-006 — 概览提示条仍重复（无有效画面 + 未恢复离线告警），且依赖 live 统计就绪
- 发现来源：Round 32 KJ-UI-R32-001 延续 + Round 33 任务书 §1.2/§6.2
- 环境：PROD `v0.36.42`
- 观察窗口：2026-12-16 13:25Z（AFTER 截图）
- 频次：确定性（依赖 live 统计）
- 预期：同一设备/镜头只出现一条合并警示（按逻辑镜头/设备单位）；未知/冷源/过期分开；保留 record_gap/disk/AI 等真实告警
- 实际：AFTER 概览仍显示 1 条无画面提示 + 1 条离线告警（`live` 已就绪时两条并存）
- 业务影响：告警重复、可信度下降；不影响录像
- 严重度：P2
- 证据等级：生产确认（截图）
- 证据：`KANJIA-UI-ROUND-33-v0.36.42.zip` `production/after/desktop/overview-desktop.png`
- 根因：`overview.js` 媒体条（`live`）与 `/api/alerts` 开放告警未合并
- 状态：**OPEN**（本轮未改 `overview.js`；按任务书 §6.2 有余量才做）
- 修复或建议：合并同设备离线/无画面提示；`live` 未就绪回退 `cameras/health` 或显示「状态未知/同步中」；单测覆盖
- 验收标准：同一时刻概览/相机/实时墙状态一致；离线双镜头仅一条合并警示

### KJ-UI-R33-007 — 切换镜头后点「播放」无反应（`currentSrc` 残留旧 URL）
- 发现来源：Round 33 LAB 真实媒体集成（`media_integration.py` 首轮失败）+ `dbg_switch.py` 复现
- 环境：LAB `v0.36.40`/`v0.36.41`；PROD `v0.36.41` → 修复于 `v0.36.42`
- 频次：确定性（切镜头/日期后点播放）
- 预期：切换镜头后点「播放」应从当天第一段开始出画面
- 实际：`dual.stop()` 移除 `src` 属性后 Chrome 的 `v.currentSrc` 仍残留旧 URL → `pbPlay` 的 `if (!v.currentSrc)` 误判 → 走 `v.play()` 空操作；`seekBy`/`stepFrame` 同样以 `currentSrc` 判空
- 业务影响：用户在回放页切换镜头后点播放没反应，必须切日期/刷新
- 严重度：P1（核心播放操作；v0.36.40/.41 均存在）
- 证据等级：LAB 复现（`dbg_switch.py`：`pbB src=None` 但 `currentSrc` 残留 `from=3.00`）+ 修复后 LAB 10/10
- 证据：`runs/r33/harness-r33.log`；`playback-performance-round-33.json（lab_media_integration_evidence 节）`；`docs/release-notes-v0.36.42.md`
- 根因：用 `currentSrc` 判断元素是否有源
- 状态：**FIXED / LAB_VERIFIED / RELEASED / DEPLOYED**（v0.36.42 `1a7a8a4`；生产已部署，该操作路径为 LAB 验证）
- 修复：`pbPlay`/`seekBy`/`stepFrame` 改查 `v.getAttribute("src")`
- 验收标准：切镜头后点播放 1 秒级出首帧（LAB `fast_switch_new_target_frame`）

### KJ-UI-R33-008 — Round 32 材料隐私残留与 ZIP 校验缺口（宿主路径、真实 lens id、SHA256SUMS 不全、源码包含历史报告）
- 发现来源：Round 33 任务书 §1.3/§8.2 隐私复审 + 本轮扫描
- 环境：Round 32 审计目录与 ZIP
- 频次：确定性
- 预期：审计材料/压缩包不含真实宿主路径、真实镜头 ID、令牌；SHA256SUMS 覆盖除自身外全部成员；源码包不含历史审计材料
- 实际：`event-playback-round-32.json`（3 处 lens id）与 UI ZIP `flow-after.json`（3 处）；`CI-ROUND-32.md`/`CLEANUP-ROUND-32.md`/`cleanup-manifest-round-32.json` 含 `/DATA`；`settings-desktop.png` 输入框显示宿主路径；R32/R31 ZIP SHA256SUMS 缺 README/index；`CODE-REVIEW-PACK-ROUND-32.zip` 快照含 18 条 R31 历史报告
- 业务影响：隐私与证据完整性缺陷
- 严重度：P2
- 证据等级：确认（扫描 + 视觉检查）
- 证据：`PRIVACY-CORRECTIONS-ROUND-33.zip`（`index.json`、`README.md`、`SHA256SUMS`、`corrected/…`）
- 根因：R32 生成脚本未做结构化递归脱敏；SHA256SUMS 生成范围遗漏；git archive 未排除 `docs/audits`
- 状态：**FIXED**（`PRIVACY-CORRECTIONS-ROUND-33.zip`；原包已删不可恢复，纠正包为准）
- 修复：遮罩设置输入框路径（`路径已遮蔽`）、JSON/文档 `/DATA`→`/DATA`、lens id→`camera-1/lens-1`、重建 R32 UI ZIP（index 同步更新）、重建源码包（去掉 `docs/audits`）、重建 R31 REDACTED ZIP；全部 SHA256SUMS 覆盖 README/index/JSON
- 验收标准：纠正包 CRC/哈希/清单一致；逐图检查无敏感项

### KJ-UI-R33-009 — 回放冷启动 HEVC 转码 seek 首帧 >25 秒（沿用 KJ-UI-R32-004）
- 发现来源：Round 32 AFTER 首轮采集；Round 33 未重新触发
- 环境：PROD `v0.36.42`（转码/seek 路径本轮未改）
- 观察窗口：2026-12-16 02:4xZ（R32）；R33 本轮 AFTER 三视口首帧 642/361/340ms（热态）
- 频次：冷启动首请求偶发
- 预期：重启/冷态后首次事件回放合理时间内出首帧
- 实际：R32 记录 864×480 首帧冷启动 >25s（热态 <1s）；R33 未复测冷启动
- 业务影响：部署/重启后第一次事件回放可能长时间黑屏等待
- 严重度：P2
- 证据等级：生产确认（R32 记录）
- 证据：`docs/audits/round-32/event-playback-round-32.json`（R32 已交付；本地副本随轮次清理）
- 根因：未定位（HEVC 源中间段 seek + 转码冷启动）
- 状态：**OBSERVING**（本轮 target-first 去掉首段/strip 竞争，冷启动待复测）
- 修复或建议：预热/关键帧对齐 seek；独立评估
- 验收标准：冷态首次事件回放 25 秒内出首帧

---

## 二、复核 Round 32 结论与更正

| 结论（R32） | 本轮复核 |
|---|---|
| KJ-UI-R32-001 概览提示重复/依赖 live 统计 | 确认仍存在（v0.36.42 AFTER 截图两条）；转记 KJ-UI-R33-006 OPEN |
| KJ-UI-R32-002 事件→回放定位/返回上下文 | 保持 FIXED/PROD_VERIFIED；R33 升级为 target-first 精确首帧后确认（KJ-UI-R33-001） |
| KJ-UI-R32-003 时钟日期与失败分类 | 保持 FIXED；R33 进一步细化文案与半开区间（KJ-UI-R33-002） |
| KJ-UI-R32-004 冷启动 HEVC seek >25s | 状态改 OBSERVING（本轮未复测，KJ-UI-R33-009） |
| KJ-UI-R32-005 R31 22px 模糊隐私包 | 旧包已撤回并重新采集；R32 自身残留（路径/lens id/校验和）由 `PRIVACY-CORRECTIONS-ROUND-33.zip` 纠正（KJ-UI-R33-008） |
| R31「相机页全绿在线」结论 | **更正 R32 的 DISPROVED 表述**：R32 采样未见全绿，但不能否定 R31 原采样（不同时间窗/版本）；按任务书记为 **NOT_REPRODUCED / OBSERVING**，R31 原记录保持 |
| R32 实时页「等待资源」vs「媒体不可用」 | 本轮未改实时页；沿用 R31 实现 |

---

## 三、历史条目状态（沿用原定义）

| ID | 原义 | 本轮状态 | 说明 |
|---|---|---|---|
| KJ-UI-R32-001 | 概览无画面提示依赖 live 统计、与离线告警重复 | **OPEN** → 转记 KJ-UI-R33-006 | 本轮未改 `overview.js` |
| KJ-UI-R32-002 | 事件→回放定位提前 5 秒/无来源/返回丢失 | **FIXED / RELEASED / DEPLOYED / PROD_VERIFIED** | 保持；R33 升级 target-first |
| KJ-UI-R32-003 | 回放时钟无日期、失败未分类 | **FIXED / RELEASED / DEPLOYED / PROD_VERIFIED** | 保持；R33 细化 |
| KJ-UI-R32-004 | 回放冷启动 HEVC seek 首帧 >25s | **OBSERVING**（同 KJ-UI-R33-009） | 本轮未复测 |
| KJ-UI-R32-005 | R31 截图 22px 模糊泄露 | **FIXED**（旧包撤回、重采） | 进一步由 R33 隐私纠正包补齐 |
| KJ-UI-R31-001 | 实时墙按相机级判断媒体可用、概览把不可用显示在线 | **FIXED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.38/.39） | 保持；遗留隔离恢复计时/双镜头/冷源 NOT_RUN |
| KJ-AI-R31-001 | Extractor keyframe gate 竞态（8b2fd74） | **REVERTED（6bb4ebe）/ 未发布** → 同 KJ-AI-R29-002 | 保持；f782b45 探针保留；RTSP B 帧仍未通过 |
| KJ-UI-R29-003 | WS 原型无服务端开关 | **FIXED / PROD_VERIFIED**（v0.36.37） | `stream.live_ws=false` 保持 |
| KJ-UI-R29-002 | 实时墙预算被离线相机占满 | **FIXED / PROD_VERIFIED**（v0.36.36） | 保持 |
| KJ-UI-R29-001 / KJ-UI-R19-002 | 六路同页 / H1 连接饥饿 | **PARTIAL** | 未动（WS 默认关） |
| KJ-AI-R29-001 | 补检同轨迹未收成一条事件 | **LAB_VERIFIED + RELEASED/DEPLOYED**（v0.36.38/.39） | 本轮未重跑（NOT_RUN） |
| KJ-AI-R29-002 | B 帧 H.264 offers=0 | **INVESTIGATING** | 8b2fd74 已回滚隔离；本轮无新假设、未实验 |
| KJ-R28-005 | 概览在线 vs 运维媒体不可达语义 | **FIXED**（R31 KJ-UI-R31-001） | 保持 |
| KJ-R28-001 | publish 草稿按 tag 查 404 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-R28-002 | AI 计数撕裂 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-R28-003 | 同一停留写两个事件 | **CODE_FIXED；真实未通过** → KJ-AI-R29-001 | 保持 |
| KJ-R28-004 | faces_quarantined 语义 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-AI-R27-002 | run.ais 重建映射 | **CODE_FIXED；回归 NOT_RUN** | 未做 |
| KJ-R27-005 | integration ffmpeg 403 | **FIXED** | 保持 |
| KJ-R21-003 | starved 重连发起方未知 | **OBSERVING** | 离线相机的重连/离线告警仍在（见 event-playback-round-33.json（live_product 节）） |
| KJ-R14-003 | 导出混合音轨 | **OPEN（历史）** | 保持 |
| KJ-R18-004 | 备份轮转误删 | **FIXED / 保护中** | 备份 12 份（本轮未删任何备份） |
| KJ-R18-001 | （历史已验） | **LAB_VERIFIED + DEPLOYED** | 保持 |

---

## 四、本轮未跑 / 遗留

- 概览告警合并：未做（KJ-UI-R33-006）。
- 冷启动 HEVC seek 复测：NOT_RUN（KJ-UI-R33-009）。
- 生产环境无录像/开放尾/过期/权限/加载失败分类：仅 LAB harness + 单测，生产未实测。
- 隔离环境「离线→恢复」自动播放计时、双镜头一坏一好、冷源/过期有界探测：NOT_RUN（沿用 R31）。
- `.39 + 104104` 隔离回滚验证：本轮已完成（`playback-performance-round-33.json（rollback39_evidence 节）`）。
- B 帧真实 RTSP 实验、AI 回归、WS 接入、200% 缩放/焦点/axe、云集成 workflow：NOT_RUN。
