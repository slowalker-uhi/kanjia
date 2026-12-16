# AI 检测评估 · Round 31

版本：`v0.36.39`（`f4c0982`）；后续提交 `8b2fd74`（decode 竞态修复，未发布）　时间：2026-12-15 / 2026-12-16（Asia/Shanghai）

## 一、KJ-AI-R29-001（AI 连续事件）状态核对

- 修复 `b54bbdb` 已在 `v0.36.38`（`deb83a3` 之前、`v0.36.37` 之后）→ **已随 v0.36.38 发布并部署到生产**（生产 v0.36.39 包含该修复）。上一版报告写“未发布”有误，此处更正。
- 代码内容：`internal/runtime/ai.go`（跳过帧不再 `tracker.Update(nil)`；`floorConfirm()` 先 `a.tracker.Update(ins, now)` 把普通 tracker 的匿名 id 赋给 dets，再 `a.still.confirm`）；`internal/runtime/ai_supplement.go`（`stillTracker.confirm` 保留传入 TrackID）；`internal/runtime/ai_continuity_test.go` 两个单测。
- **真模型 LAB 回归（2026-12-16，`kanjia:v0.36.38`，补充 10 s，90 s 窗）**：真实 `yolo11n.onnx`（SHA `634279b4…053b`）+ onnxruntime 1.32.0（CPU 2 线程，640），mediamtx 发布 `person-still-nobf.mp4`（1280×720 15fps 60s：0–6 s 走入、6–46 s 静止、46–52 s 走出、52–60 s 空，循环）。结果：`offers=181`、`frames=181`、`skipped_still=145`、`infer_start=36`、`infer_ok=36`、`infer_fail=0`、`floor_runs=7`、`floor_confirmed=5`、`floor_events=5`；事件 3 条：person id 1（7.29–16.80 s，0.851）、motion id 2（26.72–36.72 s，0.055）、person id 3（42.80–53.79 s，0.807）。对照 R29 同族刺激（b54bbdb 之前镜像，`still-new-10`）为 5 条 person 事件 → 本轮 2 条 person 事件，静止段确认合并到同一事件。`track_ids` 在事件 API 仍为 null（匿名 id 不落库）。
- 状态：**CODE_FIXED + LAB_VERIFIED（真模型、受控片段、supplement_sec=10 仅 LAB）+ RELEASED/DEPLOYED（v0.36.38/.39）**；真实动态静止素材、多人/遮挡、真实精度（TP/FP/FN）与 `run.ais` 重建回归仍 NOT_RUN。
- 证据：`evidence/ai-regression-round-31.json`。

## 二、KJ-AI-R29-002（带 B 帧 H.264 输入 offers=0，P1）

- **本轮复现**：受控 B 帧片段 `person-still.mp4`（x264 veryfast crf20，has_b_frames=2，900 帧，关键帧 AU 0/250/500/750，60 s）经 mediamtx RTSP（`-re -stream_loop -1 -c copy -f rtsp`）→ `kanjia:v0.36.38` 真模型 LAB：camera frames 持续增长（43/118/193…，15/s）但 `/api/ai/status` `offers=0`、`frames=0`、`floor_runs=0`，90 s 无事件。同一发布方式换无 B 帧重编码（`-bf 0`）→ offers 10→60、floor_runs 1→3、出现 `ai event ... kind=person tracks=1 score=0.851`。
- **根因（`internal/decode/decode.go`）**：`Extractor` 的 `skipping` 门控竞态。`New()` 时 `skipping=false`（零值），`Start()` 之后 `run()` 才置 `skipping=true`；若 `Write(AU0 关键帧)` 先于 `run()` 置位，AU0 入队且 `skipping` 仍为 false，随后 `run()` 置 `skipping=true` 把 AU1…249 全部丢弃；ffmpeg 只收到 AU0，随后直到下一关键帧（keyint 250 → 16.7 s）无数据。B 帧流 + `-fflags nobuffer` + `-err_detect explode` 下 ffmpeg 5.1.9 报 `Too many errors when draining, this is a bug. Stop draining and force EOF` → `Error while decoding stream #0:0: Internal bug, should not have happened` → `Conversion failed!`，0 帧 → offers=0。对照：无 B 帧长 GOP（-bf 0 -g 250）同一 gap 不触发该 ffmpeg 错误（frames=50）。`TestBFrameProbe` 3 次中 2 次 83 帧 / 1 次 0 帧，与竞态一致。
- **修复（`8b2fd74`，未发布）**：`New()` 设 `skipping: true`；`Write()` 全程持锁（入队也在锁内）；新增 `rearm()`（ffmpeg 退出后重新置 `skipping=true` 并排空队列）；`loop()` 在 `run()` 返回后调用 `rearm()`；`run()` 去掉开头重复置位。单测：`TestFreshExtractorWaitsForKeyframe`、`TestWriteSkipsToTheNextKeyframe`、`TestRearmDropsQueuedFramesAndWaitsForKeyframe` 等。验证：`decode.test` 的 `TestBFrameProbe` 3/3 frames=83；`go test ./internal/decode ./internal/media ./internal/source/rtspsource` 通过；kanjia 镜像内 decode 测试（含 H264/HEVC 真实 ffmpeg）全 PASS。
- **仍 OPEN 的部分**：修复后 RTSP 路径（rtspsource→Extractor）对 B 帧流在 15–20 s 窗口仍 `decoded=0`（`TestRTSPBFrameProbe`：frames=172–256、keyframes=6–9、decoded=0；对 nobf 片段 PASS：frames=174、decoded=8）。进一步测量：Extractor 在真实 15 fps 节奏下对 B 帧流首帧要到第 2 个关键帧（keyint 250 时 ~18.6 s；bf2-g30 时仍 20 s 内 0 帧），与 `-fflags nobuffer` 对 B 帧流的交互有关；rtspsource 实际 emit 的 AU dump（81 AU、3 关键帧、ffmpeg 直接解码 81 帧正常）经 Extractor 12 ms/66 ms 喂入均 0 帧。该剩余问题需继续定位（下一步：去掉/替换 `-fflags nobuffer` 或调整 fps 滤镜/解码缓冲并做 A/B），**未达发布条件，不发布**。
- 未验证：真实模型在 B 帧流上的 offers/infer/event（修复前后均未通过）、HEVC B 帧、Recorder 回归、R29 原始夹具原样重建。
- 证据：`evidence/decode-bframes-round-31.json`。

## 三、其他

- 真实许可动态素材、独立标注 TP/FP/FN、资源 p50/p95、`run.ais` 重建回归（KJ-AI-R27-002）：NOT_RUN。
- 未生成 `ai-evaluation-round-31.json` / CSV（没有新评测，不造空数据）。
