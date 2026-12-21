# ROUND 53 报告：事件快照双来源恢复、代表封面与 Rust 媒体核心首阶段

- 轮次：Round 53
- 正式版本：v0.36.68（commit `9863e62`）
- 上一生产版本：v0.36.67（`8916db9`，镜像 `18727b999f41…`）
- 回滚版本：v0.36.67
- 仓库：`slowalker-uhi/kanjia`，主分支 `main`
- 生产部署时间：2026-12-21T08:18:00Z（容器 healthy，restarts=0）
- 生产镜像：`sha256:6e3c64d449a729d90bc004bacc2462e26596253f71260865ec3d4e8d92115b20`；镜像内 `kanjiad` sha256 `1dedbc697cd076e5771874bedd9682b1d386ed76fc78d12525cea96513f6aa56`；镜像内 `kanjia-media-core` sha256 `751a7d9ef28eeed9612943fd8ce481f7c3d961ca94c85fbc7cccdcfdf09c26f7`
- 生产配置：`thumb_verify_engine=rust`，`media_core_bin=/opt/kanjia/kanjia-media-core`（先 Go 兼容模式验证，再切到 Rust 并完成一次真实调用）
- 本轮审计目录：`docs/audits/round-53/`

## 一、用户成果表

| 用户问题 | 旧行为与版本 | 新行为及页面入口 | 正式版本与生产部署 | 实际操作验证与截图 | 仍有限制 |
|---|---|---|---|---|---|
| 事件短片明明能播，但快照显示“无可用画面”，点重新生成返回“没有可回补的原始画面” | v0.36.67：只认原始录像锚点；短片可播的旧事件（如 #2716）重试被拒，提示没有可回补的原始画面 | 事件页 → 事件详情 → 快照区显示「可从事件短片回补」/「从事件短片生成代表封面」；旧短片无时间元数据时，用户显式选择生成**代表封面（非触发时刻）**；有可信短片时间锚点时直接按事件时刻回补；原始录像可用时优先原始录像 | v0.36.68 已发布并部署到生产 | 生产事件 #2716：点击「从事件短片生成代表封面」→ 请求 202 接受 → 弹窗内原地 pending（快照生成中）→ 2.8 秒后 ready；卡片与详情提示明确标注“代表封面（非触发时刻）”；短片视频节点与播放不中断（播放时间 1.19s→4.30s）；`thumb_verify_engine=rust` 且 `rust_calls=1` | 本轮生产没有“原始录像覆盖 / 可信短片锚点”的自然候选，两条真实回补路径仅 LAB 验证；旧事件列表页卡片不在当前列表窗口，卡片原地刷新由 LAB 验证 |
| 快照文件已损坏/缺失，但界面提示可重新生成，点下去又说“已就绪” | v0.36.67：派生状态与持久化状态不一致，重试被 `already_ready` 拒绝 | 只有真实文件无效且原状态/路径/attempt 匹配时才允许受控 CAS 进入 pending；健康文件保持 `already_ready` 不被覆盖 | v0.36.68 | LAB 真实媒体用例 + Go 测试（persisted ready + 文件缺失 + 可用原始录像 → 接受并修复，attempt 递增；健康 ready → 已就绪且路径/内容不变） | 生产未发现自然损坏文件 |
| 只看文件头/尺寸就认为 JPEG 可解码，损坏快照可能被发布 | v0.36.67：仅 3 字节 `FF D8 FF` + `jpeg.DecodeConfig` | 发布前用 Go 完整解码校验；可选 Rust `kanjia-media-core verify-jpeg` CLI 完整解码（默认 Go，`go/rust/auto` 可配，Go 始终保留同语义回退）；结果与引擎、耗时写入事件与系统信息 | v0.36.68 | 共享 golden fixtures：完整/仅头/截断/垃圾/超大尺寸/像素炸弹；Rust fmt/clippy/test/build 通过；LAB 真实验证 + 生产 1 次 Rust 校验（40ms，0 回退，0 分歧） | Rust 仅低频单事件手动快照路径；未在列表/SSE/实时帧路径使用 |
| 任务超时/取消/进程重启后可能永久 pending，旧任务覆盖新结果 | v0.36.67：取消直接返回留下 pending；启动仅清理 >2 分钟旧行；发布仅比对 attempt | 任务 token 绑定 attempt；发布必须 `WHERE thumb_state='pending' AND thumb_attempt=?`；超时/取消用独立 3s 收尾 ctx 落终态；启动清理所有遗留 pending（`orphaned_restart`）；运行期每 15s 回收无主 pending（45s 阈值，跳过活跃任务）；晚到任务不能覆盖新结果 | v0.36.68 | Go 测试：CAS/并发/超时/重启回收/队列满回滚/限流；真实媒体用例 | 运行期孤儿回收在 LAB 验证，生产未制造故障 |
| 用请求时间冒充触发帧时间 | v0.36.67：nativeFrame 对 >0.2s 偏移减 0.2s，段定位有 5s 宽限并回退更早段，FrameMS 写请求时刻 | 规范锚点（clip_anchor_ms / first_seen_ms / start_ms）；原始录像严格覆盖 `start<=anchor<end`；用 ffprobe 实际帧 PTS 选帧并写真实帧墙钟；按帧率设容差；短片代表封面只记录媒体内偏移、`frame_ms` 为空，明确不代表触发瞬间；未改动人脸扫描语义 | v0.36.68 | 真实媒体：带颜色时间块 12s 短片，A 可信短片锚点回补帧 PTS 在锚点 ±120ms 内且中心像素为红色；B 旧短片仅代表封面、frame_ms=0、偏移约 5.5s；C 损坏 ready 文件从原始录像修复；D 健康文件不变；短片文件哈希不变 | 可信短片锚点路径生产未出现自然候选（NOT_RUN） |
| 快照校验/回退完全黑盒 | v0.36.67：无引擎/回退/耗时信息 | 事件字段 + `/api/system/info.thumb_verify` 暴露 engine、helper_version、protocol、calls/go_calls/rust_calls、fallbacks、divergences、errors、last_engine、last_reason；设置页可选 `go/rust/auto` 与 helper 路径 | v0.36.68 | 生产系统信息：engine rust，calls 1，rust_calls 1，go_calls 0，fallbacks 0，divergences 0，errors 0，rust_invalid 0，helper_version `kanjia-media-core 0.1.0 protocol=1` | 其它架构（仅 linux/amd64 已构建验证）NOT_RUN |

## 二、开工前基线

### 2.1 GitHub 与生产

- 开工时 main=`c622387`（v0.36.67 之后的 3 个文档提交），HEAD 干净；最新 tag/release v0.36.67（`8916db9`，2026-12-21T01:59:54Z 发布，5 个资产）；生产运行 v0.36.67（镜像 `18727b999f41…`），回滚镜像 v0.36.66（`5625f89864aa…`）。
- 定时 integration 工作流 run `50722857426` 在 `c622387` 上失败：wall 作业 “page smoke (every route renders)” 失败、layout sweep 跳过，其余作业成功（非本轮引入，登记于 GITHUB-REVIEW-ROUND-53.md 与审计登记册）。

### 2.2 生产只读事件全量扫描（v0.36.67，23049 条）

- `clip_summary`：total 23049，playable 21858，generating 0，recoverable 395，unavailable 100，none 696。
- 24 条快照终态 `unavailable/source_frame_expired` 全部为旧版短片记录：`clip_state=ready`、`clip_path` 存在，但 `clip_status/clip_error/clip_actual_from_ms/clip_actual_to_ms/clip_anchor_ms/clip_duration_ms/clip_source/clip_task_gen/clip_bytes/clip_codec/clip_width/clip_height` 全为空；`raw_status=none`；`first_seen_ms/confirm_ms/last_confirm_ms` 为空。代表样本 #2716（motion，2026-12-03）。
- 由此确认：24 条旧事件无法证明“原始录像覆盖”，也不满足“可信短片时间锚点”；按本轮语义只能走用户显式的“代表封面（非触发时刻）”，不能声称触发时刻回补。
- 部署后 Go 兼容模式复扫（08:24Z，23124 条）：`clip_summary` total 23124 / playable 21933 / generating 0 / recoverable 395 / unavailable 100 / none 696；快照终态仍为 24 条，全部转为 `source_capability=clip_representative`、`thumb_representative_offered=true`。

## 三、改动内容

代码提交：`9863e62`（v0.36.68），产品口径 53 个文件 +2897/−331（`git diff c622387 9863e62 -- . :(exclude)docs/audits`）。

### 3.1 双来源判定与语义（Go）

- 规范锚点：`clip_anchor_ms`（>0）→ `first_seen_ms`（>0）→ `start_ms`。
- 来源能力 `source_capability`：
  - `raw_anchor`：原始录像严格覆盖锚点（`start_ms <= anchor < end_ms`，不再用 span/开放段/宽限）。
  - `clip_anchor`：同一事件短片 `clip_status=ready`，且实际起止/锚点/时长/来源元数据完整、锚点落在 `[actual_from_ms, actual_to_ms)`、时长与实际跨度差 ≤1500ms；按实际解码 PTS 映射帧时间。
  - `clip_representative`：短片可播放但无时间元数据或不可信锚点；只能由用户显式请求代表封面。
  - `none`：无可用来源；区分 `source_pending`（原始/短片仍在写入）、`coverage_unknown`（索引未知）、`clip_pending`、`no_source`。
- 代表封面：`source=event_clip_representative`、记录媒体内偏移 `thumb_source_offset_ms`、`thumb_frame_ms=0`、`frame_time_quality=representative_not_trigger_time`，界面明确“不代表事件触发瞬间”。
- 严格禁止跨事件/跨镜头/历史/实时替代；禁止批量/自动历史回填；不修改原始录像、短片、检测框、置信度、事件类型与人脸状态。

### 3.2 API 与状态机

- `POST /api/events/{id}/thumb/retry`：空体或 `{}` 默认锚点模式；仅接受单事件显式 `{"mode":"representative"}`；拒绝未知字段/超大体/批处理参数（400）；响应扩展 `mode/source_capability/source_reason/thumb_source_type/frame_time_quality/thumb_representative` 与 `source_coverage`（含 `clip_state/clip_time_verified/clip_playable/clip_anchor_ms/clip_actual_from_ms/clip_actual_to_ms/representative_available/anchor_ms`）。
- 状态码：202 接受；200 已就绪/已 pending；400 参数；404 不存在；409（source_pending / clip_pending / representative_required / no_source / no_clip_source / repair_not_accepted）；429 限流（3s 冷却）；503 队列满或索引未知。
- 受控 CAS：仅当派生状态显示文件无效且持久化状态/attempt/path 匹配时才允许 ready→pending；健康 ready 不被覆盖；发布写库要求 `thumb_state='pending' AND thumb_attempt=?`。
- 收敛：任务 token=claim attempt；手动与自动路径不再双重递增；超时/取消使用独立 3s 收尾 ctx（`task_timeout` / `task_cancelled`）；启动把所有遗留 pending 置 `unavailable/orphaned_restart`；运行期每 15s 回收无主 pending（>45s，跳过活跃任务，`task_timeout`）；晚到任务不能覆盖新结果；失败仅清理自己的临时文件。
- 日志：记录事件/镜头/来源/模式/引擎/协议/校验结果/耗时/回退原因/终态，不记录图像、DB 路径、完整 stderr 或凭据。

### 3.3 取帧与校验

- 新 `internal/runtime/thumbframe.go`：安全路径（媒体根内、防符号链接逃逸、文件身份复核）、ffprobe 实际帧 PTS、ffmpeg 抽帧；原始锚点与短片锚点均用真实 PTS 选帧并换算墙钟时间；代表封面按 50%/25%/75%/10%/90% 顺序避开遮蔽帧取帧。
- 新 `internal/thumbverify`：协议 1；JPEG ≤16 MiB、≤4096×4096、≤1600 万像素、结果 ≤4 KiB、校验 2s 截止；Go 完整解码；Rust CLI 通过 stdin/stdout 窄接口调用，环境白名单、无 shell、超时/崩溃/缺失才回退 Go，Rust 判定无效不回退，Go/Rust 分歧阻断切换；统计与日志可审计。
- Rust：新 workspace `Cargo.toml`、`rust-toolchain.toml`（1.100.1）、`Cargo.lock`、`crates/kanjia-media-core`（库 + `verify-jpeg`/`version` CLI，依赖 `jpeg-decoder 0.3.2` 关闭默认特性，MIT OR Apache-2.0）、`THIRD-PARTY.md`、共享 fixtures `testdata/thumbverify/`（7 个合成文件）。
- 配置：`storage.thumb_verify_engine`（默认 `go`，可选 `go/rust/auto`）、`storage.media_core_bin`（默认 `/opt/kanjia/kanjia-media-core`）；`/api/settings`、`/api/system/info.thumb_verify` 暴露；`config.FFprobePath()` 派生。
- 存储：仅增量加列 `thumb_requested_mode`、`thumb_source_offset_ms`、`thumb_verify_engine`、`thumb_verify_ms`（旧行默认值安全）；事件序列化新增派生字段；旧版本可读回。

### 3.4 前端（原生 ES 模块，无打包器）

- 事件卡片：快照终态且可回补时显示“打开详情重新生成快照”；仅可生成代表封面时显示“打开详情生成代表封面”；卡片主状态仍是短片状态，不在列表直接提交任务。
- 事件详情：快照区独立显示 pending/ready/失败原因/冷却；锚点回补按钮 `#evThumbRetry`；代表封面按钮 `#evThumbRepresentative` + 说明文字；POST 后原地 pending → ready，不关闭/重建弹窗；短片 `<video>` 节点、播放位置、音频与焦点保持；失败展示可读原因并可再次尝试；代表封面成功在详情与卡片明确标注“代表封面（非触发时刻）”。
- 轮询 2.5s×20 有界，离开/关闭即停；无批量按钮、无自动回填；SSE 事件补齐派生字段（Store 可用时按单事件查询补齐，失败回退轻量派生）。
- 样式：新增 `.ev-snap-act` 区块（复用现有卡片/按钮变量），窄屏自动换行；无一级导航变化。

### 3.5 构建、CI、发布、文档

- `docker/Dockerfile` 与根 `Dockerfile`：新增 `rust:1.100.1-bookworm` 构建阶段编译 helper 并安装到 `/opt/kanjia/kanjia-media-core`；运行镜像不含 cargo/rustc/源码/target。
- `.github/workflows/ci.yml`：新增 Rust 作业（fmt/clippy/test/build + cargo metadata + cargo audit + 许可证检查）；docker 作业校验 helper 版本。
- `.github/workflows/release.yml`：新增 `rust-helper` 作业；镜像作业记录镜像内 helper 版本与 sha256；发布清单增加 `assets.rust_helper`、`identity.rust_helper_version/in_image_rust_helper`；发布 7 个资产（draft 数=7 后发布）。
- `scripts/check_rust_licenses.py`：许可证白名单 + `THIRD-PARTY.md` 一致性校验。
- 文档：`AGENTS.md` §1 增加 Rust 可选媒体/视觉核心条款；新增 `docs/architecture/rust-adoption.md` 长期路线；README、CHANGELOG、`docs/release-notes-v0.36.68.md`、`docs/ui-feature-map.md`、`NOTICES.md` 更新。

## 四、LAB 验证

| 门禁 | 结果 | 证据 |
|---|---|---|
| Go 全量（build/vet/test -p2 ./...） | BUILD_OK / VET_OK / TEST_RC=0 | `runs/r53/gate.log` |
| Go race（store/runtime/httpapi） | RACE_RC=0 | 同上 |
| Rust fmt / clippy -D warnings / test / build --release --locked | 通过（2 单元 + 7 fixtures 集成） | runs/r53 rust 日志 |
| Rust 许可证/依赖审计 | `rust licenses ok: 1 third-party package(s)`；cargo audit 通过 | CI rust 作业 |
| 真实媒体（ffmpeg 合成带时间块短片） | 原始锚点修复、可信短片锚点（PTS ±120ms、红色中心像素）、代表封面（frame_ms=0、偏移>0）、损坏 ready 文件修复、健康文件不变、短片哈希不变 | `internal/runtime/thumb_real_media_test.go`、`thumb_real_media_r53_test.go` |
| 共享 golden fixtures | Go/Rust 同语义（完整/3 字节头/截断/垃圾/超大尺寸/像素炸弹） | `internal/thumbverify/thumbverify_test.go`、`crates/kanjia-media-core/tests/fixtures.rs` |
| UI harness（mock API + 真实 Chrome） | 106/106 通过，页面错误 0 | `runs/r53/ui-harness.json` |
| Node 单元测试 | 97/97 通过 | `runs/r53/node-tests.log` |
| 静态检查 | check_js_syntax 27/0；check_js_imports 26 文件/161 导出/0；check_encoding 937/0；check_secrets 45 项无发现 | runs/r53 日志 |
| 镜像构建 | `docker/Dockerfile` 与根 `Dockerfile` 均可构建；容器内 helper 输出 `kanjia-media-core 0.1.0 protocol=1`；kanjiad v0.36.68-test | runs/r53 docker 日志 |
| 性能（fixture 11481 B，n=40，GOMAXPROCS=2，2 核 2G 容器） | Go 校验 p50 1.601ms / p95 2.923ms / max 2.947ms；Rust CLI p50 12.458ms / p95 15.219ms / max 19.477ms，冷启动 11.548ms，calls 41，fallbacks 0；auto p95 15.777ms；helper 765,208 B；峰值 RSS 8396 kB；CPU 328.267ms；阈值 Go+max(10%,100ms)=102.9ms，Rust 端到端 p95 15.219ms 达标 | `runs/r53/perf.json` |

## 五、发布与部署

- CI run `50757459801` 成功（rust/test/docker）；release run `50757466685` 成功；Release v0.36.68 于 2026-12-21T08:13:04Z 发布（非草稿，target main，7 个资产）：
  - `kanjia-image-v0.36.68.tar` 214,729,216 B，sha256 `cb111119635f7f14f74c7b6d5564aa8c153abe9aaf0398d428656771687f48e2`
  - `kanjia-media-core-linux-amd64` 765,208 B，sha256 `751a7d9ef28eeed9612943fd8ce481f7c3d961ca94c85fbc7cccdcfdf09c26f7`
  - `kanjiad-linux-amd64` 21,869,456 B，sha256 `96026fc2668e5a267f4ec569b99bca624a79d7db59c7a9c63517cbd55745b3d7`
  - `kanjia-image-v0.36.68.manifest.json` 833 B，sha256 `9172ef92…`
  - 以及两个 `.sha256` 文件（83 B / 96 B / 86 B）
- 部署前 guard：0 失败；备份 `kanjia-20261221-161643.db`（数据目录 backups/）；基线 `runs/r53/deploy-baseline.json`；上一镜像 v0.36.67（`18727b999f41…`）；磁盘剩余 852 GB。
- 部署：传输 tar 校验和一致；upload 39.4s；`docker load` 后镜像 `sha256:6e3c64d4…`；`docker compose up -d --no-build`；容器 healthy，restarts=0，started 2026-12-21T08:18:00Z；镜像内二进制与发布资产一致。

## 六、生产验收

### 6.1 截图

- BEFORE（v0.36.67，`8916db9`）：32/32 张，全部 `overflow_px=0`；覆盖 events（默认/失败/无源/可播详情）、overview、live、playback、cameras、settings、sync 的桌面/平板/手机 390/320 × 暗/亮。
- AFTER（v0.36.68，`9863e62`）：32/32 张，全部 `overflow_px=0`。
- 生产截图全部经过不透明遮蔽与文本/属性脱敏，随 `KANJIA-UI-ROUND-53-v0.36.68.zip` 交付；`flow-2716-*.png` 为未脱敏真实画面，仅保留在私有 `runs/`，未进入任何交付包。

### 6.2 状态机与 API（生产）

- 部署后 Go 兼容模式（`thumb_verify_engine=go`）复扫：23124 条事件；24 条旧短片记录全部变为 `source_capability=clip_representative`、`thumb_repair_reason=representative_required`、`thumb_representative_offered=true`（此前 v0.36.67 为 `thumb_repair_reason=no_source`，且重试 409）。
- 通过 `PUT /api/settings {"thumb_verify_engine":"rust"}` 切换：返回 `ok:true, restart_needed:true, changed{thumb_verify_engine:[go,rust]}`；容器按预期重启 1 次；重启后 `/api/system/info.thumb_verify` 显示 `engine=rust`、`helper_version="kanjia-media-core 0.1.0 protocol=1"`；`media_core_bin=/opt/kanjia/kanjia-media-core`；其余设置（record_mode ai_targets、event_clip_enabled true）保持不变。

### 6.3 事件 #2716 真实回补（代表封面 + Rust 实际调用）

- 请求前：`thumb_state=unavailable`、`thumb_error=source_frame_expired`、`clip_state=ready`、`raw_status=none`、`source_capability=clip_representative`、`thumb_representative_offered=true`。
- `POST /api/events/2716/thumb/retry`，body `{"mode":"representative"}` → **202**，`accepted=true`、`mode=representative`、`thumb_state=pending`、`attempt=1`、`requested_at_ms=1797841758881`。
- 页面：打开详情弹窗保持同一节点；先显示“快照生成中 / 请求已提交，正在从事件短片取帧… · 请求时间 16:29:18 · 第 1 次”；约 **2.8 秒**后原地替换为“快照可用（代表封面，非触发时刻）”，并显示说明“代表封面（非触发时刻）：从事件短片选取的一帧，不代表事件触发瞬间。”；短片 `<video>` 保持同一节点、未暂停，播放时间由 1.19s 前进到 4.30s；页面错误 0。
- 请求后：`thumb_state=ready`、`thumb_source=event_clip_representative`、`thumb_requested_mode=representative`、`thumb_source_offset_ms=2513`、`thumb_frame_ms=null`、`thumb_verify_engine=rust`、`thumb_verify_ms=40`、`frame_time_quality=representative_not_trigger_time`、`thumb_representative=true`；`clip_state=ready`、`raw_status=none` 保持不变。
- 系统信息：`thumb_verify` calls=1，rust_calls=1，go_calls=0，fallbacks=0，divergences=0，errors=0，rust_invalid=0，last_engine=rust。
- 结论：代表封面回补路径与 Rust 实际调用 **PROD_VERIFIED**；原始录像锚点回补、可信短片锚点回补、损坏 ready 文件修复的成功路径在生产无自然候选 → **PROD_NOT_RUN**（LAB_VERIFIED）。

### 6.4 部署后巡检

- 部署后 guard（`guard-post-final2.log`）：除 2 条 recent-target 覆盖窗口检查外全部 PASS：版本 v0.36.68（`9863e62`），镜像内二进制匹配发布资产，摄像头/人物/人脸/标签数量不变，3 个录制镜头 PASS_IDLE，短片队列 pending=1/total=21951，hard 失败 0 / recoverable 395，短片存储 24h 1247.1 MB / total 9089.0 MB，文件核对 21951/21951 无缺失，管线 6 镜头 279134 帧无停滞，无新增 ERROR。
- 2 条 FAIL（lens camera-2/lens-1 与 lens-2）：guard 用 `[first_seen-pre, last_confirm+post]` 检查覆盖，而录制器实际从 confirm 时刻起录，缺口 =(confirm-first_seen)+pre；证据事件 #23148（缺口 22.8s）、#23145（6.6s）、#23137（10.0s）、#23124（0.9s）。与 R53 改动无关（未触碰录制/AI 目标时序），登记为 **KJ-R53-006**（OPEN/OBSERVING），待下一轮对齐 guard 与录制策略。

### 6.5 性能

| 模式 | p50 | p95 | max | 备注 |
|---|---|---|---|---|
| Go 完整解码 | 1.601 ms | 2.923 ms | 2.947 ms | 基准 |
| Rust CLI（每请求 1 子进程） | 12.458 ms | 15.219 ms | 19.477 ms | 冷启动 11.548 ms，41 次调用 0 回退 |
| auto | 14.108 ms | 15.777 ms | 16.631 ms | 端到端阈值 102.9 ms 内 |

Rust 比 Go 慢约 5 倍，但满足低频单事件路径与“不慢于 Go+max(10%,100ms)”的门槛；默认配置为 Go，生产经显式设置启用 Rust，可随时切回 Go 或回滚镜像。

## 七、清理

- 云端：清理前 24 个 artifact / 2,433,345,714 B → 删除 11 个（Round 52 的 6 个 run：50710865293、50710869617、50718559617、50719435633、50720186400、50722857426）/ 1,103,821,770 B，失败 0 → 清理后 13 个 / 1,329,523,944 B（保留 R53 两个 run 与受保护的历史 run）。
- 生产：删除旧镜像 `kanjia:v0.36.66`（5625f89864aa…）与 `/tmp/kanjia-image-v0.36.68.tar`（214,729,216 B）；保留运行中的 v0.36.68 与回滚镜像 v0.36.67；磁盘剩余 852 GB（932G/76G used/9%）。
- 本地：删除 256,587,262 B：上一轮 `docs/audits/round-52`（9,766,396 B，git rm + rmtree）、`runs/r52`（389,548 B）、本轮 `runs/r53/release68`（237,364,978 B）、`shots-before`（3,145,195 B）、`shots-after`（3,149,431 B）、`lab`（2,725,971 B）、`review`（45,743 B）；保留 `runs/r53` 的脚本/日志/探针 JSON 与 3 张未脱敏 `flow-2716-*.png`（私有、gitignored、不进入任何交付包），详见 `runs/r53/cleanup-manifest.json`。`docs/audits/` 仅保留 round-53（7 个文件）、README、MEDIA-PIPELINE-BASELINE。

## 八、未完成 / NOT_RUN

- 生产“原始录像锚点回补”与“可信短片锚点回补”的成功路径：**PROD_NOT_RUN**（生产 24 条旧短片记录无元数据、无原始录像覆盖，只能走代表封面；LAB 已验证）。
- 生产损坏 ready 文件修复、生产健康 ready 幂等回归：LAB/Go 测试已验证，生产无自然样本 → NOT_RUN。
- 生产 Go 回退路径（helper 缺失/崩溃/超时）：LAB/Go 测试已验证，生产未触发 → NOT_RUN。
- 生产卡片原地刷新：事件 #2716 不在当前列表窗口 → 由 LAB UI harness 验证，生产 NOT_RUN。
- Safari/Firefox、非 linux/amd64 架构、真实多样化 JPEG 压测、批量/历史回填（明确禁止）→ NOT_RUN / 不做。
- 定时 integration run 50722857426 在 `c622387` 失败（page smoke every route renders），非本轮引入，未在本轮修复；记录于 GITHUB-REVIEW-ROUND-53.md。
- KJ-R53-006（guard recent-target 覆盖窗口与录制策略不一致）：已登记，未在本轮修复。

## 九、下一轮建议（单一主焦点）

下一轮优先处理 **KJ-R53-006**：让 AI 目标录制从 `first_seen_ms - pre` 起录，或让 deploy_guard 的覆盖窗口与录制器实际策略（confirm 起录）一致，并给出可重复的回归证据；顺带评估 Phase 1 的 motion/AI 事件质量基线（结合 395 条 recoverable 短片与误报样本），作为 Rust 视觉核心下一步的准入依据。

## 十、证据索引

- `AUDIT-ROUND-53.md`：统一登记册（KJ-R53-001..006 + 历史条目 + R52 结论修正）
- `GITHUB-REVIEW-ROUND-53.md`：GitHub 基线/发布/差异/CI 证据
- `UI-UX-ROUND-53.md`：UI 截图与交互验收
- `ui-event-snapshot-source-round-53.json`：机器可读证据（基线、分层扫描、API、Rust、性能、截图索引、清理、NOT_RUN）
- `KANJIA-UI-ROUND-53-v0.36.68.zip`：生产 BEFORE/AFTER 脱敏截图 + LAB + 索引 + SHA256SUMS
- `CODE-REVIEW-PACK-ROUND-53.zip`：固定提交源码快照（含 Rust crate/fixtures）、差异、manifest、SHA256
