# v0.37.6 — 事件默认回放落到首个已保存录像时刻

发布日期：待 Release 发布时填写。版本 `v0.37.6`（候选 `main` 提交 `0857fe00e99b0904a714c4a4e63e0942761e6e96`；发布提交与 tag 待建）。这一版只改事件页的默认回放入口：事件卡片「回放」与事件详情「去回放此刻」改为共用同一套定位计算，落到事件本体内首个已保存的录像时刻。旧行为是两者都跳到事件开始时间，当事件起点落在未索引的空洞时会停在「首段录像之前」，没有可播区间。不改数据库 schema、不新增配置项与接口；录像、实时、AI、人脸与设置页未改。本版尚未部署到生产（生产仍为 v0.37.5），生产验证 NOT RUN。

## 一、本版重点

- 事件卡片「回放」与事件详情「去回放此刻」落到事件本体内首个已保存的录像时刻（例如事件 10–20 s、已保存 13–19 s：旧版落 10 s（首段录像之前），新版落 13 s（首个已保存录像时刻））。
- 只有已确认的前录时，入口明确显示「前录回放」/「从已保存的前录播放」；没有任何已保存区间时不跳转（卡片打开详情，详情不显示默认跳转），不猜测时间点。
- 正时长事件按半开区间 `[start_ms, end_ms)` 与已保存区间求交集，只接触端点的区间不算覆盖；零时长事件（`start_ms == end_ms`）视为单点，已保存区间满足 `a <= t < b` 时保留回放入口。
- 原有筛选、返回事件列表与返回位置保持。

## 二、新增与改进

- 新模块 `internal/web/dist/assets/js/eventnav.js`：`defaultReplayInfo(e)` 统一计算默认回放目标——事件本体内首个已保存时刻（`coverage.available_spans` 与 `[start_ms, end_ms)` 的半开区间交集）→ 否则已确认前录（显式标注）→ 否则无目标；`bodyJumpInfo` / `preJumpInfo` / `cardReplayAction` 从 `events.js` 移入该模块，JS 与 `scripts/testing/event_jump_rules.py` 镜像语义一致。
- `internal/web/dist/assets/js/views/events.js`：事件卡片快捷操作与详情默认跳转改为共用 `defaultReplayInfo(e)`；卡片按钮样式改按 `nav.act === "jump"` 判定（原 `rawKept` 判定随重构移除）。
- `internal/web/dist/sw.js`：`CACHE_REV` 升为 `r74-v2`，使旧版 `events.js` 缓存失效。
- `scripts/testing/eventnav_test.mjs`（新，12 用例）并接入 `.github/workflows/ci.yml` 与 `scripts/gate.sh`。

## 三、修复

| ID | 问题 | 处理 |
| --- | --- | --- |
| KJ-R74-007 | 事件卡片「回放」与详情「去回放此刻」固定跳到事件开始时间；事件起点在未索引空洞时落在「首段录像之前」（`before_first`，没有可播录像；事件 10–20 s、已保存 13–19 s 时落 10 s，而「从事件本体播放」落 13 s） | 根因：默认入口未与已保存区间求交集。改法：卡片与详情共用 `defaultReplayInfo(e)`，取事件本体内首个已保存时刻（正时长按半开区间 `[start_ms, end_ms)` 求交集，只接触端点不算覆盖）；仅前录时显式标注；无可用区间时不跳转；零时长事件（`start_ms == end_ms`）视为单点，保存区间满足 `a <= t < b` 时保留入口。 |

## 四、兼容性与升级

- 数据库：无 schema 变更，无数据迁移。
- 接口：无新增或变更 API；只消费 v0.37.5 已有的 `coverage.available_spans`、`policy_pre_ms`、`pre_saved_*`、`pre_state`、`anchor_quality` 等字段；缺少 `coverage` 时不猜测时间点（不提供默认跳转）。
- 配置：无新增配置项。
- 前端：纯原生 ES 模块，无构建步骤；`sw.js` 缓存版本 `r74-v2`，旧缓存自动丢弃。
- 回滚：本版尚未部署到生产；部署后如需回滚，使用上一镜像 `kanjia:v0.37.5`，数据目录无需回退（本版无数据/结构变化）。

## 五、已知限制

- 生产未验证：本版尚未部署到生产，生产 AFTER 截图与生产点击验收 NOT RUN；生产仍为 v0.37.5。
- 验证范围为本地候选快照：Node `eventnav_test.mjs` 12/12、全量 Node 156/156、`check_js_syntax.py` 34 文件 0 问题、`check_encoding.py` 1050 文件 0 问题、`check_frontend_assets.py` OK、Python 镜像一致（7 夹具）、本地合成 mock + Playwright 场景（body/pre/none/crossday/writing/writing_empty/filter-return）全部通过；Docker `golang:1.26-bookworm` 下 `go build ./...`、`go vet ./...`、`go test ./internal/web/...`、httpapi coverage 契约子集通过；PR #1 CI run `52068334399` success；Integration workflow NOT RUN。
- 未改后端：`event_coverage.go` 对 `available_spans` 的 12 条截断仍存在，超长事件的首个可播时刻以后端完整区间计算为后续项。
- 其余已知旧问题与本版无关，沿用。

## 六、下载与验证

| 资产 | 字节 | sha256 |
| --- | --- | --- |
| `kanjiad-linux-amd64` | （待 Release 回填） | （待回填） |
| `kanjiad-linux-amd64.sha256` | （待 Release 回填） | — |
| `kanjia-media-core-linux-amd64` | （待 Release 回填） | （待回填） |
| `kanjia-media-core-linux-amd64.sha256` | （待 Release 回填） | — |
| `kanjia-image-v0.37.6.tar` | （待 Release 回填） | （待回填） |
| `kanjia-image-v0.37.6.tar.sha256` | （待 Release 回填） | — |
| `kanjia-image-v0.37.6.manifest.json` | （待 Release 回填） | （待回填） |

验证：`sha256sum -c kanjiad-linux-amd64.sha256`，再运行 `./kanjiad -version`；镜像 `docker load -i kanjia-image-v0.37.6.tar` 后 `docker run --rm kanjia:v0.37.6 -version`。
