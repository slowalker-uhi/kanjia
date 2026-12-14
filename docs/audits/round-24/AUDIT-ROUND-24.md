# Round 24 统一问题登记册

字段固定：ID、标题、发现来源、环境、观察窗口、频次、预期行为、实际行为、业务影响、严重度、证据等级、证据、根因、状态、修复/建议、验收标准。

状态词表：OPEN / PARTIAL / CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED / DISPROVED / BLOCKED / NOT_RUN / NOT_APPLICABLE / OBSERVING / DEFERRED。
历史 ID 不改名、不重定义；本轮新增 5 条，更正 4 条 R23 结论。

---

## 一、本轮新发现

### KJ-UI-R24-001 — 概览「其中人 0 次」只统计第一页 300 行

| 字段 | 内容 |
|---|---|
| 发现来源 | 外部复审（R23 报告「300+ 事件 0 人物」）+ 本轮生产库核对 |
| 环境 | 生产 `TARGET`，v0.36.26 → v0.36.27 |
| 观察窗口 | 2026-12-13T16:05:48Z（库快照）与 2026-12-14T01:44Z（复采） |
| 频次 | 每次进入概览必现（一天 >300 条 motion 时） |
| 预期行为 | 卡片与镜头表显示当日真实人物事件数 |
| 实际行为 | 显示「其中人 0 次」，镜头表 16/142/142 |
| 业务影响 | 用户以为检测失效，实际检测正常——误导性最强的一类错误 |
| 严重度 | P1 |
| 证据等级 | 生产确认 |
| 证据 | `runs/r24/events-audit.json`（person 1,721 / 24 h 77）、`runs/r24/prod-api24.json`（部署后 person 77、motion 2,025） |
| 根因 | `internal/web/dist/assets/js/views/overview.js` 用 `api("/api/events?...&limit=300")` 的返回数组做 `filter(type==='person')`，只数第一页 |
| 状态 | FIXED / RELEASED / DEPLOYED（`a7d5208`，v0.36.27） |
| 修复 | 改用 `events24.total` 与服务端 `?type=person&limit=1`、`?lens=<id>&limit=1` 计数；未知显示「未知」/「—」 |
| 验收标准 | 概览人物数与 `/api/events?from=<24h>&type=person` 的 `total` 一致；接口失败时显示未知而不是 0 |

### KJ-UI-R24-002 — 截图管线漏掉懒加载与小尺寸缩略图，真实画面泄露

| 字段 | 内容 |
|---|---|
| 发现来源 | 外部复审（R23 包 `production/before/narrow/cameras.png`、`after/mobile/cameras-full.png` 可见家庭画面，`masked_rects=0`） |
| 环境 | 生产截图采集（本机 Chrome → 生产服务） |
| 观察窗口 | R23 采集（2026-12-13 22:41–23:35 +0800）与本轮重采 |
| 频次 | 4/160 张（手机与 320 宽相机页、整页） |
| 预期行为 | 所有真实画面区域被不透明蒙版覆盖 |
| 实际行为 | 56×42 缩略图与 `loading=lazy` 未加载图被尺寸门限过滤，未生成矩形 |
| 业务影响 | 隐私泄露；包一旦分发不可召回 |
| 严重度 | P0 |
| 证据等级 | 生产确认 |
| 证据 | `runs/r24/inspect_r23.py` 输出、`runs/r24/ui-production-before` 修复后各行 `masked_rects`（相机页 5/5/3/5） |
| 根因 | `RECTS_JS` 只按 `naturalWidth>=48 && naturalHeight>=32` 或 `clientWidth>=48 && clientHeight>=48` 判定 `<img>` 敏感；懒加载图 `naturalWidth=0`，手机缩略图 56×42 两者都不满足；整页截图在图片加载前测量 |
| 状态 | FIXED（管线）/ 修正包已交付 |
| 修复 | `isPreview()` 按来源与容器类判定（`/api/preview`、`.cam-thumb` 等），不看尺寸；`prime_lazy()` 截图前滚动预加载；修正包剔除 5 个成员并记录 `redaction_reprocessed_at` |
| 验收标准 | 每个包含媒体预览的路由，`masked_rects > 0` 且蒙版覆盖真实画面；修正包不含被剔除成员；原包不再分发 |

### KJ-AI-R24-001 — 多人/先后到访被合并成一次事件

| 字段 | 内容 |
|---|---|
| 发现来源 | R22 代码审查 + R23 12 场景重放 + 本轮真模型链路 |
| 环境 | 实验室（`kanjia:r26`/`r27` 同源代码） |
| 观察窗口 | 2026-12-13T23:00Z–2026-12-14T00:30Z |
| 频次 | 门厅/路口类场景高发（旧规则 3/12 场景出错） |
| 预期行为 | 同一次到访一条事件；换人/离开后再来是另一条 |
| 实际行为 | 只按「类型 + 20 s 间隔」合并，两个不同的人被写成一条 |
| 业务影响 | 事件数少算、回看时找不到第二个人 |
| 严重度 | P1 |
| 证据等级 | 实验室复现 + 逻辑重放 |
| 证据 | `runs/r23/event-attribution.json`（旧错 3、新错 0）、`runs/r24/layer-c.json`（真链路事件 `track_ids [1]`） |
| 根因 | `recordAIEvent` 的合并判据缺少身份维度 |
| 状态 | LAB_VERIFIED（合并为一条，替代 R23 的两次登记） |
| 修复 | `idSet`/`trackIDs`/`sameSighting`/`extendOpen`：同镜头 + 时间窗 + 共同 track id；无 track id 时退回时间规则 |
| 验收标准 | 12 场景新规则 0 错；生产 person 事件带 `track_id` 比例可观测（当前 40.8 %） |

### KJ-R24-003 — 备份轮转对 `pre-upgrade` 一律保留，长期累积

| 字段 | 内容 |
|---|---|
| 发现来源 | 本轮生产清理 |
| 环境 | 生产 `TARGET`，`/vol5/1000/kanjia/backups` |
| 观察窗口 | 2026-12-14T01:43 +0800 |
| 频次 | 每次部署 +1 份（约 13 MB） |
| 预期行为 | 保留最近 2 份自动备份 + 必要保护点 |
| 实际行为 | `--keep 2 --min-valid 2 --apply` 保留 4 份，全部标记 `pre-upgrade` 受保护 |
| 业务影响 | 每轮 +13 MB；当前总量 51.7 MB，无实际压力 |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据 | `CLEANUP-ROUND-24.md` §2 备份表 |
| 根因 | 保护规则 fail-closed：用途为 `pre-upgrade` 的恢复点视为不可删 |
| 状态 | OBSERVING（未删除任何恢复点） |
| 建议 | 下一轮把「最近 N 份 `pre-upgrade` + 每日 1 份」写成显式策略，先在 dry-run 验证再 apply |
| 验收标准 | dry-run 与 apply 的删除清单一致，且任何时刻至少保留 2 份可用恢复点 |

### KJ-R24-004 — `/api/alerts` 只返回未解决告警，文档未写明

| 字段 | 内容 |
|---|---|
| 发现来源 | 本轮生产巡检 |
| 环境 | 生产 v0.36.27 |
| 观察窗口 | 2026-12-14T01:44Z |
| 频次 | 恒定行为 |
| 预期行为 | 接口语义与文档一致 |
| 实际行为 | 库内 55 条全部已解决，接口返回 0 行；`?limit=500` 未改变结果 |
| 业务影响 | 巡检者可能误以为「从无告警」 |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据 | `runs/r24/prod-api24.json`（`total 0`）与 `runs/r24/db-audit24.json`（`total 55, open 0`） |
| 根因 | 接口默认只列未解决项，未在 API 文档标注 |
| 状态 | OPEN（文档待补） |
| 建议 | 在 API 文档写明默认过滤与 `?all=1` 语义；不改接口行为 |
| 验收标准 | 文档与实测一致，巡检脚本显式取「全部」时能看到历史告警 |

### KJ-AI-R24-002 — 远距离小目标漏检（已知限制）

| 字段 | 内容 |
|---|---|
| 发现来源 | B 层真照片（`person_pair`） |
| 环境 | 实验室，`yolo11n.onnx` 640 输入 |
| 观察窗口 | 2026-12-14T00:10Z |
| 频次 | 该图 0/2 命中（两人各约 15 px 高） |
| 预期行为 | 远距离行人可检出 |
| 实际行为 | 无任何检测框 |
| 业务影响 | 远景镜头的人物事件会漏；近景不受影响 |
| 严重度 | P2 |
| 证据等级 | 实验室复现 |
| 证据 | `runs/r24/detect-real.json`、`runs/r24/licenced/person_pair.jpg` |
| 根因 | 640×640 letterbox 后 15 px 目标低于模型有效感受野；非后处理阈值问题（阈值已 0.2 时仍为 0） |
| 状态 | DEFERRED（本轮不换模型、不降阈值） |
| 建议 | 下一轮评估切片推理或更大输入尺寸，用同一张图做前后对比；主/子码流原型里让子码流承担检测 |
| 验收标准 | 同一张图在候选方案下检出 ≥1 人且不引入新的误报（用现有 6 张图作对照） |

---

## 二、历史问题状态更新

| ID | 标题 | 原状态 | 本轮状态 | 说明 |
|---|---|---|---|---|
| KJ-R23-001 | 云端镜像 `docker save` 卡死 | BLOCKED | **FIXED / DEPLOYED** | BuildKit `--output type=docker,dest=` 两次成功（76 s / 57 s）；release 里的旧作业已删除（`09073ef`） |
| KJ-UI-R23-001 | 离开实时页未释放观看流 | RELEASED/DEPLOYED | **PROD_VERIFIED** | 生产实测 822 ms；实验室 33/35 ms；冻结客户端 49.9 s 被租约回收 |
| KJ-R22-002 | 事件合并缺身份维度 | FIXED | 与 KJ-AI-R24-001 合并为同一根因 | 不再作为两条独立修复 |
| KJ-AI-R23-001 | 12 场景归属重放 | LAB_VERIFIED | 保留 | 与 KJ-AI-R24-001 同一证据链 |
| KJ-UI-R19-002 | 六路播放饿死页面自身接口 | PROD_VERIFIED（降级） | 不变 | 仍是 4 路 H1 预算；六路未实现 |
| KJ-R21-003 | 生产会话 `starved` 循环 | OBSERVING | OBSERVING | 本轮未复现（3 路录制 + 0 直播转码残留） |
| KJ-R21-001 | CI 首次运行暴露的两个缺陷 | FIXED（拆分） | 不变 | ffmpeg limited-range YUV / 缺失文件分类 |
| KJ-R18-001 | RTSP 音频管道 | LAB_VERIFIED + DEPLOYED | 不变 | 生产无 RTSP 源，不写 PROD_VERIFIED |
| KJ-R20-001 | 令牌刷新触发计划内重启 | DEFERRED | 不变 | v0.36.23 起写入 `last-restart.json` 并在 UI 显示原因 |
| KJ-R20-002 | 云端镜头中继不可达 | OPEN | OPEN | 本轮 24 h 内无新增 `no cloud relay servers` 记录 |
| KJ-R20-003 | 录像健康语义 | PARTIAL | PARTIAL | 概览计数已修（KJ-UI-R24-001），健康语义仍待统一 |
| KJ-R09-002 | 已关闭 | CLOSED | CLOSED | 不重开 |
| KJ-R16-001/002/017/018、KJ-R14-003、KJ-UI-R13/14/17 系列 | 历史 UI/录像问题 | 各自状态 | 不变 | 详见对应轮次登记册 |

---

## 三、R23 报告更正（追加，不改旧证据）

| # | 原表述 | 更正 |
|---|---|---|
| C1 | 覆盖 99.63 / 99.60 / 99.89 % | 那是 R21 数据；当前版本窗口重算为 88.36 / 88.20 / 88.06 %（2,045 s 窗口，含部署重启与开放分段尾部） |
| C2 | `dur_ms=23` 作为离开→取消 | 那是会话总时长；真实离开→取消本轮实测 822 ms |
| C3 | 84/160 未就绪 | 混入了交互态与加载竞态；本轮 BEFORE 9 行、AFTER 0 行，索引改为 `by_state` 分列 |
| C4 | 清理 START 762,238,538 B | 那是 R22 的旧值；R22 收尾 780,287,739 B，R23 收尾 815,560,334 B，净增 +35,272,595 B（4.52 %） |
| C5 | R23 包可直接分发 | 包内含 4 张未脱敏家庭画面，已作废；修正包 `KANJIA-UI-ROUND-23-CORRECTED.zip`（16,403,108 B，`2b171be9…`） |
| C6 | 「其中人 0 次」是检测问题 | 是前端只数第一页；库里 person 1,721 条、24 h 77 条 |
| C7 | Integration 覆盖最终提交 | R23 的 Integration 只跑在 `fbaeaf7`；本轮对 `09073ef` 真实运行（49139057987） |
| C8 | 人脸 14 → 15 来源不明 | 15 条 = `auto 2` + `candidate:<id> 12` + `event 1`，无批量重算 |

---

## 四、本轮明确未验证（NOT_RUN / DEFERRED）

| 项 | 状态 | 边界 |
|---|---|---|
| 六路同时播放 | NOT_RUN | 4 路 H1 预算；需多路复用传输 |
| 9/16 路真实并发 | NOT_RUN | 只有布局 |
| 生产检测/人脸准确率 | NOT_RUN | 无标注真值；B/C 层不换算成准确率 |
| 隐藏标签页 30 s（真实可见浏览器） | NOT_RUN | headless 无法产生真实 `visibilityState` |
| 冻结/多用户/多标签（生产） | NOT_RUN | 仅实验室 |
| RTSP B/C/D 同步 | DEFERRED | 生产无 RTSP 源 |
| 导出取消/混音、共享转码、主/子码流、浏览器恢复 | DEFERRED | 本轮未排期 |
| 回滚镜像隔离启动 | NOT_RUN | 未在隔离环境验证旧版本 + 库兼容 |
| axe | NOT_RUN | 未接入 CI |

---

## 五、证据索引

交付副本在 `docs/audits/round-24/evidence/`（已脱敏：镜头/设备 id 换成 `LENS_n`/`DEV_n`，地址与私有路径去掉）；`runs/r24/` 下是原始文件，不入库。

| 文件（`evidence/` 内） | 说明 |
|---|---|
| `events-audit.json` | 库内事件分布（含 24 h 与按镜头） |
| `db-audit24.json` | 告警、人脸来源、person 事件 track 覆盖 |
| `detect-real.json` | B 层真权重逐图结果 |
| `layer-c.json` | C 层真视频链路 |
| `leave-prod-evidence.json` | 生产离开→取消 |
| `coverage-03627.json` | 当前版本覆盖窗口 |
| `prod-api24.json` | 认证后生产读数 |
| `integration-artifacts/` | 云端 Integration 原始 JSON |
| `identifier-map.json` | 只记替换计数与规则，不含原始 id |

## 六、流程变更

### KJ-R24-005 — 审计目录按轮次收拢

| 字段 | 内容 |
|---|---|
| 发现来源 | 所有者要求（2026-12-14） |
| 环境 | 仓库工作区 |
| 观察窗口 | 2026-12-14T00:05Z 起 |
| 频次 | 一次性 |
| 预期行为 | 一轮一个文件夹，工作区只留当前轮 |
| 实际行为 | 之前 `docs/audits/` 平铺 90 个文件，跨 24 轮 |
| 业务影响 | 目录难读，交付时容易漏项 |
| 严重度 | P3 |
| 证据等级 | 仓库确认 |
| 证据 | commit `a4f9406`（23 次重命名 + 95 个文件删除） |
| 根因 | 一直沿用平铺命名，没有收拢规则 |
| 状态 | FIXED |
| 建议 | 新约定写入 `AGENTS.md` 与 `docs/audits/README.md`；历史轮次留在 git 历史里 |
| 验收标准 | `docs/audits/` 只剩 `round-24/`、`README.md` 与滚动基线；历史文件可用 `git show <commit>^:<path>` 取回 |

### KJ-R24-006 — 截图压缩包收拢到一个目录

| 字段 | 内容 |
|---|---|
| 发现来源 | 所有者要求（2026-12-14） |
| 环境 | 仓库工作区 |
| 观察窗口 | 2026-12-14T00:15Z 起 |
| 频次 | 一次性 |
| 预期行为 | 所有轮次的截图包放在同一个目录，交付时一眼能找到 |
| 实际行为 | 之前分散在 `runs/r13…r24/`，共 15 个包、实测 344,015,284 B（提交信息里写的 409 MB 是估算，以此处实测为准） |
| 业务影响 | 交付时容易拿错版本；清理脚本也可能连带删掉交付物 |
| 严重度 | P3 |
| 证据等级 | 仓库确认 |
| 证据 | commit `6989b35`（15 个包迁入 `deliverables/screenshots/`，逐一 CRC 校验） |
| 根因 | 每轮的构建脚本把 `OUT` 写在自己的 `runs/rNN/` 下 |
| 状态 | FIXED |
| 建议 | 构建脚本 `OUT` 固定指向 `deliverables/screenshots/`；目录 gitignore，只有 `deliverables/README.md` 入库；清理只删本轮中间产物 |
| 验收标准 | `deliverables/screenshots/` 里有全部历史包且均可打开；文档里没有指向旧位置的引用 |
