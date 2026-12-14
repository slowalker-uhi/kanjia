# AI 检测与人脸 · Round 24

本文件记录 Round 24 在检测方向做了什么、用什么证据说话，以及哪些结论**没有**成立。
所有数字来自 `runs/r24/` 下的实测输出，机器可读版本见
[`ai-evaluation-round-24.json`](ai-evaluation-round-24.json) 与
[`ai-evaluation-round-24.csv`](ai-evaluation-round-24.csv)。

## 一、结论先说

| 结论 | 证据等级 |
|---|---|
| 「概览 0 人」不是检测缺失，是前端只数最新 300 条事件 | 生产确认 + 源码定位 + 已修 |
| 检测器真实存在且能跑：YOLO11n ONNX，onnxruntime 1.32.0，CPU 2 线程 | 生产读取 + 实验室实跑 |
| 近景人物可检出（0.875），空旷场景无框（正确负例） | 真实权重 + 许可照片 |
| 约 15 px 高的人物整张漏检；1910 年汽车被误分类为卡车 | 真实权重 + 许可照片 |
| 合成视频 → 运动门控 → 模型 → 匿名轨迹 → 事件入库全链路通 | LAB_VERIFIED（layer C） |
| 事件级 precision/recall | **NOT_RUN**（没有标注集，不编数字） |
| 人脸质量、误认、未知态评估 | **NOT_RUN**（没有受控样本） |

## 二、模型身份（不是猜的）

生产容器只挂载 `/vol5/1000/kanjia`，配置里写的是绝对路径；`/data` 在这个部署里并不存在，
Round 24 之前的「`/data/models` 为空」是探错了路径。

| 项 | 值 |
|---|---|
| 权重 | `yolo11n.onnx` |
| 大小 | 10,930,182 B |
| SHA256 | `634279b40c07c6391472c51ad45b81ebc48706a9a1fe72dd3396322acd0c053b` |
| 运行时 | `libonnxruntime.so` 34,824,680 B，版本 1.32.0 |
| Provider / 线程 | cpu / 2 |
| 输入 | 640×640 letterbox（`aiSquare`），RGB，float32 /255 |
| 使用的类别 | `[0,1,2,3,5]`（person/bicycle/car/motorcycle/bus） |
| 阈值 | `min_score 0.45`，person 0.45 / pet 0.35 / vehicle 0.5 |
| 采样 | `fps 2`，`concurrency 1` |
| 许可 | Ultralytics YOLO11 权重（AGPL-3.0 家族）——如实标注，未在此重新授权 |

人脸侧：`buffalo_l/det_10g.onnx` + `w600k_r50.onnx`（512 维），`min_score 0.6`、
`match_threshold 0.42`、`match_margin 0.06`、`min_face_px 40`、`sample_frames 3`、
`tile 960`、`native true`。

## 三、「300+ 事件、0 人」到底怎么回事（KJ-UI-R24-001）

生产库副本（`VACUUM INTO`，快照 `2026-12-13T16:05:48Z`，12,984,320 B）里：

| 类型 | 全量 | 近 24 小时 |
|---|---|---|
| motion | 11,157 | 1,947 |
| **person** | **1,721** | **77** |
| vehicle | 971 | — |
| pet | 194 | 8 |
| object | 1 | — |

2,887 行带 `detections` JSON，形如
`[{"class":0,"label":"person","score":0.456,"box":{…},"track_id":41}]`。人脸状态分布：
13,278 空、448 `no_face`、88 `rejected:no_person`、85 `rejected:too_small`。

**检测一直在写库，是概览页数错了。** `views/overview.js` 拉
`/api/events?from=…&limit=300` 后在**这 300 条**里 `filter(type==="person")`；一天近两千条
运动事件，最新 300 条里一条 person 都没有，于是卡片写「其中人 0 次」，镜头表格写
16/142/142。修复（`a7d5208`）改为服务端统计：

- 总数：`/api/events?from=<since24>&limit=1` 的 `total`；
- 人数：`/api/events?from=<since24>&type=person&limit=1` 的 `total`；
- 每镜头：`?lens=<id>&limit=1` 各一次；
- 取不到就写「其中人 未知」、表格写 `—`，不把「不在这一页」当成「没有」。

## 四、三层验收

### A 层：逻辑（无像素）

12 个合成场景重放真实 `lensAI` 合并状态机（`internal/runtime/ai_attribution_eval_test.go`）：
旧规则错 3 个、新规则错 0 个。旧规则把「热闹门口三次到访」「前一人离开 5 秒后换人」
「两人相隔 8 秒」都合并成一次。**这只证明合并逻辑，不证明像素。**

### B 层：真实权重 + 真实照片

`internal/runtime/ai_detect_real_test.go` 调用生产同一条 `detectFrame()`，六张许可明确的
照片（Wikimedia Commons，许可在 `runs/r24/licenced/manifest.json` 里逐张记录）：

| 图片 | 尺寸 | 推理 | 框数 | person 框 | 最高 person 分 | 许可 |
|---|---|---|---|---|---|---|
| person_walking | 960×1310 | 53.3 ms | 1 | 1 | 0.875 | CC0 |
| car_street | 960×600 | 70.1 ms | 9 | 8 | 0.725 | Public domain |
| person_cyclist | 960×1280 | 58.4 ms | 14 | 10 | 0.834 | CC BY-SA 4.0 |
| person_pair | 960×494 | 54.1 ms | 0 | 0 | — | CC BY-SA 4.0 |
| dog_park | 960×540 | 58.7 ms | 0 | 0 | — | CC BY-SA 4.0 |
| empty_street | 640×480 | 54.5 ms | 0 | 0 | — | CC BY-SA 2.0 |

读数：

- 近景人物 0.875，框占画面 0.83×0.97——正确。
- `car_street` 是 1910 年的巴黎街景，那辆车被判成 `truck` 0.335；同时有 6 个 0.33–0.72 的
  person 框，其中若干是海报/雕塑一类的高分误检候选，**没有标注就无法判定**。
- `person_pair` 的两个人只有约 15 px 高，整张 0 框：这是真实的小目标漏检，不是 bug，
  但必须写出来。
- 两张空场景 0 框，是正确的负例。

**这不是准确率**：六张图没有逐框标注文件，`detections` 只能当「模型确实在跑、确实能出框」
的存在性证据。

### C 层：合成视频 → 事件

实验室（`kanjia:v0.36.26` + 生产同一份权重）把一张许可照片做成 640×360/15 fps 的
15 秒片段，推成 RTSP `cam3`，新建摄像头 `lab-person`，镜头设 `detect=true, record=false`：

- `ai/status`：frames 6、events 3、`last_score 0.642`、`latency_ms 58`、
  `skipped_still 2`、`dropped_transient 1`；
- 入库事件 id 25：`type=person`、`has_person=true`、`score 0.673`、`track_ids [1]`、
  `labels ["person"]`；
- 事件列表页可见（LAB 截图 `laboratory/lab-events-person.png`）。

这条链路说明：真实视频帧进得来、运动门控放得过去、模型出框、匿名轨迹 ID 写进事件、
API 与 UI 都能读到。**它不说明准确率，也不说明多人场景的归属。**

## 五、人脸

本轮**没有**做准确率评估。原因不是偷懒：没有一批获得同意的人脸样本，也没有人工确认的
真值，任何「识别率 9x%」都是编的。0.42 是余弦相似度下限，不是「42% 准确率」。

已做的只有读侧核对：生产 `persons 3`、`faces 15`（部署前后一致），人脸模型文件在位；
`rejected:too_small 85` 与 `rejected:no_person 88` 说明门控在工作。14 → 15 的增量来源
（人工录入还是自动）本轮未确认，登记为待查，不做猜测。

下一步需要的最小评估集（下一轮或所有者提供样本后）：同一人不同光照/角度、不同人相似
外观、遮挡、侧脸、夜间 IR，各若干张，人工确认后按事件统计，而不是按帧。

## 六、性能

只有一个数字可以引用：实验室单帧 53–70 ms（六张 960 级照片，CPU 2 线程，与生产同一份
权重和运行时）。生产 UI 上的 45 ms 与 Round 21 截图的 72 ms 不是同一负载下的测量，
**不构成提速结论**。真实 p50/p95 需要在生产三路镜头同时推理时采样，本轮未做。

## 七、没有做的（不掩饰）

- 事件级 precision / recall / 每小时误报：**NOT_RUN**（无标注集）。
- 夜间 IR、遮挡恢复、再进入、越线/停留：**NOT_RUN**。
- 人脸质量、误认、未知态、重扫安全性：**NOT_RUN**。
- 主辅码流原型：**NOT_RUN**（本轮预算给了检测链路与云端镜像）。
- 多人场景的轨迹归属：只有 A 层逻辑证据，没有真实多人视频证据。

## 八、生产侧补充核对（本轮新增，取代原先「待查」的两项）

部署后从生产库快照（`VACUUM INTO`，2026-12-14 01:44 +0800）与认证接口复核：

| 项 | 实测 | 说明 |
|---|---|---|
| 事件总数 | 14,044 | motion 11,157 / person 1,721 / vehicle 971 / pet 194 / object 1 |
| 近 24 h | person **77**、motion 2,025、pet 8、vehicle 0、合计 2,110 | 与 `/api/events` 的 `total` 一致 |
| person 事件带检测框 | 1,721 / 1,721 | 全部有 `detections`，`has_person=1` |
| person 事件带匿名 track id | 702（40.8 %） | 其余是无跟踪帧的兜底路径 |
| 告警 | 库内 55 条，**open 0**（`camera_offline` 18、`record_gap` 37） | `/api/alerts` 默认只返回未解决，故接口 0 行 |
| 人脸样本 | 15 条 = `auto 2` + `candidate:<id> 12` + `event 1` | 第 15 条来自事件候选确认，**不是自动入库**，也没有批量重算 |
| 人物库 | 3 人 | 部署前后一致，未改动 |

两条更正：

1. 原文「14 → 15 的增量来源本轮未确认」→ 已确认：候选确认 1 条，非自动、非批量。
2. 原文把「300+ 事件 0 人物」列为待查 → 已定位为前端只统计第一页 300 行（`a7d5208` 修复），库内人物事件一直在，24 h 有 77 条。

仍然成立的红线：**0.42 是相似度下限，不是准确率**；人脸质量/误识/unknown 率依旧 NOT_RUN，因为本轮没有拿到经同意的受控真值样本。
