# Round 39 审计登记册（AUDIT-ROUND-39）

- 轮次：Round 39（录像可靠性：可信状态/原生源、相邻目标前录、事件覆盖依据、模式感知部署守卫、320px 人脸弹窗与录入事务）
- 生产版本：观察基线 v0.36.47（`3b466d15b16df612f68552d999650a6fb9acfd24`）→ v0.36.48（`de342dfdef664fac6543db63ed06f2699a54a86a`）→ v0.36.49（`3c19d6095a4e6ae1369cf5cb93a5517d9ad2b49a`，运行中）
- 观察时间：2026-12-17 14:49Z（BEFORE）至 2026-12-18 01:45Z（收尾）；时区 UTC（Asia/Shanghai = UTC+8）
- 证据等级：生产确认 / 复现确认 / 源码推断 / 可疑现象 / 未验证
- 状态词表：SOURCE_FINDING / REPRODUCED / CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED / OBSERVING / NOT_RUN / PARTIAL / BLOCKED / DEFERRED / DISPROVED

## 一、本轮新发现（KJ-R39-001..005）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复/建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R39-001 | 空闲 AI 目标镜头的画质状态只依赖闭合分段；原生源档位不透明；录像开关不重算取流计划 | 源码审查 + 生产 BEFORE 探针 | 生产 + 源码 | 2026-12-17 14:49Z | 持续（2/3 录像镜头） | 每镜头能看到当前原生源、最近实际录像与状态；开关变化后按新计划取流 | v0.36.47：两路空闲录像镜头 `record_quality.status=starting`（reason 尚未观察到录制媒体），实际预缓冲已建立；`SetLensRecording` 只调 `rec.SetLens`，不重算源计划 | 用户无法判断是否最高原生、空闲是否正常 | P1 | 生产确认 + 源码推断 | probe-before：14e5#1/#2 starting、4f83#1 verified_max 20.06fps 652kbps；probe-after：三路 verified_max observed hevc 2560×1440（15.67/14.93/8.65fps，496/590/483kbps） | `evaluateRecordQuality` 只看录像器闭合段统计；`startCamera` 之外没有更新 `lensQuality`/源计划 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | `observeSource` 从真实入站帧统计 src_*；`record_quality` 分离 observed/saved；`SetLensRecording → refreshLensQualityPlan`（必要时走重启路径）；前端 cameras/settings 展示原生源与最近实际录像 | 空闲镜头不再 starting；三路均能看到真实原生源 2560×1440 HEVC；开关切换计划重算有单测/真实媒体验证 |
| KJ-R39-002 | 空闲录像器在设置页显示“正在写入 0 B · 0 帧”；存储/缺口口径混淆 | 源码审查 + 生产 BEFORE 探针 | 生产 + 源码 | 2026-12-17 14:49Z | 每次打开存储卡 | 待命不显示正在写入；24h 字节/覆盖口径分明；AI 镜头计数区分已开启与未开启 | v0.36.47 `storage.go` 只要存在 recorder 统计就把 `row.open` 设为非空对象（0 字节 0 帧），settings.js 见 `l.open` 真值显示“正在写入”；`aiTargetAffectedCount` 把未开启/停用的配置镜头也算入 | 误导用户以为录像在写/在停录 | P1 | 生产确认 + 源码推断 | probe-before storage_lenses：3 个空闲/or未开启对象 `{bytes:0,frames:0}`；probe-after：`open=null` 全部；settings 卡文案与截图 | `row.Open` 只判断统计存在，不判断 `st.Open`；`Gap24hMS = 24h − 索引并集` 与“可读性”混用 | CODE_FIXED / RELEASED / DEPLOYED / PROD_VERIFIED | `row.Open` 仅在 `st.Open` 为真时赋值；settings.js 待命/写入/未开启/统计失败互斥文案；AI 镜头计数区分 enabled&&record；`到相机页` 带 `?lens=` 定位展开；LAB harness 覆盖 | 空闲存储卡无“正在写入 0 B”；`open=null`；计数与 `?lens=` 深链在 LAB 32/32 通过 |
| KJ-R39-003 | `deploy_guard post` 不识别 ai_targets 空闲态，部署验收误报 4 条 FAIL | R38 部署后验收 + 源码 | 生产 + 源码 | 2026-12-17 13:17Z（R38）、17:02Z / 17:25Z（R39） | 每次 ai_targets 空闲部署 | post 按每镜头有效模式判断；空闲且健康/预缓冲新鲜应 PASS_IDLE；真实停录仍 FAIL；无法读取 API 时 UNKNOWN | v0.36.47 脚本按 continuous 口径 `age_min<15` 与每镜头 `gap_min<15` 报 FAIL；`Guard.sh` 缺 RC 行默认 0 | 验收假失败/误导 | P1 | 生产确认 + 源码推断 | R38 `guard-post.log` 4 FAIL；本轮两次 post 0 FAIL、3 PASS_IDLE；`test_deploy_guard.py` 20 用例 | DB_PROBE 无 record_mode/策略/录像器/健康字段，无运行期 API | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | 重写 `deploy_guard.py`：`recording_verdicts()` + 运行期 API（token 经 SFTP 0600 配置，curl `--config`，用完删除）；continuous/ai_targets/motion/fallback/off/schedule/alerts 各分支；`Guard.sh` 缺 RC 视为失败 | 生产两次 post 0 FAIL；真实停录负例仍 FAIL；API 不可达标 UNKNOWN |
| KJ-R39-004 | 320px 设置→人脸页横向溢出 39px；弹窗卡片与 `#ftLens` 下拉叠加 | R38 登记（KJ-R38-004） + 本轮 BEFORE/AFTER 实测 | 生产（320×640）+ LAB | 2026-12-17 14:49Z 之后；v0.36.48 后复测 | 稳定复现 | 320px 下设置→人脸页与弹窗无横向溢出，按钮可达 | v0.36.47：`face-picker-m320 overflow=39`，文档 `scrollWidth=359`；v0.36.48 弹窗收窄后仍有 39px：`select#ftLens` 计算宽 330、right 359（长选项把 select 撑宽）；弹窗本身 card x=6 w=308 right=314 已适配 | 小屏无法完整操作录入入口与筛选 | P2 | 生产确认 + 复现确认 | BEFORE/AFTER v0.36.48 index；`dbg_modal.json`；`check_320.py`（v0.36.49：doc=320、#ftLens w=126 right=155、modalGone true）；AFTER 全部 overflow=0 | ① 弹窗 96vw 与 padding 在 ≤320 时超宽（已在 v0.36.48 修）；② `.chips` 内 `select` 无 max-width（v0.36.49 修） | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | app.css：modal ≤420px 内边距 6px、卡片 max-width、face-pick 两列 minmax(0,1fr)；`.chips select{min-width:0;max-width:100%}`；v0.36.49 发布部署 | 320px face-picker-m320 `overflow_px=0`；提交/取消按钮可达；AFTER 67 张全 0 |
| KJ-R39-005 | R38 复审包 `round-38.patch` 与 `since-v0.36.46.patch` 字节相同，对比基准易误读 | 外审提示 + 本轮核对 | 源码/审计产物 | 2026-12-18 01:xxZ | 1 次 | 复审包含可区分的全量 diff、相对上一生产版本的 diff、以及补丁版本自身的 diff | 两份补丁字节相同（R37 文档提交夹在中间不含代码改动）；`compare-since-v0.36.46` 显示 2 commits 易被读成有 2 份改动 | 复审方无法一眼看出哪个范围发生了什么 | P3 | 确认 | `diff` 比对；本轮 `build_review.py` 产出 `round-39.patch` / `since-v0.36.47.patch` / `v0.36.48-to-v0.36.49.patch` 三份 stat 互不相同 | 构建脚本沿用 R37 单一基准命名，未解释等价性 | FIXED（本轮产物） | 复审包 meta 写清三段基准与 commit 列表，diffs 三条独立生成 | 三段 stat 不同；README/manifest 给出各段 SHA；验证通过 |

## 二、证据修正与遗留

- **R38 事件/段计数更正**：R38 JSON 的窗口内有 9 段 = 3 个切换前启动的旧连续段（16605–16607）+ 6 个新目标段（16608–16613）；对应 8 个 AI 目标事件（6 人 + 2 宠物）。6 个新段合计 11,718,163 B、DB 起止 132,226 ms、ffprobe 134.823584 s（约 695 kbps 容器码率）；16613 = 1,762,969 B / 20.408521 s / 约 691 kbps，视频载荷 1,639,187 B / 20.087 s ≈ 652.4 kbps / ≈20.06 fps。三次探针：12:00:07Z v0.36.46；13:18:44Z 与 13:32:16Z v0.36.47（13:18 为 7 AI 事件 5 新段；13:32 新 17607 对应 16613，仍 5 新段）。
- **相邻前录**：16611 结束 1797509421600 / 16612 开始 1797509422648 → 空档 1048 ms；事件 17567 相对段 16612 的前录仅 996 ms。R38 “前录+收尾完整”表述过宽，已在报告与事件详情中改为“要求窗口 vs 实际可读覆盖”。KJ-R38-006 由本轮尾部 GOP 环修复：状态 `CODE_FIXED / LAB_VERIFIED / DEPLOYED`，**生产相邻目标正例 NOT_RUN**（窗口内无相邻自然目标），保持 OBSERVING 等待生产正例。
- **R38 状态修正**：KJ-R38-004 → 已被 KJ-R39-004 覆盖并 FIXED/DEPLOYED/PROD_VERIFIED；KJ-R38-005 → 已被 KJ-R39-003 覆盖并 PROD_VERIFIED；KJ-R38-001/002/003 保持（v0.36.48 又为人脸路径加严：provenance 后缀、严格长度、候选事务、原子升级、只读一致性报告）。
- **KJ-R37-006** 保持 DISPROVED（用户主动变更）；**KJ-R34-003** 保持 PROD_VERIFIED。
- 历史 14 条旧模型/未知来源人脸与 1 条疑似候选不一致（cosine 0.057–0.411 的 6 个里本轮只读报告 `suspect 1 / unsupported 9 / unknown_model 14 / needs_review 10`）：只报告不修改，需所有者明确授权后另行处理（备份、可回滚、匿名证据）。

## 三、历史登记册延续（状态表）

| ID | 标题 | 当前状态 | 本轮处理 | 备注 |
|---|---|---|---|---|
| KJ-R39-001 | 空闲镜头画质/原生源观测/开关一致性 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | 新登记 | 生产 3 路 verified_max observed |
| KJ-R39-002 | 存储 open 误显/口径/计数 | CODE_FIXED / RELEASED / DEPLOYED / PROD_VERIFIED | 新登记 | `open=null` |
| KJ-R39-003 | deploy_guard 模式感知 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | 新登记 | 20 用例 + 两次 post 0 FAIL |
| KJ-R39-004 | 320px 人脸页溢出 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | 新登记 | v0.36.48 + v0.36.49 |
| KJ-R39-005 | 复审包 diff 基准 | FIXED | 新登记 | 本轮三份 diff |
| KJ-R38-001 | 对齐裁剪图二次检测失败 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | 保持 + 加严 | 仅 `-a` 来源直接嵌入；严格长度；事务 |
| KJ-R38-002 | 显示机器码 `enroll_failed` | CODE_FIXED / RELEASED / DEPLOYED / PROD_VERIFIED | 保持 | — |
| KJ-R38-003 | 候选缩略图升级未同步向量 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | 保持 + 加严 | `BumpFaceCandidate` 原子更新；新单测 |
| KJ-R38-004 | 320px 录入弹窗溢出 | CODE_FIXED / DEPLOYED / PROD_VERIFIED（由 KJ-R39-004 覆盖） | 已解决 | 生产 overflow=0 |
| KJ-R38-005 | deploy_guard 误报 FAIL | CODE_FIXED / DEPLOYED / PROD_VERIFIED（由 KJ-R39-003 覆盖） | 已解决 | post 0 FAIL |
| KJ-R38-006 | 段关闭后预缓冲重建，相邻前录不足 5s | CODE_FIXED / LAB_VERIFIED / DEPLOYED / OBSERVING | 本轮修复 | 生产相邻正例 NOT_RUN（等自然目标） |
| KJ-R37-001 | 录像取流档位被全镜头最小 quality 拉低 | CODE_FIXED / LAB_VERIFIED / DEPLOYED / PROD_VERIFIED | 保持 | 未触碰 |
| KJ-R37-002 | MISS 引擎 hd→videoquality 2 低画质 | CODE_FIXED / LAB_VERIFIED / DEPLOYED / PROD_VERIFIED | 保持 | 未触碰 |
| KJ-R37-003 | RTSP 原始源无法证明最高档 / 画质不透明 | CODE_FIXED / LAB_VERIFIED / DEPLOYED / PROD_VERIFIED | 保持（本轮增加观测） | 生产 verified_max observed |
| KJ-R37-004 | 24 小时存储统计口径失真 | CODE_FIXED / LAB_VERIFIED / DEPLOYED / PROD_VERIFIED | 保持 | 24h 字节按整文件；本轮分类清晰 |
| KJ-R37-005 | 高码率下预录缓存/写入瓶颈未证 | PARTIAL / OBSERVING | 保持 | 生产 ~0.5–0.9 Mbps；LAB 10Mbps 环有界 |
| KJ-R37-006 | 部署后 record_mode 变更 | DISPROVED（用户主动变更） | 保持 | — |
| KJ-R35-001..010 | 见 git 历史 round-35 登记册 | CODE_FIXED / LAB_VERIFIED / DEPLOYED（008 OBSERVING） | 保持 | 未触碰 |
| KJ-R34-001..005 | 见 git 历史 round-34 登记册 | FIXED / PROD_VERIFIED（003） | 保持 | — |
| KJ-R34-003 | 生产 ai_targets 真实触发未出现 | PROD_VERIFIED | 保持 | R38 已证（8 事件 6 新段 + 17607） |
| KJ-R36-001..010 | 见 git 历史 round-36 登记册 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-001..005 | 回放/事件/隐私 | FIXED / DEPLOYED | 保持 | 未触碰播放器/事件流 |
| KJ-UI-R33-006 | 概览提示重复/合并 | OPEN | 保持 | 本轮不改概览 |
| KJ-UI-R33-007..009 | 见 git 历史 Round 33 登记册 | FIXED / OBSERVING | 保持 | 未触碰相关内容 |

## 四、本轮巡检（只读）

- 部署前（14:49:43Z，v0.36.47）：6 镜头 ai_targets；3 路录像镜头 ai_healthy/motion_ready=true、3 路 detect_off；空闲 recorder `open=false`、`buf_ms` 10.2–13.7s；`record_quality` 两路 `starting`、一路 `verified_max`（hevc 2560×1440 20.06fps 652kbps）；`storage.lenses[].open` 为 0 字节对象（见 KJ-R39-002）；告警 0；无 ERROR/panic；`storage.bytes_24h=6,308,920,282`（764 段）。
- 部署后（17:26:11Z，v0.36.49）：版本 v0.36.49 3c19d60；6 镜头 ai_targets；3 路 verified_max observed hevc 2560×1440（15.67/14.93/8.65fps，496/590/483kbps）；recorders 3 路 `open=false` `buf_ms` 12,868/14,693/13,793；`storage.lenses[].open=null`；`storage.bytes=61,330,941,954`、`bytes_24h=5,893,532,536`（675 段）；告警 0；日志仅 3 条 concealment WARN；健康 restarts=0。
- 两次 `guard post` 0 FAIL（3 路 PASS_IDLE + no open recording alerts）；业务计数保持（5 相机 / 3 人物 / 22 人脸 / 3 标签）；DB 完整性 ok；镜像内二进制哈希与 manifest 一致。
- 数据保护：未删除/修改真实录像、事件、人物库、人脸、标签、配置；备份目录未动；未做 prune；只删除旧镜像与 /tmp 上传包。
- 人脸一致性（只读）：checked 22 / consistent 12 / suspect 1 / missing 0 / unsupported 9 / unknown_model 14 / other_model 0 / needs_review 10 / threshold 0.5；未改写历史数据。
- 云端删除 6 个 R38 非保护 artifacts（664,038,318 B）；剩余 16 个（R39 8 + 受保护 8），Release 资产未动。
- 本轮清理：本地 `runs/` 489,985,962 → 960,839 B；删除 R38 报告/截图包；生产 /tmp tar 与旧镜像移除；`docs/audits/` 只剩当前轮 + README + MEDIA-PIPELINE-BASELINE.md。
