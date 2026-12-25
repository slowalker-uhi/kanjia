# Round 70 报告 — 前端现代化：统一工作台、6 项顶栏与模块化样式

- 轮次：Round 70（2026-12-25，Asia/Shanghai）
- 产品版本：**v0.37.0**（产品 commit `8e9336bb1d4e72bbd573733017fdd1f134d5a3f0`；tag `v0.37.0` → `e2874e2425eb60856606b506dc5b4aa9b58734dd`；回填提交 `3c1fda24fd1d8a23b92d05ddbc34429437ac5122`）
- 基线：v0.36.94（`eb85c31`），生产开工时运行 v0.36.94（镜像 `sha256:68a68986…`，started 2026-12-25T05:42:24Z）
- 结论：**完成**。整站前端在零构建原生 ES 模块架构上重做（8 个模块化样式表、统一抽屉/浮层、6 项桌面顶栏、手机「更多」Sheet、设置页拆为 5 个子模块），并修复 5 个真实缺陷（改密字段、ONVIF 口令类型、短片占用异步位置、设置页窄屏 4px 溢出、非录像镜头预览 503 破图）；v0.37.0 已发布并部署生产；生产 BEFORE 48 张 / AFTER 108 张 + 交互 28 张；CI / Release 全绿（Integration 本轮 NOT RUN）；本机与生产清理有前后统计；未删生产数据与回滚镜像。

## 一、生产可见变化（用户成果）

| # | 用户问题 | 旧行为与版本 | 新行为与页面入口 | 版本与部署 | 实际操作验证与截图 | 仍有限制 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 整站视觉与信息层级不统一：7 项顶栏、单体 `app.css`（1,441 行、6 个未定义变量）、旧视图控件挤占首屏 | v0.36.94：顶栏 7 项；app.css 单文件；概览 6 张等权 KPI 卡；事件页筛选+直方图+状态带占首屏（BEFORE `overview-desktop`、`events-desktop`、`settings-rec-desktop`） | 8 个模块化样式表（`tokens/base/layout/components/v-monitor/v-events/v-playback/v-admin`，`tokens.css` 唯一色值来源）；桌面顶栏 6 项；概览 Hero 健康横幅 + 4 KPI + 主题自适应图表；实时极简控制条 + 传输 Popover + 悬浮 PTZ；事件双行筛选 + 浅色密度图 + 2 行卡片 + 底部批处理条 + 侧滑详情抽屉（3 Tab）；回放剧场三段 + 日期导航 + 更多 Popover + 缺口/事件/导出抽屉；设备一级卡片 + 镜头配置抽屉；设置页拆 5 子模块 | v0.37.0（`e2874e2`）已部署生产 | 生产 AFTER 108 张（`production/after/`，dark/light × 1440/1024/390/320）；交互 28/28；`runs/r70/verify/results.json` 192/192 页审计；截图包 `KANJIA-UI-ROUND-70-v0.37.0.zip` | Safari / Firefox 与真实移动设备 NOT_RUN；`share.html` 未采集（看板 token 不可取回） |
| 2 | 手机「更多」菜单内容少、缺主题/账号/退出，底栏标签仍叫「相机」 | v0.36.94：手机底栏 5 槽（概览/实时/回放/事件/更多），「更多」打开的是居中 modal，仅列出相机、运维、设置 3 项；主题切换与退出在顶栏 | 手机 48 px 顶栏 + 5 槽底栏（概览 / 实时 / 回放 / 事件 / 更多）；「更多」改为底部 Sheet：设备、设置、系统运维与诊断、外观主题切换、账号与安全、退出登录 | v0.37.0 已部署生产 | 生产 AFTER `interactions` 的 `more-sheet-mobile`；verify `more_open / more_to_cameras / more_to_settings / more_to_ops / more_theme_toggle` 全通过（390 与 320） | 无 |
| 3 | 「运维」与「设置 → 备份与诊断」职责重叠；`settings.js` 3,694 行单体 | v0.36.94：顶栏独立 `#/ops`（7 项），`settings.js` 14 个分区 3,694 行 | 运维并入设置：`#/ops` 自动跳到 `#/settings?sec=ops`（保留 `tab=media|disks|audit`），设置壳 + 5 领域子模块（`storage` / `intelligence` / `media-integration` / `account` / `ops-maint`） | v0.37.0 已部署生产 | 生产 AFTER `settings-ops` ×4 视口 + 交互 `settings-ops-tab-{media,disks,audit}`；verify `ops_redirect`、`ops_tab_*` 通过 | 旧书签 `#/ops` 仍可用（重定向） |
| 4 | 设置 → 账号与安全「修改密码」始终失败（400） | v0.36.94：前端发 `{old_password,new_password}`，后端 `POST /api/auth/password` 期望 `{old,new}`（KJ-R70-001，P1） | 发送 `{old,new}`；成功提示「密码已更新」（`assets/js/views/settings/account.js:63`） | v0.37.0 已部署生产 | verify `password_change` → 200 `{ok:true}` + toast「密码已更新」 | 无 |
| 5 | 添加设备 → ONVIF 口令框明文显示 | v0.36.94：`#fOnvifPass` 写成 `type="pass"`（非法值回退 text）（KJ-R70-002，P1） | `type="password" autocomplete="new-password"`（`views/cameras.js:1031`） | v0.37.0 已部署生产 | verify `onvif_pass_type=password`、`onvif_pass_autocomplete=new-password` | 无 |
| 6 | 设置页窄屏 390/320 出现 4 px 横向溢出；相机页对 3 路非录像镜头请求 `/api/preview` 返回 503，出现破图 | v0.36.94：BEFORE 相机页 4 视口 ×3 次 503（12 console error / 12 failed request）；新版中间态 16 项 4 px 溢出（`rec/face/hook/share`） | `.field .sw input, .set-field .sw input { width: 38px; }`（`components.css:211`）；相机页按相机/镜头状态显示占位文案，不再请求会 503 的预览接口 | v0.37.0 已部署生产 | 负向审计 16 failures → 修复后 `reverify pass=true`、`fix-check.json` 60 行 bad 0；AFTER overflow 0、console 0、failed request 0 | 无 |
| 7 | 「短片占用」`#sClipInv` 永远停在「正在核实…」 | v0.36.94：元素在 `rec` 分区，异步拉取 `/api/maintenance/clips/inventory` 却写在 `renderMaint`（KJ-R70-003，P2） | `rec` 渲染后即异步拉取并回填（`views/settings/storage.js:609`） | v0.37.0 已部署生产 | verify `settings_rec_clip_inv` =「已核实短片占用 0 B（0 个（仍有 1 条未核实））」 | 生产目录内仍有 1 条未核实（正常状态） |

## 二、实现要点（文件:行）

- **设计系统与 8 样式表**：`internal/web/dist/assets/css/{tokens,base,layout,components,v-monitor,v-events,v-playback,v-admin}.css`；删除 `assets/css/app.css`（1,441 行）；`tokens.css` 是唯一原始色值来源；`share.css` 主题化。`scripts/check_frontend_assets.py`（新增，179 tokens / 9 stylesheets）校验未定义/禁用 CSS 变量、tokens 之外 raw hex、`index.html`/`share.html`/`sw.js` 引用一致性与 `type="pass"` 类陷阱；`scripts/_m8_check.py` 适配新样式文件名；删除已失效的 `scripts/_tokens_migrate.js`。
- **共享组件与主题**：`assets/js/ui.js` 新增 `drawer()`（桌面右侧 440–640 px 抽屉 / 手机底部全屏 Sheet，ESC + 焦点陷阱）、`popover()`（锚定浮层，同时只开一个）、`statusBadge()`、`emptyState()`；`assets/js/theme.js:41` 广播 `kanjia:themechange`（保留旧 `kanjia:theme`）；`assets/js/util.js:113` 失效调色板缓存；`overview.js:1003`、`events.js:2887`、`playback.js:1905`、`timeline.js:33`、`share.js:508`、`main.js:341` 监听重绘。
- **App shell 与导航**：`internal/web/dist/index.html` 6 项桌面顶栏（概览 / 实时 / 回放 / 事件 / 设备 / 设置）+ 主题切换 + 账号 Popover；手机 48 px 顶栏 + 5 槽底栏 +「更多」Sheet；`assets/js/router.js` 兼容 `#/ops → #/settings?sec=ops`、`#/sync → #/playback?mode=multi`；`sw.js` 预缓存清单更新到 8 个样式表；`manifest.webmanifest` 快捷方式由 `#/sync` 改为 `#/playback?mode=multi`；`share.html` / `offline.html` 同步主题预初始化并支持浅/深主题。
- **视图重构**：`views/overview.js`（Hero 健康横幅 + 4 KPI + 摄像头健康清单 + 24h 柱状图 + 最近事件，未恢复告警可在横幅内确认）；`views/live.js`（统一控制条 + 「显示与传输」Popover + 16:9 `--media-matte` 舞台 + HUD + 常驻 PTZ）；`views/events.js`（双行筛选 + 浅色密度直方图 + 2 行卡片 + 底部批处理条 + 侧滑详情抽屉 3 Tab：事件总览 / 封面工作台 / 诊断）；`views/playback.js`（剧场三段 + 日期导航 + 更多 Popover + 缺口/事件/导出抽屉；`playback.js:1496` 接入 `GET /api/recordings/neighbors` 的「上一录像段 / 下一录像段」）；`views/cameras.js`（一级设备卡片 + 镜头行 + 镜头配置抽屉 + 状态门控预览）；`views/ops.js` 并入 `views/settings/ops-maint.js`。
- **设置页拆分**：`views/settings.js`（原 3,694 行）拆为壳 + `views/settings/{storage,intelligence,media-integration,account,ops-maint}.js`；`account.js:63` 改密 `{old,new}`；`storage.js:609` `#sClipInv` 在 `rec` 渲染后拉取；运维 3 Tab（媒体 / 磁盘 / 审计）由 `#/settings?sec=ops` 进入。
- **真实缺陷修复**：`components.css:211` 开关宽度（KJ-R70-004）；`cameras.js:1031` ONVIF `type="password"`（KJ-R70-002）；`cameras.js` 预览状态门控（KJ-R70-006）；6 个未定义 CSS 变量随 `app.css` 删除消失，浅色主题直方图/图表/时间轴随 `kanjia:themechange` 重绘（KJ-R70-005）。
- **验收脚本（runs/ 内，不入库）**：`runs/r70/capture_before.py`（BEFORE 48 张）、`runs/r70/after/capture_after.py`（AFTER 108 张）、`runs/r70/after/capture_interactions.py` + `capture_interactions_mobile2.py`（交互 28 张）、`runs/r70/verify/verify_ui.py`（8 矩阵 × 24 页 = 192 项 + 交互）、`runs/r70/verify/rootcause_switch.py`（溢出根因 14 例）、`runs/r70/build_ui_zip70.py`（ZIP、索引、SHA256SUMS、泄漏扫描）。
- **脱敏**：`scripts/redact_evidence.py scrub/check` → 证据 JSON `leaks {}`；截图包构建时再次 scrub 并扫描（0 泄漏）；证据里镜头 ID/内网地址/token 以 `CAMID#N` / `HOST` / `REDACTED` 呈现。

## 三、真实 GitHub 审阅（摘要，详见 `GITHUB-REVIEW-ROUND-70.md`）

- 仓库 `slowalker-uhi/kanjia`（public，default `main`）；开工 `HEAD = origin/main = 9cb58b1`（R69 收尾 docs commit），工作树干净；开工生产 v0.36.94（`eb85c31`，镜像 `sha256:68a68986…`）。
- 本轮提交（旧 → 新）：`8e9336b`（feat(web): rebuild the app shell and views on a modular design system）、`e2874e2`（docs: round 70 release notes, changelog, readme and feature map；tag `v0.37.0`）、`3c1fda2`（docs: backfill the v0.37.0 release notes asset table）。
- `v0.36.94..v0.37.0`：`ahead_by 8`，54 文件 +17,749 / −9,464（含 Round 69 的 5 个 docs 尾部提交；本轮的 3 个产品/发布提交从 `9cb58b1` 起，43 文件 +15,303 / −7,584）。
- tag `v0.37.0` → `e2874e2`；Release v0.37.0（`51800824102`）success，7 资产，publishedAt `2026-12-25T14:40:38Z`；manifest 记录 `version "kanjia v0.37.0 (e2874e2) linux/amd64 go1.26.12"`、`in_image_binary 3f24b9fe…`、`in_image_rust_helper da464fcb…`（与 `kanjia-media-core-linux-amd64` 资产 sha256 一致）。
- 一致性：tag/manifest/生产版本行一致；生产容器内 `/opt/kanjia/kanjiad` sha256 `3f24b9fe…` 与 manifest 一致，`kanjia-media-core` `da464fcb…` 一致；Release 的独立构建资产 `kanjiad-linux-amd64` 为 `daa3fb6b…`（22,768,368 B），比镜像内二进制大 192 B（记录为观察 KJ-R70-011，不影响版本行与运行行为）。
- 文档一致性：`README.md:5` v0.37.0、`README.md:97` 示例镜像 `kanjia:v0.37.0`、`CHANGELOG.md:3` `## v0.37.0`、`docs/release-notes-v0.37.0.md`、`docs/ui-feature-map.md:713` `## Round 70（v0.37.0）`。

## 四、Actions / CI / Release

| 工作流 | run | commit | 结果 |
| --- | --- | --- | --- |
| ci | 51799703763 | e2874e2 | success（14:28:10Z → 14:36:38Z） |
| release | 51800824102 | e2874e2 | success（7 资产，publishedAt 2026-12-25T14:40:38Z） |
| ci | 51801948923 | 3c1fda2 | success（14:46:24Z → 14:53:40Z） |
| ci（docs） | 51808983409 | 39de182 | success（15:43:06Z → 15:51:10Z） |
| integration | — | — | **NOT RUN**（本轮仅前端静态资源，未手动/定时触发 integration） |

- Release 资产（v0.37.0，7 项）：`kanjia-image-v0.37.0.tar` 215,126,528 B `sha256:6e59e9d5c1ad1719dd5659e64e62382c24a88411bcf6a1416fcbc6c310479ab5`；`kanjiad-linux-amd64` 22,768,368 B `sha256:daa3fb6b12a19c303ab56acb0f96641664ea83448db90a9dc6cf43741156fc27`；`kanjia-media-core-linux-amd64` 1,026,336 B `sha256:da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f`；`kanjia-image-v0.37.0.manifest.json` 897 B `sha256:b5da5750749095a719afa3da64701b912ea2b090410081fbdeb6a5453d76285e`；3 个 `.sha256` 文件（83 / 86 / 96 B）。
- 注意：`ci.yml` 已运行 `check_encoding` / `check_js_syntax` / `check_js_imports`；新增的 `check_frontend_assets.py` **未**接入 `ci.yml` / `gate.sh`（KJ-R70-009，P3）。

## 五、部署与回滚

- 部署：生产 `kanjia` 容器 `kanjia:v0.37.0`，镜像 `sha256:c6022e7f24cc30478598b479cfc6206bb7d4da685d75ca5ff3f1a0fe2df22fe0`，首次 started `2026-12-25T14:43:55.849600359Z`，healthy；`/api/version` = v0.37.0 / e2874e2。
- 部署前：`deploy_guard.py pre` 0 failures；一致性备份 `bk-20261225-224246-v0.36.94`（`BACKUP_CREATED`，restore-ready，age_ms 2,757，窗口 1,800,000 ms）；`post` 0 failures（5/5 cameras、3/3 persons、33/33 faces、3/3 labels、segments 7,136、event clip 26,308/26,308 refs、coverage parity 15/15、running binary matches manifest `3f24b9fe…`）。
- 部署后 13 分钟观测（2026-12-25T14:56:47Z）：ERROR 0、panic 0、health ok、uptime 766 s、stats 78.79% / 1.531 GiB / 15.35 GiB、ffmpeg 3、磁盘 9%；新录像段 `16.507521 s` ffprobe ok；retention 删除 4 个旧段（3+1，days=10）已解释；关键 API 全部 200（`/api/health`、`/api/version`、`/api/cameras`、`/api/storage`、`/api/settings`、`/api/diagnostics/lens-states`、`/api/recordings/days`、`/api/recordings/neighbors` 等）。
- **计划内自重启（非缺陷，KJ-R70-010）**：2026-12-25T15:14:06Z 小米 token 刷新后应用自打印 `restarting to apply changes reason="scheduled refresh"`，exit=0、oom=false、restarts=1，started `15:14:07.49Z`，HTTP 约 1.5 s 后恢复。它落在 AFTER 采集窗口内（15:11:03Z–15:15:56Z），造成首轮 9 条 `ERR_EMPTY_RESPONSE`；13 张 mobile-dark 已在 15:20:44Z–15:21:21Z 重采为干净结果。
- 回滚：生产保留 `kanjia:v0.36.94`（`sha256:68a68986531b8f3e0aebbc24c3784d15fda278fe2bba3eaf134232fb3c39d14b`）；清理时删除了更旧的 `kanjia:v0.36.93`（见第九节）。生产配置未变（`ai_targets`、`live_codec=h264` 等）。
- 核对命令：`docker inspect kanjia`（镜像、started、restarts、health）、`GET /api/version`、`GET /api/health`、`docker logs --since 2026-12-25T14:43:55Z`、`runs/r70/guard.py post`、`runs/r70/identity-after.json`。

## 六、生产截图对应

- **BEFORE**（v0.36.94，`eb85c31`，2026-12-25T10:55:37Z 采集）：48 张 —— 4 视口（1440×900 / 1024×768 / 390×844 / 320×568）× overview / live / playback / sync / events / cameras / ops / settings-rec / settings-face / settings-maint / settings-about + login 2 张 + event-detail 2 张；BEFORE 的 12 条 console error 与 12 条 failed request 均为 `/api/preview` 503（3 路 policy_idle 非录像镜头 × 4 视口）。
- **AFTER**（v0.37.0，`e2874e2`，2026-12-25T15:11:03Z–15:15:56Z 采集）：108/108 ok —— 4 视口 × dark/light × 15 页（login / offline / overview / live / playback / playback-multi / events / event-detail / cameras / settings-rec / settings-face / settings-ops / settings-acct / settings-maint / settings-about）+ 13 张 mobile-dark 重采；`overflow_px=0`、`body_overflow_px=0`、console 0、pageerror 0、HTTP 0、expected 0。
- **交互**（v0.37.0，15:21:36Z–15:24:44Z）：28/28（desktop 14 + mobile 14）—— 事件详情 3 Tab、事件批处理条与筛选抽屉、回放日期 Popover / 更多 Popover / 导出抽屉、设备镜头抽屉与添加表单、设置运维 3 Tab、主题切换、账号 Popover、手机「更多」Sheet 等；全部 overflow 0、console 0。
- **截图包**：`docs/audits/round-70/KANJIA-UI-ROUND-70-v0.37.0.zip`，25,240,502 B，`sha256:e7ace8791ceffcec12ef85c0d45343caa4dd6e598b1cdcffe5939b0f06abb7e7`；248 条目、240 PNG（BEFORE 48 / AFTER 108 / 交互 28 / before-after 26 对 = 52 / contact-sheet 4）、`screenshot-index.json` 240 条与 PNG 一一对应、PIL 可解码、无泄漏；`screenshot-index` 字段含 phase/source/version/commit/name/theme/viewport/overflow_px/file。ZIP 被 `.gitignore`（`docs/audits/round-*/KANJIA-UI-*.zip`）忽略，不入库。

## 七、验收汇总

| 验收 | 结果 | 说明 |
| --- | --- | --- |
| `check_js_syntax` | PASS | 32 files，0 problems |
| `check_encoding` | PASS | 1,036 files，0 problems（本轮代码）；写入本轮审计文档后复跑 1,041 files，0 problems |
| `check_frontend_assets`（新增） | PASS | 179 tokens / 9 stylesheets（本地运行；未入 CI，见 KJ-R70-009） |
| `check_js_imports` | PASS | 31 files / 207 exports，0 problems |
| `check_secrets` | PASS | 1,067 items，no findings |
| Go build / vet / test | PASS | docker `golang:1.26-bookworm`（`--cpus=4 --memory=6g`）；`internal/web` ok、`internal/httpapi` ok（39.533 s） |
| 页面审计（`verify_ui.py`） | 192/192 | dark/light × 4 视口 × 24 页；`overflow` 非零 0；每矩阵 4 个重定向（ops/sync）通过 |
| 核心交互（verify） | 通过 | desktop 23 项 + mobile(390) 13 项 + mobile(320) 13 项；含改密 200、ONVIF 字段类型、短片占用、neighbors 上一/下一段、导出 plan、主题重绘 |
| 负向审计 → 修复 → 复验 | 16 failures → 0 | 4 分区 × 390/320 × dark/light 的 4 px 溢出（`.sw input`）；`rootcause-switch` 14 例：修复前 8 例 doc=4 → 修复后 0；`fix-check.json` 60 行 bad 0；`results.json` `pass=true, failures=[]` |
| AFTER 生产截图 | 108/108 ok | overflow 0 / console 0 / pageerror 0 / HTTP 0；13 张 mobile-dark 重采 |
| 交互生产截图 | 28/28 ok | desktop 14 + mobile 14 |
| `deploy_guard` pre / post | 0 failures / 0 failures | 备份 restore-ready；关键计数保持；新段可播；ERROR 0 |
| 截图包校验 | 通过 | 248 条目、240 PNG、索引一一对应、PIL 可解码、无泄漏、sha256 已记录 |

- **未运行 / 未验证**：Safari / Firefox 与真实移动设备（NOT_RUN，仅桌面 Chrome + Playwright 模拟视口）；屏幕阅读器朗读顺序与触摸手势（NOT_RUN）；`share.html` 生产截图（未采集，唯一看板 token 哈希不可取回，未改业务状态）；integration 工作流（NOT_RUN）；CSP 强制模式（当前 `Content-Security-Policy-Report-Only`，内联主题预初始化会触发 report-only 报告，非错误）。

## 八、巡检发现与遗留

- **开工前生产只读基线**（v0.36.94，2026-12-25T10:54:04Z，`runs/r70/prod-inspect-before.json`）：容器已运行约 5.2 h（started 05:42:24Z）；日志自启动共 2,086 行（INFO 1,055 / WARN 1,031），**ERROR 0、panic 0**；WARN 主体为 camera-4 一路非录像镜头（`policy_idle / record_off`）每 30 s 拨号重连的 `dial: cs2: no cloud relay servers returned`（5 个 attempt 各 127 条）与验收/探针产生的 401/404（KJ-R69-006 延续）；17 条 `event detail not found` 诊断（15 条 `visible_read=false visible_write=true`，2 条 `visible_read=false visible_write=false`，05:48:52Z–05:55:12Z，KJ-R67-007 / KJ-R68-008 观察）；SQLite `quick_check=ok`、27 表、`size-wal` 93,561,112 B（93.56 MB）、`size_db` 18,415,616 B；counts cameras 5 / lenses 6 / segments 6,998 / events 28,067 / persons 3 / faces 33 / labels 3 / alerts 65 / users 1；磁盘 9%、data 65 G；相机页 3 路非录像镜头 `GET /api/preview` 503 破图（3 图 × 4 视口）；3 个 Exited 旧容器（frigate / go2rtc / chromium）未动。
- **部署后**（15 分钟观测）：ERROR 0；WARN 仅既有离线相机（`27cb7f85…`，与部署前一致）与 2 条 `decode: dropped concealment frames count=1`；新录像段 16.51 s ffprobe ok；retention 删除 4 段已解释；`/api/health` uptime 766 s、health ok。
- **本轮新问题（KJ-R70-001..013）** 见 `AUDIT-ROUND-70.md` 第二节：P1 改密字段、P1 ONVIF 明文、P2 `#sClipInv`、P2 设置页 4 px 溢出、P2 未定义 CSS 变量/浅色图表重绘、P2 相机页 503 破图（均已修复并验证）；P3 移动端触控目标（28–32 px 按钮、38×22 开关 < 44 px）、P3 导出抽屉「跨度」文案、P3 `check_frontend_assets.py` 未接 CI/gate；观察类：计划内自重启（非缺陷）、Release 二进制与镜像内二进制差 192 B、CSP Report-Only、`share.html` 未采集。
- **历史未决沿用**：KJ-R69-006（P2，OBSERVING，policy_idle 镜头 30 s 重连，本轮未改连接策略）；KJ-R67-007 / KJ-R68-008（事件详情偶发 404，OBSERVING，本轮未复现）；KJ-R68-009（告警评估读过期段结尾 [存疑]，OBSERVING，本轮未见同类）；KJ-R65-009（`record_mode=ai_targets` 段间空隙，OBSERVED 待所有者确认）；KJ-R65-010（LAB 断源重连 ~60 s，OBSERVING）。

## 九、清理（本机与生产）

- **本机**：清理前 `runs/r70` 444 文件 / 290,663,319 B → 清理后 321 文件 / 45,458,950 B；删除 `runs/r70/release/kanjia-image-v0.37.0.tar`（215,126,528 B）、`runs/r70/verify/kanjiad-linux`（22,768,368 B）、`runs/r70/verify/shots/`（LAB 验收截图目录）、`runs/r70/verify/__pycache__`、`runs/r70/after/__pycache__`；保留证据 JSON/log、脚本、BEFORE/AFTER 采集目录与截图 ZIP。C: 剩余 512.1 GB（used 440.5 GB）。本机 Docker 无本轮遗留容器/镜像（本轮验收容器已在发布前清理；`docker images` 41 / 27.79 GB 中 `kanjia:r53root`、`kanjia:r53test`、`fundana:*` 等为历史轮次资源，未动）。
- **生产**：清理前 `docker images` 13 (4 active) 14.63 GB、`docker system df` Images 13 / Containers 4 (1 active) / Volumes 2 / Build Cache 875 10.19 GB；删除 `/tmp/kanjia-image-v0.37.0.tar`（215,126,528 B）与旧镜像 `kanjia:v0.36.93`（`5f382f8b8396`，568 MB；清理前核对运行中为 `kanjia:v0.37.0`、回滚 `kanjia:v0.36.94` 均在，gate ok）；清理后 Images 12 (4 active) 14.13 GB、Containers 4 (1 active)、Volumes 2、Build Cache 875 10.19 GB；`/vol5` 87,864,123,392 B used / 9%；保留运行中 `kanjia:v0.37.0`、回滚 `kanjia:v0.36.94`；未动 frigate / go2rtc / chromium 退出容器与数据卷；未使用 `docker system prune -a` / `docker volume prune`。
- **审计目录**：`docs/audits/round-70/` 5 个入库文件 + 1 个 gitignored 截图 ZIP（共 6 个，见第十节，≤10）；`docs/audits/round-69/` 已从工作区移除（历史在 git：`git log -- docs/audits/round-69` 有 `7e2fd38` 等记录），`MEDIA-PIPELINE-BASELINE.md` 与 `docs/audits/README.md` 保留。

## 十、交付物

| 文件 | 大小 | 说明 |
| --- | --- | --- |
| `docs/audits/round-70/ROUND-70-REPORT.md` | 本文件 | 主报告 + 唯一 NEW SESSION HANDOFF |
| `docs/audits/round-70/AUDIT-ROUND-70.md` | 19,514 B | 登记册（沿用历史 + KJ-R70-001..013） |
| `docs/audits/round-70/UI-UX-ROUND-70.md` | 14,145 B | UI/UX 审计（覆盖矩阵、设计令牌、双主题、三层信息、无障碍、截图与溢出） |
| `docs/audits/round-70/GITHUB-REVIEW-ROUND-70.md` | 8,256 B | GitHub 审阅（提交、compare/tag、Release 资产、CI、一致性） |
| `docs/audits/round-70/ui-redesign-design-system-round-70.json` | 20,274 B | 小体积脱敏证据（before/after/verify/release/deploy/cleanup/zip-meta） |
| `docs/audits/round-70/KANJIA-UI-ROUND-70-v0.37.0.zip` | 25,240,502 B | 截图包，sha256 `e7ace879…b7e7`（不入库） |

文档提交：`39de1829a0972eb98d4b1096f34e88a09d8d6b52`；docs CI：`51808983409`（success）。回填提交 `d1327d7`；docs 收尾修正提交见 `git log -1`。

- 未生成 `CODE-REVIEW-PACK-ROUND-70.zip`（可选项）：`v0.37.0` 固定提交的源码快照可由 `git archive v0.37.0`（或 `git diff v0.36.94..v0.37.0`）重建；本轮审阅所需信息已由本目录 4 份报告与证据 JSON 覆盖，避免在审计目录保留一个只重复公开仓库内容的 3.7 MB 包。

## NEW SESSION HANDOFF

### 1. 仓库与提交

- 仓库 `https://github.com/slowalker-uhi/kanjia`，分支 `main`。
- 最新产品 tag `v0.37.0` → `e2874e2425eb60856606b506dc5b4aa9b58734dd`；产品提交 `8e9336bb1d4e72bbd573733017fdd1f134d5a3f0`（feat(web): rebuild the app shell and views on a modular design system）；发布文档提交（tag）`e2874e2`；发布后回填 `3c1fda24fd1d8a23b92d05ddbc34429437ac5122`（docs: backfill the v0.37.0 release notes asset table）；上一 tag `v0.36.94` → `eb85c31d896723fdd850d2eba2eae8594c8395d8`；开工 main = `9cb58b1`（R69 docs 收尾）。
- 本轮提交（旧 → 新）：`8e9336b`（前端重构）、`e2874e2`（release notes / CHANGELOG / README / feature map；tag v0.37.0）、`3c1fda2`（release notes 资产表回填）；docs 提交 `39de182`（5 个入库文件 + 删除 `docs/audits/round-69/`，docs CI `51808983409` success）；回填提交 `d1327d7`（`docs: record round 70 docs commit and CI run`）；docs 收尾修正提交见 `git log -1`（证据 JSON 字节数修正）。实际 HEAD 以 `git log -1` / `git status` 为准，工作树应干净。

### 2. 生产

- 主机地址/SSH 凭据在 `~/.kanjia/prod.env`（`KANJIA_HOST/KANJIA_USER/KANJIA_SSH_PASS`，不入库）；Web 管理员口令在 `C:/Users/nick/Documents/micamera/kanjia-access.txt`（不入库）。
- 容器 `kanjia`，镜像 `kanjia:v0.37.0` `sha256:c6022e7f24cc30478598b479cfc6206bb7d4da685d75ca5ff3f1a0fe2df22fe0`；首次 started `2026-12-25T14:43:55.849600359Z`，因计划内自重启当前 started `2026-12-25T15:14:07.492971948Z`，`RestartCount=1`，healthy；`/api/version` = v0.37.0 / e2874e2；容器内 `/opt/kanjia/kanjiad` sha256 `3f24b9fe7ceedef5d810ae197ffd5fc6df1749dbe787b384a85b31757b5b3487`（22,768,176 B），`/opt/kanjia/kanjia-media-core` sha256 `da464fcb…e088f`。
- 回滚：`kanjia:v0.36.94`（`sha256:68a68986531b8f3e0aebbc24c3784d15fda278fe2bba3eaf134232fb3c39d14b`）保留在生产；`kanjia:v0.36.93` 已在 2026-12-25 清理时删除；部署前 SQLite 备份 `bk-20261225-224246-v0.36.94`（restore-ready）。生产 `/tmp` 下已无 `kanjia-image-*.tar`。
- 生产配置未变（`record_mode=ai_targets`、`live_codec=h264` 等）；容器 `net=host`，compose 目录 `/vol5/1000/kanjia/docker`，数据目录 `/vol5/1000/kanjia/data`。
- 核对：`docker inspect kanjia`、`GET /api/version`、`GET /api/health`、`GET /api/diagnostics/lens-states`、`docker logs --since <start>`、`runs/r70/identity-after.json`、`runs/r70/cleanup-steps.json`。

### 3. CI / Release / Integration

- Release v0.37.0：run `51800824102` success，publishedAt `2026-12-25T14:40:38Z`，7 资产（tar `sha256:6e59e9d5…79ab5` 215,126,528 B；kanjiad `sha256:daa3fb6b…6fc27` 22,768,368 B；helper `sha256:da464fcb…e088f` 1,026,336 B；manifest `sha256:b5da5750…285e` 897 B；3 个 `.sha256`）；manifest `in_image_binary 3f24b9fe…` 与生产一致，`runner_image_id sha256:3caf831c…`。
- CI：`51799703763`（e2874e2）success、`51801948923`（3c1fda2）success、docs CI `51808983409`（39de182）success；回填/收尾提交的 CI 见 Actions 最新一条 `ci`。
- Integration：本轮 **NOT RUN**（仅前端静态资源改动；integration 为手动/定时工作流，本轮未触发）。
- 待观察：发布资产二进制 `daa3fb6b…` 与镜像内 `3f24b9fe…` 差 192 B（KJ-R70-011，observation，非阻塞）。

### 4. 本轮变更路径与兼容约束

- 前端 CSS：`internal/web/dist/assets/css/{tokens,base,layout,components,v-monitor,v-events,v-playback,v-admin}.css` 新增/重写，删除 `assets/css/app.css`，`share.css` 主题化。
- 前端 HTML/PWA：`internal/web/dist/{index.html,share.html,offline.html,manifest.webmanifest,sw.js}`。
- 前端 JS：`assets/js/{main.js,router.js,theme.js,ui.js,util.js,timeline.js,share.js}`、`views/{overview,live,playback,events,cameras,ops,settings}.js`、新增 `views/settings/{storage,intelligence,media-integration,account,ops-maint}.js`。
- 脚本：新增 `scripts/check_frontend_assets.py`；适配 `scripts/_m8_check.py`；删除 `scripts/_tokens_migrate.js`。
- 文档：`README.md`、`CHANGELOG.md`、`docs/release-notes-v0.37.0.md`、`docs/ui-feature-map.md`、`docs/design-notes.md`、`docs/ui-ux-guidelines.md`。
- **无后端 / 数据库 schema / 配置项 / 新 HTTP 端点改动**；前端仍是零构建原生 ES 模块、`go:embed`；`#/ops → #/settings?sec=ops`、`#/sync → #/playback?mode=multi` 兼容重定向；`sw.js` 版本更新，旧缓存客户端首次会重新拉取 8 个样式表；`GET /api/recordings/neighbors` 沿用既有实现。
- 兼容约束沿用 `AGENTS.md`：Go+SQLite+FFmpeg+ONNX 主栈、无打包器前端、Rust 可选、只加列/表、不删真实数据。

### 5. 未决问题与证据等级

- **P3 OPEN/DEFERRED**：KJ-R70-007 移动端触控目标（28–32 px 按钮、38×22 开关 < 指南 44 px，verify `smallTargets` 390 视口 71 个、320 视口 73 个，多为受控小控件）；KJ-R70-008 导出抽屉「跨度」用请求窗口而有效时长按整段对齐（文案未说明）；KJ-R70-009 `check_frontend_assets.py` 未接入 `scripts/gate.sh` / `.github/workflows/ci.yml`。
- **OBSERVATION**：KJ-R70-010 计划内自重启（15:14:06Z `scheduled refresh`，exit=0、oom=false、restarts=1、~1.5 s 恢复，非缺陷）；KJ-R70-011 Release 独立二进制 `daa3fb6b…` 比镜像内 `3f24b9fe…` 大 192 B（manifest 与生产一致，版本行与 helper 一致）；KJ-R70-012 CSP 为 `Content-Security-Policy-Report-Only`（`internal/httpapi/middleware.go:189`，内联主题预初始化会产生 report-only 报告，非错误）；KJ-R70-013 `share.html` 未采集（唯一看板 token 哈希不可取回，未改业务状态）。
- **历史沿用**：KJ-R69-006（P2，生产确认，OBSERVING：3 路 `policy_idle / record_off` 镜头仍每 30 s 拨号重连，cs2 中继失败刷 WARN，无录像损失）；KJ-R67-007 / KJ-R68-008（事件详情偶发 404，OBSERVING，本轮未复现，诊断已有界采样）；KJ-R68-009（告警评估读过期段结尾，P3 [存疑]，本轮未见）；KJ-R65-009（`record_mode=ai_targets` 段间空隙，OBSERVED 待所有者确认）；KJ-R65-010（LAB 断源重连 ~60 s，OBSERVING）。
- **NOT_RUN**：Safari / Firefox 与真实移动设备、屏幕阅读器/触摸手势、integration 工作流、CSP 强制模式、`share.html` 生产截图。

### 6. 本机环境与资源

- Windows，工作目录 `C:\Users\nick\Documents\micamera\kanjia`（仓库 `kanjia`）；`git` 不在 PATH：`C:\Users\nick\AppData\Roaming\dsh-tauri\dependencies\git\cmd\git.exe`；`gh`：`C:\Program Files\GitHub CLI\gh.exe`（用前把这两个目录加进 `$env:Path`）；`py -3 -X utf8` 可用；本机无 Go/Rust，Go 门禁用 `docker run --rm --cpus=4 --memory=6g -v 'C:/Users/nick/Documents/micamera/kanjia:/src' -v 'C:/Users/nick/Documents/micamera/.gocache-r42:/gomodcache' -w /src -e GOCACHE=/gomodcache/build -e GOMODCACHE=/gomodcache/mod golang:1.26-bookworm sh -c '…'`。
- 浏览器：`C:/Program Files/Google/Chrome/Application/chrome.exe`（Playwright `executable_path`）；生产采集用本机 Chrome + 登录，不在 NAS 装浏览器。
- 资源预算：CPU ≤4 核、内存 ≤6 GiB、容器 ≤6、测试录像 ≤5 GB；云 CI 优先。本轮已清理本机临时 tar/二进制与 LAB 截图目录；审计目录 `docs/audits/round-70/` 只保留 5 个入库文件 + 截图 ZIP（共 6 个，≤10）。
- 工具坑：PowerShell `>` 重定向产生 UTF-16（用 `Out-File -Encoding utf8` 或 python 写文件）；PowerShell 里 `gh --jq` 的引号与 `git rev-parse v0.37.0^{commit}` 的 `^` 需引号；`python` 不可用用 `py -3`；PowerShell `Get-Content` 会误显 UTF-8 中文（用 read 工具或 `py -3 -X utf8`）；`docker image inspect .Id` 不能跨守护进程比。

### 7. 下一步入口（新会话固定动作）

1. 读 `AGENTS.md`、`docs/production-runbook.md`、`docs/audits/README.md`、本报告 → 实际 `git status` / `git log -1` / 远端 / tag / Release / Actions 最新 run。
2. 核对用户最新要求；DNS 预检；生产只读基线（`/api/version`、`docker inspect`、`docker logs` ERROR 聚合、`/api/diagnostics/lens-states`、`docker images`）。
3. 读实际源码与有界验证 → 云 CI / 发布 / 部署 → 生产截图 → 新一轮审计文件夹与 `NEW SESSION HANDOFF`。
4. **下一轮建议**：① 评估 KJ-R69-006（3 路 `policy_idle` 镜头停止拨号重连，需所有者确认连接策略）；② 处理 KJ-R70-007 移动端触控目标（把 `.btn.sm`、`.sw` 开关的触控区提升到 ≥44 px，而不改变视觉尺寸）；③ 导出抽屉「跨度」文案（KJ-R70-008）；④ 把 `check_frontend_assets.py` 接入 `scripts/gate.sh` 与 `ci.yml`（KJ-R70-009）；⑤ 若需要 `share.html` 验收，请所有者提供新的看板 token 或允许只读采集（KJ-R70-013）；⑥ 如需在云端跑浏览器验收，考虑把 `verify_ui.py` / `capture_after.py` 接入 integration，并留意 scheduled-refresh 自重启窗口（KJ-R70-010）。
