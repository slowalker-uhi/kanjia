# v0.36.32 — 静止的人也会被看一次，录像状态不再各说各话

本轮把运动门控漏检这件事从"可能有问题"变成"量过、有开关、默认关闭"，同时把三页录像状态里最后一处矛盾（不录像的镜头被报成"等待有效视频"）修掉，并把发布门禁前移到真实浏览器。

## 一、运动门控的补充检测（默认关闭）

运动门控让 99.7% 的静止帧不进入推理——省了 CPU，也意味着一个人站住不动之后就再也不会被看第二眼。本轮加了低频补充通道 `ai.supplement_sec`：

- 静止帧按 `supplement_sec` 的间隔（0 = 关闭，默认；上限 300 秒）抽一帧送进同一个模型，绕过运动门控但保留排除区与静态物体抑制。
- 补充通道有自己的两遍确认记忆：跟踪器按帧数老化，10 秒一次的低频通道永远凑不满两次命中，所以不能复用。同类别、IoU ≥ 0.5、在 2 个周期内再次出现才算确认，编号从 `1<<40` 起，与跟踪器编号不冲突。
- 并发用独立信号量 `aiFloor`（大小 = `ai.concurrency`），运动触发的推理不参与排队，补充通道抢不到槽位就跳过并计数，不会堆积。

同一段受控素材、同一个模型、只改 `ai.supplement_sec` 的 80 秒对照（`runs/r27/gate-a.json` / `gate-b.json`）：

| 变体 | 人物事件 | 静止段内的人物事件 | 推理次数 | floor 相关 |
|---|---|---|---|---|
| 关闭 | 3 | 0 | 33 | — |
| 10 秒 | 5 | 2（16.5 s、72.0 s，人物停下后约 13–15 秒） | 37 | `floor_runs 7`、`floor_confirmed 4`、`floor_busy 0` |

代价是 80 秒里多 4 次推理（约 +12%），没有丢帧、没有排队。素材是授权照片合成的受控画面，结论只针对"运动门控会不会漏掉静止的人"，不代表真实行人准确率。

## 二、推理管线有了能对账的计数

以前 `/api/ai/status` 只有 `frames` 和 `skipped_still`，谁也说不清"到底推了几次"。现在每路镜头给出 `offers / replaced / pending / frames / skipped_still / infer_start / infer_ok / infer_fail / floor_*`，并在顶层给一条守恒关系：

```
frames + replaced + pending == offers
frames == skipped_still + infer_start
```

`conservation` 数组逐路给出 `ok` 与断掉的关系名，页面能直接显示"计数不自洽"而不是让数字互相矛盾。

## 三、检测开关重建管线后，状态不再报一个已经停掉的检测器

`SetLensDetection` 重建管线时只替换了 `motions[lens]`，没动 `ais[lens]`，于是 `/api/ai/status` 一直报那个已经停掉的检测器的冻结计数（`offers` 停在 0），而真正在跑的检测器不在列表里。现在替换时先摘掉旧的、发布时再挂上新的。

## 四、不录像的镜头不再被报成"等待有效视频"

`/api/cameras/health` 的每路镜头现在带上配置里的 `record` 开关。运维页只有健康报告、没有镜头配置，因此以前把三路"本来就不录"的镜头显示成橙色的"等待有效视频"——一个不存在的故障。现在三页（概览、相机、运维）用的是同一份判断：配置优先，其次才是健康报告；运维页同时显示上游帧数与最近帧年龄，把"上游是否活着"和"要不要录像"分成两列。

## 五、PTZ 能力探测不再每访问一次写一条 ERROR

没有云台或设备拒答时，`/api/ptz/caps` 以前返回 502，前端每打开一次实时页就写一条 ERROR。现在设备拒答返回 `200 {"supported":false,"reason":"unavailable"}`，前端也改成延迟探测：视频真正开始播放后才问一次，失败按镜头缓存 5 分钟再试。

## 六、发布门禁：先跑真实浏览器，再发布

`.github/workflows/release.yml` 拆成 `linux-amd64` → `pagesmoke` → `publish`：发布前用刚构建的二进制起一个实例，跑 `scripts/testing/page_smoke.py` 打开七个路由，命中业务锚点、无 JS 异常、无错误横幅、无非预期 4xx/5xx 才允许创建 Release。v0.36.29 那种"整页渲染失败但语法检查通过"的问题，现在会卡在发布之前。

同时新增 `scripts/check_js_imports.py`：静态找出"用了某个导出却没导入"的模块（v0.36.29 的缺陷可以静态复现），接入 `scripts/gate.sh` 与 CI。

## 七、验证与限制

- 本地：`go build ./...`、`go vet`、`go test ./internal/runtime ./internal/config ./internal/httpapi`、`node --test scripts/testing/lensstate_test.mjs`（19 例）、`check_js_syntax.py` 21 文件、`check_js_imports.py` 0 问题、`check_encoding.py` 905 文件。
- 隔离回滚：v0.36.28 归档（`kanjia-image-v0.36.28.tar`，sha256 `00267b2f…`）配 `kanjia-20261214-114227.db` 在本地独立容器里起过一次，健康 200、库未迁移、业务计数一致。
- 仍然没做：六路并发、9/16 路真实并发、人脸准确率、主子码流原型、隐藏标签页 30 秒宽限、RTSP B/C/D 同步、导出取消、共享转码、axe。

## 八、资产

- `kanjiad-linux-amd64`：本版二进制（`-version` 打印版本与 commit）。
- `kanjia-image-v0.36.31.tar`：云端构建的镜像归档，与生产部署用的是同一份文件。
- 两个 `.sha256` 与镜像清单 `kanjia-image-v0.36.31.manifest.json`。

## 九、v0.36.31 标签为什么没有发布

`v0.36.31` 的 tag 已经推上去，但发布作业被本轮新增的 `pagesmoke` 门禁拦下了：新实例首次登录返回的令牌只能读状态和改密码（`must_change_password: true`），于是七个路由全部渲染成登录页，锚点检查七个失败。门禁本身是对的——它拦住的是一次"没有登录也敢发"的发布；错的是门禁没有完成首次运行这一步。修复后同一个新实例上七路由全部通过（`runs/r27/page-smoke-fresh.json`）。tag 保留不动，内容以 v0.36.32 发布。
