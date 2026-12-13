# Round 21 UI/UX 审计

- 生产版本：BEFORE v0.36.22（19:0x 前）→ AFTER **v0.36.24**（`a18a71d`，2026-12-13 19:09:29–19:11:34 +08:00）
- 采集：本机真实 Chrome，既有管理员账号，一次合法会话逐页采集；53 张 BEFORE + 53 张 AFTER
- 交付包：`runs/r21/KANJIA-UI-ROUND-21-v0.36.24.zip`，16,645,137 B，`bf93db3e…`，163 个成员
- 结论：R20 的截图缺陷（串页、假 ready、元数据残留）本轮修好并留下机器可读证据；同时暴露一个新的真实问题（事件页缩略图占位未收敛），已如实登记，不再用「ready」掩盖。

## 一、R20 缺陷的复核与修复

| R20 问题 | 本轮结论 | 证据 |
| --- | --- | --- |
| 运维三张图其实是概览页 | **复现并定位**：脚本点的是顶部导航 `.tabs a`，运维页标签是 `#opsTabs button[data-tab]` | BEFORE `desktop/ops-audit.png` 与概览同哈希 |
| 三张图中两张字节相同 | 同一个原因（都停在概览） | BEFORE 索引哈希 |
| `events` 仍是骨架却标 ready | 断言已加，**但本轮真的没收敛**：8 张卡片 + 16 个骨架占位 | AFTER `desktop/events.png` `{"ok":false,"cards":8,"skeleton":16}` |
| `settings-face` 加载中却标 ready | 断言只有 `no_loading`，没有业务锚点，属于**证据不足** | AFTER 行 `{"section":"face","no_loading":true}` |
| LAB 行缺 commit/时间/视口/DPR | 本轮 LAB 只有 1 行，字段齐全并单独标注 | `laboratory/lab-restart-note.png` |
| `text_head` 带设备名前缀 | 索引**删除**原始页面文本（104 行 `raw_text_dropped`），其余字符串统一脱敏 | `check_zip21.py`：0 个 IPv4、0 个 rtsp 地址 |

运维页修复后的证据（三张哈希互不相同）：

| 图 | 断言 |
| --- | --- |
| `desktop/ops-audit.png` | `{"ok":true,"tab":"audit","rows":100,"cards":1,"skeleton":0}` |
| `desktop/ops-disks.png` | `{"ok":true,"tab":"disks","rows":7,"cards":1,"skeleton":0}` |
| `desktop/ops-media.png` | `{"ok":true,"tab":"media","rows":6,"cards":1,"skeleton":0}` |

## 二、新的 ready 门禁

规则写进索引 `ready_gate`：一张图只有在**自己的断言**全部通过时才算 ready——锚点存在、期望文案出现、无加载文案、额外业务断言为真。

- 结果：160 行里 **1 行不通过**（`desktop/events.png`），状态从 `ready` 改为 `not-ready`，证据原文写进 `ready_gate.rows`。
- 这条门禁是**事后按已采集证据判定**的，没有重新截图，也没有改动生产状态；索引里记录了应用时间。

## 三、页面结构（AFTER，桌面 1440×900）

| 页面 | 状态 | 溢出 | 备注 |
| --- | --- | --- | --- |
| 概览 | ready | 0 | 含「上次重启」行（LAB 验证，生产本次为 compose 重建，不显示） |
| 实时 | ready | 0 | 4 路在播 + 2 路「等待资源」；页面内 API 6–13 ms |
| 回放 | ready | 0 | 单/多镜头切换保留 |
| 事件 | **not-ready** | 0 | 8 卡片 + 16 骨架占位 |
| 设备 | ready | 0 | 紧凑行 + 详情展开 |
| 运维 | ready | 0 | audit / disks / media 三页真实切换 |
| 设置 13 节 | ready | 0 | 其中 face 节只有 `no_loading` 断言，证据偏弱 |

- 移动端 390 与窄屏 320：所有采集页 `overflow_px=0`，底部五标签、顶部状态胶囊、更多菜单、设备详情、回放多镜头都在 AFTER 集合里。

## 四、仍然存在的问题

| ID | 问题 | 严重度 | 状态 |
| --- | --- | --- | --- |
| KJ-UI-R21-001 | 事件页缩略图占位（每卡 2 个骨架）在采集时刻仍未收敛 | P2 | OPEN（生产确认） |
| KJ-UI-R21-002 | 设置·人脸页缺少业务锚点断言（只有「无加载中」） | P3 | OPEN（证据不足） |
| KJ-UI-R19-002 | 页面媒体连接占满 H1 预算 | P1 | 有界降级已上线，根因未解 |

KJ-UI-R21-001 的诚实描述：8 张事件卡片本身已渲染，16 个骨架是卡片内的缩略图占位；页面并非空白，但也不是「全部就绪」。本轮不把它写成 ready，也不假装修好了——下一轮先确认缩略图占位是否有超时/失败兜底，再决定是修产品还是修断言。

## 五、没做的

- 无障碍 axe 扫描未接入（NOT_RUN）。
- 200 % 文字、横屏、安全区只在既有规则里检查，没有逐页实测（PARTIAL）。
- 事件详情返回后的筛选/滚动/SSE 保持未做端到端验证（NOT_RUN）。
- 设置·分享页、关于页本轮未单独复核内容真实性（沿用上一轮结论，标为未复核）。
