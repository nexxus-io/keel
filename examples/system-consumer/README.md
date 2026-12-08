# 独立项目复用系统模块（开发示例）

本示例是独立 Go module，通过本地开发快照引用 Keel 的 `foundation` 和 `platform`，显式装配身份、授权、账号、组织、审计和导航。示例仅监听 `127.0.0.1:18082`，使用本机 HTTP 开发 Cookie，不能作为生产启动器。它不包含工作台或具体业务模块。

## 获取依赖

先在 Keel 根目录运行 `python3 scripts/build-local-foundation.py artifacts/keel-candidate --version v0.1.0-dev.2026120801 --candidate`，再取得并校验本地制品，设置文件代理和可信第三方依赖代理；全内网应使用内部代理并预置第三方依赖。以当前开发快照为例，以下路径需要替换：

```sh
export GOPROXY='file:///绝对路径/keel-candidate/proxy,https://proxy.golang.org,direct'
export GONOSUMDB='github.com/nexxus-io/keel/*'
go mod edit -require=github.com/nexxus-io/keel/foundation@v0.1.0-dev.2026120801 -require=github.com/nexxus-io/keel/platform@v0.1.0-dev.2026120801
go mod tidy
go test ./...
```

`go mod edit` 和 `go mod tidy` 会修改当前示例目录的 `go.mod` 和 `go.sum`；如需保持示例源码不变，先复制到独立目录执行。开发快照不是正式版本，清单哈希只能检测内容损坏。制品不包含第三方依赖，以上代理中的公网地址在全内网环境不可用。

## 配置与运行

由操作者准备自己的**独立新数据库**和私有 JSON 配置文件，示意：`{"postgres":[{"name":"main","dsn":"由操作者安全提供的连接串"}]}`。限制文件访问并设置 `EXAMPLE_CONFIG_FILE` 为其绝对路径，不要提交连接串。

也可设置 `EXAMPLE_NACOS_HOST`、`EXAMPLE_NACOS_DATA_ID`、私有的 `EXAMPLE_NACOS_CACHE_DIR`，按需设置 `EXAMPLE_NACOS_PORT`、`EXAMPLE_NACOS_GRPC_PORT`、`EXAMPLE_NACOS_NAMESPACE`、`EXAMPLE_NACOS_GROUP`、`EXAMPLE_NACOS_USERNAME`、`EXAMPLE_NACOS_PASSWORD`、`EXAMPLE_NACOS_SCHEME`、`EXAMPLE_NACOS_CA_FILE`、`EXAMPLE_NACOS_CERT_FILE` 和 `EXAMPLE_NACOS_KEY_FILE`。本示例默认 HTTPS、端口 8848、分组 `DEFAULT_GROUP`；Nacos 配置在本地文件之后加载，`postgres` 数组整体覆盖。所有配置加载完成后才打开连接池；Nacos 失败会停止启动。示例的真实 Nacos 联调尚未单独验证。

准备安全保存的 32–4096 字节私有 JWT 密钥文件，设置 `EXAMPLE_JWT_KEY_FILE`。确认目标是专用新数据库后，在示例目录由操作者依次运行：

```sh
go run . migrate
# 从安全输入流提供初始密码并结束输入；仅允许空账号表。
go run . bootstrap
go run . serve
```

初始账号是 `admin`，首次登录必须改密。管理员密码通过标准输入由操作者提供。各上下文迁移分别提交；某个迁移失败不会回滚此前已提交的迁移，修复后可重试。业务项目需自行编排自己的权限、迁移和生命周期。

## 隔离联调

仓库的 `scripts/test-system-consumer-integration.py` 可从临时生成的快照，或通过 `KEEL_CONSUMER_TEST_ARTIFACT` 指定的本地快照验证此示例。该脚本必须显式设置 `KEEL_CONSUMER_TEST_DISPOSABLE=1` 和 `KEEL_CONSUMER_TEST_DSN`，且只接受回环地址下名为 `keel_consumer_ci` 的测试数据库。脚本会修改该库，不得指向现有数据库；测试完成后由测试环境整体销毁。
