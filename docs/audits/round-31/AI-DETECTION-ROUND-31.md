# AI 检测评估 · Round 31

版本：`v0.36.39`（`f4c0982`）　时间：2026-12-15（Asia/Shanghai）

- 本轮**未运行**任何真实模型/动态素材实验（`ai.supplement_sec=0`、`ai.tiles=0`、共享转码默认关均保持）。
- 代码状态核对：KJ-AI-R29-001 修复在 `b54bbdb`（跳过帧不再老化 tracker；`floorConfirm()` 复用普通 tracker 匿名 id；`stillTracker.confirm` 保留传入 TrackID；`internal/runtime/ai_continuity_test.go` 两个单测，`go test ./internal/runtime` 通过）。状态：**CODE_FIXED（单测）；LAB_VERIFIED / PROD_VERIFIED NOT_RUN；未发布**。
- KJ-AI-R29-002（带 B 帧 H.264 输入 offers=0，P1）：**OPEN**，本轮未做分层定位（publish→RTP/AU→rtspsource→Classify→Hub→extractor→ffmpeg→decoded→AI offers）。
- 真实许可动态素材、独立标注 TP/FP/FN、资源 p50/p95、`run.ais` 重建回归（KJ-AI-R27-002）：**NOT_RUN**。
- 未生成 `ai-evaluation-round-31.json` / `decode-bframes-round-31.json`（没有新实验，不造空数据）。