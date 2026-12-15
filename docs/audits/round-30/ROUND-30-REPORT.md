# Round 30 主报告 · v0.36.37（接管 + WS 原型安全边界）

时间：2026-12-15（Asia/Shanghai）　起点生产：`v0.36.36`（`9d740be`）　终点生产：`v0.36.37`（`2fa4f98`）
仓库：`slowalker-uhi/kanjia`　本机：Windows / Docker Desktop　生产：飞牛 NAS 单机 compose（容器 `kanjia`）

---

## 一、结论

1. **接管对账**：开工时 HEAD = `dd61ad0`（= origin/main，工作区 clean）、生产 `v0.36.36`（`9d740be`，镜像 `sha256:aebf24a7…`，restarts 0）、Release v0.36.36 已公开、CI 全绿。备份 6 份（最新 `kanjia-20261215-143755.db`），盘 144G 已用 / 785G 可用。
2. **发现并修复 KJ-UI-R29-003（P1，安全边界）**：Round 29 的 WebSocket 实时传输原型与 LAB 页在 `v0.36.35`/`v0.36.36` 正式镜像中**没有服务端开关**。实测：`GET /muxlab.html` 200、`GET /assets/js/livews.js` 200；同源 WebSocket `/api/live/ws` 用有效会话 token 首消息认证后返回 `ready` 并成功 `subscribed` 一个镜头。`router.go:216` 注册无 `requireAuth`、无任何 feature gate；`web.go` 的 `//go:embed dist` 服务整棵静态树。→ 已加 `stream.live_ws`（默认 false）：关闭时 `/api/live/ws` 在升级前 404 `live ws is disabled`，`/muxlab.html` 与 `/assets/js/livews.js` 404；打开后进入原型原有流程。提交 `ad1561d`。
3. **发布与部署 v0.36.37**：tag `v0.36.37`（`2fa4f98`）→ release run **49485821211** 三个 job 全 success，publish 自动公开 5 资产（07:14:41Z）；CI `49485652022`（`ad1561d`）与 `49485813567`（`2fa4f98`）success；`deploy_guard pre --backup` 全 PASS（备份 `kanjia-20261215-151159.db`）→ 远端 sha256 严格比对 → `docker load` → `.env KANJIA_TAG=v0.36.37` → `docker compose up -d --no-build` → `deploy_guard post` 全 PASS（版本 `v0.36.37 (2fa4f98)`、restarts 0、计数 5/3/15/3 保持、3 路录像在写、运行二进制 sha `afeabd01…` 与发布资产一致、无新 ERROR）。
4. **生产复验**：`/muxlab.html` 404、`/assets/js/livews.js` 404、`/api/live/ws` 404 `{"error":"live ws is disabled"}`；实时墙默认 6 路仍 **4 路直播**（indoor 864×480、yard#1/#2 640×360、前台异网 848×480，`readyState=4`、`currentTime` 递增），两台断电相机显示「离线 / 相机离线，取不到画面」。`v0.36.36` 的离线不占预算行为保持。
5. **本轮到点交付的部分**：W0 接管完成；W1 第 5.1 节（实际启用边界）完成并修复；W1 其余（协议安全加固 / 真实实时页接入 / 5.5 预算自动恢复边界）、W2（B 帧静默无 AI、事件连续性、真实素材与资源）、W3（`.37` 逐镜头覆盖、`.35+143755` 隔离恢复、最终候选 Integration）、W4（真实 `.37` 生产截图 ZIP、生产/云端 `.37` 后完整清理）**NOT_RUN**，见第五节。

---

## 二、本轮动作

| 项 | 结果 |
|---|---|
| 接管对账 | git clean / HEAD=origin/main=dd61ad0；CI 49481939664 success；Release v0.36.36；生产 v0.36.36 restarts 0；镜像 .36/.35/.32/.30；6 DB 备份；`runs/r30/session-checkpoint.md` 已建 |
| WS 启用边界实测 | .36：`/muxlab.html` 200、`/assets/js/livews.js` 200、`/api/live/ws` 首消息 auth→ready→subscribed（同源、有效 token） |
| 代码修复 | `internal/config/config.go` Stream 新增 `LiveWS bool yaml:"live_ws"`（默认 false）；`handlers_live_ws.go` 升级前 gate；`router.go` 静态 gate `/muxlab.html`、`/assets/js/livews.js`；`router_test.go` 加 `newHarnessCfg`；新增 `handlers_live_ws_gate_test.go`（关闭 404 / 打开 200 且过 gate）；README 支持矩阵与 runbook 说明 |
| 测试 | `go test ./internal/config ./internal/httpapi` 通过（17.853 s，golang:1.26-bookworm）；`check_encoding` 858/0；`check_secrets --staged` 0 |
| 发布 | tag v0.36.37（2fa4f98）；release 49485821211 全绿自动公开；资产：`kanjia-image-v0.36.37.tar` 216,758,784 B sha256 `f6275e28…abf45`、`kanjiad-linux-amd64` 21,094,064 B sha256 `00ec3e35…7cb2d`、两个 `.sha256`、manifest（runner image `sha256:0923c255…f1ec`，in-image binary `afeabd01…0938d`，export 65 s） |
| 部署 | 远端 sha 一致；容器 image `sha256:b9e149b0…7324` restarts 0；post guard 全 PASS |
| 生产复验 | 三处 404；实时墙 4 路直播 + 2 离线；health：4f83/14e5/452e online running stalled false，5737/27cb online false stalled true |
| 本地清理 | 删除 `runs/r30/release`（v0.36.36 下载）与 `runs/r30/release37`（v0.36.37 下载），共约 475 MB（Release 资产可重新下载）；`runs/` 744,698,647 B |

---

## 三、证据

- `evidence/ws-gate-prod.json`：.36 与 .37 的 `/muxlab.html`、`/assets/js/livews.js`、`/api/live/ws` 实测对比。
- `evidence/livewall-v0.36.37.json`：v0.36.37 默认 6 路实时墙 9 个采样（5 s 间隔，t=5…45 s），镜头已别名；4 路直播（约 t≥10 s）、2 路离线。
- 部署与验收：`deploy_guard pre/post` 输出（本轮本地日志，未入库）；发布 run 49485821211、CI 49485652022 / 49485813567。

---

## 四、边界与未验证

- `stream.live_ws` 只控制是否允许建立 WS 媒体消费者；打开后的协议安全（Origin 空值策略、首消息认证并发上限、镜头权限、lease 与用户/会话绑定、字节级内存上限、写 deadline、代次/竞态）**尚未加固与验证**，因此生产保持默认关闭。
- 预算热修复（KJ-UI-R29-002）按 `cam.id` 的 `stalled` 过滤：同设备双镜头一坏一好、冷源无消费者、状态过期等边界的自动恢复**未验证**（见 5.5）。
- .36/.37 的逐镜头覆盖未跑（需 kjcover 新窗口）；`.35+143755` 隔离恢复未跑；9d740be/2fa4f98 的 Integration 未跑。
- 最新真实生产截图（桌面/平板/手机/320 全页面 ZIP）未采；`docs/audits/round-29` 的 ZIP 仍是 R28 副本。

---

## 五、NOT_RUN 清单（Round 30）

| 项 | 状态 |
|---|---|
| W1 §5.2 WS 协议安全加固与测试（权限/lease/字节预算/写 deadline/竞态/并发上限） | NOT_RUN |
| W1 §5.3 WS 接入真实 `#/live`（复用 pool/MSE、HTTP 4 路回退） | NOT_RUN |
| W1 §5.4 性能/故障验收（真实页面 0/4/6、SSE 事件、音频、慢流、离页/隐藏/多 tab） | NOT_RUN |
| W1 §5.5 预算自动恢复边界（同设备多镜头、冷源、过期、重连、公平） | NOT_RUN |
| W2 §6.1 B 帧 H.264 offers=0 根因定位与修复（KJ-AI-R29-002） | NOT_RUN |
| W2 §6.2 normal→floor→normal 匿名事件连续性（KJ-AI-R29-001） | NOT_RUN |
| W2 §6.3 真实合法动态素材/独立标注/A-B/资源/run.ais 回归 | NOT_RUN |
| W3 §7.1 `.37` 逐镜头覆盖、同窗在线/媒体/录像/告警 | NOT_RUN |
| W3 §7.2 `.35+143755` 最小隔离恢复 | NOT_RUN |
| W3 §7.3 最终候选 Integration（含 WS/B 帧/事件） | NOT_RUN |
| W4 §8.2 真实 `.37` 生产截图 ZIP（桌面/平板/手机/320） | NOT_RUN |
| W4 §8.3 生产/云端 `.36/.37` 后完整清理复验 | PARTIAL（仅删本地可重下载的发布归档） |