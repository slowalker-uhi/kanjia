# v0.37.0 — 前端现代化：统一工作台、6 项顶栏与模块化样式

发布日 2026-12-25。版本 `v0.37.0`，commit `e2874e2425eb60856606b506dc5b4aa9b58734dd`。这一版重做整个 Web 前端（`internal/web/dist`）：8 个模块化样式表、统一的抽屉/浮层交互、6 项桌面顶栏与手机「更多」Sheet，并重写概览、实时、回放、事件、设备、设置各页面。只改前端静态资源与检查脚本，后端接口、数据库 schema 与配置项均未改动。

## 一、本版重点

- 桌面顶栏收敛为 6 个入口（概览 / 实时 / 回放 / 事件 / 设备 / 设置），系统运维并入设置（旧 `#/ops` 自动跳到 `#/settings?sec=ops`）；手机底栏 5 槽，第 5 槽「更多」打开底部 Sheet 直达设备、设置、运维、主题、账号与退出登录。
- 样式从单个 `app.css` 拆成 8 个模块化样式表（`tokens` / `base` / `layout` / `components` / `v-monitor` / `v-events` / `v-playback` / `v-admin`），`tokens.css` 是唯一的原始色值来源；深浅主题在页面、图表、时间轴与分享页保持一致。
- 概览、实时、回放、事件、设备、设置、运维按同一套令牌与组件重做；右侧抽屉（手机为底部/全屏 Sheet）与锚定浮层成为统一交互；回放新增上一 / 下一录像段，事件详情与导出改为抽屉。
- 修复设置页改密字段名、ONVIF 口令框类型、短片占用异步加载位置三处真实缺陷，以及设置页开关 4 px 溢出和相机页离线/非录像镜头预览 503 破图。

## 二、新增与改进

### 导航与外壳

- 桌面顶栏 6 项：`#/overview` 概览、`#/live` 实时、`#/playback` 回放、`#/events` 事件、`#/cameras` 设备、`#/settings` 设置；右侧为后台流指示、连接状态、主题切换与账号 Popover（账号与安全 / 系统运维与诊断 / 关于与版本 / 退出登录）。
- `#/ops` 兼容跳转到 `#/settings?sec=ops`（保留 `tab=media|disks|audit` 等参数）；`#/sync` 仍规范化到 `#/playback?mode=multi`。
- 手机（≤720 px）：48 px 顶栏 + 5 槽底栏（概览 / 实时 / 回放 / 事件 / 更多）；「更多」打开底部 Sheet：设备、设置、系统运维与诊断、外观主题切换、账号与安全、退出登录。
- 版本号 `#ver` 元素保留，供脚本与诊断读取；视觉上移到品牌提示、账号 Popover、手机「更多」Sheet 与设置→关于。

### 样式与组件

- 删除 `assets/css/app.css`，拆为 8 个按顺序加载并进入 `sw.js` 预缓存的样式表：`tokens.css`、`base.css`、`layout.css`、`components.css`、`v-monitor.css`、`v-events.css`、`v-playback.css`、`v-admin.css`。
- `tokens.css` 是唯一允许出现原始色值的文件；视频区使用 `--media-matte`，浅色主题下仍为深色底。
- `ui.js` 新增 `drawer()`（桌面右侧 440–640 px 抽屉，手机底部/全屏 Sheet，ESC + 焦点陷阱）与 `popover()`（锚定浮层，同时只开一个）；新增 `statusBadge()` 与 `emptyState()`。
- `theme.js` 在切换主题时广播 `kanjia:themechange`（保留旧的 `kanjia:theme`）；`util.js` 新增 `getEventTypeColor()`，`themePalette()` 增加图表段，画布图表与时间轴随主题重绘。

### 页面

- 概览：健康横幅（相机/录像/告警一句话摘要 + 查看实时/打开回放）+ 4 张 KPI 卡 + 摄像头健康清单 + 24 小时事件柱状图 + 最近事件；未恢复告警可在横幅内确认。
- 实时：顶部统一控制条（宫格分段、镜头筛选；右侧全局画质与「显示与传输」Popover）；媒体舞台统一 16:9 与 `--media-matte` 底色，HUD 状态与操作按钮浮在画面底部，PTZ 摇杆常驻右下角；后台流指示 `.stream-pill` 全局可见。
- 回放：统一工作区页头（模式切换、镜头选择、日期条、刷新新段、更多 Popover）；视频舞台下方一体化控制条，含「上一录像段 / 下一录像段」（`GET /api/recordings/neighbors`）；时间轴、缺口、事件图例合并为底部 Dock，缺口与事件列表在抽屉中展示；导出改为抽屉，先调 `/api/export/plan` 预览段数/大小/时长再确认。
- 事件：筛选条（类型分段、时间范围、搜索、SSE 状态）+ 密度直方图 + 卡片列表；批量操作移到底部浮动条；事件详情改为抽屉（桌面 620 px，手机全屏），顶部固定视频/封面，下方三个 Tab：事件总览、封面工作台、诊断。
- 设备：设备卡 + 镜头行（录像/检测快速开关、画质状态）+ 镜头配置抽屉（录像模式、AI 目标规则、画质、运动检测、仅 RTSP 的地址与实时预览）；离线、停用或非录像镜头的预览改为占位文案，不再请求会返回 503 的预览接口。
- 设置：`views/settings.js` 拆为壳层 + 5 个领域子模块（`storage` / `intelligence` / `media-integration` / `account` / `ops-maint`），共 15 个分区；运维（媒体 / 磁盘 / 审计三个 Tab）并入 `#/settings?sec=ops`。
- 分享页与离线页：主题预初始化、分享页主题切换按钮，分享页事件颜色改读 `tokens.css` 的 `--ev-*`；`manifest.webmanifest` 的快捷方式改为 `#/playback?mode=multi`。

### 检查脚本

- 新增 `scripts/check_frontend_assets.py`：检查未定义/禁用的 CSS 变量、`tokens.css` 之外的原始色值、`index.html` / `share.html` 引用的资源与 `sw.js` 预缓存清单是否存在、`type="pass"` 等已知陷阱。
- `scripts/_m8_check.py` 适配新的样式文件名；删除已失效的一次性迁移脚本 `scripts/_tokens_migrate.js`。

## 三、修复

| ID | 问题 | 处理 |
| --- | --- | --- |
| Round 70 验收 | 设置→账号与安全「修改密码」始终失败（400）：前端发送 `{old_password,new_password}`，后端 `POST /api/auth/password` 期望 `{old,new}` | 改为发送 `{old,new}`；验收 `password_change` 返回 200 并提示「密码已更新」 |
| Round 70 验收 | 添加设备的 ONVIF 口令框是 `type="pass"`（非法类型），浏览器按文本框显示明文 | 改为 `type="password" autocomplete="new-password"` |
| KJ-R42-007 | 设置→录像与存储的「短片占用」`#sClipInv` 一直停在「正在核实…」：元素在 `rec` 分区，异步请求却写在 `maint` 分区 | 在 `rec` 渲染后异步请求 `/api/maintenance/clips/inventory` 并回填 |
| Round 70 验收 | 设置页开关 `.sw` 在窄屏被 `input{width:100%}` 撑宽，390/320 px 出现 4 px 溢出 | 为 `.field .sw input` 固定 38 px 宽度；390/320 px 实测溢出 0 |
| Round 70 验收 | 相机页对离线 / 非录像镜头请求预览返回 503，页面显示破图 | 按相机/镜头状态显示占位（相机已停用 / 镜头已关闭 / 无镜头等），不再请求 503 预览 |

## 四、兼容性与升级

- 数据库：无 schema 变更，无数据迁移。
- 接口与配置：无新增或变更的后端接口与配置项；`GET /api/recordings/neighbors` 沿用既有实现。
- 前端资源：`app.css` 已删除，改由 8 个样式模块提供；`sw.js` 预缓存清单同步更新。旧链接 `#/ops`、`#/sync` 仍可用并自动规范化。
- 回滚：镜像回退到 `kanjia:v0.36.94` 即可；旧前端资源随旧镜像恢复，数据目录不用回退。

## 五、已知限制

- 本版验收在 Playwright 驱动的桌面 Chrome 上完成（dark/light × 1440/1024/390/320 × 24 页 = 192 项页面审计，overflow 0）；Safari / Firefox 与真实移动设备未验证。
- 生产 AFTER 截图与生产验收由本轮审计流程另行采集，不在本文件内。
- 设置页拆分为多个 ES 模块后，旧缓存客户端首次加载会重新拉取全部静态资源（`sw.js` 版本已更新）。
- 已知旧问题（与本次改动无关，见 Round 69 交接）：`GET /api/events/{id}` 偶发 404（观察中）、非录像策略镜头每 30 s 重连的 WARN。

## 六、下载与验证

| 资产 | 字节 | sha256 |
| --- | --- | --- |
| `kanjiad-linux-amd64` | 22768368 | `daa3fb6b12a19c303ab56acb0f96641664ea83448db90a9dc6cf43741156fc27` |
| `kanjiad-linux-amd64.sha256` | 86 | — |
| `kanjia-media-core-linux-amd64` | 1026336 | `da464fcb17fd0d5f025f2305faec2cae348768bfad23dfd53d15007c692e088f` |
| `kanjia-media-core-linux-amd64.sha256` | 96 | — |
| `kanjia-image-v0.37.0.tar` | 215126528 | `6e59e9d5c1ad1719dd5659e64e62382c24a88411bcf6a1416fcbc6c310479ab5` |
| `kanjia-image-v0.37.0.tar.sha256` | 83 | — |
| `kanjia-image-v0.37.0.manifest.json` | 897 | `b5da5750749095a719afa3da64701b912ea2b090410081fbdeb6a5453d76285e` |

验证：`sha256sum -c kanjiad-linux-amd64.sha256`，再运行 `./kanjiad -version`；镜像 `docker load -i kanjia-image-v0.37.0.tar` 后 `docker run --rm kanjia:v0.37.0 -version`。
