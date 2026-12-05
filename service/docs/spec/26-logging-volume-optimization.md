# Spec26：日志分级与体积治理

## Goal

当前 Go 服务端将全部日志固定在 `info` 级别输出，没有 `debug` 分级与日志级别配置；每次函数调用都会打印 `event=start`/`event=end` 两条日志，且所有正常快速 SQL、无新增的例行采集流水账和可重试 NGA 告警（含完整 JSON 堆栈）均全量落盘并明文保留 30 天。生产实测 30 天未压缩日志超过 1.5 GB（约 623 万行，透明压缩后磁盘仍占 337 MB），信噪比极低。

完成后，服务在默认 `info` 级别下仅记录有业务意义的结果摘要、慢查询与异常排障信息（预计月度未压缩体积降至数十 MiB 以内），同时支持通过配置切换至 `debug` 级别还原完整多层调用链与全量 SQL，兼顾日常存储占用与深度排障能力。

## Behavior

- **可配置日志级别**：
  - 新增启动配置 `log_level`（环境变量 `NGA_REMINDER_LOG_LEVEL`），支持 `debug`、`info`、`warn`、`error`（忽略大小写与首尾空白），默认值 `info`；无效取值在启动校验时明确报错并以非零退出码结束。
  - 运行配置管理页（`/admin/settings/runtime`）与 `/api/v1/settings` 展示当前生效的 `log_level`。
- **调用链与过程日志分级**：
  - 保留 `trace_id`、`span_id`、`parent_span_id`、`operation` 在跨层调用中的上下文传播及 HTTP `X-Request-ID` 响应头。
  - 各层操作的 `event=start` 与 `event=end` 过程日志下沉至 `debug` 级别；默认 `info` 不输出调用链起止壳子，开启 `debug` 时可还原完整多层调用关系。
  - 批处理与循环内的高频原子操作（凭据/密钥加解密、单条资源文件读写与迁移、导出循环内逐条查库）在 `info` 下不产生逐条过程日志，仅在入口边界输出批处理结果摘要或失败错误。
- **SQL 日志按错误与慢查询收敛**：
  - 保留 `sql-YYYY-MM-DD.log` 独立分流、按配置时区跨午夜切分、30 天自动清理与占位符脱敏行为。
  - `info` 级别下，仅记录执行失败的 SQL（`error`，同时输出到终端与 SQL 文件；正常的“未找到记录”不升级为 `error`）以及耗时 ≥ 100ms 的慢查询（`warn`，写入 SQL 文件）。
  - 耗时 < 100ms 的正常 SQL 下沉至 `debug`，仅在 `log_level=debug` 时全量写入 `sql-YYYY-MM-DD.log`。
- **后台采集与常规业务日志精简**：
  - 每次监控采集（TID/UID）在 `info` 下不再拆为调度触发、启动、逐页抓取、逐次 NGA HTTP、资源处理与结束等多条流水账：
    - 逐次外部 NGA HTTP 请求与逐页抓取过程下沉至 `debug`；
    - 仅当本次采集为**手动触发**、**有新增保存（`saved > 0`）**、**发生状态变化（如基线完成、认证暂停、跳过/缺失）**或**执行失败**时，在 `info` 输出一条精简运行摘要（包含 `watch_id`、TID/UID、`run_id`、`source`、`status`、`pages`、`saved`、`duration_ms`、`trace_id`、`source_trace_id`）；
    - 例行自动采集且无新增、无状态变更的成功运行（`saved == 0`）下沉至 `debug`；无新增帖子时跳过无意义的资源收集调用及相应日志。
  - 服务启停、配置/账号/监控变更、通知投递结果、Bot 指令与连接状态变化、Cookie 续期关键阶段、同步/异步导出任务结果、资源补下载/迁移/清理汇总在 `info` 保留精简摘要；正常 HTTP 请求保留单条 `event=http` 摘要，其中 `/healthz` 与 `/admin/static/*` 的正常 2xx/3xx 访问下沉至 `debug`。
  - 保持后台空 tick 只读轮询的静默行为不变。
- **可预期告警去堆栈与 `causes` 去重**：
  - 预期内或可自动重试的瞬时告警（如 NGA 2048 繁忙重试、无总数回复列表的空 503 分页结束、单张失效资源 404/5xx 下载失败、导出缺失资源回退、HTTP 404/405 未匹配路由）不再附带完整 JSON 堆栈，以单条精简结构化日志记录（NGA 每次重试合并为单条 `debug`/`warn`，不连续输出两条）；仅在最终任务或请求失败的错误边界记录一次完整错误原因与 `stack`。
  - 错误原因列表 `causes` 去除相邻重复项，避免同一错误文本因包装层重复打印多遍。

## Constraints

- 沿用现有 `zerolog`、无颜色传统文本格式、已知凭据脱敏、`app-YYYY-MM-DD.log` / `sql-YYYY-MM-DD.log` 命名及 30 天保留规则（[Spec14](14-daily-file-logging.md)），不破坏现有日志目录清理与故障回退逻辑。
- 沿用配置优先级（环境变量 > JSON 配置文件 > 默认值）与单机单进程、`CGO_ENABLED=0` 约束。
- 实施时同步更新 [AGENTS.md](../../AGENTS.md)、[Spec01](01-runtime-and-logging.md)、[Spec14](14-daily-file-logging.md) 与 [服务端文档](../README.md) 中与新分级约定冲突的描述。
- 不改变监控采集、调度、通知、Bot、续期、内容导出与资源存储的业务行为（跳过空帖子切片的无操作资源收集除外）。

## Out of Scope

- 日志文件 gzip 压缩、按单文件大小二次切分、可配置保留天数或远程日志采集平台。
- 运行期间免重启热更新日志级别，或在管理页提供在线日志查看/下载功能。
- 独立 PG 迁移工具（`tools/pg-migrate`）的日志策略改造，以及独立 Chromium 扩展（`extension-standalone/`）的 `console.*` 日志。
- 重写通知收件箱查询结构或修改数据库表结构。

## Acceptance Criteria

- [x] `log_level` 支持配置文件与 `NGA_REMINDER_LOG_LEVEL` 覆盖，默认 `info`；非法值导致明确启动失败；管理页与 `/api/v1/settings` 正确展示生效值。
- [x] 默认 `info` 下，正常请求与后台采集不输出 `event=start`/`event=end` 日志，不记录耗时 < 100ms 的正常 SQL；`sql-*.log` 仅出现失败 SQL（`error`，同步到终端）与耗时 ≥ 100ms 的慢查询（`warn`）。
- [x] 设置 `log_level=debug` 后，恢复完整多层 `start`/`end` 调用链（含 `trace_id`/`span_id`/`parent_span_id`/`operation`）与全量参数化 SQL 记录，后台空 tick 只读检查仍保持静默。
- [x] 默认 `info` 下，例行自动采集且 `saved == 0` 的成功运行不刷业务流水账；手动运行、`saved > 0`、状态变更及失败均输出包含关键业务字段和 `trace_id` 的摘要；批量导出与资源迁移不再按条输出高频过程日志。
- [x] NGA 繁忙重试、资源下载 404/5xx、HTTP 404/405 等可预期告警不再打印完整 `stack`；真正失败的错误边界与 panic 仍保留完整 `stack`（函数/文件/行号）、脱敏处理及去重后的 `causes`。
- [x] 相关文档与规范完成同步；在 `service/` 内执行 `gofmt` 检查、`CGO_ENABLED=0 go build ./...`、`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go test -count=1 -timeout=30s ./...` 与 `git diff --check` 全部通过。

## Notes

2026-12-05 实现与自测完成：

- 主模块在 `service/` 下执行 `gofmt -l cmd internal web`（无差异）、`CGO_ENABLED=0 go build ./...`、`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go test -count=1 -timeout=30s ./...` 全数通过。
- 独立迁移模块 `service/tools/pg-migrate` 执行 `CGO_ENABLED=0 go build ./...` 与 `CGO_ENABLED=0 go vet ./...` 通过。
