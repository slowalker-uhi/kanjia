# Rust 媒体核心采用路线（长期）

本文件是 `AGENTS.md` 第一节的展开：Kanjia 的主栈仍是 **Go + SQLite + FFmpeg + ONNX**，前端仍是 `internal/web/dist` 下无构建步骤的原生 ES 模块。Rust 作为**可选、可测试、可回滚**的媒体/视觉核心实现语言，只在有真实交付、可量化收益和明确回退路径的模块上逐步采用；不引入 Redis / Kafka / 额外数据库 / 新常驻微服务，不破坏米家会话，不做无必要的成熟模块重写或全栈迁移。

## 为什么采用（边界）

- 新出现的、复杂的、高频或安全敏感的媒体/视觉核心，可以优先评估 Rust：所有权/枚举/`Result`、编译器与 clippy、成熟 crate 生态有利于内存安全与边界清晰。
- AI 代理能借助编译器、clippy 与测试提高效率，但**不会自动消除**业务错误、时间戳/索引语义错误、AI 误判、FFmpeg/ONNX/GPU FFI 风险与异步死锁；"AI 更擅长 Rust" 不是采用理由。
- Rust 代码占比不是 KPI。每个模块按证据准入，按验收结果决定保留、替换或回退。

## 当前状态（Round 53 / v0.36.68）

| 模块 | 位置 | 运行边界 | 默认引擎 | 调用方式 | 回退 | 状态 |
|---|---|---|---|---|---|---|
| 快照 JPEG 完整解码校验 | `crates/kanjia-media-core` | 纯 Rust 库 + CLI `verify-jpeg`（stdin 有界字节 → 有界 JSON） | Go 完整解码（`internal/thumbverify`） | 低频单事件快照修复/发布前校验，≤1 个短生命周期子进程；不在实时帧、列表卡片或 SSE 路径调用 | `thumb_verify_engine: go/rust/auto`；基础设施错误（缺失/协议不兼容/超时/崩溃）自动回退 Go 并计数；Rust 判无效不回退、Go/Rust 分歧阻止切换 | 已发布（Go 默认，Rust 可按配置启用） |

接口约定：`crates/kanjia-media-core` 不链接 FFmpeg/ONNX、不访问数据库/网络/摄像头/任意路径；校验输入上限 16 MiB、4096×4096、1600 万像素，验证超时 2s，输出 ≤4 KiB。共享黄金样例在 `testdata/thumbverify/`，Go 与 Rust 测试读同一组文件。

## 分阶段路线

### Phase 0（R53）：双来源快照恢复 + Rust JPEG 完整解码校验

- 事件快照按"原始录像锚点 → 可信事件短片锚点 → 显式代表封面"恢复；时间来自解码帧 PTS，不用请求时间冒充帧时间。
- 首个 Rust 能力：发布前完整 JPEG 解码校验（关闭 KJ-R53-003 的"只看头部/配置"缺口）。
- Go 保留完整回退；CI/发布构建真实 Rust helper（版本/架构/SHA256、镜像内校验）；性能对照 ≥30 样本，若 Rust 端到端 p95 超过 Go 的 1.1 倍或 100ms 则默认保持 Go。

### Phase 1（R54 候选）：按真实数据选一个用户问题

- 结合 395 条 `recoverable` 短片、运动/AI 事件数据，选一个真实可感知问题：例如已确认的运动误报/重复事件 → 标注采样、混淆矩阵、昼夜/镜头/阴影分层，再把纯像素帧差/区域统计/降噪/质量评分迁到 Rust（同输入/同阈值/同输出，不偷偷改策略）；若运动侧证据不足，则优先短片失败恢复或时间元数据。
- 不迁移模型、不改录制策略/人脸阈值/实时源；运动事件占比不是误报率。

### Phase 2：基于 profile 的视觉热路径

- 例如缩放/色彩转换/前后处理/NMS/几何/质量评分，或受控的短片时序/缓存。
- 先影子运行 → 少量镜头 → 看 p95/p99、CPU/RSS、掉帧、误报/漏报与 AI_TARGET 完整性。
- 高频路径使用批量 ABI 或可复用 worker，不用"每帧一个 CLI 进程"；ONNX Runtime provider 不随意改；Go 负责调度。

### Phase 3：媒体引擎边缘组件

- 帧队列、时间索引、容器操作等有证据的组件可评估纯 Rust 库；不重写 FFmpeg。
- 米家 MIoT/MISS/TUTK/CS2、RTSP、录制、实时、回放等成熟核心不整体迁移；每个替换可切回。

### Phase 4（有条件）：控制面或数据层

- HTTP/async（axum/Tokio）或数据访问（sqlx/rusqlite）仅在 profile、维护性、安全性有明确收益时评估垂直切片。
- 保持 API/鉴权/Schema/SQLite WAL/事务语义与历史数据；单写者，不做双写或新数据库；Go HTTP/SQLite 成熟模块不默认替换。
- Web 端保持原生 ES 模块；Android 保持 Kotlin。仅当浏览器端重计算成为瓶颈才评估 Rust/WASM；不做全栈 Rust 或前端打包器。

## 准入与验收规则

- 每个 Rust 模块必须有：真实用户可见交付、基线/对照、支持矩阵、回退路径、可审计 CI、生产资源上限。
- 性能目标作为门禁而非承诺：热点 ≥15% 提升，或安全/可维护性收益可量化；不能造成全局回归，否则保持 Go 或实验状态。没有测量就不宣称 Rust 更快。
- 不做永久双实现：观察/回滚窗口后决定保留或删除旧实现（不删除用户数据）。
- 每轮报告列出 Rust 采用表：模块、代码/运行边界、默认引擎、Rust 调用/回退计数、测试/性能、发布/部署状态、下一模块准入/拒绝理由。
- 日志/诊断只记 engine、version、protocol、validation_result、elapsed_ms、fallback_reason、counts 等，不记图像、数据库路径、完整 stderr 或敏感信息。
- 依赖安全与许可证门禁：`cargo fmt --check`、`cargo clippy --locked --all-targets -- -D warnings`、`cargo test --locked`、`cargo build --release --locked`、`cargo audit`、`scripts/check_rust_licenses.py`（第三方包必须在 `crates/kanjia-media-core/THIRD-PARTY.md` 列出版本与许可证）。

## Round 54（v0.36.69）：Phase 0.5 时间窗口模块与安全加固

- `kanjia-media-core` 新增纯函数 `timeline` 模块（半开区间归一化/合并/覆盖/缺口分类），与 Go `internal/covcontract`、Python `deploy_guard.coverage_compute` 共用 `testdata/coverage/cases.tsv` 15 个黄金样例与属性测试。
- helper 新增只读诊断子命令 `coverage-batch`（独立协议 `coverage_protocol=1`，单批 ≤50 窗口、每窗口 ≤256 段、输入/输出硬上限）；由部署验收在生产同一批只读样本上与 Python 实现对照，分歧即失败，无样本报 NO_SAMPLE。高频事件 API/SSE/列表路径仍由 Go 本地计算，不调用子进程。
- 安全加固：`media_core_bin` 不可经 Web 设置接口修改（仅部署方配置，必须绝对路径）；helper 执行前校验绝对路径、符号链接解析、普通文件与非 world-writable；Go-only 模式统计不再执行 helper；Rust 计数字段拆分 `go_primary_calls/rust_attempts/reference_calls/infra_errors/timeouts` 并保留旧字段兼容。
- 新增 serde/serde_json（及构建期 proc-macro 依赖），全部列入 THIRD-PARTY.md 并通过 cargo-audit/许可证门禁；`verify-jpeg` 行为与 R53 兼容。
- 本模块为时间窗口正确性与安全边界服务，主交付（AI 目标录像前录修复）仍由 Go recorder/ai 路径完成，Rust 不参与实时帧路径。

## Round 55（v0.36.71）：录像真实性契约、Rust 历史只读对照与 helper 信任边界

- **契约修复**：Go `covcontract`、Python `deploy_guard`、Rust `timeline` 三端把缺口汇总与明细截断分开——`pending_tail_ms` / `unrecoverable_ms` / `pre_missing_ms` 按全部缺口累计，明细数组仍限制 8/16 条；新增多缺口/待写入尾回归与属性测试。
- **Rust 生产对照**：`coverage-batch`（`coverage_protocol=1`）在部署验收中对两套只读队列运行：历史闭合窗口（每镜头最近 3 个已结束 AI_TARGET 窗口，不受容器启动时间过滤）与近期自然窗口；严格校验协议版本、事件 ID 精确集合、无重复/多余、16 个字段逐项一致。分歧即 FAIL，无样本报 NO_SAMPLE，不作为新自然录像验收的替代。
- **安全边界**：helper 信任路径校验新增拒绝符号链接、组/其他用户可写、不可执行文件与可写父目录；`media_core_bin` 仍禁止经 Web 设置修改；Go-only 模式统计不执行 helper。
- **边界不变**：Rust 仍为只读诊断/对照参考，Go 持有生产真相与控制面；时间窗口热路径不调用子进程；不改变 JPEG/时间窗口协议互不绕过原则。
- **下一步准入**：本轮的录像真实锚点/覆盖契约修复仍由 Go recorder/runtime 完成；Rust 的下一阶段准入需在多批真实样本、完整对照与稳定观察后再评估，不以语言占比为目标。

## Round 56（v0.36.72）：录像时钟来源、三端契约 v2 与 Rust 诊断对照

- **契约演进**：`coverage_protocol` 升至 2，新增 `pre_pending_ms` / `pre_state`（satisfied/pending/missing/unknown）；Go `covcontract`、Python `deploy_guard`、Rust `timeline` 三端一致，共享黄金样例扩至 17 行，输入拒绝未知字段与重复/非法事件 ID。
- **Go 只读诊断 CLI**：`kanjiad coverage-reference` 使用与 Rust `coverage-batch`、Python `coverage_compute` 相同的规范化输入，供部署验收做三端同输入对照；仅结构化诊断，不暴露任意文件/命令执行。
- **协议边界**：三端对照严格校验协议号、事件 ID 精确集合、字段类型与全部语义字段；分歧即 FAIL，无样本报 NO_SAMPLE，旧协议 helper 会被明确拒绝并回退。
- **Rust 角色不变**：仍是只读诊断/对照参考，Go 持有生产真相与控制面；本轮未把时间窗口热路径改为 Rust 子进程调用。

## Round 57（v0.36.75）：媒体核验影子与严格契约

- **新增模块**：`crates/kanjia-media-core/src/mediaverify.rs`（`media-verify` 子命令，`media_verify_protocol=1`）对脱敏后的采样点结果做汇总分类（passed/partial/failed/unavailable），与 Go `internal/mediaverify` 的权威判定做影子对照；不接触文件、FFmpeg、路径或网络。
- **契约收紧**：`coverage-batch` 与 `timeline` 的输入拒绝未知字段、缺失必填字段与非法取值；`coverage_protocol` 保持 2（合法输入语义不变）。
- **角色不变**：Go 持有生产真相与控制面（文件、权限、FFmpeg、队列、缓存、冷却）；Rust 仅在低频核验/部署验收路径做影子参考；helper 不可用或分歧不影响 Go 结果，分歧计入状态并暴露。
- **CI**：新增 `coverage-parity` 作业，对编译出的 Go/Rust CLI 与 Python 参考实现做同输入字段级对照与非法信封拒绝测试。
- **状态**：`media-verify` 已完成 LAB 真实媒体验证；生产执行与对照结果见 Round 57 报告。

## Round 60（v0.36.80）：cover-score 低频视觉评分

- **新增模块**：`crates/kanjia-media-core/src/cover_score.rs`（`cover-score` 子命令，`cover_score_protocol=1`）对脱敏的相邻帧亮度网格做局部运动/主体证据评分：最大连通变化区域、前后帧主体不对称判断（出现优先、离场不冒充主体）、全局曝光/静态纹理拒绝。
- **接入方式**：Go 控制面负责媒体读取、解码、候选选择、权限、CAS 发布与队列（单事件、有界候选 ≤6、单并发）；低频候选任务调用 helper 做批量评分，helper 不可用/协议不符/超时则使用 Go 本地同语义算法回退。
- **边界**：不接触文件/路径/网络/模型，不逐帧调用；不是录像/实时/列表路径的依赖。
- **状态**：Rust 单测与门禁通过；生产调用样本与用户可见效果见 Round 60 报告（无授权样本时如实记录 NO_SAMPLE）。

## Round 61 / v0.36.82 — cover-score v2 与默认自动封面

- `cover_score` 协议升级到 2：`prev` 为可选参考帧；缺参考帧返回 `no_reference`（不再
  用全零网格伪造背景）。Go 对整批结果做完整字段/类型/范围/一致性校验后才原子采纳
  （engine=rust）；任何分歧、超时、协议错误保留 Go 参考结果（engine=go，
  shadow=fallback/diverged）。
- 新事件自动封面（有界后台任务）与手动工作台共用候选提取与 Go/Rust 评分链路；
  推荐仅来自 localized_current + present=current + score≥3；自动替换要求 score≥10。
- helper 路径校验补充父目录不可被组/其他用户写；高分辨率网格自适应仍 ≤64×64。
- 生产实际调用仍为低频（候选任务/自动封面任务），非逐帧路径；Go 控制媒体访问、解码、
  调度、CAS 发布与回退，Rust 只接收有界结构化网格。

## Round 61 热修复 / v0.36.83 — 信封协议修正

- cover-score 信封 `protocol` 固定为 1，`cover_score_protocol=2` 表示 v2 语义；Go 侧
  发送与响应校验都按此约定，修复 helper `protocol mismatch` 导致全部回退 Go 的问题。
- 无其他行为变化；整批严格校验、Go 权威与回退语义保持不变。

## Round 61 热修复 / v0.36.84 — 原因码对齐

- Go 参考实现的 cover-score 原因码与 Rust 契约逐项对齐：no_reference、no_change、
  global_change、localized_current、localized_previous、uncertain。
- 无其他行为变化；整批严格校验、Go 权威与回退语义保持不变。

## Round 62 / v0.36.85 — cover-score 结果真实采纳

- 自动封面与手动候选共用 buildCoverCandidates：Rust cover-score 整批返回后，逐项校验 ID、
  有限数值、范围、present 枚举与原因码，再与 Go 参考结果比较（容差 0.01）；通过后整批
  ok/changed/region/present/score/reason 取 Rust 结果（engine=rust、shadow=matched），
  任何分歧/非法值/超时/协议错误整批保留 Go 结果（shadow=diverged/fallback）。
- 手动封面（thumb_manual）优先：自动封面遇到手动标记直接跳过；撤销恢复原封面并保留手动标记。
- Rust 评分只影响事件封面候选排序与证据标签，不改变录像、检测阈值或事件语义。

## Round 63 / v0.36.86 — cover-score 契约保持不变

- 本轮未修改 Rust 代码；Rust cover-score 仍由 Go 在候选构建后整批调用并校验，通过后采纳其分数/原因/主体位置。
- 自动封面的「触发帧同帧运动证据」判定（motion_confirmed）在 Go 侧完成，不依赖 Rust；Rust 缺席或失败时 Go 参考结果继续工作。

## Round 64 / v0.36.87 — cover-score 统一离散决策契约

- **协议**：cover-score 语义协议升至 3（`cover_score_protocol=3`），信封 `protocol=1` 与 coverage=2、media_verify=1 不变。Rust 每行除浮点比值外还返回量化整数与离散分类：`changed_thousandths` / `region_thousandths` / `score_hundredths`、`quality`（motion_nearby | unverified）、`eligible`、`abstain`；Go 不再用浮点容差（旧 0.01）比较，而是逐字段比对离散决策。
- **量化阈值（Go 与 Rust 注释里同一套）**：亮度变化阈值 12；`changed >= 0.01` ⇔ `changed_thousandths >= 10`；`region >= 0.005` ⇔ `region_thousandths >= 5`；`score > 10` ⇔ `score_hundredths > 1000`；`changed * 2 > cells` 判 global_change（abstain=environment_change）；无参考帧 no_reference；无变化 no_change；`present` 仅 current | previous，其余按 uncertain。
- **单一规则函数**：`coverDecisionOf(changedN, regionN, cells, present, haveReference)`（Rust `decide`）同时决定 `quality / reason / eligible / abstain / present / score_hundredths`；候选推荐与自动选择都只按 `eligible && score_hundredths 最大（并列取先）`，手动候选列表推荐与 `autoSelectCover` 同一条件。
- **整批采纳（all-or-nothing）**：`coverAdoptBatch` 先校验协议 / 行数 / ID 序列与重复 ID，再逐行比对全部离散字段与浮点一致性（|float − 量化值| ≤ 1e-9，拒绝 NaN/Inf），最后校验 `recommended`；任一项不符即整批回退 Go 参考决策（engine=go，shadow=diverged）。
- **安全回退原因**（计入 `fallback_reasons`）：helper_absent、input_too_large、encode_failed、timeout、canceled、helper_rejected(exit 2)、helper_panic(exit 101)、helper_failed、output_too_large、invalid_output、protocol_mismatch、row_count、mismatch_*（id / duplicate_id / decision / float / recommended / protocol / row_count）。
- **计数**：`Runtime.CoverScoreStats()`（`coverScoreCounters`）暴露 batches / rows / adopted / fallback / diverged / eligible、reasons、abstains、fallback_reasons、latency_samples / total_us / max_us / avg_us、last_engine / last_shadow / last_fallback。
- **测试**：Rust `cargo test -p kanjia-media-core` 全绿；Go `go test ./internal/runtime -run Cover` 覆盖阈值边界（10‰/9‰、5‰/4‰、score 1000/1001）、previous/uncertain 不可选、no_reference、global_change、非法输入、重复 ID、版本不符、超时/取消、helper 缺席、计数。

## Round 65 / v0.36.88 — 保持协议 3，不扩展 Rust 边界

- 本轮不迁移任何新模块：网络会话、录制、SQLite 访问、删除/清理与录像缺口计算全部留在 Go，Rust 仍只承担 JPEG 完整解码校验与 cover-score 评分两个可选核心。
- cover-score 协议 3、信封 protocol=1、media_verify=1 保持不变；当前封面来源追溯（thumb_hash / thumb_rev / thumb_cur_evidence）在 Go 侧计算与比较，Rust helper 不参与。
- 回放缺口（`/api/recordings/gaps`）与镜头状态证据在 Go 侧由 SQLite 片段表与 lens_state_events 计算，没有把区间相交下沉到 Rust：现有数据量下 Go 侧一次查询 + 合并已足够，下沉只会增加跨语言边界与 IPC 失败路径。
- **Go vs Rust 同工作负载基准：NOT_MEASURED。** 本轮没有改动 Rust 评分路径，也没有新增需要决策下沉的边界；按任务书「仅当自然时做」的条件，没有为凑数字跑一次无对照意义的基准。测量方式与入口保留在 `crates/kanjia-media-core` 的 Rust 测试与 `/api/system` 的 cover_score 延迟样本（latency_samples / total_us / max_us），后续若调整协议或批量规模，再按同一批输入（序列化 + IPC 预热/冷启动，n、p50/p95、CPU/峰值 RSS、输出一致性）补测。
- 发布资产仍包含 Rust helper 的 SHA256 与协议号（release manifest 中 helper 字段），Go 侧 helper 缺席时自动回退参考决策。
