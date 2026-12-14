# Round 26 报告 — 录像状态说真话、人脸旧特征说清楚、发布链路补上页面冒烟

- 轮次：Round 26
- 时间：2026-12-14（Asia/Shanghai）
- 起点 commit：`22ecbe6`
- 发布：`v0.36.29`（`35177e3`）、`v0.36.30`（`2f1133f`）
- 生产：`v0.36.30 (2f1133f)`，镜像 `sha256:1468ddb4f77d…`，容器 `restarts=0`，`health=200`
- 本报告所有结论都带环境与状态词；没有跑过的写在「未完成」里，不冒充通过。

## 一、结论

| # | 结论 | 状态 | 证据 |
|---|---|---|---|
| 1 | 相机页把「已开启·未写入」贴在所有录制镜头上，是前端读了一个 `/api/cameras/health` 根本不返回的顶层 `lenses` 数组 | FIXED / RELEASED / DEPLOYED | `evidence/cameras-health.json`、BEFORE `desktop/cameras.png` 的 `chips_not_written=3`、AFTER 同项 `chips_writing=3` |
| 2 | 三页各写一套录像状态词，同一个镜头在不同页面能读出不同结论 | FIXED / DEPLOYED | `internal/web/dist/assets/js/lensstate.js` + 17 条 Node 用例 |
| 3 | 人脸状态把 14 条空指纹向量说成「已隔离」，而匹配逻辑仍在使用它们 | FIXED / RELEASED / DEPLOYED | `evidence/faces-status.json`（`model_fp_state=legacy`、`faces_quarantined=14`）、`internal/store/persons.go:250` |
| 4 | `v0.36.29` 上线后概览页整页渲染失败（`lensState is not defined`），截图抓到了 | FIXED / RELEASED / DEPLOYED | AFTER 首轮 `desktop/overview.png` `state=unstable`、`text_head` 含 `ReferenceError` |
| 5 | 语法检查抓不到「调用了没导入的函数」，所以补了真实浏览器逐页冒烟门禁 | FIXED / DEPLOYED | `scripts/testing/page_smoke.py`、CI 作业 `page smoke`、`evidence/page-smoke-prod.json` |
| 6 | 隔离回滚从「只保留镜像」变成真的启动验证 | VERIFIED | `evidence/rollback-test.json`（v0.36.27 + 部署前备份副本，业务计数一致） |
| 7 | 远端小目标不靠裁剪解决：裁剪能多找到人，但救不回约 15 px 的目标 | LAB_VERIFIED | `evidence/real-canvas.json`（13→18 人，空场景 0 误报，耗时 60–74 ms → 297–346 ms） |
| 8 | 生产 AI 的 `frames` 是「送进来的帧」，不是推理次数；运动门把 99.4–100 % 的帧挡在推理之前 | VERIFIED（只读） | `evidence/ai-status.json` |

## 二、基线

- 仓库 `https://github.com/slowalker-uhi/kanjia`，HEAD `22ecbe6`，工作区干净，`gh api user` = `slowalker-uhi`。
- 本机 `runs/` 724,881,414 B；C: 353.41 GB 可用；本地镜像 `kanjia:v0.36.27/.26/.25`（本地没有 .28，生产跑的是云端构建的 .28）。
- 生产：`v0.36.28 (2dbc1ef)`，镜像 `0717c7ba942e…`，`restarts=0`，5 相机 / 6 镜头 / 3 录制 / 3 检测，4 个备份，`/vol5/1000` 19 % 占用。

## 三、录像状态（P1-P）

### 3.1 真实接口形状

`/api/cameras/health` 返回 `{ok, report:{at_ms, storage, cameras:[{…, lenses:[{lens, recording, open, bytes, segments, last_video_ms, mode, …}]}]}}`。
`/api/cameras` 返回相机与 `live[]`，**没有**每镜头的 `last_video_ms`。所以录制真值只有 health 一处。

### 3.2 缺陷

`cameras.js` 旧代码：

```js
const h = await api("/api/cameras/health");
for (const lh of (h && h.lenses) || []) health.set(lh.lens, lh);
```

`h.lenses` 永远是 `undefined`，`health` 一直是空 Map，而 `healthLoaded` 已经置真，于是每个镜头都落到「已开启·未写入」。概览页与运维页读的是 `report.cameras[].lenses[]`，所以同一时刻概览说「录制中」、相机页说「未写入」——这不是数据错，是两个页面各自解释。

### 3.3 修法

新增 `internal/web/dist/assets/js/lensstate.js`（不 import 任何东西，Node 可以直接测）：

- `healthById(body)` 拍平 `report.cameras[].lenses[]`，同时兼容旧的顶层 `lenses[]`。
- `lensState(lens, health, ctx)` 一个入口，优先级：已停用 → 未开录像 → 未加载（状态未知）→ 存储异常 → 等待关键帧 → 等待事件（`mode=motion` 且 `recording=false`）→ 等待有效视频 → 45 s 内「正在录像」→ 否则「停写 N 分钟」。
- `tally()` 给行摘要，`agoText()` 统一「刚刚 / N 分钟前」。
- 相机页、概览页、运维页全部改调它，`title` 里带原始时间戳。

### 3.4 验证

- Node：`node --test scripts/testing/lensstate_test.mjs` → **17 passed**（含空 payload、旧形状、45 s 边界、`last_write_ms` 回退、null lens）。
- LAB（`kanjia:r26` = `v0.36.29-dev`，6 相机 / 6 镜头 / 4 录制）：`runs/r26/lab_lensstate.py` → `{"ok": true, "writing": 4, "not_written": 0, "fresh": 4}`，截图 `laboratory/lab-cameras-lensstate.png`。
- 生产 AFTER：`desktop/cameras.png` → `{ok:true, health_recording:3, health_fresh:3, chips_writing:3, chips_not_written:0, chips_off:3, chips_stalled:0}`。

## 四、人脸旧特征（P1-A，只读审计）

生产 `/api/faces/status`（`evidence/faces-status.json`）：

- `enabled=true`、`ready=true`、3 人 15 张、`match_threshold 0.42`、`match_margin 0.06`、`detector scrfd`、`model arcface-r50`、`dim 512`。
- `faces_stale 14`、`faces_quarantined 14`、`faces_legacy 14`、`model_fp_state "legacy"`、`model_action "confirm_identity"`。
- `verdicts_24h`：`no_face 31`、`rejected:no_person 14`、`rejected:too_small 14`、`cooldown 9`、`rejected:low_score 5`、`named 1`、`small 1`。
- 队列全零，`worker.last_tasks 0`、`processed 0` —— 所以「还没有跑过识别」说的是本次进程，不是历史。

**关键发现**：`internal/store/face_model_state.go:148` 的 `FaceModelSplit` 把 `model_fp = ''` 计入可用，`internal/store/persons.go:250` 的 `KnownFaces` 条件是 `f.model_fp = ? OR (? AND f.model_fp = '')`。也就是说在 legacy 状态下，那 14 条空指纹向量**仍然参与匹配**。计数没错，UI 的「已隔离」错了。

修法：`FacesUsable` 字段（legacy → `min(verified+legacy, total)`），`settings.js` 改成「15/15 张参与匹配 · 14 张旧特征未确认来源」，「已隔离」只在非 legacy 状态出现。AFTER 截图确认文案已变。

**没有做的事**（全部 NOT_RUN，且不做）：不点确认身份、不解除隔离、不重算、不迁移、不删除人脸样本；不调 0.6 / 0.42 / 0.06 / 40 px；不做生产批量回扫。识别准确率仍然 NOT_RUN——没有经过同意的标注样本，0.42 是相似度下限，不是准确率。

## 五、发布链路事故与门禁（P1-E）

### 5.1 事故

`v0.36.29` 部署后，概览页整页渲染失败：`views/overview.js` 调用了 `lensState(...)` 但只 import 了 `../router.js`。模块能解析、语法检查全绿、单元测试不涉及，真实浏览器一渲染就抛 `ReferenceError`，整页只剩错误横幅。

### 5.2 为什么截图抓到了

AFTER 采集第一轮就把 `desktop/overview.png`、`mobile/overview.png`、`tablet/overview.png` 标成 `unstable`，`masked_rects 0`，探针的 `text_head` 里就是那句 `ReferenceError: lensState is not defined`。这是本轮「截图必须带业务断言」的直接收益。

### 5.3 新门禁

`scripts/testing/page_smoke.py`：真实 Chrome 打开 `#/overview #/live #/playback #/events #/cameras #/ops #/settings`，每个路由要求业务锚点存在、无 `pageerror`、无错误横幅、无 4xx/5xx（`/api/ptz/`、`/api/preview` 除外——前者是相机不支持云台，后者是相机离线，都是相机能力而不是页面故障）。已接进 `.github/workflows/integration.yml` 的 `page smoke` 作业。

- LAB：`ok true`，七路由锚点齐全，0 JS 错误。
- 生产：`ok true`，七路由锚点齐全，0 JS 错误，只有 3 个离线镜头的 `/api/preview` 503 与 1 个云台 502。

## 六、隔离回滚（P1-P，终于不是 NOT_RUN）

`runs/r26/rollback_test.py`：把部署前备份复制成 `<work>/data/kanjia.db`（应用读的是 `<data_dir>/data/kanjia.db`，放错层级会新建空库、登录全 401），配置改成 `data_dir: /data`，关掉 `ai/face/motion/notify`，**并在副本里把相机设为 disabled**，再 `docker run kanjia:v0.36.27`。

结果：health 200（约 1 s）、`v0.36.27 (52820bb)`、登录 200、5 相机、9,588 段 / 154,155,916,955 B、3 人 15 张；事件 14,159、段 9,588、人 3、脸 15、告警 55 前后一致；`log_errors []`，无迁移日志。

## 七、AI 输入链与远景小目标（P1-A）

### 7.1 真实输入链

- 解码画布：`motion.go:184` `size := 640`，**人脸开启时 960**；生产人脸开启，所以是 960×960。
- 滤镜：`fps=N,scale=w:h:force_original_aspect_ratio=decrease,pad=…` → 16:9 内容实际 960×540。
- 模型输入：`aiSquare()` 去掉黑边，缩到 640，灰 114 补边；1080p 源到模型是 **0.333 倍**，60 px 的人只剩 20 px。

### 7.2 生产计数

`evidence/ai-status.json`：三个镜头 offered 9,358 / 7,008 / 7,003，`skipped_still` 9,343 / 6,968 / 7,003 → 真正推理 15 / 40 / 0 次，7 小时里事件 0。`frames` 不是推理次数，报告里不再拿它当分母。

### 7.3 真照片对比（同一模型、同一画布）

6 张许可明确的照片（CC0 / PD / CC BY-SA），按生产几何先做 960 画布：

| 照片 | 原尺寸 | 整帧人数 | 裁剪人数 | 新增 | 整帧 ms | 裁剪 ms |
|---|---|---|---|---|---|---|
| car_street | 960×600 | 5 | 6 | 1 | 74.4 | 325.9 |
| person_cyclist | 960×1280 | 7 | 11 | 3 | 72.3 | 340.7 |
| person_walking | 960×1310 | 1 | 1 | 0 | 63.6 | 296.7 |
| dog_park | 960×540 | 0 | 0 | 0 | 59.6 | 345.7 |
| empty_street | 640×480 | 0 | 0 | 0 | 66.1 | 341.5 |
| person_pair | 960×494 | 0 | 0 | 0 | 69.0 | 314.4 |
| **合计** | | **13** | **18** | **4** | 59.6–74.4 | 296.7–345.7 |

新增框逐张画出来核对过：`car_street` 的红色新框是车站后面的人，`person_cyclist` 的红框是街对面的远处行人——都不是误报。两个空场景仍然 0 人。

`person_pair` 里那两个人约 15 px，裁到 2 倍线性仍然 0 检出：**裁剪不能凭空造出细节**。所以 `ai.tiles` 保持默认关闭，本轮不声称任何普适精度提升，也不拿这 6 张照片外推生产准确率。

## 八、生产巡检

- 起点：`v0.36.28`，`restarts=0`，`health=200`，5 相机 / 6 镜头 / 3 录制 / 3 检测，4 个备份，`/tmp` 110,848 KiB，3 个 ffmpeg（都是录制解码器），6 小时 ERROR 0 / WARN 2。
- 24 小时事件：person 78、motion 1,919、pet 8、vehicle 0、合计 2,005。
- 告警：`/api/alerts` 默认只列未处理（当前 0），`?open=0` 才是历史；响应里的 `open` 字段 R25 修成真实未处理数，历史视图现在 `count 50 / open 0`。
- 覆盖窗口（v0.36.28，30 分钟）：三路录制镜头 93.35 % / 93.46 % / 92.29 %，unknown 0，每个 5 个短洞 + 1 个索引尾巴（最长 119.2 / 117.2 / 138.3 s，是仍在写的 300 s 段，不是停录）。
- 本轮新增 ERROR：7 条，全部是离线镜头 `57374912c5a9a080#1` 的 `/api/ptz/` 502（截图时每次进实时页都会探一次云台能力）。不是回归，登记为 KJ-UI-R26-004。

## 九、截图与包

- BEFORE：`v0.36.28 (2dbc1ef)`，窗口 11:21:41–11:24:40 +08:00，53 行，`problems 0`。
- AFTER：`v0.36.30 (2f1133f)`，窗口 12:12:05–12:15:11 +08:00，53 行，`problems 0`。
- 包：`deliverables/screenshots/KANJIA-UI-ROUND-26-v0.36.30.zip`，**18,982,822 B**，sha256 `8850be3485b21a2a2eb7fa745df012eb9207d63a6305bd6c82b471f7ed909101`，163 成员 / 160 行，`problems []`。
- 独立复核（`runs/r26/verify_zip26.py`）：CRC 无坏项、160 张 PNG 全部可解码、162 行 SHA256SUMS 全部匹配、索引与成员双向 0 缺失、索引无原始页面文本、无 IPv4 / rtsp / `/volN/` 泄漏、README 标题为 Round 26。
- 就绪度：85 ready / 1 not-ready（`production/before/desktop/cameras.png`，正是本轮要证明的缺陷）/ 74 个交互状态。
- LAB 一张：`laboratory/lab-cameras-lensstate.png`，合成源、非生产画面，带 commit / 时间 / 视口 / DPR / 断言。

## 十、清理

| 环境 | 起点 | 清理前 | 清理后 | 结果 |
|---|---|---|---|---|
| 本机 `runs/` | 815,602,540 B | 1,935,580,307 B / 2,904 文件 | **738,930,142 B / 2,321 文件** | 释放 1,196,650,165 B，条目合计 1,196,793,785 B，差 143,620 B（本轮自己写入的脚本与 JSON），≤1 GiB |
| 生产镜像 | .30/.29/.28/.27 | 同上 | **.30（运行）+ .29（回滚）** | 删 .28、.27 |
| 生产备份 | 6 个有效 | 6 | **4 个（51,920,896 B）** | 删 `-010800`、`-231703`；最新与 v0.36.20 最新受保护 |
| 生产 `/tmp` | 110,848 KiB | 110,848 | **109,932 KiB** | 本轮上传与本轮复制出来的权重全部删除 |
| 云端 | 81 个未过期 artifact，9,186,338,906 B | 同 | 同 | 未删除：都在 7 天保留期内，且都能按 run id 重放 |

最终生产：`v0.36.30 (2f1133f)`、镜像 `sha256:1468ddb4f77d…`、`restarts=0`、`health=200`、`/vol5/1000` 168 G 用 / 762 G 空 / 19 %、10 分钟内 9 个新 `.mp4`。

## 十一、未完成（不冒充通过）

| 项 | 状态 | 说明 |
|---|---|---|
| 六路同时播放 | NOT_RUN | 仍是 HTTP/1.1 四路上限，六路需要多路复用传输 |
| 9 / 16 路真实并发 | NOT_RUN | 布局能选，不代表能同时出帧 |
| 人脸识别准确率 | NOT_RUN | 没有经同意的标注样本；不调阈值、不自动录入 |
| 检测 p50/p95、CPU/RSS/队列 | NOT_RUN | 本轮只有单张耗时，不能当分布 |
| 主/子码流原型 | NOT_RUN | 仍是下一轮的独立实验 |
| 隐藏标签页 30 s 宽限 | NOT_RUN | 无头浏览器无法产生真实 `hidden` |
| 冻结客户端在生产被回收 | NOT_RUN | 只在 LAB 用 45 s 租约证明 |
| RTSP B/C/D 同步、Chrome 恢复、导出取消、共享转码、axe | NOT_RUN | 各自独立登记，未推进 |

## 十二、四张固定表

### 12.1 本轮发布

| 版本 | commit | Release | 资产 | 生产镜像 |
|---|---|---|---|---|
| v0.36.29 | `35177e3` | 481072481 | 5 件 / 237,734,752 B | `sha256:13403a87e19a…`（已被 .30 取代） |
| v0.36.30 | `2f1133f` | 481091087 | 5 件 / 237,733,852 B | `sha256:1468ddb4f77d…`（运行中） |

### 12.2 云上真实运行

| 工作流 | run id | head | 结论 |
|---|---|---|---|
| ci | 49206338020 | `35177e3` | success |
| release | 49206343254 | `35177e3` | success |
| image | 49206343283 | `35177e3` | success（导出 57 s） |
| integration | 49206402471 | `35177e3` | success |
| ci | 49209429698 | `2f1133f` | success |
| release | 49209434476 | `2f1133f` | success |
| image | 49209434474 | `2f1133f` | success（导出 73 s） |
| integration | 49209454642 | `2f1133f` | 见 CI 报告 |

### 12.3 问题

| ID | 标题 | 严重度 | 状态 |
|---|---|---|---|
| KJ-UI-R26-001 | 相机页读不存在的顶层 `lenses`，录制镜头全显示未写入 | P1 | FIXED / DEPLOYED |
| KJ-UI-R26-002 | 语法检查抓不到未导入的调用，概览页整页崩 | P0 | FIXED / DEPLOYED（含新门禁） |
| KJ-AI-R26-001 | 人脸状态把仍参与匹配的旧向量说成已隔离 | P1 | FIXED / DEPLOYED |
| KJ-AI-R26-002 | 约 15 px 目标裁剪也救不回 | P2 | DISPROVED（作为改进手段） |
| KJ-UI-R26-004 | 离线镜头每次进实时页都记一条 PTZ 502 ERROR | P3 | OPEN |
| KJ-R24-004 | 告警 API 把历史长度当未处理数 | P2 | FIXED / PROD_VERIFIED（R25 已修，本轮复核） |

### 12.4 资源

| 项 | 值 |
|---|---|
| 本机 `runs/` 收盘 | 738,975,260 B（含报告期新增脚本） |
| 预算 | ≤1 GiB |
| 生产磁盘 | 168 G 用 / 762 G 空 / 19 % |
| 生产备份 | 4 个 / 51,920,896 B |
| 测试录像 | 0（本轮未在 LAB 录制） |
| 临时目录 | `runs/r26` 内已清，`/tmp` 109,932 KiB |

## 十三、复现

```bash
# 录像状态
node --test scripts/testing/lensstate_test.mjs
py -3 runs/r26/lab_lensstate.py            # 需要 LAB 起来并注入令牌

# 页面冒烟
py -3 scripts/testing/page_smoke.py --base http://TARGET:8600 --token "$TOKEN" --channel chrome

# 真照片对比（权重按记录的 sha256 重新取）
KJ_AI_LIB=... KJ_AI_MODEL=... KJ_AI_IMAGES=... KJ_CANVAS_OUT=runs/r26/real-canvas.json \
  go test -run CanvasTiles ./internal/runtime

# 隔离回滚
py -3 runs/r26/rollback_test.py            # 用部署前备份副本，不碰生产库
```
