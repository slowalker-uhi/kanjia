# CI 与门禁记录 · Round 33

版本：`v0.36.40`（`6f41fc0`）→ `v0.36.42`（`1a7a8a4`）　时间：2026-12-16（Asia/Shanghai）

---

## 一、本地门禁（最终代码 `1a7a8a4`）

| 检查 | 结果 | 证据 |
|---|---|---|
| `py -3 scripts/check_js_syntax.py` | 23 文件，0 问题 | 本轮复跑输出 |
| `py -3 scripts/check_encoding.py` | 858 文件，0 问题 | 本轮复跑输出 |
| `node --check`（evctx/events/playback/player/router/main） | 通过 | 语法检查已覆盖 |
| `scripts/check_secrets.py --staged` | 通过（pre-commit） | 提交记录 |
| Docker `golang:1.26-bookworm`：`go build ./...`、`go vet ./internal/httpapi/... ./internal/runtime/... ./internal/web/...`、`go test -count=1 ./internal/httpapi/... ./internal/runtime/... ./internal/web/...` | 全部 PASS；`ok kanjia/internal/httpapi 20.398s`、`ok kanjia/internal/runtime 10.625s`、`ok kanjia/internal/web 0.008s` | `runs/r33/go-checks.log` |
| 新增后端测试 | `internal/httpapi/media_test.go` `TestTranscodeMissingFileIsNotFound`：h265 段文件不存在时 `GET /media/{id}?codec=h264&h=720&from=0` 返回 404 | 同上 |
| LAB 浏览器 harness（模拟 API + 真实 mp4 640×360 20s；desktop 1440×900 / m390 390×844 / m320 320×640） | `== RESULT: ALL PASS` | `runs/r33/harness-r33.log` |
| LAB 真实媒体集成（`scripts/testing/medialab.py`：2 路合成流 lab-1 h264、lab-2 hevc + 音频；镜像 `kanjia:v0.36.42`） | **10/10 PASS**（direct h264、HEVC→H264 转码、音频、浏览器首帧、target-first 无 strip 先于媒体、快速切换取消旧请求、新目标首帧、播放中离开取消、跨段连续、关闭后无孤儿 ffmpeg） | `docs/audits/round-33/evidence/media-integration-round-33.json` |
| 真实媒体集成细节 | lab-2 转码首字节 3540 ms、h264+aac 640×360；deep link 首帧 3781 ms；target_first 首媒体请求 315 ms、strip 请求 0；ffmpeg baseline 4 → after close 4 | 同上 |
| 回滚隔离验证 | `v0.36.39`（`f4c0982`）+ 备份 `kanjia-20261216-104104.db`：health 154 ms、隔离外联 rc=7、登录/相机 5/事件 16524/段 9278/人物 3、前后 DB 计数一致、schema 未迁移、日志无 ERROR、容器/网络/数据副本已清理 | `docs/audits/round-33/evidence/rollback39-evidence.json` |

## 二、GitHub 云端

| run | 工作流 | 触发/提交 | 结果 |
|---|---|---|---|
| 49813411830 | ci | push main `aafed46`（Round 33 docs） | success |
| 49805194114 | release | push tag `v0.36.42`（`1a7a8a4`） | success（linux-amd64 / image / publish） |
| 49805185360 | ci | push main `1a7a8a4` | success |
| 49791043312 | release | push tag `v0.36.41`（`3dadfcf`） | success |
| 49791035629 | ci | push main `3dadfcf` | success |
| 49709136120 | ci | push main `d7c41ad`（Round 32 docs） | success |
| 49703419337 | release | tag `v0.36.40`（`6f41fc0`） | success |
| 49703413226 | ci | main `6f41fc0` | success |
| 49683831984 | integration | workflow_dispatch `f782b45` | success（4m22s，本轮未重跑 integration 工作流；真实媒体集成在本地 LAB 用最终镜像执行） |

- 本轮未新增或修改 workflow；发布仍由 tag 触发 `release.yml`：先跑测试再构建二进制/镜像 → 草稿 Release → 上传 5 资产 → 校验数量后公开。
- 云端 integration 工作流本轮 **NOT_RUN**（本地 LAB 媒体集成覆盖了等价路径，且使用最终发布镜像）。

## 三、发布资产（v0.36.42）

| 资产 | 大小 (B) | sha256 |
|---|---|---|
| `kanjia-image-v0.36.42.manifest.json` | 620 | `c022b8b25c9858f98ea2f6e70d4ab743c6ddf470e46a54f8df3a7ac4f0a7afa7` |
| `kanjia-image-v0.36.42.tar` | 216,769,536 | `2e143fcc3a87c35ab4cf57c26de53251f2caea29c524dbcc36fa52d53eda1b79` |
| `kanjia-image-v0.36.42.tar.sha256` | 83 | `3b0ad3aba30b01df2249bff8df3fba75550fa06fba294a564d480191713595ff` |
| `kanjiad-linux-amd64` | 21,126,832 | `0981d005c2ad1410e8443a696efa2e4f7bba3ad2e63942df24833dc7fd731759` |
| `kanjiad-linux-amd64.sha256` | 86 | `4eeb8fa4a865d97e553f28ed78b796bacf141eba134315fcc763181a5e7f9ce3` |

manifest 身份：runner image id `sha256:cc790191…`（本地 docker load 后 ID 不同属正常）；`version kanjia v0.36.42 (1a7a8a4) linux/amd64 go1.26.12`；`in_image_binary` `2b4e7bbb5ea526972747851af59622e888aa59a45019bd07b41ec1c0d89b2cf1`（与生产容器内二进制一致）。v0.36.41 资产：manifest `ca1a074f…`、tar `33838276…`（216,770,048 B）、kanjiad `ff206f25…`（21,126,832 B）。

## 四、部署

1. `deploy_guard.py pre`：0 失败；`VACUUM INTO` 备份 `kanjia-20261216-212031.db`。
2. 本机下载 v0.36.42 五资产核对 `.sha256` → 上传 tar → NAS 上严格比对 sha256 → `docker load`（生产镜像 ID `sha256:52f9b50f695ac2b7a6f9e9c9e9d8438fa876d9c8e1742649d0aff96a6a059904`）→ `.env` 写 `KANJIA_TAG=v0.36.42` → `docker compose up -d --no-build`（计划内一次重建，容器 Started 2026-12-16T13:21:48Z）。
3. `deploy_guard.py post`：0 失败（版本 `v0.36.42 (1a7a8a4)`、restarts=0、相机 5→5、人物 3→3、人脸 16→16、标签 3→3、录像段 9218→9218、3 路录像在写、镜像内二进制 sha 匹配、无新增 ERROR）。
4. 同日下午先部署过 `v0.36.41`（`3dadfcf`，12:03:24Z，healthy restarts=0），`v0.36.42` 是其上单提交修复（切镜头后点播放无效，`1a7a8a4`）。
5. 部署后生产巡检 `live-after.json`（13:37:56Z）：`v0.36.42`、uptime 967s、5 相机/6 镜头/9215 段/17028 事件/1 用户、7d 事件 7944、3 路活动镜头 count 3098/3061/3056、3 路 count 0、1 条 `camera_offline` 开放告警（count 6159，既有离线相机）。
6. 回滚：`.env` 改回 `v0.36.41` → `docker compose up -d --no-build`；v0.36.41 镜像已在生产保留。旧 `.39` 回滚路径已用隔离容器验证（见上）。

## 五、未运行 / 限制

- `scripts/gate.sh` 全量（race/govulncheck）本轮未跑；`go test -race` 本轮未跑（R32 跑过；本轮改动集中在 JS 与 media.go 小改）。
- 云端 integration 工作流未触发。
- 200%/键盘焦点/axe 未测。
