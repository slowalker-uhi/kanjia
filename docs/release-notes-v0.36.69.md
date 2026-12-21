# v0.36.69 — AI 目标录像前录/收尾完整性与统一覆盖契约

**本版修复 AI 目标录像的真实缺口（KJ-R53-006），并把事件详情、部署验收与 Rust 时间窗口模块统一到同一份覆盖契约。**

## 用户能感知的变化

- **目标触发前录不再被重复扣减**：目标首次有效发现时间现在只用同一 track 的真实推理延迟校正一次，并受确认延迟上限约束；跨事件续接不会把新目标窗口回填到旧 episode 的首次发现时间。
- **预录环按确认延迟保留**：AI 目标模式下预录缓存保留 `pre + 5s 确认宽限 + 实测确认余量`（含静止补充确认间隔、一帧周期与 1 秒余量，上限 5 分钟），音频 hold 使用同一时间基准；确认时能取到配置 pre 秒前的完整可解码 GOP。
- **事件详情「本次录像范围」更准确**：
  - 分别显示首次有效发现、首次确认、最后确认、要求窗口、实际覆盖、前录是否满足（满足/缺失多少）。
  - 缺失按原因区分：前录缺失、收尾缺失、录像中断、收尾写入中；「收尾写入中」不再掩盖已经发生的永久缺口。
  - 写入尾与已发生缺口同时展示（例如「收尾写入中 · 已缺失 6.6 秒」）。
- **统一覆盖契约**：Go 事件 API、部署验收脚本 `deploy_guard.py`、Rust `timeline` 模块共用同一半开区间/缺口分类规则与黄金样例；同一镜头查询失败只让该镜头显示未知，不再拖累其它镜头。
- **部署验收更可靠**：最近目标按镜头分别取样（单镜头最多 50 条，不再全局截断）；只统计已闭合且无错误的录像段；已发生的缺口即使有新鲜打开段也会失败；仅收尾写入中且未超时的窗口给警告；Rust helper 对同一批只读样本做 `coverage-batch` 对照，分歧即失败，无样本显式报 NO_SAMPLE。

## 安全与资源边界（KJ-R54-003/004）

- `media_core_bin` 改为部署方配置：`PUT /api/settings` 尝试修改返回 400 `read_only_setting`；配置校验要求绝对路径。
- Java/Go 侧信任校验：helper 必须是绝对路径、解析符号链接后仍是普通文件、非 world-writable；Go-only 模式统计不再执行配置的 helper。
- 探针 ffprobe 输出流式截断到 512 KiB，快照文件完整校验改为有界读取（最多 16 MiB+1）。
- Rust 统计拆分 `go_primary_calls / rust_attempts / reference_calls / infra_errors / timeouts` 等计数，保留旧字段兼容。

## 基础设施

- 修复 CI 集成测试 `page_smoke.py` 回放页锚点：统一回放工作台新增 `#wsBar/#wsGridCard` 后旧锚点失效，集成测试恢复通过。
- Rust 媒体核新增 `timeline` 库模块与 `coverage-batch` 只读诊断子命令（独立协议版本），新增 serde/serde_json 依赖并完成许可证登记（THIRD-PARTY.md）。
- 无数据库结构变更；旧版本可读，回滚无需数据迁移。

## 验证

- Go：covcontract 黄金样例、runtime/recorder/httpapi/thumbverify 全部测试通过。
- Rust：fmt/clippy/test/build --locked 通过（JPEG 黄金 7 项 + timeline 黄金/属性 4 项 + 单元测试）。
- Python：deploy_guard 测试 41 项通过（含共享黄金 TSV 与缺口场景）。
- 真实生产验证与 UI 验收见 `docs/audits/round-54/`（发布后补齐）。
