# v0.36.74 — Go 覆盖诊断空集合输出对齐

## 修复

- **Go `coverage-reference` 空 `missing` / `gaps` 输出 `null` 而非 `[]`（KJ-R56-003 后续）**：三端对照在真实生产历史窗口上继续发现 Go 输出 `missing=None` 而 Python/Rust 为 `[]`。现在 `Compute` 初始化 `Spans`/`Missing`/`Gaps` 为空集合，JSON 输出始终为数组；`TestSpansMarshalAsPairs` 增加空集合断言。
- **部署验收对照诊断**：`scripts/deploy_guard.py` 在三端对照失败/基础设施异常时附带首个失败实现与错误摘要，便于定位；Go 参考二进制路径使用生产镜像实际路径 `/opt/kanjia/kanjiad`。

## 验证

- Go `internal/covcontract`、`internal/httpapi` 测试通过。
- 生产 guard post 三端对照（历史队列）以真实输出为准。
- 无数据库/API 结构变更。
