# Kanjia v0.36.86 — 触发帧自动封面、录像删除安全加固与有界生产维护

## 事件封面（触发帧优先）
- 同一帧运动证据：运动检测确认为连通区域运动（confirmed_motion）的事件，触发帧直接作为可信封面（thumb_quality=motion_confirmed），不再等待解码采样；事件卡片/详情显示「已确认运动（触发帧）」。
- 自动封面不覆盖手动封面（thumb_manual）；每次事件最多 2 次尝试、间隔 20 秒；候选任务目录按 job 隔离。
- Rust cover-score 整批校验通过后真实采纳其分数/原因/主体位置；分歧、超时或非法值整批回退 Go 参考结果。

## 录像删除与容量安全
- 删除保护改为「事件本体 ∪ 生效录像策略窗口 ∪ 证据窗口」的并集（修复 CASE 只取一个分支）。
- 删除在事务内完成：重读分段、保护检查、写入 segment_deletes 日志（segment_id / lens / 时间区间 / dev）、同文件系统普通文件校验、unlink 与索引删除；崩溃后按日志恢复，非 ErrNotFound 错误 fail-closed。
- 容量安全：录像卷身份（设备号 + 挂载点）持久化到 data/recording_volume.json，冷启动也能发现换盘/重新挂载并暂停录制；挂载点未知时暂停并告警。
- 单删/批量删除统一走存储层安全删除，HTTP 不再自行 unlink。

## 生产存储治理（scripts/production_housekeeping.py）
- 备份组校验真实文件：manifest + kanjia.db + config.yaml 精确文件集、大小、SHA-256、SQLite integrity_check；仅 manifest 不再算有效恢复点。
- 回滚镜像来自部署记录 maintenance/housekeeping/rollback.json（record-deploy）；回滚未知时保护全部 kanjia 镜像；镜像删除前重新校验容器引用与当前/回滚身份。
- 计划执行前在独占锁下重新 inventory 并逐项复核；计划 10 分钟过期；备份创建持锁、临时目录、原子改名、写后校验；超过 3 份 / 30 天 / 6GiB 才可清理，最新有效组、镜像匹配组、pinned 永不删除；旧格式单文件备份保持不动。
- 设置→录像与存储「本项目占用与维护」卡片继续读取脱敏摘要（新增 rollback_known、有效/无效备份计数、最近清理释放字节）。

## 修复
- 修复 housekeeping 备份组只凭 manifest 通过、回滚镜像取最大 tag、清理计划不重新校验的问题。
- 修复删除日志缺少身份信息、非 ErrNotFound 的 stat 错误仍删文件、HTTP 删除后未完成日志闭环的问题。
- 修复录像卷身份仅在进程内首次 stat、冷启动缺失挂载仍写入的问题。
