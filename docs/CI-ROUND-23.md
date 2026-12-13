# CI 证据 — Round 23

仓库 `slowalker-uhi/kanjia`。以下全部是真实运行，按 run id 记录；没有运行的地方不写「通过」。

## 一、本轮运行

| run id | 工作流 | 事件 | 提交 | 结果 | 时间（UTC） |
|---|---|---|---|---|---|
| 49123515287 | ci | push | `03e402b` | **success** | 14:46:39 → 14:49:41 |
| 49123622041 | integration | workflow_dispatch | `03e402b` | **success** | 14:47:43 → 14:52:10 |
| 49123519404 | release | push tag `v0.36.26` | `03e402b` | **cancelled**（linux-amd64 success，image-amd64 取消） | 14:46:41 → 15:14:45 |
| 49126551355 | image | workflow_dispatch `v0.36.26` | `7989c92` | **cancelled**（保存镜像卡住） | 15:15:39 → 15:30:12 |

`ci` 作业：`docker` 1m47s、`test` 2m58s（`CGO_ENABLED=1 go test -count=1 ./...`）。`release` 的 `linux-amd64`：54 s，产出并发布 `kanjiad-linux-amd64` 20,991,440 B `1ee57724…`。

## 二、Integration 的真实内容

`integration.yml`（workflow_dispatch，`contents: read`，45 分钟上限）：构建 `kanjia:lab` → 起 MediaMTX + 两路合成 RTSP + 应用 → 用 `lab_lenses.py` 造 6 个逻辑镜头（4 录制 / 2 只看）→ 安装 Playwright chromium → 跑 `wall_accept.py`（期望 4 路播放、0 次 API 超时）→ 布局扫 1/2/4/6/9/16 → 上传 `integration-wall` 工件 → 收尾拆除。

本轮工件（`gh run download 49123622041 -R slowalker-uhi/kanjia -n integration-wall`）：

| 布局 | 格数 | 播放 | API 探针 |
|---|---|---|---|
| 1 | 1 | 1 | 0 超时 |
| 2 | 2 | 2 | 0 超时 |
| 4 | 4 | 4 | 0 超时 |
| 6 | 6 | 4 | 8 次 1.8–7.1 ms，0 超时 |
| 9 | 6 | 4 | 0 超时 |
| 16 | 6 | 4 | 0 超时 |

九格/十六格只有 6 个镜头可选，因此是布局验证，不是并发验证。

## 三、没被 CI 覆盖的

- 前端没有打包步骤：`check_js_syntax.py` 是静态语法检查，不是构建，报告里写 N/A，不虚构 npm 步骤。
- 检测与人脸准确率不在 CI：需要标注样本，CI 只跑合成媒体与浏览器验收。
- axe / 无障碍：未接入。
- 回滚镜像的隔离启动验证：未在 CI 中做。

## 四、BLOCKED

`docker save` 在 GitHub-hosted runner 上不收敛（28 分钟、14.5 分钟各一次，均已取消），因此本轮没有云端镜像工件可下载部署。已登记 KJ-R23-001，下一步评估 GHCR 推送或 `buildx --output type=oci`；在拿到工件前不宣称镜像已云端构建。
