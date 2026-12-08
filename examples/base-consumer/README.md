# 可选模块装配示例

本目录是一个独立 Go module，展示消费项目如何引用 Keel 的 `foundation`、通过组合根按开关装配项目自己的模块，并在关闭模块时仍可启动宿主。它演示模块入口、路由、生命周期及统一强类型配置显式注入，不包含登录、系统管理、数据库或 Nacos。系统模块示例见[系统消费示例](../system-consumer/README.md)。

先在 Keel 根目录运行 `python3 scripts/build-local-foundation.py artifacts/keel-candidate --version v0.1.0-dev.2026120801 --candidate`，再复制本目录到独立位置，取得并校验开发快照，然后设置文件代理与可信第三方 Go 代理。以下以本地快照为例，请替换绝对路径；全内网需要内部代理并预置第三方依赖。

```sh
export GOPROXY='file:///绝对路径/keel-candidate/proxy,https://proxy.golang.org,direct'
export GONOSUMDB='github.com/nexxus-io/keel/*'
go mod edit -require=github.com/nexxus-io/keel/foundation@v0.1.0-dev.2026120801
go mod tidy
go test ./...
EXAMPLE_ENABLE_MODULE=1 go run .
```

启用时可在本机访问 `http://127.0.0.1:18081/api/v1/example/hello`；不设置开关时该路径不存在，但宿主仍启动。示例只监听回环地址。`go mod edit` 与 `go mod tidy` 会修改示例的依赖文件；开发快照是本地测试制品，不是正式发布版本。更多依赖声明、模块通信和拆卸约束见[模块协作说明](../../docs/architecture/模块协作与生命周期.md)。

可选 `EXAMPLE_SYSTEM_CONFIG` 指定主配置 JSON，`EXAMPLE_MODULE_CONFIG` 指定模块配置 JSON（例如 `{"message":"hello"}`）。模块未启用时即使模块文件不存在也不会读取。统一配置的完整规范见[统一配置与显式装配](../../docs/architecture/统一配置与显式装配.md)。
