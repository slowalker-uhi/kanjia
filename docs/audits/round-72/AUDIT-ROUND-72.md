# 审计登记册 — Round 72

- 生成时间：2026-12-26（Asia/Shanghai）；收尾更新：2026-12-26（v0.37.2 发布、部署、观察与 BEFORE/AFTER 截图后）
- 产品版本：**v0.37.2**（tag `v0.37.2` → `af222f43550ee1597342ff4dc9e4388f1b879e85`；回填提交 `8be8b8af25220d34408dd96581416aa4c2097b33`；产品提交 `864bd41` / `aa06d49` / `1668fc9`）；基线/回滚 v0.37.1（`64dadc1`，产品提交 `c41d57e`）
- 轮次性质：只读生产健康审查（v0.37.1）→ UI/UX 深度审查与优化 → 用户确认 D1（选项 A）→ v0.37.2 发布、飞牛生产部署 → 生产 BEFORE/AFTER 截图。
- 说明：沿用 R53–R71 历史登记册（含 R71 的 5 条）；本轮新增 **KJ-R72-001..010**（3 条生产观察 OPEN + 5 条 UI/工程问题已在 v0.37.2 修复 + 2 条 UI 待定位 OPEN/DEFERRED）；**KJ-R70-007、KJ-R70-008、KJ-R70-009、KJ-R71-005 已在 v0.37.2 修复**；KJ-R67-007 / KJ-R68-008 / KJ-R68-009 在 R72 生产复现（见 KJ-R72-002 / KJ-R72-003）；未验证项照写 NOT_RUN。
- 证据：`round-72-health-audit.json`（v0.37.1 只读基线 + v0.37.2 部署后观察）、`round-72-v0.37.2-evidence.json`（发布/部署/BEFORE/AFTER/ZIP 摘要）；两者 `redact_evidence.py check` leaks {}。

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
| KJ-R61-006 | UI ZIP 缺页 | FIXED | 沿用；R70 ZIP 240 PNG；R71 ZIP 382 PNG；**R72 ZIP 424 PNG（108 BEFORE + 108 AFTER + 208 配对 / 104 对），覆盖 4 视口 × dark/light** |
| KJ-R62-001 | 自动封面 2.5s 延迟 | FIXED（代码）+ PARTIAL（自然样本） | 沿用 |
| KJ-R62-002 / 003 | 候选 PTS / Rust 采用 | FIXED / FIXED+PROD_VERIFIED | 沿用 |
| KJ-R62-004 | 封面 job 目录/TTL/并发 | PARTIAL | 沿用 |
| KJ-R62-005 | 删除保护/竞争/unlink 不可恢复 | FIXED（R63/R64）+ R65 门 | 沿用 |
| KJ-R62-006 | 镜像/备份/临时 tar/日志无界 | FIXED + PROD_VERIFIED | 沿用；R71 删 `/tmp/kanjia-image-v0.37.1.tar` 与 `kanjia:v0.36.94`；**R72 生产删 `/tmp/kanjia-image-v0.37.2.tar`，未删旧镜像（保留 v0.37.2 / v0.37.1 / v0.37.0）；本机删 release tar 与 `__pycache__`** |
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
| KJ-R65-007 | 备份 valid 不等于 restore-ready | FIXED_CODE | 沿用；**R72 v0.37.2 部署前 guard 备份 `bk-20261226-180117-v0.37.1` restore_ready，age_ms=4116，窗口 1,800,000** |
| KJ-R65-008 | 原始录像状态/cohort/PTS/证据契约 | FIXED_CODE + LAB PASS | 沿用 |
| KJ-R65-009 | 生产 `record_mode=ai_targets` 下段间空隙多数为策略闲置 | OBSERVED / 待所有者确认 | 沿用；**R72 观察：3 路录像镜头事件驱动，部署后 16.8 min 新增 27 段，最新 6 段 ffprobe 6/6 可播** |
| KJ-R65-010 | LAB 断源后重连到流恢复需 ~60s | OBSERVING | 沿用；本轮未复核（LAB 类） |
| KJ-R65-011 | 客户端取消请求时 `/api/persons` 返回 500 并打 ERROR | FIXED（d604062，v0.36.94） | 沿用；R72 窗口 ERROR 0 |
| KJ-R65-012 | 事件刚创建时 raw 快照 none，段闭合后 partial | FIXED（aa0704e，v0.36.94） | 沿用 |
| KJ-R65-013 | 事件详情「当前封面」图片 320px 溢出 2px | FIXED（v0.36.89） | 沿用；R72 AFTER 108 张 overflow 0（含 320px 双主题） |
| KJ-R66-001 | 回放页头引用不存在的 `#wsHeadDay` | FIXED（e6e11ea） | 沿用 |
| KJ-R66-002 | 单镜头预览区高度塌陷 | FIXED（e6e11ea） | 沿用 |
| KJ-R66-003 | CI race：`recording_days_test.go` 写全局 `time.Local` | FIXED（46961fe） | 沿用；R72 CI 全 success（tag 提交 run `51930356328`） |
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
| KJ-R67-007 | 生产偶发 `GET /api/events/{id}` 404 | OBSERVING（根因未定位） | **R72 生产复现**（07:38:20Z，event_id=29033 max_id=29032 visible_read=false visible_write=true，同毫秒 404）→ 见 **KJ-R72-002** |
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
| KJ-R68-008 | 生产偶发事件详情 404（R70 未复现） | OBSERVING | **R72 生产复现**（同 KJ-R72-002，event 29033）；仍未修 |
| KJ-R68-009 | 生产告警评估读到过期的段结尾（21 条 WARN） | OBSERVING（P3，生产确认） | **R72 生产复现 ×2**（07:39:58Z / 07:41:27Z，camera-2/lens-2，`read_end_ms=1798269215462` vs `seen_end_ms=1798270702372`）→ 见 **KJ-R72-003** |
| KJ-R69-001 | 回放尾部把历史日也写成「正在等待新录像」；跨午夜段使历史尾部不可达 | FIXED（v0.36.94） | 沿用 |
| KJ-R69-002 | 「刷新新段」无单飞/无结果反馈；隐藏页仍轮询 | FIXED（v0.36.94） | 沿用 |
| KJ-R69-003 | 事件详情 404 诊断跨语句/无采样上限 | FIXED（v0.36.94） | 沿用；R72 诊断字段 `visible_read/visible_write/write_checked/read_tx` 可见 |
| KJ-R69-004 | 客户端取消 `GET /api/persons` 返回 500 并打 ERROR | FIXED（v0.36.94） | 沿用 |
| KJ-R69-005 | 审计证据/截图含内网地址、媒体 token、镜头 ID | FIXED（脱敏脚本） | 沿用；R72 两份证据 JSON `redact_evidence.py check` leaks {}；ZIP `leaks 0`、`redacted_all true`、`blurred_total 293` |
| KJ-R69-006 | 非录像策略镜头仍反复拨号重连，cs2 中继失败刷 WARN | **FIXED（v0.37.1，469292e）** | 沿用；R72 观察：无观看者 0 条拨号（KJ-R72-001 仅为观看窗口内按需拨号）；C3/C4/C5 `policy_idle=true`/`running=false`/`reconnects=0` |
| KJ-R69-007 | README / CHANGELOG / Release 正文未覆盖本轮变更 | FIXED（dca1611） | 沿用；R72 v0.37.2 的 release notes/CHANGELOG/README/ui-feature-map 已更新（`af222f4` + `8be8b8a`），Release 正文已同步 |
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
| KJ-R70-010 | 计划内自重启落在 AFTER 采集窗口 | OBSERVATION（非缺陷） | 沿用；R72 升级启动 RestartCount=0；`/api/health.last_restart` 仍显示 12-25 23:14 v0.37.0 计划内重启（非本轮重启） |
| KJ-R70-011 | Release 独立二进制与镜像内二进制差 192 B | OBSERVATION | **更新**：v0.37.2 独立发布二进制 22,801,136 B vs 镜像内 22,796,848 B，差 **4,288 B**（与 R71 相同，同类已知差异）；生产按 manifest `in_image_binary`（`14d07fe4…`）校验通过，非故障 |
| KJ-R70-012 | CSP 仍为 Report-Only；内联主题预初始化触发 report-only 报告 | OBSERVATION | 沿用；本轮未复核（未变，仍列延后） |
| KJ-R70-013 | `share.html` 未采集生产截图 | NOT_RUN | 沿用；v0.37.2 轮未采集 |
| KJ-R71-001 | 观看端断开时 `live: ffmpeg output` 打 WARN | FIXED（v0.37.1，`ad1be3f`） | 沿用；R72 观察：`live: ffmpeg output` WARN 0（debug 0），现场只读拉流 7.23 s 后断开无 WARN |
| KJ-R71-002 | 计划内重启 / 会话裁剪后旧浏览器令牌 401 | OBSERVING（非缺陷，符合设计） | 沿用；**R72 观察 4 次**：07:12:12Z×2（`/api/system/info`）、07:37:07Z×1（`/api/events/29031/clip`）、10:02:42Z×1（重启后 `/api/events/stream` SSE 重连） |
| KJ-R71-003 | 客户端取消 `/api/system/info` 时 counts context canceled 打 WARN | FIXED（v0.37.1，`ad1be3f`） | 沿用；R72 观察 `counts_context_canceled_any=0` |
| KJ-R71-004 | 3 条 404 来自 R70 验收探针 | CLOSED（测试流量） | 沿用；R72 窗口无同类 404（事件 404 属 KJ-R72-002） |
| KJ-R71-005 | `scripts/testing/theme_test.mjs` 在当前树失败（`selector :root missing`） | **FIXED（v0.37.2，1668fc9）** | `block()` 空白容忍 + 转义；新增 WCAG AA 令牌对断言；`theme_test.mjs` 6/6 pass；6 套件 131/0 且已接入 `gate.sh` 与 CI |

## 二、本轮新发现（KJ-R72-001..010）

> 本轮未发现 P0/P1 新问题。生产观察 3 条（KJ-R72-001..003，OPEN）；UI/工程问题 5 条（KJ-R72-004..008，已在 v0.37.2 修复）；UI 文案/语义待定位 2 条（KJ-R72-009..010，OPEN/DEFERRED，P3）。KJ-R67-007 / KJ-R68-008 / KJ-R68-009 在 R72 生产复现（见 002/003）。

### KJ-R72-001 — policy_idle 离线相机（camera-4）在观看窗口内按需拨号并打 WARN

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R72-001 |
| 标题 | policy_idle 离线相机（camera-4）在观看窗口内按需拨号：观看期间 ~3 s 重试并打 WARN（42 s 内 14 条；无观看者 0 条） |
| 发现来源 | Round 72 开工前只读生产日志聚合（`docker logs --since 2026-12-26T05:31:18Z --timestamps kanjia`） |
| 环境 | 生产 v0.37.1（`64dadc1`），5 相机 / 6 镜头；camera-4 `policy_idle=true` 且不可达（`dial: cs2: no cloud relay servers returned`） |
| 观察窗口 | 2026-12-26T05:31:18Z → 07:33:09Z（121.9 min）；WARN 首 05:51:39.925Z → 末 07:13:03.963Z；BEFORE 采集窗口 07:36:56–07:41:04 再 8 条 |
| 发生频次 | 22 条 / 121.9 min：05:51:39–05:55:48 共 8 条（8 个 AFTER 截图 live 上下文，~35 s 间隔）；07:12:19–07:13:03 共 14 条 / 42 s（一次实时页观看，attempt 1/2 交替、~3 s 间隔）；**无观看者窗口 0 条**；BEFORE 采集窗口 8 条（每次 live 上下文 1 条） |
| 预期行为 | policy_idle 相机只在有观看者时按需拨号；不可达相机的拨号失败应低噪声（限频/降级），且不应算作故障 |
| 实际行为 | 观看窗口内每次失败拨号打 WARN `miss: lens disconnected lens=camera-4/lens-1 err="dial: cs2: no cloud relay servers returned"`；观看者离开后停止 |
| 业务影响 | 仅日志噪声 / 体验观察；v0.37.1 待机分屏无按需连接说明（已在 v0.37.2 修复，见 KJ-R72-006）；无数据丢失 |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | 22 条 WARN 全部落在观看窗口（05:51–05:55 8 条、07:12–07:13 14 条）；同窗口 C3/C5 按需连接成功并在观看结束停止（status 4→2）；05:31:18–05:51:37、05:55:49–07:12:18、07:13:04–07:33:04 均 0 条；BEFORE 采集 8 条（07:36:56–07:41:04） |
| 根因 | v0.37.1 起 `policy_idle` 相机只 `hub.Register(opener)`，viewer 订阅时 hub 按需启动（`internal/runtime/policy_idle.go` / `runtime.go`）；不可达相机的按需拨号失败重试循环每次失败打 WARN，无降频/降级；**非 KJ-R69-006 回归**（无观看者 0 条） |
| 状态 | OPEN（观察项） |
| 修复或建议 | 可选（非本轮承诺）：对 policy_idle 按需拨号失败降级/限频 WARN（例如同一 viewer 窗口只打 1 条 + 计数），或实时页不对不可达待机相机自动拨号（需与 D1 选项 A 权衡）；可先做日志限频 |
| 验收标准 | 无观看者时 0 条按需拨号 WARN（已满足）；单次观看窗口内该 WARN ≤ 2 条或降为 DEBUG，且不改变按需连接行为 |

### KJ-R72-002 — 事件详情偶发 404 生产复现（event_id=29033）

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R72-002 |
| 标题 | 事件详情偶发 404 生产复现（event_id=29033，max_id=29032，visible_read=false visible_write=true） |
| 发现来源 | Round 72 BEFORE 生产截图采集窗口日志（07:33:09Z–07:41:31Z） |
| 环境 | 生产 v0.37.1（`64dadc1`） |
| 观察窗口 | 2026-12-26T07:33:09Z → 07:41:31Z；事件 07:38:20.401Z |
| 发生频次 | 1 次 `event detail not found` + 同毫秒 1 条 404（`GET /api/events/29033`）；同因 2 条 clip 404（`/api/events/29033/clip` ×2）；另 4 条已知 thumb 404；BEFORE 108 张中 console 6、HTTP 非预期 3（全部由 29033 引起） |
| 预期行为 | 事件创建后详情 GET 返回 200（或短暂重试后成功） |
| 实际行为 | `event detail not found event_id=29033 max_id=29032 visible_read=false visible_write=true write_checked=true read_tx=true read_err="" write_err=""`；同毫秒 `GET /api/events/29033 404 err="store: not found"`；event 29033 于 07:38:12.330Z 创建（motion，camera-2/lens-2），clip 07:38:23.256Z ready，当前 DB 行存在（clip_status=ready） |
| 业务影响 | 首条新事件卡详情 404 + clip 404（用户可见，需刷新/重试；无数据丢失）；BEFORE 截图异常全部由此引起；AFTER 窗口 0 异常 |
| 严重度 | P2（基线草拟 P2/P3；按用户可见 404 取 P2，待 lead 裁决） |
| 证据等级 | 生产确认（诊断字段完整） |
| 证据（脱敏） | 07:38:20.401415764Z WARN `event detail not found`（event_id=29033 max_id=29032 visible_read=false visible_write=true write_checked=true read_tx=true）；同毫秒 http 404；29033 创建 07:38:12.330Z、clip ready 07:38:23.256Z；DB 行存在 |
| 根因 | 详情读连接快照落后于写句柄：`s.db` 连接池 4（`internal/store/events.go:913` GetEvent，`internal/store/store.go` db.SetMaxOpenConns(4)）读不到刚由 `wdb` 单连接写入的 29033（visible_read=false / visible_write=true）；诊断：`internal/httpapi/handlers_event_get.go:80-101`（logEventDetailMiss）、`internal/store/events_diag.go:34-82`（DiagnoseEventLookup） |
| 状态 | OPEN（复现历史 KJ-R67-007 / KJ-R68-008；根因候选已定位，未修） |
| 修复或建议 | 详情读到 not found 时对刚创建事件（如 created_at 在数秒内）做一次短重试，或让详情读走写连接/一致快照；需补 Go 测试；修复后同时关闭 KJ-R67-007 / KJ-R68-008 |
| 验收标准 | 新事件创建后 1 s 内打开详情不再 404（LAB 可复现 + 生产观察窗口 0 条 `event detail not found` / 0 条 `/api/events/{id}` 404） |

### KJ-R72-003 — 告警评估读到过期段结尾 `alerts: segment end went backwards` ×2

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R72-003 |
| 标题 | 告警评估读到过期段结尾 `alerts: segment end went backwards, ignoring the read` ×2 |
| 发现来源 | BEFORE 生产截图采集窗口日志 |
| 环境 | 生产 v0.37.1（`64dadc1`） |
| 观察窗口 | 2026-12-26T07:33:09Z → 07:41:31Z；事件 07:39:58.009Z / 07:41:27.990Z |
| 发生频次 | 2 条 / 90 s（camera-2/lens-2） |
| 预期行为 | 告警评估读到最新段结尾（或与写入一致的视图） |
| 实际行为 | `read_end_ms=1798269215462 seen_end_ms=1798270702372 read_age_ms=1582520 seen_age_ms=95610`（第二次 `read_age_ms=1672519 seen_age_ms=185609`）；`settleSegmentEnd` 拒绝过期读并沿用最新值，未因此误 raise 告警 |
| 业务影响 | 无用户可见错误告警；仅日志噪声（告警评估读取滞后） |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | 07:39:58.009364080Z 与 07:41:27.990364368Z 两条 WARN，lens=camera-2/lens-2；`read_end_ms` 为 ~26 min 前的段结尾；无 `alert raised` 错误告警；R72 部署后 16.8 min 观察 0 条 |
| 根因 | `internal/runtime/alerts.go:409-433`（WARN 在 426 行，条件 `end < prev && nowMS-end > alertGapGrace`）：告警评估读到的段结尾旧于已见过的最新结尾；疑似与 KJ-R72-002 同类的读连接快照/缓存滞后，待查 |
| 状态 | OPEN（复现历史 KJ-R68-009，观察） |
| 修复或建议 | 定位告警评估的段读取路径（是否复用缓存/只读快照）；若为快照滞后，改读最新值或忽略；WARN 可采样；与 KJ-R72-002 一起排查读一致性 |
| 验收标准 | 观察窗口内该 WARN 0 条，且无因此产生的错误告警 |

### KJ-R72-004 — 概览「最近事件」行布局回归（缩略图在上、行高约 130 px、双色条）

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R72-004 |
| 标题 | 概览「最近事件」行布局回归：缩略图在上、行高约 130 px、双色条（release notes 记 §1.1A） |
| 发现来源 | Round 72 UI/UX 深度审查（生产 BEFORE 截图 `desktop/{dark,light}/overview.png` + 源码） |
| 环境 | 生产 v0.37.1（`64dadc1`） |
| 观察窗口 | 2026-12-26T07:36:37Z–07:41:29Z BEFORE 截图 |
| 发生频次 | 8/8 概览截图（4 视口 × 2 主题） |
| 预期行为 | 96×54 缩略图在左、文字在右，桌面行高约 70 px，单条 3 px 色条 |
| 实际行为 | 缩略图居中在上、标题在下，行高约 130 px，左侧约 230 px 空白，且双色条 |
| 业务影响 | 概览（一级页面）视觉回归，信息密度下降 |
| 严重度 | P2 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | BEFORE 概览 8 张；AFTER probe `overview_recent_row_1440_dark` height 70 / flex row / thumb 96×54 / thumbRight 956 < bodyLeft 968 / `::before` none / bar 3 px；390 62 px、320 58 px |
| 根因 | `v-events.css:348-350` `.ev-card{display:flex;flex-direction:column}` 与 `v-monitor.css:504` `.ov-ev-row` 同权重且后加载（`index.html:32-33`）；`.ev-card::before` 与 `.ov-ev-bar` 叠加双色条 |
| 状态 | **FIXED（v0.37.2，`864bd41`）** |
| 修复或建议 | `.ov-recent-list .ov-ev-row` 强制 `flex-direction: row`、`::before{display:none}`（`v-monitor.css`）；事件页卡片样式不变 |
| 验收标准 | 已满足：生产 AFTER probe 1440 双主题 70 px / row / thumb 在左 / 单色条；390 62 px、320 58 px；AFTER 概览 8/8 变化、0 溢出 |

### KJ-R72-005 — 概览 Hero 与状态带「有画面」口径矛盾

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R72-005 |
| 标题 | 概览 Hero「3 路镜头有画面」与状态带「0 有画面」矛盾：idle 被算进「有画面」（release notes 记 §1.1B） |
| 发现来源 | Round 72 UI/UX 深度审查（BEFORE 截图 + 源码） |
| 环境 | 生产 v0.37.1（`64dadc1`） |
| 观察窗口 | BEFORE 07:36:37Z–07:41:29Z |
| 发生频次 | 8/8 概览截图（存在 idle 镜头时） |
| 预期行为 | 相邻两块对同一批镜头给出同一口径：有画面 / 等待目标 / 按策略待机 |
| 实际行为 | Hero「3 路镜头有画面，3 路按策略待机」 vs 状态带「0 有画面」「3 录像策略等待目标」；`views/overview.js:522-526` 用 `picture + idle` 拼 Hero |
| 业务影响 | 用户看到矛盾数字，误导对录像状态的判断 |
| 严重度 | P2 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | BEFORE 概览 8 张；AFTER probe：Hero「3 路等待目标，3 路按策略待机」、状态带 picture 0 / idle 3 / standby 3、KPI 副行「0 路有画面 · 3 路等待目标 · 3 路按策略待机」、hero_band_consistency match true（overview + overview_light） |
| 根因 | `views/overview.js:522-526` 把 idle 计入「有画面」；`lensstate.js:372-381` idle 标签为「录像策略等待目标」；状态带只统计 picture |
| 状态 | **FIXED（v0.37.2，`aa06d49`）** |
| 修复或建议 | `lensstate.js` 新增 `overviewHealthyCopy(counts, totalLenses)`；`overview.js` healthy 分支改用；摘要词表与状态带 / KPI 副行统一为「有画面 / 等待目标 / 按策略待机」 |
| 验收标准 | 已满足：生产 AFTER probe 与 LAB 3 idle / 3 standby 及混合 2 picture + 1 idle + 3 standby 文案一致；无 idle 时文案不变（`lensstate_test.mjs` 5 条断言） |

### KJ-R72-006 — 实时预览待机镜头黑屏无按需连接提示、默认一次性唤醒全部待机镜头

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R72-006 |
| 标题 | 实时预览待机镜头黑屏无按需连接提示，默认一次性唤醒全部待机镜头（release notes 记 §1.2；决策 D1=选项 A） |
| 发现来源 | Round 72 UI/UX 深度审查（生产 BEFORE 截图 live + 源码） |
| 环境 | 生产 v0.37.1（`64dadc1`） |
| 观察窗口 | BEFORE 07:36:37Z–07:41:29Z |
| 发生频次 | live 8/8 截图（3 路待机镜头均非直播）；默认进入 `/live` 选中全部 6 路（含 3 路待机） |
| 预期行为 | 待机镜头进入实时页明确显示「按策略待机 · 正在按需连接」，超时有重试次数，首帧自动回直播；默认活跃优先 |
| 实际行为 | 纯黑 + 角标「连接中」，无按需说明；重试只表现为「连接中 ↔ 重连中」闪烁；默认顺序把待机与活跃混排并一次性按需拨号 3 台 |
| 业务影响 | 用户点进实时页看到黑屏无解释（10–20 秒），体验差 |
| 严重度 | P2 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | BEFORE live 8 张（desktop dark 6 格全部非直播）；AFTER probe：default order active-first（3 活跃在前、3 待机在后），standby_hint_titles 3、standby_badge_warn 3、standby_err 0；6 s 后 retry 1 条、hint 2；已保存选择顺序不变且仍有提示；solo `?lens=` 待机镜头有提示；AFTER live 8/8 standby badges [3,3,2,3,2,3,2,3]、hint titles 全 3 |
| 根因 | `views/live.js` 无 standby 文案；`paintBadge` 只在 `state==="reconnecting"` 显示遮罩；`player.js:241` 200 即 live（bytes=0）；`loadSel` 默认 `ids.slice(0,6)`；服务端首帧 6 s 超时（`internal/runtime/live.go:76-83`） |
| 状态 | **FIXED（v0.37.2，`aa06d49`）** |
| 修复或建议 | `lensstate.js` 新增 `liveStandbyIDs` / `liveDefaultSelection` / `liveTileConnectHint`；`views/live.js` 读取 `/api/cameras/health` 的 `policy_idle`（5 s 超时、失败静默回退），默认活跃优先（已保存选择 / `?lens=` 不重排），待机 tile 徽章「按需连接」+ 遮罩「按策略待机 · 正在按需连接，首次连接约需十几秒」，重试「连接超时，正在重试（第 N 次）」，首帧自动回「直播」 |
| 验收标准 | 已满足：生产 AFTER probe 与 LAB（6 格待机/活跃连接、重试、已保存选择、solo）全部符合；无 err 徽章；390/320 无溢出 |

### KJ-R72-007 — 13 组颜色令牌对对比度低于 WCAG AA 4.5:1

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R72-007 |
| 标题 | 13 组颜色令牌对对比度低于 WCAG AA 4.5:1（release notes 记 §1.6A） |
| 发现来源 | Round 72 UI/UX 深度审查（python 按 `tokens.css` 计算 + 源码使用点） |
| 环境 | 生产 v0.37.1 前端（`tokens.css`） |
| 观察窗口 | 2026-12-26（本地脚本；AFTER probe 读生产 tokens.css 复测） |
| 发生频次 | 13 组（暗 5 + 亮 8）；按当前实际用法 63 对：修复前 46/63 pass、17 FAIL（脚本按白画面最坏情况算 HUD，故多 1 项） |
| 预期行为 | 文本类 ≥4.5:1，非文本 ≥3:1（WCAG AA） |
| 实际行为 | 例：暗色 `.btn.primary` 白字 3.68、白字 on `--ok` 2.28/3.30、白字 on `--danger` 3.76、浅色 ok 徽章 4.10、浅色 HUD「直播」4.06、`--faint`/surface-3 4.37/4.09、浅色状态带数字 3.30 |
| 业务影响 | 无障碍不达标（低视力/强光下难读） |
| 严重度 | P2 |
| 证据等级 | 复现确认（脚本）+ 生产验证（AFTER probe 63/63） |
| 证据（脱敏） | `contrast-current-before.txt` 46/63 pass 17 FAIL；`contrast-current-after.txt` 63/63 pass、theme-pair failures dark 0 / light 0；AFTER probe 读生产 tokens.css：pairs_pass 63 / total 63 / fail 0，min pair dot ok/surface 7.95/5.02，`tokens_sha256_local_match=true`；`contrast-legacy-*` 仅作对照（11 对中 6 pass / 5 fail，5 项不在当前用法） |
| 根因 | 令牌值本身（`tokens.css`）+ 少数使用点（`.btn.primary`、`.btn.ok`、`.btn.danger.solid`、`.badge.ok`、HUD、状态带数字） |
| 状态 | **FIXED（v0.37.2，`864bd41`）** |
| 修复或建议 | 新增 `--accent-solid(-hover)`、`--ok-solid(-hover)`、`--danger-solid`、`--hud-ok-ink`、`--hud-err-ink`；调 `--faint`（暗 `#8896aa` / 亮 `#5a6675`）、亮 `--ok` / `--ok-ink` / `--ok-hover`、HUD 色；状态带数字改 `-ink` 令牌 |
| 验收标准 | 已满足：生产 tokens.css 63/63 对通过、主题失败 0；`theme_test.mjs` WCAG AA 令牌对断言在 CI 运行 |

### KJ-R72-008 — PWA 缓存版本未随版本更新、`share.css` 不在 `SHELL_ASSETS`

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R72-008 |
| 标题 | `sw.js` 的 `CACHE_REV` 自 R70 未变（`r70-v2`），`SHELL_ASSETS` 未列 `share.css` |
| 发现来源 | Round 72 UI/UX 深度审查（`sw.js:11` 源码） |
| 环境 | 生产 v0.37.1 前端（`/sw.js`） |
| 观察窗口 | 2026-12-26 |
| 发生频次 | 1（`CACHE_REV="r70-v2"`） |
| 预期行为 | 样式/脚本变更后旧 shell 缓存应被清理；分享页样式可预缓存 |
| 实际行为 | `CACHE_REV` 仍为 `r70-v2`；`SHELL_ASSETS` 未列 `share.css` |
| 业务影响 | 升级后旧客户端可能继续用旧 shell 缓存（低风险，`?v=` 参数已部分缓解） |
| 严重度 | P3 |
| 证据等级 | 源码推断（+ 部署后静态确认） |
| 证据（脱敏） | 部署后 `/sw.js` 含 `CACHE_REV = "r72-v1"` 与 `/assets/css/share.css`（`identity-after.json` `sw_has_cache_rev_r72=true`、`sw_has_share_css=true`） |
| 根因 | `internal/web/dist/sw.js` 未随版本更新缓存修订号与预缓存清单 |
| 状态 | **FIXED（v0.37.2，`aa06d49`）** |
| 修复或建议 | `CACHE_REV="r72-v1"`；`SHELL_ASSETS` 加 `/assets/css/share.css` |
| 验收标准 | 已满足：部署后 `/sw.js` 为新值；`check_frontend_assets.py` 通过 |

### KJ-R72-009 — 相机页活跃镜头黄色告警条「原因未知 / 尚无恢复录像」（待定位）

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R72-009 |
| 标题 | 相机页活跃镜头黄色告警条「原因未知 开始 … 最后画面 … 尚无恢复录像」文案与语义待查 |
| 发现来源 | Round 72 UI/UX 深度审查（BEFORE 截图 `desktop/dark/cameras.png`） |
| 环境 | 生产 v0.37.1（`64dadc1`） |
| 观察窗口 | BEFORE 07:36:37Z–07:41:29Z |
| 发生频次 | 相机页截图可见（camera-1/lens-1、camera-2/lens-1、camera-2/lens-2 持续约 1 h） |
| 预期行为 | 告警条说明真实原因；`ai_targets` 事件驱动的预期段间空隙不应显示为「原因未知」故障 |
| 实际行为 | 黄色告警条「原因未知 开始 12:46:10 最后画面 12:46:03 尚无恢复录像」，与概览「等待目标 / 有画面」并存易困惑 |
| 业务影响 | 用户可能误判录像故障；不排除存在真实录像缺口，需查后端 gap/recovery 判定语义 |
| 严重度 | P3 |
| 证据等级 | 生产确认（截图）；根因未定位 |
| 证据（脱敏） | BEFORE `desktop/dark/cameras.png` 3 张活跃镜头卡黄色告警条；概览/运维同窗口无 open 告警（`/api/alerts?open=1`=0） |
| 根因 | 未定位（疑与 `ai_targets` 事件驱动段间空隙 / 恢复判定有关） |
| 状态 | OPEN / DEFERRED |
| 修复或建议 | 下一轮先查后端 gap/recovery 判定与告警条数据来源，确认是否真实缺口；不要只改文案掩盖真实录像问题 |
| 验收标准 | 明确触发条件；`ai_targets` 预期空隙不再显示「原因未知」，或显示真实原因；若为真实缺口则单独立项修复 |

### KJ-R72-010 — 设备页待机镜头「未在取流 + 异地」与概览「按策略待机」用词不一致

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R72-010 |
| 标题 | 设备页待机镜头显示「未在取流」+「异地」徽章，与概览/运维「按策略待机」用词不一致 |
| 发现来源 | Round 72 UI/UX 深度审查（BEFORE 截图 `desktop/dark/cameras.png`） |
| 环境 | 生产 v0.37.1（`64dadc1`） |
| 观察窗口 | BEFORE 07:36:37Z–07:41:29Z |
| 发生频次 | 3 张待机相机卡（camera-3/4/5） |
| 预期行为 | 同一状态在不同页面用同一措辞（指南 §五） |
| 实际行为 | 设备页显示「未在取流」+「异地」徽章；概览 / 设置→运维为「按策略待机」 |
| 业务影响 | 文案不一致，轻微困惑（「异地」是网络位置，不是状态） |
| 严重度 | P3 |
| 证据等级 | 生产确认（截图） |
| 证据（脱敏） | BEFORE `desktop/dark/cameras.png` 待机相机卡；同窗口 `/api/cameras/health` C3/C4/C5 `policy_idle=true` |
| 根因 | 待确认「异地」徽章来源（网络位置字段）与待机态未在设备页映射 |
| 状态 | OPEN / DEFERRED |
| 修复或建议 | 核对「异地」字段来源后，把待机相机卡状态词统一为「按策略待机」 |
| 验收标准 | 设备页待机相机卡不再把「异地」作为状态词；与概览 / 运维一致 |

## 三、本轮验证证据摘要

### 3.1 只读健康审查（v0.37.1，2026-12-26）

- **观察窗口**：部署启动 `2026-12-26T05:31:18Z` → 快照 `2026-12-26T07:33:09Z`（**121.9 min**）；日志覆盖 05:31:18.48Z → 07:33:04.03Z。
- **日志聚合**（`docker logs --since 2026-12-26T05:31:18Z --timestamps kanjia`，615 行）：INFO 583 / **WARN 32** / **ERROR 0** / DEBUG 0；panic 0；HTTP 仅 401×2，**无 404、无 5xx**；关键词 timeout/stuck/busy/corrupt/no space/broken pipe/context canceled/refused/reset by peer/panic/not found 全 0。
- **WARN 归因（32）**：KJ-R72-001 按需拨号 22；`decode: dropped concealment frames` 3（良性）；`decode: queue full` 3（良性）；KJ-R71-002 旧令牌 401 2+2。
- **API / 业务**：11 个只读 GET 全部 200；`/api/health` ok、uptime 7308 s、last_restart planned（12-25 23:14 v0.37.0，非本轮）；`/api/version` v0.37.1 / 64dadc1；C1/C2 `online=true` `policy_idle=false` `running=true` `record_subs=1` `reconnects=0`；**C3/C4/C5 `policy_idle=true` `online=false` `running=false` `record_subs=0` `reconnects=0`**；open 告警 0；lens-states C3/C4/C5 `policy_idle`/`record_off`，C1/L1 `recording`/`frames_flowing`，C2/L1 `stream_available`/`idle_by_mode`，C2/L2 `recording`/`frames_flowing`；AI ready（infer_ok 5524 / infer_fail 0，latency 66 ms）；faces persons 3 / faces 34 / queue pending 0；4 块盘 health passed、reallocated 0。
- **DB / 存储 / 录像**：`quick_check=ok`、`journal_mode=wal`、`foreign_key_check=0`、27 表；DB 20,598,784 B / **WAL 131,872 B**（R71 部署后 93.56 MB，本轮重启已 checkpoint 到低位）/ shm 163,840 B；counts cameras 5 / lenses 6 / segments 7512 / events 29023 / persons 3 / faces 34 / face_labels 3 / alerts 65 / users 1；近 1 h **41 段 / 96,050,478 B**；0 error 段 / 0 open 段；最新 3 路 × 2 段 ffprobe **6/6 可播**（HEVC 2560×1440 + opus，15.5–23.1 s）；`/api/storage` recordings writable、free 907 GB（90.7%）、days_left 408；`/vol5` 9%。
- **资源**：CPU 129.93% → 118.49% → 111.42%（3 次采样）；mem 1.49–1.56 GiB / 15.35 GiB；PIDs 187；容器进程 kanjiad 1 + ffmpeg 3 + ffprobe 0；宿主机 load 0.82/1.30/1.54、mem available 4,525–4,603 MB、uptime 27 天；无 OOM。
- **GitHub**：最近 5 run 全部 success（最新 ci `51909362398` `71cef84`，06:29:19Z→06:37:55Z）。
- **BEFORE 采集窗口**（07:33:09Z→07:41:31Z，301 行）：INFO 281 / WARN 20；HTTP 401×1、404×7；WARN：按需拨号 8（KJ-R72-001）、thumb 404 4（已知）、`alerts: segment end went backwards` 2（KJ-R72-003）、clip 404 2、`auth: validate failed` 1、clip 401 1、`event detail not found` 1、event 404 1（KJ-R72-002）；BEFORE 108 张 0 overflow / 0 pageerror / console 6 / HTTP 非预期 3（+ 预期 thumb 404 3）。
- **结论**：**未发现 P0/P1 新问题**；草拟并登记 KJ-R72-001（P3）、KJ-R72-002（P2，复现 KJ-R67-007/KJ-R68-008）、KJ-R72-003（P3，复现 KJ-R68-009）；KJ-R71-002 复现 4 次。

### 3.2 v0.37.2 修复与门禁（2026-12-26）

- **产品提交**：`864bd41`（WCAG AA 对比度令牌 / 概览行修复 / 44 px 触控）、`aa06d49`（实时待机按需连接提示 / 活跃优先 / 概览与导出文案 / sw 缓存）、`1668fc9`（theme_test 修复 + 对比度/待机测试 + 门禁接线）。
- **静态**：`check_js_syntax` 32 files 0 problems；`check_js_imports` 31 files / 211 exported 0 problems；`check_frontend_assets` OK（186 CSS tokens, 9 stylesheets）；`check_encoding` 1043 files 0 problems；对比度脚本 63/63 pass（修复前 46/63）。
- **Node**：6 套件 **131 pass / 0 fail**（lensstate 68 / player 7 / coordinator 17 / workbench 6 / workspace 27 / theme 6；原 116 pass / 1 fail）。
- **Go**（Docker `golang:1.26-bookworm`）：`go build ./...`、`go vet ./...`、`go test -count=1 -p 2 ./internal/web/... ./internal/httpapi/...` 全部 ok。
- **LAB 浏览器验收**（隔离容器 `kj-r72-lab`，合成数据，已清理）：8 组合 / **176 页面访问**，0 失败，175.4 s；overflow 0、console 错误 0、pageerror 0、意外 HTTP≥400 0、hard-clipped 0；预期 lab-only 失败请求 16；触控 29 项 × 2 视口 ≥43×43。
- **CI**：`51930356328`（`af222f4`）success；`51931611340`（`8be8b8a`）首次 docker job 因 Docker Hub 502 失败（docs-only），`gh run rerun --failed` 后 success（10:23:03Z）。

### 3.3 发布、部署与观察（v0.37.2）

- **Release**：tag `v0.37.2` → `af222f4`；run `51931146125` success，publishedAt `2026-12-26T09:58:39Z`；7 资产（`kanjiad-linux-amd64` 22,801,136 B sha256 `7fb3d712…`；`kanjia-media-core-linux-amd64` 1,026,336 B sha256 `da464fcb…`；`kanjia-image-v0.37.2.tar` 215,137,280 B sha256 `2ad8bcd0…`；`kanjia-image-v0.37.2.manifest.json` 897 B sha256 `e1c050ac…`；及各自 `.sha256`）；manifest `commit=af222f4`、`version=kanjia v0.37.2 (af222f4) linux/amd64 go1.26.12`、`in_image_binary=14d07fe4…`；生产镜像内 `/opt/kanjia/kanjiad` sha256 与 `-version` 与 manifest 一致；独立发布二进制与镜像内二进制差 4,288 B（同类已知）。
- **部署前**：生产 v0.37.1（`kanjia:v0.37.1` `sha256:fe1f42759e6d…`，healthy，RestartCount=0）；`deploy_guard.py pre` **0 failures**；备份 `bk-20261226-180117-v0.37.1`（20,971,520 B，restore_ready，age_ms 4116）；baseline counts 5/6/7667/29222/3/34/3。
- **部署**：镜像 tar 上传（两端 sha256 一致 `2ad8bcd0…`）→ `docker load` → 生产 `kanjia:v0.37.2` `sha256:7dccb6ec7d37…`（与 runner 不同属已知）→ 写 `KANJIA_TAG=v0.37.2` → `docker compose up -d --no-build`；启动 `2026-12-26T10:02:36.662Z`（18:02:36 +08:00），running/healthy，RestartCount=0。
- **`deploy_guard.py post`**：10:03Z 与 10:19Z 两次均 **0 failures**（version、binary sha、DB integrity、counts 5/3/34/3 保留、无空库 bootstrap、无新 ERROR、3 路录像镜头 PASS_IDLE、coverage parity PASS、event clip queue pending=0）。
- **观察**（10:02:36Z→10:19:23Z，**16.78 分钟**）：`docker logs --since 10:02:36Z` 119 行；INFO 114 / **WARN 5** / **ERROR 0**；panic 0；HTTP 5xx 0、4xx 1。WARN：`decode: dropped concealment frames` 3（良性）、`auth: validate failed` 1 + `http` 401 1（10:02:42Z `/api/events/stream` 旧令牌 SSE 重连，KJ-R71-002 模式）。升级前（自 05:31:18Z，4h14m）WARN 363 → 观察窗 5。
- **业务健康**：`/api/version` v0.37.2/af222f4；`/api/health` ok；C1/C2 online=true、policy_idle=false、running=true、record_subs=1、reconnects=0；C3/C4/C5 policy_idle=true、online=false、running=false、record_subs=0、reconnects=0；open 告警 0；segments 7697（baseline 7667）、events 29257（29222）；部署后新增 27 段（19/3/5）；近 60 min 67/15/22 段全部 closed；最新已关闭 6/6 ffprobe 可播（HEVC 2560×1440 + opus，16.2–29.1 s）；现场只读拉流 `GET /api/live/camera-1/lens-1?codec=hevc` 读 393,216 B 后断开：HTTP 200、首字节 1.64 s、7.23 s、WARN 0。
- **DB / 资源**：WAL 19,508,232 B（基线 16,990,912）、DB 20,983,808 B（基线 20,598,784）、shm 65,536；磁盘 845 GB 可用（10%）；CPU 99.60%、内存 1.679 GiB / 15.35 GiB（10.94%）、PIDs 185、ffmpeg 3、load 1.47/2.00/1.87；RestartCount 0。
- **清理**：生产删 `/tmp/kanjia-image-v0.37.2.tar`；**未删旧镜像**（保留 `kanjia:v0.37.2` 运行、`kanjia:v0.37.1` 回滚、`kanjia:v0.37.0` 更旧回滚）；`docker system df` Images 13 / 14.63 GB 未变；未用任何 prune。本机删 `runs/r72/release-deploy/release/kanjia-image-v0.37.2.tar`（215,137,280 B）与 `__pycache__`；LAB 容器与临时数据已清理。
- **回滚**：`KANJIA_TAG=v0.37.1 docker compose up -d --no-build`；`kanjia:v0.37.1` 保留；无 schema 变更。

### 3.4 生产截图（BEFORE / AFTER）

- **BEFORE**：`runs/r72/before-prod/`，v0.37.1（`64dadc1`），108/108，2026-12-26T07:36:37Z→07:41:29Z；overflow 0 / body 0 / pageerror 0 / **console 6** / **HTTP 非预期 3**（+ 预期 thumb 404 3）；PNG 108（0 bad/missing/orphan），目录 9,430,437 B；`alerts-open-before.json` open 告警 0；异常全部来自 event 29033 404（KJ-R72-002）。
- **AFTER**：`runs/r72/after-prod/`，v0.37.2（`af222f4`），108/108，2026-12-26T10:28:54Z→10:33:53Z；overflow 0 / body 0 / console 0 / pageerror 0 / HTTP 0；PNG 108，目录 9,287,502 B；泄露扫描 0；`verify-after.json` problems []。
- **对比**：同名集合 108/108；**104/108 sha256 变化，4 未变**（offline 4 张）；`matrix_identical_to_r71=true`；8 条 heading diff 全在 overview（Hero 文案由「3 路镜头有画面，3 路按策略待机」→「N 路有画面，M 路等待目标，3 路按策略待机」/「3 路等待目标，3 路按策略待机」）；field diffs 117；配对 104 对；像素差异 104 张（阈值 8/通道）。
- **AFTER probe 关键断言**：contrast 63/63；overview Hero「3 路等待目标，3 路按策略待机」/ 状态带 picture 0 / idle 3 / standby 3 / recent row 1440 70 px（390 62 / 320 58）；live default active-first true、standby hints 3；export 有缺口文案含「请求范围」「按整段对齐后实际导出」「含 1 处录像缺口」；touch 28×2 全部命中、below44 []；390/320 溢出 0；browser events 0/0/0。
- **ZIP**：`docs/audits/round-72/KANJIA-UI-ROUND-72-v0.37.2.zip`，35,804,947 B，sha256 `72aa815ea1e48844013a280b8e9d41da57a3e81f07ec08ea797d68d57bf6ecea`，434 entries / 424 PNG（108 before + 108 after + 208 配对副本 / 104 对），索引 424 条，`SHA256SUMS` 433 成员；`testzip ok`、`sums_ok True`、`redacted_all True`、`blurred_total 293`、leak hits 0；构建 10:37:19Z；不入库（`.gitignore`）。
- **未运行 / 未验证**：Integration workflow（NOT RUN）；Safari/Firefox 与真实移动设备；屏幕阅读器；真实触摸手势；200% 缩放；CSP 强制模式；`share.html` 生产截图。

## 四、清理与资源

- **生产（只读阶段）**：无生产写入、无生产清理。
- **生产（v0.37.2 部署后）**：删除 `/tmp/kanjia-image-v0.37.2.tar`（215,137,280 B）；未删旧镜像（保留 `kanjia:v0.37.2` / `kanjia:v0.37.1` / `kanjia:v0.37.0`）；`docker system df` Images 13 / 14.63 GB、Build Cache 875 / 10.19 GB（未清理）；未使用 prune；`/vol5` 10%。
- **本机**：`runs/r72/release-deploy/release/kanjia-image-v0.37.2.tar` 已删；删 `__pycache__`；LAB 容器 `kj-r72-lab` 与 `runs/r72/verify-local/data`、`bin` 已删；保留 `runs/r72/` 全部只读探针产物、BEFORE/AFTER 采集目录（各 ~9.3 MB）、`after/compare-summary.json`、ZIP 生成/校验脚本与 `release-deploy/release/` 发布二进制（22,801,136 B + 1,026,336 B），均 gitignored。
- **审计目录**：`docs/audits/round-71/` 已在本轮收尾阶段整体从本地移除（6 个文件，其中 5 个入库文件在 git；截图 ZIP 被 `.gitignore` 忽略、所有者已收到）；保留 `docs/audits/MEDIA-PIPELINE-BASELINE.md` 与 `docs/audits/README.md`。
- **Round 72 目录**：**6 个文件**（3 份 Markdown + 2 份脱敏证据 JSON + 1 个截图 ZIP），≤10；ZIP 不入库。
