# Keel

<img src="apps/web/src/assets/keel.svg" alt="Keel logo" width="128" height="128" />

[English](README.md) · 简体中文

**基于 Go、Gin 和 React 的模块化企业应用底座。**

Keel 是基于 Go + Gin 的模块化企业应用底座，包含登录、JWT 访问令牌、可撤销的刷新会话、用户、角色、组织、菜单展示管理及审计查询。系统管理保留现有能力和限制；业务模块需由接入项目自行提供和装配。工作台和接口使用统一的 Keel 品牌及协议。

- `foundation/`：配置、命名 PostgreSQL 连接池、迁移、模块宿主与 HTTP 生命周期。
- `platform/`：按身份、账号、授权、组织、导航和审计等上下文分包的系统能力。
- `internal/bootstrap/`、`cmd/keel/`：本仓库的显式组合根及启动入口。
- `apps/web/`：现有系统工作台；`contracts/openapi/`：系统接口契约。
- `deploy/postgres/README.md`：全新数据库管理员初始化说明。

目录结构和接入边界见[模块接入指南](docs/architecture/模块接入与验证指南.md)及[模块协作与生命周期](docs/architecture/模块协作与生命周期.md)，另见[版本发布与项目升级设计](docs/architecture/底座版本发布与项目升级.md)。

其他项目首次接入请从[其他系统集成 Keel 操作指南](docs/architecture/其他系统集成Keel操作指南.md)开始。

## 环境要求

- Go 1.26.4 或更新兼容版本（CI 使用 1.27.4）。
- Node.js 24，pnpm 10.12.3，Python 3.
- PostgreSQL 13+；Nacos 可选。

## 初始化与运行

使用者自行准备独立 PostgreSQL 13+ 数据库，并确认连接目标为空库及数据库账号具备创建 schema、表、索引的权限。以下操作均由使用者显式执行；系统启动不会自动建表或创建管理员。

```sh
export KEEL_POSTGRES_DSN='postgres://USER:PASSWORD@HOST:5432/DBNAME?sslmode=disable'
go run ./cmd/keel migrate-system
go run ./cmd/keel bootstrap-identity
```

初始化命令仅允许身份账号表为空，创建 `admin` 并从标准输入读取操作者指定的唯一密码（输入结束后发送 EOF），首次登录要求修改。各上下文分别在事务中迁移，某一上下文失败不会回滚之前已提交的上下文；修复后再次执行迁移。已有环境升级须先备份并评估迁移兼容性。

创建并妥善保存密钥，多个实例使用同一密钥。示例是本机调试配置：

```sh
export KEEL_JWT_KEY_FILE="$HOME/.local/share/keel/jwt.key"
(umask 077; mkdir -p "$(dirname "$KEEL_JWT_KEY_FILE")"; set -C; openssl rand 32 > "$KEEL_JWT_KEY_FILE")
export KEEL_IDENTITY_ENABLED=1
export KEEL_AUTHORIZATION_ENABLED=1
export KEEL_AUTHORIZATION_HTTP_ENABLED=1
export KEEL_ACCOUNT_ADMIN_ENABLED=1
export KEEL_ACCOUNT_ADMIN_HTTP_ENABLED=1
export KEEL_ORGANIZATION_ADMIN_ENABLED=1
export KEEL_ORGANIZATION_ADMIN_HTTP_ENABLED=1
export KEEL_AUDIT_ADMIN_ENABLED=1
export KEEL_AUDIT_ADMIN_HTTP_ENABLED=1
export KEEL_NAVIGATION_HTTP_ENABLED=1
export KEEL_DEV_HTTP=1  # 仅本机调试 HTTP，部署时使用 HTTPS 且不设置
go run ./cmd/keel serve
```

工作台启动见[前端说明](apps/web/README.md)。角色、用户、组织和菜单接口采用独立开关和模块装配，详情见各 `platform/` 子目录与 [OpenAPI 契约](contracts/openapi/)。当前组织停用、账号删除、菜单创建和重组尚未实现；审计仅覆盖已接线的成功事件。上线前需要在实际环境完成安全、性能和部署验证。

## 配置与数据源

可使用 `KEEL_CONFIG_FILE` 加载本地 JSON，或通过 `KEEL_NACOS_HOST` 和 `KEEL_NACOS_DATA_ID` 启用 Nacos，远程配置在数据库初始化之前读取。配置优先级为默认值、本地文件、Nacos、对应环境变量；Nacos 当前仅提供启动快照。具体 Data ID、端口和初始化示例见 [Nacos 配置与启动](docs/architecture/Nacos配置与启动.md)。`KEEL_POSTGRES_DSN` 覆盖名为 `main` 的连接。可通过配置数组创建多个命名 PostgreSQL 连接池，其他类型数据源尚未接入。连接失败会拒绝启动，凭证应放在受保护的配置中。

```json
{"listen_addr":"127.0.0.1:8080","shutdown_seconds":15,"postgres":[{"name":"main","dsn":"postgres://USER:PASSWORD@HOST:5432/MAIN","max_connections":10},{"name":"other","dsn":"postgres://USER:PASSWORD@HOST:5432/OTHER","max_connections":5}]}
```

根组合工程通过本地 `replace` 联合开发，发布子模块使用明确版本依赖，候选版本为 `v0.1.0-dev.2026120801`，待推送标签并完成远程拉取验证。`check-permission-upgrade` 只预检底座内置权限，接入项目应自行构造包含业务模块的权限计划。刷新令牌及协议详情见[身份说明](platform/identity/README.md)。

## 本地检查

安装 Go、Python、Node 和 pnpm，并按工作台锁文件安装前端依赖后，可在仓库根目录运行 `scripts/check-public-release.sh`：它先在本地生成未发布候选模块，再逐个检查三个 Go module、执行本地快照升级演练以及工作台 lint、测试和构建。脚本清除外部测试服务地址，默认不会连接 PostgreSQL 或 Nacos；依赖数据库或 Nacos 的测试会跳过，因此此命令不能代替隔离环境联调或正式发布检查。后端发布检查使用 `python3 scripts/check-release-readiness.py --backend --version v0.1.0-dev.2026120801`；完整检查还包含公开前端制品及其版本兼容性。操作参见版本发布与项目升级设计。

前端标准版已建立公共扩展入口与本地版本制品机制，发布及组合兼容关系见[前端发行与兼容矩阵](docs/architecture/前端发行与兼容矩阵.md)。

## 开源许可与发布

Keel 自研代码采用 [Apache-2.0](LICENSE)，前端原模板 [MIT 许可](apps/web/LICENSE) 保留，详见[第三方声明](THIRD_PARTY_NOTICES.md)。公开发布及 GitHub Actions 说明见 [发布指南](docs/RELEASING.md)。

## 贡献与安全

开发与提交规范见[贡献指南](CONTRIBUTING.md)，安全问题见[安全政策](SECURITY.md)，版本变化见[变更日志](CHANGELOG.md)。

统一配置源、强类型配置快照、按模块选择资源及显式注入见[统一配置与显式装配](docs/architecture/统一配置与显式装配.md)。
