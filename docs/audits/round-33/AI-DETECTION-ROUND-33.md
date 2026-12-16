# AI 检测 · Round 33

版本：`v0.36.42`（`1a7a8a4`）　时间：2026-12-16（Asia/Shanghai）

## 结论

- 本轮**未改动** AI 检测代码、模型、阈值或调度；`stream.live_ws=false`、`stream.shared_transcode=false` 保持；`supplement_sec` / `tiles` 未配置（默认 0），不重做旧贴片实验。
- 未验证的 B 帧 keyframe gate（`8b2fd74`）在 Round 32 已由 `6bb4ebe` revert，**不在 v0.36.41 / v0.36.42 中**；`f782b45` 探针测试保留。
- 本轮未运行 AI 回归（`runs/r33` 无 ai-regression 产物）→ **NOT_RUN**。

## 生产配置核对（只读）

| 项 | 值 |
|---|---|
| ai.enabled | true |
| model | `yolo11n.onnx` |
| runtime_lib | `libonnxruntime.so` |
| min_score | 0.45 |
| fps | 2 |
| concurrency | 1 |
| classes | 23 |
| 类别阈值 | person 0.45 / pet 0.35 / vehicle 0.5 |
| event_gap_sec | 20 |
| supplement_sec / tiles | 未配置 → 默认 0 |

## 生产只读状态（部署后巡检，13:37:56Z）

- 5 相机 / 6 镜头；3 路活动镜头录像索引在推进（count 3098/3061/3056，bytes 28,946,770,264 / 30,340,545,941 / 30,727,436,850）；3 路 count 0（2 台离线相机 + 相机 5 未开录像镜头），升级前后一致。
- 7 天事件总数 7944；告警 1 条开放 `camera_offline`（count 6159，既有离线相机），本轮未新增告警类型。
- 容器 healthy、restarts=0，日志无新增 ERROR 行。

## 未做 / 历史

- KJ-AI-R29-002（B 帧 H.264 offers=0）：**INVESTIGATING**；本轮无新假设、未实验。
- KJ-AI-R31-001（Extractor keyframe gate）：**REVERTED / 未发布** → 归入 KJ-AI-R29-002。
- KJ-AI-R29-001（补检同轨迹未收成一条事件）：LAB_VERIFIED + 已发布；本轮未重跑（NOT_RUN）。
- KJ-AI-R27-002（run.ais 重建映射）：CODE_FIXED；回归 NOT_RUN。
