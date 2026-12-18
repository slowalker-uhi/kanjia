# Round 41 报告：每个正常视频事件都有可播放的事件短片

- 交付版本：**v0.36.52**（commit `c88f0694d71790a5fa77382f1bab009e05e13b31`，tag `v0.36.52`，事件短片功能集）＋ **v0.36.53**（commit `c725805cea70d48dff8181a1fc4ac555b49ec609`，tag `v0.36.53`，旧短片大小标注 + 部署守卫短片检查）
- CI：`50226113176`（v0.36.52，成功）、`50229203459`（v0.36.53，成功）；Release：`50226117967`（v0.36.52，成功，5 资产，发布于 2026-12-18T04:40:39Z）、`50229210151`（v0.36.53，成功，5 资产，发布于 2026-12-18T05:05:52Z）
- 生产镜像（运行中）：`kanjia:v0.36.53` `sha256:ad7b46440b46648008d5bbf2cad480d3f4bdf50bd79a893455a2adc4f7e28d7f`，healthy，restarts=0，启动于 2026-12-18T05:09:54Z
- 回滚镜像保留：`kanjia:v0.36.52` `sha256:1bf8bf531e4ea31df66533d3a9893db4b5159354a81ecca3d5905fc1a9d0086c`
- 部署前备份：v0.36.52 `kanjia-20261218-124320.db`（digest `cd41cfc07492536b`）；v0.36.53 `kanjia-20261218-130846.db`（digest `e55a6efd68019566`）；生产现有备份 20 份保留
- 生产观察：BEFORE 探针 2026-12-18T04:41:21Z（v0.36.51）；AFTER 探针 2026-12-18T05:19:39Z（v0.36.53，uptime 583s）；事件盘点 05:40:43Z；截图 AFTER 约 05:2xZ；时区 UTC（Asia/Shanghai = UTC+8）
- 所有者配置：生产 `record_mode=ai_targets`、segment_sec 300、retain 10/30、AI 类别 person/vehicle/pet、前录 5s / 收尾 10s、回退开关、ai_fps 2 均**未被本轮改动**；本轮未删除/改写真实录像、事件、人物库、人脸、配置或 Release 资产。新增的事件短片配置 `event_clip_enabled=true / pre 5s / post 10s` 是 v0.36.52 的产品默认值（原配置无此键）。

## 一、用户成果表

| 用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 很多事件（尤其只有「移动」、按 AI 目标录像规则没有原始录像的事件）显示「当前无对应录像 · 无事件切片」，看不到任何片段 | v0.36.51 事件短片只在原始录像分段闭合后从分段中剪切；仅移动事件在 ai_targets 模式下没有原始分段 → 永远没有短片（生产 24h 事件 1018 条中 675 条 `none`） | 每个正常视频事件（移动、AI 目标、规则、object）在触发时登记短片任务，从同镜头压缩 GOP 环即时截取前录并收集收尾，独立写成短片文件；不依赖原始录像模式。事件卡片主状态显示「短片可播放」（旧「仅快照，无切片」不再把原始录像与短片混成一句） | v0.36.52 已发布并部署（v0.36.53 仍包含） | LAB 真实媒体 6/6 通过（含 `TestRealMediaEventClipFromRing` 2.19s、`TestRealMediaEventClipHEVC` 1.42s）；mock UI harness 69/69；**生产自然新事件正例 NOT_RUN**（部署后至 05:40:43Z 无新事件，最新事件 18291 在 04:20:50Z 部署前） | 生产自然正例待真实事件出现后确认；短片依赖事件发生时的同镜头可解码起始帧，缓存不足/解码中断时如实标记失败或部分，不会伪造 |
| 点开事件只能看到快照，或要跳去回放页找录像；短片不能直接看 | v0.36.51 事件详情只有快照/跳转回放，没有内嵌短片播放器 | 事件页 → 点任意有短片的事件卡片 → 详情内 `<video controls autoplay playsinline>` 直接播放短片；显示实际分辨率/编码/时长/大小；浏览器不支持源编码时自动走按需 H.264 兼容转码（`?codec=h264&h=720`），原短片文件不变 | v0.36.52 已部署 | 生产 v0.36.53 实测（事件 18286，motion，真实生产短片 2560×1440 HEVC）：桌面/390/320 三个视口 Chrome 首帧解码成功，`currentTime` 0.06–0.13s、`readyState=4`、点击到可播 626/416/431 ms；截图 `event-detail-clip-*`；兼容接口 HTTP 200 `video/mp4` 已探针验证 | 生产验证用的是既有旧短片（legacy clip），不是新环捕获管线；新管线短片播放由 LAB 真实媒体 + mock UI 覆盖 |
| 历史事件短片不齐；不知道哪些能补、哪些真的没有素材 | v0.36.51 补齐任务按最新优先、只找 `clip_path` 为空的事件，缺失/损坏文件不算候选；dry-run 只看路径非空就计为可生成 | 设置 → 备份与诊断 → 「事件短片补齐」：只读盘点（候选/可恢复/部分可恢复/确认无源/未知）、dry-run 不写盘、按游标公平分页、多分段拼接；真实生成后才计 ready/partial | v0.36.52 已部署 | LAB harness 覆盖补齐卡片与状态；生产只读盘点（24h 1018 / 7d 8014 / 全部 18284；状态 legacy_with_path 17585、none 699）；**生产实际补齐 NOT_RUN**（未写入） | 历史无源事件（如旧版仅移动事件）技术上无原始素材，不会伪造短片；生产批量补齐需所有者确认后执行 |
| 设置页看不到事件短片策略与真实占用；旧短片大小显示 0 B | v0.36.51 无事件短片设置项；短片占用混在其它口径里 | 设置 → 录像与存储 新增「事件短片」卡片（开关、前录 0–15s、后录 5–30s、默认 5/10s、真实短片数量/字节/24h 与估算），并明确不改原始录像模式；v0.36.53 起旧短片（未记录大小）标注「其中 N 段旧短片未记录大小」，不再显示 0 B | v0.36.52 / v0.36.53 已部署 | 生产探针 `event_clip_enabled=true/5/10`、`clips={total 17585, bytes 0, legacy 17585, pending 0, failed 0}`；截图 `settings-rec-*` | 旧短片实际字节未入库，无法回溯统计；新短片会真实计量 |
| 部署守卫不检查短片队列/失败 | v0.36.51 守卫只查录像/画质/策略 | `scripts/deploy_guard.py` 新增 `clip_verdicts`（pending≤100、failed==0、存储 24h/总字节），随 `check_recording` 输出 PASS/WARN；单测 3 条 | v0.36.53 已部署 | 两次部署 pre 13 PASS/0 FAIL、post 25 PASS/0 FAIL；v0.36.53 post 显示 `event clip queue pending=0 total=17585, failures none, storage 0.0 MB` | 守卫只读 API，不直接读 clips 目录 |

## 二、实现摘要

- **配置**（`internal/config/config.go`）：`Storage.EventClipEnabled`（默认 true）、`EventClipPreSec`（默认 5，范围 0–15）、`EventClipPostSec`（默认 10，范围 5–30）；与 AI 目标录像的前录/收尾完全独立。
- **录制器短片环**（`internal/recorder/clip.go`、`recorder.go`）：同镜头保留有界压缩 GOP 环（`ClipPre` 默认 5s、`ClipMax` 默认 12 MiB）；`SnapshotClipRing` 非破坏性取前录（不清空目标录像的 tail ring/音频环），`WriteClip` 把前录+后续帧写为短片；不影响连续/移动/AI 目标录像的现有写入路径。
- **短片任务**（`internal/runtime/clipcapture.go`）：`clipManager` 单 worker、队列 32、会话墙钟 4s、最多 6000 视频帧/4000 音频帧、写盘超时 60s；`registerEventClip` 挂在 motion/AI/rule 事件路径；`RetryEventClip` 支持失败重试。
- **存储**（`internal/store`）：events 新增 `clip_status/clip_error/clip_requested_from_ms/to_ms/clip_actual_from_ms/to_ms/clip_anchor_ms/clip_duration_ms/clip_codec/clip_width/clip_height/clip_bytes/clip_source/clip_updated_ms`（只加列）；`ClipUsage` 输出 total/bytes/count_24h/bytes_24h/pending/failed/unavailable/legacy。
- **历史补齐**（`clips_backfill.go` 重写）：`BackfillReport`（Candidates/Made/Partial/Skipped/Failed/Recoverable/Unavailable/Pending/Unknown/Bytes/DryRun/TookMS/NextAfterID/Errors），dry-run 零写入，公平游标，多分段安全拼接。
- **播放与兼容**：`GET /api/events/{id}/clip` 直接返回原短片（支持 Range）；`?codec=h264&h=720` 走现有 `StreamClipPlayback` 按需转码（并发 2，缓存，不改原文件）；`POST /api/events/{id}/clip` 重试/补齐。
- **事件状态**（`event_coverage.go`）：`clip_state` 生命周期 ready/partial/pending/failed/unavailable/blocked/missing，旧数据（有 clip_path 无 clip_status）按可读性判 ready/missing；`raw_status`/coverage 语义保持只描述原始录像。
- **前端**（`events.js`、`settings.js`）：事件卡片短片优先（▶ 时长/短片可播放/生成中/失败可重试/无可用素材/未开启录像/缺失），详情内直接播放 + 兼容回退 + 信息行；组内成员展开；待生成轮询 2.5s×20；设置页事件短片卡 + 补齐卡。
- **文档**：`CHANGELOG.md` v0.36.52/v0.36.53、`docs/release-notes-v0.36.52.md`、`docs/release-notes-v0.36.53.md`、`docs/ui-feature-map.md` 已更新。

## 三、验证与门禁

| 项目 | 结果 | 说明 |
|---|---|---|
| Go 门禁 | `GATE_DONE`（EXIT 0） | docker golang:1.26-bookworm：build、vet、`go test -p 2 -count=1 ./...`、race（face/store/runtime/httpapi/hub）；gofmt 修正 5 个新文件 |
| 真实媒体 LAB | 6/6 PASS | `TestRealMediaAITargetsIdleNoWrite`、`…AdjacentTargets`、`…HighBitrateRing`、`…HEVCAndHighBitrateBound`、`TestRealMediaEventClipFromRing`（2.19s）、`TestRealMediaEventClipHEVC`（1.42s） |
| Mock UI harness | 69/69 PASS | 事件短片卡片/详情/兼容回退/待生成/重试/组成员、短片设置卡、补齐卡、320/390 无溢出 |
| 守卫单测 | 30 tests OK | 含 `ClipChecks` 3 条（pending/failed/存储） |
| 静态门禁 | 通过 | `check_encoding` 889 文件 0 问题；`check_js_syntax` 23 文件 0 问题；`check_secrets --staged` 无发现 |
| 部署守卫 | pre 13 PASS/0 FAIL；post 25 PASS/0 FAIL（v0.36.52 与 v0.36.53 各一次） | post 含录像模式/预缓冲/短片队列/二进制身份；restarts=0，无 ERROR |
| 生产只读盘点 | 完成 | 见下节与 evidence JSON |

## 四、生产证据（只读）

- **配置未变**：6 镜头 configured/effective/applied 均 `ai_targets`（global 策略，rev 1/1）；3 路录像镜头 `ai_healthy=true`、`motion_ready=true`、`fallback=false`，预缓冲 12.2 / 12.8 / 12.1s，open=false；3 路未开启检测镜头 `detect_off`。`alerts=0`。
- **存储**：`bytes` 48,493,036,489；`bytes_24h` 3,722,021,915（278 段）；`recordings` 剩余 911,284,523,008 B；`clips={total 17585, bytes 0, count_24h 0, bytes_24h 0, pending 0, failed 0, unavailable 0, legacy 17585}`（旧短片无字节记录，v0.36.53 UI 标注未记录大小）。
- **事件盘点（05:40:43Z，只读 SQLite）**：

| 窗口 | 总数 | motion | person | vehicle | pet | object | legacy_with_path | none |
|---|---|---|---|---|---|---|---|---|
| 24h | 1018 | 929 | 66 | 1 | 22 | 0 | 343 | 675 |
| 7d | 8014 | 7412 | 530 | 1 | 71 | 0 | 7335 | 679 |
| 全部留存 | 18284 | 14993 | 2072 | 972 | 246 | 1 | 17585 | 699 |

- **部署后事件**：截至 05:40:43Z 无新事件（最新 18291，start 1797567650736 = 04:20:50Z，部署前）；因此「新管线在 ai_targets 下为仅移动事件自动生成短片」的生产自然正例标记 **NOT_RUN**。
- **生产浏览器验证（旧短片，v0.36.53）**：事件 18286（motion，clip_state ready，raw_status full）在桌面 1440×900、390×844、320×640 下点击卡片 → 详情视频真实解码播放（2560×1440 HEVC，`t` 0.06/0.13/0.13，`readyState=4`），点击到可播 626/416/431 ms；`/api/events/18286/clip` 200 `video/mp4` 831,342 B，兼容接口 200 `video/mp4`。
- **日志**：部署后 50 行，启动正常、3 路镜头连接、无 ERROR；仅 3 条 decode concealment WARN（count=1）与 401 过期 token WARN。

## 五、更正（Round 40 遗留）

- **R40 存储数字**：R40 报告引用的 `bytes_24h 4,419,161,607 / estimate 4,412,950,680 / estimate_continuous 27,658,800,000` 与 `runs/r40/probe-after.json`（02:17:08Z：4,325,217,720 / 4,320,269,131 / 20,973,600,000，373 段）及 R40 evidence JSON（4,415,615,105 / 4,406,363,859 / 24,202,800,000，388 段）是不同采样；本报告不猜测哪份正确，只并列记录，后续以同一次采样为准。
- **R40 范围口径**：R40 报告的 `round40_product`（445e8f2→90c21ff，27 files +1369/−191）不含 v0.36.51 提交（90c21ff→38c5c5f，4 files +47/−8）。Round 41 复审包使用显式 scope 标签：v0.36.51→HEAD 全量 39 files +7328/−3276、产品 34 files +2384/−97；v0.36.52→v0.36.53 7 files +84/−6。

## 六、清理附录

- **本地**：`git rm` round-40 审计文档 5 个（174,893 B）并删除 2 个不入库 ZIP（14,828,522 B）；删除 `runs/r40`（397,857 B）；删除 `runs/r41` 重中间产物 release52/release53/lab-ui/review/shots-before/shots-after/__pycache__（481,403,869 B）；合计 496,805,141 B；清理后 `runs/` 389,605 B；`docs/audits/` 只保留 `round-41`、`README.md`、`MEDIA-PIPELINE-BASELINE.md`。
- **生产**：删除旧镜像 `kanjia:v0.36.51`（`ac2b822d28d1`）、`kanjia:v0.36.50`（`a10662b825b9`）与 `/tmp/kanjia-image-v0.36.52.tar`、`v0.36.53.tar`（各 216,905,728 B）；保留运行中 `v0.36.53` 与回滚 `v0.36.52`，容器 healthy、restarts=0，20 份备份保留，`/vol5` 剩余 849G（9% 已用）。
- **云端**：删除 Round 40 的 6 个 CI/Release 工件（运行 50210783727、50207244180、50207249217，共 664,217,229 B）；剩余 16 个工件 1,774,597,537 B（Round 41 的 8 个 + 8 个受保护历史工件）；Release 资产未动。
- 详见 `event-clips-round-41.json` 的 `cleanup_manifest`。
