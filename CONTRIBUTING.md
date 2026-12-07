# Contributing to Keel

Thank you for contributing. Keel provides reusable application infrastructure
and system administration capabilities. Application-specific business logic
belongs in consuming projects.

## Development environment

- Go 1.26.4 or newer compatible release; CI uses Go 1.27.4.
- Node.js 24, pnpm 10.12.3, and Python 3.
- PostgreSQL 13+ for explicit integration tests; Nacos is optional.

Fork the project, create a focused branch, and install the web dependencies:

```sh
cd apps/web
pnpm install --frozen-lockfile
cd ../..
scripts/check-public-release.sh
```

The command stages unpublished Go modules in a temporary local proxy, runs
Go tests and vet, frontend lint/tests/build, release tests and independent
consumer checks. Database-dependent tests require an explicitly configured
disposable PostgreSQL environment. See [README](README.md) and the
[integration guide](docs/architecture/模块接入与验证指南.md).

## Architecture

| Directory | Responsibilities |
| --- | --- |
| foundation/ | Reusable technical facilities and module lifecycle contracts |
| platform/ | System bounded contexts |
| internal/bootstrap/ | Explicit application composition |
| apps/web/ | Shared workbench and public frontend contracts |
| contracts/openapi/ | Versioned HTTP contracts |
| examples/ | Independent consumer examples |

Within a bounded context, interfaces adapt protocols, application coordinates
use cases, domain owns business invariants, and infrastructure implements
ports. Keep domain code free from Gin and concrete database clients. Construct
dependencies explicitly. Cross-context interaction uses public contracts,
and permission decisions are enforced on the server. Business routes and
navigation are explicitly registered.

Preserve established migration histories, session behavior, authorization
semantics and public APIs; describe any intentional compatibility change.
Keep tests beside the affected layer when possible. Use the existing shared
frontend components, semantic theme, and accessible interaction patterns.

## Proposing changes

1. Discuss major architectural or compatibility changes in an issue before implementation.
2. Keep the change focused and include reproduction or verification steps.
3. Run affected checks and note integration tests that require external services.
4. Update API contracts, documentation and the changelog when behavior changes.
5. Submit a pull request describing motivation, implementation, compatibility
   impact and test results.

Contributions are made under the project's [Apache-2.0 license](LICENSE).
Preserve existing third-party copyright and license notices, and ensure you
have the right to contribute the code. Report vulnerabilities through
[SECURITY.md](SECURITY.md). See [release guidance](docs/RELEASING.md) for
component versioning.

## 中文说明

请在独立分支完成小范围变更。领域层维护业务规则，应用层编排用例，
接口层适配协议，基础设施层实现端口，依赖通过构造函数显式注入。
系统权限、会话、迁移及公开接口的变更须检查兼容性。提交 PR 时说明改动目的、
影响范围及测试结果；第三方代码必须保留原许可证和版权。开发规范见
[AGENTS.md](AGENTS.md)。
