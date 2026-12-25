# 审计登记册 — Round 70

- 生成时间：2026-12-25（Asia/Shanghai）
- 产品版本：v0.37.0（产品 commit `8e9336bb1d4e72bbd573733017fdd1f134d5a3f0`；tag `v0.37.0` → `e2874e24…`）；基线 v0.36.94（`eb85c31d…`）
- 说明：沿用 R53–R69 历史登记册；本轮只把有代码/测试/运行证据的条目升级为 FIXED；未验证的写 NOT_RUN / NOT_PROD_VERIFIED / PARTIAL。新增 KJ-R70-001..013（含观察类 OBSERVATION 与 NOT_RUN）。
- 证据：`ui-redesign-design-system-round-70.json`（脱敏后 20,840 B）

## 一、历史问题状态（沿用并更新）

| ID | 标题 | 状态 | 本轮说明 |
| --- | --- | --- | --- |
| KJ-R53-006 | AI_TARGET 录像前录/覆盖缺口 | FIXED_CODE（R65-004 根因） | 沿用 |
| KJ-R54-001..006 | R54 发现 | FIXED | 沿用 |
| KJ-R55-001..006 / KJ-R56-001..005 / KJ-R57-001..005 | R55–R57 发现 | FIXED | 沿用 |
| KJ-R58-005 | 原始录像状态入口 | FIXED（R64-007）+ R65-008 增强 | 沿用 |
| KJ-R58-006 | 证据窗口 | FIXED_PARTIAL | 沿用 |
| KJ-R59-001..007 | R59 发现 | 已修/部分修 | 沿用 |
| KJ-R60-001 | 自动封面不可见 | PARTIAL_PROD_EVIDENCE | 沿用 |
| KJ-R60-002..004 | 容量安全/证据/删除 | R61/R63/R64 + R65 生命周期门 | 沿用 |
| KJ-R60-005 / 006 | Rust 采用/UI 覆盖 | FIXED_PARTIAL | 沿用 |
| KJ-R61-001..004 | 自动封面延迟/采样/标签/任务生命周期 | 修 001/002/003；004 PARTIAL | 沿用 |
| KJ-R61-005 | R61 报告错误 | PARTIAL_PROD_EVIDENCE | 沿用 |
| KJ-R61-006 | UI ZIP 缺页 | FIXED | 沿用；R70 ZIP 240 PNG，覆盖 4 视口 × dark/light + BEFORE/交互/配对 |
| KJ-R62-001 | 自动封面 2.5s 延迟 | FIXED（代码）+ PARTIAL（自然样本） | 沿用 |
| KJ-R62-002 / 003 | 候选 PTS / Rust 采用 | FIXED / FIXED+PROD_VERIFIED | 沿用 |
| KJ-R62-004 | 封面 job 目录/TTL/并发 | PARTIAL | 沿用 |
| KJ-R62-005 | 删除保护/竞争/unlink 不可恢复 | FIXED（R63/R64）+ R65 门 | 沿用 |
| KJ-R62-006 | 镜像/备份/临时 tar/日志无界 | FIXED + PROD_VERIFIED | 本轮生产删 `/tmp/kanjia-image-v0.37.0.tar`（215,126,528 B）与 `kanjia:v0.36.93`；本机删 release tar、verify 二进制、verify/shots 与 `__pycache__` |
| KJ-R62-007 | housekeeping backup tag 校验 | FIXED | 沿用 |
| KJ-R62-008 | 设置维护卡过期/缺失 | FIXED（R64）+ R65 | 沿用 |
| KJ-R62-009 | 自动封面自然样本 0 | OBSERVING | 沿用 |
| KJ-R62-010 / 011 / 012 | UI harness / LAB 自动封面 / 云端 integration | FIXED | 沿用 |
| KJ-R64-001 | 删除 intent/quarantine/indexed 状态机 | FIXED（代码/测试） | 沿用 |
| KJ-R64-002 | 镜像 ID/恢复点/6GiB | FIXED（代码/测试） | 沿用 |
| KJ-R64-003 | apply 快照/锁/verify | FIXED（代码/测试） | 沿用 |
| KJ-R64-004 | runtime 恢复/卷身份/写屏障 | FIXED（代码/测试） | 沿用 |
| KJ-R64-005 | 同帧触发封面证据 | FIXED（代码/LAB） | 沿用 |
| KJ-R64-006 | 候选采样/统一决策 | FIXED（代码/测试） | 沿用 |
| KJ-R64-007 | raw 顶层字段/文案 | FIXED | 沿用 |
| KJ-R64-008 | write_summary/Go 字段/settings | FIXED | 沿用 |
| KJ-R64-009 | integration E2E | FIXED | 沿用 |
| KJ-R64-010 | 生产双摄像头离线 ~92 分钟 | CLOSED（根因：网络/路由器） | 沿用 |
| KJ-R65-001 | 删除 restore/unlink 未在同一 gate 再确认 | FIXED_CODE | 沿用 |
| KJ-R65-002 | 正常删除缺可信 roots/身份；恢复丢元数据 | FIXED_CODE | 沿用 |
| KJ-R65-003 | 离线/断流/策略闲置无法区分 | FIXED_CODE + FIXED_LAB；PROD 待观察 | 沿用 |
| KJ-R65-004 | AI_TARGET 前录漏录 | FIXED_CODE | 沿用 |
| KJ-R65-005 | trigger 证据与当前封面分离 | FIXED_CODE + PARTIAL | 沿用 |
| KJ-R65-006 | housekeeping 逻辑删除字节冒充物理释放 | FIXED_CODE | 沿用 |
| KJ-R65-007 | 备份 valid 不等于 restore-ready | FIXED_CODE | 沿用；本轮部署前 guard 备份 `bk-20261225-224246-v0.36.94` restore_ready，age_ms=2,757，窗口 1,800,000 |
| KJ-R65-008 | 原始录像状态/cohort/PTS/证据契约 | FIXED_CODE + LAB PASS | 沿用 |
| KJ-R65-009 | 生产 `record_mode=ai_targets` 下段间空隙多数为策略闲置 | OBSERVED / 待所有者确认 | 沿用；本轮未改录制策略 |
| KJ-R65-010 | LAB 断源后重连到流恢复需 ~60s | OBSERVING | 沿用 |
| KJ-R65-011 | 客户端取消请求时 `/api/persons` 返回 500 并打 ERROR | FIXED（d604062，v0.36.94） | 沿用；本轮部署后 13 分钟 ERROR 0 |
| KJ-R65-012 | 事件刚创建时 raw 快照 none，段闭合后 partial | FIXED（aa0704e，v0.36.94） | 沿用 |
| KJ-R65-013 | 事件详情「当前封面」图片 320px 溢出 2px | FIXED（v0.36.89） | 沿用；本轮 320px AFTER overflow 0 |
| KJ-R66-001 | 回放页头引用不存在的 `#wsHeadDay` | FIXED（e6e11ea） | 沿用 |
| KJ-R66-002 | 单镜头预览区高度塌陷 | FIXED（e6e11ea） | 沿用 |
| KJ-R66-003 | CI race：`recording_days_test.go` 写全局 `time.Local` | FIXED（46961fe） | 沿用；本轮 CI 全 success |
| KJ-R66-004 | `/api/recordings/days` 的 `limit` 越界是夹紧不是 400 | DOCUMENTED | 沿用 |
| KJ-R66-005 | `segment_count` 是与本地自然日有重叠的段数 | DOCUMENTED | 沿用 |
| KJ-R66-006 | 旧回放页日期条连续自然日/可选未来/无段数 | FIXED（v0.36.90） | 沿用 |
| KJ-R66-007 | 回放 UI 验收未接入 integration | FIXED（R67 7e3acc0） | 沿用 |
| KJ-R67-001 | `days` 单独传 lens 返回 scope=lenses | FIXED（4361dbf） | 沿用 |
| KJ-R67-002 | `days` 逐日 SQL 放大 | FIXED（4361dbf） | 沿用 |
| KJ-R67-003 | 回放 UI/事件跳转验收未接入 integration | FIXED（7e3acc0 + bcf6c96） | 沿用 |
| KJ-R67-004 | 前录跳转后事件上下文丢失 | FIXED（6623694） | 沿用 |
| KJ-R67-005 | 镜头名双重编码乱码 | FIXED（36e0212） | 沿用 |
| KJ-R67-006 | 浅色主题 pane 标题对比度 1.03；日期 API 失败清空日期条 | FIXED（8bad10e） | 沿用；本轮浅色主题 108 张 AFTER 复验 |
| KJ-R67-007 | 生产偶发 `GET /api/events/{id}` 404 | OBSERVING（根因未定位） | 沿用；开工前基线 17 条诊断（15 条 `visible_read=false visible_write=true`、2 条 `visible_read=false visible_write=false`，05:48:52Z–05:55:12Z），部署后 13 分钟无新 404；本轮未复现 |
| KJ-R67-008 | 回放游标晚于最后一段时显示「该镜头当天没有录像」 | FIXED（v0.36.92；v0.36.93 时间带秒） | 沿用；本轮回放页重写，交互验收通过 |
| KJ-R67-009 | LAB ai_targets 下 events 实验 3 项失败 | 配置性，非产品缺陷 | 沿用 |
| KJ-R67-010 | 无 HEVC 解码器浏览器显示「读取失败」 | FIXED（v0.36.92）+ LAB 验证 / 生产 NOT_PROD_VERIFIED | 沿用 |
| KJ-R68-001 | 事件详情 404 无诊断/无重试 | FIXED（v0.36.92 5b8ae04/16c4bc9）+ OBSERVING | 沿用 |
| KJ-R68-002 | 回放 live tail 显示「该镜头当天没有录像」，无回到最后一段/刷新 | FIXED（v0.36.92/93） | 沿用 |
| KJ-R68-003 | HEVC pane 显示「读取失败」；直接打开回放页默认画质变 0 | FIXED（v0.36.92） | 沿用 |
| KJ-R68-004 | 部署后 1 条 ERROR：`GET /api/persons` 500（即 KJ-R65-011） | FIXED（d604062） | 沿用 |
| KJ-R68-005 | live tail 时段 HH:MM 显示成同分钟段不可读 | FIXED（v0.36.93 e499b0a） | 沿用 |
| KJ-R68-006 | live tail 验收脚本竞态 | 测试脚本缺陷 / 已修（aafc22b） | 沿用 |
| KJ-R68-007 | event_detail_retry_accept 把列表轮询计进详情请求数 | 测试脚本缺陷 / 已修（09dd8a3 + 5dbea7c） | 沿用 |
| KJ-R68-008 | 生产偶发事件详情 404 本轮未复现 | OBSERVING | 沿用；本轮仍未复现 |
| KJ-R68-009 | 生产告警评估读到过期的段结尾（21 条 WARN） | OBSERVING（P3，生产确认）[存疑] | 沿用；本轮 13 分钟观测未见同类告警 |
| KJ-R69-001 | 回放尾部把历史日也写成「正在等待新录像」；跨午夜段使历史尾部不可达 | FIXED（v0.36.94） | 沿用；本轮回放页重写保留按日尾部语义（verify 192 页 + 交互通过） |
| KJ-R69-002 | 「刷新新段」无单飞/无结果反馈；隐藏页仍轮询 | FIXED（v0.36.94） | 沿用 |
| KJ-R69-003 | 事件详情 404 诊断跨语句/无采样上限 | FIXED（v0.36.94） | 沿用；开工前诊断字段 `visible_read/visible_write/write_checked/read_tx` 可见 |
| KJ-R69-004 | 客户端取消 `GET /api/persons` 返回 500 并打 ERROR | FIXED（v0.36.94） | 沿用 |
| KJ-R69-005 | 审计证据/截图含内网地址、媒体 token、镜头 ID | FIXED（脱敏脚本） | 本轮证据 JSON `redact_evidence.py check` leaks {}；ZIP 构建扫描 0 泄漏 |
| KJ-R69-006 | 非录像策略镜头仍反复拨号重连，cs2 中继失败刷 WARN | OBSERVING（P2，生产确认） | 沿用；开工前 5 个 attempt 各 127 条（5.2 h）、部署后 13 分钟同类 WARN；未改连接策略（需所有者确认） |
| KJ-R69-007 | README / CHANGELOG / Release 正文未覆盖本轮变更 | FIXED（dca1611） | 沿用；本轮 README/CHANGELOG/release notes/feature map 更新（e2874e2 + 3c1fda2） |
| KJ-R69-008 | 事件详情「原始录像」状态在写入中/未知/终态之间跳变 | FIXED（v0.36.94）；自然样本 NOT_RUN | 沿用；本轮事件详情改为抽屉 3 Tab（总览/封面/诊断），verify 通过 |
| KJ-R69-009 | HEVC 能力判定为二态、整页共享 720p 转码开关 | FIXED（v0.36.94）；生产 `unsupported` 态 NOT_PROD_VERIFIED | 沿用 |

## 二、本轮新发现与修复（KJ-R70）

| ID | 标题 | 严重度 / 证据等级 | 根因与修复 | 验收 |
| --- | --- | --- | --- | --- |
| KJ-R70-001 | 设置 → 账号与安全「修改密码」始终失败（400） | P1 / 源码 + 复现确认 | 前端发 `{old_password,new_password}`，`internal/httpapi/handlers_auth.go:38-39` 的 `passwordReq` 期望 `{old,new}`；改为发 `{old,new}`（`assets/js/views/settings/account.js:63`） | verify `password_change` → 200 `{ok:true}` + toast「密码已更新」；生产交互与 AFTER 通过 |
| KJ-R70-002 | 添加设备 ONVIF 口令框明文显示 | P1 / 源码 + 复现确认 | `views/cameras.js` 的 `#fOnvifPass` 写成 `type="pass"`（非法类型回退为 `type="text"`）；改为 `type="password" autocomplete="new-password"`（`cameras.js:1031`） | verify `onvif_pass_type=password`、`onvif_pass_autocomplete=new-password` |
| KJ-R70-003 | 设置 → 录像与存储「短片占用」`#sClipInv` 永远停在「正在核实…」 | P2 / 源码 + 复现确认 | 元素在 `rec` 分区渲染，但异步拉取 `/api/maintenance/clips/inventory` 的逻辑写在 `renderMaint`；移到 `rec` 渲染后拉取（`views/settings/storage.js:609`） | verify `settings_rec_clip_inv` =「已核实短片占用 0 B（0 个（仍有 1 条未核实））」 |
| KJ-R70-004 | 设置页 4 个分区在 390/320 双主题出现 4 px 横向溢出 | P2 / 负向审计 + 复现确认 | `.sw input` 宽 38 px 被 `.field input{width:100%}` 覆盖成 2 px，开关越界 4 px；`assets/css/components.css:211` 加 `.field .sw input, .set-field .sw input { width: 38px; }` | `verify_ui.py` 首次 16 failures → 修复后 `pass=true, failures=[]`；`rootcause-switch.json` 14 例（修复前 8 例 doc=4 → 修复后 0）；`fix-check.json` 60 行 bad 0；生产 AFTER overflow 0 |
| KJ-R70-005 | 旧 `app.css` 引用 6 个未定义 CSS 变量；浅色主题密度直方图/概览柱状图/时间轴不重绘 | P2/P3 / 源码 + 验收 | `app.css` 引用 `--fg-dim`、`--bg-soft`、`--muted`、`--surface-1`、`--bad`、`--border`（均未定义，`tokens.css` 对应 `--dim`、`--surface-2`、`--faint`、`--surface`、`--danger`、`--line`）；canvas 未订阅主题变化。重构为 8 模块样式（`tokens.css` 唯一原始色值来源）、`theme.js:41` 广播 `kanjia:themechange`、`util.js:113` 失效 palette 缓存、各 canvas 视图监听重绘；新增 `scripts/check_frontend_assets.py` 扫描未定义变量/色值 | `check_frontend_assets` PASS（179 tokens / 9 stylesheets）；verify `theme_toggle` → `chart_changed=true, chart_restored=true`，`density_canvas_changed=true`；AFTER dark/light 108 张 |
| KJ-R70-006 | 相机页对非录像/离线镜头请求 `/api/preview` 返回 503，显示破图 | P2 / 生产 BEFORE 确认 | 3 路 `policy_idle / record_off` 镜头仍被请求预览（BEFORE 4 视口 ×3 = 12 次 503、12 条 console error）；改为按相机/镜头状态显示占位文案，不再请求会 503 的预览（`views/cameras.js` 状态门控） | AFTER console 0 / failed request 0；verify 192 页 `brokenImgsCount=0`；BEFORE `cameras` 3 broken imgs 不再出现 |
| KJ-R70-007 | 移动端部分触控目标低于指南 44×44 px | P3 / 验收测量 | 移动端 `.btn.sm` 28–32 px 高、`.sw` 开关 38×22 px（`docs/ui-ux-guidelines.md:99` 要求 ≥44×44）；`verify_ui.py` 的 `smallTargets` 在 390 视口 71 个、320 视口 73 个（多为受控小控件、品牌链接） | OPEN / DEFERRED：本轮不在 192 页审计判失败项内；下轮评估用触控区扩展达到 44 px（不改视觉尺寸） |
| KJ-R70-008 | 回放导出抽屉「跨度」与「有效时长」口径不一致 | P3 / 交互验收 | 导出 plan 文本「有效时长 10:00 跨度 20:44:27–20:49:27」：跨度取请求窗口、有效时长按整段对齐，未说明差异 | OPEN / DEFERRED：登记文案澄清（次要发现） |
| KJ-R70-009 | 新增 `scripts/check_frontend_assets.py` 未接入 gate / CI | P3 / 源码 | 脚本只在本地运行；`scripts/gate.sh` 与 `.github/workflows/ci.yml` 只跑 `check_encoding` / `check_js_syntax` / `check_js_imports` | OPEN：下轮接入 `gate.sh` 与 `ci.yml` |
| KJ-R70-010 | 计划内自重启落在 AFTER 采集窗口 | OBSERVATION（非缺陷） | 2026-12-25T15:14:06Z 小米 token 刷新后应用自打印 `restarting to apply changes reason="scheduled refresh"`；`docker inspect` exit=0、oom=false、restarts=1、started 15:14:07.49Z，HTTP ~1.5 s 恢复；首轮 9 条 `ERR_EMPTY_RESPONSE`、13 张 mobile-dark 已重采 | 非缺陷；建议采集避开 scheduled refresh 窗口或记录（下轮） |
| KJ-R70-011 | Release 独立二进制与镜像内二进制差 192 B | OBSERVATION / 生产确认 | Release `kanjiad-linux-amd64` 22,768,368 B `daa3fb6b…` vs 容器内 `/opt/kanjia/kanjiad` 22,768,176 B `3f24b9fe…`（差 192 B）；manifest 的 `in_image_binary=3f24b9fe…` 与生产一致，版本行 `kanjia v0.37.0 (e2874e2) linux/amd64 go1.26.12` 与 Rust helper `da464fcb…` 完全一致 | 记录为观察，不影响运行（`size_diff_le_200=true`）；核对以 manifest 的 in-image sha 为准 |
| KJ-R70-012 | CSP 仍为 Report-Only；内联主题预初始化触发 report-only 报告 | OBSERVATION | `internal/httpapi/middleware.go:189` 发 `Content-Security-Policy-Report-Only`（`security_headers_test.go` 断言不强制）；`index.html` / `share.html` 内联主题预初始化脚本会触发 report-only 报告（console.info，非错误） | 沿用现状；如要强制需 nonce/hash（下轮评估），不把 report-only 当失败 |
| KJ-R70-013 | `share.html` 未采集生产截图 | NOT_RUN | 唯一看板 token 哈希不可取回，本轮未改业务状态、不为截图改分享 token；`share.html` 已做双主题预初始化与主题切换（源码 + LAB `share` 页 192 页审计通过） | NOT_RUN：需所有者提供新看板 token 或允许只读采集 |

## 三、本轮验证证据摘要

- **生产验收**（v0.37.0，镜像 `sha256:c6022e7f…2fe0`，首次 started 2026-12-25T14:43:55Z，当前 started 15:14:07Z，restarts=1）：AFTER 108/108 ok（`overflow 0 / console 0 / pageerror 0 / http 0`，15:11:03Z–15:15:56Z）；交互 28/28（15:21:36Z–15:24:44Z）；`deploy_guard` pre / post 各 0 failures；部署后 13 分钟观测（14:56:47Z）ERROR 0、panic 0、health ok、新段 16.51 s ffprobe ok、retention 删除 4 段已解释、关键 API 200。
- **BEFORE 基线**（v0.36.94，10:54:04Z）：running 5.2 h，ERROR 0、panic 0、WARN 1,031（主体为 camera-4 `policy_idle` 重连 5×127 条）；17 条事件 404 诊断（15 条 `visible_read=false visible_write=true`、2 条 `visible_write=false`）；`size-wal` 93,561,112 B；SQLite `quick_check=ok`；相机页 3 路非录像镜头 `/api/preview` 503（12 failed request / 12 console error）。
- **本地静态门禁**：`check_js_syntax` PASS 32 files 0 problems；`check_encoding` PASS 1,036 files 0 problems；`check_frontend_assets` PASS 179 tokens / 9 stylesheets；`check_js_imports` PASS 31 files / 207 exports 0 problems；`check_secrets` PASS 1,067 items no findings；Go build/vet/test PASS（docker `golang:1.26-bookworm`，`internal/web` ok、`internal/httpapi` ok 39.533 s）。
- **页面与交互审计（`runs/r70/verify/results.json`）**：8 矩阵（dark/light × 4 视口）× 24 页 = 192/192 通过、overflow 非零 0；每矩阵 4 个重定向（ops/sync）通过；交互 desktop 23 项 + mobile 390 13 项 + mobile 320 13 项全通过。
- **负向审计与复验**：首轮 16 failures 全为 4 px 溢出 → 修复 `components.css:211` → `reverify` `pass=true, failures=[]`；`rootcause-switch.json` 14 例（修复前 8 例 doc=4 → 修复后 0）；`fix-check.json` 60 行 `doc/body=0`。
- **CI / Release**：CI `51799703763`（e2874e2）success；Release `51800824102` success（7 资产，publishedAt 14:40:38Z）；CI `51801948923`（3c1fda2）success；docs CI `51808983409` success；Integration **NOT RUN**。
- **生产 WARN 归因**（部署后 13 分钟）：既有离线相机 `27cb7f85…` 的 `cs2: no cloud relay servers returned` / `no frames since connect`（与部署前一致，KJ-R69-006）+ 2 条 `decode: dropped concealment frames count=1`；无新类型。
- **未运行 / 未验证**：Safari / Firefox 与真实移动设备；屏幕阅读器/触摸手势；`share.html` 生产截图；integration 工作流；CSP 强制模式；HEVC `unsupported` 态（NOT_PROD_VERIFIED，沿用）。

## 四、清理与资源

- 本机：`runs/r70` 444 文件 / 290,663,319 B → 321 文件 / 45,458,950 B；删除 `runs/r70/release/kanjia-image-v0.37.0.tar`（215,126,528 B）、`runs/r70/verify/kanjiad-linux`（22,768,368 B）、`runs/r70/verify/shots/`、`runs/r70/verify/__pycache__`、`runs/r70/after/__pycache__`；保留证据 JSON/log、脚本、BEFORE/AFTER 采集目录与截图 ZIP；C: 剩余 512.1 GB。本机 Docker 无本轮遗留容器/镜像（历史资源 `kanjia:r53root` / `kanjia:r53test` / `fundana:*` 等未动）。
- 生产：清理前 `docker images` 13 (4 active) 14.63 GB、`docker system df` Images 13 / Containers 4 (1 active) / Volumes 2 / Build Cache 875 10.19 GB；删除 `/tmp/kanjia-image-v0.37.0.tar`（215,126,528 B）与 `kanjia:v0.36.93`（`5f382f8b8396`，568 MB；gate：运行中 `kanjia:v0.37.0`、回滚 `kanjia:v0.36.94` 均在）；清理后 Images 12 (4 active) 14.13 GB、Containers 4 (1 active)、Volumes 2、Build Cache 875 10.19 GB、`/vol5` 已用 9%；保留运行中 `kanjia:v0.37.0` 与回滚 `kanjia:v0.36.94`；未动 frigate / go2rtc / chromium 退出容器与数据卷；未用 `docker system prune -a` / `docker volume prune`。
- 回滚版本：v0.36.94（镜像 `68a68986531b`）；`kanjia:v0.36.93` 已删除。
- 审计目录：`docs/audits/round-70/` 5 个入库文件 + 1 个 gitignored 截图 ZIP（共 6 个，≤10）；`docs/audits/round-69/` 已从工作区移除（历史在 git）。
