# UI/UX 审计 — Round 67（v0.36.91）

- 生产基线 BEFORE：v0.36.90（`29c8040`），2026-12-24 22:07 CST 采集，23 张
- 生产 AFTER：v0.36.91（`213f244`），2026-12-24 22:24 CST 采集，23 张
- 截图包：`KANJIA-UI-ROUND-67-v0.36.91.zip`（`production/before`、`production/after`、`production/flow-before.json`、`production/flow-after.json`、`production/ui-accept-prod.json`、`production/event-jump-prod.json`、`production/event-jump/`、`laboratory/multi-lane/`、`laboratory/days-failure/`、`laboratory/event-jump-lab/`、`laboratory/*.json`、`screenshot-index.json`、`SHA256SUMS`、`README.md`）
- 采集方式：本机 Chrome（headless，Playwright，`executable_path=C:/Program Files/Google/Chrome/Application/chrome.exe`）打开生产 Web UI，注入已登录令牌（不绕过认证）；所有生产截图 `overflow_px = 0`
- 采集脚本：`runs/r67/shots67.py`；索引：`runs/r67/shots-before/screenshot-index.json`、`runs/r67/shots-after/screenshot-index.json`

## 一、覆盖矩阵

| 路由 / 动作 | BEFORE（v0.36.90） | AFTER（v0.36.91） | 视口 / 主题 |
| --- | --- | --- | --- |
| `#/playback` 单镜头（日期条 + 预览 + 时间轴） | 有 | 有（日期范围标签常显「统计范围：当前镜头」） | 1440x900 深/浅、1024x768、390x844、320x568/720 |
| `#/playback?mode=multi`（2 路 / 3 路） | 有 | 有 | 1440x900 深/浅、1024x768、390x844、320x568/720 |
| 全部日期弹层 `#wsDaysAll` | 有（13 个日期） | 有（13 个日期，范围文案「当前镜头 / 已选镜头 / 全部可回放镜头」） | 1440x900、390x844 |
| `#/sync` 兼容深链接 | 有（规范化） | 有（规范化，保留 day/t/lens/lenses/layout） | 1440x900、390x844 |
| `#/events` 事件详情 → 回放（本体 / 前录） | 有入口，但前录跳转后事件来源条丢失（KJ-R67-004） | 有，前录跳转后来源条保留事件上下文 | 1440x900、390x844 |
| `#/cameras` 最近中断行 + 查看回放 | 有 | 有（未改） | 1440x900、390x844 |
| `#/overview` / `#/settings?sec=rec` | 有 | 有（未改） | 1440x900 |
| LAB 4 路 / 6 路网格 | — | 有（4 路 2x2、6 路 3x2，聚焦/单镜头/时间轴） | 1440x900 深/浅、1024x768、390x844、320x568 |
| LAB 日期 API 500 → 重试 → 恢复 | — | 有（5 张） | 1440x900、390x844、320x568 |
| LAB 事件详情 → 回放 | — | 有（3 张） | 1440x900、390x844 |

## 二、本轮用户可见变化（与代码一致）

| 位置 | 旧行为（v0.36.90） | 新行为（v0.36.91） | 证据 |
| --- | --- | --- | --- |
| 回放日期范围标签 `#wsDaysScopeTag` | 只在范围=全部时显示 | 常显「统计范围：当前镜头 / 已选镜头 / 全部可回放镜头」 | `playback.js daysScopeLabel()`；AFTER `flow` |
| 日期列表请求失败 | 旧日期条被错误替换为错误文案 | 保留已证实的旧列表 + 内联错误 + `#wsDaysRetry`，焦点移到重试按钮；成功后恢复 | `playback.js renderDays()` 的 `keepOld` / `daysFocusPending`；LAB `playback-fail` 37/37 |
| 浅色主题多镜头 pane 标题 | 对比度 1.03（几乎不可读） | 15.37 | `playback_fail_accept.py` 实测对比度；`app.css` 追加规则 |
| 事件详情 → 「从已保存的前录播放」 | 跳转后事件来源条消失（来源上下文丢失） | 保留来源条，`evsource.id` 仍为原事件 | 生产 `prod-event-jump` 20/20；`events.js jumpRaw()` 用跳转锚点存档 |
| 经 API 新增相机镜头名 | 乱码「闀滃ご1」 | 「镜头1」（如「indoor 镜头1」「yard 镜头1」） | 生产 AFTER 镜头标题；`handlers_cameras.go:410` 修复 |
| 单镜头 `lens=` 查询 scope | 服务端返回 `scope=lenses`（语义误导） | `scope=lens`、`lenses=[lens]` | 生产 after-probe `scope_contract` |
| 有录像日期查询 | 逐日一条 SQL（7/30/90/366 天 = 8/31/91/367 次） | 31 天有界 span 查询（1/1/3/12 次），日期结果一致 | `runs/r67/perf_prod_before.json` / `perf_prod_after.json` |

## 三、状态与错误态

- 日期加载失败：内联错误 + 重试按钮（`#wsDaysRetry`），不清空已证实的日期条；连续切换镜头/模式时 `AbortController` + 序列号丢弃旧响应。
- 无录像日 / 未来日 / 早于已加载范围：`#wsDayEmpty` 三种文案 + 跳转按钮（R66）。
- 回放 pane 状态词：未加载 / 加载中… / 已就绪 / 播放中 / 已暂停 / 该时刻没有此镜头录像 / 该镜头当天没有录像 / 读取失败 / 状态过期（`STATE_WORDS`）。
- 事件详情：raw 状态与原因按 coverage 区分（R65），无 coverage 不显示跳转按钮。
- 已知未修：回放游标晚于当天最后一段时提示「该镜头当天没有录像」（KJ-R67-008，OPEN）。
- 已知未修：浏览器无 HEVC 解码器时 HEVC pane 显示「读取失败」，未区分「编码不支持」（KJ-R67-010，OPEN；CI 的 Playwright chromium 即此情形，验收脚本已按 `undecodable_hevc` 显式记录）。

## 四、无障碍与交互（做了 / 没做）

- 做了：日期条/范围标签文本随范围切换；失败态 `role="alert"`；焦点保持在日期条或重试按钮；键盘可离开播放键；触控目标 ≥32px（≤560px 规则）。
- 做了：生产 UI 验收 `playback_ui_accept.py` 37 项（含键盘、焦点、overflow、移动端导航）；LAB `playback_multi_accept.py` 55 项。
- 没做：屏幕阅读器实读、iOS/Safari 实机、触屏手势（NOT_RUN）。

## 五、脱敏范围

- 截图对真实画面/人脸区域做不透明最小遮挡（`masked_media`），不改变布局与业务状态。
- 文本中的内网地址、镜头/相机标识、路径、令牌在截图包 JSON 里替换为 `IP` / `lens-x` / `camera-x` / `/DATA/...` / `HOST`。
- 截图包不入库；凭据不写进仓库、日志、命令行参数或报告。

## 六、结论

- 生产 BEFORE/AFTER 均为真实生产实例采集，版本号写入每张截图索引；44 张生产截图 overflow 全 0；LAB 补充 21 张（multi-lane 13、days-failure 5、event-jump 3）。
- 统一回放的单/多镜头、日期条、弹层、`#/sync` 兼容、事件详情跳转在生产可操作并有浏览器验收证据；4/6 路网格与失败路径只在 LAB 验证（NOT_PROD_VERIFIED）。
- LAB 镜头名：重建后的 v0.36.91 镜像新增 lab-1/lab-2 名称正常，lab-3..6 是修复前旧库行仍显示乱码，已在 `laboratory/multi-lane` 注记；生产不受影响。
- 剩余 UI 缺陷：KJ-R67-008（live tail 文案）、KJ-R67-010（HEVC 无解码器时显示「读取失败」）。