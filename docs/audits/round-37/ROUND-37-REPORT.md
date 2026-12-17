# Round 37 报告：最高原始画质录像与可信存储统计

- 版本：**v0.36.46**，commit `fe14c8e6aa175ebc5ec8761bcab503d72302bc95`，tag `v0.36.46`
- CI：`50012613415` 成功；Release：`50012620425` 成功，2026-12-17T08:44:26Z 发布（5 个资产）
- 生产镜像：`sha256:9c44c12ee11c39cb4aefd263811deaf6a6751d0ea9f216ce8ef35ae1e9f46587`，healthy，restarts=0，启动于 2026-12-17T08:48:14Z
- 回滚：`v0.36.45`（`688fb93206cc…`）保留在生产主机
- 数据目录：`/vol5/1000/kanjia/data`（录像、事件、人物库、配置、备份未改动）

## 一、先回答“过去 24 小时为什么只有 4.31 GB”

**这是真实的低画质录像，不是统计算错。** 生产只读核查（2026-12-17T06:59Z 起的固定 24 小时窗口）：

| 项目 | 数值 |
|---|---|
| `bytes_24h` / `count_24h` | 4,647,305,467 B（约 4.33 GiB） / 869 段 |
| 三路录像镜头平均码率 | 约 142–155 kbps |
| 实际录像分辨率 | 院子两路 640×360 HEVC、室内 864×480 HEVC |
| 每段 300 s 文件大小 | 约 5.7–5.9 MB |
| 正在写入段 | 3 路，各约 150 kbps |

**根因（ROOT_CAUSE_CONFIRMED，有生产历史库与代码双向证据）**：2026-12-08 之前（miotlib 时代）三路镜头每天 111 段、2560×1440 HEVC，日写入约 3.4 / 3.4 / 4.3 GB；2026-12-08 切到 MISS 引擎（v0.31.0）后，MISS 客户端对 `chuangmi.camera.039a01`、`isa.camera.hlmax` 把 “hd” 映射为 `videoquality=2`（而 miotlib 用的是 3），设备实际给的就是 640×360 / 864×480；同时 `runtime.go` 的 `startCamera` 还把**所有镜头**（包括未录像/仅预览）的 `Quality` 取最小值作为取流档位。两者叠加使 3 路录像镜头一直在低档位取流。录像管线本身是**原样封装**（H.264/H.265 压缩载荷直接写入 fMP4，无缩放、无重编码），所以问题在“取哪一路流”，不在“怎么存”。

## 二、用户成果表

| 用户问题 | 旧行为与版本 | 新行为与页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 三路录像只有 640×360/864×480、24h 仅 4.31 GiB | v0.36.45（4ec6b60）：MISS hd→videoquality 2；startCamera 取所有镜头最小 quality | 录像镜头优先请求设备最高原生档位（MISS 显式 `videoquality=3`；MIoT 按通道传 quality 列表 + 0 终止符）；预览/未录像镜头不再拉低录像档位 | v0.36.46（fe14c8e）已发布并部署，healthy | 恢复 continuous 后 3 路录像均为 **2560×1440 HEVC**、15–20 fps、video_kbps 505–689、`record_quality=verified_max`；新闭合段 16503–16507 约 19.9–28.5 MB / 300 s，ffprobe 校验 + 完整解码通过 | 生产当前只验证了恢复 continuous 后的短窗口；部署后一段 record_mode 变更导致约 8 分钟无目标录像（见 KJ-R37-006） |
| 相机页看不清“这路录像到底是不是最高画质” | 只有画质下拉（主码流最高/次高/流畅/自动），录像/预览含义混在一起 | 相机页展开镜头：录像画质行（`录像：最高原始已验证 / 原始源（最高未验证）/ 未达最高 / 未录制` + 实际 分辨率·编码·fps·kbps）+「画质说明」弹窗（请求档位、实际媒体、取流来源、原因）；RTSP 相机可直达编辑地址 | v0.36.46 生产 AFTER 截图 | `cameras-quality`、`quality-modal`（桌面/390/320）；三路录像镜头显示 `录像：最高原始已验证 2560×1440 · HEVC · 15 fps · 679 kbps` 等 | RTSP/未知型号只能标“原始源（最高未验证）”，无法证明设备最高档 |
| 设置页 24 小时存储只有总数，看不出每路/覆盖/缺口/码率 | 只有整文件字节总和 + 每路字节 | 设置→录像与存储：「过去 24 小时已闭合录像」整文件字节 + 窗口内估计 + 统计失败状态；每镜头卡：模式/画质徽标/媒体/24h 已闭合字节/有效覆盖/缺口/平均码率/在写段/画质分布/到相机页链接 | v0.36.46 生产 AFTER 截图 | `settings-storage`（桌面/390/320）+ LAB 102 项 UI 检查；生产 stats_error=null、bytes_24h 4,717,479,571 / count 865 / estimate 4,716,367,347 | 24h 窗口天然混着升级前低画质段（说明中已写明）；容量按实测码率估算，非完整新配置 24 小时 |

**一句话结论**：用户现在打开 设置→录像与存储 或 相机页，就能看到每路录像的真实分辨率/编码/fps/码率、24h 实际字节/有效覆盖/缺口/在写段，以及“最高原始已验证 / 未验证 / 未达最高”的明确状态；三路录像已回到设备最高原生画质 2560×1440 HEVC。

## 三、开发与发布

| 项 | 内容 |
|---|---|
| 变更 | 16 个文件，+1050 / −60（代码 13 文件 + 文档 3） |
| 提交 | `fe14c8e` `feat(recording): highest native quality source selection, per-lens quality state and explainable 24h storage stats (Round 37)` |
| CI | `50012613415` 成功（build/vet/全部 go test/race/JS/编码/凭据/漏洞扫描） |
| Release | `50012620425` 成功；5 资产：镜像 tar 216,836,608 B（sha256 `74c93901…1b34`）、`kanjiad-linux-amd64` 21,311,248 B（sha256 `57565e7d…ff80`）、manifest 620 B、两个 .sha256 |
| 镜像内二进制 | `33a3c3707fbc260776679049cfd4a096d69b70c7af579cc2912e32ec8af1ec88`（与生产实测一致） |
| 部署 | 部署前一致性备份 `kanjia-20261217-164710.db`（SQLite 完整性 ok）；`deploy_guard pre/post` 0 失败；生产 healthy、restarts=0、业务计数未变（5 相机 / 3 人 / 16 脸 / 3 标签）、录像持续推进 |

### 关键实现

1. **取流档位**：`internal/runtime/runtime.go` `startCamera` 改为按镜头计算质量计划（`cameraQualityPlan`）：有录像镜头的设备优先请求最高档（MISS：`MaxQualityForModel` 给出 3 及 2560×1440 基准；MIoT：按通道传 `qualities []uint8` + 0 终止符）；仅预览/未录像镜头才按预览档位；不再用“所有镜头最小 quality”。
2. **MISS 映射**：`internal/xiaomi/proto/miss/client.go` 增加 `MaxQualityForModel`（`chuangmi.camera.039a01`、`isa.camera.hlmax` → `"3"`，Verified，2560×1440；C200/C300/C300v2 → `"3"`；未知型号 → `"2"`，Verified=false）；`StartMedia` 对显式 `"3"` 直通；Dafang/Xiaofang 仍用 0/1 语义。
3. **每镜头画质状态**：新增 `internal/runtime/record_quality.go`（`RecordQualityState`：off / starting / native_unverified / verified_max / not_max + 请求档位、实际编码/宽高/fps/kbps、取流来源、原因、最近观察时间），经 `/api/cameras` 的 `record_quality` 暴露给前端。
4. **录像元数据**：`internal/recorder/recorder.go` 的 `RecorderStats` 增加 `codec / width / height / fps / video_kbps / audio_kbps`（闭合段与在写段都有）。
5. **可信存储统计**：`internal/httpapi/storage.go` 新增 `bytes_24h_estimate`（跨窗口段按时长分摊）、`stats_error`（查询失败与 0 区分）、每镜头 `coverage_ms_24h`（与窗口相交区间合并后裁剪）、`gap_ms_24h`、`bitrate_kbps`、`mode`、`recording`、`unknown`、`open`（在写段单独字段，不计入已闭合 24h）、`distribution`（按 codec+分辨率分桶）、`quality`（复用 record_quality）。
6. **前端**：`cameras.js` 每镜头画质行 + 画质说明弹窗（RTSP 相机显示“编辑 RTSP 地址”入口）；`settings.js` 24h 已闭合卡 + 每镜头存储卡 + 统计失败提示；`lensstate.js` 导出 `RECORD_QUALITY_LABEL` / `recordQualityLabel`。

## 四、验证证据

### 4.1 单元测试与门禁

- 新增 `internal/runtime/record_quality_test.go`：`TestEvaluateRecordQualityStates`、`TestMiotChannelQualitiesRecordingPriority`、`TestCameraQualityPlan`
- 新增 `internal/httpapi/storage_coverage_test.go`：`TestUnionIntervals`、`TestStorageSummaryCoverageAndEstimate`
- Docker `golang:1.26-bookworm`：`go build ./... && go vet ./... && go test -p 2 -count=1 ./...` 全部通过（httpapi 22.573s、runtime 11.007s、recorder 0.374s、store 6.883s、hub 9.867s）
- race：recorder 1.367s、runtime 28.240s、httpapi 81.716s、config 1.039s、store 117.083s、ai 1.097s，无 DATA RACE
- `check_js_syntax.py` 23 文件 0 问题；`check_encoding.py` 867 文件 0 问题；`check_secrets.py --staged` 无发现

### 4.2 LAB UI harness（真实前端 + mock API）

`runs/r37/ui_harness.py` → **102/102 通过**：设置页 24h 已闭合卡（整文件字节/窗口估计/`统计失败`）、每镜头卡（模式/画质徽标/媒体/覆盖/缺口/码率/在写段/分布/到相机页链接）、相机页画质行（verified_max 2560×1440 HEVC / not_max 640×360 / RTSP 未验证 1920×1080 / off 未录制）、画质弹窗内容与 RTSP 编辑入口、5 秒刷新、策略编辑器回归、1440/390/320 无横向溢出。

### 4.3 LAB 真实 RTSP 媒体（kanjia:r37lab）

- 源：高 1920×1080 ~3 Mbps H.264/AAC；低 640×360 ~200 kbps H.264/AAC；两路合成 RTSP 摄像头 A/B，录像模式 continuous、检测关闭。
- 结果 **36/36 通过**（`runs/r37/lab-quality.json`）：
  - A/B 录像直接拷贝：记录统计 3030 / 196 kbps；ffprobe 段为 h264 1920×1080 + opus / h264 640×360 + opus，解码 rc=0；段内视频码率 2994.5 / 200.0 kbps vs 源 3052.2 / 203.5 kbps（原样封装，无重编码）
  - 预览转码 `/media/<id>?codec=h264&h=480` 返回 200 后，**下一段录像仍是 1920×1080**；把镜头 quality 改为 1 仍录 1920×1080（录像档位与预览档位解耦）
  - 存储 API：无 stats_error，`bytes_24h > 0`，`estimate > 0 且 <= bytes_24h`，A 路覆盖 > 0、码率 > 1000、`recording`、`quality=native_unverified 1920×1080`、分布桶 1920×1080 h264、在写段 bytes/frames > 0；B 路覆盖 > 0、码率 50–600
  - 相机源切换 high→low（PATCH 200，守护进程重启+重新登录）后观察到 640×360，旧的 1920×1080 段保持不变；切回 high 后恢复 1920×1080
  - 恢复 record=false

### 4.4 生产验收

**部署前（v0.36.45）**：`probe-prod.json` 记录 24h 总量 4.65 GB、869 段；三路录像 ~150 kbps、640×360/864×480；`db-history.json` 记录 12-07 起逐日分辨率/字节变化。

**部署后**：
- 08:48:14Z 启动 v0.36.46，`guard post` 0 失败：版本/镜像内二进制匹配、业务计数不变、录像推进。
- 08:49:08.525Z 出现一次**非本轮脚本发起**的 `settings.update`（audit id 2800）：`record_mode` continuous→ai_targets（见 KJ-R37-006）。08:57:00Z 用管理员接口恢复 `record_mode=continuous`（200，restart_needed），08:57:16Z 验证 3 路录像镜头重新打开：2560×1440 HEVC、fps 15–20、video_kbps 505–689、`record_quality=verified_max`、requested `3`、source miss。
- 新闭合段（09:02–09:07Z）：16503 室内 19,903,346 B；16504 院子#2 28,486,595 B；16505 院子#1 27,901,354 B；16506 室内 20,943,171 B；16507 院子#2 27,601,030 B。ffprobe：HEVC Main 2560×1440，avg_frame_rate ~15.0（院子）/ ~20.0（室内），video bit_rate 478,885–700,386，Opus 48000 mono，format duration 303–308 s，format bit_rate 524,645–743,670，解码无错。
- 存储 API：`stats_error=null`，`bytes_24h=4,717,479,571`，`count_24h=865`，`bytes_24h_estimate=4,716,367,347`，`bytes_per_day=6,866,322,442`，`days_left=129.85`，`alerts_open=[]`。
- 容量估算（**估计，非完整新配置 24 小时**）：按新段实测，室内约 20 MB/300 s → ~5.9 GB/天，院子两路约 28 MB/300 s → ~8.0–8.1 GB/天，三路合计约 22 GB/天；10 天保留约 220 GB，当前磁盘剩余约 828 GB，空间充足（原生 VBR 昼夜波动，仅作范围参考）。

**状态**：`CODE_FIXED`（KJ-R37-001..004）、`LAB_VERIFIED`（单元 + 真实 RTSP 36/36 + UI 102/102）、`RELEASED`（v0.36.46）、`DEPLOYED`、`PROD_VERIFIED`（三路 2560×1440 HEVC verified_max，闭合段 ffprobe+解码通过）、`OBSERVING`（KJ-R37-006 部署后 record_mode 变更）。

**未完成 / 限制**：
- 未做完整“新配置 24 小时”实测（自然时间未到），当前 24h 数据仍混合升级前低画质段；报告中的日写入/保留天数为短窗口估算。
- 生产当前验证窗口是恢复 continuous 后的短窗口；没有在 AI 目标/运动模式下逐类验证（本轮未改这些模式）。
- RTSP 与未知型号设备只能标记“原始源（最高未验证）”，无法证明设备最高档；本轮生产 3 路录像镜头均为 MISS 且型号在已验证表内。
- 预录缓存在高码率下是否够用（KJ-R37-005）本轮只在 LAB 低码率（~3 Mbps 源、无 AI）下验证，生产 AI 目标模式高码率长 GOP 场景未单独压测。

## 五、生产巡检发现与处置

- **KJ-R37-006（P1，OBSERVING）**：部署后 4 秒（08:49:08.525Z）一条 `settings.update`（audit id 2800，actor admin）把 `record_mode` 从 continuous 改成 ai_targets；本轮所有脚本均为只读（`probe_after.py`/`probe.py` 仅 GET，`deploy_guard.py` 不调 HTTP API，`shots.py` 无 PUT，`settings.js` 改动仅展示层）。变更来源会话未能确认（审计 IP 与 NAT 后本机登录记录相同，无法区分）。影响：08:49:09–08:57:16Z 约 8 分钟内三路录像处于 ai_targets 且无目标，无连续录像写入。处置：08:57:00Z 恢复 continuous 并验证 2560×1440 写入；后续观察是否再次出现。
- **KJ-R37-005（P2，PARTIAL/OBSERVING）**：高码率（原生 2560×1440、~0.5–0.7 Mbps 实际视频码率，远低于 8 Mbps 上限）下预录缓存 16 MiB 未出现短缺；更高码率/长 GOP 场景未验证。
- 26 个 root 所有的数据库备份未动；生产只保留 v0.36.46（运行）与 v0.36.45（回滚）；旧镜像 v0.36.44 与 /tmp 上传包已清理。
- 部署后 `alerts_open=[]`，无新增告警。

## 六、清理与交付

**本地**：删除 `runs/r37/{lab,media,release46,shots-before,shots-after,lab-ui,review,_chk*,__pycache__}`、`runs/r36`、`docs/audits/round-36`（上一轮报告与 ZIP 已按规则本地清除，R36 截图隐私修正件在 `PRIVACY-CORRECTIONS-ROUND-37.zip`）；删除容器 kj-nvr/kj-pub1-3/kj-rtsp、网络 kj-lab、镜像 `kanjia:r37lab`（4233bec0…，810 MB）。`runs/r37` 剩余约 0.4 MB。

**生产**：删除旧镜像 `kanjia:v0.36.44`（2600ec51…）与 `/tmp/kanjia-image-v0.36.46.tar`（216,836,608 B）；保留 v0.36.46 运行镜像、v0.36.45 回滚镜像、26 个 DB 备份、全部真实数据与配置。

**云端**：删除 6 个旧的非保护 artifacts（49992079045/49988638783/49988645344，663,932,389 B）；剩余 12 个 artifacts（1,330,405,605 B）= R37 两 run 的 4 个 + 8 个受保护历史 artifacts（49805194114/49805185360/49791043312/49791035629）；Release 资产未动。

**隐私修正**：`PRIVACY-CORRECTIONS-ROUND-37.zip`（8,114,673 B，107 个条目 = 102 张生产截图 + 2 个 flow JSON + README + corrections-index.json + SHA256SUMS）逐图修正 Round 36 UI ZIP 的残留泄露：ops-media 桌面图真实镜头 ID（5 行）、desktop/tablet 顶栏账号 chip、ops-audit 操作者列（桌面与 m390）、ops-disks 磁盘型号列、flow JSON 真实镜头 ID；原 R36 ZIP 未改动（已随 round-36 目录本地清除）。R37 自己的截图脚本已加 `#who → 账号`、别名与不透明遮挡，AFTER 复核无泄露。

**交付物（docs/audits/round-37/，8 个文件）**：
- `ROUND-37-REPORT.md`（本文件）
- `AUDIT-ROUND-37.md`
- `UI-UX-ROUND-37.md`
- `GITHUB-REVIEW-ROUND-37.md`
- `recording-quality-round-37.json`
- `KANJIA-UI-ROUND-37-v0.36.46.zip`（132 PNG：BEFORE 51 + AFTER 63 + LAB 18）
- `CODE-REVIEW-PACK-ROUND-37.zip`
- `PRIVACY-CORRECTIONS-ROUND-37.zip`
