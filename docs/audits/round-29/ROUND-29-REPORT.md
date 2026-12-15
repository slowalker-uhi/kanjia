# Round 29 主报告 · v0.36.35（无新版本发布）

时间：2026-12-15（Asia/Shanghai）　生产：`v0.36.35`（`7a54ef3`）　HEAD：`55edc5a`（代码 `56aadff` + 文档 `317a952`/`55edc5a`；未发版）
仓库：`slowalker-uhi/kanjia`　生产：NAS 单机 compose，容器 `kanjia`

---

## 一、结论

1. **六路真实传输原型做出来了**（W1）：新增同源 WebSocket 复用传输 `GET /api/live/ws`（协议 `kanjia-live-multiplex/1`），一条连接承载多路镜头：首条文本消息认证（不把 token 放 URL）、Origin 同源校验、每镜头 `sub/unsub`、每镜头有界队列（连接 128 / 镜头 32）、慢消费者只取消该镜头（`state=slow`）、复用现有 `runtime.LiveMP4` 与租约（`lease` 注册到既有 45 s TTL）。LAB 用 2 个合成源映射 6 个逻辑镜头、record/detect 关闭：6/6 镜头持续解码并推进（30 s 窗内 rVFC 帧增量 358/410/356/386/363/411，1280×720，currentTime 25.6/27.1 s）；API 延迟 p50 3.2 ms / p95 72.7 ms / 0 超时；同页 6 条 HTTP `/api/live` 并发对照 p50 1.6 ms / p95 897.6 ms / 6 次超时（6 条连接吃满 HTTP/1.1 预算）。**实验性、默认关**：只挂 LAB 页 `/muxlab.html`，未接入生产实时页，HTTP/1.1 路径不变。证据 `evidence/media-transport-round-29.json`。
2. **补检真的触发了，且事件连续性没有修好**（W2）：用 R27 受控静止贴片片段（60 s：0–6 s 走入、6–46 s 静止、46–52 s 走出、52–60 s 空；B 帧版本会让解码管线 0 offers，重编码 `-bf 0` 后正常）在隔离 LAB 跑 90 s：
   - 旧镜像 `v0.36.32` supp 10：offers 181、skipped_still 137、infer 44、floor_runs 8、floor_confirmed 5、floor_events 5、person 事件 **5 条**（7.32/23.3/38.81/53.31/83.3 s 起）；
   - 新镜像 `kanjia:r29`（含 b908aff）supp 10：offers 181、skipped_still 149、infer 32、floor_runs 8、floor_confirmed 6、floor_events 6、person 事件 **4 条**（6.85/37.28/52.85/67.26 s 起）；
   - 新镜像 supp 0 基线：offers 181、skipped_still 145、infer 36、floor_runs 0、person 事件 3 条（运动边沿）。
   - 结论：补检路径真实执行（floor_runs 8、floor_confirmed 5–6）；旧版把一个持续静止存在拆成 5 条事件，新版仍拆成 4 条——**b908aff 的「同匿名轨迹跨 20 s 合并窗续写」没有把静止存在收成一条事件**；事件 API 行的 `track_ids` 仍为 null，无法从外部观察匿名轨迹号。真实许可静止视频 A/B 与独立标注 NOT_RUN；run.ais 重建回归 NOT_RUN。
3. **Integration 真的跑了，且最终 HEAD 也跑过**（W3）：`gh workflow run integration.yml` → run 49459766913（workflow_dispatch，main，d8d6299）completed **success**——这是 6bba6f0 移除 403 Microsoft 源后的第一次 integration 运行，KJ-R27-005 的修复得到实测；随后在 `317a952` 上：ci run **49472202310** success、integration run **49472225774** success（4m14s）；收尾文档提交 `55edc5a` 上：ci run **49477310407** success、integration run **49477343857** success（14 步全绿，headSha=55edc5a）。
4. **`.32` + `091917` 近期回滚实测通过**（W3）：`kanjia:v0.36.32`（a6c24f5）+ 部署前备份 `kanjia-20261215-091917.db`（13,336,576 B），隔离容器仅 `127.0.0.1:18782`，副本内 `cameras.enabled=0`、ai/face/motion/notify 关闭：health 200（682 ms）、`/api/version` v0.36.32/a6c24f5、db 计数前后一致（events 15493 / segments 9318 / persons 3 / faces 15 / alerts 57 / cameras 5 / lenses 6 / user_version 0 / tables 25）、无 schema 迁移、七路由页面烟测全过（anchor true）。唯一 ERROR 是预期的「录像卷变化，写入被阻止」（overlay vs btrfs）。证据 `evidence/restore-evidence-32.json`。
5. **生产同窗状态（2026-12-15 14:11:19 +0800，只读，收尾复测）**：v0.36.35/7a54ef3；5 相机 6 镜头，3 录 3 不录；2 台离线非录像设备（online=false, running=true, stalled=true，重连 123 次，`hub: upstream produced no frames`）与 2 条未解决 `camera_offline` 告警（id 56/57，count 3140/2406）一一对应；3 个录像镜头 `recording=true`；AI 守恒 3 镜头全 `balanced=true`（offers 87155、skipped_still 84855、infer_ok 2297，跳过 97.36%）；人脸 `faces_eligibility {total 15, usable 15, legacy 14, incompatible 0, excluded 0, legacy_usable true}`；24 h 事件 723（30 min 5）；db 15585 events / 9312 segments。**纠正 R28 的磁盘口径**：`/api/system/info.recordings.total_bytes` = 1,000,047,902,720 B 是卷总量（932 GiB），`free_bytes` = 841,566,703,616 B（783.8 GiB），已用 ≈ 158,481,199,104 B（147.6 GiB）——R28 报告把 `total_bytes` 写成了「已用」。此前 13:35:52 与 12:02:32 两次探针结论一致、计数随时间增长。
6. **未发新版本**：本轮没有产品功能改动进入生产（WS 原型默认关、只挂 LAB 页；无 tag、无 Release、无部署、无重启）。生产仍为 v0.36.35，6fd0772 的按 release id 发布修复仍待下一次真实发版验证。
7. **交付物**：本目录 `docs/audits/round-29/` 含全部报告、`evidence/`（15 个脱敏小证据）、`ai-evaluation-round-29.json/.csv`、`media-transport-round-29.json`、`KANJIA-UI-ROUND-29-v0.36.35.zip`（见 UI-UX 报告说明：本轮无 UI 改动，生产界面与 R28 AFTER 相同）。

---

## 二、代码改动（未发版，未部署）

| 文件 | 内容 |
|---|---|
| `internal/httpapi/handlers_live_ws.go`（新） | `/api/live/ws` 多路复用 WebSocket：首消息认证（`s.d.Auth.Validate`，MustChangePassword 拒绝，viewer 允许）、同源 Origin 校验、`sub/unsub/ping`、`wsSub` 有界队列（32）、连接出站队列（128）、`wsChunkWriter.Write` 队列满时只取消该镜头（`errWSSlow`）、复用 `s.d.Live.LiveMP4` 与 `s.lease.register`、二进制帧 `[1][flags][uint16 BE index]+fMP4`、文本控制消息（ready/subscribed/audio/lane/state/ended/error/pong） |
| `internal/httpapi/middleware.go` | `statusRecorder` 增加 `Hijack()`（gorilla Upgrade 之前因访问日志包装缺 http.Hijacker 返回 500） |
| `internal/httpapi/router.go` | 注册 `GET /api/live/ws`（不套 requireAuth，handler 自己认证首消息） |
| `go.mod` | `github.com/gorilla/websocket v1.5.4-0.20240701034025-d67f41855da4` 从 indirect 移到直接依赖 |
| `internal/web/dist/assets/js/livews.js`（新） | `MuxLive`：一条 WS + 每镜头 `<video>` + MediaSource/SourceBuffer（AVC/AAC mime）、moof 切分、rVFC 帧计数、audio/lane/slow 状态 |
| `internal/web/dist/muxlab.html`（新） | LAB 页：`?lenses=`、`__apiProbe(n,timeoutMs)`、`__sseProbe(ms)`、`__mux` 统计 |

验证：`go build ./...`、`go vet ./internal/httpapi`、`go test -count=1 ./internal/httpapi`（17.927 s）在 `golang:1.26-bookworm` 容器通过；`scripts/check_js_syntax.py` 22 文件 0 问题；本地镜像 `kanjia:r29` 构建成功。

---

## 三、W1 六路原型测量（LAB，kanjia:r29，2 源→6 逻辑镜头，record/detect 关闭）

| 组 | WS 状态 | API p50 / p95 / max (ms) | 超时 | 每镜头帧增量 | SSE |
|---|---|---|---|---|---|
| 0 路 | open | 1.5 / 2.8 / — | 0 | — | opened，0 消息 |
| 4 路 | open | 1.6 / 2.1 / 2.5 | 0 | 486/490/471/488 | opened |
| 6 路 | open | 3.2 / 72.7 / 75.7 | 0 | 358/410/356/386/363/411 | opened |
| 6 路 WS + 6 路 HTTP 对照 | open | 1.8 / 5.2 / 24.6 | 0 | 369/440/366/438/378/398 | opened |
| HTTP 6 路基线（同页 6 fetch `/api/live`） | — | 1.6 / **897.6** / 897.6 | **6** | — | — |

其它：外来 Origin → 403；`unsub` 镜头 0 → 该镜头 `closed`、其余 5 路继续出帧；`stop` → wsState closed、帧冻结；重连 → open/ready、帧恢复推进；无 token → 4 s 内关闭；坏 token → `{"error":"unauthorized","type":"error"}`；容器 CPU/RSS 采样 6.32% / 98.37 MiB（6 路解码时）。发现 LAB 页没调用 `mux.attach(tiles)`（视频元素未挂进 DOM，rVFC 仍累计），已修复并复测：6 路帧增量 375/471/386/420/381/469，API p50 3.2 ms / p95 73.8 ms / 0 超时（`evidence/mux-6-attach.json`）。

限制：2 个合成源映射 6 逻辑镜头（非 6 个独立相机）；素材无音轨；慢消费者取消路径已实现但未用故意冻结的客户端验证；未接入生产实时页（默认关）；无头 Chrome 的 SSE 消息 0 条（LAB 未开检测/事件，仅验证连接打开不报错）。

---

## 四、W2 静止补检 / 事件连续性（LAB，受控片段，90 s 窗）

片段：`runs/r29/clip/person-still-nobf.mp4`（1280×720，15 fps，60 s，`-bf 0 -g 30`），经 `rtsp://kj-rtsp:8554/clip` 循环播放；权重 yolo11n `sha256:634279b4…`，ORT 1.32.0，CPU 2 线程，640 输入，person 0.45。

| 臂 | offers | skipped_still | infer_start/ok | floor_runs | floor_new | floor_confirmed | floor_events | person 事件 | 运动事件 |
|---|---|---|---|---|---|---|---|---|---|
| 旧 `v0.36.32` supp 10 | 181 | 137 | 44/44 | 8 | 1 | 5 | 5 | **5** | 2 |
| 新 `kanjia:r29` supp 10 | 181 | 149 | 32/32 | 8 | 1 | 6 | 6 | **4** | 1 |
| 新 `kanjia:r29` supp 0 | 181 | 145 | 36/36 | 0 | 0 | 0 | 0 | 3 | 2 |

人形事件起始偏移（s）：旧 7.32 / 23.3 / 38.81 / 53.31 / 83.3；新 6.85 / 37.28 / 52.85 / 67.26；基线 0.81 / 45.31 / 60.8。所有事件行 `track_ids=null`。

读法：补检真实触发（floor_runs 8、floor_confirmed 5–6）；旧版把一个持续静止存在拆成 5 条，新版 4 条——b908aff 的 20 s 合并窗同轨迹续写没有把静止存在收成一条；片段 60 s 循环，事件也包含循环轮次，需结合相位判断。B 帧片段曾让两个镜像的 offers 都是 0（解码管线不启动），重编码无 B 帧后正常；根因未进一步定位（疑似 RTSP access-unit 切分/关键帧分类）。

未做：真实许可静止视频 A/B、独立标注与 TP/FP/FN、资源 p50/p95、run.ais 重建回归（KJ-AI-R27-002）。

---

## 五、W3 生产 / CI / 恢复

- Integration：run 49459766913 success（d8d6299，6bba6f0 修复 apt 403 后首次通过）；`317a952` 上 ci 49472202310、integration 49472225774 success；收尾文档提交 `55edc5a` 上 ci 49477310407、integration 49477343857 success。
- 生产同窗：见第一节第 5 条（`evidence/prod-r29-redacted.json`）。覆盖（新 .35 窗口逐镜头）**NOT_RUN**（本轮未做 kjcover 采样，R28 的 .32 coverage 不能代表 .35）。
- `.32`+`091917` 隔离恢复：见第一节第 4 条。限制：bridge 网络 + 仅绑定 127.0.0.1 只限制入站，不证明无出站；副本内关闭相机、ai/face/motion/notify 关闭，未触碰生产卷/库；未验证媒体/真实卷。
- 回滚资产保持：生产镜像 `.35/.32/.30`、5 个备份（含本轮新读的 091917）未动；本轮未清理生产/云端资产。

---

## 六、没做的事（NOT_RUN）

| 项 | 原因 |
|---|---|
| 真实许可静止视频 A/B + 独立标注（TP/FP/FN） | 本轮只跑了受控贴片回归；时间用于定位 B 帧/解码管线问题 |
| run.ais 重建回归（KJ-AI-R27-002） | NOT_RUN |
| 资源测量（CPU/RSS/p50/p95/队列等待） | NOT_RUN |
| 新 .35 逐镜头覆盖 | NOT_RUN |
| 隐藏页 30 s、冻结客户端、多用户租约 | NOT_RUN |
| 生产实时页接入 WS / 主辅流原型 | 未做（默认关、只挂 LAB 页） |
| 慢消费者故意冻结测试 | 未做 |
| 新 tag 发版验证 6fd0772 | 本轮无产品发版，未做 |

---

## 七、复现路径

1. W1：`py -3 runs/r29/mux_probe.py --n 0|4|6 [--http] --out runs/r29/mux-N.json`（需 LAB `kj-nvr` on 18780 与 `runs/lab`）。
2. W2：`py -3 runs/r29/still_ab.py --image kanjia:v0.36.32|kanjia:r29 --supplement 10|0 --seconds 90 --out runs/r29/still-*.json`（需 `kj-pubclip` 发布 `/clip/person-still-nobf.mp4`）。
3. 恢复：`py -3 runs/r29/restore32_test.py`。
4. 生产只读探针：`py -3 runs/r29/probe_prod29.py`。
5. 交付文件：以本目录最终文件为准；`runs/r29/write_reports29.py` / `make_round29_docs.py` 是初稿生成脚本，重跑会用旧内容覆盖已校订的报告，不要重跑。

证据索引（`evidence/`）：`media-transport-round-29.json`、`mux-0/4/6/6-http/extra.json`、`still-old-10.json`、`still-new-10.json`、`still-new-0.json`、`still-clip.json`、`prod-r29-redacted.json`、`restore-evidence-32.json`、`page-smoke-restore32.json`、`integration-run-49459766913.json`、`live-budget-before-after.json`。
---

## 八、后续修复 v0.36.36（2026-12-15，生产发布）

用户报告生产主机异网摄像头无法播放（3 台异网相机 2 台电源离线）。分析：两台断电相机在日志里为 `cs2: no cloud relay servers returned` → `hub: upstream produced no frames`；在线的前台异网相机（`source=auto`，非录像）服务端 `/api/live/<lens>` 与单镜头 `#/live?lens=…` 实测正常（HEVC→H.264 480p 转码，848×480，readyState 4）。问题在默认 6 路实时墙：`MEDIA_BUDGET=4` 按选择顺序分配，离线相机 2-1 占第 4 个名额，在线前台排第 6 位从未取流且无状态提示（KJ-UI-R29-002）。

- 修复（`227c173`，`internal/web/dist/assets/js/views/live.js`）：`stalled` 相机不占预算；未取流格子显示「离线 / 相机离线，取不到画面」或「等待资源」；2 s 定时器重新同步预算。
- 发布：tag `v0.36.36`（`9d740be`）→ release run **49480782728** 三个 job 全 success（linux-amd64、image、publish）；publish 用 release id 查到草稿（id 482780980）、核对 5 资产后公开（**6fd0772 按 id 发布在新 tag 上首次自动闭环成功**，KJ-R28-001 可更新为已验证）；5 资产：`kanjiad-linux-amd64`（21,094,064 B，sha256 `f479ca74…`）、`kanjia-image-v0.36.36.tar`（216,757,760 B，sha256 `3214e59c…`）、两个 `.sha256`、`manifest.json`。
- 部署：`deploy_guard pre` 全 PASS（备份 `kanjia-20261215-143755.db`，baseline `runs/r30/deploy-baseline.json`）；上传 tar → 远端 sha256 严格比对 → `docker load` → `.env KANJIA_TAG=v0.36.36` → `docker compose up -d --no-build`；`deploy_guard post` 全 PASS（版本 `v0.36.36 (9d740be)`、容器 running restarts 0、计数 5/3/15/3 保持、3 路录像在写、运行二进制 sha `f846e57d…` 与发布资产一致、无新 ERROR）。
- 生产复验（Playwright，默认 6 路）：4 路直播（indoor 864×480、yard#1/#2 640×360、前台异网 848×480，`readyState=4`、`currentTime` 递增），2 台断电相机显示「离线」并释放名额；截图 `runs/livecheck-patched.png`（本地，不入库）。
- 证据：`evidence/live-budget-before-after.json`。
