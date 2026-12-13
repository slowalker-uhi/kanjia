# GitHub 迁移报告（Round 21）

- 迁移时间：2026-12-13（Asia/Shanghai），源仓库只读盘点 09:5x，ref 推送与 Release 重建 10:0x–10:3x
- 源仓库：`lebond2021/kanjia`（public，id 1480852092，创建 `2026-12-02T14:31:29Z`）
- 目标仓库：`slowalker-uhi/kanjia`（public，id 1494827873，创建 `2026-12-13T09:07:07Z`）
- 结论：**迁移完成**，refs 逐条一致、83 个 Release 的 162 个资产全部按大小与 SHA-256 摘要校验后重建，0 失败；源仓库未删除、未改名、未动历史

## 一、为什么不是所有权 Transfer

目标仓库在迁移前就已存在（空库），GitHub 的仓库所有权转移要求目标账号下**没有**同名仓库，且必须由目标账号确认。唯一能满足条件的方式是先删除或改名目标仓库——这条被本轮规则明确禁止（不得为了让迁移通过而删除或改名目标）。

因此采用等价路径：

1. 把 `main` 与全部 tag 推送到目标仓库；
2. 用 API 逐个重建 Release（标题/正文/草稿/预发布状态一致），资产从源仓库下载、校验、再上传；
3. 逐条比对两端 ref，确认无缺失、无移动。

## 二、迁移前的只读盘点

| 项 | 源仓库 |
| --- | --- |
| 可见性 / fork / archived | public / false / false |
| 默认分支 | `main` |
| 分支 | `main` |
| tag | 83 |
| Release | 83（0 draft、0 prerelease） |
| 资产 | 162 个，合计 1,536,204,033 B |
| 资产种类 | `kanjiad-linux-amd64`（78）、`.sha256`（77）、`kanjiad-v0.36.{1,2}-linux-amd64[.sha256]`（4）、安卓 APK（3） |
| 最大单资产 | < 50 MB（全部可经 API 上传） |
| 摘要 | 每个资产都有 `digest`（`sha256:…`） |
| LFS / submodule | 无 |
| Issues / PR / wiki | 0 / 0 / 启用但无内容 |
| Actions | `android.yml`、`ci.yml`、`release.yml` |
| secret 名称 | 仅 `GITHUB_TOKEN`（平台内置），无自定义 secret |
| deploy key / webhook | 无 |

安全扫描：仓库树与 Release 资产里没有生产数据库、截图包、凭据；`.gitignore` 已排除 `runs/`。因此目标仓库设为 public 不构成泄露。

## 三、refs

```
git remote add migrate https://github.com/slowalker-uhi/kanjia.git
git push migrate main
git push migrate --tags
```

`runs/r21/verify_refs.ps1` 对比 `git ls-remote` 两端：**164 个 ref，逐条相同**；`main` 两端都是 `2e39a0efb4faaf1428706ff281686e81d44c8a8d`。目标仓库此前为空，不存在独立提交，也没有 `--mirror` 到非空仓库、`--force`、移动 tag 的动作。

## 四、Release

`runs/r21/migrate_releases.py`：

- 对每个源 Release 调 `POST repos/slowalker-uhi/kanjia/releases`，字段 `tag_name`/`name`/`body`/`draft`/`prerelease`，`make_latest=false` 避免每次重建都改「最新」标记；
- 资产逐个 `GET` 源 `browser_download_url`，校验字节数与 `sha256:` 摘要，再 `gh release upload`；
- 状态写入 `runs/r21/release-migration.json`（每个 tag：created/uploaded/skipped/error），可重入：已存在且资产摘要一致的跳过，缺失的补传；
- 网络在本轮多次出现 `http: server gave HTTP response to HTTPS client`、`schannel: SEC_E_INVALID_TOKEN`，脚本对每个 `gh` 调用做 4 次退避重试，失败项保留在状态文件里下一轮继续。

结果：83 个 Release、162 个资产全部迁移，**0 失败**。迁移完成后目标仓库共 85 个 Release / 166 个资产 / 1,578,129,613 B——比源多出的正是本轮新发布的 v0.36.23 与 v0.36.24（各 20,962,704 B 二进制 + 86 B 校验和，合计 41,925,580 B），差额为 0。

无法复现的平台字段（清单里逐项标注）：

- Release id、`created_at`/`published_at`（重建时间即迁移时间）
- 资产 `created_at`、下载计数
- 「latest」标记的原始时间顺序

## 五、切换与验证

```
git remote set-url origin https://github.com/slowalker-uhi/kanjia.git
git fetch origin --tags
gh repo set-default slowalker-uhi/kanjia
```

- `git remote -v` 两条都是新仓库；后续 `gh` 调用一律显式 `-R slowalker-uhi/kanjia`。
- 迁移**没有**重启生产、没有改版本号、没有动生产配置。
- `AGENTS.md` 新增「二之一、仓库与 CI」：新地址、云优先、禁止自托管 runner、工作流分层、产物按 run id 校验。历史报告里的旧链接保持原样。
- README 的 Release 链接改到新仓库。

## 六、身份与残留

- tag 的 tagger 是本地 git 配置里的 `lebond2021 <83096306+lebond2021@users.noreply.github.com>`，推送账号是 `slowalker-uhi`。这是提交者身份问题（历史作者信息属于既有历史，不改写），不影响仓库归属与权限。
- 旧仓库保持 public、未归档、未删除；它的 83 个 Release 与 tag 原样保留，作为历史来源。
- 旧仓库上 Actions 的 HTTP 422 与新仓库无关；新仓库的真实运行记录见 `docs/CI-ROUND-21.md`。

## 七、残留风险

1. 两个仓库并存，若后续误推旧仓库会产生分叉。缓解：本地 `origin` 已切新仓库，`AGENTS.md` 写明新地址；下一轮巡检会核对 `git remote -v`。
2. 迁移脚本依赖源仓库仍可读；若源仓库将来归档，脚本不可重跑，但迁移已完成，`release-migration.json` 是最终记录。
3. Release 重建后的发布时间是迁移时间，任何按时间排序的外部引用都会看到这个偏移；清单里已标注 `published_at_reproducible: false`。
