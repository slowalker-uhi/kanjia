# AI 检测评估 · Round 29

版本：`v0.36.35`（`7a54ef3`）　时间：2026-12-15（Asia/Shanghai）
机器可读：`ai-evaluation-round-29.json` / `.csv`；原始证据：`evidence/still-*.json`、`evidence/still-clip.json`

---

## 一、模型（与 R24–R28 相同）

`yolo11n.onnx` 10,930,182 B `sha256:634279b40c07c6391472c51ad45b81ebc48706a9a1fe72dd3396322acd0c053b`（本轮由 `stage_ai29.sh` 从生产容器只读拷贝，哈希一致）；ONNX Runtime 1.32.0，CPU 2 线程；输入 640×640；16 类；person 0.45 / vehicle 0.5 / pet 0.35；NMS 0.45；max 32。

## 二、受控静止片段回归（R27 片段重制）

片段：`runs/r29/clip/person-still-nobf.mp4`，1280×720，15 fps，60 s：0–6 s 走入、6–46 s 静止、46–52 s 走出、52–60 s 空；`-bf 0 -g 30`；循环发布到 `rtsp://kj-rtsp:8554/clip`。隔离 LAB（`kj-ab`，端口 18781，独立数据目录），`supplement_sec` 10 或 0，`record=false`，`detect` 经 false→true 重建管线。窗长 90 s。

| 臂 | offers | skipped_still | infer_start/ok | floor_runs | floor_busy | floor_new | floor_confirmed | floor_events | person 事件 | 运动事件 | 守恒 |
|---|---|---|---|---|---|---|---|---|---|---|---|
| 旧 `v0.36.32` supp 10 | 181 | 137 | 44/44 | 8 | 0 | 1 | 5 | 5 | **5** | 2 | balanced |
| 新 `kanjia:r29`（b908aff）supp 10 | 181 | 149 | 32/32 | 8 | 0 | 1 | 6 | 6 | **4** | 1 | balanced |
| 新 `kanjia:r29` supp 0 | 181 | 145 | 36/36 | 0 | 0 | 0 | 0 | 0 | 3 | 2 | balanced |

人形事件起始偏移（s）：旧 7.32 / 23.3 / 38.81 / 53.31 / 83.3；新 6.85 / 37.28 / 52.85 / 67.26；基线 0.81 / 45.31 / 60.8。所有事件行 `track_ids=null`。

**结论**：
1. 补检路径真实执行：两臂 supp 10 都出现 `floor_runs=8`、`floor_confirmed=5/6`、`floor_events=5/6`。
2. b908aff 的同轨迹续写**没有**把持续静止存在收成一条事件：旧版 5 条、新版 4 条；基线（supp 0）3 条为运动边沿。见 KJ-AI-R29-001。
3. 带 B 帧的 H.264 片段在旧/新镜像上都出现 `offers=0`（camera frames 增长、解码 ffmpeg 进程存在、`keyframe_age_ms` 正常）；`-bf 0` 重编码后正常。见 KJ-AI-R29-002。
4. **根因（代码级）**：静止期每 0.5 s 的跳过帧在 `internal/runtime/ai.go:678` 调 `a.tracker.Update(nil, now)`，`internal/track/tracker.go:79` 的 `maxMisses=5` 使普通轨迹约 2.5 s 即被丢弃；floor 分支 `internal/runtime/ai.go:766` 同样 `Update(nil, now)`。补检确认的检测来自 `stillTracker`（`internal/runtime/ai_supplement.go:34` `supplementIDBase = 1 << 40`），与普通 tracker（id 从 1 起）不交集；`extendOpen`（`ai.go:310`）在 `now-lastFire ≥ gap`（默认 20 s）时只认 `sharesTrack`（`ai.go:333`）的 ID 交集，否则新开事件。因此 b908aff 的跨窗续写在 normal→floor 转换处必然失效——修复要让同一存在在 motion/floor 两种节奏间共享同一匿名 ID（或在静止期保留/重绑轨迹），不能只调时间窗。

## 三、未做

真实许可静止视频 A/B 与独立标注（TP/FP/FN）、资源测量（CPU/RSS/p50/p95/队列等待）、run.ais 重建回归（KJ-AI-R27-002）——均 NOT_RUN。人脸：未做新操作，`faces_eligibility` 与 R28 相同。
