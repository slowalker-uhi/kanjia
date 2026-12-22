# Round 58 报告（ROUND-58-REPORT）

## 一、用户成果表

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| AI 目标模式下，运动/规则事件只生成短片，事件页显示「原始录像未保留」 | v0.36.76：ai_targets 只对目标事件 arm 录制器；普通运动事件 raw none（24510 等 7/8 卡片） | 事件创建时申请有界原始录像证据窗口；新运动事件 raw_status=full、raw_media_state=available、recording_intent=evidence | v0.36.77（b52f0c5），生产镜像 9ddaf1e6…，2026-12-22T12:32:06Z 启动，restarts 0 | 24810/24811 raw full/available；clip ready；卡片/详情截图 BEFORE 33 / AFTER 33；guard post 0 failures | 证据窗口受 16MiB ring/GOP 与已应用 pre/post 限制；真实文件帧级解码未做 |
| 卡片把 raw none 一律写成「原始录像未保留」，无法解释原因 | v0.36.76 | 卡片/详情显示 已保存/部分保存/写入中/缺失/关闭/过期/未知 等状态与原因（raw_media_state/raw_reason_code/recording_intent） | 同上 | 新事件 available/ok/evidence；旧事件 unknown（诚实） | 历史事件无原因字段保持 unknown |
| 已就绪的空封面无法重选 | v0.36.76：仅 unavailable/missing/failed 可修复 | 事件详情「重新选择事件封面」→ 6 候选内容评分、JPEG 校验、CAS 替换、失败保留旧图 | 同上 | 24811 POST reselect → 202 → thumb_path 24811-r1.jpg、thumb_quality motion_nearby | 内容评分为启发式，不识别具体目标；空封面→含目标的真实改善未验证 |
| 事件存活期内原始录像可能被保留策略清理 | v0.36.76：enforceRetention 不看事件依赖 | 存活事件证据窗口内录像段受保护；事件过期/删除释放；共享段按最大截止时间 | 同上 | TestEventProtectionCoversPolicyAndEvidenceWindows；guard post 0 failures | 容量紧急回收/手动清理路径未注入验证 |

## 二、基线

- 基线版本 v0.36.76（c91fc31），main 9f7db92；生产镜像 07b5d4f04680；回滚版本 v0.36.76。
- 只读探测（2026-12-22 11:29Z）：24510/24508/24507/24506/24505/24504/24503 为 motion-only 事件，raw none、policy None、clip 多数 ready；24509 person raw full → 根因确认 KJ-R58-001。

## 三、变更

- b52f0c5（v0.36.77）：ai_targets 运动/规则/非目标 AI 事件证据窗口（recorder.NoteEvidence）；store EventProtection + enforceRetention 保护；EventCoverage raw_media_state/raw_reason_code/raw_evidence_level/recording_intent/event_anchor_ms；封面 thumb_quality + 唯一文件名；POST /api/events/{id}/thumb/reselect（候选评分/CAS/失败回滚）；events.js 状态文案、raw 状态原因、封面重选按钮。
- 新增测试：TestAITargetsNoteEvidenceArmsBoundedWindow、TestEventProtectionCoversPolicyAndEvidenceWindows；Go httpapi/store/runtime/recorder 测试通过。

## 四、门禁

- check_encoding 964/0、check_js_syntax 27/0、check_js_imports 26/161/0、check_secrets 19 staged items 无发现。
- Go：BUILD_OK VET_OK；httpapi 33.5s、store 13.8s、runtime 14.6s、recorder 0.39s 测试通过。
- CI 51056885952 success、release 51056896093 success、integration 51057093163 success（b52f0c5）。
- Rust/UI harness/LAB 本轮未重跑（NOT_RUN）；现有 Rust 模块未改动。

## 五、发布与部署

- Release v0.36.77 已发布（2026-12-22T12:28:25Z，7 assets）；镜像 tar sha256 a3f3a2a0e80ae2430954b9657dac3a1cb592f1bbabb2d489263a1734a17878b1；in-image binary 8bd4f150…；helper fd01b49c…。
- 生产部署：镜像 9ddaf1e628cb1f564fe6762c716df4bb99b3f3cd368c954c3423e50a0392ce62，2026-12-22T12:32:06Z 启动，restarts 0；回滚 v0.36.76（07b5d4f04680）。
- guard pre 0 failures（备份 kanjia-20261222-203039.db）；guard post 0 failures：historical parity PASS 15 窗口 matched_impl_batches=17；recent NO_SAMPLE 15；clip queue pending 0 total 23603；hard 0 recoverable 416（WARN）；files 23603/23603、missing 0、unknown 0；pipeline 6 lenses 158471 frames。

## 六、生产验收

- 新自然运动事件 24810/24811（camera-1/lens-1，12:33–12:34Z）：raw_status full、raw_media_state available、raw_reason_code ok、recording_intent evidence、clip_state ready、thumb_quality motion_nearby。
- 24809（部署前 12:31:58Z）raw unknown（诚实）。
- 封面重选：24811 → 202 accepted → thumb_state ready、thumb_path 24811-r1.jpg、thumb_quality motion_nearby。
- 事件审计（最近 200 条）：motion 164/person 36；available 56、unknown 141、partial 3；intent evidence 10、target 3、none 187；clip ready 199、failed 1。
- 截图：BEFORE v0.36.76 33 张（取自 R57 AFTER，同版本）、AFTER v0.36.77 33 张，overflow 0。
- 未验证（NOT_RUN）：真实空封面→含目标的前后对比；新自然 AI_TARGET 事件帧级 pre/post；Rust cover-score；LAB 合成媒体；UI harness。

## 七、清理

- 本地：删除 docs/audits/round-57（git rm）与 runs/r57、runs/r58 的 release77/shots-before/shots-after/review 等中间产物，共释放 234.0 MB；保留 docs/audits/round-58 7 个交付文件、runs/r58 脚本与只读探测日志。
- 生产：删除旧镜像 kanjia:v0.36.75 与 /tmp/kanjia-image-v0.36.77.tar；保留运行中 v0.36.77（9ddaf1e628cb）与回滚 v0.36.76（07b5d4f04680）；/vol5 可用 854 GB。
- 云端：清理 Round 57 的 10 个 artifacts（46 → 36 个，4428368207 → 3542546044 B，删除 885822163 B）。
- 清理后复核：生产容器 v0.36.77 healthy、restarts 0；guard post 0 failures。


## 八、下一轮建议

- 补归档目录封面候选与合并卡片成员状态（KJ-R58-005/006）；在真实空封面事件上验证重选内容改善；继续只读观察新自然 AI_TARGET 事件的 pre/post 与证据窗口上限。
