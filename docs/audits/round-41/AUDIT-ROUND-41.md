# Round 41 审计登记册（AUDIT-ROUND-41）

- 轮次：Round 41（每个正常视频事件自动生成可播放短片；事件卡片直接播放；历史补齐；短片策略与占用）
- 生产版本：BEFORE v0.36.51（`38c5c5fb4dd8dbad262f2694080b600032e3371e`）→ v0.36.52（`c88f0694d71790a5fa77382f1bab009e05e13b31`）→ v0.36.53（`c725805cea70d48dff8181a1fc4ac555b49ec609`，运行中）
- 观察时间：2026-12-18T04:41:21Z（BEFORE 探针）至 2026-12-18T05:45Z（收尾）；时区 UTC（Asia/Shanghai = UTC+8）
- 证据等级：SOURCE_REVIEW / GITHUB_REVIEW / 生产确认 / 复现确认 / 源码推断 / 可疑现象 / 未验证
- 状态词表：SOURCE_FINDING / REPRODUCED / CODE_FIXED / LAB_VERIFIED（mock 与真实媒体分开）/ RELEASED / DEPLOYED / PROD_VERIFIED / OBSERVING / NOT_RUN / PARTIAL / BLOCKED / DEFERRED / DISPROVED

## 一、本轮新发现（KJ-R41-001..007）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复/建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R41-001 | 仅移动/非选中 AI/规则事件永远没有短片 | 所有者反馈 + 源码审查 | 生产 + 源码 | 2026-12-18T04:41Z | 24h 675/1018 事件 | 每个正常视频事件都有可播放短片，不依赖原始录像是否保留 | v0.36.51 `cutClip` 等 `Store.SegmentAt(lens,startMS)` 找到原始分段才剪；ai_targets 模式下仅移动事件没有原始分段 → 永远 `none`；`persistSegment`/`cutPending` 只看 `SegmentAt(ev.StartMS)`，不处理跨段/部分覆盖/扩展事件 | 大量事件只有快照，没有可回放片段 | P1 | 生产确认（盘点）+ 源码推断 | `motion.go`/`ai.go` `go r.cutClip`；`clips_backfill.go`；盘点 24h states none 675 | 短片依赖原始录像分段而非事件触发材料 | CODE_FIXED / LAB_VERIFIED（真实媒体 6/6）/ RELEASED / DEPLOYED；生产自然新事件 PROD_VERIFIED NOT_RUN | v0.36.52：录制器新增有界压缩 GOP 短片环（`internal/recorder/clip.go` `SnapshotClipRing`/`WriteClip`，`ClipPre` 5s、`ClipMax` 12MiB），`internal/runtime/clipcapture.go` 单 worker（队列 32、会话 4s、6000 视频帧/4000 音频帧、写超时 60s）在 motion/AI/rule 事件入口 `registerEventClip`；短片独立落盘，不改原始录像模式 | LAB `TestRealMediaEventClipFromRing`（2.19s）、`TestRealMediaEventClipHEVC`（1.42s）通过；生产自然仅移动事件短片待真实事件出现后验收 |
| KJ-R41-002 | 短片生命周期与可播放性没有状态 | 源码审查 | 源码 | 2026-12-18T04:41Z | 每事件 | 短片状态与真实文件/生成任务一致（生成中/可播放/部分/失败/无源/未开启/缺失） | v0.36.51 `clip_state` 只由 `clip_path` + `readableFile`（stat/非空/可打开）推导；非空可打开不等于可解码或内容正确；无生成状态、无失败原因、无重试入口 | 用户看到「有切片」但可能打不开，或生成中显示无切片 | P1 | 源码推断 | `event_coverage.go` `clipStateOf`；`events.js` 旧 `clipLabel` | 没有任务/校验/生命周期字段 | CODE_FIXED / LAB_VERIFIED（mock UI 69/69 + 真实媒体）/ RELEASED / DEPLOYED | events 新增 `clip_status/clip_error/clip_*_ms/clip_codec/...`；`clipStateOf` 区分 ready/partial/pending/failed/unavailable/blocked/missing（旧数据按可读性判 ready/missing）；`GET /api/events/{id}/clip`、`POST /api/events/{id}/clip` 重试；`events.js` 状态文案与失败重试 | UI harness 69/69；生产探针 `clips.pending=0, failed=0`；事件 18286 详情真实播放 |
| KJ-R41-003 | 历史短片补齐不公平且 dry-run 虚报 | 源码审查 | 源码 | 2026-12-18T04:41Z | 每次补齐 | 公平分页、只读预览不写盘、确认无源不再占用队首、缺失/损坏文件可重新判定 | v0.36.51 `EventsMissingClips` 最新优先、只看 `clip_path` 为空且已结束事件；缺失/损坏文件不算候选；`BackfillClips` dry-run 在 `SegmentAt`/路径非空时即计 Made（单测用不存在的合成路径）；`TookMS` 用 defer 但返回值未命名 | 老事件长期补不上；预览数字不可信 | P2 | 源码推断 + 单测复现 | `clips_backfill.go` 旧实现；R41 `clips_backfill.go` 重写 | 补齐队列无游标、无源判定粗、dry-run 无真实写入模拟 | CODE_FIXED / LAB_VERIFIED（mock UI 69/69）/ RELEASED / DEPLOYED；生产补齐 NOT_RUN | `BackfillReport` 输出 Candidates/Made/Partial/Skipped/Failed/Recoverable/Unavailable/Pending/Unknown/Bytes/DryRun/TookMS/NextAfterID/Errors；dry-run 零写入；游标分页；`cutClipFromSegments` 多分段拼接与部分覆盖判定；设置→备份与诊断「事件短片补齐」卡 | UI harness 补齐卡通过；生产只读盘点 24h 1018 / 7d 8014 / 全部 18284；未在生产执行写入 |
| KJ-R41-004 | 事件卡片把原始录像与短片混成一句「仅快照，无切片」 | 所有者反馈 + 源码审查 | 生产 + 源码 | 2026-12-18T04:41Z | 每事件卡片 | 原始录像状态与短片状态分别显示，短片可播时不被原始录像缺失掩盖 | v0.36.51 `events.js` 把 `rawLabel + " · " + clipLabel` 拼在一行；`noMedia` 由 raw+cov 推导，短片可播但原始录像缺失时仍显示「当前无对应录像 · 无事件切片」 | 用户误以为没有可看内容 | P2 | 生产确认（截图 BEFORE） | BEFORE 截图 `events-*`（v0.36.51）；`events.js` 旧卡片 | 展示层把两种资源合并 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | v0.36.52 卡片短片优先（▶ 时长/短片可播放/生成中/失败可重试/无可用素材/未开启录像/缺失）；详情单独说明「未保留原始录像（按智能录像规则）」；原始录像覆盖语义不变 | AFTER 截图 `events-*`、`event-detail-clip-*`；UI harness 69/69 |
| KJ-R41-005 | 设置页旧短片大小显示 0 B | 生产探针 + 源码审查 | 生产 + 源码 | 2026-12-18T05:19Z | 每次打开设置 | 未记录大小的旧短片不显示为 0 B | v0.36.52 `ClipUsage` 把旧行（有 `clip_path`、`clip_status` 空、`clip_bytes=0`）计入 total 17585 但 bytes=0，设置卡显示「共 17585 段 · 0 B」 | 用户误以为短片不占空间 | P2 | 生产确认 | 探针 v0.36.53 前 `clips={total 17585, bytes 0, legacy 17585}` | 旧数据无字节字段 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | v0.36.53：`ClipUsage` 新增 `legacy` 计数；`settings.js` 显示「（其中 N 段旧短片未记录大小）」；store 单测补 legacy 行；`CHANGELOG`/`docs/release-notes-v0.36.53.md` | 单测 `TestClipUsage...` 通过；生产探针 `legacy=17585`；AFTER 截图 `settings-rec-*` |
| KJ-R41-006 | 事件页重复 DOM id `evClip`（筛选芯片与详情视频同名） | 调试截图流程时发现 | 源码 | 2026-12-18T05:2xZ | 每事件页 | 同一文档内 id 唯一，`getElementById` 返回目标元素 | 事件页筛选芯片 `<button id="evClip">` 与详情 `<video id="evClip">` 同名；`getElementById('evClip')` 先命中芯片，自动化读到 width=0/t=0；用户点击路径不受影响但属可访问性/维护隐患 | 自动化/辅助技术可能取错元素 | P3 | 源码确认 + 复现确认 | `events.js:116`（芯片）与 `events.js:598`（视频）；`runs/r41/debug_clip.py` | 新增筛选芯片复用了视频的 id | **OPEN**（已部署 v0.36.53 仍存在） | 下轮：芯片改名（如 `evClipFilter`），同步 CSS/测试选择器；或视频改 `evDetailClip` | 页面无重复 id；UI harness 通过 |
| KJ-R41-007 | 部署守卫缺少短片队列/失败检查 | 源码审查 | 源码 | 2026-12-18T05:00Z | 每次部署 | 部署后守卫能发现短片任务积压/失败与占用异常 | v0.36.52 及以前 `scripts/deploy_guard.py` 无任何 clip 检查；`/api/storage` 的 `clips` 字段未被消费 | 短片任务卡死或持续失败时守卫仍 0 FAIL | P3 | 源码推断 | 旧 `deploy_guard.py` grep `clip` 为空 | 守卫未跟上新功能 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | v0.36.53：新增 `clip_verdicts(clips)`（None→UNKNOWN、pending≤100 PASS 否则 WARN、failed==0 PASS 否则 WARN、存储 24h/总字节），`check_recording` 调 `/api/storage` 后调用；`scripts/test_deploy_guard.py` 新增 `ClipChecks` 3 条（30 tests OK） | 生产 post v0.36.52/v0.36.53 各 25 PASS/0 FAIL，含 `event clip queue pending=0 total=17585, failures none` |

## 二、本轮只读巡检（生产）

- 配置：6 镜头 configured/effective/applied=`ai_targets`（global，rev 1/1）；3 路录像镜头 `ai_healthy=true`、`motion_ready=true`、`fallback=false`、预缓冲 12.2/12.8/12.1s、open=false；3 路 `detect_off`；`alerts=0`。所有者原配置（segment 300、retain 10/30、classes 全、pre 5、post 10、fallback true、ai_fps 2）未变。
- 存储：`bytes` 48,493,036,489；`bytes_24h` 3,722,021,915（278 段）；录像盘剩余 911,284,523,008 B；`clips={total 17585, bytes 0, count_24h 0, bytes_24h 0, pending 0, failed 0, unavailable 0, legacy 17585}`。
- 事件盘点（05:40:43Z，SQLite 只读）：24h 1018（motion 929 / person 66 / vehicle 1 / pet 22），states legacy_with_path 343 / none 675；7d 8014；全部 18284（motion 14993 / vehicle 972 / pet 246 / object 1 / person 2072），states legacy_with_path 17585 / none 699。最新事件 18291 在 04:20:50Z（部署前）；部署后至盘点无新事件。
- 日志：部署后 50 行，无 ERROR/panic；3 条 decode concealment WARN（count=1）与过期 token 401 WARN；容器 healthy，restarts=0。
- 业务计数：5 相机 / 6 镜头 / 3 人物 / 22 人脸 / 3 标签；备份 20 份保留；`/vol5` 剩余 849G（9%）。

## 三、证据更正（Round 40）

- **存储数字**：R40 报告引用 4,419,161,607 / 4,412,950,680 / 27,658,800,000；`runs/r40/probe-after.json`（02:17:08Z）为 4,325,217,720 / 4,320,269,131 / 20,973,600,000（373 段）；R40 evidence JSON 为 4,415,615,105 / 4,406,363,859 / 24,202,800,000（388 段）。三者是不同采样，不猜测正确值，后续报告以同一次采样为准。
- **范围口径**：R40 报告 `round40_product`（445e8f2→90c21ff，27 files +1369/−191）不含 v0.36.51 提交（90c21ff→38c5c5f，4 files +47/−8）；Round 41 复审包用 `meta/scope.json` 显式标注：v0.36.51→HEAD 全量 39 files +7328/−3276、产品 34 files +2384/−97；v0.36.52→v0.36.53 7 files +84/−6。
- **R40 样例口径**：R40 复审提到的最近 30 条事件样本（.51 中 26 条无切片）与本轮盘点不同窗口/采样，不互相替代；本轮以 24h/7d/全部留存三个明确分母记录。

## 四、历史登记（沿用原 ID）

| ID | 标题 | 当前状态 | 本轮处理 | 备注 |
|---|---|---|---|---|
| KJ-R40-001 | 事件详情前录入口无服务端可用性依据 | RELEASED / DEPLOYED | 本轮未改 | 保持 |
| KJ-R40-002 | 覆盖未知显示 0/x | RELEASED / DEPLOYED | 本轮未改 | 保持 |
| KJ-R40-003 | 「写入中」判定未校验开放分段覆盖缺口 | RELEASED / DEPLOYED | 本轮未改 | 保持 |
| KJ-R40-004 | 跨策略版本事件沿用旧快照 | RELEASED / DEPLOYED | 本轮未改 | 保持 |
| KJ-R40-005 | 原生源停止后仍显示已验证最高 | RELEASED / DEPLOYED | 本轮未改 | 保持 |
| KJ-R40-006 | 存储设置页镜头卡缺健康状态与分组 | RELEASED / DEPLOYED | 本轮新增事件短片卡复用该面板 | 保持 |
| KJ-R40-007 | 部署守卫 AI 空闲判定过宽 | PROD_VERIFIED | 本轮追加短片检查（KJ-R41-007） | 保持 |
| KJ-R40-008..013 | 空日入口/时间轴三态/重叠前录/画质口径/单位/截断提示 | RELEASED / DEPLOYED | 本轮未改 | 保持 |
| KJ-R39-001..005 | 录像可靠性/存储口径/守卫/320px/补丁口径 | PROD_VERIFIED | 本轮未改 | 保持 |
| KJ-R38-001..004 | 人脸录入/错误提示/320px 弹窗 | PROD_VERIFIED | 本轮未改 | 保持 |
| KJ-R38-005 | 历史人脸资料一致性需复核 | OBSERVING | 本轮未改 | 需所有者授权 |
| KJ-R38-006 | 相邻目标前录丢失 | LAB_VERIFIED + PROD_VERIFIED（单目标） | 本轮未改 | 延续观察 |
| KJ-R37-006 | 生产录像模式被切换（owner） | OBSERVING / 已确认 owner 操作 | 本轮未改模式 | 保持 |
| KJ-UI-R33-006 | 概览提示合并 | OPEN | 本轮未处理（不在本轮范围） | 保持 OPEN |

## 五、未完成 / 未运行（如实记录）

- 生产自然新事件（ai_targets 下仅移动、raw_status=none）触发新环捕获管线生成短片并播放：**NOT_RUN**（部署后无新事件）。
- 生产历史短片批量补齐写入：**NOT_RUN**（只读盘点完成，未获确认不写）。
- 真实浏览器对 HEVC 源短片自动走 H.264 兼容回退的端到端生产验证：LAB harness 覆盖；生产仅验证兼容接口 HTTP 200 `video/mp4`（未遇到需要回退的真实源）。
- KJ-R41-006 重复 DOM id：**OPEN**（P3，不影响用户点击路径）。
