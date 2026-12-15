# 交付物目录

> 2026-12-15 起：每轮的审计报告与截图压缩包**整合在同一个文件夹** `docs/audits/round-NN/` 里，不再放到 `deliverables/screenshots/`。本目录只保留这份说明；旧轮次的截图包已按所有者要求从本地清除（它们从未入库，历史报告在 git 历史里）。

## 现在的规则

- 截图包命名沿用每轮构建脚本的输出名：
  - `KANJIA-UI-ROUND-NN-vX.Y.Z.zip` —— 该轮正式包（生产 BEFORE/AFTER + 交互态 + 合成 LAB）；
  - `KANJIA-UI-ROUND-NN-CORRECTED.zip` —— 事后修正包，保留原始采集时间与版本，并附重新处理说明。
- **位置**：`docs/audits/round-NN/KANJIA-UI-ROUND-NN-vX.Y.Z.zip`，与该轮的报告、`evidence/` 同处一个文件夹。构建脚本的 `OUT` 直接指到那里。
- **不入库**：包里有真实生产画面，只做局部脱敏，不能进公开仓库；`.gitignore` 忽略 `docs/audits/round-*/KANJIA-UI-*.zip`，同目录的 `.md` / `.json` / `evidence/` 照常入库。
- **轮次结束**：上一轮的整个 `docs/audits/round-NN/` 文件夹（报告 + `evidence/` + 截图 ZIP）从本地清除，只保留当前轮；截图 ZIP 删掉即不可恢复，删除前确认所有者已经拿到。历史报告可用 git 历史取回（见 `docs/audits/README.md`）。
- 包内的 `README.md`、`screenshot-index.json`、`SHA256SUMS.txt` 才是这一包的自我说明；交付时把 sha256 与字节数一并写进报告。
