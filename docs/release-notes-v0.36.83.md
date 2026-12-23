# Kanjia v0.36.83 — 封面候选 Rust 评分协议信封修正

v0.36.82 中 Rust cover-score v2 的信封 `protocol` 仍为 1（`cover_score_protocol` 才是 2），
但 Go 侧发送/校验用的是 2，导致 helper 以 `protocol mismatch` 退出，候选任务全部
回退到 `engine=go`（自动封面同样只走 Go）。本热修复把 Go 侧信封协议改回 1，并保留
`cover_score_protocol=2` 的 v2 语义，Rust 评分在候选工作台与自动封面中真正生效。

## 修复
- `internal/runtime/cover_candidates.go`：`coverScoreBatch.Protocol = 1`；校验响应
  `protocol==1 && cover_score_protocol==2`（KJ-R61-001 热修复）。
- 行为不变：整批严格校验后才采纳 engine=rust；任何分歧/超时/协议错误保留 Go 结果。
