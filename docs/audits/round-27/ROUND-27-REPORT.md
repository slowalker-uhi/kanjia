# Round 27 主报告 · v0.36.32

时间：2026-12-14（Asia/Shanghai）　版本：`v0.36.32`　提交：`a6c24f5`
仓库：`slowalker-uhi/kanjia`　生产：单机 compose，容器 `kanjia`

---

## 一、结论

1. **运动门限的漏检是真的，兜底有效**：人站住不动时，原实现 40 s 内 0 条人形事件；加入「低频率看一眼 + 两趟确认」后同素材同模型出现 3 条，多花 4 次推理（+12.12 %），队列丢弃 0。该能力**默认关闭**，生产未启用。
2. **上一轮的「可回滚」是假的**：生产留作上一版的是 v0.36.29（概览页整页报错的那一版）。本轮删掉它，改用 Release 上的 v0.36.28 归档，并**真的**用副本库在隔离容器里启动验证（健康 200 / 672 ms，版本 `v0.36.28 (2dbc1ef)`，库计数前后一致，无 schema 迁移）。
3. **运维页对「未录像镜头」的说法修完了**：健康报表补 `record` 配置位，三个页面统一为「未开录像」；AFTER 实测 `states {off:3, writing:3, waiting:0}`。
4. **发布门禁补上了「页面能渲染」这一层**：新的 `pagesmoke` job 是 `publish` 的前置；它当场拦下了 v0.36.31（全新实例 `must_change_password` 导致七个路由都渲染登录页），该 tag 没有 Release，`v0.36.32` 三 job 全绿。
5. **检测器状态页在多镜头重建后会说谎**：`SetLensDetection` 没同步 `ais` 映射，`/api/ai/status` 报的是已停检测器的冻结计数——已修。
6. **镜像归档会随 7 天工件过期而消失**：v0.36.32 首次发布只有二进制，本轮把镜像 tar + 校验和 + 清单追加到 Release（原有资产未覆盖）。
7. **清理仍是可对账的**：本机 `runs/` 1,381,813,299 → 739,138,016 B，逐项之和与实测下降完全相等（差值 0）；生产删 1 个备份、1 个坏镜像，`/tmp` 154,656 → 75,960 KiB。

---

## 二、版本与身份

| 项 | 值 |
|---|---|
| 版本 / 提交 | `v0.36.32` / `a6c24f5` |
| Release | id 481310993，发布 `2026-12-14T08:32:42Z` |
| 二进制资产 | `kanjiad-linux-amd64` 21,020,112 B `sha256:f89ef6b4…` |
| 镜像 tar | 216,733,696 B `sha256:2cccdbbe…`（GitHub 侧 digest 一致） |
| runner 镜像 id | `sha256:5aa7318b…`（containerd store） |
| 生产镜像 id | `sha256:9ec314cb358f…`（classic store 报 config 摘要） |
| 镜像内二进制 | `288f925b8857e023…`（与云端工件一致） |
| `-version` | `kanjia v0.36.32 (a6c24f5) linux/amd64 go1.26.12` |
| 部署 | 同一 tar → 校验 sha256 → `docker load` → `compose up -d --no-build`，容器 `started 2026-12-14T08:46:38Z`，`restarts=0` |

生产用的是 classic store，`.Image` 报的是配置对象摘要；runner 用 containerd，同一 tar 的 id 必然不同。所以身份只由 tar 校验和、`-version`、镜像内二进制 sha 三者共同证明。

---

## 三、检测：运动门限的 A/B

同一段素材（1280×720、15 fps、60 s 循环：走入场 ≈ −2 s、静止 5→43 s、走出 ≈ 43.5 s），同一份权重（yolo11n 10,930,182 B `634279b4…`），ONNX Runtime 1.32.0 / CPU / 2 线程，唯一变量是 `ai.supplement_sec`。80 s 测量窗。

| 指标 | A：`supplement_sec 0` | B：`supplement_sec 10` |
|---|---|---|
| 人形事件 | 3 | **5** |
| 其中落在静止段 | **0** | **3**（16.49 s / 41.97 s / 71.95 s） |
| 分数 | 0.823 / 0.886 / 0.823 | 新增 0.858 / 0.850 |
| `offers` | 160 | 161 |
| `skipped_still` | 127 | 124 |
| `infer_start` / `infer_ok` | 33 / 34 | 37 / 37 |
| `floor_runs` / `floor_busy` | 0 / 0 | 7 / 0 |
| `floor_new` / `floor_confirmed` | 0 / 0 | 2 / 4 |
| 推理占比 | 20.50 % | 22.98 % |

读法：兜底把「静止期间无人」变成「静止期间有人」，代价是四次额外推理与 0 次队列丢弃；`floor_confirmed 4` 对应两次静止检出，说明两趟确认在起作用。

**A 组 `infer_ok 34` 比 `infer_start 33` 多一次、`frames 161` 比 `offers 160` 多一帧**：这是两次快照之间有已提交未汇总的量在飞，属于快照偏差。守恒关系在单次快照里成立（实测 `frames == skipped_still + infer_start` 在健康流上逐点相等），但跨快照比较会看到这个差。这里不做修饰。

素材说明：人形是许可素材裁出来的**受控矩形贴片**（`runs/r24/licenced/manifest.json` 记录许可），不是行人实拍。结论只关于**运动门限**，不关于行人真实性。

---

## 四、发布与门禁

| 层 | 内容 | 结果 |
|---|---|---|
| PRE_DEPLOY | `scripts/gate.sh`：编码 / 凭据 / 构建 / vet / 测试 / race / govulncheck | 本轮各提交均通过（race 有一次失败，见 KJ-R27-004） |
| PRE_DEPLOY | **前端 imports 静态检查**（新增 `check_js_imports.py`） | 0 问题；用「删掉 overview 的 import」复现出 v0.36.29 的缺陷 |
| PRE_DEPLOY | **真实浏览器页面烟测**（release 的 `pagesmoke`，`publish` 依赖它） | `v0.36.31` 被拦下；`v0.36.32` 通过 |
| POST_DEPLOY | `deploy_guard.py post`：版本 / 业务计数 / 录像推进 / ERROR | 0 failures（5 摄像头、3 人物、15 人脸、3 标签、9,341 段、三路录像 0.4 分钟前） |
| OPTIONAL | 六路并发、9/16、axe | 未做（见第七节） |

云端 run：ci 49244955001 ✓、image 49244963201 ✓（export 64 s）、release 49244963205 ✓（`linux-amd64` / `pagesmoke` / `publish`）。细节见 `CI-ROUND-27.md`。

---

## 五、录像状态与覆盖

- 三页统一后：概览 / 摄像机 / 运维 对未录像镜头都说「未开录像」，运维页另有一列上游帧数与最近帧时间（`5857 帧 · 刚刚`）。
- 30 分钟覆盖窗口（v0.36.32，`evidence/coverage-03632.json`）：镜头 A 88.12 %、B 88.12 %、C 88.14 %，未知 0；6 个 0.1–0.16 s 的 `short` 空洞正好落在 300 s 分片边界，另有 1 个 213 s 的 `index_lag`（当前未闭合分片）。窗口内包含 16:40 的部署重启。
- 同窗口告警：`/api/alerts?open=1` 恰有 1 条 `camera_offline`（主体摄像头确实离线：`online false, running true, stalled true`），不是漏报也不是误报。

---

## 六、生产巡检（只读）

| 项 | 实测 |
|---|---|
| 版本 / 容器 | `v0.36.32 (a6c24f5)`，`restarts=0`，`health 200` |
| 设备 / 镜头 | 5 台设备、6 个镜头；录制 3、检测 3 |
| 24 小时事件 | 1,791 条，其中人形 77、宠物 8、车辆 0 |
| 录像段 | 9,341 段，三路持续写入（0.4 分钟前） |
| ffmpeg | 3 个，全部是 `-f hevc -i pipe:0` 录像解码器；**0 个转码** |
| 日志 | 部署后 2 小时：0 ERROR（此前每次访问离线镜头写一条 PTZ 502，已修） |
| 磁盘 | `/vol5/1000` 163 G 已用 / 766 G 可用（18 %） |
| 备份 | 4 个恢复点，合计 51,900,416 B |
| `/tmp` | 75,960 KiB / 262 项（本轮清掉模型副本与本轮脚本） |

AI 状态（本轮开工窗口）：三个检测镜头 `offers` 10,116 / 7,583 / 7,585，`skipped_still` 10,115 / 7,583 / 7,553 —— 运动门限跳过了 99.7 % 以上的帧，这正是 KJ-AI-R27-001 的现实依据。`inferred` 过去只能由相减得出，本轮起有了独立计数器与守恒校验。

---

## 七、没做的事

| 项 | 原因 | 下一步 |
|---|---|---|
| 六路同时播放、9/16 真实并发 | 本机预算 4 路，生产不做并发压测 | 保持登记 |
| 人脸质量（准确率/误识率） | 无经同意的标注样本；且不允许改阈值或重算 | 需所有者提供合规样本后再做 |
| 主/子码流原型 | 本轮预算给了运动门限与回滚路径 | 下一轮 P2 |
| 隐藏页 30 s 宽限、冻结客户端回收 | 需真实可见浏览器 / 会长时间占用生产转码 | 单独时段做 |
| RTSP B/C/D、Chrome 恢复、导出取消、共享转码、axe | P3 | 排队 |
| 用旧镜像对生产真实卷启动 | 会写真实数据 | 需单独授权 |

---

## 八、R26 更正的执行情况

R26 报告里的九类问题逐条处理进 `AUDIT-ROUND-27.md` 第三节（C1–C10）与登记册：生产数字改为同窗口复核；回滚目标从「坏版本」换成 Release 归档并实测；Integration 与最终 head 的关系说清楚并把烟测前移到发布门；B 层数字原样引用并标注 `total.p95_ms=0` 无效；BEFORE 窗口更正；清理阶段 1 改用上一轮收尾实测值；`/tmp` 只报 `du`；历史 ID 一律保留原定义（`KJ-R09-002` 孤立告警、`KJ-R14-003` 导出混音仍 OPEN、`KJ-AI-R24-001` 是事件归属、`KJ-R20-001` 记录原因 ≠ 空洞消失、`KJ-R20-002` 只证明中继路径失败）。

---

## 九、复现路径

1. 运动门限 A/B：`runs/r27/gate_ab.py --supplement 0|10 --seconds 80`（需 `runs/lab` 与已下载权重；素材由 `runs/r27/make_clip.py` 生成；权重 sha256 `634279b4…` / `6c1585d1…`）。
2. 隔离恢复：`runs/r27/restore_stage27b.py`（取副本库）→ `runs/r27/restore_test27b.py`（`img28/kanjia-image-v0.36.28.tar`，sha256 `00267b2f…`）。
3. 覆盖：`runs/r27/cover27.py`（主机上 `sqlite3.backup` → 取回 → 容器内 `cmd/kjcover -json`）。
4. 烟测：`py -3 scripts/testing/page_smoke.py --base <url> --user admin --password <…>`。
5. 截图：`runs/r27/shots27.py`（生产，注入令牌，不绕过认证）。

交付包：`deliverables/screenshots/KANJIA-UI-ROUND-27-v0.36.32.zip`（18,873,332 B `sha256:4fe0b488…`，162 成员、159 行、`problems []`，独立校验 `ok true`）。
