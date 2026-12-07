# Nacos 配置与数据源启动

本说明适用于 Keel 当前启动器。Nacos 可选启用；需要从 Nacos 获取数据库地址时，必须配置 Nacos 连接参数及 Data ID，启动器先读取并校验配置，再初始化全部已配置的 PostgreSQL 连接池。任何配置源失败或校验失败都会终止启动，不进入连接池初始化；任何已配置的数据源连接失败也会使启动失败。迁移、管理员初始化和服务启动使用同一配置加载顺序。

## 配置优先级

依次为默认值、本地 JSON 文件、Nacos JSON、对应的显式环境变量；后者覆盖前者。`postgres` 数组由后一个包含该字段的配置源整体替换，不按连接名逐项合并。`KEEL_POSTGRES_DSN` 只覆盖名为 `main` 的连接：**当 Nacos 是主数据库连接的权威来源时，不要设置此变量**；其他命名连接仍从最终配置数组读取。`KEEL_LISTEN_ADDR` 单独覆盖监听地址。

以下为 Nacos 配置内容的示意，不是可直接运行的凭据或地址：

```json
{
  "listen_addr": "127.0.0.1:8080",
  "shutdown_seconds": 15,
  "postgres": [
    {"name": "main", "dsn": "postgres://USER:PASSWORD@HOST:5432/MAIN", "max_connections": 10},
    {"name": "other", "dsn": "postgres://USER:PASSWORD@HOST:5432/OTHER", "max_connections": 5}
  ]
}
```

使用者自行在受控的 Nacos 命名空间和分组中维护实际值，不要把含凭据的配置提交到代码仓库。配置对象必须使用已支持的字段、有效 JSON 和合法的连接配置；后续仅保存启动时快照，Nacos 改动不会自动重建连接池。

## 运行参数

以下示例假定使用者已自行配置并授权 Nacos 和独立数据库，按照实际环境设置值：

```sh
export KEEL_NACOS_HOST='NACOS_HOST'
export KEEL_NACOS_PORT='8848'
export KEEL_NACOS_DATA_ID='keel.json'
export KEEL_NACOS_GROUP='DEFAULT_GROUP'
# 按实际配置设置 KEEL_NACOS_NAMESPACE、_USERNAME、_PASSWORD；
# 各参数均以 KEEL_NACOS 为前缀，密码使用安全部署机制注入。
# 不要设置 KEEL_POSTGRES_DSN，否则会覆盖 Nacos 的 main。
go run ./cmd/keel migrate-system
```

Nacos 主端口默认为 8848，默认使用 HTTPS；在明确的本地调试场景如需 HTTP，请显式设置 KEEL_NACOS_SCHEME=http。gRPC 端口默认由 SDK 按主端口加 1000 计算；如果部署或端口转发不遵循该规则，显式设置 `KEEL_NACOS_GRPC_PORT`。也可设置 `KEEL_NACOS_SCHEME`、`KEEL_NACOS_CA_FILE`、`KEEL_NACOS_CERT_FILE`、`KEEL_NACOS_KEY_FILE` 和 `KEEL_NACOS_CACHE_DIR`。缓存目录可能包含配置快照，应限制访问并按企业策略管理；HTTP/HTTPS、鉴权、证书和网络策略需针对实际 Nacos 部署确认。

迁移完成后，由使用者执行管理员初始化并启用系统模块，步骤见[底座说明](../../README.md)。脚本和运行参数不会自动创建或修改用户数据库；只有操作者明确执行迁移或初始化命令时才会写入数据库。

## 验证范围

`internal/bootstrap/configure_test.go` 验证先完成配置加载、配置失败时不打开数据源，以及显式环境覆盖。`internal/bootstrap/nacos_integration_test.go` 是可选真实 Nacos 联调：它需要专门的本机回环测试 Nacos 和单独的 PostgreSQL 测试实例，在测试 Nacos 中写入并删除随机配置，并创建和删除随机测试数据库。不得将该测试指向现有环境。Keel 已使用本机回环的临时 Nacos 2.5.5（分别关闭和开启认证）和临时 PostgreSQL 16 运行该测试：验证真实 SDK 读取配置、映射 gRPC 端口、初始化两个连接池以及实际迁移入口。认证测试验证正确凭据可读取配置，错误凭据不会初始化数据库；两次均使用 HTTP 单机环境，不能证明实际环境的网络、TLS、集群或其他 Nacos 版本配置正确。
