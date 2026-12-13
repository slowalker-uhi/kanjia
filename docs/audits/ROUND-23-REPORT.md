# Round 23 报告 — 离开就释放、冻结也留不住；事件归因可复现

本版：**v0.36.26**（`03e402b8df9a210777111987abd42d4e9a125a62`），发布 2026-12-13T14:47:34Z，部署 2026-12-13 23:32 +0800，`restarts=0`。

## 一、结论

| 项 | 结果 | 证据 |
|---|---|---|
| 切换页面即释放实时流 | 已发布、已部署、生产观察 | 生产日志 `live: session end … reason=client dur_ms≈23`；LAB 帧数停止增长 |
| 观看租约（冻结/被杀/休眠客户端） | 已发布、已部署、LAB 验证 | 静默客户端 49.9 s 被取消（6,837,523 B），续约客户端 129.6 s 正常结束 |
| 事件归因（两人不合并成一条） | 已发布、回放验收 | 12 场景：旧规则错 3，新规则错 0 |
| 事件页/设置页骨架屏与「载入中」 | 随连接释放修复 | 生产 AFTER 截图里事件卡片有内容、设置页人脸区已加载 |
| 检测/人脸准确率 | **NOT_RUN** | 无标注样本、LAB 无模型权重（见 `AI-DETECTION-ROUND-23.md`） |
| 云端构建镜像并原样部署 | **BLOCKED**（本轮） | `docker save` 在 runner 上卡住 28 分钟与 14 分钟，两次运行被取消 |
| 六路并发 / 9-16 真实并发 / RTSP 同步 / 导出取消 / 共享转码 / 主辅码流 / axe | NOT_RUN | 见第九节 |

## 二、基线

- 仓库 `slowalker-uhi/kanjia`，HEAD `dd52df8` 起算，工作树干净；`runs/` 762,238,538 B 起。
- 本地镜像 `kanjia:v0.36.25`（`6b4bf55aa69a`）+ `v0.36.24`；生产 `v0.36.25`，`restarts=0`，健康。
- 生产备份三份（均为 pre-upgrade 保护）：`kanjia-20261213-003442.db`、`-211107.db`、`-231703.db`。

## 三、本轮改动

1. **切页即释放**（`internal/web/dist/assets/js/views/live.js`）：`#/live` 卸载时 `releaseAll(); if (document.hidden) pool.park(LIVE_GRACE_MS); else pool.stopAll();`——应用内切路由立刻停，只有标签页隐藏才保留 30 秒宽限。Round 22 的做法是切页后继续保活，四路流占满同源六条 HTTP/1.1 连接，事件页与设置页因此拿不到数据。
2. **观看租约**（`internal/httpapi/livelease.go`、`handlers_live_lease.go`、`router.go`、`handlers_live.go`）：`POST/DELETE /api/live/lease`，媒体 URL 带 `?lease=`；45 秒未续约即取消该租约下所有流，5 秒扫描一次；客户端每 10 秒续约一次（不是每路一个心跳）。这是写超时看不到的一类客户端：socket 还能写，但人已经走了。
3. **事件归因**（`internal/runtime/ai.go`，Round 22 已改，本轮补验收）：合并条件从「同类型 + 20 秒内」改为「同类型 + 20 秒内 + 目标身份有交集」；本轮新增 12 场景回放测试，同一份输入分别跑旧规则与新规则。
4. **发布工作流**（`.github/workflows/release.yml`、新增 `image.yml`）：tag 运行现在包含镜像构建、冒烟启动、保存与上传；另加可手动派发的 `image.yml`，用于重跑镜像。

## 四、验证

### 4.1 观看租约（LAB，`runs/r23/lease-evidence.json`）

| 客户端 | 行为 | 结果 |
|---|---|---|
| 静默 | 一直读、不续约 | 49.9 s 被取消，6,837,523 B |
| 续约 | 每 10 s 续约 | 129.6 s，最后一次续约后约 45 s 结束，17,956,056 B |

服务端日志对应 `live lease expired streams=1` 与 `live: session end … reason=client dur_ms=49409 bytes=6837523` / `dur_ms=129126 bytes=17956056`。单元测试 5 个：静默、续约、显式释放、流自然结束、两个租约互不影响。

### 4.2 生产

- 部署后生产会话记录：页面离开后四路在 23:34:54.379 同时 `reason=client dur_ms=23`，即切换后立刻停止。
- 本轮生产 `live lease expired` 计数为 **0**：没有冻结客户端出现，因此「生产上 45 秒兜底」没有被触发过——LAB 证据不能替代生产触发证据，这一点照实写。

### 4.3 事件归因（`runs/r23/event-attribution.json`）

12 个合成到访序列，事件条数对比：旧规则错 3（门口三次到访被并成 1、相隔 5 秒的两个人并成 1、相隔 8 秒的两个人并成 1），新规则 12/12 与期望一致。这是**归因**验收，不是检测准确率。

### 4.4 截图

- BEFORE（v0.36.25）53 张、AFTER（v0.36.26）53 张，`problems 0`，每张 `overflow=0px`、掩码 `verify=True spread=0`。
- AFTER 里事件页卡片有真实内容、无骨架；设置页人脸区已加载；这些是 Round 22 被点名的「ready 但其实是骨架」的直接对照。
- 隐藏标签页的 30 秒倒计时在无头浏览器中无法复现（后台标签不会变 hidden），标注 **NOT_RUN**，没有伪造截图。

## 五、云端 CI 与发布

| 运行 | 工作流 | 提交 | 结果 |
|---|---|---|---|
| 49123515287 | ci | 03e402b | success（docker 1m47s、test 2m58s） |
| 49123622041 | integration | 03e402b | success（wall 4m24s，六格 4 播放、8 次 API 1.8–7.1 ms、0 超时） |
| 49123519404 | release | 03e402b | linux-amd64 success（54 s）；image-amd64 **cancelled**（在保存镜像步骤 28 分钟未完成） |
| 49126551355 | image | 7989c92 | **cancelled**（同样卡在保存镜像，14.5 分钟） |

发布资产 `kanjiad-linux-amd64` 20,991,440 B，sha256 `1ee577240682ad5ba559240f224dad396130ea67555b32d1649bc963231dd8f2`，与 GitHub 记录的 digest 一致；`.sha256` 86 B。**镜像没有从云端工件部署**：两次云端保存都卡住，本轮生产镜像由本机用同一 Dockerfile 与同一组 `--build-arg` 构建，登记为 KJ-R23-001（BLOCKED），不写成「已迁移到云端镜像」。

## 六、部署

- `guard pre` 0 failure，备份 `kanjia-20261213-231703.db`（前缀 `048dfbaad18e2e27`），磁盘 751 GB。
- 部署：tarball 214,145,880 B sha256 `0899b361f96c97ee8ec0fb1119daf572483dacad7ee499c65b14ec243395939b` 校验通过 → `docker load` → 容器内 `-version` 为 `kanjia v0.36.26 (03e402b)`、`/opt/kanjia/kanjiad` sha256 `8916b94ea7e192c7fbe8270c3c0fe197984177d18b7767f75431282aa2e05cb9`（与本机构建一致）→ 切换 `KANJIA_TAG=v0.36.26`。
- 容器 `started=2026-12-13T15:32:06Z`，`restarts=0`，`status=running`。
- `guard post` 0 failure：镜头 5、人物 3、人脸 15、标签 3、分段 9,616、三路录像 0.3 分钟前、0 条新 ERROR。

## 七、生产巡检（只读）

- 版本与身份：`.Image` `sha256:3fbf0e00338bd8824b99c3d0a1df117d8226ebec73e293cfb9653b0bd0a657f1`，容器内二进制 `8916b94e…`，镜像标签 `v0.36.26`。
- 磁盘：`/vol5/1000` 178 G 已用 / 752 G 可用（Docker 根在 `/vol6/docker`，与录像卷不是同一块盘，两者不可混算）。
- 备份：三份全部 `integrity ok`，均为 pre-upgrade 保护；`rotate_backups.py --keep 2 --min-valid 2 --apply` 因保护集而**全部保留**，没有为了凑 2 份删掉唯一恢复点。
- 录像：三路镜头持续推进，部署后 0.3 分钟内有新分段；日志窗口 0 ERROR。
- 告警：本轮无新增 open 告警；历史 `id=16` 仍以 `subject_deleted` 关闭，`id=55` 已自行恢复关闭（`resolved_note=''`）。

## 八、清理（三阶段，双环境）

- 主机：`runs/` 3,298,330,021 → **815,560,334 B**，释放 2,482,769,687 B；逐项合计 2,482,969,209 B，差 199,522 B 为清理窗口内新写入的小文件（`cleanup-host.json`、索引重建）。删除了两轮截图目录、LAB 目录、`runs/r22/assets` 的镜像 tar、镜像 `kanjia:r23`、lab 容器与网络。
- 生产：备份 3 份保留、删除 `kanjia:v0.36.24`（保留 v0.36.26 + v0.36.25）、清理 `/tmp` 上传物；`df` 178 G/752 G 未变——删除逻辑对象不等于物理空间回落，录像仍在增长。
- 详见 `CLEANUP-ROUND-23.md` 与 `cleanup-manifest-round-23.json`。

## 九、未完成（照实写）

- 六路并发播放：NOT_RUN（同源 HTTP/1.1 六连接上限，当前预算四路）。
- 9/16 真实并发：NOT_RUN（只有布局）。
- 云端构建镜像并原样部署：BLOCKED（KJ-R23-001，`docker save` 在 runner 上卡住）。
- 检测与人脸准确率：NOT_RUN（无标注样本、LAB 无模型）。
- 隐藏标签页 30 秒倒计时：NOT_RUN（无头浏览器不产生 hidden）。
- RTSP B/C/D 同步、浏览器恢复、导出取消与混合音轨、共享转码、主辅码流原型、axe：NOT_RUN / 沿用历史登记。

## 十、四个必填表

### 10.1 功能 → 提交 → 测试环境/断言 → 发布 → 生产验收

| 功能 | 提交 | 测试环境与断言 | 发布 | 生产验收 |
|---|---|---|---|---|
| 切页即释放 | `2a844c0` | LAB：离开后帧数停止；生产日志 `reason=client` | v0.36.26 | 生产会话 23 ms 内结束 |
| 观看租约 | `c3e5b67` | 单测 5 个 + LAB 静默 49.9 s / 续约 129.6 s | v0.36.26 | 未触发（计数 0），仅部署验证 |
| 事件归因 | `dd52df8`（验收） | 12 场景回放：旧错 3、新错 0 | v0.36.26 | 生产事件数正常增长，未做人脸/检测准确率结论 |
| 云端镜像工件 | `03e402b`、`7989c92` | 两次云端运行均卡在保存步骤 | — | BLOCKED |

### 10.2 每镜头应录 / 覆盖 / 未知

| 镜头（匿名） | 应录 | 24h 覆盖 | 未知 | 备注 |
|---|---|---|---|---|
| LENS-A#1 | 是 | 99.63 % | 0 | 3 个 2.6–8.0 s 同时刻空洞，进程级停顿 |
| LENS-A#2 | 是 | 99.60 % | 0 | 同上 |
| LENS-B#1 | 是 | 99.89 % | 0 | 尾部 58 s 为写入中的分段 |
| 其余三路 | 否 | — | — | record=0，不参与覆盖统计 |

### 10.3 最终镜像 / 回滚 / 清理

| 项 | 值 |
|---|---|
| 生产镜像 | `kanjia:v0.36.26`，`.Image` `sha256:3fbf0e00…`，容器内二进制 `8916b94e…` |
| 回滚镜像 | `kanjia:v0.36.25`（保留，未在本轮启动验证——`-version` 不等于可服务，此项仍待隔离验证） |
| 备份 | 3 份 pre-upgrade，均 integrity ok |
| 主机 `runs/` | 815,560,334 B |
| 生产磁盘 | 178 G 已用 / 752 G 可用 |

### 10.4 GitHub 交付身份

| 对象 | 值 |
|---|---|
| 仓库 | `slowalker-uhi/kanjia`（PUBLIC，默认 `main`） |
| 提交 | `03e402b8df9a210777111987abd42d4e9a125a62` |
| 标签对象 | `7762927f660a9f71ed7c624e3fb3bba691d44f5e`（annotated） |
| Release | id 480510300，https://github.com/slowalker-uhi/kanjia/releases/tag/v0.36.26 |
| 资产 | `kanjiad-linux-amd64` 20,991,440 B `1ee57724…`；`.sha256` 86 B `82d05a1d…` |
| 镜像工件 | 未产出（BLOCKED） |
