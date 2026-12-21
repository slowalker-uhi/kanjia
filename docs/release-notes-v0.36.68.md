# v0.36.68 — 事件快照双来源恢复 + Rust 媒体核心首阶段（JPEG 完整解码校验）

## 用户能感知的变化

- **可从事件短片恢复快照**：原始录像没有覆盖事件时刻、但同一事件的短片可播放时，事件详情不再只说「没有可回补的原始画面」。
  - 短片有可信时间信息（生成于当前版本、记录了实际起止/锚点/时长）：详情显示「重新生成快照」，从短片解码帧按真实 PTS 对齐事件时刻取帧，标注「事件时刻回补帧」，帧时间来自解码帧而非请求时间。
  - 短片是旧数据（缺少时间信息或不可信）：详情明确显示「原始录像没有覆盖事件时刻」+「从事件短片生成代表封面」按钮，说明这是代表封面、**不代表事件触发瞬间**；只有用户点击才执行，绝不默认降级。
- **无可用画面时解释更准确**：区分「原始录像写入中」「短片还在生成」「短片无法读取」「时间索引暂不可查」「没有可用原始素材」等稳定原因，不再把「原始录像没有覆盖」误当成「所有媒体都无法恢复」。
- **已损坏/缺失的快照文件可真正修复**：数据库记录为可用但磁盘文件缺失/损坏时，详情按实际文件状态显示缺失/无法读取，并允许单事件修复（CAS 防止旧任务覆盖新结果）。
- **卡片与详情**：代表封面在卡片与详情都有「代表封面（非触发时刻）」标记；回补快照与事件短片、检测结果、人脸状态相互独立，修复时正在播放的短片不中断、不重载。
- **更可靠的收敛**：生成任务超时、取消、进程重启后的孤儿任务会在有界时间内落到明确终态（`task_timeout`、`task_cancelled`、`orphaned_task` 等），不会永久停在「快照生成中」。
- **完整 JPEG 解码校验**：快照发布前做完整解码（不只检查头部/尺寸），截断、损坏、异常尺寸与像素炸弹会被拒绝；完整解码由可选的 Rust 媒体核心 `kanjia-media-core` 执行，Go 保留同语义完整解码回退。

## 配置与运维

- 新增 `storage.thumb_verify_engine`（`go` 默认 / `rust` / `auto`）与 `storage.media_core_bin`（默认 `/opt/kanjia/kanjia-media-core`）；`/api/settings` 可读写。
- `/api/system/info` 新增 `thumb_verify` 计数：引擎、helper 版本、调用次数、Rust/Go 次数、回退、分歧、最后原因；日志记录 `source`、`verify_engine`、`frame_ms`、`offset_ms`、`elapsed_ms`、`fallback_reason`。
- 仅 `go`/`rust` 基础设施错误（helper 缺失、协议不兼容、超时、崩溃）才回退 Go 并计数；Rust 判定 JPEG 无效时不回退、不回写成功；Go/Rust 判定分歧会阻止切换并记录。
- 镜像与发布：`docker/Dockerfile` 与根 `Dockerfile` 增加 Rust builder 阶段，运行镜像内置 `/opt/kanjia/kanjia-media-core`；发布资产新增 `kanjia-media-core-linux-amd64` 与 `.sha256`（共 7 个资产），manifest 记录 helper 版本与镜像内 sha256；CI 增加 Rust fmt/clippy/test/build、`cargo audit` 与许可证门禁。
- 依赖：`jpeg-decoder 0.3.2`（MIT OR Apache-2.0，关闭默认 rayon 特性），第三方清单见 `crates/kanjia-media-core/THIRD-PARTY.md`；Rust 采用路线见 `docs/architecture/rust-adoption.md`。

## 数据库

仅追加列：`thumb_requested_mode`、`thumb_source_offset_ms`、`thumb_verify_engine`、`thumb_verify_ms`；旧事件照常显示，旧版本可回读。

## 验证

- Go：新增存储（CAS/冷却/恢复/迁移）、运行时（双来源选择、超时/孤儿收敛、真实媒体取帧 PTS/代表封面、损坏文件修复）、HTTP（单事件模式/批量拒绝/状态码/SSE 注记）与 `internal/thumbverify` 测试；全量 `go test` 与 race 见当轮报告。
- Rust：`cargo fmt --check`、`cargo clippy --locked --all-targets -- -D warnings`、`cargo test --locked`（2 单元 + 7 共享黄金样例）、`cargo build --release --locked`、`cargo audit`、许可证门禁。
- 前端：UI 夹具 106/106；生产 BEFORE/AFTER 截图与真实单事件操作见 `docs/audits/round-53/`。
