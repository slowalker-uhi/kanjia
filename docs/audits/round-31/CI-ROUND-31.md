# CI / 发布 / 部署 · Round 31

版本：`v0.36.37` → `v0.36.38`（`dd4e006`）→ `v0.36.39`（`f4c0982`）；后续提交 `f782b45`（B 帧探针/覆盖证据）、`8b2fd74`（decode keyframe gate 竞态修复，未发布）　时间：2026-12-15 / 2026-12-16（Asia/Shanghai）

## 一、CI（push 到 main）

| run | workflow | head | 结果 | 说明 |
|---|---|---|---|---|
| 49492726032 | ci | deb83a3 | **success** | 每镜头媒体状态代码 |
| 49492784988 | ci | dd4e006 | **success** | v0.36.38 发布文档 + AGENTS 产品交付规则 |
| 49494253041 | ci | f4c0982 | **success** | 启动态/两段预算修复 + v0.36.39 文档 |
| 49496616736 | ci | be30018 | **success** | round-31 文档/证据 |
| 49502616923 | ci | f782b45 | **success** | B 帧探针测试 + 覆盖/B 帧证据 |
| 49691410485 | ci | 8b2fd74 | **success**（test + docker 两个 job） | `fix(decode): arm the keyframe gate before Start; re-arm on ffmpeg restart (KJ-AI-R29-002)` |

本地：`go test ./internal/hub` 通过；`go build ./...` 通过；`go vet ./internal/decode/` 通过；`node --test scripts/testing/lensstate_test.mjs` 25 项通过；`check_js_syntax` 22/0；`check_encoding` 868/0；`check_secrets --staged` 0；golang 容器 `go test ./internal/decode ./internal/media ./internal/source/rtspsource` 通过；kanjia:v0.36.38 镜像内 decode 测试（含 ffmpeg）全部 PASS（TestExtractorDecodesH264/HEVC、TestFreshExtractorWaitsForKeyframe、TestWriteSkipsToTheNextKeyframe、TestRearmDropsQueuedFramesAndWaitsForKeyframe 等）。

## 二、Integration（workflow_dispatch）

- run **49683831984**，workflow `integration`，event `workflow_dispatch`，head `f782b4529a27958db7fcffb1ae911e2034c22ae4`，2026-12-16T00:29:24Z → 00:33:46Z，**success**（job `wall` 4m18s）。
- 产物 `integration-wall`（7 天保留）已下载到 `runs/r31/integration/`：`wall-1/2/4/9/16.json`、`wall-6.json`、`lab-lenses.json`、`page-smoke.json`；摘要见 `evidence/integration-round-31.json`。
- 6 个逻辑镜头（2 个合成发布源；4 路 record、2 路 view-only）：布局 6 时 4 路 `readyState=4` 播放（frames 395–439）＋ 2 路「等待资源」；同页 API 8 次采样 2.4–5.5 ms、0 超时；`page-smoke` 7 个路由全部有业务锚点、0 JS 错误；布局 1/2/4/9/16 扫描全部满足 `--expect 1`（9/16 时 4 播放 + 2 等待）。
- 说明：这是本地合成媒体实验室（mediamtx + ffmpeg 发布器 + 临时 kanjia 容器），不连接生产 NAS 或真实摄像头；覆盖本轮实时墙/预算/状态路径，不代表真实 AI 或 WS 路径。

## 三、发布

- v0.36.38：tag `v0.36.38`（`dd4e006`），release run **49492791396** 三 job success，published 2026-12-15T08:01:17Z；5 资产（tar 216,760,832 B sha `a77b65b3…`，in-image binary `2693dba8…`）。
- v0.36.39：tag `v0.36.39`（`f4c0982`），release run **49494268065** 三 job success，published 2026-12-15T08:09:58Z；5 资产（tar 216,760,832 B sha `f9335ff6…`，bin 21,098,160 B sha `66aba687…`，in-image binary `75a09d06…`）。
- `8b2fd74`（decode 竞态修复）**未发布**：LAB 端到端 B 帧真模型回归仍受 ffmpeg `-fflags nobuffer` 在 B 帧流上首帧延迟/0 帧影响（KJ-AI-R29-002 根因部分），按规范不强行发版。

## 四、部署

- v0.36.38：`deploy_guard pre --backup`（备份 `kanjia-20261215-160300.db`）→ 远端 sha 比对 → `docker load` → `.env KANJIA_TAG=v0.36.38` → `compose up -d --no-build` → `post` 全 PASS；容器镜像 `sha256:32473449…`。
- v0.36.39：`pre --backup`（备份 `kanjia-20261215-161302.db`）→ 远端 sha256 严格比对 `f9335ff6…` → `docker load` → `.env KANJIA_TAG=v0.36.39` → `compose up -d --no-build` → `post` 全 PASS（版本 `v0.36.39 (f4c0982)`、restarts 0、计数保持、3 路录像在写、二进制 sha `75a09d06…` 匹配、无新 ERROR）；容器镜像 `sha256:ab1965cebaa7bf866079a7be306259661954e6e09476add98c72ebb6e2aa02c7`。
- 注：第一次 v0.36.39 部署调用被中断（仅上传到 116 MB），核对生产仍为 v0.36.38 后重传并完成，无重复部署副作用。
- 2026-12-16 08:26+08 只读巡检：容器 `kanjia` running（healthy），`v0.36.39 (f4c0982)`，uptime 38483 s，Restarts=1（2026-12-15T21:47:22+08 planned scheduled refresh，gap 1 s），`.Image=sha256:ab1965ce…`；`/api/health` ok；镜像 `.39/.38/.37/.36/.35/.32/.30` 均在；CPU 31.9%、内存 1.095 GiB/15.35 GiB；`/vol5/1000` 932G total / 129G used / 800G avail；备份 9 份 DB + env-*.bak + index.json。

## 五、生产复验（v0.36.39）

- 实时墙默认 6 路：4 路直播（indoor 864×480、yard#1/#2 640×360、前台异网 848×480），2 台断电相机「媒体不可用 / 这一路没有画面」；`/api/system/info.live`：`lens_last_frame_ms` 覆盖 4 个有画面的镜头，2 台断电 `stalled=true frames=0`。
- 概览：3 路「在线」+ 2 路「离线」，「媒体在线 3/5」；相机页 2 台断电相机「媒体不可用」。见 `live-product-round-31.json`。
- 2026-12-16 补充生产截图 35 张（`runs/r31/shots-extra/`，全 overflow=0、0 JS 错误、版本 v0.36.39）：13 个设置分区、事件列表/详情、回放、运维、多镜头、单镜头实时（桌面 1440×900）；实时/概览/相机/事件/回放/运维/设置（平板 1024×768）；概览/相机/事件/回放/设置/运维/多镜头/更多面板/实时（手机 390×844）。

## 六、回滚与恢复

- 当前直接回滚目标 `v0.36.38`（镜像 `sha256:32473449…` 保留），更早 `.37/.36/.35/.32/.30` 保留；备份 9 份 DB（最新 `kanjia-20261215-161302.db`）。
- 隔离恢复 `v0.36.38 + kanjia-20261215-161302.db`：**PASS**（`evidence/restore-evidence-38.json`）——release tar sha256 校验、`--internal` 网络（容器内 curl 外网 rc=7、无默认路由；relay 可出站）、health 200@1131 ms、version `v0.36.38 (dd4e006)`、admin 登录成功、DB 计数不变、无迁移、0 ERROR、`page_smoke` 7 路由全 ok；容器与网络已清理。
