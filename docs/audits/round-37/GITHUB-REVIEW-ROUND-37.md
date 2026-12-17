# Round 37 GitHub 复核（GITHUB-REVIEW-ROUND-37）

- 复核时间：2026-12-17（UTC），使用真实 GitHub 访问（`gh -R slowalker-uhi/kanjia`）
- 仓库：`https://github.com/slowalker-uhi/kanjia`（public，默认分支 `main`）
- 复核基线：发布前 HEAD `8b40939`（docs round 36）；候选提交 `fe14c8e6aa175ebc5ec8761bcab503d72302bc95`（v0.36.46）
- 生产镜像：`sha256:9c44c12ee11c39cb4aefd263811deaf6a6751d0ea9f216ce8ef35ae1e9f46587`，运行于 2026-12-17T08:48:14Z，healthy，restarts=0

## 一、代码与提交

| 项 | 值 |
|---|---|
| 发布 commit | `fe14c8e6aa175ebc5ec8761bcab503d72302bc95` `feat(recording): highest native quality source selection, per-lens quality state and explainable 24h storage stats (Round 37)` |
| tag | `v0.36.46`（annotated，指向 fe14c8e） |
| 上一提交 | `8b40939` `docs(audit): round 36 per-lens recording policy report, evidence and cleanup; remove round 35` |
| round-37 diff（v0.36.45→v0.36.46） | 1 commit，16 文件，+1050 / −60：`internal/runtime/record_quality.go`（新，281）、`record_quality_test.go`（新，100）、`internal/httpapi/storage.go`（+213/−17）、`storage_coverage_test.go`（新，102）、`internal/recorder/recorder.go`（+64）、`internal/runtime/runtime.go`（+30/−15）、`internal/runtime/engine.go`（+6/−2）、`internal/source/miotsource/miotsource.go`（+12/−3）、`internal/xiaomi/proto/miss/client.go`（+45/−4）、`internal/httpapi/handlers_cameras.go`（+3）、`internal/web/dist/assets/js/lensstate.js`（+14）、`cameras.js`（+90/−9）、`settings.js`（+56/−8）、`CHANGELOG.md`（+10）、`docs/release-notes-v0.36.46.md`（新，21）、`docs/ui-feature-map.md`（+3/−2） |
| v0.36.45→HEAD（含文档） | 2 commits，26 文件（round-35 报告删除、round-36 报告新增、代码 16 文件） |
| 源码审阅结论 | 变更与 Round 37 目标一致：取流档位按镜头质量计划（录像优先）；MISS 最高档位模型表；每镜头画质状态机与前端展示；存储统计口径（窗口裁剪估计/覆盖并集/在写段/错误态/分布）；未改录像封装与播放器、未改 R34–36 录像模式与每镜头策略默认值 |

## 二、Release 与 CI

| 项 | 值 |
|---|---|
| CI run | `50012613415` — success（build/vet/test/race/JS/编码/凭据/govulncheck） |
| Release run | `50012620425` — success |
| Release | `v0.36.46`，target `main`，draft=false，prerelease=false，published 2026-12-17T08:44:26Z |
| Release URL | `https://github.com/slowalker-uhi/kanjia/releases/tag/v0.36.46` |
| 资产（5） | `kanjia-image-v0.36.46.tar` 216,836,608 B（sha256 `74c93901b603d323e95c24ddd349dedd7252849bc76db7c7e7da75a4140d1b34`）；`kanjiad-linux-amd64` 21,311,248 B（sha256 `57565e7d528210419103d784cbe8b65dd3a86be811f0ec427f2ae992e1a3ff80`）；`kanjia-image-v0.36.46.manifest.json` 620 B；两个 `.sha256` |
| manifest | commit `fe14c8e6aa175ebc5ec8761bcab503d72302bc95`，run `slowalker-uhi/kanjia/50012620425`，identity `kanjia v0.36.46 (fe14c8e) linux/amd64 go1.26.12`，runner_image_id `sha256:b04c8a5ba5821dc0f95341b1c4a7b885980f083afde5744e9ea3e48742e89ff3`，in_image_binary `33a3c3707fbc260776679049cfd4a096d69b70c7af579cc2912e32ec8af1ec88` |
| tags | v0.36.46 … v0.36.40 均存在（未移动历史 tag） |

## 三、身份对账（三件套分开核对）

| 对象 | SHA256 | 对账结果 |
|---|---|---|
| 发布独立二进制 `kanjiad-linux-amd64` | `57565e7d528210419103d784cbe8b65dd3a86be811f0ec427f2ae992e1a3ff80` | 与 Release 资产 `binary.sha256` 一致 |
| 镜像内 `/opt/kanjia/kanjiad`（manifest `in_image_binary`） | `33a3c3707fbc260776679049cfd4a096d69b70c7af579cc2912e32ec8af1ec88` | 与 manifest 一致 |
| 生产容器内二进制（deploy_guard post 实测） | `33a3c3707fbc260776679049cfd4a096d69b70c7af579cc2912e32ec8af1ec88` | 与 manifest `in_image_binary` 一致 |
| 镜像 tar（下载后本地校验） | `74c93901b603d323e95c24ddd349dedd7252849bc76db7c7e7da75a4140d1b34` | 与 Release `tar.sha256` 一致 |
| 生产运行镜像 ID | `sha256:9c44c12ee11c39cb4aefd263811deaf6a6751d0ea9f216ce8ef35ae1e9f46587` | 与 `docker load` 后本地/远端镜像一致；`-version` 显示 `kanjia v0.36.46 (fe14c8e)` |

> 说明：独立二进制与镜像内二进制 SHA 不同是合法差异（构建参数/ldflags 与打包路径不同），本报告三项分列，不再把二者混写。

## 四、与 Round 37 任务书（GitHub 审阅部分）的对照

- 真实 GitHub 访问：成功（非 BLOCKED_ACCESS）。
- 审阅了 release.yml、ci.yml、AGENTS.md、README、相关源码与测试；`docs/release-notes-v0.36.46.md` 与 `CHANGELOG.md`、`docs/ui-feature-map.md` 已随提交更新。
- 历史报告（round-35 删除、round-36 新增）只在 git 历史/工作树中，源码包与 UI ZIP 不入库；`CODE-REVIEW-PACK-ROUND-37.zip` 采用白名单快照（无历史 audits/config/DB/真实媒体），见其 manifest。
- 未发现需要阻断发布的问题；生产核对（`guard post`）0 失败。
