# 服务端文档

服务端文档统一在本目录维护，使用中文，专业术语可保留英语。开发规范见 [AGENTS.md](../AGENTS.md)。

| 目录 | 内容 | 入口 |
| --- | --- | --- |
| `plan/` | 整体计划、阶段依赖与推进状态 | [Go 重构计划](plan/README.md) |
| `spec/` | 功能目标、行为、约束与验收标准 | [阶段 Spec 列表](plan/README.md#阶段与交付物) |
| `ticket/` | 确有拆分需要时的实施任务 | [Ticket 说明](ticket/README.md) |

计划引用 Spec，Ticket 引用对应 Spec；各处只维护自身内容，避免重复记录需求和状态。

供外部程序与脚本对接的完整后台 HTTP API 参考见 [后台 HTTP API 文档](api.md)（共 52 个接口，含鉴权、错误码、请求/响应字段及调用示例）。

本轮 14 项修复及迁移补全见 [Spec12](spec/12-rust-parity-fixes.md)。

Markdown 渲染的替换需求见 [Spec13](spec/13-markdown-rendering.md)，实施状态统一见 [重构计划](plan/README.md)。

文件日志与 SQL 分流见 [Spec14](spec/14-daily-file-logging.md)。

管理台采用已选定的 B 方案：顶部导航与监控状态看板，见 [UI 重设计 Spec15](spec/15-admin-ui.md)。运行概览为 `/admin`；监控在 `/admin/watches`，内容在 `/admin/library`，收件箱在 `/admin/inbox`，通知渠道在 `/admin/channels`，账号与运行配置归入 `/admin/settings`。原有监控详情、正文、续期、Bot、资源及导出路由保留。

TID/UID 内容的秒级闭区间导出与统一导出悬浮窗见 [Spec16](spec/16-time-ranged-content-export.md)。

服务端全量测试的 30 秒预算与 fixture 时序约束见 [Spec17](spec/17-test-runtime.md)。

资源维护页的 SQLite 与 assets 磁盘占用统计见 [Spec18](spec/18-resource-storage-usage.md)。

资源容量展示、404 记录、选择性补下载与忽略见 [Spec19](spec/19-resource-retry-management.md)。

大帖子自动异步导出、任务状态与 7 天文件保留见 [Spec20](spec/20-async-content-export.md)。

主题导出按作者 UID 列表过滤见 [Spec21](spec/21-thread-export-uid-filter.md)。

大规模内容导出的性能优化与基准约束见 [Spec22](spec/22-export-performance-optimization.md)。

已保存帖子分页跳转（按页数/首末页）与主题内按 UID/昵称精确搜索见 [Spec23](spec/23-saved-post-navigation-and-search.md)。

资源按 Hash 前两位分目录存储与历史扁平资源迁移见 [Spec24](spec/24-sharded-asset-storage-migration.md)。

管理台方案 3 重设计（悬浮胶囊导航、深浅色三态外观、Bento 概览、右侧监控检查抽屉与卡片流式帖子阅读）见 [Spec25](spec/25-bento-admin-ui.md)。

日志分级与体积治理（`log_level` 配置、过程调用链与常规 SQL 下沉 `debug`、可预期告警去堆栈及 `causes` 去重）见 [Spec26](spec/26-logging-volume-optimization.md)。

TID 监控按匿名昵称推送通知（`anonymous_names` 独立白名单、与 `author_uids` 并集匹配及匿名格式规范化）见 [Spec27](spec/27-thread-anonymous-author-notifications.md)。

行为对照见 [Rust / Go 功能与实现差异核验表](plan/rust-go-parity-audit.md)，包含 API 对应、功能内部差异、后期修复迁移情况及本地验证结果。

真实数据迁移的配置、水位及导出核验见 [2026-09-20 迁移实机测试](plan/live-migration-test-2026-09-20.md)。

## 本地运行

需要 Go 1.27.0 或更新版本。所有构建和检查设置 `CGO_ENABLED=0`。SQLite 使用 [libtnb/sqlite](https://github.com/libtnb/sqlite) 的 GORM 驱动，底层为纯 Go 的 modernc SQLite，无需安装 SQLite、C 编译器或数据库服务。

从仓库根目录准备配置：

```bash
cd service
umask 077
cp config.example.json config.json
```

编辑 `config.json`，替换 `api_token` 和 `encryption_key`。API token 可自定义，只要求不全为空白；部署密钥沿用旧 Rust 的格式要求，可用 `openssl rand -base64 32` 生成。示例密钥是占位符，需替换后启动。

```bash
./start.sh
```

也可从仓库根目录执行 [启动脚本](../start.sh)：`./service/start.sh`。脚本强制 `CGO_ENABLED=0`，每次先构建 `service/bin/nga-reminder` 再以前台进程运行。无参数时以 `service/` 为工作目录，自动读取该目录的 `config.json`；文件不存在时使用默认值和环境变量，缺少必要凭据会明确报错。脚本不生成或覆盖配置。

指定其他配置文件时，参数原样交给服务；相对配置路径以调用脚本时的工作目录为基准。例如从仓库根目录执行：

```bash
./service/start.sh -config ./service/config.local.json
```

服务默认监听 `0.0.0.0:8989`。在局域网其他机器上打开 `http://<服务端局域网 IP>:8989/admin`；服务端本机也可打开 [本地管理页](http://127.0.0.1:8989/admin)。管理页直接访问，无需登录，可配置 NGA 账号、管理 TID/UID 监控、配置自动频率与免拉取时段、手动采集和浏览已保存帖子。启动配置更改在重启后生效。

已有配置文件需同步将 `listen_address` 改为 `0.0.0.0:8989`，或在启动时设置 `NGA_REMINDER_LISTEN_ADDRESS=0.0.0.0:8989`。旧配置中的 `admin_username`、`admin_password`、`cookie_secure` 已移除，升级时删除这些字段。

也可以编译后运行；管理页和时区数据已包含在二进制内：

```bash
CGO_ENABLED=0 go build -o bin/nga-reminder ./cmd/server
./bin/nga-reminder -config config.json
```

使用 Ctrl-C 或向服务进程发送 SIGTERM 停止。启动脚本通过 `exec` 运行二进制，脚本 PID 即服务 PID。服务取消正在执行的采集，最多等待 10 秒处理已有 HTTP 请求，保存中断结果后关闭网络和数据库连接；普通运行日志同时输出到当前终端和日志目录，SQL 日志单独保存；只有 error SQL 同时输出到终端。异常退出留下的 `running` 记录在下次启动时标为 `interrupted`，保留已提交水位；未暂停的监控到期后重新运行，也可手动重跑，不补造离线期间的每次任务。

## Docker Compose 部署

需要 Docker Engine 和 Docker Compose（`docker compose`）。[Compose 模板](../compose.example.yaml) 使用 [Dockerfile](../Dockerfile) 从源码构建，固定 Go 1.27.0、`CGO_ENABLED=0`，运行镜像包含 HTTPS CA，管理页与时区数据随二进制提供。

从仓库根目录准备本地部署文件：

```bash
cd service
umask 077
cp -n compose.example.yaml compose.yaml
```

所有启动配置直接填写在 `compose.yaml` 的 `environment` 中，无需准备或挂载 `config.json`。替换 `NGA_REMINDER_API_TOKEN` 和 `NGA_REMINDER_ENCRYPTION_KEY`；后者可用 `openssl rand -base64 32` 生成。字段含义与下方[配置表](#配置)一致，布尔值写成字符串 `"true"` / `"false"`。本地 `compose.yaml` 已被 Git 忽略，配置和运行数据也不进入镜像构建上下文。

```bash
docker compose up -d --build
docker compose ps
curl -fsS http://127.0.0.1:8989/readyz
docker compose logs --tail=100 -f server
```

管理页为 `http://<宿主机局域网 IP>:8989/admin`。服务监听 `0.0.0.0:8989`；修改宿主机端口时，只改 `ports` 冒号左侧，例如 `"8990:8989"`，容器监听端口保持 8989。

模板默认只挂载数据目录：宿主机 `service/data/` 对应容器 `/app/data/`，SQLite 为 `nga-reminder.db`，资源为 `assets/`。容器重建后数据仍保留；改数据目录时调整 `volumes` 左侧即可。旧 Rust 的 assets 在其他位置时，按[迁移说明](plan/migration-runbook.md#核验与上线)额外挂载原资源目录，不必复制文件。与源码启动共享同一数据目录时，先停止原进程，保持单进程运行并沿用原部署密钥。

核验模式将 `NGA_REMINDER_BACKGROUND_ENABLED` 改成 `"false"` 后执行 `docker compose up -d`，核验完成再改回 `"true"` 并执行同一命令。修改环境变量需要重新创建容器，单独 `restart` 不会加载新配置。已有 Rust 数据仍按[阶段 09](spec/09-data-migration.md)迁移验收，不能直接挂载旧库或用空库代替迁移。

```bash
# 停止；再次启动保持配置与数据
docker compose stop
docker compose up -d

# 删除容器，保留宿主机上的数据目录
docker compose down

# 更新源码后重新构建并替换容器
docker compose up -d --build
```

升级前先停止服务，备份整个 `data/` 和本地 Compose 配置，另行保管部署密钥。服务自行将日志写入 `/app/data/logs`（宿主机默认 `service/data/logs`），按天切分并保留 30 天，不依赖 Docker 日志驱动。Compose 中的 `json-file` 仅额外保留终端输出，`docker compose logs -f` 看不到非 error SQL；完整 SQL 见 `sql-YYYY-MM-DD.log`。Ctrl-C 只结束日志跟随，不会停止服务。Compose 字段语义见 [Docker 官方说明](https://docs.docker.com/reference/compose-file/services/)。

## GHCR 镜像发布

[服务端镜像工作流](../../.github/workflows/service-image.yml) 使用 `service/Dockerfile` 构建 Go 服务端的 `linux/amd64` 镜像，推送到 `ghcr.io/<owner>/<repo>`；镜像仓库名自动转为小写。例如 GitHub 仓库 `Example/NGAReminder` 对应 `ghcr.io/example/ngareminder`。

| 触发方式 | 行为与镜像标签 |
| --- | --- |
| 推送到 `main`，且修改 `service/**` 或该 workflow | 检查后发布 `main` 和 `sha-<完整提交 SHA>` |
| 推送服务端正式标签，如 `v0.2.0` | 检查后发布 `v0.2.0`、`0.2.0`、`latest` 和提交 SHA 标签 |
| 推送预发布标签，如 `v0.2.0-rc.1` | 发布带预发布版本的标签和提交 SHA 标签，不更新 `latest` |
| Actions 页面手动运行 | 对所选分支或标签执行相同检查并发布；分支使用分支名标签 |
| PR 修改服务端或 workflow | 运行 Go 检查及 Docker 构建，不登录或推送 GHCR |

发布前执行 `gofmt` 检查、`go build ./...`、`go vet ./...` 和 `go test -count=1 -timeout=30s ./...`；Go 版本读取 `service/go.mod`，设置 `CGO_ENABLED=0`。镜像包含来源与提交信息，使用 BuildKit 缓存，并生成 provenance 与 SBOM。`latest` 仅由正式版本标签更新；扩展的 `vX.Y.Z-standalone` 标签不会触发服务端发布。

认证使用 GitHub 自动提供的 `GITHUB_TOKEN`，发布 job 具有 `packages: write` 权限，无需另配 GHCR 密码。已有同名 package 需允许当前仓库通过 Actions 写入；首次发布的 package 默认私有，如需匿名拉取，在 GitHub Packages 中将其可见性改为 Public。权限和可见性详见 [GitHub Container registry 文档](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)。

工作流合并到默认分支后，可在 Actions 的 **Publish Service Docker Image → Run workflow** 中选择包含该文件的分支运行。正式发布示例（版本号按实际发布替换）：

```bash
git tag -a v0.2.0 -m "Release Go service v0.2.0"
git push origin v0.2.0
```

使用预构建镜像部署时，将本地 `compose.yaml` 的 `build: .` 替换为 `image: ghcr.io/<owner>/<repo>:0.2.0`，保留原有 `environment`、端口和数据挂载。私有镜像先在部署机器上登录 GHCR。完成升级前备份后，拉取并重新创建容器：

```bash
docker compose pull server
docker compose up -d --no-build server
```

`scripts/release.sh` 仍只负责扩展版本；Go 镜像使用上述 Git 标签或手动工作流发布。

## 配置

已有 Rust PG 数据先使用 [migrate-pg.sh](../migrate-pg.sh) 完整导出并转换为 SQLite，见[迁移操作说明](plan/migration-runbook.md)。脚本输出可独立使用的 SQLite、完整 PG 表数据快照和核验报告，支持离线重放；assets 保留原挂载，不参与迁移。确认目标库和密钥后再按以下配置启动 Go。

优先级为 **环境变量 > JSON 文件 > 默认值**。环境变量名称是 `NGA_REMINDER_` 加字段的大写形式，例如 `NGA_REMINDER_DATABASE_PATH`。直接运行二进制并省略 `-config` 时仅使用默认值与环境变量；启动脚本无参数时会自动选择 `service/config.json`。沿用旧服务的行为，忽略尚未使用的配置字段，不额外限制配置文件大小。

| 字段 | 默认值 / 要求 |
| --- | --- |
| `listen_address` | `0.0.0.0:8989`，监听所有网卡，使用 `host:port`；端口 0 表示由系统分配 |
| `database_path` | `data/nga-reminder.db`，本地持久化 SQLite 文件，不能为 `:memory:` |
| `assets_path` | `data/assets`，本地资源目录 |
| `logs_path` | `data/logs`，日志目录；环境变量为 `NGA_REMINDER_LOGS_PATH` |
| `log_level` | `info`，日志级别（`debug`/`info`/`warn`/`error`）；环境变量为 `NGA_REMINDER_LOG_LEVEL` |
| `api_token` | 必填，不能全为空白，无最小长度要求；按原值匹配，不裁剪空白 |
| `encryption_key` | 必填，标准 Base64 编码，解码后为 32 字节，与数据库分开保管 |
| `timezone` | `Asia/Shanghai`，有效的 IANA 时区 |
| `nga_user_agent` | `Mozilla/5.0 (compatible; NGA-Reminder/0.1)`，沿用旧 Rust 默认值，供 NGA 请求使用 |
| `max_download_bytes` | `10485760`（10 MiB），资源下载字节上限，正整数 |
| `async_export_threshold` | `10000`，单次导出匹配帖子数超过该阈值时自动转为异步导出，正整数 |
| `export_retention_days` | `7`，异步导出文件本地保留天数，正整数 |
| `store_raw_payload` | `false`；开启后为新保存的帖子保留完整原始 JSON，不回抓旧内容 |
| `background_enabled` | `true`；设置 `false` 进入关闭后台任务的核验模式 |

文件中的相对数据库、资源和日志路径以配置文件所在目录为基准；环境变量覆盖的相对路径也使用这个基准。没有配置文件时，以进程工作目录为基准。首次启动创建数据目录和当前所需表，启动过程不会写回配置文件。

临时关闭后台任务：

```bash
NGA_REMINDER_BACKGROUND_ENABLED=false ./start.sh
```

该开关仅改变本次进程的运行模式，不改写业务开关。管理页会显示“后台任务已关闭”；凭据校验和手动采集也返回 409，保证核验期间不访问 NGA。仍可查询和管理本地数据。自动调度和后续阶段的后台任务同样受此开关控制。

启动失败会以非零退出码结束。日志指出配置字段或无法访问的路径，并保留错误原因和栈；常见原因是密钥编码不正确、端口被占用、数据目录不可写或数据库不属于 Go 服务。

## 管理入口与健康检查

| 请求 | 认证与行为 |
| --- | --- |
| `GET /` | 跳转 `/admin` |
| `GET /admin` | 无需认证，账号、监控、已保存主题和运行设置 |
| `GET /admin/watches/:id` | 监控配置、手动运行和最近 20 次结果；运行中每 3 秒刷新 |
| `GET /admin/threads/:tid?page=1` | 已保存帖子及安全富文本，每页 50 条 |
| `GET /api/v1/settings` | `Authorization: Bearer <api_token>`；未认证返回 401 |
| `GET /healthz` | 无需认证，进程能处理请求时返回 200 |
| `GET /readyz` | 无需认证，SQLite 查询成功返回 200，不可访问返回 503 |

Web 管理用于可信内网，不设置后台用户名、密码或会话；管理页由服务端直接读取业务数据。API token 用于脚本等独立 API 调用，页面不包含 token。登录和退出接口已移除；来自其他站点的写请求仍会被拒绝。

`/api/v1/settings` 只返回监听地址、数据路径、时区、后台开关、资源下载上限、raw 保存开关、当前时间和数据库状态；健康检查不返回运行配置。所有应用 HTTP 响应包含 `X-Request-ID`，错误 JSON 中也包含 `trace_id`。路径按表格精确匹配，多余的尾斜杠返回 404。

```bash
curl -i http://127.0.0.1:8989/healthz
curl -i http://127.0.0.1:8989/readyz
```

调用管理 API 时，将 `NGA_REMINDER_API_TOKEN` 设为与启动配置一致的值：

```bash
curl -i -H "Authorization: Bearer $NGA_REMINDER_API_TOKEN" http://127.0.0.1:8989/api/v1/settings
```

## NGA 账号与监控

1. 在管理页粘贴完整 Cookie（可带 `Cookie:` 前缀），或留空 Cookie、填写 passport UID/CID。点击“校验并保存凭据”。校验请求使用需要认证的用户回复接口；公开资料页可读不能证明 Cookie 有效。
2. 展开“新增 TID 监控”或“新增 UID 监控”，填写目标、备注和采集频率。每个 TID、每个 UID 各只保留一个监控。创建后进入自动调度，未配置或未验证账号时等待账号恢复。TID 可选择初始化模式，UID 固定从首次成功运行的水位开始。
3. 进入详情，可调整星期/时间段覆盖间隔和免拉取时段，也可点击“手动运行一次”。手动请求立即返回，不同 TID/UID 监控可同时运行；页面展示来源、开始/结束时间、页数、新增数量、错误摘要和运行关联 ID。同一 watch 正在运行时重复触发或修改返回 409，其他 watch 可运行和修改；账号操作与资源清理仍需等待采集结束。
4. 从详情或概览的“已保存主题”进入帖子列表。正文按安全富文本显示，支持常用 NGA 标记、来源链接与资源地址；UID watch 详情可进入该用户内容。资源下载和导出见下文。

账号只保留一份。Cookie 以 AES-256-GCM 加密后写入 SQLite；页面/API 只显示脱敏 UID、可用状态和最近校验结果。替换失败保留原凭据及其状态，并展示新凭据失败原因。“校验已保存凭据”确认失效或采集返回认证错误时，账号进入 `auth_paused`；重新校验成功或保存有效新凭据后解除认证暂停，保留用户的暂停选择。失效时独立创建系统告警，向所有启用的 Bark/飞书渠道去重排队；不依赖续期开关。恢复后关闭告警，通知页/API 可查看告警和投递结果，未解除的失败告警可重试。

TID 初始化与重跑规则：

- **保存全部可访问历史（`full`）**：可设置“历史页面并发数”1～16（默认 1），首页之后按配置分批并发抓取，按页序保存主楼、回复和楼中楼，完成整轮后建立静默基线。热门引用不另存一份。
- **从现在开始（`from_now`）**：首次成功运行读取首页和末页，以实际楼层建立水位，不导入旧帖子。后续保存新楼层及实际请求页面上的新评论；旧楼层下的评论按 NGA 发帖时间与基线时间区分，若未提供时间则不把它当作新评论。不为发现历史页的新评论重拉整帖。
- 两种模式都不产生历史通知。后续增量先查首页，回复总数和总页数均未增长、且没有到期缺口时只请求首页；有增长时从水位所在页读到本轮末页，保存新楼层、已记录缺口和符合条件的评论，并按自然键去重。使用首页返回的页数快照，本轮期间新增的尾页留到下轮。
- 每页内容与本轮计数一并提交；整轮成功才提交最终水位、基线和远端分页快照。中途失败保留部分内容但不更新这些进度；重跑通过唯一键复用已存内容，不修改已有正文。旧 Go 数据缺少快照时只从已有水位补查尾部，首次成功后持久化快照，不重建全量基线。
- 手动暂停同时阻止自动和手动运行；恢复后继续使用原水位。主题不存在时标为 `missing`，后续不得自动抓取，可手动重试恢复。待审核标为 `skipped_pending`，保留原水位。
- 修改 TID 或初始化模式会重置基线；只改并发数、备注或调度配置不影响水位。也可选择模式后单独重置基线。重置和删除监控都保留帖子及运行记录，已保存内容始终可从概览进入。

历史页面并发配置见 [Spec11](spec/11-thread-page-concurrency.md)：仅 TID 全量初始化及重置后的全量初始化生效，增量/UID/补偿仍逐页处理。API 字段为 `history_concurrency`，创建时省略默认 1，修改时省略保留原值，SQLite 升级和重启均保留配置。

NGA 单次 HTTP 请求超时 15 秒；所有监控、历史回填和凭据校验共用 120 QPM 限流，相邻请求启动至少间隔 500 毫秒，响应可以重叠，不按监控数量设置并发上限。用户主题/回帖接口返回 2048“服务器忙”时，每次失败响应后等待 3 秒再重试，最多请求 10 次（首次加 9 次重试）；账号校验仍受 25 秒整体超时限制。空 HTTP 503 每两秒重试、最多 3 次。单轮采集失败保留已提交水位；可手动重跑，或等待下一次调度。认证暂停与主题不存在会停止自动抓取，待审核或临时失败则按间隔再次运行。

NGA 采集与凭据校验遇到 302 等重定向时沿用 Rust 自动跟随，最多 10 次跳转，最终响应成功后继续采集；跳转超限或最终响应失败仍保留原水位。每次跳转继续计入 120 QPM；同源保留 Cookie，跨主机、端口或协议时移除敏感头。日志中的 `Following NGA redirect` 可查看跳转状态、次数及来源/目标主机。

UID 初始化与增量规则：

- 每轮先读取用户资料页；成功运行后将 GBK 页面中的用户名写入 API 的 `title` 字段，并显示在监控概览与详情中，不覆盖手工备注。资料页缺少用户对象或返回 UID 不符时标记 `missing` 并停止自动采集，不推进水位；网络或 JSON 解析失败仍可重试。候选主题/PID 不存在只使本轮失败，UID 保持可重试，不能停掉整个用户。
- 首次分别读取主题/回帖列表中首个含有效候选的页面，记录 `(发布时间, TID)` 与 `(发布时间, PID)` 水位，不访问历史帖子详情、不导入历史。不能因无权记录使页面较短而提前结束；无有效候选且还有后页时继续寻找。
- 后续只补全新候选：主题只请求第 1 页并保存目标 UID 的主楼；回帖只按 TID/PID 请求目标内容。详情作者必须仍为目标 UID；按 PID 获取的 `lou=0` 仍保存为回复，不会覆盖主楼或另一个 PID。
- 主题和回帖沿用 Rust 的增量停止规则：处理完整页后，遇到小于或等于原水位的候选即停止翻页，同秒内容按 TID/PID 区分，同页其他新候选仍会保存。不为旧主题的新回复扫描全部历史；没有遇到水位才按分页信息继续。两份列表首页均已达水位、没有新增时，通常共读 3 页（资料、主题、回帖），有新增则按需增加列表页和详情请求。
- 未到水位且未知总数的回复列表满页继续，短页或成功页后的空体 503 结束；已知总数时空体 503 仍是失败。第一页空体 503、业务失败、缺少分页信息均不能当作空列表。
- 两份列表和所需详情全部成功后，内容、两份水位和运行结果在一个 SQLite 事务中提交。失败不写入本轮部分内容，也不推进任意一份水位。明确的成功空列表可以建立空水位。
- 重置或修改 UID 后重新静默建立水位；已有帖子保留并按自然键去重。详情页面显示两份水位，内容可在概览的“已保存主题”浏览。符合条件的增量由阶段 04 通知链路处理；历史回复可通过下文的静默回填补充。

用户初始请求头沿用 Rust：主题/回帖列表仅显式发送配置的 `User-Agent`、`Sec-Fetch-User: ?1` 和三个 Passport Cookie 字段（用户名字段可选）；资料页保留通用头与完整 Cookie，初始 `Referer` 指向目标 UID 的完整资料页 URL，跳转时按上一跳更新。具体约束见 [阶段 03 Spec](spec/03-user-monitoring-and-scheduling.md)。

## 自动调度与免拉取

每个监控的基础间隔默认 60 秒，范围 30～86400 秒；可以添加多个星期/时间段覆盖规则，按配置顺序取第一条命中规则，否则用基础间隔。正常运行结束后以结束时刻的规则计算下次执行时间，并与下一规则开始/结束边界取较早者。例如 08:59 基础间隔一小时、09:00 起每 30 秒，下次执行为 09:00。单进程每秒检查到期监控，按到期顺序启动所有空闲的到期 watch；长任务不会阻塞其他 watch，同一 watch 尚未收尾时不会再次启动。

星期为 `1`～`7`（周一至周日），时间使用严格 `HH:MM`。开始包含、结束不包含；例如周一 `23:00`～`02:00` 包含周二凌晨，归属于周一。起止相同表示开始日该时刻至次日同一时刻。所有判断使用服务配置时区。

免拉取与间隔覆盖分别维护，自动到期时先判断免拉取；命中后不访问 NGA，记录 `skipped_no_fetch`，将下次时间移到相交或首尾相接时段的共同结束，不每分钟重复跳过。每周全天免拉取时，记录一次后等待配置变更，`next_run_at` 和 `no_fetch_until` 为 `null`。手动运行绕过免拉取，且不破坏已经记录的本段跳过；手动暂停、认证暂停和正在采集仍会阻止运行。

创建、恢复或保存监控配置后重新进入到期检查；自动与手动使用同一个运行入口。启动时将遗留 `running` 记录标记为 `interrupted`，到期后只重新运行一次，不追补离线的定时次数。账号修复仅解除认证暂停，不改变手动暂停。

调度字段可同时用于创建和修改，例如：

```json
{
  "kind": "uid",
  "uid": 2001,
  "label": "关注用户",
  "interval_seconds": 60,
  "interval_rules": [
    {"weekdays": [1, 2, 3, 4, 5], "start": "09:00", "end": "18:00", "interval_seconds": 300}
  ],
  "no_fetch_periods": [
    {"weekdays": [1, 2, 3, 4, 5, 6, 7], "start": "23:00", "end": "07:00"}
  ]
}
```

修改时省略调度字段保留原值；传 `[]` 清空对应规则。兼容阶段 02 的 TID 请求：省略 `kind` 时默认 `tid`，原监控升级后使用 60 秒基础间隔，原暂停状态和基线保持。

独立 API 均要求 `Authorization: Bearer <api_token>`，写入 body 为 JSON：

| 请求 | 参数 / 返回 |
| --- | --- |
| `GET /api/v1/nga-account` | 脱敏账号状态；不返回 Cookie 或密文 |
| `PUT /api/v1/nga-account` | `{"cookie":"…"}` 或 `{"passport_uid":"…","passport_cid":"…"}`；校验成功才保存 |
| `POST /api/v1/nga-account/check` | 校验当前已保存凭据，无需 body |
| `GET /api/v1/watches` | 概览：`account`、`watches`、`threads`；监控附带 `last_run`、`next_run_at`、`no_fetch`、`no_fetch_until` |
| `POST /api/v1/watches` | TID：`{"kind":"tid","tid":1001,"label":"备注","init_mode":"full","history_concurrency":4}`；UID：`{"kind":"uid","uid":2001,"label":"备注"}`；创建返回 201 |
| `GET /api/v1/watches/:id` | `watch` 和该 watch 最近 20 次 `runs`，以及 `timezone`、`background_enabled` |
| `PUT /api/v1/watches/:id` | 完整目标配置：`kind`、对应的 `tid` 或 `uid`、`label`；TID 还需 `init_mode`，可带 `history_concurrency`（1～16）和调度字段 |
| `POST /api/v1/watches/:id/pause`、`.../resume` | 暂停 / 恢复，无需 body |
| `POST /api/v1/watches/:id/reset` | TID：`{"init_mode":"full"}` 或 `{"init_mode":"from_now"}`；UID 可省略 body，重新静默建立水位 |
| `DELETE /api/v1/watches/:id` | 仅删除监控配置，保留帖子 |
| `POST /api/v1/watches/:id/run` | 返回 202、运行记录和 `Location: /api/v1/runs/:id` |
| `GET /api/v1/runs/:id` | 运行状态、时间、来源、页数、新增数量、错误摘要和关联 ID |
| `GET /api/v1/threads/:tid/posts?page=1` | `posts`、`total`、`page`、`total_pages` 和最近 `runs`，每页 50 条；支持可选 `search_by=uid\|author` 与 `q` 精确筛选 |

参数错误返回 400，记录不存在返回 404，已有任务、手动暂停或核验模式返回 409，NGA 认证拒绝返回 422。远端故障不会被当作空数据成功；错误响应包含 `trace_id`，详细原因和栈见日志。

## 数据与日志

基础业务表为 `accounts`、`watches`、`runs`、`posts`，阶段 04～08 增加通知、Bot、续期、资源、历史回填与楼层缺口表；GORM 启动时升级已有 Go 数据库，保留阶段 02 的 TID 水位、内容和暂停状态，并将旧 TID 唯一索引替换为分别约束 TID/UID 的索引。旧会话表不再读写，其他业务表随后续功能增加。帖子通过 `(tid, key)` 唯一键去重：主楼为 `main`，普通回复和楼中楼均为 `pid:<PID>`；楼中楼保留 JSON 嵌套确定的父键，`comment_to_id` 仅作为原始元数据保存。

持久化时间统一使用 UTC，页面按配置时区展示。部署密钥用于 NGA 凭据加密落盘，API token 保留在配置中；密钥丢失后不能解密已存 Cookie。资源文件与导出临时文件保存在资源目录；备份时与数据库一同保存。

SQLite 使用 WAL、5 秒 busy timeout 和单连接。数据库通过 `application_id` 标记归属；非空且没有 Go 标记的 SQLite 会被拒绝打开，避免误用旧 Rust 数据库。Go 必须使用独立的数据路径，旧 PG 数据通过 [阶段 09](spec/09-data-migration.md) 显式迁移。

日志级别由 `log_level`（或 `NGA_REMINDER_LOG_LEVEL`）控制，默认为 `info`，有效配置加载后服务直接写入 `logs_path`，无需重定向或 Docker `json-file`。普通日志同时输出到 stdout 和 `app-YYYY-MM-DD.log`；SQL 日志只写入 `sql-YYYY-MM-DD.log`，error SQL 也输出到终端。`info` 级别下，`sql-*.log` 仅记录失败 SQL（`error`）与耗时 ≥ 100ms 的慢查询（`warn`），常规快速 SQL、各层 `event=start`/`event=end` 过程日志与外部 HTTP 过程日志均下沉至 `debug`；切换为 `log_level=debug` 时还原完整多层调用链与全量 SQL。SQL 不混入普通文件，但业务边界仍在普通日志中记录操作失败，可用同一 trace 关联。两类文件与终端均为无颜色的传统文本，格式为 `时间 级别 消息 key=value ...`。启动成功日志中的 `listen_address` 显示实际监听地址和端口。迁移工具的 stderr 日志使用相同格式。一次请求中的操作共用 `trace_id`，在上下文中传播 `span_id`、`parent_span_id` 与 `operation`；SQL 记录挂在对应 repository 操作下，使用占位符，不打印实参；HTTP 只记录匹配的路由，不记录 query、请求头或表单内容（正常 `/healthz` 与 `/admin/static/*` 下沉至 `debug`）。

日志文件日期和文本时间使用配置的 `timezone`。午夜后第一条日志自动切换日期，同一天重启追加原文件；保留今天及此前 29 个自然日，启动和跨天写入时清理更早的 `app-YYYY-MM-DD.log`、`sql-YYYY-MM-DD.log`，不删除其他文件、目录或符号链接。日志路径不可用时启动失败；运行期间文件写入、切分或清理失败会在 stdio 报错，正常退出关闭文件。配置加载之前的引导日志仅输出到终端。修改 `logs_path` 或时区后重启生效。

异步采集使用独立 trace：运行记录中的 `trace_id` 对应采集，`source_trace_id` 对应触发 HTTP 请求或实际开始业务的调度操作；`info` 级别下仅在手动触发、`saved > 0`、状态变更或失败时输出一条包含 watch ID、TID/UID、耗时与结果数量的摘要日志，例行无新增的自动采集（`saved == 0`）下沉至 `debug`。后台空 tick 的只读检查保持静默（含 repository/SQL）；采集、投递、续期过期处理、楼层缺口过期和 Bot 连接变更开始时再按需记录业务摘要与状态变化，检查失败仍记录错误详情和 stack trace。NGA HTTP 日志在 `debug` 记录脱敏 URL、状态、耗时，Cookie 不写入日志。

错误由终止操作的入口记录一次，带 `error`、`causes`（去除相邻重复项）、`stack`；栈在错误创建或第三方边界捕获，包含函数、文件和行号。预期内告警（如 NGA 繁忙重试、单资源 404/5xx 下载失败、HTTP 4xx 拒绝）仅输出无堆栈的精简结构化日志。panic 恢复为通用 500 响应，原始栈留在日志中。先对 `message`、`error`、`causes`、`reason` 中的已知凭据脱敏，再转换成文本，关联 ID、数字及其他字段保持完整；业务代码仍需按 [规范](../AGENTS.md#调用链与日志) 显式选择安全字段。

## 开发检查

管理页前端代码位于 [`web/templates/`](../web/templates/)，包括模板内的样式和脚本；[`web/embed.go`](../web/embed.go) 将其嵌入服务端二进制。修改后重新编译即可生效，无需独立的前端构建步骤。`internal/handler/` 负责路由、数据组装及响应渲染。

在 `service/` 下执行：

```bash
gofmt -w cmd internal web
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test ./...
```

测试使用假凭据和临时 SQLite，覆盖配置、免登录管理页、API token、数据库故障、panic、完整调用链和脱敏，以及 Cookie 失效/替换、TID/UID 初始化与增量、详情作者核对、PID 回复身份、重置/删除、中断与重启、旧 Go SQLite 升级、调度边界和免拉取。故障入口只存在于测试中，不进入生产路由。NGA fixture 位于 [testdata/nga](../internal/infrastructure/testdata/nga/)，复制自 [Rust 脱敏样本](../../archive/rust-service/service/tests/fixtures/nga/README.md)；测试内构造分页、新楼层和业务错误，只有远端 HTTP transport 被替换，Gin、NGA Client、service 与 SQLite 均实际执行。测试不访问真实 NGA、飞书或 Bark。

## 通知与收件箱（阶段 04）

从概览进入 `/admin/notifications`。先配置飞书自建应用（所有通知目标共用），再添加 Bark 或飞书接收者；Bark 默认服务地址 `https://api.day.app`，支持自定义 HTTP/HTTPS 地址、设备 key 和分组。飞书需开启机器人并授予消息发送与图片上传权限，SDK 使用 [官方 Go SDK](https://github.com/larksuite/oapi-sdk-go)。应用保存后显示“已配置”并回显 App ID，表单默认锁定；点击“修改”后才能编辑，保存或取消后恢复锁定。App Secret 与完整接收地址加密保存，不在页面或 API 回显；修改时敏感字段留空保留，分组按本次输入更新。

在 watch 详情中选择多个通知渠道；TID 可配置作者 UID 白名单与匿名昵称白名单（两者取并集，仅匹配命中 UID 或命中的匿名发言 `author_uid < 0`，匿名昵称自动规范化末尾 `?`/`？` 与 `#anony_` 编码，两者同时留空表示所有作者），UID 仅匹配目标用户。初始化、重置后的基线、白名单外内容保持静默。匹配的新内容进入收件箱，未选渠道也可查看及标记已读。一个帖子只有一条事件，每个渠道只有一条投递，多个监控命中时追加来源。

投递异步执行，失败不回滚采集进度；最多尝试五次，重试间隔依次为 1、4、9、16 分钟，耗尽后可手动重试。关闭渠道阻止新增投递和自动重试；被 watch 引用时不能删除，解除引用后删除会保留历史并取消未成功投递。重启保留事件、已读状态与投递结果；外部已接收但本地尚未记成功时可能重发。

飞书卡片按 [Rust 通知规则](spec/04-notifications.md) 渲染原始正文：Reply 标签显示为可读文字，保留粗体、引用、换行等格式；标题超长时截取前 80 字并追加省略号，正文最多 2000 字并带超长提示。仅正文中的前三个图片位置尝试上传，成功图片显示在正文后，失败和超出的图片集中保留为编号链接，最后显示蓝色“查看帖子”按钮。同一应用复用已上传的图片；下载限三个 HTTPS 域名、10 MiB 和 30 秒，允许最多四次白名单内 HTTPS 跳转。Bark 使用原有纯文本摘要。

API 均使用 Bearer token，写入 JSON：

| 请求 | 参数 / 行为 |
| --- | --- |
| `GET /api/v1/notifications?page=1` | 应用 `configured` 状态与 `app_id`（不含 Secret）、脱敏渠道和每页 50 条收件箱事件，包含来源与投递结果 |
| `POST /api/v1/feishu-app` | `app_id`、`app_secret`，留空保留原值 |
| `POST /api/v1/channels`、`POST /api/v1/channels/:id` | `name`、`kind`（`bark`/`feishu`）、`enabled`；Bark 使用 `server_url`、`device_key`、`group`；飞书使用 `receive_id`、`receive_id_type`（默认 `chat_id`，也支持 `open_id`/`user_id`/`union_id`/`email`） |
| `POST /api/v1/channels/:id/test` | 对已启用渠道发送测试通知，核验模式禁用 |
| `POST /api/v1/channels/:id/enable`、`.../disable`、`.../delete` | 启停 / 删除渠道 |
| `POST /api/v1/inbox/:id/read`、`.../unread` | 修改已读状态 |
| `POST /api/v1/deliveries/:id/retry` | 将未成功投递重新加入发送，计数归零；渠道须存在且启用 |

watch 创建/更新额外接受 `channel_ids`、`author_uids` 与 `anonymous_names` 数组；省略保留原配置，空数组清空。阶段 03 数据升级时已有 TID 内容建立静默观察记录，不会把历史帖子重新当作通知。


## 飞书 Bot（阶段 05）

在飞书自建应用中启用机器人、消息接收事件 `im.message.receive_v1` 和长连接订阅，授予私聊/群内 @机器人消息读取及消息发送权限。应用凭据与通知共用，在 `/admin/bot` 独立启停 Bot、查看连接状态和错误；应用配置改变后自动重连，连接启动失败每 30 秒再试。`background_enabled=false` 同时阻止 Bot 接入与发送。

管理页生成十分钟有效的一次性绑定码，管理员私聊 `/bind <code>` 完成绑定。绑定码只展示一次，数据库仅存摘要；身份和私聊地址加密保存。页面可撤销绑定，之后立即失去操作权限。

已绑定管理员支持 `/help`、`/status`、`/watch list`、`/watch run <watch_id>`。运行遵循管理页的暂停、账号、单 watch 互斥与 120 QPM 限流，接受后回复运行编号，不代表采集已经成功。群内需显式配置允许的 chat ID，发送者仍须已绑定；绑定仅支持私聊。群地址不回显，替换时勾选“更新允许群”。

消息 ID 在 SQLite 中先登记再执行业务，重复推送与正常重启重放不重复运行。异常退出发生在接收登记后时，用户需重新发出命令；不回放未完成副作用。日志记录独立消息 trace、命令类别和业务/回复调用，不记录原始私聊内容、绑定码或收件地址。SDK 内部日志关闭，网络请求统一由项目的 HTTP 日志记录。

| API（Bearer token） | 参数 / 行为 |
| --- | --- |
| `GET /api/v1/bot` | 脱敏设置、连接状态和绑定编号 |
| `POST /api/v1/bot` | `enabled`，可选 `groups`（空白分隔 chat ID 字符串）；省略保留，空串清空 |
| `POST /api/v1/bot/bind-code` | 返回一次性 `code`、`expires_at`，新码使旧码失效 |
| `POST /api/v1/bot/bindings/:id/revoke` | 撤销管理员身份 |


## Cookie 续期（阶段 06）

管理概览的“NGA 账号”区域提供“手动续期”按钮和“续期设置与记录”入口。在 `/admin/renewal` 启用续期，填写 NGA 登录名/密码，选择已绑定管理员；敏感字段留空保留，不回显。需先保存一份 NGA Cookie 确定预期 UID。配置变更取消活动交互，重新选择管理员后再发起。

采集或校验已保存 Cookie 时，只有从可用转为明确认证失败才发送一次确认；网络错误、繁忙不触发登录。也可在页面手动发起，有活动交互时复用，不提前停用有效 Cookie。

指定管理员在原绑定私聊中使用 `/login status`、`/login confirm <request_id>`、`/login captcha <request_id> <code>`、`/login cancel <request_id>`。确认后建立独立 NGA 登录会话，上传并实际发送图形验证码后才等待六位答案；提交时按 NGA 页面公钥进行 RSA 加密。候选 Cookie 通过认证接口校验且 UID 与原账号一致后，在同一事务中替换并解除认证暂停，保留手动暂停。

交互有效期十分钟；密码/验证码/图片失败、取消、过期、配置或账号变更都需重新发起。短信、手机或腾讯挑战提示手动更新 Cookie。登录上下文仅在内存中，结束立即丢弃；启动时将未完成记录标记中断，不恢复密码或验证码提交。应用凭据改变也使原交互无法继续。不自动重试密码。

| API（Bearer token） | 参数 / 行为 |
| --- | --- |
| `GET /api/v1/renewal` | 脱敏配置、管理员绑定列表与最近交互 |
| `POST /api/v1/renewal` | `enabled`、`binding_id`、`name`、`password`；敏感字段留空保留 |
| `POST /api/v1/renewal/cancel` | 取消活动交互（包括正在进行的网络步骤），无活动时幂等返回 204；原 Cookie 保持不变 |
| `POST /api/v1/renewal/test` | 检查已保存凭据、管理员私聊绑定和 Bot 配置，再探测 NGA 公钥/验证码协议；返回 `ok`、`detail`，不提交密码或发起续期 |
| `POST /api/v1/renewal/start` | 向指定私聊发送确认，返回活动交互；核验模式禁用 |

页面和普通 API 不返回密码、验证码或 Cookie；结果带可理解的阶段与错误，内部日志保留调用链及错误栈。


## 内容、导出与资源（阶段 07）

用户汇总在 `/admin/users`，显示监控用户昵称、已存帖子数、涉及主题数和最近发布时间，包含零内容和暂停的 UID。独立主题元数据保留版面、作者、覆盖范围与最后观察时间；仅保存用户回复的主题也有标题，无帖主题仍列出。Web 原帖链接在页码已知时使用页码锚点，通知继续使用 `tid&pid`；旧 Go 未保存的页码和原始 JSON 不会伪造。

TID 内容在 `/admin/threads/:tid`，UID watch 详情中的“查看用户帖子”进入 `/admin/users/:uid`，每页 50 条。UID 页面和导出只读取该 UID 已保存内容，按 TID 分组，不额外访问 NGA。Web 和通知保留现有标记解析；Web 支持段落、强调、引用、代码、链接、图片及折叠，未知标记保留文本，HTML 只输出允许标签和 HTTP(S) 链接。相对图片路径通过已存资源元数据解析。

Markdown 按 [Spec13](spec/13-markdown-rendering.md) 复刻 ngapost2md 的渲染规则，支持 NGA app_api 混合标记、表情、匿名编码、骰子、折叠、音视频及带作者/时间的引用。接口已经提供可读匿名名时直接保留；仅转换仍为 `#anony_…` 的文本，不改写数据库。代码块保持原文，折叠使用 `<details>`。引用目标在本次导出中时使用文内跳转，否则回退原帖链接；跨主题主楼锚点互不冲突。普通 Markdown 引用远程资源，ZIP 优先引用已打包文件；表情保持在线地址，导出不补抓正文或下载资源。

页面提供 Markdown 和 ZIP 下载。以开始时的最大帖子 ID 固定内容范围，每批最多 200 条、按 TID/楼层/父子关系/内部 ID 稳定排序。主题导出支持可选作者 UID 列表过滤（逗号或空白分隔，留空表示全部作者），并可与时段闭区间筛选组合；文内引用和 ZIP 打包均遵守过滤后的导出范围。匹配帖子数不超过 `async_export_threshold`（默认 10000 条）时沿用同步流式下载；超过阈值时自动创建后台异步导出任务，文件保存在数据库同级 `exports/` 目录并默认保留 `export_retention_days`（默认 7 天），可在内容库 `/admin/exports` 查看进度与下载，过期自动清理且不受资源维护 24 小时清理影响。Markdown 包含标题、作者、时间、楼层/父帖和原帖链接。ZIP 包含 `content.md`、`metadata.json` 和 `assets/` 中已保存的相关资源，共享文件只打包一次，缺失项使用远程地址。批量导出、异步导出下载、资源补下载和历史资源迁移均解除普通 HTTP 响应的 30 秒写入期限，仍随客户端断开取消。

`/admin/resources` 管理下载开关及维护。默认关闭下载，仅保留资源地址；开启后采集在正文提交后下载，单个失败不会回滚正文、水位或通知。也可重新下载已有内容缺失的资源。下载仅允许 HTTPS 的 `img.nga.cn`、`img.nga.178.com`、`img4.nga.178.com`、`img6.nga.cn`、`img7.nga.cn`、`img8.nga.cn`，禁止跳转、自定义端口和 userinfo。接受成功 2xx，不限制附件 MIME，支持音视频、7z 和未知二进制；按 `max_download_bytes` 检查声明长度及实际字节数，默认 10 MiB。落盘路径统一按内容 SHA-256 前两位分目录保存为 `<hash[:2]>/<sha256>.<ext>`，扩展名优先取附件原文件名（其次 URL），清洗为最多 10 位 ASCII 字母数字；未知类型用 `.bin`。二进制不写入 SQLite。飞书图片上传仍单独限制前三个域名。

资源页的扫描只读，每次打开时统计 SQLite 主库、WAL 与 SHM 的逻辑大小，并统计 assets 中的普通文件总数与逻辑大小；符号链接不计入。页面容量使用 B/KiB/MiB/GiB 可读单位，API 仍返回原始字节整数。可处理的缺失资源默认收起，展开后可全选、反选、补下载所选项或忽略所选项；已确认 404 与已忽略资源只统计数量，不再列出或下载。页面同时统计待迁移的历史扁平资源数量（`legacy_flat_count`），提供一键按 Hash 前两位迁移历史资源文件并同步更新数据库路径的幂等操作。

页面同时显示无引用元数据、无引用普通文件和临时文件。勾选确认再清理时重新扫描，只删除超过 24 小时且没有正文引用的普通文件和临时文件；保护同内容共享文件，不跟随文件或目录符号链接，不删除正文。资源下载期间清理会等待；有采集或账号操作时返回忙碌提示。

| API（Bearer token） | 行为 |
| --- | --- |
| `GET /api/v1/users` | `users` 汇总：`watch_id`、`uid`、`username`、`post_count`、`thread_count`、`last_published_at` |
| `GET /api/v1/users/:uid/posts?page=1` | 目标用户的已保存内容及分页信息（含 `total_pages`） |
| `GET /api/v1/exports/threads/:id?format=markdown`、`.../users/:id?format=zip` | `format` 为 `markdown` 或 `zip`；可选 `start_at`、`end_at` 按 `published_at` 秒级闭区间筛选；主题导出额外支持可选 `uids`（或 `author_uids`，逗号/空白分隔或重复参数）过滤作者 UID。匹配条数不超过 `async_export_threshold` 时直接流式返回文件，超过阈值时返回 `202` 与异步任务详情 |
| `GET /api/v1/export-tasks`、`GET /api/v1/export-tasks/:id`、`GET /api/v1/export-tasks/:id/download` | 查询异步导出任务列表、单条任务详情及下载有效期内已完成文件（未完成返回 409，已过期返回 410） |
| `GET /api/v1/resources` | 只读资源扫描及下载设置；`database_bytes`、`assets_bytes`、`assets_count`、`not_found_count`、`ignored_count`、`legacy_flat_count` 返回当次统计 |
| `POST /api/v1/resources` | `{"download_enabled":true}`，修改下载开关 |
| `POST /api/v1/resources/redownload` | `{"urls":["https://..."]}`，只重新下载所选可处理缺失项，返回成功数；失败项保留错误并写日志 |
| `POST /api/v1/resources/ignore` | `{"urls":["https://..."]}`，忽略所选可处理缺失项，返回忽略数 |
| `POST /api/v1/resources/migrate` | 将历史根目录扁平资源按内容 SHA-256 前两位迁移至子目录并同步数据库路径，幂等返回 `migrated_files`、`updated_records`、`skipped` |
| `POST /api/v1/resources/cleanup` | `{"confirm":true}`，重新扫描并清理符合条件的旧文件 |
| `GET /api/v1/assets/*name` | 下载资源目录内的普通文件（支持分片子目录路径），拒绝越界和符号链接 |


## 历史回填与楼层补偿（阶段 08）

UID watch 详情中填写起始日期，提交历史回帖回填。开始时间为配置时区该日零点（包含），结束时间固定为创建时刻；只读取回复列表及目标 PID 详情，不抓历史主题或整个讨论。详情再次检查 UID 和时间范围，`lou=0` 的 PID 仍作为独立回复保存。后台任务关闭、Cookie 无效、输入错误或已有采集/回填时拒绝提交。

回填与实时监控独立，可在手动暂停、免拉取期间显式运行；不修改水位、基线、手动暂停或调度时间，不生成收件箱事件和投递。导入的帖子为该 UID watch 建立静默观察记录，避免随后重跑把同批历史当作通知。明确的 NGA 认证失败仍会暂停账号并沿用续期提示，手动暂停配置不变。

每个详情的正文与任务进度一起提交；失败保留已提交内容和计数，可重新提交相同或重叠日期范围。一个进程同时只执行一次采集或回填；管理页展示最近 20 次回填的时间范围、状态、请求页数（含详情）、候选数、保存数、错误与关联 ID。正常停机取消任务，启动时将异常遗留的 `running` 标记 `interrupted`，不自动断点续传。

TID 完成基线后，成功增量采集中从旧水位到本轮最高实际楼层之间的断层建立缺口；只看主楼/普通楼层号，不根据总回复数或评论推测。基线旧断层不补。缺口与最终水位一同提交，已保存内容按页提交的规则保持；失败的整轮不建立新缺口或推进水位。

缺口从首次发现起持续最多 120 分钟，在第 5、15、35、65、95、120 分钟附近合并尝试；最后一轮预留最多一个一秒调度 tick。暂停、免拉取和账号无效时不自动访问 NGA，期限继续流逝。延迟或重启只执行最近到期的一轮，不集中补跑错过的次数，首次发现时间和截止时间不重新计算。

到期缺口可在正常采集间隔尚未到达时启动 `gap_recovery` 运行；先查首页确定分页，只抓到期缺口的提示页及前后各一页，同轮与增量页面去重，不遍历整个主题。新缺口保存发现时附近可见楼层的页码，旧记录没有提示页时按楼层与每页条数估算。独立补偿只保存已记录缺口及其评论，不移动实时水位、分页快照或正常计划。正常采集若先看到缺口，也立即恢复。恢复内容按当前作者过滤和渠道生成一次事件/投递，过滤外内容仍保存。最后一次尝试后仍未恢复的缺口标记过期；过期后不主动补抓，后来正常采集看到已记录楼层仍可恢复。重置、修改目标/初始化模式或删除 watch 清除旧缺口，保留正文。

| API（Bearer token） | 参数 / 行为 |
| --- | --- |
| `POST /api/v1/watches/:id/backfills` | `{"start_date":"2026-01-01"}`；仅 UID watch，返回 202、任务及状态查询 Location |
| `GET /api/v1/backfills/:id` | 查询回填范围、状态、进度、错误及关联 ID |
| `GET /api/v1/watches/:id` | 增加最近 `backfills` 和缺口 `gaps` 摘要（`pending`、`resolved`、`expired`） |

本阶段不执行旧 PG 迁移或正式上线；下一步按 [阶段 09 数据迁移](spec/09-data-migration.md) 准备离线工具与演练，再进入阶段 10。
