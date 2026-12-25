# GitHub 审阅 — Round 69

- 审阅时间：2026-12-25（Asia/Shanghai）
- 仓库：`https://github.com/slowalker-uhi/kanjia`（public，default branch `main`）
- 开工基线：`HEAD = origin/main = bb6962c`（`docs: record round 68 docs commit and CI run`）；上一 tag `v0.36.93`（`e499b0a`）；生产运行 `v0.36.93`（`e499b0a`，镜像 `sha256:5f382f8b…`），与 GitHub tag 一致。
- 收尾：产品 tag `v0.36.94` → `eb85c31d896723fdd850d2eba2eae8594c8395d8`；`HEAD = origin/main = 7e2fd38`（docs 提交；docs CI 51740215043）；生产运行 v0.36.94（`eb85c31`，镜像 `sha256:68a68986…d14b`）。

## 一、本轮提交（旧 → 新，均已 push）

| SHA | 类型 | 标题 |
| --- | --- | --- |
| 05c012c | fix(audit) | fix(audit): scrub media tokens and internal hosts from round 68 evidence |
| b7e99c7 | feat(product) | feat(playback): split tail states by day, rework the new-segment refresh and codec capability |
| aa0704e | feat(product) | feat(events): show raw recording writing / unknown / terminal states in the detail dialog |
| dca1611 | docs | docs: round 69 changelog, readme version, feature map and release notes |
| d604062 | fix(product) | fix(persons): classify a canceled list request instead of answering 500 |
| eb85c31 | fix(product)（tag v0.36.94） | fix(events): one bounded read snapshot for the detail 404 diagnostic |
| 5dbea7c | test | test(ui): accept the bounded-retry state when opening an event detail |

- 全部使用 Conventional Commits；product / test / docs 分开提交。
- `bb6962c..HEAD`：26 文件，+3082 / −277（`git diff --shortstat`）。
- `v0.36.93..v0.36.94`：35 文件，+4961 / −5106（含 Round 69 前端/后端/脚本/CI/文档与审计文件替换）。
- 提交正文说明了关键取舍：历史日/今日尾部状态分离、`before_first`、刷新单飞与仅「今日 + 可见」每 10s 轮询、HEVC 三态且 720p 转码只影响当前 pane、跨午夜段按日窗口裁切；事件详情只在可信可播区间显示播放按钮、轮询与列表共享单飞；404 诊断单读事务 ≤800ms 并采样限流；取消请求分类为 499。

## 二、compare 与 tag

- `v0.36.93...v0.36.94`：`ahead_by 12`，`total_commits 12`（`runs/r69/meta/gh-meta.json`）。
- tags：`v0.36.94`（`eb85c31`）、`v0.36.93`（`e499b0a`）、`v0.36.92`（`61bfa0d`）、`v0.36.91`（`213f244`）。

## 三、Release 资产（v0.36.94，publishedAt 2026-12-25T05:38:38Z，7 资产）

| 资产 | 大小 | SHA256 |
| --- | --- | --- |
| kanjia-image-v0.36.94.manifest.json | 900 | `sha256:fa5436c9364e7deeb047bdaa608636f435e74565e841bdd0f88253ad085bb53f` |
| kanjia-image-v0.36.94.tar | 215,092,224 | `sha256:471d7f78236922e8f50c72f9efa8f7f0bfad71b33c4153fdbebcb409d6d55061` |
| kanjia-image-v0.36.94.tar.sha256 | 83 | `sha256:9de3a840af030cba383be31a9201cb66bacaba2b3d84ceb0f57be1767fd5e953` |
| kanjia-media-core-linux-amd64 | 1,026,336 | `sha256:da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| kanjia-media-core-linux-amd64.sha256 | 96 | `sha256:0b43e2dcc2e9e75e8d603fdd173784914a7ca2703f31cc3bafb66478b0a80438` |
| kanjiad-linux-amd64 | 22,595,024 | `sha256:b3c488e1c9a64c44a58d7357db3492b62ba9570f13886023160b00d3eb768b7d` |
| kanjiad-linux-amd64.sha256 | 86 | `sha256:dc7ee0486ffe083a27b240667515125468594d91c878dbb4697167e68dd21893` |

- Release 正文按模板包含：本轮变更（回放尾部按日分状态 / 事件原始录像生命周期 / 取消请求处理 / 事件 404 诊断 / 文档与测试）、升级与备份、兼容性、已知限制、回滚与完整变更链接（见 `runs/r69/meta/gh-meta.json` 的 `release_v0_36_94.body`）。

## 四、CI / Release / Integration

| 工作流 | run | commit | 结果 |
| --- | --- | --- | --- |
| ci | 51724289883 | 05c012c | success |
| ci | 51732903440 | eb85c31 | success（4/4 jobs） |
| release | 51732910077 | eb85c31 | success（7 资产） |
| integration | 51733993239 | eb85c31 | success（wall 05:43:57→05:49:27Z；continuity 05:43:57→06:13:24Z） |
| ci | 51735514982 | 5dbea7c | success（05:56:08Z） |

- 部署：镜像 `sha256:68a68986531b8f3e0aebbc24c3784d15fda278fe2bba3eaf134232fb3c39d14b`，容器 started 2026-12-25T05:42:24Z，restarts 0，healthy；`deploy_guard` pre/post 0 failures；部署前一致性备份 `bk-20261225-134111-v0.36.93` restore-ready（age 2.4s）。
- 回滚：v0.36.93（镜像 `5f382f8b8396`）保留在生产。

## 五、文档与版本一致性核对

- `README.md:5` 当前版本 v0.36.94；`README.md:97` 示例镜像 `kanjia:v0.36.94`。
- `CHANGELOG.md:3` `## v0.36.94`；`docs/release-notes-v0.36.94.md` 存在且标题与 Release 一致；`docs/ui-feature-map.md:697` `## Round 69（v0.36.94）`。
- tag `v0.36.94` 指向 `eb85c31`；Release manifest 的 commit/identity 与 tag 一致；生产镜像内二进制 sha256 与发布二进制一致（`runs/r69` 部署记录）。
- 审计目录 `docs/audits/round-69/` 7 个文件（4 md + 1 证据 JSON + 2 ZIP）；`docs/audits/round-68/` 已从工作区移除（历史在 git）。

## 六、用户可感知变化（Release notes 对应）

- 回放历史日尾部：不再说「正在等待新录像」，改为「已到该日最后一段录像（起–止）」，提供「下一录像日」与「回到最后一段」；首段之前显示「该日录像从 HH:MM:SS 开始」并可跳到首段。
- 回放今日尾部：「等待新录像索引」+ 最近已索引 / 最近成功刷新 + 有证据才写缺口/镜头原因；「刷新新段」同一时间只跑一个请求，按镜头报告 刷新中 / 已有新段 / 暂无新段 / 刷新失败（保留旧数据）。
- 事件详情：原始录像「写入中（已保存 X / 目标窗口 Y）/ 状态未知（未验证）/ 缺失 / 部分保存 / 已封存」，写入完成后同一弹窗就地更新；「刷新录像状态」常驻；不再因未验证就显示「缺失」。
- 取消请求不再产生 500/ERROR；事件 404 诊断有界（单读事务 ≤800ms、采样 30/60s）。

## 七、已知未解决

- KJ-R67-007 / KJ-R68-008：生产偶发事件详情 404 未复现，诊断与有界重试已加强，仍 OBSERVING。
- KJ-R69-006：非录像策略镜头（policy_idle）仍按 30s 拨号重连，cs2 中继失败刷 WARN；无录像损失；本轮未改连接策略。
- KJ-R68-009：告警评估读过期段结尾（P3，生产确认）[存疑]，本轮未复现。
- 生产 Chrome 支持 HEVC，`unsupported` 态仅 LAB 验证（NOT_PROD_VERIFIED）；事件「写入中 → 终态」真实自然样本 NOT_RUN（生产用路由拦截 PROD_SIMULATED 21/21）。
- 本轮新验收脚本（`playback_tail_accept.py`、`event_coverage_live_accept.py`）未接入 `integration.yml`，仅本地 LAB + 生产运行。