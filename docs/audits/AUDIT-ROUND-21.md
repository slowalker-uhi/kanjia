# Round 21 统一问题登记册

- 轮次：Round 21
- 生产版本：v0.36.22（起点）→ **v0.36.24**（终点）
- 观察窗口：2026-12-13 全天（Asia/Shanghai），生产日志窗口见各条
- 证据等级：生产确认 / 复现确认 / 源码推断 / 可疑现象 / 未验证

## 零、历史 ID 对照（不得混用）

| ID | 原始含义 | 备注 |
| --- | --- | --- |
| KJ-R09-002 | 告警主体被删除后未关闭（孤儿告警） | 已由 `subject_deleted` 关闭，见告警 16 |
| KJ-R10-002 | `-fflags nobuffer` 拖慢起播 | 生产代码禁止加该 flag |
| KJ-R14-001 | 窄屏回放页溢出 | 已修 |
| KJ-R14-002 | 录像时长膨胀 | 已修 |
| KJ-R14-003 | 导出丢失后段音轨 | 仍未验证 |
| KJ-R15-001 | 观看者回收（viewer stall） | **不是**覆盖分析 |
| KJ-R16-001 | 录音与画面时间基准 | 本轮未推进 |
| KJ-R16-017 | 直播徽标在 0×0 上谎报 | 已修 |
| KJ-UI-R13-006 | 相机预览与巨大卡片 | **不是**「更多」菜单 |
| KJ-UI-R14-003 | 顶部状态胶囊 | 已修 |
| KJ-UI-R17-001/002/003 | 紧凑相机列表 / 实时诊断 / 回放模式 | 已发布 |
| KJ-UI-R19-002 | 页面被媒体连接饿死 | 本轮有界降级，根因未解 |
| KJ-R20-001 | 令牌刷新导致容器重启不可见 | 本轮实现并部署 |

## 一、本轮新登记

### KJ-R21-001 云端 CI 抓出的两个真实缺陷

| 字段 | 内容 |
| --- | --- |
| 发现来源 | GitHub-hosted CI run `49094055491` |
| 环境 | `ubuntu-latest`，ffmpeg 6，Go 1.26.12 |
| 观察窗口 | 2026-12-13 10:0x（UTC+8） |
| 频次 | 每次全量测试必现 |
| 预期 | 文件不存在 → 可重试；ffmpeg 6 能写出 MJPEG 帧 |
| 实际 | `classify = … Non full-range YUV is non-standard`、`Error opening input: No such file or directory` 被判为永久损坏 |
| 业务影响 | 人脸回扫会把「保留策略刚删掉的文件」当成损坏，永久跳过 |
| 严重度 | P1 |
| 证据等级 | 复现确认 |
| 根因 | `frameAt` 未放宽 strict compliance；`face_scan_classify.go` 把通用损坏模式排在 not-found 之前 |
| 状态 | FIXED（`16a936a`）/ DEPLOYED（v0.36.23） |
| 验收 | 云端 `go test ./...` 全绿；两个测试覆盖 ffmpeg 原话、损坏容器、不可读目录 |

### KJ-R21-002 计划内重启的停机时长随运行时间增长

| 字段 | 内容 |
| --- | --- |
| 发现来源 | LAB 验证重启提示时读到不同数值 |
| 环境 | LAB 容器 `kanjia:v0.36.23` |
| 观察窗口 | 2026-12-13 18:5x |
| 频次 | 每次读取都变 |
| 预期 | 同一次重启的停机时长固定 |
| 实际 | 276 → 328 → 369 → 397 → 430 s |
| 业务影响 | 运维会误以为停机越来越久 |
| 严重度 | P2 |
| 证据等级 | 复现确认 |
| 根因 | `LastRestart()` 每次调用重算 `time.Since(at)` |
| 状态 | FIXED（`05699df`）/ DEPLOYED（v0.36.24） |
| 验收 | `TestRestartGapDoesNotGrowWhileRunning` 通过；`/api/health` 两次读取一致 |

### KJ-R21-003 采集结束后实时会话被外部客户端反复重建

| 字段 | 内容 |
| --- | --- |
| 发现来源 | 生产巡检（清理后复核） |
| 环境 | 生产 v0.36.24 |
| 观察窗口 | 2026-12-13 19:11–19:16（Asia/Shanghai） |
| 频次 | 每 35–60 s 一次 |
| 预期 | 观看者离开后会话结束并回收 |
| 实际 | 镜头 `57374912c5a9a080#1`（`record=false`、HEVC、云端路径）反复 `session end reason=starved` → `session start`，每次约 25 KB 后停住；同时 4 个低延迟 ffmpeg |
| 业务影响 | 无录像/告警影响；消耗少量解码与上游会话 |
| 严重度 | P2 |
| 证据等级 | 生产确认（日志），发起方未定位 |
| 根因 | 本机已无 Playwright 的 `--remote-debugging` Chrome，发起方是本轮自动化之外的浏览器页面；服务端每次被 15 s 有界退出限制，未累积 |
| 状态 | OPEN（观察） |
| 建议 | 客户端在 `starved` 之后退避；服务端可对同一镜头连续 starved 做指数冷却 |
| 验收 | 客户端关闭后 1 分钟内会话归零 |

### KJ-UI-R19-002（复核）页面被媒体连接饿死

| 字段 | 内容 |
| --- | --- |
| 本轮复核 | 空闲 7.7 ms → 开墙后页面内 `fetch` 12/12、20/20 超时；延长到 60 s 仍 3/3 失败；关墙立即恢复 |
| 本轮改动 | 离开页面释放流（单画面 `videos:1`）、在线流上限 4、超出显示「等待资源」 |
| 状态 | 有界降级已上线（v0.36.22）；根因未解（需要复用入口的多路传输） |
| 下一步 | 同源 WebSocket 承载 fMP4，或所有者授权的 HTTP/2 入口 |

## 二、历史问题状态

| ID | 标题 | 状态 | 本轮动作 |
| --- | --- | --- | --- |
| KJ-R20-001 | 令牌刷新重启不可见 | FIXED / DEPLOYED | 实现 `last-restart.json` + `/api/health.last_restart` + 概览一行；LAB 验证 |
| KJ-R20-002 | 相机列表录像状态自相矛盾 | FIXED / DEPLOYED | 上一轮已修，本轮无回归 |
| KJ-R20-003 | 预览 503 语义 | FIXED / DEPLOYED | 本轮未复测 |
| KJ-R09-002 | 孤儿告警 | DISPROVED（已关闭） | 告警 16 `resolved_note='subject_deleted'`；告警 55 为真实故障，已自然恢复 |
| KJ-R18-001 | 无音轨源把视频塞进 Opus 管道 | FIXED / LAB_VERIFIED / DEPLOYED | **登记修正：生产没有 RTSP 源，不能写 PROD_VERIFIED** |
| KJ-R16-001 | 录音与画面时间基准 | OPEN | 本轮未推进；LAB 结论不变（源侧不同连接偏移不可比） |
| KJ-UI-R19-001 | 实时墙扩展到 6/9/16 | RELEASED / DEPLOYED | 生产 4 播 2 等，受 H1 预算限制 |

## 三、对 Round 20 报告的更正（追加，不改旧证据）

1. **不是全仓库测试**：R20 的本地门禁只跑了 `internal/runtime`、`internal/httpapi`、`internal/web` 等受影响包；真正的全仓库 `go test ./...` 是 R21 的云端 run `49098242143` 才第一次跑。
2. **四路降级 vs 六路 vs R19 的「五路」**：R20 的「4 播 2 等」是**页面内上限 4**的结果；R19 的「6 槽 5 播」是当时没有上限、页面侥幸跑出 5 路的历史观测。三者不是同一口径，不能互相引用为「能力提升」。
3. **一个 `<video>` 不等于一条连接**：R20 用 `videos: 1` 证明「离开页面释放了流」，这只证明播放元素被移除；真正的连接回收要看服务端 session end 与 ffmpeg 退出。R21 复核时用服务端日志确认。
4. **3 次 API 采样不能证明 P95**：R20 的「8.9/9.3/9.0 ms」是三次采样，不是分布；P95 需要 30–50 次。
5. **relay 失败 ≠ 设备离线**：`no cloud relay servers returned` 只证明云端中继不可达，不能推断设备断电。
6. **日志间隔 ≠ 停机**：1.617 s 的日志间隔是采样间隔，不是不可用时长；真实停机要用「最后一次成功 HTTP → 第一次恢复健康」测量。
7. **没有 RTSP 源就没有 PROD_VERIFIED**：KJ-R18-001 只能是 LAB_VERIFIED。
8. **尾部归类 ≠ 媒体覆盖**：`index_lag` 只解释空洞，不代表那段时间有画面；真实覆盖要用可播放采样。
9. **生产 BEFORE 的版本与时间**：R20 报告写的 01:20 早于 01:25 的部署，却标了 .21；本轮按实际采集时间与版本重写。
10. **Docker 根目录与录像卷不是同一个盘**：本机 DockerRootDir 在 `/vol6/docker`，录像在 `/vol5/1000`；不得用一个盘的空闲推断另一个盘。
11. **三份备份**：R20 清理后生产有 3 份带 `pre-upgrade` 保护的备份，不是 2 份；R21 保留 3 份。
12. **截图串页与骨架**：R20 的 `ops-audit/disks/media` 三张其实是同一个概览页（脚本点了顶部导航 `.tabs a`，运维页标签是 `#opsTabs button[data-tab]`），其中两张字节相同；`events` 仍是骨架、`settings-face` 仍是加载中却被标为 ready。
13. **敏感元数据**：R20 索引虽然删了原始页面文本，但 LAB 行缺 commit/时间/视口/DPR，且 `text_head` 曾带设备名前缀；R21 统一脱敏并补齐字段。
14. **R19 修正包未获外部复核**：本机已生成并自校验，但没有外部确认，不能写成「已验证通过」。

## 四、NOT_RUN / BLOCKED（本轮）

| 项 | 状态 | 原因 |
| --- | --- | --- |
| 六路同时播放 | NOT_RUN | 需复用入口的多路传输；当前 4 路上限是降级 |
| 9/16 真实并发 | NOT_RUN | 同上 |
| HTTP/2 入口 | BLOCKED | 需 TLS/反向代理，属所有者单独授权的网络变更 |
| integration 工作流实跑 | NOT_RUN | 已推送未触发 |
| RTSP B/C/D 时间基准 | NOT_RUN | 本轮预算给迁移与 CI |
| 浏览器恢复 E2E | NOT_RUN | 同上 |
| 导出取消 + 混合音轨 | NOT_RUN | 同上 |
| 共享转码门禁 | NOT_RUN | 默认关闭，未做配对测量 |
| 主辅码流原型 | NOT_RUN | 同上 |
| 无障碍 axe | NOT_RUN | 未接入 |
| R19 修正包外部复核 | NOT_RUN | 未获确认 |

## 五、证据索引

| ID | 证据 |
| --- | --- |
| KJ-R21-001 | `runs/r21/ci-runs.json`；云端 run `49094055491` 日志 |
| KJ-R21-002 | `runs/r21/lab_restart_dbg.py` 输出；`restart_note_test.go` |
| KJ-R21-003 | `runs/r21/prod_livecheck.sh` 输出；生产日志 19:11–19:16 |
| KJ-UI-R19-002 | `runs/r20/pool-prod.json`、`runs/r20/wall6-lab.json`、`runs/r20/wall6-prod.json` |
| KJ-R20-001 | `runs/r21/lab_restart_ui.py`、`/api/health` 响应 |
| 覆盖 | `runs/r21/coverage-24h.json`、`coverage-v03622.json`、`cover_summary.py` |
| 迁移 | `runs/r21/release-migration.json`、`docs/migration-manifest-round-21.json` |
