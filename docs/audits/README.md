# 审计与轮次报告目录

## 约定（2026-12-14 起；2026-12-15 起整合截图包；2026-12-16、2026-12-24 所有者重申）

- **每轮一个文件夹**：`docs/audits/round-NN/`。一轮的所有产物都放在这一个文件夹里，不再平铺在 `docs/audits/` 下，也不把截图包另放 `deliverables/`。
- 一个轮次文件夹里通常包含：
  - `ROUND-NN-REPORT.md` 主报告
  - `AUDIT-ROUND-NN.md` 问题登记册（含历史问题的当前状态，这是跨轮连续性的载体）
  - `UI-UX-ROUND-NN.md` UI/UX 审计
  - `CLEANUP-ROUND-NN.md` + `cleanup-manifest-round-NN.json` 清理记录
  - `AI-DETECTION-ROUND-NN.md` + `ai-evaluation-round-NN.json/csv`（该轮涉及检测时）
  - `CI-ROUND-NN.md`（该轮涉及发布/CI 时）
  - `evidence/` 该轮交付的小体积证据（脱敏后）
  - `KANJIA-UI-ROUND-NN-vX.Y.Z.zip`（该轮生产截图压缩包；`-CORRECTED` 为修正包）——**和报告放在同一个文件夹**。该 ZIP 含真实生产画面，被 `.gitignore` 的 `docs/audits/round-*/KANJIA-UI-*.zip` 忽略，不入库；同目录的报告与 `evidence/` 照常入库。
- **只保留当前轮**：轮次结束后，上一轮的文件夹（报告 + `evidence/` + 截图 ZIP）**整体从本地清除**，`docs/audits/` 只留当前轮（外加 `MEDIA-PIPELINE-BASELINE.md` 这份滚动基线）。历史报告没有消失，它们在 git 历史里；截图 ZIP 不入库，本地删除后不可恢复——删除前确认所有者已经拿到。
- 截图包的构建脚本 `OUT` 直接指到 `docs/audits/round-NN/KANJIA-UI-ROUND-NN-vX.Y.Z.zip`；包内 `README.md`、`screenshot-index.json`、`SHA256SUMS.txt` 是这一包的自我说明。
- **文件数上限 10**（2026-12-16 所有者要求）：一轮的审计文件夹里文件总数控制在 **10 个以内**（含截图 ZIP、源码包、JSON 与子目录内文件）。超出时合并文件：把 CI/AI/清理等文档并入主报告附录，把多个证据 JSON 合并为一个文件（保留原有键名/字段不删必要证据），不要为凑数删掉必要证据。

## 取回历史轮次

```bash
# 列出被删除的历史审计文件
git log --diff-filter=D --name-only --pretty=format: -- docs/audits | sort -u

# 取回某一轮的报告（找到删除它的那个 commit，然后看它的父提交）
git show <commit>^:docs/audits/round-23/ROUND-23-REPORT.md > /tmp/ROUND-23-REPORT.md
```

历史报告里的旧路径（`docs/audits/ROUND-NN-REPORT.md`、`deliverables/screenshots/…` 之类）保持原样，不回改：它们是当时的记录，改成新路径反而会让人以为文件还在。

## 为什么保留登记册

跨轮的问题状态（OPEN / OBSERVING / DEFERRED / CLOSED）靠 `AUDIT-ROUND-NN.md` 里的历史状态表延续。删掉的是**文件摆放**，不是问题本身：新的一轮把上一轮登记册里的条目原样带进自己的表，再追加本轮的新问题。

## 新会话如何查阅（Round 61 起）

- 新会话不依赖旧聊天：先读 `AGENTS.md`（长期规则）、`docs/production-runbook.md`（生产流程），再读当前轮 `docs/audits/round-NN/ROUND-NN-REPORT.md` 末尾的 **NEW SESSION HANDOFF** 一节；那是唯一的交接入口，不另建散落文件。
- 交接里写明：仓库/分支/最新产品与 main 提交、生产版本与镜像、回滚与核对方法、CI/Release/Integration run id、架构与数据流、本轮变更路径、兼容约束、未决问题 ID 与证据等级、环境/工具/网络约束、发布硬门禁、下一轮建议与待观察条件。
- 历史轮次的交接用 `git show <commit>:docs/audits/round-NN/ROUND-NN-REPORT.md` 回查；上一轮文件夹（报告 + 截图 ZIP）已从本地清除，历史报告在 git 里，截图包删除后不可恢复。
