# 审计登记册 — Round 71

- 生成时间：2026-12-26（Asia/Shanghai）；收尾更新：2026-12-26（v0.37.1 发布、部署、观察与 BEFORE/AFTER 截图后）
- 产品版本：**v0.37.1**（tag `v0.37.1` → `64dadc1b24f0b83d8fc66b0f1e70162c12632364`；回填提交 `c794024200e6c73a6a46da43f052102f68a94508`；产品提交 `469292e` / `ad1be3f` / `c41d57e`）；基线/回滚 v0.37.0（`e2874e2`，产品提交 `8e9336b`）
- 轮次性质：只读生产健康审查（v0.37.0）→ 用户确认两项决策 → v0.37.1 修复、发布、飞牛生产部署 → 生产 BEFORE/AFTER 截图。
- 说明：沿用 R53–R70 历史登记册（含 R70 的 13 条）；本轮新增 KJ-R71-001..005（全部 P3）；**KJ-R69-006、KJ-R71-001、KJ-R71-003 已在 v0.37.1 修复**；未验证项照写 NOT_RUN。
- 证据：`round-71-health-audit.json`（只读快照 21,825 B）、`round-71-v0.37.1-evidence.json`（v0.37.1 修复/发布/部署/观察/截图证据）；两者 `redact_evidence.py check` leaks {}。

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
| KJ-R61-006 | UI ZIP 缺页 | FIXED | 沿用；R70 ZIP 240 PNG；R71 ZIP 382 PNG（108 BEFORE + 108 AFTER + 166 配对），覆盖 4 视口 × dark/light |
| KJ-R62-001 | 自动封面 2.5s 延迟 | FIXED（代码）+ PARTIAL（自然样本） | 沿用 |
| KJ-R62-002 / 003 | 候选 PTS / Rust 采用 | FIXED / FIXED+PROD_VERIFIED | 沿用 |
| KJ-R62-004 | 封面 job 目录/TTL/并发 | PARTIAL | 沿用 |
| KJ-R62-005 | 删除保护/竞争/unlink 不可恢复 | FIXED（R63/R64）+ R65 门 | 沿用 |
| KJ-R62-006 | 镜像/备份/临时 tar/日志无界 | FIXED + PROD_VERIFIED | 沿用；R71 生产删 `/tmp/kanjia-image-v0.37.1.tar`（215,130,624 B）与 `kanjia:v0.36.94`，本机删 release tar、4 个 `__pycache__`、`does-not-exist.db` |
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
| KJ-R65-007 | 备份 valid 不等于 restore-ready | FIXED_CODE | 沿用；R70 部署前 guard 备份 `bk-20261225-224246-v0.36.94` restore_ready；**R71 v0.37.1 部署前 guard 备份 `bk-20261226-133005-v0.37.0` restore_ready，age_ms=5822，窗口 1,800,000** |
| KJ-R65-008 | 原始录像状态/cohort/PTS/证据契约 | FIXED_CODE + LAB PASS | 沿用 |
| KJ-R65-009 | 生产 `record_mode=ai_targets` 下段间空隙多数为策略闲置 | OBSERVED / 待所有者确认 | 沿用；R71 段间空隙符合 `ai_targets` 预期（0 error 段；v0.37.1 观察窗最新 6 段 ffprobe 全部可播） |
| KJ-R65-010 | LAB 断源后重连到流恢复需 ~60s | OBSERVING | 沿用；本轮未复核（LAB 类） |
| KJ-R65-011 | 客户端取消请求时 `/api/persons` 返回 500 并打 ERROR | FIXED（d604062，v0.36.94） | 沿用；R71 窗口 ERROR 0 |
| KJ-R65-012 | 事件刚创建时 raw 快照 none，段闭合后 partial | FIXED（aa0704e，v0.36.94） | 沿用；R71 事件 clip 50 条全部 `status=ready` |
| KJ-R65-013 | 事件详情「当前封面」图片 320px 溢出 2px | FIXED（v0.36.89） | 沿用；R70 320px AFTER overflow 0；R71 AFTER 320px overflow 0 |
| KJ-R66-001 | 回放页头引用不存在的 `#wsHeadDay` | FIXED（e6e11ea） | 沿用 |
| KJ-R66-002 | 单镜头预览区高度塌陷 | FIXED（e6e11ea） | 沿用 |
| KJ-R66-003 | CI race：`recording_days_test.go` 写全局 `time.Local` | FIXED（46961fe） | 沿用；R71 CI 全 success |
| KJ-R66-004 | `/api/recordings/days` 的 `limit` 越界是夹紧不是 400 | DOCUMENTED | 沿用 |
| KJ-R66-005 | `segment_count` 是与本地自然日有重叠的段数 | DOCUMENTED | 沿用 |
| KJ-R66-006 | 旧回放页日期条连续自然日/可选未来/无段数 | FIXED（v0.36.90） | 沿用 |
| KJ-R66-007 | 回放 UI 验收未接入 integration | FIXED（R67 7e3acc0） | 沿用 |
| KJ-R67-001 | `days` 单独传 lens 返回 scope=lenses | FIXED（4361dbf） | 沿用 |
| KJ-R67-002 | `days` 逐日 SQL 放大 | FIXED（4361dbf） | 沿用 |
| KJ-R67-003 | 回放 UI/事件跳转验收未接入 integration | FIXED（7e3acc0 + bcf6c96） | 沿用 |
| KJ-R67-004 | 前录跳转后事件上下文丢失 | FIXED（6623694） | 沿用 |
| KJ-R67-005 | 镜头名双重编码乱码 | FIXED（36e0212） | 沿用 |
| KJ-R67-006 | 浅色主题 pane 标题对比度 1.03；日期 API 失败清空日期条 | FIXED（8bad10e） | 沿用；R70 浅色主题 108 张 AFTER 复验；R71 108 张 AFTER 0 异常 |
| KJ-R67-007 | 生产偶发 `GET /api/events/{id}` 404 | OBSERVING（根因未定位） | 沿用；R71 只读窗口内无 `event detail not found` 诊断，未复现 |
| KJ-R67-008 | 回放游标晚于最后一段时显示「该镜头当天没有录像」 | FIXED（v0.36.92；v0.36.93 时间带秒） | 沿用；R70 回放页重写，交互验收通过；R71 AFTER 回放页 0 异常 |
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
| KJ-R69-005 | 审计证据/截图含内网地址、媒体 token、镜头 ID | FIXED（脱敏脚本） | 沿用；R71 两份证据 JSON `redact_evidence.py check` leaks {}；截图 ZIP `leaks 0`、`redacted_all true`、`blurred_total 288` |
| KJ-R69-006 | 非录像策略镜头仍反复拨号重连，cs2 中继失败刷 WARN | **FIXED（v0.37.1，469292e）** | R71 只读窗口仅离线相机 C4（L5）重连 210+42+42 条 / 94 min（gen 27、reconnects 27、stalled true、frames 0）；用户确认「policy_idle 镜头停止拨号」→ `469292e`：`internal/runtime/policy_idle.go`（`cameraPolicyIdle`）、idle run 只注册 opener、`camera_offline` 跳过并 resolve、`MediaHealth.PolicyIdle`；`c41d57e` 前端中性「按策略待机」。生产 v0.37.1 观察 17.6 min：重连 WARN 0、open 告警 0、C3/C4/C5 `policy_idle=true`/`running=false`/`reconnects=0`；Go 测试 4+1 条 |
| KJ-R69-007 | README / CHANGELOG / Release 正文未覆盖本轮变更 | FIXED（dca1611） | 沿用；R71 v0.37.1 的 `docs/release-notes-v0.37.1.md`/CHANGELOG/README/ui-feature-map 已更新（`64dadc1` + `c794024`），Release 正文已同步 |
| KJ-R69-008 | 事件详情「原始录像」状态在写入中/未知/终态之间跳变 | FIXED（v0.36.94）；自然样本 NOT_RUN | 沿用；R70 事件详情改为抽屉 3 Tab，verify 通过 |
| KJ-R69-009 | HEVC 能力判定为二态、整页共享 720p 转码开关 | FIXED（v0.36.94）；生产 `unsupported` 态 NOT_PROD_VERIFIED | 沿用 |
| KJ-R70-001 | 设置 → 账号与安全「修改密码」始终失败（400） | FIXED（v0.37.0） | 沿用；R71 只读窗口与 v0.37.1 观察窗口 ERROR 0/5xx 0，无回归 |
| KJ-R70-002 | 添加设备 ONVIF 口令框明文显示 | FIXED（v0.37.0） | 沿用 |
| KJ-R70-003 | 设置 → 录像与存储「短片占用」`#sClipInv` 永远停在「正在核实…」 | FIXED（v0.37.0） | 沿用 |
| KJ-R70-004 | 设置页 4 个分区在 390/320 双主题出现 4 px 横向溢出 | FIXED（v0.37.0） | 沿用；R71 v0.37.1 AFTER 108 张 0 overflow（含 390/320 双主题） |
| KJ-R70-005 | 旧 `app.css` 引用 6 个未定义 CSS 变量；浅色主题图表/时间轴不重绘 | FIXED（v0.37.0） | 沿用 |
| KJ-R70-006 | 相机页对非录像/离线镜头请求 `/api/preview` 返回 503，显示破图 | FIXED（v0.37.0） | 沿用；R71 日志无 `/api/preview` 503 |
| KJ-R70-007 | 移动端部分触控目标低于指南 44×44 px | OPEN / DEFERRED（P3） | 沿用；v0.37.1 未处理（本轮 UI 改动只涉及待机状态显示） |
| KJ-R70-008 | 回放导出抽屉「跨度」与「有效时长」口径不一致 | OPEN / DEFERRED（P3） | 沿用；未处理 |
| KJ-R70-009 | 新增 `scripts/check_frontend_assets.py` 未接入 gate / CI | OPEN（P3） | 沿用；未处理 |
| KJ-R70-010 | 计划内自重启落在 AFTER 采集窗口 | OBSERVATION（非缺陷） | 沿用；R71 观察到同一次 `scheduled refresh`（15:14:06Z，exit 0、oom false、restarts 1、gap_s 1）；v0.37.1 首次启动为升级启动（RestartCount=0） |
| KJ-R70-011 | Release 独立二进制与镜像内二进制差 192 B | OBSERVATION | **更新**：v0.37.1 独立发布二进制与镜像内二进制差 **4,288 B**（22,780,656 vs 22,776,368 B；R70 为 192 B，同类已知差异：独立构建 vs 镜像构建）；生产按 manifest `in_image_binary`（`d1b35c75…`）校验通过，非故障 |
| KJ-R70-012 | CSP 仍为 Report-Only；内联主题预初始化触发 report-only 报告 | OBSERVATION | 沿用；本轮未复核（未变） |
| KJ-R70-013 | `share.html` 未采集生产截图 | NOT_RUN | 沿用；v0.37.1 轮未采集 |

## 二、本轮新发现（KJ-R71-001..005）

> 本轮未发现 P0/P1/P2 新缺陷；5 项全部为 P3。KJ-R71-001 / KJ-R71-003 已在 v0.37.1 修复（`ad1be3f`）；KJ-R71-002 / 004 非缺陷；KJ-R71-005 为预存 node 测试失败，未修。

### KJ-R71-001 — 观看端断开时 `live: ffmpeg output` 打 WARN

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R71-001 |
| 标题 | 观看端断开时 `live: ffmpeg output` 打 WARN（`reason=client`, `err="signal: killed"`） |
| 发现来源 | Round 71 只读生产日志聚合（`docker logs --since 2026-12-25T14:43:55Z --timestamps kanjia`） |
| 环境 | 生产 v0.37.0（`e2874e2`），`kanjia` 容器，5 相机 / 6 镜头；修复后生产 v0.37.1（`64dadc1`） |
| 观察窗口 | 2026-12-25T14:43:55Z → 16:19:10Z（94 min）；WARN 首 15:03:57Z → 末 15:35:48Z |
| 发生频次 | 85 条 / 94 min（5 镜头 × 17 次）；对应 R70 截图会话（15:03–15:20Z）与一次 LAN 浏览器观看（15:33:11Z–15:33:26Z，15.2 s） |
| 预期行为 | 观看端主动断开（`reason=client`）属正常行为，不应记 WARN（或降级为 DEBUG/INFO） |
| 实际行为 | v0.37.0：`live: ffmpeg output lens=L* reason=client err="signal: killed"`（msg 空或 HEVC POC 行）以 WARN 输出 |
| 业务影响 | 仅日志噪声；无用户可见故障；可能淹没真实错误 |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | v0.37.0 只读窗口 85 条 WARN，全部 `reason=client err="signal: killed"`；`live: session start/end` 85 对；无 5xx/ERROR。v0.37.1 观察 17.6 min：该 WARN 0 条；现场只读拉流 `GET /api/live/camera-1/lens-1?codec=hevc`（读 458,752 B 后断开）：HTTP 200、首字节 2.05 s，`live: session start` INFO → `live: session end reason=client dur_ms=7524` INFO，无 WARN |
| 根因 | `internal/runtime/live.go:238-244`：ffmpeg `Wait()` 返回错误或 stderr 非空即 `Warn`；客户端断开时 kill 观看端 ffmpeg 产生 `signal: killed` 与 HEVC POC stderr 行 |
| 状态 | **FIXED（v0.37.1，`ad1be3f`）** |
| 修复或建议 | `liveOutputIsWarn()`：`endReason=="client"` 降为 Debug，其它保持 Warn；`live: session end` Info 不变；测试 `internal/runtime/live_end_test.go` `TestLiveOutputWarnsExceptOnClientDisconnect` |
| 验收标准 | 已满足：观看端主动断开（`reason=client`）后不再出现该 WARN（生产观察 85→0，现场拉流 0 条）；真实 ffmpeg 异常仍保留 WARN（单测覆盖） |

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
| 验收标准 | 401 仅来自旧/被裁剪令牌且无 5xx；新登录后 API 正常（已满足） |

### KJ-R71-003 — 客户端取消 `/api/system/info` 时 `counts err="store: count: context canceled"` 打 WARN

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R71-003 |
| 标题 | 客户端取消 `/api/system/info` 时 `counts err="store: count: context canceled"` 打 WARN |
| 发现来源 | Round 71 只读生产日志聚合 |
| 环境 | 生产 v0.37.0（`e2874e2`）；修复后生产 v0.37.1（`64dadc1`） |
| 观察窗口 | 2026-12-25T14:43:55Z → 16:19:10Z；事件 16:11:06Z |
| 发生频次 | 1 条 / 94 min |
| 预期行为 | 客户端主动取消请求（`context.Canceled`）不应记为 WARN |
| 实际行为 | v0.37.0：`counts err="store: count: context canceled"` WARN 1 条 |
| 业务影响 | 仅日志噪声 |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据（脱敏） | v0.37.0：1 条 16:11:06.837Z；R70 证据中亦见同类 `context canceled` 模式。v0.37.1 观察 17.6 min：`counts ... context canceled` WARN 0 条（`counts_context_canceled_any=0`） |
| 根因 | `internal/httpapi/handlers_system.go:135-136` 未忽略 `context.Canceled` 即 `Warn("counts", "err", err)` |
| 状态 | **FIXED（v0.37.1，`ad1be3f`）** |
| 修复或建议 | counts 错误为 `context.Canceled`（或请求 ctx 已取消）→ Debug，其它保持 Warn；测试 `internal/httpapi/handlers_system_counts_test.go` `TestSystemInfoCountsCanceledIsNotWarned` |
| 验收标准 | 已满足：客户端取消 `/api/system/info` 不再产生 WARN（生产观察 1→0）；真实 DB 错误仍 WARN（单测覆盖） |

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
| 验收标准 | 后续窗口无同类 404（v0.37.1 观察窗口 HTTP 4xx 0） |

### KJ-R71-005 — `scripts/testing/theme_test.mjs` 在当前树失败（`selector :root missing`）

| 字段 | 内容 |
| --- | --- |
| ID | KJ-R71-005 |
| 标题 | `scripts/testing/theme_test.mjs` 在当前树失败（`selector :root missing`） |
| 发现来源 | v0.37.1 修复轮本地 node 测试（`node --test scripts/testing/theme_test.mjs`） |
| 环境 | 本地开发树（v0.37.1，`c41d57e` 之后）；`node` v26.15.1；`internal/web/dist/assets/css/tokens.css` 自 v0.37.0 设计系统重建后的格式 |
| 观察窗口 | 2026-12-26（本地一次性运行；v0.37.0 起即存在，不属 v0.37.1 补丁） |
| 发生频次 | 稳定复现：5 项中 4 pass / 1 fail（`both themes define the canvas/timeline palette`，`AssertionError: selector :root missing`，`scripts/testing/theme_test.mjs:21/30`） |
| 预期行为 | `theme_test.mjs` 全部通过；node 测试作为前端回归门禁的一部分在 CI 中运行 |
| 实际行为 | 测试 `block()` 用 `css.indexOf(selector + "{")` 查 `:root{`，而 `tokens.css` 写 `:root {`（带空格），`at < 0` → 断言失败 |
| 业务影响 | 无运行时影响；测试门禁失真（红着的测试容易被忽略）；node 测试（`lensstate_test.mjs`、`theme_test.mjs`）未接入 `gate.sh` / `ci.yml`，CI 未发现 |
| 严重度 | P3 |
| 证据等级 | 本地复现确认（源码一致） |
| 证据（脱敏） | `node --test scripts/testing/theme_test.mjs`：tests 5 / pass 4 / fail 1；`AssertionError [ERR_ASSERTION]: selector :root missing at block (theme_test.mjs:21:10)`；`tokens.css` 第 10 行 `:root {`；`node --test scripts/testing/lensstate_test.mjs` 55 pass |
| 根因 | `scripts/testing/theme_test.mjs` 的 `block()` 不兼容选择器与 `{` 之间的空白；v0.37.0 重建 `tokens.css` 后格式为 `:root {`；`ad1be3f` / `c41d57e` 未触碰该测试与 `tokens.css` |
| 状态 | OPEN / OBSERVING（未修；不阻塞 v0.37.1） |
| 修复或建议 | 修 `block()` 兼容选择器与 `{` 之间空白（或统一 `tokens.css` 格式）；把 `node --test scripts/testing/lensstate_test.mjs scripts/testing/theme_test.mjs` 接入 `scripts/gate.sh` 与 `.github/workflows/ci.yml`（与 KJ-R70-009 同批） |
| 验收标准 | `node --test scripts/testing/theme_test.mjs` 5/5 pass；`node --test scripts/testing/lensstate_test.mjs` 55 pass；两者在 CI 的 `ci` 工作流中运行并变绿 |

## 三、本轮验证证据摘要

### 3.1 只读健康审查（v0.37.0，2026-12-25）

- **日志聚合**（`docker logs --since 2026-12-25T14:43:55Z`，同容器跨重启保留；至 16:19:10Z）：1,009 行 —— INFO 615 / **WARN 394** / **ERROR 0**；`panic` 0；HTTP 仅 401×3、404×3，**无 5xx**；关键词 `timeout/stuck/busy/corrupt/no space/broken pipe/reset by peer/refused/error` 全部 0。重启后（15:14:07Z 起 588 行）：INFO 342 / WARN 246 / ERROR 0。
- **WARN 归因**（394）：KJ-R69-006 离线相机 C4 重连 294（210 disconnect + 42 no frames + 42 upstream ended）；KJ-R71-001 live 观看端收尾 85；decode concealment 5（良性）；KJ-R71-002 401 3+3；KJ-R71-003 counts 1；KJ-R71-004 404 3。
- **API / 业务**（快照 16:17:37Z，补充查询 16:24:27Z）：16 个 API 全 200；静态资源 8 项全 200；`/api/health` ok=true、uptime_s=3808、last_restart planned；`/api/version` = v0.37.0 / e2874e2；5 相机 / 6 镜头，C4 离线；录像 3 路推进；人脸 persons 3 / faces 33 / usable 33；AI ready、`infer_fail=0`。
- **DB / 存储**：`quick_check=ok`、`journal_mode=wal`、`foreign_key_check=0`、27 表；`kanjia.db` 19,447,808 B；**`-wal` 93,561,112 B 与 R70 基线一致**；counts cameras 5 / lenses 6 / segments 7,156 / events 28,321 / persons 3 / faces 33 / face_labels 3 / alerts 65 / users 1；0 error 段、0 open 段；磁盘 `/vol5` 9%、`/vol6` 74%、`/` 25%。
- **资源**：内存 1.633 GiB / 15.35 GiB、PIDs 185、CPU 90.70%（单次采样）；`kanjiad` 1 + `ffmpeg` 3 + `ffprobe` 0；无 OOM。
- **GitHub**：`gh run list --limit 10` 全部 success；最新 Release `v0.37.0`。
- **未运行 / 未验证（只读阶段）**：源码门禁（无改动，NOT RUN）；integration 工作流；Safari/Firefox 与真实移动设备；CSP 强制模式；`share.html` 生产截图。

### 3.2 v0.37.1 修复与门禁（2026-12-26）

- **产品提交**：`469292e`（KJ-R69-006 停止拨号）、`ad1be3f`（KJ-R71-001 + KJ-R71-003 日志降噪）、`c41d57e`（前端 standby + `MediaHealth.PolicyIdle`）。
- **测试**：7 个 Go 行为回归（`policy_idle_test.go` 4、`live_end_test.go` 1、`handlers_system_counts_test.go` 1、`lens_detect_reload_test.go` 1）+ `media_health_policy_idle_test.go`（`TestMediaHealthReportsPolicyIdle`）；`lensstate_test.mjs` 55 pass（新增 5 条 standby）；`theme_test.mjs` 4 pass / 1 fail（KJ-R71-005）。
- **本地门禁**：`go build ./...`、`go vet`、全量 `go test`、`go test -race`、`check_js_syntax.py`、`check_js_imports.py`、`check_frontend_assets.py`、`check_encoding.py`、`check_secrets.py --staged` 均通过。
- **CI**：`51897688133`（`ad1be3f`）success、`51899835490`（`c41d57e`）success、`51901620889`（`64dadc1`）success、`51903698906`（`c794024`）success；`469292e` 无单独 ci run（与 `ad1be3f` 同一分钟推送）。

### 3.3 发布、部署与观察（v0.37.1）

- **Release**：tag `v0.37.1` → `64dadc1`；run `51902619631` success，publishedAt `2026-12-26T05:28:00Z`；7 资产（`kanjiad-linux-amd64` 22,780,656 B sha256 `a6e9d488…`；`kanjia-media-core-linux-amd64` 1,026,336 B sha256 `da464fcb…`；`kanjia-image-v0.37.1.tar` 215,130,624 B sha256 `4facbefe…`；`kanjia-image-v0.37.1.manifest.json` 897 B sha256 `fdb99901…`；及各自 `.sha256`）；manifest `commit=64dadc1`、`version=kanjia v0.37.1 (64dadc1) linux/amd64 go1.26.12`、`in_image_binary=d1b35c75…`；生产镜像内 `/opt/kanjia/kanjiad` sha256 与 `-version` 与 manifest 一致；GitHub Release 正文已用回填后的 release notes 同步。
- **部署前**：生产 v0.37.0（`kanjia:v0.37.0` `sha256:c6022e7f24cc…`，healthy，RestartCount=1；基线 05:29:36Z：open 告警 1（camera-4 `camera_offline`，count 5210），C3/C4/C5 无 `policy_idle` 字段且 online=true，WARN 2512，ERROR 0，WAL 93,561,112 B）。
- **`deploy_guard.py pre`**：0 failures；备份 `bk-20261226-133005-v0.37.0`（`94e83b2f…`，20,471,808 B，restore_ready，age_ms 5822）；baseline 本机 `runs/r71/release-deploy/deploy-baseline.json`。
- **部署**：镜像 tar 上传 `/tmp/kanjia-image-v0.37.1.tar`（两端 sha256 一致 `4facbefe…`）→ `docker load` → 生产 image id `sha256:fe1f42759e6d86bdf08b2e98e72ba7c68b927dd441a7ff6d9578c5978f1a2c12`（与 runner 不同属已知）→ 备份 `.env`/`docker-compose.yml` 写 `KANJIA_TAG=v0.37.1` → `docker compose up -d --no-build`；启动 `2026-12-26T05:31:18.054978059Z`（13:31:18 +08:00），running/healthy，RestartCount=0。
- **`deploy_guard.py post --expect-version v0.37.1`**：首次（05:33Z）与观察末（05:44Z）均 **0 failures**（version、binary sha、DB integrity、counts 5/3/34/3 保留、无空库 bootstrap、无新 ERROR、3 路录像镜头 PASS_IDLE、coverage parity PASS、event clip queue pending=0）。
- **观察**（05:31:18Z→05:48:52Z，17.6 分钟）：`docker logs --since 05:31:18Z` 68 行；INFO 64 / **WARN 4** / **ERROR 0**；panic 0；HTTP 5xx 0、4xx 0。WARN 指纹前后：`miss: lens disconnected` 1722→0；`no frames since connect, forcing reconnect` 344→0；`upstream ended ... produced no frames` 344→0；`live: ffmpeg output reason=client` WARN 85→0（DEBUG）；`counts ... context canceled` WARN 1→0；`decode: dropped concealment frames` 3→3（良性）；`decode: queue full, waiting for a keyframe` 2→1（良性）。
- **业务健康**：`/api/version` v0.37.1/64dadc1；`/api/health` ok；`/api/cameras/health` C1/C2 online=true、policy_idle=false、running=true、record_subs=1、reconnects=0；**C3/C4/C5 policy_idle=true、online=false、running=false、record_subs=0、reconnects=0**；`/api/alerts?open=1` **0**（C4 `camera_offline` resolved）；`lens-states` C3/C4/C5=`policy_idle`/`record_off`，录像镜头 `stream_available`/`idle_by_mode`（ai_targets）；`/api/system/info` live C1/C2 running=true、C3/C4/C5 running=false；`camera-2/lens-1` 窗口内新增 9 段；最新 2 段/路×3 路共 6 段 ffprobe 全部可播（HEVC 2560×1440 + opus，15.6–20.1 s，1.44–2.94 MB）；只读实时预览 `GET /api/live/camera-1/lens-1?codec=hevc` 读 458,752 B 后断开：HTTP 200、首字节 2.05 s，`live: session start` INFO → `live: session end reason=client dur_ms=7524` INFO、无 WARN；WAL 93,561,112 B 未变；DB 20,471,808 B（前 19,447,808）；磁盘 845 GB 可用（9%）；CPU 61.5%、内存 1.584 GiB；ffmpeg 3；RestartCount 0；段数 7482→7485→7484 为保留清理（2 条 `retention removed segments`）。
- **清理**：生产删 `/tmp/kanjia-image-v0.37.1.tar` 与旧镜像 `kanjia:v0.36.94`；保留运行 `kanjia:v0.37.1` 与回滚 `kanjia:v0.37.0`；Images 12 / 14.13 GB（前 13 / 14.63 GB）；本机删 `runs/r71/release-deploy/release/kanjia-image-v0.37.1.tar`、4 个 `__pycache__`、`does-not-exist.db`。

### 3.4 生产截图（BEFORE / AFTER）

- **BEFORE**：`runs/r71/before-prod/`，v0.37.0（`e2874e2`），108/108，2026-12-26T04:12:30Z→04:17:26Z，0 overflow/console/pageerror/HTTP；`alerts-open-before.json`：1 条 open `camera_offline` camera-4（first 2026-12-24T09:56:12Z，count 5066 @04:17:38Z）。
- **AFTER**：`runs/r71/after-prod/`，v0.37.1（`64dadc1`），108/108，2026-12-26T05:51:17Z→05:56:14Z，0 异常（overflow/body/console/pageerror/HTTP 全 0），PNG 校验通过、泄露扫描 0。
- **UI 确认**：总览 Hero「全部健康」/「3 路镜头有画面，3 路按策略待机」、3 张待机镜头卡、0 离线；`settings-ops`「3 台按策略待机（非故障）」+ 6 个待机徽章、0 离线徽章；`/api/cameras/health` `policy_idle` true×3；open 告警 0（BEFORE 1）。
- **对比**：83/108 sha256 变化（25 未变）；overview 与 settings-ops 为 v0.37.1 standby UI 变化，其余为数据漂移/亚像素/会话时间差异（`runs/r71/after/compare-summary.json`）。
- **ZIP**：`docs/audits/round-71/KANJIA-UI-ROUND-71-v0.37.1.zip`，33,582,017 B，sha256 `6118e7c9418af6e5091c884be1f8245d8782f5e05c22b1814b019001d868137e`，392 entries / 382 PNG（108 before + 108 after + 166 pair copies），`testzip None`、`sums_ok True`、`redacted_all True`、`blurred_total 288`、leak hits 0。
- **未运行 / 未验证**：Integration workflow（NOT RUN）；Safari/Firefox 与真实移动设备；CSP 强制模式；`share.html` 生产截图；node 测试在 CI 中运行。

## 四、清理与资源

- **生产（只读阶段）**：无生产写入、无生产清理。
- **生产（v0.37.1 部署后）**：删除 `/tmp/kanjia-image-v0.37.1.tar`（215,130,624 B）与旧镜像 `kanjia:v0.36.94`（`docker rmi`）；保留 `kanjia:v0.37.1`（运行）与 `kanjia:v0.37.0`（回滚）；`docker system df` Images 12 / 14.13 GB（前 13 / 14.63 GB）、Containers 4 / 1 active、Volumes 2、Build Cache 875 / 10.19 GB；未使用 prune；`/vol5` 9%。
- **本机**：`runs/r71/release-deploy/release/kanjia-image-v0.37.1.tar` 已删；删 4 个 `__pycache__` 与 0 B `does-not-exist.db`；保留 `runs/r71/` 的只读探针产物、BEFORE/AFTER 采集目录（各 ~9.4 MB）、`after/compare-summary.json`、ZIP 生成脚本与 `release-deploy/release/` 发布二进制（22,780,656 B + 1,026,336 B），均 gitignored。
- **审计目录**：`docs/audits/round-70/` 已从本地移除（5 个入库文件在 git；截图 ZIP 被 `.gitignore` 忽略、所有者已收到）；保留 `docs/audits/MEDIA-PIPELINE-BASELINE.md` 与 `docs/audits/README.md`。
- **Round 71 目录**：**6 个文件**（3 份 Markdown + 2 份脱敏证据 JSON + 1 个截图 ZIP），≤10；ZIP 不入库。
