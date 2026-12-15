# AI 检测评估 · Round 31

版本：`v0.36.39`（`f4c0982`）　时间：2026-12-15（Asia/Shanghai）

- 本轮**未运行**任何真实模型/动态素材实验（`ai.supplement_sec=0`、`ai.tiles=0`、共享转码默认关均保持）。
- 代码状态核对：KJ-AI-R29-001 修复在 `b54bbdb`（跳过帧不再老化 tracker；`floorConfirm()` 复用普通 tracker 匿名 id；`stillTracker.confirm` 保留传入 TrackID；`internal/runtime/ai_continuity_test.go` 两个单测，`go test ./internal/runtime` 通过）。状态：**CODE_FIXED（单测）；LAB_VERIFIED / PROD_VERIFIED NOT_RUN；未发布**。
- KJ-AI-R29-002（带 B 帧 H.264 输入 offers=0，P1）：**OPEN（本轮受控夹具未复现）**。用 x264 `bf=2` 的 1280×720/15fps H.264 夹具：① 直接经 `decode.Extractor`（生产 ffmpeg 5.1.9）→ 解码 4 帧（无 B 帧对照 4 帧）；② 经 mediamtx RTSP → `rtspsource` → `Extractor` → B 帧 176 帧/6 关键帧/解码 8 帧，无 B 帧 169/6/7。另观察到用 `-stream_loop -1 -c copy` 循环发布裸 `.h264` 时 ffmpeg 报 `Timestamps are unset` 并退出（接收端 0 帧）——这是夹具/发布端问题，不是 Kanjia 缺陷；R29 的原始夹具与发布条件需原样重建才能复现。真实模型 offers/infer/event 未在本夹具上跑；HEVC B 帧、Recorder 回归未做。证据 `evidence/decode-bframes-round-31.json`。
- 真实许可动态素材、独立标注 TP/FP/FN、资源 p50/p95、`run.ais` 重建回归（KJ-AI-R27-002）：**NOT_RUN**。
- 未生成 `ai-evaluation-round-31.json` / `decode-bframes-round-31.json`（没有新实验，不造空数据）。