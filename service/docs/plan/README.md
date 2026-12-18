# Go 服务端重构计划

阶段 01～09 已完成实现与自测；阶段 09 提供完整 PG 导出与 SQLite 转换脚本，实际旧库迁移留待部署时执行。阶段 10 已提供容器部署模板与 GHCR 镜像发布工作流，正式上线验收待完成。这里统一维护新服务端的阶段安排与进度，具体需求和验收见相应 Spec；[历史项目计划](../../../archive/rust-service/PROJECT_PLAN.md) 保留在归档中。

## 已确认的方向

- 个人 side project，人工可维护性优先；Go + Gin + GORM + SQLite + zerolog，飞书接入官方 Go SDK。
- 不启用 CGO，SQLite 驱动与构建、自测、发布流程均按 `CGO_ENABLED=0` 验证。
- 按 handler、service、repository 分层，外部服务接入 infrastructure；具体规则见 [服务端 AGENTS.md](../../AGENTS.md)。
- 保留 TID/UID 监控、调度、通知、Bot 指令、Cookie 续期、Web 管理、内容保存与导出。
- Go 运行时仅支持 SQLite 和单机单进程，移除 PostgreSQL、多实例协调及为未来扩展预留的框架；旧 PG 数据通过一次停机迁移导入。
- 项目文档使用中文；不要求 TDD、覆盖率门槛或商业化稳定性设施。

## 阶段与交付物

默认按下表顺序推进。功能阶段交付可操作的功能及对应管理页，迁移和交付阶段提供相应工具与说明；依赖列说明完成条件，不表示要提前拆 tickets 或并行开发。

| 阶段 | Spec | 完成后可做什么 | 依赖 | 状态 |
| --- | --- | --- | --- | --- |
| 01 | [运行基础与日志](../spec/01-runtime-and-logging.md) | 启动服务、进入管理页、查询健康状态并追踪请求和错误 | 无 | 已完成 |
| 02 | [NGA 账号与 TID 监控](../spec/02-nga-and-thread-monitoring.md) | 配置 Cookie，手动保存主题历史和新增楼层 | 01 | 已完成 |
| 03 | [UID 监控与统一调度](../spec/03-user-monitoring-and-scheduling.md) | 自动监控主题和用户，配置拉取频率与免拉取时段 | 02 | 已完成 |
| 04 | [通知与收件箱](../spec/04-notifications.md) | 匹配新内容，通过 Bark/飞书发送通知并查看结果 | 03 | 已完成 |
| 05 | [飞书机器人](../spec/05-feishu-bot.md) | 绑定管理员，在飞书查询状态、查看监控和手动运行 | 04 | 已完成 |
| 06 | [Cookie 续期](../spec/06-cookie-renewal.md) | 在飞书确认登录、提交验证码并恢复因认证暂停的监控 | 05 | 已完成 |
| 07 | [内容浏览、资源与导出](../spec/07-content-and-export.md) | 浏览富文本，导出 Markdown/ZIP，维护本地资源 | 03 | 已完成 |
| 08 | [历史回填与楼层补偿](../spec/08-history-and-gap-recovery.md) | 回填指定日期后的用户回帖，补收审核后恢复的楼层 | 04、07 | 已完成 |
| 09 | [数据迁移](../spec/09-data-migration.md) | 完整导出 PG 并转换为 Go SQLite 文件，保留原 assets 挂载；见[操作说明](migration-runbook.md) | 01～08 | 工具与自测已完成 |
| 10 | [单机交付与上线](../spec/10-single-host-delivery.md) | 使用迁入数据启用 Go，并按中文说明部署、备份和恢复 | 01～09 | 部分完成：容器部署与 GHCR 镜像发布 |

补充功能：[Spec11：帖子页面并发抓取](../spec/11-thread-page-concurrency.md)，已完成实现与自测。恢复单帖子全量页面并发，所有 NGA 请求共用 120 QPM，不限制不同 watch 的并发数量；覆盖原全局串行约定，无需拆分 Ticket。

补充修复：[Spec12：Rust 行为对齐与迁移补全](../spec/12-rust-parity-fixes.md)，覆盖核验表中用户选定的 14 项；实现与自测已完成，迁移专项核验见 [数据迁移审查](rust-parity-migration-review.md)。

补充功能：[Spec13：基于 ngapost2md 的 Markdown 渲染](../spec/13-markdown-rendering.md)，已完成实现与自测。仅复刻渲染规则，不引入整个上游仓库；保留现有导出范围与资源处理。

补充功能：[Spec14：日志文件、按日切分与 SQL 分流](../spec/14-daily-file-logging.md)，已完成实现与自测。默认 `data/logs`，按配置时区切分并保留 30 天；普通日志同时输出到终端，SQL 独立保存且仅 error 输出到终端。

界面重设计：[Spec15：B 方案管理台](../spec/15-admin-ui.md)，已完成实现与自测。按用户选定的顶部导航与状态看板实现，统一监控、内容、收件箱、通知渠道和设置入口。

补充功能：[Spec16：按时段导出内容](../spec/16-time-ranged-content-export.md)，已完成实现与自测。为 TID/UID 的 Markdown 与 ZIP 导出增加可选秒级闭区间，并将内容页导出入口整合为范围与格式选择悬浮窗。

工程优化：[Spec17：服务端全量测试提速](../spec/17-test-runtime.md)，已完成实现与自测。主 Go module 禁用测试结果缓存后的全量测试保持在 30 秒内，生产 NGA 限流、重试和后台周期不变。

补充功能：[Spec18：资源磁盘占用统计](../spec/18-resource-storage-usage.md)，已完成实现与自测。资源维护页按请求统计 SQLite 的当前逻辑大小，以及 assets 的普通文件总数和逻辑大小。

补充功能：[Spec19：资源维护展示与缺失资源管理](../spec/19-resource-retry-management.md)，已完成实现与自测。资源页使用可读容量单位，持久化记录 404 与忽略状态，支持选择性补下载和忽略。

补充功能：[Spec20：异步内容导出](../spec/20-async-content-export.md)，已完成实现与自测。默认超过 10000 条的导出自动转为后台异步任务并提供下载，导出文件本地默认保留 7 天，管理后台提供导出任务查看与下载。

补充功能：[Spec21：帖子导出按 UID 过滤](../spec/21-thread-export-uid-filter.md)，已完成实现与自测。主题导出支持传入作者 UID 列表，仅导出匹配作者的已保存内容，兼容时段筛选与异步导出。

性能优化：[Spec22：大规模内容导出性能优化](../spec/22-export-performance-optimization.md)，已完成实现与自测。消除大帖子导出中的 $O(N^2)$ 分页排序与引用 N+1 查库，优化 ZIP 资源缓存、流式写入与 Markdown 转义复用。

补充功能：[Spec23：已保存帖子分页跳转与帖子内作者搜索](../spec/23-saved-post-navigation-and-search.md)，已完成实现与自测。为已保存帖子浏览新增按页数跳转、首末页直达，为主题内容页新增按 UID/昵称精确搜索并补齐 SQLite 联合索引。

补充功能：[Spec24：资源按 Hash 前两位分目录存储与历史迁移](../spec/24-sharded-asset-storage-migration.md)，已完成实现与自测。统一 Go 服务端新资源按内容 SHA-256 前两位分目录落盘，并在资源维护页提供历史扁平资源与数据库路径的一键迁移能力。

界面重设计：[Spec25：管理台方案 3 重设计（流光胶囊 · Bento Workspace）](../spec/25-bento-admin-ui.md)，已完成实现、自测与独立核验。升级为悬浮胶囊导航、浅色/深色/跟随系统三态外观、Bento 拼图概览、监控泳道与右侧检查抽屉、以及独立卡片流式已保存帖子阅读体验，完整保留既有控制台功能与无 JS 可用性。

工程优化：[Spec26：日志分级与体积治理](../spec/26-logging-volume-optimization.md)，已完成实现与自测。新增 `log_level` / `NGA_REMINDER_LOG_LEVEL` 配置（默认 `info`），将 `start`/`end` 过程调用链、常规快速 SQL（< 100ms）、无新增的例行自动采集与高频内部步骤下沉至 `debug`，去除预期内告警堆栈并修复 `causes` 重复输出。

补充功能：[Spec27：TID 监控按匿名昵称推送通知](../spec/27-thread-anonymous-author-notifications.md)，已完成实现与自测。为 TID 监控新增与 `author_uids` 并列的匿名昵称白名单 `anonymous_names`（OR 组合、仅匹配 `author_uid < 0` 匿名发言，兼容末尾 `?` 与 `#anony_` 编码规范化）。

实际切换顺序：**Rust server 停机 → PG 迁移 SQLite → 核验 → Go 服务上线**。Go 制品、迁移工具、部署配置和副本演练在正式停机前准备完成；阶段编号不是停机期间的开发顺序。

## 本轮的简化边界

- Web 管理面向可信内网，直接访问，不设后台账号、密码或会话；管理 API 使用 API token，Bot 保留可信身份绑定和敏感操作私聊限制。
- 后台任务由一个进程负责。中断任务显示为中断并允许重跑，不要求从每个内部步骤自动恢复。
- 通知保留发送结果和有限重试；不承诺服务崩溃与第三方接收之间的严格 exactly-once。
- 新服务使用独立的 SQLite 文件，assets 继续挂载原目录。阶段 09 负责旧 Rust PG 数据的完整导出与离线转换，保留源库和备份，不复制或改动资源文件；旧 API 逐字段兼容仍不在范围内，不能覆盖、清空或原地升级旧库。
- 管理页随功能实现，不预先引入独立前端工程。具体页面与接口形状在实现对应 Spec 时确定并记录。
- 每个 Spec 只定义目标、行为、约束和验收；数据库表结构、详细接口和文件划分不在这里提前铺开。

## 术语与历史参考

- **监控（watch）**：一个 TID 或 UID 的采集目标及其配置。
- **基线（baseline）**：监控第一次成功初始化的位置；初始化期间不产生新内容通知。
- **游标/水位（cursor）**：已成功采集到的位置；失败和跳过不推进未完成位置。
- **运行（run）**：一次手动或自动采集及其结果。
- **免拉取时段**：只阻止自动访问 NGA 的时间段；手动运行仍可执行。

协议解析优先参考 [NGA 契约](../../../archive/rust-service/service/docs/NGA_API_CONTRACT.md) 和 [脱敏 fixture](../../../archive/rust-service/service/tests/fixtures/nga/README.md)。其他历史设计由各 Spec 按需引用；新 Spec 中明确的简化取代旧实现约束，不要求搬迁其内部架构。
