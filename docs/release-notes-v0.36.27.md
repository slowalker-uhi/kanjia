# v0.36.27 — 概览的人数按真实统计，检测有了可复现的真实样本

## 本版重点

概览页说「其中人 0 次」，并不是没有人被检测到——是前端只数了最新 300 条事件里的
`person` 行，而一天里有近两千条运动事件。这一版把计数交给服务端，并把检测器第一次
放到真实的、可再分发的图片上跑出可复现的数字。

## 新增与改进

- **概览人数改为服务端统计**：`/api/events?type=person&limit=1` 拿总数，每个镜头
  用 `?lens=<id>&limit=1` 各拿一次；取不到时显示「其中人 未知」，镜头表格显示 `—`，
  不再把「没在这一页里」当成「没有」。
- **检测器的真实样本回归**：新增 `internal/runtime/ai_detect_real_test.go`，用生产
  同一份 `detectFrame()`（同样的 letterbox、`Detect()`、`mapBox()`）在六张许可明确的
  照片上跑，输出每张的耗时与检测框。默认跳过，只有设置 `KJ_AI_LIB`/`KJ_AI_MODEL`/
  `KJ_AI_IMAGES` 才运行，`go test ./...` 仍然是封闭的。
- **镜像改由 BuildKit 导出**：`image` 工作流用
  `docker buildx build --output type=docker,dest=…`，构建完立刻 `docker load` 冒烟，
  再上传同一份字节，生产部署的就是 CI 构建的那一份，而不是本地重建。

## 修复

- 概览卡片与镜头表格的人次统计（上一段的第一条）。
- 上一版把 `docker save | gzip` 放在托管 runner 上跑，两次在 28 分钟和 14 分钟被取消；
  换成导出器后不再需要「先 load 再 save」。

## 兼容性与升级

- 无数据库迁移，无配置变更，无新增端口或对外暴露。
- 升级方式不变：替换镜像并重启容器；回滚到上一版镜像即可。
- 概览的新计数依赖 `/api/events` 的 `type` 与 `lens` 过滤，旧版本已经支持这两个参数。

## 已知限制

- 同时六路实时仍受浏览器 HTTP/1.1 每源六连接限制，当前预算为 4 路并显示「等待资源」；
  真正的多路复用传输尚未实现。
- 检测准确率没有生产标注集，本版只给出六张许可照片的真实结果：近景人物 0.875 命中，
  两张约 15 px 高的人物整张漏检，1910 年的汽车被误分类为卡车；这不等于现场准确率。
- 人脸识别质量、误认与未知态仍未做受控评估。
- 隐藏标签页的 30 秒宽限只在受控客户端上验证过，真实可见浏览器尚未产生该状态。
- RTSP 音视频同步、共享转码、导出取消与混合音轨、主辅码流原型仍未完成。

## 下载与验证

- `kanjiad-linux-amd64` 与 `kanjiad-linux-amd64.sha256` 由 Release 工作流构建并上传；
  下载后 `sha256sum -c kanjiad-linux-amd64.sha256` 校验。
- 镜像由 `image` 工作流构建，产物包含 `kanjia-image.tar`、`.sha256`、`image-id.txt`、
  `image-binary.sha256`、`image-version.txt`，按 run id 下载后 `docker load` 即可。
- 生产身份以三件套为准：`-version` 打印的版本与 commit、镜像内
  `/opt/kanjia/kanjiad` 的 sha256、传输两端 tarball 校验和一致。
