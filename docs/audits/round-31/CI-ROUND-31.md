# CI / 发布 / 部署 · Round 31

版本：`v0.36.37` → `v0.36.38`（`dd4e006`）→ `v0.36.39`（`f4c0982`）　时间：2026-12-15（Asia/Shanghai）

## 一、CI

| run | workflow | head | 结果 | 说明 |
|---|---|---|---|---|
| 49492726032 | ci | deb83a3 | **success** | 每镜头媒体状态代码 |
| 49492784988 | ci | dd4e006 | **success** | v0.36.38 发布文档 + AGENTS 产品交付规则 |
| 49494253041 | ci | f4c0982 | **success** | 启动态/两段预算修复 + v0.36.39 文档 |

本地：`go test ./internal/hub` 通过；`go build ./...` 通过；`node --test scripts/testing/lensstate_test.mjs` 25 项通过；`check_js_syntax` 22/0；`check_encoding` 868/0；`check_secrets --staged` 0。

## 二、发布

- v0.36.38：tag `v0.36.38`（`dd4e006`），release run **49492791396** 三 job success，published 2026-12-15T08:01:17Z；5 资产（tar 216,760,832 B sha `a77b65b3…`，in-image binary `2693dba8…`）。
- v0.36.39：tag `v0.36.39`（`f4c0982`），release run **49494268065** 三 job success，published 2026-12-15T08:09:58Z；5 资产（tar 216,760,832 B sha `f9335ff6…`，bin 21,098,160 B sha `66aba687…`，in-image binary `75a09d06…`）。

## 三、部署

- v0.36.38：`deploy_guard pre --backup`（备份 `kanjia-20261215-160300.db`）→ 远端 sha 比对 → `docker load` → `.env KANJIA_TAG=v0.36.38` → `compose up -d --no-build` → `post` 全 PASS；容器镜像 `sha256:32473449…`。
- v0.36.39：`pre --backup`（备份 `kanjia-20261215-161302.db`）→ 远端 sha256 严格比对 `f9335ff6…` → `docker load` → `.env KANJIA_TAG=v0.36.39` → `compose up -d --no-build` → `post` 全 PASS（版本 `v0.36.39 (f4c0982)`、restarts 0、计数保持、3 路录像在写、二进制 sha `75a09d06…` 匹配、无新 ERROR）；容器镜像 `sha256:ab1965cebaa7bf866079a7be306259661954e6e09476add98c72ebb6e2aa02c7`。
- 注：第一次 v0.36.39 部署调用被中断（仅上传到 116 MB），核对生产仍为 v0.36.38 后重传并完成，无重复部署副作用。

## 四、生产复验（v0.36.39）

- 实时墙默认 6 路：4 路直播（indoor 864×480、yard#1/#2 640×360、前台异网 848×480），2 台断电相机「媒体不可用 / 这一路没有画面」；`/api/system/info.live`：`lens_last_frame_ms` 覆盖 4 个有画面的镜头，2 台断电 `stalled=true frames=0`。
- 概览：3 路「在线」+ 2 路「离线」，「媒体在线 3/5」；相机页 2 台断电相机「媒体不可用」。见 `live-product-round-31.json`。

## 五、回滚

- 当前直接回滚目标 `v0.36.38`（镜像 `sha256:32473449…` 保留），更早 `.37/.36/.35/.32/.30` 保留；备份 9 份 DB（最新 `kanjia-20261215-161302.db`）。
- 隔离恢复 `.38+161302` NOT_RUN；Integration 本轮候选 NOT_RUN。