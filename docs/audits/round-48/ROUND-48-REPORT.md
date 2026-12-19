# Round 48 报告：回放工作台（密度切换 / 6 路同屏首屏可见 / 源比例舞台 / 日期与窄屏）

- 正式版本：**v0.36.60**（`833deaa`）+ 热修 **v0.36.61**（`692e89c`）
- CI：`50503338189`（ci，`833deaa`）、`50503343291`（release，`833deaa`）、`50505014109`（ci，`692e89c`）、`50505018616`（release，`692e89c`）
- 生产镜像：`kanjia:v0.36.61`，`sha256:1c89aceae2b915ad3d5f682f979846f9e70f271800135ee74ef2e891d18b2def`，2026-12-19T15:34:31Z 启动，`restarts=0`
- 回滚版本：v0.36.60（`sha256:55e662ca856dfaaa32759b4028c7e919c8575014103d6602aa8f092df498dc68`）
- 基线：v0.36.59（`8101aaa`，镜像 `sha256:c7e89342…`），GitHub `main` `7101047`（docs round 47）

## 一、用户成果表

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 单路回放窗口太大，控制条和时间轴被挤到首屏之外；首帧前出现无意义的黑色视频块 | v0.36.59：`#/playback` 舞台固定 16:9 黑底，两个 `<video>` 元素初始都可见；无密度切换 | `#/playback` 改为「回放工作台」：标题栏新增密度切换 `聚焦 / 同屏 / 专注时间轴`；首帧到达前视频元素不可见、舞台只显示状态提示；首帧到达后舞台按源视频真实比例（`--stage-ar`）居中、底色为 `--media-matte`，状态显示「已收到视频帧」；导出收进「更多」 | v0.36.60 / v0.36.61，生产 v0.36.61 | 生产 AFTER 流程（桌面 1440×900）：首帧前 `hasFrame=false`、两视频 `hidden`；首帧后 `hasFrame=true`、`visB=visible`、`stageAr=1280/720`、`readyState=4`、媒体请求 1 次；截图 `playback-noframe-desktop` / `playback-playing-desktop` | 仅 Chrome 实测；未测精确点击到首帧耗时 p95 |
| 多镜头回放需要滚动才能看全 6 路 | v0.36.59：`#/sync` 固定 3 列 16:9 网格，页面流式排布，6 路在 1440×900 首屏放不下；切布局/聚焦会重建分屏并重新请求媒体 | `#/sync` 改为同一工作台：1/2/4/6 路网格高度同时受宽度与视口约束（6→3×2、4→2×2、2→2×1）；每分屏显示镜头名、当前时间、状态徽标与主要动作；空档/当天无录像/读取失败用文字覆盖层；切布局、点分屏进入聚焦复用已有 DOM 与视频元素 | v0.36.60 / v0.36.61，生产 v0.36.61 | 生产 AFTER（16:54:16）：6 个分屏 `top=296 / bottom=898 / vh=900`，2 路 `ready` + 4 路 `no_recording` 明确显示；同一时间重点击 0 次新媒体请求；6→4 布局 0 次新请求；点击分屏进入聚焦 0 次新请求；截图 `sync-6-desktop`、`sync-focus-desktop`、`sync-gap-desktop` | 当天只有 2 路有可播录像，另 4 路显示「该镜头当天没有录像」；6 路同时可播未在生产出现（NOT_RUN） |
| 窄窗口/手机上日期条与日期输入溢出、日期和镜头切换被挤出 | v0.36.59：`.daystrip` 为 7 列 grid，≤560px 仅加 `overflow-x:auto` 但子项无法弹性滚动；v0.36.60 聚焦密度在手机隐藏侧栏导致无法切镜头/日期 | 日期条改为弹性横向滚动，日期输入可压缩，前一天/后一天/回到今天在 320px 下不撑宽页面；≤900px 保留侧栏（v0.36.61）；移动端保留播放/暂停、速度、±10 秒、时间输入与布局切换 | v0.36.61，生产 v0.36.61 | 生产 AFTER 流程 m390/m320 `ok=true`，聚焦密度 `side=flex`；30 张 AFTER 截图 `overflow_px` 全 0；截图 `playback-*-m390/m320`、`sync-*-m390/m320` | 聚焦密度在窄屏不再隐藏侧栏（为保证可用性）；宽屏才收起 |

## 二、本轮改动

v0.36.60（`833deaa`，产品改动 11 文件 +630/−90）：

- 新增 `internal/web/dist/assets/js/workbench.js`：密度键 `kanjia_pb_density`（`focus` / `screen` / `timeline`），默认 `≤900px` 为聚焦、否则同屏；分段控件与本地存储读写。
- `player.js`：`DualVideo` 构造即调用 `syncStyles()`；视频元素可见性由 `dataset.frame === "1"` 门控（`loadeddata` 且 `videoWidth/Height>0` 置位，`emptied`/换 URL/`stop` 清除）；同 URL 且已有帧时复用当前元素，不重设 `src`。
- `playback.js`：标题改为「回放工作台」并加密度分段 `#pbDensity`；状态栏 `#pbStatFrame` 显示「已收到视频帧」；`#pbExport` 移入 `#pbMorePanel`；`applyDensity()`；`setStageFrame()`；`loadeddata/playing/error/resize` 同步舞台比例与首帧状态；`__pbState()` 增加 `density/hasFrame/stageAr`。
- `sync.js` 重写：标题「回放工作台」+ `#syMode`（单镜头/多镜头）、`#syDensity`、`#syToday`；工具栏 `#syBar` 含播放、±10s、时钟、速度、布局、镜头选择与「更多」（下一事件/时间）；日期条独立一行 `pb-days-row`；分屏 DOM 复用（`renderPanes` 只建一次 `figure`，在 `#syAll/#syFocus/#syStrip` 间移动）；`setFocus()` 点分屏进入聚焦；`dataset.frame` 门控与状态覆盖层。
- `app.css`：日期条 flex、日期输入可压缩；`.pb-stage.has-frame` 才用媒体底色；密度规则（聚焦隐藏侧栏、时间轴缩小舞台）；多镜头高度约束网格（screen 密度 `clamp(280px, calc(100dvh - 332px), 820px)`，timeline 密度 `clamp(200px, calc(100dvh - 470px), 460px)`）；修复 `.pb-stage video` 与 `.pb-stage.fit-cover video` 之间被字面 `\n` 合并的规则。
- 新测试：`scripts/testing/player_test.mjs`（7 项：初始隐藏、预加载不可见、首帧后可见、切换隐藏到首帧、停止/emptied 清除、同 URL 复用）；`scripts/testing/workbench_test.mjs`（6 项）。

v0.36.61（`692e89c`，热修）：

- 将聚焦密度隐藏侧栏的 3 条规则包进 `@media (min-width: 901px)`，≤900px 保留镜头列表与日期条；其余同 v0.36.60。CHANGELOG、`docs/release-notes-v0.36.61.md`、`docs/ui-feature-map.md` 同步。

## 三、验证表

| 门禁 | 结果 | 证据 |
|---|---|---|
| gofmt / go build / go vet | PASS | `runs/r48/gate.log`：BUILD_OK、VET_OK |
| `go test -p 2 -count=1 ./...` | PASS（TEST_RC=0） | 同上 |
| `go test -race ./internal/runtime ./internal/httpapi` | PASS（RACE_RC=0，runtime 35.832s，httpapi 90.179s） | 同上 |
| 真实媒体回归（recorder `TestRealMedia`） | 6 PASS（AITargetsIdleNoWrite、AdjacentTargets、HighBitrateRing、HEVCAndHighBitrateBound、EventClipFromRing、EventClipHEVC） | 同上 |
| Node 单测（coordinator / lensstate / theme / player / workbench） | 72 pass / 0 fail | `runs/r48/node-tests.log` |
| `scripts/test_deploy_guard.py` | 32 tests OK | `runs/r48/guard-tests.log` |
| `check_js_syntax.py` | 26 files / 0 problems | 本轮检查输出 |
| `check_js_imports.py` | 25 files / 128 exports / 0 problems | 本轮检查输出 |
| `check_encoding.py` | 908→909 files / 0 problems | 本轮检查输出 |
| 浏览器 UI 夹具（LAB，mock API + 真实 Chrome + 真实 WebM 媒体） | 36/36，errors `[]`；1440/1024/390/320 × 明/暗 × playback/sync `scrollWidth==clientWidth` | `runs/r48/ui-harness.json` |

## 四、生产验收

- BEFORE（v0.36.59，`8101aaa`）：`runs/r48/probe-before.json`（14:59:44Z）与 `shots-before` 16 张截图（15:02:38Z），全部 `overflow_px=0`；当天录制：camera-1 68 段、camera-2/lens-1 6 段，其余 4 镜头 0 段。
- 部署 v0.36.60：守卫 pre 0 failures（备份 `kanjia-20261219-231709.db`，digest `aa19c4f6af3d657a`）；镜像 `sha256:55e662ca856d`，15:18:35Z 启动、`restarts=0`；守卫 post 0 failures（WARN 仅 `event clip recoverable=209`，`hard=0`；短片队列 pending=0 total=20099；二进制 `95d5893d…` 匹配）。AFTER 截图在 m390/m320 失败，定位为 v0.36.60 聚焦密度在 ≤900px 隐藏侧栏（KJ-R48-006）。
- 热修 v0.36.61：守卫 pre 0 failures（备份 `kanjia-20261219-233318.db`，digest `5c5d51f888315866`）；镜像 `sha256:1c89aceae2b9`，15:34:31Z 启动、`restarts=0`；守卫 post 0 failures：版本 `kanjia v0.36.61 (692e89c) go1.26.12`，镜像内二进制 `7080385f96c1c2d9` 与发布资产一致，相机 5→5、人物 3→3、人脸 26→26、标签 3→3，录像索引 6992，3 个 AI 镜头 PASS_IDLE，短片队列 pending=0 total=20133，`hard=0 recoverable=209`（WARN recoverable），存储 24h 3817.7 MB / total 5668.6 MB，短片文件核实 20133/20133（21244.4 MB，unverified 309，missing 0，unknown 0），pipeline 6 镜头 10516 帧 stale=none，无新 ERROR。
- 部署后探测：`runs/r48/probe-after.json`（15:35:22Z）版本 v0.36.61（`692e89c`），设置与镜头配置未变（`record_mode=ai_targets`、`ai_enabled=true`、`event_clip_enabled=true`、`live=720/h264`）。
- AFTER 截图与流程（v0.36.61，`692e89c`，16:20:03Z，day 2026-12-19）：30 张截图全部 `overflow_px=0`；桌面/m390/m320 三条流程 `ok=true`（各 9 步）：
  - 首帧前无黑块：`hasFrame=false`、两视频 `hidden`；首帧后 `hasFrame=true`、`visB=visible`、`stageAr=1280/720`、`readyState=4`、媒体请求 1 次。
  - 密度：桌面 `focus` 时侧栏 `none`、`timeline` 时片段列表可见；m390/m320 `focus` 时侧栏 `flex`（v0.36.61 修复后）。
  - 多镜头 16:54:16：6 分屏 `sw-all sw-n6`；camera-1/lens-1 与 camera-2/lens-1 `ready` + 帧已到 + 时钟 16:54:16；其余 4 路 `no_recording` 覆盖层显示「该镜头当天没有录像」；桌面网格 `top=296 / bottom=898 / vh=900`，分屏 449×279。
  - 同一时间重点击：新媒体请求 0 次；切布局 6→4：`sw-n4`、6 分屏、2 帧就绪、新媒体请求 0 次；点分屏进入聚焦：`focusPane=1`、5 个分屏切换按钮、新媒体请求 0 次。
  - 空档时刻 07:34:12：camera-1/lens-1、camera-2/lens-1 显示 `gap` 覆盖层（「该时刻没有此镜头录像（空档约 1:48:44 / 2:01）」），其余 4 路 `no_recording`。
- 截图包：`KANJIA-UI-ROUND-48-v0.36.61.zip`（2,883,294 B，57 条目，48 张 PNG：BEFORE 16 + AFTER 30 + LAB 2；索引 52 条：48 截图 + 4 LAB 文件）。

## 五、未验证 / NOT_RUN

- 生产 6 路同时可播：当天仅 2 路有录像，其余 4 路按真实状态显示 `no_recording`；6 路全可播场景 NOT_RUN。
- 点击到首帧的精确耗时（毫秒）p95：本轮流程记录 `readyState=4` 与媒体请求 1 次，未做计时分布统计 → NOT_RUN。
- Safari / Firefox：NOT_RUN（验收使用真实 Chrome）。
- 生产故障注入（断流、磁盘满、杀进程）：NOT_RUN。
- 回放以外页面（事件页、概览页、实时墙、设置页、同步以外的页面）未改，仅回归确认。
- KJ-R47-001（相机级 `stalled` 被音频帧刷新）仍 OBSERVING，本轮未触碰 hub 看门狗。

## 六、清理附录

- 本地：删除 `docs/audits/round-47`（5 个入库文件 + 2 个被忽略 ZIP）、`runs/r47`、`runs/r48` 重型中间目录（`release60/`、`release61/`、`review/`、`shots-before/`、`shots-after/`、`lab/`、`__pycache__/`），保留 `runs/r48` 小型脚本/日志/JSON/截图索引与 release manifest；本轮共释放 474,976,021 B（`cleanup-manifest.json`）。`docs/audits` 现仅 `round-48`、`MEDIA-PIPELINE-BASELINE.md`、`README.md`。
- 生产：删除旧镜像 `kanjia:v0.36.59`、`kanjia:v0.36.58` 与 `/tmp/kanjia-image-v0.36.60.tar`、`/tmp/kanjia-image-v0.36.61.tar`（含 sha256/manifest）；保留运行中 v0.36.61 与回滚 v0.36.60；容器 healthy、`restarts=0`，磁盘可用 849 GB。
- 云端：删除 Round 47 的 6 个 CI/Release 工件（runs `50486899118`、`50486898991`、`50491828401`，共 662,190,775 B）；工件 22 个 / 2,432,082,170 B → 16 个 / 1,769,891,395 B；保留 R48 的 4 个 run 工件与受保护旧工件；Release 资产未动。
- 源码包：`CODE-REVIEW-PACK-ROUND-48.zip` 2,388,332 B，49 条目，snapshot 2,233,104 B，未包含 `docs/audits` 历史；范围 `round48_product` 11 文件 +630/−90（`round48_full` 相同），`since_v03659_full` 21 文件 +1985/−1767、3 个提交。

## 七、机器可读证据

- `docs/audits/round-48/ui-playback-round-48.json`（35,833 B，schema `kanjia-ui-playback-round-48/1`）：releases、before_prod_v03659、after_prod_v03661、prod_playback_flow（3 条流程 9 步）、verification（gate/node/guard/ui-harness）、deployment（两次部署与守卫）、screenshots（before 16 / after 30 / lab 2）、notes、cleanup_manifest、cloud_cleanup。
- 截图包 `KANJIA-UI-ROUND-48-v0.36.61.zip` 内含 `screenshot-index.json`、`README.md`、`SHA256SUMS`。
- 登记册 `AUDIT-ROUND-48.md`（KJ-R48-001…006 + 历史状态表）、UI 审计 `UI-UX-ROUND-48.md`、GitHub 复核 `GITHUB-REVIEW-ROUND-48.md`。
