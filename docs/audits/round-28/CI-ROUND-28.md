# CI / 发布 / 部署 · Round 28

版本：`v0.36.35`（`7a54ef3`）　时间：2026-12-15（Asia/Shanghai）
证据：`evidence/ci-runs-round-28.json`、`evidence/release-v0.36.35-manifest.json`、`evidence/release-image-smoke.json`、`evidence/release-image-running.txt`、`evidence/release-image-binary.sha256`、`evidence/release-image-timing.txt`、`evidence/release-image-version.txt`、`evidence/release-v0.36.35.tar.sha256`、`evidence/release-v0.36.35.binary.sha256`；原始日志在本机 `runs/r28/release-*.log`。

---

## 一、本轮 run 一览（repo `slowalker-uhi/kanjia`）

| run | workflow | 事件 | head/tag | 结果 | 关键点 |
|---|---|---|---|---|---|
| 49434024172 | ci | push main | `10fcb09` | success | `.33` 准备提交的 CI |
| 49434027962 | release | tag `v0.36.33` | `10fcb09` | **failure** | image job：`KeyError: 'KANJIA_SMOKE_PASS'`（同一步写 `GITHUB_ENV` 后读 `os.environ`）；无 Release |
| 49435450057 | ci | push main | `4d432ed` | success | 修复提交的 CI |
| 49435455185 | release | tag `v0.36.34` | `4d432ed` | **failure** | image job 与烟测通过；publish：`stat: cannot statx 'dist/kanjia-image-v0.36.34.tar': No such file or directory`（工件落在 `dist/dist/`）；无 Release |
| 49435814051 | ci | push main | `6bba6f0` | success | race 测试与 apt 修复的 CI |
| 49436239180 | ci | push main | `7a54ef3` | success | `.35` 的 CI |
| 49436242611 | release | tag `v0.36.35` | `7a54ef3` | **failure（publish）** | linux-amd64 success；image success（export 71 s，七路由烟测全过）；publish 在 `gh release view v0.36.35` 得到 `gh: Not Found (HTTP 404)`（草稿不能按 tag 查）；草稿与五个资产已创建，随后按 release id 手工公开（01:18:10Z） |
| 49437030099 | ci | push main | `6fd0772` | success | HEAD 的 CI；含发布按 id 修复 |

`.33`/`.34`/`.35` 的 tag 保留在原位，不移动、不补造；`.33`/`.34` 没有 Release；`.35` 的 Release 为 5 资产。

---

## 二、release 流程（`5f66298` 起，`6fd0772` 修）

1. **linux-amd64**：`go test -count=1 ./...` → 构建 `kanjiad-linux-amd64`（`-X version.Version/Commit`）→ 上传 `release-binary`。
2. **image**：BuildKit `docker buildx build --output type=docker,dest=dist/kanjia-image.tar`（一次构建，`--cache-from/to gha`）→ 计算 tar sha256 → `docker load` → 记录 `image-id.txt`、`-version`、镜像内二进制 sha256 → 装 Playwright → 全新容器（`127.0.0.1:18620`，`KANJIA_INITIAL_PASSWORD`，卷 `smoke/data:/data`）→ 登录 + 正常改密（`must_change_password` 流程）→ `scripts/testing/page_smoke.py` 七路由 → `docker inspect` 记录 `image-running.txt` → 上传 `release-image`（tar、sha、manifest 输入、`page-smoke.json`、`image-running.txt`）。
3. **publish**（needs 两个 job）：下载工件 → 生成 `kanjia-image-<tag>.manifest.json`（tag、commit、run、assets、identity：runner_image_id / version / in_image_binary / export、smoke 说明）→ `gh release create <tag> --draft` → `gh release upload` 五个文件 → 通过 `releases?per_page=50` 找到该 tag 的草稿 id → `assets | length == 5` → `PATCH draft=false`。

`6fd0772` 之前第 3 步的检查用 `gh release view "$TAG"`，草稿返回 404，导致 `.35` 的 publish 失败；修复后按 release id 查询与公开。**修复尚未被新的 tag 运行验证。**

---

## 三、同一镜像烟测（`.35`）

- 归档：`dist/kanjia-image-v0.36.35.tar`，216,737,280 B，`sha256:5033a14b…`（GitHub Release 资产 digest 同值）；
- `export_seconds=71`；`image-version.txt` = `kanjia v0.36.35 (7a54ef3) linux/amd64 go1.26.12`；
- 镜像内二进制 `sha256:584e6f99…`；
- 烟测容器 `image-running.txt` = `sha256:01793053…`（runner 上同一归档 load 后的镜像 id）；
- `page-smoke.json`：`ok=true`，`fatal=[]`，七路由（overview/live/playback/events/cameras/ops/settings）`anchor=true, errors=[], bad_responses=[]`；
- Release manifest 的 `run` = `49436242611`，`in_image_binary` = `584e6f99…`。

生产身份链：tar 内 `manifest.json` Config = `sha256:01991fbad184…` = 生产容器 `.Image`；生产镜像内二进制 = `584e6f99…`；`/api/version` = `v0.36.35 / 7a54ef3`。部署前上传的 tar 经远端 `sha256sum` 探针（严格 64 位十六进制）与本机比较后，才 `docker load`；本机 tar 复算 = `5033a14b…`。

---

## 四、两笔 R27 CI 旧账

| ID | 根因（本轮取得日志） | 修复 | 状态 |
|---|---|---|---|
| KJ-R27-004 | run 49210550242 race：`TestReseedWithoutAKeyframeKeepsTheViewerWaiting` 报 `viewer_wait_ms = 0, want the wait to be measured`；`viewer_wait_ms` 截断到整毫秒，race 下状态读取可能落在 `since` 设置的同一毫秒 | `6bba6f0` 测试先 sleep 5 ms；`go test -race -count=3 -run TestReseed ./internal/hub` 通过；ci 49435814051 通过 | FIXED（日志 `runs/r28/race_49210550242.log`） |
| KJ-R27-005 | run 49213362319 `install ffmpeg`：`E: Failed to fetch https://packages.microsoft.com/ubuntu/26.04/prod/dists/resolute/InRelease 403 Forbidden` | `6bba6f0` 在 `ci.yml`/`integration.yml` 的 apt 前移除 Microsoft 源列表，ffmpeg 走 Ubuntu 归档 | CODE_FIXED；修复后**没有新的 integration 运行**来复核（最后一条 integration 仍是 49213362319 失败） |

---

## 五、未做 / 说明

- `6fd0772` 的发布修复没有新的 tag 运行验证（本轮不再发新 tag）；
- integration 定时任务在修复后未运行；AI 模型评估不在云端 Integration 中（LAB 本机执行）；
- 本地没有重复执行重型构建；`go test`/`go vet`/`go build` 在本机容器里只做定向验证（`gate28.sh`），全量在 GitHub-hosted runner；
- 云端工件清理见 `CLEANUP-ROUND-28.md`。
