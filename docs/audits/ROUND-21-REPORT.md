# Round 21 报告：仓库迁移、真云端 CI、计划内重启说清楚

- 轮次：Round 21
- 时间：2026-12-13（Asia/Shanghai）
- 基线提交：`2e39a0e`（Round 20 文档提交）
- 本轮结束提交：`a18a71d`
- 发布版本：**v0.36.23**（`7a27a1e`）、**v0.36.24**（`a18a71d`）
- 生产版本：**v0.36.24**（`a18a71d`），部署 `20261213-1909xx`
- 仓库：**https://github.com/slowalker-uhi/kanjia**（本轮从 `lebond2021/kanjia` 迁入）

## 一、结论

| 事项 | 结果 | 证据等级 |
| --- | --- | --- |
| 仓库迁移到 `slowalker-uhi/kanjia` | 完成：164 个 ref 完全一致，83 个 Release / 162 个资产逐个校验摘要后重建 | 生产确认（`git ls-remote` 对比、逐资产 digest 校验） |
| 云端 CI 真实运行 | 完成：run `49098242143` 首次全绿，`49101730868`（ci）、`49101777003`（release）全绿 | 生产确认（run id + 按 run id 下载产物校验） |
| 候选产物可下载可校验 | 完成：`kanjiad-linux-amd64` 20,962,736 B `09a27d9e…`，`go version -m` 显示 `go1.26.12`、`-trimpath=true`、`CGO_ENABLED=1` | 生产确认 |
| CI 抓出的两个真实缺陷 | 修复：`16a936a`（缺失录像不再判为永久损坏；ffmpeg 6 的 MJPEG 全范围）、`b933423`（Go 补丁版本钉住，govulncheck 判的是发行工具链） | 复现确认（云端 run 失败日志） |
| 计划内重启可见 | 实现并部署：`last-restart.json` + `/api/health.last_restart` + 概览一行 | LAB 验证 + 已发布部署 |
| 重启停机时长越看越长 | 发现并修复：`05699df`，只在启动时算一次 | 复现确认（同一重启读到 276→328→369→397→430 s） |
| 多路媒体传输 | **未完成**：仍是 HTTP/1.1 四路预算的降级，不是六路能力 | NOT_RUN（需复用端口的多路传输） |
| 生产录像与告警 | 健康：3 路在录、12 个新文件、ERROR 0、无未决告警 | 生产确认 |
| 24 小时覆盖 | 99.63 / 99.60 / 99.89 %，另有 2–3 段 2.6–8.0 s 同刻空洞无法归因 | 生产确认（保留为未解释） |

## 二、基线

- 本机：HEAD `2e39a0e` 干净；`runs/` 3,682,106,479 B（清理前）；C: 422 GB 级空闲。
- 生产：`kanjia v0.36.22 (d971b18)`，镜像 `sha256:1098a917…`，restarts 0，healthy。
- 旧仓库：`lebond2021/kanjia`，83 Release / 83 tag / 162 资产 / 1,536,204,033 B。
- 新仓库：`slowalker-uhi/kanjia`，公开、空库、创建于 `2026-12-13T09:07:07Z`。

## 三、仓库迁移（详见 `docs/GITHUB-MIGRATION-ROUND-21.md`）

- 目标仓库已存在且为空，所有权 Transfer 需要先删除或改名目标仓库（规则禁止），因此走 **推送 ref + 重建 Release** 路线。
- `git push migrate main` + `git push migrate --tags`；`runs/r21/verify_refs.ps1` 对比两端 `git ls-remote`：**164 个 ref，逐条相同**，`main` 都是 `2e39a0e…`。
- Release 用 API 重建：标题/正文/草稿/预发布与源一致，资产从源 `browser_download_url` 下载后按大小与 `sha256:` 摘要校验再上传；`runs/r21/release-migration.json` 记录每个 tag 的状态，可重入、可续跑。最终 **0 失败**。
- 迁移后目标仓库共 **85 个 Release / 166 个资产 / 1,578,129,613 B**；源 83/162/1,536,204,033 B 加上本轮新发布的两个版本（各 20,962,704 B 二进制 + 86 B 校验和）恰好相等，差值为 0。
- 无法复现的平台字段：Release id、创建/发布时间、下载计数、资产的 `created_at`。报告与清单里逐项写明。
- 远端已切换：`git remote -v` 显示 fetch/push 都是新仓库；`gh repo set-default slowalker-uhi/kanjia`。迁移过程**没有重启生产**、没有改版本号。
- tag 的 tagger 仍是本地 git 配置的 `lebond2021 <…@users.noreply.github.com>`，推送账号是 `slowalker-uhi`；这是提交者身份问题，不是仓库归属问题，记录在迁移文档。

## 四、云端 CI

| run id | 事件 | head | 结论 | 说明 |
| --- | --- | --- | --- | --- |
| 49094055491 | push | `2e39a0e` | 失败 | `TestFrameAtPastTheEndIsNotAnError`、`TestFrameAtMissingAndEmptyFiles` 失败 |
| 49097495746 | push | `281fb6c` | 失败 | govulncheck：36 条标准库漏洞，全部 `Found in go1.26 / Fixed in go1.26.1+` |
| 49098242143 | push | `b933423` | **成功** | test + docker 两个作业全绿；产物按 run id 下载校验 |
| 49099507045 | tag `v0.36.23` | `7a27a1e` | 成功 | 发布作业产出 Release |
| 49101730868 | push | `a18a71d` | 成功 | ci |
| 49101777003 | tag `v0.36.24` | `a18a71d` | 成功 | 发布作业产出 Release |

- 第一个失败是真实产品缺陷，不是环境差异：ffmpeg 6 的 MJPEG 编码器拒绝 limited-range YUV（`Non full-range YUV is non-standard`），而 `frameAt` 又先匹配通用损坏模式，把「文件不存在」判成永久损坏。两处都在 `16a936a` 修好并加了测试。
- 第二个失败是 CI 自身的工具链漂移：`setup-go` 读 `go.mod` 得到 `1.26.0`，而发行二进制用的是 `1.26.12`。`b933423` 把 `GO_VERSION: "1.26.12"` 钉住，govulncheck 版本也钉到 `v1.11.0`。
- 产物校验：`gh run download 49098242143 -R slowalker-uhi/kanjia -n kanjiad-linux-amd64`，本地重算 `09a27d9e…` 与包内 `.sha256` 一致；`buildinfo.txt` 里 `vcs.revision=b9334238…`、`vcs.modified=false`。
- 发布链路：`release.yml` 现在先跑 `CGO_ENABLED=1 go test -count=1 ./...` 再发布，标题取 `docs/release-notes-<tag>.md` 的一级标题，正文用 `--notes-file`。**tag 推送会重新构建**，不是复用 CI 产物，报告如实写明。

## 五、计划内重启（KJ-R20-001 收口）

- 现状：令牌刷新后进程以 `os.Exit(0)` 退出，由 Docker `unless-stopped` 拉起。日志里只有两条 `msg=starting`，运维看不出「这是计划内」。
- 本轮实现：`internal/runtime/restart_note.go` 在退出前写 `<dataDir>/last-restart.json`（原子写、0600），启动时读回并记录 `previous stop was planned`，`LastRestart()` 提供给 `/api/health` 的 `last_restart{planned,reason,at,gap_s,version}` 与系统信息；概览页在「已运行」下显示一行「上次重启：令牌刷新（计划内），停机 276 秒」。
- LAB 验证：把一份 `last-restart.json` 放进容器数据目录再重启，`/api/health` 返回 `{"last_restart":{"at":"2026-12-13T18:50:00+08:00","gap_s":276,"planned":true,"reason":"scheduled refresh","version":"v0.36.23"},"ok":true,"uptime_s":10}`，概览页显示对应文字。
- 顺带抓到一个真实缺陷（KJ-R21-002）：`LastRestart()` 每次调用都重算 `time.Since(at)`，同一次重启的「停机时长」会随运行时间增长（276→328→369→397→430 s）。`05699df` 改成启动时算一次并缓存，测试 `TestRestartGapDoesNotGrowWhileRunning` 固定住。
- 生产 `/api/health` 在 compose 重建后**没有** `last_restart` 字段——这是正确行为：重建不是令牌刷新路径，宁可显示未知，也不猜。

## 六、生产巡检

### 6.1 本轮起点（v0.36.22，观察窗口 3 小时）

- `ERROR=0`、`WARN=46`、`INFO=572`；`lens disconnected` / `upstream ended` / `no frames` / `stalled` / `record_gap` / `write failed` **全部为 0**，是本项目至今最安静的一段窗口。
- 告警 55（云端路径镜头 `27cb7f857b8750e1`）**已恢复关闭**：`count=1985`、`resolved_ms=1797129862274`、`resolved_note=''`（自然恢复，不是被清扫）。告警 16 仍是 `subject_deleted` 关闭。当前**无未决告警**。
- 数据库副本 `runs/r21/kanjia-r21.db` 12,750,848 B（`2026-12-13T10:22:13Z`）：segments 9,629、events 13,346、cameras 5、lenses 6、persons 3，3 路 `record=1`，6 路 `enabled=1`。
- 录像：`recordings_dir=/vol5/1000/kanjia/data/recordings`、`segment_sec=300`、`retain_days=10`；10 分钟内有 9 个新 `.mp4`。逐镜头 `max(start_ms)` 距今 319/328/401 s 只是 300 s 周期里的**正在写的段**，不是停录。

### 6.2 覆盖（新窗口，本轮生成）

24 小时窗口 `2026-12-12T10:22:13Z → 2026-12-13T10:22:13Z`，快照同刻，重启列表 `2026-12-13T07:30:51Z`：

| 镜头 | 计入秒 | 覆盖率 | 空洞 | 说明 |
| --- | --- | --- | --- | --- |
| `14e50f073c83a0d2#1` | 86,078.2 / 86,400 | 99.63 % | 287 | 283 短空洞 + 1 次部署重启 3.4 s + 1 段 index_lag 279.8 s + 3 段未解释 |
| `14e50f073c83a0d2#2` | 86,057.5 / 86,400 | 99.60 % | 288 | 同上，index_lag 289.1 s，未解释 2 段 |
| `4f83d53103567a43#1` | 86,302.1 / 86,400 | 99.89 % | 288 | index_lag 58.0 s，未解释 3 段 |

- 未解释空洞为 2.6–8.0 s，且**三个镜头同刻出现**（`1797090292786/…392839/…392808`、`1797096316983/…317024/…317032`、`1797125119612/1797125124379`），说明是进程级短暂停顿，不是某台相机。它们的日志早于当前容器，已无法取回，因此保留为「未解释」，不写成「正常」。
- v0.36.22 窗口（`07:30:51Z` 至快照，10,282 s）：97.22 / 97.10 / 99.39 %，34–35 个空洞，长空洞只有那段 index_lag 尾巴和一次部署重启。
- 方法学：`cmd/kjcover` 没有 `-json` 参数，它把 JSON 打到 stdout，重定向即得文件；JSON 里字段是 `lens_id`，`gaps` 是列表。

### 6.3 部署后（v0.36.24）

- `kanjia v0.36.24 (a18a71d)`，镜像内 `/opt/kanjia/kanjiad` 为 `8105c41f…`，与本地构建逐字节一致；镜像 `v0.36.24` + `v0.36.23`；备份 3 份（`-003442`、`-184622`、`-190751`），配置 `config-20261210.yaml` 与 `index.json` 保留。
- `/api/health` ok；10 分钟 12 个新 `.mp4`；日志窗口 `ERROR=0`、`WARN=22`（实时会话建立/结束）；`/proc` 计数为 3 个录制 ffmpeg + 4 个低延迟实时 ffmpeg。
- `df /vol5/1000` 181 G 已用 / 748 G 可用，清理前后未变化（逻辑删除不等于物理释放）。

## 七、多路媒体传输（未完成，如实登记）

- R19 的饥饿结论在本轮被真实浏览器复核：空闲时页面内 `fetch('/api/health')` 7.7 ms，开墙后 12/12、20/20 全部超时，延长到 60 s 仍 3/3 失败；关掉墙立刻回到 7.7 ms。**页面自己的 HTTP/1.1 连接预算被媒体占满**，服务端没有阻塞（同一时刻从 Python 请求 2–26 ms）。
- 本轮实现的是**有界降级**：离开页面的流会被真正释放（单画面时 `videos: 1`），同时在线流上限 4 路，超出的显示「等待资源」。LAB 六镜头：4 路在播、2 路等待、页面内 API 2.8–5.1 ms；生产同构：4 路在播、2 路等待（其中一路是真实不可达的云端镜头）。
- **这不是六路能力**。真正的多路需要复用现有入口的多路传输（同源 WebSocket 承载 fMP4，或 HTTP/2 多路复用）。HTTP/2 需要 TLS/反向代理，属于「需要所有者单独授权」的网络变更，本轮未做；WebSocket 传输在剩余预算内无法安全落地（鉴权、Origin、按镜头授权、会话代次、初始化段顺序、背压、慢流公平、回收，任何一项缺失都会比现状更糟）。因此登记为未完成，并把计划写在报告里，而不是用四路降级冒充六路。

## 八、UI / 截图 / 交付物

- 生产 BEFORE（v0.36.22）53 张、AFTER（v0.36.24）53 张，全部 `overflow_px=0`、掩码像素校验 `verify=True spread=0`。
- R20 的「三个运维截图其实是同一个概览页」在本轮**复现并定位**：采集脚本点的是 `.tabs a`（顶部导航），而运维页的标签是 `#opsTabs button[data-tab]`。`shots21.py` 改为按 `data-tab` 点击并断言 `button.on.dataset.tab`、行数/卡片数/骨架数，三张图哈希互不相同。
- 打包 `runs/r21/KANJIA-UI-ROUND-21-v0.36.24.zip`：16,653,360 B、`06ec5d24…`、163 个成员、160 条索引（53 BEFORE + 53 AFTER + 53 对比图 + 1 LAB），`problems: []`。
- 索引里**删除**了原始页面文本（`text`/`text_head` 共 104 行标记 `raw_text_dropped`），其余字符串统一脱敏（RTSP 地址、IPv4、长十六进制、令牌、`/volN/` 路径）；`check_zip21.py` 复核 0 个 IPv4、无空目录、README 与 `SHA256SUMS.txt` 齐全。
- LAB 只有 1 张（重启提示行的概览截图），单独标注。

## 九、清理

| 环境 | 清理前 | 清理后 | 删除 | 保留 |
| --- | --- | --- | --- | --- |
| 本机 `runs/` | 3,682,106,479 B | **762,214,557 B** | 2,919,891,922 B | 证据 JSON/脚本、ZIP、两个镜像 |
| 本机镜像 | v0.36.21/22/23/24 | **v0.36.24 + v0.36.23** | v0.36.21、v0.36.22 | 当前 + 上一版可回滚镜像 |
| 生产镜像 | v0.36.21/22/23/24 | **v0.36.24 + v0.36.23** | v0.36.21、v0.36.22 | 同上 |
| 生产备份 | 5 份 | **3 份** | `-012417`、`-152927` | 3 份都带 `pre-upgrade` 用途保护，工具按 fail-closed 保留 |

- 本机 `C:` 空闲 422.43 GB；生产 `df` 181 G/748 G 未变，逻辑删除不等于物理释放，报告不声称整盘收益。
- 生产清理全部逐项写路径，没有通配符；备份轮转先 dry-run 再 `--apply`，保护集为空、候选与保护集相交、剩余可用恢复点不足都会拒绝执行。

## 十、本轮登记的问题

| ID | 标题 | 状态 | 证据等级 |
| --- | --- | --- | --- |
| KJ-R21-001 | 云端 CI 抓出两个真实缺陷（缺失录像判成损坏、Go 补丁版本漂移） | FIXED / DEPLOYED | 复现确认 |
| KJ-R21-002 | 计划内重启的停机时长随运行时间增长 | FIXED / DEPLOYED | 复现确认 |
| KJ-R21-003 | 生产实时会话在采集结束后仍被外部客户端反复重建 | OPEN（观察） | 生产确认 |
| KJ-UI-R19-002 | 页面被媒体连接饿死 | 有界降级已上线，根因未解 | 生产确认 |
| KJ-R16-001 | 录音与画面的时间基准 | 本轮未推进（LAB 结论不变） | 未验证 |

KJ-R21-003 的细节：19:11–19:16 期间，`57374912c5a9a080#1`（`record=false`、HEVC、云端路径）每 35–60 s 出现一次 `session end reason=starved` → `session start`，每次约 25 KB 后停住；同时有 4 个低延迟 ffmpeg 在跑。本机已无 Playwright 的 `--remote-debugging` Chrome，因此发起方是本轮自动化之外的浏览器页面。服务端每次都被 15 s 有界退出限制住，没有累积；录像与告警均未受影响。建议：客户端在 `starved` 之后做退避，而不是立即重连。

## 十一、四张固定表

### 11.1 功能 → 提交 → 测试环境/断言 → Release → 生产验收

| 功能 | 提交 | 测试 | Release | 生产 |
| --- | --- | --- | --- | --- |
| 缺失录像不再判为永久损坏 | `16a936a` | 云端 `go test ./...`（`face_scan_classify_test.go`） | v0.36.23 | 已部署 |
| ffmpeg 6 写 MJPEG 帧 | `16a936a` | 同上（`TestFrameAtPastTheEndIsNotAnError`） | v0.36.23 | 已部署 |
| 云端 CI 分层与产物 | `015c518`、`b933423` | run `49098242143` 全绿 | — | N/A（基础设施） |
| 计划内重启可见 | `281fb6c` | `restart_note_test.go` 4 例 + LAB `/api/health` | v0.36.23 | 已部署（compose 重建不带字段，符合预期） |
| 停机时长只算一次 | `05699df` | `TestRestartGapDoesNotGrowWhileRunning` | v0.36.24 | 已部署 |
| 实时墙有界降级 | `d971b18`（R20） | LAB 六镜头 4 播 2 等、单画面 `videos:1` | v0.36.22 | 已部署 |
| 运维页真实标签截图 | `shots21.py`（脚本） | `ops-audit/disks/media` 三张不同哈希 | — | 已采集 |

### 11.2 逐镜头：应录 / 覆盖 / 未知

| 镜头 | record | 24h 覆盖率 | 未知 | 未解释空洞 |
| --- | --- | --- | --- | --- |
| `14e50f073c83a0d2#1` | 1 | 99.63 % | 0 | 3 段，2.6–8.0 s，三镜头同刻 |
| `14e50f073c83a0d2#2` | 1 | 99.60 % | 0 | 2 段，同上 |
| `4f83d53103567a43#1` | 1 | 99.89 % | 0 | 3 段，同上 |
| `57374912c5a9a080#1` | 0 | — | — | 不适用（不录像） |
| `27cb7f857b8750e1#1` | 0 | — | — | 不适用（云端路径不可达） |
| `452e50038cb68949#1` | 0 | — | — | 不适用 |

### 11.3 镜像 / 回滚 / 清理

| 项 | 值 |
| --- | --- |
| 生产运行镜像 | `kanjia:v0.36.24`，`.Image` `sha256:73e758e7…`（容器 ID 侧） |
| 镜像内二进制 | `8105c41f891b34903efaab4b853efcc124d50bfadb54b9964850fda7588b4474` |
| 上一版回滚镜像 | `kanjia:v0.36.23`（`b1edca4dc50f`），`-version` 可运行 |
| 发布二进制 | 20,962,704 B `a97f54f5…`（v0.36.24） |
| 镜像 tar | 214,137,402 B `f3679be8…`（未压缩 216,718,848 B `4b5824c5…`） |
| 生产备份 | `-003442`、`-184622`、`-190751`，均 `integrity ok` |
| 清理 | 本机 2,919,891,922 B；生产 2 个镜像 + 2 份备份 + 4 个 `/tmp` 文件 |

### 11.4 GitHub 交付身份

| 对象 | 标识 |
| --- | --- |
| 仓库 | `slowalker-uhi/kanjia`（public） |
| main | `a18a71d` |
| v0.36.23 | tag 对象 → `7a27a1e`；Release `2026-12-13T10:41:06Z`；run `49099507045` |
| v0.36.24 | tag 对象 → `a18a71d`；Release `2026-12-13T11:06:03Z`；run `49101777003` |
| 资产摘要 | v0.36.24 `kanjiad-linux-amd64` `sha256:a97f54f5…`、`.sha256` `sha256:a4f56522…` |
| 迁移总量 | 85 Release / 166 资产 / 1,578,129,613 B（= 源 1,536,204,033 B + 两个新版本） |

## 十二、未完成 / 未验证（如实列出）

| 项 | 状态 | 原因与下一步 |
| --- | --- | --- |
| 六路同时播放 | NOT_RUN | 需要复用现有入口的多路传输；H1 预算 4 是降级不是能力 |
| 9/16 真实并发 | NOT_RUN | 依赖同一传输工作 |
| HTTP/2 多路复用 | BLOCKED | 需要 TLS/反向代理，属于所有者单独授权的网络变更 |
| RTSP B/C/D 时间基准 | NOT_RUN | 本轮未推进；LAB 结论仍是「源侧不同连接偏移不可比」 |
| 浏览器恢复 E2E | NOT_RUN | 本轮预算给了迁移与 CI |
| 导出取消 + 混合音轨 | NOT_RUN | 同上 |
| 共享转码门禁 | NOT_RUN | 默认关闭，未做配对测量 |
| 主辅码流原型 | NOT_RUN | 同上 |
| 无障碍 axe | NOT_RUN | 未做 |
| 外部复核 R19 修正包 | NOT_RUN | 本机已生成并自校验，未获外部确认 |

## 十三、资源

- 本机：Docker 构建 1 次（v0.36.23/24），LAB 容器最多 3 个同时；单次媒体实验 < 30 min；新增磁盘占用清理后回落到 762 MB。
- 云端：6 次真实 run，最长 1m58s；无自托管 runner；无生产凭据进入 GitHub。
- 生产：两次部署（v0.36.23、v0.36.24），均为 compose 重建，各一次守卫前后检查，0 失败。
