# ClickVisual

基于 [ClickVisual](https://github.com/clickvisual/clickvisual) 二次开发的日志查询与分析平台，日志存储使用 ClickHouse。

## 与官方版本的区别

- **日志上下文**：查看某条日志前后的日志，可按字段限定来源（如同一主机），并调整时间窗口。
- **链路追踪**：按 trace id 查看链路瀑布图和这条链路的全部日志，可跳转到 SkyWalking。
- **AI 分析**：对报错日志或整条链路给出可能原因、证据和排查建议，发送前自动脱敏。
- **SSO 登录**：v1 登录页增加 SSO 按钮，支持 Keycloak 等 OAuth2 / OIDC 服务；修复了多个 SSO 用户共用同一账号记录的问题。
- **默认使用 v1 界面**：v2 仍可通过右上角入口或 `/v2/query` 访问，以上功能目前只在 v1 提供。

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

- 用管理员账号在 v2 的 `/v2/settings/datasource` 页面填写模型地址、密钥和模型名称并启用，支持 OpenAI 兼容接口（云端或内网自建均可）。模型地址不要带 `/v1`。
- 无法直接访问模型时，可在同一页面填写代理地址（http、https、socks5），只对 AI 请求生效。
- 点击“开始分析”后，后端会挑选相关日志和链路步骤，脱敏后发给该模型。手机号、身份证、银行卡、邮箱、密码、token 等已内置，可用 `[aiAnalyze]` 的 `redactPatterns` 增加规则。脱敏不能保证识别所有敏感信息。
- 每个用户 10 分钟内最多分析 10 次，相同的分析 10 分钟内复用结果；每次发送都会记录到事件中心。
- 分析可能需要几十秒，前面有 Nginx 等反向代理时，读取超时建议设为 120 秒以上。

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

v2 查询页打开带 `OR`、`IN` 或括号的 SQL 链接时，可能丢失或改写查询条件，导致**结果不准确**。刷新页面和分享链接都会触发，复杂查询请使用 v1。

## 同步官方更新

```bash
git remote add upstream https://github.com/clickvisual/clickvisual.git   # 只需执行一次
git fetch upstream
git merge upstream/master
```

## 许可证

本项目沿用 [MIT License](LICENSE)，原项目版权归 Shimo HQ 所有。感谢 ClickVisual 的所有[贡献者](https://github.com/clickvisual/clickvisual/graphs/contributors)。
