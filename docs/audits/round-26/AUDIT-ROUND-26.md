# Round 26 统一问题登记册

字段固定：ID、标题、发现来源、环境、观察窗口、频次、预期、实际、业务影响、严重度、证据等级、证据、根因、状态、修复或建议、验收标准。
历史条目沿用原 ID 与原定义，只追加不覆盖。

## 一、本轮新增

### KJ-UI-R26-001 — 相机页把录制镜头全部标成「已开启·未写入」

| 字段 | 内容 |
|---|---|
| 发现来源 | 生产巡检：`/api/cameras/health` 与相机页文案对不上 |
| 环境 | 生产 `v0.36.28`，本机 LAB `v0.36.29-dev` |
| 观察窗口 | 2026-12-14 11:21–11:25 +08:00（BEFORE），12:12–12:15（AFTER） |
| 频次 | 每个录制镜头，每次打开相机页 |
| 预期 | 正在写盘的镜头显示「正在录像」 |
| 实际 | 3 个录制镜头全部显示「已开启·未写入」，概览页同时显示「录制中」 |
| 业务影响 | 用户会以为录像没写进去，去动配置或重启服务；实际录像正常 |
| 严重度 | P1 |
| 证据等级 | 生产确认 |
| 证据 | `evidence/cameras-health.json`（3 条 `recording:true`、`last_video_ms` 新鲜）；BEFORE `desktop/cameras.png` `{health_recording:3, health_fresh:3, chips_not_written:3}` |
| 根因 | `internal/web/dist/assets/js/views/cameras.js` 读 `h.lenses`，而 `/api/cameras/health` 只返回 `report.cameras[].lenses[]`，映射永远为空 |
| 状态 | FIXED / RELEASED / DEPLOYED（`97290dc`，v0.36.29 起） |
| 修复 | 新增 `lensstate.js`（`healthById` / `lensState` / `tally`），三页共用；17 条 Node 用例 |
| 验收 | 相机页 chip 与 health 的 `recording`/`last_video_ms` 一一对应；AFTER 实测 `chips_writing=3`、`chips_not_written=0` |

### KJ-UI-R26-002 — 未导入的调用让概览页整页渲染失败

| 字段 | 内容 |
|---|---|
| 发现来源 | 部署后截图：AFTER 首轮 `overview` 三档全部 `unstable` |
| 环境 | 生产 `v0.36.29`（`35177e3`） |
| 观察窗口 | 2026-12-14 11:52–12:02 +08:00 |
| 频次 | 每次打开概览页（100 %） |
| 预期 | 概览页正常渲染 |
| 实际 | 整页只剩错误横幅，控制台 `ReferenceError: lensState is not defined` |
| 业务影响 | 首页不可用，等于整个产品不可用 |
| 严重度 | P0 |
| 证据等级 | 生产确认 |
| 证据 | 首轮 AFTER `desktop/overview.png` / `mobile/overview.png` / `tablet/overview.png` 的 `state=unstable`、`text_head` 含 `ReferenceError` |
| 根因 | `views/overview.js` 调用 `lensState(...)`，只 import 了 `../router.js`；`check_js_syntax.py` 只做语法解析，抓不到未定义引用 |
| 状态 | FIXED / RELEASED / DEPLOYED（`fc4c1da`，v0.36.30） |
| 修复 | 补 import；新增 `scripts/testing/page_smoke.py` 逐页真实浏览器冒烟，接进 integration 工作流 |
| 验收 | 七路由锚点齐全、0 `pageerror`、无错误横幅；生产 `evidence/page-smoke-prod.json` `ok true` |

### KJ-AI-R26-001 — 人脸状态把仍参与匹配的旧向量说成「已隔离」

| 字段 | 内容 |
|---|---|
| 发现来源 | 生产设置页文案与匹配代码对照 |
| 环境 | 生产 `v0.36.28` / `v0.36.30` |
| 观察窗口 | 2026-12-14 11:22（BEFORE）、12:13（AFTER） |
| 频次 | 每次打开人脸设置页 |
| 预期 | 状态文案与实际匹配行为一致 |
| 实际 | 文案「14 张旧特征 · 14 张已隔离」，但 legacy 状态下这 14 条空指纹向量仍被 `KnownFaces` 使用 |
| 业务影响 | 用户以为旧特征不参与识别，可能据此判断识别结果可信度 |
| 严重度 | P1 |
| 证据等级 | 生产确认 + 源码确认 |
| 证据 | `evidence/faces-status.json`（`model_fp_state=legacy`、`faces_quarantined=14`、`faces_legacy=14`）；`internal/store/face_model_state.go:148`；`internal/store/persons.go:250` |
| 根因 | 状态接口只报「计数」，UI 把计数翻译成「已隔离」；两者在 legacy 状态下含义相反 |
| 状态 | FIXED / RELEASED / DEPLOYED（`18e9374`，v0.36.29 起） |
| 修复 | `FacesUsable` 字段按匹配规则计算（legacy → `min(verified+legacy,total)`）；文案改「15/15 张参与匹配 · 14 张旧特征未确认来源」，「已隔离」只在非 legacy 出现 |
| 验收 | AFTER `desktop/settings-face.png` 文案已变、`legacy_quarantined=false`；未点确认、未解除隔离、未重算 |

### KJ-AI-R26-002 — 约 15 px 目标裁剪也救不回（作为改进手段被证伪）

| 字段 | 内容 |
|---|---|
| 发现来源 | 真照片画布对比（生产几何） |
| 环境 | LAB，`onnxruntime 1.32.0`，yolo11n |
| 观察窗口 | 2026-12-14 11:00–11:40 |
| 频次 | `person_pair` 每次 0 检出 |
| 预期 | 裁剪后能找到远景小人 |
| 实际 | 6 张照片里 4 个新人被找回，但 `person_pair` 两个约 15 px 的人仍 0 检出 |
| 业务影响 | 远景小目标不能靠裁剪解决，只能靠源分辨率/镜头选择 |
| 严重度 | P2 |
| 证据等级 | LAB 确认 |
| 证据 | `evidence/real-canvas.json`（13→18 人、空场景 0 误报、297–346 ms） |
| 根因 | 裁剪只是重采样同一批像素；目标在源里已经没有足够细节 |
| 状态 | DISPROVED（作为改进手段）；`ai.tiles` 保持默认关闭 |
| 修复 | 不启用；文档写明「远景靠源分辨率」，留给主/子码流实验 |
| 验收 | 若未来启用裁剪，必须在有标注的样本上给出净收益，而不是只看找回数 |

### KJ-UI-R26-004 — 离线镜头的云台探测每次记一条 ERROR

| 字段 | 内容 |
|---|---|
| 发现来源 | 生产巡检日志 |
| 环境 | 生产 `v0.36.30` |
| 观察窗口 | 2026-12-14 12:10–12:15 |
| 频次 | 每次进实时页 1 条（截图期间 7 条） |
| 预期 | 相机离线属于可预期状态，日志不该是 ERROR 级别 |
| 实际 | `GET /api/ptz/<offline lens>` → 502 且 `level=ERROR` |
| 业务影响 | 真实错误被这类噪声淹没 |
| 严重度 | P3 |
| 证据等级 | 生产确认 |
| 证据 | 7 条 `msg=http … path=/api/ptz/… status=502` |
| 根因 | 云台能力探测把「相机未响应」当错误返回并记 ERROR |
| 状态 | OPEN |
| 建议 | 离线/不支持云台的相机降为 WARN 并缓存能力结果；页面侧不必每次重探 |
| 验收 | 离线镜头下 2 小时窗口内该路径 ERROR 为 0，且页面仍显示「云台不可用」 |

## 二、历史条目状态（原 ID、原定义，不改写）

| ID | 原标题（简） | 原定义要点 | 当前状态 |
|---|---|---|---|
| KJ-R09-002 | 孤儿 `camera_offline` 告警 | 主体已删除的告警行，`resolved_note='subject_deleted'`；**不是**空库启动 | CLOSED（不重开、不改义） |
| KJ-R14-003 | 混音轨导出 | 导出把多路音频混成一条；**不是**窄屏设置页 | OPEN（本轮未动，仍欠） |
| KJ-R18-001 | RTSP 纯视频源音频参数 | 生产没有 RTSP 源，只能 LAB_VERIFIED | LAB_VERIFIED / DEPLOYED |
| KJ-UI-R19-002 | 实时页饿死自身接口 | 四路降级 ≠ 六路能力 | PARTIAL（四路预算仍是产品上限） |
| KJ-R20-001 | 令牌刷新重启 | 只记录原因，不证明录像空洞消失 | PARTIAL |
| KJ-R20-002 | 远端镜头 `no cloud relay servers` | 只证明中继路径失败，不是断电 | OPEN |
| KJ-R21-001 | 首次云 CI 抓到的两个运行时测试 | ffmpeg 与工具链分开计 | FIXED |
| KJ-R21-003 | 镜头会话抖动 | 发起方未定位 | OBSERVING |
| KJ-R22-001 | LAB 配置权限 | 容器持有 config.yaml | FIXED |
| KJ-R22-002 / KJ-AI-R23-001 / KJ-AI-R24-001 | 事件合并忽略对象身份 | 同一根因，三个别名，不重复计数 | FIXED / DEPLOYED |
| KJ-UI-R22-001 | 离页后流常驻 | 已由 R23 立即释放 + 45 s 租约覆盖 | FIXED |
| KJ-UI-R23-001 | 离页仍占连接预算 | 正常离页已 PROD_VERIFIED（812 ms） | PROD_VERIFIED |
| KJ-R23-001 | `docker save` 两次被取消 | 已改 BuildKit 直出 | FIXED |
| KJ-R24-001 | 概览按前 300 行统计 | 服务端总数 | FIXED / DEPLOYED |
| KJ-R24-002 | 截图漏遮小图/懒加载 | 管道已修 | FIXED |
| KJ-R24-003 | 备份保留策略 | 受保护备份保留 4 个 | OBSERVING |
| KJ-R24-004 | 告警 API 把历史当未处理 | `open` 字段语义 | FIXED / PROD_VERIFIED |
| KJ-UI-R24-001 / 002 | 与 KJ-R24-001 / 002 同义别名 | 保留别名 | 同上 |
| KJ-AI-R25-001 | 类别/阈值链 | 16 类 `[0,1,2,3,5,7,14…23]`；R24 的 `[0,1,2,3,5]` 是截断读取 | DISPROVED（对 R24 记录） |
| KJ-UI-R25-001 | 概览「2002+」加号 | `evTotal` 已是精确值 | CODE_FIXED → 本轮已随 v0.36.29 部署，见下 |
| KJ-UI-R26-003 | 与 KJ-UI-R26-002 同一次事故的别名 | 保留别名 | FIXED |

`KJ-UI-R25-001` 复核：`overview.js:153` 的 `v: ${evTotal}` 已随 `v0.36.29` 上线；AFTER 概览页显示 `2002`（无加号），`evidence` 见 AFTER 截图断言。

## 三、对 Round 25 报告的更正（追加，不改旧证据）

| # | R25 报告写的 | 实际 |
|---|---|---|
| C1 | BEFORE 窗口 08:31–08:38 | 08:37:22–08:40:24 +08:00（索引逐行时间） |
| C2 | 「73 未就绪 / 73 交互态」 | 86 ready + 20 交互态 + 53 派生（unknown）= 159；真正未就绪 0 |
| C3 | 「四路都在 812 ms 内释放」 | 只有一路是离页后 812 ms；另三路在离页前 7.66 s 随布局切换结束，字节 0 |
| C4 | 「3× 延迟」 | 是逐场景数字：整帧 60.6–75.1 ms、裁剪 173.4–298.2 ms；`total.p95_ms=0` 无效 |
| C5 | `layer_b_images` / `layer_c_video` 为 null | B 是 6 图 × 40 帧 = 240 帧、193 个可见 GT 框；C 是 R24 结转，未在 R25 重跑 |
| C6 | `class_probe.ai_config` 为 null | 本轮已记录真实有效配置与 16 类清单 |
| C7 | README 标题 Round 24 | 本轮包标题 Round 26，且 README 由索引生成 |
| C8 | 生产 `/tmp` 用通配描述 | 本轮逐条列出并复核剩余条目 |

## 四、本轮未做（NOT_RUN）

六路同时播放、9/16 真实并发、人脸识别准确率、检测 p50/p95 与资源分布、主/子码流原型、隐藏标签页 30 s 宽限、生产冻结客户端回收、RTSP B/C/D 同步、Chrome 恢复、导出取消与混音、共享转码、axe。

## 五、证据索引

- `evidence/cameras-health.json`、`evidence/cameras.json` — 录像真值与相机列表
- `evidence/faces-status.json`、`evidence/ai-status.json` — 人脸与检测状态
- `evidence/real-canvas.json`、`evidence/ai-evidence-26.json` — 真照片对比与输入链
- `evidence/rollback-test.json` — 隔离回滚
- `evidence/coverage-03628.json` — 覆盖窗口
- `evidence/page-smoke-prod.json` — 逐页冒烟
- `evidence/lab-lensstate.json` — LAB 镜头状态断言
- `evidence/integration-artifacts/*.json` — 云上布局/接口证据
- `evidence/cleanup-host.json`、`cleanup-manifest-round-26.json` — 清理
