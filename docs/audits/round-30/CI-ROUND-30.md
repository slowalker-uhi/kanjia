# CI / 发布 / 部署 · Round 30

版本：`v0.36.36`（`9d740be`）→ `v0.36.37`（`2fa4f98`）　时间：2026-12-15（Asia/Shanghai）

---

## 一、CI

| run | workflow | 事件 | head | 结果 | 说明 |
|---|---|---|---|---|---|
| 49485652022 | ci | push main | ad1561d | **success** | WS gate 修复提交 |
| 49485813567 | ci | push main | 2fa4f98 | **success** | v0.36.37 发布文档提交 |
| 49481939664 | ci | push main | dd61ad0 | success | R29 收尾文档（开工时） |

本地：`go test ./internal/config ./internal/httpapi` 17.853 s 通过（golang:1.26-bookworm）；`check_encoding` 858/0；`check_secrets --staged` 0。

## 二、发布

- tag `v0.36.37` → release run **49485821211**（3 job：linux-amd64 / image / publish）全 success；Release 自动公开，published 2026-12-15T07:14:41Z。
- 5 资产：`kanjia-image-v0.36.37.tar` 216,758,784 B sha256 `f6275e28e4e071051f3204538b785444ef7403e310a592180e5dbd6c473abf45`；`kanjiad-linux-amd64` 21,094,064 B sha256 `00ec3e35d477f3849f907b2126673b29439c3cdeb870fc20d2adeedd1c97cb2d`；两个 `.sha256`；`manifest.json`（commit `2fa4f98`，runner image `sha256:0923c25577d5861d6e68735129a17b932c5980d819ef0f226cd4d90bc605f1ec`，in-image binary `afeabd01fb94884e2d1f3c06ba999d28556e78d52bdab76d4d43a5308580938d`，export 65 s）。
- 发布说明：`docs/release-notes-v0.36.37.md`。

## 三、部署

- `deploy_guard pre --backup` 全 PASS（13 项；备份 `kanjia-20261215-151159.db`）；baseline `runs/r30/deploy-baseline.json`。
- tar 上传 `/tmp/kanjia-release.tar` → 远端 `sha256sum` = `f6275e28…abf45`（216,758,784 B）→ `docker load` → `kanjia v0.36.37 (2fa4f98)` → `.env KANJIA_TAG=v0.36.37` → `docker compose up -d --no-build`。
- 容器 `kanjia` running restarts 0 image `sha256:b9e149b01c63bf0689aa694faa9e7e2705756551347b68cb9c29d362c4b77324`。
- `deploy_guard post --expect-version v0.36.37 --expect-binary-sha afeabd01…` 全 PASS：版本/restart/空库/计数（5/15/3 保持）/3 路录像在写/运行二进制 sha 匹配/无新 ERROR。

## 四、生产复验

- `GET /muxlab.html` 404；`GET /assets/js/livews.js` 404；`GET /api/live/ws` 404 `{"error":"live ws is disabled","code":"not_found"}`；无 token 的 WS 握手被拒（close 1006）。
- 实时墙默认 6 路：4 路直播（indoor 864×480、yard#1/#2 640×360、前台异网 848×480），2 台离线显示「离线 / 相机离线，取不到画面」。见 `evidence/livewall-v0.36.37.json`。
- health：5 相机 6 镜头 3 录 3 不录；4f83/14e5/452e online running stalled false；5737/27cb online false stalled true frames 0 `hub: upstream produced no frames`。

## 五、回滚

- 当前回滚目标 `v0.36.36`（镜像 `sha256:aebf24a7…`，NAS 本地保留），更早 `.35/.32/.30` 保留；备份 6 + 2（143755、151159）。
- `.35+143755` 隔离恢复 NOT_RUN；Integration 在 `9d740be` / `2fa4f98` 上 NOT_RUN。