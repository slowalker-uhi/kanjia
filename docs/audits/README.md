# 审计与轮次报告目录

## 约定（2026-12-14 起）

- **每轮一个文件夹**：`docs/audits/round-NN/`。一轮的所有产物都放在里面，不再平铺在 `docs/audits/` 下。
- 一个轮次文件夹里通常包含：
  - `ROUND-NN-REPORT.md` 主报告
  - `AUDIT-ROUND-NN.md` 问题登记册（含历史问题的当前状态，这是跨轮连续性的载体）
  - `UI-UX-ROUND-NN.md` UI/UX 审计
  - `CLEANUP-ROUND-NN.md` + `cleanup-manifest-round-NN.json` 清理记录
  - `AI-DETECTION-ROUND-NN.md` + `ai-evaluation-round-NN.json/csv`（该轮涉及检测时）
  - `evidence/` 该轮交付的小体积证据（脱敏后）
- **只保留当前轮**：轮次结束后，上一轮的文件夹从工作区移除，`docs/audits/` 只留当前轮（外加 `MEDIA-PIPELINE-BASELINE.md` 这份滚动基线）。
- 历史轮次并没有消失，它们在 git 历史里。

## 取回历史轮次

```bash
# 列出被删除的历史审计文件
git log --diff-filter=D --name-only --pretty=format: -- docs/audits | sort -u

# 取回某一轮的报告（找到删除它的那个 commit，然后看它的父提交）
git show <commit>^:docs/audits/ROUND-23-REPORT.md > /tmp/ROUND-23-REPORT.md
```

历史报告里的旧路径（`docs/audits/ROUND-NN-REPORT.md` 之类）保持原样，不回改：它们是当时的记录，改成新路径反而会让人以为文件还在。

## 为什么保留登记册

跨轮的问题状态（OPEN / OBSERVING / DEFERRED / CLOSED）靠 `AUDIT-ROUND-NN.md` 里的历史状态表延续。删掉的是**文件摆放**，不是问题本身：新的一轮把上一轮登记册里的条目原样带进自己的表，再追加本轮的新问题。
