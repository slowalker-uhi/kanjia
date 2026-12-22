# v0.36.75 — 事件原始录像抽查、可信前录跳转与三端严格对照

## 新增

- **事件详情「核验原始录像」**：事件详情页可按需对原始录像做低频、只读、有界的抽查（单事件最多 6 个采样点、3 个录像段、总时限 20 秒，全局并发 1，30 秒冷却，结果缓存 5 分钟）。在保留的原始录像段上用 FFmpeg 实际解码出帧，并核对该帧相对时间与索引时间的偏差；结果区分「抽查通过 / 部分核验 / 发现异常 / 无法核验 / 已失效」，始终单独于索引覆盖（`evidence=index_only`）。
- **Go 权威 + Rust 影子对照**：Go 生成用户可见的核验结果；Rust `media-verify` 在相同脱敏输入上计算样本汇总与判定，不一致会计数并展示（`shadow` 状态），不改变 Go 结果；helper 不可用时自动回退 Go。
- **统一规范化输入诊断**：新增只读 `GET /api/events/{id}/coverage-input`，返回与在线事件详情同源（`internal/covinput`）的规范化输入、可读性资格、Go 契约结果与在线覆盖字段，供三端对照与排障使用；不暴露本机路径或原始分段列表。

## 修复

- **前录跳转不再只看 `first_available_ms`**：`pre_saved_from_ms / pre_saved_to_ms / pre_saved_ms` 来自完整可读段与 `[required_from, first_seen)` 的真实交集；`pre_state=satisfied` 且前录完整时才显示「从已保存的前录开始」（推算锚点标注「按推算时间」），前录不完整时显示「从已保存的部分开始（前录不完整）」，无可用前录或锚点不可用时不显示前录跳转。点击时读取最新状态，过期响应不会覆盖新状态。
- **覆盖区状态矩阵与原位刷新**：`none` 不再落入「未知」而丢失缺口摘要；区分 `missing / pending / unknown`、不要求前录、索引覆盖与已抽查；原始录像状态行与普通跳转按钮在刷新时原位更新，不重建 `<video>`、不打断播放。
- **三端对照严格化**：`coverage_protocol 2` 的信封与结果做精确键集合、递归精确类型（拒绝 bool/float 冒充 int）、重复事件 ID/额外字段、输入域校验；Go/Rust CLI 与 Python 参考实现共享同一规范化输入；部署验收从生产 API 取规范化输入做 Go 在线字段 / Python / Rust 三端对照（历史队列与近期队列分开），`NO_SAMPLE` 不再算通过。
- **短片清点共享路径重复引用**：同一文件被多条事件引用时仍计入 Verified/Missing/Unknown（字节只按唯一文件计一次）；`clip_verdicts` 在 `truncated` 之外，`missing > 0` 或 `unknown > 0` 也给出 WARN。
- **Rust 严格输入校验**：`coverage-batch` 拒绝未知字段、缺失必填字段与非法输入；`timeline` 的 `Interval`/`Gap` 拒绝未知字段；版本行新增 `media_verify_protocol=1`。

## 验证

- Go：`covinput`、`mediaverify`、`httpapi`（含规范化输入与详情一致性）、`runtime`、`store` 测试通过；race 通过。
- Rust：`fmt` / `clippy -D warnings` / `test --locked` / `build --release --locked` 通过；新增 `mediaverify` 5 项测试。
- Python：`test_deploy_guard.py` 54 项通过（严格协议、批次选择、库存告警）。
- 三端 CLI 对照：127 个窗口（黄金样例 + 随机样例）字段级一致，30 个非法信封均被 Go/Rust 拒绝；CI 新增 `coverage-parity` 作业。
- UI 夹具 121/121：前录不完整/按推算时间跳转标签、核验按钮、原位「抽查通过/重新核验」。
- 真实媒体 LAB：合成 H.264+AAC 6 秒录像上 `media-check` 实际解码通过，缓存复用与指纹失效、文件移除不通过均验证。

## 兼容

- 仅新增 API 字段与只读接口；旧事件、旧数据库直接可读，缺失字段按 legacy/unavailable 显示。
- `coverage_protocol` 保持 2（仅收紧非法输入校验，合法输入语义不变）；JPEG 校验协议保持 1。
- 原始录像只读抽查，不写回、不转码、不删除原文件；抽查结果不落库，重启后回到「未核验」。
