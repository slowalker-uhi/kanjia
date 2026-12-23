# UI/UX 审计 — Round 60

## 交付入口

- 事件详情「当前封面」：显示封面小图 + 「寻找运动画面」按钮 → 打开候选工作台（`coverWorkbenchHTML`）：最多 6 张候选缩略图（按真实媒体相对时间排序）、来源（原始/归档/短片）、时间/相对偏移、质量说明（motion_nearby / target_present / representative / unverified）、推荐标记；「设为事件封面」按候选 index 调 `POST /api/events/{id}/cover-candidates/{job}/apply`，结果提示（已更新/无更优/已过期/失败），可短时撤销。
- 事件列表组卡：显示「组内 N 次 · 原始可用 X/N · 展开」，展开后每成员显示各自原始状态与跳转。
- 设置页存储区：容量暂停横幅「容量不足，录制已暂停…」（`data-capacity-paused`）。
- 原有 R57 抽查（media-check）、R58 原始状态标签、R59 封面重选入口保留；R60 后候选工作台位于「当前封面」下，不新增全局页面。

## 截图与验收

- BEFORE：v0.36.79 生产 33 张（desktop 1440×900 / tablet 1024×768 / mobile 390×844 / 320×844，深浅色）；overflow 0。
- AFTER：v0.36.81 生产 33 张；overflow 0。
- flow-after.json：事件详情→候选工作台真实任务 25173→候选 5 张→推荐 index 1→apply→undo 全链路记录。
- UI ZIP：`KANJIA-UI-ROUND-60-v0.36.81.zip`（76 entries，66 shots，含 flow/probe/audit/guard 证据与 SHA256SUMS）。

## 未验证

- UI harness 未恢复（连续第三轮 NOT_RUN）；未跑 Playwright 自动化矩阵（320/390/1024/1440、深浅色、键盘/焦点、overflow 回归）。
- 真实空镜→主体封面的人工内容核对 NOT_RUN（生产 25173 仅验证候选/应用/撤销与 engine=rust，未逐帧确认画面主体）。
- 移动端候选工作台交互、撤销 TTL 真实操作 NOT_RUN。
