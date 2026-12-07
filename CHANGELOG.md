# Changelog

All notable public changes to Keel are recorded here. Versions describe
the compatible Foundation, Platform and Web release combination.

## [Unreleased] — first public candidate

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

The first public release has not been published yet. Move this entry into
its published version heading when the release is completed.
