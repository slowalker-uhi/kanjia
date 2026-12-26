# UI/UX 审计 — Round 71

- 产品版本：**v0.37.1**（产品提交 `c41d57ed8484653931a6dfec9368ca691077a793`；tag `v0.37.1` → `64dadc1b24f0b83d8fc66b0f1e70162c12632364`；回填 `c7940242…`）；基线/回滚 v0.37.0（`e2874e2`）
- 本轮性质：只读生产健康审查（v0.37.0）→ 用户确认决策 → **v0.37.1 修复、发布、飞牛生产部署 → 生产 BEFORE/AFTER 截图**。本轮**有** UI 变更（按策略待机状态）。
- 规范依据：`docs/ui-ux-guidelines.md`、`docs/ui-feature-map.md`（Round 71 节已更新）

## 一、结论

- **本轮 UI 变更（v0.37.1，`c41d57e`）**：把不录像、不开检测、停止拨号的 `policy_idle` 相机显示为**中性「按策略待机」**，不再按离线故障处理。入口复用现有组件与入口（总览 Hero / KPI / 状态带 / 镜头卡；设置 → 运维 → 媒体健康徽章与在线设备摘要；点击进入 `/live?lens=`），**未新增页面、导航、按钮或弹窗**。
- **生产 BEFORE/AFTER 均通过**：BEFORE（v0.37.0）108/108、AFTER（v0.37.1）108/108，4 视口 × dark/light × 15 页，`overflow_px=0`、body 溢出 0、console 0、pageerror 0、HTTP 0；AFTER PNG 校验通过、泄露扫描 0。
- **UI 变化已在生产确认**：总览 Hero「全部健康」/「3 路镜头有画面，3 路按策略待机」、3 张待机镜头卡、0 离线；`settings-ops`「3 台按策略待机（非故障）」+ 6 个待机徽章、0 离线徽章；`/api/cameras/health` `policy_idle=true` ×3；open 告警 0（BEFORE 1）。
- **开放 UI P3 沿用**：**KJ-R70-007** 移动端触控目标（`.btn.sm` 28–32 px、`.sw` 38×22 px，低于指南 44×44 px）；**KJ-R70-008** 回放导出抽屉「跨度」与「有效时长」口径文案；工程项 **KJ-R70-009**（`check_frontend_assets.py` 未接 gate/CI）；**KJ-R70-013**（`share.html` 未采集生产截图）仍 NOT_RUN；新增 **KJ-R71-005**（`scripts/testing/theme_test.mjs` 在当前树失败，未修，非 UI 运行时缺陷）。

## 二、v0.37.1 UI 变更

- **`internal/web/dist/assets/js/lensstate.js`**：新增 `OVERVIEW_STATE.STANDBY="standby"`（`OVERVIEW_KEYS`、`OVERVIEW_LABEL.standby="按策略待机"`、`overviewAction` → `/live?lens=`）；`policy_idle && online !== true` 时归为待机。
- **`views/overview.js`**：Hero / KPI / 状态带 / 副行对 standby 中性处理（不计 err/warn/healthyLenses；`overviewIssues` 不生成 issue）。
- **`views/settings/ops-maint.js`**：媒体健康页显示「按策略待机」徽章；在线设备摘要显示「3 台按策略待机（非故障）」。
- **`GET /api/cameras/health`**：相机项新增 `policy_idle`（布尔）；读取镜头失败保持 false（退回旧行为）。
- 设计取舍：只复用已有状态位与卡片，没有新增一级导航或设置项；待机态不进入「故障」颜色/文案/告警。

## 三、BEFORE / AFTER 生产截图与对比

| 项 | 内容 |
| --- | --- |
| BEFORE | 生产 v0.37.0（`e2874e2`），108/108，2026-12-26T04:12:30Z → 04:17:26Z（4m56s），目录 `runs/r71/before-prod/`；`alerts-open-before.json`：1 条 open `camera_offline` camera-4（first 2026-12-24T09:56:12Z，count 5066 @04:17:38Z） |
| AFTER | 生产 v0.37.1（`64dadc1`），108/108，2026-12-26T05:51:17Z → 05:56:14Z（4m57s），目录 `runs/r71/after-prod/`；`verify-after.json`：errors 0、problems []、leaks {} |
| 矩阵 | 4 视口（desktop 1440×900 30 张 / tablet 1024×768 24 张 / mobile 390×844 30 张 / mobile320 320×568 24 张）× dark 54 / light 54 × 15 页（login 4、offline 4、overview 8、live 8、playback 8、playback-multi 8、events 8、event-detail 4、cameras 8、settings-rec 8、settings-face 8、settings-ops 8、settings-acct 8、settings-maint 8、settings-about 8） |
| 异常 | BEFORE 与 AFTER 均 `overflow_nonzero []`、`body_overflow_nonzero []`、console 0、pageerror 0、HTTP 0、expected_http 0 |
| UI 变化确认 | 总览：`ov-hero tone-ok`，Hero「3 路镜头有画面，3 路按策略待机」/徽章「全部健康」，摘要「2 路有画面 · 1 路按 AI 目标策略预缓冲等待（非故障） · 3 路按策略待机（未取流，非故障）」，镜头 KPI 3/6，3 张 standby 卡、0 离线卡，状态带「0 离线」「3 按策略待机」；`settings-ops`：摘要「在线设备 2 / 5 · 3 台按策略待机（非故障）…」，6 个「按策略待机」徽章、0 离线徽章，`visible_errors []`；`/api/cameras/health`：5 相机，`policy_idle` true 3 / false 2 / 缺失 0；open 告警 0（BEFORE 1） |
| 对比 | `runs/r71/after/compare-summary.json`（05:57:32Z）：同名集合 108/108；**83/108 sha256 变化，25 未变**；`overview` 8/8、`settings-ops` 8/8 为 v0.37.1 standby UI 变化；8 条 heading diff 全在 overview：「1 路镜头正在故障，请及时处理」→「3 路镜头有画面，3 路按策略待机」；其余为数据漂移/亚像素/会话时间差异（事件列表、图表、uptime、实时画面、回放时间轴、相机缩略图） |
| 截图包 | `docs/audits/round-71/KANJIA-UI-ROUND-71-v0.37.1.zip`：33,582,017 B，sha256 `6118e7c9418af6e5091c884be1f8245d8782f5e05c22b1814b019001d868137e`；392 entries / 382 PNG（108 before + 108 after + 166 配对，83 对）；`testzip None`、`sums_ok True`、`redacted_all True`、`blurred_total 288`、leak hits 0；结构 `production/before/`、`production/{desktop,mobile,tablet,mobile320}/`、`before-after/`、`production/*.json`、`laboratory/README.md`、`screenshot-index.json`（382 条）、`README.md`、`SHA256SUMS`；不入库（`.gitignore`），交付所有者 |

- 说明：截图对媒体画面做像素模糊、对文本做脱敏，不改布局与业务状态；BEFORE/AFTER 都来自生产真实运行实例（非 LAB、非本地服务）。

## 四、开放 UI P3 与未验证项（沿用）

- **KJ-R70-007**（P3 OPEN/DEFERRED）：移动端部分触控目标低于指南 44×44 px；v0.37.1 未处理。
- **KJ-R70-008**（P3 OPEN/DEFERRED）：回放导出抽屉「跨度」与「有效时长」口径文案；未处理。
- **KJ-R70-009**（P3 OPEN）：`scripts/check_frontend_assets.py` 未接入 `scripts/gate.sh` / `.github/workflows/ci.yml`；未处理。
- **KJ-R71-005**（P3 OPEN/OBSERVING）：`scripts/testing/theme_test.mjs` 在当前树失败（`selector :root missing`，4 pass / 1 fail，v0.37.0 重建 `tokens.css` 为 `:root {` 后即存在）；node 测试（`lensstate_test.mjs` 55 pass、`theme_test.mjs`）未接入 CI。
- **KJ-R70-012**：CSP 仍为 `Content-Security-Policy-Report-Only`（`internal/httpapi/middleware.go:189`）。
- **KJ-R70-013**：`share.html` 未采集生产截图（NOT_RUN，唯一看板 token 哈希不可取回）。
- **未运行 / 未验证**：Safari / Firefox 与真实移动设备渲染；屏幕阅读器朗读顺序；真实触摸手势；自动对比度采样；CSP 强制模式；integration 工作流 browser 验收（均 NOT_RUN）。

## 五、结论

Round 71 以 v0.37.1 交付了一项用户可见的 UI 改进：停止拨号的 `policy_idle` 相机在总览与设置 → 运维 → 媒体健康中显示为中性「按策略待机」而不是离线故障；生产 BEFORE/AFTER 各 108 张、0 异常，UI 变化与 `compare-summary.json` 逐项一致；开放 UI P3（KJ-R70-007/008/009、KJ-R71-005）与 NOT_RUN 项（KJ-R70-013 等）如实沿用。
