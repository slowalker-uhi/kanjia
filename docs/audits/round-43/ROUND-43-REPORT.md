# Round 43 报告：CW500 双摄米家 App 无法同时观看（MISS 双镜头单会话）

**轮次**：Round 43　**日期**：2026-12-18（UTC+8）
**交付版本**：v0.36.55（commit `942fb9d7df920bb56a42e90c734ae89367dde51d`）
**CI**：`50278650454`（ci，success）　**Release**：`50278656482`（success，2026-12-18T10:45:46Z 发布，非草稿非预发布，5 个资产）
**生产镜像**：`sha256:798cf09ca0db1059704d750c45c645f8d2ab0ca9bd29c77aa355e9243cc89fd9`，健康，restarts=0，启动于 2026-12-18T10:48:45.670028911Z
**回滚**：v0.36.54（`sha256:6dba4631d1435421092bc14fbf93a8f4caad02011c97df2bd35652a5c4590621`）保留
**部署前备份**：`kanjia-20261218-184713.db`（digest `1234a99b3e0f320e`）

## 一、用户成果

| 用户问题 | 旧行为（v0.36.54） | 新行为（v0.36.55） | 页面/入口 | 验证 |
|---|---|---|---|---|
| 米家 App 看 CW500 双摄提示“设备超过最大同时连接数量”，黑屏 | 双镜头摄像机每个镜头各开一条 CS2/P2P 会话（2 条），占满设备仅有的 2 个客户端槽位，米家 App 连不上 | 两个镜头共用一条 P2P 会话：一次 `videoStart` 同时请求 `videoquality` 与 `videoquality2`，按数据包标志位 `0x1400000` 拆分镜头，音频同时投递两路；设备只占 1 个槽位 | 无新 UI（后端修复）；相机列表/实时/事件/短片均沿用原入口 | 生产日志只剩一条 `miss: connected lens=…#1+#2 … shared=true`；两路都在解码、运动检测、AI 推理、生成事件与短片；米家 App 可观看需用户侧确认（见“仍有限制”） |

**仍有限制 / 待用户确认**

- 本机没有米家 App 客户端，**米家 App 实际打开观看**未由本机直接验证；证据是设备客户端槽位从 2/2 降到 1/2（这是“超过最大同时连接数量”的直接原因，参考 go2rtc #2105 与 micam 共享会话修复）。请用户在米家 App 打开该摄像机确认。
- 仅双镜头（channels≥2）走共享会话；单镜头（channels=1）与 3 路未启用录像的自动摄像头保持原行为。
- 通道 ≥3 的假设设备仍按每镜头一条会话（当前无此型号）。

## 二、根因

- `internal/source/misssource` 的 `Run()` 按 `Channels` 逐镜头调用 `runLens(ctx, ch)`，每个 `lensOnce` 各自 `miss.NewClient(raw)` + `StartMedia(ch, quality, audio)` 建立一条独立会话。
- 生产 `yard` 相机为 `isa.camera.hlmax`（CW500 双摄），`channels=2`、两个镜头都开启录像/检测：部署前日志 16:17:29–30 出现两条 `miss: connected`（`#2 via cs2+tcp`、`#1 via cs2+p2p`），恰好占满该机 2 个客户端槽位。
- 米家 App 再连时设备返回“设备超过最大同时连接数量”，表现为黑屏。

## 三、修复（v0.36.55）

- `internal/xiaomi/proto/miss/client.go`：`StartMedia` 新增 `case "both"`，请求体 `{"videoquality":Q,"videoquality2":Q,"enableaudio":a}`；新增 `Lens2Flag = 0x1400000` 与 `LensOf(pkt)`（按标志位区分 1/2 号镜头）。
- `internal/source/misssource/misssource.go`：`Channels>=2` 时 `go runShared(ctx)`，一次拨号、一次 `StartMedia("both")`、注册云台电机、读取数据包；`sharedLenses(prefix, pkt)` 对视频包按 `LensOf` 映射到 `prefix#1`/`prefix#2`，音频包同时投递两路，其他包忽略；通道 ≥3 仍逐镜头 `runLens`。连接日志为 `lens=<prefix>#1+#2 … shared=true`。
- 测试：`internal/xiaomi/proto/miss/client_test.go`（4 个：both 请求体、单通道请求不变、`LensOf` 标志位、读包携带 Flags）与 `internal/source/misssource/misssource_test.go`（2 个：共享分流按标志位且音频两路、共享分发两路）。
- 文档：CHANGELOG、`docs/release-notes-v0.36.55.md`、`docs/migration.md`、`docs/design-notes.md`、`docs/roadmap.md`、`docs/ui-feature-map.md` 同步为单会话行为。

## 四、验证

| 项 | 结果 |
|---|---|
| Go 门禁（docker golang:1.26-bookworm） | gofmt 改动目录干净；build/vet OK；`go test -p 2 -count=1 ./...` 全 OK；`-race` miss/misssource/runtime OK；`runs/r43/gate.log` GATE_DONE |
| JS / 编码 / 凭据 | `check_js_syntax.py` 23 文件 0 问题；`check_encoding.py` 896 文件 0 问题；`check_secrets.py --staged` 10 项 0 发现 |
| 部署守卫 pre | 0 FAIL（13 PASS）：备份、库完整性、存储、磁盘、上一镜像、业务计数 |
| 部署守卫 post | 0 FAIL（25 PASS）：版本 v0.36.55、二进制与发布一致、3 个 AI 镜头 PASS_IDLE 预缓冲 11.1–11.3s、短片队列/文件清点、6 镜头管道心跳、无新增 ERROR |
| 生产会话日志 | 18:48:47.476+08 一条 `miss: connected lens=…#1+#2 … shared=true dial_ms=389`；单镜头 indoor 仍一条；其余 3 路 sd 各一条 |
| 双镜头管道 | 部署后 ~90s：yard#1/#2 各约 3290 帧，HEVC 2560×1440，15.14/14.92 fps，motion_runs 109，ai_runs 8/16，events 1/1，clips 1/1 |
| 新事件短片 | 18571/18572（yard#1/#2 motion）clip_state=ready、raw_status=none；indoor 18567/18569/18570 motion ready、18568 person ready+raw full |
| 生产截图 | AFTER 18 张（v0.36.55）+ 3 个视口事件短片播放流程，overflow 0；BEFORE 参考 18 张（v0.36.54，来自 Round 42 UI ZIP） |
| 生产配置 | 未改动：`ai_targets`（person/vehicle/pet，pre 5s、post 10s、fallback true）、segment_sec 300、retain 10/30、ai_fps 2、event_clip_enabled true(5/10)、5 相机/6 镜头/3 录像镜头 |

## 五、清理附录

- 本地：删除上一轮 `docs/audits/round-42` 5 个入库文档 + 2 个被忽略 ZIP（6,865,444 B）；删除 `runs/r42`（474,308 B）；删除本轮重产物 release55 238,485,221 B、review、shots-before/after（共 242,064,577 B）；本轮交付 7 个文件；`runs/` 清理后 290,356 B。
- 生产：删除 `kanjia:v0.36.53`（572MB）与 `/tmp/kanjia-image-v0.36.55.tar`（216,927,232 B）及校验文件；保留运行中 v0.36.55 与回滚 v0.36.54；20 个数据库备份、磁盘 850G 可用（9%）。
- 云端：删除 Round 42 的 6 个 Actions 产物（runs 50252749105 / 50252798653 / 50261727128，共 664,547,558 B）；保留 8 个受保护历史产物 + 4 个 Round 43 产物（12 个，1,330,756,747 B）；Release 资产未动。
- 清单：`runs/r43/cleanup-manifest.json`，并并入证据 JSON 的 `cleanup_manifest`。

## 六、交付物（docs/audits/round-43/，7 个）

1. `ROUND-43-REPORT.md`（本文件）
2. `AUDIT-ROUND-43.md`（登记册）
3. `UI-UX-ROUND-43.md`
4. `GITHUB-REVIEW-ROUND-43.md`
5. `miss-shared-session-round-43.json`（脱敏证据）
6. `KANJIA-UI-ROUND-43-v0.36.55.zip`（不入库）
7. `CODE-REVIEW-PACK-ROUND-43.zip`（不入库）
