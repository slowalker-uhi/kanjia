# 交付物目录

## screenshots/ —— 所有轮次的截图压缩包都放这里

命名沿用每轮构建脚本的输出名：

- `KANJIA-UI-ROUND-NN-vX.Y.Z.zip` —— 该轮正式包（生产 BEFORE/AFTER + 交互态 + 合成 LAB）；
- `KANJIA-UI-ROUND-NN-CORRECTED.zip` —— 事后修正包（例如 R19、R23 的脱敏返工），保留原始采集时间与版本，并附重新处理说明。

规则：

1. **每轮结束把包放进这个文件夹**，不要再散落在 `runs/rNN/` 下。构建脚本的 `OUT` 直接指到 `deliverables/screenshots/`。
2. **不入库**。包里有真实生产画面，只做局部脱敏，不能进公开仓库；`.gitignore` 忽略 `deliverables/screenshots/`，只有本 README 被跟踪。
3. **清理时保护当前轮**。清理脚本只删本轮自己产生的中间产物（采集目录、`zip-stage`），不删这里的包；要删旧包必须先确认它不再是交付物（所有者已收到、或已被修正包取代）。
4. 包内的 `README.md`、`screenshot-index.json`、`SHA256SUMS.txt` 才是这一包的自我说明；交付时把 sha256 与字节数一并写进报告。

## 现有包

| 轮次 | 文件 |
|---|---|
| 13–24 | `KANJIA-UI-ROUND-13…24-*.zip`（含 R17、R19、R23 的 CORRECTED 版本），共 15 个包、344,015,284 B，2026-12-14 逐一 CRC 校验通过 |

历史轮次的包保留在这里，方便回溯；它们不在 git 里，删掉就没了，所以删除前先确认所有者已经拿到。
