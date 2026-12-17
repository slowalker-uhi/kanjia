# Round 37 审计登记册（AUDIT-ROUND-37）

- 轮次：Round 37（最高原始画质录像、真实码流核验与可信存储统计）
- 生产版本：v0.36.46（fe14c8e6aa175ebc5ec8761bcab503d72302bc95）
- 观察时间：2026-12-17 06:59Z（部署前 W0）至 17:5xZ（收尾）；时区 UTC（Asia/Shanghai = UTC+8）
- 证据等级：生产确认 / 复现确认 / 源码推断 / 可疑现象 / 未验证
- 状态词表：SOURCE_FINDING / REPRODUCED / CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED / OBSERVING / NOT_RUN / PARTIAL / BLOCKED / NOT_REPRODUCED

## 一、本轮新发现（KJ-R37-001..006）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复/建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R37-001 | 录像取流档位被全镜头最小 quality 拉低 | 源码审阅 + W0 数据 | 生产 + LAB | 2026-12-17 06:59Z 起 | 持续 | 录像镜头请求设备最高原生档位；预览/未录像镜头不得影响录像镜头 | `startCamera` 对**所有**镜头（含未录像/仅预览）取 `min(Quality)`；三路录像镜头长期低档 | 录像长期 640×360/864×480 低码率 | P1 | 源码推断 + 复现确认（LAB） | runtime.go:614–626；LAB 高/低源对照 | `quality := min(lens.Quality)` 未区分是否录像 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | 改为按镜头质量计划：有录像镜头的设备优先请求最高档，预览/未录像镜头才用预览档；`cameraQualityPlan` 日志 `record quality plan` | 三路录像 `requested=3`、`record_quality=verified_max`、实际 2560×1440（生产 08:57Z 已验证） |
| KJ-R37-002 | MISS 引擎 hd→videoquality 2 导致原生低画质 | W0 生产数据 + 源码 | 生产 + LAB | 2026-12-17 06:59Z 起；历史 2026-12-07→12-17 | 持续（自 2026-12-08 v0.31.0） | 最高档位用设备支持的最高 videoquality；未知型号显式标未验证 | `hd` 对 chuangmi.camera.039a01、isa.camera.hlmax 映射 `videoquality=2`（miotlib 用 3）；空地址/低带宽强制 sd | 生产日写入由 3.4–4.3 GB/路降至 ~1.7 GB/路 | P1 | 生产确认（DB 历史 + ffprobe） + 源码 | db-history.json：12-07 2560×1440 111 段/天；12-09 起 640×360/864×480；client.go:165–218 | 历史默认映射与 miotlib 不一致，切 MISS 引擎后暴露 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | 新增 `MaxQualityForModel`（039a01/hlmax/C200/C300/C300v2 → 3 verified，039a01/hlmax 基准 2560×1440；未知 → 2 未验证）；显式 "3" 直通 `StartMedia` | 生产三路录像 `videoquality=3`，新段 2560×1440 HEVC 19.9–28.5 MB/300 s |
| KJ-R37-003 | RTSP 原始源无法证明最高档 / 画质状态不透明 | 源码 + W0 | 生产 + LAB | 2026-12-17 | 持续 | 用户可见录像是否达到设备最高原生档位、来源与原因 | 相机页只有画质下拉（录像/预览含义混用）；RTSP 未验证也无状态 | 用户无法判断“录像为什么小” | P1 | 源码推断 + 复现确认（LAB） | cameras.js 质量下拉；rtspsource.go:93–110 原样拷贝 | 缺少每镜头录像画质状态模型与前端展示 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | `record_quality.go`（off/starting/native_unverified/verified_max/not_max + 原因）；相机页画质行 + 画质说明弹窗（RTSP 可直达编辑地址）；录像档位与预览档位解耦（LAB：预览转 480p 后下一段仍 1920×1080） | 相机页显示真实状态与媒体；RTSP/未知型号显示“原始源（最高未验证）” |
| KJ-R37-004 | 24 小时存储统计口径失真（整段重复计/无覆盖/无在写/无错误态） | 源码 + W0 | 生产 + LAB | 2026-12-17 | 持续 | 24h 字节可解释：窗口裁剪/估计、有效覆盖、缺口、在写段单列、查询失败可区分 | 与 24h 相交的段按整文件字节相加；无覆盖时长/码率/分布/在写段；查询失败显示 0/数据不足 | 用户误判存储与画质；无法解释 4.31 GB | P1 | 源码推断 + 复现确认（LAB） | storage.go:110–162；settings.js:286–298 | 统计只做整段求和 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | `storage.go`：`bytes_24h_estimate`（跨窗口按时长分摊）、`stats_error`、`coverage_ms_24h`（并集裁剪）、`gap_ms_24h`、`bitrate_kbps`、`open`、`distribution`、`quality`；前端 24h 已闭合卡 + 每镜头卡 | LAB 36/36 存储断言通过；生产 `stats_error=null`，estimate ≤ bytes_24h |
| KJ-R37-005 | 高码率下预录缓存/写入瓶颈未证 | 源码推断（本轮限制） | LAB | 2026-12-17 | 未触发 | 原生高码率 + AI 目标/长 GOP 下预录完整、不丢帧 | 本轮 LAB 源最高 ~3 Mbps（实际录像 0.5–0.7 Mbps），16 MiB 缓存未见短缺；生产 AI 目标模式高码率长 GOP 未压测 | 未来更高码率设备可能预录不足 | P2 | 未验证（PARTIAL） | recorder.go 预录上限；LAB 统计 | 未发现新瓶颈；缺少高码率实测 | PARTIAL / OBSERVING | 按实测码率/最大 GOP/前录+确认余量评估缓存；不足时页面显示“可用前录不足”；不得为通过预录降低录像画质 | 在真实高码率设备或 LAB 8 Mbps 长 GOP 场景验证预录覆盖与内存上限 |
| KJ-R37-006 | 部署后非本轮脚本发起的 record_mode 变更（continuous→ai_targets） | 生产巡检（audit id 2800） | 生产 | 2026-12-17T08:49:08.525Z → 08:57:00Z | 1 次 | 用户原连续录像模式保持不变 | 部署后 4 秒被改成 ai_targets；3 路录像约 8 分钟无连续写入；来源会话未确认（审计 IP 与 NAT 后本机登录相同，无法区分） | 约 8 分钟录像空窗（无目标） | P1 | 生产确认（审计+日志+录像器状态） | audit id 2800 ts 1797497348525 changed record_mode [continuous, ai_targets] actor admin；容器日志 “restarting to apply changes reason=settings changed”；08:57:16Z 恢复后 3 路 open 2560×1440 | 未定位（本轮脚本均只读；可能是外部会话/浏览器操作，待查） | OBSERVING | 08:57:00Z 管理员接口恢复 continuous 并验证 2560×1440 写入；保留审计记录；后续观察是否再发生 | 连续 24h 不再出现非授权 settings.update；如复现可追到会话/操作者 |

## 二、R35/R36 证据修正与遗留（按 Round 37 提示 §2 复核）

- R35 生产预录实测为 **3934.86 ms / 3935.86 ms**（比 5 s 少约 1.06 s），此前“达标”的判定阈值 3500 ms 过松 → KJ-R35-001 的时长精度问题保留，由 R36 每镜头规则与锚点修正后实测 ≥ 配置前录（8950 / 6941 / 5935 ms，R36 LAB）覆盖；本登记册不改写历史证据，只注明修正。
- R35 Phase A 的 person 3 / vehicle 4 / pet 2 事件数**不能证明每类独立开新段**（可能共享段）；Phase B（classes=[person]）出现 pet 2 / person 1 事件但所有 recorders open=false、无新段，是否历史事件/跨窗或新确认未定 → 保留为未决（R36 LAB 已用“禁用类被检测但不开录像器/无新段”单独验证）。
- R35 运动门控下的正常运动负例当时未独立验证（首轮为验证模型关闭了运动门控）；R36 LAB 的 A1（motion 事件触发但无目标）与 A2（运动门控开启下 person 8/15 通过）已补充验证。
- R35 生产 trial 实际 enable→restore 约 11 秒（脚本约 21 秒；时间线仅 0/4.2 s 采样），“35 秒夜间窗口”表述不准确；`other_modes` 仅 3 个镜头不能证明 5 个镜头都未变 → 本报告不再引用该表述。
- R35 版本对账：独立二进制 SHA 561fe90b 与 manifest `in_image_binary` d79e54c4 可以合法不同；本轮起分别报告独立二进制、镜像内二进制、生产实测二进制三项原始 SHA。
- R35 证据 JSON 的脱敏曾把小数破坏为 `0.camera-x` 并产生乱码；本轮 `build_evidence.py` 采用结构化脱敏（保持数字/时间戳/枚举类型），并用正则复核 0 命中。

## 三、历史登记册延续（状态表）

| ID | 标题 | 当前状态 | 本轮处理 | 备注 |
|---|---|---|---|---|
| KJ-R35-001 | 多 GOP 预录环 / 首见锚定 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 + 本轮复测 | R37 生产 2560×1440 连续录像；前录精度在 R36 按镜头规则下已实测覆盖 |
| KJ-R35-002 | 等待起始帧不丢布防、迟到通知不复活 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 未触碰 |
| KJ-R35-003 | AI 健康原因/回退滞回 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 未触碰 |
| KJ-R35-004 | 运动门控静态在场复检 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 未触碰 |
| KJ-R35-005 | 模式感知告警 / 统一状态词 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 本轮新增 `record_quality` 与存储状态，不改告警逻辑 |
| KJ-R35-006 | 设置页规则可见/相机页刷新 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 + 本轮扩展 | 设置页 24h 卡/每镜头卡、相机页画质行 + 5 秒刷新 |
| KJ-R35-007 | 事件原始录像与切片状态 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 未触碰 |
| KJ-R35-008 | BEFORE m320 事件详情瞬时 404 | NOT_REPRODUCED / OBSERVING | 保持 | 本轮 3 视口流程均 ok |
| KJ-R35-009 | 在场复检槽位泄漏 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 未触碰 |
| KJ-R35-010 | 录像器参数集字段类型 | FIXED | 保持 | — |
| KJ-R34-001 | 设置页 AI 子框 hidden 被覆盖 | FIXED / DEPLOYED | 保持 | — |
| KJ-R34-002 | 相机页故障回退徽标分支 | FIXED / DEPLOYED | 保持 | — |
| KJ-R34-003 | 生产 ai_targets 真实触发未出现 | OBSERVING / NOT_RUN | 保持 | R37 生产保持连续录像，未执行 AI 目标正触发；正链路证据为 LAB 真实模型 |
| KJ-R34-004 | 设置页归档字段多闭合 `</div>` | FIXED | 保持 | — |
| KJ-R34-005 | 生产恢复脚本 restored 假阴性 | FIXED | 保持 | — |
| KJ-R36-001 | 预录锚点/余量/缓存（first-seen 锚定） | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 见 git 历史 round-36 登记册 |
| KJ-R36-002 | 旧布防/重连/模式切换/写失败 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 同上 |
| KJ-R36-003 | 健康/回退/计划/告警 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 同上 |
| KJ-R36-004 | 前端统一每镜头状态 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 + 本轮扩展 | 相机页新增录像画质行，统一状态词不变 |
| KJ-R36-005 | 事件原始覆盖可信度 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 未触碰 |
| KJ-R36-006..010 | （见 git 历史 round-36 登记册） | CODE_FIXED / FIXED / DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-001 | 首帧竞争 | FIXED / DEPLOYED | 保持 | 未触碰播放器 |
| KJ-UI-R33-002 | 回放镜头回退/时间线真实性 | FIXED / DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-003 | 回放/路由异步生命周期 | FIXED / DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-004 | 事件筛选/分页/SSE 竞态 | FIXED / DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-005 | 事件上下文隐私 | FIXED / DEPLOYED | 保持 | 未触碰 evctx |
| KJ-UI-R33-006 | 概览提示重复/合并 | OPEN | 保持 | 本轮只加画质状态，不合并重复提示 |
| KJ-UI-R33-007..009 | （见 git 历史 Round 33 登记册） | FIXED / OBSERVING | 保持 | 未触碰相关模块 |

## 四、本轮巡检（只读）

- 部署前：生产 v0.36.45（4ec6b60）healthy；5 相机 / 6 镜头 / 3 路录像（continuous）；`record_mode=continuous`、`segment_sec=300`、保留 10 天/事件 30 天、AI enabled fps 2；磁盘剩余 ~828 GB；DB 完整性与业务计数正常。
- 部署后：v0.36.46 healthy restarts=0；3 路录像 2560×1440 HEVC verified_max；存储 API 正常（stats_error=null）；`alerts_open=[]`；新闭合段 ffprobe/解码通过；旧 24h 段未改动。
- 数据保护：26 个 root 所有的 DB 备份未动；未删除/修改任何真实录像、事件、人物库、人脸、标签、配置；仅删除旧镜像 v0.36.44 与 /tmp 上传包。
