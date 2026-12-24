# UI/UX 审计 — Round 64（v0.36.87）

- 生产基线 BEFORE：v0.36.86（`6d6b89b`），2026-12-24 12:2x CST 采集，37 项中 36 张成功、1 项采集失败（见下）
- 生产 AFTER：v0.36.87（`764c5a1`），2026-12-24 12:3x CST 采集，37/37 成功 + 4 张存储卡片特写
- 截图包：`KANJIA-UI-ROUND-64-v0.36.87.zip`（`production/before`、`production/after`、`laboratory/`、`screenshot-index.json`、`SHA256SUMS`、`README.md`）
- 采集方式：本机 Chrome（headless，Playwright）打开生产 Web UI，注入已登录令牌（不绕过认证）；所有截图 `overflow_px = 0`

## 一、覆盖矩阵

| 路由 / 动作 | BEFORE（v0.36.86） | AFTER（v0.36.87） | 视口 / 主题 |
| --- | --- | --- | --- |
| `#/events` 列表 | 有 | 有 | 1440x900 深/浅、1024x768、390x844 深/浅、320x720 深/浅 |
| `#/events?clip_state=recoverable|generating|unavailable|playable` | 有（4 状态） | 有（4 状态） | 1440x900 深/浅 |
| 事件详情（partial / full / 抽查） | 有 | 有 | 1440x900 深/浅 |
| 封面工作台（寻找运动画面 → 候选帧） | 采集失败（脚本先关闭工作台，见下） | 有 | 1440x900 |
| 原始录像回放（详情跳回放） | 有 | 有 | 1440x900 |
| `#/overview`、`#/live`、`#/playback`、`#/cameras` | 有 | 有 | 1440x900 深/浅 |
| `#/settings?sec=rec` 整页 | 有 | 有 | 1440x900 深/浅 |
| 「本项目占用与维护」卡片特写 | 无（未滚到卡片位置） | 有 4 张 | 1440x900 深/浅、390x844、320x720 |
| 平板 1024x768 | 事件列表、详情 | 事件列表、详情 | 深色 |
| 手机 390 / 320 | 事件列表、详情 | 事件列表、详情 | 深/浅 |

### BEFORE 的两处缺口（如实记录，不算通过）

1. `cover-workbench-desktop`：BEFORE 采集脚本先点了关闭再截图，`wait_for_selector('[data-cover-wb]')` 超时。`flow-before.json` 记录工作台 `opened=true`、`candidates=6`，说明 v0.36.86 上该入口可用——这是采集脚本缺陷，不是功能缺失。AFTER 采集已改为 `keep_open=True` 并在截图后再关闭，37/37 成功。
2. 存储卡片：BEFORE 没有滚动到卡片的特写；该路由的 BEFORE 以整页 `settings-storage-desktop` 为准。

## 二、本轮用户可见变化（与代码一致）

| 位置 | 旧行为（v0.36.86） | 新行为（v0.36.87） | 证据 |
| --- | --- | --- | --- |
| 事件卡片 | `confirmed_motion` 无对应封面标签；触发帧常为「未验证」 | 事件创建即带同帧证据：卡片徽标「确认移动」，封面 `thumb_quality=motion_confirmed`、`thumb_source=trigger_frame` | LAB event 203；`event_cover_accept.py` 第 7 项；生产观察 3 个历史事件 `thumb_quality=motion_confirmed`（均为部署前，`thumb_evidence` 为空） |
| 事件详情 | 封面提示较笼统 | 「当前封面为触发时刻的已确认运动画面。」；`thumb_evidence` 缺失时仍显示旧标签，不伪造证据 | LAB 详情文案；`thumbs_evidence_test.go` |
| 原始录像标签 | 状态依赖 `coverage` 子对象，缺字段时可能显示「录像已关闭」 | 顶层 `raw_media_state` / `raw_reason_code` 与 `coverage` 一致；`blocked` 且原因未知显示「原始录像未保留（原因未知）」，`unknown` 显示「原始录像状态未知」，不再把未知归因为「录像已关闭」 | `event_coverage_test.go` 9 例；生产 300 事件：294 available / 6 partial；`events.js` 改动 |
| 缺口原因 | 摄像头离线只显示通用缺口 | 离线告警窗口内的不可恢复缺口标「摄像头离线期间没有画面」(`camera_offline`) | `TestOutageGapExplainsCameraOffline`；生产 25963 `pre_roll_missing` 仍如实显示 |
| 设置 → 录像与存储「本项目占用与维护」 | 只显示部分字段，缺失当 0；计划估算与实测释放混在一起 | 新卡片：回滚状态、可恢复自动备份 N / 目标 3、有效/无效/旧格式备份及字节、最近有效备份年龄、固定/保护/最长保留/上限、计划估算可清理 vs 最近实测释放（并注明 Docker 显示大小 ≠ 实际回收）、维护计划（间隔/上次尝试/上次成功/下次运行/上次错误）、摘要新鲜度与错误；缺失/未知一律显示「未知」 | `housekeeping_test.go` 3 组；LAB 夹具 5 例；生产 `hk-status-after2.json` 与 4 张卡片截图 |
| 封面候选工作台 | 候选按请求毫秒采样，质量与推荐可能不一致 | 候选来自原始录像真实 PTS（标注推算），质量/推荐与自动封面同一套离散判定（Rust 协议 3） | LAB 6 候选、apply/undo；CI `51508884780` |

## 三、状态与错误态

- 存储卡片在 LAB 夹具里验证 5 种状态：missing（`尚无宿主统计`）、ok、degraded（回滚未知 / 恢复点不足 2 套 / 保护集超预算 / 无效自动备份 2 套 / 摘要错误 / partial）、stale（`已过期` / `状态 stale`）、old_schema（旧摘要缺字段 → 各项「未知」，不显示 0）。生产当前为 ok 状态。
- 事件详情错误态：`detail-partial`（真实缺口 26005，含 `recording_gap` 缺口）、`detail-full`、`detail-verified`、`clip_state` 四种筛选页均在 BEFORE/AFTER 对照中采集。
- 摘要新鲜度 >1h 或 `freshness.stale=true` 时卡片顶部出现「已过期」提示（Go 校验 + 前端）。

## 四、无障碍与交互（做了 / 没做）

- 已做：模态框可 `Escape` 关闭、`[data-close]` 关闭；候选工作台按钮均为真实 `<button>`；深/浅双主题；窄屏 390/320 无横向溢出（`overflow_px=0`，实测 `scrollWidth - clientWidth`）；页面无 console 错误（LAB `no page errors` 检查）。
- NOT_RUN：键盘 Tab 顺序与焦点陷阱未逐项验证；触屏手势未验证（只验证视口布局）；屏幕阅读器未验证；生产环境未做 apply/undo 交互（只在 LAB/CI 做）。

## 五、脱敏范围

- 截图：对页面内所有 `video/img/canvas` 与背景媒体覆盖不透明遮罩（真实摄像头画面不出现），文本层替换摄像头/镜头别名、IP、MAC、16 位十六进制 ID、`/volN/...` 与 `/home/...` 路径、长数字；用户名显示为「账号」。
- 压缩包内 JSON：`scrub_text` 处理 IP、镜头 ID、路径、URL、`t=` 令牌；打包前 `LEAK` 正则扫描失败即中止。
- 未脱敏项：页面布局、按钮文案、数值（容量/计数/时间）保留，用于对照业务状态。

## 六、结论

- 本轮所有用户可见改动均在真实生产 UI 上采集到 AFTER 证据，且无横向溢出。
- BEFORE 缺 `cover-workbench-desktop` 与存储卡片特写两处，已在上文和 ZIP README 里写明；不把 BEFORE 的缺口当作“功能新增”的证据。
- 生产自然 `motion_confirmed` 同帧封面样本在观察窗口为 0，UI 上的「确认移动」在 LAB/CI 有实证，生产只看到历史 3 例（部署前、无 `thumb_evidence`）——如实标 NOT_PROD_VERIFIED。
