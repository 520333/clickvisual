# ClickVisual

基于 [ClickVisual](https://github.com/clickvisual/clickvisual) 二次开发的日志查询与分析平台，日志存储使用 ClickHouse。

## 与官方版本的区别

- **日志上下文**：查看某条日志前后的日志，可按字段限定来源（如同一主机），并调整时间窗口。
- **链路追踪**：按 trace id 查看链路瀑布图和这条链路的全部日志，可跳转到 SkyWalking。
- **AI 分析**：对报错日志或整条链路给出可能原因、证据和排查建议，发送前自动脱敏。AI 可以自己查询更多日志，支持追问，并参考 SkyWalking 指标和正常链路；告警触发后可自动给出初步原因。
- **MCP 接口**：开发者可以把自己的 AI 工具（如 Claude Code）接进来，只读查询日志和链路。
- **告警分级**：告警规则分为 P1、P2、P3 三级，通知中会显示级别；某个通知渠道发送失败时，其余渠道照常发送。
- **日志导出**：v1 和 v2 都可以把查询结果导出为 `.log`、Excel 或 JSON，单次最多 1 万条，每次导出都会记录到事件中心。
- **事件中心**：增加登录、退出和查询失败的记录，并隐藏事件中的密码和密钥。
- **SSO 登录**：v1 登录页增加 SSO 按钮，支持 Keycloak 等 OAuth2 / OIDC 服务；修复了多个 SSO 用户共用同一账号记录的问题。
- **v2 查询修复**：修复查询条件可注入 SQL 的漏洞，以及时间字段为毫秒时查不到日志的问题。
- **默认使用 v1 界面**：v2 仍可通过右上角入口或 `/v2/query` 访问，日志上下文、链路追踪、AI 分析和告警级别的页面目前只在 v1 提供；MCP 的查询令牌和 AI 配置在 v2 的设置页管理。

## 目录结构

| 目录 | 说明 |
|---|---|
| `api/` | Go 后端 |
| `ui/` | v1 前端（Umi + React），默认界面 |
| `ui-v2/` | v2 前端（Vite + React） |
| `config/` | 配置文件 |
| `scripts/migration/` | 数据库初始化脚本 |
| `data/` | Docker Compose、Helm、Kubernetes 部署文件 |
| `docs/` | 官方文档源文件 |

## 本地开发

### 环境要求

- Go 1.21+
- Node.js 20、Yarn 1.x、npm
- MySQL、ClickHouse

### 1. 准备配置

```bash
cp config/default.toml config/local.toml
```

修改 `config/local.toml` 中的 `[mysql] dsn`，并更换 `[app]` 下的 `secretKey` 和 `encryptionKey`。`local.toml` 已被 git 忽略，**不要把真实密码和密钥写进 `default.toml`**。

### 2. 启动后端

先在 MySQL 中执行 `scripts/migration/database.sql`，然后启动：

```bash
go run main.go server --config=config/local.toml
```

后端默认监听 `19001` 端口。

### 3. 启动前端

```bash
# v1
cd ui
yarn install --frozen-lockfile
yarn start

# v2（可选），启动后访问 http://localhost:5173/v2/query
cd ui-v2
npm ci
npm run dev
```

两个前端都会把 `/api` 请求转发到 `http://127.0.0.1:19001`。

首次使用时，访问 v1 的 `/install/init` 初始化数据表。默认账号和密码都是 `clickvisual`，**登录后请立即修改密码**。

## 配置说明

### SSO 登录（以 Keycloak 为例）

```toml
[app]
rootURL = "https://log.example.com"

[[auth.tps]]
typ = "generic_oauth"
name = "keycloak"
enable = true
allowSignUp = true
clientId = "clickvisual"
clientSecret = "your-client-secret"
scopes = ["openid", "profile", "email"]
authUrl = "https://keycloak.example.com/realms/SSO/protocol/openid-connect/auth"
tokenUrl = "https://keycloak.example.com/realms/SSO/protocol/openid-connect/token"
apiUrl = "https://keycloak.example.com/realms/SSO/protocol/openid-connect/userinfo"
emailAttributeName = "email"
emailAttributePath = "email"
```

- 在 Keycloak 中把回调地址设为 `<rootURL>/api/admin/login/generic_oauth`。
- 用户必须有邮箱，否则无法登录。
- v1 登录页只显示已启用且填写了 `clientId` 的登录方式；一个都没有时只显示账号密码登录。

### SkyWalking

```toml
[trace]
skywalkingUrl = "https://skywalking.example.com/layer/general/trace?traceId={traceId}"
skywalkingOapUrl = "http://oap:12800"
```

- `skywalkingOapUrl` 是 OAP 的查询地址，配置后可在日志页直接查看链路瀑布图；留空则不显示。需要 ClickVisual 后端能访问到它。
- 按 SkyWalking 11.0.0 的查询接口实现，较旧的版本可能不支持。
- 有日志库查看权限的用户可以看到链路经过的所有服务，包括没有日志权限的服务。
- `skywalkingUrl` 必须是 http/https 地址，并包含 `{traceId}`；留空则不显示跳转入口。
- 默认依次从 `trace_id`、`traceId`、`traceid`、`tid`、`TID` 字段读取 trace id，可用 `fields` 修改。

### AI 分析

- 入口在 v1 的日志页：报错日志上的 AI 分析，以及“链路追踪”窗口中的 AI 分析标签页。启用 AI 后才会显示。
- 用管理员账号在 v2 的 `/v2/settings/datasource` 页面填写模型地址、密钥和模型名称并启用，支持 OpenAI 兼容接口（云端或内网自建均可）。模型地址不要带 `/v1`。
- 无法直接访问模型时，可在同一页面填写代理地址（http、https、socks5），只对 AI 请求生效。
- 会统计最近 7 天同类报错的次数和分布，帮助判断是新问题还是老问题。次数是按文字相似估算的；日志量太大查询超时时，改查 25 小时，仍然超时则不展示。
- AI 可以自己继续查询日志、链路和服务指标，使用当前登录用户的权限，只读，每次最多 10 次，过程显示在页面上，并逐条记录到事件中心。需要模型支持工具调用（function calling）；不支持时只分析已有内容，并在结果里说明。
- 出结论后可以继续追问。追问沿用同一批日志，30 分钟后重新查询；关闭窗口后对话不保留。
- 配置了 `skywalkingOapUrl` 时，链路分析还会参考：
  - 服务指标：最多 3 个相关实例的响应时间、成功率、调用量、CPU、堆内存和 GC，对比问题前后 5 分钟与之前 1 小时。
  - 正常链路：取同一接口最近的成功链路（最多 10 条，先查 1 小时，不够再查 24 小时，至少 3 条才对比），列出变慢、多出和缺少的步骤。
- 点击“开始分析”后，后端会挑选相关日志和链路步骤，脱敏后发给该模型。手机号、身份证、银行卡、邮箱、密码、token 等已内置，可用 `[aiAnalyze]` 的 `redactPatterns` 增加规则。脱敏不能保证识别所有敏感信息。
- 每个用户 10 分钟内最多 20 次（分析和追问合计），同一用户相同的分析 10 分钟内复用结果；每次发送都会记录到事件中心。
- 发给模型的内容受 AI 配置里的“最大输入字节”限制；AI 自己查询的结果另外计算，总量不超过同样的大小。
- 分析可能需要一到几分钟，过程中每 10 秒会有数据返回，一般不需要调整反向代理的超时。如果代理会缓存响应，请对该接口关闭缓存。

### MCP（接入自己的 AI 工具）

1. 管理员在 v2 的 `/v2/settings/query-tokens` 页面创建查询令牌，勾选允许查询的日志库并设置过期时间。
2. 开发者在 AI 工具中添加 `https://<地址>/api/mcp`（Streamable HTTP），用令牌认证。例如 Claude Code：

```bash
claude mcp add --transport http clickvisual https://<地址>/api/mcp \
  --header "Authorization: Bearer <令牌>"
```

| 工具 | 作用 |
|---|---|
| `list_log_libraries` | 列出令牌可查的日志库和字段 |
| `search_logs` | 按时间、关键字、字段搜索日志 |
| `count_logs` | 统计数量，可按字段分组 |
| `get_log_context` | 查看某条日志前后的日志 |
| `get_trace` | 查看链路步骤和相关日志，链路步骤需要配置 `skywalkingOapUrl` |

- 只能查询，不能写入，也不能执行自定义 SQL。每次调用都会记录在该令牌的审计里。
- 单次查询的时间范围最长 24 小时，可用 `[mcp]` 的 `maxRangeHours` 修改；每个令牌每分钟最多调用 60 次（多副本时每个副本分别计算）。
- 返回内容使用与 AI 分析相同的脱敏规则，但脱敏不能保证识别所有敏感信息。**日志会发给开发者自己使用的模型**，建议先只开放测试环境的日志库。
- 令牌请每人一个，不要共用，否则审计无法对应到人；离职或泄露时停用即可。
- 能查询某个日志库的令牌，可以看到链路经过的所有服务，包括没有授权的服务。
- 令牌以明文放在请求头里，请通过 HTTPS 访问。

### 告警分级

| 级别 | 含义 | 说明 |
|---|---|---|
| P1 | 严重 | 对应原来的“严重” |
| P2 | 告警 | 默认级别，对应原来的“告警” |
| P3 | 通知 | 对应原来的“通知” |

- 在 v1 的告警规则中选择级别，规则列表、通知标题和正文都会显示。已有规则自动对应，不需要修改数据库。
- 不会按级别选择不同的通知渠道。
- 可以让指定级别的告警触发后自动进行 AI 分析，默认关闭。在 `[aiAnalyze]` 中设置 `alarmLevels = ["P1"]` 即可开启：
  - 告警照常先发，分析完成后（一般一到几分钟）再向相同渠道补发一条“AI 初步分析”，不 @ 任何人；WebHook（电话）渠道不发。
  - 开启后，告警触发时会自动把脱敏后的日志发给 AI 模型，不需要人工点击。AI 只能查询该告警所属的日志库。
  - 同一条告警规则 30 分钟内只分析一次，每小时最多分析 10 次（多副本时每个副本分别计算）。没有找到依据时不发送。

### 日志导出

- 入口：v1 日志列表上方的下载图标（可选当前页或全部结果），v2 结果栏的下载按钮（全部结果）。能查看日志库的用户才能导出。
- `.log`：把 logstash 编码器输出的 JSON 还原成 Java 控制台的文本格式，堆栈正常换行，按时间从早到晚排列；普通文本日志原样输出。
- Excel：一行一条，一列一个字段。单元格最多 32767 个字符，超出部分截断并标明，完整内容请用 JSON 导出。
- JSON：每行一条日志（`.jsonl`）。

### 事件中心

- 新增记录：密码登录、SSO 登录、退出登录、v1 日志查询失败、使用 AI 分析。AI 自己做的查询也按日志查询记录，告警自动分析的用户名为 `alarm-ai`。
- 数据源连接串、密码、密钥、kubeConfig 和告警渠道地址以 `***` 保存。升级前已有的事件不会自动处理，其中可能仍有明文。
- MCP 的调用记录不在事件中心，在对应查询令牌的审计里查看。

其他配置项见 [`config/default.toml`](config/default.toml) 中的注释。

## 构建与部署

```bash
# 构建前端和后端，产物为 bin/clickvisual（需要 bash 和 make）
make build
./bin/clickvisual server --config=config/local.toml

# 或构建 Docker 镜像
docker build -t clickvisual:local .
```

- 前端会打包进后端程序。只编译后端时，页面是空白的占位页。
- `docker-compose.yml` 使用的是官方镜像，**不包含本仓库的改动**。需要时把其中的 `clickvisual/clickvisual:master` 换成自己构建的镜像。
- Kubernetes 部署见 [`data/helm/README.md`](data/helm/README.md)。

## 已知问题

- SSO 用户名由显示名称生成，**两个用户的显示名称相同时，后一个人无法登录**。
- v2 查询页打开带 `OR`、`IN` 或括号的 SQL 链接时，可能丢失或改写查询条件，导致**结果不准确**。刷新页面和分享链接都会触发，复杂查询请使用 v1。

## 同步官方更新

```bash
git remote add upstream https://github.com/clickvisual/clickvisual.git   # 只需执行一次
git fetch upstream
git merge upstream/master
```

## 许可证

本项目沿用 [MIT License](LICENSE)，原项目版权归 Shimo HQ 所有。感谢 ClickVisual 的所有[贡献者](https://github.com/clickvisual/clickvisual/graphs/contributors)。
