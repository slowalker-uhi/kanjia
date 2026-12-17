# v0.36.49 修复 320px 设置 → 人脸页面横向溢出

## 改了什么

- 设置 → 人脸「试一张照片」的镜头下拉框（`select#ftLens`）按最长选项文字撑到 330px，在 320px 宽的手机上把整页撑出 39px 横向滚动；人脸录入弹窗本身已不溢出，但页面仍能横向拖动。
- 新增 CSS：`.chips select { min-width: 0; max-width: 100% }`，下拉框宽度不再超过容器；320px 下整页 `scrollWidth` 等于 320，下拉框宽度收窄到约 126px。

## 验证

- 本地 mock UI harness + 真实 Chrome（320×640）：设置 → 人脸页面 `document.scrollWidth` 320；打开人脸录入弹窗后卡片 `x=6 / width=308 / right=314`，候选网格两列 137px，关闭（Esc）后弹窗移除、页面仍为 320。
- JS 语法/导入、编码检查通过；生产 AFTER 截图与数据见 `docs/audits/round-39/`。
