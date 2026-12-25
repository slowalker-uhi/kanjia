# 审计登记册 — Round 71

- 生成时间：2026-12-26（Asia/Shanghai）
- 产品版本：v0.37.0（产品 commit `8e9336bb1d4e72bbd573733017fdd1f134d5a3f0`；tag `v0.37.0` → `e2874e2425eb60856606b506dc5b4aa9b58734dd`）；基线/回滚 v0.36.94（`eb85c31d…`）
- 轮次性质：**只读生产日常运转健康审查**。未改源码、未发版、未做生产写入、未跑代码门禁（无改动）。
- 说明：沿用 R53–R70 历史登记册（含 R70 的 13 条）；本轮只新增 KJ-R71-001..004（全部 P3，无代码修改）；未验证项照写 NOT_RUN。
- 证据：`round-71-health-audit.json`（脱敏后 21,916 B；`redact_evidence.py check` leaks {}）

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
| KJ-R61-006 | UI ZIP 缺页 | FIXED | 沿用；R70 ZIP 240 PNG，覆盖 4 视口 × dark/light + BEFORE/交互/配对 |
| KJ-R62-001 | 自动封面 2.5s 延迟 | FIXED（代码）+ PARTIAL（自然样本） | 沿用 |
| KJ-R62-002 / 003 | 候选 PTS / Rust 采用 | FIXED / FIXED+PROD_VERIFIED | 沿用 |
| KJ-R62-004 | 封面 job 目录/TTL/并发 | PARTIAL | 沿用 |
| KJ-R62-005 | 删除保护/竞争/unlink 不可恢复 | FIXED（R63/R64）+ R65 门 | 沿用 |
| KJ-R62-006 | 镜像/备份/临时 tar/日志无界 | FIXED + PROD_VERIFIED | 沿用；R70 生产删 `/tmp/kanjia-image-v0.37.0.tar`（215,126,528 B）与 `kanjia:v0.36.93`，本机删 release tar、verify 二进制、verify/shots 与 `__pycache__` |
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
| KJ-R65-003 | 离线/断流/策略闲置无法区分 | FIXED_CODE + FIXED_LAB；PROD 待观察 | 沿用 |
| KJ-R65-004 | AI_TARGET 前录漏录 | FIXED_CODE | 沿用 |
| KJ-R65-005 | trigger 证据与当前封面分离 | FIXED_CODE + PARTIAL | 沿用 |
| KJ-R65-006 | housekeeping 逻辑删除字节冒充物理释放 | FIXED_CODE | 沿用 |
| KJ-R65-007 | 备份 valid 不等于 restore-ready | FIXED_CODE | 沿用；R70 部署前 guard 备份 `bk-20261225-224246-v0.36.94` restore_ready，age_ms=2,757，窗口 1,800,000 |
| KJ-R65-008 | 原始录像状态/cohort/PTS/证据契约 | FIXED_CODE + LAB PASS | 沿用 |
| KJ-R65-009 | 生产 `record_mode=ai_targets` 下段间空隙多数为策略闲置 | OBSERVED / 待所有者确认 | 沿用；R71 段间空隙符合 `ai_targets` 预期（0 error 段，最新 6 段 ffprobe 可播） |
| KJ-R65-010 | LAB 断源后重连到流恢复需 ~60s | OBSERVING | 沿用；本轮未复核（LAB 类） |
| KJ-R65-011 | 客户端取消请求时 `/api/persons` 返回 500 并打 ERROR | FIXED（d604062，v0.36.94） | 沿用；R71 窗口 ERROR 0（无 `/api/persons` 500） |
| KJ-R65-012 | 事件刚创建时 raw 快照 none，段闭合后 partial | FIXED（aa0704e，v0.36.94） | 沿用；R71 事件 clip 50 条全部 `status=ready` |
| KJ-R65-013 | 事件详情「当前封面」图片 320px 溢出 2px | FIXED（v0.36.89） | 沿用；R70 320px AFTER overflow 0 |
| KJ-R66-001 | 回放页头引用不存在的 `#wsHeadDay` | FIXED（e6e11ea） | 沿用 |
| KJ-R66-002 | 单镜头预览区高度塌陷 | FIXED（e6e11ea） | 沿用 |
| KJ-R66-003 | CI race：`recording_days_test.go` 写全局 `time.Local` | FIXED（46961fe） | 沿用；R70 轮 CI 全 success |
| KJ-R66-004 | `/api/recordings/days` 的 `limit` 越界是夹紧不是 400 | DOCUMENTED | 沿用 |
| KJ-R66-005 | `segment_count` 是与本地自然日有重叠的段数 | DOCUMENTED | 沿用 |
| KJ-R66-006 | 旧回放页日期条连续自然日/可选未来/无段数 | FIXED（v0.36.90） | 沿用 |
| KJ-R66-007 | 回放 UI 验收未接入 integration | FIXED（R67 7e3acc0） | 沿用 |
| KJ-R67-001 | `days` 单独传 lens 返回 scope=lenses | FIXED（4361dbf） | 沿用 |
| KJ-R67-002 | `days` 逐日 SQL 放大 | FIXED（4361dbf） | 沿用 |
| KJ-R67-003 | 回放 UI/事件跳转验收未接入 integration | FIXED（7e3acc0 + bcf6c96） | 沿用 |
| KJ-R67-004 | 前录跳转后事件上下文丢失 | FIXED（6623694） | 沿用 |
| KJ-R67-005 | 镜头名双重编码乱码 | FIXED（36e0212） | 沿用 |
| KJ-R67-006 | 浅色主题 pane 标题对比度 1.03；日期 API 失败清空日期条 | FIXED（8bad10e） | 沿用；R70 浅色主题 108 张 AFTER 复验 |
| KJ-R67-007 | 生产偶发 `GET /api/events/{id}` 404 | OBSERVING（根因未定位） | 沿用；R71 窗口内无 `event detail not found` 诊断，未复现 |
| KJ-R67-008 | 回放游标晚于最后一段时显示「该镜头当天没有录像」 | FIXED（v0.36.92；v0.36.93 时间带秒） | 沿用；R70 回放页重写，交互验收通过 |
| KJ-R67-009 | LAB ai_targets 下 events 实验 3 项失败 | 配置性，非产品缺陷 | 沿用 |
| KJ-R67-010 | 无 HEVC 解码器浏览器显示「读取失败」 | FIXED（v0.36.92）+ LAB 验证 / 生产 NOT_PROD_VERIFIED | 沿用 |
| KJ-R68-001 | 事件详情 404 无诊断/无重试 | FIXED（v0.36.92 5b8ae04/16c4bc9）+ OBSERVING | 沿用 |
| KJ-R68-002 | 回放 live tail 显示「该镜头当天没有录像」，无回到最后一段/刷新 | FIXED（v0.36.92/93） | 沿用 |
| KJ-R68-003 | HEVC pane 显示「读取失败」；直接打开回放页默认画质变 0 | FIXED（v0.36.92） | 沿用 |
| KJ-R68-004 | 部署后 1 条 ERROR：`GET /api/persons` 500（即 KJ-R65-011） | FIXED（d604062） | 沿用 |
| KJ-R68-005 | live tail 时段 HH:MM 显示成同分钟段不可读 | FIXED（v0.36.93 e499b0a） | 沿用 |
| KJ-R68-006 | live tail 验收脚本竞态 | 测试脚本缺陷 / 已修（aafc22b） | 沿用 |
| KJ-R68-007 | event_detail_retry_accept 把列表轮询计进详情请求数 | 测试脚本缺陷 / 已修（09dd8a3 + 5dbea7c） | 沿用 |
| KJ-R68-008 | 生产偶发事件详情 404（R70 未复现） | OBSERVING | 沿用；R71 仍未复现 |
| KJ-R68-009 | 生产告警评估读到过期的段结尾（21 条 WARN） | OBSERVING（P3，生产确认）[存疑] | 沿用；R71 未见同类告警 |
| KJ-R69-001 | 回放尾部把历史日也写成「正在等待新录像」；跨午夜段使历史尾部不可达 | FIXED（v0.36.94） | 沿用；R70 回放页重写保留按日尾部语义（verify 192 页 + 交互通过） |
| KJ-R69-002 | 「刷新新段」无单飞/无结果反馈；隐藏页仍轮询 | FIXED（v0.36.94） | 沿用 |
| KJ-R69-003 | 事件详情 404 诊断跨语句/无采样上限 | FIXED（v0.36.94） | 沿用；开工前诊断字段 `visible_read/visible_write/write_checked/read_tx` 可见 |
| KJ-R69-004 | 客户端取消 `GET /api/persons` 返回 500 并打 ERROR | FIXED（v0.36.94） | 沿用 |
| KJ-R69-005 | 审计证据/截图含内网地址、媒体 token、镜头 ID | FIXED（脱敏脚本） | 沿用；R71 证据 JSON `redact_evidence.py check` leaks {}；审计目录无截图 ZIP（无 UI 变更） |
| KJ-R69-006 | 非录像策略镜头仍反复拨号重连，cs2 中继失败刷 WARN | OBSERVING（P2，生产确认） | 沿用；R71 窗口仅离线相机 C4（L5）重连 210+42+42 条 / 94 min（gen 27、reconnects 27、stalled true、frames 0）；另两路非录像镜头 C3/L4、C5/L6 已连上；未改连接策略（需所有者确认） |
| KJ-R69-007 | README / CHANGELOG / Release 正文未覆盖本轮变更 | FIXED（dca1611） | 沿用；R70 README/CHANGELOG/release notes/feature map 更新（e2874e2 + 3c1fda2） |
| KJ-R69-008 | 事件详情「原始录像」状态在写入中/未知/终态之间跳变 | FIXED（v0.36.94）；自然样本 NOT_RUN | 沿用；R70 事件详情改为抽屉 3 Tab（总览/封面/诊断），verify 通过 |
| KJ-R69-009 | HEVC 能力判定为二态、整页共享 720p 转码开关 | FIXED（v0.36.94）；生产 `unsupported` 态 NOT_PROD_VERIFIED | 沿用 |
| KJ-R70-001 | 设置 → 账号与安全「修改密码」始终失败（400） | FIXED（v0.37.0） | 沿用；R71 窗口无 ERROR/5xx，无回归 |
| KJ-R70-002 | 添加设备 ONVIF 口令框明文显示 | FIXED（v0.37.0） | 沿用 |
| KJ-R70-003 | 设置 → 录像与存储「短片占用」`#sClipInv` 永远停在「正在核实…」 | FIXED（v0.37.0） | 沿用 |
| KJ-R70-004 | 设置页 4 个分区在 390/320 双主题出现 4 px 横向溢出 | FIXED（v0.37.0） | 沿用；本轮无 UI 变更，未重新截图 |
| KJ-R70-005 | 旧 `app.css` 引用 6 个未定义 CSS 变量；浅色主题图表/时间轴不重绘 | FIXED（v0.37.0） | 沿用 |
| KJ-R70-006 | 相机页对非录像/离线镜头请求 `/api/preview` 返回 503，显示破图 | FIXED（v0.37.0） | 沿用；R71 日志无 `/api/preview` 503 |
| KJ-R70-007 | 移动端部分触控目标低于指南 44×44 px | OPEN / DEFERRED（P3） | 沿用；本轮无 UI 变更，未处理 |
| KJ-R70-008 | 回放导出抽屉「跨度」与「有效时长」口径不一致 | OPEN / DEFERRED（P3） | 沿用；未处理 |
| KJ-R70-009 | 新增 `scripts/check_frontend_assets.py` 未接入 gate / CI | OPEN（P3） | 沿用；未处理 |
| KJ-R70-010 | 计划内自重启落在 AFTER 采集窗口 | OBSERVATION（非缺陷） | 沿用；R71 观察到同一次 `scheduled refresh`（15:14:06Z，exit 0、oom false、restarts 1、gap_s 1） |
| KJ-R70-011 | Release 独立二进制与镜像内二进制差 192 B | OBSERVATION | 沿用；本轮未复核（未变） |
| KJ-R70-012 | CSP 仍为 Report-Only；内联主题预初始化触发 report-only 报告 | OBSERVATION | 沿用；本轮未复核（未变） |
| KJ-R70-013 | `share.html` 未采集生产截图 | NOT_RUN | 沿用；本轮未采集 |

## 二、本轮新发现（KJ-R71-001..004）

> 本轮未发现 P0/P1/P2 新缺陷；以下 4 项全部为 P3（日志噪声 / 观察 / 测试流量），无源码修改，未跑门禁。

### KJ-R71-001 — 观看端断开时 `live: ffmpeg output` 打 WARN

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R71-001 |
| 标题 | 观看端断开时 `live: ffmpeg output` 打 WARN（`reason=client`, `err="signal: killed"`） |
| 发现来源 | Round 71 只读生产日志聚合（`docker logs --since 2026-12-25T14:43:55Z --timestamps kanjia`） |
| 环境 | 生产 v0.37.0（`e2874e2`），`kanjia` 容器，5 相机 / 6 镜头 |
| 观察窗口 | 2026-12-25T14:43:55Z → 16:19:10Z（94 min）；WARN 首 15:03:57Z → 末 15:35:48Z |
| 发生频次 | 85 条 / 94 min（5 镜头 × 17 次）；对应 R70 截图会话（15:03–15:20Z）与一次 LAN 浏览器观看（15:33:11Z–15:33:26Z，15.2 s） |
| 预期行为 | 观看端主动断开（`reason=client`）属正常行为，不应记 WARN（或降级为 DEBUG/INFO） |
| 实际行为 | `live: ffmpeg output lens=L* reason=client err="signal: killed"`（msg 空或 HEVC POC 行）以 WARN 输出 |
| 业务影响 | 仅日志噪声；无用户可见故障；可能淹没真实错误 |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | 85 条 WARN，全部 `reason=client err="signal: killed"`；窗口与 R70 截图会话 + 一次 LAN 观看一致；无 5xx/ERROR；`live: session start/end` 85 对 |
| 根因 | `internal/runtime/live.go:238-244`：ffmpeg `Wait()` 返回错误或 stderr 非空即 `Warn`；客户端断开时 kill 观看端 ffmpeg 产生 `signal: killed` 与 HEVC POC stderr 行 |
| 状态 | OPEN（观察；本轮不改代码） |
| 修复或建议 | 后续常规轮次可选优化：`endReason=="client"` 时降级/抑制该 WARN（或仅在非 client 断开时 Warn）；改动小，需回归测试 |
| 验收标准 | 观看端主动断开（`reason=client`）后不再出现 `live: ffmpeg output ... reason=client` 的 WARN；真实 ffmpeg 异常仍保留 WARN；有对应测试 |

### KJ-R71-002 — 计划内重启 / 会话裁剪（maxSessions=20）后旧浏览器令牌 401

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R71-002 |
| 标题 | 计划内重启 / 会话裁剪（`maxSessions=20`）后旧浏览器令牌 401 |
| 发现来源 | Round 71 只读生产日志聚合（`auth: validate failed` + `http 401`） |
| 环境 | 生产 v0.37.0（`e2874e2`） |
| 观察窗口 | 2026-12-25T14:43:55Z → 16:19:10Z；事件 15:14:10Z（1 次）与 15:33:00Z（2 次） |
| 发生频次 | 3 条 `auth: validate failed` + 3 条 HTTP 401（`/api/events/stream` 1、`/api/system/info` 2） |
| 预期行为 | 旧会话/被裁剪令牌访问受保护 API 返回 401，客户端引导重新登录 |
| 实际行为 | 重启前旧截图浏览器令牌（15:14:10Z）与 LAN 浏览器旧令牌（15:33:00Z）各返回 401 `invalid or expired token`；15:33:11Z 重新登录后实时页正常打开 |
| 业务影响 | 旧标签页需重新登录一次；无数据/功能损失 |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | 3× `auth: validate failed`（path=/api/events/stream 1、/api/system/info 2）+ 3× HTTP 401；无 5xx；15:33:11Z 起 5 镜头 live session 正常 |
| 根因 | `internal/auth/service.go:43,395-401`：令牌 DB 持久化、跨重启有效；`maxSessions=20` 每次登录裁剪最旧会话；R70 采集脚本多次登录导致旧浏览器令牌被裁剪 |
| 状态 | OBSERVING（非缺陷，符合设计） |
| 修复或建议 | 无代码改动；如需改善体验可评估前端 401 时统一引导重新登录（当前已触发登录）；文档说明即可 |
| 验收标准 | 401 仅来自旧/被裁剪令牌且无 5xx；新登录后 API 正常（本轮已满足） |

### KJ-R71-003 — 客户端取消 `/api/system/info` 时 `counts err="store: count: context canceled"` 打 WARN

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R71-003 |
| 标题 | 客户端取消 `/api/system/info` 时 `counts err="store: count: context canceled"` 打 WARN |
| 发现来源 | Round 71 只读生产日志聚合 |
| 环境 | 生产 v0.37.0（`e2874e2`） |
| 观察窗口 | 2026-12-25T14:43:55Z → 16:19:10Z；事件 16:11:06Z |
| 发生频次 | 1 条 / 94 min |
| 预期行为 | 客户端主动取消请求（`context.Canceled`）不应记为 WARN |
| 实际行为 | `counts err="store: count: context canceled"` WARN 1 条 |
| 业务影响 | 仅日志噪声 |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | 1 条 16:11:06.837Z；R70 证据中亦见同类 `context canceled` 模式 |
| 根因 | `internal/httpapi/handlers_system.go:135-136` 未忽略 `context.Canceled` 即 `Warn("counts", "err", err)` |
| 状态 | OPEN（观察；本轮不改代码） |
| 修复或建议 | 后续可选：`errors.Is(err, context.Canceled)` 时跳过/降级 |
| 验收标准 | 客户端取消 `/api/system/info` 不再产生 WARN；真实 DB 错误仍 WARN |

### KJ-R71-004 — 3 条 404 来自 R70 验收探针

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R71-004 |
| 标题 | 3 条 404 来自 R70 验收探针（`/api/recordings/lenses`、`/api/share`、`/share/nope`） |
| 发现来源 | Round 71 只读生产日志聚合 |
| 环境 | 生产 v0.37.0（`e2874e2`） |
| 观察窗口 | 2026-12-25T14:47:24Z / 15:02:06Z / 15:02:07Z |
| 发生频次 | 3 条 / 94 min |
| 预期行为 | 不存在路径返回 404；生产正常流量不应触发 |
| 实际行为 | 3 条 404，时间与 R70 验收脚本探针一致 |
| 业务影响 | 无（测试流量） |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | `GET /api/recordings/lenses` 14:47:24Z；`GET /api/share` 15:02:06Z；`GET /share/nope` 15:02:07Z；无其他 4xx/5xx |
| 根因 | R70 验证脚本探测未知端点 |
| 状态 | CLOSED（测试流量，非生产缺陷） |
| 修复或建议 | 无需修复 |
| 验收标准 | 后续窗口无同类 404 |

## 三、本轮验证证据摘要

- **日志聚合**（`docker logs --since 2026-12-25T14:43:55Z`，同容器跨重启保留；首行 14:43:56.201Z，至 16:19:10Z）：1,009 行 —— INFO 615 / **WARN 394** / **ERROR 0** / DEBUG 0；`panic` 0；HTTP 仅 401×3、404×3，**无 5xx**；关键词 `timeout/stuck/busy/corrupt/no space/broken pipe/reset by peer/refused/error` 全部 0。重启后（15:14:07Z 起 588 行）：INFO 342 / WARN 246 / ERROR 0。
- **WARN 归因**（394）：KJ-R69-006 离线相机 C4 重连 294（210 disconnect + 42 no frames + 42 upstream ended）；KJ-R71-001 live 观看端收尾 85；decode concealment 5（良性）；KJ-R71-002 401 3+3；KJ-R71-003 counts 1；KJ-R71-004 404 3（在 http 统计内）。
- **API / 业务**（快照 16:17:37Z，补充查询 16:24:27Z）：16 个 API 全 200（`/api/health`、`/api/version`、`/api/system/info`、`/api/system/disks`、`/api/cameras`、`/api/cameras/health`、`/api/diagnostics/lens-states`、`/api/alerts?open=1`、`/api/storage`、`/api/settings`、`/api/faces/status`、`/api/ai/status`、`/api/events?limit=5`、`/api/maintenance/clips/inventory`、逐镜头 `/api/recordings/days` 与 `/api/recordings/neighbors`）；静态资源 8 项全 200；`/api/health` ok=true、uptime_s=3808、last_restart planned scheduled refresh（gap_s=1）；`/api/version` = v0.37.0 / e2874e2。
- **录像推进**：近 1 h 39 段 / 66.5 MB；近 24 h 1,368 段 / 2.99 GB；最新闭合段 L3 采集时距今 19 s；最新 6 段 ffprobe 全部可播（15.48–18.92 s，大小与 DB 一致）；`ai_targets` 段间空隙为运动触发所致（KJ-R65-009）；`/api/recordings/days` 15 天；L1 近 24 h gaps 0。
- **告警/人脸/AI**：open 告警 1 条 = `camera_offline` C4（L5，沿用，count 3,639，未确认未恢复）；人脸 enabled/ready，persons 3 / faces 33 / usable 33；AI ready，runtime 1.32.0，`infer_fail=0`，pending/in_flight 0，延迟 35–54 ms。
- **DB / 存储**：`quick_check=ok`、`journal_mode=wal`、`foreign_key_check=0`、27 表；`kanjia.db` 19,447,808 B；**`-wal` 93,561,112 B 与 R70 基线一致（无增长）**；counts cameras 5 / lenses 6 / segments 7,156 / events 28,321 / persons 3 / faces 33 / face_labels 3 / alerts 65 / users 1；0 error 段、0 open 段、0 负 bytes；`storage_identity` 首次记录（root = DATA/recordings，btrfs）；clips recoverable 789（部署启动时 +36 = `RecoverPendingClips`，非缺陷）；磁盘 `/vol5` 9%（932G / 82G used / 846G avail），`/vol6` 74%，`/` 25%；data 65G、backups 905M、最近备份 `bk-20261225-224246-v0.36.94`。
- **资源**：`docker stats` CPU 90.70%（单次采样）、内存 1.633 GiB / 15.35 GiB（10.64%）、PIDs 185；容器 `/proc` 第一 argv 精确统计 total 4：`kanjiad` 1（fds 40 / threads 35）、**`ffmpeg` 3**（fds 3 / threads 50）、`ffprobe` 0；宿主机 uptime 26 天 13 h、load 1.45/1.55/1.55、mem available 4,430 MB；无 OOM 记录。
- **GitHub**：`gh run list --limit 10` 全部 success（最新 `51810284995` ci `278b8ce`、`51810174617` ci `d1327d7`、`51808983409` ci `39de182`、`51801948923` ci `3c1fda2`、`51800824102` release `e2874e2`、`51799703763` ci `e2874e2`）；`gh release list` 最新 `v0.37.0`（14:40:38Z）；无新失败/异常发布。
- **未运行 / 未验证**：源码门禁（无改动，NOT RUN）；integration 工作流（NOT RUN）；Safari/Firefox 与真实移动设备；CSP 强制模式；`share.html` 生产截图；生产写入/备份（本轮只读，无写入）。

## 四、清理与资源

- **生产**：本轮无生产写入、无生产清理；未改容器/镜像/配置/数据/备份；`kanjia:v0.37.0`（运行）与 `kanjia:v0.36.94`（回滚）均在；`docker system df` 与 R70 收尾一致（Images 12 / 4 active / 14.13 GB、Containers 4 / 1 active、Volumes 2、Build Cache 875 / 10.19 GB）；`/vol5` 9%、`/vol6` 74%。
- **本机**：`runs/r71/` 为只读探针产物（`audit-initial.md`、`audit-initial.json`、`raw-probe.json` 200,419 B、`extra*.json`、`logs-deploy.txt`、`logs-restart.txt` 等，均 gitignored），保留证据摘要，未删除；未拉取 release 资产或镜像 tar，无新增临时大文件。
- **审计目录**：`docs/audits/round-70/` 已从本地移除（5 个入库文件在 git：`39de182`、`d1327d7`、`278b8ce` 等；截图 ZIP `KANJIA-UI-ROUND-70-v0.37.0.zip` 25,240,502 B 被 `.gitignore` 忽略、所有者已收到，按约定随文件夹移除）；保留 `docs/audits/MEDIA-PIPELINE-BASELINE.md` 与 `docs/audits/README.md`。
- **Round 71 目录**：4 个文件（3 份 Markdown + 1 份证据 JSON），≤10；不生成截图 ZIP（无 UI 变更、无部署，不重复采集）。
