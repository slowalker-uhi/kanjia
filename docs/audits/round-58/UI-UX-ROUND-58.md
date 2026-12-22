# UI/UX 审计（UI-UX-ROUND-58）

- 入口：事件列表卡片（原始录像状态文案）、事件详情（原始录像原因、封面重选按钮）、设置/录制（未改）、回放/同步（未改）。
- 状态矩阵：raw_media_state available/partial/writing/missing/unknown；raw_reason_code ok/partial/writing/file_missing/not_recorded/record_disabled/unknown；recording_intent evidence/target/none；封面 thumb_quality motion_nearby/target_present/representative/unverified。
- 卡片：rawText 改为 rawLabel(e)（已保存/部分保存/写入中/缺失/录像已关闭/当时计划未允许/过期/状态未知），不再把 raw_status=none 一律写「原始录像未保留」。
- 详情：rawIndexText 显示状态+原因；封面已就绪时出现「重新选择事件封面」，点击 POST /api/events/{id}/thumb/reselect 后原地刷新；失败保留旧封面。
- 生产截图：BEFORE v0.36.76 33 张（R57 AFTER 复用）、AFTER v0.36.77 33 张；桌面/平板/390/320 × 深色/浅色，overflow 0；真实画面/缩略图使用不透明最小遮罩，文本脱敏。
- 交互验证：真实生产事件 24811 封面重选 202 → 新文件 24811-r1.jpg；新运动事件 24810/24811 raw available/evidence。
- 限制/NOT_RUN：UI harness 未重跑；空封面→含目标封面的真实前后对比未验证；合并卡片状态（KJ-R58-006）未改；归档目录封面候选（KJ-R58-005）未改。
