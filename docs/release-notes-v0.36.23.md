# v0.36.23 — 计划内重启说得清，缺失录像不再当成损坏

## 本版重点

两件小事，都是「看起来像故障、其实不是」的那一类：

1. 令牌刷新会让进程主动退出再被 Docker 拉起。以前外部只看到一个跳动的重启计数，和崩溃没有区别；现在退出前写下原因，下一次启动把它读回来，健康检查、系统信息和概览都能回答「这次重启是不是计划内的、停了多久」。
2. 人脸回扫时，如果录像刚好被保留策略清理掉，旧代码把它当成文件损坏并永久放弃；现在先判断「文件不存在」，按可重试处理，并在 ffmpeg 6 上补上 MJPEG 写出所需的严格性参数。

## 新增与改进

- **计划内重启留痕**：进程退出前原子写入 `<data_dir>/last-restart.json`（原因、时间、版本、提交），启动时读回并记录 `previous stop was planned` 与停机秒数。`/api/health` 与 `/api/system/info` 新增 `last_restart` 字段；概览的「系统状态」显示一行「上次重启：计划内（令牌刷新），停机约 N 秒」。没有记录时如实保持未知，不猜。
- **CI 迁到 GitHub-hosted runner**（工程变更，不改变运行时行为）：`ci` 跑编码、凭据、构建、vet、全量测试、并发 race、前端语法、govulncheck，并产出带提交号的候选二进制与镜像；`integration` 用合成媒体与真实浏览器验收实时墙；`release` 在 tag 上先跑测试再发布，标题与正文直接取本文件。工具链固定在 1.26.12，与发布镜像同一补丁线。

## 修复

- **缺失录像被误判为损坏**：`internal/runtime/face_scan_classify.go` 现在把 `os.ErrNotExist`／`no such file`／`does not exist` 归为可重试的 `io_timeout`，且排在通用损坏模式之前。保留策略在回扫过程中删掉旧文件，是正常竞态，不该让这一帧永久失败。
- **ffmpeg 6 无法写出 MJPEG 帧**：`internal/runtime/face_native.go` 的取帧命令补 `-strict unofficial`。ffmpeg 6 的 MJPEG 编码器默认拒绝 limited-range YUV，报 `Non full-range YUV is non-standard`；加参数后仍使用解码器的原始像素值，不做 yuvj420p 转换，避免亮度被重标定。
- 新增 `internal/runtime/face_scan_classify_test.go` 与 `internal/runtime/restart_note_test.go`，把两处 ffmpeg 原话、损坏容器、不可读根目录，以及「计划内可见 / 无记录为未知 / 损坏记录不算计划内 / 记录文件有界且被替换」固定下来。

## 兼容性与升级

- 没有数据库迁移，没有配置项变更；只新增一个位于数据目录的小 JSON 文件（`last-restart.json`，0600，原子替换）。
- 回滚到 v0.36.22 安全：旧版本不认识该文件，忽略即可。
- 升级方式不变：替换镜像并重启容器；部署脚本会先做一致性备份与前置检查。

## 已知限制

- **六路并发仍未达成**：普通 HTTP/1.1 下每个源只有 6 条连接，页面自己也要用；当前实时墙按预算最多同时播放 4 路，超出的显示「等待资源」。真正的多路并发需要多路复用传输（同源 WebSocket 或 HTTP/2），本轮未实现，因此「六路同屏播放」不计为已完成。
- 9/16 宫格只是布局能力，未做真实 9/16 路并发验证；`record=false` 的镜头可以实时看，但并发仍受同一预算限制。
- RTSP 音视频同步（B/C/D 层）仍未验证；生产环境没有 RTSP 源，相关修复只到 LAB_VERIFIED，不是生产验证。
- 共享转码默认关闭，主辅码流未实现，导出取消与混合音轨未验证。
- 云端 CI 覆盖 Linux amd64 的构建与单元测试；真实浏览器与合成媒体的 `integration` 需要手动触发，不作为每次提交的门禁。

## 下载与验证

- `kanjiad-linux-amd64`：Linux amd64 单一可执行文件（CGO 开启，`-trimpath`，版本与提交由 ldflags 注入）。
- `kanjiad-linux-amd64.sha256`：对应的 SHA-256 校验文件。

```sh
sha256sum -c kanjiad-linux-amd64.sha256
./kanjiad-linux-amd64 -version
```

校验和与发布记录、构建运行（GitHub Actions 的 run id）一起记录在 `docs/releases/v0.36.23.json`。
