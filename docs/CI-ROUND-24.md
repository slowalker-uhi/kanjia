# CI 与云端产物 — Round 24

仓库：`https://github.com/slowalker-uhi/kanjia`（`gh api user` = `slowalker-uhi`，始终 `-R slowalker-uhi/kanjia`）。
所有结论都对应真实 run id；没有运行的项写 NOT_RUN。

## 1. 本轮运行

| # | 工作流 | run id | head | 事件 | 结论 | 耗时/说明 |
|---|---|---|---|---|---|---|
| 1 | ci | 49136182856 | `cb79bde` | push | success | test + docker 两作业 |
| 2 | ci | 49136276850 | `cbbcdd9` | push | success | 同上 |
| 3 | image | 49136307134 | `cbbcdd9` | workflow_dispatch（tag `v0.36.27-rc1`） | success | **BuildKit 导出 76 s**，验证新路径 |
| 4 | ci | 49136917953 | `52820bb` | push | success | 发布候选 |
| 5 | release | 49136917595 | `52820bb` | tag `v0.36.27` | **cancelled**（发布作业 success） | `linux-amd64` 含 publish 成功；旧 `image-amd64` 卡在 `docker save` 被手动取消 |
| 6 | image | 49137806328 | `52820bb`（ref `v0.36.27`） | workflow_dispatch | success | **57 s**，产物即生产部署件 |
| 7 | integration | 49139057987 | `09073ef` | workflow_dispatch | success | 合成媒体 + 真实浏览器，6 逻辑镜头 |

下载与校验（按 run id，不用「最近一次成功」替代）：

```bash
gh run download 49137806328 -R slowalker-uhi/kanjia -n kanjia-image-v0.36.27 -D runs/r24/image
sha256sum -c kanjia-image.tar.sha256
docker load -i kanjia-image.tar
docker run --rm kanjia:v0.36.27 -version     # kanjia v0.36.27 (52820bb) linux/amd64 go1.26.12
```

## 2. 镜像导出：为什么改、改成什么

旧路径：runner 上 `docker build` → `docker save | gzip -9` → 上传。R23 两次在 28 分钟 / 14.5 分钟后被取消，导出始终没结束（runner 磁盘 + 单线程 gzip 写 216 MB tar）。

新路径（`.github/workflows/image.yml`）：

```yaml
- docker buildx create --name kanjia --driver docker-container --use
- docker buildx build --platform linux/amd64 \
    --build-arg VERSION=${{ env.TAG }} --build-arg COMMIT=${{ github.sha }} \
    --tag kanjia:${{ env.TAG }} \
    --cache-from type=gha --cache-to type=gha,mode=max \
    --output type=docker,dest=dist/kanjia-image.tar -f docker/Dockerfile .
```

不经过「先 load 再 save」，BuildKit 直接把镜像写进指定目录。随后在同一步里 `docker load` 做冒烟（`-version` + 镜像内二进制哈希），再上传 `dist/`。

同时 `09073ef` 删掉了 release 工作流里重复构建镜像的旧作业——同一个版本只能有一种字节，镜像由 image 工作流负责。

## 3. 产物身份

| 对象 | 值 |
|---|---|
| artifact | `kanjia-image-v0.36.27`，214,430,151 B |
| tar | 216,717,824 B，sha256 `6e4c11487b576244895cb078c0b1bd9f5e9de2014457c69db058ef5e72b00922`（下载后本地复算一致） |
| runner 镜像 ID | `sha256:e7d0c04967a42feab57d88ae91f13369b90d43eaae9982ee452a5780eb2d99e3` |
| `-version` | `kanjia v0.36.27 (52820bb) linux/amd64 go1.26.12` |
| 镜像内 `/opt/kanjia/kanjiad` | sha256 `54a5fb73877a3d5f7cb36167125b2549fc8ac90ca192eb6c80249deb54633831` |
| 生产容器 `.Image` | `sha256:d08b0201e634…`（不同守护进程，ID 不可跨机比较） |
| Release 二进制 | `kanjiad-linux-amd64` 20,991,440 B `sha256:f44dd4e6cd1cd59e92f8bcb20f609f4938a901b871194ea0f5146915ff9ce7d0` |

**证明生产跑的是云端产物**：tar sha256 一致 → `docker load` 后 `-version` 与镜像内二进制 sha256 一致 → 生产上再算一次镜像内 sha256 仍为 `54a5fb73…`。三个独立对象（Release 二进制、镜像 tar、镜像内二进制）分别记录，互不替代。

## 4. Integration 覆盖什么、不覆盖什么

覆盖（`integration-artifacts/`）：

- 2 路合成 RTSP → 6 个逻辑镜头（4 录制 / 2 只看）；
- 布局 1/2/4：1/2/4 路播放；布局 6/9/16：6 个格子、4 路播放、2 路「等待资源」；
- 同页 `/api/health` 8 次探测 2.1–5.5 ms，**0 超时**；
- 全部使用合成画面，不接触真实摄像头、米家账号或 NAS。

不覆盖：

- 检测准确率（没有模型与标注样本，且不应把生产画面放进公有云 CI）；
- 人脸；
- 六路真实并发（当前 4 路 H1 预算，多路复用未实现）；
- 9/16 路真实并发；
- axe / 无障碍。

## 5. 门禁分层

| 层 | 内容 | 本轮 |
|---|---|---|
| PRE_DEPLOY | `go build ./...`、`go vet`、`go test ./...`（云端）、Integration、镜像冒烟 | 全过 |
| POST_DEPLOY | `deploy_guard.py post`：版本、计数、录像推进、ERROR | 0 失败 |
| OPTIONAL | race、govulncheck、`-race` 定向包 | 云端 ci 内已有；本轮未额外跑 |
| N/A | npm build（项目无打包器） | 明确 N/A |

## 6. 遗留

- release run 49136917595 的整体结论是 `cancelled`（人为取消旧镜像作业），报告与 README 必须照此表述，不能写成「release 全绿」；
- 首次 tag push 的 image run 49136917575 产出 `sha-52820bb` 标签，已由 `3e6f526` 修正并用新 run 重出；
- 云端未做镜像的 OCI manifest/config/rootfs diffIDs 导出（当前用 tar + 镜像内二进制哈希证明身份），下轮如需可加 `docker buildx imagetools inspect` 或 `type=oci` 导出。
