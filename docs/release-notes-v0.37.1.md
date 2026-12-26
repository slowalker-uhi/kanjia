# v0.37.1 — 按策略待机的相机停止拨号，总览显示中性「按策略待机」

发布日 2026-12-26。版本 `v0.37.1`，commit `64dadc1b24f0b83d8fc66b0f1e70162c12632364`。这一版修复「按策略待机」相机（启用镜头既不录像也不开检测）仍持续拨号重连、刷 WARN 与误报离线告警的问题，并降噪两条高频正常日志；总览与运维媒体健康把这类相机显示为中性「按策略待机」而不是离线故障。不改数据库 schema、配置项与既有接口语义；`GET /api/cameras/health` 只新增一个布尔字段 `policy_idle`。

## 一、本版重点

- 按策略待机的相机不再主动拨号：runtime 只保留按需 opener，观看端打开实时 / RTSP / WHEP 时才建立上游会话，最后一个观看端离开后停止；没有录像或检测订阅者空转，不再每 30 秒重连刷 WARN（KJ-R69-006）。
- 离线告警不误报：`camera_offline` 跳过按策略待机的相机，并自动关闭升级前已存在的告警；为待机相机开启检测或录像会把相机激活为正常连接。
- 日志降噪（只改日志级别，不改行为）：观看端主动断开时 `live: ffmpeg output ... reason=client` 从 WARN 降为 DEBUG（KJ-R71-001）；客户端取消 `/api/system/info` 导致的 `counts ... context canceled` 从 WARN 降为 DEBUG（KJ-R71-003）。真实 ffmpeg 异常与数据库错误仍记 WARN。
- 前端新增中性「按策略待机」状态：概览健康横幅 / KPI / 摄像头清单与设置→运维的媒体健康把这类相机显示为待机（非故障），不再计入离线；`GET /api/cameras/health` 新增 `policy_idle` 字段。

## 二、新增与改进

### 运行时连接策略

- 新增 `internal/runtime/policy_idle.go`：把「按策略待机」判定集中到 `cameraPolicyIdle()`——相机有镜头，且没有任何启用镜头录像或开启了检测管线（运动 / AI，AI 仅在模型已加载时算数）；没有镜头行的相机不算待机，仍按原逻辑报离线。
- 拨号（`startCamera`）、重载（`Reload`）、检测开关（`SetLensDetection`）与离线告警（`checkAlerts`）共用同一判定：待机相机保留按需 opener、不挂 record-grade 订阅者，因此拨号循环与重连 WARN 停止；镜头在待机与活跃之间切换时重建相机；给待机相机开启检测时就地激活。
- 待机判定同时供 `MediaHealth` 使用（`policy_idle` 字段），保证总览显示与运行时行为一致。

### 日志

- `internal/runtime/live.go`：`liveOutputIsWarn()` 在结束原因为 `client`（观看端断开、由本进程杀掉 ffmpeg）时不再打 WARN，改为 DEBUG 保留原细节；其它结束原因与真实错误仍打 WARN。
- `internal/httpapi/handlers_system.go`：`counts` 查询返回 `context.Canceled`（或请求上下文已取消）时记 DEBUG，真实数据库错误仍记 WARN。

### 前端

- `lensstate.js` 新增中性总览状态 `STANDBY`（文案「按策略待机」）：`policy_idle && online !== true` 时命中，观看端连上后回到正常画面分支；`overview.js` 的健康横幅、KPI 与状态条把它们从离线计数里拆出来，写明「按策略待机（非故障）」。
- `settings/ops-maint.js` 的媒体健康页显示中性「按策略待机」徽标，不再把这类相机算作离线。

## 三、修复

| ID | 问题 | 处理 |
| --- | --- | --- |
| KJ-R69-006 | 启用镜头均不录像、不开检测的相机仍被 record-grade 订阅者持续拨号；离线相机每 30 s 重连并刷 `miss: lens disconnected` / `no frames since connect` / `upstream ended ... produced no frames` WARN | 待机相机不再主动拨号，只保留按需 opener；`camera_offline` 跳过并 resolve 待机相机；镜头活跃状态变化时重载或就地激活 |
| KJ-R71-001 | 观看端主动断开时 `live: ffmpeg output lens=L* reason=client err="signal: killed"` 以 WARN 输出 | 仅 `reason=client` 降为 DEBUG；其它结束原因与真实错误仍 WARN |
| KJ-R71-003 | 客户端取消 `/api/system/info` 时 `counts err="store: count: context canceled"` 以 WARN 输出 | `context.Canceled` 降为 DEBUG；真实数据库错误仍 WARN |
| Round 71 | 概览把按策略待机的相机显示成离线故障（`online=false`） | `MediaHealth.PolicyIdle` + 前端中性 `STANDBY`「按策略待机」，离线计数不再包含待机相机 |

## 四、兼容性与升级

- 数据库：无 schema 变更，无数据迁移。
- 接口：`GET /api/cameras/health` 的相机项新增布尔字段 `policy_idle`，只加字段，旧客户端忽略未知字段；其余接口与配置项未变。
- 行为：按策略待机的相机启动后不再拨号，其 `online=false`、`running=false` 属预期；首次打开实时预览时按需建立上游，首帧比已连接相机慢。为待机相机开启录像或检测后会恢复主动连接。
- 回滚：镜像回退到 `kanjia:v0.37.0` 即可，数据目录不用回退。

## 五、已知限制

- 本轮 Integration workflow **NOT RUN**（未跑合成媒体 / 真实米家集成验收）；验证范围为 Go 单测（`internal/runtime`、`internal/httpapi`）、前端 `lensstate_test.mjs`、CI 门禁与生产部署后观察。
- 按需连接的实时预览首帧延迟尚未做量化测量。
- 生产 AFTER 截图与生产界面验收由本轮审计流程另行采集，不在本文件内。
- 已知旧问题沿用（与本次改动无关）：`GET /api/events/{id}` 偶发 404 诊断日志（观察中）。

## 六、下载与验证

| 资产 | 字节 | sha256 |
| --- | --- | --- |
| `kanjiad-linux-amd64` | 22780656 | `a6e9d488d5a1ff6756c4a40d6b07aef84deb7f9d863c3917b671b7ab52b51141` |
| `kanjiad-linux-amd64.sha256` | 86 | — |
| `kanjia-media-core-linux-amd64` | 1026336 | `da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| `kanjia-media-core-linux-amd64.sha256` | 96 | — |
| `kanjia-image-v0.37.1.tar` | 215130624 | `4facbefeab218e70988161f621915ab0c7ebf80a7bd33be97ddd40576765ff23` |
| `kanjia-image-v0.37.1.tar.sha256` | 83 | — |
| `kanjia-image-v0.37.1.manifest.json` | 897 | `fdb999015e80572b1ebd5d6ab474947e5696ade215ffb941fa574c8de5ec53c1` |

验证：`sha256sum -c kanjiad-linux-amd64.sha256`，再运行 `./kanjiad -version`；镜像 `docker load -i kanjia-image-v0.37.1.tar` 后 `docker run --rm kanjia:v0.37.1 -version`。
