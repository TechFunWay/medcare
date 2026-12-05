# 用药管理 · 概要设计

| 项目 | 内容 |
|---|---|
| 对应需求 | docs/01-requirements-spec.md |
| 文档版本 | v1.0（已确认） |
| 编写日期 | 2026-11-03 |
| 技术基线 | smallgo（Go 1.25+ / Gin / GORM / SQLite / Vue 3 / TypeScript / Vite） |
| 默认端口 | 8913 |
| 包名 | techfunway-medcare |
| 前端策略 | 全新设计系统与全新页面，不复用 smallgo 现有 UI 主题 |

---

## 1. 设计目标与约束

### 1.1 目标

1. **协作优先**：以「用药本」为数据边界，支持多成员、邀请、角色和成员级通知。
2. **不忘**：事件生成、提醒、逾期、漏服、调整形成闭环，任何成员都能接着管。
3. **录入快**：处方图片经 AI 提取为结构化草稿，人工确认后落库。
4. **可追溯**：完成、漏服、医生调整、自己调整、库存变动、成员变更都可回看。
5. **可维护**：复用 smallgo 的认证、用户、配置、备份、审计、实时通道、调度器；业务按领域拆分。
6. **移动优先**：375px 宽为第一设计基准；底部标签栏、底部弹层、手势、PWA；桌面是增强布局。
7. **安全**：成员隔离、密钥加密、处方私有、邀请凭证不可滥用、外部 Webhook 防 SSRF。

### 1.2 硬约束

- smallgo 实例仓库：Go module 为 smallgo/server，框架层与 smallgo 基线一致。
- 飞牛包名 techfunway-medcare；网关前缀 /app/techfunway-medcare；数据目录 techfunway-medcare。
- 默认端口 8913；config.go、app.json、fnpack/manifest、向导、docker-compose 全部一致。
- 前端禁止 alert/confirm/prompt；禁止原生日期/时间/下拉弹层。
- 手机端禁止大半径模糊无限动画、固定背景、实时毛玻璃；输入字号 ≥16px。
- 通知密钥、SMTP 密码、AI Key 加密；日志脱敏。
- 备份可恢复，支持本地上传 .db；处方原图保存时随数据库备份。
- 所有业务数据带 book_id；先校验成员身份再查数据。

---

## 2. 设计原则

| 原则 | 落地方式 |
|---|---|
| 用药本即租户 | 所有业务表带 book_id；接口路径嵌套 /books/:bookId；中间件解析成员角色 |
| 角色最小权限 + 逐格授权 | 三级角色只给默认勾选；接口按「`模块:动作`」逐格校验，查看也是一格（`requirePermission`）|
| 邀请凭证安全 | 随机 token 只存哈希；有效期、次数、撤销；加入幂等 |
| 事务边界清晰 | 完成+扣库存+取消提醒；调整计划+重排事件+记录快照；AI 确认+建药品/计划 |
| 幂等优先 | 事件唯一键；完成/漏服/调整幂等；通知任务幂等键 |
| 外部调用隔离 | AI/SMTP/Webhook 调用不在数据库事务内 |
| 成员级通知 | 每个成员独立渠道、独立订阅；任务按成员 fan-out |
| AI 只做提取 | 不自动建数据；人工确认；低置信度标记；不做医疗判断 |
| 手机优先 | 底部标签栏 + 底部弹层 + 手势；桌面增强 |
| 安全默认 | 越权 404；密钥不回显；处方无公开 URL；Webhook 白名单/SSRF 防护 |

---

## 3. 系统上下文

~~~mermaid
flowchart LR
    U[用药人/监护人/陪护] -->|手机/桌面浏览器| W[Vue 3 SPA / PWA]
    W -->|同源 /api| A[Go API 服务]
    A --> DB[(SQLite WAL)]
    A --> S[进程内调度器]
    S --> A
    A -->|HTTPS| AI[AI 视觉服务（可配置）]
    A -->|HTTPS| DT[钉钉群机器人]
    A -->|HTTPS| FS[飞书群机器人]
    A -->|SMTP/TLS| MAIL[邮件服务]
    A -->|SSE| W
    A -->|统一网关| G[飞牛 fnOS 网关]
    G --> W
    A -->|备份/恢复| F[(数据目录 backups/)]
    A -.->|匿名设备统计| P[科技智趣坊门户]
~~~

### 3.1 部署上下文

- 飞牛 fpk：主入口统一网关（type: url + protocol: "" + gatewayPrefix + gatewaySocket + url: /app/techfunway-medcare），新页面打开。
- Docker：暴露 8913，挂载数据卷。
- 裸二进制：./medcare -port 8913 -data-dir ./data -web-dir ./static/dist。
- 开发：后端 8913，前端 Vite 3000，代理 /api、/uploads 到 8913。

---

## 4. 逻辑架构

~~~text
┌──────────────────────────────────────────────────────────────┐
│ 表现层（Vue 3 / TS / Pinia / Vue Router / ECharts）           │
│ 今日 · 计划 · 药品 · 统计 · 我的 · 用药本 · 成员 · 处方       │
└──────────────────────────┬───────────────────────────────────┘
                           │ /api/medcare/books/:bookId/*
┌──────────────────────────▼───────────────────────────────────┐
│ 接口层（Gin handlers）                                        │
│ 认证 → 用药本成员中间件 → 能力校验 → 参数校验 → DTO → 审计   │
└──────────────────────────┬───────────────────────────────────┘
┌──────────────────────────▼───────────────────────────────────┐
│ 领域服务层                                                    │
│ BookService · MemberService · InviteService ·                 │
│ CatalogService · InventoryService · LocationService ·         │
│ PlanService · ScheduleService · EventService ·                │
│ PrescriptionService · NotificationService · StatsService      │
└──────────────────────────┬───────────────────────────────────┘
┌──────────────────────────▼───────────────────────────────────┐
│ 基础设施层                                                    │
│ GORM/SQLite · 调度器 · SSE Broker · 加密 · AI Client          │
│ 钉钉/飞书/邮件 Provider · smallgo 公共能力                     │
└──────────────────────────────────────────────────────────────┘
~~~

### 4.1 用药本上下文

- 所有业务接口使用 /api/medcare/books/:bookId/...。
- 中间件 RequireBookMember 解析 bookId，查询 book_members；非成员 404；把 bookID、bookRole、member 放入 context。
- 读接口按「模块:查看」校验、写接口按「模块:新增/修改/删除」校验：三级角色只给默认勾选，管理员可对每人改成任意组合（`today:view`、`medicine:delete` 等 22 格；一格都不勾＝只挂着成员身份，什么都看不到）。
  判定集中在 `resolveBookMember`：非成员 404，角色不足 403，缺能力 403 并说明缺哪项。
- 任何 service 查询都必须带 book_id，不能只凭 user_id。
- 用户级资源（通知渠道、个人偏好）不放在 book 下，但发提醒时与 book 成员订阅组合。

### 4.2 分层规则

- handler 不写复杂 SQL；只做参数/权限/响应。
- service 接收 context、bookID、actorUserID、DTO；不依赖 gin.Context。
- 外部调用（AI/SMTP/Webhook）只通过 Provider/Client 接口。
- 写操作返回更新后的 DTO；前端不猜状态。
- 领域错误 sentinel error；handler 统一映射 HTTP 与业务码。

---

## 5. 模块划分

### 5.1 后端模块

| 模块 | 职责 | 关键文件（规划） |
|---|---|---|
| 应用注册 | App、模型、路由、调度 | server/medcare/register.go |
| 用药本 | 创建/编辑/归档/删除/转让/切换上下文 | book_service.go |
| 成员 | 列表、角色、逐人能力、移除、退出、通知订阅 | member_service.go |
| 邀请 | 创建/撤销/预览/加入、token 哈希 | invite_service.go |
| 药品目录 | 药品 CRUD、归档、搜索 | medicine_service.go |
| 库存 | 批次、FEFO、调整、流水、预警 | inventory_service.go |
| 地点 | 地点库、计划/事件快照 | location_service.go |
| 计划 | CRUD、频率、状态、调整 | plan_service.go、adjustment_service.go |
| 日程生成 | 滚动窗口、唯一键、批量插入 | schedule_generator.go |
| 执行 | 完成/撤销/漏服/跳过/稍后 | event_service.go |
| 处方 AI | 上传、AI 提取、草稿、确认录入 | prescription_service.go、ai_client.go |
| 通知 | 3 渠道、fan-out、任务、重试、合并 | notification_service.go、provider_*.go |
| 统计 | 概览、趋势、维度、调整原因 | stats_service.go |
| 实时 | 修订号、SSE、跨端同步 | realtime.go |
| 管理后台 | SMTP/AI 配置、投递日志、健康 | handlers_admin.go |
| 备份恢复 | 上传校验、恢复前快照、恢复 | backup_upload.go、restore.go |

### 5.2 前端模块

| 模块 | 职责 |
|---|---|
| app/ | 启动、路由、PWA、全局 Provider |
| design/ | 设计令牌、全局样式、动效 |
| components/base/ | Button、Input、Sheet、Dialog、Toast、Picker、Tabs、Switch、Stepper、Skeleton、EmptyState |
| components/domain/ | BookSwitcher、MemberAvatar、MedicineCard、PlanCard、DoseEventCard、OutcomeSheet、AdjustSheet、LocationPicker、AdherenceRing、TimelineGroup |
| pages/today/ | 今日、日期切换、逾期、下一项 |
| pages/books/ | 用药本列表、创建、设置、成员、邀请、加入 |
| pages/plans/ | 计划列表、日历、创建/编辑、调整记录 |
| pages/medicines/ | 药品列表、详情、入库、调整、流水 |
| pages/prescriptions/ | 上传、识别中、确认录入、历史 |
| pages/locations/ | 地点库、地址、地图链接 |
| pages/stats/ | 概览、趋势、热力图、维度 |
| pages/profile/ | 资料、设置、渠道、关于、管理入口 |
| pages/inbox/ | 通知中心 |
| pages/admin/ | 用户、配置、备份、投递、审计 |
| stores/ | auth、book、today、plans、medicines、stats、notifications、preferences、ui |
| api/ | 按领域拆分、统一错误映射 |
| utils/ | 日期/时区、存储键、网关、SSE、震动、地图链接 |

---

## 6. 关键流程

### 6.1 创建用药本并邀请

~~~mermaid
sequenceDiagram
    participant A as 所有者
    participant UI as 前端
    participant API as Book/Invite API
    participant DB as SQLite
    participant B as 受邀人
    A->>UI: 创建用药本（名称/用药人/关系/时区）
    UI->>API: POST /books
    API->>DB: 事务：medication_books + book_members(owner)
    A->>UI: 邀请（角色/有效期/次数）
    UI->>API: POST /books/:id/invites
    API->>DB: 生成随机 token，只存 hash
    API-->>UI: 返回链接/邀请码/二维码
    A-->>B: 分享链接/邀请码
    B->>UI: 打开 /join?token=...
    UI->>API: GET /invites/:token（登录后）
    API-->>UI: 用药本名/用药人/角色/有效期
    B->>API: POST /invites/:token/join
    API->>DB: 事务：校验 token/次数/有效期 + 创建 book_members + used_count++
    API-->>B: 返回用药本
~~~

要点：

- token 32 字节随机，base64url；数据库只存 SHA-256。
- 默认 7 天有效、最多 10 次；管理员/监护人可撤销任意邀请，成员只能撤销自己生成的。
- 加入幂等：已是成员直接返回用药本，不再增加 used_count。
- 非成员访问 book_id 一律 404。

### 6.2 处方 AI 识别与确认

~~~mermaid
sequenceDiagram
    participant U as 监护人
    participant UI as 前端
    participant API as Prescription API
    participant AI as AI 视觉服务
    participant DB as SQLite
    U->>UI: 拍照/上传处方
    UI->>API: POST /books/:id/prescriptions/recognize
    API->>API: 校验成员/角色/文件类型/大小
    API->>AI: 图片 + 结构化提取提示
    AI-->>API: JSON 草稿（药品/剂量/频率/疗程/置信度）
    API->>API: Schema 校验 + 频率解析 + needs_review 标记
    API->>DB: 保存 prescription_imports（原图默认不存）
    API-->>UI: 草稿 + import_id
    U->>UI: 逐项编辑/匹配已有药品/选择开始日期
    UI->>API: POST /prescriptions/:id/confirm
    API->>DB: 事务：创建药品 + 计划 + 记录 confirmed_json
    API-->>UI: 创建结果 + 去入库引导
~~~

要点：

- AI 只做提取，不做诊断；禁止自动创建。
- 低置信度/缺失/无法解析字段必须人工确认。
- 原图默认不保存；保存时 AES-GCM 存 BLOB，随 DB 备份。
- AI 失败/超时可重试；手动录入始终可用。

### 6.3 计划生成与调整

~~~mermaid
sequenceDiagram
    participant U as 成员
    participant API as Plan/Adjust API
    participant DB as SQLite
    U->>API: POST /plans（药品/剂量/频率/地点/日期）
    API->>DB: 事务：创建 plan + 生成未来 60 天事件 + 通知任务
    U->>API: 事件上「医生调整/自己调整」
    API->>API: 校验角色/范围/变更
    API->>DB: 事务：更新 plan（from_now/pause/end）+
                   取消未来事件/任务 + 重新生成 +
                   写 plan_adjustments + 标记当前事件 skipped
    API-->>U: 调整前后摘要 + 影响范围
~~~

要点：

- 仅本次：不改计划，只标记当前事件 skipped + 记录。
- 从这次起：更新计划，只重排未来未完成事件；历史不变。
- 暂停/结束：计划状态变化，未来事件/任务取消。
- 调整记录包含 before_json/after_json、操作者、原因、医生/医院（如填）。

### 6.4 完成与库存

~~~mermaid
sequenceDiagram
    participant U as 成员
    participant API as Event API
    participant DB as SQLite
    participant N as Notification
    U->>API: POST /dose-events/:id/complete
    API->>DB: 事务：锁定事件 + 权限校验
    alt 已完成
        API-->>U: 返回当前状态（幂等）
    else 待完成/漏服
        API->>DB: FEFO 扣批次 + stock_movements + allocations
        API->>DB: 更新 done/completed_at + 取消该事件所有成员任务
        API->>N: 发布 realtime 数据变更
        API-->>U: 库存变化 + 可撤销
    end
~~~

要点：

- 完成扣库存；漏服/跳过/调整不扣。
- 任一成员完成后，取消该事件所有成员未发送的通知任务。
- 库存不足允许确认后完成；过期批次不自动扣。
- 撤销按 allocation 原路恢复。

### 6.5 成员级通知 fan-out

~~~mermaid
sequenceDiagram
    participant E as 事件生成
    participant DB as SQLite
    participant W as Dispatcher
    participant P as Provider
    participant M as 成员
    E->>DB: 查 book_members(notifications_enabled=1)
    E->>DB: 每个成员至少建站内任务；再按启用渠道追加外部任务
    W->>DB: claim 到期任务（sending）
    W->>DB: 按 recipient/book/channel/90s 合并
    W->>P: 发送（事务外，超时）
    alt 成功
        W->>DB: sent + attempt
        W->>M: SSE 站内通知
    else 可重试
        W->>DB: retry + 退避
    else 永久失败
        W->>DB: failed + 错误摘要
    end
~~~

要点：

- 任务按成员 fan-out；成员之间不共享渠道。
- 同一成员/用药本/渠道 90 秒合并。
- 任一成员完成/漏服/调整后，取消该事件所有未发送任务。
- 外部失败不影响站内与打卡。
- 成员关闭该用药本提醒后，取消其待发送任务。

---

## 7. 部署架构

### 7.1 端口与包名

| 位置 | 值 |
|---|---|
| 默认端口 | 8913 |
| config.go -port 默认 | 8913 |
| app.json port / fnos.service_port | 8913 |
| fnpack/manifest service_port | 8913 |
| fnpack/wizard wizard_service_port | 8913 |
| docker-compose.yml | 8913:8913 |
| Dockerfile | EXPOSE 8913；健康检查 8913 |
| 前端 Vite 代理 | http://localhost:8913 |
| 包名 | techfunway-medcare |
| 网关前缀 | /app/techfunway-medcare |
| 数据目录 | techfunway-medcare |

### 7.2 飞牛入口

~~~json
"techfunway-medcare.main": {
  "type": "url",
  "protocol": "",
  "gatewayPrefix": "/app/techfunway-medcare",
  "gatewaySocket": "app.sock",
  "url": "/app/techfunway-medcare"
}
~~~

- 主入口新页面打开，不使用 iframe 内嵌窗口。
- 隐藏入口 techfunway-medcare.FnOSLogin 指向 /app/techfunway-medcare/fnos-entry.html。
- 打包脚本校验包名、入口 ID、网关前缀、type=url、protocol=""、向导端口。

### 7.3 运行形态

| 形态 | 数据目录 | 访问 |
|---|---|---|
| 飞牛 fpk | /vol.../techfunway-medcare | 统一网关 |
| Docker | /app/data | http://NAS:8913 |
| 裸二进制 | ./data | http://localhost:8913 |

### 7.4 配置项

| 配置 | 默认 | 说明 |
|---|---|---|
| PORT | 8913 | 监听端口 |
| DATA_DIR | ./data | 数据目录 |
| MEDCARE_DATA_KEY | 空 | 覆盖密钥派生 |
| TZ | Asia/Shanghai | 进程时区 |
| UPDATE_REPO | medcare | 自更新仓库 |

---

## 8. 数据架构概览

### 8.1 实体关系

~~~mermaid
erDiagram
    USER ||--o{ BOOK_MEMBER : joins
    MEDICATION_BOOK ||--o{ BOOK_MEMBER : has
    MEDICATION_BOOK ||--o{ BOOK_INVITE : invites
    MEDICATION_BOOK ||--o{ MEDICINE : owns
    MEDICATION_BOOK ||--o{ CARE_LOCATION : has
    MEDICATION_BOOK ||--o{ PLAN : has
    MEDICATION_BOOK ||--o{ PRESCRIPTION_IMPORT : has
    MEDICINE ||--o{ MEDICINE_BATCH : has
    MEDICINE ||--o{ STOCK_MOVEMENT : logs
    MEDICINE ||--o{ PLAN : referenced_by
    CARE_LOCATION ||--o{ PLAN : at
    PLAN ||--o{ DOSE_EVENT : generates
    PLAN ||--o{ PLAN_ADJUSTMENT : adjusts
    DOSE_EVENT ||--o{ STOCK_ALLOCATION : consumes
    DOSE_EVENT ||--o{ NOTIFICATION_JOB : triggers
    USER ||--o{ NOTIFICATION_CHANNEL : configures
    NOTIFICATION_CHANNEL ||--o{ NOTIFICATION_JOB : delivers
    NOTIFICATION_JOB ||--o{ NOTIFICATION_ATTEMPT : attempts
    USER ||--o{ IN_APP_NOTIFICATION : receives
~~~

### 8.2 表清单

| 表 | 说明 |
|---|---|
| medication_books | 用药本 |
| book_members | 成员与角色、通知订阅 |
| book_invites | 邀请链接/邀请码 |
| medicines | 药品 |
| medicine_batches | 批次库存 |
| stock_movements | 库存流水 |
| stock_allocations | 完成扣减明细 |
| care_locations | 地点库 |
| plans | 用药计划 |
| plan_adjustments | 医生/自己调整记录 |
| dose_events | 用药事件 |
| prescription_imports | 处方识别记录 |
| notification_channels | 成员个人通知渠道 |
| notification_jobs | 持久化投递任务（按成员 fan-out） |
| notification_attempts | 投递尝试 |
| in_app_notifications | 站内通知 |
| user_preferences | 用户级偏好 |
| system_notification_config | SMTP/公网地址 |
| system_ai_config | AI 服务配置 |

> 字段、索引、约束见详细设计第 3 章。

### 8.3 数据保留

- 用药事件、库存流水、计划、调整记录：永久。
- 通知任务/尝试/站内通知：默认 180 天。
- 处方识别记录：默认 180 天；原图按用户选择，随数据库。
- 备份：smallgo 保留策略，默认 7 份。
- 审计：smallgo 统一保留。

---

## 9. 前端架构

### 9.1 设计系统

- 品牌：用药管理；主色鼠尾草绿，辅色杏橙，背景暖米白；深色墨绿黑。
- 形状：16/20/28px 圆角；细边框 + 柔和阴影；不用大面积玻璃拟态。
- 字体：系统字体栈；数字等宽。
- 动效：150–220ms 合成属性；完成勾选一次；无无限背景动画。
- 图标：线性；药品/注射/输液/药本/地点/处方/图表有独立语义。

### 9.2 布局

- 手机：安全区 + 顶部用药本切换器 + 内容 + 底部 5 标签（今日/计划/药品/统计/我的）+ 中央浮动按钮。
- 用药本切换器：显示当前用药本名 + 用药人；点开底部弹层切换/管理/创建。
- 桌面：左侧 232px 导航 + 顶部栏 + 内容最大 1240px；今日两列。
- 平板：可折叠侧栏。

### 9.3 路由

| 路径 | 页面 |
|---|---|
| /login /register | 登录/注册 |
| /join | 接受邀请 |
| /books | 用药本列表/创建 |
| /books/:id/settings | 用药本设置 |
| /books/:id/members | 成员与邀请 |
| /today | 今日（当前用药本） |
| /plans /plans/new /plans/:id | 计划 |
| /medicines /medicines/new /medicines/:id | 药品 |
| /prescriptions /prescriptions/new /prescriptions/:id | 处方识别 |
| /locations | 地点库 |
| /stats | 统计 |
| /inbox | 通知中心 |
| /profile /settings /settings/channels | 我的/设置/渠道 |
| /admin/* | 管理后台 |

### 9.4 状态管理

- authStore：用户、登录态、网关标识。
- bookStore：我的用药本、当前 bookId、角色、切换、刷新。
- todayStore / planStore / medicineStore / statsStore / notificationStore / preferencesStore / uiStore。
- 服务端数据为准；写成功后用 DTO 更新并失效相关 store；SSE 只做信号。
- 当前 bookId 持久化到 medcare.current_book；切换后用新 bookId 重新拉取。

### 9.5 实时同步

- 应用级 SSE：GET /api/medcare/stream?book_id=...；带 client_id。
- 事件类型：connected、data.changed、notification.created。
- 兜底：GET /api/medcare/revision?book_id=... 每 20 秒 + 回前台比对。
- 发起标签页通过 X-Client-Id 跳过自己的回声。
- 多成员同时操作：以服务端版本号/事务结果为准；冲突提示刷新。

### 9.6 PWA

- manifest：名称/短名称/图标/standalone/theme_color/start_url。
- Service Worker 只缓存壳与静态资源，不缓存 API/处方图。
- 安装引导：iOS 分享菜单；Android beforeinstallprompt；自定义底部弹层。
- 安全区、键盘、横屏适配。

---

## 10. 非功能设计

### 10.1 并发与一致性

- SQLite MaxOpenConns=1、WAL、外键。
- 完成/调整使用事务 + 版本号；防双击重复扣库存/重复重排。
- 通知任务 claim 短事务 + worker_id + locked_at；外部调用在事务外。
- 邀请加入在事务内校验并增加 used_count，防超次数。
- 单实例部署；多实例不在 P0。

### 10.2 性能

- 关键索引：dose_events(book_id, scheduled_at)、dose_events(book_id,status,scheduled_at)、plans(book_id,status)、notification_jobs(status,run_at)、book_members(user_id)。
- 列表分页；统计 366 天上限；图表聚合。
- 前端路由懒加载；ECharts 异步；图片懒加载；骨架屏。
- 事件生成批量插入；AI 图片压缩到最长边 1600px。

### 10.3 可靠性

- 通知任务持久化；失败重试；发送前检查事件状态。
- 渠道连续失败 5 次标记 error；测试成功后恢复。
- 库存每日对账。
- 备份自动 + 恢复前快照。
- AI 超时/失败可重试；不阻塞手动录入。

### 10.4 安全

- 通知/AI/SMTP 密钥 AES-256-GCM；密钥由 jwt_secret + 固定盐派生，或 MEDCARE_DATA_KEY 覆盖。
- 钉钉/飞书官方域名白名单；外部 Webhook 调用做 SSRF 防护。
- 邀请 token 哈希 + 过期 + 次数 + 撤销。
- 处方图片私有；不生成公开 URL；保存时加密。
- 越权 404；所有查询带 book_id + 成员校验。
- 前端不使用 v-html 渲染用户输入；通知内容转义。
- AI 输出 JSON Schema 校验；图片中指令视为数据。

### 10.5 可观测性

- 结构化日志：模块、book_id、actor_id（脱敏）、操作、耗时、错误码。
- 通知成功率/失败原因 Top N。
- AI 调用次数/耗时/失败率（不记录内容）。
- 健康检查 /api/health。
- 管理后台展示调度器/队列/AI 状态（P1）。

---

## 11. 关键设计决策（ADR）

| 决策 | 选择 | 原因 | 代价 |
|---|---|---|---|
| 数据边界 | 用药本（book）而非用户 | 支持多本、多人协作、成员级通知 | 所有表带 book_id，权限更复杂 |
| 角色 | 管理员/监护人/成员 | 兼顾“参与管理”和“只读协作” | 前端/服务端都要角色矩阵 |
| 邀请 | 链接 + 6 位码 + 二维码，token 哈希 | 分享方便；可撤销/限额 | 需要额外邀请表与页面 |
| 通知 | 3 渠道 + 成员 fan-out | 满足家庭多成员 | 任务量随成员×渠道增长 |
| AI | OpenAI 兼容视觉接口，人工确认 | 兼容多家；可控 | 需要管理员配置与隐私告知 |
| 处方原图 | 默认不存，可选加密 BLOB | 隐私 + 备份完整 | DB 可能变大 |
| 地点 | 用药本地点库 + 事件快照 | 复用地址，历史可追溯 | 计划/事件多一层引用 |
| 调整 | plan_adjustments 快照 | 医生/自己调整可回看 | 需要 before/after JSON |
| 频率 | 策略函数 | 易扩展 | 生成逻辑需要严格测试 |

---

## 12. 风险与对策

| 风险 | 影响 | 对策 |
|---|---|---|
| AI 识别错误/幻觉 | 录错药名/剂量 | 人工逐项确认；低置信度高亮；不自动创建；可编辑 |
| 处方隐私泄露 | 敏感健康数据外泄 | 默认不存原图；加密保存；私有访问；AI 告知 |
| 邀请链接泄露 | 非可信者加入 | 有效期/次数/撤销；角色限制；审计；可移除 |
| 成员权限绕过 | 数据被越权修改 | 服务端能力校验（book_id + 成员 + 能力键）；`scripts/verify-permissions.sh` 逐项验收 |
| 通知 fan-out 过多 | 消息轰炸/任务膨胀 | 每成员每本开关；90 秒合并；渠道限流 |
| AI 服务不可用 | 识别失败 | 超时/重试；手动录入；不阻塞打卡 |
| 地点地址隐私 | 地址泄露 | 仅成员可见；通知可选；不进入匿名统计 |
| 多成员并发完成 | 重复扣库存 | 事务 + 版本号 + 幂等；完成后取消任务 |
| 备份缺处方图 | 恢复后看不到原图 | 原图加密存 DB，随备份 |

### 12.1 既有应用踩坑规避清单

| 踩坑 | 规避措施 |
|---|---|
| 端口冲突/向导默认端口残留 | 全部 8913；逐项核对 config/app.json/manifest/wizard/docker/Vite |
| 包名/网关前缀/数据目录不一致 | 全链路 techfunway-medcare；打包脚本校验 |
| 飞牛主入口 type/protocol 错 | type=url + protocol="" + 网关字段；脚本校验 |
| 网关域发应用 JWT 被拦截 | 网关域不发 Authorization；HttpOnly Cookie；复用 smallgo |
| 同域存储键冲突 | 所有键加 medcare. 前缀 |
| 缺 tzdata 导致 500 | 嵌入 time/tzdata；时区 fallback |
| SQLite UTC/本地混写 | 统一 UTC + local_date/local_time |
| 原生弹窗/日期/下拉 | 全用应用内组件；代码审计 |
| 手机 blur/固定背景/毛玻璃 | 手机禁用重效果；输入 16px；合成动画 |
| 手机列表 divide-y 糊成一片 | 独立卡片 + 8px 容器 + 6px 间距 + 12px 圆角 |
| 备份只出不进 | 服务器恢复 + 本地上传 .db；恢复前快照 |
| 通知内存 timer | 数据库任务 + 调度器 + 重试 |
| 外部调用在事务内 | claim 后事务外发送；超时 |
| 密钥明文/日志 | AES-GCM；掩码；脱敏 |
| 任意 URL 当机器人 | 钉钉/飞书官方域名白名单；外部调用做 SSRF 防护 |
| 只按 user_id 查数据 | 全部按 book_id + 成员角色 |
| 邀请 token 明文/可枚举 | 只存 hash；随机 32 字节；有效期/次数 |
| 处方图走公开 /uploads | 私有存储 + 成员鉴权 + 加密 |
| AI 输出直接落库 | Schema 校验 + 人工确认 + 事务 |
| 测试污染真实数据 | 临时端口 18913 + 临时数据目录 |

---

## 13. 开发阶段建议

| 阶段 | 内容 | 产出 |
|---|---|---|
| M0 | 从 smallgo 实例化、端口/包名/图标、登录空壳 | 可登录空应用 |
| M1 | 用药本、成员、邀请、切换、权限中间件 | 协作基础 |
| M2 | 药品、库存、地点 | 主数据 |
| M3 | 计划、事件生成、完成/漏服/调整 | 核心闭环 |
| M4 | 处方 AI 识别与确认录入 | 快速录入 |
| M5 | 3 渠道通知、fan-out、每日总结、重试 | 外部提醒 |
| M6 | 统计、通知中心、设置、PWA、移动端验收 | 完整体验 |
| M7 | 备份上传恢复、安全加固、fpk/Docker、截图 | v0.1.0 |

每个阶段：go test ./...、go vet ./...、npx vue-tsc --noEmit、npm run build；375×667 + 1280×900 截图。

---

## 14. 需求追溯

| 需求域 | 章节 |
|---|---|
| 账户/登录 | 4.1、6.4、7.2、9.3 |
| 用药本/成员/邀请 | 4.1、6.1、8、9.4 |
| 药品/库存 | 5.1、6.4、8 |
| 计划/事件/调整 | 5.1、6.3、6.4、8 |
| 处方 AI | 5.1、6.2、10.4 |
| 地点 | 5.1、8、9.3 |
| 通知 | 5.1、6.5、10.3 |
| 统计 | 5.1、9.4、10.2 |
| 备份/恢复 | 6.5、10.3、10.4 |
| 非功能/安全 | 10 |
