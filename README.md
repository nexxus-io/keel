# Keel

<img src="apps/web/src/assets/keel.svg" alt="Keel logo" width="128" height="128" />

English · [简体中文](README.zh-CN.md)

**A modular enterprise application foundation built with Go, Gin and React.**

Keel provides reusable infrastructure, authentication, authorization, system
administration and an extensible web workbench. Applications assemble
business modules through explicit contracts and keep their domain logic in
their own repositories.

## Features

- Named PostgreSQL connection pools, validated configuration and optional Nacos startup configuration.
- A strict module host with dependency validation, route namespaces and explicit lifecycle.
- JWT access tokens and revocable, rotating refresh sessions.
- Account, role, organization, navigation and audit management.
- React workbench with shared UI, browser session and business-route injection.
- Versioned system migrations and integration examples.

The current edition is a modular monolith. SaaS and distributed editions are
planned. Some management operations (account deletion, organization disable,
and full menu editing) are still under development.

## Repository

| Directory | Purpose |
| --- | --- |
| foundation/ | Infrastructure, configuration, database and module host |
| platform/ | Identity, authorization, account, organization, navigation and audit contexts |
| cmd/keel and internal/bootstrap/ | Demonstration application and composition root |
| apps/web/ | Standard web workbench and package source |
| contracts/openapi/ | System HTTP API contracts |
| examples/ | Independent backend and frontend consumer examples |
| scripts/ | Validation, package generation and release tools |

## Quick start

Requirements: Go 1.26.4 or newer compatible release (CI uses 1.27.4),
Node.js 24, pnpm 10.12.3, Python 3 and PostgreSQL 13+. Nacos is optional.

Prepare a dedicated empty PostgreSQL database. Clone the repository and run
the following commands from its root, substituting your database connection.

```sh
export KEEL_POSTGRES_DSN='postgres://USER:PASSWORD@127.0.0.1:5432/keel?sslmode=disable'
go run ./cmd/keel migrate-system
go run ./cmd/keel bootstrap-identity
```

Supply a unique administrator password via protected standard input (end
with EOF). The bootstrap command creates admin only on an empty account
table and requires a password change at first sign-in.

Generate a private JWT key once, then enable the demo modules.

```sh
export KEEL_JWT_KEY_FILE="$HOME/.local/share/keel/jwt.key"
(umask 077; mkdir -p "$(dirname "$KEEL_JWT_KEY_FILE")"; set -C; openssl rand 32 > "$KEEL_JWT_KEY_FILE")
export KEEL_LISTEN_ADDR=127.0.0.1:8080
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
export KEEL_DEV_HTTP=1
go run ./cmd/keel serve
```

The development HTTP configuration is restricted to loopback. Production
uses HTTPS, private credentials and secure cookies.

In a second terminal:

```sh
cd apps/web
pnpm install --frozen-lockfile
KEEL_API_URL=http://127.0.0.1:8080 pnpm dev
```

Open the Vite URL and sign in. For named data sources and Nacos configuration,
see the [Chinese configuration guide](docs/architecture/Nacos配置与启动.md).

## Integrate into your application

The two Go modules use these import paths:

- github.com/nexxus-io/keel/foundation
- github.com/nexxus-io/keel/platform

See [examples/base-consumer](examples/base-consumer) and
[examples/system-consumer](examples/system-consumer) for explicit module
assembly and permission contributions. Install released versions after the
matching tags have been published.

The React workbench is available as a versioned npm-compatible package;
public publication is governed by the [release guide](docs/RELEASING.md).
A consumer registers its own pages:

```tsx
import { StandardApp, type BusinessRoutes } from "@nexxus-io/keel-web/standard";
import "@nexxus-io/keel-web/styles.css";
import { DevicesPage } from "./devices";

const routes: BusinessRoutes = { "/resources/devices": DevicesPage };
export function App() {
  return <StandardApp businessRoutes={routes} />;
}
```

The backend navigation and authorization contracts remain authoritative.

## Development and release

Install web dependencies, then run `scripts/check-public-release.sh` from
the repository root. It stages the unpublished Go version locally, checks
modules and independent consumer examples, tests the web workbench and
verifies its package. Database-dependent tests require a dedicated
disposable test instance.

See [RELEASING](docs/RELEASING.md) for GitHub Actions, component tags,
checksums, GitHub Release and npm publishing.

## License

Keel's original source is licensed under [Apache-2.0](LICENSE).
The original web template retains its [MIT license](apps/web/LICENSE).
See [NOTICE](NOTICE) and [third-party notices](THIRD_PARTY_NOTICES.md).

## Contributing and security

See [CONTRIBUTING](CONTRIBUTING.md) for development and pull requests, [SECURITY](SECURITY.md) for private vulnerability reporting, and [CHANGELOG](CHANGELOG.md) for version changes.
