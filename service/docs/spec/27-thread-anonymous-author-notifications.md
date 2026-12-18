# Spec27：TID 监控按匿名昵称推送通知

## Goal

当前 TID 监控的通知过滤仅支持按作者正整数 UID 白名单（`author_uids`）匹配。NGA 的匿名发言在 `app_api.php` 中统一返回 `author.uid = -1`，无法通过 UID 区分或订阅特定匿名用户。

基于 NGA「同一帖子内同一用户的匿名昵称保持一致」的规则，为 TID 监控新增匿名昵称白名单过滤能力。完成后，用户可在管理后台与 API 中为 TID 监控配置一个或多个匿名昵称（可与 `author_uids` 组合使用），仅对命中的匿名回帖或实名 UID 触发收件箱记录与 Bark/飞书通知。

## Behavior

- **TID 监控匿名昵称白名单配置**（适用于 `/admin/watches/new?kind=tid`、`/admin/watches/:id`、`/api/v1/watches` 及 `PUT /api/v1/watches/:id`）：
  - 在 TID 监控上新增与 `author_uids` 并列的独立字段 `anonymous_names`（字符串数组），与 `author_uids` 一并持久化。
  - **管理页表单**：在 TID 新建与编辑表单中提供「匿名昵称白名单」输入框，支持使用英文逗号 `,`、中文逗号 `，`、空白字符或换行分隔多个条目；UID 监控表单不展示该字段。
  - **API 兼容规则**：`POST /api/v1/watches` 与 `PUT /api/v1/watches/:id` 接受可选字段 `anonymous_names`；遵循既有省略保留约定——更新时省略该字段保留原值，传入 `[]` 清空；查询与保存响应回显规范化后的 `anonymous_names` 数组。UID 监控传入非空 `anonymous_names` 时返回 400 参数错误。
  - **输入规范化与校验**：
    - 对每个输入项裁剪首尾空白并忽略空白项；
    - 若输入为有效的 NGA 匿名编码（`#anony_` 后接 32 位十六进制字符），按现有 NGA 匿名解码规则转为不带 `?` 后缀的可读匿名昵称；若以 `#anony_` 开头但格式无效，返回 400 参数错误；
    - 若输入末尾包含半角 `?` 或全角 `？`（如从 NGA 网页或导出 Markdown 复制的 `壬程娄辰迟武?`），去除末尾的 `?`/`？`；去除后为空的项返回 400 参数错误；
    - 规范化后去重并保持首次出现顺序，在管理页和 API 中回显规范化后的昵称。
- **通知匹配规则**：
  - 仅对 TID 监控的增量内容生效（覆盖普通回复、楼中楼评论、楼层缺口补偿恢复及后续新增主楼）；基线初始化、重置基线和历史回填保持静默。
  - `author_uids` 与 `anonymous_names` 按**并集（OR）**判定：
    - 两者均为空时，匹配该主题下的全部作者（保持既有默认行为）；
    - 至少配置其一时，仅当帖子满足以下任一条件才创建/复用收件箱事件并入队已启用渠道：
      1. `author_uids` 非空且帖子 `author_uid` 命中 `author_uids`；
      2. `anonymous_names` 非空、帖子为匿名发言（`author_uid < 0`），且规范化后的帖子作者昵称精确命中 `anonymous_names`。
  - **匿名边界保护**：`anonymous_names` 仅匹配匿名发言（`author_uid < 0`），不匹配 `author_uid > 0` 的实名用户（避免误命中与匿名昵称同名的实名账号）。匹配帖子作者名时同样兼容原始 `#anony_` 编码或末尾 `?`/`？`。
  - 未命中白名单的帖子仍照常保存并推进游标，仅不产生新内容事件或通知。
  - 命中后的收件箱去重、跨监控来源聚合、Bark 摘要与飞书卡片投递沿用 [阶段 04](04-notifications.md) 规则。
- **水位与配置变更**：
  - 修改 `anonymous_names`（与修改 `author_uids` 一致）不重置 TID 基线或楼层水位，仅对后续增量采集生效，不对已保存的历史帖子补发通知。

## Constraints

- 沿用现有 NGA 帖子采集协议（`POST /app_api.php?__lib=post&__act=list`）及 `posts` 表字段（`author_uid`、`author`），复用项目已有的 `#anony_` 解码规则，不改写已保存历史帖子的正文或作者列。
- 保持 SQLite 平滑升级兼容：已有数据库自动升级后，存量监控的 `anonymous_names` 默认为空，不改变既有 `author_uids` 配置与通知行为。
- 遵守 `CGO_ENABLED=0` 纯 Go SQLite 与单机单进程约束；管理页沿用原生模板与无 JS 可用表单。
- 实施时同步更新 [后台 HTTP API 文档](../api.md) 与 [服务端文档](../README.md) 中关于 TID 监控白名单的说明。

## Out of Scope

- 按实名用户昵称过滤通知（实名用户继续使用 `author_uids`）。
- 匿名昵称的模糊匹配、正则匹配、排除黑名单模式，或按帖子正文/关键词过滤。
- 独立 Chromium 扩展（`extension-standalone/`）的匿名昵称过滤。
- 按匿名昵称过滤内容导出（[Spec21](21-thread-export-uid-filter.md) 保持按 UID 过滤）或修改已保存帖子内作者搜索（[Spec23](23-saved-post-navigation-and-search.md) 已支持按昵称精确搜索）。
- 跨主题关联同一真实用户的匿名发言（NGA 匿名昵称仅在单主题内一致）。

## Acceptance Criteria

- [x] 新建与编辑 TID 监控的管理页及 `/api/v1/watches` API 均支持配置、清空和回显 `anonymous_names`；Web 表单支持英文逗号、中文逗号、空白与换行分隔；API 更新时省略 `anonymous_names` 保留原值，传 `[]` 清空；UID 监控传入非空 `anonymous_names` 返回 400。
- [x] 输入带末尾 `?`/`？` 的匿名昵称（如 `壬程娄辰迟武?`）或有效 `#anony_<32位hex>` 编码时自动规范化为统一匿名昵称并去重；输入非法 `#anony_` 编码或去除 `?`/`？` 后为空的项返回 400。
- [x] TID 增量采集（含普通回复、楼中楼评论与缺口补偿恢复楼层）验证以下匹配矩阵：
  - `author_uids` 与 `anonymous_names` 均空时，实名与匿名作者均触发通知；
  - 仅配置 `anonymous_names` 时，仅命中的匿名发言（`author_uid < 0`）触发通知，未命中匿名发言及同名的实名发言（`author_uid > 0`）均只保存不通知；
  - 同时配置 `author_uids` 与 `anonymous_names` 时，命中任一白名单即触发通知；
  - 基线初始化与重置期间保持静默；修改 `anonymous_names` 不重置基线或水位。
- [x] 同一匿名用户在同一主题下的多次增量回复稳定命中，进入收件箱并向已启用渠道投递，且保持事件与渠道去重行为。
- [x] 已有 Go SQLite 数据库启动升级后，存量监控的 `author_uids`、水位和通知行为保持兼容。
- [x] 在 `service/` 内执行 `gofmt` 检查、`CGO_ENABLED=0 go build ./...`、`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go test -count=1 -timeout=30s ./...`，以及文档相对链接和 `git diff --check` 全部通过。

## Notes

2026-12-18 只读核验 `tid=48130763`（`POST /app_api.php?__lib=post&__act=list`，共 13 页，15 条匿名回复、8 位不同匿名用户）的真实返回结构：

- 每条匿名回复均包含 `author.uid = -1`、`author.username`（不带 `?` 的 6 字可读匿名名，例如 `"壬程娄辰迟武"`）以及 `author.annoy`（原始匿名编码，例如 `"#anony_82dc84efd6185ce105a0f0205b3e644a"`）；`post.type` 包含匿名标记位 `262144`（`0x40000`）。
- 同一匿名用户在同主题内跨页多次回复时，`author.uid`、`author.username` 与 `author.annoy` 完全保持一致（例如 `"壬程娄辰迟武"` 在第 43、49、101、107、203、227 楼完全一致），且 `author.annoy` 经项目现有解码算法（不含 `?` 后缀）还原的结果与 `author.username` 100% 一致。
- 现有 `nga_parser.go` 已将 `author.uid`（`-1`）写入 `posts.author_uid`，将 `author.username` 写入 `posts.author`；测试可使用上述脱敏结构作为本地 fixture，无需联网请求 NGA。

2026-12-18 实现与自测完成：

- 新增 `content.NormalizeAnonymousName`、`Watch.AnonymousNames` 持久化字段、TID 监控 OR 并集匹配与匿名边界保护（`author_uid < 0`）、Web 表单与 API 规范化校验及文档更新。
- 新增 `TestNormalizeAnonymousName`、`TestAnonymousNameWatchConfigurationAndMatching`，并扩展 `TestUpgradeParityPreservesExistingGoData` 验证旧库升级兼容。
- 在 `service/` 内执行 `gofmt -l cmd internal web`、`CGO_ENABLED=0 go build ./...`、`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go test -count=1 -timeout=30s ./...` 以及仓库 `git diff --check` 全部通过（未向真实 Bark/飞书发送通知）。
