# Kanjia v0.36.84 — 封面候选 Rust 评分原因码对齐

v0.36.83 修复了 cover-score 信封协议后，生产探针显示 helper 正常返回，但
`engine=go / shadow=diverged`：Go 参考实现对无前一帧、无变化、全局变化与
局部变化使用的原因码与 Rust `cover-score` 契约不一致（Go 统一归为 `uncertain`，
Rust 返回 `no_reference` / `no_change` / `global_change` / `localized_current` /
`localized_previous`），导致整批严格比较失败、Rust 结果无法采纳。

## 修复
- `internal/runtime/cover_candidates.go`：新增 `coverReasonCode`，与 Rust 契约逐项
  对齐（无参考帧 `no_reference`、无变化 `no_change`、全局变化 `global_change`、
  局部变化 `localized_current` / `localized_previous`，其余 `uncertain`）。
- 新增 `internal/runtime/cover_reason_test.go` 覆盖上述原因码（含 ok=false 的局部结果）。
- 行为不变：整批严格校验后才采纳 `engine=rust`；任何分歧/超时/协议错误保留 Go 结果。
