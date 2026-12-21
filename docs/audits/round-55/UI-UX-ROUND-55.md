# UI/UX 审计（Round 55）

## 一、本轮用户可见变化

- **事件详情「本次录像范围」**：显示首次有效发现 / 首次确认 / 最后确认 / 前录要求（满足或缺失 X 秒）/ 可用区间 / 缺口逐条（前录缺失、收尾缺失、录像中断、收尾写入中），以及「收尾写入中不等于已覆盖」的说明。
- **覆盖信息原地刷新**：短片/快照 ready 但 `pending_tail_ms>0`（或 coverage pending）时继续有界轮询；更新只替换 `[data-cov-wrap]` 区块与跳转按钮，不重建 `<video>`，保持播放进度、播放/暂停、焦点与滚动位置。达到轮询上限显示「尚未完成，最后检查时间 … + 刷新」，停止原因可见。
- **状态区分**：已发生缺口（永久）与收尾写入中（可等待）分开显示；`partial/none` 不再掩盖 `pending_tail`。

## 二、验证

| 项目 | 结果 |
|---|---|
| UI harness（Playwright + 真 Chrome，合成媒体） | **113/113**，page_errors=[]；包含 301 播放中覆盖 partial+writing_tail→full：video 元素同一、currentTime 递增、播放保持、GET 增加、页面不刷新 |
| 生产 BEFORE 截图（v0.36.70，`53a3042`） | 32 张，overflow 0 |
| 生产 AFTER 截图（v0.36.71，`1588aba`） | 32 张，overflow 0 |
| 主题/响应式 | 桌面 1440、平板 1024、手机 390、320 宽度检查（生产截图包）；明暗主题 |
| 旧功能回归 | node 97/97；播放工作台、事件、快照/短片、同步、概览、设置、运维页面截图与交互流程（flow-before/after.json） |

## 三、限制

- 生产上未出现自然的 `partial/none + pending_tail>0` 事件，mixed-pending 的播放不打断行为仅 **LAB_VERIFIED**（UI harness 合成契约输出）。
- 真实生产的新自然 AI_TARGET 事件在 v0.36.71 部署后观察窗内未出现（NOT_RUN）。
- 截图包内对真实画面、姓名、镜头 ID、凭据、内网地址做不透明遮挡；LAB 截图与生产截图分目录存放。
