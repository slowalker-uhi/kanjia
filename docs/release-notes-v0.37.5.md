# v0.37.5 — 实时音频时间线不再变慢，camera-2 不再每 ~15 秒重连

发布日期：2026-12-27。版本 `v0.37.5`，commit `<sha>`。这一版只修实时预览的一条后端根因：camera-2 音频源每 ~4 s 有 ~0.5 s 空窗，Ogg granule 把空窗截到 100 ms，音频时间线比墙钟慢约 10%，ffmpeg 的 mp4 muxer 等音频而停止读视频 stdin，48 帧 sink 约 15 s 填满，`livePutWait` 2 s 超时后以 `starved` 收口——实时页因此每 ~15 s 重连。上界改为 1 s 后时间线恢复，sink 不再填满。不改数据库 schema、不新增配置项与接口；录像、回放、导出与 AI 路径未改；v0.37.4 的事件短片中断自愈/自动重剪与 `sink.put` 死锁修复仍有效。

## 一、本版重点

- camera-2 两路实时会话不再每 ~15 s 因 `starved` 结束：保留音频源的真实空窗，Ogg 时间线不再比墙钟慢。
- `audiofeed: idle` / `live: sink full, waiting for room` / `viewer stalled waited=2s` 不再反复出现。
- v0.37.4 的事件短片「短片生成中断」文案、启动后自动重剪、pending 自愈与 `sink.put` 等待期间继续推音频仍包含在本版。
- 纯后端改动，前端资源版本串只随发布更新为 `?v=v0.37.5`。

## 二、新增与改进

- `internal/runtime/audiofeed.go`：新增 `opusMaxGapSamples = 48000`（1 s），`opusSamples` 的上界由 4800（100 ms）提到 48000（1 s）；真实停顿（camera-2 的 ~0.5 s 空窗）保留在 Ogg granule 时间线上，超过 1 s 的异常停顿仍会被钳位。
- 可观测性沿用 v0.37.4：`audiofeed: idle`（2 s / 5 s 限频）、`live: sink full, waiting for room`、`live: viewer stalled`、`live[].viewer_sub_drops`。
- `docs/design-notes.md` 记录根因与 LAB 数据（100 ms 上界时 granule/wall 0.878–0.899，1 s 时 0.999–1.000）。

## 三、修复

| ID | 问题 | 处理 |
| --- | --- | --- |
| KJ-R73-002 | 实时页 camera-2 两路每 ~15 s `starved` 重连；`live: sink full, waiting for room` 29 次、`viewer stalled waited=2s` 28 次（v0.37.4 生产观察） | 根因：`opusSamples` 把每个到达间隔钳在 100 ms，camera-2 每 ~4 s 的 ~0.5 s 音频空窗被截短，Ogg 时间线比墙钟慢 ~10%，muxer 等音频而停止读视频 stdin，sink 约 15 s 填满。改法：上界 1 s（`opusMaxGapSamples=48000`），保留真实空窗。 |

## 四、兼容性与升级

- 数据库：无 schema 变更，无数据迁移。
- 接口：无新增或变更 API；`/api/system/info` 的 `live[]` 仍含 v0.37.4 的 `viewer_sub_drops`。
- 配置：无新增配置项；`stream.live_codec` / `live_height` / `stream.shared_transcode` 语义不变。
- 回滚：镜像回退到 `kanjia:v0.37.4` 即可，数据目录不用回退。

## 五、已知限制

- 本轮不重新验证事件短片修复（v0.37.4 已有生产验收）；本轮 Integration workflow **NOT RUN**，验证范围为 Go 单测 + CI 门禁、LAB 合成源（批次 4 已做）与生产部署后静置/实时页观察。
- 1 s 上界仍是对音频源停顿的钳位：若音频源出现超过 1 s 的异常停顿，Ogg 时间线仍按 1 s 计；这属于源异常，不在本版处理范围。
- 其他已知旧问题沿用（与本次改动无关）：`alerts: segment end went backwards` WARN、`GET /api/events/{id}` 偶发 404 观察项等。
- 未做 AFTER 截图、未改 `docs/audits/`。

## 六、下载与验证

| 资产 | 字节 | sha256 |
| --- | --- | --- |
| `kanjiad-linux-amd64` | （待 Release 回填） | （待回填） |
| `kanjiad-linux-amd64.sha256` | （待 Release 回填） | — |
| `kanjia-media-core-linux-amd64` | （待 Release 回填） | （待回填） |
| `kanjia-media-core-linux-amd64.sha256` | （待 Release 回填） | — |
| `kanjia-image-v0.37.5.tar` | （待 Release 回填） | （待回填） |
| `kanjia-image-v0.37.5.tar.sha256` | （待 Release 回填） | — |
| `kanjia-image-v0.37.5.manifest.json` | （待 Release 回填） | （待回填） |

验证：`sha256sum -c kanjiad-linux-amd64.sha256`，再运行 `./kanjiad -version`；镜像 `docker load -i kanjia-image-v0.37.5.tar` 后 `docker run --rm kanjia:v0.37.5 -version`。
