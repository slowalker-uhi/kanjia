# Round 38 GitHub 复核（GITHUB-REVIEW-ROUND-38）

- 复核时间：2026-12-17T13:4xZ（UTC），使用真实 GitHub 访问（`gh -R slowalker-uhi/kanjia`）
- 仓库：`https://github.com/slowalker-uhi/kanjia`（public，默认分支 `main`）
- 复核基线：发布前 HEAD `3c36ea0e3700d5591a3bede69411baf57d142c3a`（docs round 37）；候选提交 `3b466d15b16df612f68552d999650a6fb9acfd24`（v0.36.47）
- 生产镜像：`sha256:0fb9bf23867864f7536a3e3e3f39cf4703699703ef665eb7098532c351564741`，运行于 2026-12-17T13:16:56Z，healthy，restarts=0

## 一、代码与提交

| 项 | 值 |
|---|---|
| 发布 commit | `3b466d15b16df612f68552d999650a6fb9acfd24` `fix(face): enroll aligned candidate crops directly, human error messages, keep candidate vector with thumbnail (Round 38)` |
| tag | `v0.36.47`（annotated，对象 `346bffd7dc727aacb4f5cbe9f4ea79ed96225b36`，指向 3b466d1） |
| 上一提交 | `3c36ea0e3700d5591a3bede69411baf57d142c3a` `docs(audit): round 37 recording quality report, evidence and cleanup; remove round 36` |
| round-38 diff（3c36ea0→3b466d1） | 1 commit，15 文件，+388 / −52：`internal/face/engine.go`（+12）、`internal/face/geometry.go`（AlignSize 常量）、`internal/face/engine_test.go`（新）、`internal/runtime/face_calib.go`、`internal/runtime/face_rebuild.go`、`internal/runtime/face_store.go`、`internal/runtime/face_store_test.go`、`internal/runtime/face_enroll_real_test.go`（新）、`internal/store/face_candidates.go`、`internal/store/face_candidates_test.go`、`internal/web/dist/assets/js/api.js`（+6/−2）、`cmd/facediag/main.go`、`CHANGELOG.md`、`docs/release-notes-v0.36.47.md`（新）、`docs/ui-feature-map.md` |
| v0.36.46→HEAD（含文档） | 2 commits（3c36ea0 docs、3b466d1 代码），round-37 报告删除 + round-38 报告新增在文档提交中 |
| 源码审阅结论 | 变更与 Round 38 目标一致：`Engine.EmbedAligned` 直接嵌入 112×112 对齐图；`enrollVectorFromCrop` 检测优先→对齐回退；`RebuildFaces` 同用；`BumpFaceCandidate` 同步 `vec/vec_hash`；`api.js` 优先 `message`；诊断工具扩展。未改录像、AI 目标、每镜头策略、存储、播放器逻辑；`face_enroll_real_test.go` 由 `KJ_FACE_*` 环境变量门控且 `//go:build linux`，不影响普通测试 |

## 二、Release 与 CI

| 项 | 值 |
|---|---|
| CI run | `50060258717` — success（created 13:08:43Z，updated 13:12:47Z；build/vet/test/race/JS 语法/JS 导入/编码/凭据/govulncheck） |
| Release run | `50060265902` — success（created 13:08:45Z，updated 13:11:08Z） |
| Release | `v0.36.47`，target `main`，draft=false，prerelease=false，published 2026-12-17T13:11:04Z |
| Release URL | `https://github.com/slowalker-uhi/kanjia/releases/tag/v0.36.47` |
| 资产（5） | `kanjia-image-v0.36.47.tar` 216,837,632 B（sha256 `b9e9c657ef1d94b218beee718d9a7cb7dceaf98754646b6e6e3bff7c604431d2`）；`kanjiad-linux-amd64` 21,311,248 B（sha256 `35ee48dc9274c547b25b63e663199e5bde368abfffe2abb8c84034837c9ab6f1`）；`kanjia-image-v0.36.47.manifest.json` 620 B（sha256 `3ee15270a187b0b718822e54aa9dd4fb7efc2caa908b242c6a0d6a2757650654`）；`kanjia-image-v0.36.47.tar.sha256` 83 B；`kanjiad-linux-amd64.sha256` 86 B |
| manifest | commit `3b466d15b16df612f68552d999650a6fb9acfd24`，identity `kanjia v0.36.47 (3b466d1) linux/amd64 go1.26.12`，runner_image_id `sha256:107b92d2…`，in_image_binary `86a027741f8d45181b66f6d76a767250a676c9beb9ff285e41e1080f396bc7ce` |
| tags | v0.36.47 新增；历史 tag 未移动 |

## 三、身份对账（三件套分开核对）

| 对象 | SHA256 / ID | 对账结果 |
|---|---|---|
| 发布独立二进制 `kanjiad-linux-amd64` | `35ee48dc9274c547b25b63e663199e5bde368abfffe2abb8c84034837c9ab6f1` | 与 Release 资产及本地下载校验一致 |
| 镜像内 `/opt/kanjia/kanjiad`（manifest `in_image_binary`） | `86a027741f8d45181b66f6d76a767250a676c9beb9ff285e41e1080f396bc7ce` | 与 manifest 一致 |
| 生产容器内二进制（deploy_guard post 实测） | `86a027741f8d45181b66f6d76a767250a676c9beb9ff285e41e1080f396bc7ce` | 与 manifest `in_image_binary` 一致（guard post PASS） |
| 镜像 tar（下载后本地校验） | `b9e9c657ef1d94b218beee718d9a7cb7dceaf98754646b6e6e3bff7c604431d2` | 与 Release `tar.sha256` 一致 |
| 生产运行镜像 ID | `sha256:0fb9bf23867864f7536a3e3e3f39cf4703699703ef665eb7098532c351564741` | 与 `docker load` 后远端镜像一致；`-version` 显示 `kanjia v0.36.47 (3b466d1)` |
| 上一版本回滚镜像 | `sha256:9c44c12ee11c39cb4aefd263811deaf6a6751d0ea9f216ce8ef35ae1e9f46587`（v0.36.46） | 保留在生产主机 |

## 四、生产核验摘要

- 部署后 `deploy_guard post`：版本、二进制、业务计数（5 相机 / 3 人 / 19 脸 / 3 标签）、DB 完整性、无 ERROR 均 PASS；4 条“录像推进/录像中”FAIL 是脚本不识别 ai_targets 空闲态（KJ-R38-005），非功能故障。
- 人脸错误形状：`POST /api/persons/28/faces {"candidate_id":999999999}` → 400 `{"error":"enroll_failed","message":"这张候选已经过期了"}`；部署后的 `/assets/js/api.js` 含 message 优先逻辑。
- AI 目标录像：6 镜头全部 ai_targets；3 录像镜头 ai_healthy=true/motion_ready=true；8 个 AI 事件（6 人 + 2 宠物）→ 7 个目标段（16608–16613），HEVC 2560×1440 + Opus，ffprobe/解码通过；普通移动 56 个事件不产生段；告警 0；日志无 ERROR。
- 截图：BEFORE 67 + AFTER 67，3 视口流程 ×2，全部 overflow=0（唯一 `face-picker-m320` 39px 为既有问题 KJ-R38-004）。
- 清理：本地删除 runs/r37 与 runs/r38 重目录（273,644,035 B）、`git rm docs/audits/round-37`；生产删除旧镜像 v0.36.45 与 /tmp tar（216,837,632 B）；云端删除 6 个 Round 37 非保护 artifacts（664,038,515 B），剩余 12 个（1,330,405,490 B）。Release 资产未动。

## 五、打包物

- `CODE-REVIEW-PACK-ROUND-38.zip`：44 条目，2,220,470 B。含 `meta/`（repo、release、runs、compare、tags、release-manifest）、`diffs/`（round-38 与 since-v0.36.46 的 patch/stat）、`source/`（本轮改动文件与关键上下文）、`snapshot/`（cmd、internal、scripts、docs、AGENTS.md、CHANGELOG.md、go.mod、go.sum、Dockerfile、docker-compose.yml、.github、README.md；剔除 docs/audits 历史报告）、`README.md`、`manifest.json`（逐文件 bytes/sha256）。ZIP 已做 CRC 与哈希校验、泄露正则扫描通过。
- `KANJIA-UI-ROUND-38-v0.36.47.zip`：134 PNG + 2 flow JSON + index + README + SHA256SUMS，共 139 条目；不入库。
- `face-enrollment-round-38.json`：脱敏证据 JSON（含 cleanup_manifest）。
