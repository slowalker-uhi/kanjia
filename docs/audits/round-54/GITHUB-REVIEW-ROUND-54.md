# Round 54 GitHub 复审（GITHUB-REVIEW-ROUND-54）

复审时间：2026-12-21（UTC+8）｜仓库：`slowalker-uhi/kanjia`

## 一、开工基线（实时）

- `main` = `0b66d07`（R53 审计文档），工作区干净；生产 v0.36.68（`9863e62`，镜像 `6e3c64d4…`）。
- 最近 CI/Release（开工时）：ci `50773557095` success（0b66d07）、`50771098493` success（f808b0e）、`50769328404` success（53d3b75）；release `50757466685` success（9863e62）；ci `50757459801` success（9863e62）。
- **integration `50722857426` failure**（c622387，2026-12-21T03:41:07Z）：job wall 失败于 step「page smoke (every route renders)」——`page-smoke.json` `ok:false`，fatal 仅 `#/playback` `anchor:false`（errors/bad_responses/banner 均为空），其余 6 个路由通过；layout sweep 被跳过。根因：`scripts/testing/page_smoke.py` 的 `#/playback` anchor 仍为 `#view .pb-side, #view .timeline, #view .empty`，而 R50 起回放页渲染统一工作区 `#wsBar/#wsGridCard/#wsTlCard/#wsCanvas`。修复见 KJ-R54-005。

## 二、本轮代码范围（prev product → current product / 全量）

- BASE（上一产品版本）：`9863e62`（v0.36.68）；PREV（上一审计文档提交）：`0b66d07`；HEAD：`53a3042`（v0.36.70）。
- 产品提交 2 个：
  - `0a670e4` v0.36.69 — `fix(recording): preserve AI target pre-roll across confirm delay, unify coverage contract, Rust timeline and helper hardening (v0.36.69)`
  - `53a3042` v0.36.70 — `fix(events): union per-lens coverage query range across the whole event list page (v0.36.70)`
- 代码范围（Round 54 product，since v0.36.68 product）：**35 文件，+2059 / −294**；全量（since v0.36.68 含文档）45 文件 +5512/−4512；commit 数 2（全量 5）。
- 主要文件：
  - Go：`internal/runtime/ai.go`、`internal/recorder/recorder.go`、`internal/runtime/runtime.go`、`internal/covcontract/contract.go`（新）+ 测试、`internal/httpapi/event_coverage.go`、`internal/httpapi/handlers_settings.go`、`internal/store/events.go`、`internal/thumbverify/thumbverify.go` + `security_test.go`、`internal/runtime/thumbframe.go`、`internal/config/config.go`、`internal/runtime/ai_targets_test.go`、`internal/runtime/record_policy_test.go`、`internal/recorder/ai_targets_test.go`、`internal/httpapi/event_coverage_test.go`、`internal/httpapi/event_clip_test.go`。
  - Rust：`crates/kanjia-media-core/src/timeline.rs`（新）、`lib.rs`、`main.rs`（`coverage-batch`）、`tests/timeline.rs`、`Cargo.toml`、`Cargo.lock`、`THIRD-PARTY.md`、`scripts/check_rust_licenses.py`。
  - 前端：`internal/web/dist/assets/js/views/events.js`（coverageBlock 重写）。
  - 脚本/测试：`scripts/deploy_guard.py`、`scripts/test_deploy_guard.py`、`scripts/testing/page_smoke.py`、`testdata/coverage/cases.tsv`（新，15 个共享 golden）。
  - 文档：`docs/release-notes-v0.36.69.md`、`docs/release-notes-v0.36.70.md`、`docs/architecture/rust-adoption.md`、`docs/ui-feature-map.md`、`README.md`、`CHANGELOG.md`、`AGENTS.md`。

## 三、CI / Release / 部署身份

| 版本 | commit | CI | Release | 发布资产（7） | 镜像 ID | in-image binary | 启动（UTC） |
|---|---|---|---|---|---|---|---|
| v0.36.69 | `0a670e4` | `50811261935` success | `50811339994` success（2026-12-21T13:32:01Z） | tar 214,809,088 B sha `4e42c7c9…`；helper 930,768 B sha `c2440cfe…`；kanjiad 21,881,744 B sha `64e81f2c…`；manifest 853 B（commit `0a670e4a…`、in_image_binary `3f49a863…`） | `26d42043…` | `3f49a863…` | 13:37:23Z，restarts=0 |
| v0.36.70 | `53a3042` | `50815872742` success | `50815881557` success（2026-12-21T13:57:20Z） | tar sha `3aecaab0…`；helper sha `c2440cfe…`；kanjiad sha `6b0923da…`；manifest commit `53a3042d…`、in_image_binary `180a60f7…` | `84f75684…` | `180a60f7…` | 13:59:51Z，restarts=0 |

- integration workflow dispatch：`50811413485` **success**（v0.36.69 提交后触发，验证 page smoke anchor 修复 KJ-R54-005）。
- 生产当前运行 v0.36.70（镜像 `84f75684…`，binary `180a60f7…`，healthy，restarts=0）；回滚镜像 v0.36.69（`26d42043…`）保留。guard pre/post 均 0 failures。
- 文档提交 `1262c91`（Round 54 审计 7 文件，删除 Round 53 跟踪文件 5 个）CI run `50823174755` **success**；main HEAD 与审计文件一致。

## 四、源码包（CODE-REVIEW-PACK-ROUND-54.zip）

- 大小 2,702,055 B，1,035 条目；`snapshot/` 为 `53a3042` 的 git archive 全量源码（1,014 文件，排除 `docs/audits` 历史 7 文件），含 Rust crate/lock/toolchain/fixtures/tests、Go 源码与测试、前端、guard、workflows、文档与 `testdata/coverage/cases.tsv`；不含 `target/`、真实媒体、数据库或凭据。
- `scope/` 给出 v0.36.68 → v0.36.70 的 product / full diff 统计；`manifest.json` 记录 run/release 元数据与文件 SHA256；`README.md` 说明结构与校验方式。

## 五、结论

- 本轮两个产品提交均已通过 CI 并发布 7 资产（含 Rust helper），生产部署到 v0.36.70；此前失败的定时 integration 已恢复成功。
- 未在 GitHub 上做任何 force push、tag 复用或 Release 替换；历史 release 与标签保持原样。
