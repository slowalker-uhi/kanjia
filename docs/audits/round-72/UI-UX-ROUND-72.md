# UI/UX 审计 — Round 72

- 产品版本：**v0.37.2**（产品提交 `864bd41c421449be24f614802d3408df3b5a43e7` / `aa06d4977f67912f5bf5766236ea4d5361061d60` / `1668fc9b7e55d6173ab90a789177404c80a177d3`；tag `v0.37.2` → `af222f43550ee1597342ff4dc9e4388f1b879e85`；回填 `8be8b8af…`）；基线/回滚 v0.37.1（`64dadc1`）
- 本轮性质：只读生产健康审查（v0.37.1）→ **UI/UX 深度审查与优化（v0.37.2）** → 用户确认 D1（选项 A）→ 发布、飞牛生产部署 → 生产 BEFORE/AFTER 截图。本轮**有** UI 变更，全部是前端（CSS/JS）、前端测试与门禁，**不新增页面或一级导航**。
- 规范依据：`docs/ui-ux-guidelines.md`、`docs/ui-feature-map.md`（Round 72 节已在 `af222f4` 更新）

## 一、结论

- **R72 UI 审查发现 4 类用户可见问题 + 1 项 PWA 小项，全部在 v0.37.2 修复**：① 概览「最近事件」行布局回归（缩略图在上、~130 px、双色条 → 横排 70 px）；② 概览 Hero 与状态带「有画面」口径矛盾；③ 实时墙待机镜头纯黑无说明 + 默认一次性唤醒全部待机镜头；④ 13 组颜色令牌对对比度 < 4.5:1；⑤ `sw.js` 缓存修订号未随版本更新。另有 2 项 UI 文案/语义待定位（KJ-R72-009 相机页告警条、KJ-R72-010 设备页「异地」用词）登记为 P3 OPEN/DEFERRED。
- **收口既有 P3**：**KJ-R70-007** 移动端 44 px 触控热区、**KJ-R70-008** 导出抽屉口径、**KJ-R70-009** 前端门禁接入、**KJ-R71-005** `theme_test.mjs` 失败——全部 FIXED（v0.37.2）。
- **生产 BEFORE/AFTER 均通过**：BEFORE（v0.37.1）108/108（异常全部来自 event 29033 404，KJ-R72-002），AFTER（v0.37.2）108/108、0 overflow / 0 console / 0 pageerror / 0 HTTP；AFTER PNG 校验通过、泄露扫描 0。
- **对比度**：修复前 46/63 对通过（17 FAIL，13 组问题令牌）；修复后 **63/63 PASS**、暗/亮主题 0 失败；生产 tokens.css 与本地一致（sha256 匹配）。
- **触控**：生产 AFTER probe 390/320 各 28 项全部命中（`below_44 []`、`center_miss []`、最小命中 43 px = 44 目标 −1 px 取整）；LAB 29 项 × 2 视口 ≥43×43；390/320 溢出 0。
- **开放/残留**：KJ-R72-009、KJ-R72-010（P3 OPEN/DEFERRED）；320 px 回放页无录像时 `#wsLocState` 徽章被 `.ws-stage-card{overflow:hidden}` 裁切（既有行为，未处理）；`contrast-legacy-*` 的 5 项仅作对照（不在当前用法）；KJ-R70-012 CSP Report-Only、KJ-R70-013 `share.html` 未采集（NOT_RUN）。

## 二、R72 UI 审查发现与修复

| 问题（ID） | 修复前证据（v0.37.1） | 修复（提交） | 修复后验证（v0.37.2） |
| --- | --- | --- | --- |
| 概览「最近事件」行布局回归（**KJ-R72-004**，P2） | BEFORE 概览 8/8：缩略图居中在上、标题在下、行高约 130 px、左侧约 230 px 空白、双色条（`.ev-card` 的 `flex-direction: column` 后加载覆盖 `.ov-ev-row`，`::before` 与 `.ov-ev-bar` 叠加） | `v-monitor.css` `.ov-recent-list .ov-ev-row` 强制 `row`、`::before{display:none}`（`864bd41`） | AFTER probe：1440 双主题行高 70 px / flex row / 缩略图 96×54 在左（thumbRight 956 < bodyLeft 968）/ `::before` none / 单条 3 px；390 62 px（80×46）、320 58 px（68×40）；事件页卡片不变；LAB 同 |
| 概览 Hero 与状态带口径矛盾（**KJ-R72-005**，P2） | BEFORE：Hero「3 路镜头有画面，3 路按策略待机」vs 状态带「0 有画面」「3 录像策略等待目标」；`overview.js:522-526` 把 idle 计入有画面 | `lensstate.js` 新增 `overviewHealthyCopy(counts, totalLenses)`；`overview.js` healthy 分支改用；词表统一「有画面 / 等待目标 / 按策略待机」（`aa06d49`） | AFTER probe：Hero「3 路等待目标，3 路按策略待机」、徽章「全部健康」、摘要「3 路等待目标（按策略预缓冲，非故障） · 3 路按策略待机（未取流，非故障）」、KPI 副行「0 路有画面 · 3 路等待目标 · 3 路按策略待机」、状态带 picture 0 / idle 3 / standby 3；hero_band_consistency match true（overview + overview_light）；LAB 混合 2 picture + 1 idle + 3 standby →「2 路有画面，1 路等待目标，3 路按策略待机」；`lensstate_test.mjs` 5 条断言 |
| 实时墙待机镜头无按需连接提示、默认唤醒全部待机（**KJ-R72-006**，P2；D1=选项 A） | BEFORE live 8/8：3 路待机镜头纯黑 + 角标「连接中」；无按需说明；重试只在「连接中 ↔ 重连中」闪烁；默认选中全部 6 路（含 3 路待机）一次性按需拨号 | `lensstate.js` 新增 `liveStandbyIDs` / `liveDefaultSelection` / `liveTileConnectHint`；`views/live.js` 读 `/api/cameras/health` 的 `policy_idle`（5 s 超时、失败静默回退），默认活跃优先（已保存选择 / `?lens=` 不重排），待机 tile 徽章「按需连接」+ 遮罩「按策略待机 · 正在按需连接，首次连接约需十几秒」，重试「连接超时，正在重试（第 N 次）」，首帧自动回「直播」（`aa06d49`） | AFTER probe：default order 活跃 3 在前、待机 3 在后（active_first true）；standby_hint_titles 3、standby_badge_warn 3、standby_err 0、standby_retry_titles 0；6 s 后 retry 1、hint 2；已保存选择顺序不变且仍有提示；solo `?lens=` 待机镜头 1 格 + 提示；AFTER live 8/8 standby badges [3,3,2,3,2,3,2,3]、hint titles 全 3；LAB 连接中/重试/首帧回直播、390 light 无溢出；`lensstate_test.mjs` 8 条断言 |
| 13 组颜色令牌对对比度 < 4.5:1（**KJ-R72-007**，P2） | 修复前 46/63 对通过、17 FAIL；暗色主按钮 3.68、白字 on `--ok` 2.28/3.30、白字 on `--danger` 3.76、浅色 ok 徽章 4.10、浅色 HUD「直播」4.06、`--faint`/surface-3 4.37/4.09、浅色状态带数字 3.30 | `tokens.css` 新增 `--accent-solid(-hover)`、`--ok-solid(-hover)`、`--danger-solid`、`--hud-ok-ink`、`--hud-err-ink`；调 `--faint`（暗 `#8896aa` / 亮 `#5a6675`）、亮 `--ok`/`--ok-ink`/`--ok-hover`、HUD 色；使用点改令牌（`864bd41`） | **63/63 PASS**、theme-pair failures dark 0 / light 0；min pair dot ok/surface 7.95/5.02；生产 tokens.css sha256 与本地一致；`theme_test.mjs` WCAG AA 令牌对断言（CI 运行）；`contrast-legacy-after.txt` 6/11 仅作对照（5 项不在当前用法） |
| PWA 缓存修订号未随版本更新（**KJ-R72-008**，P3） | `sw.js` `CACHE_REV="r70-v2"`（自 R70 未变）；`SHELL_ASSETS` 未列 `share.css` | `sw.js` `CACHE_REV="r72-v1"`；`SHELL_ASSETS` 加 `/assets/css/share.css`（`aa06d49`） | 部署后 `/sw.js` 静态确认（`sw_has_cache_rev_r72=true`、`sw_has_share_css=true`） |
| 回放导出抽屉口径（**KJ-R70-008**，P3 既有） | 三格「录像段数 / 预计大小 / 有效时长」；有缺口时请求范围完全不显示；「有效时长」与「跨度」口径无说明 | 标签改「实际导出时长」；脚注恒显「请求范围 HH:MM:SS–HH:MM:SS · 按整段对齐后实际导出 M:SS」，缺口/截断另起一行追加（`aa06d49`） | 生产 AFTER probe：`录像段数 2 段 预计大小 3.49 MiB 实际导出时长 1:19 请求范围 18:32:36–18:37:36 · 按整段对齐后实际导出 1:19 含 1 处录像缺口，已自动跳过无录像区间`（has_actual_label / has_range_footnote / has_aligned_duration / has_gap_note 全 true、has_old_label false、导出按钮 enabled）；LAB 无缺口/有缺口两态通过；plan 字段与下载逻辑未动 |
| 移动端 44 px 触控热区（**KJ-R70-007**，P3 既有） | 25 类控件在手机端 <44×44（`.btn.sm` 34、`.btn.icon` 36、`.seg button` 40、`.chip-btn` 40、`.sw` 38×22、checkbox 16×16、`.select-sm` 30、`.acct-btn` 34、`.ov-band-item` 34、回放日期条 36 等） | `@media (hover:none)` 统一收口：不占布局的居中 `::after` 扩展（`max(100%, var(--tap))`）或 `min-height:44`；`.tile .ctl` 布局 44（胶囊 50）；可见轨道/勾选框保持原尺寸（`864bd41` + 后补 3 处级联） | 生产 AFTER probe 390/320 各 28 项全部命中、below_44 []、min hit 43；LAB 29 项 × 2 视口 ≥43×43（settings small select 该页无此控件）；390/320 `scrollWidth-clientWidth=0` |
| 前端门禁接入（**KJ-R70-009**、**KJ-R71-005**，P3 既有） | `check_frontend_assets.py` 与 6 份 node 测试未进 gate/CI；`theme_test.mjs` 4 pass / 1 fail（`selector :root missing`） | `theme_test.mjs` `block()` 空白容忍 + 转义 + WCAG AA 断言；`gate.sh` 常驻 `frontend-assets`、`WITH_NODE=1` 跑 `frontend-tests`（缺 node 记 SKIP）；`ci.yml` 增加 `frontend assets` 与 `frontend tests`（`1668fc9`） | `theme_test.mjs` 6/6 pass；6 套件 **131 pass / 0 fail**；CI run `51930356328` success |

- 防堆叠八问（本轮）：未新增页面、一级导航、按钮、卡片或弹窗——① 复用现有入口（概览最近事件列、Hero/状态带/KPI 副行、实时分屏 tile 徽章与遮罩、导出抽屉脚注）；② 并入现有组件（不新增组件）；③ 未重复展示同一信息（口径统一为三段）；④ 属普通用户高频（概览、实时、回放）；⑤ 设置项未新增；⑥ 不增加操作步骤（D1 选项 A 保留自动唤醒）；⑦ 保持原视觉层级（只改令牌与文案）；⑧ 390/320 无溢出、触控达标。
- 设计取舍：D1 = 选项 A（保留自动唤醒 + 活跃优先排序 + 待机分屏明确提示），不引入点击占位；对比度令牌调整保持现有配色语言，不视为风格改版。

## 三、BEFORE / AFTER 生产截图与对比

| 项 | 内容 |
| --- | --- |
| BEFORE | 生产 v0.37.1（`64dadc1`），108/108，2026-12-26T07:36:37Z → 07:41:29Z（4m52s），目录 `runs/r72/before-prod/`；console 6、HTTP 非预期 3（+ 预期 thumb 404 3）、pageerror 0、overflow 0；异常全部来自 event 29033 404（KJ-R72-002）；`alerts-open-before.json` open 告警 0 |
| AFTER | 生产 v0.37.2（`af222f4`），108/108，2026-12-26T10:28:54Z → 10:33:53Z（4m59s），目录 `runs/r72/after-prod/`；console 0、pageerror 0、HTTP 0、overflow 0、body 0；PNG 108（0 bad/missing/orphan）；`verify-after.json` problems []、leaks {} |
| 矩阵 | 4 视口（desktop 1440×900 30 张 / tablet 1024×768 24 张 / mobile 390×844 30 张 / mobile320 320×568 24 张）× dark 54 / light 54 × 15 页（login 4、offline 4、overview 8、live 8、playback 8、playback-multi 8、events 8、event-detail 4、cameras 8、settings-rec 8、settings-face 8、settings-ops 8、settings-acct 8、settings-maint 8、settings-about 8） |
| 对比 | `runs/r72/after/compare-summary.json`（10:36:38Z）：同名集合 108/108；**104 变化 / 4 未变**（offline 4 张）；`matrix_identical_to_r71=true`；8 条 heading diff 全在 overview（Hero 文案口径变化）；field diffs 117；配对 104 对（`before-after/` 208 张）；像素差异 104 张（阈值 8/通道） |
| 变化归因 | v0.37.2 UI 改动（概览行与 Hero/状态带文案、实时待机提示与活跃优先、导出抽屉文案、对比度令牌、44 px 触控）+ 常规数据漂移（事件列表、图表、uptime、实时帧、回放时间轴、相机缩略图） |
| 截图包 | `docs/audits/round-72/KANJIA-UI-ROUND-72-v0.37.2.zip`：35,804,947 B，sha256 `72aa815ea1e48844013a280b8e9d41da57a3e81f07ec08ea797d68d57bf6ecea`；434 entries / 424 PNG（108 before + 108 after + 208 配对副本，104 对）；索引 424 条；`SHA256SUMS` 433 成员；`testzip ok`、`sums_ok True`、`redacted_all True`、`blurred_total 293`、leak hits 0；结构 `production/before/`、`production/{desktop,mobile,tablet,mobile320}/`、`before-after/`、`production/*.json`、`laboratory/README.md`、`screenshot-index.json`、`README.md`、`SHA256SUMS`；不入库（`.gitignore`），交付所有者 |

- 说明：截图对媒体画面做像素模糊、对文本做脱敏，不改布局与业务状态；BEFORE/AFTER 都来自生产真实运行实例（非 LAB、非本地服务）。LAB 截图与交互状态（待机连接/重试、导出有缺口）在 `runs/r72/verify-local/shots/`，不与生产图混放。

## 四、开放 UI 项与未验证项

- **KJ-R72-009**（P3 OPEN/DEFERRED）：相机页活跃镜头黄色告警条「原因未知 / 尚无恢复录像」——需先查后端 gap/recovery 判定语义，不排除真实录像缺口；本轮只登记。
- **KJ-R72-010**（P3 OPEN/DEFERRED）：设备页待机镜头「未在取流 + 异地」与概览/运维「按策略待机」用词不一致——待核对「异地」字段来源后统一。
- **320 px 回放页 `#wsLocState` 徽章裁切**（既有行为，未处理）：主镜头无录像时「空档/无录像 1 路」徽章 109 px 被 `.ws-stage-card{overflow:hidden}` 裁切；doc/body `scrollWidth-clientWidth` 仍为 0（LAB 实测，非本轮范围，已记录）。
- **`contrast-legacy-*` 5 项**（仅对照）：legacy 11 对中 6 pass / 5 fail（`#11 info / surface` 等不在当前用法），不作为本轮失败；当前实际用法 63/63。
- **KJ-R70-012**：CSP 仍为 `Content-Security-Policy-Report-Only`；本轮未改（延后）。
- **KJ-R70-013**：`share.html` 未采集生产截图（NOT_RUN，唯一看板 token 哈希不可取回）。
- **延后项（本轮未做）**：相机页告警条文案（KJ-R72-009）、设备页用词（KJ-R72-010）、事件页长列表虚拟化、移动事件筛选进一步收口、回放上一/下一段 disabled 态与快捷键逐项验收、导出进度/取消、31 处硬编码颜色、实时墙悬浮控制条遮挡相邻分屏（既有设计）。
- **未运行 / 未验证**：Integration workflow；Safari / Firefox 与真实移动设备渲染；屏幕阅读器朗读顺序；真实触摸手势；200% 缩放；CSP 强制模式（均 NOT_RUN）。

## 五、结论

Round 72 以 v0.37.2 交付了一轮前端体验收口：概览「最近事件」恢复 70 px 横排、Hero/状态带/KPI 副行统一「有画面 / 等待目标 / 按策略待机」三段口径、实时墙待机镜头给出按需连接说明并改为活跃优先（D1 选项 A）、导出抽屉写清请求范围与实际导出时长、13 组对比度令牌修复到 63/63 通过、25 类移动端控件热区收口到 ≥44×44、前端门禁接入 gate 与 CI。生产 BEFORE/AFTER 各 108 张，AFTER 0 异常，UI 变化与 `compare-summary.json` / `probe-ui.json` 逐项一致；开放项 KJ-R72-009/010、320 px 徽章裁切、KJ-R70-012/013 与 NOT_RUN 项如实沿用。
