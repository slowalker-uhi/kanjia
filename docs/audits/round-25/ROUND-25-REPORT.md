# Round 25 报告 — 小目标多看一眼，事件计数与告警语义说真话

- 轮次：Round 25
- 生产版本：v0.36.27 → **v0.36.28**（commit `2dbc1ef`，部署 2026-12-14 09:13:46 +0800）
- 观察时区：Asia/Shanghai（+0800）
- 结论一句话：**这轮交付了一个真实测量过、默认关闭的检测补充路径（`ai.tiles`），修正了概览页事件计数与告警 `open` 字段两个说谎的地方，并留下了"小目标救不回来"的负结果。** 六路并发、9/16 路、人脸质量审计、RTSP 同步、崩溃恢复、导出取消、共享转码、主/子码流原型、axe 仍是 NOT_RUN。

## 一、结论表

| 项目 | 状态 | 环境 | 证据 |
|---|---|---|---|
| 小目标二次检测 `ai.tiles` | LAB_VERIFIED / RELEASED / DEPLOYED（默认关闭） | 实验室 + 生产只读 | 三方案对照表、`ai-evaluation-round-25.json` |
| 类别与阈值链路 | PROD_VERIFIED（只读） | 生产 | `/api/ai/status` 16 类；pet 事件分数 0.365 < 全局 0.45 |
| 概览页事件计数 | RELEASED / DEPLOYED | 生产 | `a7d5208` + 本轮 AFTER 截图 |
| 告警 `open` 字段 | RELEASED / DEPLOYED / PROD_VERIFIED | 生产 | 修复前 `open=50`，修复后 `open=0 / count=50` |
| 离开实时页 → 服务端取消 | PROD_VERIFIED（本轮实测 812 ms） | 生产 | `leave-prod.json` |
| 观看租约鉴权边界 | LAB_VERIFIED / PROD_VERIFIED（只读探测） | 生产 | `lease-auth.json` |
| 云端镜像构建与"同一份字节"部署 | DONE | 云端 + 生产 | 配置摘要 `0717c7ba…` = 生产 `.Image` |
| 六路并发 / 9-16 路 | NOT_RUN | — | HTTP/1.1 仍是四路预算 |
| 人脸质量审计 | NOT_RUN | — | 本轮没有可用的授权标注样本 |
| RTSP B/C/D 同步、崩溃恢复、导出取消、共享转码、主/子码流、axe | NOT_RUN | — | 见第七节 |

## 二、开工基线

- 仓库：`https://github.com/slowalker-uhi/kanjia`，HEAD `d4ea139`，工作区干净，`gh api user` = `slowalker-uhi`。
- 生产：v0.36.27，容器 `restarts=0`，healthy，`uptime_s` 26,489；镜像 v0.36.27 + v0.36.26；备份 4 份；`/tmp` 110,848 KiB；`df /vol5/1000` 已用 183,265,255,424 B / 可用 813,284,794,368 B（19%）；容器内 3 个 ffmpeg（HEVC 录制解码）；6 小时日志 **ERROR 0 / WARN 2**。
- 本机 `runs/` 815,602,540 B；C: 377.4 GB 可用。

## 三、P0：先保住会过期的东西

v0.36.27 的镜像原本只存在于一个 7 天后过期的 Actions artifact（`kanjia-image-v0.36.27`，214,430,151 B，到期 2026-12-20T17:03:14Z），而生产正在跑它。本轮把它下载、逐项核对后**追加**到 Release v0.36.27（原有两个资产未动）：

| 身份对象 | 值 |
|---|---|
| tar 大小 / sha256 | 216,717,824 B / `6e4c11487b576244895cb078c0b1bd9f5e9de2014457c69db058ef5e72b00922` |
| 归档内 config 摘要 | `sha256:d08b0201e63434b382be4d734ac3a494ca942ade21a5b53607f58654c60b2da0` |
| 生产 `.Image` | 同值 |
| 生产 `.RootFS.Layers` | 与归档 config 的 5 个 diff_id 完全一致 |
| 镜像内 `/opt/kanjia/kanjiad` | `54a5fb73877a3d5f7cb36167125b2549fc8ac90ca192eb6c80249deb54633831` |
| 运行者镜像 ID（containerd 存储） | `sha256:e7d0c049…`（与经典存储的 ID 不可比，已在 manifest 注明） |

归档内没有 `.onnx`、`.db`、`config.yaml`、`.env` 或录像文件（`suspicious_members: []`）。

## 四、检测：先把"到底发生了什么"查清楚

### 4.1 类别与阈值链路（KJ-AI-R25-001）

Round 24 的记录写"生产 `classes=[0,1,2,3,5]`"，本轮只读核对 `/api/ai/status` 得到的是 **16 个类**（person、bicycle、car、motorcycle、bus、truck、bird、cat、dog、horse、sheep、cow、elephant、bear、zebra、giraffe），即 `ai.DefaultClasses()` = `[0,1,2,3,5,7,14…23]`。**Round 24 那句是截断读取导致的错误，本轮更正**。

链路是：模型输出 `[1,84,8400]` → 每个 anchor 取最优类 → 类别允许列表过滤 → 按 `Kind()` 取每类阈值（person 0.45 / vehicle 0.5 / pet 0.35，全局 0.45 只兜底）→ NMS 0.45 → 上限 32。生产 `?type=pet` 的真实事件里存在 `{"class":16,"label":"dog","score":0.365}`、`0.3715`，**低于全局 0.45**，这正好证明按类阈值在生产生效；Round 24 层 B 里的 `truck 0.335` 来自测试运行时把 `min_score` 设成 0.2，与生产无关。结论：**没有类别过滤缺陷**，不需要改生产配置。

### 4.2 小目标：三种做法，同一批帧

场景：6 个 1280×720 合成场景 × 40 帧（人进人出、52 px 小目标、两人交叉、静止后移动、离开再进入、无人空场景），共 193 个 GT 框；素材是 CC0/PD/CC BY-SA 照片，许可证随清单入库。判定：person ≥ 0.45，IoU ≥ 0.5，GT 可见面积 ≥ 60%。

| 做法 | TP/GT | 召回 | FP | 重复框 | 额外裁剪 | p95 推理 |
|---|---|---|---|---|---|---|
| 只做整帧 | 48/193 | 24.9% | 0 | 0 | 0 | 56–75 ms |
| 整帧 + 始终裁剪 | 52/193 | 26.9% | 1 | 0 | 286 | 173–298 ms |
| 整帧没人才裁剪（已接入） | 52/193 | 26.9% | 1 | 0 | 190 | 173–204 ms |

- 第二种和第三种召回相同，但第三种少花三分之一的裁剪，所以 `ai.tiles` 用的是"没检到人才看"的策略。
- **52 px 场景三种做法都是 0/40。** 裁剪一个 1280 宽的源，得到的还是同一批像素；要提升远景检出得从源分辨率（主/子码流）拿。这条负结果如实保留，没有用调阈值去伪造提升。
- 合成场景绝对召回很低（24.9%），因为精灵是拼贴且 GT 含半可见帧；**这版依据的是同输入对照，不是绝对百分比**。
- 合并：裁剪之间用 IoU 0.35 + "同类、被高分框包住 ≥85% 就丢"的包含抑制，避免同一个人被两个裁剪各报一次。

### 4.3 事件计数（KJ-UI-R24-001，上一轮修复本轮验证）

概览页曾经把"最近 300 条事件里的 person 条数"当成"今天的人形事件数"，在一天 ~1,900 条 motion 的情况下必然是 0。修复改为服务端计数（`?type=person&limit=1` 取 `total`），本轮 AFTER 截图的概览卡显示真实数字。

## 五、观看生命周期（P1-L）

- **离开实时页 → 服务端取消：本轮生产实测 812 ms**（会话 `dur_ms=8656`，`reason=client`）。上一轮是 822 ms，两轮一致。
- 离开后容器内 **ffmpeg=3、转码=0**，只剩三路录制解码器：浏览器自己的观看消费者确实被取消了，不是"DOM 隐藏但下载还在跑"。
- 租约鉴权边界（生产只读探测）：无 token 的 `POST/DELETE /api/live/lease` → **401**；空 id / 200 字符 id → **400**；正常续租 → `200 {"ttl_s":45}`；删除从未见过的 id → `200 {"ended":0}`；无 token 取媒体流 → **401**。租约 id 不出现在日志里。
- 未测：真实隐藏标签页的 30 秒宽限（headless Chrome 无法产生真实 `visibilityState` 变化）、冻结客户端在生产上的回收、多用户互相影响。

## 六、云端与部署（P1-E）

| 运行 | run id | 结论 | 说明 |
|---|---|---|---|
| ci（候选 `0f383d4`） | 49188969893 | success 3m0s | 全量 `go test ./...`、vet、build、镜像构建 |
| integration（候选） | 49188979014 | success 3m49s | 合成媒体 + 真实 Chrome：六镜头墙 4 路播放、同页 API 0 超时 |
| release（tag `v0.36.28`） | 49189446363 | success 49s | 先跑测试再发布；二进制 21,003,728 B |
| image（tag `v0.36.28`） | 49189446421 | success 1m30s | BuildKit 直出 docker-archive，导出 62 s |
| ci（文档 `2dbc1ef`） | 49189422746 | success 4m4s | 发布后文档提交 |

Integration 布局扫描（同一构建、同一实验室、2 路合成源映射 6 个逻辑镜头）：

| 布局 | 瓦片 | 播放 | 同页 API 最慢 | 超时 |
|---|---|---|---|---|
| 1 | 1 | 1 | 2.9 ms | 0 |
| 2 | 2 | 2 | 2.7 ms | 0 |
| 4 | 4 | 4 | 2.6 ms | 0 |
| 6 | 6 | 4 | 2.9 ms | 0 |
| 9 | 6 | 4 | 2.3 ms | 0 |
| 16 | 6 | 4 | 2.5 ms | 0 |

部署用的是**云端构建的那份归档**，没有本地重建：上传 sha256 校验 `00267b2f…` 通过 → `docker load` → 归档内 config 摘要 `0717c7ba…` 与生产 `.Image` 相同 → 版本 `kanjia v0.36.28 (2dbc1ef)` → 镜像内二进制 `59fa828e…` 与 artifact 记录一致。部署前后门禁各 **0 失败**（备份 `kanjia-20261214-091210.db`，三路录像推进，0 条新 ERROR）。

## 七、生产巡检与截图

- 部署前：ERROR 0 / WARN 2（6 小时）；告警 0 条未处理；24 小时事件 person 78 / motion 1,919 / pet 8 / vehicle 0。
- 部署后：`restarts=0`、healthy；三路录像 0.8 分钟内推进；事件与人脸计数不变（3 人 15 张脸）。
- 截图：BEFORE 53 张（v0.36.27 `52820bb`，08:31–08:38）、AFTER 53 张（v0.36.28 `2dbc1ef`，09:15:05–09:18:08），两次 `problems 0`、每张 `overflow=0px`、掩膜校验通过。事件页与设置页现在带业务断言：事件 `{ok:true, cards:56, skeleton:0}`，AI 设置 `{ok:true, fps:"2", provider:"cpu", runtime:true, skeleton:0}`。
- 打包：`deliverables/screenshots/KANJIA-UI-ROUND-25-v0.36.28.zip`，18,328,849 B，sha256 `3bbb2b0cd7bbe6aa56de2ac360d8e416d9b2c1ec7f317de99687d5304ce6bf86`，162 个成员 / 159 行索引，索引与文件 0 缺失，161 条 `SHA256SUMS` 全部匹配。

## 八、清理

| 环境 | 起点 | 清理前 | 清理后 | 差额校验 |
|---|---|---|---|---|
| 本机 `runs/` | 815,602,540 B | 2,117,111,514 B | **724,670,918 B** | 实测减少 1,392,440,596 B = 逐项合计，差 0；≤1 GiB |
| 生产镜像 | v0.36.28 / v0.36.27 / v0.36.26 | — | **v0.36.28 + v0.36.27** | 删除 v0.36.26 |
| 生产备份 | 5 份 | — | **4 份** | 删除 `-211107`（12,877,824 B），保留 091210（当前）、010800（回滚配对）、231703、003442（版本保护） |
| 生产 `/tmp` | 本轮脚本 + 上传包 | — | 已清 | 未知来源条目不动 |

磁盘 `df /vol5/1000` 清理后 170 G 已用 / 759 G 可用（19%）。回滚镜像的**隔离启动**验证仍未做（NOT_RUN）。

## 九、未完成清单

| 项目 | 状态 | 原因 |
|---|---|---|
| 六路真实并发 | NOT_RUN | HTTP/1.1 每源 6 连接预算，当前是四路降级 |
| 9/16 路真实并发 | NOT_RUN | 同上；布局已支持，能力未验证 |
| 人脸质量审计 | NOT_RUN | 本轮没有可用的授权标注样本，不拿生产人脸做实验 |
| 多人与人形真实视频归因 | NOT_RUN | 本轮只有合成场景 |
| 隐藏标签页 30 秒宽限 | NOT_RUN | headless Chrome 无法产生真实 `visibilityState` |
| 冻结客户端生产回收 | NOT_RUN | 实验室已证（49.9 s），生产未做 |
| 回滚镜像隔离启动 | NOT_RUN | 需要独立数据目录，本轮预算不足 |
| RTSP B/C/D 同步、崩溃恢复、导出取消与混音、共享转码、主/子码流原型、axe | NOT_RUN | 沿用登记，见登记册 |

## 十、强制表格

### 10.1 本轮发现的问题

| ID | 标题 | 严重度 | 状态 |
|---|---|---|---|
| KJ-AI-R25-001 | R24 记录把生产类别写成 `[0,1,2,3,5]`，实际是 16 类 | P2 | DISPROVED（记录错误，非缺陷） |
| KJ-AI-R25-002 | 52 px 目标三种做法都检不到 | P2 | OPEN（已知限制，需源分辨率） |
| KJ-R24-004 | `/api/alerts` 的 `open` 把历史条数当未处理数 | P2 | FIXED / DEPLOYED / PROD_VERIFIED |
| KJ-UI-R24-001 | 概览页把首页 300 条里的人数当今日人数 | P1 | FIXED（`a7d5208`）/ DEPLOYED |
| KJ-R25-003 | `rotate_backups.py` 的参数是 `--root`，脚本里写成 `--dir` 导致轮转未执行 | P3 | FIXED（本轮已用正确参数重跑并记录） |

### 10.2 门禁

| 门禁 | 结论 |
|---|---|
| 单元测试（tiling / alerts / config） | PASS |
| `go vet` + `go build ./...` | PASS |
| 云端全量 `go test ./...` | PASS（run 49188969893） |
| 云端 Integration | PASS（run 49188979014） |
| 真实模型回归（6 场景 × 3 方案） | PASS（结果如 4.2） |
| 编码 / JS 语法 / 凭据扫描 | 838 文件 0 问题 / 20 文件 0 问题 / 无发现 |
| 部署前后门禁 | 0 失败 / 0 失败 |

### 10.3 资源

| 项 | 值 |
|---|---|
| 本机容器 | 0（本轮未起实验室容器） |
| 测试录像 | 0 B（合成 raw 帧，已删） |
| 临时占用峰值 | 2,117,111,514 B（`runs/`） |
| 清理后 `runs/` | 724,670,918 B |
| 生产磁盘 | 170 G / 932 G（19%） |

### 10.4 交付物

| 文件 | 说明 |
|---|---|
| `docs/audits/round-25/ROUND-25-REPORT.md` | 本报告 |
| `docs/audits/round-25/AUDIT-ROUND-25.md` | 统一登记册 |
| `docs/audits/round-25/UI-UX-ROUND-25.md` | UI 审计 |
| `docs/audits/round-25/AI-DETECTION-ROUND-25.md` | 检测审计 |
| `docs/audits/round-25/ai-evaluation-round-25.json/.csv` | 检测数据 |
| `docs/audits/round-25/CI-ROUND-25.md` | 云端证据 |
| `docs/audits/round-25/CLEANUP-ROUND-25.md` + `cleanup-manifest-round-25.json` | 清理记录 |
| `deliverables/screenshots/KANJIA-UI-ROUND-25-v0.36.28.zip` | 截图包 |
| `deliverables/screenshots/KANJIA-UI-ROUND-23-CORRECTED.zip` | 修正后的 R23 包 |

## 十一、收尾补充（2026-12-14 09:45 +0800）

### 11.1 清理后复核（只读实测）

| 项 | 值 |
|---|---|
| 容器 | `running`，`restarts=0`，`.Image` `sha256:0717c7ba942e…` |
| 版本 | `kanjia v0.36.28 (2dbc1ef) linux/amd64 go1.26.12` |
| 健康 | `{"ok":true,"uptime_s":1479}` |
| 镜像 | v0.36.28 `0717c7ba942e` 572 MB + v0.36.27 `d08b0201e634` 572 MB |
| 备份 | 4 份 `.db`（12,414,976 / 12,963,840 / 13,017,088 / 13,189,120 B）+ 配置 + env + index |
| 磁盘 | `/vol5/1000` 177,930,076 KiB 已用（169.7 GiB）、795,260,484 KiB 可用（758.4 GiB）、19% |
| `/tmp` | **109,920 KiB / 250 项**（三次清理后；清理前 110,848 KiB / 307 项，删了 48 个项目自有脚本，未知来源的 5 个媒体文件与 `trim` 保留） |
| ffmpeg | 3（三路录制解码器），实时转码 0 |
| 录像 | 10 分钟内 9 个新 `.mp4` |

### 11.2 镜像身份取自生产（不是回忆）

`docker image inspect` 读到的 v0.36.28 真实 `RootFS.Layers` 五个 diff_id、`Created 2026-12-14T01:07:32.883436069Z`、`linux/amd64`、`571,636,794 B`，全部写进 `docs/releases/v0.36.28.json` 的 `identity` 段，来源标注为 `runs/r25/image-identity-28.json`。镜像 ID 与归档 config 摘要同为 `sha256:0717c7ba942e…`，说明生产跑的就是云端导出的那份内容。

### 11.3 本轮后补的两处 UI 事实

- `KJ-UI-R25-001`：概览事件数仍带 `+`，代码已改、未部署（详见登记册）。
- 截图探针把 `#aThr`（线程数）当成阈值、用人脸页 `innerText` 找阈值，两处已改正；本轮索引保留原值并注明。

### 11.4 交付物

| 文件 | 说明 |
|---|---|
| `docs/audits/round-25/ROUND-25-REPORT.md` | 主报告（本文件） |
| `docs/audits/round-25/AUDIT-ROUND-25.md` | 统一登记册 |
| `docs/audits/round-25/UI-UX-ROUND-25.md` | UI 审计 |
| `docs/audits/round-25/AI-DETECTION-ROUND-25.md` + `ai-evaluation-round-25.json/.csv` | 检测审计与数据 |
| `docs/audits/round-25/CI-ROUND-25.md` | 云端 CI 与制品证据 |
| `docs/audits/round-25/CLEANUP-ROUND-25.md` + `cleanup-manifest-round-25.json` | 清理记录与清单 |
| `docs/releases/v0.36.28.json` | 发布清单（含镜像身份） |
| `deliverables/screenshots/KANJIA-UI-ROUND-25-v0.36.28.zip` | 截图包（162 成员 / 159 行） |
| `deliverables/screenshots/KANJIA-UI-ROUND-23-CORRECTED.zip` | 修正后的 R23 包 |
