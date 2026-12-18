# Round 40 报告：智能录像真正可用——回看、解释与证据闭环

- 交付版本：**v0.36.50**（commit `90c21ff5328bed9c4b40db27f9a0024331b36a79`，tag `v0.36.50`）＋ **v0.36.51**（commit `38c5c5fb4dd8dbad262f2694080b600032e3371e`，tag `v0.36.51`，回放画质口径修正）
- CI：`50202466586`（v0.36.50，成功）、`50207244180`（v0.36.51，成功）；Release：`50202472495`（v0.36.50，成功，5 资产）、`50207249217`（v0.36.51，成功，5 资产）
- 生产镜像（运行中）：`kanjia:v0.36.51` `sha256:ac2b822d28d11d1c3df99b33b5d1d5ad11ff908d92ba73ea30046f45892cb44f`，healthy，restarts=0，启动于 2026-12-18T02:16:13Z
- 回滚镜像保留：`kanjia:v0.36.50` `sha256:a10662b825b9ffe7d3a21207957ea381d604846952d892195ef4ca9f35ac9136`
- 部署前备份：v0.36.50 `kanjia-20261218-094209.db`（digest `d24145c25bc12714`）；v0.36.51 `kanjia-20261218-101507.db`（digest `59a788bf94a5fde7`）；SQLite 完整性 ok；`/vol5` 剩余 909,313,863,680 B（9%）
- 生产观察：BEFORE 2026-12-18T01:35:18Z（截图）与 2026-12-17T17:26:11Z（探针，v0.36.49）；AFTER 2026-12-18T02:22:11Z（截图）与 02:17:08Z（探针，v0.36.51）；时区 UTC（Asia/Shanghai = UTC+8）
- 所有者决策：生产 `record_mode=ai_targets` 由所有者在设置页选择（audit 2819）；本轮**未改**录像模式、类别（person/vehicle/pet）、前录 5s / 收尾 10s、回退开关、计划、镜头开关、保留策略（10/30 天），未删除/改写真实录像、事件、人物库、人脸、配置或 Release 资产。

## 一、用户成果表

| 用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 某天没有录像时，回放页像坏了，只能自己猜去哪一天 | v0.36.49 回放页只显示「这一天没有录像」，无任何下一步入口 | 回放 → 空日/空窗：显示当前镜头状态（正在写入 / AI 目标待命预缓冲 N 秒 / 按计划暂停 / 故障回退 / 检测不可用）并给出「最近已保存」「前一个有录像的日期」「后一个有录像的日期」按钮，点击即定位到该片段并开始播放 | v0.36.50 已部署（v0.36.51 仍包含） | LAB UI harness T5 验证（点击最近 → 日期切到有录像的那天）；生产截图 `playback`（v0.36.51） | 相邻日期来自 `/api/recordings/neighbors`（按时间先后），不是日历上逐日扫描；无录像且无更早/更晚片段时不显示按钮 |
| 回放列表只按时间倒序，难以按「哪个时段有录像」浏览；跨越无录像区间时无声跳过 | v0.36.49 有列表与时间轴，但时间轴空白不区分「无录像」与「只有事件」；列表无事件列；无跳过提示 | 回放 → 列表列新增「事件」（人/车/宠标注数），时间轴空白区分「未保存录像」「有事件但未保存」「索引查询失败」；新增「自动跳过无录像」（默认关），到段尾若下一段有缺口，默认提示「跳到下一段」，开启后自动跳过并提示「已跳过未保存的 X」；重叠前录不再重复播放（下一段从上一段结束处起播） | v0.36.50 | LAB UI harness T5（`pbSkip` 默认未勾选、列表事件列、空日提示、查询失败提示）；生产截图 `playback` 与 flow（事件→回放→返回） | 自动跳过默认关闭，避免改变用户既有观看习惯；时间轴色条在 ≤ 某宽度下按 1px 精度显示 |
| 回放画质菜单显示 720p/1080p，用户以为录像被降到了 720p | v0.36.50 菜单只写「720p 默认」，不说明是兼容转码，也看不到存储分段真实编码/分辨率/码率 | 回放 → 画质菜单改为「480p/720p/1080p 兼容转码」「原画（原始文件不转码）」，时间轴标题旁显示所选分段真实信息：「分段 HEVC 2560×1440 · … · 播放 720p 兼容转码（H.264）」或「原始 HEVC 直出（不转码）」 | v0.36.51 已部署 | LAB UI harness 51/51（`playback.segment_source_info`、`playback.quality_labels`）；生产 AFTER 截图 | 「原画」直接使用原始文件，HEVC 在支持设备上直出，不支持设备由浏览器决定 |
| 事件详情只说「有切片/仅快照」，看不到事件本体的前录/收尾是否完整，也不知道「前录按钮」是否真的有录像可播 | v0.36.49 事件详情只显示原始录像状态与切片状态；「从已保存的前录开始」在前录不存在时也可能出现 | 事件 → 详情「本次录像范围」：要求窗口（首次命中 − 前录 ~ 最后确认 + 收尾）、实际覆盖秒数、可用区间、缺失区间（最多 8 处并注明截断）、分段数；覆盖未知时显示「—」而非 0/x；历史事件（无策略快照）显示「历史策略窗口未知」；「从已保存的前录开始」只在服务端确认存在早于事件开始的可读区间时出现 | v0.36.50 | LAB UI harness T3（`events.coverage_spans`、`events.no_media_hint`、前录按钮仅在确认时显示）；生产事件 18231/18235 全量覆盖，18209 部分覆盖含缺失区间 | 事件本体覆盖与「前录/收尾完整」是两个独立维度；`raw_status=full` 仅表示事件本体窗口被可读分段覆盖 |
| 存储设置页的镜头卡只显示「已闭合 24h」，空闲镜头显示「正在写入：0 B · 0 帧」，无法判断当前是否正常 | v0.36.49 只要存在录像器统计就显示「正在写入」，健康/待命/回退状态缺失 | 设置 → 录像与存储：24h 卡片显示「已开启录像 N 路 / 共 M 路」与「假设连续录制约 X/天（按当前原生码率估算，非实测）」；每镜头卡按「已开启录像 / 未开启录像」分组，显示当前原生源（分辨率/编码/fps/kbps/最高能力）、最近实际录像（时长/质量/时间）或「尚无本次会话实际录像」、最近保留的录像、健康状态（待命中 · 预录可用 N 秒 / 写入停滞 / 故障回退 / 目标未录成 / 检测不可用）、24h 画质分布条、以及「查看已保存录像」直达回放深链 | v0.36.50 | LAB UI harness T1（无「正在写入 0 B」、分组、估算行、健康文案、source_stale 徽标）；生产 AFTER 截图 `settings-storage`；probe-after v0.36.51：`recording_enabled=3`、`estimate_continuous_24h_bytes=20,973,600,000`、空闲镜头 `open=null`、`alerts=0` | 24h 字节为「与窗口相交的已闭合分段整文件字节（含跨窗口段，不含正在写的段）」，与 `bytes_24h_estimate`（按窗口估算）口径不同，界面已分别标注；估算基于当前原生码率，非实测 |
| 相机页无法区分「预缓冲待命」「目标触发录制」「收尾中」「故障回退」「等待起始帧」「目标未录成」 | v0.36.49 相机页只有粗粒度状态 | 相机页镜头卡（展开后）显示统一状态：预缓冲·预录可用 N 秒 / 目标录制中 / 收尾中 / 等待起始帧 / 故障回退·移动录像中 / 检测不可用 / 目标未录成；画质行显示当前原生源与最近实际录像、最高能力与观察时间；`#/cameras?lens=…` 可直达并展开对应镜头 | v0.36.50 | 生产 AFTER 截图 `cameras`；LAB UI harness T2（`?lens=` 深链展开与画质行） | 预缓冲秒数来自录像器环形缓冲，短于 1s 显示为 0 |

**未完成/开发中**：无「仅 LAB/仅 API」功能冒充产品成果；两轮发布均在正式生产部署并完成生产操作验证。

## 二、开发与发布

### 2.1 本轮改动（v0.36.50，commit `90c21ff`，26 files +1323/−184）

- **后端（C）**
  - `internal/httpapi/event_coverage.go`：`missingIntervalsFull`（缺失区间最多 8 段并返回截断标记）、`gapPending`（仅当缺口晚于开放分段起点且开放分段新鲜 ≤60s 才判 pending）、`RawStatus` 改用缺口判定；策略覆盖使用 `available_spans` / `missing_truncated` / `first_available_ms` / `pending_until_ms`；事件本体覆盖与要求窗口语义分离。
  - `internal/store/events.go`：`EventCoverage` 新增 `FirstAvailableMS`、`AvailableSpans`、`MissingTruncated`（不加 omitempty，显式 false）、`PendingUntilMS`。
  - `internal/runtime/record_quality.go`：`recordQualityStaleMS = 15s`，`evaluateRecordQuality(..., nowMS)` 在原生源最后帧超过 15s 时输出 `source_stale`（「原生源已停止：最后观察到画面是 N 秒前」）；`RecordQualityStates` 传入当前时间。
  - `internal/httpapi/storage.go`：`storageSummary` 新增 `recording_enabled`、`estimate_continuous_24h_bytes`；`lensUsageRow` 新增 `mode_state`、`health`、`latest`；`recorderHealthRow`/`segmentBrief` 类型。
  - `internal/store/cameras.go`：`SegmentNeighbors(ctx, lensID, tMS)`（prev / next / latest / oldest / count）。
  - `internal/httpapi/handlers_cameras.go`：`GET /api/recordings/neighbors?lens&t` → `{lens,t,count,prev,next,latest,oldest,open,mode}`；`router.go` 注册路由。
  - `internal/runtime/ai.go`：`recordAIEvent` 在策略版本/模式/前收尾变化时拆分事件（`eventPolHas/Rev/Pre/Post/Mode` 快照比较）；目标帧确认走 `ExtendEventConfirm` 刷新 `last_confirm_ms`，非目标帧仍 `ExtendEvent`。
  - `scripts/deploy_guard.py`：`DB_PROBE` 新增 `recent_targets`/`recent_target_segments`；`recording_verdicts()` 校验 applied vs effective、policy revision 匹配、回退需 `motion_ready`、连续录制需新鲜写段、AI 空闲需新鲜原生源与足够预缓冲（预热期容忍）、近期目标要求窗口实际覆盖（开放新鲜分段可覆盖缺口）、motion 空闲需新鲜源；`check_recording` 读取 `/api/settings` 与 `/api/health`；`Guard.sh` 缺 RC 行按失败处理。
  - `scripts/test_deploy_guard.py`：27 个用例（空闲预缓冲、预缓冲不足、预热、源过期、模式不匹配、策略版本不匹配、回退无 motion、目标窗口覆盖/未覆盖、motion、计划暂停、开放段、告警等）。
- **前端（A/B）**
  - `playback.js`：空日/空窗状态与 `loadEmptyState`（调用 `/api/recordings/neighbors`，按状态给出说明与按钮）；`goToSegment`；`renderQuick`（最早/最近）；`pbSkip`「自动跳过无录像」（默认关）；`nextStart`（重叠前录不重复播放）；`preloadNext` 跳过被完全覆盖的下一段；列表新增「事件」列（`segEvents`）；`loadDay` 失败时 `pbStripHint` 与 `tl.setData(..., {queryFailed})`。
  - `timeline.js`：`queryFailed` 状态、仅有事件的琥珀色标记条、提示文案三态（查询失败 / 有事件但未保存录像 / 未保存录像）。
  - `events.js`：`coverageBlock` 重写（要求窗口、实际覆盖、可用区间、缺失区间与截断提示、未知显示「—」）；`preStart` 取自服务端 `first_available_ms`；`noMedia` 与 `mediaHint`；无录像时隐藏「跳转回放」。
  - `settings.js`：`storageHealthText`；`storageLensCard` 重写（当前原生源、最近实际录像、最近保留录像、健康、24h 统计、分布条、`#/playback?lens=…&day=…&t=…` 深链）；`renderRec` 24h 卡片与分组卡片、估算行、写入速度（历史估算）说明。
  - `cameras.js`：`savedMediaText` 通用前缀、`source_stale` 徽标与提示、观察时间、最高原生能力行。
  - `util.js`：`fmtB` 单位改为 B/KiB/MiB/GiB/TiB（与「GB/GiB 口径统一」一致）。
  - `lensstate.js`：`RECORD_QUALITY_LABEL.source_stale = "录像：原生源已停止"`。

### 2.2 v0.36.51（commit `38c5c5f`，4 files +47/−8）

- `playback.js`：画质菜单文案改为「兼容转码 / 原画（原始文件不转码）」；新增 `#pbSegInfo` 与 `segInfoText(s)`，显示所选分段存储编码/分辨率/码率与当前播放方式（HEVC 直出 / 原始文件直出 / Np 兼容转码）；`loadDay` 清空该行；画质切换 toast 同步。
- `ui_harness.py` 新增 2 个断言（51/51）；`CHANGELOG.md`、`docs/release-notes-v0.36.51.md`、`docs/ui-feature-map.md` 更新。

### 2.3 提交、CI、Release、部署

| 版本 | commit | CI | Release | 镜像内二进制 | 生产镜像 | 启动时间 (UTC) |
|---|---|---|---|---|---|---|
| v0.36.50 | `90c21ff5328bed9c4b40db27f9a0024331b36a79` | 50202466586 ✓ | 50202472495 ✓ | `6f39a16bec546aa2e34e9c8ff806249af943aaabb677b5dde6d404fd1261b49e` | `a10662b825b9…` | 2026-12-18T01:43:21Z |
| v0.36.51 | `38c5c5fb4dd8dbad262f2694080b600032e3371e` | 50207244180 ✓ | 50207249217 ✓ | `9d9f24aa62cdb9659ed4c50c65edd7db5e532b59c8b9ff8a609f823de9fa42af` | `ac2b822d28d1…` | 2026-12-18T02:16:13Z |

- 部署均走 `guard.py pre → deploy5x.py → guard.py post`：v0.36.50 pre 13 PASS / 0 FAIL、post 22 PASS / 0 FAIL；v0.36.51 pre 13 PASS / 0 FAIL（备份 `59a788bf94a5fde7`）、post 22 PASS / 0 FAIL，3 路录像镜头 PASS_IDLE（预缓冲 10.5 / 13.4 / 13.0 s），二进制哈希匹配，业务计数 5 相机 / 3 人物 / 22 人脸 / 3 标签 / 8614 段不变，0 条新 ERROR。
- 生产配置在两次部署后保持不变（ai_targets，segment_sec 300，retain 10/30，classes [person,vehicle,pet]，pre 5，post 10，fallback true，ai_fps 2）。

## 三、验证证据

### 3.1 门禁与测试

- Go 全量门禁（docker golang:1.26-bookworm，`runs/r40/check.sh` → `gate.log`）：build / vet / `go test -p 2 -count=1 ./...` 全部 ok（store 7.089s；race：store 122.805s、runtime 27.668s、httpapi 72.784s、face、hub）；gofmt 仅既有未格式化文件；`GATE_DONE` EXIT=0。
- 真实媒体（ffmpeg 5.1.9 合成 H.264/HEVC，`runs/r40/real_media.log`）：`TestRealMediaAITargetsIdleNoWrite` 0.85s、`TestRealMediaAITargetsAdjacentTargets` 3.27s、`TestRealMediaAITargetsHighBitrateRing` 1.39s（frames=300 input_bytes=19,290,256 ring_bytes=14,072,156 gops=11 buf_ms=10,950 src_kbps=10,363）、`TestRealMediaAITargetsHEVCAndHighBitrateBound` 3.78s；ok 9.297s，4/4 PASS。
- `deploy_guard` 单测：27 tests OK。
- UI harness（mock API + 真实 Chrome，`runs/r40/ui.log`）：51/51 PASS（含 v0.36.51 新增 `playback.segment_source_info`、`playback.quality_labels`）。
- JS/编码：`check_js_syntax` 23 文件 0 问题；`check_js_imports` 22 文件 / 86 exports 0；`check_encoding` 879 文件 0；`py_compile` 通过。

### 3.2 生产验收（v0.36.50，2026-12-18T01:53:17Z 探针）

- 自然目标触发（部署后真实发生）：事件 18231（person，09:47:26 本地）与 18235（pet，09:51:17 本地）在 `recording-lens-1`，`coverage.status=full`（required == covered：17512/17512、20248/20248），`policy_pre_ms=5000`、`policy_post_ms=10000`、`policy_rev=1`；新分段 `094716.mp4`（1,518,868 B）与 `095104.mp4`（2,467,270 B）；`ffprobe`：HEVC 2560×1440 + Opus 48kHz 单声道，25.009521 s，789,225 bps；`ffmpeg -c copy -f null -` 退出 0。
- 记录状态：3 路录像镜头 `record_quality=verified_max`（observed hevc 2560×1440，fps 14.99/14.99/20.03，kbps 920/997/312）；录像器空闲 `open=false`、预缓冲 13.5/12.1/12.3 s；`alerts=0`；`storage` 行 `open=null`。
- 24h 存储：bytes_24h 4,419,161,607 B（388 段）、bytes_24h_estimate 4,412,950,680 B、`recording_enabled=3`、`estimate_continuous_24h_bytes=27,658,800,000`（按当时三路原生码率估算约 27.66 GB/天）、bytes_per_day 5,102,497,539、days_left 178.1。
- 事件 18209（person）为 `partial`：required 43,526 ms、covered 22,071 ms，缺失 `[1797556642026, 1797556663481]`（该镜头在事件要求窗口内确有未保存片段，如实显示而非 0/完整）。

### 3.3 生产验收（v0.36.51，2026-12-18T02:17:08Z 探针，重启后 44s）

- 3 路录像镜头 `verified_max`：observed HEVC 2560×1440，fps 14.96 / 15.01 / 19.99，kbps 837 / 789 / 316；`saved_*` 为空（重启后尚无闭合分段，界面显示「尚无本次会话实际录像」）；预缓冲 10.5 / 13.4 / 13.0 s；`alerts=0`。
- 存储：`bytes_24h=4,325,217,720`（373 段）、`bytes_24h_estimate=4,320,269,131`、`estimate_continuous_24h_bytes=20,973,600,000`、`recording_enabled=3`；`face_consistency` 只读检查：checked 22 / consistent 12 / suspect 1 / missing 0 / unsupported 9 / unknown_model 14 / needs_review 10（未做任何修改）。
- 生产日志：部署后仅 WARN（decode concealment frames、截图会话关闭导致的 live ffmpeg POC 告警）与 INFO ai event，无 ERROR/panic。
- 探针（02:17:08Z）时 v0.36.51 刚重启 44s，尚无自然目标事件；v0.36.50 的自然正例（18231/18235）不跨版本冒充 v0.36.51 的结果。

### 3.4 生产 BEFORE/AFTER 截图与操作流程

- BEFORE：v0.36.49（3c19d60），67 张 + 3 条流程；AFTER：v0.36.51（38c5c5f），67 张 + 3 条流程；全部 `overflow_px=0`（含 320px）。
- 事件→回放→返回（click→首帧 / 首帧）：桌面 1630→1879 ms（首帧 801→821 ms）；390px 1581→1582 ms（721→661 ms）；320px 1562→1576 ms（622→620 ms）；跳转状态均为「已定位到事件时间」，视频 `1280×720`（默认 720p 兼容转码）正常播放；回放页新增 `#pbSegInfo` 显示分段真实 HEVC 2560×1440 与兼容转码说明（v0.36.51）。
- 截图包：`KANJIA-UI-ROUND-40-v0.36.51.zip`（147 条目、141 PNG、索引 134 张 = BEFORE 67 + AFTER 67、laboratory 7 张 + results.json、SHA256SUMS 覆盖全部成员除自身）。

### 3.5 数据修正（对 Round 39 报告的更正）

- `diffs/round-39.patch` 与 `diffs/since-v0.36.47.patch` 字节相同（165,458 B，sha256 前缀 `27b459d0b59e`）是因为二者都是「产品代码、排除 docs/audits」的同一差异；Round 40 复审包在 `meta/scope.json` 明确区分 product/full 口径并分别生成补丁。
- v0.36.48 → v0.36.49 实际差异为 4 files / +21 / −1（Round 39 报告写 +6/−0，已在本轮 GITHUB-REVIEW-ROUND-40.md 更正）。
- 24h 留存结构（Round 40 开工前快照）：2560×1440 HEVC 118 段 2,843,808,917 B 覆盖 31,259,466 ms；低分辨率（640×360 / 864×480）557 段 3,049,723,619 B 覆盖 165,336,610 ms；合计 675 段 5,893,532,536 B 覆盖 196,596,076 ms。低分辨率占 82.5% 段数、51.7% 字节、84.1% 覆盖时长——这是历史低档录像，不是本轮 ai_targets 造成的，不能据此推断当前画质。
- 若按当前三路原生码率连续录制 24h，假设约 16.945 GB/天（15.78 GiB/天）；界面以「按当前原生码率估算，非实测」标注。

## 四、未完成与限制

- **生产相邻目标正例 NOT_RUN**：生产自然触发只验证了单次目标（18231、18235），相邻两次目标（前一段正常收尾后 0.5–2s 内出现第二目标）未在生产发生；该场景由 `TestRealMediaAITargetsAdjacentTargets`（真实 ffmpeg 合成媒体）与单元测试覆盖，标记 LAB_VERIFIED，不冒充 PROD_VERIFIED。
- **v0.36.51 自然正例 NOT_RUN**：v0.36.51 仅改动前端画质标注与文档，部署后探针时（44s）无自然目标事件；其前端行为由 UI harness 51/51 与 AFTER 截图覆盖。
- **历史人脸一致性**：只读检查显示 22 条中 10 条 needs_review（9 unsupported + 1 suspect）；按约定不做自动修改，需所有者明确授权后另行处理（KJ-R38-005 仍 OBSERVING）。
- **历史低分辨率录像**：24h 分布中 557 段低分辨率是历史数据，本轮的「低占用解释」界面如实呈现，不自动清理、不改写。
- **事件覆盖的「可读」定义**：`readableFile` 为「存在、非空、可打开」的索引级检查，不逐帧解码；界面注明「索引可读不等于逐帧解码」，完整解码仅在抽样/真实媒体实验中执行。
- **环境限制**：所有 Go 门禁与真实媒体测试在 docker golang:1.26-bookworm 内执行（本机无 Go/ffmpeg），CPU 4 核 / 内存 6 GiB / 容器 ≤6 预算内完成；云端 CI/Release 为 GitHub-hosted runner。

## 附录 A：清理记录（摘要）

- 本地：删除 `runs/r39`（963,489 B）与 `runs/r40/{release50,shots-before,shots-after,lab-ui,review}`（v0.36.50 收尾 251 MB；v0.36.51 收尾 251,150,109 B）；`docs/audits/round-39` 5 个跟踪文件随 `38c5c5f` 删除，忽略的 ZIP 2 个（CODE-REVIEW-PACK-ROUND-39 2,453,845 B、KANJIA-UI-ROUND-39-v0.36.49 12,070,498 B）本地删除；`docs/audits/` 仅保留 `round-40/`、`README.md`、`MEDIA-PIPELINE-BASELINE.md`。
- 生产：删除 `/tmp/kanjia-image-v0.36.50.tar`、`/tmp/kanjia-image-v0.36.51.tar`；`docker rmi kanjia:v0.36.48`、`kanjia:v0.36.49`；保留运行中 `kanjia:v0.36.51` 与回滚 `kanjia:v0.36.50`；未做任何 prune；真实录像、数据库、备份、配置未触碰。
- 云端：删除 Round 39 的 10 个 artifact（1,107,861,169 B）与 v0.36.50 的 4 个 artifact（443,754,271 B）；剩余 12 个（1,330,519,720 B）= v0.36.51 的 4 个 + 8 个受保护历史 artifact；Release 资产未动。
- 机器可读清单见 `smart-recording-review-round-40.json` 的 `cleanup_manifest`（含 `v03651` 小节）。

## 附录 B：交付物清单（docs/audits/round-40，共 7 个文件）

1. `ROUND-40-REPORT.md`（本文件）
2. `AUDIT-ROUND-40.md`（统一登记册，含历史条目）
3. `UI-UX-ROUND-40.md`
4. `GITHUB-REVIEW-ROUND-40.md`
5. `smart-recording-review-round-40.json`（脱敏证据包）
6. `KANJIA-UI-ROUND-40-v0.36.51.zip`（生产 BEFORE/AFTER 截图 + LAB + 索引 + SHA256SUMS，gitignore）
7. `CODE-REVIEW-PACK-ROUND-40.zip`（固定 commit 白名单源码快照 + 产品/全量 diff + 发布元数据，gitignore）
