# CI / 发布 / 部署 · Round 32

版本：`v0.36.39`（`f4c0982`）→ `v0.36.40`（`6f41fc0`）　时间：2026-12-16（Asia/Shanghai）

## 一、本地与同镜像门禁

| 门禁 | 结果 | 说明 |
|---|---|---|
| `py -3 scripts/check_js_syntax.py` | PASS（23 文件，0 问题） | 前端改后 |
| `py -3 scripts/check_encoding.py` | PASS（856 文件，0 问题） | 全部文本改动 |
| `node --check internal/web/dist/assets/js/evctx.js` | PASS | 新文件 |
| `scripts/check_secrets.py --staged` | PASS（pre-commit 钩子） | 两次提交 |
| Docker `golang:1.26-bookworm`：`go build ./...` | PASS | 回滚后代码 |
| `go vet ./internal/decode/... ./internal/web/... ./cmd/...` | PASS | 回滚后代码 |
| `go test -p 2 -count=1 ./internal/decode ./internal/web ./internal/httpapi` | PASS（decode 0.004s / web 0.005s / httpapi 18.019s） | 本地夹具级 |
| `go test -race -p 2 -count=1 ./internal/decode ./internal/web` | PASS（1.015s / 1.014s） | race |
| LAB harness（`runs/r32/fe/fe_harness.py`，Playwright + 系统 Chrome，mock API + 真实 mp4 640×360 20s） | **ALL PASS**（desktop 1440×900、m390 390×844、m320 320×640） | `runs/r32/fe/harness-final.log`；仅 LAB |
| 生产实机流程（部署后的 v0.36.40，真实登录态） | PASS（3 视口事件→回放→返回流程 + 30 张 AFTER 截图） | 见 ROUND-32-REPORT §四 |

## 二、云端 CI / Release

| run | workflow | head | 结果 | 说明 |
|---|---|---|---|---|
| 49694347700 | ci | 38acc6e | success | 接管时基线（文档提交） |
| 49692262618 | ci | 8639130 | success | R31 证据提交（基线） |
| 49691410485 | ci | 8b2fd74 | success | B 帧门控（本轮已 revert，未发布） |
| 49683831984 | integration | f782b45 | success | R31 integration（workflow_dispatch，4m22s） |
| **49703413226** | ci | **6f41fc0** | **success** | 本轮产品提交（revert + 事件回放 + 文档） |
| **49703419337** | release | **v0.36.40** | **success**（linux-amd64 / image / publish 三 job） | 2026-12-16T02:39:31Z 创建；published 02:42:10Z；非草稿 |

- Release 五资产：`kanjiad-linux-amd64`（21,110,448 B，sha256 `e221526d…3a67`）、`kanjiad-linux-amd64.sha256`、`kanjia-image-v0.36.40.tar`（216,764,928 B，sha256 `0db9cce3…9a23`）、`kanjia-image-v0.36.40.tar.sha256`、`kanjia-image-v0.36.40.manifest.json`（620 B，sha256 `d89797c4…9442`）。manifest 中 in-image binary sha256 `fd3d6ee6…bb21b`。
- 云端 release workflow 在发布前对同一镜像跑 `scripts/testing/page_smoke.py`（7 路由）并记录 `-version`、镜像内二进制 sha256（见 manifest）。
- 本轮未触发云端 `integration` workflow（workflow_dispatch）：以 LAB harness（分类/SSE/深链/移动布局）+ 生产同一归档实机流程替代；**云端 integration = NOT_RUN**。

## 三、部署（生产）

1. 开工基线：v0.36.39（`f4c0982`），镜像 `sha256:ab1965ce…02c7`，healthy，restarts=1（前次计划刷新），Started 2026-12-15T13:47:24Z。
2. `deploy_guard.py pre`（`runs/r32/guard.py pre`）：data_dir、DB quick_check、5 相机、录像索引 9278、磁盘余 802 GB、上一镜像、备份 `kanjia-20261216-104104.db`（sha256 前缀 `284417459788ef6a`）全 PASS。
3. 本机下载 5 资产并核对 sha256；上传 tar 到生产 `/tmp/kanjia-image-v0.36.40.tar`；远端重新计算 sha256 与发布一致。
4. `docker load` → `Loaded image: kanjia:v0.36.40`，镜像 ID `sha256:089bc31185f2906ccadf43d3d9b7535f768e9a181a56c77062b40dc72b2ab0c7`。
5. 备份 `.env`，写 `KANJIA_TAG=v0.36.40`，`docker compose up -d --no-build`（一次有计划的重建；容器 Started 2026-12-16T02:44:36Z）。
6. `deploy_guard.py post`（`guard.py post v0.36.40 <expected-binary-sha>`）：版本 `v0.36.40 (6f41fc0)`、容器 healthy、restarts=0、无空库初始化、相机 5→5、人物 3→3、人脸 15→15、标签 3→3、录像段 9278→9279、3 路录像推进、镜像内二进制 sha256 匹配、无新增 ERROR 行 → 全 PASS。
7. 部署后只读巡检（`probe_after.py`，02:56:10Z）：版本/commit/go 正确，uptime 693s，counts cameras 5 / lenses 6 / segments 9276 / events 16528 / users 1，7 天事件 7871，3 路录像段在推进，2 台离线相机告警存在；`/api/cameras/health` 200。

## 四、清理后最终复验（2026-12-16T03:11Z，只读）

- `docker inspect kanjia`：`kanjia:v0.36.40`，running=true，healthy，Restarts=0，Started 2026-12-16T02:44:36.942Z，镜像 `sha256:089bc311…0c7`。
- `docker exec kanjia /opt/kanjia/kanjiad -version` → `kanjia v0.36.40 (6f41fc0) linux/amd64 go1.26.12`。
- `/api/health` → `ok:true`，uptime 1624s。
- kanjia 镜像只剩 `v0.36.40`（当前）与 `v0.36.39`（回滚），dangling=0。
- 磁盘 `/vol5/1000`：932G total / 127G used / 802G free（14%）；DB 备份 10 份。
- 未触碰真实录像、DB、人物库、事件、用户配置、卷与备份。

## 五、回滚

- 直接回滚到 `v0.36.39`：`.env` 写 `KANJIA_TAG=v0.36.39` → `docker compose up -d --no-build`（镜像仍在生产，`sha256:ab1965ce…02c7`）；不恢复数据库（本轮无 schema 变更）。
- 回滚镜像与当前镜像均在保护集内（见 CLEANUP-ROUND-32.md §保护集）。
