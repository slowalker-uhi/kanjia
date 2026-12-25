# UI/UX 审计 — Round 71

- 产品版本：v0.37.0（产品 commit `8e9336bb1d4e72bbd573733017fdd1f134d5a3f0`；tag `v0.37.0` → `e2874e24…`）；基线/回滚 v0.36.94（`eb85c31d…`）
- 本轮性质：**只读生产日常运转健康审查**；**无 UI 变更、无部署、无新截图**。
- 审计对象：生产 v0.37.0 前端在观察窗口（2026-12-25T14:43:55Z → 16:19:10Z）内的只读运行态；不重新做视觉/交互审计。
- 规范依据：`docs/ui-ux-guidelines.md`、`docs/ui-feature-map.md`（Round 70 起更新，本轮无变更）

## 一、结论

- **无新 UI 缺陷**：观察窗口内无 ERROR、无 HTTP 5xx、无前端静态资源 404（仅 3 条 404 为 R70 验收探针，见 `AUDIT-ROUND-71.md` KJ-R71-004）；`/index.html`、`/sw.js`、`/manifest.webmanifest`、`/assets/css/tokens.css`、`/assets/js/main.js`、`/offline.html`、`/share.html` 全部 200，前端资源与 PWA 缓存入口完好。
- 生产 UI 沿用 **v0.37.0 Round 70 AFTER 基线**：108 张（4 视口 × dark/light × 15 页）+ 交互 28 张，已交付；**本轮未新增截图**——无 UI 变更、无部署，重复采集只会产生无意义的生产浏览器会话与凭据使用，不采集。
- 开放 UI P3 沿用（本轮无 UI 变更，未处理）：**KJ-R70-007** 移动端触控目标（`.btn.sm` 28–32 px、`.sw` 38×22 px，低于指南 44×44 px）；**KJ-R70-008** 回放导出抽屉「跨度」与「有效时长」口径文案。工程项 **KJ-R70-009**（`check_frontend_assets.py` 未接 gate/CI）仍开放；**KJ-R70-013**（`share.html` 未采集生产截图）仍 NOT_RUN。

## 二、截图基线（沿用 Round 70，未重采）

| 项 | 内容 |
| --- | --- |
| BEFORE | v0.36.94，48 张（4 视口 × 11 页 + login 2 + event-detail 2），10:55:37Z |
| AFTER | v0.37.0（`e2874e2`），108/108 ok：4 视口（1440×900 / 1024×768 / 390×844 / 320×568）× dark/light × 15 页；`overflow_px=0`、console 0、pageerror 0、HTTP 0 |
| 交互 | 28/28（desktop 14 + mobile 14），15:21:36Z–15:24:44Z；全部 `overflow_px=0`、console 0 |
| 截图包 | `KANJIA-UI-ROUND-70-v0.37.0.zip` 25,240,502 B，sha256 `e7ace879…b7e7`（gitignored，不入库；所有者已收到，已随 `docs/audits/round-70/` 本地移除） |
| Round 71 | **未新增截图 / 未生成截图 ZIP**（无 UI 变更、无部署） |

- 说明：R70 的截图包已按「只保留当前轮」约定随 `docs/audits/round-70/` 整体从本地清除；需要回查时，报告文字在 git 历史里（`git show 39de182:docs/audits/round-70/ROUND-70-REPORT.md` 等），截图 ZIP 删除后不可恢复（所有者已收到）。

## 三、只读运行态中的 UI 相关观察

- 观察窗口内 401 共 3 条：1 条为重启前旧截图浏览器令牌（15:14:10Z），2 条为 LAN 浏览器旧令牌（15:33:00Z），根因为 `maxSessions=20` 裁剪旧会话（KJ-R71-002，OBSERVING，非缺陷）；15:33:11Z 重新登录后实时页正常打开（5 镜头 live session）。属既有登录态行为，非 UI 缺陷。
- 无前端 console/资源类日志（前端错误不上报服务端）；静态资源与 `/api/health` 200 表明壳与缓存清单正常。
- 生产 5 相机 / 6 镜头中 C4 离线（`camera_offline` open 告警沿用），页面离线状态/占位文案属既有设计（Round 70 AFTER 已覆盖 `cameras` 页占位态）。

## 四、已知限制与未验证项（沿用）

- **P3 遗留**：KJ-R70-007 触控目标偏小；KJ-R70-008 导出抽屉「跨度」文案。
- **观察**：KJ-R70-012 CSP 仍为 `Content-Security-Policy-Report-Only`（`internal/httpapi/middleware.go:189`，内联主题预初始化触发 report-only 报告，console.info 非错误）；KJ-R70-010 计划内 `scheduled refresh` 自重启（15:14:06Z，非缺陷，会打断采集）；KJ-R70-013 `share.html` 未采集生产截图（NOT_RUN，唯一看板 token 哈希不可取回）。
- **未运行 / 未验证**：Safari / Firefox 与真实移动设备渲染；屏幕阅读器朗读顺序；真实触摸手势；自动对比度采样；CSP 强制模式；integration 工作流 browser 验收（均 NOT_RUN，本轮无 UI 变更，未重跑）。
- 本轮未运行任何 UI 验收脚本（`verify_ui.py` 等），因为无 UI 变更、无部署；不把 R70 的结果说成本轮新结果。

## 五、结论

Round 71 无 UI 变更、无部署，生产前端保持 v0.37.0（`e2874e2`）Round 70 AFTER 基线；观察窗口内无 UI 相关 ERROR / 5xx，无新 UI 缺陷；开放 UI P3（KJ-R70-007 触控目标、KJ-R70-008 导出跨度文案）与 NOT_RUN 项（KJ-R70-013 `share.html`）如实沿用；本轮未新增截图与截图 ZIP。
