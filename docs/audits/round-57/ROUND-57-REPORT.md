# Round 57 报告（ROUND-57-REPORT）

交付日期：2026-12-22（UTC+8）。基线 **v0.36.74**（`599db86`，生产 BEFORE）→ **v0.36.75**（`2b4defe`）→ **v0.36.76**（`c91fc31`，生产 AFTER）；工具提交 `83eaaf9`。

## 一、用户成果表

| 用户问题 | 旧行为（v0.36.74） | 新行为与页面入口（v0.36.75/.76） | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 无法确认「索引里有记录」的原始录像是否真能解码 | 事件详情只显示索引状态「原始录像可用」，无抽查入口 | 事件详情「本次录像范围」下方新增「录像抽查」区与「核验原始录像」按钮；展示 未核验/核验中/抽查通过/部分核验/发现异常/无法核验/已失效、采样点（前录/事件/收尾）、实际解码数、锚点来源、证据等级；每个已解码采样点有「查看此点」可跳转 | v0.36.75 `2b4defe` → v0.36.76 `c91fc31`；生产 image `07b5d4f0…`，2026-12-22T10:00:07Z 启动，restarts 0 | 生产只读抽查：23386（partial）passed 4/4、24446（full）passed 6/6，Rust shadow matched；UI harness 122/122；AFTER 截图 33 张 overflow 0 | 采样解码不等于整窗连续帧验证；源 PTS 精确映射仍为 estimated |
| 前录跳转可能落到不存在/不满足的时间，缺失与待写入被混用 | preStartOf 用 first_available 与 start_ms 比较，raw_status=none 返回 0；缺失/待写入/未知显示不清 | 事件详情「从已保存的前录开始（按推算时间）」/「从已保存的部分开始（前录不完整）」；无真实交集时隐藏前录入口；coverageBlock 覆盖 none/未知/零前录矩阵 | 同上 | UI harness 122/122；生产 flow-after 33/33；截图 BEFORE 32 / AFTER 33 | 生产自然 mixed pending 未出现（LAB 验证） |
| 覆盖信息刷新可能重建视频/焦点，或 raw/跳转信息不更新 | refreshCoverage 重建 details；raw 行与 jump 按钮只在 paint 创建 | coverage/raw/jump 原地 patch，单控制器；核验结果原地更新 | 同上 | UI harness 122/122；生产 flow-after 抽查通过 + 查看此点 | — |
| 三端（Go/Python/Rust）覆盖计算一致性与协议严格性 | R56 只比部分字段，Python == 接受 bool/float，envelope 无严格校验 | 同一 canonical 输入 API `/api/events/{id}/coverage-input`；严格类型/envelope/重复 ID/输入域/输出上限；CI coverage-parity job 用真实 Go/Rust CLI 对照 | 同上 | coverage CLI parity OK：3 batches / 127 windows / 30 invalid rejected；guard historical parity PASS 15 窗口（Go API/CLI + Rust vs Python，matched_impl_batches=17） | 近期自然队列 NO_SAMPLE |
| 短片占用统计共享路径漏累计、guard inventory 只看 truncated | 共享引用跳过累计；inventory 不检查 missing/unknown | 共享路径仍累计 Verified/Missing/Unknown，KnownBytes 按文件去重；guard 对 missing/unknown/truncated 给出警示 | 同上 | guard post files 23288/23288 missing 0 unknown 0；clipinventory_test | — |

## 二、基线（生产只读，v0.36.74，2026-12-22T03:23:26Z）

- 扫描 5998，已结束 AI_TARGET 674（full 543 / partial 131），pre_missing_any 114（16.9%），pre_missing p95 5000ms，confirm lag p95 29596ms；raw full 666 / partial 8；pre_states satisfied 560 / missing 114；anchor estimated 3；evidence index_only 674。
- by lens：camera-1/lens-1 475（416/59，pre 45）、camera-2/lens-1 99（66/33，pre 32）、camera-2/lens-2 100（61/39，pre 37）。

## 三、改动

- **v0.36.75 `2b4defe`**：原始录像抽查（mediaverify + `POST /api/events/{id}/media-check`，单并发/冷却/TTL/≤6 点/≤3 段/20s/固定 ffmpeg/文件身份/Rust shadow）；事件详情核验 UI；canonical 输入包 `internal/covinput` 与 `GET /api/events/{id}/coverage-input`；guard 改用 API canonical 输入做 Go/Python/Rust 三端严格对照；严格协议（Go/Rust/Python 精确类型/键集/重复键/上限）与 CI coverage-parity job；短片占用共享路径修复与 guard inventory 判定；前录跳转/coverageBlock/原地刷新修复。
- **v0.36.76 `c91fc31`**：媒体抽查采样点「查看此点」跳转按钮。
- **工具 `83eaaf9`**：guard 读取 eligibility snake_case 键；拆分 Guard RC 后缀与 Rust JSON 输出。
- 版本与文档：CHANGELOG、README、`docs/release-notes-v0.36.75.md`、`docs/release-notes-v0.36.76.md`、`docs/ui-feature-map.md`、`docs/architecture/rust-adoption.md`。

## 四、门禁

| 门禁 | 结果 |
|---|---|
| Go build/vet/test/race | BUILD_OK VET_OK TEST_RC=0 RACE_RC=0（runs/r57/gate.log） |
| Rust fmt/clippy -D warnings/test/build --release --locked | RUST_GATE_OK；version `kanjia-media-core 0.1.0 protocol=1 coverage_protocol=2 media_verify_protocol=1` |
| Python deploy_guard tests | 59 tests OK |
| coverage CLI parity | 3 batches / 127 windows / 30 invalid cases rejected |
| Node tests | 97 pass / 0 fail |
| UI harness | 122/122（runs/r57/ui-harness.json） |
| 真实媒体 mediaverify_lab_test | TestMediaCheckRealMediaPassed PASS（真实 H.264+AAC 6s；plan>0，decoded==plan，缓存复用，指纹变化 stale，删文件不通过） |
| 静态检查 | check_encoding 0；check_js_syntax 27 文件 0；check_js_imports 0；check_secrets no findings |

## 五、发布与部署

| 版本 | commit | CI / release / integration | 发布资产 | 生产 |
|---|---|---|---|---|
| v0.36.75 | `2b4defe` | CI 51020512477 / release 51020524490 / integration 51020761224 success | 7 资产，published 2026-12-22T09:21:57Z；tar 214,872,064 B；in_image_binary `caac73d4…`；helper `fd01b49c…` | image `241b9a5f…`，09:25:28Z 启动，restarts 0 |
| v0.36.76 | `c91fc31` | CI 51027318166 / release 51027325581 / integration 51027409906 success | 7 资产，published 2026-12-22T09:57:04Z；tar 214,872,576 B；in_image_binary `f72b370c…`；helper `fd01b49c…` | image `07b5d4f0…`，10:00:07Z 启动，restarts 0；回滚 v0.36.75 |

- guard pre v0.36.76：0 failures（backup `kanjia-20261222-175907.db`）。
- guard post v0.36.76：0 failures；historical parity PASS（15 窗口，matched_impl_batches=17，diverged=0，infra=0）；recent parity NO_SAMPLE（15 候选均早于实例启动）；clip queue pending 2 / total 23288 / hard 0 / recoverable 415；files verified 23288/23288；pipeline 6 lenses 20166 frames；binary matches。

## 六、生产验收

- 部署后只读扫描（v0.36.76，10:03:57Z）：647 条已结束 AI_TARGET（full 525 / partial 122），pre_missing_any 106，p95 5000ms，confirm lag p95 30514ms；pre_states satisfied 541 / missing 106；anchor estimated 66；evidence index_only 647。
- 新自然事件：24509（person，camera-1/lens-1，10:01:58Z）full、pre_state satisfied、pre_missing 0、anchor estimated、evidence index_only。
- 生产原始录像抽查：23386（partial）passed 4/4；24446（full）passed 6/6；Rust shadow matched；UI flow 显示抽查通过与查看此点。
- 截图：BEFORE 32 张（v0.36.74）、AFTER 33 张（v0.36.76），overflow 0。
- 未执行/未验证见 AUDIT 第五节；历史缺口 106 条仍未回填，KJ-R53-006 保持 OPEN。

## 七、清理

- 本地：移除 `docs/audits/round-56`（12,198,860 B，`git rm` 5 个已跟踪文件）与 `runs/r56`（438,243 B），以及 `runs/r57` 中间产物：release75/76（各约 237.9 MB）、shots-before 3,131,927 B、shots-after 3,315,540 B、lab 3,769,745 B、review 40,065 B、bin 30,803,024 B、`target` 243,437,657 B、mediaverify.test 10,526,392 B；合计移除 **783,396,553 B**。保留 `runs/r57` 的脚本、日志、audit/flow/ui-harness/probe JSON、`cloud-cleanup.json`、`cleanup-manifest.json`。
- 生产：移除镜像 kanjia:v0.36.73（ca3eaf61beb9）与 v0.36.74（5b802b47c65e），以及 `/tmp/kanjia-image-v0.36.75.tar`、`/tmp/kanjia-image-v0.36.76.tar`；保留运行中 v0.36.76（07b5d4f04680，healthy）与回滚 v0.36.75（241b9a5fb42c）。`/vol5` 932G 中 75G 已用，854G 可用。
- 云端：GitHub artifacts 61（5,756,435,227 B）→ 删除 R56 的 25 个 / 2,213,956,459 B → 36 个 / 3,542,478,768 B；保留 R57 的 6 个 run（51020512477、51020524490、51020761224、51027318166、51027325581、51027409906）与受保护旧 run（50872314133、50870704433、50870401304、50864218876、50859390839）。
- 当前 `docs/audits/`：`round-57`（7 个文件）+ `README.md` + `MEDIA-PIPELINE-BASELINE.md`。

- 文档提交：1c644d5（round-57 报告/登记册/证据/清理；CI 51035909358 success）。

## 八、下一轮建议

R58：继续只读观察 v0.36.76 下的自然 AI_TARGET 事件，做帧级首/末帧解码边界验证与近期自然队列 Rust parity；若抽查发现真实 P1（损坏/时间错位/前录丢失）先修根因；否则从可恢复短片（当前 recoverable 415）或运动误报质量中选一个用户影响最大的问题。
