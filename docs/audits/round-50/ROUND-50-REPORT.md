# Round 50 报告：回放与多镜头交互工作流重构（v0.36.64 / v0.36.65）

- 正式版本：**v0.36.64**（`55f2bf4`）+ 修复 **v0.36.65**（`930eea2`）
- CI：`50601407993`（ci，`55f2bf4`）、`50601443496`（release，`55f2bf4`）、`50606097802`（ci，`930eea2`）、`50606147266`（release，`930eea2`）
- 生产镜像：`kanjia:v0.36.65`，`sha256:ac39269532eaa0e3d863dd240863d841fd507fa1e02c7c0a9eca06267a2d4424`，2026-12-20T09:21:45Z 启动，`restarts=0`
- 回滚版本：v0.36.64（`55f2bf4`，镜像 `sha256:9c39753c8779800c75e8e27adc40185955c67059cb689e333afee6d56b2c18f9`）
- 基线：v0.36.63（`8f46dd7`，镜像 `sha256:593686c87fd3…`）；GitHub `main` `930eea2`（发布后）

## 一、用户成果表

| 实际用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 回放页与多路同步页各自维护日期、时间、镜头、布局：选完镜头再找时间、点播放、切聚焦、换布局要来回操作，没有统一的「当前查看时刻 / 已选镜头 / 播放状态 / 定位结果」反馈，聚焦与布局切换还会重建媒体 | v0.36.63：`#/playback` 单路回放与 `#/sync` 多路同步是两套页面与两套状态；无统一状态对象、固定控制台、镜头选择器、定位栏；无逐路状态徽标与漂移显示；键盘快捷键无；移动端单主画面与底部条未统一 | 回放 `#/playback` 成为统一工作台（`#/sync` 多路同步委托同一状态）：一个状态对象（day / cursorMS / selectedLenses / mode / layout / density / playState）；固定顶部控制台显示日期与「正在查看 HH:MM:SS」、已选镜头数与入口、播放/暂停、±10s、定位状态、布局与聚焦；镜头选择器列出名称/相机/可用性（有录像 / 空档 / 当天无录像 / 读取失败）并提供全部/仅当前有录像/手动选择；定位栏显示主时间与「正在加载 N 路 · 已就绪 N 路 · 空档/无录像 N 路 · 失败 N 路」及「播放已就绪镜头」「查看所有状态」；每路显示镜头名、主时间、真实 currentTime 与漂移（已对齐 / 正在校正 / 已落后 X 秒 / 待首帧 / 无可播片段）；聚焦/返回同屏、布局切换复用 DOM 与媒体请求；下一段/上一段/画质/抓拍/下载/导出收进「更多」；键盘 Space/←→/数字/上下；移动端单主画面 + 底部条保留其他镜头状态；深链 day/lens/lenses/t/mode/layout 可恢复 | v0.36.64，生产 v0.36.65（运行中） | 生产流程 `flow-after.json` 39/39：多选 4 路镜头；时间轴点击 16:18:22 后定位栏「正在加载 3 路 · 已就绪 0 路 · 空档/无录像 1 路」；3 路就绪播放（2560 宽）、1 路显示「该镜头当天没有录像」；重复点击同一时间媒体请求 25→25（0 新增）；聚焦/返回同屏 25→25、布局切换 25→25；漂移 diff −37ms「已对齐」；日期切换 URL 与时间轴一致；深链恢复；m390/m320 控制台与定位栏可见、溢出 0、无 JS 错误。BEFORE 48 张（v0.36.63，08:09:29Z）与 AFTER 48 张（v0.36.65，09:24:11Z）`overflow_px` 全 0；LAB 夹具 `ui_harness.py` 41/41、`node --test` 97/97 | 仅 Chrome 实测；Safari/Firefox NOT_RUN；6 路实时墙全可播 NOT_RUN（本轮生产窗口内 3 路录像镜头有录像，其余按真实状态显示）；漂移是客户端主时钟与真实 `currentTime` 的实测差值，不是端到端帧 PTS 校准；本轮无后端/DB/API 改动 |
| 键盘快捷键在点击画面/空白后失效：焦点落到 `body`，`←/→/Space/数字` 不生效（KJ-R50-001） | v0.36.64：`keydown` 监听挂在视图根节点 `root`；点击 `<figure>` 或空白处后焦点在 `body`，快捷键不触发（生产流程 32/39，4 项键盘检查失败；`kbd_probe.py` 实测 activeElement=BODY 时 keydown 不改变 clock，派发到 root 则 +10s） | v0.36.65：`keydown` 改挂 `document`，忽略输入控件（input/select/textarea/contenteditable）与打开的弹窗，Space 始终切换播放并 `preventDefault()`；点击画面后快捷键可用 | v0.36.65，生产 v0.36.65 | 生产流程 39/39：`←` 16:18:35→16:18:25、`→` 16:18:25→16:18:36、Space playing True→False、数字 `2` 选中第二路；LAB 夹具新增 2 项回归（`ws_keyboard_after_pane_click`、`ws_digit_selects_lens`）通过 | 仅 Chrome；输入法组合键（IME）未单独测 |
| 初始加载后 URL 未同步工作区状态：刷新/收藏/分享恢复不到当前日期、镜头与时刻（KJ-R50-002） | v0.36.64：初始 `loadDay()` 后不写 URL，地址仍是 `#/playback`（或旧参数）；生产流程「选择日期：工作台日期与 URL 一致」「改回今天」两项失败 | v0.36.65：`loadDay()` 末尾调用 `syncURLSoon()`，URL 带 `day`、`lens`、`lenses`、`t`、`mode`、`layout`；刷新与深链可恢复当前视图 | v0.36.65，生产 v0.36.65 | 生产流程 39/39：选日期后 URL 含 `day=2026-12-19` 与 `lenses=…`，改回今天后 URL 一致；深链打开恢复 day/lenses/t/layout 并进入定位 | URL 更新有 400ms 防抖，自动化需等待；非本轮范围 |

## 二、本轮改动

v0.36.64（`55f2bf4`，产品改动 9 文件 +1803/−2225）：

- `internal/web/dist/assets/js/workspace.js`（新增，纯前端状态模块）：`WS_MODES ["single","multi"]`、`WS_LAYOUTS [1,2,4,6]`、`WS_DENSITIES ["focus","screen","timeline"]`、`WS_MAX_LENSES 6`、`WS_PLAY {idle,playing,paused,locating,partial,gap,failed}`；`fromQuery/toQuery`（day/lens/lenses/mode/t/layout + `kanjia_ws` 保存态）、`setDay/setCursor/setLenses/setMode/setLayout/setDensity/setPrimary/setFocused`、`activeLenses`、`lensAvailability`（`AVAIL_LABEL`：有录像/空档/当天无录像/读取失败）、`pickerItems/filterPicker`、`locateCounts`（total/loading/ready/gap/failed）、`driftInfo`（阈值 2000ms：已对齐 / 正在校正 / 已落后 X 秒 / 待首帧 / 无可播片段）、`loadSaved/saveState`。
- `internal/web/dist/assets/js/views/playback.js`：统一工作台 DOM 与交互——控制台 `#wsBar`（`#wsNow`、`#wsPlay`、`#wsBack/#wsFwd` ±10s、`#wsLocState`、`#wsLenses/#wsLensCount`、`#wsLayout`、`#wsFocus`、`#wsMoreBtn/#wsMorePanel` 收纳下一段/上一段/画质/速度/静音/抓拍/保存/导出/全屏/时间输入）；镜头选择器弹窗（`#wsPickFilter` 全部/仅当前有录像、`#wsPickList` 每行 checkbox + 可用性徽标、`#wsPickAll/#wsPickOk`）；定位栏 `#wsLocBar`（`#wsLocTime`、`#wsLocCounts`、`#wsLocPlay`、`#wsLocStates`）；每路 `figure.sync-pane` 显示状态徽标、镜头名、主时间、真实 currentTime 与漂移；`renderPanes` 移动既有节点复用 DOM 与媒体（同一段/已转码播放中不重新请求）；聚焦/返回同屏 `#wsStrip` 底部条保留其他镜头状态；时间轴点击/拖动定位；`loadDay` 拉取每路录像与事件；`window.__wsState` / `__pbState` 暴露状态供验收。
- `internal/web/dist/assets/js/views/sync.js`：多路同步页委托统一工作台状态与渲染（`#/sync` 与 `#/playback` 共享 day/cursor/lenses/mode/layout）。
- `internal/web/dist/assets/css/app.css`：工作台控制台、定位栏、镜头选择器、底部条、聚焦布局与 320/390 窄屏样式。
- `scripts/testing/workspace_test.mjs`（新增，16 项）：状态查询/序列化、日期/光标/镜头/模式/布局/密度/主镜头/聚焦切换、activeLenses、lensAvailability、pickerItems/filterPicker、locateCounts、driftInfo、保存态加载。
- `CHANGELOG.md`、`docs/release-notes-v0.36.64.md`、`docs/ui-feature-map.md` 同步。

v0.36.65（`930eea2`，产品改动 2 文件，另加夹具回归与文档）：

- `internal/web/dist/assets/js/views/playback.js`：`keydown` 从 `root` 改挂 `document`（带输入控件与弹窗守卫，忽略 Ctrl/Meta/Alt 组合），Space 始终 `preventDefault()` 并切换播放；`loadDay()` 末尾 `syncURLSoon()` 让 URL 反映工作台状态。
- `runs/r50/ui_harness.py`：新增 `ws_keyboard_after_pane_click`、`ws_digit_selects_lens` 两项回归。
- `CHANGELOG.md`、`docs/release-notes-v0.36.65.md`、`docs/ui-feature-map.md` 同步。

## 三、验证表

| 门禁 | 结果 | 证据 |
|---|---|---|
| gofmt / go build / go vet | PASS（无 Go 改动，全量门禁照跑） | `runs/r50/gate.log`：BUILD_OK、VET_OK |
| `go test -p 2 -count=1 ./...` | PASS（TEST_RC=0） | 同上 |
| `go test -race ./internal/hub ./internal/runtime ./internal/httpapi` | PASS（RACE_RC=0；hub 19.3s、runtime 40.1s、httpapi 101.8s） | 同上 |
| Node 单测 | 97 pass / 0 fail（workspace 16、coordinator、lensstate、player、theme、workbench） | `runs/r50/node-tests.log` |
| `check_js_syntax.py` | 27 files / 0 problems | 本轮检查输出 |
| `check_js_imports.py` | 26 files / 161 exports / 0 problems | 本轮检查输出 |
| `check_encoding.py` | 916 files / 0 problems | 本轮检查输出 |
| `check_secrets.py --staged` | 3 items / 无发现 | 提交前检查 |
| 浏览器 UI 夹具（LAB，mock API + 真实 Chrome） | 41/41，errors `[]`；含键盘点击后回归与数字选镜 | `runs/r50/ui-harness.json` |
| 生产流程（真实 Chrome + 生产 v0.36.65） | 39/39，failed `[]`；无 JS 错误 | `runs/r50/flow-after.json` |
| 生产部署守卫 | v0.36.64 与 v0.36.65 pre/post 均 0 failures | `runs/r50/guard-pre-65.log`、`guard-post-65.log` |

## 四、生产验收

- BEFORE（v0.36.63，`8f46dd7`）：`runs/r50/probe-before.json`（2026-12-20T08:25:02Z）设置未变（`record_mode=ai_targets`、`ai_enabled=true`、`event_clip_enabled=true`、`live=720/h264`、`recordings_dir` 不变）；5 相机 6 镜头，3 个录像镜头当天有录像（camera-1/lens-1 66 段、camera-2/lens-1 38 段、camera-2/lens-2 24 段），其余 3 路无录像。BEFORE 截图 48 张（08:09:29Z）全部 `overflow_px=0`。
- 部署 v0.36.64（2026-12-20T08:31:11Z 启动，`restarts=0`）：守卫 pre 0 failures（备份 `kanjia-20261220-162943.db`，回滚镜像 v0.36.63 在位）；守卫 post 0 failures（版本 `kanjia v0.36.64 (55f2bf4) go1.26.12`，镜像内二进制与发布资产一致，相机 5、人物 3、人脸 28、标签 3，3 个 AI 目标镜头 PASS_IDLE，短片队列 pending=1 total=21213、hard=0 recoverable=224，pipeline 6 镜头 7553 帧，无新 ERROR）。
- 生产流程 v0.36.64：32/39——键盘 4 项、URL 同步 2 项与筛选文案 1 项失败；`runs/r50/kbd_probe.py` 定位到 `keydown` 监听挂在 `root`（焦点在 body 时不触发）→ 修复为 document 级监听 + 输入/弹窗守卫；同时 `loadDay()` 后补 `syncURLSoon()`（KJ-R50-001 / KJ-R50-002）。
- 部署 v0.36.65（2026-12-20T09:21:45Z 启动，`restarts=0`）：守卫 pre 0 failures（备份 `kanjia-20261220-171823.db`，回滚镜像 v0.36.64 在位）；守卫 post 0 failures（版本 `kanjia v0.36.65 (930eea2) go1.26.12`，镜像内二进制 `108a2d18…` 与发布资产一致，相机 5、人物 3、人脸 28、标签 3，3 个 AI 目标镜头 PASS_IDLE（预缓冲 10.4/12.8/11.3 秒），短片队列 pending=0 total=21284、hard=0 recoverable=224（WARN recoverable），短片文件 21284/21284 已核实、缺失 0，pipeline 6 镜头 14098 帧，无新 ERROR）。
- 部署后探测：`runs/r50/probe-after.json`（09:30:13Z）版本 v0.36.65（`930eea2`），设置与镜头配置未变（3 个录像镜头当天 80/41/26 段）。
- AFTER 截图与流程（v0.36.65，09:24:11Z 起）：48 张截图全部 `overflow_px=0`；`flow-after.json`（09:32:45Z）39/39：控制台可见、URL 含 day、镜头选择器 6 行徽标（当天无录像/有录像/空档）与「仅当前有录像」筛选、4 路镜头、时间轴定位栏「正在加载 3 路 · 已就绪 0 路 · 空档/无录像 1 路」、3 路播放 2560 宽、无录像镜头提示、重复点击 25→25、聚焦/返回 25→25、布局切换 25→25、漂移 −37ms「已对齐」、键盘 4 项、单路模式、日期切换与 URL、时间轴日期一致、改回今天、深链恢复、m390/m320 控制台与定位栏可见、溢出 0、无 JS 错误。
- 截图包：`KANJIA-UI-ROUND-50-v0.36.65.zip`（6,929,502 B，107 条目，99 张 PNG：BEFORE 48 + AFTER 48 + LAB 3；索引 102 条）。

## 五、未验证 / NOT_RUN

- Safari / Firefox：NOT_RUN（验收使用真实 Chrome）。
- 6 路实时墙全可播：NOT_RUN（本轮生产窗口内 3 路录像镜头有录像，其余 3 路真实显示无录像）。
- 端到端帧 PTS 校准 / 性能 p95：NOT_RUN；漂移为客户端主时钟与真实 `currentTime` 的实测差值。
- 生产故障注入（断流、磁盘满、杀进程）：NOT_RUN。
- 后端/DB/API 变更：本轮无（纯前端 + 测试 + 文档），故无迁移与兼容性风险。
- AI 目标 / Yard 配置 / 录像质量：未改动（NOT_RUN）。
- 6 路全可播、Safari/Firefox、p95 等性能指标仅作后续参考，不作为本轮主交付。

## 六、清理附录

- 本地：删除上一轮 `docs/audits/round-49`（4 个入库 MD/JSON + 2 个被忽略 ZIP，共 7 个文件；`git rm` 后移除），`docs/audits` 现仅 `round-50`、`MEDIA-PIPELINE-BASELINE.md`、`README.md`；删除 `runs/r49`（脚本/日志/JSON/截图/评审包临时目录）；删除 `runs/r50` 重型中间产物 `release64/`（236,036,037 B）、`release65/`（236,036,037 B）、`shots-before/`（3,607,739 B）、`shots-after/`（3,481,879 B）、`lab/`（31,642 B）、`__pycache__/`（40,559 B）；保留 `runs/r50` 脚本、日志、JSON、`review/meta.json`、`deploy-baseline.json`。
- 生产：删除旧镜像 `kanjia:v0.36.63`（`593686c87fd3`）与 `kanjia:v0.36.62`（`7f73b5010cf7`），删除 `/tmp/kanjia-image-v0.36.64.tar` 与 `/tmp/kanjia-image-v0.36.65.tar`（各 214,346,752 B）；保留运行中 `kanjia:v0.36.65`（`ac39269532ea`，healthy，`restarts=0`）与回滚 `kanjia:v0.36.64`（`9c39753c8779`）；无关镜像/容器未动；磁盘可用 850 GB（932G 总量、79G 已用、9%）。
- 云端：删除 Round 49 的 10 个 CI/Release 工件（runs `50573117285`、`50573120169`、`50579929835`、`50579933488`、`50582881969`，共 1,103,887,951 B）；工件 26 个 / 2,873,740,690 B → 16 个 / 1,769,852,739 B；保留 Round 50 的 4 个 run 工件（`50601407993`、`50601443496`、`50606097802`、`50606147266`）与受保护旧工件（`49791035629`、`49791043312`、`49805185360`、`49805194114`）；Release 资产未动。
- 源码包：`CODE-REVIEW-PACK-ROUND-50.zip` 2,549,349 B，52 条目，snapshot 2,242,008 B，未包含 `docs/audits` 历史；范围 `round50_product` 9 文件 +1803/−2225（`round50_full` 相同），`since_v03663_full` 19 文件 +3035/−3896、3 个提交（产品代码 2 个：`55f2bf4`、`930eea2`）。

## 七、机器可读证据

- `docs/audits/round-50/ui-playback-interaction-round-50.json`（38,756 B，schema `kanjia-ui-playback-interaction-round-50/1`）：releases（v0.36.63_before / v0.36.64 / v0.36.65）、probes（before_v03663 / after_v03665）、prod_flow（before / after 39 检查与证据）、verification（go_gate、node_tests、ui_harness、static_checks、deploy_guard）、deployment、screenshots（before 48 / after 48 / lab 3）、findings（KJ-R50-001、KJ-R50-002）、notes、cleanup_manifest。
- 截图包 `KANJIA-UI-ROUND-50-v0.36.65.zip` 内含 `screenshot-index.json`、`README.md`、`SHA256SUMS`。
- 登记册 `AUDIT-ROUND-50.md`（KJ-R50-001/002 + 历史状态表）、UI 审计 `UI-UX-ROUND-50.md`、GitHub 复核 `GITHUB-REVIEW-ROUND-50.md`。

## 八、给用户的实际结果与后续

- **生产上用户实际看到的**：打开回放页 `#/playback`（或 `#/sync`），顶部是固定控制台（日期、当前查看时间、已选镜头数、播放/暂停、±10s、布局、聚焦），点时间轴会出现定位栏并显示每路加载/就绪/空档/失败数量，可以「播放已就绪镜头」；有录像的 3 路正常播放并显示镜头名、主时间、真实进度与「已对齐/正在校正/已落后」；无录像的 1 路显示「该镜头当天没有录像」而不是空白；重复点同一时间、聚焦/返回同屏、切布局都不再重新拉媒体；键盘 ←/→/Space/数字在点击画面后仍生效；URL 带日期/镜头/时刻，刷新或收藏能回到同一视图；390/320 宽度下控制台与定位栏可见且页面不横向溢出。
- **仅 LAB 验证**：键盘点击后回归与数字选镜两项夹具（`ui_harness.py` 41/41）；6 路全可播、Safari/Firefox、p95、端到端帧 PTS 均未在本轮验证（NOT_RUN）。
- **NOT_RUN**：Safari/Firefox、6 路实时墙全可播、p95、生产故障注入、AI 目标/Yard 配置/录像质量改动（本轮未改后端）。
- **下一轮单一建议主攻方向**：回放工作台的端到端帧准确性与性能验收（从事件/时间轴定位到首帧的实测耗时、帧 PTS 偏差、取消旧请求的资源回收），把本轮「交互正确」推进到「定位精确且可度量」。
