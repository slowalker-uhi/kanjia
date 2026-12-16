# 问题登记册 · Round 32

版本：`v0.36.39` → `v0.36.40`（`6f41fc0`）　时间：2026-12-16（Asia/Shanghai）
状态词：OPEN / INVESTIGATING / FIXED / OBSERVING / DEFERRED / DISPROVED，可加环境前缀（CODE / LAB / PROD）；验证等级 LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED / NOT_RUN / BLOCKED。
说明：本轮本地已按约定清除 Round 31 文件夹；下列历史条目原义与 ID 沿用，仅更新本轮状态。

---

## 一、本轮新登记

### KJ-UI-R32-001 — 概览「无有效画面」提示依赖 live 统计就绪，与离线告警重复/缺位
- 发现来源：Round 32 开挖 BEFORE/AFTER 真实生产截图对照 + 源码核对
- 环境：PROD `v0.36.39` / `v0.36.40`
- 观察窗口：2026-12-16 02:34Z–03:08Z（+08 10:34–11:08）
- 频次：确定性（依赖重启后 live 统计就绪时机）
- 预期：同一时间窗内概览表、相机页、实时墙与提示条对同一镜头给出同一状态；同一批设备不出现两条重复警示；`live` 统计未就绪时提示条不静默消失
- 实际：`overview.js:109-111` 媒体条条件 `live.length && mediaOnline < live.length`；重启后首轮 AFTER 采集时仅显示「N 个设备有未恢复的离线告警」一条，同时概览表列出 2 路离线；BEFORE（v0.36.39，live 已就绪）时同一批设备同时出现两条提示（「N 路镜头当前没有有效画面」+「N 个设备有未恢复的离线告警」）。稍后采集时相机状态变化又显示两条
- 业务影响：运维在概览上对「离线/无画面」的提示时有时无、重复或计数与表格不一致，降低告警可信度；不影响录像写入
- 严重度：P2
- 证据等级：生产确认（截图对照 + 源码路径）
- 证据：`KANJIA-UI-ROUND-32-v0.36.40.zip` 中 `production/before/desktop/overview-desktop.png`、`production/after/desktop/overview-desktop.png`；`live-product-round-32.json`
- 根因：两条提示条数据源不同（`/api/system/info.live` 媒体统计 vs `/api/alerts` 开放告警）；媒体条未考虑 live 统计未就绪/未知状态，也未与 `camera_offline` 告警去重
- 状态：**OPEN**（本轮未改 `overview.js`）
- 修复或建议：将同一设备的「无有效画面」与「离线告警」合并为一条（计数按设备/镜头）或明确分主次；媒体条在 `live` 为空时回退到 `cameras/health` 或显示「状态未知/同步中」；加单测覆盖 live 未就绪/就绪/一坏一好
- 验收标准：同一时刻三页（概览/相机/实时墙）对同一镜头状态一致；离线双镜头只出现一条合并警示；重启后 5 秒内不出现提示条静默消失

### KJ-UI-R32-002 — 事件→回放定位提前 5 秒、无来源上下文、返回后丢失筛选/滚动
- 发现来源：Round 32 用户任务实测 + 源码 `events.js`/`playback.js`
- 环境：PROD `v0.36.39` → `v0.36.40`
- 观察窗口：2026-12-16 02:34Z（BEFORE）/ 03:05Z（AFTER）
- 频次：确定性
- 预期：从事件详情跳到同一镜头同一天的录像并落到事件发生时刻；回放页显示来源事件并能返回事件列表；返回后筛选、已加载页数、滚动位置与详情上下文保持；SSE 不打断
- 实际（旧）：`openDetail` 跳转传 `String(e.start_ms - 5000)`；无来源标记/返回按钮；事件页 state 只在内存；SSE `state.items.unshift(e)` 直接重绘列表
- 业务影响：用户需要手动往前拖找事件时刻；返回后要重新筛选并重新滚动到原位置
- 严重度：P1（核心查看流程）
- 证据等级：生产确认 + LAB 复现
- 证据：`event-playback-round-32.json`；BEFORE/AFTER 流程截图（`events-filtered` / `event-detail` / `playback-from-event` / `events-returned` × desktop/m390/m320）；`runs/r32/fe/harness-final.log`
- 根因：跳转偏移硬编码；无跨视图上下文存储；SSE 直接操作列表
- 状态：**FIXED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.40 `6f41fc0`）
- 修复：`evctx.js`（per-tab sessionStorage 有界状态）；`events.js` 保存/恢复筛选与滚动、SSE 待处理 chip；`playback.js` 来源条/#pbBackEv/`resolveJump()`；`app.css` 移动端紧凑布局
- 验收标准：生产三视口事件→回放→返回：筛选/类型恢复、卡片数不变、滚动差值 0；回放 `cursor == start_ms`（m320 允许播放推进 ~0.2s）；视频 `readyState=4`、`videoWidth>0`；LAB 覆盖分类/深链/SSE/history.back

### KJ-UI-R32-003 — 回放时钟无日期、定位失败情形未分类
- 发现来源：Round 32 任务实测 + `playback.js`
- 环境：PROD `v0.36.39` → `v0.36.40`
- 观察窗口：2026-12-16 03:05Z–03:08Z
- 频次：确定性
- 预期：回放时钟能区分同一天/跨天；事件时间无录像/开放尾/过期/当天无段/加载失败时给准确说明与可用路径（最近一段/时间轴）
- 实际（旧）：`#pbClock` 只显示 `fmtHMS(now)`；`startAt` 找不到录像只 toast「该时间之后没有录像」并停滞
- 业务影响：跨午夜或录像不连续时用户无法判断当前时钟对应哪一天；无录像时缺少可行动说明
- 严重度：P2
- 证据等级：生产确认（时钟标题）+ LAB 复现（分类分支）
- 证据：`KANJIA-UI-ROUND-32-v0.36.40.zip` AFTER `playback-from-event-*`（时钟 10:58:54 / title 2026/12/16 10:58:54）；`runs/r32/fe/harness-final.log`
- 根因：时钟格式未带日期；定位只处理命中段
- 状态：**FIXED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.40 `6f41fc0`）
- 修复：`fmtClockLabel(ms)`（同日 HH:MM:SS，跨日完整日期时间）+ `title=fmtT`；`resolveJump()` 结合 `/api/recordings/stats` 区分开放尾/保留期/无录像/当天无段/加载失败并提供「跳到最近一段」
- 验收标准：跨日显示完整日期时间；LAB 7 类分支全部通过

### KJ-UI-R32-004 — 回放冷启动 HEVC 转码 seek 首帧 >25 秒
- 发现来源：Round 32 AFTER 首轮生产采集
- 环境：PROD `v0.36.40`（沿用 `v0.36.39` 转码/seek 路径）
- 观察窗口：2026-12-16 02:4xZ（部署后首轮）/ 03:06Z（热态）
- 频次：冷启动首请求偶发（本轮 1/1 次桌面首轮 12s/25s 未出帧；35s 等待后成功；后续 m390/m320/深链约 1s）
- 预期：事件跳转后合理时间内出首帧
- 实际：864×480 首帧在冷启动转码 seek 时超过 25 秒才出现（`videoWidth=0/currentTime=0`）；同一段随后热态 <1s
- 业务影响：部署/重启后第一次事件回放可能长时间黑屏等待
- 严重度：P2
- 证据等级：生产确认（首轮采集 `flow-after` 原记录；复跑成功）
- 证据：两次 AFTER 采集日志与 `flow-after.json`（最终成功记录 864×480、`rs=4`）
- 根因：`未定位`（HEVC 源中间段 seek + 转码冷启动；非本轮引入）
- 状态：**OPEN**（本轮未改转码/seek）
- 修复或建议：对事件跳转预热/减少转码启动开销，或用片段内对齐关键帧 seeks；独立评估
- 验收标准：重启后首次事件回放 25 秒内出首帧（生产复测）

### KJ-UI-R32-005 — R31 截图包 22px 模糊仍泄露设备标识/内网 IP/宿主路径
- 发现来源：外部独立审查（Round 32 任务书 §1.1 / §8.1）
- 环境：旧 R31 ZIP（素材已清除）
- 观察窗口：2026-12-16
- 频次：确定性
- 预期：不透明最小遮罩，真实画面不可识别；文本/JSON/README 不含设备标识、userId、内网 IP、宿主路径
- 实际（旧）：`video,img{filter:blur(22px)}` 仅模糊像素，仍可辨认；原始平铺 PNG 无法追溯式清除
- 业务影响：隐私证据外泄风险
- 严重度：P1（隐私）
- 证据等级：确认（外部审查 + 旧脚本 `runs/r31_shots2.py`）
- 证据：本目录 `KANJIA-UI-ROUND-31-v0.36.39-REDACTED.zip`（重新采集包）
- 根因：脱敏策略只做 CSS 模糊，未隐藏元素、未做 DOM 文本脱敏
- 状态：**FIXED（已撤回旧包、本地清除、重新采集纠正包）**
- 修复：`runs/r32_shots.py` 对每个 video/img 覆盖不透明 `#23232b` 色块并隐藏原元素、提高状态浮层 z-index、DOM 文本别名与 IP/MAC/路径/长数字替换；R31 旧包不再分发，本地已删除
- 验收标准：新包逐图检查无可辨画面/文本敏感项；`KANJIA-UI-ROUND-31-v0.36.39-REDACTED.zip` 30 张、索引与 SHA256SUMS 一致

---

## 二、复核 R31 结论

| 结论 | 本轮复核 |
|---|---|
| 相机页截图全部绿色在线（含 camera-3/lens-1、camera-4/lens-1 无画面） | **DISPROVED（.39/.40）**：生产 `#/cameras` 截图中离线相机镜头徽标为「媒体不可用」，非绿色；与概览离线一致 |
| 概览两个黄色提示重复 | **确认存在（.39）**：2 路无有效画面 + 2 设备离线告警；.40 首轮采集缺媒体条（见 KJ-UI-R32-001），未合并 |
| 实时页「等待资源」vs「媒体不可用」不一致 | 本轮未改实时墙预算/状态逻辑；沿用 R31 实现（KJ-UI-R31-001） |
| 回放时钟 23:57 与日期/蓝色索引差异 | 回放时钟本轮改为带日期标题（KJ-UI-R32-003）；索引/时间轴映射未改 |

---

## 三、历史条目状态（沿用原定义）

| ID | 原义 | 本轮状态 | 说明 |
|---|---|---|---|
| KJ-UI-R31-001 | 实时墙按相机级判断媒体可用、概览把不可用显示在线 | **FIXED / RELEASED / DEPLOYED / PROD_VERIFIED**（v0.36.38/.39） | 保持；遗留隔离恢复计时/双镜头/冷源 NOT_RUN |
| KJ-AI-R31-001 | Extractor keyframe gate 竞态（8b2fd74） | **REVERTED（6bb4ebe）/ 未发布** → 同 KJ-AI-R29-002 | 恢复 8b2fd74 前行为；f782b45 探针保留；RTSP B 帧仍未通过 |
| KJ-UI-R29-003 | WS 原型无服务端开关 | **FIXED / PROD_VERIFIED**（v0.36.37） | `stream.live_ws=false` 保持 |
| KJ-UI-R29-002 | 实时墙预算被离线相机占满 | **FIXED / PROD_VERIFIED**（v0.36.36） | 已被 KJ-UI-R31-001 升级 |
| KJ-UI-R29-001 / KJ-UI-R19-002 | 六路同页 / H1 连接饥饿 | **PARTIAL** | 未动（WS 默认关） |
| KJ-AI-R29-001 | 补检同轨迹未收成一条事件 | **LAB_VERIFIED + RELEASED/DEPLOYED（v0.36.38/.39）** | 本轮未重跑（NOT_RUN） |
| KJ-AI-R29-002 | B 帧 H.264 offers=0 | **INVESTIGATING** | 8b2fd74 已回滚隔离；RTSP 路径 R31 15–20s 0 帧（首帧~18.6s）；本轮无新假设、未实验 |
| KJ-R28-005 | 概览在线 vs 运维媒体不可达语义 | **FIXED**（R31 KJ-UI-R31-001） | 保持；新增 KJ-UI-R32-001 为提示条合并/就绪问题 |
| KJ-R28-001 | publish 草稿按 tag 查 404 | **FIXED / PROD_VERIFIED** | v0.36.40 自动公开 5 资产 |
| KJ-R28-002 | AI 计数撕裂 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-R28-003 | 同一停留写两个事件 | **CODE_FIXED；真实未通过** → KJ-AI-R29-001 | 保持 |
| KJ-R28-004 | faces_quarantined 语义 | **FIXED / PROD_VERIFIED** | 保持 |
| KJ-AI-R27-002 | run.ais 重建映射 | **CODE_FIXED；回归 NOT_RUN** | 未做 |
| KJ-R27-005 | integration ffmpeg 403 | **FIXED** | 保持 |
| KJ-R21-003 | starved 重连发起方未知 | **OBSERVING** | 离线相机的重连/离线告警仍在（见 live-product-round-32.json） |
| KJ-R14-003 | 导出混合音轨 | **OPEN（历史）** | 保持 |
| KJ-R18-004 | 备份轮转误删 | **FIXED / 保护中** | 备份 10 份（新增 pre 备份 104104） |
| KJ-R18-001 | （历史已验） | **LAB_VERIFIED + DEPLOYED** | 保持 |

---

## 四、R31 遗留未跑 / 本轮未做

- 隔离环境「离线→恢复」自动播放计时、双镜头一坏一好、冷源/过期有界探测：NOT_RUN（沿用 R31）。
- 真实 `.39/.40` 逐镜头 `kjcover` 新窗口覆盖：本轮未重跑（仅只读巡检 `live-product-round-32.json`：6 镜头其中 3 个有录像段、3 个 count=0，和升级前一致）。
- 概览告警合并：未做（KJ-UI-R32-001）。
- WS 接入 `#/live`：未做。
- B 帧真实 RTSP 实验：NOT_RUN。
- 200% 缩放/焦点/axe：NOT_RUN。
