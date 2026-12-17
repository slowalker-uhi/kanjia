# Round 38 审计登记册（AUDIT-ROUND-38）

- 轮次：Round 38（人脸录入失败根因修复 + 生产 AI 目标录像模式核验）
- 生产版本：观察期 v0.36.46（fe14c8e6aa175ebc5ec8761bcab503d72302bc95）→ 部署后 v0.36.47（3b466d15b16df612f68552d999650a6fb9acfd24）
- 观察时间：2026-12-17 11:47Z（用户现场反馈的录入失败与模式切换）至 13:35Z（收尾）；时区 UTC（Asia/Shanghai = UTC+8）
- 证据等级：生产确认 / 复现确认 / 源码推断 / 可疑现象 / 未验证
- 状态词表：SOURCE_FINDING / REPRODUCED / CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED / OBSERVING / NOT_RUN / PARTIAL / BLOCKED / NOT_REPRODUCED / DEFERRED

## 一、本轮新发现（KJ-R38-001..006）

| ID | 标题 | 发现来源 | 环境 | 观察窗口 | 频次 | 预期行为 | 实际行为 | 业务影响 | 严重度 | 证据等级 | 证据（脱敏） | 根因 | 状态 | 修复/建议 | 验收标准 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| KJ-R38-001 | 人脸录入对对齐裁剪图二次检测失败 | 用户反馈 + 生产访问日志 + 真实模型诊断 | 生产 + LAB | 2026-12-17 11:47–11:48Z；诊断 12:xxZ | 5 次失败 / 8 次请求（同期 3 次成功） | 候选缩略图（112×112 对齐脸）应能稳定录入 | `EnrollFromCandidate` 用 SCRFD 检测 112×112 紧裁剪图：16/16 直接检测 0 张脸，pad 0.35 后仍 7/16 检不出 → 400 `这张图里再没找到人脸，换一张吧` | 部分人脸无法录入 | P1 | 生产确认 + 复现确认 | 访问日志 POST /api/persons/28/faces 400 bytes=84 ×5；face_diag.log 16 候选：plain 0、pad 检出 9、失败 7（210/212/215/217/218/219/220）；成功候选 211/213/216 均在可检出集合内；face_real.log 3 样本 PASS | 候选图是 `face.Align` 112×112 紧裁剪（face.go:894），`detectInCropCanvas` 重新检测时 SCRFD 640 letterbox 放大后检不出 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED / PROD_VERIFIED | 新增 `Engine.EmbedAligned`（112×112 直接识别器嵌入）+ `enrollVectorFromCrop`（检测优先，112×112 回退直接嵌入）；`RebuildFaces` 同用；真实模型回归 c217/c215/c219 PASS 512 维 | 112×112 对齐候选在检测 0 脸时仍可录入；真实模型回归 3/3 PASS |
| KJ-R38-002 | 录入失败提示显示机器码 `enroll_failed` | 用户反馈 + 源码 | 生产 + 源码 | 2026-12-17 11:47–11:48Z | 每次失败 | 显示可读原因（如“这张图里再没找到人脸，换一张吧”） | `api.js:107` 用 `data.error || data.message`，人脸接口 `error` 是机器码、`message` 才是人话 → toast 显示 `enroll_failed` | 用户无法判断失败原因 | P2 | 生产确认 + 源码推断 | 访问日志 400 响应体 84 字节与 JSON 长度吻合；api.js 第 107 行原文；`handlers_persons.go` 返回 `{"error":"enroll_failed","message":err.Error()}` | 前端错误文案取值顺序与接口约定相反 | CODE_FIXED / RELEASED / DEPLOYED / PROD_VERIFIED | `api.js` 改为 `data.message || data.error`；兼容 `writeErr`（无 message 字段） | 生产接口过期候选返回 `{"error":"enroll_failed","message":"这张候选已经过期了"}`；部署后 api.js 已含 message 优先逻辑 |
| KJ-R38-003 | 候选缩略图升级时未同步特征向量 | 诊断数据（cosine 异常） + 源码 | 生产 + LAB | 诊断 12:xxZ | 6/16 候选 cosine 0.06–0.41 | 缩略图替换为更高质量裁剪时，向量应来自同一张图 | `BumpFaceCandidate` 只更新 `thumb_path`，`vec/vec_hash` 保持旧值；`storeCandidateID` 未传新向量 | 候选显示的图与向量不是同一张脸，影响自动归并/录入一致性 | P2 | 生产确认 + 复现确认 | face_diag.log：212 0.134、213 0.395、215 0.066、217 0.057、218 0.138、219 0.411（其余 0.85–0.99）；`face_candidates.go` UPDATE 语句；单测 `TestBumpFaceCandidateReplacesVectorWithThumb`、`TestStoreCandidateReplacesCropWithItsVector` | 合并逻辑只换缩略图不换向量 | CODE_FIXED / LAB_VERIFIED / RELEASED / DEPLOYED | `BumpFaceCandidate` 增加 vec/vec_hash CASE 更新；`storeCandidateID` 在质量升级时传入新向量；补两条单测 | 质量升级合并后 `GetFaceCandidate` 的 vec 与缩略图一致；空参数保持原值 |
| KJ-R38-004 | 320px 下“录入人脸”弹窗横向溢出 39px | 生产 BEFORE/AFTER 截图 | 生产（320×640） | 2026-12-17 13:06Z / 13:24Z | 稳定复现 | 320px 宽度无横向溢出、底部按钮可见 | `face-picker-m320` `overflow_px=39`、`body_overflow_px=39`（BEFORE v0.36.46 与 AFTER v0.36.47 相同），弹窗底部按钮被裁 | 小屏录入操作体验受损 | P3 | 生产确认 | `screenshot-index.json` 两次记录；`face-picker-m320.png`；app.css `.face-pick` `minmax(96px,1fr)` 两列 + `.modal` padding | 既有样式问题（与 R38 改动无关，BEFORE/AFTER 一致） | OPEN / DEFERRED | 建议弹窗在 ≤360px 时改单列或缩小候选格/内边距；登记待后续 UI 轮次 | 320px 下 `overflow_px=0`，底部按钮完整可点 |
| KJ-R38-005 | `deploy_guard post` 不识别 ai_targets 空闲态，误报录像未推进 | 部署后验收 | 生产 | 2026-12-17 13:17Z | 1 次部署 | post 检查按镜头有效录像模式判断“是否应有写入” | 3 路录像镜头处于 ai_targets 空闲（无目标），脚本按 continuous 口径报 4 条 FAIL（recording is advancing / 3 lens is recording） | 部署验收出现假失败，误导判断 | P3 | 生产确认 + 源码推断 | `guard-post.log` 4 FAIL；`scripts/deploy_guard.py` DB_PROBE 只查 record/enabled，不查 record_mode/策略 | 检查脚本未模式感知 | OPEN / DEFERRED | 建议 post 读取 record_mode（全局+每镜头）与最近 AI 事件/录像器状态，对 ai_targets 空闲只校验“状态健康、告警为空、无写盘错误”；本轮未改脚本 | 在 ai_targets 空闲生产状态运行 post 0 条误报 FAIL；真实停录仍报 FAIL |
| KJ-R38-006 | 段关闭后预缓冲重建，紧邻目标的预录不足 5s | 生产覆盖分析 | 生产 | 2026-12-17 12:10Z | 1 次（宠物 17567） | 默认前录 5s | 事件 17567 前录仅 996ms：前一段 16611 于 1797509421600 关闭、16612 于 1797509422648 开始（≈1.0s 后），预缓冲刚重建 | 紧邻上一段收尾的短目标前录偏短 | P3 | 生产确认 | `coverage`：17567 pre_roll_ms 996、post 2016；段 16611 end 1797509421600 / 16612 start 1797509422648；recorder `closeLocked` 清空缓冲 | 段关闭清空预缓冲属设计（R35 修正后行为），缓存重建需要时间 | OBSERVING | 页面状态已如实显示可用预缓冲；不为此延长保留旧 GOP（避免跨段串帧）；观察是否频繁发生 | 文档/帮助说明前录受可用缓冲限制；UI 预缓冲秒数如实显示 |

## 二、证据修正与遗留

- R37 登记册中 KJ-R37-006（部署后 record_mode 被改为 ai_targets）经用户 2026-12-17 19:49 反馈确认：**是用户本人在设置页修改的**（audit id 2819 / 2800 均来自同一操作者）。该条从“未定位来源”更正为“用户主动变更”，状态 CLOSED/DISPROVED（非异常变更）；R37 报告中“约 8 分钟无目标录像”的事实保留。
- R34 KJ-R34-003（生产 ai_targets 真实触发未出现）：本轮已由生产真实触发满足——8 个 AI 事件、7 个目标段、ffprobe/解码通过；状态更新为 PROD_VERIFIED。
- R37 报告“生产 24h 统计混合升级前低画质段”说明保持；本轮未改存储统计逻辑。
- 生产切换后的 56 个 motion 事件未产生段，反证“普通移动不触发 ai_targets”在生产成立。

## 三、历史登记册延续（状态表）

| ID | 标题 | 当前状态 | 本轮处理 | 备注 |
|---|---|---|---|---|
| KJ-R37-001 | 录像取流档位被全镜头最小 quality 拉低 | CODE_FIXED / LAB_VERIFIED / DEPLOYED / PROD_VERIFIED | 保持 | 未触碰 |
| KJ-R37-002 | MISS 引擎 hd→videoquality 2 导致原生低画质 | CODE_FIXED / LAB_VERIFIED / DEPLOYED / PROD_VERIFIED | 保持 | 未触碰 |
| KJ-R37-003 | RTSP 原始源无法证明最高档 / 画质状态不透明 | CODE_FIXED / LAB_VERIFIED / DEPLOYED / PROD_VERIFIED | 保持 | 未触碰 |
| KJ-R37-004 | 24 小时存储统计口径失真 | CODE_FIXED / LAB_VERIFIED / DEPLOYED / PROD_VERIFIED | 保持 | 未触碰 |
| KJ-R37-005 | 高码率下预录缓存/写入瓶颈未证 | PARTIAL / OBSERVING | 保持 | 生产当前实际码率 ~0.5–0.9 Mbps，预缓冲 10.4–12.4s 未见短缺 |
| KJ-R37-006 | 部署后 record_mode 变更 | DISPROVED（用户主动变更，CLOSED） | 更正 | 见第二节 |
| KJ-R35-001 | 多 GOP 预录环 / 首见锚定 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 + 本轮生产复测 | 生产前录 8.6–9.1s、收尾 ≈10s |
| KJ-R35-002 | 等待起始帧不丢布防、迟到通知不复活 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 未触碰 |
| KJ-R35-003 | AI 健康原因/回退滞回 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 生产 3 路 ai_healthy=true、3 路 detect_off |
| KJ-R35-004 | 运动门控静态在场复检 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 未触碰 |
| KJ-R35-005 | 模式感知告警 / 统一状态词 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 生产 alerts open=0 |
| KJ-R35-006 | 设置页规则可见/相机页刷新 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 未触碰 |
| KJ-R35-007 | 事件原始录像与切片状态 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 8 个 AI 事件 raw_status=full / clip_state=ready |
| KJ-R35-008 | BEFORE m320 事件详情瞬时 404 | NOT_REPRODUCED / OBSERVING | 保持 | 本轮 3 视口流程 ok |
| KJ-R35-009 | 在场复检槽位泄漏 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 未触碰 |
| KJ-R35-010 | 录像器参数集字段类型 | FIXED | 保持 | — |
| KJ-R34-001 | 设置页 AI 子框 hidden 被覆盖 | FIXED / DEPLOYED | 保持 | — |
| KJ-R34-002 | 相机页故障回退徽标分支 | FIXED / DEPLOYED | 保持 | — |
| KJ-R34-003 | 生产 ai_targets 真实触发未出现 | PROD_VERIFIED | 关闭 | 本轮生产真实触发（人/宠物）验证通过 |
| KJ-R34-004 | 设置页归档字段多闭合 `</div>` | FIXED | 保持 | — |
| KJ-R34-005 | 生产恢复脚本 restored 假阴性 | FIXED | 保持 | — |
| KJ-R36-001 | 预录锚点/余量/缓存（first-seen 锚定） | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 见 git 历史 round-36 登记册 |
| KJ-R36-002 | 旧布防/重连/模式切换/写失败 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 同上 |
| KJ-R36-003 | 健康/回退/计划/告警 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 同上 |
| KJ-R36-004 | 前端统一每镜头状态 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 同上 |
| KJ-R36-005 | 事件原始覆盖可信度 | CODE_FIXED / LAB_VERIFIED / DEPLOYED | 保持 | 同上 |
| KJ-R36-006..010 | （见 git 历史 round-36 登记册） | CODE_FIXED / FIXED / DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-001 | 首帧竞争 | FIXED / DEPLOYED | 保持 | 未触碰播放器 |
| KJ-UI-R33-002 | 回放镜头回退/时间线真实性 | FIXED / DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-003 | 回放/路由异步生命周期 | FIXED / DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-004 | 事件筛选/分页/SSE 竞态 | FIXED / DEPLOYED | 保持 | 未触碰 |
| KJ-UI-R33-005 | 事件上下文隐私 | FIXED / DEPLOYED | 保持 | 未触碰 evctx |
| KJ-UI-R33-006 | 概览提示重复/合并 | OPEN | 保持 | 本轮不改概览 |
| KJ-UI-R33-007..009 | （见 git 历史 Round 33 登记册） | FIXED / OBSERVING | 保持 | 未触碰相关模块 |

## 四、本轮巡检（只读）

- 部署前：v0.36.46 healthy；`record_mode=ai_targets`（用户 11:48:47Z 修改，11:48:52Z 生效）；6 镜头全部 ai_targets；3 录像镜头 ai_healthy/motion_ready=true，3 非录像镜头 detect_off；告警 0；无 ERROR/panic；AI 推理持续（14e5 两路 188/188、303/303 成功）。
- 部署后：v0.36.47 healthy restarts=0；版本/镜像内二进制/业务计数/DB 完整性正常；新宠物触发事件 17607 → 段 16613（20.09s）ffprobe/解码通过；告警 0；日志仅既有 WARN；`/vol5` 使用 11%。
- 数据保护：未删除/修改任何真实录像、事件、人物库、人脸、标签、配置；备份 12 个保留；仅删除旧镜像 v0.36.45 与 /tmp 上传包；无关容器/镜像未动，未做 prune。
- 已清理本轮临时诊断文件（/tmp/r38diag 等）与本地上轮报告；云端删除 6 个 Round 37 非保护 artifacts。
