# CI / 发布 / 部署 · Round 29

版本：`v0.36.35`（`7a54ef3`，本轮未发新版本）　时间：2026-12-15（Asia/Shanghai）

---

## 一、本轮 CI

| run | workflow | 事件 | head | 结果 | 说明 |
|---|---|---|---|---|---|
| 49459766913 | integration | workflow_dispatch | main | **success** | `gh workflow run integration.yml` 手动触发；jobs：wall success。6bba6f0 移除 403 Microsoft 源后的**首次** integration 运行；前一条 49213362319 为 failure（apt 403） |
| 49472202310 | ci | push main | 317a952 | **success** | 本轮代码 `56aadff` + 文档 `317a952` 的 CI（push） |
| 49472225774 | integration | workflow_dispatch | 317a952 | **success** | headSha=317a952，4m14s |
| 49477310407 | ci | push main | 55edc5a | **success** | 收尾文档提交（14:11 探针、lens 别名、CI 状态） |
| 49477343857 | integration | workflow_dispatch | 55edc5a | **success** | 最终 HEAD 的 integration（06:12:53Z 触发，14 步全绿，4m09s） |
| 49451388677 | ci | push main | d8d6299 | success | 上轮文档提交的 CI |
| 49447095976 | ci | push main | fe0863a | success | R28 文档提交的 CI |

本轮代码改动（WS 原型、middleware Hijack、go.mod）已在 `56aadff` 提交推送，本地构建/测试（`go build ./...`、`go vet ./internal/httpapi`、`go test -count=1 ./internal/httpapi` 17.927 s；`check_js_syntax` 22 文件 0）之外，收尾文档提交 `55edc5a`（代码与 `56aadff` 相同）的 ci 与 integration 均 success（见上表）。

## 二、发布 / 部署

- 本轮**无新 tag、无新 Release、无生产部署、无重启**；生产仍为 `v0.36.35`（`7a54ef3`），容器 `kanjia` 自 2026-12-15T01:20:29Z 起 `restarts=0`。
- `6fd0772`（publish 按 release id）仍未被新 tag 运行验证；本轮没有发版需求，未做。
- 发布资产（v0.36.35 五件套）、生产镜像 `.35/.32/.30`、5 个备份均未改动。

## 三、回滚

- `.32` + `091917` 隔离恢复本轮实测通过（见 ROUND-29-REPORT 与 `evidence/restore-evidence-32.json`）：health 200 @682 ms、v0.36.32/a6c24f5、db 计数前后一致、无 schema 迁移、七路由烟测 ok。
- `.30`/`.28` 历史恢复保持 R27/R28 结论，未重复演练。
- 生产/云端本轮未清理任何资产。
