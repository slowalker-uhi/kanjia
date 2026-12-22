# v0.36.73 — Go 覆盖诊断输出与 Rust/Python 契约对齐

## 修复

- **Go `coverage-reference` 输出 spans 形状与 Python/Rust 不一致（KJ-R56-003 后续）**：Go 契约结果把 `spans` 序列化为 `{"from","to"}` 对象数组，而 Rust timeline 与 Python 部署验收输出 `[[from,to],...]` 二元组数组，导致生产三端对照在 Go 侧报 divergence。现统一为二元组数组，并增加 JSON 形状回归测试 `TestSpansMarshalAsPairs`。
- **部署验收 Go 参考二进制路径修正（工具脚本）**：`scripts/deploy_guard.py` 的 `COVERAGE_GO_BIN` 指向生产镜像中实际路径 `/opt/kanjia/kanjiad`（原 `/usr/local/bin/kanjiad` 在生产容器不存在，导致三端对照报 UNKNOWN infra）。

## 验证

- Go 快速测试（track/covcontract/thumbverify/runtime/httpapi/recorder/store）通过。
- 生产 guard post：历史与近期队列三端对照结果以真实输出为准。
- 无数据库/API 结构变更；纯诊断输出形状修正。
