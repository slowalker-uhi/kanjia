# v0.36.62 视频画面停滞识别与安全恢复

- 直播/录像的“健康”改为按**视频帧**判断：音频仍在到达但视频帧停滞时，相机健康接口 `last_frame_ms`/`stalled` 不再被音频刷新，同时新增 `last_video_ms`、`last_audio_ms`、`video_age_ms`、`audio_age_ms`、`video_stalled`、`audio_active`、`lens_video_stalled` 与 `recovery_stage/recovery_reason/recovery_attempt/recovery_start_ms/recovered_at_ms/recovery_shared/recovery_affected_lenses`（只追加，旧字段保留）。
- 看门狗按视频帧停滞触发重连（`video_stalled` / `no_frames`），重连成功以视频帧为准清除停滞并记录恢复时间；连续失败达到上限后进入 `recovery_failed` 并退避，避免快速无限重试。共享会话（CW500 双镜头）只在录像需要的镜头视频停滞时重建上游，且限制每镜头尝试次数，不影响仅观看者的会话。
- 概览、实时墙、相机页、运维媒体页统一使用同一套视频帧语义：新增「正在恢复画面」「画面恢复失败」，与「视频画面停滞」「有画面」「等待目标（策略）」区分；显示最后视频帧时间、音频是否仍在到达、恢复次数与共享会话影响范围；页面轮询自动回到「有画面 / 直播」，无需刷新。
- 概览摘要带从五态扩展为七态（有画面 / 视频画面停滞 / 正在恢复画面 / 画面恢复失败 / 离线 / 状态未知 / 录像策略等待目标），告警摘要按镜头合并同一停滞事件并保留告警合并与色调升级。
- 新增 `internal/hub/video_stall_test.go` 覆盖纯音频会话、视频停滞但音频继续、共享双镜头单路停滞（录像需要时重建、仅观看者时不重建）、恢复次数上限与首帧视频清除恢复状态；`lensstate_test.mjs` 增补对应状态映射测试。
