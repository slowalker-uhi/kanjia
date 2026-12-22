# UI/UX 审计（Round 57）

- 事件详情「本次录像范围」：coverageBlock 覆盖 full/partial/pending/none/unknown 与零前录；前录文本 满足/待写入/缺失/未知/不要求前录；锚点质量、证据等级（仅索引）与缺失/写入明细。
- 新增「录像抽查」区：未核验/核验中/抽查通过/部分核验/发现异常/无法核验/已失效；显示核验时间、范围、plan/attempted/decoded/failed/unknown/skipped、原因、Rust 影子状态、采样点列表与「查看此点」；按钮「核验原始录像 / 重新核验」仅在存在可读片段时出现。
- 前录跳转：满足且 estimated → 「从已保存的前录开始（按推算时间）」；仅部分保存 → 「从已保存的部分开始（前录不完整）」；无真实交集/未知/不可用 → 隐藏。
- 原地刷新：coverage/raw/jump/抽查结果更新不重建视频节点；单控制器（一次定时器/请求、generation 丢弃旧响应、关闭/切换取消）。
- 验证：真实 Chrome UI harness 122/122（含 304/305/301 抽查、partial/full 前录标签、查看此点）；生产 BEFORE 32 张（v0.36.74）、AFTER 33 张（v0.36.76），桌面 1440、平板 1024、手机 390、320，深浅色，overflow 0；flow-after 含「抽查通过 plan 6 decoded 6 failed 0 unknown 0 Rust 影子 一致」。
- 隐私：截图 opaque 最小遮罩；文本/JSON 中真实镜头 ID/名称/内网地址/主机路径已脱敏；LAB 与 production 目录分开。
- NOT_RUN：200% 缩放 / axe 自动化无障碍；生产自然 mixed pending 状态与轮询转换（仅 LAB）；Rust 生产性能基准。
