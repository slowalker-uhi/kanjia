# GitHub 复核 · Round 36

> 仓库：`slowalker-uhi/kanjia`（public）　采集时间：2026-12-17T06:15:05Z（UTC）
> 采集方式：`gh -R slowalker-uhi/kanjia` 直接访问 API（`repo view`、`release view`、`run list`、`compare`、`tag list`），原始元数据存于 `CODE-REVIEW-PACK-ROUND-36.zip` 的 `meta/` 目录（已脱敏，无凭据）。

---

## 一、远端状态

| 项目 | 值 |
|---|---|
| 默认分支 | `main` |
| 采集时 HEAD（代码） | `4ec6b600d5c65ae0470fa32f18245a8b29a182a3`（`feat(recording): per-lens AI target recording policy … (Round 36)`，2026-12-17T06:03:02Z） |
| 上一提交（R35 文档） | `3706150cadd6f6ae1b683dc80fac0ee21653d4ad`（`docs(audit): round 35 …; remove round 34`，2026-12-17T03:33:10Z） |
| 回滚基线（v0.36.44 代码） | `d183cb34407875514fe7ade3a11f5dd77be85e59` |
| 标签 | `v0.36.45` → `4ec6b60`；`v0.36.44` → `d183cb3`；`v0.36.43` → `ccf3676`；`v0.36.42` → `1a7a8a4` |
| 仓库磁盘占用 | 3753 KB（pushedAt 2026-12-17T06:03:11Z） |

## 二、比较统计（直接来自 GitHub compare API）

| 比较 | 提交数 | 文件数 | 变更 |
|---|---|---|---|
| `v0.36.44`（`d183cb3`）→ `4ec6b60` | 2（R35 文档 `3706150` + R36 代码 `4ec6b60`） | 34 | +4473 / −3134 |
| Round 36 提交 `4ec6b60` 自身 | 1 | 24 | +1959 / −187 |

Round 36 提交 24 个文件：新增 `internal/recorder/policy.go`、`internal/recorder/policy_window_test.go`、`internal/runtime/record_policy.go`、`internal/runtime/record_policy_test.go`、`internal/httpapi/handlers_record_policy.go`、`internal/httpapi/record_policy_test.go`；修改 `internal/recorder/recorder.go`、`internal/runtime/{runtime.go,ai.go,alerts.go,media_health.go}`、`internal/httpapi/{event_coverage.go,event_coverage_test.go,handlers_alerts.go,handlers_cameras.go,router.go}`、`internal/runtime/{ai_targets_test.go,alerts_live_test.go}`、`internal/web/dist/assets/js/lensstate.js`、`views/{cameras.js,events.js,settings.js}`、`CHANGELOG.md`、`docs/release-notes-v0.36.45.md`、`docs/ui-feature-map.md`。

## 三、正式 Release 与 CI

| 项目 | 值 |
|---|---|
| Release | `v0.36.45`，draft=false，prerelease=false，published 2026-12-17T06:05:33Z，target `main` |
| 资产 1 | `kanjia-image-v0.36.45.manifest.json` 620 B，digest `sha256:c98ea7b4a6b35e2f86229f23a8d57b7cf4f81f1a830c677dc2ed1150fd9073e4` |
| 资产 2 | `kanjia-image-v0.36.45.tar` 216,819,712 B，digest `sha256:b3097a0ed144a164c2e787caca032199e3bc6ffad0c8a9ccf62f9e925ff0fba7` |
| 资产 3 | `kanjia-image-v0.36.45.tar.sha256` 83 B |
| 资产 4 | `kanjiad-linux-amd64` 21,262,096 B，digest `sha256:c27ccfbe1555dc142b79bb9b06cc7aed324dc8c05170c3f67aea07f647cdaee7` |
| 资产 5 | `kanjiad-linux-amd64.sha256` 86 B |
| Release 工作流 | run `49988645344`（`release`，tag `v0.36.45`，`4ec6b60`）success，2026-12-17T06:03:13Z → 06:05:36Z |
| CI 工作流 | run `49988638783`（`ci`，main `4ec6b60`）success，2026-12-17T06:03:10Z → 06:07:24Z |
| R35 文档 CI | run `49968592168`（`ci`，main `3706150`）success |
| R35 发布 | run `49965398864`（`release`，`v0.36.44`，`d183cb3`）success；CI `49965392452` success |

工作流分层：`ci` 在 push/PR 上运行构建、vet、全量测试、race、前端语法与导入、govulncheck、候选镜像构建；`release` 在 tag 上先跑测试再构建镜像与二进制、冒烟、生成 manifest 并发布 5 个资产。本轮未改动工作流与发布脚本。

## 四、版本身份三对象核对（回应 R35 遗留差异）

R35 外部复审指出「独立二进制 SHA `561fe90b` 与 manifest `in_image_binary` `d79e54c4` 不同」。本轮按三个对象分别核对，不再混写：

| 对象 | 值 | 核对 |
|---|---|---|
| 独立发布二进制 `kanjiad-linux-amd64` | 21,262,096 B，`sha256:c27ccfbe1555dc142b79bb9b06cc7aed324dc8c05170c3f67aea07f647cdaee7` | 与 Release 资产 digest 一致；本地下载后重算一致 |
| 镜像内二进制（manifest `in_image_binary`） | `64149381cb62bf0c4bc1029d17984bac6359106f821921d1a832201bec8038db` | 来自 Release 工作流构建的镜像 manifest |
| 生产容器内实测二进制 | `64149381cb62bf0c4bc1029d17984bac6359106f821921d1a832201bec8038db` | `deploy_guard post` 实测，与 manifest 一致 |

独立二进制与镜像内二进制由不同构建路径产出（Go 构建 ID/嵌入路径差异），哈希不同属正常现象；判断「生产跑的是这个提交」用三件套：`-version` 打印的版本+提交、镜像内/容器内二进制 sha256 与 manifest 一致、传输 tar 的 sha256 与 Release digest 一致。manifest identity：`kanjia v0.36.45 (4ec6b60) linux/amd64 go1.26.12`；runner 镜像 ID `sha256:dae95a9ba51c77f2194a1dc27aabaada4c6d79d074f173ab23b6e731613291e4`。

## 五、生产部署对账

| 项目 | 值 |
|---|---|
| 部署前版本 | `v0.36.44`（`d183cb3`），镜像 `sha256:2600ec51b62a…` |
| 部署后版本 | `v0.36.45`（`4ec6b60`），镜像 `sha256:688fb93206cc15d86616544870701a00712a50249f9cd8d1f9ff543f4a4f18bb` |
| 容器状态 | Up healthy，restarts=0，Started 2026-12-17T06:08:26Z |
| 部署门禁 | `deploy_guard pre` 0 失败（备份 `kanjia-20261217-140714.db`，SQLite 完整性 ok）；`post` 0 失败（版本、二进制、镜头 5、人物 3、人脸 16、标签 3、录像段 9126→9129、3 个录制镜头推进、无新增 ERROR） |
| 回滚版本 | `v0.36.44` 镜像保留；更早的 `v0.36.43` 已按清理计划移除 |
| 部署前备份 | `/vol5/1000/kanjia/backups/kanjia-20261217-140714.db` 13,893,632 B，SQLite 完整性 ok；26 个历史备份保持不动 |

## 六、源码复核结论（本轮提交）

| 编号 | 复核位置 | 结论 |
|---|---|---|
| KJ-R36-001 | `internal/runtime/ai.go` `targetFirstSeen`/`targetKindOf`；`internal/recorder/recorder.go` `SetLensTargetWindow`/`trimHold` | 已按镜头策略取类别、前录窗口与采样/确认余量；LAB 实测主体出现前 ≥ 配置秒数（8s→8950 ms、6s→6941/6940 ms、5s→5935 ms） |
| KJ-R36-002 | `internal/recorder/recorder.go` `Write`/`afterWrite`/`SetTargetWindow`/`Close`/`Reset`/`resetStateLocked` | 过期在写前检查并记 `target_fail`；窗口变更清空缓冲并关段；关闭/重置清理参数与触发；写失败不报已录成；`target_fail` 告警与 UI 状态 |
| KJ-R36-003 | `internal/runtime/runtime.go` `aiTargetsHealth`/`RecordModeState`/`updateFallbackSince`；`ai.go` `lastSkipMS` | 检测计划与录像计划独立；启动 `starting`；跳过计入进度；读取无副作用；回退滞回要求移动管线可用；计划暂停不告警 |
| KJ-R36-004 | `internal/runtime/media_health.go`；`lensstate.js`；`cameras.js` | 每镜头健康字段补齐；统一 `lensState` 分类；5 秒轮询刷新徽标/计数/健康/状态/规则行而不重建 DOM |
| KJ-R36-005 | `internal/httpapi/event_coverage.go`；`events.js` | 每镜头范围查询、区间并集裁剪、可读文件校验、开放段新鲜写入判定、`clip_state` 筛选一致 |
| KJ-R36-006 | `internal/recorder/policy.go`；`internal/runtime/record_policy.go`；`handlers_record_policy.go`；`cameras.js`；`settings.js` | 每镜头 `settings.record_policy` 存储与校验；`GET/PUT /api/lenses/{id}/record-policy`；镜头卡片规则行与编辑弹窗；公共规则计数摘要 |
| 工作流/发布 | `.github/workflows/*` | 本轮未修改；5 资产、manifest、sha256、冒烟、发布流程与 R35 一致 |

## 七、本轮文档提交

本文件与 `ROUND-36-REPORT.md`、`AUDIT-ROUND-36.md`、`UI-UX-ROUND-36.md`、证据 JSON 同属 R36 文档提交（在代码提交 `4ec6b60` 之后推送），其 CI 运行与结果记录在 `runs/r36/session-checkpoint.md` 与本轮最终汇报中。Round 35 报告目录已按约定从本地移除（历史在 git 历史 `3706150` 中）。

## 八、外部复审（独立视角）结论

- 独立复审访问 GitHub 受限（BLOCKED_ACCESS）时以固定快照 `ccf3676` 为准；本轮直接访问正常，HEAD/compare/tag/Release/CI 均已对上。
- 仍存在的验证缺口：生产逐镜头规则保存/切换与生产 AI 目标正触发未执行（NOT_RUN，登记册 KJ-R36-010）；概览重复提示合并（KJ-UI-R33-006）仍 OPEN。
- 公开包内无真实镜头 ID、内网地址、主机路径、Token、人脸或家庭画面；`CODE-REVIEW-PACK-ROUND-36.zip` 仅含源码白名单与脱敏元数据，`KANJIA-UI-ROUND-36-v0.36.45.zip` 为未跟踪私有交付物。
