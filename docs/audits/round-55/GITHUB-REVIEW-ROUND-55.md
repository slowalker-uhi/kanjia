# GitHub 复核（Round 55）

- 仓库：`https://github.com/slowalker-uhi/kanjia`
- 复核时间：2026-12-21/22 UTC（UTC+8 12-22 凌晨）
- 基线 `main = 1c1f120`（R54 文档提交），产品基线 **v0.36.70**（`53a3042`），交付 **v0.36.71**（`1588aba`），工具提交 `4b1a576`。

## 一、提交与范围

| 提交 | 说明 | 验证 |
|---|---|---|
| `1588abaa237e6dd38a1743c7dfbf6c3a990b31c1` | `fix(recording): media-time first observation anchors, coverage aggregate totals, in-place coverage polling, Rust historical parity and helper path hardening (v0.36.71)` | ci 50859309937 success；release 50859315664 success；integration 50859390839 success |
| `4b1a576f325f0fdd41ffc9317fab8c1189fefd84` | `fix(guard): upload Rust parity payload via SFTP and handle helper output without trailing newline (KJ-R55-005)`（仅 `scripts/deploy_guard.py`，+28/−4） | ci 50864218876 success |

- 产品代码范围（v0.36.70 → v0.36.71）：20 files，+884/−210；全量差异（含文档）：30 files，+3681/−3663。
- 未改：真实录像/事件/人物库/配置；未做 force push / tag 复用 / Release 替换 / 历史改写。

## 二、发布与资产（v0.36.71）

- Release 发布时间：2026-12-21T17:37:30Z，draft=false，7 资产。
- 镜像 tar 214,810,112 B，sha256 `8619cfd851999f3c52cab197ae2051c6468abb365387d2223eea04f64237c2af`
- 独立 kanjiad 21,885,840 B，sha256 `9ddd59536f5e6b82bbc855540976bde145d26058242f5d4cf3f18af443bae837`
- Rust helper 930,832 B，sha256 `f58c89a4923a9542c7f8669b224d2f7f396e9e4bead8e50cf5b5f0366d421ebf`
- manifest：commit `1588abaa…`，runner image `sha256:803ba3ac…`，in-image binary `bed7910fe1aaa2ea…`，in-image helper `f58c89a4…`，helper 版本 `kanjia-media-core 0.1.0 protocol=1 coverage_protocol=1`，版本串 `kanjia v0.36.71 (1588aba) linux/amd64 go1.26.12`。

## 三、生产部署身份

- 部署时间：2026-12-21T17:42:41Z；镜像 `sha256:720a38ceaed6905f4bee83f9a56186673ab23e237e1fa837a5d0850a5ae4bb34`；restarts=0；镜像内二进制与 release manifest 一致（`bed7910f…`）。
- 回滚：v0.36.70（image `84f75684…`）；部署前备份 `kanjia-20261222-014110.db`（`19b1019594704eae`）。
- guard pre 0 failures；guard post 0 failures，`rust coverage parity (historical)` PASS 9 windows，recent NO_SAMPLE。

## 四、审计包与证据

- `CODE-REVIEW-PACK-ROUND-55.zip`：2,661,983 B，1035 条目，快照 1015 文件；范围 v0.36.70 → v0.36.71（产品 20 文件 +884/−210；全量 30 文件 +3681/−3663）。
- `KANJIA-UI-ROUND-55-v0.36.71.zip`：9,787,831 B，90 条目，64 张截图（BEFORE v0.36.70 / AFTER v0.36.71）。
- 证据 JSON：`ui-ai-recording-truth-round-55.json`（60,377 B）。
- 文档提交：`014fbac`（Round 55 文件夹 7 个文件 + 删除 round-54 跟踪文件；ZIP 被 gitignore 不入库），CI run `50870401304` success；记录提交 `14a98a0`（CI run `50870704433` success）。
