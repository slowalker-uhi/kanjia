# UI/UX 审计 — Round 70

- 产品版本：v0.37.0（产品 commit `8e9336bb1d4e72bbd573733017fdd1f134d5a3f0`；tag `v0.37.0` → `e2874e24…`）；基线 v0.36.94（`eb85c31d…`）
- 审计对象：整站前端重构——8 个模块化样式表与设计令牌、App Shell（6 项桌面顶栏 / 手机 5 槽底栏 + 「更多」Sheet）、概览 / 实时 / 回放 / 事件 / 设备 / 设置 / 运维视图、分享页与离线页
- 规范依据：`docs/ui-ux-guidelines.md`（三层信息、状态词表、WCAG 2.2 基线、44 px 触控目标、视口矩阵与 1 px 溢出判据）、`docs/ui-feature-map.md`（Round 70 起更新）
- 截图：生产 BEFORE 48 张（v0.36.94）→ 生产 AFTER 108 张（v0.37.0，4 视口 × dark/light × 15 页）+ 交互 28 张；打包在 `KANJIA-UI-ROUND-70-v0.37.0.zip`

## 一、覆盖矩阵（BEFORE → AFTER）

| 页面 / 状态 | BEFORE（v0.36.94） | AFTER（v0.37.0） | 视口 |
| --- | --- | --- | --- |
| 导航外壳 | 桌面顶栏 7 Tab（概览 / 实时 / 回放 / 事件 / 相机 / 运维 / 设置）+ 连接/账号 chip/主题/登出；手机底栏 5 槽 +「更多」居中 modal（仅相机 / 运维 / 设置 3 项） | 桌面 6 项（概览 / 实时 / 回放 / 事件 / 设备 / 设置）+ 后台流胶囊 + 连接状态 + 主题切换 + 账号 Popover（账号与安全 / 系统运维与诊断 / 关于与版本 / 退出登录）；手机 48 px 顶栏 + 5 槽底栏（概览 / 实时 / 回放 / 事件 / 更多）+「更多」底部 Sheet（设备、设置、系统运维与诊断、外观主题、账号与安全、退出登录） | 1440×900、1024×768、390×844、320×568，dark/light |
| 概览 | 6 张等权 KPI 卡；24h 柱状图切换主题不重绘；无直达实时/回放主行动 | Hero 健康横幅（相机/录像/告警一句话 + 查看实时/打开回放 + 未恢复告警可确认）+ 4 KPI + 摄像头健康清单 + 24h 事件柱状图（随主题重绘）+ 最近事件 | 同上 |
| 实时 | 控制条选项多（布局/静音/画质/编码/巡航/复用/统计）；PTZ 浮层风格不统一 | 统一控制条（宫格分段、镜头筛选；右侧全局画质与「显示与传输」Popover）；16:9 `--media-matte` 舞台；HUD 状态与操作浮在画面底部；PTZ 摇杆常驻右下 | 同上 |
| 回放 | 顶部/底部 4–5 层控件挤压舞台；缺口与导出用居中 Modal | 剧场三段（页头 + 视频舞台 + 控制条）；日期导航 + 更多 Popover；上一/下一录像段（`GET /api/recordings/neighbors`）；缺口/事件/导出抽屉（导出先 `/api/export/plan` 预览段数/大小/时长/跨度）；多路 `playback-multi` | 同上 |
| 事件 | 页头 + 筛选 + 折叠筛选 + 折叠直方图 + 状态带 + 批量条占满首屏；详情 Modal 超长；浅色直方图配色失效 | 双行筛选（类型分段、时间范围、搜索、SSE 状态）+ 浅色适配密度直方图 + 2 行卡片 + 底部浮动批处理条 + 侧滑详情抽屉（桌面 620 px / 手机全屏，3 Tab：事件总览 / 封面工作台 / 诊断） | 同上（`event-detail` 在 AFTER 中为 desktop 1440×900 + mobile 390×844 × dark/light，共 4 张；BEFORE 为 desktop/mobile 各 1 张） |
| 设备 | 长表格；离线/非录像镜头请求 `/api/preview` 返回 503 破图（BEFORE 3 图） | 一级设备卡片 + 镜头行（录像/检测开关、画质状态）+ 镜头配置抽屉（录像模式、AI 目标规则、画质、运动检测、仅 RTSP 的地址与预览）+ 添加设备表单；离线/停用/非录像镜头改为占位文案，不再请求 503 预览 | 同上 |
| 设置 | `settings.js` 3,694 行 14 分区；运维与设置职责重叠；窄屏开关 4 px 溢出（新设计中间态） | 壳 + 5 领域子模块（`storage` / `intelligence` / `media-integration` / `account` / `ops-maint`），15 分区；运维并入 `#/settings?sec=ops`（媒体 / 磁盘 / 审计 3 Tab）；`#/ops` 兼容重定向；390/320 溢出 0 | 同上 |
| 分享页 / 离线页 | `share.html` 无主题预初始化与切换；`offline.html` 硬编码暗色 | `share.html` 主题预初始化 + 主题切换按钮 + 事件颜色读 `--ev-*`；`offline.html` 双主题；`manifest.webmanifest` 快捷方式改为 `#/playback?mode=multi` | 分享页未采集生产截图（KJ-R70-013）；离线页 `offline` 4 视口 × 2 主题（LAB + 生产 AFTER 含 offline） |
| 登录 / 改密 | 风格与主体不统一 | 统一到设计系统；设置页改密载荷修复（KJ-R70-001）；登录页 AFTER 4 张（4 视口 × 2 主题） | 同上 |

## 二、视觉体系与设计令牌

- **8 个模块化样式表**（按加载顺序）：`tokens.css` → `base.css` → `layout.css` → `components.css` → `v-monitor.css` → `v-events.css` → `v-playback.css` → `v-admin.css`；删除单体 `app.css`（1,441 行）。`sw.js` 预缓存同一清单；`index.html` / `share.html` 引用与文件一致（`scripts/check_frontend_assets.py`：9 stylesheets / 179 tokens 通过）。
- **唯一色值来源**：`tokens.css` 是唯一允许原始 `#hex` / `rgb()` 的文件（`check_frontend_assets.py` 强制）；浅色主题在 `:root[data-theme="light"]` 覆写。视觉方向「静谧安防工作台」：Dark 默认 + Light（暖纸底 `#f5f4f0` + 纯白卡片）。
- **令牌分组**：表面 `--bg/--bg-elev/--surface/--surface-2/--surface-3/--surface-hover/--media-matte`；边框 `--line/--line-2/--line-3/--line-invert`；文字 `--text/--text-soft/--dim/--faint`；品牌与语义 `--accent*`、`--ok*`、`--warn*`、`--danger*`、`--info*`；事件 `--ev-*`（WCAG AA 目标）；图表/时间轴 `--chart-*`、`--tl-*`；媒体 HUD `--media-hud-*`、`--scrim`、`--overlay`、`--topbar-bg`；间距 4 px 基线 `--sp-1..10`；圆角 `--r-xs/sm/md/lg/pill`；字号 `--fs-2xs` 11 px … `--fs-2xl` 26 px；z-index 阶梯 `20/40/60/80/100/120`。
- **统一组件**：`ui.js` 新增 `drawer()`（桌面右侧 440–640 px，手机底部全屏 Sheet，ESC + 焦点陷阱）、`popover()`（锚定浮层，同时只开一个）、`statusBadge()`、`emptyState()`；所有新增控件复用原生 `<button class="btn sm ...">`、`.seg`、`.field`、`.sw`、`.card`、`.kv` 等既有类，不新增一套样式。
- **主题切换契约**：`theme.js:41` 广播 `kanjia:themechange`（保留旧 `kanjia:theme`）；`util.js:113` 失效调色板缓存；`overview.js` / `events.js` / `playback.js` / `timeline.js` / `share.js` / `main.js` 订阅重绘；`index.html` / `share.html` 在 CSS 之前同步预置 `data-theme` 与 `meta[name=theme-color]`（零闪烁）。

## 三、双主题（dark / light）

- 生产 AFTER 108 张中 dark 54 / light 54，覆盖 15 页 × 4 视口；`overflow_px=0`、console 0、pageerror 0、HTTP 0。
- 实测主题切换（verify `theme_toggle`）：`before=dark → after=light`，`chart_changed=true`（概览柱状图画布像素变化）、`chart_restored=true`（切回深色还原）；`events.density_canvas_changed=true`（密度直方图重绘）。
- 视频区在浅色主题仍用 `--media-matte` 深色底与 `--media-hud-*` 半透明深色 HUD，避免画面与控件反差下降；`share.html` 通过 `--ev-*` 读取事件色。
- **未验证**：没有做逐元素自动对比度采样（NOT_RUN）；令牌设计契约写明正文 ≥4.5:1、大字号 ≥3:1，但本轮报告不据此宣称「符合 WCAG」。

## 四、信息三层与导航

- **一级（直接显示）**：概览 Hero 健康横幅与 4 KPI；实时视频舞台与 HUD；回放视频舞台、控制条与时间轴/底部 Dock；事件卡片列表首屏（2 行卡片）；重要告警可在概览横幅内确认。
- **二级（抽屉 / 浮层 / 详情）**：事件详情抽屉（总览 / 封面 / 诊断）、事件筛选抽屉（手机）、回放日期 Popover / 更多 Popover / 缺口与事件列表抽屉 / 导出抽屉、设备镜头配置抽屉、添加设备表单、账号 Popover、手机「更多」Sheet。
- **三级（收纳）**：设置 15 个分区按 5 个子模块折叠；运维（媒体 / 磁盘 / 审计）并入 `#/settings?sec=ops`；诊断信息进入事件详情第 3 个 Tab。
- **导航变更**：顶栏 7 → 6 项（「设备」取代原来的「相机」，「运维」并入设置）；`#/ops → #/settings?sec=ops`（保留 `tab=media|disks|audit`）；`#/sync → #/playback?mode=multi`（既有）；手机底栏 5 槽 +「更多」Sheet（由居中 modal 升级为底部 Sheet，新增主题切换、账号与安全、退出登录）；版本号 `#ver` 元素保留（移到品牌提示、账号 Popover、更多 Sheet、设置→关于），脚本与诊断仍可读取。
- **反堆叠八问**：本轮新增的是抽屉/浮层与整合后的运维分区，未新增一级导航或独立页面；设置子模块是原 14 分区的拆分而非新增设置项；未加占位按钮或假成功状态（verify `expected_404=[]`，`export_plan` 先预览再确认）。

## 五、状态词表与无障碍

- **状态区分**：空态（`emptyState`）、状态徽标（`statusBadge`）、加载中、失败重试、离线断开、占位文案（非录像镜头预览）、未恢复告警等沿用 `docs/ui-ux-guidelines.md` 状态词表；离线/停用/非录像镜头不再显示 503 破图而是占位文案。
- **键盘 / 焦点**：抽屉与浮层为原生按钮 + Tab 顺序；`drawer()` 有焦点陷阱与 ESC 关闭，`popover()` 同时只开一个（verify 交互：打开/关闭、`drawer_closed=true`、`filter_drawer_closed=true`、`pb_more_popover` 通过）。
- **触控目标（实测缺口，KJ-R70-007，P3）**：`verify_ui.py` 的 `smallTargets` 在移动端高密度出现——dark/390 共 71 个、dark/320 共 73 个（light 同数），主要来自 `.btn.sm`（28–32 px 高）、`.sw` 开关（38×22 px）、`<input>` 复选/单选框（16×16）与品牌链接（28 px 高）；`docs/ui-ux-guidelines.md:99` 要求手机端 ≥44×44 px。本轮未在 192 页审计中判失败，登记为 P3 OPEN/DEFERRED，下轮评估用触控区扩展（`::before` 或最小点击区）达到 44 px 而不改变视觉尺寸。
- **对比度**：见第三节，未做自动采样（NOT_RUN），不作 WCAG 符合声明。
- **屏幕阅读器 / 真实触摸手势**：NOT_RUN。

## 六、截图矩阵与溢出实测

- **BEFORE（v0.36.94，`eb85c31`，10:55:37Z）**：48 张 = 4 视口 × 11 页（overview / live / playback / sync / events / cameras / ops / settings-rec / settings-face / settings-maint / settings-about）+ login 2 + event-detail 2；BEFORE 溢出 390/320 均为 0（旧页面的 4 px 溢出是新设计的中间态，不在 v0.36.94）。
- **AFTER（v0.37.0，`e2874e2`，15:11:03Z–15:15:56Z）**：108/108 ok = 4 视口（desktop 30 / tablet 24 / mobile 30 / mobile320 24）× dark 54 / light 54 × 15 页（login 4、offline 4、overview 8、live 8、playback 8、playback-multi 8、events 8、event-detail 4、cameras 8、settings-rec 8、settings-face 8、settings-ops 8、settings-acct 8、settings-maint 8、settings-about 8）；`overflow_nonzero=[]`、`body_overflow_nonzero=[]`、`console_error_total=0`、`pageerror_total=0`、`http_error_total=0`、`expected_http_total=0`。
- **交互（15:21:36Z–15:24:44Z）**：28/28（desktop 14 + mobile 14）：事件详情 3 Tab、事件批处理条、筛选折叠、回放日期 Popover / 更多 Popover / 导出抽屉、设备镜头抽屉、添加表单、设置运维 3 Tab、主题切换、账号 Popover、手机「更多」Sheet 等；全部 `overflow_px=0`、console 0。
- **溢出实测方法**：`document.documentElement.scrollWidth - clientWidth` 与 `body` 同时量（`verify_ui.py` / AFTER 采集），1 px 即失败；192 页审计全部 0；负向审计（首轮）16 项 4 px 溢出（390/320 × dark/light × `settings-rec/face/hook/share`），根因 `.field input{width:100%}` 覆盖 `.sw input{width:38px}`，修复后复验 0（`rootcause-switch.json` 14 例：8 例 doc=4 → 0；`fix-check.json` 60 行 bad 0）。
- **重采记录**：15:14:06Z 计划内自重启（KJ-R70-010）导致首轮 9 条 `ERR_EMPTY_RESPONSE` 与 4 张 mobile-dark 页面异常（`settings-acct` / `settings-maint` / `settings-about` 等），13 张 mobile-dark 于 15:20:44Z–15:21:21Z 重采为干净结果（`recapture_mobile_dark.count=13`，console 0 / pageerror 0 / http 0）。
- **截图包**：`KANJIA-UI-ROUND-70-v0.37.0.zip` 25,240,502 B，sha256 `e7ace879…b7e7`；248 条目、240 PNG（before 48 / after 108 / interaction 28 / before-after 26 对 = 52 / contact-sheet 4）、索引 240 条一一对应、PIL 可解码、泄漏扫描 0；索引字段含 phase/source/version/commit/name/theme/viewport/overflow_px/file。

## 七、已知限制与未验证项

- **P3 遗留（已登记）**：移动端触控目标偏小（KJ-R70-007）；回放导出抽屉「跨度」取请求窗口、有效时长按整段对齐，文案未说明（KJ-R70-008）。
- **观察**：CSP 仍为 `Content-Security-Policy-Report-Only`（`middleware.go:189`），内联主题预初始化触发 report-only 报告（console.info，非错误，KJ-R70-012）；计划内 scheduled-refresh 自重启会打断采集（KJ-R70-010）；`share.html` 未采集生产截图（KJ-R70-013）。
- **未运行 / 未验证**：Safari / Firefox 与真实移动设备渲染（仅桌面 Chrome + Playwright 模拟视口）；屏幕阅读器朗读顺序；真实触摸手势；自动对比度采样；CSP 强制模式；integration 工作流 browser 验收（NOT_RUN）。

## 八、结论

本轮是整站前端的一次系统级重构：8 模块样式 + 单一令牌来源、统一抽屉/浮层、6 项顶栏与手机「更多」Sheet、设置拆 5 子模块并合并运维、6 个主视图重写，同时修复 5 类真实缺陷（改密载荷、ONVIF 口令类型、短片占用、窄屏 4 px 溢出、非录像镜头 503 破图）。生产 AFTER 108/108、交互 28/28、192/192 页审计全部通过、overflow 0；无一级导航增项、无占位按钮/假成功状态；遗留项（触控目标 44 px、导出跨度文案、share.html 未采集、CSP report-only）已如实登记。
