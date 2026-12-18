# Round 45 报告 — 明暗主题、回放页与多路同步重设计、移动事件治理（v0.36.57）

> 交付版本：**v0.36.57**（commit `60a3bded19c8fcf286f70a4902813383fae40b1e`，CI 50355732047，release 50355740262，发布于 2026-12-18T18:03:47Z）。
> 生产：镜像 `sha256:b31866dc015f0c3a6f81c8b882b5c83ca138405a6575477749069a1b90b91e0c`，启动于 2026-12-18T18:11:49Z，健康、restarts=0；回滚版本 v0.36.56（`dd02409`，镜像 `d7e96fb8…`）；部署前备份 `kanjia-20261219-021007.db`（digest `8ed80142dd295856`）。
> 本轮不改动负责人的 AI 目标录像配置（ai_targets / person,vehicle,pet / 前 5s 后 10s / fallback true / 保留 10/30 天），不改变原始录像质量与 Round 44 的 WebSocket 实时墙。

## 一、用户成果表

| 用户问题 | 旧行为与版本 | 新行为与页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 只有深色界面，白天看不清 | v0.36.56 仅深色（`tokens.css` 只有 `:root`） | 浅色 / 深色 / 跟随系统三选一；顶栏主题按钮一键切换；首次绘制前由 `index.html` 内联脚本设置 `data-theme` 与 `theme-color`，不闪屏；时间轴、回放、同步、实时墙、弹窗、移动端全部跟随 | v0.36.57 已部署 | 生产 1440×900 / 390×844 两主题实拍，meta theme-color 与背景色正确，overflow 0（见 `KANJIA-UI-ROUND-45-v0.36.57.zip` AFTER 的 `*-light` 与 `settings-look`） | Safari/Firefox 实机未测（NOT_RUN） |
| 回放页信息散乱、黑边大、状态不清 | v0.36.56 固定 16:9 黑底舞台，无状态栏；空档直接跳到无关位置；没有“为什么没录像”的解释 | 回放页重排：顶部镜头/日期/来源事件 + **索引最新 / 正在写入至 / 最后收到视频帧**；舞台按源比例（原比例默认 / 填满裁切可切换并记住），底色用主题 `--media-matte`；状态卡（等待首帧、索引空洞、录像未闭合、读取失败）；空档面板显示空档时长并可跳到上一段/下一段；无录像时按真实原因说明（含 AI 目标策略空闲）；时间轴用 `/api/timeline` 的日覆盖摘要 + 已保存段，按需懒加载 | v0.36.57 已部署 | 生产回放 Yard 镜头 16:48：实际播放段 16657（1280×720，readyState 4）；10:00 空档面板显示“该时刻没有录像（空档约 6:51:11），已从下一段 16:00:31 开始”；截图 `playback-yard1648`、`playback-*-light` | 录像未闭合时的只读覆盖仅为提示（不提供未闭合文件下载）；实时转码排队耗时的逐镜头提示未单独做（NOT_RUN） |
| Yard 两个镜头今天 16:48 之后没有任何可播录像 | v0.36.56 回放页只显示“这一天没有录像”一类文案，不区分原因 | 根因：**RECORD_POLICY_IDLE**（AI 目标录像策略空闲，不是故障、没有丢录像）。16:47:53 / 16:48:09 最后一次确认人形目标后，16:48:16 / 16:48:24 收尾并闭合最后两段；之后 7 个多小时只有移动事件（镜头 1 为 339 条、镜头 2 为 352 条），没有确认的人/车/宠物目标，而 AI 目标模式**按设计**不为纯移动落盘。源头帧、AI 推理、事件、短片全部在推进。回放页在该时段显示“AI 目标录像模式下，没有确认的人/车/宠物目标，属于策略结果，不是故障”，并保留索引最新/写入/最后帧时间 | v0.36.57 已部署 | 生产只读证据：`/api/timeline`、`/api/recordings`、`/api/events`、`/api/system/info`（pipeline/recorders）、`/api/cameras/health`；`yard_gap` 证据在 `ui-playback-round-45.json` | 未改 Yard 的录像模式（负责人配置）；不声称恢复任何录像 |
| 多路同步页点击后所有镜头都不正确播放 | v0.36.56 `sync.js` 每次点击重设所有 pane 的 `src` 后立刻写 `currentTime`（无 `loadedmetadata` 等待、无 generation/取消），固定 `86400e3` 日界，无错误/无录像状态，漂移纠正会重开所有镜头 | 新增纯逻辑 `PlaybackCoordinator`（`coordinator.js`）+ 重写 `sync.js`：每镜头状态 idle/loading/ready/playing/paused/gap/no_recording/error/stale；每次跳转 generation 递增，旧回调/旧请求作废；H.264 等 `loadedmetadata` 后再 seek；转码流用 `from=` 重定位不二次 seek；同一段重复点击只 seek 不重开 `src`；主时钟 RAF 推进、只纠正漂移的镜头；单镜头失败不影响其他；1/2/4/6 布局，手机聚焦主镜头 + 镜头条；时间轴按镜头行显示覆盖率与最后一段；顶部同步播放/暂停、速度、±10 秒、下一个事件、日期与时间输入 | v0.36.57 已部署 | 生产 4 镜头同步点击序列（`verify-after.json`）：空档 → 点击段 → 恰好 2 个媒体请求（16657/16658）→ 两路就绪 1280×720 → 播放 → 同段再点 → **无新请求** → 空档再次显示；LAB 单测 `coordinator_test.mjs` 13 项全过 | Safari/Firefox 未测；6 路同步只做了节点级单测与 4 路生产验证（NOT_RUN 6 路生产） |
| Yard 移动事件大量误报/重复，难以分辨 | v0.36.56 移动事件只有 `type=motion`，同镜头同类型 2 分钟折叠，无法区分环境变化与小面积噪声 | 原始事件**不删除**，新增非破坏性 `motion_quality` / `motion_reason`：confirmed_motion（连通区域达标）、environment_change（亮度突跳，如红外/曝光切换）、static_suspect（同画面重复）、low_area_noise（孤立小格）、needs_review；检测器新增最小连通格数 `MinArea`（默认 4）与亮度突跳阈值 `EnvLuma`（默认 20），可按镜头覆盖（设置→相机→镜头→移动检测）；事件页筛选 全部运动/确认移动/疑似环境变化 与 仅有切片/无切片；新增 60 分钟诊断面板（帧数、事件、各类计数、阈值）；事件详情显示分类与理由；分组标题显示“组内 N 次 · 最高分”并可展开成员 | v0.36.57 已部署 | 生产近 100 条移动事件分类：static_suspect 27、low_area_noise 12、needs_review 9、confirmed_motion 2、unclassified 50；60 分钟诊断 Yard 镜头 1：事件 23（static 18、needs_review 4、low_area 1、confirmed 0、env 0）；截图 `events-*`、`event-detail-*` | “确认移动”占比仍低，检测器阈值需按现场观察继续调（OBSERVING）；生产窗口内未自然出现 environment_change 正例（NOT_RUN） |

## 二、实现摘要

- **主题**：`tokens.css` 新增 `:root[data-theme="light"]` 全套变量与时间轴/媒体底色变量（`--media-matte`、`--tl-*`、`--type-*`）；新增 `theme.js`（getThemePref/resolveTheme/applyTheme/setThemePref/toggleTheme/initTheme，`localStorage.kanjia_theme`，同步 `meta[name=theme-color]`，派发 `kanjia:theme`）；`index.html` 在样式表之前预置主题；顶栏 `#themeBtn`；设置新增“外观”分区（浅色/深色/跟随系统，即时生效）。
- **时间轴/工具**：`util.js` 新增 `themePalette()`（读 CSS 变量并缓存，主题切换失效）与移动分类标签；`timeline.js` 颜色全部走 `themePalette()`，支持 `spans` 与开放尾绘制。
- **回放**：`playback.js` 顶部状态栏（`paintDayMeta`）、按源比例舞台（`syncStageAR` + 原比例/填满裁切持久化）、状态卡、空档面板（`gapAround` + 上一段/下一段）、`idleReason()`（开放段 / AI 目标策略空闲 / 计划暂停 / 无新帧 / 无录像）、日摘要 `/api/timeline` 三请求并行、服务端时间范围校验（`parseRecordingRange`：负值、结束≤开始、跨度>26h 均 400）。
- **同步**：`coordinator.js`（无 DOM，纯逻辑，PANE 常量、`plan/planDrift/apply/markLoaded/markPlaying/markPaused/markError/wallMS/drifting`）；`sync.js` 重写（`loadedmetadata` 后 seek、转码 `from=` 重载、同段仅 seek、generation 过滤、12s/40s 守卫超时、`srcKey` 去重、主时钟与单镜头漂移修正、自动接下一段、错误态与“重试此镜头/查看诊断”、1/2/4/6 布局与手机聚焦、时间轴行覆盖率、键盘与隐藏暂停）。
- **移动治理**：`motion/motion.go` 新增 `Metrics`、`Classify`、`largestComponent`、亮度突跳保持（3 帧）；`runtime/motion.go` 写入 `motion_quality/motion_reason` 并统计各类计数；`store` 新增两列（加列迁移）、`MotionQualityCounts`、事件筛选 `motion_quality`；`GET /api/motion/diagnostics?lens&minutes`；镜头覆盖参数 `min_area/env_luma` 落库并校验（1..64 / 1..120）；事件页筛选、分组不跨分类、诊断面板、详情分类说明。
- **修复**：`handlers_zones.go` 中 `writeErr(w, &apiError{…})` 改为值类型（否则 400 被吞成 500，5 处）；`handleGetLensSettings` 有效值补充 min_area/env_luma。

## 三、验证

| 项 | 结果 | 证据 |
|---|---|---|
| Go 门禁（gofmt / build / vet / `go test -p 2 ./...` / race / 真实媒体 6 项） | 通过（TEST_RC=0，RACE_RC=0，`TestRealMedia*` 6 PASS，GATE_DONE） | `runs/r45/gate.log` |
| JS 语法 / 导入 / 编码 / 凭据 | 25 文件 0 问题 / 24 文件 109 导出 0 问题 / 903 文件 0 问题 / 提交时 18 项 0 发现 | 本轮门禁输出 |
| 节点单测（coordinator 13 + theme 5 + lensstate 25） | 43 项全过 | `runs/r45/node-tests.log` |
| 生产只读验收（Playwright） | 主题明暗两视口 overflow 0；回放 Yard 16:48 播放 16657（1280×720，rs=4）；空档面板文案正确；同步 4 镜头点击序列通过；事件筛选与诊断面板存在；页面错误 0 | `runs/r45/verify-after.json`、`verify-after.log` |
| 部署守卫 pre / post | 0 FAIL；post：版本 v0.36.57（60a3bde）、二进制与发布一致（`ab7397570f…`）、5 相机 / 3 人 / 24 人脸 / 3 标签、3 个 AI 镜头 PASS_IDLE（预缓冲 13.0/10.8/10.8s）、短片队列 pending=0 total=18669、文件核实 18669 条已知 17953.9 MB（unverified 164）、pipeline 6 镜头帧在推进、无新 ERROR（WARN 短片失败 failed=138，历史遗留重试项） | `runs/r45/guard-pre.log`、`guard-post.log` |
| 截图 | BEFORE 参考 22 张（v0.36.56，取自 R44 UI ZIP 的 production/after）+ AFTER 50 张（v0.36.57，含明暗两主题、4 视口、playback-yard1648、sync、settings-look、events、flow）+ LAB 3 项 | `docs/audits/round-45/KANJIA-UI-ROUND-45-v0.36.57.zip`（80 条目、72 PNG、75 条索引） |

## 四、Yard 16:48 空档根因（只读生产证据）

- **结论：RECORD_POLICY_IDLE**（AI 目标录像策略空闲）。不是 SOURCE_OUTAGE、OPEN_NOT_INDEXED、INDEX_INSERT_FAILURE、FILE_MISSING_OR_CORRUPT、TIME_RANGE_BUG、PLAYBACK_CLIENT_BUG。
- 最后闭合段：镜头 1（`…a0d2#1`）id 16657，16:47:43–16:48:16，4,039,739 B，HEVC 2560×1440；镜头 2（`…a0d2#2`）id 16658，16:47:54–16:48:24。两者 `closed=true`。
- 最后一次确认目标：镜头 1 人形事件 16:47:53；镜头 2 人形事件 16:48:09（此前 16:48:02 亦有一次）。之后到探测时刻（次日 00:13）没有任何 person/vehicle/pet 事件；只有移动事件（镜头 1 为 339 条、镜头 2 为 352 条）。最后一次 vehicle 为 12-09 19:35（镜头 1）/ 12-18 09:09（镜头 2），最后一次 pet 为 12-18 16:12（镜头 1）/ 16:35（镜头 2）。
- 实时链路正常：两镜头帧计数 ~389,000，last_frame 在探测时 ~0.4s 内，motion_runs ~14,500，ai_runs 11,554 / 12,649，events 157 / 161，clips 157 / 161；recorder 为 ai_targets、open=false、armed=false、缓冲 ~10.9s；hub 正常无 stall。
- 证据边界：当前容器启动于 21:31（Round 44 部署），16:48 当时的容器日志不可得，判断依据是 SQLite 索引、事件表、运行时统计与 pipeline 计数。
- 处置：不改 Yard 的录像模式；回放页给出策略说明；KJ-R45-001 记录为 EXPLAINED/OBSERVING。

## 五、R44 更正与遗留

- 无对 Round 44 结论的更正；Round 44 实时墙（单 WebSocket 六路同屏）在本轮部署后保持正常（guard post 与截图 `live-*` 均 6 路在播）。
- 历史遗留：KJ-UI-R33-006（概览在线口径）OPEN；KJ-R34-003、KJ-R37-006、KJ-R44-001 OBSERVING；详见 `AUDIT-ROUND-45.md` 历史状态表。
- NOT_RUN：生产故障注入；Safari/Firefox 主题与同步；Yard 事件 ≥30 分钟现场观察（改用真实历史窗口：近 24 小时事件 + 60 分钟诊断）；生产窗口内 environment_change 与 confirmed_motion 自然正例；6 路同步生产验证；生产历史短片回填写入。

## 六、清理附录

| 范围 | 内容 | 结果 |
|---|---|---|
| 本地审计目录 | `git rm` 上一轮 `docs/audits/round-44`（5 个入库文件）+ 删除 2 个被忽略的 ZIP | 已清除；`docs/audits/` 现仅 `round-45/`、`README.md`、`MEDIA-PIPELINE-BASELINE.md` |
| 本地中间产物 | 删除 `runs/r44/`；删除 `runs/r45/{release57,review,shots-before,shots-after,__pycache__}` 共 244,682,079 B | `runs/` 当前 351,079 B；本轮交付物 8,249,071 B |
| 生产 | 删除镜像 `kanjia:v0.36.55` 与 `/tmp/kanjia-image-v0.36.57.tar`（含 sha/manifest） | 保留运行中 v0.36.57（`b31866dc`）与回滚 v0.36.56（`d7e96fb8`）；25 个数据库备份；`/vol5` 849 GB 可用（9%） |
| 云端工件 | 删除 Round 44 的 8 个 Actions 工件（885,136,995 B） | 剩余 12 个（1,330,851,244 B）：8 个受保护历史工件 + 本轮 4 个（CI 50355732047、release 50355740262） |

完整机器可读证据见 `ui-playback-round-45.json`（49,775 B，隐私扫描 0 命中）。
