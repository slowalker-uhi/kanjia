# Round 24 报告 — 真模型、真事件、真释放

- 版本：**v0.36.27**（commit `52820bb`），云端 Release 构建，生产部署的就是云端产物
- 时间：2026-12-13 23:52 → 2026-12-14 01:50 +0800（Asia/Shanghai）
- 仓库：`https://github.com/slowalker-uhi/kanjia`（HEAD 起点 `32dbc01`，工作树干净）
- 环境：本机开发机（Windows / Docker Desktop）+ 生产 NAS（`TARGET`）+ GitHub-hosted runner

本轮的主题由所有者指定：**先把检测/人物/人脸做真、做准**，同时把「离开实时页自动释放」做到可信，并让云端 CI 真正承担全量测试与镜像构建。所有结论下面都给了证据文件和复算方式；没做到的写在 §10，不写成「通过」。

---

## 1. 结论速览

| 项 | 结果 | 状态 |
|---|---|---|
| R23 截图包泄露家庭缩略图 | 已定位（懒加载 + 尺寸门限），新管线已修，产出 `KANJIA-UI-ROUND-23-CORRECTED.zip` | FIXED / 已交付 |
| 「300+ 事件 0 人物」 | 不是漏检，是**前端统计只数第一页 300 行**；数据库里 24 h 有 77 条 person | FIXED / RELEASED / DEPLOYED |
| 真模型检测（B 层） | `yolo11n.onnx` 真权重跑 6 张有授权照片，54–70 ms/张，命中 4/6，小目标漏检 1 例 | LAB_VERIFIED |
| 真视频链路（C 层） | 合成 RTSP → 解码 → 运动门限 → 真模型 → 匿名 track → 事件入库 | LAB_VERIFIED |
| 事件归属（多人/先后） | 12 个场景：旧规则错 3，新规则错 0；`track_id` 只在同一镜头同一次事件内有效 | LAB_VERIFIED |
| 离开实时页释放 | 生产实测 **822 ms** 内服务端会话结束；实验室内 33/35 ms | PROD_VERIFIED |
| 冻结客户端兜底 | 45 s 租约 + 5 s 扫描，静默客户端 49.9 s 被回收 | LAB_VERIFIED |
| 云端镜像导出 | BuildKit `--output type=docker,dest=` 两次成功（57 s / 76 s），生产部署的就是该 tar | FIXED / DEPLOYED |
| 六路并发 | 仍是 4 路 H1 预算，六路**没有实现** | NOT_RUN |
| 人脸质量审计 | 生产无可用的受控真值样本，只做了来源与状态统计 | NOT_RUN |
| 9/16 路、RTSP B/C/D、导出取消、共享转码、主/子码流 | 未做 | NOT_RUN / DEFERRED |

---

## 2. 起点核对

| 项 | 值 |
|---|---|
| HEAD / 远端 | `32dbc01`，`origin https://github.com/slowalker-uhi/kanjia.git` |
| 登录身份 | `slowalker-uhi`（`gh api user`），无 `GH_TOKEN`/`GITHUB_TOKEN` 环境变量 |
| `runs/` | 815,602,540 B |
| C: 可用 | 377.4 GB |
| 本地镜像 | `kanjia:v0.36.26`（`609a4b7c0197`）、`v0.36.25`、`v0.36.24`、`v0.36.23`、残留 `kanjia:r23` |
| 生产 | `kanjia v0.36.26 (03e402b)`，`restarts=0`，healthy，3 路在录，3 份 `pre-upgrade` 备份 |

生产只读巡检（开工）：容器 `running restarts=0`；`/api/health` 200；录像目录 10 分钟内有新分段；ERROR 0。与 R23 收尾一致，无新增异常。

---

## 3. P0：截图隐私泄露（KJ-UI-R24-002）

### 3.1 现象与定位

R23 交付包里有 4 张图 `masked_rects=0` 却包含真实家庭画面：`production/before/mobile/cameras.png`、`before/narrow/cameras.png`、`after/mobile/cameras.png`、`after/mobile/cameras-full.png`。

根因在采集脚本的敏感区收集器：

```js
// 旧 RECTS_JS：只有"够大"的 <img> 才算敏感
if (el.naturalWidth >= 48 && el.naturalHeight >= 32) push(el, 'img');
else if (el.clientWidth >= 48 && el.clientHeight >= 48) push(el, 'img');
```

- 手机端相机缩略图是 **56×42**，两个门限都不满足 → 直接跳过；
- `loading="lazy"` 的预览图在未进入视口时 `naturalWidth = 0` → 也跳过；
- 整页截图在**图片还没加载**时测量，测量时确实没有可脱敏区域。

所以"像素采样验证通过"是真的，泄露也是真的：验证的是「已画的蒙版是纯色」，不是「该画的地方都画了」。

### 3.2 修复

`runs/r24/mk_shots24.py` 生成 `runs/r24/shots24.py`，五处改动：

1. `isPreview(el)`：`/api/preview` 或位于 `.cam-thumb/.lens-thumb/.ev-shot/.pb-shot/.tile/.pb-stage/.ov-cam` 内的一律敏感，**不看尺寸**，`push(el,'img',6,6)`；
2. `push(el, kind, minW, minH)` 参数化，其余路径保留尺寸门限；
3. `prime_lazy(page)`：截图前按视口步进滚动、再滚回、最多等 1.5 s 让 `document.images` 全部加载完成，再收集矩形；
4. `extra` 允许传函数（修掉 R23 的 `expression: expected string, got function`）；
5. `加载中` 与 `载入中`/`读取中` 同级；每张图记录 `visibility`。

生产 BEFORE 用新管线复采：53 行、`problems 0`，`/cameras` 桌面 5 个矩形、手机 5 个、320 宽 3 个、整页 5 个——泄露面已闭合。

### 3.3 已发布包的补救

`runs/r24/correct_r23.py` 基于原包重建，不改原图、不改原时间：

- 剔除 5 个成员：2 张泄露原图 + 3 张由它们拼出的 before-after 对照，逐项写明原因；
- 其余成员保留原始 `captured_at` / `version`，追加 `redaction_reprocessed_at = 2026-12-14T00:05:00+08:00` 与 `redaction_note`；
- 索引新增 `omitted[5]`，README 追加「重新处理说明」；
- 重算 `SHA256SUMS.txt`，`testzip()` 通过，155 张 PNG 全部可解码，逐行哈希复核一致，被剔除成员确认不在包内。

产物：`deliverables/screenshots/KANJIA-UI-ROUND-23-CORRECTED.zip`，**16,403,108 B**，sha256 `2b171be9f2ddc673aefcf86aa7f555ca576aa807527dde11f55be18d459b2bff`。

---

## 4. P1-A：检测与事件（真模型）

### 4.1 模型身份（只读生产）

| 项 | 值 |
|---|---|
| 权重 | `/vol5/1000/kanjia/models/yolo11n.onnx`，10,930,182 B，sha256 `634279b40c07c6391472c51ad45b81ebc48706a9a1fe72dd3396322acd0c053b` |
| 运行时 | `libonnxruntime.so` 34,824,680 B，sha256 `6c1585d1bbf45b0712ea4a21b705c5fcb4ba04ff2e30f1fbf81a49faf658638f`，版本 **1.32.0**，provider cpu，threads 2 |
| 推理参数 | `min_score 0.45`，`fps 2`，`concurrency 1`，类别 `[0,1,2,3,5]`（person/bicycle/car/motorcycle/bus） |
| 人脸 | `buffalo_l/det_10g.onnx` + `w600k_r50.onnx`，`min_score 0.6`、`match_threshold 0.42`、`match_margin 0.06`、`min_face_px 40`、`sample_frames 3`、`tile 960`、`native true` |
| 许可 | Ultralytics YOLO11 系列（AGPL-3.0 家族）。项目自用、不对外分发权重；报告只记录哈希，不打包权重 |

模型、运行时、配置都在生产容器挂载卷里；容器**没有** `/data`，早期对 `/data/models` 的探测是路径错，不是模型缺失。

### 4.2 「300+ 事件 0 人物」调查（KJ-UI-R24-001）

生产库快照（`VACUUM INTO`，13,033,472 B，2026-12-14 01:44 +0800）：

| 指标 | 值 |
|---|---|
| 事件总数 | 14,044 |
| 按类型 | motion 11,157 / **person 1,721** / vehicle 971 / pet 194 / object 1 |
| 近 24 h | motion 2,025 / **person 77** / pet 8 / vehicle 0 / 合计 2,110 |
| person 事件带检测框 | 1,721 / 1,721 |
| 其中带匿名 `track_id` | 702（40.8 %） |
| 人脸状态 | 空 13,278 / `no_face` 448 / `rejected:no_person` 88 / `rejected:too_small` 85 |

所以**检测从来没有缺失**。UI 的「其中人 0 次」来自 `internal/web/dist/assets/js/views/overview.js`：

```js
const evs = await api(`/api/events?from=${since}&limit=300`);
personCount = evs.filter(e => e.type === "person").length;   // 只数第一页
todayCount  = evs.filter(e => e.lens_id === id).length;
```

一天 ~2,000 条 motion 事件，最新 300 行里一条 person 都挤不进去，卡片和镜头表就都显示 0/16/142/142。

修复（commit `a7d5208`）：改用服务端计数 `evTotal = events24.total`，并并行请求 `?type=person&limit=1` 与每镜头 `?lens=<id>&limit=1` 取真实总数；拿不到就显示「其中人 未知」/「—」，不再把未知渲染成 0。

部署后实测（`runs/r24/prod-api24.json`）：`person 77 / motion 2,025 / pet 8 / vehicle 0 / all 2,110`，API 8–267 ms，全部 200。

### 4.3 A/B/C 三层验收

**A 层（逻辑）**：`internal/runtime/ai_attribution_eval_test.go` 重放真实 `lensAI` 状态机，12 个场景 → 旧规则错 3（门厅三次到访合成 1 次、5 秒后换人合成 1 次、两人相隔 8 秒合成 1 次），新规则错 0。

**B 层（真权重 + 真照片）**：`internal/runtime/ai_detect_real_test.go`（`//go:build linux`，需 `KJ_AI_LIB`/`KJ_AI_MODEL`/`KJ_AI_IMAGES`），6 张授权照片（CC0 / PD / CC BY-SA 4.0 / 2.0，来源与许可见 `runs/r24/licenced/manifest.json`）：

| 图 | 尺寸 | 耗时 | 检出 | 判定 |
|---|---|---|---|---|
| person_walking | 960×1310 | 53.3 ms | 1 person 0.875 | 正确（近景单人） |
| car_street | 960×600 | 70.1 ms | 9（person×8 最高 0.725，truck 0.335） | 1910 年老车被误判 truck |
| person_cyclist | 960×1280 | 58.4 ms | 14（person 0.834、bicycle 0.791） | 正确 |
| person_pair | 960×494 | 54.1 ms | **0** | 真实漏检：两人各约 15 px 高 |
| dog_park | 960×540 | 58.7 ms | 0 | 正确（空场） |
| empty_street | 640×480 | 54.5 ms | 0 | 正确（空街） |

**C 层（真视频 → 事件）**：实验室内合成 RTSP（由授权照片生成 640×360 / 15 fps 片段），镜头 `LENS_LAB`：`frames 6`、`events 3`、`last_score 0.642`、`latency_ms 58`、`skipped_still 2`、`dropped_transient 1`；入库事件 id 25：`type=person`、`has_person=true`、`score 0.673`、`track_ids [1]`、`labels ["person"]`。

**这三层的边界**：A 只证明逻辑；B 只证明「模型 + 预处理 + 后处理 + 映射」在静态图上可用；C 证明链路能产出事件。**都不能换算成生产准确率**——生产没有人工标注真值，本报告不写 precision/recall 的百分比。

### 4.4 归属规则与匿名 track

保留 R22 的 `idSet` / `sameSighting` / `extendOpen`：只有「同一镜头、时间在 `ai_event_gap_sec` 内、且与当前开放行有共同 track id」才续写同一事件；任一侧没有 track id 时退回时间规则（不改变无跟踪时的行为）。track id 只在单镜头单次事件内有效，不跨镜头、不入库成身份。

生产现状：person 事件 40.8 % 带 `track_id`，其余是无跟踪帧的兜底路径。

### 4.5 人脸：只做来源核对，不做准确率结论

生产库：persons 3，faces 15，来源分布 `auto 2 / candidate:<id> 12 / event 1`——第 15 条来自事件候选确认，不是自动入库，也没有批量重算。R23 报告的「14 → 15」由此解释。**质量/误识/unknown 率本轮无法给出**：没有受控、经同意的人脸真值样本，按规则标 NOT_RUN，不拿相似度阈值冒充准确率。

---

## 5. P1-L：离开即释放

### 5.1 行为

- 路由离开（SPA 内切页）：`releaseAll(); if (document.hidden) pool.park(LIVE_GRACE_MS); else pool.stopAll();` —— 切页**立即**释放，隐藏标签页才给 30 s 宽限（`KJ-UI-R23-001`）；
- 页面文案改为「离开本页最多保留 30 秒后自动释放，不必手动停止」，不再承诺「切换页面画面不会断」；
- 服务端 45 s 租约（`liveLeaseTTL`）+ 5 s 扫描，客户端每 10 s `POST /api/live/lease` 续约，`stopAll` 时 `DELETE`；只取消该租约自己的观看流，录制/运动/AI/其他人不受影响。

### 5.2 实测

| 场景 | 环境 | 结果 |
|---|---|---|
| 真实 Chrome 切到概览 | 生产 v0.36.27 | 离开 `01:33:25.336`，会话结束 `01:33:26.158` → **822 ms**，`dur_ms=11459`、1,538,241 B、`reason=client` |
| 两路同时离开 | 实验室 | 结束偏移 **33 ms / 35 ms** |
| 冻结客户端（只读不续约） | 实验室 | **49.9 s** 被回收（6,837,523 B），日志 `live lease expired streams=1` |
| 持续续约客户端 | 实验室 | 129.6 s 正常结束，最后一次续约后 ~45 s |
| 生产租约过期计数 | 生产 | `expired 0`（正常路径不需要兜底） |

`dur_ms` 是会话总时长，**不是**离开→取消时延；本轮把两者分开记录了（`runs/r24/leave-prod-evidence.json`）。

### 5.3 没做到的

- 真实**可见**浏览器下的隐藏标签页 30 s 倒计时：headless Chrome 后台页仍报 `document_hidden=false`，标 NOT_RUN，不用伪造截图替代；
- 冻结/多用户/多标签的**生产**验证：只做了实验室，生产只做正常低风险操作；
- 旧客户端（不带 `?lease=`）走的是既有 15 s 写超时兜底，未新增机制。

---

## 6. P1-E：云端 CI 与镜像

### 6.1 真实运行

| 工作流 | run id | commit | 结论 | 说明 |
|---|---|---|---|---|
| ci | 49136182856 | `cb79bde` | success | 全量测试 + docker |
| ci | 49136276850 | `cbbcdd9` | success | 同上 |
| image | 49136307134 | `cbbcdd9` | success | BuildKit 导出 **76 s**（rc1 验证） |
| ci | 49136917953 | `52820bb` | success | 发布候选 |
| release | 49136917595 | `52820bb` | success（发布作业）/ 整体 cancelled | `linux-amd64` 含 publish 成功；旧 `image-amd64` 卡在 `docker save` 被手动取消 |
| image | 49137806328 | `52820bb` (ref `v0.36.27`) | success | **57 s**，产物即生产部署件 |
| integration | 49139057987 | `09073ef` | success | 6 逻辑镜头：4 播放 / 2 等待，API 2.1–5.5 ms，0 超时 |

### 6.2 镜像导出为什么以前失败、现在成功

旧作业在 runner 上 `docker save | gzip -9`，28 分钟仍未结束（R23 两次被取消）。本轮改成 BuildKit 直接导出：

```yaml
- docker buildx create --name kanjia --driver docker-container --use
- docker buildx build --platform linux/amd64 \
    --build-arg VERSION=${{ env.TAG }} --build-arg COMMIT=${{ github.sha }} \
    --tag kanjia:${{ env.TAG }} \
    --cache-from type=gha --cache-to type=gha,mode=max \
    --output type=docker,dest=dist/kanjia-image.tar -f docker/Dockerfile .
```

不经过「先 load 再 save」，落盘 216,717,824 B 用时 57 s。同时删掉了 release 里重复构建镜像的旧作业（`09073ef`），避免同一版本两种字节。

### 6.3 产物校验与部署

| 对象 | 值 |
|---|---|
| artifact | `kanjia-image-v0.36.27` 214,430,151 B |
| tar | 216,717,824 B，sha256 `6e4c11487b576244895cb078c0b1bd9f5e9de2014457c69db058ef5e72b00922`（本地复算一致） |
| runner 镜像 ID | `sha256:e7d0c04967a42feab57d88ae91f13369b90d43eaae9982ee452a5780eb2d99e3` |
| `-version` | `kanjia v0.36.27 (52820bb) linux/amd64 go1.26.12` |
| 镜像内二进制 | sha256 `54a5fb73877a3d5f7cb36167125b2549fc8ac90ca192eb6c80249deb54633831`（生产上复核一致） |
| 生产容器镜像 | `sha256:d08b0201e634…`（不同守护进程 ID 不可比，靠版本+镜像内哈希+tar 哈希三件套证明） |

部署：`guard pre` 0 失败（备份 `kanjia-20261214-010800.db`，前缀 `c99134900efbfe20`，753 GB 可用）→ 上传同一个 tar → 校验 sha → `docker load` → 切换 `KANJIA_TAG=v0.36.27` → `guard post` 0 失败（cameras 5、persons 3、faces 15、labels 3、segments 9,591、3 路 0.4 分钟前在录、0 条新 ERROR）。

Release 资产：`kanjiad-linux-amd64` 20,991,440 B `sha256:f44dd4e6cd1cd59e92f8bcb20f609f4938a901b871194ea0f5146915ff9ce7d0`；`.sha256` 86 B `sha256:b88b962eb1bd9f9ba3c76359d7db316c16360b7f860d89923b0d1201c32d4461`。

**诚实边界**：release run 整体结论是 `cancelled`（因为被我手动取消了旧镜像作业），发布作业本身 success；镜像产物来自独立的 image run，不是 release run 的产物。

---

## 7. 生产巡检（本轮）

### 7.1 录像与覆盖

当前版本窗口（`17:09:55Z → 17:44:00Z`，2,045 s，`-snapshot-at` 同一时刻）：

| 镜头 | 覆盖 | 未知 | 空洞构成 | 最长 |
|---|---|---|---|---|
| `LENS_A` | 88.36 % | 0 s | deploy_restart 1 / short 5 / index_lag 1 | 232.3 s |
| `LENS_B` | 88.20 % | 0 s | 同上 | 238.5 s |
| `LENS_C` | 88.06 % | 0 s | 同上 | 241.1 s |

88 % 不是停录：窗口只有 34 分钟，其中 5 分钟是部署重启，末尾 4 分钟是**仍在写入的开放分段**（`index_lag` 尾部），数据库只索引已关闭分段。同窗口核对：10 分钟内有 9 个新 `.mp4`，开放分段在持续增长；三个录制解码器 ffmpeg 存活，0 个直播转码残留。

**R23 的 99.63/99.60/99.89 % 是 R21 数据**，本轮已作废并在审计册记为更正，不再复用。

### 7.2 告警与业务计数

- 库内 alerts 55 条，**全部已解决**（`camera_offline` 18、`record_gap` 37），open 0；`/api/alerts` 返回 0 行，与该语义一致；
- 24 h 事件：person 77、motion 2,025、pet 8、vehicle 0、合计 2,110；
- 6 个镜头：3 个 `detect=1/record=1`，3 个 `0/0`（其中 `LENS_E` 是云端中继不可达的那台）。

### 7.3 资源配置一致性

概览/相机页/设置页现在读同一份服务端计数（`a7d5208`），不再是三处各算一遍；拿不到计数时显示「未知」而不是「0」或「未写入」。

---

## 8. 截图与交付包

| 项 | 值 |
|---|---|
| BEFORE | `runs/r24/ui-production-before`，53 行，problems 0，v0.36.26，00:00:04–00:02:24 +0800 |
| AFTER | `runs/r24/ui-production-after`，53 行，problems 0，v0.36.27 / `52820bb`，01:29:46–01:32:42 +0800 |
| BEFORE 未就绪 | 9 行（events、ops-audit、手机 cameras/ops/playback/settings、320 宽 playback/settings、平板 settings）——旧版本在媒体加载下确实卡在骨架 |
| AFTER 未就绪 | **0 行**（另有 11 行是有意的交互态：dialog-open 4、expanded 4、detail-open 2、released 2、sheet-open 2、mode-multi 2、diagnostics-on 2、logged-out 2 —— 计数见索引 `by_state`） |
| 交付包 | `deliverables/screenshots/KANJIA-UI-ROUND-24-v0.36.27.zip`，**18,191,849 B**，sha256 `e57c1eef18ac1d1a3180b3cb35de393c2a8c6cd4b53972892917d58ce71a8079`，164 成员 / 161 行 / `problems []` |
| 索引↔文件 | 161 行全部能在包内按 `file` 解析，0 缺失；`SHA256SUMS.txt` 163 行 |
| 实验室图 | 2 张：6 逻辑镜头（4 播放 + 2 等待资源）、实验室事件页（51 张卡片、0 骨架） |

本轮修掉的采集缺陷：就绪判定把「交互态」算成未就绪（R23 因此出现 84/160 未就绪的误读）；LAB 行缺 commit/时间/视口；索引 `file` 只存相对名导致对不上成员路径；`extra` 探针把函数当字符串执行。

---

## 9. 清理（三阶段）

| 阶段 | `runs/` | 说明 |
|---|---|---|
| 1 开工 | 815,602,540 B | R23 收尾值 + 本轮文档 |
| 2 清理前 | 1,459,832,917 B / 2,654 文件 | 含云端镜像 tar ×2、权重、截图、实验室 |
| 3 清理后 | **866,713,545 B** | 释放 593,119,372 B，逐项合计 **完全相同**（差 0 B） |

- 本地镜像保留 `v0.36.26` + `v0.36.25`（可回滚对），删除 `kanjia:r23`、`v0.36.24`、`v0.36.23`；
- 实验室容器 4 个 + 网络 1 个已删；
- 生产：镜像 `v0.36.25` 已删（保留 v0.36.27 运行中 + v0.36.26 回滚）；备份轮转 `--keep 2 --min-valid 2 --apply` **保留了 4 份**（每份都是 `pre-upgrade` 用途保护，工具按 fail-closed 不删），已登记为保留项而非删除项；`/tmp` 从 729,384 KiB 降到 110,840 KiB（21 个明确路径：本项目历轮探针、Mi SDK 解包、人脸测试图、**两份生产库副本**）；
- 生产 `df`：可用 808,002,764,800 B；容器 `running restarts=0`，`health=200`，`kanjia v0.36.27 (52820bb)`。

细节与逐项字节见 `CLEANUP-ROUND-24.md` 与 `cleanup-manifest-round-24.json`。

---

## 10. 未完成 / 未验证（明确列出）

| 项 | 状态 | 原因 |
|---|---|---|
| 六路同时播放 | NOT_RUN | 仍是 4 路 H1 预算；多路复用传输未做 |
| 9/16 路真实并发 | NOT_RUN | 只有布局验证 |
| 人脸质量/误识/unknown 率 | NOT_RUN | 无受控真值样本；不拿阈值当准确率 |
| 检测 precision/recall（生产） | NOT_RUN | 生产无标注真值；B/C 层只证明链路 |
| 隐藏标签页 30 s 倒计时（真实可见浏览器） | NOT_RUN | headless 无法产生真实 `visibilityState` |
| 冻结/多用户/多标签（生产） | NOT_RUN | 只在实验室验证 |
| RTSP B/C/D 音视频同步 | DEFERRED | 生产无 RTSP 源，仍为 LAB_VERIFIED |
| 浏览器恢复、导出取消、混音、共享转码、主/子码流 | DEFERRED | 本轮未排期 |
| 回滚镜像隔离启动验证 | NOT_RUN | 未在隔离环境跑旧版本 + 库兼容 |
| axe 无障碍扫描 | NOT_RUN | 未接入 |

---

## 11. 必填表

### 11.1 问题状态

| ID | 标题 | 状态 | 环境 |
|---|---|---|---|
| KJ-UI-R24-001 | 概览「其中人 0 次」只数第一页 300 行 | FIXED / RELEASED / DEPLOYED | 生产 |
| KJ-UI-R24-002 | 截图管线漏掉懒加载/小尺寸缩略图导致真实画面泄露 | FIXED（管线）/ 已交付修正包 | 生产采集 + 包 |
| KJ-AI-R24-001 | 多人/先后到访被合成一次事件 | LAB_VERIFIED（12 场景）+ 小目标漏检为已知限制 | 实验室 |
| KJ-R23-001 | 云端镜像 `docker save` 卡死 | FIXED / DEPLOYED（BuildKit 导出 57 s） | 云端 |
| KJ-UI-R23-001 | 离开实时页自动释放 | PROD_VERIFIED（822 ms） | 生产 |

### 11.2 证据文件

| 文件 | 内容 |
|---|---|
| `runs/r24/detect-real.json` | B 层逐图检测结果与耗时 |
| `runs/r24/layer-c.json` | C 层镜头计数与入库事件 |
| `runs/r24/leave-prod-evidence.json` | 生产离开→取消时延与会话 |
| `runs/r24/coverage-03627.json` | 当前版本覆盖窗口 |
| `runs/r24/prod-api24.json` | 认证后生产读数（24 h 事件、镜头、告警） |
| `runs/r24/db-audit24.json` | 库内事件/人脸/告警分布 |
| `runs/r24/cleanup-host.json` | 主机清理三阶段与逐项字节 |
| `runs/r24/integration-artifacts/` | 云端 Integration 六个布局的原始 JSON |

### 11.3 复算方式

```bash
# 1) 取权重与运行时（只读，走既有授权访问），并核对哈希
#    yolo11n.onnx       sha256 634279b40c07c6391472c51ad45b81ebc48706a9a1fe72dd3396322acd0c053b
#    libonnxruntime.so  sha256 6c1585d1bbf45b0712ea4a21b705c5fcb4ba04ff2e30f1fbf81a49faf658638f
#    两者本轮跑完后已随清理删除（runs/r24/ai），需要时按上面哈希重新取
# 2) B 层
docker run --rm -v "C:/Users/nick/Documents/micamera/kanjia:/w" -v kanjia_gomod:/gomod -w /w \
  -e KJ_AI_LIB=/w/<lib>/libonnxruntime.so -e KJ_AI_MODEL=/w/<model>/yolo11n.onnx \
  -e KJ_AI_IMAGES=/w/runs/r24/licenced -e KJ_AI_OUT=/w/runs/r24/detect-real.json \
  golang:1.26-bookworm go test -count=1 -run RealDetector ./internal/runtime
# 3) 覆盖（需要生产库快照，本轮快照已在清理时删除，见 CLEANUP-ROUND-24.md）
docker run --rm -v "C:/Users/nick/Documents/micamera/kanjia:/w" -v kanjia_gomod:/gomod -w /w \
  golang:1.26-bookworm sh /w/runs/r24/cover2.sh
```

### 11.4 资源使用

| 项 | 值 |
|---|---|
| 本地测试容器峰值 | 4（媒体实验室一套 + 构建） |
| 合成源 | 1–2 路 |
| 测试录像 | < 1 GB（`runs/lab` 清理前 77 MB） |
| 云端 runner | ubuntu-latest × 7 次运行 |
| 生产写入 | 仅部署一次（镜像 + 配置标签） |

---

## 12. 与 R23 报告的差异（更正）

1. **覆盖数字**：R23 写的 99.63/99.60/99.89 % 是 R21 数据，本轮用当前版本窗口重算为 88.36/88.20/88.06 %（34 分钟窗口 + 部署重启 + 开放分段尾部）；
2. **离开时延**：R23 用 `dur_ms=23` 当「离开→结束」，那是会话总时长；本轮实测 822 ms；
3. **就绪度**：R23 的 84/160 未就绪里混入了交互态与本轮已修好的加载竞态；本轮 BEFORE 9 行、AFTER 0 行；
4. **KJ-R22-002 与 KJ-AI-R23-001 是同一根因**（事件合并只看类型与时间），R23 报告把它们当成两次修复，本轮合并为一条；
5. **截图泄露**：R23 包已作废，修正包见 §3.3，原包不要再分发；
6. **清理基线**：R23 报告的 START 762,238,538 B 是 R22 的旧值，R22 实际收尾 780,287,739 B，R23 收尾 815,560,334 B，跨轮净增 +35,272,595 B（4.52 %）。
