# CI / 发布 / 部署 · Round 29

版本：`v0.36.35`（`7a54ef3`）→ 后续修复 `v0.36.36`（`9d740be`，2026-12-15 发布并部署）　时间：2026-12-15（Asia/Shanghai）

---

## 一、本轮 CI

| run | workflow | 事件 | head | 结果 | 说明 |
|---|---|---|---|---|---|
| 49459766913 | integration | workflow_dispatch | main | **success** | `gh workflow run integration.yml` 手动触发；jobs：wall success。6bba6f0 移除 403 Microsoft 源后的**首次** integration 运行；前一条 49213362319 为 failure（apt 403） |
| 49472202310 | ci | push main | 317a952 | **success** | 本轮代码 `56aadff` + 文档 `317a952` 的 CI（push） |
| 49472225774 | integration | workflow_dispatch | 317a952 | **success** | headSha=317a952，4m14s |
| 49477310407 | ci | push main | 55edc5a | **success** | 收尾文档提交（14:11 探针、lens 别名、CI 状态） |
| 49477343857 | integration | workflow_dispatch | 55edc5a | **success** | 最终 HEAD 的 integration（06:12:53Z 触发，14 步全绿，4m09s） |
| 49480777365 | ci | push main | 9d740be | **success** | v0.36.36 修复+发布文档提交的 CI |
| 49480782728 | release | tag v0.36.36 | 9d740be | **success** | linux-amd64 / image / publish 三个 job 全 success（见第二节） |
| 49451388677 | ci | push main | d8d6299 | success | 上轮文档提交的 CI |
| 49447095976 | ci | push main | fe0863a | success | R28 文档提交的 CI |

本轮代码改动（WS 原型、middleware Hijack、go.mod）已在 `56aadff` 提交推送，本地构建/测试（`go build ./...`、`go vet ./internal/httpapi`、`go test -count=1 ./internal/httpapi` 17.927 s；`check_js_syntax` 22 文件 0）之外，收尾文档提交 `55edc5a`（代码与 `56aadff` 相同）的 ci 与 integration 均 success（见上表）。

## 二、发布 / 部署

Round 29 主体（`56aadff`/`317a952`）**未发新版本、未部署**；随后按用户报告的异网摄像头无法播放问题做后续修复 `v0.36.36`（KJ-UI-R29-002），完整走通发布与部署：

- 修复提交 `227c173`（`internal/web/dist/assets/js/views/live.js`：离线 `stalled` 相机不占 4 路媒体预算；未取流格子显示「离线」或「等待资源」；2 s 定时器重新同步预算），发布文档 `9d740be`，tag `v0.36.36`。
- release run **49480782728**（tag v0.36.36，head 9d740be）三个 job 全 success：`linux-amd64`（`go test ./...` + 构建二进制，21,094,064 B，sha256 `f479ca74fb9a77a898bfe9fab9437633d09153b3435ecc4b01fefeae5de253fe`）、`image`（BuildKit 导出 tar 216,757,760 B，sha256 `3214e59cc4d9d7e0843dd68f0f7f85f5c586d832064a7073b8cfb8d04c8540fb`；同一镜像容器首次改密 + 七路由页面烟测通过）、`publish`。
- **`6fd0772`（publish 按 release id 查草稿）在新 tag 上首次自动闭环成功**（KJ-R28-001 从 CODE_FIXED 更新为已验证）：publish 日志 `assets on the draft: 5 (id 482780980)` → `gh api PATCH draft=false` → `https://github.com/slowalker-uhi/kanjia/releases/tag/v0.36.36`，5 资产（binary、binary.sha256、image tar、tar.sha256、manifest.json），Release published 2026-12-15T06:39:46Z，无人工补步。
- 部署：`scripts/deploy_guard.py pre --backup` 全 PASS（备份 `kanjia-20261215-143755.db`，baseline `runs/r30/deploy-baseline.json`）；tar 上传 → 远端 `sha256sum` 严格 64 hex 比对一致 → `docker load` → `kanjia v0.36.36 (9d740be)` → `.env KANJIA_TAG=v0.36.36` → `docker compose up -d --no-build`；`deploy_guard.py post` 全 PASS（版本、restarts 0、计数 5/3/15/3 保持、3 路录像在写、运行二进制 sha `f846e57d…` 与发布资产一致、无新 ERROR）。
- 生产复验（Playwright，默认 6 路实时墙）：4 路直播（3 路录像镜头 + 在线前台异网镜头，`readyState=4`、`currentTime` 递增），2 台断电相机显示「离线」并释放名额（见 ROUND-29-REPORT 第八节与 `evidence/live-budget-before-after.json`）。
- 生产当前：`v0.36.36`（`9d740be`），容器 `kanjia` running、`restarts=0`；回滚镜像 `.35`/`.32`/`.30` 与备份保留。

## 三、回滚

- `.32` + `091917` 隔离恢复本轮实测通过（见 ROUND-29-REPORT 与 `evidence/restore-evidence-32.json`）：health 200 @682 ms、v0.36.32/a6c24f5、db 计数前后一致、无 schema 迁移、七路由烟测 ok。
- `.30`/`.28` 历史恢复保持 R27/R28 结论，未重复演练。
- 生产/云端本轮未清理任何资产；v0.36.36 部署后回滚目标为 `v0.36.35`（镜像 `sha256:01991fbad184…` 仍在本地）。
