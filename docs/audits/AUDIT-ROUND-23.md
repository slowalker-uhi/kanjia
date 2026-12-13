# Round 23 问题登记册

状态词：OPEN / INVESTIGATING / PARTIAL / CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED / DISPROVED / BLOCKED / NOT_RUN / NOT_APPLICABLE / OBSERVING / DEFERRED。历史编号不改写、不重定义。

## 一、本轮新增

### KJ-UI-R23-001 — 离开实时页后流仍占连接，冻结客户端没有任何边界

- 发现来源：Round 22 外部复审（事件页骨架、设置页「载入中」）+ 本轮源码复核。
- 环境/窗口：生产 v0.36.25（2026-12-13 20:46–21:15 +0800）；LAB v0.36.26-dev。
- 频次：每次在实时页与事件/设置页之间切换。
- 预期：离开实时路由即停止观看流；客户端冻结时服务端有界回收。
- 实际：切页后 `pool.park()` 让四路流一直存活，占满同源六条 HTTP/1.1 连接，事件/设置请求排队；服务端只有 15 s 写超时，对「还在读但人已走」的客户端无效。
- 业务影响：次要页面加载失败/骨架屏；观看者离开后仍占用解码与转码资源。
- 严重度：P1。证据等级：复现确认（LAB）+ 生产确认（截图与日志）。
- 根因：`views/live.js` 卸载时无条件 park；无观看意图租约。
- 状态：**RELEASED / DEPLOYED / LAB_VERIFIED**；生产触发证据：`reason=client dur_ms≈23`；租约在生产未被触发（计数 0）。
- 修复：`releaseAll(); if (document.hidden) pool.park(30000); else pool.stopAll();` + `POST/DELETE /api/live/lease`（45 s TTL、5 s 扫描、`?lease=`）。
- 验收标准：离开后 ≤1 s 会话结束；静默客户端 ≤50 s 被取消；续约客户端不受影响；录像/AI/其他观看者不受影响。

### KJ-AI-R23-001 — 20 秒内两个不同的人被写成一条事件

- 发现来源：Round 22 代码复核；本轮补可复现验收。
- 环境/窗口：单元级回放，12 个合成场景。
- 频次：门口、走廊等短时间内多人经过的场景。
- 预期：一次连续出现一条事件；不同目标各自成条。
- 实际（旧规则）：只按类型与时间窗合并，三人三次到访写成 1 条、相隔 5 s 的两人写成 1 条、相隔 8 s 的两人写成 1 条。
- 严重度：P2（事件可读性与后续人脸关联）。证据等级：复现确认。
- 状态：**RELEASED / DEPLOYED**（Round 22 修复代码，本轮验收）。
- 修复：`idSet` + `sameSighting` + `extendOpen`；无追踪信息时退回旧行为。
- 验收标准：12 场景事件条数与期望一致；新增 `TestTwoVisitorsWithinTheGapAreNotOneVisit`。

### KJ-R23-001 — 云端构建的镜像工件拿不到（`docker save` 卡住）

- 发现来源：本轮发布运行。
- 环境/窗口：GitHub-hosted `ubuntu-latest`；release 运行 49123519404（14:46:44Z 起）、image 运行 49126551355（15:15:42Z 起）。
- 频次：2/2 次。
- 预期：构建 → 冒烟 → 保存 → 上传工件，供生产原样部署。
- 实际：`build image`、`smoke test` 均成功；`save image and record its identity` 在 `docker save` 阶段 28 分钟（第一次）与 14.5 分钟（第二次）未完成，两次运行被取消。改成 `docker save | gzip -1` 单管道仍未解决，说明瓶颈在 `docker save` 本身（runner 的 containerd 快照器）。
- 业务影响：生产镜像仍由本机构建，虽然 Dockerfile、build-arg 与提交一致，但「部署的就是云端构建的那一份」不成立。
- 严重度：P1（交付可信度）。证据等级：生产确认（运行记录）。
- 状态：**BLOCKED**。
- 下一步：评估 `docker push ghcr.io` + 生产 `docker pull`（需要生产侧只读包凭据，属需要所有者确认的变更），或改用 `buildx --output type=oci` 直接产出 OCI 归档；在拿到工件前不宣称已迁移。

## 二、历史条目状态（本轮复核）

| ID | 状态 | 本轮说明 |
|---|---|---|
| KJ-R22-001 | FIXED / LAB_VERIFIED | 云端 Integration 49123622041 真实跑通，配置补丁不再因权限失败 |
| KJ-R22-002 | RELEASED / DEPLOYED | 事件合并看身份；本轮补 12 场景回放 |
| KJ-UI-R22-001 | RELEASED / DEPLOYED | 30 s 宽限仍在，但只在标签页隐藏时生效；切页改为立即释放 |
| KJ-R21-003 | OBSERVING | 生产会话不再出现 `starved` 循环；本轮 20 分钟窗口 0 次 |
| KJ-R21-002 | RELEASED / DEPLOYED | 停机时长只在启动时计算一次 |
| KJ-R21-001 | FIXED | ffmpeg 限幅 YUV 与缺失文件分类两项；CI 现为绿 |
| KJ-R18-001 | LAB_VERIFIED / DEPLOYED | 生产无 RTSP 源，不能写 PROD_VERIFIED |
| KJ-UI-R19-002 | PROD_VERIFIED（降级） | 四路预算仍在；六路并发未实现 |
| KJ-R09-002 | CLOSED | `id=16` 以 `subject_deleted` 关闭，保留记录 |
| KJ-UI-R13-006 | CLOSED | 相机列表已紧凑化；不得改标为「更多菜单」 |
| KJ-R14-001 / KJ-R14-003 / KJ-UI-R14-003 | 部分完成 | 窄屏溢出与混合音轨：本轮未动 |

## 三、本轮对 Round 22 报告的更正

1. Round 22 把「切页保留后台播放」当成特性；实际它占满连接预算并直接导致事件/设置页失败。文案与行为本轮一起改。
2. Round 22 说「4 路会话 dur_ms≈15 s 证明离开后 15 秒释放」——那是会话总时长，不是离开到取消的时间；本轮用 23 ms 的 `reason=client` 与 LAB 的 49.9 s 静默取消分别说明两种路径。
3. Round 22 的 `events.png` 标记 ready 但画面是骨架；本轮 `shots23.py` 把 `skeleton > 0` 或 `extra.ok=false` 强制写成 `not-ready`。
4. Round 22 的 README 写错轮次/版本/LAB 数量；本轮 README 由索引生成。
5. Round 22 部署的是本机构建镜像；本轮仍未能部署云端工件，登记为 BLOCKED，不再写成「已改为云端构建」。
6. Round 22 的「50 % 更快」类表述不成立：单次 43 ms 与 72 ms 不在同一负载下可比。
7. Round 22 的清理差额用「同窗口新写入」解释；本轮逐项列出并给出差额数值（199,522 B）。

## 四、NOT_RUN / BLOCKED 清单

- NOT_RUN：六路并发、9/16 真实并发、检测与人脸准确率、隐藏标签页倒计时、RTSP B/C/D 同步、浏览器恢复、导出取消与混合音轨、共享转码、主辅码流原型、axe、回滚镜像的隔离启动验证。
- BLOCKED：KJ-R23-001 云端镜像工件。
- 证据索引：`runs/r23/lease-evidence.json`、`runs/r23/event-attribution.json`、`runs/r23/integration/`、`runs/r23/KANJIA-UI-ROUND-23-v0.36.26.zip`、`docs/audits/ai-evaluation-round-23.json`。
