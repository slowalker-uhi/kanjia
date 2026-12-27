# v0.37.7 — 事件短片尾缺口标注与运动质量筛选补全

状态：候选版本（本 PR 尚未合并、发布或部署）。本版只改前端：事件详情对可播短片若比事件本体早结束超过 1 秒，在媒体提示中明确标注早了几秒（生产真实样本 3.33 秒）；仅当原始录像 API 证明覆盖整个事件本体、且既有跳转目标落在事件本体起点时，才用已有「去回放此刻」引导查看；明确写入中/未知/部分/缺失/未保留/过期或区间有空洞时不承诺完整，也不说丢录像。短片实际覆盖范围显示到秒；事件页「运动质量」筛选补齐小面积噪声、疑似静态/重复画面、待复核。不改后端、数据库 schema、配置项与接口。

## 一、本版重点

- 事件详情可播短片：`clip_actual_to_ms` 比 `end_ms` 早超过 1000 ms 时，媒体提示显示一次「短片到 HH:MM:SS，比事件结束早 N 秒」（生产样本 3.33 秒）；容差内（≤1000 ms）不提示；`clip_actual_*` 缺失时不下结论。短片信息行与「事件短片」行只保留秒级「实际覆盖 HH:MM:SS–HH:MM:SS」，不重复早结束秒数。
- 完整事件引导只在原始录像 API 证明覆盖整个事件本体、且既有 `bodyJumpInfo` 目标等于事件起点时出现，文案为：原始录像覆盖整个事件，点「去回放此刻」查看。（`raw_status` full 仅为 index_only 索引覆盖，不代表逐帧解码）。明确 writing / unknown / partial / missing / blocked / expired 或 `available_spans` 存在内部空洞时，即使窗口状态为 full 也不视为全覆盖；不承诺完整，也不说丢录像。
- 保持 v0.37.6 的 `bodyJumpInfo` / `covPlayable` 与 `scripts/testing/event_jump_rules.py` 行为不变：没有 spans 时不会因 `raw_status` full 猜事件起点；零时长事件点位入口保持。
- 短片实际覆盖时间由分钟精度改为秒级（`fmtHMS`）；媒体提示里的「跳转回放」改为真实按钮名「去回放此刻」。
- 事件页「运动质量」筛选补齐 `low_area_noise`（小面积噪声）、`static_suspect`（疑似静态/重复画面）、`needs_review`（待复核），复用 `MOTION_QUALITY_LABEL`。

## 二、改动文件

- `internal/web/dist/assets/js/eventnav.js`：新增 `bodyCoverageProven` / `clipTailInfo` / `clipTailHint` / `clipTailSeconds`；不改 `bodyJumpInfo` / `covPlayable`。
- `internal/web/dist/assets/js/views/events.js`：详情短片信息行秒级覆盖；媒体提示按覆盖证据与起点目标分流；`#evQual` 改用 `QUALITY_FILTERS` + `MOTION_QUALITY_LABEL`。
- `internal/web/dist/sw.js`：`CACHE_REV` 升为 `r75-v1`。
- `scripts/testing/eventnav_test.mjs`：新增 10 个用例（尾缺口与单次提示、1 秒容差、缺失 `clip_actual`、非完整状态与内部空洞冲突、v0.37.6 无 spans 行为、覆盖窗口包含判定、写入→full 提示更新、零时长、`#evQual`、sw 缓存）。
- `docs/ui-feature-map.md`、`docs/release-notes-v0.37.7.md`。

## 三、兼容性与回滚

- 数据库 / 接口 / 配置：无变更，无迁移；只消费 v0.37.6 已有字段。
- 前端：原生 ES 模块无构建；`sw.js` 缓存版本 `r75-v1`，旧缓存自动丢弃。
- 回滚：本版尚未发布或部署；如后续部署后回滚，使用上一镜像 `kanjia:v0.37.6`，数据目录无需回退。

## 四、已知限制

- 生产未验证：本版尚未合并/发布/部署，生产 AFTER 截图与生产点击验收 NOT RUN。
- 本地验证：Node `eventnav_test.mjs` 22/22、`eventclip_test.mjs` 6/6、全量 Node 166/166；`check_js_syntax.py` 34 文件 0 问题、`check_js_imports.py` 0 问题、`check_frontend_assets.py` OK、`check_encoding.py` 0 问题；Go 测试 / LAB / 生产 NOT RUN。
- `coverage.available_spans` 后端 12 条截断仍存在；截断或内部空洞导致无法证明覆盖时按「未确认」显示，不承诺完整。
- 其余已知旧问题与本版无关，沿用。
