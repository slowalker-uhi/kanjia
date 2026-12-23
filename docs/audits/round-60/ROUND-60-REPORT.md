# Round 60 报告 — 事件封面候选工作台、Rust cover-score 与容量安全

**日期**：2026-12-23（UTC+8）
**基线**：v0.36.79（b89f652），main 7430373（docs）
**交付**：v0.36.80（dc53668）+ v0.36.81（265e8cf）
**生产**：v0.36.81，镜像 `sha256:2d7cabf7…`，启动 2026-12-23T04:24:14Z，restarts 0，回滚 v0.36.80

## 1. 用户成果

| 实际用户问题 | 旧行为（v0.36.79） | 新行为与页面入口（v0.36.81） | 验证方式 | 仍有限制 |
|---|---|---|---|---|
| 事件页只能看到一张「重新生成」的封面，看不到事件发生时的运动主体 | 详情封面只有「重新选择事件封面」；选帧逻辑只看单帧梯度/差分，可能选到空背景或离场画面 | 详情「当前封面」下新增「寻找运动画面」：返回 4–6 张候选缩略图（原始/归档/短片来源、相对时间、质量说明、推荐标记），可逐张查看、选「设为事件封面」、结果明确，旧封面在应用前始终可用，可短时撤销；候选由 Rust `cover-score` 计算（v0.36.81 起生产 engine=rust、shadow=matched） | 生产事件 25173：202 任务 → 5 候选 → 推荐 index 1（score 36.137, present=current）→ apply 200 → undo 200 恢复旧图；UI 截图与 flow-after.json | 默认新事件封面仍走旧 `writeThumbResult` 路径，未接入同帧证据自动择优（KJ-R60-001 部分修复） |
| 容量回收被事件保护卡死或误删；容量满时只是告警仍继续写 | R59 容量循环每 tick 从头扫，保护段 >4000 无法越过；无硬暂停 | 保留跨 tick keyset 游标、容量只删录像卷、真正磁盘硬安全预留：容量不足时暂停受影响卷写入并告警「容量不足，录制已暂停」，恢复后自动解除；手动删除受事件保护约束；设置页显示容量暂停横幅 | Go 单测（store/runtime/recorder/httpapi 全绿）；生产 guard 0 failures；设置页截图 | LAB 模拟磁盘/TOCTOU 注入 NOT_RUN；生产未做真实磁盘压力测试 |
| 事件证据窗口与 API/抽查/指纹/录制器事实不一致 | evidenceWindow 用 intended policy、covinput 按整页 union 统计资格 | 证据窗口改用 Applied 策略；covinput eligibility 按事件自身 body/policy/evidence 区间；指纹含 evidence_from/to/record_intent；coverage-input 与 mediaverify 支持 evidence scope | Go 测试通过 | 生产 UI/API 证据 scope 对照 NOT_RUN（需真实窗口样本） |
| 组卡只显示代表事件的状态 | 组卡只取代表行，其他成员媒体状态不可见 | 组卡显示「原始可用 X/N」成员计数，展开后每成员显示各自原始/短片状态与跳转 | UI 代码与截图；harness NOT_RUN | 混合组真实生产验证 NOT_RUN |

## 2. 生产验收

- **新自然事件（v0.36.81 之后）**：audit-after（2026-12-23T04:25Z 前后）714→728 ended AI_TARGET（full 605 / partial 123，pre_missing_any 107，raw full 720 / partial 8，anchor estimated 179，index_only 728）。新自然事件为 index-only 证据，未做逐帧真实解码证明（KJ-R53-006 OPEN）。
- **封面候选工作台**：生产事件 25173（motion，camera-1/lens-1，14:25Z 左右）真实任务：create 202，job ready，engine=rust，shadow=matched，5 候选；推荐 index 1（score 36.137，present=current，quality motion_nearby，offset 7173ms）；apply index 1 → 200 thumb_changed，thumb_quality motion_nearby，source raw_anchor，offset 8006；undo → 200 恢复原封面（undo_restored=false 仅因 updated_ms 设计差异）。
- **v0.36.80 → v0.36.81 修复**：v0.36.80 首次探测发现 cover-score engine=go、shadow=fallback；根因是 luma 网格固定 8px 在 2560×1440 下产生 320×180 单元，超过 Rust helper 64×64 上限；v0.36.81 改为自适应网格（cell=max(8,ceil(w/64),ceil(h/64))），新增高分辨率单测，生产复测 engine=rust。
- **BEFORE/AFTER 截图**：BEFORE v0.36.79 33 张、AFTER v0.36.81 33 张，overflow 0；封面候选/组卡/容量横幅在 AFTER 截图中可见。
- **guard**：pre 0 failures（备份 kanjia-20261223-122259.db）；post 0 failures（historical parity PASS 15 windows matched_impl_batches=17；recent NO_SAMPLE；clip queue pending 0 total 23954；hard 0 recoverable 414；files 23954/23954；pipeline 6 lenses 11392 frames；binary matches）。

## 3. 改动清单

- v0.36.80 `dc53668`：`internal/runtime/cover_candidates.go`（封面候选任务管理器、候选提取/评分、Rust `cover-score` 调用）、`internal/runtime/cover_score.rs`（Rust 纯算子：局部移动证据/出现-离场不对称/全局变化拒绝）、`internal/httpapi/handlers_cover_candidates.go`（POST cover-candidates、GET job/frames、POST apply/undo）、`internal/store/events.go`（PublishEventThumbCandidate CAS）、`internal/recorder/recorder.go`（SetPaused/Paused 容量硬暂停）、`internal/runtime/runtime.go`（容量游标/暂停/告警）、`internal/covinput/covinput.go`（事件级 eligibility/evidence）、`internal/mediaverify`（evidence scope）、`events.js`（候选工作台/组卡成员/容量横幅）、`settings.js`（容量暂停提示）。
- v0.36.81 `265e8cf`：`coverLumaGrid` 自适应网格 + `TestCoverLumaGridBoundedForHighResolution`。
- Rust：`crates/kanjia-media-core/src/cover_score.rs`、`main.rs` cover-score 子命令（`cover_score_protocol=1`）、`lib.rs`。

## 4. 门禁

| 门禁 | 结果 |
|---|---|
| Go build/vet/test | 通过（BUILD_OK VET_OK TEST_RC=0 RACE_RC=0；race runtime 49.0s / httpapi 111.5s / store 197.6s） |
| Rust fmt/clippy/test/build | 通过（RUST_GATE_OK，cover_score_protocol=1） |
| 静态检查 | check_encoding 973/0，check_js_syntax 27/0，check_js_imports 26/161/0 |
| CI / Release / Integration | 51241590646 / 51241596972 / 51241704791（v0.36.80）；51245655851 / 51245664007 / 51245829097（v0.36.81）全部 success |
| Python guard tests / node tests | NOT_RUN（本轮未重跑） |
| UI harness | NOT_RUN（待恢复） |

## 5. 清理

- 生产清理：移除镜像 kanjia:v0.36.78、v0.36.79（保留 v0.36.81 运行 + v0.36.80 回滚）；移除 /tmp 下 v0.36.80.tar、v0.36.81.tar；/vol5 853G 可用。
- 云端清理：删除 Round 59 运行产物 10 个 / 886032687 B（51209987267, 51209995114, 51210087511, 51216395463, 51218324179）；清理前 58 artifacts / 5315663059 B → 清理后 48 / 4429630372 B。
- 本地清理：git rm docs/audits/round-59；删除 runs/r59、runs/r60/release80、release81、shots-before、shots-after、review，共 483516433 B；保留 docs/audits/round-60 7 个交付文件、README、MEDIA-PIPELINE-BASELINE。
- 清理后生产健康复核：容器 healthy、restarts 0、v0.36.81 运行、v0.36.80 回滚镜像可用。

## 6. NOT_RUN 与下一轮建议

- NOT_RUN：UI harness 恢复与 Playwright 交互测试；LAB 模拟磁盘容量暂停/恢复与 TOCTOU；真实空镜→主体封面人工内容核对；真实归档/代表短片候选样本；新 AI_TARGET 前录逐帧解码证明（KJ-R53-006 OPEN）；Python guard/node 测试本轮重跑。
- 下一轮建议：恢复 UI harness；完成默认新事件封面自动择优（writeThumbResult 接入同帧证据）；修复 RevertEventThumbRepair 恢复 source_offset_ms/verify_engine/verify_ms；LAB 容量暂停/恢复与 TOCTOU 测试；真实归档候选样本验收。
