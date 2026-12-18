# Round 40 审计登记册（AUDIT-ROUND-40）

- 轮次：Round 40（智能录像真正可用：高画质留存解释、有效片段检索与准确回放）
- 生产版本：BEFORE v0.36.49（`3c19d6095a4e6ae1369cf5cb93a5517d9ad2b49a`）→ v0.36.50（`90c21ff5328bed9c4b40db27f9a0024331b36a79`）→ v0.36.51（`38c5c5fb4dd8dbad262f2694080b600032e3371e`，运行中）
- 观察时间：2026-12-17T17:26Z（BEFORE 探针）至 2026-12-18T02:30Z（收尾）；时区 UTC（Asia/Shanghai = UTC+8）
- 证据等级：生产确认 / 复现确认 / 源码推断 / 可疑现象 / 未验证
- 状态词表：SOURCE_FINDING / REPRODUCED / CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED / OBSERVING / NOT_RUN / PARTIAL / BLOCKED / DEFERRED / DISPROVED

## 一、本轮新发现（KJ-R40-001..013）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复/建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R40-001 | 事件详情「从已保存的前录开始」没有服务端可用性依据 | 源码审查 | 源码 | 2026-12-18 08:30Z | 每事件 | 只有服务端确认存在早于事件开始的可读录像区间时才显示该入口 | v0.36.49 前端用 `required_from_ms` 作为前录起点，未校验实际可用录像，覆盖未知/无前录时也可能出现按钮 | 用户点「前录」落入无录像区间 | P2 | 源码推断 + LAB 复现 | `events.js` coverageBlock 旧逻辑；v0.36.50 `first_available_ms`、`available_spans` 字段 | 前端以要求窗口起点代替实际可用区间 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | `EventCoverage` 新增 `FirstAvailableMS`/`AvailableSpans`（服务端按镜头与权限计算可读分段并集）；`preStart` 取 `first_available_ms`，`hasPre` 需 `< e.start_ms-500`；无录像时隐藏跳转按钮 | LAB T3 `events.no_media_hint` 通过；生产事件 18231/18235 全量覆盖，前录可用 |
| KJ-R40-002 | 事件覆盖未知时显示「0/x」 | 源码审查 | 源码 | 2026-12-18 08:30Z | 每未知事件 | 覆盖未知显示「—」而非 0/x | v0.36.49 `coverageBlock` 在 status unknown/historical 时仍格式化 `covered_ms / required_ms` 为 0/x | 用户误以为「覆盖为 0」是已确认事实 | P2 | 源码推断 + LAB 复现 | 旧 `coverageBlock`；v0.36.50 `known = full/partial/pending` 分支 | 未按状态区分展示 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | `coverageBlock` 重写：仅 known 且 `required_ms>0` 时显示数值；未知显示「—」；历史事件显示「历史策略窗口未知」 | LAB T3 断言通过；生产事件 18209 部分覆盖显示真实数值与缺失区间 |
| KJ-R40-003 | 「写入中」判定未校验开放分段是否覆盖缺失区间 | 源码审查 | 源码 | 2026-12-18 08:30Z | 开放分段期间 | 只有开放分段能覆盖该缺口时才判 pending | v0.36.49 `pending` 仅看开放分段 start ≤ 事件 end + 10min + last video ≤ 60s，不判断缺口位置 | 覆盖状态可能长期停在 pending，或误判完整 | P2 | 源码推断 | `event_coverage.go` 旧 pending 逻辑；v0.36.50 `gapPending` | pending 判定条件过宽 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | `missingIntervalsFull` + `gapPending(gaps, osg, openFresh)`：缺口终点须晚于开放段起点且开放段新鲜 ≤60s；`PendingUntilMS` 告知何时结束 | 单测 `TestEventCoverageSpansAndTruncation` 通过；生产 open 分段空闲时事件 18209 如实为 partial |
| KJ-R40-004 | 跨策略版本/模式切换时事件沿用旧策略快照 | 源码审查 | 源码 | 2026-12-18 08:30Z | 策略变化时 | 事件元数据（前录/收尾/模式/修订）必须与实际生效策略一致 | v0.36.49 `extendOpen` 合并进已有事件时不检查策略修订/模式/前收尾是否变化，跨版本事件仍显示旧快照 | 事件详情给出错误的「要求窗口」 | P2 | 源码推断 + 单测复现 | `ai_policy_snapshot_test.go`；v0.36.50 `eventPol*` atomics | 事件行没有绑定策略快照 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | `lensAI` 新增 `eventPolHas/Rev/Pre/Post/Mode` 快照；`recordAIEvent` 比较快照，不同则新开事件；目标帧确认走 `ExtendEventConfirm` 刷新 `last_confirm_ms` | 单测 `TestRecordAIEventSplitsWhenPolicyChanges` 通过 |
| KJ-R40-005 | 原生源停止后仍显示「已验证最高」 | 源码审查 + 生产数据 | 源码 + 生产 | 2026-12-18 08:30Z | 源中断时 | 原生源无新帧超过阈值后状态应为不可用/过期，不能继续绿色 verified_max | v0.36.49 `evaluateRecordQuality` 只看 `SrcCodec/SrcWidth` 是否存在，不看 `SrcLastMS` 新鲜度 | 用户误以为仍在最高画质录制 | P1 | 源码推断 + LAB 复现 | 单测 `source_stale` 用例；v0.36.50 `recordQualityStaleMS=15s` | 质量评估缺少时间维度 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | `evaluateRecordQuality(..., nowMS)`：`nowMS - SrcLastMS > 15s` → `source_stale`（「原生源已停止：最后观察到画面是 N 秒前」）；`lensstate.js` 新增「录像：原生源已停止」；cameras 徽标 warn | 单测通过；LAB UI harness T1 `settings.quality_stale` 通过；生产 v0.36.50/v0.36.51 三路均 verified_max（源新鲜） |
| KJ-R40-006 | 存储设置页镜头卡缺少健康状态与分组 | 源码审查 + 生产 BEFORE | 生产 + 源码 | 2026-12-17T17:26Z | 每次打开存储页 | 每镜头能看到待命/写入/停滞/回退/未开启/检测不可用，以及已开启与未开启分组 | v0.36.49 卡片只有「已闭合 24h」数字；空闲录像镜头只显示「当前没有在写段」；已配置但未开启的镜头与已开启镜头混在一起 | 用户无法判断空闲是否正常、哪些镜头真的在录 | P1 | 生产确认 + 源码推断 | BEFORE 截图 `settings-storage`；v0.36.50 `storageHealthText` 与分组；生产 probe-after v0.36.51 `recording_enabled=3` | `storageLensCard` 未消费 `record_modes`/`recorders`/`mode_state`/`health` | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | `storage.go` 新增 `recording_enabled`、`estimate_continuous_24h_bytes`、`mode_state`、`health`、`latest`；`settings.js` 新增 `storageHealthText`、分组卡片、三层信息（当前原生源/最近实际录像/最近保留录像）、分布条、深链 | LAB T1 全通过；AFTER 截图 `settings-storage`；生产无「正在写入 0 B」 |
| KJ-R40-007 | 部署守卫 AI 空闲判定过宽 | 源码审查 + R39 部署数据 | 生产 + 源码 | 2026-12-18 08:30Z | 每次部署 | 空闲放行需真实依据：源新鲜、预缓冲足够、applied==effective、策略修订匹配、回退需 motion_ready、近期目标窗口需实际覆盖 | v0.36.49 `recording_verdicts` 只要 `buf_ms>0` 就 PASS_IDLE；回退直接 WARN PASS；连续模式只看最近闭合段 | 守卫可能在源停止/预缓冲不足/策略未生效时误放行 | P1 | 源码推断 | v0.36.50 `deploy_guard.py`；`test_deploy_guard.py` 27 用例 | 判定未结合运行期源/策略/目标窗口数据 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | `recording_verdicts` 扩展：applied vs effective、policy revision、fallback 需 motion_ready、`src_last_ms` 新鲜 ≤15s、`buf_ms` 至少 `pre_sec−1.5s`（预热期容忍）、近期目标 `window_gaps` 覆盖、motion 源新鲜；`check_recording` 读 `/api/settings` 与 `/api/health`；`Guard.sh` 缺 RC 行按失败 | 27 单测通过；v0.36.50/v0.36.51 生产 post 各 22 PASS / 0 FAIL |
| KJ-R40-008 | 空日回放页没有下一步入口 | 源码审查 + 生产 BEFORE | 生产 + 源码 | 2026-12-17T17:26Z | 每空日 | 空日应显示镜头状态并给出「最近已保存 / 前后有录像的日期」可点入口 | v0.36.49 `loadDay` 无分段时只显示「这一天没有录像」 | 用户不知道下一步去哪 | P2 | 生产确认 + 源码推断 | BEFORE 截图 `playback`；v0.36.50 `loadEmptyState`；LAB T5 | 无相邻录像查询与空态设计 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | 新增 `GET /api/recordings/neighbors?lens&t`（prev/next/latest/oldest/count/open/mode）；`loadEmptyState` 渲染状态说明与按钮；`goToSegment` 切日并定位；`renderQuick` 最早/最近 | LAB T5（点击最近→日期切换、列表显示）；AFTER 截图 |
| KJ-R40-009 | 时间轴空白无法区分「只有事件」「未保存」「查询失败」 | 源码审查 + 生产 BEFORE | 生产 + 源码 | 2026-12-17T17:26Z | 每次打开回放 | 空白处应按状态区分并给出明确提示 | v0.36.49 时间轴只有录像条，事件与空白无法区分；查询失败时与「没有录像」同样显示 | 用户误判为录像丢失 | P2 | 生产确认 + 源码推断 | BEFORE 截图 `playback`；v0.36.50 `timeline.js` 三态；LAB T5 | Timeline 没有 queryFailed 与事件标记层 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | `timeline.js`：`setData(segments, events, {queryFailed})`；失败时灰轨 +「索引查询失败：录像状态未知」；无录像事件画琥珀色条；`showTip` 三态提示；`loadDay` 失败时 `pbStripHint` 提示 | LAB T5 `playback.query_failed_hint` / `query_failed_empty` 通过 |
| KJ-R40-010 | 重叠前录分段重复播放 | 源码审查 | 源码 | 2026-12-18 08:30Z | 相邻目标段 | 下一段从上一段结束位置起播，不重复播放重叠前录 | v0.36.49 `startAt`/`preloadNext` 直接使用段起点，相邻目标段有重叠前录时会重复播放同一区间 | 观看体验重复、时间感错乱 | P2 | 源码推断 + 源码修复 | v0.36.50 `nextStart(i)`；LAB T5 | 播放器按段起点播放，未考虑段重叠 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | `nextStart(i)`：若下一段起点早于当前段终点，则以当前段 `end_ms` 作为起播点；`preloadNext` 跳过被当前段完全覆盖的下一段；`onEnded` 自动跳过缺口时用 `nextStart` | LAB T5 `playback.auto_skip_default_off` 等通过；真实媒体相邻目标测试（recorder）通过 |
| KJ-R40-011 | 回放画质菜单与存储画质口径混淆 | 所有者反馈 + 源码审查 | 生产 + 源码 | 2026-12-18 02:00Z | 每次回放 | 菜单明确区分「播放转码」与「原始文件」，并显示所选分段真实编码/分辨率/码率 | v0.36.50 菜单只写「720p 默认」，未说明是兼容转码；时间轴不显示分段真实画质 | 用户以为录像被降到了 720p | P2 | 生产确认 + 源码推断 | v0.36.51 `#pbSegInfo` / `segInfoText`；UI harness 51/51 | 画质菜单语义不清、分段信息未展示 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | v0.36.51：菜单文案「480p/720p/1080p 兼容转码」「原画（原始文件不转码）」；`segInfoText(s)` 显示分段编码/分辨率/码率与播放方式；画质 toast 同步 | UI harness 51/51；AFTER 截图 `playback`（含 #pbSegInfo） |
| KJ-R40-012 | 字节单位口径不一致 | 源码审查 | 源码 | 2026-12-18 08:30Z | 每次显示 | 统一使用 KiB/MiB/GiB 或明确 GB/GiB 口径 | v0.36.49 `fmtB` 按 1024 换算却标注「KB/MB/GB」；设置页「GB/天」与估算口径混用 | 数字口径误导 | P3 | 源码推断 | `util.js` fmtB；v0.36.50 改为 B/KiB/MiB/GiB/TiB/PiB；设置页注明估算非实测 | 历史实现沿用二进制换算但十进制命名 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | `fmtB` 单位改为 KiB/MiB/GiB/TiB/PiB；设置页估算行标注「按当前原生码率估算，非实测」；`days_left` 注明历史估算 | UI harness T1 检查估算行；生产 AFTER 截图 |
| KJ-R40-013 | 缺失区间截断无提示 | 源码审查 | 源码 | 2026-12-18 08:30Z | 缺失>8 处 | 截断时明确告知只显示前 8 处 | v0.36.49 `missing` 只返回前 8 段，前端无提示，看起来像完整列表 | 用户以为缺失只有 8 处 | P3 | 源码推断 | v0.36.50 `MissingTruncated`；LAB T3 | 截断信息未返回 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | `missingIntervalsFull` 返回截断标记；`EventCoverage.MissingTruncated` JSON 显式布尔；`coverageBlock` 显示「（仅显示前 8 处）」 | 单测 `TestEventCoverageSpansAndTruncation`；LAB T3 断言 |

## 二、证据修正与遗留

- **Round 39 补丁口径**：`round-39.patch` 与 `since-v0.36.47.patch` 字节相同（165,458 B，sha256 前缀 `27b459d0b59e`）——两者都是排除 `docs/audits` 的产品代码差异；Round 40 复审包 `meta/scope.json` 区分 product/full 口径并分别生成补丁。
- **v0.36.48 → v0.36.49 差异**：实际为 4 files / +21 / −1（Round 39 报告写 +6/−0），本轮 GITHUB-REVIEW-ROUND-40.md 已更正。
- **24h 留存结构（开工前快照）**：2560×1440 HEVC 118 段 2,843,808,917 B 覆盖 31,259,466 ms；低分辨率 557 段 3,049,723,619 B 覆盖 165,336,610 ms；合计 675 段 5,893,532,536 B 覆盖 196,596,076 ms。低分辨率占 82.5% 段数 / 51.7% 字节 / 84.1% 覆盖时长，是历史低档录像，不代表当前画质。
- **生产相邻目标正例**：NOT_RUN（生产自然触发仅单次目标 18231、18235；相邻目标场景为 LAB_VERIFIED）。
- **历史人脸一致性**：只读检查 checked 22 / consistent 12 / suspect 1 / unsupported 9 / unknown_model 14 / needs_review 10；不做自动修改（KJ-R38-005 仍 OBSERVING）。

## 三、历史登记（沿用原 ID）

| ID | 标题 | 当前状态 | 本轮处理 | 备注 |
|---|---|---|---|---|
| KJ-R39-001 | 空闲 AI 目标镜头画质状态只依赖闭合分段；录像开关不重算取流计划 | PROD_VERIFIED | 本轮在 record_quality 增加 15s 源新鲜度（KJ-R40-005），生产三路仍 verified_max | 延续观察 |
| KJ-R39-002 | 空闲录像器显示「正在写入 0 B」；存储/缺口口径混淆 | PROD_VERIFIED | 本轮存储卡重写（KJ-R40-006）、单位统一（KJ-R40-012） | 延续观察 |
| KJ-R39-003 | deploy_guard 不识别 ai_targets 空闲态 | PROD_VERIFIED | 本轮加强守卫判定（KJ-R40-007），两次部署 post 0 FAIL | 延续观察 |
| KJ-R39-004 | 320px 设置→人脸页横向溢出 | PROD_VERIFIED | 本轮 67 张 AFTER 截图全 0 溢出 | 保持 |
| KJ-R39-005 | R38 复审包补丁相同易误读 | FIXED | 本轮复审包 product/full 标注与三份差异（含 v0.36.50→v0.36.51） | 保持 |
| KJ-R38-001 | 对齐裁切候选直接嵌入路径（人脸录入） | PROD_VERIFIED | 本轮未改 | 保持 |
| KJ-R38-002 | 前端错误提示优先显示机器码 | PROD_VERIFIED | 本轮未改 | 保持 |
| KJ-R38-003/004 | 320px 弹窗/人脸选择器溢出 | PROD_VERIFIED | 本轮全 0 | 保持 |
| KJ-R38-005 | 历史人脸资料一致性需复核 | OBSERVING | 只读检查接口与界面提示已上线；未自动修改 | 需所有者授权后才做修复 |
| KJ-R38-006 | 相邻目标前录丢失（关闭即清环） | LAB_VERIFIED + PROD_VERIFIED（单目标） | 本轮真实媒体相邻目标测试通过；生产相邻正例 NOT_RUN | 延续观察 |
| KJ-R37-006 | 生产录像模式被切换（owner） | OBSERVING / 已确认 owner 操作 | 本轮未改模式 | 保持 |
| KJ-UI-R33-006 | 概览提示合并 | OPEN | 本轮未处理（不在本轮范围） | 保持 OPEN |

## 四、本轮巡检（只读）

- 生产探针（v0.36.51，02:17:08Z）：3 路录像镜头 verified_max（HEVC 2560×1440，fps 14.96/15.01/19.99，kbps 837/789/316）；预缓冲 10.5/13.4/13.0 s；`alerts=0`；`face_consistency` 只读计数如上；`record_modes` 6 镜头均 configured/effective/applied=ai_targets（3 路录像 ai_healthy=true，3 路未开启 detect_off）。
- 生产日志（部署后）：仅 WARN（decode concealment frames、截图会话关闭的 live ffmpeg POC 告警）与 INFO ai event，无 ERROR/panic；容器 healthy，restarts=0。
- 生产业务计数：5 相机 / 6 镜头 / 3 人物 / 22 人脸 / 3 标签；备份 12 份保留；`/vol5` 剩余 909,313,863,680 B（9%）。
- 本轮无新 P0/P1 未修复项；无删除真实数据操作。
