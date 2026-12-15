# v0.36.34 — 计数在同一个瞬间自洽，同一次停留只算一个事件

本轮没有新功能开关，改的是「数字可信」和「事件连续」这两件基础事，并把发布门禁移到真正要上线的镜像上。

> v0.36.33 的 tag 触发了新发布流程，但 image 作业在「完成首次运行」那一步失败（同一步里写入 \GITHUB_ENV\ 后，当步的 Python 读不到该变量），因此没有生成 Release；tag 按规则保留在原位。v0.36.34 修复这一步并重新发布。

## 一、计数在同一把锁下自洽

Round 27 的 A 臂出现过 `frames 161 > offers 160`、`infer_ok 34 > infer_start 33`。不是丢帧，是几个独立的原子计数在循环运行期间被逐个读出，快照被撕开。现在 offer、取帧、跳过、推理开始与结束都在同一把锁下记账，`/api/ai/status` 也在同一把锁下读，并新增两个瞬时量：

- `processing`：已取走、尚未归类（跳过或送检）的帧；
- `in_flight`：已开始、尚未返回的推理。

三条等式对任何一次快照都成立：

```
offers == frames + replaced + pending
frames == skipped_still + infer_start + processing
infer_start == infer_ok + infer_fail + in_flight
```

`conservation` 数组逐路给出结论与断掉的那一条。

## 二、同一次停留不再拆成两个事件

补检每 10 秒确认一次静止的人，但静态过滤与两遍确认会让两次确认之间出现长于 20 秒合并窗的空洞，Round 27 的 B 臂因此在同一个静止段里写出了 23 和 25 两个事件。现在只要这一帧带着**开放事件已知的匿名轨迹号**，间隔超过合并窗也会继续并入同一事件（仍受 120 秒最大跨度限制）；没有轨迹号时沿用原来的时间规则，两个不同访客仍然不会被合并。

## 三、人脸资格显式化

`faces_quarantined` 一直被读成「已排除」，而 legacy 状态下空指纹向量仍参与匹配。状态接口新增 `faces_eligibility`：`total / usable / legacy / incompatible / excluded / legacy_usable`，旧字段保留兼容。不确认模型、不重算、不删样本、不改阈值。

## 四、发布：先测要上线的那个镜像，再一次性发齐五个资产

- `release.yml` 改为三个 job：`linux-amd64`（测试+二进制）、`image`（BuildKit 导出 → 载入 → 用全新数据目录起容器 → 完成首次运行改密 → 对这个容器跑七路由页面烟测）、`publish`（依赖前两者）。
- `publish` 先建 **draft** Release，上传五个资产（二进制、其校验和、镜像 tar、其校验和、清单），核对草稿上恰好五个资产后才 `gh release edit --draft=false`。
- `image.yml` 不再由 tag 触发，避免同一个 tag 构建两次镜像。

## 五、验证

- 真实动态视频（CC BY-SA 4.0 板球比赛片段，1920×1080）对照：门控与补检两臂结果一致——连续运动场景下 `skipped_still 0`，补检从不触发；`infer_start 161`、`infer_ok 161`，三条等式成立。这是一条负结果：补检只在门控真的跳过帧时才有意义。
- v0.36.30 归档 + `kanjia-20261214-164031.db` 在隔离容器里起过一次：健康 200（660 ms）、库前后计数一致、无迁移，七个路由页面烟测全部通过。
- 单元测试：`TestTheCountersBalance`（含在途推理快照）、`TestOpenRowIsExtendedOnlyByItsOwnObjects`（同轨迹跨间隔继续、超过最大跨度新起）、`TestFaceEligibilityNamesTheBuckets`。

## 六、限制

- 真实视频的逐框标注、多人交叉/遮挡、误报率仍 NOT_RUN；本轮的真实视频只验证了门控行为与事件连续性。
- 六路并发、主辅码流原型未完成。
- 人脸识别准确率 NOT_RUN（无经同意的标注样本）。
