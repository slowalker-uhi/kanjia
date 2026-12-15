# AI 检测评估 · Round 28

版本：`v0.36.35`（`7a54ef3`）　时间：2026-12-15（Asia/Shanghai）
机器可读结果：`ai-evaluation-round-28.json` / `ai-evaluation-round-28.csv`
证据：`evidence/gate-a.json`、`evidence/gate-b.json`、`evidence/clips-manifest.json`、`evidence/prod-after-03635-redacted.json`

---

## 一、模型与输入链（与 R24–R27 相同）

| 项 | 值 |
|---|---|
| 权重 | `yolo11n.onnx` 10,930,182 B `sha256:634279b4…`（R28 由 `stage_ai28.sh` 从生产容器只读拷贝，哈希同 R27） |
| 运行时 | ONNX Runtime 1.32.0，CPU，2 线程 |
| 输入 | 640×640 letterbox；16 类；person 0.45 / vehicle 0.5 / pet 0.35；NMS 0.45；max 32 |
| 解码画布 | face 启用时 960×960（否则 640×640），16:9 内容 960×540 → 模型 640×360（1080p 约 0.333 线性缩放） |
| 生产配置（部署后实测） | `enabled=true, ready=true, tiles=0, fps=2, provider=cpu, threads=2, event_gap_sec=20`，三路 `supplement_sec=0, floor_runs=0` |

---

## 二、真实动态许可素材（本轮新增）

`runs/r28/fetch_clips.py` 从 Wikimedia Commons 下载 3 段短片，逐段记录来源、许可、字节与 SHA256（`evidence/clips-manifest.json`）：

| 文件 | 标题 | 许可 | 尺寸 | 字节 | sha256 |
|---|---|---|---|---|---|
| `clip-0.webm` | 10th AAMDC Ball Throw Farewell Video Vertical (965002) | Public domain（U.S. Army） | 1080×1920 | 20,941,623 | `c12bab4e…` |
| `clip-1.webm` | Bohemians CC v Railway Taverners CC at Crouch End, London 042 | **CC BY-SA 4.0**（Acabashi） | 1920×1080 | 22,196,461 | `5bf941d2…` |
| `clip-2.webm` | Domestic Ebola Response Team Trained and Standing By 141105-N-JD259-001 | Public domain（U.S. Navy） | 1280×720 | 15,362,124 | `cb99d6af…` |

本轮 A/B 只使用了 `clip-1.webm`（连续运动的板球场景）；另外两段下载后未进入测量。素材是真实动态视频，不是 R27 的矩形贴片。

---

## 三、A/B（80 s × 2 臂，LAB）

环境：`kanjia:r28`（`b908aff`），单路 1280×720 H.264 25 fps 合成 RTSP 源（`runs/lab`，镜头 `69b2d2b014f5fd77#1`），真实权重与 ONNX Runtime。每臂重启容器、预热到 `offers>0` 后取 80 s 窗口；唯一变量 `ai.supplement_sec`。

| 窗内差值 | A：`supplement_sec 0` | B：`supplement_sec 10` |
|---|---|---|
| `offers` / `frames` | 161 / 161 | 161 / 161 |
| `skipped_still` | 0 | 0 |
| `infer_start` / `infer_ok` / `infer_fail` | 161 / 161 / 0 | 161 / 161 / 0 |
| 推理占比 `infer_start/frames` | 100 % | 100 % |
| `floor_runs` / `floor_busy` / `floor_new` / `floor_confirmed` | 0 / 0 / 0 / 0 | 0 / 0 / 0 / 0 |
| 事件 | 4（人形 1 + 运动 3） | 4（人形 1 + 运动 3） |
| 人形事件 | id 6，−3.47…8.01 s，0.905 | id 11，−3.51…7.97 s，0.927 |
| 守恒（4 次快照） | 全 `balanced=true` | 全 `balanced=true` |

**结论（负结果）**：连续运动时运动门控不跳过任何帧，补检没有机会触发；两臂完全一致。B 组预热快照里的 `floor_runs=1 / floor_new=3` 属于窗口开始前，不计入测量窗。事件行的 `track_ids` 为 `null`。

---

## 四、计数可信性（KJ-R28-002）

`b908aff` 之前：`offers/replaced/frames/skipped_still/infer_start/infer_ok` 是独立 atomic 逐个读，R27 A 组出现 `frames 161 > offers 160`、`infer_ok 34 > infer_start 33`。现在：

- 所有计数器在同一把锁内推进与读取；
- 新增 `processing`（已取未归类）与 `in_flight`（推理中）两个瞬时量；
- 三条恒等式：`offers == frames + replaced + pending`、`frames == skipped_still + infer_start + processing`、`infer_start == infer_ok + infer_fail + in_flight`；
- `/api/ai/status` 的 `conservation[]` 逐镜头给出 `balanced` 与断掉的那一项；
- 本轮 LAB 4 次快照、生产 3 路快照全部 `balanced=true`（生产：lens 6498/6498/6395/103/103、4873/4873/4703/170/170、4865/4865/4841/24/24）。

---

## 五、事件连续性（KJ-R28-003）

R27 B 组同一静止段在 16.49 s 与 41.97 s 写出两个事件（id 23/25）：静止过滤与两趟确认把间隔拉长到 20 s 合并窗之外。`b908aff` 的 `extendOpen` 在间隔超过合并窗时，若帧携带开放事件已知的匿名轨迹号，仍并入原事件（仍受 120 s 最大跨度限制）；没有轨迹号时沿用旧时间规则，避免把两个不同的人合并。

验证：`TestOpenRowIsExtendedOnlyByItsOwnObjects`（同轨迹跨间隔保留原行、超过最大跨度新开一行）；本轮真实视频 A/B 没有出现静止段，**真实视频上的「持续停留不重复」未验证**。真实多人/遮挡/无 ID 桥接也仍 NOT_RUN。

---

## 六、人脸（只审计，不改数据）

`95d5666` 给 `FaceStatus` 增加 `faces_eligibility`（六桶），旧字段保留。生产实测（`prod-after-03635-redacted.json`）：

```json
{"model_fp_state":"legacy","faces_usable":15,"faces_quarantined":14,
 "faces_legacy":14,"faces_eligibility":{"total":15,"usable":15,"legacy":14,
 "incompatible":0,"excluded":0,"legacy_usable":true}}
```

页面实测：3 人、15/15 参与匹配、14 张旧特征未确认来源、`legacy_pending=true`、`legacy_quarantined=false`、有「确认模型」按钮（未被操作）。没有确认模型、没有重算/迁移/删除、没有改阈值；识别准确率无合规标注样本，NOT_RUN。

---

## 七、限制与未做

- 没有独立标注 → 逐场景 TP/FP/FN、Precision/Recall 均 NOT_RUN；
- 没有资源测量（CPU/RSS、每次推理耗时 p50/p95、队列等待/丢弃）本轮未做；
- 静止段/多目标/遮挡/无 ID 的真实视频连续性未验证；
- 主辅码流与六路并发原型 NOT_RUN；
- 人脸准确率 NOT_RUN。
