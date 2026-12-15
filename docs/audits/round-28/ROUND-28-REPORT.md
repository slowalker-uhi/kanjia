# Round 28 主报告 · v0.36.35

时间：2026-12-15（Asia/Shanghai）　版本：`v0.36.35`　提交：`7a54ef3`
仓库：`slowalker-uhi/kanjia`　生产：单机 compose，容器 `kanjia`
接管基线：Round 27 外部复审 v0.36.32 / `a6c24f5`；本轮接手旧会话的中断现场并完成剩余交付。

---

## 一、结论

1. **帧计数在同锁快照下守恒**：`b908aff` 把 offers/frames/skipped/infer_start/ok/fail 放进同一把锁，新增 `processing` 与 `in_flight` 两个瞬时量；`/api/ai/status` 的三条恒等式在每次快照里成立，`conservation[]` 直接指出断掉的那一条。R27 的 `frames 161 > offers 160`、`infer_ok 34 > infer_start 33` 是撕裂读，已不复现：本轮 LAB 两组 80 s 窗口与生产三路快照全部 `balanced=true`。
2. **同一次停留只写一个事件**：`b908aff` 让 `extendOpen` 在同一匿名轨迹跨过合并窗时仍并入原事件（仍受 120 s 最大跨度限制）；无轨迹号时保持旧时间规则。R27 B 组同一静止段写出两个事件（23/25）的根因已修，由 `TestOpenRowIsExtendedOnlyByItsOwnObjects` 覆盖。
3. **真实动态视频 A/B 是负结果**：用许可素材（CC BY-SA 4.0 板球片段）在 LAB 做 80 s × 两臂对照，连续运动使运动门控 0 次跳过，补检在两臂都没有触发，两组计数与事件完全一致（各 1 条人形事件、3 条运动事件）。**补检只在门控真的跳过帧时才有机会起作用**；本片段没有覆盖到静止段，真实视频的「持续停留不重复」仍待下一轮用含静止段的合法素材验证。默认 `ai.supplement_sec=0`、`ai.tiles=0` 不变。
4. **人脸资格语义显式化**：`95d5666` 给 `/api/faces/status` 增加 `faces_eligibility`（total / usable / legacy / incompatible / excluded / legacy_usable），旧字段保留；生产实测 `total 15 / usable 15 / legacy 14 / incompatible 0 / excluded 0 / legacy_usable true`，与页面「15/15 参与匹配、14 张旧特征未确认来源」一致。没有确认模型、重算、迁移或删除任何样本；准确率 NOT_RUN。
5. **发布门禁改为「同一镜像先烟测、再一次性发布五资产」**：`5f66298` 让 release 的 `image` job 用 BuildKit 导出归档后**载入同一归档**、在全新容器上完成首次改密并跑七路由页面烟测；`publish` job 依赖两个 job，把五个资产传到草稿、核对数量后公开。`.33`/`.34` 因流水线自身缺陷被拦下（未发布）；`.35` 的 image job 烟测七路由全过（`export_seconds=71`，`image-running.txt` = `sha256:01793053…`），`publish` 步骤因 `gh release view` 读草稿返回 404 失败——旧会话按 release id 手工公开了草稿，`6fd0772` 已把发布改为按 id 查询并公开。`.35` Release 现为 5 资产。
6. **部署身份链闭合**：`.35` 的 tar（`sha256:5033a14b…` = Release 资产 digest）里的 `manifest.json` Config 摘要 `sha256:01991fbad184…` **等于生产容器 `.Image`**；镜像内 `/opt/kanjia/kanjiad` 的 `sha256:584e6f99…` 等于 Release manifest 的 `in_image_binary`；`-version` = `kanjia v0.36.35 (7a54ef3) linux/amd64 go1.26.12`。生产 `restarts=0`、health 200。
7. **近期回滚实测**：`.30` 归档 + 部署前备份在隔离容器（仅 `127.0.0.1:18782`，摄像头在副本里关闭）启动，health 200（660 ms），七路由页面烟测通过（相机页的 502/503 是关闭摄像头后的预期应答），库计数前后一致、无 schema 迁移。生产保留 `.35/.32/.30` 三个镜像，`.28` 长期归档与 114227 备份继续保留。
8. **覆盖与告警同窗对账**：`coverage-03632` 的 30 分钟窗口里三路录制镜头索引率 99.91 % / 83.64 % / 90.25 %，缺口全部为 0.08–0.12 s 的短洞或 `index_lag`（开放尾段，最长 294 s），未知 0；同窗 `/api/alerts?open=1` 的 2 条 `camera_offline` 对应 2 台 `online=false, running=true, stalled=true` 的非录像设备，与健康报表一致。
9. **CI 两笔旧账有根因**：`KJ-R27-004` 的 race 失败是 `TestReseedWithoutAKeyframeKeepsTheViewerWaiting` 里 `viewer_wait_ms` 毫秒截断导致读到 0（真实等待在 1 ms 内），测试改为先 sleep 5 ms，`go test -race -count=3 -run TestReseed ./internal/hub` 通过；`KJ-R27-005` 是 runner 上 `packages.microsoft.com` 的 26.04 源返回 403，两个 workflow 在 `apt-get update` 前移除该源（尚未有新的定时 integration 运行来复核）。
10. **清理可对账**：本机 `runs/` 1,707,531,754 → 740,556,906 B（删 967,548,371 B，之后新增 570,294 B 证据文件）；LAB 三个容器 + `kanjia:r28` 镜像 + `runs/lab` 130,571,067 B 已移除；生产 `/tmp` 本轮文件 58,930,336 B 已删（`du` 143 M → 87 M）；云端 113 个工件 12,503,442,754 B → 保留 6 个 430.9 MiB，删 107 个 12,051,590,922 B（0 错误）。

---

## 二、版本与身份

| 项 | 值 |
|---|---|
| 版本 / 提交 | `v0.36.35` / `7a54ef3` |
| Release | id 482528312，发布 `2026-12-15T01:18:10Z`，5 资产 |
| 二进制资产 | `kanjiad-linux-amd64` 21,028,304 B `sha256:12fe49a6…` |
| 镜像 tar | 216,737,280 B `sha256:5033a14b…`（GitHub digest 一致） |
| 镜像 manifest | 620 B，`run` = `slowalker-uhi/kanjia/49436242611`，`in_image_binary` = `584e6f99…`，`export_seconds=71` |
| runner 镜像 id | `sha256:01793053…`（烟测容器 `image-running.txt` 同值） |
| 生产容器 `.Image` | `sha256:01991fbad184037898ef186334821d373d13e0bd02fb25560ef3ba10fda87313` = tar 内 `manifest.json` 的 Config 摘要 |
| 镜像内二进制 | `584e6f99c27109561be4a680f568141a45fcc6684209a71b08989316e9a5aefb` |
| `-version` | `kanjia v0.36.35 (7a54ef3) linux/amd64 go1.26.12` |
| 部署 | 上传 tar → 远端 `sha256sum` 探针输出 `SHA=<64hex>`/`SIZE=` → 本机严格解析比较（失败即中止，未 `docker load`）→ `docker load` → 备份 `.env` → 改 `KANJIA_TAG` → `docker compose up -d --no-build` |
| 容器 | `kanjia` running，started `2026-12-15T01:20:29Z`，`restarts=0`，health 200 |
| 回滚镜像 | 生产保留 `v0.36.32`（`9ec314cb358f`）与 `v0.36.30`（`1468ddb4f77d`）；`.28` 为 Release 长期归档 |

`.35` 的 Release 运行（49436242611）的 publish 步骤是失败态，Release 由旧会话按 id 手工公开；发布逻辑已在 `6fd0772` 修好（按 release id 查草稿并 PATCH `draft=false`），尚未有新的 tag 运行来端到端验证。

---

## 三、本轮改动

| 提交 | 内容 | 验证 |
|---|---|---|
| `b908aff` | 帧账本同锁 + `processing`/`in_flight` + 三条恒等式；`extendOpen` 按匿名轨迹跨合并窗续写同一事件（≤120 s） | 单测 `TestTheCountersBalance`、`TestOpenRowIsExtendedOnlyByItsOwnObjects`；LAB A/B `balanced=true`；生产三路 `balanced=true` |
| `95d5666` | `faces_eligibility` 六桶 + 旧字段兼容 | `TestFaceEligibilityNamesTheBuckets`；生产 API 实测 |
| `5f66298` | release：同一镜像归档烟测 + 五资产草稿发布；`image.yml` 不再 tag 触发 | `.34`/`.35` image job 实测 |
| `4d432ed` | 烟测密码在同一 shell 步骤 `export` | `.34`/`.35` image job 通过首次改密 |
| `7a54ef3` | 下载镜像工件到工作区根（`dist/` 不再变成 `dist/dist/`）；文档版本 `.35` | `.35` publish 步骤找到了 `dist/` 下五文件 |
| `6fd0772` | 发布按 release id 查询/公开草稿 | 未运行（无新 tag）；逻辑见 `release.yml` |
| `6bba6f0` | `viewer_wait_ms` 测试先 sleep 5 ms；`ci.yml`/`integration.yml` 在 apt 前移除 Microsoft 源 | ci 49435814051 / 49436239180 / 49437030099 通过；integration 未重跑 |

---

## 四、检测 A/B（真实动态许可素材）

素材：`clip-1.webm`，Wikimedia Commons《Bohemians CC v Railway Taverners CC at Crouch End, London 042》，CC BY-SA 4.0，22,196,461 B `sha256:5bf941d2…`，1920×1080；LAB 合成源 1280×720 H.264 25 fps（`runs/lab`，镜头 `69b2d2b014f5fd77#1`）。模型与 R27 相同：`yolo11n.onnx` 10,930,182 B `sha256:634279b4…`，ONNX Runtime 1.32.0 CPU 2 线程，640×640，16 类。

| 指标（80 s 窗内差值） | A：`supplement_sec 0` | B：`supplement_sec 10` |
|---|---|---|
| `offers` / `frames` | 161 / 161 | 161 / 161 |
| `skipped_still` | 0 | 0 |
| `infer_start` / `infer_ok` / `infer_fail` | 161 / 161 / 0 | 161 / 161 / 0 |
| `floor_runs` / `floor_new` | 0 / 0 | 0 / 0 |
| 事件（窗内） | 4（1 人形 + 3 运动） | 4（1 人形 + 3 运动） |
| 人形事件 | id 6，−3.47…8.01 s，0.905 | id 11，−3.51…7.97 s，0.927 |
| 守恒（4 次快照） | 全 `balanced=true` | 全 `balanced=true` |

读法：连续运动场景下门控不跳帧，补检没有机会运行，两臂完全一致——**负结果**。B 组的 `floor_runs 1 / floor_new 3` 在窗口开始前的预热快照里，不属于测量窗。事件 API 行的 `track_ids` 为 `null`，所以「同一轨迹跨合并窗续写」只能由单测证明，真实视频里的静止段连续性未验证。逐场景 TP/FP/FN 需要独立标注，本轮 NOT_RUN。

---

## 五、发布与门禁

| 层 | 内容 | 结果 |
|---|---|---|
| CI | `go test ./...`、vet、build、race、前端 imports/语法、凭据/编码检查 | 49434024172 / 49435450057 / 49435814051 / 49436239180 / 49437030099 全绿（最后一次在 HEAD `6fd0772`） |
| 镜像门禁 | BuildKit 导出 → 载入 → 全新容器首次改密 → 七路由 `page_smoke.py` | `.35` image job 通过：七路由 anchor true、errors []、bad_responses []；`export_seconds=71` |
| 发布 | 五资产上传草稿 → 计数 5 → 公开 | `.33` 失败（`KeyError: KANJIA_SMOKE_PASS`）；`.34` 失败（`stat dist/kanjia-image-v0.36.34.tar` 不存在，工件落在 `dist/dist/`）；`.35` publish 步骤失败（草稿 `gh release view` 404），随后按 id 手工公开；修复提交 `6fd0772` |
| 部署 | 远端 SHA256 严格比较 → load → compose up | 通过；身份链见第二节 |
| 生产后验 | `/api/version`、`/api/system/info`、health | `v0.36.35/7a54ef3`，health 200，`restarts=0` |

---

## 六、录像状态、覆盖与告警

- 同窗（`same-window-alerts-redacted.json`，08:56:42 +0800）：5 设备 6 镜头，3 路配置录像且 `recording=true`（`waiting_keyframe=false`），3 路 `record=false`；2 台非录像设备 `online=false, running=true, stalled=true`（`hub: upstream produced no frames`），与 2 条未解决 `camera_offline` 告警一一对应；yard 有 1 次重连（`hub: upstream stalled`）但 2 个镜头都在写。概览/运维/相机三页对「未录像」与「离线」的说法本轮未发现新的不一致。
- 覆盖（`coverage-03632.json`，1800 s）：lens-1 99.91 %（缺口 1.657 s = 5 个 0.08–0.10 s 短洞 + 1.198 s `index_lag`）；lens-2 83.64 %（294.032 s `index_lag` + 4 个短洞）；lens-3 90.25 %（175.203 s `index_lag`）。未知 0，写入错误 0。`index_lag` 是未闭合尾段，不是已证实的视频丢失。
- 部署后巡检（10:14:48 +0800）：24 小时事件 679、段 9,316、录像总字节 123,664,464,586（`/api/recordings/stats`），`/api/system/info` 报 events 15,510、segments 9,316、cameras 5、lenses 6、users 1；AI `ready=true`、`tiles=0`、三路 `supplement_sec=0`、`floor_runs=0`；人脸 `model_fp_state=legacy`、`faces_usable=15`、`faces_quarantined=14`、`faces_legacy=14`、`faces_eligibility {total 15, usable 15, legacy 14, incompatible 0, excluded 0, legacy_usable true}`；磁盘 sda/sdb SMART `passed`，录像卷 1,000,047,902,720 B 已用 / 837,522,112,512 B 可用；`/vol5/1000` 148 G 已用 / 781 G 可用（16 %）；备份目录 65,240,608 B（5 个库副本，含本轮部署前新增的 `kanjia-20261215-091917.db` 13,336,576 B）。

---

## 七、回滚与恢复链

- **`.30` 近期回滚**（`restore-evidence-30.json`）：镜像 `kanjia:v0.36.30`（2f1133f）、副本库 `kanjia-20261214-164031.db`（13,168,640 B，从生产 backups 只读 `docker cp`），隔离容器仅绑定 `127.0.0.1:18782`，副本内关闭摄像头，未触碰生产卷；启动 rc 0，health 200（660 ms），登录 200，七路由烟测通过（相机页 502 PTZ ×2、503 preview ×3 为预期），库计数前后一致（events 14,905 / segments 9,336 / persons 3 / faces 15 / alerts 56 / cameras 5 / lenses 6），无 schema 迁移；日志仅一条预期的「存储卷身份变化，写入被阻止」。
- **`.28` 历史/灾备**：长期 Release 归档 + 114227 备份保持不动（R27 已验证隔离恢复），本轮未重复演练。
- 生产镜像 `.35/.32/.30` 与 5 个备份点全部保留；本轮未做备份轮转。

---

## 八、没做的事（NOT_RUN / 明确阻塞）

| 项 | 原因 | 下一步 |
|---|---|---|
| 六路真实并发 / 主辅码流原型 | 本轮优先级给了帧账本、事件连续、发布门禁与回滚；预算内没有启动传输原型 | 下一轮优先在云端做同源 WS fMP4 六路最小传输实验，或先做主辅流 adapter 的真实检测对照；生产不动 |
| 真实动态素材的静止段/多目标/遮挡 A/B 与 TP/FP/FN | 现有 3 段许可素材只有一段做了连续运动对照，且无独立标注 | 选取含静止段与多目标的许可片段并做匿名标注；逐场景统计 |
| 补检的资源测量（CPU/RSS、p50/p95、队列等待） | 本轮只做了计数与守恒 | 下轮在 LAB 以 3 路合成源补测 |
| 人脸识别准确率 | 无经同意的标注样本；不允许确认模型/重算/改阈值 | 保持 NOT_RUN |
| 隐藏标签页 30 s、冻结客户端、多用户租约 | 未做 | 单独时段在 LAB 用真实可见浏览器 |
| RTSP B/C/D 同步、Chrome 恢复、导出取消、共享转码、axe、9/16 宫格 | 历史 P3，排队 | 保持登记 |
| integration 定时任务重跑 | 修复提交后没有新的 schedule/手动运行 | 下次定时或手动触发后复核 `install ffmpeg` |
| 新的 tag 运行验证 `6fd0772` 的发布逻辑 | 本轮不再发新 tag | 下一轮发版时验证 |

---

## 九、复现路径

1. 帧账本/事件连续性单测：`go test ./internal/runtime`（`TestTheCountersBalance`、`TestOpenRowIsExtendedOnlyByItsOwnObjects`）。
2. LAB A/B：`py -3 runs/r28/gate_ab28.py --supplement 0|10 --seconds 80 --out runs/r28/gate-a.json`（需 LAB `kj-nvr`/`kj-rtsp` 与 `runs/lab`，素材与权重见 `evidence/clips-manifest.json`；权重可用 `runs/r28/stage_ai28.sh` 从生产容器只读拷贝）。
3. 生产只读探针：`py -3 runs/r28/probe_after.py`（写 `prod-after-03635.json`）。
4. 覆盖：`py -3 runs/r28/cover28.py` + 主机 `cover28_copy.sh`（`sqlite3.backup` → `cmd/kjcover`）。
5. 隔离回滚：`runs/r28/restore30_stage.sh` → `restore30_test.py`。
6. 截图：`py -3 runs/r28/run_shots28.py <base> runs/r28/ui-production-after`；打包 `py -3 runs/r28/build_zip28.py`（本轮最终包用 `patch_zip28.py` 修 README 措辞）。
7. 部署：`py -3 runs/r28/deploy_verify.py --tar <tar> --sha <sha> --tag v0.36.35`。
8. 清理：`runs/r28/cloud_cleanup28.py`、`runs/r28/prod_cleanup28.sh`。

交付包：`docs/audits/round-28/KANJIA-UI-ROUND-28-v0.36.35.zip`（与全部报告同一文件夹），21,696,249 B，`sha256:a6e438ff7ec1387e8fcaf43bddc55e16c6226aca9c8b91f6006a425a941761b0`，162 成员 / 159 行（53 BEFORE + 53 AFTER + 53 派生），ready 86、交互状态 20、派生 53、未就绪 0、problems []。该 ZIP 被 `.gitignore` 忽略，不入库。
