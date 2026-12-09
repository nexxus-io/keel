# Changelog

All notable public changes to Keel are recorded here. Versions describe
the compatible Foundation, Platform and Web release combination.

## [v0.1.0-dev.2026120901] — 2026-12-09

- Allow consuming applications to supply the standard workbench brand.
- Add account session revocation controls to the workbench and document the session APIs.
- Synchronize the Foundation, Platform and Web candidate versions.

## [Unreleased] — typed configuration and resource assembly

Target version: `v0.1.0-dev.2026120801` (npm: `0.1.0-dev.2026120801`).

- Add typed, selected configuration documents and independent startup snapshots.
- Share one Nacos startup session across selected documents.
- Select named PostgreSQL pools and manage typed resources with rollback and readiness.
- Preserve legacy single-source APIs and demonstrate constructor injection in independent consumers.

## [v0.1.0-dev.2026120703] — 2026-12-08

Target version: `v0.1.0-dev.2026120703` (npm: `0.1.0-dev.2026120703`).

- Synchronize Foundation, Platform, Web and consumer lockfiles for the next pre-release.
- Validate the npm Trusted Publisher using the verified GitHub Release artifact.
- No business features, public API, database migrations or session behavior changes.

## [v0.1.0-dev.2026120702] — 2026-12-07

Target version: `v0.1.0-dev.2026120702` (npm: `0.1.0-dev.2026120702`).

### Added

- Go + Gin infrastructure for configuration, optional Nacos, named PostgreSQL
  pools, migrations, strict module dependencies and HTTP lifecycle.
- System contexts for identity, accounts, authorization, organization,
  navigation and audit, with versioned PostgreSQL migrations and OpenAPI contracts.
- JWT access tokens, revocable rotating refresh sessions, and an explicit
  administrator bootstrap command that reads a unique password from standard input.
- Standard React workbench, shared session and component package, and public
  business-route injection contract.
- Independent Go and web consumer examples, local module and npm artifact
  builders, compatibility checks, and release asset verification.
- Apache-2.0 licensing, preserved third-party template attribution, bilingual
  documentation, GitHub CI, GitHub Release workflow and npm publishing workflow.

### Changed

- Public module paths use `github.com/nexxus-io/keel`.
- Public package names are `@nexxus-io/keel-web` and
  `@nexxus-io/keel-session` (workspace session implementation).
- The approved Keel vector logo is shared by the workbench, favicon, README and web package.
- The public protocol uses `KEEL_*`, `X-Keel-Request`, and `keel_refresh`.
- Administrator initialization requires an operator-provided password.
- Optional Nacos connections use HTTPS by default; local HTTP requires an explicit scheme.

### Security

- Updated security-sensitive Go transitive dependencies and synchronized consumer checksums.
- Removed unused frontend template dependencies and the shadcn CLI from the published dependency graph; retained the upstream MIT-licensed stylesheet.
- Pinned patched transitive build dependencies and integrated security scans into the release checks.

### Known limitations

- Standard edition is a modular monolith. SaaS and distributed editions are planned.
- Account deletion, organization disabling, and full menu editing are incomplete.
- Nacos configuration is currently a startup snapshot; PostgreSQL is the
  implemented database backend.
- Real deployment and database upgrade tests require an isolated environment.

Published on GitHub and npm.
