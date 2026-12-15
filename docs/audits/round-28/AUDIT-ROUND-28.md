# 问题登记册 · Round 28

版本：`v0.36.35`（`7a54ef3`）　时间：2026-12-15（Asia/Shanghai）
字段固定：ID / 标题 / 发现来源 / 环境 / 观察窗口 / 频次 / 预期 / 实际 / 业务影响 / 严重度 / 证据等级 / 证据 / 根因 / 状态 / 修复 / 验收标准。
状态词：OPEN / INVESTIGATING / FIXED / OBSERVING / DEFERRED / DISPROVED，加环境前缀（CODE / LAB / PROD）；另用 LAB_VERIFIED / DEPLOYED / PROD_VERIFIED / NOT_RUN / BLOCKED 说明验证等级。

---

## 一、本轮新登记

### KJ-R28-001 — release 的 publish 步骤对草稿用 `gh release view <tag>` 查询，404 失败
- 发现来源：本轮 release run 49436242611（v0.36.35）
- 环境：Cloud（GitHub Actions，release.yml publish job）
- 观察窗口：2026-12-15T01:15:51Z–01:16:02Z
- 频次：1 次（.33/.34 更早失败于其它流水线缺陷，未走到这一步）
- 预期：草稿创建、五资产上传、核对数量后公开
- 实际：`gh release create "$TAG" --draft` 成功（草稿 URL `…/releases/tag/untagged-f4933dbbd5c18de1a3c1`）；`gh release upload` 五文件成功；随后 `gh release view "$TAG"` 返回 `gh: Not Found (HTTP 404)`（草稿不能按 tag 查 `/releases/tags/{tag}`），job 退出 1。草稿与资产都在；旧会话按 release id 手工公开（01:18:10Z）。
- 业务影响：Release 资产齐但流水线红；需人工补一步
- 严重度：P2
- 证据等级：生产确认（`runs/r28/release-49436242611-publish.log`、`evidence/ci-runs-round-28.json`）
- 根因：`release.yml` publish 用 `gh release view "$TAG"` 查草稿
- 状态：**CODE_FIXED**（`6fd0772`，按 release id 查询并 `PATCH draft=false`）；修复尚未被新的 tag 运行验证
- 修复：先 `gh api repos/${GITHUB_REPOSITORY}/releases?per_page=50 --jq ...` 找到该 tag 的草稿 id，按 id 数资产（=5）并公开
- 验收标准：下一次 tag 发布在无人工干预下从草稿走到公开，五资产齐全

### KJ-R28-002 — `/api/ai/status` 计数撕裂：`frames > offers`、`infer_ok > infer_start`
- 发现来源：R27 A/B（`KJ-AI-R27-001` 证据）；本轮根因定位
- 环境：CODE → LAB → PROD
- 观察窗口：R27 2026-12-14 16:0x；本轮 2026-12-15 08:44–08:47（LAB 两臂各 80 s）与 10:14（生产三路）
- 频次：R27 A 组复现；修复后 0
- 预期：任一次快照满足 `offers == frames + replaced + pending`、`frames == skipped_still + infer_start + processing`、`infer_start == infer_ok + infer_fail + in_flight`
- 实际：修复前各计数是独立 atomic 逐个读，读到 `frames 161 / offers 160`、`infer_ok 34 / infer_start 33`
- 业务影响：状态页与评估报告的数字不可信；容易被误判为丢帧
- 严重度：P2
- 证据等级：复现确认（R27）+ 修复后 LAB/生产快照 `balanced=true`
- 证据：`evidence/gate-a.json`、`evidence/gate-b.json`、`evidence/prod-after-03635-redacted.json`
- 根因：计数器无同锁读写、缺少 processing/in_flight 瞬时量
- 状态：**FIXED / LAB_VERIFIED / DEPLOYED / PROD_VERIFIED**（`b908aff`）
- 修复：计数在同一把锁内推进与读取；新增 `processing`、`in_flight`；`conservation[]` 逐镜头给出三条恒等式与 `balanced`
- 验收标准：任一次快照三式成立；生产三路实测全 `balanced=true`

### KJ-R28-003 — 同一次停留被写成两个事件（R27 B 组 16.49 s 与 41.97 s）
- 发现来源：R27 B 组事件列表（id 23/25）；本轮修复与单测
- 环境：CODE / LAB
- 观察窗口：R27 2026-12-14；本轮 2026-12-15 08:44–08:47（真实视频，未出现静止段）
- 频次：R27 复现 1 次
- 预期：同一匿名目标持续停留只更新原事件
- 实际：静止过滤与两趟确认把间隔拉长到 20 s 合并窗之外，`extendOpen` 按时间规则新开事件
- 业务影响：事件页/通知重复；「多找到人」的假象
- 严重度：P1
- 证据等级：R27 复现确认；修复由单测确认；**真实视频静止段未验证**
- 证据：`runs/r28/msg-counters.txt`；单测 `TestOpenRowIsExtendedOnlyByItsOwnObjects`
- 根因：合并只看时间窗，不看匿名轨迹号
- 状态：**CODE_FIXED / LAB_VERIFIED（单测）**；真实视频 NOT_RUN
- 修复：`extendOpen` 在间隔超过合并窗时，若帧携带开放事件已知的匿名轨迹号则并入原事件（≤120 s 最大跨度）；无轨迹号沿用旧时间规则
- 验收标准：真实含静止段的合法视频里，同一轨迹只产生一个事件；不同已知轨迹不被合并

### KJ-R28-004 — 人脸 API 用 `faces_quarantined` 表达资格，被读成「不参与匹配」
- 发现来源：R27 外部复审（`KJ-AI-R26-001` 后续）；本轮 API 语义收口
- 环境：CODE → PROD
- 观察窗口：2026-12-15 10:14
- 预期：资格桶有明确名字，不把「记录不一致」当「排除」
- 实际：旧字段只有 `faces_quarantined / faces_usable / faces_legacy`，语义含糊
- 业务影响：用户/运维误判旧特征不参与匹配
- 严重度：P2
- 证据等级：生产确认（`faces_eligibility {total 15, usable 15, legacy 14, incompatible 0, excluded 0, legacy_usable true}`）
- 证据：`evidence/prod-after-03635-redacted.json`、页面断言 `settings-face`
- 根因：API 字段命名
- 状态：**FIXED / DEPLOYED / PROD_VERIFIED**（`95d5666`）；识别准确率 NOT_RUN
- 修复：`FaceStatus` 增加 `faces_eligibility` 六桶；旧字段保留兼容；不改匹配、不动数据
- 验收标准：`excluded == total - usable`、`legacy_usable` 在 legacy 状态为 true；页面提示与 API 一致

### KJ-R28-005 — 「设备在线」与「媒体可达 / 录像中」仍是不同字段，概览与运维需同窗对账
- 发现来源：R27 新 UI 独立发现（概览绿色在线 vs 运维离线卡住）
- 环境：PROD（只读）
- 观察窗口：2026-12-15 08:56:42 同窗（`/api/cameras`、`/api/cameras/health`、`/api/alerts?open=1`）
- 频次：本轮 1 次采样
- 预期：离线/媒体不可用/未开录像三者可区分，告警与健康报表一致
- 实际：2 台非录像设备 `online=false, running=true, stalled=true`（`hub: upstream produced no frames`），与 2 条未解决 `camera_offline` 告警一一对应；3 路录像 `recording=true`；3 路 `record=false` 显示「未开录像」；yard 1 次重连但两镜头在写。本轮未发现新的不一致。
- 业务影响：若只看在线字段会误以为摄像头可用
- 严重度：P2
- 证据等级：生产确认（同窗）
- 证据：`evidence/same-window-alerts-redacted.json`、`evidence/prod-after-03635-redacted.json`
- 根因：云设备在线状态与本地媒体可达是两个独立事实；界面文案尚未完全区分
- 状态：**PARTIAL / OBSERVING**（同窗一致；「在线但媒体不可用」的专门文案本轮未改）
- 建议：在概览/运维把 `online` 与 `running/stalled` 的组合文案写清；继续同窗采样
- 验收标准：同窗下告警集合与 `online=false` 集合一致；「在线但无媒体」有独立可读文案

### KJ-R28-006 — 主辅码流 / 六路并发原型本轮未执行
- 发现来源：R28 任务书 P2 要求
- 环境：NOT_RUN
- 预期：至少完成主辅流或六路传输其中一项最小实测
- 实际：本轮预算用于帧账本、事件连续性、发布门禁与回滚；没有启动传输原型
- 业务影响：H1 四活跃预算仍是安全降级，不是六路能力
- 严重度：P2
- 证据等级：未验证
- 状态：**NOT_RUN / DEFERRED**
- 下一步：云端优先做同源 WS fMP4 六路最小传输实验（鉴权/Origin/每镜头权限/有界队列/流控/init+fragment 顺序/会话代次/慢路公平），或主辅流 adapter + 真实检测对照；生产不动网络/TLS/反代
- 验收标准：六路真实首帧与持续帧增长，或主辅流下检测召回/资源有对照数据

---

## 二、历史条目状态（沿用原定义，不改写）

| ID | 原始定义 | 本轮状态 | 说明 |
|---|---|---|---|
| KJ-AI-R27-001 | 运动门限把静止整段跳过；低频补检 + 两趟确认（默认关） | **LAB_VERIFIED**；真实视频静止段 **NOT_RUN** | 本轮用 CC BY-SA 4.0 动态片段做 80 s × 2 臂：连续运动使门控 0 跳过，补检不触发，两臂一致（负结果）。默认 `supplement_sec=0` 不变 |
| KJ-AI-R27-002 | 重建镜头后 `/api/ai/status` 报冻结的旧检测器 | **CODE_FIXED** | 本轮生产三路快照显示当前检测器计数正常推进（offers 6498/4873/4865）；开关/并发/重连专项回归仍未做 |
| KJ-R27-003 | 部署脚本远端字符串比较 sha256 失败 | **FIXED / PROD_VERIFIED** | `deploy_verify.py`：远端探针输出 `SHA=<64hex>`/`SIZE=`，本机严格解析比较，失败即中止；本轮 `.35` 部署走此路径；tar sha 5033a14b… = Release digest，tar Config 摘要 = 生产 `.Image`，镜像内二进制 = manifest `in_image_binary` |
| KJ-R27-004 | race 步骤在 6b0f2c7 失败、文档提交后通过 | **FIXED** | 根因 `TestReseedWithoutAKeyframeKeepsTheViewerWaiting` 的 `viewer_wait_ms` 毫秒截断；`6bba6f0` 先 sleep 5 ms，`go test -race -count=3 -run TestReseed ./internal/hub` 通过；ci 49435814051/49436239180/49437030099 绿 |
| KJ-R27-005 | 定时 integration `install ffmpeg` 失败 | **CODE_FIXED / OBSERVING** | 根因 runner 上 `packages.microsoft.com` 26.04 源 403；`6bba6f0` 在 apt 前移除该源。修复后**没有新的 integration 运行**复核 |
| KJ-R27-006 | v0.36.31 因页面烟测渲染登录页而未发布 | **FIXED（历史）** | tag 保留、无 Release；`.32` 已正式发布；本轮 `.33/.34/.35` 的失败均与首次改密无关（见 CI 报告） |
| KJ-R27-008 | Release 首次只带二进制，镜像归档不在长期资产 | **FIXED / PROD_VERIFIED** | `.35` 五资产齐全（manifest/tar/tar.sha256/binary/binary.sha256）；`.32/.30/.28` 也各 5 资产；发布流程改为草稿一次性发布（`6fd0772` 修 id 查询） |
| KJ-UI-R26-001 | 三页面对「是否录像」说法不一致 | **FIXED / DEPLOYED / PROD_VERIFIED** | AFTER 实测 `states {off:3, writing:3, waiting:0, stalled:0}`；3 路 `recording=true` |
| KJ-UI-R26-003 | v0.36.29 概览缺 import 整页报错 | **FIXED / DEPLOYED** | `check_js_imports.py` 保留；ci 绿 |
| KJ-UI-R26-004 | 离线镜头每次访问写 PTZ 502 ERROR | **FIXED / DEPLOYED / PROD_VERIFIED** | R27 已验证；本轮未回退 |
| KJ-UI-R25-001 | 概览事件总数多余 `+` 号 | **DEPLOYED / PROD_VERIFIED** | R27 已验证；本轮未回退 |
| KJ-AI-R24-002（= KJ-AI-R22-002 = KJ-AI-R23-001） | 远景小目标漏检 | **DEFERRED** | 本轮未做新实验；真实动态标注素材仍缺 |
| KJ-AI-R24-001 | 事件归属（同一人重复计数 / 跨事件 track） | **PARTIAL** | `b908aff` 按匿名轨迹跨合并窗续写同一事件（单测）；真实视频多目标/无 ID 仍 NOT_RUN |
| KJ-R09-002 | 孤立 `camera_offline` 告警（已解决，`subject_deleted`） | **CLOSED（历史）** | 保持原定义 |
| KJ-R14-003 | 导出音轨混合错误 | **OPEN（历史）** | 本轮未触碰导出路径 |
| KJ-R20-001 | 计划重启原因未记录 | **FIXED（历史）** | 记录原因 ≠ 录制空洞消失 |
| KJ-R20-002 | 云端中继不可用 | **OPEN（历史）** | 中继失败 ≠ 物理断电 |
| KJ-R21-003 | 反复 starved 重连发起方未知 | **OBSERVING** | 本轮同窗看到 yard 1 次重连（`hub: upstream stalled`）后恢复；发起方仍未定位；不与备份轮转混为一谈 |
| KJ-UI-R19-002 | H1 多路媒体连接饥饿 | **PARTIAL** | 生产实时 AFTER：3 格有帧（2 直播 + 1 缓冲中）、1 重连中、2 连接中；四活跃降级仍在，六路未完成 |
| KJ-UI-R23-001 | 离页后流残留 / 冻结客户端无界 | **DEPLOYED / PROD_VERIFIED（正常路径）** | 交互截图：离开实时页后无后台胶囊（`released`）；隐藏页 30 s、冻结客户端仍 NOT_RUN |
| KJ-R18-001 | 视频-only RTSP 首帧前失败（Theora/Ogg） | **LAB_VERIFIED + DEPLOYED** | 生产无 RTSP 源，不宣称 PROD_VERIFIED |
| KJ-R18-004 | 自动备份轮转误删 | **FIXED（历史）/ 保护中** | 本轮未轮转；备份目录 65,240,608 B（5 个库副本）全部保留 |

---

## 三、对 R27 报告的更正 / 补充（不改旧文档）

| # | 更正 |
|---|---|
| C1 | R27 A 组的 `infer_ok 34 > infer_start 33`、`frames 161 > offers 160` 不是「在途任务未汇总」，而是无锁撕裂读；`b908aff` 已修，见 `KJ-R28-002` |
| C2 | R27 B 组同一静止段两个事件（23/25）的根因是合并只看时间窗；`b908aff` 按匿名轨迹续写，见 `KJ-R28-003`；R27 贴片结论仍只适用于运动门限 |
| C3 | R27 `KJ-R27-003` 的「本机侧比较 + 远端 stat」不是传输完整性证明；本轮改为远端计算完整 SHA256、严格解析 64 位十六进制、本机比较，失败即中止；`.35` 部署走该路径 |
| C4 | R27 `KJ-R27-004/005` 的根因已取得（见第二节）；`KJ-R27-005` 修复后尚未有新的 integration 运行 |
| C5 | R27 `KJ-R27-008` 的资产补齐是手工追加；本轮 `.35` 由草稿一次性发布五资产（publish 步骤自身因草稿按 tag 查 404 失败，已由 `6fd0772` 修） |
| C6 | R27 报告称「R27 AFTER 3 播 1 重连 2 连接中」；本轮 AFTER 实测 2 直播 + 1 缓冲中（累计帧 70/68/37）+ 1 重连中 + 2 连接中，`playing` 计数 3 是「有帧」而非「持续播放」 |
| C7 | R27 ZIP README 把 73 行都算作「有意交互」；本轮索引拆分为 interaction_states 20 + derived_composites 53 + not_ready 0（86 ready） |
| C8 | R27 清理报告只记录到最终 739,185,383 B；本轮开工实测 1,707,531,754 B（runs 全量），包含 R27 后新增的 r28 实验与 R25 等历史目录，收尾 740,556,906 B |

---

## 四、未验证 / 未做（NOT_RUN）

| 项 | 原因 |
|---|---|
| 六路真实并发、9/16 宫格 | 本轮未启动传输原型（KJ-R28-006） |
| 主辅码流原型 | 同上 |
| 真实动态素材的静止段 / 多目标 / 遮挡 A/B 与逐场景 TP/FP/FN | 无独立标注；本轮片段连续运动，补检未触发 |
| 补检资源测量（CPU/RSS、p50/p95、队列等待） | 未做 |
| 人脸识别准确率 | 无经同意的标注样本；禁止确认模型/重算/改阈值 |
| 隐藏标签页 30 s、冻结客户端、多用户租约 | 未做 |
| RTSP B/C/D 同步、Chrome 恢复、导出取消、共享转码、axe | 历史 P3，排队 |
| 旧镜像对生产真实卷启动 | 只做隔离恢复（副本库 + 关闭摄像头） |
| 修复后的 integration 定时任务 | 没有新的运行 |
| `6fd0772` 发布逻辑的新 tag 端到端 | 本轮不发新 tag |

---

## 五、证据索引（`evidence/`）

| 文件 | 内容 |
|---|---|
| `gate-a.json` / `gate-b.json` | 真实动态片段 A/B 的原始计数、事件、快照与守恒 |
| `clips-manifest.json` | 3 段许可素材的来源、许可、字节、sha256 |
| `coverage-03632.json` | 30 分钟逐镜头覆盖与空洞归因（含 lens 别名） |
| `same-window-alerts-redacted.json` | 同窗告警、健康报表（相机/镜头已别名） |
| `prod-after-03635-redacted.json` | 部署后只读探针（版本、相机、健康、告警、AI、人脸、录像、系统信息） |
| `restore-evidence-30.json`、`page-smoke-restore30.json` | `.30` 隔离回滚（健康、库计数前后一致、七路由烟测） |
| `pre-check-03635.json` | 部署前基线（业务计数、上一镜像、二进制 sha） |
| `release-v0.36.35-manifest.json`、`release-v0.36.35.tar.sha256`、`release-v0.36.35.binary.sha256` | `.35` 发布资产与校验和 |
| `release-image-smoke.json`、`release-image-running.txt`、`release-image-binary.sha256`、`release-image-timing.txt`、`release-image-version.txt` | 同一镜像烟测（七路由、容器镜像 id、镜像内二进制、导出耗时） |
| `ci-runs-round-28.json` | 本轮 run 结论与失败原因 |
| `zip-report.json` | 截图包大小、sha256、成员数、就绪度、problems |
