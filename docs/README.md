# 用药管理 · 文档索引

> 当前为 v1.2 定稿。应用名、协作模型、通知通道、AI、调整、地点均已确认，且已在飞牛真机验证到 v0.1.37。
> 测试用例见 [测试用例文档](05-test-cases.md)，一键执行：`./scripts/e2e-test.sh`。

## 阅读顺序

| 顺序 | 文档 | 回答的问题 |
|---|---|---|
| 1 | [需求规格说明书](01-requirements-spec.md) | 做什么、角色权限、P0/P1、验收 |
| 2 | [概要设计](02-high-level-design.md) | 用药本上下文、模块、关键流程、部署 |
| 3 | [详细设计](03-detailed-design.md) | 表结构、API、算法、AI、通知、安全、测试 |
| 4 | [UI/UX 交互分册](04-ui-ux-spec.md) | 长什么样、怎么点、手机端验收 |
| 5 | [测试用例](05-test-cases.md) | 怎么测：可执行用例清单 + 一键脚本 + 最近一次结果 |
| 6 | [剂量变更更正历史出库设计](06-剂量变更更正历史出库设计.md) | 改剂量怎么把历史出库与库存一起改对：需求拍板、算法、撤销与验收 |
| 7 | [历史计划补出库与药品停用设计](07-历史计划补出库与药品停用设计.md) | 历史计划补出库提示与执行、一周无计划提醒、药品启用/停用 |

## 一页结论

- **产品**：围绕「用药本」的家庭协作用药管理工具：药品、库存、计划、打卡、调整、地点、处方、提醒、统计。
- **协作**：一个账号多本；邀请链接/邀请码/二维码；管理员/监护人/成员三级权限。
- **技术**：smallgo 实例；Go/Gin/GORM/SQLite；Vue 3/TS/Vite；全新前端设计系统。
- **端口/包名**：8913 / techfunway-medcare。
- **核心闭环**：用药本 → 药品/库存/地点 → 计划 → 今日事件 → 完成/漏服/调整 → 提醒 → 统计。
- **AI**：处方图片 → 结构化草稿 → 人工确认 → 创建药品/计划；不自动建数据。
- **通知**：邮件、钉钉、飞书；成员级 fan-out + 合并 + 重试。
- **体验**：手机优先、用药本切换、底部标签栏、底部弹层、自定义日期/时间/下拉、无原生弹窗、PWA。
- **隐私**：数据本地 SQLite；处方原图默认不存；通知/AI 密钥加密；匿名统计不含用药数据。

## 已确认结论

1. 应用名「用药管理」、核心概念「用药本」、仓库 medcare、包名 techfunway-medcare、端口 8913。
2. 多用药本 + 邀请协作：管理员/监护人/成员三级权限，管理员可转交，成员只能查看与提醒用药。
3. 通知通道：邮件、钉钉、飞书；不做 QQ。
4. AI 处方识别：OpenAI 兼容接口，人工确认后落库，原图默认不保存；支持处方笺与收费凭据两种单据。
5. 结果类型：完成、漏服、医生调整、自己调整；scope=event 可撤销，改计划的调整不可撤销。
6. 注射/输液地点：地点库、计划绑定、单次覆盖、地址复制与地图链接。
7. 手机端交互：顶部用药本切换器 + 底部 5 标签 + 内容页浮动按钮。
8. 主题：亮色/暗色/跟随系统 + 5 套配色，默认温润药本。

## UI 方案样稿

5 套风格样稿在 `design/templates/index.html`，详见 [design/README.md](../design/README.md)。
**已选定方案 A（温润药本）作为默认主题**，其余 4 套作为可选配色保留在设置页。

## 界面预览（演示数据，375×667 与 1440×900 实测）

> 演示账号与数据均为虚构（用药人「李奶奶」，监护人「guardian」），不含任何真实用药信息。

| 步骤 | 截图 |
|---|---|
| ① 登录 | ![登录](screenshots/demo/01-login.png) |
| ② 今日安排 | ![今日](screenshots/demo/02-today.png) |
| ③ 打卡完成 | ![完成](screenshots/demo/03-today-completed.png) |
| ④ 单次用药操作 | ![事件](screenshots/demo/04-event-sheet.png) |
| ⑤ 计划列表 | ![计划](screenshots/demo/05-plans.png) |
| ⑥ 新建计划 | ![新建](screenshots/demo/06-plan-new-select.png) |
| ⑦ 自定义时间选择器 | ![时间](screenshots/demo/07-time-picker.png) |
| ⑧ 药品库存 | ![药品](screenshots/demo/08-medicines.png) |
| ⑨ 药品详情与批次 | ![详情](screenshots/demo/09-medicine-detail.png) |
| ⑩ 依从性统计 | ![统计](screenshots/demo/10-stats.png) |
| ⑪ 注射地点库 | ![地点](screenshots/demo/11-locations.png) |
| ⑫ 用药本切换 | ![用药本](screenshots/demo/12-books.png) |
| ⑬ 成员与邀请（管理员可转交管理） | ![成员](screenshots/demo/13-members-invite.png) |
| ⑭ 外观主题 | ![主题](screenshots/demo/14-settings-theme.png) |
| ⑮ 暗色模式 | ![暗色](screenshots/demo/15-today-dark.png) |
| ⑯ 处方识别 | ![处方](screenshots/demo/16-prescriptions.png) |
| ⑰ 通知中心 | ![通知](screenshots/demo/17-inbox.png) |
| ⑱ 我的 | ![我的](screenshots/demo/18-profile.png) |
| ⑲ 成员视角：只能查看与提醒用药 | ![成员视角](screenshots/demo/19-member-today.png) |
| ⑳ 成员视角：单次用药只有提醒按钮 | ![成员提醒](screenshots/demo/19b-member-sheet.png) |
| ㉑ 成员视角：只能邀请成员 | ![成员邀请](screenshots/demo/19c-member-invite.png) |
| ㉒ 桌面端今日 | ![桌面今日](screenshots/demo/20-desktop-today.png) |
| ㉓ 桌面端统计 | ![桌面统计](screenshots/demo/21-desktop-stats.png) |
| ㉔ 桌面端药品 | ![桌面药品](screenshots/demo/22-desktop-medicines.png) |
| ㉕ 批量补记入口（v0.5.0 新增） | ![补记入口](screenshots/demo/23-backfill-entry.png) |
| ㉖ 批量补记弹层（v0.5.0 新增） | ![补记弹层](screenshots/demo/24-backfill-sheet.png) |
| 飞牛真机·网关登录 | ![飞牛登录](screenshots/nas-gateway-login.png) |

5 套主题样稿见 [design/README.md](../design/README.md)。

## 变更记录

| 日期 | 版本 | 说明 |
|---|---|---|
| 2026-11-03 | v0.1 | 初稿：单账号、钉钉+邮件、基础用药管理 |
| 2026-11-03 | v0.2 | 改名「用药管理」；多用药本+邀请协作；飞书；处方 AI；完成/漏服/医生/自己调整；注射输液地点 |
| 2026-11-03 | v1.0 | 按确认定稿：应用名用药管理、默认监护人、飞书、移除 QQ；进入开发准备 |
| 2026-11-03 | v1.1 | 按开发落地情况补充实现说明（UTC 时间、创建计划跳过已过时间点、自定义日期/时间选择器、FAB 仅内容页） |
| 2026-11-05 | v1.2 | 真机验证到 v0.1.37：飞牛网关登录、三种通知渠道、处方笺与收费凭据识别、药盒与缴费单拍照识别；补充主题与收费单预览图 |