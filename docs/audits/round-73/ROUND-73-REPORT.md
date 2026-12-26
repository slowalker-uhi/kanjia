# Round 73 报告 — 实时页稳定 / 待机上限 + 事件短片中断与重剪 + 音频时间线（v0.37.3 → v0.37.4 → v0.37.5）

- 轮次：Round 73（2026-12-26 → 2026-12-27，Asia/Shanghai）
- 性质：**只读生产健康巡检（v0.37.2）+ BEFORE 108 张 → 实时页稳定性与事件短片两条根因审计 → 用户确认 D1/D2 与实时墙待机策略 A → 三次发布、生产部署（v0.37.3 / v0.37.4 / v0.37.5）→ 生产验收与 AFTER 108 张 → 审计归档**。本轮有用户可见变更，属产品轮次。
- 产品版本：**v0.37.5**（tag `v0.37.5` → `12a502c92c15c6135a48d9cc3185fd7e1860a138`；回填 `ef51db45c93febc05d10fe5ed5c887bf6ec56b0c`；产品提交 `6349bf7` / `6d95763`）；本轮还发布 **v0.37.3**（`dc267a3`；回填 `1888d44`）、**v0.37.4**（`b681316`；回填 `36c03cf`）；基线/回滚 **v0.37.2**（`af222f4`）
- 仓库：`slowalker-uhi/kanjia`；收尾前 `main` HEAD = `ef51db4`（`docs: backfill the v0.37.5 release notes asset table`）；本轮收尾 docs 提交见 `git log -1`
- 时间线（UTC）：12-26 12:01:44 只读基线（v0.37.2）→ 12:08–12:15 事件详情 404 风暴（22 次）→ 12:15:39–12:20:33 BEFORE 108 张 → 12:21:52–12:25:53 实时页 240.7 s 观察 → 12:02–12:05 事件短片审计 → 批次 1 提交（13:23）→ v0.37.3 Release 14:04:50 / 部署 14:07:58 → rc2 二轮根因 14:41–15:0x → 批次 2/3 提交（14:54–16:16）→ v0.37.4 Release 16:52:34 / 部署 16:57:53 → 批次 4 提交（17:56）→ v0.37.5 Release 18:23:31 / 部署 18:29:17 → 300 s 实时观察 18:30:19–18:35:26 → 15 分钟静置至 18:44:17 → AFTER 108 张 18:52:56–19:01:35 → 对比 19:07:14 / ZIP 19:07:22
- 结论：三条用户可见线全部在生产验证：① 实时页 camera-2 两路反复黑屏重连（**KJ-R73-002**，P1）经三轮根因（CPU 假设被推翻 → `sink.put` 阻塞音频饥饿死锁 → 音频 Ogg granule 100 ms 钳位时间线 0.90×）在 v0.37.3 / v0.37.4 / v0.37.5 分阶段修复，v0.37.5 生产 300 s 两路各 1 会话 **296.74 s**、0 skipped/starved、hub drops Δ0；② 待机 `policy_idle` 镜头 3 次重试上限 + 「重连」按钮（**KJ-R73-001**，v0.37.3）；③ 事件页「短片生成失败 · 原始可用」把重启/关机中断误报（871/874）改为「短片生成中断 · 原始可用」+ pending 自愈 + 启动自动限速重剪 + `GetEvent` 回读回退（**KJ-R73-006/007/008**，v0.37.4；recoverable 898→35、playable 27,441→28,014）。v0.37.5 观察 ERROR 0 / panic 0 / open 告警 0 / ffprobe 6/6 / RestartCount 0。

## 一、生产可见变化（用户成果）

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
| --- | --- | --- | --- | --- | --- |
| 实时页 camera-2 两路 720p 每 26–40 s 黑屏重连（**KJ-R73-002**，P1；三轮根因：CPU 假设被推翻 → `sink.put` 阻塞音频饥饿死锁 → 音频 Ogg granule 100 ms 钳位时间线 0.90×） | v0.37.2（`af222f4`）：240.7 s 观察 C2L1 9 / C2L2 7 会话（4.8–51.5 s），client 13 / **starved 6**，6 次 `viewer stalled waited=15s`，15 条 skipped frames，hub drops 919→1043；每次结束前 `skipped frames` + `audiofeed: closed` | v0.37.3 降载（live 专用 `-preset ultrafast`）、3 s skip 收口、客户端退避/slow 立即重订/控制队列；v0.37.4 `livePutWait` 等待期间继续推音频 + 视频 120 帧缓冲 + `livePutBound=2s`、`audiofeed: idle`、`viewer_sub_drops`；v0.37.5 `opusMaxGapSamples=48000`（1 s）。**入口**：实时页（`#/live`）分屏，无需操作 | v0.37.5，Release run `51988972915`（publishedAt 2026-12-26T18:23:31Z）；2026-12-26T18:29:17Z 飞牛生产部署（`kanjia:v0.37.5`，running/healthy，RestartCount=0）；`/api/version` = v0.37.5 / 12a502c | v0.37.5 生产 300 s 观察（18:30:19–18:35:26Z）：camera-2/lens-1 与 lens-2 各 **1 个会话 296.74 s**（页面关闭才 `reason=client`，46,691,933 / 46,631,422 B），camera-1 296.741 s；`sink full 0`、`viewer stalled 0`、`skipped 0`、`audiofeed idle 0`、`hub drops Δ0`（全部相机）、`viewer_sub_drops 0`、WS `state_slow 0`；15 min 静置 ERROR 0 / open 告警 0 / ffprobe 6/6；AFTER live 8/8 截图 6 格直播 | 第一推力（源 ~4 s 周期空窗 + 突发）仍在；F3（`-r 15` / 降源档）未做（画质不动）；VAAPI 仍不可用（KJ-R73-005 OPEN/DEFERRED）；camera-1 上游偶发 `closed by peer`（KJ-R73-003 OBSERVING） |
| 待机 `policy_idle` 镜头（camera-4 不可达）在观看窗口内无限重试（**KJ-R73-001**，P2） | v0.37.2：240 s 观察 36 次重试（服务端 69 条 miss WARN），无上限、无「已停止」态、无重连按钮；131 s 窗口 56 条 WARN（~3.2 s/条） | v0.37.3：3 次重试后停止自动重连，tile 徽章「已停止」（warn）、遮罩「已重试 3 次，仍未连接」+「按策略待机 · 自动重连已停止，点「重连」再试」+「重连」按钮（`@media (hover:none)` ≥44 px）；点击清 `gaveUp/fails/lastState` 后重新请求；`fa242f0` 把 `UNAVAILABLE` 停止也计入上限。**入口**：实时页（`#/live`）待机分屏遮罩与「重连」按钮 | v0.37.3，Release run `51958181602`（publishedAt 2026-12-26T14:04:50Z）；2026-12-26T14:07:58Z 生产部署（`kanjia:v0.37.3`，healthy，RestartCount=0）；v0.37.5 沿用 | v0.37.3 生产 180 s：4 次尝试（**36.07 s**）后进入「已停止」，36–180 s 无新拨号；180.28 s 点击「重连」→「连接超时，正在重试（第 1 次）」+ 新 miss 日志；v0.37.5 AFTER probe：`stopped_count 1`、标题/副文案/按钮齐全、点击 →「按需连接」、saved 顺序不变、solo 1 格；AFTER 8/8 live 截图 `stopped_badges 1 / retry_visible 1`；LAB 32 项 0 失败（命中盒 239×44） | 不可达待机镜头仍会先自动尝试 3 次（约 20–36 s）才停止；15 min 观察 camera-4 miss 10 条（3 次自动 + 1 次手动点击，预期） |
| 事件页「短片生成失败 · 原始可用」把重启/关机中断误报为生成失败（**KJ-R73-006/007/008**，P2） | v0.37.2：全库 29,385 事件中 **874** 条失败桶（2.97%）= 857 `restart` + 14 `shutdown` + 3 `no_anchor`，真失败 0；871 条是进程重启/关机把 pending 记成可恢复失败；pending 可停数小时（29385/29390 停 8.0/3.5 min）；backfill 每小时 8 条且不可观测，部署后 0 条日志 | v0.37.4：`eventclip.js` 把 `restart`/`shutdown`/`stale_pending` 显示「短片生成中断」，真失败仍「短片生成失败」；`clipcapture` 静默路径回写 `recoverable/shutdown` / `publish_lookup_failed` + WARN；`RecoverStalePendingClips`（5 min，启动 + 每小时）；`GetEvent` 读不到时回退 `wdb`；`startupClipDrain` 启动后自动限速重剪（200/批、≤10 轮、10 分钟预算、settle 后再排一次）；`clip backfill` 每次可见、每小时 limit 8→30。**入口**：事件页（`#/events`）卡片「短片生成中断 · 原始可用」/「原始部分可用」、事件详情状态词「生成中断」与错误文案「服务重启导致生成中断」 | v0.37.4，Release run `51977936223`（publishedAt 2026-12-26T16:52:34Z）；2026-12-26T16:57:53Z 生产部署（`kanjia:v0.37.4`，healthy，RestartCount=0）；v0.37.5 沿用 | 生产 v0.37.4：recoverable **898→35**（2 分钟内；仅 `no_anchor` 35）、playable **27,441→28,014**、unavailable 110→520（`no_source`）、interrupted 0；drain 5 轮 scanned 1000 / interrupted 895 / made 543 / partial 23 / failed 35 / unavailable 410 / pending 0 / 110,026 ms；`clip backfill` 5 行 + `clip startup drain` 1 行；0 failed / 0 ERROR；v0.37.5 AFTER probe 事件页 47 卡 0 interrupted / 0 failed（均 playable）；`eventclip.js` 资源断言 + `module.eventclip` + `eventclip_test.mjs` 6 用例 + LAB 卡片「短片生成中断 · 原始部分可用」 | 35 条 `no_anchor` 仍按「生成失败」显示（KJ-R73-009 OBSERVING）；stale-pending 兜底每小时一次（≤ ~65 min）；生产 AFTER 时已无 interrupted 行，中断卡片状态由资源断言/单测/LAB 覆盖；`backfillOne` 的 `partial` 双重计数（既有）；generic 阶段可能顺带扫 ≤200 条 legacy 行 |
| 事件详情偶发 404 生产复现并被放大（**KJ-R72-002** / **KJ-R67-007** / **KJ-R68-008**，P2） | v0.37.2：12:08–12:15Z 22 次 `event detail not found`（`max_id=29382` 钉住，`visible_read=false visible_write=true`），9 个事件 ID 404 但 DB 存在；BEFORE 108 张 console 28 / HTTP 12 全部由此引起（+ 已知 thumb 404）；run1 1 张截图失败 | v0.37.4：`GetEvent` 在 `ErrNotFound` 时回退 `wdb` 再查（`internal/store/events.go`，同 `FindToken` 模式）；`clipcapture` 的 publish lookup 也受益。**入口**：事件页/事件详情 | v0.37.4 / v0.37.5，同上部署 | v0.37.4 观察窗口 0 条 `event detail not found`、0 HTTP 4xx；v0.37.5 15 min 0 条、AFTER 108 张 **0 console / 0 HTTP**（BEFORE 28/12）；`TestGetEventFallsBackToWriteHandleOnReadMiss` 单测 | `alerts: segment end went backwards`（KJ-R68-009）本轮仍复现 6 次，未修（P3，观察） |

- 不产生用户可见变化、如实记录：**KJ-R73-003**（camera-1 上游 `closed by peer` / `read tcp`，自动恢复 1.4–1.5 s，OBSERVING）、**KJ-R73-004**（实时客户端健壮性，v0.37.3 修）、**KJ-R73-005**（VAAPI 不可用，OPEN/DEFERRED）、**KJ-R73-009**（`no_anchor`，OBSERVING）、**KJ-R73-010 / KJ-R73-012**（音频时间线 / `sink.put` 死锁根因，v0.37.5 / v0.37.4 修）、**KJ-R73-011**（`/api/ai` + `/api/models` 404，P3 OPEN）；**KJ-R71-002** 旧令牌 401 复现 4 次；**KJ-R68-009** 复现 6 次。
- 未触及：数据库 schema、配置文件、录像/检测逻辑、新页面或一级导航；无新依赖。

## 二、本轮范围与决策

- 范围：① 开工前只读生产健康巡检（v0.37.2）+ BEFORE 108 张生产截图 + 240.7 s 实时页现场观察；② 两条根因审计（实时页播放稳定性 `audit.md` / `rc2/rootcause2.md`；事件短片 `events-clip-audit.md`）；③ 实现批次 1–4（实时页 / 待机 / 事件短片 / 音频时间线）；④ LAB 隔离验收；⑤ 三次发布、生产部署、观察与生产验收；⑥ AFTER 108 张 + 对比 + 截图 ZIP；⑦ 审计文档归档。
- **决策 D1（用户确认）**：事件短片文案「短片生成中断 · 原始可用」（`restart`/`shutdown`/`stale_pending` → 中断；真失败仍「生成失败」）。
- **决策 D2（用户确认）**：重启后自动限速重剪被中断的短片（启动 drain + 每小时 backfill），保留手动「再次重试」。
- **实时墙待机策略 A（用户确认）**：待机（`policy_idle`）镜头自动重试 3 次后停止，显示「已停止」+「重连」按钮；活跃镜头不设上限。
- 延后不做：F3（`-r 15` / 降源档，画质不动）、VAAPI 驱动安装、活跃镜头重试上限、integration 工作流、KJ-R72-009 / KJ-R72-010 文案项。

## 三、发现：只读健康巡检与两条根因审计

### 3.1 只读基线（v0.37.2，2026-12-26）

- 观察窗口：部署启动 `2026-12-26T10:02:36Z` → 快照 `2026-12-26T12:01:44Z`（**119.1 min**）；日志读取至 `12:01:47Z`。
- 结论：**ERROR 0 / panic 0 / HTTP 5xx 0**；WARN 74 全部可归因；未发现 P0/P1 新问题；草拟并合并为 **KJ-R73-001..012**。
- 日志（`docker logs --since 2026-12-26T10:02:36Z --timestamps kanjia`，1094 行）：INFO 1019 / **WARN 74** / ERROR 0 / OTHER 1；HTTP 401×4、404×2、5xx 0；panic 0。WARN 归因：camera-4 待机按需拨号 56、decode concealment 3、decode queue full 3、旧令牌 401 4+4（`/api/system/info` ×2、`/api/events/stream` ×1、`/api/events/29195/clip` ×1）、`/api/ai` + `/api/models` 404 2、camera-1 断连 2。
- API / 业务：11 个只读 GET 全部 200；`/api/health` ok（uptime 7154 s，last_restart 12-25 23:14 v0.37.0 计划内）；`/api/version` v0.37.2 / af222f4；C1/C2 `online=true` `policy_idle=false` `running=true` `record_subs=1` `reconnects=0`；**C3/C4/C5 `policy_idle=true` `online=false` `running=false` `record_subs=0`**；open 告警 0；lens-states C1 recording/frames_flowing、C2L1 stream_available/idle_by_mode、C2L2 recording/frames_flowing、C3/C4/C5 policy_idle/record_off；AI ready（runtime 1.32.0 / cpu）、faces ready（persons 3 / faces 34）；4 块盘 health passed、reallocated 0。
- DB / 存储 / 录像：`quick_check=ok`、`journal_mode=wal`、`foreign_key_check=0`、27 表；DB 21,286,912 B / WAL 4,120,032 B / shm 65,536；counts cameras 5 / lenses 6 / segments 7799 / events 29380 / persons 3 / faces 34 / face_labels 3 / alerts 65 / users 1；近 1 h 53 段 / 106,030,190 B；近 2 h 136 段 / 306,508,494 B；0 error 段 / 0 open 段；最新 3 路 × 2 段 ffprobe **6/6 可播**（HEVC 2560×1440 + opus，15.5–17.1 s）；`/api/storage` free 905,908,867,072 / 1,000,047,902,720（90.6%）、days_left 406.3、capacity_paused false、clips 27,326。
- 资源：CPU 85.71%、内存 1.693 GiB / 15.35 GiB（11.03%）、PIDs 185；容器进程 kanjiad 1 + ffmpeg 3 + ffprobe 0（/proc 第一 argv 精确匹配）；宿主机 load 1.46/2.06/1.82、mem available 4,523 MB、uptime 27 天；磁盘 844 GB 可用（10%）；无 OOM。
- BEFORE 采集窗口（12:08–12:15Z）：**22 次 `event detail not found`**（`max_id=29382` 全部相同，`visible_read=false visible_write=true`）；9 个事件 ID 404 但 DB 存在（29385/29387/29389/29390/29391/29393/29394/29395/29396）；约 12:15Z 读快照恢复。BEFORE run1 107/108（`event-detail-mobile-dark` 404 超时），修补 `open_event_detail`（最多 4 张卡重试）后 run2 **108/108**；`verify-before.json`：console 28 / HTTP 非预期 12（expected 16）/ pageerror 0 / overflow 0；异常全部来自 404 风暴 + 已知 thumb 404。**KJ-R67-007 / KJ-R68-008 / KJ-R72-002 放大复现**。
- 证据：`runs/r73/prod-baseline.md` / `prod-baseline.json`、`runs/r73/live-observe.md` / `live-observe.json`、`runs/r73/logs-capture-window.json`、`runs/r73/before/verify-before.json`；脱敏副本见本目录 `round-73-health-audit.json`。

### 3.2 实时页稳定性根因（两轮）

- **一轮（`runs/r73/audit.md`）**：240.7 s 现场观察 + 131 s 日志窗口，camera-2 两路每 26–40 s 以 `reason=client` 结束并 0.5 s 内重启，结束前有 `live: skipped frames to catch up` + `audiofeed: closed`；hub drops 919→1043；camera-1/3/5 稳定。当时推断 CPU libx264 饱和（VAAPI 不可用），提出 P1-a/b/c + P2-a/b；另发现 camera-4 无限拨号、客户端健壮性问题、camera-1 上游 `closed by peer`。
- **v0.37.3 之后（`runs/r73/rc2/rootcause2.md`）**：v0.37.3 未解决 KJ-R73-002。rc2 只读探针（solo 单路也复现，排除共享 WS/带宽；60 s CPU 探测 mean 192.1% / max 260.99%，**排除 CPU 饱和**）；`/proc` + 线程 dump 显示故障 ffmpeg **CPU 0%、f0=65536、f1=0、f3=0**、唯一阻塞线程 `read(fd=3)`（audio 输入）、主线程 `clock_nanosleep` → 机制链：`sink` 满 → 关键帧进 `sink.put` 阻塞（15 s）→ 循环不再读 `sub.Events()` → 不再 `feed.push` 音频 → ffmpeg audio fd 3 断流阻塞 → 不再读视频 stdin → sink 永不排空 → 12 s 客户端 watchdog（`client`）或 3 s 收口（`skipped`）。源有周期空隙：camera-2 每 ~4 s 一个 ~0.5 s 空窗 + 突发（`audio_age` 峰 481–482 ms；camera-1 ≤50 ms）。
- **二轮修复后（v0.37.4）仍 starved**：死锁消除（`audiofeed: idle` 0、`reason=client` 0、drops 565→58），但 camera-2 仍每 ~15 s `starved` → 二轮根因里标「可疑现象」的**音频 Ogg granule 100 ms 钳位**被批次 4 LAB feeder 证实（3/3：granule 0.896–0.899、starved @17.88 s；改 1 s 后 granule 0.999–1.000、45 s 稳定）。
- 证据：`runs/r73/audit.md`、`runs/r73/rc2/rootcause2.md` / `rootcause2.json`、`runs/r73/impl/batch4-notes.md`、`runs/r73/impl/batch4/out/final-*.json`。

### 3.3 事件短片根因（`runs/r73/events-clip-audit.md`）

- 874 条失败桶：**857 `restart` + 14 `shutdown`**（871 = 99.7%，进程重启/关机把 pending 记成可恢复失败）+ 3 `no_anchor`；`cut_failed` / `mux` / `no_frames` / `queue_full` **0 条**；14 个 restart 簇（最大 164 条；簇内最早 start 距重启 0–601 min，pending 积压数小时）；`failed_task_gen` gen 1 = 871（从未重剪）；566/874 有同镜头可读原始段，308 无重叠。
- 静默路径：`clipcapture.process()` 在 `Stopping()` 静默 return；`GetEvent` 出错或 `ClipTaskGen` 不匹配时删临时文件直接返回（不回写状态、不打日志）；`GetEvent` 走读连接池会读到滞后快照（与 KJ-R72-002 同源）。探针时事件 29385（pending 8.0 min）、29390（pending 3.5 min）而同期 camera-2 事件 16–20 s ready。
- 回收不可观测：backfill 只在 `tick%12==0`、`limit=8`、只在 `Made+Partial>0` 打日志；`EventsClipCandidates` 未排除 `unavailable`（`clip_path=''` 永久留在候选集）；v0.37.2 部署后日志 0 条 `clip backfill`。
- 证据：`runs/r73/events-clip-audit.md`、`runs/r73/events-clip.json`。

## 四、改动清单（v0.37.3 / v0.37.4 / v0.37.5）

### 4.1 决策

见第二节（D1 文案、D2 自动重剪、待机策略 A）。

### 4.2 产品提交（均在 `main`）

| 批次 | 提交 | 标题 | 主要文件 |
| --- | --- | --- | --- |
| 1（v0.37.3） | `f4dea45` | `fix(live): cut CPU transcode load and recover cleanly from starved streams` | `internal/runtime/{encoder.go,encoder_test.go,live.go,live_end_test.go,live_shared.go,live_skip_test.go}`、`internal/httpapi/{handlers_live_ws.go,handlers_live_ws_test.go}`、`livews.js` |
| 1 | `2c4c8ff` | `feat(web): cap policy-idle live retries at 3 with a reconnect button` | `v-monitor.css`、`lensstate.js`、`views/live.js`、`scripts/testing/lensstate_test.mjs` |
| 1 | `fa242f0` | `fix(web): count UNAVAILABLE stops toward the standby retry cap` | `lensstate.js`、`views/live.js`、`lensstate_test.mjs` |
| 2（v0.37.4） | `d214514` | `fix(clip): persist shutdown/lookup failures and recover stale pending clips` | `clipcapture.go`、`runtime.go`、`store/events.go`、`clip_r73_test.go`、`events_clip_r73_test.go` |
| 2 | `72fa9f4` | `feat(clip): drain interrupted clips after restart and expose backfill logs` | `clips_backfill.go`、`runtime.go`、`store/events.go`、`clips_backfill_r73_test.go`、`events_clip_candidates_r73_test.go` |
| 2 | `10d2f28` | `fix(web): show interrupted clips as 短片生成中断` | `eventclip.js`（新）、`views/events.js`、`eventclip_test.mjs`（新）、`.github/workflows/ci.yml`、`scripts/gate.sh` |
| 2 | `a5daf30` | `fix(clip): catch restart-interrupted clips once the settle window passes` | `clips_backfill.go`、`clips_backfill_r73_test.go` |
| 2 | `6a59e61` | `fix(clip): cover the event tail in the post-restart settle wait` | `clips_backfill.go` |
| 2 | `2202c6b` | `fix(clip): keep each candidate once when the interrupted phase fills a pass` | `clips_backfill.go`、`clips_backfill_r73_test.go` |
| 3（v0.37.4） | `2ca1c70` | `fix(live): keep audio flowing while the video sink waits and bound the put wait` | `live.go`、`live_put.go`（新）、`audiofeed.go`、`hub/hub.go` |
| 3 | `6f7e12f` | `test(live): cover the bounded keyframe wait, queue policy and idle audio feed` | `live_put_test.go`（新）、`live_stall_test.go`、`hub/viewer_sub_drops_test.go`（新） |
| 3 | `b4542b6` | `fix(live): raise the audiofeed idle threshold above the Ogg page cadence` | `audiofeed.go`、`live_put_test.go` |
| 4（v0.37.5） | `6349bf7` | `fix(live): keep the audio timeline on gaps so the muxer stops throttling video` | `audiofeed.go`、`docs/design-notes.md` |
| 4 | `6d95763` | `test(live): cover the camera-2 source pause in opusSamples` | `audiofeed_test.go` |

发布提交：`dc267a3`（`chore(release): v0.37.3`）+ `1888d44`（回填）；`b681316`（`chore(release): v0.37.4`）+ `36c03cf`（回填）；`12a502c`（`chore(release): v0.37.5`）+ `ef51db4`（回填）。每次 release 提交只多 4 个文档（`CHANGELOG.md`、`README.md`、`docs/release-notes-v0.37.x.md`、`docs/ui-feature-map.md`），未改 `docs/audits/`。

### 4.3 实现要点

- **实时（v0.37.3，`f4dea45`）**：`encoder.go` 新增 `h264LiveArgs`（仅 live 通道 `-preset ultrafast`；`h264Args` 本身不动，回放/导出/WebRTC 保持 `veryfast`）；`live.go` `liveSkipBound=3s`、纯函数 `liveFrameStepFor`（跳过非关键帧，3 s 无关键帧 `reason=skipped` 收口）、`newVideoSink` 深度 24→48、`liveOutputIsWarn` 对 `client`/`skipped` 不打 WARN；`handlers_live_ws.go` `wsCtlQueue=32` + `wsLive.ctl` + `wsSub.slow`（`state:"slow"` 真正送达）、自行结束补发 `ended`；`livews.js` `recoverAttempt`、`_recover` 指数退避 500–8000 ms + 抖动、`MUX_HUB.reconnects++`、`onServerState("slow")` 立即重订（`"closed"` 有意忽略）、ping 超时 25 s→45 s。
- **待机上限（v0.37.3，`2c4c8ff` + `fa242f0`）**：`lensstate.js` `LIVE_STANDBY_MAX_RETRIES=3`、`liveStandbyRetry`、`liveStandbyAttempt`、`liveTileConnectHint` 新增 `stopped` 分支（徽章「已停止」warn dot、遮罩「已重试 3 次，仍未连接」+「按策略待机 · 自动重连已停止，点「重连」再试」、`action:"retry"`）；`views/live.js` `gaveUp` Set、`paintStoppedTile`、`data-role="retry"`「重连」按钮（点击清 `gaveUp/stopped/fails/lastState` 后 `syncStreams()`）、`reconnectAll` 清 `gaveUp`；`v-monitor.css` `@media (hover:none)` ≥44 px；`fa242f0` 让 `syncStreams` 对 `UNAVAILABLE` 停止也计一次（防振荡）。
- **事件短片（v0.37.4，`d214514` / `72fa9f4` / `10d2f28` / `a5daf30` / `6a59e61` / `2202c6b`）**：`clipcapture.go` `Stopping()` → `SetEventClipStatusGen(..., "recoverable", "shutdown")`；publish lookup `GetEvent` 出错 → WARN `event clip publish lookup failed` + `recoverable/publish_lookup_failed` + 删 part；`stalePendingClipAge=5m`；`store/events.go` `GetEvent` 在 `ErrNotFound` 时回退 `wdb`（同 `FindToken`）；`RecoverStalePendingClips`（启动 + 每小时 `tick%12==0`）；`clips_backfill.go` `startupClipDrainWithin(clipSettle)`（200/批、≤10 轮、10 分钟预算、ctx 绑定）+ settle + 20 s 再排一次；中断行优先 + 去重（`ClipInterruptedErrors=["restart","shutdown","stale_pending"]`）；`EventsClipCandidates` 排除 `unavailable`；`clip backfill` 每次 `Scanned>0` 打日志（scanned/interrupted/made/partial/failed/unavailable/pending/bytes/ms）；`backfillRecent` limit 8→30、`ErrStorageBusy` Debug→Info；`eventclip.js`（`CLIP_INTERRUPTED_ERRORS`、`clipInterrupted`、`clipFailedWord`、`clipErrorText`、`clipLabel`、`clipStateText`）；`views/events.js` 导入；`CLIP_ERROR_LABEL` 补 `shutdown`/`stale_pending`/`publish_lookup_failed`；`eventclip_test.mjs` 6 用例接入 CI 与 `gate.sh`。
- **实时死锁（v0.37.4，`2ca1c70` / `6f7e12f` / `b4542b6`）**：新 `live_put.go`：`livePutWait`（select 同时等 `sink.in` 与 `sub.Events()`，等待期间音频 `feed.push`、视频进 120 帧 `livePutBuffer`，`livePutQueueStepFor` 处理溢出/关键帧重启）、`livePutBound=2s`、`livePutWarnAfter=1s`（Info `live: sink full, waiting for room`）、超时 WARN `live: viewer stalled, closing the stream` + `reason=starved`；`videoSink.put` 删除；`audiofeed.go` `audiofeed: idle`（2 s 阈值、5 s 限频；`b4542b6` 把 1 s 提到 2 s 以避开 Ogg 1 s 页节奏误报）；`hub.Stats.ViewerSubDrops`（`viewer_sub_drops`，`/api/system/info` 的 `live[]`）。
- **音频时间线（v0.37.5，`6349bf7` / `6d95763`）**：`audiofeed.go` `opusMaxGapSamples=48000`（1 s @48 kHz），`opusSamples` 上钳位 4800（100 ms）→ 48000；超过 1 s 的异常停顿仍钳位；`audiofeed_test.go` 覆盖 500/560 ms 空窗、1 s 边界与上限。

### 4.4 测试

- **静态（最终 `b4542b6` / 批次 4）**：`check_js_syntax` 33 files 0 problems；`check_js_imports` 32 files / 220 exported names 0 problems；`check_frontend_assets` OK（186 CSS tokens, 9 stylesheets）；`check_encoding` 1055 files 0 problems；`check_secrets` 1086 items no findings。
- **Node**：7 套件（lensstate / player / coordinator / workbench / workspace / theme / eventclip）**144 pass / 0 fail**（新增 `eventclip_test.mjs` 6、`lensstate_test.mjs` +7）。
- **Go**（Docker `golang:1.26-bookworm`，`-p 2`）：`go build ./...`、`go vet ./...` OK；`go test -count=1 -p 2 ./internal/runtime/... ./internal/httpapi/... ./internal/hub/... ./internal/web/...` → runtime ok 21.910 s、httpapi ok 40.514 s、hub ok 18.231 s、web ok 0.005 s；`go test -race -count=1 ./internal/runtime/` ok 77.300 s；新测试见批次 1–4 说明（`live_skip_test.go`、`live_end_test.go`、`encoder_test.go`、`handlers_live_ws_test.go`、`live_put_test.go`、`live_stall_test.go`、`viewer_sub_drops_test.go`、`clip_r73_test.go`、`events_clip_r73_test.go`、`clips_backfill_r73_test.go`、`events_clip_candidates_r73_test.go`、`audiofeed_test.go`）。
- **LAB（隔离，已清理）**：
  - 稳定性（5 路合成 HEVC：3×720p + 2×480p，60 s/组）：`--nvr-cpus 1.25` 改前 CPU mean 127.2% / skipped 6 行 47 帧 / 1 重连 / drops 49 → 改后 125.0% / **0 skipped / 0 重连 / 0 drops**；`1.1` 改前 112.7% / skipped 39 帧 / 3 重连 / drops 116 → 改后 **82.5%（~27% 降）** / skipped 3 帧 / 1 次 `reason=skipped`（1.1 s 后重订）/ 1 次 client 重连 / drops 35（如实：1.1 核未到 0 skip）。
  - 待机上限（`lab-mode.json`）：32 项 0 失败（36.1 s 停止、点击重连 4→8、390/320 命中盒 239×44、溢出 0、saved 顺序不变、solo 1 格）。
  - 死锁对照（`lab-deadlock.md`，2.0 核）：改前 f0=65536 最长 100.4 s、8 次会话全 client、drops 341/230/341；改后 20 会话 / 20 结束 = client 15 + starved 5、`viewer stalled` 5（均 `waited=2s`）、`audiofeed: idle` 0、`f3_max 166824`、hub drops 0、`viewer_sub_drops` 0。**生产 ~28 s 循环在 LAB 未稳定复现（NOT_REPRODUCED，合成源平滑）**。
  - 短片 LAB（批次 2，1 路合成 H.264）：pending → `docker restart` → `recoverable/shutdown` → 卡片「短片生成中断 · 原始部分可用」0 page error → 重启后 **112.2 s** 自动重剪为 `partial`（57,336 B / 5,597 ms）→ 无 pending；日志 `clip backfill scanned=1 interrupted=1 …`、`clip startup drain passes=1 29517 ms` / `passes=2 110782 ms`；0 ERROR。
  - 音频时间线 LAB（批次 4 feeder，ffmpeg 5.1.9-0+deb12u1 同生产）：`gap-clamp`（100 ms）granule 0.896–0.899、3/3 starved @17.88 s、sink 满 48 @13.9 s、f0=65536 @14.6 s；`gap-noclamp`（1 s）granule 0.999–1.000、3/3 45 s 稳定、0 skipped；`gap-clamp-24000`（0.5 s）0.984 仍 2/3 skip；`smooth` 0.999–1.000 3/3 稳定。

### 4.5 门禁与 CI

- 本地：静态 5 项、Node 144/0、Go build/vet/test/race、`check_secrets.py --staged`（pre-commit）均通过。
- CI（GitHub Actions `ci` 工作流，全部 success）：

| 提交 | run id | 说明 |
| --- | ---: | --- |
| `2c4c8ff` | `51953892279` | 与 `f4dea45` 同 push（`f4dea45` 无独立 run） |
| `fa242f0` | `51954254289` | — |
| `dc267a3` | `51957107501` | v0.37.3 release 提交 |
| `1888d44` | `51959277542` | v0.37.3 回填 |
| `10d2f28` | `51964599491` | 与 `d214514` + `72fa9f4` 同 push |
| `a5daf30` | `51965063883` | — |
| `6a59e61` | `51965839584` | — |
| `2202c6b` | `51966513176` | — |
| `6f7e12f` | `51969859501` | 与 `2ca1c70` 同 push |
| `b4542b6` | `51973991306` | — |
| `b681316` | `51976832976` | v0.37.4 release 提交 |
| `36c03cf` | `51978657487` | v0.37.4 回填 |
| `6d95763` | `51986009948` | 与 `6349bf7` 同 push |
| `12a502c` | `51987552421` | v0.37.5 release 提交 |
| `ef51db4` | `51989824153` | v0.37.5 回填 |

- Integration workflow：**NOT RUN**。

## 五、验证汇总（静态 / Node / Go / LAB）

见 4.4：静态 5 项通过（编码 1055 文件 0 问题）、Node 144/0、Go build/vet/test/race ok、LAB 稳定性/待机/死锁/短片/音频 feeder 全部通过（其中「LAB 稳定复现生产 28 s 循环」为 NOT_REPRODUCED）、CI 15 个 run 全 success。生产验证见第六、七节。

## 六、发布与部署（三次）

### 6.1 发布（GitHub Release）

| 版本 | tag → commit | Release run / publishedAt | 资产（字节 / sha256 前缀） | manifest `in_image_binary` | 独立发布二进制 vs 镜像内 |
| --- | --- | --- | --- | --- | --- |
| v0.37.3 | `v0.37.3` → `dc267a310deb7049cb101541f483347931586c64` | `51958181602` / 2026-12-26T14:04:50Z | `kanjiad-linux-amd64` 22,809,328 `ce650b73…`；`kanjia-media-core-linux-amd64` 1,026,336 `da464fcb…`；`kanjia-image-v0.37.3.tar` 215,141,376 `336f24c0…`；manifest 897 `1716a167…` | `b5e036d16831b6819a772999644ec5185d8d92333e226339bc9c02205fd22165`（22,805,040 B） | 差 **4,288 B**（同类已知） |
| v0.37.4 | `v0.37.4` → `b681316424b838934ab35c6ada8b0bd5167a85f9` | `51977936223` / 2026-12-26T16:52:34Z | `kanjiad` 22,842,192 `5e4c5bc1…`；media-core 1,026,336 `da464fcb…`；image tar 215,152,128 `16c607df…`；manifest 897 `f94a159d…` | `a42d97eacfaceddd75c4417e76ae1450c97b464ab49f369b45add85fbdef091d`（22,837,904 B） | 差 **4,288 B** |
| v0.37.5 | `v0.37.5` → `12a502c92c15c6135a48d9cc3185fd7e1860a138` | `51988972915` / 2026-12-26T18:23:31Z | `kanjiad` 22,842,192 `701b6c71…`；media-core 1,026,336 `da464fcb…`；image tar 215,152,640 `26f4be3f…`；manifest 897 `165b72a2…` | `b9be709c6087eace8fba34014fbbaa9a89e35fa7c1891886ce385c095cd7f383`（22,837,904 B） | 差 **4,288 B** |

- 三次发布均为 7 项资产（二进制、media-core、image tar 及各自 `.sha256`、manifest）；`.sha256` 与同名资产一致；manifest `commit` = tag commit；`go version -m` 的 `vcs.revision` = tag commit、`vcs.modified=false`；GitHub Release 正文经 REST API 回填为与 `docs/release-notes-v0.37.x.md` 逐字节一致（len 5036 / 8941 / 2878，`verify equal: True`）。
- 本地重建交叉校验（三次）：本机 `docker build` 的镜像内二进制与 CI manifest 同尺寸、只差 **40 字节（GNU build-id，偏移 928–1015）**，build settings 一致；rust helper `da464fcb…` 一致；生产部署的是 **CI Release tar**（两端 tar sha256 一致：`336f24c0…` / `16c607df…` / `26f4be3f…`）。
- 已知差异：runner image id 与生产 image id 不同（跨守护进程，已知）；独立发布二进制与镜像内差 4,288 B（同 R71/R72，按 manifest `in_image_binary` 校验）。

### 6.2 部署与 guard

| 版本 | 部署启动（UTC） | 生产镜像 ID | 备份（restore_ready） | guard pre / post | 回滚 |
| --- | --- | --- | --- | --- | --- |
| v0.37.3 | 2026-12-26T14:07:58.496092812Z | `sha256:e5b2f3d06bd34deed630c553217640068b790c225a6833e0055f90f905e4763a` | `bk-20261226-220641-v0.37.2`（21,438,464 B，age 3,225 ms） | 0 / 0 failures（post ×2） | `v0.37.2` |
| v0.37.4 | 2026-12-26T16:57:53.91564576Z | `sha256:c0bd264f5f60d30724e2b556b30f60bb0bda99b571ef1e1a838dd918f813a353` | `bk-20261227-005639-v0.37.3`（21,553,152 B，age 6,662 ms） | 0 / 0 failures（post ×2） | `v0.37.3` |
| v0.37.5 | 2026-12-26T18:29:17.402774805Z | `sha256:53d3aef4736c603801c6e6bba5bd4283a703b3862a3c15bfa7f10afa896d977c` | `bk-20261227-022808-v0.37.4`（21,790,720 B，age 6.2 s） | 0 / 0 failures（post ×2） | `v0.37.4` |

- 三次切换均：备份 `.env` 与 `docker-compose.yml`，写 `KANJIA_TAG=v0.37.x`，`docker compose up -d --no-build`；`running/healthy`，RestartCount=0；`/api/version` = 对应版本 / commit；前端资源版本串 `?v=v0.37.x`（无上一版残留）；`lensstate.js` / `live.js` / `livews.js` / `eventclip.js` / `events.js` 资源断言符合（v0.37.3 起 `LIVE_STANDBY_MAX_RETRIES`、`data-role="retry"`、`recoverAttempt`、45000；v0.37.4 起 `eventclip.js` 2606 B、`CLIP_INTERRUPTED_ERRORS`、`短片生成中断`、`shutdown`/`stale_pending`/`publish_lookup_failed`；`/api/system/info` 的 `live[]` 含 `viewer_sub_drops`）。
- `deploy_guard.py post --expect-version` 三次均 0 failures：version、binary sha、DB integrity、counts 5/3/34/3 保留、无空库 bootstrap、无新 ERROR、3 路录像镜头、coverage parity PASS、event clip queue pending=0（v0.37.4 起含 clip files verified 27504/27504 refs missing=0、pipeline heartbeat 3 lenses 2147 frames）。
- 前端缓存：本轮未改 `sw.js`（`CACHE_REV="r72-v1"` 保持）；SW 缓存名 = `CACHE_REV + "-" + BUILD`（`?v=v0.37.x`）→ 每次发布自动换缓存名，无需升 `CACHE_REV`。

### 6.3 部署后观察（三次，15 分钟静置）

| 项 | v0.37.3（14:07:58Z→14:23:26Z，15.47 min） | v0.37.4（16:57:53Z→17:13:45Z，15.87 min） | v0.37.5（18:29:17Z→18:44:17Z，15.0 min） |
| --- | --- | --- | --- |
| 日志行 / INFO / WARN / ERROR | 312 / 283 / 29 / **0** | 349 / 278 / 71 / **0** | 115 / 100 / 15 / **0** |
| panic / HTTP 5xx / 4xx | 0 / 0 / 0 | 0 / 0 / 0 | 0 / 0 / 0 |
| WARN 归因 | camera-4 miss 24；decode concealment 3；`viewer stalled waited=15s` 1 + `ffmpeg output starved` 1 | `viewer stalled waited=2s` 28 + `ffmpeg output starved` 28；camera-4 miss 10；decode concealment 3；decode queue full 2 | camera-4 miss 10；decode concealment 3；decode queue full 2 |
| open 告警 / DB | 0 / quick_check ok；segments 7835、events 29460；WAL 11,692,592 B、DB 21,438,464 B | 0 / ok；segments 7854、events 29534；WAL 4,128,272 B、DB 21,667,840 B | 0 / ok；segments 7882、events 29603；WAL 3,357,832 B |
| 录像 / ffprobe | 新增 C2L1 2 / C2L2 3 段；最新 6/6 可播 | 新增 C2L2 11 / C2L1 2 段；最新 6/6 可播（15.8–18.3 s） | 新增 C2L1 5 / C2L2 8 段；最新 6/6 可播（15.7–20.5 s） |
| 资源 | CPU 96.05%、mem 1.578 GiB（10.28%）、PIDs 184、ffmpeg 3、load 1.25/1.46/1.58 | CPU 39.60%、mem 1.826 GiB（11.90%）、PIDs 188、ffmpeg 3、load 2.01/1.93/1.96 | CPU 80.89%、mem 1.668 GiB（10.87%）、PIDs 186、ffmpeg 3、load 1.75 |
| AI / 人脸 / 磁盘 | ready / ready / 844 GB 可用（10%） | ready / ready / 843 GB 可用（10%） | ready（runtime 1.32.0）/ ready（queue 0）/ 843 GB 可用（10%） |
| RestartCount | 0 | 0 | 0 |

### 6.4 实时页生产验收（三次 AFTER + BEFORE 对照）

| 项 | BEFORE v0.37.2（240.7 s） | AFTER v0.37.3（186.5 s） | AFTER v0.37.4（246.7 s） | AFTER v0.37.5（306.6 s） |
| --- | --- | --- | --- | --- |
| camera-2 会话 | C2L1 9 / C2L2 7 | C2L1 7/6、C2L2 6/6（13 starts / 12 ends） | 30 starts / 28 ends（各 15/14） | C2L1 1、C2L2 1（**296.74 s**，页面关闭才 `client`） |
| 会话时长 | 4.8–51.5 s | 17.7–39.6 s | 14.1–26.8 s | 296.74 s |
| 结束原因 | client 13 / starved 6 | client 8 / skipped 4 | **starved 28** | 0（仅页面关闭 client） |
| viewer stalled / skipped | 6（waited=15s）/ 15 行 27 帧 | 0 / 12 行 17 帧 | 28（waited=2s）/ 28 行 34 帧 | **0 / 0** |
| sink full / audiofeed idle | — | — | 29 / 0 | **0 / 0** |
| hub drops（camera-2） | 919→1043 | 0→565 | 0→58 | **Δ0**（全部相机） |
| camera-4 待机 | 36 次 / 240 s，无上限 | 4 次尝试，36.07 s 停止；180.28 s 点击重连 | 35.43 s 停止；240.53 s 点击重连 | 3 次后停止；300.38 s 点击 → 第 1 次重试 |
| C1/C3/C5 | 稳定 | 稳定 | 稳定 | 稳定（C1 296.741 s） |
| 结论 | — | 待机上限 PASS；KJ-R73-002 未解决（CPU 已排除） | 死锁消除；仍每 ~15 s starved（第一推力未除） | **KJ-R73-002 修复通过** |

- v0.37.5 300 s 观察明细（`runs/r73/release-deploy/v0375/observation-summary.json`）：console 0 / pageerror 0 / requestfailed 0；WS 1 条（sent 44 / recv 5499，`state_slow 0`）；`live: session end` 于页面关闭时：C2L1 296,740 ms / 46,691,933 B、C2L2 296,740 ms / 46,631,422 B、C1 296,741 ms / 46,434,683 B（均 `reason=client`）；`sink_full_total 0`、`viewer_stalled []`、`audiofeed_idle_total 0`、`keyframe_wait_buffer_full 0`、`keyframe_wait_restarted 0`；`viewer_sub_drops` 全 0；camera-4 miss 10（+ 关闭后 2 条，待机预期）。
- v0.37.3 60 s CPU 探测：容器 CPU mean 192.1% / max 260.99%（12 核，未饱和）；8 个 ffmpeg = 3 个源摄入 + 5 个 live 转码全部 `ultrafast` → 转码降载生效、CPU 不是瓶颈；该次探测仍出现 1 次 `viewer stalled waited=15s` + `reason=starved`。

### 6.5 事件短片生产验收（v0.37.4，只读）

| 指标 | BEFORE（16:42:07Z，v0.37.3） | AFTER early（16:59:52Z） | AFTER 15 min（17:13:54Z） | v0.37.5 probe（19:02:26Z） |
| --- | ---: | ---: | ---: | ---: |
| total | 29516 | 29523 | 29534 | 29616 |
| playable | 27441 | 28003 | **28014** | 28096 |
| generating | 0 | 0 | 0 | 0 |
| recoverable | **898** | **35** | **35** | 35 |
| unavailable | 110 | 520 | 520 | 744 |
| none | 1067 | 965 | 965 | 741 |
| recoverable 按 error | restart 881 / shutdown 14 / no_anchor 3 | no_anchor 35 | no_anchor 35 | no_anchor 35 |
| interrupted | 895 | 0 | 0 | 0 |

- 启动 drain（16:58:04–16:59:30Z）：`clip backfill` 5 轮 scanned 1000 / interrupted 895 / made 543 / partial 23 / failed 35 / unavailable 410 / pending 0 / bytes 1,138,789,754；`clip startup drain passes=5 made=543 partial=23 failed=35 unavailable=410 ms=110026`（16:59:46Z）；`clip backfill failed` 0、`event clip publish lookup failed` 0、`recovered stale pending tasks` 0、`stale pending clip recovery failed` 0、`event clip status update failed` 0、ERROR 0。
- 结论：recoverable **898 → 35**（仅 `no_anchor`），验收线「1 小时内 <50」在 2 分钟内达成；playable +573；unavailable 110→520（`no_source`）；interrupted 0。生产抽查最新 5 条事件详情全部 200、`clip_state=ready`；drain 后无 `restart`/`shutdown`/`stale_pending` 行，故「短片生成中断」卡片状态字段无法在生产抽查，由 `eventclip.js` 资源断言 + `eventclip_test.mjs` 6 用例 + LAB 覆盖。

### 6.6 回滚与清理

- 回滚：`KANJIA_TAG=v0.37.4 docker compose up -d --no-build`（`kanjia:v0.37.4` 仍在生产）；更旧 `kanjia:v0.37.3` / `v0.37.2` / `v0.37.1` / `v0.37.0` 保留；无 schema 变更，数据目录不用回退。
- 生产清理（每次部署后）：删除 `/tmp/kanjia-image-v0.37.{3,4,5}.tar`；**未删任何旧镜像**（保留 `kanjia:v0.37.5` / `v0.37.4` / `v0.37.3` / `v0.37.2` / `v0.37.1` / `v0.37.0`）；未用任何 prune。
- 本机清理：各版本 `release/kanjia-image-v0.37.x.tar`、本地构建 tar、本地临时镜像、`__pycache__`、LAB 容器/网络/镜像（`kj-r73-lab`、`kanjia:r73-before|after` 等）已删；保留 `runs/r73/` 全部证据（gitignored）与发布二进制（22,809,328 / 22,842,192 B + 1,026,336 B）。

## 七、BEFORE / AFTER 生产截图与对比

### 7.1 采集

| 项 | BEFORE | AFTER |
| --- | --- | --- |
| 版本 | v0.37.2（`af222f4`） | v0.37.5（`12a502c`） |
| 时间（UTC） | 2026-12-26T12:15:39Z → 12:20:33Z（4m54s；run1 12:08:33–12:13:36 107/108） | 2026-12-26T18:52:56Z → 19:01:35Z（8m39s） |
| 张数 | 108/108 | 108/108 |
| 视口/主题 | 4 视口（1440×900 / 1024×768 / 390×844 / 320×568）× dark/light × 15 页 | 同左 |
| 异常 | overflow 0 / body 0 / pageerror 0 / **console 28** / **HTTP 非预期 12**（+ 预期 thumb 404 16） | overflow 0 / body 0 / **console 0 / pageerror 0 / HTTP 0** |
| open 告警 | 0 | 0 |
| 目录 | `runs/r73/before-prod/`（9,081,072 B，PNG 8,938,401 B） | `runs/r73/after-prod/`（9,727,406 B，PNG 9,597,007 B） |

- AFTER PNG 校验通过（108 张、0 缺失/0 坏图/0 孤儿）；泄露扫描 0；UI 版本徽章 `v0.37.5`；`redacted_all true`、`blurred_media_sum 148`。
- BEFORE 异常全部来自事件详情 404 风暴（KJ-R72-002：22 次 `event detail not found`，max_id=29382，9 个事件 ID 404 但 DB 存在）+ 已知 thumb 404；v0.37.4 后窗口未复现。

### 7.2 AFTER UI 变化确认（`runs/r73/after/probe-ui.json`，19:02:26Z）

- **实时**：默认顺序活跃 3 在前、待机 3 在后（`active_first true`）；默认 `standby_hint_titles 3`、`standby_badge_warn 3`、`standby_err 0`；6 s 后 retry 1 / hints 2；**`stopped_count 1`**（camera-4）「已停止」+ 标题「已重试 3 次，仍未连接」+ 副文案「按策略待机 · 自动重连已停止，点「重连」再试」+ 按钮「重连」；点击 → 「按需连接」；已保存选择顺序不变；solo `?lens=` 1 格 stopped；8/8 live 截图 `stopped_badges 1 / retry_visible 1`。
- **事件**：`events_api` total 29616 / playable 28096 / recoverable 35（全 `no_anchor`）/ unavailable 744 / none 741；`recoverable_interrupted 0`；事件页 47 卡 `count_interrupted 0 / count_failed 0 / count_playable 47`；`module.eventclip` 文案/标签/`interruptedErrors` 符合。
- **概览**：Hero「3 路等待目标，3 路按策略待机」；状态带 all 6 / picture 0 / idle 3 / standby 3；recent row 1440 双主题 70 px / row / 96×54 / `::before` none / bar 3 px（390 62 px、320 58 px）。
- **对比度 / 触控 / 溢出**：63/63 PASS；触控 390/320 各 29 项全部命中（`below_44 []`、min hit 43）；overview/live/playback/events/settings-rec 的 doc/body 溢出均 0。
- **浏览器事件**：console 0 / pageerror 0 / http 0。
- `/api/cameras/health`：5 相机，`policy_idle` true 3 / false 2 / 缺失 0；C1/C2 online=true；C3/C4/C5 policy_idle=true、online=false、running=false；`/api/alerts?open=1` = 0。

### 7.3 对比（`runs/r73/after/compare-summary.json`，19:07:14Z）

- 同名集合 108/108；**74/108 sha256 变化，34 未变**（login 4、offline 4、settings-rec 8）；`by_page`：cameras 8/8、event-detail 4/4、events 8/8、live 8/8、overview 8/8、playback 8/8、playback-multi 8/8、settings-about 8/8、settings-acct 4/8、settings-face 2/8、settings-maint 4/8、settings-ops 4/8；field diffs 126；heading diffs 2（overview 数据漂移）。
- 配对图：`before-after/<viewport>-<theme>-<page>-before.png / -after.png`（74 对，148 张，字节级复制）；像素差异 74 张（阈值 8/通道）。
- 变化归因：v0.37.3 / v0.37.4 的 UI 改动（待机「已停止」+「重连」按钮、事件短片「短片生成中断」文案、实时页状态与运行数据）+ 常规数据漂移（事件列表、图表、uptime、实时帧、回放时间轴、相机缩略图）。

### 7.4 截图 ZIP

| 项 | 值 |
| --- | --- |
| 文件 | `docs/audits/round-73/KANJIA-UI-ROUND-73-v0.37.5.zip` |
| 大小 / sha256 | 32,696,758 B / `426b072c214bd0bb22778d530b57f784407eda377730a8126ec946ab768c7df6` |
| 条目 / PNG | 375 entries / 364 PNG（108 BEFORE + 108 AFTER + 148 配对副本 / 74 对） |
| 校验 | `testzip ok`、`index_missing 0`、`orphan_png 0`、`png_unreadable 0`、`sha256sums_bad 0`、`leak_hits {}`、`redacted_all true`、`blurred_total 293`、`independent_verify ok true`；构建 19:07:22Z |
| 入库 | 不入库（`.gitignore`：`docs/audits/round-*/KANJIA-UI-*.zip`）；交付所有者，删后不可恢复 |

## 八、登记册摘要

- 新增 **KJ-R73-001..012**（12 条）：P1 三条（KJ-R73-002 实时页 camera-2 反复黑屏重连、KJ-R73-010 音频 Ogg granule 时间线 0.90×、KJ-R73-012 `sink.put` 阻塞音频饥饿死锁）；P2 五条（KJ-R73-001 待机无重试上限、KJ-R73-006 短片「生成失败」误报、KJ-R73-007 pending 积压/静默 return/GetEvent 读连接滞后、KJ-R73-008 874 条中断短片不回收/backfill 不可观测、KJ-R73-005 VAAPI 不可用 P2/P3）；P3 四条（KJ-R73-003 camera-1 上游 `closed by peer`、KJ-R73-004 实时客户端健壮性、KJ-R73-009 `no_anchor`、KJ-R73-011 `/api/ai` + `/api/models` 404）。
- 状态：FIXED（v0.37.3）KJ-R73-001、KJ-R73-004；FIXED（v0.37.4）KJ-R73-006、KJ-R73-007、KJ-R73-008、KJ-R73-012；FIXED（v0.37.5）KJ-R73-002、KJ-R73-010；OBSERVING KJ-R73-003、KJ-R73-009；OPEN/DEFERRED KJ-R73-005、KJ-R73-011。
- 编号合并：基线草拟的「KJ-R73-003 事件详情 404 放大」并入既有 **KJ-R72-002 / KJ-R67-007 / KJ-R68-008**（无新 ID）；基线草拟的「KJ-R73-004 未知端点 404」→ **KJ-R73-011**；事件短片草拟 001..004 → **KJ-R73-006..009**。
- 更新既有：**FIXED（v0.37.4）** KJ-R67-007、KJ-R68-008、KJ-R72-002（`GetEvent` wdb 回退）；**FIXED（v0.37.3）** KJ-R72-001（3 次上限）；**复现更新** KJ-R68-009（6 次）、KJ-R71-002（4 次）；数据回填 KJ-R61-006（ZIP 364 PNG）、KJ-R62-006、KJ-R65-007、KJ-R65-009、KJ-R66-003、KJ-R69-005、KJ-R69-006、KJ-R69-007、KJ-R70-010、KJ-R70-011、KJ-R71-001、KJ-R71-003、KJ-R72-003..008。
- 历史条目 R53–R72 全部沿用（见 `AUDIT-ROUND-73.md` 第一节）。

## 九、残余风险与未做项（NOT_RUN）

- **KJ-R73-005（VAAPI，P2/P3 OPEN/DEFERRED）**：容器镜像缺 `intel-media-va-driver`，`encoder.vaapi=false`；v0.37.3 起 live 专用 `ultrafast` 已降载（v0.37.3 CPU 探测 192%，未饱和），但多路同看仍是 CPU 成本；未装驱动。
- **KJ-R73-003（P3 OBSERVING）**：camera-1 上游 `cs2: closed by peer`（91 min 后）与 `read tcp` 断流各 1 次，均 1.4–1.5 s 自动恢复；240 s 观察中 1 次 ~5 s「缓冲中」回落。
- **KJ-R73-009（P3 OBSERVING）**：35 条 `no_anchor`（源段不覆盖触发时刻）；保持如实显示。
- **KJ-R73-011（P3 OPEN）**：`/api/ai` + `/api/models` 404 各 1 次（来源未定位）。
- **KJ-R68-009 / KJ-R72-003（P3 OPEN）**：`alerts: segment end went backwards` R73 12:21–12:26Z 复现 6 次；未造成错误告警；仍观察。
- **KJ-R72-009 / KJ-R72-010（P3 OPEN/DEFERRED）**、320 px 回放 `#wsLocState` 裁切、CSP Report-Only（KJ-R70-012）、`share.html` NOT_RUN（KJ-R70-013）沿用。
- **第一推力未除**：camera-2 源 ~4 s 周期空窗 + 突发仍在（camera-2 两路共享一条相机连接，~78–80 帧/s）；F3（`-r 15` / 降源档）未做（画质不动）。
- **短片残余**：stale-pending 兜底每小时一次（≤ ~65 min）；`startupClipDrain` 的 settle 后 drain 在中断行存在时最多顺带扫 ~200 条 legacy 候选；`backfillOne` 的 `partial` 双重计数（既有，未改）；`CreateClipPlan`/`RunClipPlan` 手动预览仍走通用候选（无 interrupted-first）。
- **LAB 限制**：生产 ~28 s 循环未在 LAB 稳定复现（NOT_REPRODUCED，合成源平滑、Ogg 页 1 s 节奏）；1.1 核配额下改后仍有 1 次 startup skip；活跃镜头重试上限未做（LAB 的失效活跃源为 `recovery_failed`，由 Node 测试覆盖不设上限）。
- **已知差异**：独立发布二进制与镜像内差 4,288 B（按 manifest `in_image_binary` 校验）；本地重建 vs CI 镜像内二进制差 40 B（GNU build-id，偏移 928–1015，功能等同）；跨守护进程 image id 不同（已知）。
- **架构债**：integration 工作流未纳入发布门禁；`gate.sh` 的 node 测试需 `WITH_NODE=1`；本机无 Go/Rust（Go 门禁用 Docker）。
- **NOT_RUN**：Integration workflow；Safari / Firefox 与真实移动设备；屏幕阅读器；真实触摸手势；200% 缩放；CSP 强制模式；`share.html` 生产截图。

## 十、清理记录

- **生产（只读阶段）**：无生产写入、无生产清理。
- **生产（三次部署后）**：每次删 `/tmp/kanjia-image-v0.37.x.tar`；未删旧镜像（保留 `kanjia:v0.37.5` / `v0.37.4` / `v0.37.3` / `v0.37.2` / `v0.37.1` / `v0.37.0`）；未使用任何 prune；`/vol5` 10%。
- **本机**：删三次发布的 release tar、本地构建 tar、本地临时镜像、`__pycache__`；LAB 容器/网络/镜像与临时数据（`kj-r73-lab`、`kanjia:r73-before|after`、`runs/r73/impl/lab/...` 等）已删；保留 `runs/r73/` 全部证据（gitignored）。
- **审计目录**：`docs/audits/round-72/` 已在本轮收尾阶段整体从本地移除（5 个入库文件在 git；截图 ZIP 被 `.gitignore` 忽略、所有者已收到）；保留 `docs/audits/MEDIA-PIPELINE-BASELINE.md` 与 `docs/audits/README.md`；`docs/audits/round-73/` 共 **6 个文件**（3 md + 2 json + ZIP，≤10，见第十一节）。

## 十一、交付物

| 文件 | 大小 | 入库 | 说明 |
| --- | ---: | --- | --- |
| `docs/audits/round-73/ROUND-73-REPORT.md` | 本文件 | 是 | 主报告 + 唯一 `NEW SESSION HANDOFF` |
| `docs/audits/round-73/AUDIT-ROUND-73.md` | — | 是 | 统一登记册（沿用 R53–R72 + 本轮 KJ-R73-001..012） |
| `docs/audits/round-73/UI-UX-ROUND-73.md` | — | 是 | UI/UX 审计（待机「已停止」+「重连」、短片「生成中断」文案、BEFORE/AFTER、对比度/触控/溢出、残留） |
| `docs/audits/round-73/round-73-health-audit.json` | 16,501 B | 是 | 开工前 v0.37.2 只读基线 + v0.37.3/v0.37.4/v0.37.5 部署观察关键数字（脱敏） |
| `docs/audits/round-73/round-73-v0.37.5-evidence.json` | 21,992 B | 是 | 三次发布/部署/验收/事件短片/BEFORE-AFTER/ZIP 摘要（脱敏） |
| `docs/audits/round-73/KANJIA-UI-ROUND-73-v0.37.5.zip` | 32,696,758 B | 否（gitignore） | BEFORE/AFTER 生产截图包（375 entries / 364 PNG） |

- 文档提交：本次收尾提交（`docs: round 73 audit report, registry and UI/UX review`，见 `git log -1`）；CI：本提交触发的 `ci` workflow（push 后自动运行）。
- 源码门禁：本地静态/Node 144/Go/LAB 与 CI 15 个 run 均通过（见 4.4/4.5）；Integration NOT RUN。
- 实际 HEAD 以 `git log -1` / `git status --short` 为准，工作树干净。

## NEW SESSION HANDOFF

### 1. 仓库与提交

- 仓库 `slowalker-uhi/kanjia`（GitHub），分支 `main`；收尾前 `main` HEAD = `ef51db45c93febc05d10fe5ed5c887bf6ec56b0c`（`docs: backfill the v0.37.5 release notes asset table`）；Round 73 收尾 docs 提交见 `git log -1`（= `origin/main`）；工作树干净，无未提交/未推送工作。
- 最新产品 tag **`v0.37.5`** → `12a502c92c15c6135a48d9cc3185fd7e1860a138`（`chore(release): v0.37.5`）；回填 `ef51db45c93febc05d10fe5ed5c887bf6ec56b0c`；产品提交 `6349bf7`（audio timeline）、`6d95763`（tests）。
- 上一 tag **`v0.37.4`** → `b681316424b838934ab35c6ada8b0bd5167a85f9`（回填 `36c03cf4312fb4f71d2b2b467ae298929fa56c15`）；产品提交 `d214514`、`72fa9f4`、`10d2f28`、`a5daf30`、`6a59e61`、`2202c6b`（短片）与 `2ca1c70`、`6f7e12f`、`b4542b6`（实时死锁）。
- 再上一 tag **`v0.37.3`** → `dc267a310deb7049cb101541f483347931586c64`（回填 `1888d449098f8f1956c481ef287c508e35529f3f`）；产品提交 `f4dea45`、`2c4c8ff`、`fa242f0`（实时降载/收口/退避 + 待机上限）。
- 基线/回滚 **`v0.37.2`** → `af222f43550ee1597342ff4dc9e4388f1b879e85`（产品提交 `864bd41` / `aa06d49` / `1668fc9`）。
- Round 73 docs 提交：收尾 `docs: round 73 audit report, registry and UI/UX review`（见 `git log -1`）；不另做 run id 回填提交。

### 2. 生产

- 主机地址/SSH 凭据在 `~/.kanjia/prod.env`（`KANJIA_HOST/KANJIA_USER/KANJIA_SSH_PASS`，不入库）；Web 管理员口令在 `C:/Users/nick/Documents/micamera/kanjia-access.txt`（不入库）。
- 容器 `kanjia`，镜像 **`kanjia:v0.37.5`** `sha256:53d3aef4736c603801c6e6bba5bd4283a703b3862a3c15bfa7f10afa896d977c`；started `2026-12-26T18:29:17.402774805Z`，**RestartCount=0**，`running/healthy`；`/api/version` = `v0.37.5` / `12a502c`；`-version` = `kanjia v0.37.5 (12a502c) linux/amd64 go1.26.12`；镜像内 `/opt/kanjia/kanjiad` sha256 `b9be709c6087eace8fba34014fbbaa9a89e35fa7c1891886ce385c095cd7f383`（= manifest `in_image_binary`）；`/opt/kanjia/kanjia-media-core` sha256 `da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f`。
- 回滚：`KANJIA_TAG=v0.37.4 docker compose up -d --no-build`；镜像 `kanjia:v0.37.4` `sha256:c0bd264f5f60d30724e2b556b30f60bb0bda99b571ef1e1a838dd918f813a353` 保留在生产；更旧 `kanjia:v0.37.3`（`e5b2f3d06bd3…`）、`v0.37.2`、`v0.37.1`、`v0.37.0` 也在；部署前 SQLite 备份 `bk-20261227-022808-v0.37.4`（21,790,720 B，restore_ready）；无 schema 变更；`/tmp/kanjia-image-v0.37.5.tar` 已删。
- 观察结论（v0.37.5，18:29:17Z→18:44:17Z，15.0 min）：115 行日志 INFO 100 / **WARN 15** / **ERROR 0**；panic 0；HTTP 5xx 0 / 4xx 0；WARN 仅 camera-4 miss 10 + decode concealment 3 + decode queue 2；**open 告警 0**；C1/C2 online=true policy_idle=false running=true record_subs=1 reconnects=0；C3/C4/C5 policy_idle=true online=false running=false；segments 7882、events 29603（C2L1 5 / C2L2 8 新段）；最新 6/6 ffprobe 可播；WAL 3,357,832 B；DB quick_check ok；CPU 80.89%、内存 1.668 GiB（10.87%）、PIDs 186、ffmpeg 3；AI ready（1.32.0 CPU）、faces ready queue 0；`/vol5` 843 GB 可用（10%）；RestartCount 0。
- 300 s 实时页验收（18:30:19Z→18:35:26Z，306.6 s）：console 0 / pageerror 0 / requestfailed 0；WS `state_slow 0`；camera-2/lens-1 与 lens-2 各 1 会话 296,740 ms（`reason=client`，页面关闭）、camera-1 296,741 ms；`sink_full 0`、`viewer_stalled 0`、`skipped 0`、`audiofeed_idle 0`、`hub drops Δ0`、`viewer_sub_drops 0`；camera-4 3 次后停止 +「重连」按钮（300.38 s 点击 → 第 1 次重试）。
- 事件短片验收（v0.37.4）：recoverable 898→35（仅 `no_anchor`）、playable 27,441→28,014、unavailable 110→520、interrupted 0；v0.37.5 probe：recoverable 35（`no_anchor`）、playable 28096、unavailable 744、none 741。
- 核对：`docker inspect kanjia`、`GET /api/version`、`GET /api/health`、`GET /api/cameras/health`、`GET /api/alerts?open=1`、`GET /api/diagnostics/lens-states`、`docker logs --since 2026-12-26T18:29:17Z kanjia`、`docker images`。

### 3. CI / Release / Integration

- CI（v0.37.3）：`51957107501`（`dc267a3`）success、`51959277542`（`1888d44`）success；Release run `51958181602` success，publishedAt `2026-12-26T14:04:50Z`。
- CI（v0.37.4）：`51976832976`（`b681316`）success、`51978657487`（`36c03cf`）success；Release run `51977936223` success，publishedAt `2026-12-26T16:52:34Z`。
- CI（v0.37.5）：`51987552421`（`12a502c`）success、`51989824153`（`ef51db4`）success；Release run `51988972915` success，publishedAt `2026-12-26T18:23:31Z`。
- 中间提交 CI（全部 success）：`51953892279`（`2c4c8ff`，含 `f4dea45`）、`51954254289`（`fa242f0`）、`51964599491`（`10d2f28`，含 `d214514`+`72fa9f4`）、`51965063883`（`a5daf30`）、`51965839584`（`6a59e61`）、`51966513176`（`2202c6b`）、`51969859501`（`6f7e12f`，含 `2ca1c70`）、`51973991306`（`b4542b6`）、`51986009948`（`6d95763`，含 `6349bf7`）。
- 三次 Release 各 7 项资产；manifest `commit` = tag commit、`in_image_binary` = 生产 `/opt/kanjia/kanjiad` sha256；GitHub Release 正文与 `docs/release-notes-v0.37.x.md` 逐字节一致。
- Round 73 收尾 docs 提交的 CI：本提交触发的 `ci` workflow（push 后自动运行）。
- Integration：**NOT RUN**（三次发布均未触发）。

### 4. 本轮变更路径、兼容约束与 UI 入口

- 源码（批次 1–4）：`internal/runtime/{live.go,live_put.go,audiofeed.go,audiofeed_test.go,live_skip_test.go,live_end_test.go,live_stall_test.go,live_put_test.go,encoder.go,encoder_test.go,live_shared.go,clipcapture.go,clips_backfill.go,clips_backfill_r73_test.go,clip_r73_test.go,runtime.go}`、`internal/store/{events.go,events_clip_r73_test.go,events_clip_candidates_r73_test.go}`、`internal/hub/{hub.go,viewer_sub_drops_test.go}`、`internal/httpapi/{handlers_live_ws.go,handlers_live_ws_test.go}`、`internal/web/dist/assets/js/{livews.js,eventclip.js,views/events.js,lensstate.js,views/live.js}`、`internal/web/dist/assets/css/v-monitor.css`、`scripts/testing/{lensstate_test.mjs,eventclip_test.mjs}`、`scripts/gate.sh`、`.github/workflows/ci.yml`、`docs/design-notes.md`。
- 文档：`docs/release-notes-v0.37.3.md`、`docs/release-notes-v0.37.4.md`、`docs/release-notes-v0.37.5.md`、`CHANGELOG.md`、`README.md`、`docs/ui-feature-map.md`（三次 release 提交 + 回填）；`docs/audits/round-73/` 6 个文件（3 md + 2 json + 截图 ZIP；ZIP 不入库）；`docs/audits/round-72/` 已移除。
- 兼容约束：**无 DB schema 变更**；无配置变更；`clip_status` 取值语义不变（`recoverable` 仍属 failed 桶，统计兼容；新增 `clip_error` 文本值 `stale_pending`/`publish_lookup_failed`，前端有兜底）；无新依赖；无新页面/一级导航；Go+SQLite+FFmpeg+ONNX 主栈、零打包器前端等长期约束沿用 `AGENTS.md`。
- 架构与数据流：米家（MIoT/MISS/CS2/TUTK）+ RTSP 相机 → `internal/runtime`（`cameraRun` → `internal/hub` → 订阅者：录像/观看者）→ `internal/runtime/live.go`（`LiveMP4`：视频 `videoSink` + 音频 `audiofeed` → ffmpeg stdin / fd 3）→ `handlers_live_ws.go`（WS 二进制/控制队列）→ 前端 `livews.js`（`MuxPlayer`/`MUX_HUB`）→ 实时页；事件检测 → `store/events.go`（事件行 + `clip_*` 状态）→ `clipcapture.go`（短片任务）→ `clips_backfill.go`（启动 drain + 每小时 backfill）→ `httpapi` 事件 API → 事件页（`eventclip.js` 文案）。v0.37.5 只改 `audiofeed.go` 的 `opusSamples` 上钳位（4800→48000）。
- UI 入口：实时 `#/live`（待机「已停止」遮罩 + 「重连」按钮；活跃优先默认顺序；直播/连接中/按需连接/重连中）；事件 `#/events`（卡片「短片生成中断 · 原始可用」/「原始部分可用」、详情状态词「生成中断」、错误文案「服务重启导致生成中断」）；概览/回放/设置无新入口。
- 架构债（已知，未变/新增）：KJ-R73-005 VAAPI 不可用；KJ-R73-003 上游 `closed by peer`；KJ-R73-009 `no_anchor`；KJ-R73-011 未知端点 404；KJ-R68-009 告警过期段结尾；KJ-R72-009/010 文案待定位；320 px 回放 `#wsLocState` 裁切；KJ-R70-012 CSP Report-Only；KJ-R70-013 `share.html` NOT_RUN；integration 未纳入发布门禁；`gate.sh` node 测试需 `WITH_NODE=1`；独立发布二进制与镜像内差 4,288 B（按 manifest 校验）；短片 `backfillOne` `partial` 双重计数；stale-pending 兜底每小时一次；`startupClipDrain` 可能顺带扫 ≤200 条 legacy 候选；camera-2 源周期空窗 + 突发（第一推力，F3 未做）。
- 发布硬门禁：本地静态（JS syntax/imports/frontend_assets/encoding）+ Node 7 套件 144/0 + Go build/vet/test/race + `check_secrets.py --staged`；CI success；Release 资产可追溯（manifest commit = tag commit、`in_image_binary` = 生产 `/opt/kanjia/kanjiad` sha256、`-version` 含 tag+commit）；`deploy_guard.py pre`（备份 restore_ready）/ `post --expect-version` 0 failures；生产 AFTER 截图 0 异常。
- 授权与网络：沿用 `AGENTS.md` 长期授权（本仓库/既有远端/生产主机只读巡检、常规升级与已验证回滚）；修改生产 SSH 认证、网络、防火墙、TLS/暴露策略仍需单独确认；不改生产 TLS 校验与 DNS 配置；DNS/网络预检沿用 `docs/production-runbook.md`（不写内网地址/token/口令）。
- 未提交/未推送工作：无（收尾后工作树干净，`main` = `origin/main`）。

### 5. 未决问题与证据等级

- **OPEN / DEFERRED**：**KJ-R73-005**（VAAPI 不可用，P2/P3，生产确认）；**KJ-R73-011**（`/api/ai` + `/api/models` 404，P3，生产确认）；**KJ-R68-009 / KJ-R72-003**（`alerts: segment end went backwards`，P3，生产确认，R73 复现 6 次）；**KJ-R72-009**（相机页告警条文案，P3，生产截图，OPEN/DEFERRED）；**KJ-R72-010**（设备页「异地」用词，P3，生产截图，OPEN/DEFERRED）。
- **OBSERVING**：**KJ-R73-003**（camera-1 上游 `closed by peer` / `read tcp`，P3，生产确认）；**KJ-R73-009**（`no_anchor` 35，P3，生产确认）；KJ-R71-002（旧令牌 401，R73 复现 4 次）；KJ-R70-010（计划内自重启）；KJ-R70-011（二进制差 4,288 B）；KJ-R70-012（CSP Report-Only）；KJ-R70-013（`share.html` NOT_RUN）。
- **FIXED（v0.37.3）**：KJ-R73-001、KJ-R73-004、KJ-R72-001、KJ-R70-007、KJ-R70-008、KJ-R70-009、KJ-R71-005（后四为 v0.37.2 起）。
- **FIXED（v0.37.4）**：KJ-R73-006、KJ-R73-007、KJ-R73-008、KJ-R73-012、KJ-R72-002、KJ-R67-007、KJ-R68-008。
- **FIXED（v0.37.5）**：KJ-R73-002、KJ-R73-010。
- **历史**：KJ-R65-009（`ai_targets` 段间空隙，待所有者确认）；KJ-R65-010（LAB 类，未复核）；其余 R53–R72 条目见 `AUDIT-ROUND-73.md` 第一节。
- **NOT_RUN**：Integration workflow；Safari / Firefox 与真实移动设备；屏幕阅读器；真实触摸手势；200% 缩放；CSP 强制模式；`share.html` 生产截图；F3（`-r 15` / 降源档）；VAAPI 驱动；活跃镜头重试上限；LAB 稳定复现生产 ~28 s 循环（NOT_REPRODUCED）。

### 6. 本机环境与资源

- Windows，工作目录 `C:\Users\nick\Documents\micamera\kanjia`；`git` 不在 PATH：`C:\Users\nick\AppData\Roaming\dsh-tauri\dependencies\git\cmd\git.exe`；`gh`：`C:\Program Files\GitHub CLI\gh.exe`（用前把这两个目录加进 `$env:Path`，否则 `gh` 报 `unable to find git executable in PATH`）；`py -3 -X utf8` 可用；`node` v26.15.1 可用（`node --test scripts/testing/*_test.mjs` 7 套件 144 pass）；本机无 Go/Rust，Go 门禁用 `docker run --rm --cpus=4 --memory=6g -v 'C:/Users/nick/Documents/micamera/kanjia:/src' -v 'C:/Users/nick/Documents/micamera/.gocache-r42:/gomodcache' -w /src -e GOCACHE=/gomodcache/build -e GOMODCACHE=/gomodcache/mod golang:1.26-bookworm sh -c '…'`。
- 浏览器：`C:/Program Files/Google/Chrome/Application/chrome.exe`（Playwright `executable_path`）；生产采集用本机 Chrome + 登录/注入令牌，不在 NAS 装浏览器。
- 资源预算：CPU ≤4 核、内存 ≤6 GiB、容器 ≤6、测试录像 ≤5 GB；云 CI 优先。本轮本机 `runs/r73/` 证据（gitignored，含 `before-prod/`、`after-prod/`、`rc2/`、`impl/`、`release-deploy/`）；审计目录 `docs/audits/round-73/` 6 个文件（≤10）。
- 工具坑：PowerShell `>` 重定向产生 UTF-16（用 `Out-File -Encoding utf8` 或 python 写文件）；PowerShell `Get-Content` 会误显 UTF-8 中文（用 read 工具或 `py -3 -X utf8`）；`gh --jq` 的引号与 `git rev-parse v0.37.5^{commit}` 的 `^` 需引号（或改用 `ConvertFrom-Json`）；`python` 不可用用 `py -3`；`docker image inspect .Id` 不能跨守护进程比；审计证据中的宿主机卷路径写 `DATA/...`；`redact_evidence.py check` 的 `url-host` 规则会拦 JSON 里任何非 `HOST` 的 http(s) 链接（JSON 证据不要写 URL）；16 位十六进制串（含截断 sha）会被当 `hex-id`，JSON 里 sha 要写全或短于 16 位；`runs/r73/` 的 `*-raw.txt` / `raw-probe.json` / `prod-assets/` 是本地原始文件，不参与脱敏扫描；`live-full.json` / `live-smoke.json` 个别 rc2 计时字段因早期脱敏正则误伤置空（与结论无关）。

### 7. 下一步入口（新会话固定动作）

1. 读 `AGENTS.md`、`docs/production-runbook.md`、`docs/audits/README.md`、本报告 → 实际 `git status` / `git log -1` / 远端 / tag / Release / Actions 最新 run。
2. 核对用户最新要求；DNS 预检；生产只读基线（`/api/version`、`docker inspect`、`docker logs` ERROR 聚合、`/api/cameras/health`（看 `policy_idle`）、`/api/alerts?open=1`、`/api/diagnostics/lens-states`、`docker images`）。
3. 读实际源码与有界验证 → 云 CI / 发布 / 部署 → 生产截图 → 新一轮审计文件夹与 `NEW SESSION HANDOFF`。
4. **下一轮建议**：① 观察 v0.37.5 生产 24–72 h：`live: skipped frames` / `viewer stalled` / `starved` / `audiofeed: idle` / `hub drops` / `viewer_sub_drops` 是否保持 0；`RestartCount`、WAL、`/api/alerts?open=1`、`event detail not found`、`clip backfill` 小时日志；② **KJ-R73-005**：评估镜像安装 `intel-media-va-driver`（或宿主 driver 挂载），部署后确认 `encoder.vaapi=true`（另做镜像/部署验证）；③ **KJ-R68-009 / KJ-R72-003**：查告警评估段结尾读一致性（P3，仍复现）；④ **KJ-R73-011**：定位 `/api/ai` + `/api/models` 404 调用来源；⑤ **KJ-R73-009**：`no_anchor` 数量趋势；⑥ **KJ-R72-009 / KJ-R72-010** 文案待定位；⑦ 320 px 回放 `#wsLocState` 裁切；⑧ 若需要「短片生成中断」生产截图，可在下一轮制造一次受控重启或等待自然中断样本（注意不要伪造）；⑨ 评估把 integration 工作流纳入常规发布门禁；⑩ F3（`-r 15` / 降源档）是否作为可选降载需用户决策（画质取舍）。
5. **关键验证命令**：`git log -1 --format='%H %s'`；`git status --short`；`git tag -n1 v0.37.5`；`gh run view 51988972915 --json conclusion,publishedAt`；生产 `docker inspect kanjia --format '{{.State.Status}} {{.State.Health.Status}} {{.RestartCount}} {{.Config.Image}}'`；`curl -s /api/version`；`curl -s /api/cameras/health`（C3/C4/C5 `policy_idle:true`）；`curl -s '/api/alerts?open=1'`（应为 0）；`py -3 -X utf8 scripts/redact_evidence.py check docs/audits/round-73/round-73-health-audit.json`（leaks {}）；`py -3 -X utf8 scripts/redact_evidence.py check docs/audits/round-73/round-73-v0.37.5-evidence.json`（leaks {}）；`node --test scripts/testing/*_test.mjs`（应为 144 pass）。
6. **不要删（do-not-delete）**：`docs/audits/round-73/KANJIA-UI-ROUND-73-v0.37.5.zip`（32,696,758 B，gitignored，删后不可恢复）；`docs/audits/round-73/` 全部文件；`runs/r73/` 全部证据（`before-prod/`、`after-prod/`、`after/compare-summary.json` 与 `zip-meta.json`、`rc2/`、`impl/`、`release-deploy/{OBSERVATION-SUMMARY.md,v0374/OBSERVATION-SUMMARY.md,v0375/state.txt,v0375/observation-summary.json}`、`release-deploy/release/kanjiad-linux-amd64` 与 `kanjia-media-core-linux-amd64`）；生产镜像 `kanjia:v0.37.5`（运行）、`kanjia:v0.37.4`（回滚）、`kanjia:v0.37.3` / `v0.37.2` / `v0.37.1` / `v0.37.0`；备份 `bk-20261227-022808-v0.37.4`、`bk-20261227-005639-v0.37.3`、`bk-20261226-220641-v0.37.2`；真实录像/人物库/事件/配置。
