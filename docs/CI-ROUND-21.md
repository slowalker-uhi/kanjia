# 云端 CI 报告（Round 21）

- 仓库：`https://github.com/slowalker-uhi/kanjia`（本轮迁入）
- 运行环境：GitHub-hosted `ubuntu-latest`（x64），无自托管 runner，无生产凭据
- 结论：**云端 CI 已真实跑通**，并抓出两个真实缺陷；发布链路也改由云端产出。六次运行全部有 run id 可查。

## 一、运行记录

| run id | 工作流 | 事件 | head | 结论 | 作业 |
| --- | --- | --- | --- | --- | --- |
| 49094055491 | ci | push | `2e39a0e` | **failure** | docker:success, test:failure |
| 49097495746 | ci | push | `281fb6c` | **failure** | docker:success, test:failure |
| 49098242143 | ci | push | `b933423` | **success** | test:success, docker:success |
| 49099507045 | release | push tag `v0.36.23` | `7a27a1e` | success | linux-amd64:success |
| 49101730868 | ci | push | `a18a71d` | success | docker:success, test:success |
| 49101777003 | release | push tag `v0.36.24` | `a18a71d` | success | linux-amd64:success |

明细（含作业起止时间）在 `runs/r21/ci-runs.json`。

## 二、两次失败说明了什么

### 2.1 run 49094055491：两个真实产品缺陷

```
--- FAIL: TestFrameAtPastTheEndIsNotAnError (0.27s)
    classify = ffmpeg frame: exit status 234: [mjpeg @ …] Non full-range YUV is non-standard,
    set strict_std_compliance to at most unofficial to use it., want retryable io_timeout
--- FAIL: TestFrameAtMissingAndEmptyFiles (0.06s)
    classify = ffmpeg frame: exit status 254: [in#0 @ …] Error opening input: No such file or directory,
    want retryable io_timeout
```

1. ffmpeg 6 的 MJPEG 编码器拒绝 limited-range YUV，`frameAt` 还没写出帧就失败；
2. `internal/runtime/face_scan_classify.go` 先匹配通用损坏模式，把「文件不存在」（保留策略刚好删掉了它）判成永久损坏，于是人脸回扫会永久放弃这一段。

修复 `16a936a`：`frameAt` 加 `-strict unofficial`（保留解码器原始像素，不转 `yuvj420p`，避免亮度被重缩放）；分类函数先回答 `os.ErrNotExist`/`no such file`/`does not exist` → `ReasonIOTimeout`，再走损坏匹配；新增 `face_scan_classify_test.go` 固定 ffmpeg 原话与「容器损坏」「目录不可读」两类。

这是本地全量测试一直没暴露的问题：本机镜像里的 ffmpeg 版本与云端 runner 不同。**云端 CI 的第一份收益就是它。**

### 2.2 run 49097495746：工具链漂移

```
govulncheck: 36 vulnerabilities, all "Found in go1.26 / Fixed in go1.26.1+"
```

`actions/setup-go` 用 `go-version-file: go.mod` 解析到 `1.26.0`，而发行二进制用 `1.26.12`。判的是别人家的工具链，结论没有意义。

修复 `b933423`：`env.GO_VERSION: "1.26.12"`，`go-version: ${{ env.GO_VERSION }}`，`GOVULNCHECK_VERSION: v1.11.0`。此后 govulncheck 判的就是发行工具链。

## 三、工作流分层

| 工作流 | 触发 | 权限 | 内容 |
| --- | --- | --- | --- |
| `ci.yml` | push / PR | `contents: read` | 编码与凭据检查、`go build ./...`、`go vet ./...`、`go test -count=1 ./...`、govulncheck、候选二进制（`-trimpath`、`-ldflags` 注入版本与提交）、镜像构建与身份记录 |
| `integration.yml` | 手动 + 每周 cron | `contents: read` | 合成媒体实验室（2 路合成源）+ Playwright 实时墙验收（六逻辑镜头，期望 4 路在播）+ 布局扫描；产物 `wall-*.json`、`lab-lenses.json`；结束必拆实验室 |
| `release.yml` | tag push | `contents: write`（仅发布作业） | 先 `CGO_ENABLED=1 go test -count=1 ./...`，再构建、发布；标题取发布说明一级标题，正文用 `--notes-file` |

约束落实：

- 第三方 action 固定到完整 commit SHA（`actions/checkout`、`actions/setup-go`、`actions/upload-artifact`、`actions/download-artifact`、`docker/*`）；
- 每个作业都有 `timeout-minutes`（30 / 25 / 45）；
- 缓存键含 OS、架构、Go 版本与 `go.sum` 哈希；
- 产物保留 3–7 天；
- 没有 `pull_request_target` 跑不可信代码；
- 没有把开发机或 NAS 注册为 runner；
- 没有任何生产凭据、摄像头地址、Mi 账号进入 GitHub。

## 四、产物校验（按 run id）

```
gh run download 49098242143 -R slowalker-uhi/kanjia -n kanjiad-linux-amd64 -D runs/r21/ci-artifacts
```

| 项 | 值 |
| --- | --- |
| 二进制 | `kanjiad-linux-amd64` 20,962,736 B |
| sha256 | `09a27d9e8355ee193124dbc85e08d72bca131c7816f5263d1f81f780fca347bd`（与包内 `.sha256` 一致） |
| `go version -m` | `go1.26.12`、`-trimpath=true`、`CGO_ENABLED=1`、`GOOS=linux`、`GOARCH=amd64`、`vcs.revision=b9334238…`、`vcs.modified=false` |

镜像产物 `kanjia-image`（`docker save | gzip -9`）同时上传，作业里记录了 `docker image inspect .Id` 与 tar 的 sha256。

## 五、发布链路

- v0.36.23：run `49099507045` 产出 Release，资产 `kanjiad-linux-amd64` 20,962,704 B `sha256:9326667e…`、`.sha256` 86 B `sha256:b532d747…`；本地下载重算一致。
- v0.36.24：run `49101777003` 产出 Release，资产 20,962,704 B `sha256:a97f54f5…`、`.sha256` 86 B `sha256:a4f56522…`；本地下载重算一致。
- **如实说明**：tag 推送会**重新构建**，不是复用 ci 作业的产物。两者源码相同、工具链相同，但字节不一定相同；报告不把 ci 产物当作 Release 产物的证明。镜像仍由本机构建（云端 runner 构建镜像的作业只做冒烟启动），因此镜像内二进制与发布二进制是**两个对象**，各自记录 sha256。

## 六、仍未做到的

| 项 | 状态 | 说明 |
| --- | --- | --- |
| integration 工作流真实运行 | NOT_RUN | 工作流已写好并推送，本轮没有触发；下一轮第一件事是手动 dispatch 并记录 run id |
| 云端跑 6/9/16 逻辑镜头 | NOT_RUN | 依赖多路传输工作；当前 H1 预算 4，云端只能验到 4 播 2 等 |
| 镜像在云端构建并作为发布资产 | NOT_RUN | 本轮镜像是本机构建；云端只做冒烟 |
| 全仓库 `-race` | PARTIAL | 只在 `internal/runtime`、`internal/httpapi` 等有并发改动的包上跑 |
| 无障碍 axe | NOT_RUN | 未接入 |

## 七、结论

- 云端 CI 不再是「写了 YAML 就算完成」：六次真实运行、两次真实失败、两次真实修复、产物按 run id 下载并校验。
- 旧仓库的 HTTP 422 与新仓库无关，本轮不再尝试触发旧仓库；新仓库的工作流运行正常。
