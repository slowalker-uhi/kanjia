# Round 56 UI/UX 审计 — 录像时钟来源与前录四态

## 1. 用户可见变化

| 位置 | 旧（v0.36.71） | 新（v0.36.74） |
|---|---|---|
| 事件详情「本次录像范围」 | 前录只有「满足 / 缺失」；缺口明细平铺；无锚点来源说明 | 前录四态：**前录满足 / 前录待写入 X / 前录缺失 X / 未知**；锚点质量「推算（estimated）/ 已确认 / 旧数据 / 无可靠锚点」+ 来源（decode_output_clock）+ 原因；证据层级「仅索引证据（index_only）」；技术细节折叠在 `<details class="ev-cover-more">` |
| 前录跳转按钮 | 任意有 pre 值即显示 | 仅 `pre_state === satisfied` 且存在可信 preStart 时显示；点击时实时读取最新 preStart（不再用过期闭包） |
| 详情轮询 | 仅 `status==="pending"` 或 clip/thumb pending；覆盖刷新会 `innerHTML` 重建 `<video>` | `pending_tail_ms > 0` 或 `status==="pending"` 即轮询（退避 2.5s→10s，上限 60 次/300s）；覆盖、缩略图、重试按钮、底部按钮原地 patch，保留 video 节点/currentTime/播放状态/焦点；超时显示「尚未完成，最后检查时间 … + 刷新」；技术细节可展开 |
| 错误/未知状态 | 回退到确认帧并显示「前录满足」 | `pre_state=unknown` + 「无可靠锚点」，不显示前录跳转 |

## 2. 交互与生命周期

- 单控制器 `ctl`：一个 `setTimeout`、一个 `AbortController`、一个 in-flight 请求、generation 计数；关闭/切换事件/路由变化时 abort + 清 timer；过期响应丢弃。
- 轮询仅在需要时进行（clip/thumb/coverage pending），不永久高频轮询。
- `refreshCoverage` / `refreshThumb` / `refreshRetryInfo` / `refreshFoot` 只替换对应区域，不触发 `paint()`（除首次/`clipSig` 变化）。
- `preStartOf` 在点击时由 `ctl.current` 计算，避免旧闭包。

## 3. 验证

- UI harness：**117/117**（LAB，真实 Chrome + 合成媒体）：
  - 301：播放中 coverage 由 partial+pending（pre_state=pending）→ satisfied；video 同节点、currentTime 递增、GET 次数增加、未刷新页面；前录跳转按钮在满足后原地出现；
  - 302：pre_state=pending 显示「前录待写入」+「收尾写入中」+ 锚点推算 + 仅索引证据；
  - 303：pre_state=unknown 显示「未知」+「无可靠锚点」+ 无前录跳转。
- Node：97 pass / 0 fail。
- 生产截图：BEFORE 32 张（v0.36.71，2026-12-21T17:37Z 采集）+ AFTER 32 张（v0.36.74，2026-12-22T03:23Z 后采集），desktop 1440×900 / tablet 1024×768 / mobile 390×844 / 320 宽度，dark/light，overflow 0；截图索引与 SHA256SUMS 在 `KANJIA-UI-ROUND-56-v0.36.74.zip`。
- 生产只读：674 条 ended 事件中 satisfied 560 / missing 114；新自然事件 3 条（24032/24033/24038）显示 estimated / decode_output_clock / index_only。

## 4. 未验证 / 限制

- 生产真实 mixed pending（partial/none + pending_tail_ms>0）自然样本未出现 —— 仅 LAB harness 验证；
- 帧级解码证据未在 UI 展示（evidence=index_only，按设计诚实标注）；
- 源 PTS 精确锚点未实现；
- 无障碍 axe / 200% 缩放 / 键盘全流程本轮未复测（沿用既有结果）。
