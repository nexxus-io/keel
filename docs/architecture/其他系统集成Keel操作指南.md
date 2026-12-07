# 其他系统集成 Keel 操作指南

适用基线为 Keel 公开候选版本 `v0.1.0-dev.2026120702`。以下用一个全新的 network-ops 项目演示。最终由业务项目自己的 Go 进程提供系统 API 和业务 API，由项目自己的前端提供页面。

## 1. 先确定项目边界

| 交付物 | 维护位置 | 升级与部署方式 |
| --- | --- | --- |
| 配置、命名 PG 连接池、模块宿主及生命周期 | Keel 的 foundation Go module | 业务项目锁定版本，参与业务二进制编译 |
| 身份、账号、角色授权、组织、导航、审计 | Keel 的 platform Go module | 业务项目显式装配需要的系统能力 |
| 启动入口、业务模块、业务迁移、环境配置模板 | 业务项目仓库 | 项目自行测试和发布后端 |
| 登录界面、业务页面、前端路由 | 项目工作台 | 独立构建静态文件，可与 API 同域部署 |
| 系统表和业务表 | 每个项目自己的 PostgreSQL | 底座管理系统迁移，业务模块管理自己的 schema 和迁移 |

同事开发业务只需访问项目仓库、已授权的依赖源和接口契约。项目提交自身代码、go.mod、go.sum 和前端锁文件。正常构建一个包含所选 Go 模块的后端，无需额外部署 Keel 进程。独立部署的 Python worker 由业务项目单独构建及运维。

## 2. 创建独立 Go 项目并锁定依赖

准备 Go（示例 go.mod 声明 1.26.4）、可信的 Keel 开发制品以及能取得第三方 Go 依赖的代理。以下命令适用于 macOS 的 zsh；在 Linux 可用 sha256sum 替代 shasum。将路径和项目 module 名替换为自己的值，目标目录应尚未存在。

```sh
export KEEL_SRC=/absolute/path/to/keel
export KEEL_BUNDLE="$KEEL_SRC/artifacts/keel-candidate"
export KEEL_VERSION=v0.1.0-dev.2026120702
# 如尚未生成制品，在空目标目录执行：
python3 "$KEEL_SRC/scripts/build-local-foundation.py" "$KEEL_BUNDLE" --version "$KEEL_VERSION" --candidate
(cd "$KEEL_BUNDLE" && shasum -a 256 -c SHA256SUMS)
```

确认每项均为 OK。清单用于核对完整性，制品本身须来自可信渠道。如果从 Git 检出后没有 artifacts，请向维护者取得对应版本的快照。维护者可从确定的源码提交用下列命令生成**新版本**，然后把上面的目录和版本同步替换。已交付的版本应保持不可变。

```sh
python3 "$KEEL_SRC/scripts/build-local-foundation.py" /绝对路径/新快照目录 --version v0.1.0-dev.20261207.1
```

从能运行系统 API 的消费示例起步。以下命令应在新项目的父目录执行。

```sh
mkdir network-ops && cd network-ops
cp "$KEEL_SRC/examples/system-consumer/"{main.go,go.mod,go.sum} .
export GOWORK=off
export GOPROXY="file://$KEEL_BUNDLE/proxy,https://proxy.golang.org"
export GONOPROXY=none
export GONOSUMDB='github.com/nexxus-io/keel/*'
go mod edit -module=example.com/network-ops \
  -require=github.com/nexxus-io/keel/foundation@"$KEEL_VERSION" \
  -require=github.com/nexxus-io/keel/platform@"$KEEL_VERSION"
go mod tidy
go list -m github.com/nexxus-io/keel/foundation github.com/nexxus-io/keel/platform
go test ./...
go build -o network-ops .
```

核对两行实际选中版本。复制的示例原先固定了较早的开发版本，因此要同时改两个依赖。全内网将公网地址换成已预置第三方依赖的内网代理，按企业策略配置校验服务。本地文件代理路径只用于构建，不随应用部署。尚无正式发布版本的拉取承诺。

## 3. 配置并初始化独立数据库

由操作者准备 PostgreSQL 13+ 的独立空库。迁移账户需要在目标库创建 schema、表和索引的权限。示例从名为 main 的连接池读取系统数据。将下面 JSON 保存到仓库外的私有配置文件，替换示意地址、凭证和数据库名，并按部署证书配置 TLS。

```json
{
  "postgres": [
    {"name": "main", "dsn": "postgres://USER:PASSWORD@db.example.internal:5432/network_ops?sslmode=verify-full"}
  ]
}
```

```sh
export EXAMPLE_CONFIG_FILE="$HOME/.config/network-ops/config.json"
chmod 600 "$EXAMPLE_CONFIG_FILE"
export EXAMPLE_JWT_KEY_FILE="$HOME/.config/network-ops/jwt.key"
(umask 077; set -C; openssl rand 32 > "$EXAMPLE_JWT_KEY_FILE")
```

密钥只在首次部署时生成一次。同一项目的所有实例挂载同一密钥，各独立系统分别保管。需要第二个 PG 数据源时，在 postgres 数组中再加一个独立命名项，在组合根按名称取池并注入对应仓储。不同连接池之间的操作需要自行设计一致性。可选 Nacos 使用消费示例的 EXAMPLE_NACOS_* 变量；本地配置先加载，Nacos 的 postgres 数组整体覆盖。完整参数见[示例配置说明](../../examples/system-consumer/README.md)。

确认数据库名和环境后执行以下命令。引导命令会从标准输入读到 EOF，建议将一次性密码文件以只读方式挂载，限制其访问权限。

```sh
./network-ops migrate
./network-ops bootstrap < /安全挂载路径/admin初始密码
./network-ops serve
```

bootstrap 仅允许空账号表，创建的用户名为 admin。通过标准输入提供唯一初始密码。重启或升级只执行对应的启动或迁移步骤。此示例监听 127.0.0.1:18082，允许本机 HTTP Cookie。

## 4. 启动前端并验收登录

首次联调可直接使用 Keel 检出版本的工作台作为 API 客户端。在第二个终端设置 KEEL_SRC 为第一步的路径，使用 Node 24 与 pnpm 10.12.3。

```sh
cd "$KEEL_SRC/apps/web"
pnpm install --frozen-lockfile
KEEL_API_URL=http://127.0.0.1:18082 pnpm dev
```

打开 Vite 打印的页面地址。始终从同一个浏览器源打开页面，前端通过相对路径 /api 请求，由 Vite 代理到业务后端。登录后按提示修改初始密码，再重新登录。按以下顺序验收，接口的请求及响应字段见 [OpenAPI 契约](../../contracts/openapi)。

| 操作 | 协议或预期 |
| --- | --- |
| 登录 | POST /api/v1/auth/login，JSON 字段 login、password；返回 access_token，并通过 HttpOnly Cookie 设置刷新令牌 |
| 获取当前账号 | GET /api/v1/auth/me，携带 Authorization: Bearer 加访问令牌；初次登录 must_change_password 为 true |
| 修改密码 | PUT /api/v1/auth/password，携带 Bearer，JSON 字段 current_password、new_password；成功返回 204，随后重新登录 |
| 检查系统能力 | 管理员依次打开账号、角色、组织与菜单；对应 GET /api/v1/accounts、/api/v1/authorization/roles、/api/v1/organizations、/api/v1/navigation |
| 刷新与登出 | POST /api/v1/auth/refresh 使用浏览器 Cookie 轮换令牌。POST /api/v1/auth/logout 携带当前 Bearer，成功后原会话的访问令牌应被拒绝 |

浏览器写请求遵循现有协议，发送 X-Keel-Request: 1。优先复用工作台的会话客户端协调并发刷新和多标签页操作。公开工作台候选制品封装同一份会话实现，实际 npm 发布见发行指南。[浏览器会话说明](../../apps/web/packages/browser-session/README.md)

每个业务项目在自己的前端维护业务页面、路由和组件映射。服务端返回菜单可见性和导航数据，页面组件仍由前端注册。当前要复用现有管理页面，可以先用指定提交的工作台作为项目模板，保留锁文件、模板许可并记录来源。模板复制后的更新由项目自行合并，升级 Go module 不会升级页面。以后将通用会话、工作台壳和系统页面发布为有版本的前端包，项目即可自行选择升级时间；可以先与 Keel 同仓维护这些包。

## 5. 装配第一个业务模块

以设备台账为例，代码放在业务项目的 internal/modules/inventory 下。interfaces/http 负责协议转换，application 编排用例与事务，domain 定义业务规则和仓储接口，infrastructure/postgres 实现仓储。组合根负责创建对象。具体接入顺序参考[独立消费示例](../../examples/system-consumer/main.go)。

1. 实现 foundation/module.Module 的 Name、HTTPPrefix、Requires、RegisterRoutes、Start 和 Stop。选择唯一模块名和专属 API 路径。如声明依赖，实现 DependencyBindings，返回组合根实际注入的模块对象。
2. 定义业务权限，例如 inventory.read。组合根将贡献传给 authorization.NewPermissionPlan，再用该计划的 Definitions 创建授权模块。业务接口从请求中取得 Bearer，调用共享身份运行时 Authenticate，然后根据动作和目标对象执行授权。菜单隐藏只控制界面可见性。
3. 将模块加入 modules 后调用 navigation.NewFromModules，使导航可以看到业务贡献。前端添加对应路由和页面。装配完成后执行 plan.ValidateAssembly、host.NewStrict 和 server.Serve，保留示例中的错误处理。
4. 将业务迁移加入项目自己的 migrate 入口，给模块分配独立 schema；系统迁移由 systemmigrate.Apply 执行。验证全新安装及已有库升级。模块停用时同时移除其装配、权限贡献及前端入口，保留历史数据，检查其余模块的声明依赖。
5. 用至少两类账号验收。具备权限的账号能访问业务接口，缺少权限的账号直接请求也会被拒绝。再用同一个访问令牌验证登出后的拒绝行为。独立 Python 进程则通过项目定义的 HTTP、gRPC 或消息契约接入；当前示例提供 HTTP 系统接口，服务间身份及业务契约需在项目中设计。

## 6. 会话及缓存的部署边界

当前每次 Authenticate 先验证 JWT，再查 PG 中会话是否撤销或过期、账户是否启用、版本是否匹配。刷新令牌摘要保存在 PG，刷新时轮换；登出撤销当前会话并清除浏览器 Cookie。新系统接入时直接调用该身份能力。独立系统即使使用相同底座版本，仍各自管理账号与会话。多个系统共用登录需要另行设计统一身份服务。

当前启动和登录均无需 Redis 或 Valkey。业务模块需要缓存时，建议按用途注入命名客户端，键加上环境、应用和模块前缀，例如 prod:network-ops:inventory:device:123。若部署支持逻辑分库，可将库号放在部署配置中，每个连接池固定使用一个 DB，重连后也应选回正确的库。DB0 与 DB1–10 仍共用内存、淘汰策略、持久化和故障范围。Redis Cluster 仅支持 DB0；Valkey 从 9.0 开始支持集群多库，选型还须确认客户端支持。[Redis SELECT](https://redis.io/docs/latest/commands/select/) · [Valkey SELECT](https://valkey.io/commands/select/)

## 7. 打包、部署与后续升级

- **后端**。以上 go build 生成业务程序。上线前由项目在组合根配置正式监听地址、项目专属 issuer/audience 和 SecureCookie=true；在 HTTPS 入口转发 /api。开发示例的回环地址和 HTTP Cookie 仅用于本机。密钥与数据库连接信息从部署环境注入。
- **前端**。在项目工作台运行 pnpm lint、pnpm test、pnpm build。部署 dist 中的静态资源，让同一 HTTPS 源的 /api 转发到后端。前端与后端可以独立构建、一起部署；刷新页面时由静态服务对前端路由回退到 index.html，API 保持原始状态码。
- **升级**。在业务项目分支取得并校验目标制品，按第 2 节同时提升两个 Go 依赖，检查 go list -m、go.mod 和 go.sum。先用隔离数据库演练迁移及已有角色权限，再验收登录、刷新、登出、导航和业务操作；涉及前端协议变更时同时验证工作台。通过后按维护窗口备份、执行迁移、部署并复验。其他项目仍使用其固定版本。
- **回退**。上线前确认旧程序能读取升级后的 schema。若不兼容，需按已演练的数据库恢复方案和应用版本成套恢复，并处理备份点之后的写入；只回退二进制可能无法启动。[开发快照兼容矩阵](开发快照兼容矩阵.md)

| 联调现象 | 优先核对 |
| --- | --- |
| 找不到 Keel 版本 | 制品 proxy 是否可读、版本是否完全一致、私有模块是否被 GONOPROXY 绕过文件代理 |
| 启动时找不到配置或 main 池 | 独立示例读取 EXAMPLE_*，与 Keel 自身命令的环境变量不同；核对 Nacos 覆盖后的 postgres 数组 |
| 首次登录可以查本人却无法操作 | 核对 must_change_password；改密后重新登录并确认账号角色的权限范围 |
| 刷新失败或反复退出 | 检查同源代理、Cookie 路径、HTTPS 设置及多标签页并发刷新；复用旧刷新令牌可能导致会话撤销 |
| 菜单可见但页面打不开 | 核对后端导航贡献、用户权限和前端已注册的实际路由，然后检查代理是否把 /api 转到了业务后端 |
