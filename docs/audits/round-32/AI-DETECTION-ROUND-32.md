# AI 检测与解码 · Round 32

版本：`v0.36.39` → `v0.36.40`（`6f41fc0`）　时间：2026-12-16（Asia/Shanghai）
范围：本轮产品改动为事件→回放链路，不涉及 AI 推理/规则；解码只做了未验证门控的回滚。

---

## 一、生产 AI 配置（只读核对）

- `ai.enabled = true`；模型 `yolo11n.onnx`，运行时 `libonnxruntime.so`；`min_score 0.45`，`concurrency 1`，`fps 2`，23 类；类目阈值 `person 0.45 / pet 0.35 / vehicle 0.5`；`event_gap_sec 20`。
- 配置中**没有** `supplement_sec`、`ai.tiles` 键 → 沿用默认值 **0**（不补帧、不切片）；配置哈希 `e57535f5…be1b` 升级前后未变。未重做旧贴片实验（`b54bbdb` 之后的实验开关均未动）。
- 生产只读观测（`live-product-round-32.json`，2026-12-16T02:56Z）：7 天事件总数 7871；3 个有录像的镜头各 count 3125/3078/3073，最近段持续写入（newest 与巡检时间差 < 数秒）；另外 3 个镜头 count 0（2 台断电相机 + 1 个未开录像的镜头，与升级前一致）；容器 60 分钟窗口 ERROR 行 0。

## 二、解码：未验证 B 帧门控已回滚（不随本轮发布）

- R31 状态：`8b2fd74 fix(decode): arm the keyframe gate before Start; re-arm on ffmpeg restart` 只让隔离单测/探针帧通过；真实 RTSP B 帧路径在 15–20 秒窗口仍 decoded=0（首帧 ~18.6s），探针 81 帧可解。按任务书 §6.1，**不能随产品发版**。
- 本轮处理：`6bb4ebe revert(decode): isolate unverified B-frame keyframe gate`（回滚 `internal/decode/decode.go`、`internal/decode/write_test.go`），保留 `f782b45` 的 `bframes_probe_test.go` 探针文件；`v0.36.40` 发布代码行为等同 `v0.36.39`。
- 验证：`go build ./...`、`go vet` 通过；`go test -p 2 -count=1 ./internal/decode ./internal/web ./internal/httpapi` 通过；`go test -race -p 2 ./internal/decode ./internal/web` 通过（1.0s）。均为夹具/单测级，不代表真实 RTSP B 帧通过。
- 无新假设 → 本轮**未**重复 `-fflags nobuffer` / 解码缓冲 / fps 滤镜实验；RTSP B 帧问题维持 **KJ-AI-R29-002（INVESTIGATING / 修复未发布）**，`KJ-AI-R31-001` 记为 `REVERTED/未发布`。

## 三、本轮未做（NOT_RUN）

| 项 | 状态 |
|---|---|
| 真模型 LAB 回归（`person-still-nobf.mp4`、supplement 10s 协议） | **NOT_RUN**（本轮无 AI/规则改动；R31 数据仍有效） |
| 真实 RTSP B 帧流复测 / 新假设实验 | **NOT_RUN**（留在隔离，不与事件功能同轮发布） |
| `run.ais` 历史重建（KJ-AI-R27-002） | **NOT_RUN** |
| 生产 AI 精度/漏检率重评 | **NOT_RUN**（仅只读计数与错误日志） |

## 四、结论

v0.36.40 的 AI 路径与 v0.36.39 相同；默认 `supplement_sec=0` / `ai.tiles=0` 保留；唯一解码变更是在发布前回滚未验证的 B 帧门控，避免把未通过真实输入的修复带入正式版本。B 帧修复继续隔离，等待新假设。
