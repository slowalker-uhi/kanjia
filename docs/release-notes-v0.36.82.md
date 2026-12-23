# Kanjia v0.36.82 — 新事件自动封面、封面候选工作台修正、原始录像误删与容量安全

本版把事件封面从「手动重选」推进到「新事件自动择优」，并修复原始录像删除/容量
暂停的安全缺口。

## 新事件自动封面
- 新产生的事件仍立即保存触发帧封面；随后由有界后台任务（1 并发、队列 16、
  延迟 2.5s、每事件最多 1 次）复用工作台同一套候选与评分链路（Go 参考实现 +
  Rust cover-score）。只有「局部运动证据偏向当前帧且分数 ≥10」时才替换初始封面。
- 初始封面为未验证（unverified）；同一帧有真实检测框时为 target_present（不再自动替换）。
  人工选择/撤销过的封面不会被自动任务覆盖（只处理 thumb_source=trigger_frame 的事件）。
- 列表通过 SSE 原地更新同一事件 ID 的封面，不重建正在播放的视频。

## Rust cover-score v2 与严格采纳
- 协议升级到 cover_score_protocol=2：没有参考帧时返回 no_reference，不再用全零
  「假背景」参与评分（KJ-R61-001）。
- Go 对整批结果做完整校验（ID、有限值、范围、reason/ok/present/score 与推荐一致）；
  只有整批与 Go 参考结果一致才采纳为 engine=rust，任何分歧/超时/协议错误都保留
  Go 原结果（engine=go，shadow=fallback/diverged），禁止半批覆盖。
- 推荐只来自 localized_current + present=current + score≥3；helper 路径校验补上
  父目录不可被组/其他用户写；高分辨率网格仍 ≤64×64。

## 工作台与来源/时间标注
- 候选采样优先包含触发锚点的原始段；移除「历史检测记录邻近 = target_present」的
  猜测（同一解码帧没有同帧检测就不标目标）。
- 来源按 root_alias/source_kind 正确区分 原始录像 / 归档录像 / 事件短片；偏移改为
  「片段内 +Xs」；质量标签如实标注「局部运动证据（启发式）」「检测记录邻近（画面未验证）」。

## 原始录像保护与容量安全（上线门禁）
- 单条/批量手工删除改用原子条件 DELETE：同一 SQL 里检查事件依赖（body + 已生效
  策略/证据窗口）、closed、路径一致；被保护/写入中返回 409（segment_protected /
  segment_open），批量返回 skipped 明细；unlink 失败返回 500（unlink_failed）。
- 回收只删除 closed 且无事件依赖的段，使用删除返回的真实路径，unlink 失败不计入成功。
- 新增独立的容量安全门（启动即检查 + 每 15s）：录像卷可用空间 ≤ 硬安全余量
  （MinFreeGB，默认 1GiB）或卷状态未知时，暂停受影响卷的新录像写入并给出告警；
  释放空间超过余量+滞后阈值（总容量 1%，至少 256MiB）后自动恢复。
- 事件保护查询失败时不再跳过容量检查；证据窗口结束时间改为与 recorder 相同的帧时钟。

## 测试与门禁
- 新增 DeleteSegmentSafe 回归（保护中/写入中/可删除）、Rust missing_reference、
  Go 全量门禁与 race、Rust fmt/clippy/test/build --locked、Python guard、JS 语法与编码检查。
