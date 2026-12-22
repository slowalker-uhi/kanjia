# Round 56 报告 — 录像时钟来源透明化、前录四态与 Go/Python/Rust 生产对照

时间：2026-12-22 UTC（UTC+8）；基线 **v0.36.71**（`1588aba`，生产 BEFORE）→ 交付 **v0.36.72**（`497d354`）→ **v0.36.73**（`3814eec`）→ **v0.36.74**（`599db86`，生产 AFTER）；工具提交 `27f6851`、`9607e11`。提示文件：`KANJIA-ROUND-56-RECORDING-CLOCK-PROVENANCE-RUST-PARITY-PROMPT.md`。

## 一、用户成果

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 事件详情把推断的首次观测当成真实媒体时刻，未说明证据层级 | v0.36.71：只有 first_seen/coverage，未说明锚点质量与证据来源 | v0.36.72+：新增 `anchor_quality` / `anchor_source` / `anchor_reason`（新目标行 `estimated` / `decode_output_clock`，旧行 `legacy` / `unavailable`）；coverage `evidence=index_only`；UI「本次录像范围」显示「锚点推算」「仅索引证据」并可展开技术细节 | 已发布 **v0.36.72–.74**，生产 image `5b802b47…`（03:19:25Z 启动，restarts=0）；回滚 v0.36.73 `ca3eaf61…` | 生产自然新事件 24032/24033/24038：anchor estimated/decode_output_clock、evidence index_only；BEFORE 32 张（v0.36.71）+ AFTER 32 张（v0.36.74）overflow 0 | 源 PTS 精确映射未做（解码器输入无 PTS，`Frame.At=time.Now()`）；帧级解码证据仍为 index_only |
| 前录只有满足/缺失二态，正在写入时也显示「前录满足」 | v0.36.71：`pre_ok` 只看 pre_missing，未区分 pending；未过滤未闭合/错误片段 | v0.36.72：`pre_state` 四态（satisfied / pending / missing / unknown）+ `pre_pending_ms`，`pre_ok` 仅 satisfied；API 只计 `closed && error==""` 片段；UI 显示「前录待写入 0:03」「未知」 | 同上 | 生产 674 条 ended：satisfied 560 / missing 114；新自然 3 条 satisfied；LAB cases.tsv 17 例含 pre-pending、pre-missing-and-pending-tail；Go/Rust/Python 测试一致 | 帧级解码覆盖验证 NOT_RUN |
| Go/Python/Rust 覆盖计算缺少生产同输入对照 | v0.36.71：仅 9 个历史窗口、字段校验不严；协议 v1 | v0.36.72：coverage_protocol=2、Go `coverage-reference` CLI、严格 envelope/ID/类型/全字段比较、按镜头公平分批；v0.36.73/74 修 Go spans JSON 形状与空数组 null | 同上 | guard post：historical PASS（9 窗口，Go+Rust vs Python，matched_impl_batches=2，diverged=0，infra=0）；recent NO_SAMPLE（34 候选均早于实例启动） | 自然队列无样本；Rust 性能基准未测（NOT_RUN） |
| 覆盖/缩略图刷新会重建 video 打断短片；mixed pending 时轮询提前停止 | v0.36.71：多定时器/`paint()` 重建 DOM；`coveragePending` 只看 status | v0.36.72：单控制器（单 timer + AbortController + in-flight + generation）、退避轮询 2.5s→10s 最多 60 次/300s、超时提示「尚未完成，最后检查时间 + 刷新」；覆盖/缩略图/重试/底部按钮原地 patch，保留 video 节点/currentTime/焦点；跳转时间点击时取最新 | 同上 | UI harness **117/117**（301 播放中 partial+pending→satisfied：video 同节点、currentTime 递增、GET 次数增加；302 pending；303 unknown）；node 97/97；生产自然 mixed pending 未出现 | 生产真实 mixed pending 样本仅 LAB 验证 |
| 证据时序与发布身份 | R55 文档审查 | BEFORE（v0.36.71，32 张）→ 部署 → AFTER（v0.36.74，32 张）；release identity 取自 manifest | 同上 | evidence JSON 记录时间/版本/commit；shots index 时间戳 | — |

## 二、开工基线（只读）

- 仓库：`main = f2d2546`，产品 **v0.36.71**（`1588aba`），CI/Release/Integration 全绿。
- 生产：v0.36.71，image `720a38ce…`，2026-12-21T17:42:41Z 启动，restarts=0；回滚 v0.36.70（image `84f75684…`）；5 相机 / 6 镜头 / 3 个 AI_TARGET 录制镜头。
- 配置未改动：`record_mode=ai_targets`、`ai_fps=2`、`ai_event_gap_sec=20`、`ai_target_pre_sec=5`、`ai_target_post_sec=10`、`ai_target_classes=person/vehicle/pet`、`ai_target_fallback=true`、`thumb_verify_engine=rust`、`supplement_sec=0`。
- 只读扫描（`runs/r56/audit-before.json`，2026-12-22T00:20:31Z）：扫描 5998 条事件，已结束 AI_TARGET 661 —— full 530 / partial 131，pre_missing_any 114，pre_missing p50 0 / p95 5000 / max 5000ms，confirm lag p50 2872 / p95 30514 / max 1205516ms；raw full 653 / partial 8；按镜头 camera-1/lens-1 469（410/59，pre 45）、camera-2/lens-1 97（64/33，pre 32）、camera-2/lens-2 95（56/39，pre 37）；较 R55 的 640 新增 21 条 full（8/7/6）—— 即 v0.36.71 下的自然新事件。

## 三、本轮改动

- **497d354（v0.36.72）**：时钟来源透明化（tracker `FirstMediaMS/LastMediaMS`，runtime 新目标行写 `anchor_quality=estimated` / `anchor_source=decode_output_clock` / `anchor_reason`；旧行 legacy/unavailable）；`pre_state` 四态 + `pre_pending_ms`；覆盖只计 `closed && error==""` 片段；事件详情单控制器 + 原地 patch + pre_state UI + 可折叠技术细节；Rust/Python/Go 契约 protocol v2；Go `coverage-reference` CLI；helper 可信路径硬化（symlink / group-write / 非可执行 / 可写父目录）；guard 历史队列 + 严格三语言比较。
- **3814eec（v0.36.73）**：Go `coverage-reference` 的 `spans` 由对象 `{from,to}` 改为数组对 `[from,to]`，与 Rust/Python 一致；新增 `TestSpansMarshalAsPairs`。
- **599db86（v0.36.74）**：Go 覆盖结果空切片初始化为 `[]`（避免 `null`），与 Python/Rust 一致。
- 工具提交：`27f6851`（guard Go 二进制路径改为 `/opt/kanjia/kanjiad`）、`9607e11`（guard 输出首个分歧实现与错误）。

## 四、门禁与测试

- Go：`BUILD_OK VET_OK TEST_RC=0 RACE_RC=0`（covcontract 1.0s、track 1.0s、thumbverify 1.4s、runtime 62.0s、httpapi 146.7s、store 216.6s）。
- Rust：`fmt` / `clippy -D warnings` / `test`（6 个 timeline 测试）/ `build --release --locked` 通过；版本 `kanjia-media-core 0.1.0 protocol=1 coverage_protocol=2`。
- Python guard：49 tests OK；Node：97 tests pass / 0 fail；UI harness：**117/117**。
- 静态：`check_encoding` 954 文件 0 问题；`check_js_syntax` 27 文件 0 问题；`check_js_imports` 26 文件 / 161 导出 / 0 问题。
- CI/Release/Integration：v0.36.72 ci 50953984961 success、release 50953991358 success、integration 50954064037 success；v0.36.73 ci 50958458740 success、release 50958465401 success；v0.36.74 ci 50960849243 success、release 50960856658 success；工具 27f6851 ci 50958532637 success、9607e11 ci 50960927906 success；最终代码（main 9607e11，含 599db86）integration 50967180529 已于 2026-12-22T03:54:07Z 触发（见 GITHUB-REVIEW-ROUND-56.md 的最终状态）。

## 五、发布与部署

| 版本 | commit | 发布（UTC） | 资产（7 项） | 生产镜像 / 启动 |
|---|---|---|---|---|
| v0.36.72 | `497d354` | 2026-12-22T02:30:06Z | tar 214,820,352 / kanjiad 21,902,224 / helper 948,216 / manifest 853 + sha256 | image `422392bd…`，02:35:17Z，restarts 0 |
| v0.36.73 | `3814eec` | 2026-12-22T02:58:41Z | tar 214,819,840 / kanjiad 21,902,224 / helper 948,216 | image `ca3eaf61…`，03:02:12Z，restarts 0 |
| v0.36.74 | `599db86` | 2026-12-22T03:15:29Z | tar 214,819,840 / kanjiad 21,902,224 / helper 948,216 | image `5b802b47c65e9b344833579fafe8e8cf3170796a541b33aebe22873d165b7644`，03:19:25Z，restarts 0（当前） |

- 回滚：v0.36.73（image `ca3eaf61beb9…`）；备份 `kanjia-20261222-111826.db`。
- guard pre：0 failures。guard post（v0.36.74）：0 failures；historical parity PASS（9 窗口，matched_impl_batches=2，diverged=0，infra=0）；recent parity NO_SAMPLE（34 候选均早于实例启动）；clip queue pending 0 / total 22827 / hard 0 / recoverable 396；files verified 22827/22827（missing 0 / unknown 0）；pipeline 6 lenses 8673 frames stale none；二进制与发布资产一致。

## 六、生产验收

- 部署后扫描（v0.36.74，2026-12-22T03:23:26Z）：扫描 5999，已结束 674（full 543 / partial 131），pre_missing_any 114（历史不变），pre_state satisfied 560 / missing 114，anchor estimated 3 / legacy 671，evidence index_only 674；raw full 666 / partial 8；按镜头 camera-1/lens-1 475（416/59，pre 45，lag p95 17504）、camera-2/lens-1 99（66/33，pre 32，lag p95 65482）、camera-2/lens-2 100（61/39，pre 37，lag p95 33572）。
- v0.36.72 部署后的自然新事件（v0.36.74 部署前）：24032 / 24033 / 24038（person，camera-1/lens-1，last_confirm 02:41:04Z / 02:41:05Z / 02:44:11Z）全部 full、pre_state satisfied、pre_ok true、anchor estimated / decode_output_clock、evidence index_only、clip ready、thumb ready、raw full；required=covered 16008 / 15468 / 15935ms。
- v0.36.74 部署后无新已结束 AI_TARGET 事件 → 自然验收 **NOT_RUN**；近期自然 Rust parity NO_SAMPLE；帧级解码验证 NOT_RUN。
- 截图：BEFORE 32 张（v0.36.71）+ AFTER 32 张（v0.36.74），overflow 0；LAB 9 张 + 合成媒体；UI ZIP：`docs/audits/round-56/KANJIA-UI-ROUND-56-v0.36.74.zip`（9,423,182 B，89 项，64 张截图）。
- 代码审查包：`docs/audits/round-56/CODE-REVIEW-PACK-ROUND-56.zip`（2,711,169 B，1038 项，快照 1019 文件，过滤 7 个审计条目）。

## 七、清理（部署后 / 文档后）

- 本地：移除 `docs/audits/round-55`（12,558,719 B，经 `git rm` 入库删除）、`runs/r55`（432,045 B）、`runs/r56` 中间产物 release72/73/74（各约 237.7 MB）、shots-before（3,098,417 B）、shots-after（3,232,276 B）、lab（3,584,874 B）、`target`（Rust 构建目录 227,352,285 B）及调试脚本；合计 **963,329,543 B**。保留 `runs/r56` 的脚本、日志、audit/flow/ui-harness/cohort/probe JSON 与 `cleanup-manifest.json`。
- 生产：移除镜像 `kanjia:v0.36.70`（84f75684b7ce）、`v0.36.71`（720a38ceaed6）、`v0.36.72`（422392bd95cb）与 `/tmp/kanjia-image-v0.36.72.tar`、`v0.36.73.tar`、`v0.36.74.tar`；保留运行中的 **v0.36.74**（5b802b47c65e，healthy）与回滚 **v0.36.73**（ca3eaf61beb9）；`/vol5` 854G 可用（932G，已用 75G，9%）。
- 云端：清理前 53 个工件 / 5,091,737,689 B → 删除 8 个 / 664,199,642 B（R55 运行 50859309937、50859315664、50859390839、50864218876）→ 45 个 / 4,427,538,047 B；保留 R56 与受保护历史工件。详见 `runs/r56/cloud-cleanup.json`。
- `docs/audits/` 现仅 `round-56`（7 文件）+ `README.md` + `MEDIA-PIPELINE-BASELINE.md`。
- 清理后生产容器 healthy、restarts 0，回滚镜像在位。

## 八、NOT_RUN / 限制

- v0.36.74 部署后的自然已结束 AI_TARGET 事件（观察窗口内无样本）；
- 近期自然队列 Rust parity（34 候选均在当前实例启动前）；
- 新自然事件帧级解码边界验证（evidence 仍为 index_only）；
- 源 PTS 精确锚点映射（当前 honest estimated/decode_output_clock）；
- Rust timeline 生产性能基准、帧级解码性能对比；
- 每镜头 30 条合格样本趋势；
- 生产恶意 helper 攻击测试（仅 LAB 安全测试）。

## 九、下一轮建议

R57：保持只读观察 v0.36.74 下的自然 AI_TARGET 事件，并增加帧级解码验证（首/末帧真实可解码）+ 自然队列 Rust parity 与可复现的 Rust timeline 基准；不扩展新功能。若出现真实缺口，继续优先修复录制真实性。


> 文档提交：ca73e3d（docs(audit): round 56 ...），CI 50969216810 success（2026-12-22T04:16:39Z 完成）。
