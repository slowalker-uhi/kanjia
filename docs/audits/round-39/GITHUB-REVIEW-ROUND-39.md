# Round 39 GitHub 复审说明（GITHUB-REVIEW-ROUND-39）

- 采样时间：2026-12-18 01:45Z（UTC；Asia/Shanghai 09:45）+ 2026-12-17T17:19–17:26Z（发布/部署窗口）
- 仓库：`slowalker-uhi/kanjia`（public），默认分支 `main`
- 实时读取（`gh api` / `git ls-remote`，只读）：
  - `main` HEAD = `3c19d6095a4e6ae1369cf5cb93a5517d9ad2b49a`（`v0.36.49`），提交时间 2026-12-17T17:19:09Z，`pushed_at` 2026-12-17T17:19:17Z
  - `refs/tags/v0.36.48` → 附注标签对象 `762fae2f2dd2105ee15254c29b2856afa1f10378`（指向 `de342df`）
  - `refs/tags/v0.36.49` → 附注标签对象 `196ca4a34d8d5f7b00417103fe718b1f89b6cb7d`（指向 `3c19d60`）
  - 与本地 `main` 一致；工作树在收尾文档提交前为 `3c19d60` + 未提交审计文档

## 一、本轮的提交链（真实 GitHub Compare）

| 版本 | commit | 提交时间 | 说明 |
|---|---|---|---|
| v0.36.47（BEFORE 基线） | `3b466d15b16df612f68552d999650a6fb9acfd24` | 2026-12-17T13:08Z | R38 交付 |
| （审计文档） | `c08957c5d88b4592deb2001915d848f93458c86f` | 2026-12-17T13:54Z | R38 报告，删除 R37 文档 |
| v0.36.48 | `de342dfdef664fac6543db63ed06f2699a54a86a` | 2026-12-17T16:55:01Z | R39 主体（录像状态/原生源、相邻前录、事件覆盖、守卫、320px 弹窗、事务录入） |
| v0.36.49（AFTER） | `3c19d6095a4e6ae1369cf5cb93a5517d9ad2b49a` | 2026-12-17T17:19:09Z | 320px `#ftLens` 下拉约束（仅 CSS） |

- `compare-since-v0.36.47`（3b466d1→3c19d60）：3 commits、46 files（含 R38 文档删除与 R39 新增文档）。
- `compare-round-39`（c08957c→3c19d60）：2 commits、**36 files、+2333 / −159**（代码、测试、构建/部署脚本、前端、CHANGELOG、release notes、feature map、schema 增量）。
- `compare-v0.36.48-to-v0.36.49`（de342df→3c19d60）：1 commit、4 files、+6 / −0（`app.css` 3 行 + `CHANGELOG`/`release-notes-v0.36.49`/`ui-feature-map`）。

## 二、CI / Release（全部 success，GitHub-hosted）

| run | 工作流 | commit | 状态 | 时间（UTC） |
|---|---|---|---|---|
| 50112195371 | ci | 3c19d60 | success | 17:19:17–17:24:05 |
| 50112204834 | release | 3c19d60 | success | 17:19:20–17:22:21 |
| 50107000876 | ci | de342df | success | 16:55:09–16:59:49 |
| 50107009480 | release | de342df | success | 16:55:12–16:58:20 |
| 50069012217 | ci | c08957c | success | 13:54:23–13:58:41 |
| 50060258717 | ci | 3b466d1 | success | 13:08:43–13:12:47 |
| 50060265902 | release | 3b466d1 | success | 13:08:45–13:11:08 |

- Release `v0.36.49`：https://github.com/slowalker-uhi/kanjia/releases/tag/v0.36.49 ，published 2026-12-17T17:22:19Z，draft=false，prerelease=false，5 资产：
  - `kanjia-image-v0.36.49.manifest.json` 620 B `sha256:7e839cff24c078259ee2bec8d85b6a37d6dabdd7e0b8b6cd2c1f3691c0bcea90`
  - `kanjia-image-v0.36.49.tar` 216,854,016 B `sha256:7b6fd7f2ffe19be999a36c1970d1cb51afb41501d9ff822ef87c1829faab35fb`
  - `kanjia-image-v0.36.49.tar.sha256` 83 B
  - `kanjiad-linux-amd64` 21,356,368 B `sha256:a0da0f0ae6411bf8de04a43b54eba75564b70346226194e08e62f0c0c8155e54`
  - `kanjiad-linux-amd64.sha256` 86 B
- 镜像清单身份（`meta/release-manifest.json`）：`version kanjia v0.36.49 (3c19d60) linux/amd64 go1.26.12`、`in_image_binary 97468ba95a87546228db96ea97e37a0c6ab3976b98a94403f2e4bac8b1f81da4`、`runner_image_id sha256:707f0e88…`、run `slowalker-uhi/kanjia/50112204834`。
- `v0.36.48` 同方式 5 资产（tar `sha256:3a5a61c6…`，`in_image_binary ef8f73df…`，run 50107009480）。

## 三、源码复审入口（详见 CODE-REVIEW-PACK-ROUND-39.zip）

- 包内容：`README.md`、`manifest.json`（逐文件 bytes/sha256）、`meta/`（repo、tags、runs、release manifest、三段 compare）、`diffs/`（round-39、since-v0.36.47、v0.36.48→v0.36.49 的 patch + stat）、`source/`（变更文件 + 关键上下文）、`snapshot/`（固定 HEAD 3c19d60 白名单源码快照，剥离全部 `docs/audits` 历史审计）。
- 建议复审顺序：
  1. `internal/recorder/recorder.go`：`observeSource`（真实帧源观测）、`Write` 中 ai_targets 尾部缓冲、`closeLocked` 保留尾环（仅 `idle/rotate/cap`）、`Stats` 的 `src_*` 字段。
  2. `internal/runtime/record_quality.go`：`evaluateRecordQuality` 分离 `observed_*`/`saved_*`；`refreshLensQualityPlan`；`SetLensRecording` 触发。
  3. `internal/httpapi/storage.go`：`row.Open` 仅在 `st.Open` 为真；`internal/httpapi/event_coverage.go` + `store/events.go`（新增 7 列增量迁移、锚点与策略版本、覆盖/缺口计算、历史未知）。
  4. `scripts/deploy_guard.py` + `scripts/test_deploy_guard.py`：`recording_verdicts` 纯函数、`Guard.sh` 缺 RC 失败、运行期 API 只读凭据临时文件（0600，用完删除）。
  5. `internal/runtime/face_consistency.go`、`face_calib.go`、`face.go`、`store/face_candidates.go`：只读一致性报告、仅 `-a` 后缀且 112×112 才直接嵌入、`EmbedAligned` 严格长度、`EnrollCandidateFace` 事务（hash 复核/幂等/他人已录冲突）、`BumpFaceCandidate` 原子更新。
  6. `internal/web/dist/assets/js/views/{settings,events,cameras}.js`、`js/ui.js`、`css/app.css`：存储卡口径、事件「本次录像范围」、`?lens=` 深链、弹窗统一关闭清理、320px 约束。
- 隐私：包内无真实镜头 ID、无内网地址、无凭据；`source/` 与 `snapshot/` 仅源码与匿名测试夹具。

## 四、生产身份对应（证明“跑的是这个 commit”）

- 生产运行镜像 `kanjia:v0.36.49`：`sha256:0a079602e7da4109425964e0fbeea81c79e0f7d45b78dfdc32f5ebda86d9b40a`，healthy，restarts=0，启动 2026-12-17T17:25:26Z；镜像内二进制哈希与 manifest `97468ba9…` 一致（`guard post` 校验）。
- 保留回滚镜像 `kanjia:v0.36.48`：`sha256:4b5d7193dea288f6ed9209eb741ae00a042ee9b8f1bd4c5a0b6a536d8efae728`（已生产运行过并验收）。
- 旧镜像 `v0.36.47`/`v0.36.46` 与 `/tmp` 发布 tar 已清理；Release 资产与受保护云端工件未动。

## 五、局限

- GitHub 上的 CI/Integration 使用合成媒体/夹具；真实模型与生产只读验证在本机/NAS 侧完成，证据见 `recording-reliability-round-39.json`。
- 本文件采样后仅剩审计文档提交；该提交只改 `docs/audits/`，不影响运行镜像与 Release 资产。
