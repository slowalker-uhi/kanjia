# GitHub 复核（GITHUB-REVIEW-ROUND-50）

复核方式：实时 GitHub API（`gh`），不是快照猜测。采样时间（UTC）：2026-12-20T05:12:04Z（开工基线，`runs/r50/gh-probe.json`）与 2026-12-20T09:33Z 左右（发布后复核，`runs/r50/gh-probe-after.json`）。仓库 `slowalker-uhi/kanjia`。

## 一、开工基线（2026-12-20T05:12:04Z）

| 项 | 值 |
|---|---|
| 远端 `main` | `f900d3ec329bfe650dc86bd4199e076ed85fbb1a`（Round 49 文档提交，删除 round-48） |
| 本地 HEAD / 分支 | `f900d3e` / `main`，工作树干净 |
| 标签 | `v0.36.63` → `8f46dd7ee17eb9546c0f4fb19b0dbef138ef471a`；`v0.36.62` → `d70e576d680b113df9ace134f775335209fc4681`；`v0.36.61` → `692e89c715d754afc70e7d3ed3e2744d84bec539`；`v0.36.60` → `833deaac…`；`v0.36.59` → `8101aaad…`；`v0.36.58` → `13f57b5…`；`v0.36.57` → `60a3bded…`；`v0.36.56` → `dd024090…` |
| 发布 | `v0.36.63` 已发布（`draft=false`，2026-12-20T04:20:02Z，5 资产）；`v0.36.62` 03:01:25Z；`v0.36.61` 2026-12-19T15:31:19Z；`v0.36.60` 15:14:32Z；`v0.36.59` 12:25:55Z |
| 比较 `v0.36.63...main` | ahead 1 / behind 0（仅 Round 49 文档提交：删除 round-48 + 新增 round-49） |
| 运行 | CI `50582881969` success（`f900d3e`）；release `50579933488` success（`8f46dd7`）；CI `50579929835` success；release `50573120169` success（`d70e576`）；CI `50573117285` success |

结论：开工基线一致，远端与本地无漂移；上一轮发布物与生产基线版本（v0.36.63）可追溯。

## 二、本轮提交与发布（发布后复核）

| 提交 | 内容 | 发布/CI |
|---|---|---|
| `55f2bf42c5d748624b3c11af5d26eee86e3a9dd7` | v0.36.64：统一回放工作台（`workspace.js` 状态模块 + 16 项 Node 测试；`playback.js` 控制台/镜头选择器/定位栏/逐路状态/漂移/聚焦往返；`sync.js` 委托同一工作台；`app.css` 布局与窄屏样式）（9 文件 +1803/−2225） | 标签 `v0.36.64`；CI `50601407993` success；release `50601443496` success；Release `v0.36.64` 已发布 2026-12-20T08:25:41Z，5 资产 |
| `930eea25173d673d539ee1fcf13800d8c17a4189` | v0.36.65：键盘快捷键改为 document 级监听（输入控件/弹窗守卫，Space 始终切换播放）；`loadDay()` 末尾 `syncURLSoon()` 让 URL 反映工作区状态；夹具新增 2 项回归；文档同步 | 标签 `v0.36.65`；CI `50606097802` success；release `50606147266` success；Release `v0.36.65` 已发布 2026-12-20T09:15:54Z，5 资产 |

- 本地 `main` == 远端 `main` == `930eea2`；标签 `v0.36.65` 为 annotated tag（tag 对象 `fc1dd104…`）→ `930eea2`。
- 比较 `v0.36.63...930eea2`：3 个提交（`f900d3e` Round 49 文档、`55f2bf4`、`930eea2`）；含文档全量 19 文件 +3035/−3896；产品代码 diff（排除 `docs/audits/`）9 文件 +1803/−2225。

## 三、发布资产与生产一致性

| 项 | v0.36.64 | v0.36.65 |
|---|---|---|
| 镜像 tar | `kanjia-image-v0.36.64.tar` 214,346,752 B，sha256 `803dad508c1976d0c806b34ea8f4b41b3e01dd020a281ea59e99b7ca19979eeb` | `kanjia-image-v0.36.65.tar` 214,346,752 B，sha256 `df17791fa737c6bd554d1c1f90baf9533547f9b8242dae8d32317204d8486df2` |
| 二进制 | `kanjiad-linux-amd64` 21,688,496 B，sha256 `b6e68e62fc1dee9b880a29b951f62400ae7cb11b13916559ce093cee6c2e40f2` | 21,688,496 B，sha256 `fb193e75cce772275bedd05a5a72d1aa26d9e8bec702d050f8fe96ef90de81eb` |
| 发布清单 | `in_image_binary` 与生产校验一致；版本 `kanjia v0.36.64 (55f2bf4) linux/amd64 go1.26.12` | `in_image_binary` `108a2d1807657a63d421dfbabfdc767cf2bbc2ce212102c89fe95eefc4de3f9e`；版本 `kanjia v0.36.65 (930eea2) linux/amd64 go1.26.12` |
| 生产镜像 | `sha256:9c39753c8779800c75e8e27adc40185955c67059cb689e333afee6d56b2c18f9`，容器启动 2026-12-20T08:31:11Z，`restarts=0` | `sha256:ac39269532eaa0e3d863dd240863d841fd507fa1e02c7c0a9eca06267a2d4424`，容器启动 2026-12-20T09:21:45Z，`restarts=0` |
| 生产二进制校验 | 守卫 post 读 `/opt/kanjia/kanjiad` sha256 与发布 `in_image_binary` 一致 | 一致（`108a2d18…`） |
| 回滚 | 保留 v0.36.63 镜像 | 保留 v0.36.64 镜像（`9c39753c8779…`） |

生产守卫 post（v0.36.65）：版本 `kanjia v0.36.65 (930eea2) go1.26.12`、镜像内二进制匹配、数据保留 5 相机 / 3 人物 / 28 人脸 / 3 标签、3 个 AI 目标镜头 PASS_IDLE（预缓冲 10.4/12.8/11.3s）、短片 `pending=0 total=21284 hard=0 recoverable=224`（WARN recoverable）、pipeline 6 镜头 14098 帧、无新 ERROR，**0 failures**。

## 四、源码复核结论（对照 Round 50 要求）

1. **统一状态对象**：`internal/web/dist/assets/js/workspace.js` 纯前端状态模块（day/cursorMS/selectedLenses/mode/layout/density/playState），`fromQuery/toQuery` 支持深链与 `kanjia_ws` 保存态，`lensAvailability/pickerItems/filterPicker/locateCounts/driftInfo` 提供可用性、筛选、定位计数与漂移文案；16 项 Node 测试。
2. **固定控制台与入口**：`playback.js` 渲染 `#wsBar`（日期与「正在查看 HH:MM:SS」、已选镜头数与入口、播放/暂停、±10s、定位状态、布局、聚焦、更多），低频操作收进 `#wsMorePanel`（下一段/上一段/画质/速度/静音/抓拍/保存/导出/全屏/时间/下一事件），没有删除功能、没有新增一级导航。
3. **镜头选择器**：`#wsLenses` 打开现有 `modal()` 组件，显示镜头名/相机/可用性（有录像/空档/当天无录像/读取失败）与全部/仅当前有录像/手动选择；不隐藏无录像镜头；应用选择只更新目标集合。
4. **定位栏与逐路状态**：`#wsLocBar` 显示主时间与「正在加载/已就绪/空档/无录像/失败」计数及「播放已就绪镜头」；每路状态徽标（ready/playing/paused/gap/no_recording/error/stale）、真实 currentTime、漂移（已对齐/正在校正/已落后 X 秒/待首帧/无可播片段）；单路失败不影响其他路。
5. **聚焦与媒体复用**：点击画面只选路，聚焦/返回同屏与布局切换移动既有 DOM 节点，不重建 `<video>`；同一段/转码播放中不重新请求；`sync.js` 委托同一工作台，保持 Round 48 的 `DualVideo` 首帧后显示、原比例、日期条、移动端侧栏与 Round 49 恢复状态。
6. **键盘与 URL**（v0.36.65）：`keydown` 挂 `document`，忽略输入控件/弹窗/修饰键，Space 始终切换播放；`loadDay()` 末尾 `syncURLSoon()` 写入 day/lens/lenses/t/mode/layout；无后端、DB、API 改动；旧版本回滚（v0.36.64）不依赖新字段。

## 五、CI/门禁证据

- Go 门禁（docker `golang:1.26-bookworm`，`runs/r50/gate.log`）：`go build` OK、`go vet` OK、`go test -p2 ./...` RC=0、`-race` RC=0（hub 19.3s、runtime 40.1s、httpapi 101.8s）；本轮无 Go 源码改动。
- 前端：`node --test scripts/testing/{workspace,coordinator,lensstate,player,theme,workbench}_test.mjs` 97 pass；`scripts/check_js_syntax.py` 27 文件 0 问题；`scripts/check_js_imports.py` 26 文件 / 161 名称 / 0 缺失；`scripts/check_encoding.py` 916 文件 0 问题；`scripts/check_secrets.py --staged` 0 发现。
- UI 夹具：`runs/r50/ui_harness.py` 41/41 通过、`errors=[]`、4 宽度溢出 0（深/浅 × 播放/同步/事件/概览/实时/相机）。
- 生产守卫：v0.36.64 pre/post 0 failures（备份 `kanjia-20261220-162943.db`）；v0.36.65 pre/post 0 failures（备份 `kanjia-20261220-171823.db`）。
- 生产流程：`runs/r50/flow-after.json` 39/39（v0.36.65）。

## 六、未做 / 限制

- Safari / Firefox：NOT_RUN（验收使用真实 Chrome）。
- 6 路实时墙全可播：NOT_RUN（生产窗口 3 路录像镜头有录像，其余真实显示无录像）。
- 端到端帧 PTS 校准 / p95：NOT_RUN（漂移为客户端主时钟与真实 `currentTime` 实测差）。
- 生产故障注入：NOT_RUN；AI 目标 / Yard 配置 / 录像质量未改动。
- 本轮发布资产共 5 件 × 2 个版本（tar、tar.sha256、manifest、binary、binary.sha256）；未删除任何 Release 或历史标签；未重写 Git 历史。
