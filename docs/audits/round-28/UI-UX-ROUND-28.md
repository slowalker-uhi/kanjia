# UI/UX 审计 · Round 28

版本：`v0.36.35`（`7a54ef3`）　时间：2026-12-15（Asia/Shanghai）
交付包：`docs/audits/round-28/KANJIA-UI-ROUND-28-v0.36.35.zip`（与本报告同处一个文件夹；ZIP 被 `.gitignore` 忽略，不入库），21,696,249 B，`sha256:a6e438ff…`，162 成员 / 159 行，problems []

---

## 一、采集事实

| 项 | BEFORE | AFTER |
|---|---|---|
| 版本 / 提交 | `v0.36.32` / `a6c24f5` | `v0.36.35` / `7a54ef3` |
| 采集窗口（+08:00） | 08:23:03 – 08:26:05 | 10:11:53 – 10:14:54 |
| 来源 | 真实生产（本机 Chrome，既有账号，注入令牌） | 同左 |
| 行数 | 53 | 53 |
| 视口 | 1440×900 / 1024×768 / 390×844 / 320×568 | 同左 |

AFTER 首轮（09:21–09:31）在桌面 28 张之后遇到 `net::ERR_CONNECTION_TIMED_OUT`，平板/手机/窄屏/交互 25 行全部失败；本轮重新完整采集 53 行（`shots28.py`，problems 0），旧的半成品目录已清理。**本包不含实验室截图**；LAB 证据（A/B、隔离回滚）在当轮 JSON 里。

---

## 二、就绪度与隐私

- 159 行 = 53 BEFORE + 53 AFTER + 53 before-after 并排派生；**ready 86、有意的交互状态 20（对话框/展开/详情/已释放/诊断打开/多镜头/登录页）、派生 53、未就绪 0**（`ready.not_ready_paths: []`）。
- 所有 53 行 `overflow_px = 0`；320 px 窄屏 4 页（overview/settings/playback/cameras）无横向溢出。
- 每张图在保存后的 PNG 上对媒体矩形涂不透明遮罩并逐点校验（`mask_verify.ok` 全为 true）；标签芯片不贴回；索引丢弃页面原文（`raw_text_keys_dropped`），其余字符串里的 rtsp 地址、IP、长十六进制、令牌与 `/volN/` 路径已替换。
- 本包不含生产令牌、口令、内网地址或可辨认的真实画面。

---

## 三、关键页面（AFTER 实测，断言来自索引）

| 页面 | 实测断言 |
|---|---|
| 概览 `desktop/overview.png` | ready；`#view` 锚点存在；无溢出 |
| 实时 `desktop/live-grid.png` | 6 格：2 格「直播」（累计帧 70/68）、1 格「缓冲中」（帧 37）、1 格「重连中」、2 格「连接中」；skeleton 0；与 3 路录像镜头 + 2 台离线非录像设备 + 1 台在线非录像设备的健康状态一致 |
| 实时诊断 `desktop/live-diag.png` | `#lvDiag` 打开，诊断计数下沉到按需 |
| 事件 `desktop/events.png` | 54 张卡片、skeleton 0（BEFORE 55）；详情卡可打开 |
| 相机 `desktop/cameras*.png` | 紧凑设备行、详情展开、编辑弹窗均可打开 |
| 运维 `desktop/ops-media.png` | `states {off:3, writing:3, waiting:0, stalled:0}`，6 行、skeleton 0；未录像镜头不再显示「等待有效视频」 |
| 设置·AI `desktop/settings-ai.png` | 阈值 0.45、线程 2、fps 2、provider cpu、gap 20、ONNX Runtime 出现、徽标「已启用」、skeleton 0 |
| 设置·人脸 `desktop/settings-face.png` | 3 人、状态 ready、四阈值 0.6/0.42/0.06/40；提示「15/15 参与匹配、14 张旧特征未确认来源」，`legacy_pending=true`、`legacy_quarantined=false`；「确认模型」按钮存在且未被点击 |
| 手机交互 `interaction-states/mobile-pill-after-route.png` | 离开实时页后不再有后台胶囊（`pill_shown=false`），`released` 状态 |
| 手机 `mobile/*.png`（14 张） | 7 个路由的视口 + 整页，全部 ready、无溢出；事件卡 54 张、skeleton 0 |
| 平板 `tablet/*.png`（3 张） | overview / live / settings 全部 ready |
| 窄屏 `narrow/*.png`（4 张） | 320×568 无溢出 |

---

## 四、问题与未做

- 本轮没有新增 UI 缺陷；R27 的「概览在线 vs 运维离线」在本轮同窗探针里一致：2 台离线设备与 2 条 `camera_offline` 告警对应（`evidence/same-window-alerts-redacted.json`），3 路录像在写、3 路未开录像。
- 概览/运维对「在线但媒体不可用」的文案细化（R27 新发现）本轮未改代码，保持登记。
- 隐藏标签页 30 s、冻结客户端、多用户租约、9/16 宫格、axe、真实 Chrome 恢复：NOT_RUN（见 `AUDIT-ROUND-28.md`）。
- 人脸识别准确率与人物数据操作：NOT_RUN，且本轮未改动任何人物库/阈值/模型状态。
