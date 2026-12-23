# Round 59 报告：事件录像安全保留、原始录像状态说明与封面局部运动证据

交付版本：**v0.36.78**（`750ea4c`）+ **v0.36.79**（`b89f652`，详情当前封面 URL 修复）；生产运行 v0.36.79（image `46223e3f26e9…`，2026-12-23T00:47:11Z 启动，restarts=0）；回滚镜像 v0.36.78（`528951affa8a`）。基线 v0.36.77（`b52f0c5`）。

## 一、用户成果表

| 用户问题（旧行为，v0.36.77） | 新行为与入口 | 正式版本 / 生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|
| 事件对应的原始录像在 AI 目标模式下只有短片/无原始证据（运动/规则/非目标 AI 事件） | 事件卡片与详情显示可解释的原始录像状态；证据窗口事件有统一覆盖结果 | v0.36.78；已部署 | 新自然队列 200 条（motion 187/person 8/vehicle 5）全部 raw_media_state=available、raw_reason=ok；clip ready 199/partial 1 | 仅索引级；逐帧解码抽查未跑 |
| 容量回收可能被受保护录像段卡死，或保护查询失败时继续删段 | 清理按镜头键集分页跳过受保护段继续推进；失败跳过；无法回收时 disk_low「容量回收暂停」告警 | v0.36.78；已部署 | 单元测试：500 受保护 + 1 尾部被删；容量告警触发；全量 Go gate 通过 | 真实磁盘压力注入未做（LAB 仅单测） |
| 封面按单帧纹理梯度挑选，静态纹理/曝光变化可能胜过真实运动；好封面可能被覆盖 | 相邻帧局部运动证据（最大连通变化区域），全局曝光变化判 0；trigger_visible/target_present 不被自动覆盖；无更优候选保留旧图 | v0.36.78；已部署 | 单元测试：纹理静态 35 分被判 0，局部运动 5.83 胜出；生产事件 25088 重选 202 → ready（motion_nearby） | 内容是启发式运动证据，非目标识别；新自然空封面→含目标改善未验证 |
| 详情看不到当前封面、重选结果不刷新 | 详情「当前封面」小图 + 重选有界轮询原地刷新；失败保留旧图 | v0.36.78 + v0.36.79（URL 修复）；已部署 | 生产 24811 当前封面 naturalWidth=2560、HTTP 200；flow-after 无「封面文件缺失」 | 合并卡片成员状态仍 OPEN（KJ-R58-006） |

## 二、基线只读审计

- 版本：v0.36.77（`b52f0c5`），生产 BEFORE；扫描 6000 条列表事件，AI_TARGET ended 697（full 575 / partial 122），pre_missing_any 106（p95 5000ms），raw full 689 / partial 8，anchor estimated 143。
- 新自然队列（部署后 v0.36.78 实例 uptime 29409s 内 200 条）：全部 raw available/ok。
- 真实问题：v0.36.78 AFTER flow 详情出现「当前封面 封面文件缺失」（24811）→ 定位为 coverCellHTML 重复拼接 `?v=` 截断令牌（401）→ v0.36.79 修复并生产验证。

## 三、本轮改动

- `750ea4c`（v0.36.78）：enforceRetention 键集分页 + fail-safe + 每段删除前再校验 + 真实删除计数 + 容量暂停告警（KJ-R59-001）；证据窗口持久化 evidence_from_ms/evidence_to_ms + 规则类型纳入清理（KJ-R59-002）；相邻帧局部运动封面证据 + 保留更优旧封面（KJ-R59-003）；raw 来源支持归档根 + closed/no-error 校验 + 旧封面删除限制根目录（KJ-R59-004）；covinput/httpapi 证据窗口覆盖 + rawMediaContract 原因重写（KJ-R59-005）；详情当前封面小图 + 重选轮询（KJ-R59-006 部分）。
- `b89f652`（v0.36.79）：详情当前封面小图 URL 复用 thumbURL（修复 401 导致「封面文件缺失」）（KJ-R59-007）。

## 四、门禁与验证

- Go gate：BUILD_OK VET_OK TEST_RC=0 RACE_RC=0（race covcontract 1.017s / covinput 1.017s / mediaverify 1.015s / track 1.014s / thumbverify 1.351s / runtime 50.721s / httpapi 123.398s / store 208.802s）。
- Python deploy_guard 测试：59 tests OK。Node 测试：97/97。
- Rust：NOT_RUN（本轮未改 Rust；`cover-score` 模块未实现）。
- UI harness / LAB 合成媒体：NOT_RUN（本轮未更新/运行 harness）。
- CI：51209987267（ci）、51209995114（release）、51210087511（integration）对 `b89f652` 全部 success；v0.36.78 对应 51100651702 / 51100660698 / 51102638157 success。
- 生产：guard pre 0 failures（备份 kanjia-20261223-084536.db）；部署 v0.36.79（image `46223e3f26e9…`，00:47:11Z，restarts 0）；guard post 0 failures：历史 parity PASS 15 windows（matched_impl_batches=17）、recent NO_SAMPLE（15 before_instance_start）、clip queue pending 0 total 23887、hard 0 recoverable 414（WARN）、文件 23887/23887 verified、unverified 516、missing 0、unknown 0、pipeline 6 lenses 10517 frames、binary matches、无新增 ERROR。
- 截图：BEFORE v0.36.77 33 张 + HOTFIX-BEFORE v0.36.78 33 张 + AFTER v0.36.79 33 张，overflow 0；UI ZIP 99 shots / 109 entries / 9,269,523 B；review pack 2,731,180 B / 1061 entries / snapshot 1041。

## 五、生产验收

- 新自然队列 200 条全部 available/ok（证据类 187、目标类 13）；thumb_quality motion_nearby 187 / target_present 13；clip ready 199 / partial 1。
- 封面重选：event 25088 202 → ready，`3/25088-r1.jpg`，quality motion_nearby，source raw_segment，attempt 1，requested_mode reselect，frame_time_quality unknown。
- 封面小图修复：event 24811 详情当前封面 naturalWidth=2560，HTTP 200；flow-after 无「封面文件缺失」。
- AI_TARGET 审计（v0.36.79）：714 ended（full 591 / partial 123），pre_missing_any 107，raw full 706 / partial 8，anchor estimated 165，evidence index_only 714；KJ-R53-006 保持 OPEN（本轮无新自然 AI_TARGET 前录逐帧解码证明）。

## 六、未运行 / 限制

- Rust `cover-score`：NOT_RUN；UI harness / LAB 合成媒体：NOT_RUN。
- 真实磁盘压力/容量回收注入：仅单元测试；生产未做故障注入。
- 归档封面候选生产样本（KJ-R58-005）未验证；合并卡片成员状态（KJ-R58-006）未实现。
- 新自然 AI_TARGET 前录逐帧解码证明：无合格样本，KJ-R53-006 OPEN/OBSERVING。
- 下一步建议：合并卡片成员状态展开（KJ-R58-006）+ 归档封面候选验证（KJ-R58-005）+ 空封面→真实目标封面样本的 LAB/生产验证；或按 R59 提示词评估 Rust cover-score 模块。

## 七、清理

- 本地：git rm 删除 docs/audits/round-58（R58 报告与截图包；所有者已收到 R58 交付，历史在 git）；删除 runs/r58 与 runs/r59 的 release78/79、shots-before/after/after-78、review 共 463.6 MB（486124490 B）。docs/audits 现只保留 round-59（7 文件）+ README + MEDIA-PIPELINE-BASELINE。
- 生产：删除旧镜像 v0.36.76（07b5d4f04680）、v0.36.77（9ddaf1e628cb）与 /tmp 的 v0.36.78/v0.36.79 tar；保留运行中 v0.36.79（46223e3f26e9）与回滚 v0.36.78（528951affa8a）；/vol5 剩余 853 GB。
- 云端：GitHub artifacts 52 个 / 4871879444 B → 删除 10 个 / 885959107 B（R58 的 ci/release/integration/docs CI 运行）→ 剩余 42 个 / 3985920337 B；当前轮与回滚/官方 Release 资产保留。


## 八、交付物（docs/audits/round-59，共 7 个文件）

ROUND-59-REPORT.md、AUDIT-ROUND-59.md、GITHUB-REVIEW-ROUND-59.md、UI-UX-ROUND-59.md、ui-event-motion-retention-round-59.json、CODE-REVIEW-PACK-ROUND-59.zip、KANJIA-UI-ROUND-59-v0.36.79.zip。
