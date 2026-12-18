# NGA Reminder Go 服务端 HTTP API 文档

本文档面向外部脚本与第三方程序调用，完整记录 **Go 服务端（`service/`）** 对外提供的 **52 个**可编程 HTTP 接口。

- **适用范围**：`/healthz`、`/readyz` 与 `/api/v1/*` 接口。
- **不包含**：面向浏览器的 `/admin/*` 管理台 HTML 路由与表单端点，以及 `archive/rust-service/` 历史归档代码。
- **补充参考**：[服务端文档入口](README.md)、[Go 重构计划](plan/README.md)。

---

## 接口总览

| 模块 | 方法与路径 | 鉴权 | 说明 |
| --- | --- | --- | --- |
| **1. 健康检查与运行设置** | `GET /healthz` | 无 | 进程存活探针 |
| | `GET /readyz` | 无 | 数据库就绪探针 |
| | `GET /api/v1/settings` | Bearer | 读取脱敏运行配置与当前状态 |
| **2. NGA 账号管理** | `GET /api/v1/nga-account` | Bearer | 查询脱敏 NGA 账号状态 |
| | `PUT /api/v1/nga-account` | Bearer | 校验并保存 Cookie 或 Passport UID/CID |
| | `POST /api/v1/nga-account/check` | Bearer | 主动校验当前已保存凭据 |
| **3. 监控与采集运行** | `GET /api/v1/watches` | Bearer | 获取账号、监控列表与已保存主题概览 |
| | `POST /api/v1/watches` | Bearer | 创建 TID 或 UID 监控 |
| | `GET /api/v1/watches/:id` | Bearer | 获取监控详情、最近运行、渠道与缺口/回填摘要 |
| | `PUT /api/v1/watches/:id` | Bearer | 更新监控配置 |
| | `DELETE /api/v1/watches/:id` | Bearer | 删除监控配置（保留帖子与运行记录） |
| | `POST /api/v1/watches/:id/pause` | Bearer | 手动暂停监控 |
| | `POST /api/v1/watches/:id/resume` | Bearer | 恢复监控并立即安排检查 |
| | `POST /api/v1/watches/:id/reset` | Bearer | 重置监控基线与缺口（保留帖子） |
| | `POST /api/v1/watches/:id/run` | Bearer | 手动触发一次异步采集 |
| | `GET /api/v1/runs/:id` | Bearer | 查询单次采集运行状态与结果 |
| **4. 历史回填** | `POST /api/v1/watches/:id/backfills` | Bearer | 发起 UID 监控历史回帖静默回填 |
| | `GET /api/v1/backfills/:id` | Bearer | 查询历史回填任务进度与结果 |
| **5. 内容查询与导出** | `GET /api/v1/threads/:tid/posts` | Bearer | 分页查询主题已保存帖子（支持精确搜索） |
| | `GET /api/v1/users` | Bearer | 获取全部 UID 监控用户汇总 |
| | `GET /api/v1/users/:uid/posts` | Bearer | 分页查询目标用户已保存帖子 |
| | `GET /api/v1/exports/:kind/:id` | Bearer | 导出 Markdown / ZIP（超阈值自动转异步任务） |
| | `GET /api/v1/export-tasks` | Bearer | 查询最近 100 条异步导出任务 |
| | `GET /api/v1/export-tasks/:id` | Bearer | 查询单条异步导出任务状态 |
| | `GET /api/v1/export-tasks/:id/download` | Bearer | 下载已完成的异步导出文件 |
| **6. 资源管理与下载** | `GET /api/v1/resources` | Bearer | 只读扫描本地资源与磁盘占用统计 |
| | `POST /api/v1/resources` | Bearer | 修改采集后自动下载资源开关 |
| | `POST /api/v1/resources/redownload` | Bearer | 选择性补下载缺失资源 |
| | `POST /api/v1/resources/ignore` | Bearer | 忽略选定的缺失资源 |
| | `POST /api/v1/resources/migrate` | Bearer | 迁移历史根目录扁平资源到分片目录 |
| | `POST /api/v1/resources/cleanup` | Bearer | 清理超过 24 小时的无引用文件与临时文件 |
| | `GET /api/v1/assets/*name` | Bearer | 读取本地 `assets/` 目录下的资源文件 |
| **7. 通知、渠道与收件箱** | `GET /api/v1/notifications` | Bearer | 查询飞书应用、渠道、告警与收件箱事件 |
| | `POST /api/v1/feishu-app` | Bearer | 保存或更新飞书自建应用凭据 |
| | `POST /api/v1/channels` | Bearer | 创建 Bark 或飞书通知渠道 |
| | `POST /api/v1/channels/:id` | Bearer | 更新指定通知渠道 |
| | `POST /api/v1/channels/:id/enable` | Bearer | 启用通知渠道 |
| | `POST /api/v1/channels/:id/disable` | Bearer | 停用通知渠道 |
| | `POST /api/v1/channels/:id/delete` | Bearer | 删除未被引用的通知渠道 |
| | `POST /api/v1/channels/:id/test` | Bearer | 向已启用渠道发送测试通知 |
| | `POST /api/v1/inbox/:id/read` | Bearer | 标记收件箱事件为已读 |
| | `POST /api/v1/inbox/:id/unread` | Bearer | 标记收件箱事件为未读 |
| | `POST /api/v1/deliveries/:id/retry` | Bearer | 重新入队失败或待发送的投递记录 |
| **8. 飞书 Bot 管理** | `GET /api/v1/bot` | Bearer | 查询 Bot 状态、配置与管理员绑定列表 |
| | `POST /api/v1/bot` | Bearer | 保存 Bot 开关与允许群列表 |
| | `POST /api/v1/bot/bind-code` | Bearer | 生成 10 分钟有效的一次性管理员绑定码 |
| | `POST /api/v1/bot/bindings/:id/revoke` | Bearer | 撤销指定管理员绑定 |
| **9. Cookie 续期管理** | `GET /api/v1/renewal` | Bearer | 查询续期配置、当前交互状态与绑定列表 |
| | `POST /api/v1/renewal` | Bearer | 保存 Cookie 续期配置与登录凭据 |
| | `POST /api/v1/renewal/start` | Bearer | 手动向绑定管理员私聊发起续期确认 |
| | `POST /api/v1/renewal/cancel` | Bearer | 取消当前活动续期交互（幂等） |
| | `POST /api/v1/renewal/test` | Bearer | 预检续期前提条件与 NGA 登录协议连通性 |

---

## 一、接入总则与通用约定

### 1. 基础地址与默认监听

- 默认监听地址为 `0.0.0.0:8989`（通过 `listen_address` 或环境变量 `NGA_REMINDER_LISTEN_ADDRESS` 配置），协议为 HTTP。
- 调用基础地址示例：`http://127.0.0.1:8989` 或 `http://<服务端局域网IP>:8989`。

### 2. 鉴权方式

- **免鉴权接口**：仅 `GET /healthz` 与 `GET /readyz`。
- **Bearer Token 鉴权**：全部 `/api/v1/*` 接口均必须在请求头携带：
  ```http
  Authorization: Bearer <api_token>
  ```
  - `Bearer` 前缀大小写不敏感；`<api_token>` 按配置中的 `api_token`（或 `NGA_REMINDER_API_TOKEN`）**原值**做常量时间比对，不裁剪前后空白。
  - 缺失或无效时返回 `401 Unauthorized`。

### 3. 路由匹配与请求格式

- **精确路由**：服务端关闭了自动尾斜杠重定向（`RedirectTrailingSlash = false`），路径末尾多余的 `/` 会直接返回 `404`。
- **方法校验**：路径存在但 HTTP 方法不支持时返回 `405 Method Not Allowed`。
- **请求体格式**：写接口在 `/api/v1/*` 下默认接收 JSON，请显式传递 `Content-Type: application/json`。无需参数的操作接口可省略请求体。
- **跨站保护提示**：服务端全局启用了 Go 标准库 `http.NewCrossOriginProtection()`。普通非浏览器 HTTP 客户端不携带 `Origin` 或 `Sec-Fetch-Site` 请求头时可正常访问；若携带跨站 `Origin` 或 `Sec-Fetch-Site: cross-site` 发起非安全方法请求，将被拦截并返回 `403 Forbidden`。

### 4. 通用响应头

| 响应头 | 说明 |
| --- | --- |
| `X-Request-ID` | 每个响应均携带本次请求的 `trace_id`，用于关联服务端文件日志与 SQL 日志。 |
| `Cache-Control` | 所有响应固定为 `no-store`。 |
| `Location` | 当异步接口返回 `202 Accepted` 时附带轮询地址（如 `/api/v1/runs/12`、`/api/v1/backfills/3`、`/api/v1/export-tasks/8`）。 |

### 5. 超时控制

- 服务端默认 HTTP 读请求头超时 **5 秒**、读请求超时 **15 秒**、写响应超时 **30 秒**、空闲连接超时 **60 秒**。
- 以下 4 个长耗时接口已显式解除 30 秒写响应期限（仍会在客户端主动断开时取消）：
  - `GET /api/v1/exports/:kind/:id`
  - `GET /api/v1/export-tasks/:id/download`
  - `POST /api/v1/resources/redownload`
  - `POST /api/v1/resources/migrate`

### 6. 时间格式与时区

- 所有业务数据时间戳均以 **UTC** 存储并按 **RFC3339** 字符串序列化（如 `2026-09-20T08:00:00Z`），可空指针时间字段为空时输出 `null`（标注 `omitempty` 的字段为空时省略）。
- 唯一例外：`/api/v1/settings` 中的 `current_time` 按服务配置的 `timezone`（默认 `Asia/Shanghai`）格式化为 RFC3339 字符串。
- 调度时段（`interval_rules`、`no_fetch_periods`）和回填起始日期（`start_date`）按服务配置的 `timezone` 解释。

### 7. 统一错误响应与状态码

所有错误响应（4xx/5xx）统一返回 JSON：

```json
{
  "error": "请提供有效的 API token",
  "trace_id": "20260920080000-0001"
}
```

| HTTP 状态码 | 触发场景 |
| --- | --- |
| `400 Bad Request` | 请求参数格式错误、业务参数校验失败、NGA 凭据格式无效（`ErrCredentials`）。 |
| `401 Unauthorized` | 缺少或无效的 `Authorization: Bearer <api_token>`。 |
| `403 Forbidden` | 请求触发跨站保护（伪造/跨站 `Origin` 或 `Sec-Fetch-Site`）。 |
| `404 Not Found` | 路由不存在（含多余尾斜杠）或目标记录不存在（`repository.ErrNotFound`）。 |
| `405 Method Not Allowed` | 路由存在但不支持当前 HTTP 方法。 |
| `409 Conflict` | 已有独占任务或同 watch 正在采集（`ErrBusy`）、监控已手动暂停（`ErrPaused`）、处于核验模式禁止外网访问（`ErrBackgroundDisabled`）、异步导出尚未完成（`ErrExportNotReady`）。 |
| `410 Gone` | 异步导出任务已过期并被清理（`ErrExportExpired`）。 |
| `422 Unprocessable Entity` | NGA 认证失效或远端拒绝凭据（`ErrNGAAuth`）。 |
| `500 Internal Server Error` | 服务端内部未预期异常或 panic 恢复（另注：`GET /api/v1/assets/*name` 在文件不存在或路径非法时当前亦返回 `500`）。 |
| `502 Bad Gateway` | NGA 服务器忙（`ErrNGABusy`）或 NGA 用户查询返回空 HTTP 503（`ErrNGASearchUnavailable`）。 |
| `503 Service Unavailable` | 数据库连接或检查失败（`/readyz`、`/api/v1/settings`）。 |

### 8. 核验模式（`background_enabled=false`）受限接口

当服务端以 `background_enabled=false` 启动时，所有访问外部网络（NGA / 飞书）的写操作与测试接口都会立即返回 `409 Conflict`，包括以下 8 个接口：

1. `PUT /api/v1/nga-account`
2. `POST /api/v1/nga-account/check`
3. `POST /api/v1/watches/:id/run`
4. `POST /api/v1/watches/:id/backfills`
5. `POST /api/v1/channels/:id/test`
6. `POST /api/v1/renewal/start`
7. `POST /api/v1/renewal/test`
8. `POST /api/v1/resources/redownload`

---

## 二、分模块详细接口文档

---

### 模块 1：健康检查与运行设置

#### 1.1 `GET /healthz`

- **说明**：存活探针，无需鉴权。只要 HTTP 进程可响应请求即返回 `200`。
- **响应（`200 OK`）**：
  ```json
  {
    "status": "ok"
  }
  ```

#### 1.2 `GET /readyz`

- **说明**：就绪探针，无需鉴权。执行 SQLite 连通性检查。
- **响应**：
  - `200 OK`：`{"status": "ok", "database": "ok"}`
  - `503 Service Unavailable`：数据库不可访问。

#### 1.3 `GET /api/v1/settings`

- **说明**：获取服务端只读运行配置（不含 `api_token`、`encryption_key`、`nga_user_agent` 等内部/敏感字段）以及当前时间与数据库状态。
- **鉴权**：Bearer token。
- **响应（`200 OK`）**：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `listen_address` | `string` | HTTP 监听地址，如 `0.0.0.0:8989` |
| `database_path` | `string` | SQLite 数据库绝对路径 |
| `assets_path` | `string` | 本地资源存储目录绝对路径 |
| `logs_path` | `string` | 日志目录绝对路径 |
| `log_level` | `string` | 当前日志级别：`debug` / `info` / `warn` / `error` |
| `timezone` | `string` | 调度与展示使用的 IANA 时区，如 `Asia/Shanghai` |
| `background_enabled` | `boolean` | 后台任务开关；`false` 表示处于核验模式 |
| `max_download_bytes` | `int64` | 单个资源允许下载的最大字节数（默认 `10485760`） |
| `async_export_threshold` | `int64` | 单次导出匹配条数超过该值时转为异步任务（默认 `10000`） |
| `export_retention_days` | `int` | 异步导出文件本地保留天数（默认 `7`） |
| `store_raw_payload` | `boolean` | 是否为新保存的帖子保留原始 JSON（`raw_payload`） |
| `current_time` | `string` | 服务端当前时间（按 `timezone` 格式化的 RFC3339） |
| `database_status` | `string` | 数据库状态，正常为 `"ok"` |

- **错误**：`503` 数据库不可用。
- **示例**：
  ```bash
  curl -sS -H "Authorization: Bearer $API_TOKEN" http://127.0.0.1:8989/api/v1/settings
  ```

---

### 模块 2：NGA 账号管理

服务端仅保存唯一一份 NGA 账号凭据（AES-256-GCM 加密存储）。所有账号接口均不返回 Cookie 明文或密文。

**`Account` 对象结构**：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `uid_masked` | `string` | 脱敏 UID，仅保留末 3 位，如 `"***123"`；未配置时为空串 |
| `full_cookie` | `boolean` | 是否通过完整 Cookie 保存（`false` 表示仅 UID/CID） |
| `status` | `string` | 账号状态：`unconfigured`（未配置）、`valid`（可用）、`auth_paused`（认证失效已暂停） |
| `checked_at` | `string \| null` | 最近一次校验时间（UTC RFC3339） |
| `last_error` | `string` | 最近一次校验失败摘要；校验成功时为空串 |

#### 2.1 `GET /api/v1/nga-account`

- **说明**：查询当前 NGA 账号的脱敏状态。
- **响应（`200 OK`）**：返回 `Account` 对象。

#### 2.2 `PUT /api/v1/nga-account`

- **说明**：校验并保存新 NGA 凭据。必须通过远端 NGA 认证接口（整体 25 秒超时）校验成功后才写入密文并解除 `auth_paused`；若新凭据校验失败，保留原有效凭据及其状态，并更新 `checked_at` 与 `last_error`。
- **请求体（JSON）**：二选一传入（当 `cookie` 含非空白字符时优先解析 `cookie`，否则使用 `passport_uid` + `passport_cid`）：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `cookie` | `string` | 条件必填 | 完整 Cookie 字符串（可带 `Cookie:` 前缀），必须包含有效的正整数 `ngaPassportUid` 与非空 `ngaPassportCid`；不能含控制字符 |
| `passport_uid` | `string` | 条件必填 | 正整数 UID（不能含 `;` 或控制字符） |
| `passport_cid` | `string` | 条件必填 | 非空 CID（不能含 `;` 或控制字符） |

- **响应**：
  - `200 OK`：返回更新后的 `Account` 对象。
  - `400 Bad Request`：凭据格式无效。
  - `409 Conflict`：核验模式禁用，或正在执行账号操作/资源清理/采集独占锁冲突。
  - `422 Unprocessable Entity`：NGA 远端认证拒绝。
- **示例**：
  ```bash
  curl -sS -X PUT \
    -H "Authorization: Bearer $API_TOKEN" \
    -H "Content-Type: application/json" \
    -d '{"passport_uid":"123456","passport_cid":"abcdef..."}' \
    http://127.0.0.1:8989/api/v1/nga-account
  ```

#### 2.3 `POST /api/v1/nga-account/check`

- **说明**：主动校验当前数据库已保存的 NGA 凭据，无需请求体。若校验确认 NGA 认证失败（422），账号状态转为 `auth_paused`，创建或维持系统告警并置所有 `ready` 监控为 `auth_paused`；若已启用 Cookie 续期且是由 `valid` 首次转为 `auth_paused`，会自动发送一次续期确认。
- **响应**：
  - `200 OK`：返回 `Account` 对象。
  - `400 Bad Request`：尚未保存 NGA Cookie。
  - `409 Conflict`：核验模式禁用或锁冲突。
  - `422 Unprocessable Entity`：当前已保存 Cookie 已失效。

---

### 模块 3：监控与采集运行

**核心对象说明**：

- **`TimeWindow`**：`{"weekdays": [1,2,3,4,5], "start": "09:00", "end": "18:00"}`
  - `weekdays`：`1`～`7`（周一至周日），非空数组。
  - `start` / `end`：严格 `HH:MM`（`00:00`～`23:59`），左闭右开；当 `end <= start` 时视为跨午夜到次日 `end`（起止相同表示整 24 小时），规则归属于开始日。
- **`IntervalRule`**：在 `TimeWindow` 基础上增加 `interval_seconds`（`int`，`30`～`86400`）。
- **`UserCursor`**：`{"timestamp": int64, "id": int64}`，UID 监控的主题/回帖水位。
- **`Watch`**：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `int64` | 监控 ID |
| `tid` | `int64` | 主题 TID（`kind="tid"` 时大于 0，否则为 0） |
| `uid` | `int64` | 用户 UID（`kind="uid"` 时大于 0，否则为 0） |
| `kind` | `string` | 监控类型：`tid` 或 `uid` |
| `label` | `string` | 手工备注 |
| `title` | `string` | 采集后自动填入的主题标题或用户昵称（不覆盖 `label`） |
| `init_mode` | `string` | 初始化模式：`full`（全量历史）或 `from_now`（从现在开始）；UID 固定为 `from_now` |
| `history_concurrency` | `int` | 历史页面并发抓取数（`1`～`16`，仅 TID 全量初始化生效） |
| `paused` | `boolean` | 是否被用户手动暂停 |
| `state` | `string` | 运行态：`ready`、`auth_paused`、`missing` |
| `baseline_complete` | `boolean` | 是否已完成首次基线初始化 |
| `cursor_floor` | `int64` | TID 已提交的最高楼层游标 |
| `remote_rows` | `int64` | TID 最近一次成功采集的远端总行数快照 |
| `remote_total_pages` | `int` | TID 最近一次成功采集的远端总页数快照 |
| `history_floor` | `int64` | TID `from_now` 初始边界楼层（未设置时为 `-1`） |
| `history_before` | `string \| null` | TID `from_now` 初始边界时间（UTC RFC3339） |
| `topic_cursor` | `UserCursor` | UID 主题列表水位 `(timestamp, tid)` |
| `reply_cursor` | `UserCursor` | UID 回帖列表水位 `(timestamp, pid)` |
| `interval_seconds` | `int` | 基础采集间隔（秒，`30`～`86400`） |
| `interval_rules` | `IntervalRule[]` | 星期/时间段覆盖间隔规则（按顺序取首条命中） |
| `no_fetch_periods` | `TimeWindow[]` | 自动采集免拉取时段 |
| `next_run_at` | `string \| null` | 下次自动调度时间（UTC RFC3339） |
| `channel_ids` | `int64[]` | 绑定的通知渠道 ID 列表 |
| `author_uids` | `int64[]` | 仅 TID 生效的作者 UID 通知白名单（与 `anonymous_names` 同为空时表示全部作者） |
| `anonymous_names` | `string[]` | 仅 TID 生效的匿名昵称通知白名单（仅匹配 `author_uid < 0` 匿名发言，已规范化去重，与 `author_uids` 取并集） |
| `last_run` | `Run \| undefined` | 最近一次运行记录（`omitempty`，概览列表时填充） |
| `no_fetch` | `boolean` | 当前时刻是否处于免拉取时段 |
| `no_fetch_until` | `string \| null` | 当前连续免拉取时段结束时间；每周全天免拉取时为 `null` |
| `created_at` | `string` | 创建时间（UTC RFC3339） |
| `updated_at` | `string` | 更新时间（UTC RFC3339） |

- **`Run`**：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `int64` | 运行记录 ID |
| `watch_id` | `int64` | 所属监控 ID |
| `tid` | `int64` | 目标 TID（UID 监控为 0） |
| `uid` | `int64` | 目标 UID（TID 监控为 0） |
| `source` | `string` | 触发来源：`manual`（手动）、`automatic`（自动调度）、`gap_recovery`（楼层补偿） |
| `status` | `string` | 运行状态：`running`、`success`、`failed`、`interrupted`、`skipped_pending`、`skipped_busy`、`skipped_no_fetch` |
| `silent` | `boolean` | 本轮是否为静默初始化/基线建立 |
| `started_at` | `string` | 开始时间（UTC RFC3339） |
| `finished_at` | `string \| null` | 结束时间（UTC RFC3339） |
| `pages` | `int` | 本轮请求远端页数 |
| `saved` | `int64` | 本轮实际新增保存条数 |
| `error` | `string` | 失败或跳过原因摘要 |
| `trace_id` | `string` | 采集任务自身链路 ID |
| `source_trace_id` | `string` | 触发本次运行的请求/调度链路 ID |

- **`ThreadSummary`**：`first_seen_at`, `tid`, `fid`, `title`, `forum_name`, `author_uid`, `author_name`, `coverage`, `remote_rows`, `remote_total_pages`, `per_page`, `last_seen_at`, `count`（本地已保存帖子数）。
- **`GapSummary`**：`{"pending": int64, "resolved": int64, "expired": int64}`。

#### 3.1 `GET /api/v1/watches`

- **说明**：获取监控概览数据，包含 NGA 账号、全部监控配置（附带 `last_run`、`no_fetch`、`no_fetch_until`）与已保存主题汇总。
- **响应（`200 OK`）**：
  ```json
  {
    "account": { "...": "Account" },
    "watches": [ { "...": "Watch" } ],
    "threads": [ { "...": "ThreadSummary" } ]
  }
  ```

#### 3.2 `POST /api/v1/watches`

- **说明**：创建一个新的 TID 或 UID 监控。每种 `kind` 下的目标 ID 全局唯一。
- **请求体（JSON）**：

| 字段 | 类型 | 必填 | 默认/规则 |
| --- | --- | --- | --- |
| `kind` | `string` | 否 | `"tid"`（默认）或 `"uid"` |
| `tid` | `int64` | 条件必填 | `kind="tid"` 时必填正整数；`kind="uid"` 时必须为 `0` 或省略 |
| `uid` | `int64` | 条件必填 | `kind="uid"` 时必填正整数；`kind="tid"` 时必须为 `0` 或省略 |
| `label` | `string` | 否 | 备注文本（自动去除首尾空白） |
| `init_mode` | `string` | 条件必填 | `kind="tid"` 时必填 `"full"` 或 `"from_now"`；`kind="uid"` 时固定强制为 `"from_now"` |
| `history_concurrency` | `int` | 否 | 默认 `1`，范围 `1`～`16`；`kind="uid"` 仅允许 `1` |
| `interval_seconds` | `int` | 否 | 默认 `60`，范围 `30`～`86400` |
| `interval_rules` | `IntervalRule[]` | 否 | 覆盖间隔规则数组 |
| `no_fetch_periods` | `TimeWindow[]` | 否 | 免拉取时段数组 |
| `channel_ids` | `int64[]` | 否 | 通知渠道 ID 列表（必须全部存在） |
| `author_uids` | `int64[]` | 否 | 作者 UID 白名单（正整数数组） |
| `anonymous_names` | `string[]` | 否 | 仅 TID 允许；匿名昵称白名单（兼容末尾 `?`/`？` 与完整 `#anony_` 编码，规范化后去重；UID 监控传非空数组返回 400） |

- **响应**：
  - `201 Created`：返回新建的 `Watch` 对象。
  - `400 Bad Request`：目标重复、参数越界、时间格式非法、所选渠道不存在等。
- **示例**：
  ```bash
  curl -sS -X POST \
    -H "Authorization: Bearer $API_TOKEN" \
    -H "Content-Type: application/json" \
    -d '{
      "kind": "tid",
      "tid": 12345678,
      "label": "讨论帖",
      "init_mode": "full",
      "history_concurrency": 4,
      "interval_seconds": 60,
      "interval_rules": [
        {"weekdays": [1,2,3,4,5], "start": "09:00", "end": "18:00", "interval_seconds": 300}
      ],
      "no_fetch_periods": [
        {"weekdays": [1,2,3,4,5,6,7], "start": "23:00", "end": "07:00"}
      ],
      "channel_ids": [1],
      "author_uids": [],
      "anonymous_names": []
    }' \
    http://127.0.0.1:8989/api/v1/watches
  ```

#### 3.3 `GET /api/v1/watches/:id`

- **说明**：获取单个监控的完整详情、最近 20 次运行记录、全部可用渠道、缺口/回填摘要及运行时区设置。
- **路径参数**：`id`（正整数）。
- **响应（`200 OK`）**：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `watch` | `Watch` | 监控详情 |
| `runs` | `Run[]` | 最近 20 次运行记录 |
| `channels` | `Channel[]` | 当前全部通知渠道列表（脱敏） |
| `backfills` | `Backfill[] \| null` | UID 监控返回最近 20 次回填记录；TID 监控为 `null` |
| `gaps` | `GapSummary` | TID 监控返回缺口计数；UID 监控各项为 `0` |
| `timezone` | `string` | 服务端配置时区 |
| `background_enabled` | `boolean` | 后台任务开关 |

- **错误**：`400` ID 非法，`404` 监控不存在。

#### 3.4 `PUT /api/v1/watches/:id`

- **说明**：修改已有监控配置。注意：**`kind`、对应的 `tid`/`uid`、以及 TID 的 `init_mode` 需完整传入**；`label` 按传入值覆盖。
  - **省略保留规则**：省略 `history_concurrency`、`interval_seconds`、`interval_rules`、`no_fetch_periods`、`channel_ids`、`author_uids`、`anonymous_names` 时保留原配置；数组字段传 `[]` 表示清空。
  - **重置触发条件**：若修改了 `tid`、`uid` 或 `init_mode`，会自动重置基线并清除旧楼层缺口（已保存帖子保留）；仅改备注、并发数、调度或通知配置不影响水位。
- **响应**：
  - `200 OK`：返回更新后的 `Watch` 对象。
  - `400` / `404` / `409`（该 watch 正在采集中或正在执行独占操作）。

#### 3.5 `DELETE /api/v1/watches/:id`

- **说明**：删除监控配置及其关联的未解决/历史楼层缺口记录；**保留所有已保存的帖子与运行历史**。
- **响应**：
  - `200 OK`：返回被删除前的 `Watch` 对象。
  - `404` 记录不存在，`409` 该 watch 正在执行中。

#### 3.6 `POST /api/v1/watches/:id/pause`

- **说明**：手动暂停监控（同时阻止自动调度与手动运行），无需请求体。
- **响应**：`200 OK`，返回 `Watch` 对象；`404` / `409`。

#### 3.7 `POST /api/v1/watches/:id/resume`

- **说明**：恢复手动暂停的监控，并将 `next_run_at` 置为当前时间，无需请求体。
- **响应**：`200 OK`，返回 `Watch` 对象；`404` / `409`。

#### 3.8 `POST /api/v1/watches/:id/reset`

- **说明**：重建监控基线并清除旧楼层缺口（保留已存帖子与运行记录）。
- **请求体（JSON）**：
  - TID 监控必填：`{"init_mode": "full"}` 或 `{"init_mode": "from_now"}`。
  - UID 监控强制使用 `"from_now"`，可省略请求体（若携带 `Content-Type: application/json`，请传 `{}`）。
- **响应**：`200 OK`，返回重置后的 `Watch` 对象；`400` / `404` / `409`。

#### 3.9 `POST /api/v1/watches/:id/run`

- **说明**：立即异步触发一次手动采集（绕过免拉取时段，且不破坏免拉取调度计划），无需请求体。不同 watch 可并发执行，同一 watch 同时仅允许运行一次。
- **响应**：
  - `202 Accepted`：响应头包含 `Location: /api/v1/runs/<run_id>`，响应体返回初始 `Run` 对象（`status: "running"`）。
  - `400 Bad Request`：尚未保存并验证 NGA Cookie。
  - `404 Not Found`：监控不存在。
  - `409 Conflict`：监控已手动暂停、正在运行、或服务处于核验模式。
  - `422 Unprocessable Entity`：NGA 账号或监控处于 `auth_paused`。

#### 3.10 `GET /api/v1/runs/:id`

- **说明**：查询单次采集运行的实时状态与统计结果（用于轮询 `202` 返回的 `Location`）。
- **响应**：`200 OK` 返回 `Run` 对象；`404` 记录不存在。

---

### 模块 4：历史回填

**`Backfill` 对象结构**：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `int64` | 回填任务 ID |
| `watch_id` | `int64` | 目标 UID 监控 ID |
| `uid` | `int64` | 目标用户 UID |
| `start_at` | `string` | 回填起始时间（UTC RFC3339，对应配置时区 `start_date` 零点） |
| `end_at` | `string` | 回填截止时间（UTC RFC3339，即任务创建时刻） |
| `status` | `string` | 状态：`running`、`success`、`failed`、`interrupted` |
| `pages` | `int` | 已请求远端页数（含列表页与详情页） |
| `candidates` | `int` | 已处理候选回复数 |
| `saved` | `int64` | 实际新保存帖子数 |
| `error` | `string` | 失败或中断原因 |
| `trace_id` | `string` | 回填后台任务链路 ID |
| `source_trace_id` | `string` | 触发回填请求的链路 ID |
| `finished_at` | `string \| null` | 结束时间（UTC RFC3339） |

#### 4.1 `POST /api/v1/watches/:id/backfills`

- **说明**：为已有 **UID 监控** 发起一次静默历史回帖回填（仅抓取该用户的回复列表与目标 PID 详情，不产生收件箱通知、不推进实时水位，可在监控手动暂停或免拉取期间执行）。同一进程内同一时刻仅允许运行一个回填任务。
- **请求体（JSON）**：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `start_date` | `string` | 是 | 起始日期，格式 `YYYY-MM-DD`（按服务配置时区当日 `00:00:00` 计，不能晚于今天） |

- **响应**：
  - `202 Accepted`：响应头包含 `Location: /api/v1/backfills/<id>`，响应体返回 `Backfill` 对象。
  - `400 Bad Request`：日期格式非法/晚于今天，或目标不是 UID 监控。
  - `404 Not Found`：监控不存在。
  - `409 Conflict`：核验模式禁用、已有回填任务正在运行、或该 watch 正在采集。
  - `422 Unprocessable Entity`：NGA 账号未处于 `valid` 状态。

#### 4.2 `GET /api/v1/backfills/:id`

- **说明**：查询指定历史回填任务的进度与结果。
- **响应**：`200 OK` 返回 `Backfill` 对象；`404` 不存在。

---

### 模块 5：内容查询与导出

**核心对象说明**：

- **`Post`**：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `int64` | 本地数据库主键 ID |
| `tid` | `int64` | 所属主题 TID |
| `key` | `string` | 主题内唯一键：主楼为 `"main"`，回复与楼中楼为 `"pid:<PID>"` |
| `pid` | `int64` | 帖子 PID（主楼通常为 0） |
| `kind` | `string` | 帖子类型：`main`、`reply`、`comment` |
| `floor` | `int64` | 楼层号（主楼为 0） |
| `parent_key` | `string` | 父帖 key（楼中楼时指向父回复） |
| `parent_floor` | `int64` | 父帖楼层号 |
| `comment_to_id` | `string` | NGA 原始 `comment_to_id` 元数据 |
| `author_uid` | `int64` | 作者 UID |
| `author` | `string` | 作者昵称 |
| `subject` | `string` | 帖子标题 |
| `body` | `string` | NGA 原始正文（含 BBCODE） |
| `published_at` | `string \| null` | 发帖时间（UTC RFC3339） |
| `source_url` | `string` | NGA 原帖链接 |
| `resources` | `string[]` | 正文中提取的资源 URL 列表 |
| `page_number` | `int` | 采集时记录的所在页码（未知时为 0） |
| `raw_payload` | `json \| undefined` | 原始 JSON（仅开启 `store_raw_payload` 且存在时返回，`omitempty`） |
| `created_at` | `string` | 入库时间（UTC RFC3339） |

- **`UserSummary`**：`watch_id` (`int64`), `uid` (`int64`), `username` (`string`), `post_count` (`int64`), `thread_count` (`int64`), `last_published_at` (`string | null`)。
- **`ExportTask`**：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `int64` | 导出任务 ID |
| `kind` | `string` | `threads` 或 `users` |
| `target_id` | `int64` | 目标 TID 或 UID |
| `format` | `string` | `markdown` 或 `zip` |
| `start_at` | `string \| undefined` | 起始筛选时间（UTC RFC3339，`omitempty`） |
| `end_at` | `string \| undefined` | 结束筛选时间（UTC RFC3339，`omitempty`） |
| `author_uids` | `int64[] \| undefined` | 过滤的作者 UID 列表（`omitempty`） |
| `snapshot_max_id` | `int64` | 导出创建时固定的最大帖子 ID 快照 |
| `post_count` | `int64` | 匹配并计划导出的帖子总数 |
| `status` | `string` | 状态：`queued`、`running`、`completed`、`failed`、`interrupted`、`expired` |
| `download_name` | `string` | 建议下载文件名（如 `threads-1001.zip`） |
| `file_size` | `int64` | 生成文件的字节大小（完成后可用） |
| `error` | `string \| undefined` | 失败或中断原因（`omitempty`） |
| `trace_id` | `string \| undefined` | 导出后台任务链路 ID（`omitempty`） |
| `source_trace_id` | `string \| undefined` | 触发导出请求的链路 ID（`omitempty`） |
| `created_at` | `string` | 任务创建时间（UTC RFC3339） |
| `started_at` | `string \| undefined` | 开始执行时间（`omitempty`） |
| `finished_at` | `string \| undefined` | 完成/失败时间（`omitempty`） |
| `expires_at` | `string \| undefined` | 文件过期清理时间（`omitempty`） |
| `status_url` | `string \| undefined` | 轮询路径 `/api/v1/export-tasks/:id` |
| `download_url` | `string \| undefined` | 下载路径 `/api/v1/export-tasks/:id/download` |

#### 5.1 `GET /api/v1/threads/:tid/posts`

- **说明**：分页查询指定主题的已保存帖子，每页固定 **50 条**；支持按作者 UID 或作者昵称做精确筛选。
- **查询参数**：

| 参数 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `page` | `int` | 否 | 页码，正整数，默认 `1` |
| `search_by` | `string` | 否 | 搜索维度：`uid` 或 `author`；当 `q` 非空时必填 |
| `q` | `string` | 否 | 搜索关键字（精确匹配）；`search_by=uid` 时须为正整数 |

- **响应（`200 OK`）**：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `tid` | `int64` | 查询的主题 TID |
| `uid` | `int64` | 固定为 `0` |
| `posts` | `Post[]` | 当前页帖子数组（按楼层与父子顺序稳定排列） |
| `page` | `int` | 当前页码 |
| `total_pages` | `int` | 总页数 |
| `total` | `int64` | 匹配条件的总帖子数 |
| `search_by` | `string \| undefined` | 生效的搜索维度（仅搜索生效时返回） |
| `search_query` | `string \| undefined` | 生效的搜索关键字（仅搜索生效时返回） |
| `runs` | `Run[]` | 该主题所属监控最近 20 次运行记录 |

- **错误**：`400` 页码、搜索方式或 UID 参数非法。

#### 5.2 `GET /api/v1/users`

- **说明**：获取所有 UID 监控用户的内容汇总（包含零帖子与已暂停用户）。
- **响应（`200 OK`）**：`{"users": [UserSummary]}`。

#### 5.3 `GET /api/v1/users/:uid/posts`

- **说明**：分页查询目标用户在所有主题中已保存的帖子，每页 **50 条**。
- **查询参数**：`page`（正整数，默认 `1`）。注意：**不支持 `search_by` / `q`**，传入时返回 `400`。
- **响应（`200 OK`）**：同 `SavedContent` 结构，其中 `tid` 为 `0`、`runs` 为 `null`。

#### 5.4 `GET /api/v1/exports/:kind/:id`

- **说明**：将本地已保存内容导出为 Markdown 或 ZIP（含 `content.md`、`metadata.json` 及已下载的 `assets/...`）。仅读取本地数据，核验模式可用；已解除 30 秒写超时。
  - 当匹配帖子数 `<= async_export_threshold`（默认 `10000`）时，**同步流式返回文件内容**。
  - 当匹配帖子数 `> async_export_threshold` 时，**自动创建后台异步导出任务**并返回 `202 Accepted`。
- **路径参数**：
  - `kind`：`threads` 或 `users`。
  - `id`：正整数 TID 或 UID。
- **查询参数**：

| 参数 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `format` | `string` | 否 | `markdown`（默认）或 `zip` |
| `start_at` | `string` | 否 | 起始发帖时间闭区间边界；支持无小数秒 RFC3339 或 `YYYY-MM-DDTHH:mm:ss` / `YYYY-MM-DDTHH:mm`（按服务配置时区解析） |
| `end_at` | `string` | 否 | 结束发帖时间闭区间边界；格式同 `start_at`，不能早于 `start_at` |
| `uids` / `author_uids` | `string[]` | 否 | 仅 `kind=threads` 允许；按作者 UID 过滤（支持重复参数，单值支持逗号、中文逗号或空白分隔，两者合并去重） |

- **响应**：
  - `200 OK`（同步下载）：
    - `Content-Type`：`text/markdown; charset=utf-8` 或 `application/zip`
    - `Content-Disposition`：`attachment; filename="<kind>-<id>.<md|zip>"`
    - 响应体：文件二进制流。
  - `202 Accepted`（转异步任务）：
    - 响应头：`Location: /api/v1/export-tasks/<id>`
    - 响应体：`ExportTask` 对象。
  - `400 Bad Request`：目标无已保存匹配内容、格式/时间/UID 参数非法、或对 `users` 传入作者过滤参数。
- **示例**：
  ```bash
  curl -sS -D - -o out.zip \
    -H "Authorization: Bearer $API_TOKEN" \
    "http://127.0.0.1:8989/api/v1/exports/threads/12345678?format=zip&uids=1001,1002&start_at=2026-01-01T00:00:00"
  ```

#### 5.5 `GET /api/v1/export-tasks`

- **说明**：列出最近 100 条异步导出任务（查询前会自动清理过期文件并更新状态）。
- **响应（`200 OK`）**：
  ```json
  {
    "tasks": [ { "...": "ExportTask" } ],
    "async_export_threshold": 10000,
    "export_retention_days": 7
  }
  ```

#### 5.6 `GET /api/v1/export-tasks/:id`

- **说明**：查询单条异步导出任务状态（若已过 `expires_at` 会实时标记为 `expired` 并清理文件）。
- **响应**：`200 OK` 返回 `ExportTask`；`404` 不存在。

#### 5.7 `GET /api/v1/export-tasks/:id/download`

- **说明**：下载已完成且未过期的异步导出文件（支持 `Range` 断点续传，已解除 30 秒写超时）。
- **响应**：
  - `200 OK` / `206 Partial Content`：附带 `X-Content-Type-Options: nosniff`、`Content-Type`、`Content-Disposition: attachment; filename="..."` 与文件流。
  - `404 Not Found`：任务不存在。
  - `409 Conflict`：任务处于 `queued`、`running`、`failed` 或 `interrupted` 尚未生成可下载文件。
  - `410 Gone`：导出文件已过期并清理。

---

### 模块 6：资源管理与下载

**核心对象说明**：

- **`Resource`**：`original_name` (`string`), `url` (`string`), `path` (`string`, 相对 `assets/` 路径), `mime` (`string`), `size` (`int64`), `http_status` (`int`), `ignored` (`bool`), `error` (`string`)。
- **`AssetFile`**：`path` (`string`), `size` (`int64`), `modified` (`string`, UTC RFC3339), `temporary` (`bool`)。

#### 6.1 `GET /api/v1/resources`

- **说明**：只读扫描 SQLite 磁盘占用（主库 + WAL + SHM）、`assets/` 目录文件统计、可处理缺失资源、无引用资源记录、无引用磁盘文件、临时文件与待迁移历史扁平资源数量。容量均为原始字节整数。
- **响应（`200 OK`）**：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `database_bytes` | `int64` | SQLite 主库、`-wal` 与 `-shm` 文件逻辑总字节数 |
| `assets_bytes` | `int64` | `assets/` 下普通文件总字节数（不计符号链接） |
| `assets_count` | `int64` | `assets/` 下普通文件总数 |
| `not_found_count` | `int64` | 已确认远端返回 404 的缺失资源数 |
| `ignored_count` | `int64` | 已人工忽略的缺失资源数 |
| `legacy_flat_count` | `int64` | 仍位于根目录等待分片迁移的历史扁平资源记录数 |
| `settings` | `object` | `{"download_enabled": boolean}` |
| `missing` | `Resource[]` | 当前可选择补下载或忽略的缺失资源列表 |
| `unreferenced` | `Resource[]` | 不再被任何帖子引用的资源元数据记录 |
| `unreferenced_files` | `AssetFile[]` | 磁盘上无正文引用的普通资源文件 |
| `temporary_files` | `AssetFile[]` | 磁盘上的 `.export-*` / `.download-*` / `.tmp/` 临时文件 |

#### 6.2 `POST /api/v1/resources`

- **说明**：修改新帖子采集完成后的资源自动下载开关（仅影响开关本身，默认关闭）。
- **请求体（JSON）**：`{"download_enabled": true}`
- **响应（`200 OK`）**：`{"download_enabled": true}`

#### 6.3 `POST /api/v1/resources/redownload`

- **说明**：选择性重新下载当前可处理的缺失资源（已解除 30 秒写超时）。要求 `download_enabled=true` 且所有传入 URL 均在当前扫描的 `missing` 列表中（404 与已忽略资源不可重下）。单条下载失败记录错误日志与 `error`/`http_status`，不会中止其余所选项。
- **请求体（JSON）**：`{"urls": ["https://img.nga.178.com/attachments/..."]}`（非空数组）
- **响应**：
  - `200 OK`：`{"downloaded": 2}`（本次成功下载的个数）
  - `400 Bad Request`：列表为空、包含不可处理 URL、或未启用资源下载。
  - `409 Conflict`：核验模式禁用。

#### 6.4 `POST /api/v1/resources/ignore`

- **说明**：将指定的可处理缺失资源标记为忽略（后续扫描不再列入 `missing`，计入 `ignored_count`）。
- **请求体（JSON）**：`{"urls": ["https://..."]}`（非空且均须在当前 `missing` 列表中）
- **响应**：`200 OK` `{"ignored": 1}`；`400` 列表为空或包含不可处理项。

#### 6.5 `POST /api/v1/resources/migrate`

- **说明**：无需请求体。幂等地将历史位于 `assets/` 根目录的扁平资源按内容 SHA-256 前两位迁移到 `<hash[:2]>/<sha256>.<ext>` 子目录，并同步更新数据库 `resources.path`（已解除 30 秒写超时）。
- **响应（`200 OK`）**：
  ```json
  {
    "migrated_files": 120,
    "updated_records": 120,
    "skipped": 0
  }
  ```

#### 6.6 `POST /api/v1/resources/cleanup`

- **说明**：重新扫描并删除超过 24 小时且无正文引用的普通文件与临时文件（不删除帖子正文，不跟随符号链接）。清理前需取得账号/采集独占锁。
- **请求体（JSON）**：`{"confirm": true}`（必须为 `true`，否则返回 `400`）
- **响应**：
  - `200 OK`：`{"removed": 5}`
  - `400 Bad Request`：`confirm` 不为 `true`
  - `409 Conflict`：当前有采集或账号独占操作正在运行（`ErrBusy`）

#### 6.7 `GET /api/v1/assets/*name`

- **说明**：下载或读取 `assets/` 目录下的普通文件，支持扁平文件名及分片子目录路径（如 `/api/v1/assets/ab/abcdef...jpg`）。支持 HTTP `Range` 请求。
- **响应头**：`X-Content-Type-Options: nosniff`、`Content-Disposition: attachment`。
- **安全与异常提示**：拒绝路径穿越、反斜杠、隐藏文件（`.` 开头）和符号链接。**注意**：当前实现中若目标文件不存在或路径校验失败均映射为 `500 Internal Server Error`（而非 `404`/`400`），调用方请按非 200 错误处理并检查 `trace_id`。

---

### 模块 7：通知、渠道与收件箱

**核心对象说明**：

- **`Channel`**：`id` (`int64`), `name` (`string`), `kind` (`"bark"` | `"feishu"`), `enabled` (`boolean`)。敏感接收地址与密钥加密存储，不在接口返回。
- **`SystemAlert`**：`id`, `key`, `title`, `body`, `url`, `created_at`, `updated_at`, `resolved_at` (`string | null`), `deliveries` (`Delivery[]`)。
- **`InboxEvent`**：`id`, `post_id`, `read` (`boolean`), `created_at`, `post` (`Post`), `sources` (`[{"kind", "event_id", "watch_id", "label"}]`), `deliveries` (`Delivery[]`)。
- **`Delivery`**：`id`, `event_id`, `alert_id` (`omitempty`), `channel_id`, `channel_name`, `status` (`"pending"` | `"sent"` | `"failed"` | `"cancelled"`), `attempts` (`int`), `next_attempt` (`string`), `error` (`string`), `trace_id` (`string`), `updated_at` (`string`)。

#### 7.1 `GET /api/v1/notifications`

- **说明**：获取飞书应用配置状态、全部通知渠道、系统告警及收件箱事件列表（按页返回，每页 50 条）。注意：API 固定返回全部事件（不使用页面端的 `filter` 参数）。
- **查询参数**：`page`（正整数，默认 `1`）。
- **响应（`200 OK`）**：
  ```json
  {
    "alerts": [ { "...": "SystemAlert" } ],
    "app": { "configured": true, "app_id": "cli_xxx" },
    "channels": [ { "...": "Channel" } ],
    "events": [ { "...": "InboxEvent" } ]
  }
  ```

#### 7.2 `POST /api/v1/feishu-app`

- **说明**：保存或更新全局唯一的飞书自建应用凭据（通知与 Bot 共用）。若已有配置，留空字段会保留原值；首次配置时两个字段均不能为空。
- **请求体（JSON）**：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `app_id` | `string` | 条件必填 | 飞书应用 App ID（更新时留空保留原值） |
| `app_secret` | `string` | 条件必填 | 飞书应用 App Secret（更新时留空保留原值） |

- **响应（`200 OK`）**：`{"configured": true}`；`400` 凭据为空。

#### 7.3 `POST /api/v1/channels`

- **说明**：创建通知渠道（创建后默认对未解除的系统告警入队）。
- **请求体（JSON）**：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `name` | `string` | 是 | 渠道显示名称（非空白） |
| `kind` | `string` | 是 | `"bark"` 或 `"feishu"` |
| `enabled` | `boolean` | 否 | 是否启用（默认 `false`） |
| `server_url` | `string` | 否（Bark） | Bark 服务地址，默认 `https://api.day.app`；须为无 userinfo/query/fragment 的 HTTP/HTTPS URL |
| `device_key` | `string` | 是（Bark） | Bark 设备 key |
| `group` | `string` | 否（Bark） | Bark 推送分组 |
| `receive_id` | `string` | 是（飞书） | 飞书接收目标 ID（须先配置飞书自建应用） |
| `receive_id_type` | `string` | 否（飞书） | 接收 ID 类型，默认 `chat_id`；支持 `chat_id`、`open_id`、`user_id`、`union_id`、`email` |

- **响应**：`201 Created` 返回 `Channel` 对象；`400` 参数无效或未配置飞书应用。

#### 7.4 `POST /api/v1/channels/:id`

- **说明**：更新指定通知渠道（注意使用 **`POST`** 方法）。与原渠道同 `kind` 时，`server_url`、`device_key`、`receive_id`、`receive_id_type` 留空会保留原值；`group` 按本次传入值更新（未传或空串即清空）。
- **响应**：`200 OK` 返回 `Channel` 对象；`400` / `404`。

#### 7.5 `POST /api/v1/channels/:id/enable`

- **说明**：启用渠道（并对未解除的系统告警入队），无需请求体。
- **响应**：`200 OK` `{"status": "ok"}`；`404` 不存在。

#### 7.6 `POST /api/v1/channels/:id/disable`

- **说明**：停用渠道（停止新增投递和自动重试），无需请求体。
- **响应**：`200 OK` `{"status": "ok"}`；`404` 不存在。

#### 7.7 `POST /api/v1/channels/:id/delete`

- **说明**：删除通知渠道，无需请求体。若渠道仍被任意监控的 `channel_ids` 引用，返回 `400`；删除时会取消关联未完成投递并保留历史收件箱记录。
- **响应**：`200 OK` `{"status": "ok"}`；`400` / `404`。

#### 7.8 `POST /api/v1/channels/:id/test`

- **说明**：向已启用渠道发送一条测试通知，无需请求体。
- **响应**：`200 OK` `{"status": "ok"}`；`400` 渠道未启用；`404` 不存在；`409` 核验模式禁用；`500` 发送失败。

#### 7.9 `POST /api/v1/inbox/:id/read`

- **说明**：将指定收件箱事件（`InboxEvent.id`）标记为已读，无需请求体。
- **响应**：`200 OK` `{"read": true}`；`404` 不存在。

#### 7.10 `POST /api/v1/inbox/:id/unread`

- **说明**：将指定收件箱事件标记为未读，无需请求体。
- **响应**：`200 OK` `{"read": false}`；`404` 不存在。

#### 7.11 `POST /api/v1/deliveries/:id/retry`

- **说明**：将未发送成功的投递记录（`Delivery.id`）重置为 `pending`、清零尝试次数 `attempts` 并立即排入发送队列，无需请求体。
- **响应**：
  - `200 OK`：`{"status": "pending"}`
  - `400 Bad Request`：所属渠道已停用、投递已成功发送、或关联系统告警已解除。
  - `404 Not Found`：投递记录不存在。

---

### 模块 8：飞书 Bot 管理

**核心对象说明**：

- **`BotSettings`**：`enabled` (`boolean`), `group_count` (`int`, 已配置允许群数量，群 ID 列表不回显), `code_expires` (`string | null`), `status` (`"disabled"` | `"connecting"` | `"connected"` | `"reconnecting"` | `"failed"`), `last_error` (`string`)。
- **`BotBinding`**：`id` (`int64`), `created_at` (`string`, UTC RFC3339)。不暴露真实 OpenID / ChatID。

#### 8.1 `GET /api/v1/bot`

- **说明**：查询飞书 Bot 状态配置与已绑定管理员编号列表。
- **响应（`200 OK`）**：
  ```json
  {
    "settings": { "...": "BotSettings" },
    "bindings": [ { "id": 1, "created_at": "2026-09-20T08:00:00Z" } ]
  }
  ```

#### 8.2 `POST /api/v1/bot`

- **说明**：启停飞书 Bot 并配置允许执行命令的群 Chat ID。启用前必须已配置飞书自建应用。
- **请求体（JSON）**：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `enabled` | `boolean` | 是 | 是否启用飞书长连接 Bot |
| `groups` | `string \| null` | 否 | 允许执行指令的群 `chat_id` 列表，使用空白分隔；**省略或传 `null` 保留原配置，传 `""` 清空** |

- **响应**：`200 OK` 返回更新后的 `BotSettings`；`400` 未配置飞书应用或 JSON 格式无效。

#### 8.3 `POST /api/v1/bot/bind-code`

- **说明**：生成一个 **10 分钟** 有效的一次性管理员绑定码，无需请求体。新码生成后立即使旧码失效；绑定码仅在本次响应中明文返回一次，服务端仅保存哈希摘要。必须先启用 Bot。
- **响应（`200 OK`）**：
  ```json
  {
    "code": "RANDOM_ONE_TIME_CODE",
    "expires_at": "2026-09-20T08:10:00Z"
  }
  ```
- **错误**：`400` Bot 未启用。

#### 8.4 `POST /api/v1/bot/bindings/:id/revoke`

- **说明**：撤销指定管理员绑定（`BotBinding.id`），撤销后立即失去 Bot 指令与续期操作权限，无需请求体。
- **响应**：`200 OK` `{"status": "ok"}`。

---

### 模块 9：Cookie 续期管理

**核心对象说明**：

- **`RenewalSettings`**：`enabled` (`boolean`), `binding_id` (`int64`), `configured` (`boolean`, 是否已保存登录名与密码)。
- **`RenewalRequest`**：`id` (`string`), `binding_id` (`int64`), `status` (`"awaiting_confirmation"` | `"preparing"` | `"awaiting_captcha"` | `"submitting"` | `"validating_cookie"` | `"success"` | `"failed"` | `"cancelled"` | `"expired"` | `"interrupted"`；无历史记录时为空串), `error` (`string`), `created_at` (`string`), `expires_at` (`string`)。

#### 9.1 `GET /api/v1/renewal`

- **说明**：查询续期配置、最近一次续期交互记录（若当前活动交互已过有效期，查询时会自动流转为 `expired`）及可选的管理员绑定列表。
- **响应（`200 OK`）**：
  ```json
  {
    "settings": { "enabled": true, "binding_id": 1, "configured": true },
    "request": { "...": "RenewalRequest" },
    "bindings": [ { "id": 1, "created_at": "2026-09-20T08:00:00Z" } ]
  }
  ```

#### 9.2 `POST /api/v1/renewal`

- **说明**：保存 Cookie 续期配置与 NGA 登录账号密码。登录名与密码加密存储且永不回显；**修改配置会自动取消当前正在进行的活动续期交互**。
- **请求体（JSON）**：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `enabled` | `boolean` | 是 | 是否开启续期 |
| `binding_id` | `int64` | 条件必填 | `enabled=true` 时须为有效的 `BotBinding.id` |
| `name` | `string` | 条件必填 | NGA 登录用户名；留空保留原值，首次启用时不能为空 |
| `password` | `string` | 条件必填 | NGA 登录密码；留空保留原值，首次启用时不能为空 |

- **响应**：`200 OK` 返回 `RenewalSettings`；`400` 凭据缺失或绑定已失效。

#### 9.3 `POST /api/v1/renewal/start`

- **说明**：手动向已指定的管理员飞书私聊发送一次续期确认消息（10 分钟有效），无需请求体。若当前已有未结束的活动交互，直接复用并返回该 `RenewalRequest`。前置要求：非核验模式、已启用续期、已启用飞书 Bot、绑定有效且已保存一份初始 NGA Cookie。
- **响应**：
  - `200 OK`：返回 `RenewalRequest`（状态通常为 `awaiting_confirmation`）。
  - `400 Bad Request`：前置配置缺失或绑定失效。
  - `409 Conflict`：核验模式禁用。

#### 9.4 `POST /api/v1/renewal/cancel`

- **说明**：取消当前活动续期交互（包括中断正在进行的远端登录步骤），原有效 NGA Cookie 保持不变，无需请求体。若当前没有活动交互，幂等返回成功。
- **响应**：
  - `204 No Content`：无响应体。
  - `400 Bad Request`：尚未配置 NGA 账号。

#### 9.5 `POST /api/v1/renewal/test`

- **说明**：预检续期所需全部前提条件（NGA 账号已配置、续期账号密码已保存、Bot 已启用、管理员绑定有效、飞书应用已配置），并实际探测 NGA 登录 RSA 公钥与图形验证码协议是否可用（**不提交密码、不触发续期确认**），无需请求体。
- **响应**：
  - `200 OK`：`{"ok": true, "detail": "协议正常（RSA 公钥与验证码可用）"}`
  - `400 Bad Request`：前置条件缺失。
  - `409 Conflict`：核验模式禁用。
  - `502 Bad Gateway` / `500`：探测 NGA 登录协议失败。

---

## 三、典型程序调用编排示例

### 1. 触发手动采集并轮询至完成

```bash
# 1. 发起手动采集，从 Location 头或 JSON id 获取运行记录地址
RUN_LOC=$(curl -sS -D - -o /dev/null -X POST \
  -H "Authorization: Bearer $API_TOKEN" \
  http://127.0.0.1:8989/api/v1/watches/1/run \
  | awk -F': ' 'tolower($1)=="location"{print $2}' | tr -d '\r')

# 2. 轮询运行状态直到 status 不再为 running
curl -sS -H "Authorization: Bearer $API_TOKEN" "http://127.0.0.1:8989${RUN_LOC}"
```

### 2. 导出内容（自动兼容同步流式下载与超阈值异步任务）

```bash
# 发起导出请求（例如导出 TID=12345678 为 ZIP）
HTTP_CODE=$(curl -sS -w "%{http_code}" -D headers.txt -o response.bin \
  -H "Authorization: Bearer $API_TOKEN" \
  "http://127.0.0.1:8989/api/v1/exports/threads/12345678?format=zip")

if [ "$HTTP_CODE" = "200" ]; then
  mv response.bin thread-12345678.zip
elif [ "$HTTP_CODE" = "202" ]; then
  # 从 Location 头（例如 /api/v1/export-tasks/5）轮询，直到 status == "completed"
  TASK_LOC=$(awk -F': ' 'tolower($1)=="location"{print $2}' headers.txt | tr -d '\r')
  curl -sS -H "Authorization: Bearer $API_TOKEN" "http://127.0.0.1:8989${TASK_LOC}"
  # 完成后下载文件：
  curl -sS -o thread-12345678.zip \
    -H "Authorization: Bearer $API_TOKEN" \
    "http://127.0.0.1:8989${TASK_LOC}/download"
fi
```

### 3. 发起 UID 历史回填并查询进度

```bash
# 1. 为 UID 监控（id=2）发起 2026-01-01 至今的静默回帖回填
curl -sS -i -X POST \
  -H "Authorization: Bearer $API_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"start_date":"2026-01-01"}' \
  http://127.0.0.1:8989/api/v1/watches/2/backfills

# 2. 按 Location 头（如 /api/v1/backfills/1）轮询结果
curl -sS -H "Authorization: Bearer $API_TOKEN" http://127.0.0.1:8989/api/v1/backfills/1
```
