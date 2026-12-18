# v0.36.51 回放画质标注：区分播放转码与分段实际画质

## 改了什么

- **回放画质菜单**：选项改为「480p 兼容转码（省流）」「720p 兼容转码（默认）」「1080p 兼容转码」「原画（原始文件不转码）」，默认 720p 不再让用户误以为是录像的实际画质。
- **所选分段实际画质**：回放页时间轴栏显示当前分段的存储编码、分辨率与码率（如「分段 HEVC 2560×1440 · 520 kbps · 播放 720p 兼容转码（H.264）」），播放方式与存储画质分开显示；切换画质后同步更新。
- 仅前端文案与信息展示，不改变录像、转码或播放行为。

## 验证

- `scripts/check_js_syntax.py` / `check_js_imports.py` / `check_encoding.py` 通过。
- 本地 mock UI harness 51/51 通过（新增 `playback.segment_source_info` 与 `playback.quality_labels` 两项）。
- 生产部署与验收见 `docs/audits/round-40/`。
