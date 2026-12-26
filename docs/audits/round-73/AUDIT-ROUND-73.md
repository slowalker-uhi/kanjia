# 审计登记册 — Round 73

- 生成时间：2026-12-26（Asia/Shanghai）；收尾更新：2026-12-27（v0.37.5 发布、部署、观察与 BEFORE/AFTER 截图后）
- 产品版本：**v0.37.5**（tag `v0.37.5` → `12a502c92c15c6135a48d9cc3185fd7e1860a138`；回填 `ef51db45c93febc05d10fe5ed5c887bf6ec56b0c`；产品提交 `6349bf7` / `6d95763`）；本轮依次发布 **v0.37.3**（`dc267a3`；回填 `1888d44`）、**v0.37.4**（`b681316`；回填 `36c03cf`）；基线/回滚 v0.37.2（`af222f4`）
- 轮次性质：只读生产健康审查（v0.37.2）→ 实时页稳定性与事件短片两条根因审计 → 用户确认 D1/D2 与待机策略 A → v0.37.3 / v0.37.4 / v0.37.5 三次发布、生产部署 → 生产验收与 BEFORE/AFTER 截图。
- 说明：沿用 R53–R72 历史登记册（含 R72 的 10 条，全部带进本表并更新状态）；本轮新增 **KJ-R73-001..012**（12 条）。**两份草拟编号已合并去重**：基线草拟「KJ-R73-003 事件详情 404 放大」并入既有 **KJ-R72-002 / KJ-R67-007 / KJ-R68-008**（不另立 ID）；基线草拟「KJ-R73-004 未知端点 404」→ **KJ-R73-011**；事件短片草拟 001..004 → **KJ-R73-006..009**；实时二轮根因的 `sink.put` 死锁 → **KJ-R73-012**、音频 Ogg granule 时间线 → **KJ-R73-010**。
- 证据：`round-73-health-audit.json`（v0.37.2 只读基线 + v0.37.3/v0.37.4/v0.37.5 部署观察）、`round-73-v0.37.5-evidence.json`（三次发布/部署/验收/BEFORE-AFTER/ZIP 摘要）；两者 `redact_evidence.py check` leaks {}。

## 一、历史问题状态（沿用并更新）

| ID | 标题 | 状态 | 本轮说明 |
| --- | --- | --- | --- |
| KJ-R53-006 | AI_TARGET 录像前录/覆盖缺口 | FIXED_CODE（R65-004 根因） | 沿用 |
| KJ-R54-001..006 | R54 发现 | FIXED | 沿用 |
| KJ-R55-001..006 / KJ-R56-001..005 / KJ-R57-001..005 | R55–R57 发现 | FIXED | 沿用 |
| KJ-R58-005 | 原始录像状态入口 | FIXED（R64-007）+ R65-008 增强 | 沿用 |
| KJ-R58-006 | 证据窗口 | FIXED_PARTIAL | 沿用 |
| KJ-R59-001..007 | R59 发现 | 已修/部分修 | 沿用 |
| KJ-R60-001 | 自动封面不可见 | PARTIAL_PROD_EVIDENCE | 沿用 |
| KJ-R60-002..004 | 容量安全/证据/删除 | R61/R63/R64 + R65 生命周期门 | 沿用 |
| KJ-R60-005 / 006 | Rust 采用/UI 覆盖 | FIXED_PARTIAL | 沿用 |
| KJ-R61-001..004 | 自动封面延迟/采样/标签/任务生命周期 | 修 001/002/003；004 PARTIAL | 沿用 |
| KJ-R61-005 | R61 报告错误 | PARTIAL_PROD_EVIDENCE | 沿用 |
| KJ-R61-006 | UI ZIP 缺页 | FIXED | 沿用；R70 ZIP 240 PNG；R71 ZIP 382 PNG；R72 ZIP 424 PNG；**R73 ZIP 364 PNG（108 BEFORE + 108 AFTER + 148 配对 / 74 对），覆盖 4 视口 × dark/light** |
| KJ-R62-001 | 自动封面 2.5s 延迟 | FIXED（代码）+ PARTIAL（自然样本） | 沿用 |
| KJ-R62-002 / 003 | 候选 PTS / Rust 采用 | FIXED / FIXED+PROD_VERIFIED | 沿用 |
| KJ-R62-004 | 封面 job 目录/TTL/并发 | PARTIAL | 沿用 |
| KJ-R62-005 | 删除保护/竞争/unlink 不可恢复 | FIXED（R63/R64）+ R65 门 | 沿用 |
| KJ-R62-006 | 镜像/备份/临时 tar/日志无界 | FIXED + PROD_VERIFIED | 沿用；R72 删 `/tmp/kanjia-image-v0.37.2.tar`；**R73 三次部署各删 `/tmp/kanjia-image-v0.37.{3,4,5}.tar`，未删旧镜像（保留 v0.37.5 / v0.37.4 / v0.37.3 / v0.37.2 / v0.37.1 / v0.37.0）；本机删 release tar、本地构建 tar 与 `__pycache__`** |
| KJ-R62-007 | housekeeping backup tag 校验 | FIXED | 沿用 |
| KJ-R62-008 | 设置维护卡过期/缺失 | FIXED（R64）+ R65 | 沿用 |
| KJ-R62-009 | 自动封面自然样本 0 | OBSERVING | 沿用 |
| KJ-R62-010 / 011 / 012 | UI harness / LAB 自动封面 / 云端 integration | FIXED | 沿用 |
| KJ-R64-001 | 删除 intent/quarantine/indexed 状态机 | FIXED（代码/测试） | 沿用 |
| KJ-R64-002 | 镜像 ID/恢复点/6GiB | FIXED（代码/测试） | 沿用 |
| KJ-R64-003 | apply 快照/锁/verify | FIXED（代码/测试） | 沿用 |
| KJ-R64-004 | runtime 恢复/卷身份/写屏障 | FIXED（代码/测试） | 沿用 |
| KJ-R64-005 | 同帧触发封面证据 | FIXED（代码/LAB） | 沿用 |
| KJ-R64-006 | 候选采样/统一决策 | FIXED（代码/测试） | 沿用 |
| KJ-R64-007 | raw 顶层字段/文案 | FIXED | 沿用 |
| KJ-R64-008 | write_summary/Go 字段/settings | FIXED | 沿用 |
| KJ-R64-009 | integration E2E | FIXED | 沿用 |
| KJ-R64-010 | 生产双摄像头离线 ~92 分钟 | CLOSED（根因：网络/路由器） | 沿用 |
| KJ-R65-001 | 删除 restore/unlink 未在同一 gate 再确认 | FIXED_CODE | 沿用 |
| KJ-R65-002 | 正常删除缺可信 roots/身份；恢复丢元数据 | FIXED_CODE | 沿用 |
| KJ-R65-003 | 离线/断流/策略闲置无法区分 | FIXED_CODE + FIXED_LAB；PROD 待观察 | 沿用；v0.37.1 起 `policy_idle` 相机按待机处理（KJ-R69-006） |
| KJ-R65-004 | AI_TARGET 前录漏录 | FIXED_CODE | 沿用 |
| KJ-R65-005 | trigger 证据与当前封面分离 | FIXED_CODE + PARTIAL | 沿用 |
| KJ-R65-006 | housekeeping 逻辑删除字节冒充物理释放 | FIXED_CODE | 沿用 |
| KJ-R65-007 | 备份 valid 不等于 restore-ready | FIXED_CODE | 沿用；**R73 三次部署前备份 `bk-20261226-220641-v0.37.2`、`bk-20261227-005639-v0.37.3`、`bk-20261227-022808-v0.37.4` 均 restore_ready（age 3225 ms / 6662 ms / 6216 ms）** |
| KJ-R65-008 | 原始录像状态/cohort/PTS/证据契约 | FIXED_CODE + LAB PASS | 沿用 |
| KJ-R65-009 | 生产 `record_mode=ai_targets` 下段间空隙多数为策略闲置 | OBSERVED / 待所有者确认 | 沿用；**R73 v0.37.5 观察 15 min：C2L1 5 / C2L2 8 新段，最新 6/6 ffprobe 可播** |
| KJ-R65-010 | LAB 断源后重连到流恢复需 ~60s | OBSERVING | 沿用；本轮未复核（LAB 类） |
| KJ-R65-011 | 客户端取消请求时 `/api/persons` 返回 500 并打 ERROR | FIXED（d604062，v0.36.94） | 沿用；R72 窗口 ERROR 0 |
| KJ-R65-012 | 事件刚创建时 raw 快照 none，段闭合后 partial | FIXED（aa0704e，v0.36.94） | 沿用 |
| KJ-R65-013 | 事件详情「当前封面」图片 320px 溢出 2px | FIXED（v0.36.89） | 沿用；R72 AFTER 108 张 overflow 0（含 320px 双主题） |
| KJ-R66-001 | 回放页头引用不存在的 `#wsHeadDay` | FIXED（e6e11ea） | 沿用 |
| KJ-R66-002 | 单镜头预览区高度塌陷 | FIXED（e6e11ea） | 沿用 |
| KJ-R66-003 | CI race：`recording_days_test.go` 写全局 `time.Local` | FIXED（46961fe） | 沿用；**R73 CI 15 个 run 全 success（含三次 release 提交与回填）** |
| KJ-R66-004 | `/api/recordings/days` 的 `limit` 越界是夹紧不是 400 | DOCUMENTED | 沿用 |
| KJ-R66-005 | `segment_count` 是与本地自然日有重叠的段数 | DOCUMENTED | 沿用 |
| KJ-R66-006 | 旧回放页日期条连续自然日/可选未来/无段数 | FIXED（v0.36.90） | 沿用 |
| KJ-R66-007 | 回放 UI 验收未接入 integration | FIXED（R67 7e3acc0） | 沿用 |
| KJ-R67-001 | `days` 单独传 lens 返回 scope=lenses | FIXED（4361dbf） | 沿用 |
| KJ-R67-002 | `days` 逐日 SQL 放大 | FIXED（4361dbf） | 沿用 |
| KJ-R67-003 | 回放 UI/事件跳转验收未接入 integration | FIXED（7e3acc0 + bcf6c96） | 沿用 |
| KJ-R67-004 | 前录跳转后事件上下文丢失 | FIXED（6623694） | 沿用 |
| KJ-R67-005 | 镜头名双重编码乱码 | FIXED（36e0212） | 沿用 |
| KJ-R67-006 | 浅色主题 pane 标题对比度 1.03；日期 API 失败清空日期条 | FIXED（8bad10e） | 沿用；R72 108 张 AFTER 0 异常 |
| KJ-R67-007 | 生产偶发 `GET /api/events/{id}` 404 | **FIXED（v0.37.4，`d214514`）** | R72 生产复现（event 29033）→ KJ-R72-002；**R73 基线放大复现 22 次 `event detail not found`（max_id=29382 钉住，9 个事件 ID 404 但 DB 存在）**；v0.37.4 `GetEvent` 在 `ErrNotFound` 时回退 `wdb`；v0.37.4/v0.37.5 观察 0 条、AFTER 0 console / 0 HTTP |
| KJ-R67-008 | 回放游标晚于最后一段时显示「该镜头当天没有录像」 | FIXED（v0.36.92；v0.36.93 时间带秒） | 沿用；R72 AFTER 回放页 0 异常 |
| KJ-R67-009 | LAB ai_targets 下 events 实验 3 项失败 | 配置性，非产品缺陷 | 沿用 |
| KJ-R67-010 | 无 HEVC 解码器浏览器显示「读取失败」 | FIXED（v0.36.92）+ LAB 验证 / 生产 NOT_PROD_VERIFIED | 沿用 |
| KJ-R68-001 | 事件详情 404 无诊断/无重试 | FIXED（v0.36.92 5b8ae04/16c4bc9）+ OBSERVING | 沿用；R72 诊断字段完整（见 KJ-R72-002） |
| KJ-R68-002 | 回放 live tail 显示「该镜头当天没有录像」，无回到最后一段/刷新 | FIXED（v0.36.92/93） | 沿用 |
| KJ-R68-003 | HEVC pane 显示「读取失败」；直接打开回放页默认画质变 0 | FIXED（v0.36.92） | 沿用 |
| KJ-R68-004 | 部署后 1 条 ERROR：`GET /api/persons` 500（即 KJ-R65-011） | FIXED（d604062） | 沿用 |
| KJ-R68-005 | live tail 时段 HH:MM 显示成同分钟段不可读 | FIXED（v0.36.93 e499b0a） | 沿用 |
| KJ-R68-006 | live tail 验收脚本竞态 | 测试脚本缺陷 / 已修（aafc22b） | 沿用 |
| KJ-R68-007 | event_detail_retry_accept 把列表轮询计进详情请求数 | 测试脚本缺陷 / 已修（09dd8a3 + 5dbea7c） | 沿用 |
| KJ-R68-008 | 生产偶发事件详情 404（R70 未复现） | **FIXED（v0.37.4，`d214514`）** | R72 生产复现 → KJ-R72-002；**R73 基线放大复现后随 `GetEvent` wdb 回退修复**；v0.37.4/v0.37.5 观察 0 条 |
| KJ-R68-009 | 生产告警评估读到过期的段结尾（21 条 WARN） | OBSERVING（P3，生产确认） | R72 复现 ×2 → KJ-R72-003；**R73 12:21–12:26Z 窗口复现 6 次**，未造成错误告警；仍 OPEN/OBSERVING |
| KJ-R69-001 | 回放尾部把历史日也写成「正在等待新录像」；跨午夜段使历史尾部不可达 | FIXED（v0.36.94） | 沿用 |
| KJ-R69-002 | 「刷新新段」无单飞/无结果反馈；隐藏页仍轮询 | FIXED（v0.36.94） | 沿用 |
| KJ-R69-003 | 事件详情 404 诊断跨语句/无采样上限 | FIXED（v0.36.94） | 沿用；R72 诊断字段 `visible_read/visible_write/write_checked/read_tx` 可见 |
| KJ-R69-004 | 客户端取消 `GET /api/persons` 返回 500 并打 ERROR | FIXED（v0.36.94） | 沿用 |
| KJ-R69-005 | 审计证据/截图含内网地址、媒体 token、镜头 ID | FIXED（脱敏脚本） | 沿用；**R73 两份证据 JSON `redact_evidence.py check` leaks {}；ZIP `leak_hits {}`、`redacted_all true`、`blurred_total 293`** |
| KJ-R69-006 | 非录像策略镜头仍反复拨号重连，cs2 中继失败刷 WARN | **FIXED（v0.37.1，469292e）** | 沿用；**R73 观察：无观看者 0 拨号；观看窗口内 C4 由 v0.37.3 3 次上限收口（KJ-R73-001）**；C3/C4/C5 `policy_idle=true`/`running=false`/`reconnects=0` |
| KJ-R69-007 | README / CHANGELOG / Release 正文未覆盖本轮变更 | FIXED（dca1611） | 沿用；**R73 三次发布的 release notes/CHANGELOG/README/ui-feature-map 均已更新并回填（`dc267a3`/`1888d44`、`b681316`/`36c03cf`、`12a502c`/`ef51db4`），Release 正文逐字节一致** |
| KJ-R69-008 | 事件详情「原始录像」状态在写入中/未知/终态之间跳变 | FIXED（v0.36.94）；自然样本 NOT_RUN | 沿用 |
| KJ-R69-009 | HEVC 能力判定为二态、整页共享 720p 转码开关 | FIXED（v0.36.94）；生产 `unsupported` 态 NOT_PROD_VERIFIED | 沿用 |
| KJ-R70-001 | 设置 → 账号与安全「修改密码」始终失败（400） | FIXED（v0.37.0） | 沿用；R72 窗口 ERROR 0/5xx 0，无回归 |
| KJ-R70-002 | 添加设备 ONVIF 口令框明文显示 | FIXED（v0.37.0） | 沿用 |
| KJ-R70-003 | 设置 → 录像与存储「短片占用」`#sClipInv` 永远停在「正在核实…」 | FIXED（v0.37.0） | 沿用 |
| KJ-R70-004 | 设置页 4 个分区在 390/320 双主题出现 4 px 横向溢出 | FIXED（v0.37.0） | 沿用；R72 AFTER 108 张 0 overflow（含 390/320 双主题） |
| KJ-R70-005 | 旧 `app.css` 引用 6 个未定义 CSS 变量；浅色主题图表/时间轴不重绘 | FIXED（v0.37.0） | 沿用 |
| KJ-R70-006 | 相机页对非录像/离线镜头请求 `/api/preview` 返回 503，显示破图 | FIXED（v0.37.0） | 沿用；R72 窗口无 `/api/preview` 503 |
| KJ-R70-007 | 移动端部分触控目标低于指南 44×44 px | **FIXED（v0.37.2，864bd41）** | 25 类控件在 `@media (hover:none)` 收口到 ≥44×44（不占布局扩展 / `min-height`）；生产 AFTER probe 390/320 各 28 项全部命中（below44 []、min hit 43）；LAB 29 项 × 2 视口 ≥43×43；390/320 溢出 0 |
| KJ-R70-008 | 回放导出抽屉「跨度」与「有效时长」口径不一致 | **FIXED（v0.37.2，aa06d49）** | 标签改「实际导出时长」，脚注恒显「请求范围 … · 按整段对齐后实际导出 …」+ 缺口行；生产 AFTER probe 与 LAB 无缺口/有缺口两态验证；plan 字段与下载逻辑未动 |
| KJ-R70-009 | 新增 `scripts/check_frontend_assets.py` 未接入 gate / CI | **FIXED（v0.37.2，1668fc9）** | `gate.sh` 常驻 `frontend-assets`、`WITH_NODE=1` 跑 `frontend-tests`（缺 node 记 SKIP）；`ci.yml` 增加 `frontend assets` 与 `frontend tests` 两步 |
| KJ-R70-010 | 计划内自重启落在 AFTER 采集窗口 | OBSERVATION（非缺陷） | 沿用；**R73 三次部署启动 RestartCount=0**；`/api/health.last_restart` 仍为 12-25 23:14 v0.37.0 计划内重启（非本轮） |
| KJ-R70-011 | Release 独立二进制与镜像内二进制差 192 B | OBSERVATION | **更新**：v0.37.2 差 4,288 B；**R73 三次发布同为 4,288 B（独立发布二进制 vs 镜像内；按 manifest `in_image_binary` 校验通过，非故障）**；本地重建 vs CI 镜像内二进制差 40 B（GNU build-id，偏移 928–1015，功能等同） |
| KJ-R70-012 | CSP 仍为 Report-Only；内联主题预初始化触发 report-only 报告 | OBSERVATION | 沿用；本轮未复核（未变，仍列延后） |
| KJ-R70-013 | `share.html` 未采集生产截图 | NOT_RUN | 沿用；v0.37.2 轮未采集 |
| KJ-R71-001 | 观看端断开时 `live: ffmpeg output` 打 WARN | FIXED（v0.37.1，`ad1be3f`） | 沿用；**R73 v0.37.5 观察窗口 `live: ffmpeg output` WARN 0**；v0.37.3 起 `client` / `skipped` 归为非 WARN |
| KJ-R71-002 | 计划内重启 / 会话裁剪后旧浏览器令牌 401 | OBSERVING（非缺陷，符合设计） | 沿用；**R73 基线复现 4 次**：10:02:42Z `/api/events/stream`、11:55:19Z `/api/system/info` ×2、11:58:33Z `/api/events/29195/clip`；v0.37.4/v0.37.5 观察 0 条 |
| KJ-R71-003 | 客户端取消 `/api/system/info` 时 counts context canceled 打 WARN | FIXED（v0.37.1，`ad1be3f`） | 沿用；**R73 v0.37.5 观察 `counts_context_canceled_any=0`** |
| KJ-R71-004 | 3 条 404 来自 R70 验收探针 | CLOSED（测试流量） | 沿用；R72 窗口无同类 404（事件 404 属 KJ-R72-002） |
| KJ-R71-005 | `scripts/testing/theme_test.mjs` 在当前树失败（`selector :root missing`） | **FIXED（v0.37.2，1668fc9）** | `block()` 空白容忍 + 转义；新增 WCAG AA 令牌对断言；`theme_test.mjs` 6/6 pass；6 套件 131/0 且已接入 `gate.sh` 与 CI |
| KJ-R72-001 | policy_idle 离线相机（camera-4）观看窗口内按需拨号并打 WARN | **FIXED（v0.37.3，2c4c8ff/fa242f0）** | 3 次重试上限 + 「重连」按钮：v0.37.3 生产 36.07 s 停止自动拨号、点击后重试 1 次；v0.37.5 观察 15 min camera-4 miss 10 条（3 次自动 + 1 次手动）；见 KJ-R73-001 |
| KJ-R72-002 | 事件详情偶发 404 生产复现（event_id=29033） | **FIXED（v0.37.4，d214514）** | R73 基线放大复现 22 次 `event detail not found`（max_id=29382，9 个事件 ID 404 但 DB 存在）；`GetEvent` 在 `ErrNotFound` 时回退 `wdb`；v0.37.4/v0.37.5 观察 0 条、AFTER 0 console / 0 HTTP；同时关闭 KJ-R67-007 / KJ-R68-008 |
| KJ-R72-003 | 告警评估读到过期段结尾 `alerts: segment end went backwards` ×2 | OPEN / OBSERVING（P3） | **R73 12:21–12:26Z 窗口复现 6 次**；未造成错误告警；仍观察（同 KJ-R68-009） |
| KJ-R72-004 | 概览「最近事件」行布局回归 | FIXED（v0.37.2，864bd41） | 沿用；R73 AFTER 108 张 0 溢出、overview recent row 1440 70 px 保持 |
| KJ-R72-005 | 概览 Hero 与状态带「有画面」口径矛盾 | FIXED（v0.37.2，aa06d49） | 沿用；R73 AFTER probe hero「3 路等待目标，3 路按策略待机」 |
| KJ-R72-006 | 实时墙待机镜头无按需连接提示、默认唤醒全部待机 | FIXED（v0.37.2，aa06d49） | 沿用；R73 AFTER probe 活跃优先 true、待机提示 3；v0.37.3 起叠加 3 次上限与「重连」按钮 |
| KJ-R72-007 | 13 组颜色令牌对对比度 < 4.5:1 | FIXED（v0.37.2，864bd41） | 沿用；R73 AFTER probe 对比度 63/63 PASS |
| KJ-R72-008 | PWA 缓存修订号未随版本更新 | FIXED（v0.37.2，aa06d49） | 沿用；R73 未改 sw.js（`CACHE_REV="r72-v1"`），缓存名随 `?v=v0.37.x` 变化 |
| KJ-R72-009 | 相机页活跃镜头黄色告警条「原因未知 / 尚无恢复录像」 | OPEN / DEFERRED（P3） | 沿用；R73 未处理 |
| KJ-R72-010 | 设备页待机镜头「未在流 + 异地」用词不一致 | OPEN / DEFERRED（P3） | 沿用；R73 未处理 |

## 二、本轮新发现（KJ-R73-001..012）

> 本轮无 P0；P1 三条（KJ-R73-002 实时页 camera-2 反复黑屏重连、KJ-R73-010 音频 Ogg granule 时间线 0.90×、KJ-R73-012 `sink.put` 阻塞音频饥饿死锁）均已 FIXED（v0.37.5 / v0.37.5 / v0.37.4）；P2 五条（KJ-R73-001、KJ-R73-005、KJ-R73-006、KJ-R73-007、KJ-R73-008）；P3 四条（KJ-R73-003、KJ-R73-004、KJ-R73-009、KJ-R73-011）。
> **编号合并映射**：基线草拟的 KJ-R73-001（待机无限重试）→ 001；基线草拟的 KJ-R73-002（camera-2 黑屏重连）→ 002；基线草拟的「KJ-R73-003 事件详情 404 放大」并入既有 **KJ-R72-002 / KJ-R67-007 / KJ-R68-008**（v0.37.4 修，不另立 ID）；基线草拟的「KJ-R73-004 未知端点 404」→ **KJ-R73-011**；事件短片草拟的 001..004 → **KJ-R73-006..009**；实时二轮的 `sink.put` 死锁 → **KJ-R73-012**、音频 Ogg granule 时间线 → **KJ-R73-010**。

### KJ-R73-001 — 待机（policy_idle）镜头按需拨号无重试上限（camera-4 观看窗口内无限拨号）

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R73-001 |
| 标题 | 待机（policy_idle）镜头按需拨号无重试上限：camera-4 观看窗口内无限拨号（240 s 36 次重试） |
| 发现来源 | Round 73 实时页播放稳定性根因审计 + 240 s 现场观察（只读） |
| 环境 | 生产 v0.37.2 / af222f4；camera-4 `policy_idle=true`、无 LAN 地址、`record=false` |
| 观察窗口 | 2026-12-26T11:55:34.995Z→11:57:45.780Z（131 s）；12:21:52Z→12:25:53Z（240.7 s 现场观察）；基线 10:02:36Z→12:01:44Z |
| 发生频次 | 56 条 WARN / 127 s（~3.2 s/条，attempt 1/2 交替）；240 s 现场观察 36 次重试（服务端 69 条 `miss: lens disconnected`）；基线 56 条（10:27–10:35 R72 AFTER 截图 16 + 11:55–11:57 40） |
| 预期行为 | 待机镜头连接超时后最多 3 次重试；仍失败则停止自动重连，显示可点击「重连」按钮，点击后再继续请求 |
| 实际行为 | 观看窗口内无限拨号 `dial: cs2: no cloud relay servers returned`（`lived_ms` 2180–2297，`frames=0`）；前端无上限；`LiveMP4` 6 s 无关键帧返回错误 → `ended` → `MuxPlayer` 500 ms 固定重订 → 无限循环 |
| 业务影响 | 日志噪声；不可达待机镜头持续占用服务端拨号/解码尝试与前端连接；用户看不到「已放弃 / 可手动重试」的明确状态 |
| 严重度 | P2 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | `11:55:36.698Z WARN miss: lens disconnected lens=camera-4/lens-1 err="dial: cs2: no cloud relay servers returned" attempt=1 incident_attempt=1 lived_ms=2202 frames=0`；`11:55:40.090Z … attempt=2 … lived_ms=2193`；至 `11:57:43.392Z` 共 56 条；`/api/system/info` camera-4 `drops=0, frames=0, resets=36`；240 s 观察 36 次重试 |
| 根因 | 前端 `views/live.js` `tile.fails` 仅用于文案展示、无上限判断（`live.js:533-546, 987-1017`）；`lensstate.js` `liveTileConnectHint` 无 stopped 分支（`lensstate.js:618-678`）；`runtime/live.go:76-94` 6 s 首关键帧超时 → `handlers_live_ws.go:300-329` 发 `ended` → `livews.js:741-757` `onEnded` → `_recover("ended")` 500 ms 重订；服务端无观看时 0 拨号（KJ-R69-006 已修） |
| 状态 | **FIXED（v0.37.3，`2c4c8ff` + `fa242f0`）** |
| 修复或建议 | `lensstate.js` `LIVE_STANDBY_MAX_RETRIES=3` + `liveStandbyRetry` / `liveStandbyAttempt`；`liveTileConnectHint` 新增 `stopped` / `action:"retry"`（徽章「已停止」、标题「已重试 3 次，仍未连接」、副文案「按策略待机 · 自动重连已停止，点「重连」再试」）；`views/live.js` 每 tile `stopped` + `gaveUp` Set、`paintStoppedTile`、`data-role="retry"`「重连」按钮（点击清 `gaveUp/fails/lastState` 后 `syncStreams`）、`reconnectAll` 清 `gaveUp`；`v-monitor.css` `@media (hover:none)` ≥44 px；`fa242f0` 把 `UNAVAILABLE` 停止也计一次（防 恢复中 ↔ 画面恢复失败 振荡） |
| 验收标准 | 已满足：v0.37.3 生产 180 s 观察 4 次尝试（36.07 s）后停止自动拨号，点击「重连」→ 第 1 次重试；v0.37.5 AFTER probe `stopped_count 1` / `retry_visible 1` / 点击后「按需连接」；LAB 32 项 0 失败；`lensstate_test.mjs` +7 条 |

### KJ-R73-002 — 实时页 camera-2 两路 720p 每 26–40 s 黑屏重连（三轮根因）

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R73-002 |
| 标题 | 实时页 camera-2 两路 720p 每 26–40 s 黑屏重连（三轮根因：CPU 假设被推翻 → `sink.put` 阻塞音频饥饿死锁 → 音频 Ogg granule 100 ms 钳位时间线 0.90×） |
| 发现来源 | 240.7 s 现场观察 + 实时页播放稳定性根因审计 + rc2 二轮根因 + 批次 4 LAB |
| 环境 | 生产 v0.37.2 / af222f4 → v0.37.3 / dc267a3 → v0.37.4 / b681316 → v0.37.5 / 12a502c；`live_codec=h264`、`live_height=720`、`shared_transcode=false`；`encoder.vaapi=false`（CPU libx264） |
| 观察窗口 | 2026-12-26T11:55:34.995Z→11:57:45.780Z（131 s）；12:21:52Z→12:25:53Z（240.7 s）；rc2 14:41–15:0xZ；v0.37.3 AFTER 14:12:30Z→14:15:36Z（186.5 s）；v0.37.4 AFTER 17:00:44Z→17:04:51Z（246.7 s）；v0.37.5 AFTER 18:30:19Z→18:35:26Z（306.6 s） |
| 发生频次 | BEFORE（v0.37.2，240.7 s）：C2L1 9 / C2L2 7 会话（4.8–51.5 s），client 13 / **starved 6**，6 次 `viewer stalled waited=15s`，15 条 skipped frames；131 s 窗口 C2L1 4 / C2L2 4 会话（26–40 s）；v0.37.3：13 starts / 12 ends（17.7–39.6 s，client 8 / skipped 4，0 starved）；v0.37.4：30 starts / 28 ends（14.1–26.8 s，**全部 starved**，waited=2s 28）；v0.37.5：C2L1 / C2L2 各 1 会话 **296.74 s**（页面关闭才 `client`），0 skipped / 0 starved / 0 sink full / 0 audiofeed idle / hub drops Δ0 |
| 预期行为 | 实时页连续观看不黑屏、不反复重连 |
| 实际行为 | BEFORE：camera-2 两路每 26–40 s 结束并重连（`live: session end reason=client` + `live: skipped frames to catch up` + `audiofeed: closed`），hub drops 919→1043；v0.37.3：未解决（改由 skipped / client 结束，0 starved）；v0.37.4：死锁消除但仍每 ~15 s `starved`；v0.37.5：稳定 |
| 业务影响 | 用户看到实时画面每半分钟左右黑屏重连（多路同看时 camera-2 最明显） |
| 严重度 | P1 |
| 证据等级 | 生产确认（现象/数字）+ 源码推断（机制链）+ LAB 复现确认（批次 4 feeder 3/3） |
| 证据（脱敏） | BEFORE 会话表（C2L1 31983/27509/35516/34303 ms，C2L2 39992/35507/27511/26300 ms）；v0.37.3 C2L1 7/6 + C2L2 6/6；v0.37.4 C2L1 15/14 + C2L2 15/14 全 starved、sink full 29、viewer stalled waited=2s 28、audiofeed idle 0、hub drops 0→58；v0.37.5 300 s：各 1 会话 296.74 s、`sink_full_total 0`、`audiofeed_idle_total 0`、`viewer_stalled []`、`hub_drops_delta_by_camera` 全 0、`viewer_sub_drops` 全 0、`ws_state_slow_total 0`；`live: session end lens=camera-2/lens-1 reason=client dur_ms=296740 bytes=46691933`、lens-2 296740/46631422、camera-1 296741/46434683 |
| 根因 | 三轮：① **CPU 假设（被推翻）**：v0.37.2 推断 3×720p + 2×480p libx264 竞争；v0.37.3 60 s CPU 探测 mean 192.1% / max 260.99%（12 核）、故障 ffmpeg 自身 CPU 0% → CPU 非瓶颈；v0.37.3 降载后仍重连。② **`sink.put` 阻塞 → 音频饥饿死锁（KJ-R73-012，v0.37.4 修）**：sink 满 → 关键帧进 `liveStepPut` → `sink.put` 阻塞（15 s）→ 循环不再读 `sub.Events()`、不再 `feed.push` 音频 → audio 管道（ffmpeg fd 3）断流 → ffmpeg `read(fd=3)` 阻塞、不再消费视频 stdin → sink 永不排空（`/proc`：ffmpeg CPU 0%、f0=65536、f1=0、f3=0、唯一阻塞线程 `read(fd=3)`）。③ **音频 Ogg granule 100 ms 钳位（KJ-R73-010，v0.37.5 修）**：camera-2 每 ~4 s 有 ~0.5 s 空窗 → `opusSamples` 把 540 ms 钳成 100 ms → 每 4 s 少 ~0.44 s 时间线 → granule/墙钟 0.896–0.899 → muxer 等音频 → stdout 节流 → stdin 反压 → sink 填满 → starved。排除：CPU 饱和、客户端 MSE/主线程、共享 WS/slow、stdout 阻塞、每会话 1 IDR、hub 队列 256 为因 |
| 状态 | **FIXED（v0.37.5，`6349bf7` + `6d95763`；分阶段 v0.37.3 `f4dea45` → v0.37.4 `2ca1c70` → v0.37.5 `6349bf7`）** |
| 修复或建议 | v0.37.3：`h264LiveArgs` live 专用 `ultrafast`、`liveSkipBound=3s`、`newVideoSink` 24→48、`wsCtlQueue=32` / `wsSub.slow`、自行结束 `ended`、客户端退避 `recoverAttempt` + `slow` 立即重订 + ping 45 s；v0.37.4：`livePutWait` / `livePutBuffer`（等待期间音频 `feed.push`、视频 120 帧缓冲、`livePutBound=2s`、`livePutWarnAfter=1s`）、`audiofeed: idle`、`viewer_sub_drops`；v0.37.5：`opusMaxGapSamples=48000`（1 s） |
| 验收标准 | 已满足：v0.37.5 生产 300 s camera-2 两路各 1 会话 296.74 s、0 skipped / 0 starved / 0 sink full / 0 audiofeed idle、hub drops Δ0、viewer_sub_drops 0；15 min 静置 ERROR 0 / open 告警 0；ffprobe 6/6 |

### KJ-R73-003 — camera-1 上游 cs2 会话 91 min 后 `closed by peer`

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R73-003 |
| 标题 | camera-1 上游 cs2 会话 91 min 后 `closed by peer`（11:55:26.018Z，lived 5,461,198 ms，1.07 s 重连成功）；10:24:23Z 另一次 `read tcp` 断流；240 s 观察 1 次 ~5 s「缓冲中」回落 |
| 发现来源 | 实时页播放稳定性根因审计（只读） |
| 环境 | 生产 v0.37.2 / af222f4；camera-1/lens-1（有 LAN 地址，仍走 cs2 通道） |
| 观察窗口 | 日志窗 10:02:36Z→11:59:20Z；240.7 s 现场观察 12:21:52–12:25:53Z |
| 发生频次 | 2 次（10:24:23.737Z `read tcp`，`lived_ms=1303631`，`frames=58089`；11:55:26.018Z `closed by peer (cs2+tcp)`，`lived_ms=5461198`，`frames=229577`）；240 s 观察 1 次 ~5 s「缓冲中」回落（rs 4→2→4）后恢复 |
| 预期行为 | 上游断流后自动重连并恢复画面 |
| 实际行为 | `cs2(cs2+tcp): peer sent msgClose (f1f00000)` → `miss: lens disconnected err="miss: read media: cs2: closed by peer (cs2+tcp)" attempt=0 incident_attempt=2 retry_in=1.068s`；11:55:27.431Z `miss: connected quality=3 via=cs2+tcp dial_ms=343`，camera status 4；无用户可见黑屏（实时页此时未打开） |
| 业务影响 | 无（自动恢复，约 1.4 s）；上游/中继侧事件，非实时客户端重连循环 |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | 上述日志行；`/api/system/info` camera-1 `gen=1, resets=1, reconnects=0, drops=0` |
| 根因 | 上游 cs2 通道对端关闭（msgClose）；具体原因在米家云端/相机侧，本机只读不可见 |
| 状态 | OBSERVING |
| 修复或建议 | 记录归因，与 KJ-R73-002 分开；继续观察频率；若与录制空洞同时出现再升级 |
| 验收标准 | 观察 7 天内同类 `closed by peer` 频率与恢复时长；每次均有 `miss: connected` 跟进 |

### KJ-R73-004 — 实时客户端健壮性（slow/closed 不立即重订、pong 丢失、reconnects 不计数、tile.fails 语义）

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R73-004 |
| 标题 | 实时客户端健壮性：`onServerState('slow')` 不立即重订、WS `sendText` 满队列丢 pong、`MUX_HUB.reconnects` 不递增、`tile.fails` 在 `videoWidth>0` 即清零 |
| 发现来源 | 实时页播放稳定性根因审计（源码审计，只读） |
| 环境 | 生产 v0.37.2 / af222f4（源码）；未在观察窗口触发（`viewers_expired=0`，无 slow 日志） |
| 观察窗口 | 源码审查；生产窗口 11:55:34.995Z→11:57:45.780Z 未见相关 WARN |
| 发生频次 | 未观测到生产触发（0）；源码推断 |
| 预期行为 | 服务端告知 slow/closed 后客户端立即恢复；WS 心跳不因队列满误断；重连计数可观测；失败计数在首帧成功前不归零 |
| 实际行为 | `onServerState(s)` 仅 `s==="slow"` 重置 `lastProgress`（`livews.js:735-737`），服务端 `dropSub(sub,"slow")` 后该订阅已取消（`handlers_live_ws.go:337-351`），客户端只能等 12 s watchdog；`wsLive.sendText` 在 `l.out`（cap 128）满时静默丢 pong（`handlers_live_ws.go:168-186`），客户端 `lastPong>25000` 关 WS（`livews.js:439-446`）；`MUX_HUB.reconnects` 定义后从未递增（`livews.js:361`）；`tile.fails` 在 `if (w > 0) t.fails = 0`（`live.js:1000`）即清零 |
| 业务影响 | 高负载时可能出现 12 s 无谓黑屏或整页 WS 误断；故障计数不可观测；重试文案 N 非严格失败次数 |
| 严重度 | P3 |
| 证据等级 | 源码推断 |
| 证据（脱敏） | 上述 file:line；日志无 `viewer closed, no keyframe within the bound`、无 `live: viewer stalled`；`/metrics` `kanjia_hub_viewers_stalled=0`、`kanjia_hub_viewers_expired=0` |
| 根因 | 客户端状态机未覆盖 slow/closed；WS 控制消息与二进制帧共用非阻塞 out 通道；计数器未接线；fails 重置条件过宽 |
| 状态 | **FIXED（v0.37.3，`f4dea45`）** |
| 修复或建议 | `livews.js` `onServerState("slow")` 立即 `_recover("slow")`（`"closed"` 有意忽略）；`_recover` 指数退避 500–8000 ms + 抖动、`MUX_HUB.reconnects++`、`recoverAttempt` 在字节到达后清零；`handlers_live_ws.go` `wsCtlQueue=32` 控制队列（pong/state 不丢）；客户端 ping 超时 25 s→45 s；`tile.fails` 计数由 `liveStandbyRetry` 接管 |
| 验收标准 | 已满足：Go 单测（`TestLiveWSSendTextUsesControlQueueWhenBinaryQueueIsFull`、`TestWSChunkWriterMarksSlowConsumer`、`TestLiveWSNotifiesClientWhenStreamEndsOnItsOwn`）；Node 测试（退避、slow 立即重订、reconnects 递增）；v0.37.5 生产 300 s `ws_state_slow_total 0`、WS 未断（5499 帧） |

### KJ-R73-005 — 生产 VAAPI 不可用，720p 实时转码全部走 CPU libx264

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R73-005 |
| 标题 | 生产 VAAPI 不可用（`encoder.vaapi=false`，缺 intel-media-va-driver），720p 实时转码全部走 CPU libx264 |
| 发现来源 | 实时页播放稳定性根因审计（只读） |
| 环境 | 生产 v0.37.2 / af222f4；`/dev/dri/renderD128` 存在但 VAAPI 初始化失败 |
| 观察窗口 | 2026-12-26T12:08:22Z `/api/system/info`、`/api/diagnostics`（info.json） |
| 发生频次 | 持续（每次编码器探测/转码） |
| 预期行为 | `encoder.configured=auto` 时优先 GPU（h264_vaapi），CPU 留给录像/AI |
| 实际行为 | `encoder:{configured:"auto", avc_codec:"libx264", vaapi:false, error:"VAAPI 试编码失败：… Failed to initialise VAAPI connection: -1 (unknown libva error) … （VA-API 驱动缺失：容器装 intel-media-va-driver…）"}`；3 路 720p 实时转码走 `libx264`（v0.37.3 起 live 专用 `-preset ultrafast`）；无观看基线 CPU 85.71% |
| 业务影响 | 实时转码 CPU 成本高；v0.37.3 降载后 CPU 不再饱和（v0.37.3 观察 mean 192%，v0.37.5 无观看 80.89%）；仍为多路同看的 CPU 成本 |
| 严重度 | P2/P3（成本/性能，非功能故障） |
| 证据等级 | 生产确认 |
| 证据（脱敏） | `/api/system/info` `encoder` 字段；`/api/diagnostics` tar 内 `info.json` 同字段；`prod-baseline.json` `resources.docker_stats` |
| 根因 | 容器镜像缺 `intel-media-va-driver`（`encoder.go:89-96` 的 `vaapiHint` 已给出提示）；`probeVAAPI` 失败后回退 libx264（`encoder.go:probeEncoder`） |
| 状态 | OPEN / DEFERRED |
| 修复或建议 | 评估镜像安装 `intel-media-va-driver`（或宿主 driver 挂载），部署后确认 `encoder.vaapi=true`；需另做镜像/部署验证，不阻塞本轮 |
| 验收标准 | 生产 `/api/system/info` `encoder.vaapi=true`、`avc_codec=h264_vaapi`；LAB 720p 编码成功；回滚镜像即恢复 CPU 路径 |

### KJ-R73-006 — 事件页「短片生成失败 · 原始可用」把重启/关机中断误报为生成失败

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R73-006 |
| 标题 | 事件页「短片生成失败 · 原始可用」把重启/关机中断误报为生成失败（874 条失败桶中 871 条为 restart/shutdown；真失败 0 条） |
| 发现来源 | Round 73 事件短片根因审计（只读，`events-clip-audit.md`） |
| 环境 | 生产 v0.37.2 / af222f4；事件 29,385 条（DB） |
| 观察窗口 | 2026-12-26T12:02:18Z（API）→ 12:05:35Z（SSH 只读探针） |
| 发生频次 | 874 条失败桶（占全部 2.97%，占显式生命周期 11,215 条的 7.79%）：restart 857 + shutdown 14 = 871（99.7%）；no_anchor 3；cut_failed / mux / no_frames / queue_full 0；最近 24h 107/1,231 = 8.7% |
| 预期行为 | 进程重启/关机导致的中断显示「短片生成中断」，只有真实失败（cut_failed/mux/no_frames/queue_full）显示「短片生成失败」 |
| 实际行为 | 后端 `clipStateOf` 把 `failed` 与 `recoverable` 统一映射 `failed`（`event_coverage.go:387-388`），前端 `materialState` 对 `failed` 一律写「短片生成失败」（`events.js:674`），与「原始可用」拼成「短片生成失败 · 原始可用」 |
| 业务影响 | 事件页大量（2.97%）卡片误导用户以为短片生成失败；实际短片可恢复 |
| 严重度 | P2 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | `clip_summary`：total 29,380 / playable 27,328 / generating 1 / recoverable 874 / unavailable 110 / none 1,067；`db_status_error`：restart 857、shutdown 14、no_anchor 3；失败按镜头 C2L2 318 / C2L1 311 / C1 245；类型 motion 772 / person 86 / vehicle 9 / pet 7；`failed_task_gen` gen 0 = 3、gen 1 = 871 |
| 根因 | 状态映射把 `recoverable` 并入 `failed` 桶，文案未区分 `clip_error`；`CLIP_ERROR_LABEL` 缺 `shutdown` / `stale_pending` / `publish_lookup_failed` |
| 状态 | **FIXED（v0.37.4，`10d2f28`）** |
| 修复或建议 | 新 `internal/web/dist/assets/js/eventclip.js`（`CLIP_INTERRUPTED_ERRORS=["restart","shutdown","stale_pending"]`、`clipInterrupted`、`clipFailedWord`、`clipErrorText`、`clipLabel`、`clipStateText`）；`views/events.js` 改为导入；`CLIP_ERROR_LABEL` 补 `shutdown` / `stale_pending` / `publish_lookup_failed`；`eventclip_test.mjs` 6 用例接入 CI 与 `gate.sh` |
| 验收标准 | 已满足（代码/测试/LAB）：`eventclip_test.mjs` 6/6；LAB 重启后卡片「短片生成中断 · 原始部分可用」0 page error；生产 `eventclip.js` 资源断言（`CLIP_INTERRUPTED_ERRORS`、`短片生成中断`）+ `module.eventclip` probe；生产 drain 后 interrupted 行 0（35 条 recoverable 均为 `no_anchor`，仍显示「生成失败」） |

### KJ-R73-007 — 短片任务停在 pending 数小时直到重启才被记成 `recoverable/restart`（静默 return + GetEvent 读连接滞后）

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R73-007 |
| 标题 | 短片任务停在 pending 数小时直到重启才被记成 `recoverable/restart`（`clipcapture.process()` 两条静默 return + `GetEvent` 读连接快照滞后） |
| 发现来源 | 事件短片根因审计（只读）+ 探针 |
| 环境 | 生产 v0.37.2 / af222f4 |
| 观察窗口 | 2026-12-26T12:02:18Z→12:05:35Z；DB `clip_updated_ms` 簇 12-17→12-26 |
| 发生频次 | 14 个 restart 簇共 857 条（簇内最早 start 距重启 0–601 min，最大一簇 164 条）；探针时 29385（pending 8.0 min）、29390（pending 3.5 min）仍 pending，而同期 camera-2 事件 16–20 s 内 ready；`failed_task_gen` gen 1 = 871（从未重剪） |
| 预期行为 | 短片任务在 15–20 s 内变 ready/partial；异常路径回写可恢复状态并打日志；读不到刚写入的事件时回退写连接 |
| 实际行为 | `process()` 在 `Stopping()` 时静默 return（`clipcapture.go:460-462`）；`GetEvent` 出错或 `ClipTaskGen` 不匹配时删临时文件直接返回（`clipcapture.go:534-538`），不回写状态、不打日志；`GetEvent` 走 `s.db` 读连接池（`store/events.go:913-916`）会读到滞后快照（KJ-R72-002）→ 行停在 pending 直到下次重启被 `RecoverPendingClips` 记成 `recoverable/restart` |
| 业务影响 | 新事件短片长时间停在「短片生成中」（无错误提示）；重启后变「生成失败/中断」，需重剪 |
| 严重度 | P2 |
| 证据等级 | 现象生产确认；根因源码推断（无日志可证哪条静默路径） |
| 证据（脱敏） | 上述 29385/29390 pending 时长与 camera-2 16–20 s ready 对照；原始段存在且可读；`clipcapture.go` 行号；`failed_task_gen` gen 0 = 3 / gen 1 = 871；日志 0 条 `event clip mux failed` / `clip backfill failed` / `clip status update failed` |
| 根因 | `clipcapture.process()` 两条静默路径 + `GetEvent` 读连接快照滞后（同 KJ-R72-002） |
| 状态 | **FIXED（v0.37.4，`d214514` + `72fa9f4`）** |
| 修复或建议 | `Stopping()` → `SetEventClipStatusGen(..., "recoverable", "shutdown")`；publish lookup `GetEvent` 出错 → WARN `event clip publish lookup failed` + `recoverable/publish_lookup_failed` + 删 part；`GetEvent` `ErrNotFound` 回退 `wdb`；`RecoverStalePendingClips(olderThanMS)`（5 min，启动 + 每小时 `tick%12==0`） |
| 验收标准 | 已满足：Go 单测（`TestRecoverStalePendingClips`、`TestGetEventFallsBackToWriteHandleOnReadMiss`、`TestClipProcessStoppingMarksShutdown`、`TestClipProcessPublishLookupFailureMarksRecoverable`、`TestClipProcessStaleGenerationStaysQuiet`）；v0.37.4 观察窗口 `recovered stale pending tasks` 0（启动时无 >5 min 行）、`event clip publish lookup failed` 0、ERROR 0；v0.37.5 观察 `pending` 行 0 |

### KJ-R73-008 — 874 条可恢复失败短片积压不回收、backfill 不可观测

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R73-008 |
| 标题 | 874 条可恢复失败短片积压不回收（每小时 8 条且只在有产出时打日志；部署后 0 次可见执行） |
| 发现来源 | 事件短片根因审计（只读） |
| 环境 | 生产 v0.37.2 / af222f4 |
| 观察窗口 | 2026-12-26T12:02:18Z→12:05:35Z；R72 基线（07:33Z）failed 789 → v0.37.2 部署后 874（+85 = 18:02:38 重启簇） |
| 发生频次 | 874 条；`failed_task_gen` gen 1 = 871（从未重剪）；566/874 有同镜头可读原始段；308 无重叠；backfill `limit=8`（`clips_backfill.go:640-653`）、只在 `Made+Partial>0` 打日志（`clips_backfill.go:147-150`）；按 8 条/小时需 ~4.5 天；v0.37.2 部署后日志 0 条 `clip backfill` |
| 预期行为 | 重启后自动（限速）重剪中断短片；每次扫描可见；有可读源段的变 ready/partial，无源段的变 unavailable |
| 实际行为 | 失败行无人回收；backfill 每小时 8 条且静默；`EventsClipCandidates` 未排除 `unavailable`（`clip_path=''` 的确认无源行永久留在候选集） |
| 业务影响 | 事件页长期显示大量「短片生成失败」，实际可恢复；存储/扫描浪费 |
| 严重度 | P2 |
| 证据等级 | 生产确认（现象）；「为什么部署后 0 次执行」未证实（候选：`ErrStorageBusy` Debug 日志不可见） |
| 证据（脱敏） | `clip_summary` 874；`failed_segment_overlap` overlap_readable 566 / no_overlap 308；`failed_task_gen` gen 1 = 871；`clip_files_missing_or_zero` 0/0；v0.37.2 部署后日志 0 条 `clip backfill` |
| 根因 | backfill 只在 `tick%12==0` 跑、limit 8、无产出不打日志；启动不排空；候选集未排除 unavailable |
| 状态 | **FIXED（v0.37.4，`72fa9f4` + `a5daf30` + `6a59e61` + `2202c6b`）** |
| 修复或建议 | `startupClipDrain`（200/批、≤10 轮、10 分钟预算、settle + 20 s 再排一次）；中断行优先 + 去重；`EventsClipCandidates` 排除 `unavailable`；`clip backfill` 每次 `Scanned>0` 打日志；`backfillRecent` limit 8→30；`ErrStorageBusy` Debug→Info |
| 验收标准 | 已满足：v0.37.4 生产 recoverable 898→35（仅 no_anchor）2 分钟内达成；playable 27,441→28,014；unavailable 110→520；drain 5 轮 scanned 1000 / interrupted 895 / made 543 / partial 23 / failed 35 / unavailable 410 / pending 0 / bytes 1,138,789,754 / 110,026 ms；`clip backfill` 5 行 + `clip startup drain` 1 行；0 failed / 0 ERROR |

### KJ-R73-009 — `no_anchor`：原始录像段不覆盖事件触发时刻

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R73-009 |
| 标题 | `no_anchor`：原始录像段不覆盖事件触发时刻（backfill 写入 `recoverable/no_anchor`） |
| 发现来源 | 事件短片根因审计（只读）；v0.37.4 验收 |
| 环境 | 生产 v0.37.2 → v0.37.4 / b681316 |
| 观察窗口 | 12:02–12:05Z；v0.37.4 验收 16:42–17:13Z |
| 发生频次 | v0.37.2 时 3 条（gen 0）；v0.37.4 drain 后 35 条（`recoverable/no_anchor` 35；drain 中 failed 35 同量级） |
| 预期行为 | 源段覆盖触发时刻才生成短片；不覆盖时标 no_anchor 并如实显示 |
| 实际行为 | `backfillOne` 在源段不覆盖触发时刻时写 `recoverable/no_anchor`（`clips_backfill.go:175-186`）；不自动生成短片 |
| 业务影响 | 少量事件无短片（原始可用）；属如实状态 |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | v0.37.2 `recoverable/no_anchor` 3；v0.37.4 `recoverable_by_error` = no_anchor 35（camera-1/lens-1 31、camera-2/lens-2 2、camera-2/lens-1 2）；`unavailable/no_source` 520 |
| 根因 | 源段与事件时间窗无重叠（事件前录/分段边界）；非故障 |
| 状态 | OBSERVING |
| 修复或建议 | 保持；如需减少可评估前录/分段对齐，不在本轮 |
| 验收标准 | no_anchor 数量稳定、不随重启增长；UI 如实显示（错误文案「原始录像段没有覆盖事件触发时刻」） |

### KJ-R73-010 — 音频 Ogg granule 100 ms 钳位导致时间线 0.90×

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R73-010 |
| 标题 | 音频 Ogg granule 100 ms 钳位导致时间线 0.90×（camera-2 ~0.5 s 空窗每 4 s 少 ~0.44 s → muxer 节流 → sink 满 → starved） |
| 发现来源 | rc2 二轮根因（假设）+ 批次 4 LAB feeder 实验 |
| 环境 | 生产 v0.37.4 / b681316；`internal/runtime/audiofeed.go` `opusSamples` 上钳位 4800（100 ms） |
| 观察窗口 | LAB 2026-12-26（批次 4）；生产 17:00:44Z→17:04:51Z（v0.37.4 观察） |
| 发生频次 | 每次 camera-2 音频空窗（每 ~4 s 一次 ~0.5 s；`audio_age` 峰 481–482 ms，64 采样中 10 个 ≥100 ms；camera-1 ≤50 ms） |
| 预期行为 | 音频时间线跟随真实到达时间（≤1 s 空窗保留） |
| 实际行为 | `opusSamples` 把 540 ms 到达间隔钳成 100 ms → 每 4 s 少 0.44 s → 3 次实测 granule/墙钟 0.896 / 0.899 / 0.896；视频 PTS 跟墙钟 → muxer 等音频 → stdout 节流 → stdin 反压（f0=65536）→ sink 48 帧约 15 s 填满 → `livePutWait` 2 s 超时 → starved |
| 业务影响 | 实时页 camera-2 两路每 ~15 s `starved` 重连（v0.37.4）；同源影响所有经 `audiofeed` 的流 |
| 严重度 | P1 |
| 证据等级 | LAB 复现确认（3/3）+ 生产确认（音频空隙与 starved 频率） |
| 证据（脱敏） | 批次 4 表：gap-clamp granule 0.896–0.899、3/3 starved @17.88 s、sink 满 48 @13.9 s、f0=65536 @14.6 s；gap-noclamp granule 0.999–1.000、3/3 45 s 稳定、0 skipped；gap-clamp-24000 0.984 仍 2/3 skip；smooth 0.999–1.000；v0.37.4 生产 30 starts / 28 ends 全 starved |
| 根因 | `internal/runtime/audiofeed.go:130-152` `opusSamples` 上钳位 4800（100 ms），远小于 camera-2 源空窗 0.5–0.6 s；recorder `addAudio` 同样 1 s 上限 |
| 状态 | **FIXED（v0.37.5，`6349bf7` + `6d95763`）** |
| 修复或建议 | `opusMaxGapSamples = 48000`（1 s）；`opusSamples` 上钳位 4800→48000；`audiofeed_test.go` 覆盖 500/560 ms 空窗、1 s 边界与上限 |
| 验收标准 | 已满足：Go 单测；LAB 3/3（gap-noclamp 45 s 稳定）；生产 v0.37.5 300 s camera-2 两路各 1 会话 296.74 s、0 starved / 0 skipped、audiofeed idle 0、hub drops Δ0；15 min ERROR 0 |

### KJ-R73-011 — 未知端点 `GET /api/ai`、`GET /api/models` 404

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R73-011 |
| 标题 | 未知端点 `GET /api/ai`、`GET /api/models` 404（各 1 次） |
| 发现来源 | 开工前只读生产日志聚合（v0.37.2） |
| 环境 | 生产 v0.37.2 / af222f4 |
| 观察窗口 | 2026-12-26T10:02:36Z→12:01:44Z；事件 10:22:00.415Z / 10:22:00.435Z |
| 发生频次 | 各 1 次（HTTP 404 `unknown endpoint`） |
| 预期行为 | 不存在/未实现的端点应明确 404（现状）或由调用方停止探测 |
| 实际行为 | `http GET /api/ai status=404 err="unknown endpoint"`、`http GET /api/models status=404 err="unknown endpoint"` |
| 业务影响 | 无（日志噪声；疑似旧前端/外部探测） |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | 两条 404 日志行；`/api/ai/status` 与 `/api/faces/status` 正常 200 |
| 根因 | 调用方请求了不存在的路径（未定位来源；`/api/ai/status` 才是现有端点） |
| 状态 | OPEN |
| 修复或建议 | 查调用来源（旧页面缓存/探针）；如为前端残留则删；否则记录 |
| 验收标准 | 观察窗口内该 404 0 条或确认调用方并说明 |

### KJ-R73-012 — `sink.put` 阻塞导致音频饥饿死锁

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R73-012 |
| 标题 | `sink.put` 阻塞导致音频饥饿死锁：循环不再 `feed.push` 音频 → ffmpeg `read(fd=3)` 阻塞 → sink 永不排空（12 s 客户端 watchdog 或 3 s 收口循环） |
| 发现来源 | rc2 二轮根因（生产只读探针 `/proc` + 线程 dump + 源码） |
| 环境 | 生产 v0.37.3 / dc267a3（14:41–15:0xZ 只读探针） |
| 观察窗口 | rc2 全墙 180.5 s；solo 100.4 s / 70.5 s；v0.37.4 AFTER 246.7 s |
| 发生频次 | v0.37.3 rc2：C2L1 7 ends / C2L2 7 ends（client 12 / skipped 2）；solo 每 ~28 s 复现（t=2.98/31.61/59.54/87.54）；故障 ffmpeg CPU 0%、f0=65536、f1=0、f3=0、唯一阻塞线程 `read(fd=3)`；v0.37.4 修复后 `audiofeed: idle` 0、drops 565→58、`reason=client` 0（但 starved 28，见 KJ-R73-002 / KJ-R73-010） |
| 预期行为 | `sink` 满时视频等待期间继续消费 hub 事件并推送音频；put 有短上限并快速重订 |
| 实际行为 | `sink.put` 阻塞（上限 15 s）→ 循环停止读 `sub.Events()` → `audiofeed` 断流 → ffmpeg 音频输入 `read(fd=3)` 阻塞、主线程 `clock_nanosleep` → 不再读视频 stdin → `sink` 永不排空 → 12 s 客户端 watchdog 取消（`client`）或 3 s skip 收口（`skipped`） |
| 业务影响 | 实时页 camera-2 两路每 ~28 s 黑屏重连（v0.37.3） |
| 严重度 | P1 |
| 证据等级 | 生产确认（`/proc` / 线程 dump）+ 源码推断（机制链） |
| 证据（脱敏） | `stall-solo-c2l1-b.json` 16.73–30.59 s：CPU 0、f0=65536、f1=0、f3=0；dump 12.85/20.88：`syscall 0 0x3 … 0x10000`（`read(fd=3)`）、主线程 syscall 230（clock_nanosleep）；`live-full.json`：`state:"slow"` 0 次、`state:"closed"` 10 次、`ended "stream ended"` 2 次、69.8 MB / 180.5 s；v0.37.3 AFTER 13 starts / 12 ends（client 8 / skipped 4） |
| 根因 | `internal/runtime/live.go:379-384`（音频只在主循环 `feed.push`）、`:454-474`（`sink.put` 阻塞 15 s）、`audiofeed.go:40,107-113`（chan 128 非阻塞 push）；ffmpeg 多输入转码等待 audio fd 3 |
| 状态 | **FIXED（v0.37.4，`2ca1c70` + `6f7e12f` + `b4542b6`）** |
| 修复或建议 | `livePutWait`（select 同时等 `sink.in` 与 `sub.Events()`，等待期间音频 `feed.push`、视频进 120 帧 `livePutBuffer`）；`livePutBound=2s`、`livePutWarnAfter=1s`；`audiofeed: idle` 2 s / 5 s 限频；`hub.Stats.ViewerSubDrops`；`live: sink full, waiting for room` |
| 验收标准 | 已满足：Go 单测（`TestLivePutWaitKeepsAudioFlowingAndBuffersVideo` 等 11 个新测试 + hub 1 个）；LAB 2.0 核改后 `viewer stalled` 均为 `waited=2s`、`audiofeed: idle` 0、hub drops 0、`viewer_sub_drops` 0；v0.37.4 生产 `audiofeed: idle` 0、`reason=client` 0、drops 0→58 |

## 三、本轮验证证据摘要

### 3.1 只读健康审查（v0.37.2，2026-12-26）

- **观察窗口**：部署启动 `2026-12-26T10:02:36Z` → 快照 `2026-12-26T12:01:44Z`（**119.1 min**）；日志覆盖至 `12:01:47Z`。
- **日志聚合**（1094 行）：INFO 1019 / **WARN 74** / **ERROR 0** / OTHER 1；panic 0；HTTP 401×4、404×2、**5xx 0**；WARN 归因：camera-4 待机按需拨号 56、decode concealment 3、decode queue full 3、旧令牌 401 4+4（`/api/system/info` ×2、`/api/events/stream` ×1、`/api/events/29195/clip` ×1）、`/api/ai` + `/api/models` 404 2、camera-1 断连 2。
- **API / 业务**：11 个只读 GET 全部 200；`/api/health` ok（uptime 7154 s）；C1/C2 online=true / policy_idle=false / running=true / record_subs=1 / reconnects=0；C3/C4/C5 policy_idle=true / online=false / running=false / record_subs=0；open 告警 0；AI ready；faces ready（3 / 34）；4 块盘 health passed。
- **DB / 存储 / 录像**：`quick_check=ok`、wal、foreign_key_check 0、27 表；DB 21,286,912 B / WAL 4,120,032 B；counts 5 / 6 / 7799 / 29380 / 3 / 34 / 3 / 65 / 1；近 1 h 53 段 / 106,030,190 B；0 error 段 / 0 open 段；最新 6/6 ffprobe 可播；`/api/storage` free 90.6%、days_left 406.3。
- **资源**：CPU 85.71%、内存 1.693 GiB（11.03%）、PIDs 185、ffmpeg 3；load 1.46/2.06/1.82；磁盘 844 GB 可用（10%）；无 OOM。
- **BEFORE 采集窗口**：22 次 `event detail not found`（max_id=29382，9 个事件 ID 404 但 DB 存在）；BEFORE run1 107/108 → run2 108/108；verify-before console 28 / HTTP 非预期 12（expected 16）/ pageerror 0 / overflow 0；`problems = ['console errors 28', 'http errors 12', 'per-shot anomaly present']`（全部来自 404 风暴 + 已知 thumb 404）。
- **结论**：未发现 P0/P1 新问题；草拟并合并为 KJ-R73-001..012；KJ-R67-007 / KJ-R68-008 / KJ-R72-002 放大复现；KJ-R68-009 复现 6 次（12:21–12:26Z）；KJ-R71-002 复现 4 次。

### 3.2 v0.37.3（实时降载/收口/退避 + 待机上限）

- **产品提交**：`f4dea45`、`2c4c8ff`、`fa242f0`；tag `dc267a3`；回填 `1888d44`。
- **静态 / Node / Go / LAB**：见主报告 4.4（Node 7 套件 144/0；Go build/vet/test/race ok；LAB 稳定性 cpu125 改后 0 skipped / 0 重连 / 0 drops；待机 32 项 0 失败）。
- **CI**：`51953892279`（`2c4c8ff`，含 `f4dea45`）、`51954254289`（`fa242f0`）、`51957107501`（`dc267a3`）、`51959277542`（`1888d44`）全 success；Release run `51958181602` success，publishedAt 2026-12-26T14:04:50Z。
- **部署**：2026-12-26T14:07:58Z；`kanjia:v0.37.3` `sha256:e5b2f3d06bd3…`；备份 `bk-20261226-220641-v0.37.2`（restore_ready）；guard pre/post 0 failures；RestartCount 0。
- **观察**（15.47 min）：312 行 INFO 283 / WARN 29 / ERROR 0；WARN：camera-4 miss 24、decode concealment 3、`viewer stalled waited=15s` 1 + `starved` 1；open 告警 0；segments 7835 / events 29460；ffprobe 6/6；CPU 96.05%、mem 1.578 GiB。
- **AFTER 实时观察**（186.5 s）：C2L1 7/6 + C2L2 6/6（13 starts / 12 ends；client 8 / skipped 4；**0 starved**）；skipped 12 行 17 帧；hub drops 0→565；camera-4 4 次尝试 36.07 s 停止、180.28 s 点击重连；CPU 探测 mean 192.1% / max 260.99%（5 个 live ffmpeg 全 ultrafast）。**结论：待机上限 PASS；KJ-R73-002 未解决（CPU 已排除）。**

### 3.3 v0.37.4（事件短片中断/自愈/重剪 + `sink.put` 死锁修复）

- **产品提交**：`d214514`、`72fa9f4`、`10d2f28`、`a5daf30`、`6a59e61`、`2202c6b`、`2ca1c70`、`6f7e12f`、`b4542b6`；tag `b681316`；回填 `36c03cf`。
- **CI**：`51964599491`（`10d2f28`，含 `d214514`+`72fa9f4`）、`51965063883`、`51965839584`、`51966513176`、`51969859501`（`6f7e12f`，含 `2ca1c70`）、`51973991306`、`51976832976`（`b681316`）、`51978657487`（`36c03cf`）全 success；Release run `51977936223` success，publishedAt 2026-12-26T16:52:34Z。
- **部署**：2026-12-26T16:57:53Z；`kanjia:v0.37.4` `sha256:c0bd264f5f60…`；备份 `bk-20261227-005639-v0.37.3`（restore_ready）；guard pre/post 0 failures；RestartCount 0。
- **观察**（15.87 min）：349 行 INFO 278 / WARN 71 / ERROR 0；WARN：`viewer stalled waited=2s` 28 + `ffmpeg output starved` 28、camera-4 miss 10、decode concealment 3、decode queue full 2；open 告警 0；segments 7854 / events 29534；ffprobe 6/6；CPU 39.60%、mem 1.826 GiB。
- **事件短片验收**：BEFORE 898（restart 881 / shutdown 14 / no_anchor 3）→ AFTER early 35（仅 no_anchor）→ 15 min 35；playable 27,441→28,014；unavailable 110→520；interrupted 895→0；drain 5 轮 16:58:04–16:59:30Z（scanned 1000 / interrupted 895 / made 543 / partial 23 / failed 35 / unavailable 410 / pending 0 / 110,026 ms）；0 failed / 0 ERROR。
- **AFTER 实时观察**（246.7 s）：30 starts / 28 ends **全 starved**；sink full 29；viewer stalled waited=2s 28；audiofeed idle **0**；hub drops 0→58；camera-4 35.43 s 停止、240.53 s 点击重连。**结论：死锁消除；KJ-R73-002 仍未修复（第一推力未除，KJ-R73-010 待证）。**

### 3.4 v0.37.5（音频 Ogg 时间线 1 s 上界）

- **产品提交**：`6349bf7`、`6d95763`；tag `12a502c`；回填 `ef51db4`。
- **静态 / Node / Go / LAB**：`check_encoding` 1055 files 0；Node 144/0；Go build/vet/test/race ok；批次 4 feeder：gap-clamp 3/3 starved @17.88 s vs gap-noclamp 3/3 45 s 稳定（granule 0.999–1.000）。
- **CI**：`51986009948`（`6d95763`，含 `6349bf7`）、`51987552421`（`12a502c`）、`51989824153`（`ef51db4`）全 success；Release run `51988972915` success，publishedAt 2026-12-26T18:23:31Z。
- **部署**：2026-12-26T18:29:17Z；`kanjia:v0.37.5` `sha256:53d3aef4736c…`；备份 `bk-20261227-022808-v0.37.4`（restore_ready，age 6.2 s）；guard pre 0 / post ×2 0 failures；RestartCount 0。
- **观察**（15.0 min）：115 行 INFO 100 / WARN 15 / ERROR 0；WARN：camera-4 miss 10、decode concealment 3、decode queue 2；open 告警 0；segments 7882 / events 29603；ffprobe 6/6；WAL 3,357,832 B；CPU 80.89%、mem 1.668 GiB（10.87%）、PIDs 186；AI/faces ready。
- **AFTER 实时观察**（306.6 s）：C2L1 / C2L2 各 1 会话 **296,740 ms**（页面关闭才 client，46,691,933 / 46,631,422 B）、C1 296,741 ms；`sink_full 0`、`viewer_stalled 0`、`skipped 0`、`audiofeed_idle 0`、`hub drops Δ0`、`viewer_sub_drops 0`、`ws_state_slow 0`；camera-4 3 次后停止 + 点击重连；console/pageerror/requestfailed 0。**结论：KJ-R73-002 修复通过。**

### 3.5 生产截图（BEFORE / AFTER）

- **BEFORE**：`runs/r73/before-prod/`，v0.37.2（`af222f4`），108/108，2026-12-26T12:15:39Z→12:20:33Z；overflow 0 / body 0 / pageerror 0 / **console 28** / **HTTP 非预期 12**（expected 16）；PNG 108（0 bad/missing/orphan），9,081,072 B；`alerts-open-before.json` open 告警 0；异常全部来自 event 404 风暴（KJ-R72-002）+ 已知 thumb 404；run1 107/108 保留在 `before/before-summary-run1.json`。
- **AFTER**：`runs/r73/after-prod/`，v0.37.5（`12a502c`），108/108，2026-12-26T18:52:56Z→19:01:35Z；**overflow 0 / body 0 / console 0 / pageerror 0 / HTTP 0**；PNG 108，9,597,007 B；`verify-after.json` problems []、leaks {}；`redacted_all true`、`blurred_media_sum 148`；UI 版本徽章 `v0.37.5`；`alerts-open-after.json` open 0。
- **对比**：同名集合 108/108；**74/108 变化，34 未变**（login 4、offline 4、settings-rec 8）；field diffs 126；heading diffs 2（overview 数据漂移）；配对 74 对（148 张）；像素差异 74 张。
- **AFTER probe 关键断言**：contrast 63/63；touch 390/320 各 29 项全部命中（below44 []、min hit 43）；390/320 溢出 0；browser events 0/0/0；live default active-first true、standby hints 3、stopped_count 1、retry_visible 1、点击 →「按需连接」、saved 顺序不变、solo 1 格 stopped；events 47 卡 0 interrupted / 0 failed（均 playable）；`module.eventclip` 文案/错误标签/`interruptedErrors` 符合；events_api recoverable 35 全 `no_anchor`、`recoverable_interrupted 0`。
- **ZIP**：`docs/audits/round-73/KANJIA-UI-ROUND-73-v0.37.5.zip`，32,696,758 B，sha256 `426b072c214bd0bb22778d530b57f784407eda377730a8126ec946ab768c7df6`，375 entries / 364 PNG（108 before + 108 after + 148 配对 / 74 对），索引 364 条，`SHA256SUMS` 374 成员；`testzip ok`、`leaks {}`、`redacted_all true`、`blurred_total 293`、`independent_verify ok true`；构建 19:07:22Z；不入库（`.gitignore`）。
- **未运行 / 未验证**：Integration workflow（NOT RUN）；Safari/Firefox 与真实移动设备；屏幕阅读器；真实触摸手势；200% 缩放；CSP 强制模式；`share.html` 生产截图。

## 四、清理与资源

- **生产（只读阶段）**：无生产写入、无生产清理。
- **生产（三次部署后）**：每次删 `/tmp/kanjia-image-v0.37.x.tar`；未删旧镜像（保留 `kanjia:v0.37.5` / `v0.37.4` / `v0.37.3` / `v0.37.2` / `v0.37.1` / `v0.37.0`）；未使用任何 prune；`/vol5` 10%。
- **本机**：删三次发布的 release tar、本地构建 tar、本地临时镜像、`__pycache__`；LAB 容器/网络/镜像与临时数据（`kj-r73-lab`、`kanjia:r73-before|after`、`runs/r73/impl/lab/...`）已删；保留 `runs/r73/` 全部只读探针产物、BEFORE/AFTER 采集目录、`after/compare-summary.json`、ZIP 生成/校验脚本与 `release-deploy/release/` 发布二进制（22,809,328 / 22,842,192 B + 1,026,336 B），均 gitignored。
- **审计目录**：`docs/audits/round-72/` 已在本轮收尾阶段整体从本地移除（5 个入库文件在 git；截图 ZIP 被 `.gitignore` 忽略、所有者已收到）；保留 `docs/audits/MEDIA-PIPELINE-BASELINE.md` 与 `docs/audits/README.md`。
- **Round 73 目录**：**6 个文件**（3 份 Markdown + 2 份脱敏证据 JSON + 1 个截图 ZIP），≤10；ZIP 不入库。
